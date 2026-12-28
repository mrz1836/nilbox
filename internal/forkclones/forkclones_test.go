package forkclones

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/clonelock"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The tests' private fork, and the public repository its advisory is for.
const (
	testClone = "example-repo-ghsa-2c3f-4g5h-6j7m"
	testFork  = "acme-org/" + testClone
	testRepo  = "acme-org/example-repo"
)

var (
	errFinder = errors.New("the fake Finder failed")
	errKilled = errors.New("signal: killed")
)

// world is a projects folder with a clone of the private fork, the worktree the app made for
// its pull request beside it, and a clone of the public repository, over fakes that say the
// advisory is published, its fix merged, and nothing runs.
type world struct {
	home, projects  string
	clone, worktree string

	// base is the commit the fork was made from, and fix the pull request's.
	base, fix string

	standing Standing
	stErr    error

	// landed are the commits the public branch holds, landedErr fails asking, and asked
	// counts it.
	landed    map[string]bool
	landedErr error
	asked     []string

	running []procs.Process
	procErr error

	mu       sync.Mutex
	trashed  []string
	trashErr map[string]error

	locks *clonelock.Set
	svc   *Service
}

func (w *world) Roots(context.Context) (localrepos.Roots, error) {
	return localrepos.NewRoots(w.projects, nil, w.home)
}

func (w *world) Standing(context.Context, repo.Name, bool) (Standing, error) {
	return w.standing, w.stErr
}

func (w *world) Landed(_ context.Context, r repo.Name, oid string) (bool, error) {
	w.asked = append(w.asked, r.String()+"@"+oid)

	return w.landed[oid], w.landedErr
}

func (w *world) Processes(context.Context) ([]procs.Process, error) { return w.running, w.procErr }

// trash records path, and moves it out of the way as Finder would.
func (w *world) trash(_ context.Context, path, _ string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := w.trashErr[path]; err != nil {
		return err
	}

	w.trashed = append(w.trashed, path)

	return os.Rename(path, filepath.Join(w.home, ".Trash", filepath.Base(filepath.Dir(path))+"-"+filepath.Base(path)))
}

func newWorld(t *testing.T) *world {
	t.Helper()

	home := testutil.RealTempDir(t)
	w := &world{
		home: home, projects: filepath.Join(home, "projects"), landed: map[string]bool{}, trashErr: map[string]error{},
		locks: &clonelock.Set{},
	}
	w.clone = filepath.Join(w.projects, testClone)
	w.worktree = filepath.Join(w.projects, "."+brand.Slug, "worktrees", testClone, "pr-1")

	require.NoError(t, os.MkdirAll(filepath.Join(home, ".Trash"), 0o700))
	testutil.InitRepo(t, w.clone)
	testutil.RunGit(t, w.clone, "remote", "add", "origin", "https://github.com/"+testFork+".git")
	w.base = commit(t, w.clone, "read.go")
	testutil.RunGit(t, w.clone, "update-ref", "refs/remotes/origin/main", w.base)
	testutil.RunGit(t, w.clone, "worktree", "add", "-q", "-b", "worktree-pr-1", w.worktree)
	w.fix = commit(t, w.worktree, "bound.go")
	testutil.RunGit(t, w.clone, "update-ref", "refs/remotes/origin/advisory-fix", w.fix)

	public := filepath.Join(w.projects, "example-repo")
	testutil.InitRepo(t, public)
	testutil.RunGit(t, public, "remote", "add", "origin", "https://github.com/"+testRepo+".git")

	w.landed[w.base] = true
	w.standing = Standing{State: "published", Over: true, Merged: []string{w.fix}}

	env := testutil.GitEnv(home)
	w.svc = NewService(Config{
		Locations: w, Advisories: w, Public: w, Remotes: execpath.Exec{Env: env},
		Git:   gitread.New(gitread.Config{Env: func() []string { return env }}),
		Procs: w, Locks: w.locks, Trash: w.trash, Home: home,
	})

	return w
}

// commit writes name in dir and commits it, and returns the commit.
func commit(t *testing.T, dir, name string) string {
	t.Helper()

	testutil.WriteFile(t, filepath.Join(dir, name), name+"\n")
	testutil.RunGit(t, dir, "add", name)
	testutil.RunGit(t, dir, "commit", "-q", "-m", "Add "+name)

	return strings.TrimSpace(testutil.RunGit(t, dir, "rev-parse", "HEAD"))
}

// judged is the one clone List finds.
func (w *world) judged(t *testing.T) Clone {
	t.Helper()

	list, err := w.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1)

	return list[0]
}

func TestFoundListsOnlyThePrivateForksClones(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	// A folder named like a fork that is a clone of the public repository, and one that is no
	// clone at all.
	impostor := filepath.Join(w.projects, "other-ghsa-8p9q-r2v3-w4x5")
	testutil.InitRepo(t, impostor)
	testutil.RunGit(t, impostor, "remote", "add", "origin", "https://github.com/"+testRepo+".git")
	require.NoError(t, os.MkdirAll(filepath.Join(w.projects, "third-ghsa-m7j6-h5g4-f3c2"), 0o700))

	got, err := w.svc.Found(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Clone{{
		Path: w.clone, DisplayPath: "~/projects/" + testClone, Fork: testFork, Repo: testRepo, GHSA: "GHSA-2c3f-4g5h-6j7m",
		State: "published", Over: true, Loses: []string{},
	}}, got)
	assert.Empty(t, w.asked, "GitHub is asked nothing")

	// Its worktree gone, it is still found, as the Worktrees page alone wouldn't list it.
	testutil.RunGit(t, w.clone, "worktree", "remove", w.worktree)

	got, err = w.svc.Found(t.Context())
	require.NoError(t, err)
	assert.Len(t, got, 1)
}

// stopping ends a read's context as git starts, and fails as a git that was killed does.
type stopping struct{ stop context.CancelFunc }

func (r stopping) Run(context.Context, string, ...string) ([]byte, []byte, error) {
	r.stop()

	return nil, nil, errKilled
}

func TestAReadThePageLeftIsNoFailureOfGits(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	ctx, stop := context.WithCancel(t.Context())
	w.svc.cfg.Remotes = stopping{stop: stop}

	_, err := w.svc.Found(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, errKilled)

	w.svc.cfg.Remotes = stopping{stop: func() {}}

	_, err = w.svc.Found(t.Context())
	require.ErrorIs(t, err, errKilled)
}

func TestACloneThatDidItsJobMayGo(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	c := w.judged(t)

	assert.Empty(t, c.Blocked)
	assert.Empty(t, c.Loses)
	assert.Equal(t, 1, c.Worktrees)
	assert.Positive(t, c.Bytes)
	assert.Empty(t, w.asked, "every commit is in the fix's history, which merged, so GitHub is asked about none")
}

func TestWhatHoldsACloneBack(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		set  func(t *testing.T, w *world)
		says string
	}{
		{
			name: "its advisory isn't over", set: func(_ *testing.T, w *world) { w.standing = Standing{State: "draft"} },
			says: "Its advisory isn't over yet: publish or close it first.",
		},
		{
			name: "GitHub doesn't show it", set: func(_ *testing.T, w *world) { w.standing = Standing{Problem: "GitHub doesn't show it."} },
			says: "GitHub doesn't show it.",
		},
		{
			name: "it can't be read", set: func(_ *testing.T, w *world) { w.stErr = errFinder },
			says: "Its advisory couldn't be read: The fake Finder failed.",
		},
		{
			name: "a job holds it", set: func(t *testing.T, w *world) {
				t.Helper()

				_, _, ok := w.locks.TryLock(w.clone, clonelock.Holder{Kind: clonelock.KindScript, Repo: testFork})
				require.True(t, ok)
			}, says: "is using " + testFork + " right now.",
		},
		{
			name: "an agent works in its worktree", set: func(_ *testing.T, w *world) {
				w.running = []procs.Process{{PID: 7, Command: "claude", Dir: w.worktree}, {PID: 8, Command: "zsh", Dir: w.projects}}
			}, says: "Something is running in it: claude.",
		},
		{
			name: "nothing says what runs", set: func(_ *testing.T, w *world) { w.procErr = procs.ErrUnsupported },
			says: "The app can't tell whether anything is running in it.",
		},
		{
			name: "GitHub can't say what merged", set: func(_ *testing.T, w *world) {
				w.standing.Merged, w.landedErr = nil, errFinder
			}, says: "GitHub couldn't say what merged: The fake Finder failed.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			tt.set(t, w)

			assert.Contains(t, w.judged(t).Blocked, tt.says)

			got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone}})
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.False(t, got[0].Removed)
			assert.Contains(t, got[0].Reason, tt.says)
			assert.Empty(t, w.trashed)
			assert.DirExists(t, w.worktree)
		})
	}
}

func TestWhatWouldBeLostIsSaidAndNeedsAccepting(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		set  func(t *testing.T, w *world)
		says func(w *world) string
	}{
		{
			name: "files in the clone", set: func(t *testing.T, w *world) {
				t.Helper()
				testutil.WriteFile(t, filepath.Join(w.clone, "notes.txt"), "mine\n")
			}, says: func(*world) string { return "1 uncommitted file in ~/projects/" + testClone },
		},
		{
			name: "files in a worktree", set: func(t *testing.T, w *world) {
				t.Helper()
				testutil.WriteFile(t, filepath.Join(w.worktree, "bound.go"), "changed\n")
			}, says: func(*world) string {
				return "1 uncommitted file in ~/projects/." + brand.Slug + "/worktrees/" + testClone + "/pr-1"
			},
		},
		{
			name: "a stash", set: func(t *testing.T, w *world) {
				t.Helper()
				testutil.WriteFile(t, filepath.Join(w.worktree, "bound.go"), "changed\n")
				testutil.RunGit(t, w.worktree, "stash", "push", "-q")
			}, says: func(*world) string { return "changes set aside in git's stash" },
		},
		{
			name: "a commit nobody pushed", set: func(t *testing.T, w *world) {
				t.Helper()
				commit(t, w.worktree, "after.go")
			}, says: func(*world) string { return "commits that never reached " + testRepo + ", on worktree-pr-1" },
		},
		{
			name: "a commit pushed to the fork that never merged", set: func(t *testing.T, w *world) {
				t.Helper()

				more := commit(t, w.worktree, "after.go")
				testutil.RunGit(t, w.clone, "update-ref", "refs/remotes/origin/advisory-fix", more)
			}, says: func(*world) string {
				return "commits that never reached " + testRepo + ", on advisory-fix, worktree-pr-1"
			},
		},
		{
			name: "a detached worktree's commit", set: func(t *testing.T, w *world) {
				t.Helper()
				testutil.RunGit(t, w.worktree, "checkout", "-q", "--detach")
				commit(t, w.worktree, "after.go")
			}, says: func(*world) string { return "commits that never reached " + testRepo + ", on a detached worktree" },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			tt.set(t, w)

			c := w.judged(t)
			assert.Empty(t, c.Blocked)
			assert.Equal(t, []string{tt.says(w)}, c.Loses)

			got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone, Accepted: []string{"something else"}}})
			require.NoError(t, err)
			assert.Equal(t, "It holds more than it did when you looked: "+tt.says(w)+".", got[0].Reason)
			assert.Empty(t, w.trashed, "nothing goes that the user wasn't shown")

			got, err = w.svc.Remove(t.Context(), []Pick{{Path: w.clone, Accepted: c.Loses}})
			require.NoError(t, err)
			assert.True(t, got[0].Removed, got[0].Reason)
		})
	}
}

func TestAMergeCommitCountsAsMergedToo(t *testing.T) {
	t.Parallel()

	// The fix isn't among the heads read as merged, as when the advisory was published on
	// GitHub before the app read it again, but the public branch holds it.
	w := newWorld(t)
	w.standing.Merged = nil
	w.landed[w.fix] = true

	assert.Empty(t, w.judged(t).Loses)
	assert.ElementsMatch(t, []string{testRepo + "@" + w.base, testRepo + "@" + w.fix}, w.asked,
		"of the public repository, each commit once")
}

func TestRemoveTakesTheWorktreesThenTheClone(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone}})
	require.NoError(t, err)
	assert.Equal(t, []Result{{Path: w.clone, DisplayPath: "~/projects/" + testClone, Removed: true}}, got)
	assert.Equal(t, []string{w.worktree, w.clone}, w.trashed)
	assert.NoDirExists(t, filepath.Dir(w.worktree), "the folder the app made for them went empty")
	assert.DirExists(t, filepath.Join(w.projects, "example-repo"), "the public repository's clone stays")

	_, busy := w.locks.Holder(w.clone)
	assert.False(t, busy, "the lock is let go")

	found, err := w.svc.Found(t.Context())
	require.NoError(t, err)
	assert.Empty(t, found)
}

func TestTheAppsEmptyFolderGoesThoughItsWorktreesWentBefore(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	folder := filepath.Dir(w.worktree)
	testutil.RunGit(t, w.clone, "worktree", "remove", w.worktree)
	require.DirExists(t, folder, "cleaning up after the merge leaves it")

	got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone}})
	require.NoError(t, err)
	require.True(t, got[0].Removed, got[0].Reason)
	assert.Equal(t, []string{w.clone}, w.trashed)
	assert.NoDirExists(t, folder)
}

func TestAFolderWithSomethingLeftInItStays(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	folder := filepath.Dir(w.worktree)
	testutil.WriteFile(t, filepath.Join(folder, "notes.md"), "mine\n")

	got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone}})
	require.NoError(t, err)
	require.True(t, got[0].Removed, got[0].Reason)
	assert.FileExists(t, filepath.Join(folder, "notes.md"))
}

func TestAWorktreeElsewhereKeepsItsFolder(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	mine := filepath.Join(w.home, "mine")
	testutil.RunGit(t, w.clone, "worktree", "add", "-q", "--detach", filepath.Join(mine, "look"), w.fix)
	testutil.RunGit(t, w.clone, "worktree", "add", "-q", "--detach", filepath.Join(w.clone, ".claude", "worktrees", "in"), w.fix)

	c := w.judged(t)
	assert.Equal(t, 3, c.Worktrees)

	got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone, Accepted: c.Loses}})
	require.NoError(t, err)
	require.True(t, got[0].Removed, got[0].Reason)
	assert.Len(t, w.trashed, 3, "one inside the clone goes with it")
	assert.Equal(t, w.clone, w.trashed[2])
	assert.DirExists(t, mine, "a folder the user made stays, empty or not")
}

func TestAFailedRemovalLeavesTheClone(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.trashErr[w.worktree] = errFinder

	got, err := w.svc.Remove(t.Context(), []Pick{{Path: w.clone}})
	require.NoError(t, err)
	assert.False(t, got[0].Removed)
	assert.Equal(t, "The fake Finder failed.", got[0].Reason)
	assert.Empty(t, w.trashed)
	assert.DirExists(t, w.clone)
}

func TestRemoveTakesNothingButAPrivateForksClone(t *testing.T) {
	t.Parallel()

	w := newWorld(t)

	for _, path := range []string{filepath.Join(w.projects, "example-repo"), w.projects, w.home, w.worktree, "", "/"} {
		got, err := w.svc.Remove(t.Context(), []Pick{{Path: path}})
		require.NoError(t, err)
		assert.False(t, got[0].Removed, path)
		assert.Equal(t, "It isn't a clone of a security advisory's private fork any more.", got[0].Reason, path)
	}

	assert.Empty(t, w.trashed)
}

func TestALinkToACloneStays(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	target := filepath.Join(w.home, "elsewhere")
	require.NoError(t, os.Rename(w.clone, target))
	require.NoError(t, os.Symlink(target, w.clone))

	list, err := w.svc.List(t.Context())
	require.NoError(t, err)

	for _, c := range list {
		assert.NotEmpty(t, c.Blocked, c.Path)
	}

	_, err = w.svc.Remove(t.Context(), []Pick{{Path: w.clone}, {Path: target}})
	require.NoError(t, err)
	assert.Empty(t, w.trashed)
}

func TestNamedCountsTheRest(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "a, b, c", named([]string{"a", "b", "c"}))
	assert.Equal(t, "a, b, c, and 2 others", named(slices.Collect(strings.SplitSeq("a b c d e", " "))))
}
