package secalerts

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
)

// An open Go advisory may cover more ranges of versions than its alerts name: an alert
// names the one range its repository's manifest is in, and an advisory GitHub lists per
// line of releases covers several (golang.org/x/net below 0.31.0, and its v2 below 2.0.4,
// say). The blast radius matches each clone against every range, so a sweep reads each
// open Go advisory's ranges from GitHub (GitHub.AdvisoryRanges, every advisory under an
// alias of its own in one GraphQL query, so many cost one request) when it first appears,
// and again on a full sweep (Check now), and keeps them in security_advisories until no
// alert stored names the advisory. A read that fails is logged, and what is kept stands:
// the alerts' own ranges are matched in any case.

// advisory is what the sweep keeps of one advisory's ranges: whether GitHub knows it, the
// ranges it covers in Go's ecosystem, and whether there are more than were read.
type advisory struct {
	found     bool
	ranges    []advisoryRange
	truncated bool
}

// advisoryRange is one kept range of an advisory, as security_advisories stores it.
type advisoryRange struct {
	Package         string `json:"package"`
	VulnerableRange string `json:"vulnerableRange"`
	PatchedVersion  string `json:"patchedVersion"`
}

// listAdvisories reads every advisory kept, by GHSA ID.
func (s *Service) listAdvisories(ctx context.Context) (map[string]advisory, error) {
	rows, err := s.q.ListAdvisories(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the advisories' ranges: %w", err)
	}

	return advisoriesOf(rows)
}

// advisoriesOf decodes rows, every advisory kept, by GHSA ID.
func advisoriesOf(rows []queries.SecurityAdvisory) (map[string]advisory, error) {
	out := make(map[string]advisory, len(rows))

	for _, r := range rows {
		ranges, err := store.DecodeJSON[[]advisoryRange](r.Ranges)
		if err != nil {
			return nil, fmt.Errorf("decode the ranges of %s: %w", r.Ghsa, err)
		}

		out[r.Ghsa] = advisory{found: r.Found, ranges: ranges, truncated: r.Truncated}
	}

	return out, nil
}

// readAdvisories reads, of groups, the open Go advisories, the ranges of those none is kept
// for, or of every one on a full sweep, in one request for as many as a query holds, and
// keeps what GitHub answered. A read that fails is logged, what is kept standing.
func (r *sweepRun) readAdvisories(ctx context.Context, groups []string) error {
	s := r.s

	kept, err := s.listAdvisories(ctx)
	if err != nil {
		return err
	}

	ask := slices.DeleteFunc(slices.Clone(groups), func(ghsa string) bool {
		_, ok := kept[ghsa]

		return ok && !r.full
	})
	if len(ask) == 0 {
		return nil
	}

	got, err := s.gh.AdvisoryRanges(ctx, ask)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		s.logger.WarnContext(ctx, "couldn't read the Go advisories' ranges for the Security tab; what is kept stands",
			"advisories", len(ask), "error", err)

		return nil
	}

	return s.keepAdvisories(ctx, ask, got, r.now)
}

// advisoryParams is what keeps a, GitHub's answer about the advisory ghsa, read at now.
func advisoryParams(ghsa string, a github.AdvisoryRanges, now time.Time) (queries.SetAdvisoryParams, error) {
	ranges := make([]advisoryRange, 0, len(a.Ranges))
	for _, rng := range a.Ranges {
		ranges = append(ranges, advisoryRange{
			Package: rng.Package, VulnerableRange: rng.VulnerableRange, PatchedVersion: rng.PatchedVersion,
		})
	}

	encoded, err := store.EncodeJSON(ranges)
	if err != nil {
		return queries.SetAdvisoryParams{}, fmt.Errorf("encode the ranges of %s: %w", ghsa, err)
	}

	return queries.SetAdvisoryParams{Ghsa: ghsa, Found: a.Found, Ranges: encoded, Truncated: a.Truncated, ReadAt: now}, nil
}

// advisoriesParams is what keeps, at now, what got says of each advisory of asked GitHub
// answered.
func advisoriesParams(asked []string, got map[string]github.AdvisoryRanges, now time.Time) ([]queries.SetAdvisoryParams, error) {
	out := make([]queries.SetAdvisoryParams, 0, len(asked))

	for _, ghsa := range asked {
		if a, ok := got[ghsa]; ok {
			params, err := advisoryParams(ghsa, a, now)
			if err != nil {
				return nil, err
			}

			out = append(out, params)
		}
	}

	return out, nil
}

// keepAdvisories keeps, at now, what got says of each advisory of asked GitHub answered.
func (s *Service) keepAdvisories(ctx context.Context, asked []string, got map[string]github.AdvisoryRanges, now time.Time) error {
	kept, err := advisoriesParams(asked, got, now)
	if err != nil {
		return err
	}

	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		for _, params := range kept {
			if err := q.SetAdvisory(ctx, params); err != nil {
				return fmt.Errorf("keep the ranges of %s: %w", params.Ghsa, err)
			}
		}

		return nil
	})
}
