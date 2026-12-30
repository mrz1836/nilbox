package launcher

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A fix of a failed workflow run is a repository's launch whose prompt is one for failed runs
// (prompts.Prompt.FailedRun): the request names the run it fixes (RepoLaunchRequest.Run), as
// the dialog that shows it was given it, which the launcher reads through its RunReader, so
// the prompt is filled in with the run's values beside the repository's. It is planned as any
// repository's launch is, with these differences:
//
//   - its worktree starts from the run's own branch, and its pull request opens against it,
//     when that is a branch of the repository's other than the default one; a run on the
//     default branch, on a tag, or on a branch gone since starts where the repository's
//     launches do;
//   - its task, the base of its worktree's name, is run-<slug>-<YYYYMMDD> (prompts.RunTask);
//   - its session is titled with what failed, as in "CI failed on main", and its URL is the
//     run's page, so the run's notification finds the session that fixes it.
//
// Every one of ResolveRepo, PreviewRepo, and LaunchRepo refuses, in words the window shows, a
// prompt for failed runs with no run named, a run named with any other prompt, a run the app
// no longer remembers, one on another repository than the launch's, and one on a fork's branch,
// which nothing here can push to and whose code an outsider may have written.

var (
	// ErrNoRun is returned for a repository's launch with a prompt for failed workflow runs
	// that names no run to fix, or names one with any other prompt.
	ErrNoRun = errors.New("a prompt for failed workflow runs needs the run it fixes")

	// ErrRunGone is returned for a launch naming a failed run the app doesn't remember.
	ErrRunGone = errors.New("the failed workflow run isn't known")

	// ErrRunElsewhere is returned for a launch naming a failed run on another repository than
	// the launch's.
	ErrRunElsewhere = errors.New("the failed workflow run is on another repository")

	// ErrForkRun is returned for a launch naming a failed run on a fork's branch.
	ErrForkRun = errors.New("the failed workflow run is on a fork's branch")
)

// RunReader reads a failed workflow run the window was shown, which a repository's launch
// with a prompt for failed runs fills its prompt in for. The app adapts the failed runs'
// service to it, so the launcher never imports it.
type RunReader interface {
	// FailedRun returns the run with key, and false for one the app doesn't remember. It
	// asks GitHub nothing.
	FailedRun(ctx context.Context, key string) (FailedRun, bool, error)
}

// FailedRun is a failed workflow run as a repository's launch reads it. Every field is a
// plain value.
type FailedRun struct {
	// Repo is the repository it ran in, and Fork the one its branch is in, "owner/name", when
	// that is a fork, else "".
	Repo repo.Name
	Fork string

	// Run is what a prompt for failed runs is filled in with.
	Run prompts.Run

	// Title says what failed, as in "CI failed on main", which titles the fix's session.
	Title string

	// From is the branch a fix starts from and opens its pull request against, or "" for the
	// branch the repository's launches start from.
	From string
}

// fixOf returns what req's launch on the repository name with prompt fixes: a failed run, for
// a prompt for those or a request that names one (launchRun), else what launchFix says.
func (s *Service) fixOf(ctx context.Context, req RepoLaunchRequest, name repo.Name, prompt prompts.Prompt,
) (repoFix, error) {
	if !prompt.FailedRun && req.Run == "" {
		return s.launchFix(ctx, req, name, prompt)
	}

	run, err := s.launchRun(ctx, req.Run, name, prompt)

	return repoFix{run: run}, err
}

// launchRun returns the failed run key, for a launch on the repository name with prompt,
// refusing, in words the window shows, what the top of the file lists.
func (s *Service) launchRun(ctx context.Context, key string, name repo.Name, prompt prompts.Prompt) (*FailedRun, error) {
	switch {
	case key == "":
		return nil, uierr.New(fmt.Sprintf("“%s” fixes a failed workflow run: launch it from the run's notification.",
			prompt.Nickname), fmt.Errorf("%w: %q", ErrNoRun, prompt.Nickname))
	case !prompt.FailedRun:
		return nil, uierr.New(fmt.Sprintf("“%s” isn't a prompt for failed workflow runs. Pick one that is to fix this run.",
			prompt.Nickname), fmt.Errorf("%w: %q isn't for one", ErrNoRun, prompt.Nickname))
	}

	var (
		run   FailedRun
		found bool
		err   error
	)

	if s.runReader != nil {
		if run, found, err = s.runReader.FailedRun(ctx, key); err != nil {
			return nil, fmt.Errorf("read the failed run %s: %w", key, err)
		}
	}

	switch {
	case !found:
		return nil, uierr.New("That failed run isn't at hand any more. Close this and open it from its notification again.",
			fmt.Errorf("%w: %s", ErrRunGone, key))
	case run.Repo.Key() != name.Key():
		return nil, uierr.New(fmt.Sprintf("That run is on %s, not %s.", run.Repo, name),
			fmt.Errorf("%w: %s is on %s", ErrRunElsewhere, key, run.Repo))
	case run.Fork != "":
		return nil, uierr.New(fmt.Sprintf("That run is on a branch of %s, a fork, so it can't be fixed from here. Fix it "+
			"from its pull request.", run.Fork), fmt.Errorf("%w: %s is on %s", ErrForkRun, key, run.Fork))
	default:
		return &run, nil
	}
}

// forRun is p planned for the failed run it fixes: named for it, and starting where it asks.
func (p planned) forRun(run *FailedRun, day string) planned {
	p.run, p.from, p.task = run, run.From, prompts.RunTask(run.Run.Workflow, run.Run.Ref, day)
	p.row.Title, p.row.URL = run.Title, run.Run.URL

	return p
}
