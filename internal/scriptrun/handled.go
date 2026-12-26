package scriptrun

import (
	"context"
	"slices"
	"time"
)

// FailedRun names a run the user was told failed (Failure): its ID, and when they were
// told, which tells it from a later run given its ID once the history was cleared.
type FailedRun struct {
	ID   int64
	Told time.Time
}

// Handled returns the IDs of those of failed the user is done with: each they have seen
// since it ended, in its panel, and each that went well since: a later run of the same
// thing in the same folder succeeded, a release's of any version. One the history no longer
// holds is left out, as nothing says.
//
// It is a function, not a method, since the runtime binds every method of the Service to
// the window.
func Handled(ctx context.Context, s *Service, failed []FailedRun) ([]int64, error) {
	recs, err := s.e.store.list(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]int64, 0, len(failed))

	for _, f := range failed {
		i := slices.IndexFunc(recs, func(r Record) bool { return r.ID == f.ID })
		if i < 0 || recs[i].StartedAt.After(f.Told) {
			continue
		}

		if seenEnded(recs[i]) || slices.ContainsFunc(recs, recs[i].wentWellIn) {
			out = append(out, f.ID)
		}
	}

	return out, nil
}

// seenEnded reports a run the user has seen since it ended.
func seenEnded(r Record) bool {
	return !r.SeenAt.IsZero() && !r.SeenAt.Before(r.FinishedAt)
}

// wentWellIn reports whether later is a later run of the same thing as r that succeeded:
// the same kind, in the same folder, with the same title, which a release's names its
// version in, so any later release from its folder is.
func (r Record) wentWellIn(later Record) bool {
	return later.Status == StatusSucceeded && later.StartedAt.After(r.StartedAt) &&
		later.Kind == r.Kind && later.Dir == r.Dir && (r.Kind == KindRelease || later.Title == r.Title)
}
