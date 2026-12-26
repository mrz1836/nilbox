package inbox

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/store"
)

// Standing is where a stored item stands, for what tells the user about items and must know
// whether they are done with one: what it came to on GitHub, and what they did with it.
// Each time is zero for never.
type Standing struct {
	// Closed reports it merged or closed, at ClosedAt, zero when GitHub didn't say.
	Closed   bool
	ClosedAt time.Time

	// ReviewRequested and Assigned report it in the list: waiting for the user's review, or
	// pushed to since they requested changes, and assigned to them. Each is true too of an
	// item in neither while GitHub matches more for the list than it returned, since it may
	// still be there past the page.
	ReviewRequested bool
	Assigned        bool

	// ReviewedAt is when the user's standing verdict, an approval or a request for changes,
	// was submitted, and SeenAt the activity they last saw: opening its sheet, among others,
	// moves it to then.
	ReviewedAt time.Time
	SeenAt     time.Time

	// Dismissed and SnoozedUntil are its triage, last changed at TriagedAt, and ByRoutine
	// reports that an Autopilot routine set it aside, not the user.
	Dismissed    bool
	SnoozedUntil time.Time
	TriagedAt    time.Time
	ByRoutine    bool
}

// SetAside reports an item dismissed, or snoozed past now.
func (s Standing) SetAside(now time.Time) bool {
	return s.Dismissed || s.SnoozedUntil.After(now)
}

// Standings returns where each of the stored items with ids stands, by id, leaving out
// those no longer stored. It asks GitHub nothing.
func (s *Store) Standings(ctx context.Context, ids []int64) (map[int64]Standing, error) {
	out := make(map[int64]Standing, len(ids))
	if len(ids) == 0 {
		return out, nil
	}

	rows, err := s.q.ListStandings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read where the items stand: %w", err)
	}

	past, err := s.prefs.GetMany(ctx, prefBeyondReviewRequested, prefBeyondAssigned)
	if err != nil {
		return nil, fmt.Errorf("read which lists were cut short: %w", err)
	}

	for _, r := range rows {
		out[r.ID] = Standing{
			Closed:          r.State == github.StateClosed || r.State == github.StateMerged,
			ClosedAt:        store.Deref(r.ClosedAt),
			ReviewRequested: r.ReasonReviewRequested || r.ReasonPushed || cutToPage(past[prefBeyondReviewRequested]),
			Assigned:        r.ReasonAssigned || cutToPage(past[prefBeyondAssigned]),
			ReviewedAt:      store.Deref(r.ViewerReviewAt), SeenAt: store.Deref(r.SeenActivityAt),
			Dismissed: r.DismissedAt != nil, SnoozedUntil: store.Deref(r.SnoozedUntil),
			TriagedAt: store.Deref(r.TriagedAt), ByRoutine: r.SetAsideBy != nil,
		}
	}

	return out, nil
}

// cutToPage reports a list GitHub matched more items for than the last whole refresh read,
// from how many it stored (see applyTotals); a missing or bad count is none.
func cutToPage(stored string) bool {
	past, _ := strconv.Atoi(stored) // a missing or bad count is none

	return past > 0
}
