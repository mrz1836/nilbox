package secalerts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
)

// Following a batch: its session shows the checklist the batch's prompt hands it, one line
// per fix unit, each tagged ([U1], [U2], ... in the order of the batch's claims), and ticks
// each line as it goes; a line it can't do it leaves unticked, and says why after "— for
// the author:". The app reads that list back from the agent's own files (Sessions.LastWords,
// never GitHub): each line ticked sets its unit's claims done (done_at), and a reason on a
// line left is noted on its claims. A session still open holds the batch's claims, at work,
// between turns, or waiting for the user: a claim is in force until it is released or done,
// or its fix resolves. Once every session of the batch ended and the newest one's last words
// were read, every claim neither done nor released is released (released_at), with the
// reason last noted, so what the batch left undone reads to do again, never silently: a
// skipped unit whose alerts stay open would otherwise follow the batch's pull request, and
// wait for GitHub forever after its merge. A session resumed after that takes back what it
// then ticks, unless another fix took it since. A batch none of whose sessions is listed any
// more (the sessions list one that ended for SessionsListedFor alone), launched that long ago,
// with no pull request open or merged, is released too, its reason SessionGone.
//
// All of it is decided from what is stored and what the sessions say now: nothing is held
// in memory but when a session was last read (looked), which only spares a read, so a
// session that ends while the app is closed is released by the first look after it starts
// again, the Sweeper's or a sweep's.

const (
	// ProgressEvery is how often a batch's checklist is read while a session of it is open:
	// an agent ticks a line well inside the start of its message the sessions keep, but may
	// tick several between two changes of what they keep.
	ProgressEvery = time.Minute

	// SessionsListedFor is how long the sessions list a session that ended
	// (sessions.RecentWindow): a batch launched longer ago none of whose sessions is listed
	// has none open.
	SessionsListedFor = 7 * 24 * time.Hour

	// SessionGone is the reason a claim of a batch whose session is no longer found is
	// released with, when the agent gave none.
	SessionGone = "Its session is no longer found."
)

// batchLook is a look at one batch: the session whose last words it reads, and whether the
// read is the last one (final: every session of the batch ended, so what it left undone is
// released); or, gone, none to read, the batch's session no longer found.
type batchLook struct {
	session AgentSession
	final   bool
	gone    bool
}

// followBatches looks at each batch not resolved, as followHeld does, tells the window when
// that changed anything, and returns when the next look is due: ProgressEvery while a
// session of a batch works, zero while none does.
func (s *Service) followBatches(ctx context.Context) (time.Duration, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	next, changed, err := s.followHeld(ctx)
	if changed {
		s.tell(ctx, tally{})
	}

	return next, err
}

// followHeld looks at each batch not resolved (lookAt): while one of its sessions is open, it
// reads the newest such one's last words, at most once every ProgressEvery, and ticks what
// they tick (applyWords); once every one ended, it reads the newest one's, and releases what
// they leave, unless nothing is left in force; and it releases a batch whose session is no
// longer found (gone). It reports when the next look is due (ProgressEvery while a session
// of a batch works), and whether it changed a claim. Nothing while the switch is off, while a
// source stands in, without the sessions, or while they can't be listed. The caller holds
// s.swap to read.
func (s *Service) followHeld(ctx context.Context) (time.Duration, bool, error) {
	if s.sample || s.sessions == nil || !s.switchedOn(ctx) {
		return 0, false, nil
	}

	s.looking.Lock()
	defer s.looking.Unlock()

	batches, err := s.followedBatches(ctx)
	if err != nil || len(batches) == 0 {
		s.forgetLooks(nil)

		return 0, false, err
	}

	listed, err := s.sessions.List(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("list the batches' sessions: %w", err)
	}

	f := noFacts(s.now())
	f.home, f.sessions = s.home, listed

	var (
		next    time.Duration
		changed bool
		seen    = map[int64]bool{}
	)

	for _, fix := range batches {
		seen[fix.id] = true

		working, did, lookErr := s.lookOnce(ctx, fix, f)
		if working {
			next = ProgressEvery
		}

		changed = changed || did
		err = cmp.Or(lookErr, err)
	}

	s.forgetLooks(seen)

	return next, changed, err
}

// followedBatches are the batches not resolved, each with its claims, that have a task
// worktree to find their sessions in.
func (s *Service) followedBatches(ctx context.Context) ([]fixRow, error) {
	fixes, err := unresolvedFixes(ctx, s.q)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(fixes, func(f fixRow) bool { return !f.batch || f.worktree == "" }), nil
}

// lookOnce looks at fix, a batch, by f's facts (lookAt), and reads its session's last words
// when the look says to, or releases it once its session is no longer found (readBatch). It
// reports whether a session of it works, and whether a claim changed.
func (s *Service) lookOnce(ctx context.Context, fix fixRow, f *rowFacts) (working, changed bool, err error) {
	look, working, ok := s.lookAt(fix, f)
	if !ok {
		return working, false, nil
	}

	changed, err = s.readBatch(ctx, fix, look, f.now)

	return working, changed, err
}

// lookAt is the look fix, a batch whose sessions are among f's, takes at f's moment, whether
// a session of it works, and false for none: none listed but its session not gone (gone),
// which tells nothing; nothing left in force and no session at work, so nothing to tick or
// release; or one open read less than ProgressEvery ago. One at work is read first, else one
// open between turns or waiting for the user, either of which holds the batch's claims;
// once every one ended, the newest one's read is the last.
func (s *Service) lookAt(fix fixRow, f *rowFacts) (batchLook, bool, bool) {
	sessions := f.sessionsIn(fix)

	switch {
	case len(sessions) == 0:
		return batchLook{gone: true, final: true}, false, f.gone(fix)
	case slices.ContainsFunc(sessions, func(a AgentSession) bool { return a.Active }):
		i := slices.IndexFunc(sessions, func(a AgentSession) bool { return a.Active })

		return batchLook{session: sessions[i]}, true, s.due(fix.id, f.now, true)
	case !fix.claims.anyInForce():
		return batchLook{}, false, false
	case slices.ContainsFunc(sessions, func(a AgentSession) bool { return !a.Ended }):
		i := slices.IndexFunc(sessions, func(a AgentSession) bool { return !a.Ended })

		return batchLook{session: sessions[i]}, false, s.due(fix.id, f.now, false)
	default:
		return batchLook{session: sessions[0], final: true}, false, true
	}
}

// batchRead is when a batch's open session was last read, and whether one was at work then.
type batchRead struct {
	at      time.Time
	working bool
}

// due reports whether the batch id's open session is to be read again at now, one at work
// or not (working): ProgressEvery after it last was, or at once as it stops working, so the
// lines it ticked last are read as it goes idle or waits; and, when it is, notes that it was.
func (s *Service) due(id int64, now time.Time, working bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	last, read := s.looked[id]
	if read && now.Sub(last.at) < ProgressEvery && !now.Before(last.at) && (working || !last.working) {
		return false
	}

	s.looked[id] = batchRead{at: now, working: working}

	return true
}

// gone reports whether fix, a batch none of whose sessions the sessions list, has none
// open: it launched SessionsListedFor ago or more, so one that ended is listed no more,
// while one still open always is; and with no pull request open or merged, which it follows
// instead. Within SessionsListedFor, one not listed may still be open while the app doesn't
// follow sessions, so the batch is kept.
func (f *rowFacts) gone(fix fixRow) bool {
	if fix.launchedAt.IsZero() || f.now.Sub(fix.launchedAt) < SessionsListedFor || !fix.claims.anyInForce() {
		return false
	}

	pull, ok := f.batchPull(fix)

	return !ok || (pull.State != PullOpen && pull.State != PullMerged)
}

// forgetLooks forgets when each batch not among seen, the batches not resolved, was last
// read.
func (s *Service) forgetLooks(seen map[int64]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id := range s.looked {
		if !seen[id] {
			delete(s.looked, id)
		}
	}
}

// readBatch reads the last words of look's session, and ticks, notes, and, for a final
// look, releases fix's claims by them, at now (applyWords); a final look is only ever of a
// session whose agent quit, so a read of only the start the sessions keep of its message,
// as when the agent's files can't be read, is all there will be. A look of a batch whose
// session is gone releases what is left with SessionGone as its reason, reading nothing. A
// read that fails changes nothing. It reports whether a claim changed.
func (s *Service) readBatch(ctx context.Context, fix fixRow, look batchLook, now time.Time) (bool, error) {
	if look.gone {
		changed, err := s.applyWords(ctx, fix, fixlist.List{}, look, now)
		if err != nil {
			return false, fmt.Errorf("give back what the batch %s left: %w", taskOf(fix.branch), err)
		}

		return changed, nil
	}

	text, _, err := s.sessions.LastWords(ctx, look.session.ID)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		s.logger.WarnContext(ctx, "could not read what a batch's session last said", "batch", taskOf(fix.branch),
			"error", err)

		return false, nil
	}

	changed, err := s.applyWords(ctx, fix, fixlist.Parse(text), look, now)
	if err != nil {
		return false, fmt.Errorf("record how far the batch %s got: %w", taskOf(fix.branch), err)
	}

	return changed, nil
}

// applyWords records, in one transaction, what list, the checklist fix's session showed
// last, says: each line ticked sets its unit's claims done (taking one released back on,
// unless another fix took it since), and each line left with a reason notes it on its
// unit's claims; a line is its unit by its tag ([U3] is the third of fix's units, in the
// order of its claims), and a line with none, or another, is no unit's. When look is final,
// every claim of fix neither done nor released is then released, with the reason last
// noted, else, for a batch whose session is gone, SessionGone: with no list at all, every
// one. It reports whether a claim changed.
func (s *Service) applyWords(ctx context.Context, fix fixRow, list fixlist.List, look batchLook, now time.Time) (bool, error) {
	at := now.UTC()

	fallback := ""
	if look.gone {
		fallback = SessionGone
	}

	var changed int64

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		rows, err := noteLines(ctx, q, fix, list, at)
		if changed = rows; err != nil || !look.final {
			return err
		}

		rows, err = q.ReleaseFixClaims(ctx, queries.ReleaseFixClaimsParams{
			ReleasedAt: &at, Fallback: fallback, FixID: fix.id,
		})
		changed += rows

		return err
	})

	return changed > 0, err
}

// noteLines records, through q, what each line of list, a checklist fix's session showed,
// says of its unit (noteLine), at; a line with no unit's tag, or another, says nothing. It
// returns how many claims changed.
func noteLines(ctx context.Context, q *queries.Queries, fix fixRow, list fixlist.List, at time.Time) (int64, error) {
	units := fix.claims.units()

	var changed int64

	for _, it := range list.Items {
		n := it.Unit()
		if n < 1 || n > len(units) {
			continue
		}

		rows, err := noteLine(ctx, q, fix.id, units[n-1], it, at)
		if err != nil {
			return changed, err
		}

		changed += rows
	}

	return changed, nil
}

// noteLine records, through q, what it, a line of the checklist, says of the unit keyed
// unit of the batch id, at: ticked, its claims done; left with a reason, the reason noted.
// It returns how many claims changed.
func noteLine(ctx context.Context, q *queries.Queries, id int64, unit string, it fixlist.Item, at time.Time) (int64, error) {
	switch why := it.Why(); {
	case it.Done:
		return q.TickFixUnit(ctx, queries.TickFixUnitParams{DoneAt: &at, FixID: id, UnitKey: unit})
	case why != "":
		return q.NoteFixUnitReason(ctx, queries.NoteFixUnitReasonParams{Reason: why, FixID: id, UnitKey: unit})
	default:
		return 0, nil
	}
}
