package catchup

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/mrz1836/nilbox/internal/uierr"
)

// outOfTime is what a clone's row says when CatchUp's time ran out before its fetch ended.
const outOfTime = "There wasn't time to fetch this clone. Read the clones again to go on."

// behind is a branch of a clone's that isn't where GitHub says it is.
type behind struct {
	dir    string
	branch string
}

// CatchUp brings clones up to date with GitHub: it asks GitHub where each one's default
// branch, and its Base, are now, in one query for them all, and fetches those whose copy is
// at another commit, fetchParallel at a time, touching no clone that is level. fetching
// hears how many of the fetches have ended, of how many, one call at a time, 0 first; it
// hears nothing when every clone is level. It never pulls: this is a read's look, not a
// merge.
//
// It returns why a clone couldn't be brought up to date, by its folder, leaving out those
// that are, and fails when GitHub couldn't be asked, fetching nothing. Once ctx ends, the
// clones left say so.
func (s *Service) CatchUp(ctx context.Context, clones []Clone, fetching func(done, total int)) (map[string]string, error) {
	if s.github == nil {
		return nil, errNoGitHub
	}

	asks := make([]Ask, 0, len(clones))
	for _, c := range clones {
		asks = append(asks, Ask{Repo: c.Repo, Branch: c.Base})
	}

	heads, err := s.github.BranchHeads(ctx, asks)
	if err != nil {
		return nil, fmt.Errorf("ask GitHub where the clones' branches are: %w", err)
	}

	problems := map[string]string{}
	stale := make([][]behind, len(clones))

	for _, c := range clones {
		if _, ok := heads[c.Repo.Key()]; !ok {
			problems[c.Dir] = "GitHub couldn't find " + c.Repo.String() + ", or won't show it to this account, so this " +
				"clone wasn't checked for newer commits."
		}
	}

	each(clones, originParallel, func(i int, c Clone) {
		stale[i] = s.behindOf(ctx, c, heads[c.Repo.Key()])
	})

	todo := []behind{}
	for _, b := range stale {
		todo = append(todo, b...)
	}

	if len(todo) == 0 {
		return problems, nil
	}

	s.fetchAll(ctx, todo, problems, fetching)

	return problems, nil
}

// behindOf returns the branches of the clone c that aren't at the commits heads names: its
// default branch, and its Base when GitHub has that branch. A copy that can't be read
// counts as behind, for the fetch to say why.
func (s *Service) behindOf(ctx context.Context, c Clone, heads Heads) []behind {
	var out []behind

	add := func(branch, want string) {
		if branch == "" || want == "" {
			return
		}

		if have, err := s.git.TrackingCommit(ctx, c.Dir, branch); err != nil || have != want {
			out = append(out, behind{dir: c.Dir, branch: branch})
		}
	}

	add(heads.Default, heads.DefaultOID)

	if c.Base != heads.Default {
		add(c.Base, heads.BranchOID)
	}

	return out
}

// fetchAll fetches each of todo, fetchParallel at a time, telling fetching as each ends,
// and notes in problems why one failed. Two branches of one clone wait for each other on
// its lock.
func (s *Service) fetchAll(ctx context.Context, todo []behind, problems map[string]string,
	fetching func(done, total int),
) {
	var mu sync.Mutex

	done := 0

	if fetching != nil {
		fetching(0, len(todo))
	}

	each(todo, fetchParallel, func(_ int, b behind) {
		err := ctx.Err()
		if err == nil {
			err = s.fetcher.Fetch(ctx, b.dir, b.branch)
		}

		mu.Lock()
		defer mu.Unlock()

		switch {
		case err == nil:
		case ctx.Err() != nil && errors.Is(err, ctx.Err()):
			problems[b.dir] = outOfTime
		default:
			problems[b.dir] = uierr.Message(err)

			s.logger.WarnContext(ctx, "couldn't fetch a clone that is behind GitHub", "error", err)
		}

		done++

		if fetching != nil {
			fetching(done, len(todo))
		}
	})
}
