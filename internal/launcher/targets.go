package launcher

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// maxRepoTargets is the most repositories one ResolveRepos resolves.
const maxRepoTargets = 500

// ErrTooManyRepos is returned for a ResolveRepos of more than maxRepoTargets repositories.
var ErrTooManyRepos = errors.New("too many repositories at once")

// RepoTargetsRequest asks how several repositories' launches would go with one prompt and
// agent, as the Security tab's Fix dialog launches each repository it ticks: Repos, each
// "owner/name"; PromptID, the prompt for repositories or for security alerts; and Agent,
// agent.Inherit to keep each repository's own. No profile is ever chosen for them: each
// repository's launch lands on the profile its own launch defaults resolve to.
type RepoTargetsRequest struct {
	Repos    []string `json:"repos"`
	PromptID int64    `json:"promptId"`
	Agent    agent.ID `json:"agent"`
}

// RepoTarget is one repository's launch as ResolveRepos works it out, before any clone or
// launch: where its clone is, or where CloneRepo would make one, and what its own launch
// settings resolve to with the request's prompt and agent. Every field is a plain value.
type RepoTarget struct {
	// Repo is the repository, "owner/name", as the request named it.
	Repo string `json:"repo"`

	// Clone is its clone in the repository locations (Cloned, and Dir with ~ for home), or,
	// for one with none, where CloneRepo would make it (Dir, Taken, and Where).
	Clone CloneTarget `json:"clone"`

	// Resolution is what its launch resolves to, each setting with where it came from: its
	// agent and profile (Profile.Value, Profile.Source) above all, as its own launch
	// defaults choose them; nil when it can't resolve, which Problem says.
	Resolution *Resolution `json:"resolution"`

	// Problem says, in a sentence for the window, why its launch can't go ahead as things
	// stand: a name that isn't a repository's, one GitHub takes no push to, a prompt that
	// can't launch it; "" for none.
	Problem string `json:"problem"`
}

// ResolveRepos works out, for each of the request's repositories, where its launch would
// start and on what settings, as ResolveRepo does one's but for its clone, which may not be
// made yet: its clone in the repository locations, or where CloneRepo would make one, and
// its own launch settings with the request's prompt and agent, its profile its own. It
// lists the clones once for them all, runs only the clones' read-only remote lookups, and
// writes nothing. A repository that can't launch, or what can't be read of one (where its
// clone would go, what the inbox stored of it), says why on its own target; the call fails
// only when what every launch reads (the settings, the prompts, the profiles, the launch
// defaults, the clones) can't be read, and for more than 500 repositories.
func (s *Service) ResolveRepos(ctx context.Context, req RepoTargetsRequest) ([]RepoTarget, error) {
	if len(req.Repos) > maxRepoTargets {
		return nil, uierr.New(fmt.Sprintf("That's more than %d repositories at once.", maxRepoTargets),
			fmt.Errorf("%w: %d", ErrTooManyRepos, len(req.Repos)))
	}

	w, err := s.loadWorld(ctx)
	if err != nil {
		return nil, err
	}

	roots, err := w.settings.roots(s.home, s.reader)
	if err != nil {
		return nil, err
	}

	names := make([]repo.Name, 0, len(req.Repos))

	for _, full := range req.Repos {
		if name, parseErr := repo.Parse(full); parseErr == nil {
			names = append(names, name)
		}
	}

	clones, err := localrepos.Resolver{Roots: roots, Home: s.home, Git: s.git}.ResolveEach(ctx, names)
	if err != nil {
		return nil, err
	}

	out := make([]RepoTarget, 0, len(req.Repos))

	for _, full := range req.Repos {
		out = append(out, s.repoTarget(ctx, w, roots, clones, full, req))
	}

	return out, nil
}

// repoTarget is the repository full's target: its clone among clones, or where a new one
// would go under roots, and its launch resolved against w, or why it can't be.
func (s *Service) repoTarget(ctx context.Context, w world, roots localrepos.Roots, clones map[string]localrepos.Match,
	full string, req RepoTargetsRequest,
) RepoTarget {
	target := RepoTarget{Repo: full, Clone: CloneTarget{Repo: full}}

	name, problem := targetName(full)
	if problem != "" {
		target.Problem = problem

		return target
	}

	var err error

	// What can't be read of one repository, where its clone would go or what the inbox
	// stored of it, is that repository's problem alone.
	if target.Clone, err = cloneTargetOf(name, clones, roots, s.home); err != nil {
		target.Clone, target.Problem = CloneTarget{Repo: full}, uierr.Message(err)

		return target
	}

	facts, err := s.storedRepo(ctx, name)
	if err != nil {
		target.Problem = uierr.Message(err)

		return target
	}

	if err = repoAllows(name, facts); err != nil {
		target.Problem = uierr.Message(err)

		return target
	}

	res, _, _, err := resolve(w, subject{repo: name, trusted: true, repository: true},
		LaunchRequest{Agent: req.Agent, PromptID: req.PromptID})
	if err != nil {
		target.Problem = uierr.Message(err)

		return target
	}

	target.Resolution = &res

	return target
}

// targetName reads full as a repository's name, or says, in a sentence for the window, why
// it isn't one.
func targetName(full string) (repo.Name, string) {
	name, err := repo.Parse(full)
	if err != nil {
		return repo.Name{}, fmt.Sprintf("%q isn't a GitHub repository's name.", full)
	}

	return name, ""
}

// cloneTargetOf is name's clone among clones, with ~ for home, or, for one with none, where
// CloneRepo would make it: <clone root>/<name>, taken when anything is there already.
func cloneTargetOf(name repo.Name, clones map[string]localrepos.Match, roots localrepos.Roots, home string,
) (CloneTarget, error) {
	t := CloneTarget{Repo: name.String()}

	if match, ok := clones[name.Key()]; ok {
		t.Cloned, t.Dir = true, paths.Tilde(match.Repo.Path, home)

		return t, nil
	}

	dir := filepath.Join(roots.Primary(), name.Repo)
	t.Dir, t.Where = paths.Tilde(dir, home), roots.Where(home)

	taken, err := exists(dir)
	if err != nil {
		return CloneTarget{}, err
	}

	t.Taken = taken

	return t, nil
}
