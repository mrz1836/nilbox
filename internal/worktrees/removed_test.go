package worktrees

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/worklog"
)

// heardRemovals is a Removed that records each folder it is told of, and what of act and
// the clones' locks was held as it was told: it tries to take each, and lets go at once.
type heardRemovals struct {
	svc    *Service
	clones []string

	mu    sync.Mutex
	paths []string
	held  []string
}

func (h *heardRemovals) Removed(_ context.Context, path string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.paths = append(h.paths, path)

	if h.svc.act.TryLock() {
		h.svc.act.Unlock()
	} else {
		h.held = append(h.held, "act, telling of "+path)
	}

	for _, clone := range h.clones {
		release, ok := h.svc.tryClone(clone)
		if !ok {
			h.held = append(h.held, "the lock of "+clone+", telling of "+path)

			continue
		}

		release()
	}
}

// requireTold checks that h was told of each of want, and of nothing else, once, with act
// and every clone's lock free each time.
func (h *heardRemovals) requireTold(t *testing.T, want ...string) {
	t.Helper()

	h.mu.Lock()
	defer h.mu.Unlock()

	assert.ElementsMatch(t, resolvedPaths(want), resolvedPaths(h.paths), "each worktree taken, once")
	assert.Empty(t, h.held, "told only once the call let go of its locks")
}

// hearing builds a Service over the env with deps whose Removed is a heardRemovals that
// checks the locks of clones.
func (e *env) hearing(deps linkDeps, clones ...string) (*Service, *heardRemovals) {
	h := &heardRemovals{clones: clones}
	deps.removed = h

	svc := e.linked(deps)
	h.svc = svc

	return svc, h
}

// mergedWorktree adds the agent worktree <name> to repo for pull request number, its head
// pushed and its pull request merged on gh.
func mergedWorktree(t *testing.T, gh *fakeGitHub, repo, name string, number int) string {
	t.Helper()

	path, head := agentWorktree(t, repo, name)
	pushed(t, repo, name, head)
	gh.set(filepath.Base(repo), number, pr(ItemMerged, head))

	return path
}

func TestRemovedIsToldOfEachWorktreeARemovalTookOnceItsLocksAreLetGo(t *testing.T) {
	t.Parallel()

	t.Run("Remove", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		alpha := e.newRepo(t, "alpha")
		feature := addWorktree(t, alpha, filepath.Join(e.home, "wt", "feature"), "feature")
		svc, heard := e.hearing(linkDeps{}, alpha)

		res, err := svc.Remove(t.Context(), alpha, feature, nil)
		require.NoError(t, err)
		require.True(t, res.Removed)
		heard.requireTold(t, feature)
	})

	t.Run("ForceRemove", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		alpha := e.newRepo(t, "alpha")
		changed := addWorktree(t, alpha, filepath.Join(e.home, "wt", "changed"), "changed")
		dirty(t, changed)

		svc, heard := e.hearing(linkDeps{}, alpha)

		res, err := svc.ForceRemove(t.Context(), alpha, changed, nil)
		require.NoError(t, err)
		require.True(t, res.Removed)
		heard.requireTold(t, changed)
	})

	t.Run("RemoveAllClean", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		wt := filepath.Join(e.home, "wt")
		alpha := e.newRepo(t, "alpha")
		cleanA := addWorktree(t, alpha, filepath.Join(wt, "clean-a"), "clean-a")
		cleanB := addWorktree(t, alpha, filepath.Join(wt, "clean-b"), "clean-b")
		dirty(t, addWorktree(t, alpha, filepath.Join(wt, "changed"), "changed"))
		gamma := e.newRepo(t, "gamma")
		cleanC := addWorktree(t, gamma, filepath.Join(wt, "clean-c"), "clean-c")
		svc, heard := e.hearing(linkDeps{}, alpha, gamma)

		results, err := svc.RemoveAllClean(t.Context(), cleanPicks(t, svc))
		require.NoError(t, err)
		require.Len(t, results, 3)
		heard.requireTold(t, cleanA, cleanB, cleanC)
	})

	t.Run("CleanUp", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		repo := e.newGitHubRepo(t, "example-repo")
		gh := &fakeGitHub{}
		path := mergedWorktree(t, gh, repo, "pr-184", 184)
		svc, heard := e.hearing(linkDeps{gh: gh}, repo)

		res, err := svc.CleanUp(t.Context(), repo, path, nil)
		require.NoError(t, err)
		require.True(t, res.Removed)
		heard.requireTold(t, path)
	})

	t.Run("CleanUpFinished", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		alpha := e.newGitHubRepo(t, "alpha")
		beta := e.newGitHubRepo(t, "beta")
		gh := &fakeGitHub{}
		one := mergedWorktree(t, gh, alpha, "pr-1", 1)
		two := mergedWorktree(t, gh, beta, "pr-2", 2)

		open, openHead := agentWorktree(t, beta, "pr-3")
		pushed(t, beta, "pr-3", openHead)
		gh.set("beta", 3, pr(ItemOpen, openHead))

		svc, heard := e.hearing(linkDeps{gh: gh}, alpha, beta)

		results, err := svc.CleanUpFinished(t.Context(), finishedPicks(t, svc))
		require.NoError(t, err)
		require.Len(t, results, 2)
		heard.requireTold(t, one, two)
		assert.DirExists(t, open)
	})

	t.Run("the sweep", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		f := newSweepFixture(t, e)
		svc, heard := e.hearing(linkDeps{gh: f.gh, launches: f.launches, auto: true}, f.repo)

		report := svc.Sweep(t.Context())
		require.Len(t, report.Cleaned, 3)
		heard.requireTold(t, f.launchedPR, f.commitLinked, f.launchedIssue)
	})

	t.Run("Discard", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		f := newRemoteFixture(t, e)
		svc, heard := e.hearing(linkDeps{launches: &fakeLaunches{}}, f.clone)
		m := NewMaker(svc)

		got, err := m.Ensure(t.Context(), f.task())
		require.NoError(t, err)
		heard.requireTold(t)

		res, err := m.Discard(t.Context(), f.clone, got.Path, got.Branch)
		require.NoError(t, err)
		require.True(t, res.Removed)
		heard.requireTold(t, got.Path)
	})
}

func TestRemovedIsNeverToldOfARefusalOrAFailure(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	wt := filepath.Join(e.home, "wt")
	alpha := e.newRepo(t, "alpha")
	changed := addWorktree(t, alpha, filepath.Join(wt, "changed"), "changed")
	dirty(t, changed)
	clean := addWorktree(t, alpha, filepath.Join(wt, "clean"), "clean")
	held := addWorktree(t, alpha, filepath.Join(wt, "held"), "held")
	lock(t, alpha, held, "mine")

	example := e.newGitHubRepo(t, "example-repo")
	gh := &fakeGitHub{}
	open, openHead := agentWorktree(t, example, "pr-1")
	pushed(t, example, "pr-1", openHead)
	gh.set("example-repo", 1, pr(ItemOpen, openHead))
	merged := mergedWorktree(t, gh, example, "pr-2", 2)

	svc, heard := e.hearing(linkDeps{gh: gh, auto: true}, alpha, example)
	ctx := t.Context()

	_, err := svc.Remove(ctx, alpha, changed, nil)
	require.ErrorIs(t, err, ErrRemovalRefused, "git refuses a worktree with changes")

	_, err = svc.Remove(ctx, alpha, held, nil)
	require.ErrorIs(t, err, ErrLocked)

	_, err = svc.ForceRemove(ctx, alpha, clean, nil)
	require.ErrorIs(t, err, ErrNotDirty)

	_, err = svc.Remove(ctx, alpha, alpha, nil)
	require.ErrorIs(t, err, ErrMainWorktree)

	_, err = svc.CleanUp(ctx, example, open, nil)
	require.ErrorIs(t, err, ErrNotFinished)

	release := busyWith(t, svc, alpha, releaseRun())
	_, err = svc.Remove(ctx, alpha, clean, nil)
	requireBusy(t, err)
	release()

	// Each worktree changes after it was listed: git's own check refuses its removal.
	svc.run = scriptedGit(e.git, func(sub []string) (reply, bool) {
		if startsWith(sub, "worktree remove") {
			return reply{
				stderr: "fatal: it contains modified or untracked files, use --force to delete it\n",
				err:    exitError{code: 128},
			}, true
		}

		return reply{}, false
	})

	results, err := svc.RemoveAllClean(ctx, cleanPicks(t, svc))
	require.NoError(t, err)
	require.Len(t, results, 3, "clean, and the two pull requests' worktrees")

	for _, res := range results {
		assert.False(t, res.Removed, res.DisplayPath)
	}

	results, err = svc.CleanUpFinished(ctx, finishedPicks(t, svc))
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.False(t, results[0].Removed)

	report := svc.Sweep(ctx)
	require.Len(t, report.Failed, 1, "the sweep failed to remove the merged worktree")
	assert.Empty(t, report.Cleaned)

	heard.requireTold(t)

	for _, path := range []string{changed, clean, held, open, merged} {
		assert.DirExists(t, path)
	}
}

func TestABulkRemovalTellsOfTheWorktreesItTookAlone(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	wt := filepath.Join(e.home, "wt")
	alpha := e.newRepo(t, "alpha")
	kept := addWorktree(t, alpha, filepath.Join(wt, "kept"), "kept")
	taken := addWorktree(t, alpha, filepath.Join(wt, "taken"), "taken")
	svc, heard := e.hearing(linkDeps{}, alpha)
	picks := cleanPicks(t, svc)

	// git refuses one of the two, as when it changed after it was listed.
	svc.run = scriptedGit(e.git, func(sub []string) (reply, bool) {
		if startsWith(sub, "worktree remove") && strings.HasSuffix(sub[len(sub)-1], "kept") {
			return reply{
				stderr: "fatal: it contains modified or untracked files, use --force to delete it\n",
				err:    exitError{code: 128},
			}, true
		}

		return reply{}, false
	})

	results, err := svc.RemoveAllClean(t.Context(), picks)
	require.NoError(t, err)
	require.Len(t, results, 2)

	heard.requireTold(t, taken)
	assert.DirExists(t, kept)
}

// heldRemovals is a Removed that holds each notice until the test lets it go, saying as
// each arrives.
type heldRemovals struct {
	told    chan string
	release chan struct{}
}

func (h heldRemovals) Removed(_ context.Context, path string) {
	h.told <- path

	<-h.release
}

// TestALaunchsWorktreeWaitsOnNoRemovalNotice holds a removal's notice, as a Pane that is
// slow to answer would, while a launch makes a worktree of the same clone: the launch's
// Ensure, which takes act and the clone's lock, is made before the notice is let go.
func TestALaunchsWorktreeWaitsOnNoRemovalNotice(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newRemoteFixture(t, e)
	notice := heldRemovals{told: make(chan string, 1), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(notice.release) })
	t.Cleanup(release) // a failure lets the removal go too

	m := NewMaker(e.linked(linkDeps{launches: &fakeLaunches{}, removed: notice}))

	task, err := m.Ensure(t.Context(), f.task())
	require.NoError(t, err)

	discarded := make(chan error, 1)

	go func() {
		_, discardErr := m.Discard(t.Context(), f.clone, task.Path, task.Branch)
		discarded <- discardErr
	}()

	assert.True(t, samePath(task.Path, <-notice.told), "the removal is telling of the worktree it took")

	type ensured struct {
		got Ensured
		err error
	}

	made := make(chan ensured, 1)

	go func() {
		got, ensureErr := m.Ensure(t.Context(), f.request(item.KindPR, 7))
		made <- ensured{got: got, err: ensureErr}
	}()

	// Ensure takes act and the clone's lock: told under either, it would wait for the notice,
	// which waits for the test, and so fail here rather than hang.
	select {
	case res := <-made:
		require.NoError(t, res.err, "made while the notice still waits")
		assert.DirExists(t, res.got.Path)
	case <-time.After(30 * time.Second):
		require.FailNow(t, "the launch's Ensure waited on the removal's notice")
	}

	release()
	require.NoError(t, <-discarded)
}

// TestANilRemovedChangesNothing removes worktrees by hand, in bulk, and by the sweep with no
// Removed, as a Service without Pane has: each is removed, its record forgotten and its own
// branch deleted, as before there was a notice.
func TestANilRemovedChangesNothing(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	repo := e.newGitHubRepo(t, "example-repo")
	gh := &fakeGitHub{}
	merged := mergedWorktree(t, gh, repo, "pr-1", 1)
	launches := &fakeLaunches{records: []worklog.Record{launchOf(repo, "pr-1", item.KindPR, 1)}}
	byHand := addWorktree(t, repo, filepath.Join(e.home, "wt", "by-hand"), "by-hand")
	inBulk := addWorktree(t, repo, filepath.Join(e.home, "wt", "in-bulk"), "in-bulk")
	svc := e.linked(linkDeps{gh: gh, launches: launches, auto: true})

	res, err := svc.Remove(t.Context(), repo, byHand, nil)
	require.NoError(t, err)
	assert.True(t, res.Removed)

	results, err := svc.RemoveAllClean(t.Context(), []Pick{{RepoPath: repo, Path: inBulk}})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.True(t, results[0].Removed)

	report := svc.Sweep(t.Context())
	require.Len(t, report.Cleaned, 1)
	assert.True(t, samePath(merged, report.Cleaned[0].Path))
	assert.Equal(t, []string{"example-repo/pr-1"}, launches.forgotten)
	assert.NotContains(t, branches(t, repo), "worktree-pr-1")
	assert.Equal(t, []string{resolvedPath(repo)}, gitWorktreePaths(t, repo), "only the clone is left")
}
