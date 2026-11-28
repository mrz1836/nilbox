package secalerts

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
)

// member is one repository the sweep reads, and whether it is among the user's clones.
type member struct {
	name   repo.Name
	cloned bool
}

// repoSet works out the repositories the sweep reads from clones and rules: every clone,
// and every pinned repository (a pinned org is never a whole org's worth), less every
// muted one, a repository's own rule over its org's. Each is in once, by its key, cloned
// when any clone is of it, in order of its name ignoring case.
func repoSet(clones []repo.Name, rules reporules.Rules) []member {
	byKey := map[string]member{}

	for _, name := range clones {
		if name.Valid() {
			byKey[name.Key()] = member{name: name, cloned: true}
		}
	}

	for _, name := range pinnedRepos(rules) {
		if _, ok := byKey[name.Key()]; !ok {
			byKey[name.Key()] = member{name: name}
		}
	}

	out := make([]member, 0, len(byKey))

	for _, m := range byKey {
		if !rules.IsMuted(m.name) {
			out = append(out, m)
		}
	}

	slices.SortFunc(out, func(a, b member) int { return strings.Compare(a.name.Key(), b.name.Key()) })

	return out
}

// pinnedRepos returns the repositories rules pins by name, an org pinned left out.
func pinnedRepos(rules reporules.Rules) []repo.Name {
	out := make([]repo.Name, 0, len(rules.Pinned))

	for _, target := range rules.Pinned {
		if name, err := reporules.ParseTarget(target); err == nil && name.Repo != "" {
			out = append(out, name)
		}
	}

	return out
}

// readSet reads the clones and the rules, and returns the repositories the sweep reads,
// the rules, and whether the clones were listed whole.
func (s *Service) readSet(ctx context.Context) ([]member, reporules.Rules, bool, error) {
	clones, err := s.repos.Clones(ctx)
	if err != nil {
		return nil, reporules.Rules{}, false, fmt.Errorf("list the clones: %w", err)
	}

	rules, err := s.repos.RepoRules(ctx)
	if err != nil {
		return nil, reporules.Rules{}, false, fmt.Errorf("read the pinned and muted repositories: %w", err)
	}

	return repoSet(clones.Repos, rules), rules, clones.Complete, nil
}

// syncSet gives each repository of set its row for every list, and takes the rows of a
// repository that left it away, so its alerts stop showing; and returns every row. With
// the clones listed in part (complete false), a clone that may be in a location that
// wasn't read keeps its rows, unless it is muted now.
func (s *Service) syncSet(ctx context.Context, set []member, rules reporules.Rules, complete bool) (map[capKey]capRow, error) {
	var caps map[capKey]capRow

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if err := follow(ctx, q, set); err != nil {
			return err
		}

		was, err := listCaps(ctx, q)
		if err != nil {
			return err
		}

		in := make(map[string]bool, len(set))
		for _, m := range set {
			in[m.name.Key()] = true
		}

		kept := func(c capRow) bool {
			return in[c.repo.Key()] || (!complete && c.cloned && !rules.IsMuted(c.repo))
		}

		caps, err = unfollow(ctx, q, was, kept)

		return err
	})

	return caps, err
}

// follow gives each repository of set its row for every list, through q.
func follow(ctx context.Context, q *queries.Queries, set []member) error {
	for _, m := range set {
		for _, l := range Lists() {
			err := q.EnsureCap(ctx, queries.EnsureCapParams{
				RepoOwner: m.name.Owner, RepoName: m.name.Repo, List: string(l), Cloned: m.cloned,
			})
			if err != nil {
				return fmt.Errorf("follow %s: %w", m.name, err)
			}
		}
	}

	return nil
}

// unfollow takes away, through q, the rows of caps of every repository kept says no longer
// stays, and returns the rows left.
func unfollow(
	ctx context.Context, q *queries.Queries, caps map[capKey]capRow, kept func(capRow) bool,
) (map[capKey]capRow, error) {
	out := make(map[capKey]capRow, len(caps))
	gone := map[string]repo.Name{}

	for key, c := range caps {
		if kept(c) {
			out[key] = c
		} else {
			gone[key.repo] = c.repo
		}
	}

	for _, name := range gone {
		if err := q.DeleteRepoCaps(ctx, queries.DeleteRepoCapsParams{RepoOwner: name.Owner, RepoName: name.Repo}); err != nil {
			return nil, fmt.Errorf("stop following %s: %w", name, err)
		}
	}

	return out, nil
}
