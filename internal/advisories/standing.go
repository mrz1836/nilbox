package advisories

import (
	"context"

	"github.com/mrz1836/nilbox/internal/repo"
)

// Standing is where an advisory stands, for what cleans up after it (internal/forkclones).
type Standing struct {
	State State

	// Known reports that GitHub showed the advisory and that it names the fork, and Problem
	// why not.
	Known   bool
	Problem string

	// Merged are the heads of the fork's pull requests that merged, as last read: GitHub
	// deletes the fork as the advisory is published, so this is all that is left of them.
	Merged []string
}

// Over reports an advisory GitHub showed that nothing is left to do for.
func (s Standing) Over() bool {
	return s.Known && s.State.over()
}

// StandingOf returns where the advisory of the private fork named fork stands, as it was
// last read, or, with read, as Refresh reads it now. It is no method, so the window can't
// call it.
func StandingOf(ctx context.Context, s *Service, fork repo.Name, read bool) (Standing, error) {
	get := s.Open
	if read {
		get = s.Refresh
	}

	a, err := get(ctx, fork.String())
	if err != nil {
		return Standing{}, err
	}

	out := Standing{State: a.State, Known: a.Known, Problem: a.Problem, Merged: []string{}}

	for _, p := range a.Pulls {
		if p.MergedAt != "" && p.Head != "" {
			out.Merged = append(out.Merged, p.Head)
		}
	}

	return out, nil
}
