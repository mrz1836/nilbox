package scripts

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/clonelock"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var errNoProcesses = errors.New("fake: the processes can't be listed")

// afterMerged pulls the rig's clone as after pull request 146 merged into branch.
func (g *gitRig) afterMerged(branch string) error {
	g.t.Helper()

	return NewMergePulls(g.branch).Pull(g.t.Context(), g.dir, branch, 146)
}

// noRuns checks that nothing ran in the rig's clone.
func (g *gitRig) noRuns() {
	g.t.Helper()

	runs, err := g.runs.Runs(g.t.Context(), scriptrun.Filter{})
	require.NoError(g.t, err)
	assert.Empty(g.t, runs, "nothing ran")
	assert.Equal(g.t, g.first, g.head(g.dir))
}

func TestAPullAfterAMergeBringsTheCloneLevel(t *testing.T) {
	t.Parallel()

	g, merged := newBehindGitRig(t, "two.txt")
	testutil.WriteFile(t, filepath.Join(g.dir, "notes.txt"), "mine, untracked\n")

	pulled := []string{}
	g.branch.pulledClone = func(dir string) {
		_, busy := g.locks.Holder(dir)
		assert.False(t, busy, "told once the pull has let go of the clone")

		pulled = append(pulled, dir)
	}

	require.NoError(t, g.afterMerged("main"))
	assert.Equal(t, merged, g.head(g.dir))
	assert.Equal(t, merged, g.ref(g.dir, "refs/remotes/origin/main"), "origin's branch with it")
	assert.FileExists(t, filepath.Join(g.dir, "notes.txt"), "an untracked file holds nothing back, and stays")
	assert.Equal(t, []string{g.dir}, pulled)

	runs, err := g.runs.Runs(t.Context(), scriptrun.Filter{})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "Pull main after #146 merged", runs[0].Title, "the Runs page says why it ran")
	assert.Equal(t, scriptrun.KindPull, runs[0].Kind)
	assert.Equal(t, " after a merge", afterMerge(0))
}

func TestAPullAfterAMergeLeavesACloneItWouldBeInTheWayIn(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		change func(t *testing.T, g *gitRig)
		want   string
	}{
		"a tracked file changed": {
			change: func(t *testing.T, g *gitRig) {
				t.Helper()
				testutil.RunGit(t, g.dir, "rm", "-r", "-q", "--cached", ".")
			},
			want: "The clone has uncommitted changes.",
		},
		"an agent working there": {
			change: func(_ *testing.T, g *gitRig) {
				g.branch.working = func(context.Context, string) (string, error) {
					return "Claude is running in the clone", nil
				}
			},
			want: "Claude is running in the clone.",
		},
		"no telling who works there": {
			change: func(_ *testing.T, g *gitRig) {
				g.branch.working = func(context.Context, string) (string, error) { return "", errNoProcesses }
			},
			want: "Couldn't tell whether an agent is working in the clone.",
		},
		"a merge under way": {
			change: func(t *testing.T, g *gitRig) {
				t.Helper()
				testutil.WriteFile(t, filepath.Join(g.dir, ".git", "MERGE_HEAD"), g.first+"\n")
			},
			want: "git is merging here. Finish or abort that before pulling.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, _ := newBehindGitRig(t, "two.txt")
			tt.change(t, g)

			err := g.afterMerged("main")
			require.ErrorIs(t, err, ErrHeld)
			assert.Equal(t, tt.want, uierr.Message(err))
			g.noRuns()
		})
	}
}

func TestAPullAfterAMergeLeavesCommitsOfTheUsersOwn(t *testing.T) {
	t.Parallel()

	g, _ := newBehindGitRig(t, "theirs.txt")
	mine := g.commit(g.dir, "mine.txt")

	err := g.afterMerged("main")
	require.ErrorIs(t, err, ErrHeld)
	assert.Equal(t, "main has commits that aren't on origin/main.", uierr.Message(err))
	assert.Equal(t, mine, g.head(g.dir))
}

func TestAPullAfterAMergeIsOnlyOfTheBranchMergedInto(t *testing.T) {
	t.Parallel()

	g, _ := newBehindGitRig(t, "two.txt")
	require.ErrorIs(t, g.afterMerged("develop"), ErrElsewhere, "merged into another branch")

	testutil.RunGit(t, g.dir, "switch", "-q", "-c", "feature")
	require.ErrorIs(t, g.afterMerged("main"), ErrElsewhere, "a branch that follows none on origin")

	testutil.RunGit(t, g.dir, "switch", "-q", "--detach")
	require.ErrorIs(t, g.afterMerged("main"), ErrElsewhere, "no branch at all")
	g.noRuns()
}

func TestAPullAfterAMergeNamesTheJobUsingTheClone(t *testing.T) {
	t.Parallel()

	g, _ := newBehindGitRig(t, "two.txt")

	release, _, ok := g.locks.TryLock(g.dir, clonelock.Holder{Kind: clonelock.KindRelease, Repo: "acme-org/api"})
	require.True(t, ok)

	defer release()

	err := g.afterMerged("main")
	require.ErrorIs(t, err, clonelock.ErrBusy)
	assert.Equal(t, "A release is using acme-org/api right now.", uierr.Message(err))
	g.noRuns()
}

func TestPullBranchPullsTheBranchNamed(t *testing.T) {
	t.Parallel()

	g, merged := newBehindGitRig(t, "two.txt")

	_, err := g.branch.PullBranch(t.Context(), g.shown(g.dir), "--force")
	require.ErrorIs(t, err, ErrInvalidRequest)

	_, err = g.branch.PullBranch(t.Context(), g.shown(g.dir), "develop")
	require.ErrorIs(t, err, ErrCantPull)
	assert.Contains(t, uierr.Message(err), "develop is no longer checked out here", "the clone moved since its row was read")

	id, err := g.branch.PullBranch(t.Context(), g.shown(g.dir), "main")
	require.NoError(t, err, "with no status read first")
	assert.Equal(t, scriptrun.StatusSucceeded, g.ended(id).Status)
	assert.Equal(t, merged, g.head(g.dir))
}

func TestForgetOriginAsksAgain(t *testing.T) {
	t.Parallel()

	g := newGitRig(t)
	require.Equal(t, BranchUpToDate, g.status(false).State)
	g.pushed("two.txt")
	require.Equal(t, BranchUpToDate, g.status(false).State, "origin's answer is kept")

	ForgetOrigin(g.branch, g.dir)
	assert.Equal(t, BranchBehind, g.status(false).State)
}
