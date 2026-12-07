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
// the author:". The app reads that list back from the agent's own files (Sessions.Checklist,
// the newest message showing it, never GitHub), by the lines' tags (fixlist.ParseBatch): the
// latest list wins, so each line ticked sets its unit's claims done (done_at), one unticked
// again sets them back in force, and a reason on a line left is noted on its claims. A
// session still open holds the batch's claims, at work, between turns, or waiting for the
// user: a claim is in force until it is released or done, or its fix resolves. Once every
// session of the batch ended, the newest one's list is read once more, and is authoritative:
// what it leaves unticked is released (released_at), with the reason on its line, else
// Unticked, a unit it has no line of with NotListed, and, with no list at all, NoChecklist,
// so what the batch left undone reads to do again, never silently:
// a skipped unit whose alerts stay open would otherwise follow the batch's pull request, and
// wait for GitHub forever after its merge. A session resumed after that takes back what it
// then ticks, unless another fix took it since. A batch none of whose sessions is listed any
// more (the sessions list one that ended for SessionsListedFor alone), launched that long ago,
// with no pull request open or merged, is released too, its reason SessionGone. And a batch
// that never opened a pull request, its sessions ended, gives back what it did too
// (NoPullRequest), once a read of its repository since asked GitHub for its branch's.
//
// All of it is decided from what is stored and what the sessions say now: nothing is held
// in memory but when each batch's session was last read (looked), which only spares a read,
// so a session that ends while the app is closed is released by the first look after it
// starts again, the Sweeper's or a sweep's.

const (
	// ProgressEvery is how often a batch's checklist is read while a session of it is open:
	// an agent ticks a line well inside the start of its message the sessions keep, but may
	// tick several between two changes of what they keep.
	ProgressEvery = time.Minute

	// SessionsListedFor is how long the sessions list a session that ended
	// (sessions.RecentWindow): a batch launched longer ago none of whose sessions is listed
	// has none open.
	SessionsListedFor = 7 * 24 * time.Hour
)

// The reasons a batch's claims are released with when the agent gave none.
const (
	// SessionGone is a batch's whose session is no longer found.
	SessionGone = "Its session is no longer found."

	// NoChecklist is a batch's whose session ended without showing its checklist.
	NoChecklist = "The session ended without its checklist."

	// NoPullRequest is a unit's done in a batch's session that never opened a pull request.
	NoPullRequest = "Done in the session, but no pull request was opened."

	// Unticked is a unit's whose line the last checklist of a batch's ended session left
	// unticked, with no reason on it.
	Unticked = "Left unticked, with no reason given."

	// NotListed is a unit's that the last checklist of a batch's ended session has no line of.
	NotListed = "Not in the session's checklist."
)

// batchLook is a look at one batch: the session whose checklist it reads (read), whether the
// read is the last one (final: every session of the batch ended, so what it leaves is
// released), whether its session is gone (gone: none to read, what it left released with
// SessionGone), and whether what it did is released too (unpulled: it never opened a pull
// request).
type batchLook struct {
	session  AgentSession
	read     bool
	final    bool
	gone     bool
	unpulled bool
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

// followHeld looks at each batch not resolved (lookAt), and reads and releases as its look
// says (readBatch). It reports when the next look is due (ProgressEvery while a session of a
// batch works), and whether it changed a claim. Nothing while the switch is off, while a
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

	l := &looking{s: s, f: noFacts(s.now())}
	l.f.home, l.f.sessions = s.home, listed

	var (
		next    time.Duration
		changed bool
		seen    = map[int64]bool{}
	)

	for _, fix := range batches {
		seen[fix.id] = true

		working, did, lookErr := l.once(ctx, fix)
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

// looking is one look at the batches: the Service, the facts the batches' sessions and pull
// requests are found among, and what the sweep knows of each repository's lists, read once
// when a look first needs it.
type looking struct {
	s    *Service
	f    *rowFacts
	caps map[capKey]capRow
}

// once looks at fix, a batch (lookAt), and reads and releases as the look says (readBatch).
// It reports whether a session of it works, and whether a claim changed.
func (l *looking) once(ctx context.Context, fix fixRow) (working, changed bool, err error) {
	look, working, ok, err := l.lookAt(ctx, fix)
	if err != nil || !ok {
		return working, false, err
	}

	changed, err = l.s.readBatch(ctx, fix, look, l.f.now)

	return working, changed, err
}

// lookAt is the look fix, a batch whose sessions are among l's facts, takes at their moment,
// whether a session of it works, and false for none. None of its sessions listed: a look
// only once its session is gone (gone). One at work is read, at most once every
// ProgressEvery; else, with something of it held (in force or done), one open between turns
// or waiting for the user, which holds the batch's claims; once every one ended, the newest
// one's read is the last, once (looked), and what it did is released too while it never
// opened a pull request (unpulled).
func (l *looking) lookAt(ctx context.Context, fix fixRow) (batchLook, bool, bool, error) {
	sessions := l.f.sessionsIn(fix)
	s := l.s

	switch {
	case len(sessions) == 0:
		if !l.f.gone(fix) {
			return batchLook{}, false, false, nil
		}

		_, pulled := l.f.batchPull(fix)

		return batchLook{final: true, gone: true, unpulled: !pulled}, false, true, nil
	case slices.ContainsFunc(sessions, isActive):
		a := sessions[slices.IndexFunc(sessions, isActive)]

		return batchLook{session: a, read: true}, true, s.due(fix.id, l.f.now, a, true), nil
	case !fix.claims.anyHeld():
		return batchLook{}, false, false, nil
	case slices.ContainsFunc(sessions, isOpen):
		a := sessions[slices.IndexFunc(sessions, isOpen)]

		return batchLook{session: a, read: true}, false, s.due(fix.id, l.f.now, a, false), nil
	}

	// Every session ended: its last list is read once, and again while anything it left is
	// still in force, as after a read that failed, which released nothing.
	last := sessions[0]
	due := s.due(fix.id, l.f.now, last, false)
	look := batchLook{session: last, final: true, read: due || fix.claims.anyInForce()}

	unpulled, err := l.unpulled(ctx, fix, last)
	if err != nil {
		return batchLook{}, false, false, err
	}

	look.unpulled = unpulled

	return look, false, look.read || unpulled, nil
}

// unpulled reports whether fix, a batch whose newest session last ended, never opened a pull
// request: none is known from its branch, and a listed read of its repository's Dependabot
// alerts, which asks GitHub for its branch's pull request, came after that session ended;
// false while nothing it did is held.
func (l *looking) unpulled(ctx context.Context, fix fixRow, last AgentSession) (bool, error) {
	if !fix.claims.anyDone() || last.Since.IsZero() {
		return false, nil
	}

	if _, pulled := l.f.batchPull(fix); pulled {
		return false, nil
	}

	if l.caps == nil {
		caps, err := l.s.listCaps(ctx)
		if err != nil {
			return false, err
		}

		l.caps = caps
	}

	c, ok := l.caps[capKey{repo: fix.key(), list: ListDependabot}]

	return ok && c.read == ReadListed && c.readAt != nil && c.readAt.After(last.Since), nil
}

// isActive reports a session at work or waiting for the user (AgentSession.Active), and
// isOpen one whose agent hasn't quit.
func isActive(a AgentSession) bool { return a.Active }

func isOpen(a AgentSession) bool { return !a.Ended }

// batchRead is when a batch's session was last read: which, in which state since when, and
// whether it was at work.
type batchRead struct {
	at      time.Time
	session string
	since   time.Time
	ended   bool
	working bool
}

// due reports whether the batch id's session a, at work or not (working), is to be read at
// now, and, when it is, notes that it was: an open one ProgressEvery after it last was, or at
// once as it stops working, so the lines it ticked last are read as it goes idle or waits;
// one that ended once for each state it came to (a session ended, or another), so its last
// list is read once, not on every look.
func (s *Service) due(id int64, now time.Time, a AgentSession, working bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	this := batchRead{at: now, session: a.ID, since: a.Since, ended: a.Ended, working: working}

	if last, read := s.looked[id]; read && last.covers(this) {
		return false
	}

	s.looked[id] = this

	return true
}

// covers reports whether r, a read of a batch's session, spares the read next: of the same
// session ended in the same state, or, of one open, ProgressEvery after it, unless the
// session stopped working since. A clock gone back spares nothing.
func (r batchRead) covers(next batchRead) bool {
	switch {
	case next.at.Before(r.at):
		return false
	case next.ended:
		return r.ended && r.session == next.session && r.since.Equal(next.since)
	default:
		return !r.ended && next.at.Sub(r.at) < ProgressEvery && (next.working || !r.working)
	}
}

// gone reports whether fix, a batch none of whose sessions the sessions list, has none
// open: it launched SessionsListedFor ago or more, so one that ended is listed no more,
// while one still open always is; and with something of it held, and no pull request open
// or merged, which it follows instead. Within SessionsListedFor, one not listed may still
// be open while the app doesn't follow sessions, so the batch is kept.
func (f *rowFacts) gone(fix fixRow) bool {
	if fix.launchedAt.IsZero() || f.now.Sub(fix.launchedAt) < SessionsListedFor || !fix.claims.anyHeld() {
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

// readBatch reads the checklist of look's session, when it says to read, and ticks,
// unticks, notes, and releases fix's claims by it, at now (applyWords); a final read is only
// ever of a session whose agent quit, so a read of only the start the sessions keep of its
// message, as when the agent's files can't be read, is all there will be. A read that fails
// changes nothing. It reports whether a claim changed.
func (s *Service) readBatch(ctx context.Context, fix fixRow, look batchLook, now time.Time) (bool, error) {
	var list fixlist.List

	if look.read {
		text, _, err := s.sessions.Checklist(ctx, look.session.ID)
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}

			s.logger.WarnContext(ctx, "could not read what a batch's session last said", "batch", taskOf(fix.branch),
				"error", err)

			return false, nil
		}

		list = fixlist.ParseBatch(text)
	}

	changed, err := s.applyWords(ctx, fix, list, look, now)
	if err != nil {
		return false, fmt.Errorf("record how far the batch %s got: %w", taskOf(fix.branch), err)
	}

	return changed, nil
}

// applyWords records, in one transaction, what list, the checklist fix's session showed
// last, says when look read it (noteLines). When look is final, every claim of fix in force
// is then released, each with a worded reason (releaseLeft); and when look is unpulled, every
// claim of fix done is released too, with NoPullRequest. It reports whether a claim changed.
func (s *Service) applyWords(ctx context.Context, fix fixRow, list fixlist.List, look batchLook, now time.Time) (bool, error) {
	at := now.UTC()

	var changed int64

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if look.read {
			rows, err := noteLines(ctx, q, fix, list, at)
			if changed = rows; err != nil {
				return err
			}
		}

		rows, err := release(ctx, q, fix, list, look, at)
		changed += rows

		return err
	})

	return changed > 0, err
}

// release gives back, through q, at, what look releases of fix: when final, every claim in
// force (releaseLeft); when unpulled, every claim done, with NoPullRequest. It returns how
// many claims changed.
func release(ctx context.Context, q *queries.Queries, fix fixRow, list fixlist.List, look batchLook, at time.Time) (int64, error) {
	var changed int64

	if look.final {
		rows, err := releaseLeft(ctx, q, fix, list, look, at)
		if changed += rows; err != nil {
			return changed, err
		}
	}

	if !look.unpulled {
		return changed, nil
	}

	rows, err := q.ReleaseDoneFixClaims(ctx, queries.ReleaseDoneFixClaimsParams{
		ReleasedAt: &at, Fallback: NoPullRequest, FixID: fix.id,
	})

	return changed + rows, err
}

// releaseLeft gives back, through q, at, every claim of fix a final look leaves in force,
// never silently: with the reason the agent gave on its unit's line, else, when look read
// list, its checklist, Unticked for a unit whose line it left unticked and NotListed for one
// it has no line of; and every claim of a batch whose session is gone with SessionGone, of
// one whose last message showed no list with NoChecklist. It returns how many claims changed.
func releaseLeft(ctx context.Context, q *queries.Queries, fix fixRow, list fixlist.List, look batchLook, at time.Time) (int64, error) {
	if look.gone || !look.read || !list.Found {
		fallback := NoChecklist
		if look.gone {
			fallback = SessionGone
		}

		return q.ReleaseFixClaims(ctx, queries.ReleaseFixClaimsParams{ReleasedAt: &at, Fallback: fallback, FixID: fix.id})
	}

	lined := map[int]bool{}
	for _, it := range list.Items {
		lined[it.Unit()] = true
	}

	var changed int64

	for i, unit := range fix.claims.units() {
		fallback := NotListed
		if lined[i+1] {
			fallback = Unticked
		}

		rows, err := q.ReleaseFixUnitClaims(ctx, queries.ReleaseFixUnitClaimsParams{
			ReleasedAt: &at, Fallback: fallback, FixID: fix.id, UnitKey: unit,
		})
		if changed += rows; err != nil {
			return changed, err
		}
	}

	return changed, nil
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
// unit of the batch id, at: ticked, its claims done; unticked, its claims in force again,
// with the reason on its line noted. It returns how many claims changed.
func noteLine(ctx context.Context, q *queries.Queries, id int64, unit string, it fixlist.Item, at time.Time) (int64, error) {
	if it.Done {
		return q.TickFixUnit(ctx, queries.TickFixUnitParams{DoneAt: &at, FixID: id, UnitKey: unit})
	}

	changed, err := q.UntickFixUnit(ctx, queries.UntickFixUnitParams{FixID: id, UnitKey: unit})
	if err != nil {
		return changed, err
	}

	if why := it.Why(); why != "" {
		noted, err := q.NoteFixUnitReason(ctx, queries.NoteFixUnitReasonParams{Reason: why, FixID: id, UnitKey: unit})

		return changed + noted, err
	}

	return changed, nil
}
