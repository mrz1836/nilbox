package secalerts

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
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
// the rules, and whether the clones were listed whole. Clones that couldn't be listed
// leave a set of the pinned repositories alone, listed in part, so the clones followed
// before are kept, and the listing's failure in listErr; rules that couldn't be read fail
// it, since without them a muted repository would be read.
func (s *Service) readSet(ctx context.Context) (set []member, rules reporules.Rules, complete bool, listErr, err error) {
	rules, err = s.repos.RepoRules(ctx)
	if err != nil {
		return nil, reporules.Rules{}, false, nil, fmt.Errorf("read the pinned and muted repositories: %w", err)
	}

	clones, err := s.repos.Clones(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, reporules.Rules{}, false, nil, ctx.Err()
		}

		listErr, clones = fmt.Errorf("list the clones: %w", err), Clones{}
	} else {
		s.keepDirs(clones.Dirs)
	}

	return repoSet(clones.Repos, rules), rules, clones.Complete, listErr, nil
}

// keepDirs keeps dirs as where each clone is, which the next view is built from (s.gen)
// when they changed.
func (s *Service) keepDirs(dirs map[string]CloneDir) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !maps.Equal(s.dirs, dirs) {
		s.gen++
	}

	s.dirs = dirs
}

// resync follows a change of the pinned and muted repositories at once, asking GitHub
// nothing: the repositories a mute leaves out, and the pinned one unpinned, stop showing,
// and a repository newly pinned is followed, read by the next sweep. The clones are those
// the sweeps found, so a clone unmuted comes back with the next sweep. It tells the window.
func (s *Service) resync(ctx context.Context) error {
	s.swap.RLock()
	defer s.swap.RUnlock()

	return s.syncNow(ctx, false)
}

// relist follows a clone the user just made, at once, asking GitHub nothing: it lists the
// clones again, as a sweep does, so a pinned repository cloned on the user's click shows
// as cloned, and a clone of one not followed is followed, read by the next sweep. It tells
// the window.
func (s *Service) relist(ctx context.Context) error {
	s.swap.RLock()
	defer s.swap.RUnlock()

	return s.syncNow(ctx, true)
}

// syncNow syncs the set the sweeps read, from the rules and the clones the sweeps found,
// or, with listed, the clones listed again; once no sweep runs, and while the switch is
// on. It tells the window.
func (s *Service) syncNow(ctx context.Context, listed bool) error {
	select {
	case s.running <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	defer func() { <-s.running }()

	cfg, err := s.settings.Security(ctx)
	if err != nil || !cfg.Enabled {
		return err
	}

	if listed {
		return s.syncListed(ctx)
	}

	rules, err := s.repos.RepoRules(ctx)
	if err != nil {
		return fmt.Errorf("read the pinned and muted repositories: %w", err)
	}

	caps, err := s.listCaps(ctx)
	if err != nil {
		return err
	}

	if _, err = s.syncSet(ctx, repoSet(followedClones(caps), rules), rules, true); err != nil {
		return err
	}

	s.tell(ctx, tally{})

	return nil
}

// syncListed syncs the set the sweeps read with the clones listed again, and tells the
// window. Clones that can't be listed change nothing: the next sweep lists them.
func (s *Service) syncListed(ctx context.Context) error {
	set, rules, complete, listErr, err := s.readSet(ctx)
	if err != nil {
		return err
	}

	if listErr != nil {
		return listErr
	}

	if _, err = s.syncSet(ctx, set, rules, complete); err != nil {
		return err
	}

	s.tell(ctx, tally{})

	return nil
}

// followedClones returns the repositories of caps the sweeps found among the clones.
func followedClones(caps map[capKey]capRow) []repo.Name {
	out := []repo.Name{}

	for key, c := range caps {
		if c.cloned && key.list == ListDependabot {
			out = append(out, c.repo)
		}
	}

	return out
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
