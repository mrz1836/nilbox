package sessions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/sessions/internal/queries"
)

// BurstGap is how far before the last end of sessions that ended together the others ended,
// at most: a terminal that quits, a pane its terminal pauses, or a window closed ends every
// session in it at once, and the observers each see an end within their own polls.
const BurstGap = 2 * time.Minute

// ErrInvalidEnd is returned by Together.Dismiss for an end that isn't an RFC 3339 time.
var ErrInvalidEnd = errors.New("not a time a session ended at")

// EndedItems returns the sessions on an item in the user's terminal that ended since a time,
// the last to end first: those that can have ended together, whether or not they can be
// resumed.
func (s *Store) EndedItems(ctx context.Context, since time.Time) ([]Record, error) {
	rows, err := s.q.EndedItemSessions(ctx, queries.EndedItemSessionsParams{Since: new(since.UTC()), RowLimit: maxListed})
	if err != nil {
		return nil, fmt.Errorf("read the sessions that ended: %w", err)
	}

	return fromRows(rows), nil
}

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

// Together is the sessions that ended together, as a terminal quitting ends every session in
// it, which the window resumes in one click (the launcher's ResumeMany), and the burst the
// user set aside, which it keeps in memory alone. Core binds it to the window through its
// own service (internal/endedtogether), so its calls load with the window's code for them
// alone, and hands it to the menu bar.
type Together struct {
	store  *Store
	toggle Switch
	events event.Sink
	clock  clock.Clock
	home   string

	// mu guards dismissed, the newest end of the sessions that ended together the user set
	// aside (Dismiss), or the zero time.
	mu        sync.Mutex
	dismissed time.Time
}

// NewTogether returns the Together over cfg's store, switch, events, clock, and home.
func NewTogether(cfg Config) *Together {
	return &Together{
		store: cfg.Store, toggle: cfg.Switch, events: event.Or(cfg.Events), clock: clock.Or(cfg.Clock), home: cfg.Home,
	}
}

// EndedTogether returns the sessions of the newest burst that can still be resumed, the last
// to end first. The newest burst is the first group of two or more of the sessions on an
// item in the user's terminal that ended within ReviveWindow of now, after the end the user
// dismissed, the last to end first, whose ends all lie within BurstGap of the group's last
// one (so a chain never grows past it), whether or not each can be resumed; of it, only those
// that can (Store.ResumableEnded) are returned. So resuming the newest burst leaves none, never
// an older burst in its place, and one of it left for the user to resume keeps it shown. A
// dismissal (Dismiss) leaves out every session that ended in its second or before, so only a
// newer burst brings the line back. It reads the ledger alone, and returns none while the app
// does not follow sessions. The list is never nil.
func (t *Together) EndedTogether(ctx context.Context) ([]Session, error) {
	out := []Session{}

	if t.toggle != nil {
		on, err := t.toggle.FollowSessions(ctx)
		if err != nil || !on {
			return out, err
		}
	}

	ended, err := t.store.EndedItems(ctx, t.clock.Now().Add(-ReviveWindow))
	if err != nil {
		return nil, err
	}

	dismissed := t.dismissedEnd()
	ended = slices.DeleteFunc(ended, func(r Record) bool { return !r.EndedAt.Truncate(time.Second).After(dismissed) })

	burst := newestBurst(ended)
	if len(burst) == 0 {
		return out, nil
	}

	resumable, err := t.store.ResumableEnded(ctx, burst[len(burst)-1].EndedAt)
	if err != nil {
		return nil, err
	}

	for _, r := range burst {
		if slices.ContainsFunc(resumable, func(c Record) bool { return c.ID == r.ID }) {
			out = append(out, r.Session(t.home))
		}
	}

	return out, nil
}

// Dismiss sets aside the sessions that ended together, on the user's click: from now on
// EndedTogether leaves out every session that ended at or before endedAt, the newest end of
// the burst the window showed, as Session.EndedAt gave it (RFC 3339, to the second). It is
// kept in memory alone, so after a restart a dismissed burst may show again until it is older
// than ReviveWindow, and a dismissal never goes back in time. It tells the window and the
// menu bar.
func (t *Together) Dismiss(_ context.Context, endedAt string) error {
	at, err := time.Parse(time.RFC3339, endedAt)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrInvalidEnd, endedAt)
	}

	t.mu.Lock()
	if at.After(t.dismissed) {
		t.dismissed = at
	}
	t.mu.Unlock()

	t.events.Emit(event.SessionsUpdated{})

	return nil
}

// dismissedEnd is the newest end the user dismissed, or the zero time.
func (t *Together) dismissedEnd() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.dismissed
}

// newestBurst returns the newest burst of records, which are the last to end first: the
// first group of two or more whose ends all lie within BurstGap of the group's last one, or
// none.
func newestBurst(records []Record) []Record {
	for start := range records {
		end := start + 1
		for end < len(records) && records[start].EndedAt.Sub(records[end].EndedAt) <= BurstGap {
			end++
		}

		if end-start >= 2 {
			return records[start:end]
		}
	}

	return nil
}
