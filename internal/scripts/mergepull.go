package scripts

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// untrackedCode is git's status of a file it doesn't track, which a fast-forward leaves
// alone: git itself refuses one that would write over it.
const untrackedCode = "??"

var (
	// ErrHeld is matched by the error of a pull after a merge that wasn't made because of
	// how the clone is now: its words say why, for the user.
	ErrHeld = errors.New("the clone was left as it is")

	// ErrElsewhere is returned for a clone that isn't on the branch merged into, which has
	// nothing to pull.
	ErrElsewhere = errors.New("the clone is on another branch")
)

// MergePulls pulls a clone once a pull request merged into the branch it is on, as the user
// would after a merge, with no click: Repo scripts' own pull, fast-forward only, as a run
// of its own on the Runs page. No one is watching it start, so it holds back wherever the
// click wouldn't be certain to be welcome (Pull). It is its own type, not a method of the
// Service, which the window binds, and it follows its own setting, which its caller reads,
// rather than the Scripts integration's switch.
type MergePulls struct {
	s *Service
}

// NewMergePulls returns the MergePulls of s's clones.
func NewMergePulls(s *Service) MergePulls {
	return MergePulls{s: s}
}

// Pull pulls origin's branch into the clone at dir, an absolute folder, after the pull
// request number merged into it (0 when that isn't known), and returns once the pull has
// ended and let go of the clone. A clone that doesn't follow branch where it is checked out
// is ErrElsewhere. One a pull would be in the way in is ErrHeld, saying why: git in the
// middle of something there, commits of its own, a tracked file changed, or someone working
// in it (Config.Working), or no way to tell. Anything else that keeps it from being pulled,
// another job using the clone among them, is that error; a pull that ran and failed is one
// with the run's summary.
func (p MergePulls) Pull(ctx context.Context, dir, branch string, number int) error {
	s := p.s
	if s.runs == nil || s.branchGit == nil {
		return ErrNotSetUp
	}

	c, err := s.cloneAt(ctx, paths.Tilde(dir, s.home))
	if err != nil {
		return err
	}

	local, err := s.mayPull(ctx, c, branch)
	if err != nil {
		return err
	}

	spec := s.pullSpec(c, local)
	spec.Title += afterMerge(number)

	return s.pullAndWait(ctx, c, spec)
}

// pullAndWait starts spec, a pull of c, and returns once it has let go of the clone, with
// its summary as the error when it failed.
func (s *Service) pullAndWait(ctx context.Context, c clone, spec scriptrun.Spec) error {
	end := make(chan scriptrun.Outcome, 1)
	spec.Recorded = func(_ context.Context, _ int64, out scriptrun.Outcome) { end <- out }

	released := make(chan struct{})
	told := spec.Released
	spec.Released = func(id int64) {
		defer close(released)

		told(id)
	}

	if _, err := s.startPull(ctx, c, spec); err != nil {
		return err
	}

	select {
	case <-released:
	case <-ctx.Done():
		return ctx.Err()
	}

	select {
	case out := <-end:
		if out.Status == scriptrun.StatusSucceeded {
			return nil
		}

		return cantPull(textutil.EndSentence(out.Summary), nil)
	default:
		return cantPull("The pull's end couldn't be recorded.", nil)
	}
}

// afterMerge ends a pull's title with the merge it follows.
func afterMerge(number int) string {
	if number <= 0 {
		return " after a merge"
	}

	return fmt.Sprintf(" after #%d merged", number)
}

// mayPull returns the branch the clone c is on when a pull after a merge into origin's
// branch may run there unasked, or why not, as Pull says. It reads the clone alone, asking
// origin nothing; the pull's own Before reads its branch again under the clone's lock.
func (s *Service) mayPull(ctx context.Context, c clone, branch string) (string, error) {
	f, stop, why := s.readBranch(ctx, c.dir)

	switch {
	case stop == BranchDetached || stop == BranchNoUpstream || (f.upstream != "" && f.upstream != branch):
		return "", ErrElsewhere
	case stop != "":
		return "", held(why, nil)
	}

	if err := s.ownCommits(ctx, c, f); err != nil {
		return "", err
	}

	if err := s.uncommitted(ctx, c); err != nil {
		return "", err
	}

	return f.branch, s.someoneWorking(ctx, c)
}

// uncommitted holds back a clone with a tracked file changed. A file git doesn't track is
// left alone by a fast-forward, which git refuses when it would write over one.
func (s *Service) uncommitted(ctx context.Context, c clone) error {
	changes, err := s.branchGit.Changes(ctx, c.dir)
	if err != nil {
		return held(gitNote("Couldn't tell whether the clone has uncommitted changes", err), err)
	}

	for _, change := range changes {
		if change.Code != untrackedCode {
			return held("The clone has uncommitted changes.", nil)
		}
	}

	return nil
}

// someoneWorking holds back a clone someone works in (Config.Working), or where that can't
// be told.
func (s *Service) someoneWorking(ctx context.Context, c clone) error {
	if s.working == nil {
		return nil
	}

	who, err := s.working(ctx, c.dir)

	switch {
	case err != nil:
		return held("Couldn't tell whether an agent is working in the clone.", err)
	case who != "":
		return held(textutil.Sentence(who), nil)
	}

	return nil
}

// ownCommits holds back a clone whose branch has commits origin's, as the clone last
// fetched it, doesn't: a fast-forward would fail there.
func (s *Service) ownCommits(ctx context.Context, c clone, f branchFacts) error {
	tracking, err := s.branchGit.TrackingBranch(ctx, c.dir, f.upstream)
	if err != nil {
		return held(gitNote("Couldn't read origin/"+f.upstream, err), err)
	}

	if f.local == "" || tracking == "" || f.local == tracking {
		return nil
	}

	merged, err := s.branchGit.IsAncestor(ctx, c.dir, f.local, tracking)

	switch {
	case err != nil:
		return held(gitNote("Couldn't compare "+f.branch+" with origin's", err), err)
	case !merged:
		return held(f.branch+" has commits that aren't on origin/"+f.upstream+".", nil)
	}

	return nil
}

// held is why a clone was left as it is after a merge, a sentence for the user.
func held(why string, err error) error {
	if err == nil {
		return uierr.New(why, ErrHeld)
	}

	return uierr.New(why, fmt.Errorf("%w: %w", ErrHeld, err))
}

// ForgetOrigin forgets what s keeps of origin's branches for the clone at dir, an absolute
// folder, once something else fetched them, so the next BranchStatus asks origin rather
// than answer from before. It is a function, not a method, so the window never reaches it.
func ForgetOrigin(s *Service, dir string) {
	s.forgetHeads(dir)
}
