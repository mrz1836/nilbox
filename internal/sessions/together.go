package sessions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/sessions/internal/queries"
)

// BurstGap is how far apart, at most, the ends of two sessions that ended together lie: a
// terminal that quits, a pane its terminal pauses, or a window closed ends every session in
// it at once, and the observers each see an end within their own polls.
const BurstGap = 2 * time.Minute

// ErrInvalidEnd is returned by DismissEndedTogether for an end that isn't an RFC 3339 time.
var ErrInvalidEnd = errors.New("not a time a session ended at")

// ResumableEnded returns the sessions that ended since a time and could be resumed now, the
// last to end first: each on an item, in the user's terminal, its conversation named by the
// agent, and the newest session of its folder, with no session that has not ended there or
// carrying its conversation on.
func (s *Store) ResumableEnded(ctx context.Context, since time.Time) ([]Record, error) {
	rows, err := s.q.ResumableEnded(ctx, queries.ResumableEndedParams{Since: new(since.UTC()), RowLimit: maxListed})
	if err != nil {
		return nil, fmt.Errorf("read the sessions that ended: %w", err)
	}

	return fromRows(rows), nil
}

// EndedTogether returns the sessions that ended together, as a terminal quitting ends every
// session in it, for the window to resume in one click (the launcher's ResumeMany), the
// last to end first: those Store.ResumableEnded reads within ReviveWindow of now, and of
// them only the newest burst, two or more whose ends each lie within BurstGap of the next.
// A burst the user dismissed (DismissEndedTogether) is left out, and so is every session
// that ended in it or before, so only a new burst brings one back. It reads the ledger alone,
// and returns none while the app does not follow sessions.
func (s *Service) EndedTogether(ctx context.Context) ([]Session, error) {
	out := []Session{}

	if s.toggle != nil {
		on, err := s.toggle.FollowSessions(ctx)
		if err != nil || !on {
			return out, err
		}
	}

	records, err := s.store.ResumableEnded(ctx, s.clock.Now().Add(-ReviveWindow))
	if err != nil {
		return nil, err
	}

	dismissed := s.dismissedEnd()
	records = slices.DeleteFunc(records, func(r Record) bool {
		return !r.EndedAt.Truncate(time.Second).After(dismissed)
	})

	for _, r := range newestBurst(records) {
		out = append(out, r.Session(s.home))
	}

	return out, nil
}

// DismissEndedTogether sets aside the sessions that ended together, on the user's click: from
// now on EndedTogether leaves out every session that ended at or before endedAt, the newest
// end of the burst the window showed, as Session.EndedAt gave it (RFC 3339, to the second).
// It is kept in memory alone, so after a restart a dismissed burst may show again until it is
// older than ReviveWindow, and a dismissal never goes back in time. It tells the window and
// the menu bar.
func (s *Service) DismissEndedTogether(_ context.Context, endedAt string) error {
	at, err := time.Parse(time.RFC3339, endedAt)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrInvalidEnd, endedAt)
	}

	s.mu.Lock()
	if at.After(s.dismissed) {
		s.dismissed = at
	}
	s.mu.Unlock()

	s.events.Emit(event.SessionsUpdated{})

	return nil
}

// dismissedEnd is the newest end the user dismissed, or the zero time.
func (s *Service) dismissedEnd() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.dismissed
}

// newestBurst returns the newest burst of records, which are the last to end first: the
// first run of two or more whose ends each lie within BurstGap of the next, or none.
func newestBurst(records []Record) []Record {
	for start := 0; start < len(records); {
		end := start + 1
		for end < len(records) && records[end-1].EndedAt.Sub(records[end].EndedAt) <= BurstGap {
			end++
		}

		if end-start >= 2 {
			return records[start:end]
		}

		start = end
	}

	return nil
}
