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
// line left is noted on its claims.
//
// All of it is decided from what is stored and what the sessions say now: nothing is held
// in memory but when a session at work was last read (looked), which only spares a read.

// ProgressEvery is how often a batch's checklist is read while a session of it works: an
// agent ticks a line well inside the start of its message the sessions keep, but may tick
// several between two changes of what they keep.
const ProgressEvery = time.Minute

// batchLook is a look at one batch: the session whose last words it reads.
type batchLook struct {
	session AgentSession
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

// followHeld looks at each batch not resolved whose session can be found in its task
// worktree: while one of its sessions works, it reads the newest such one's last words, at
// most once every ProgressEvery, and ticks what they tick (applyWords). It reports when the
// next look is due (ProgressEvery while a session of a batch works), and whether it changed
// a claim. Nothing while the switch is off, while a source stands in, or without the
// sessions. The caller holds s.swap to read.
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

	f := noFacts(s.now())
	f.home, f.sessions = s.home, s.readSessions(ctx)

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

// lookOnce looks at fix, a batch, its sessions among f's (lookAt), and reads its session's
// last words when the look says to (readBatch). It reports whether a session of it works,
// and whether a claim changed.
func (s *Service) lookOnce(ctx context.Context, fix fixRow, f *rowFacts) (working, changed bool, err error) {
	look, working, ok := s.lookAt(fix, f.sessionsIn(fix), f.now)
	if !ok {
		return working, false, nil
	}

	changed, err = s.readBatch(ctx, fix, look, f.now)

	return working, changed, err
}

// lookAt is the look fix, a batch whose sessions are sessions (newest first), takes at now,
// whether a session of it works, and false for none: none at work, or one at work read less
// than ProgressEvery ago.
func (s *Service) lookAt(fix fixRow, sessions []AgentSession, now time.Time) (batchLook, bool, bool) {
	for _, a := range sessions {
		if !a.Active {
			continue
		}

		s.mu.Lock()
		last, read := s.looked[fix.id]
		due := !read || now.Sub(last) >= ProgressEvery || now.Before(last)

		if due {
			s.looked[fix.id] = now
		}
		s.mu.Unlock()

		return batchLook{session: a}, true, due
	}

	return batchLook{}, false, false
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

// readBatch reads the last words of look's session, and ticks and notes fix's claims by
// them, at now (applyWords). It reports whether a claim changed.
func (s *Service) readBatch(ctx context.Context, fix fixRow, look batchLook, now time.Time) (bool, error) {
	text, _, err := s.sessions.LastWords(ctx, look.session.ID)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		s.logger.WarnContext(ctx, "could not read what a batch's session last said", "batch", taskOf(fix.branch),
			"error", err)

		return false, nil
	}

	changed, err := s.applyWords(ctx, fix, fixlist.Parse(text), now)
	if err != nil {
		return false, fmt.Errorf("record how far the batch %s got: %w", taskOf(fix.branch), err)
	}

	return changed, nil
}

// applyWords records, in one transaction, what list, the checklist fix's session showed
// last, says: each line ticked sets its unit's claims done, and each line left with a
// reason notes it on its unit's claims; a line is its unit by its tag ([U3] is the third of
// fix's units, in the order of its claims), and a line with none, or another, is no unit's.
// It reports whether a claim changed.
func (s *Service) applyWords(ctx context.Context, fix fixRow, list fixlist.List, now time.Time) (bool, error) {
	units := fix.claims.units()
	at := now.UTC()

	var changed int64

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		for _, it := range list.Items {
			n := it.Unit()
			if n < 1 || n > len(units) {
				continue
			}

			rows, err := noteLine(ctx, q, fix.id, units[n-1], it, at)
			if err != nil {
				return err
			}

			changed += rows
		}

		return nil
	})

	return changed > 0, err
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
