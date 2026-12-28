package advisories

import (
	"context"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
)

// Unfinished is an advisory whose fix merged and that isn't published or closed yet: the
// step it waits on, and what last happened to it.
type Unfinished struct {
	Fork repo.Name
	Next StepID

	// MergedAt is when its fix merged, and ReleasedAt when the release with the fix came out,
	// zero before one did.
	MergedAt   time.Time
	ReleasedAt time.Time

	// Open are the numbers of the fork's pull requests open as they were last read.
	Open []int
}

// Finishing returns what is left of the advisory of the private fork named fork, as it was
// last read, with no request, and false when nothing is: it is over, its fix hasn't merged,
// or fork is no advisory's. merged is when the caller knows the fix merged, zero for not
// known: a merge seen a moment ago counts before it is recorded. It is no method, so the
// window can't call it.
func Finishing(ctx context.Context, s *Service, fork repo.Name, merged time.Time) (Unfinished, bool, error) {
	t, err := targetOf(fork.String())
	if err != nil {
		return Unfinished{}, false, nil //nolint:nilerr // any other repository has no advisory to finish
	}

	k, err := s.store.load(ctx, t.fork)
	if err != nil {
		return Unfinished{}, false, err
	}

	if k.mergedAt.IsZero() {
		k.mergedAt = merged.UTC()
	}

	if k.mergedAt.IsZero() || k.view.State.over() {
		return Unfinished{}, false, nil
	}

	out := Unfinished{Fork: t.fork, Next: nextOf(t, k), MergedAt: k.mergedAt}
	if at, timeErr := time.Parse(time.RFC3339, k.view.Release.At); timeErr == nil {
		out.ReleasedAt = at.UTC()
	}

	for _, p := range k.view.Pulls {
		if p.Open && !k.fetchedAt.IsZero() {
			out.Open = append(out.Open, p.Number)
		}
	}

	return out, true, nil
}

// UnfinishedForks returns the private forks of the advisories left to finish, whose items the
// inbox keeps for their cards. It is no method, so the window can't call it.
func UnfinishedForks(ctx context.Context, s *Service) ([]repo.Name, error) {
	rows, err := s.store.unfinished(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]repo.Name, 0, len(rows))
	for _, k := range rows {
		out = append(out, k.fork)
	}

	return out, nil
}

// nextOf is the step an advisory whose fix merged waits on, StepNone once it is over. One not
// read since the merge, or that GitHub doesn't show, waits on a release, which comes next.
func nextOf(t target, k kept) StepID {
	next := Decide(factsOf(t, k, true)).Next
	if next == StepNone && !k.view.State.over() {
		return StepRelease
	}

	return next
}
