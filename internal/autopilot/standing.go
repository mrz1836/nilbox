package autopilot

import (
	"context"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/store"
)

// What a notice told of may be over since: the user gave a match their OK, or skipped it,
// or a problem ended. Core asks here, for the notifications that still wait for the user
// (notify.Source). Each is a function, not a method, since the runtime binds every method
// of the Service to the window.

// MatchStanding is where a match stands.
type MatchStanding struct {
	State State

	// CreatedAt is when it was made, and ClosedAt when it closed, zero while it is open.
	CreatedAt time.Time
	ClosedAt  time.Time
}

// MatchStandings returns where each of the matches with ids stands, by id, leaving out
// those the ledger no longer holds.
func MatchStandings(ctx context.Context, s *Service, ids []int64) (map[int64]MatchStanding, error) {
	out := make(map[int64]MatchStanding, len(ids))
	if s.store.q == nil || len(ids) == 0 {
		return out, nil
	}

	rows, err := s.ledger().q.ListMatchStandings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read where the matches stand: %w", err)
	}

	for _, r := range rows {
		out[r.ID] = MatchStanding{State: State(r.State), CreatedAt: r.CreatedAt, ClosedAt: store.Deref(r.ClosedAt)}
	}

	return out, nil
}

// OpenProblems returns the key of each notice (Notice.Key) of a problem the engine's last
// cycle still found, whichever copy of the app ran it.
func OpenProblems(ctx context.Context, s *Service) (map[string]bool, error) {
	out := map[string]bool{}
	if s.store.q == nil {
		return out, nil
	}

	st, err := readEngineState(ctx, prefs.New(s.store.db, s.clock))
	if err != nil {
		return nil, err
	}

	for _, p := range st.Problems {
		out[problemNoticeKey(p)] = true
	}

	return out, nil
}
