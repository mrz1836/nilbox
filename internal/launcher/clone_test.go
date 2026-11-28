package launcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/textutil"
)

var (
	errGHNotAllowed = errors.New("gh command not allowed")
	errFakeClone    = errors.New("exit status 1")
	errRefusedClone = errors.New("a sample repository")
)

// fakeGH stands in for the GitHub CLI. It accepts only `gh repo clone owner/name <dir>`
// and, unless told to fail, creates dir as a git working tree whose origin is the
// repository, telling git about it, the way a real clone would look on disk. It never
// touches the network.
type fakeGH struct {
	git *fakeGit

	// stderr and err make every clone fail with them.
	stderr string
	err    error

	mu    sync.Mutex
	calls [][]string
}

// Run records the argv and fakes the clone.
func (g *fakeGH) Run(_ context.Context, name string, args ...string) (stdout, stderr []byte, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	argv := append([]string{name}, args...)
	g.calls = append(g.calls, argv)

	if len(argv) != 5 || argv[0] != "gh" || argv[1] != "repo" || argv[2] != "clone" || !filepath.IsAbs(argv[4]) {
		return nil, nil, fmt.Errorf("%w: %q", errGHNotAllowed, argv)
	}

	if g.err != nil {
		return nil, []byte(g.stderr), g.err
	}

	dir := argv[4]
	if err = os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
		return nil, nil, err
	}

	g.git.setRemotes(dir, "remote.origin.url https://github.com/"+argv[3]+".git\n")

	return nil, []byte("Cloning into '" + filepath.Base(dir) + "'...\n"), nil
}

// recorded returns a copy of every argv run so far.
func (g *fakeGH) recorded() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return slices.Clone(g.calls)
}

// setRemotes makes the remote lookup in dir print out.
func (g *fakeGit) setRemotes(dir, out string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.remotes[dir] = out
}

// withGH gives the harness a fake GitHub CLI.
func (h *launchHarness) withGH() *fakeGH {
	gh := &fakeGH{git: h.git}
	h.cfg.GH = gh

	return gh
}

func TestCloneTarget(t *testing.T) {
	t.Parallel()

	t.Run("a repository with a clone", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()

		got, err := h.service().CloneTarget(t.Context(), h.trustedPR)
		require.NoError(t, err)
		assert.Equal(t, CloneTarget{Repo: "acme-org/example-repo", Cloned: true, Dir: "~/projects/example-repo"}, got)
		assert.Empty(t, gh.recorded())
	})

	t.Run("a repository without one", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()

		got, err := h.service().CloneTarget(t.Context(), h.orphanPR)
		require.NoError(t, err)
		assert.Equal(t, CloneTarget{Repo: "acme-org/missing-repo", Dir: "~/projects/missing-repo", Where: "~/projects"}, got)
		assert.Empty(t, gh.recorded(), "finding the target clones nothing")
		assert.NoDirExists(t, filepath.Join(h.root, "missing-repo"))
	})

	t.Run("a target already taken", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		require.NoError(t, os.Mkdir(filepath.Join(h.root, "missing-repo"), 0o700))

		got, err := h.service().CloneTarget(t.Context(), h.orphanPR)
		require.NoError(t, err)
		assert.Equal(t, CloneTarget{
			Repo: "acme-org/missing-repo", Dir: "~/projects/missing-repo", Taken: true, Where: "~/projects",
		}, got)
	})

	t.Run("a target taken by a dangling symlink", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		require.NoError(t, os.Symlink(filepath.Join(h.home, "gone"), filepath.Join(h.root, "missing-repo")))

		got, err := h.service().CloneTarget(t.Context(), h.orphanPR)
		require.NoError(t, err)
		assert.True(t, got.Taken)
	})

	t.Run("the configured clone root", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		other := filepath.Join(h.home, "code")
		require.NoError(t, os.Mkdir(other, 0o700))
		require.NoError(t, testutil.ErrOf(h.settings.SetCloneRoot(t.Context(), "~/code")))

		got, err := h.service().CloneTarget(t.Context(), h.orphanPR)
		require.NoError(t, err)
		assert.Equal(t, "~/code/missing-repo", got.Dir)
	})
}

func TestCloneThenLaunch(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	gh := h.withGH()
	svc := h.service()
	target := filepath.Join(h.root, "missing-repo")

	_, err := svc.Launch(t.Context(), LaunchRequest{ItemID: h.orphanPR})
	require.ErrorIs(t, err, localrepos.ErrCloneNotFound, "a launch never clones on its own")
	assert.Empty(t, gh.recorded())

	got, err := svc.Clone(t.Context(), h.orphanPR)
	require.NoError(t, err)
	assert.Equal(t, CloneTarget{Repo: "acme-org/missing-repo", Cloned: true, Dir: "~/projects/missing-repo"}, got)

	assert.Equal(t, [][]string{{"gh", "repo", "clone", "acme-org/missing-repo", target}}, gh.recorded(),
		"one gh argv: the repository and an absolute target under the clone root")
	assert.Equal(t, target, h.cachedPath(t, "missing-repo"), "the new clone is cached")

	before := len(h.git.recorded())
	res, script := h.launch(t, LaunchRequest{ItemID: h.orphanPR})

	assert.Equal(t, "~/projects/missing-repo", res.ClonePath)
	assert.Contains(t, script, "cd -- "+textutil.ShellQuote(filepath.Join(filepath.Dir(target), "."+brand.Slug, "worktrees",
		"missing-repo", "pr-9"))+" || exit 1\n", "the session starts in the new clone's worktree")
	assert.Len(t, gh.recorded(), 1, "the launch runs no gh command")

	for _, argv := range h.git.recorded()[before:] {
		assert.True(t, allowedGitArgv(argv), "the launch ran a git command other than the remote lookup: %q", argv)
		assert.Equal(t, target, argv[2], "the launch only validates the cached clone")
	}
}

func TestCloneLeavesAnExistingCloneAlone(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	gh := h.withGH()

	got, err := h.service().Clone(t.Context(), h.trustedPR)
	require.NoError(t, err)
	assert.Equal(t, CloneTarget{Repo: "acme-org/example-repo", Cloned: true, Dir: "~/projects/example-repo"}, got)
	assert.Empty(t, gh.recorded(), "a repository that has a clone is never cloned again")
}

func TestCloneRefusesAnExistingTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		make func(t *testing.T, target string)
	}{
		{
			name: "an empty directory",
			make: func(t *testing.T, target string) {
				t.Helper()
				require.NoError(t, os.Mkdir(target, 0o700))
			},
		},
		{
			name: "a clone of another repository",
			make: func(t *testing.T, target string) {
				t.Helper()
				makeRepoDir(t, target)
			},
		},
		{
			name: "a file",
			make: func(t *testing.T, target string) {
				t.Helper()
				require.NoError(t, os.WriteFile(target, []byte("notes"), 0o600))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			gh := h.withGH()
			target := filepath.Join(h.root, "missing-repo")
			tt.make(t, target)

			before, err := os.Lstat(target)
			require.NoError(t, err)

			_, err = h.service().Clone(t.Context(), h.orphanPR)
			require.ErrorIs(t, err, ErrCloneTargetExists)
			assert.Equal(t, "clone acme-org/missing-repo into ~/projects/missing-repo: it already exists", err.Error())

			assert.Empty(t, gh.recorded(), "gh never runs against an existing target")
			assert.Empty(t, h.cachedPath(t, "missing-repo"))

			after, err := os.Lstat(target)
			require.NoError(t, err)
			assert.Equal(t, before.ModTime(), after.ModTime(), "the target is left as it was")
		})
	}
}

func TestCloneFailures(t *testing.T) {
	t.Parallel()

	t.Run("gh fails", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		gh.stderr, gh.err = "\nGraphQL: Could not resolve to a Repository with the name 'acme-org/missing-repo'.\n", errFakeClone

		_, err := h.service().Clone(t.Context(), h.orphanPR)
		require.ErrorIs(t, err, errFakeClone)
		assert.Equal(t, "clone acme-org/missing-repo: GraphQL: Could not resolve to a Repository with the name "+
			"'acme-org/missing-repo'.: exit status 1", err.Error())
		assert.Empty(t, h.cachedPath(t, "missing-repo"))
	})

	t.Run("gh fails silently", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		gh.err = errFakeClone

		_, err := h.service().Clone(t.Context(), h.orphanPR)
		require.ErrorIs(t, err, errFakeClone)
		assert.Equal(t, "clone acme-org/missing-repo: exit status 1", err.Error())
	})

	t.Run("git's own prefix is dropped", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		gh.stderr, gh.err = "fatal: could not create work tree dir: Permission denied\n", errFakeClone

		_, err := h.service().Clone(t.Context(), h.orphanPR)
		require.ErrorIs(t, err, errFakeClone)
		assert.Contains(t, err.Error(), ": could not create work tree dir: Permission denied:")
	})

	t.Run("no GH runner", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)

		_, err := h.service().Clone(t.Context(), h.orphanPR)
		require.ErrorIs(t, err, ErrCloneUnavailable)
	})

	t.Run("unknown item", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()

		_, err := h.service().Clone(t.Context(), 9999)
		require.ErrorIs(t, err, item.ErrNotFound)
		assert.Empty(t, gh.recorded())
	})

	t.Run("unreadable settings", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		h.cfg.Settings = failingSettings{}

		_, err := h.service().CloneTarget(t.Context(), h.orphanPR)
		require.ErrorIs(t, err, errFakeSettings)
	})

	t.Run("missing clone root", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		require.NoError(t, os.RemoveAll(h.root))

		_, err := h.service().Clone(t.Context(), h.orphanPR)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Empty(t, gh.recorded(), "gh never creates the clone root")
	})
}

func TestCloneRefusesInvalidNames(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ owner, name string }{
		{owner: "acme-org", name: ".."},
		{owner: "acme-org", name: "../escape"},
		{owner: "-acme", name: "missing-repo"},
		{owner: "acme org", name: "missing-repo"},
	} {
		t.Run(tt.owner+"/"+tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			gh := h.withGH()
			h.exec(t, "UPDATE repos SET owner = ?, name = ? WHERE name = ?",
				tt.owner, tt.name, "missing-repo")

			_, err := h.service().Clone(t.Context(), h.orphanPR)
			require.ErrorIs(t, err, repo.ErrInvalid)
			assert.Empty(t, gh.recorded())
		})
	}
}

func TestClonesRunOneAtATime(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	gh := h.withGH()
	svc := h.service()

	var wg sync.WaitGroup

	errs := make([]error, 4)

	for i := range errs {
		wg.Go(func() {
			_, errs[i] = svc.Clone(t.Context(), h.orphanPR)
		})
	}

	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}

	assert.Len(t, gh.recorded(), 1, "the first clone wins; the rest find it")
}

// heardClones records the repositories a Service told it cloned.
type heardClones struct {
	mu    sync.Mutex
	repos []string
}

func (h *heardClones) cloned(r repo.Name) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.repos = append(h.repos, r.String())
}

func (h *heardClones) heard() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return slices.Clone(h.repos)
}

func TestCloneRepo(t *testing.T) {
	t.Parallel()

	t.Run("clones a repository the inbox never held into the clone root", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		heard := &heardClones{}
		h.cfg.Cloned = heard.cloned
		target := filepath.Join(h.root, "pinned-repo")

		got, err := h.service().CloneRepo(t.Context(), "acme-org/pinned-repo")
		require.NoError(t, err)
		assert.Equal(t, CloneTarget{Repo: "acme-org/pinned-repo", Cloned: true, Dir: "~/projects/pinned-repo"}, got)
		assert.Equal(t, [][]string{{"gh", "repo", "clone", "acme-org/pinned-repo", target}}, gh.recorded(),
			"one gh argv: the repository and an absolute target under the clone root")
		assert.Equal(t, []string{"acme-org/pinned-repo"}, heard.heard(), "the new clone is told")

		again, err := h.service().CloneRepo(t.Context(), "Acme-Org/Pinned-Repo")
		require.NoError(t, err)
		assert.True(t, again.Cloned)
		assert.True(t, again.Found, "found, not made")
		assert.Equal(t, "~/projects/pinned-repo", again.Dir)
		assert.Len(t, gh.recorded(), 1, "a repository with a clone is never cloned again")
		assert.Len(t, heard.heard(), 2, "but its clone is told all the same")
	})

	t.Run("finds a clone made outside the app, and tells of it", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		heard := &heardClones{}
		h.cfg.Cloned = heard.cloned

		got, err := h.service().CloneRepo(t.Context(), exampleOwner)
		require.NoError(t, err)
		assert.Equal(t, CloneTarget{Repo: exampleOwner, Cloned: true, Dir: "~/projects/example-repo", Found: true}, got)
		assert.Empty(t, gh.recorded())
		assert.Equal(t, []string{exampleOwner}, heard.heard(),
			"the Security tab hears of it, so its row stops saying Not cloned")
	})

	t.Run("asks MayClone first, and clones nothing it refuses", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		heard := &heardClones{}
		h.cfg.Cloned = heard.cloned

		var asked []string

		h.cfg.MayClone = func(_ context.Context, r repo.Name) error {
			asked = append(asked, r.String())

			return errRefusedClone
		}

		for _, name := range []string{"acme-org/pinned-repo", exampleOwner} {
			_, err := h.service().CloneRepo(t.Context(), name)
			require.ErrorIs(t, err, errRefusedClone, name)
		}

		assert.Equal(t, []string{"acme-org/pinned-repo", exampleOwner}, asked)
		assert.Empty(t, gh.recorded(), "nothing ran")
		assert.Empty(t, heard.heard(), "nothing told, not even a clone found")
		assert.NoDirExists(t, filepath.Join(h.root, "pinned-repo"))
	})

	t.Run("refuses a target already taken", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		require.NoError(t, os.Mkdir(filepath.Join(h.root, "pinned-repo"), 0o700))

		_, err := h.service().CloneRepo(t.Context(), "acme-org/pinned-repo")
		require.ErrorIs(t, err, ErrCloneTargetExists)
		assert.Equal(t, "clone acme-org/pinned-repo into ~/projects/pinned-repo: it already exists", err.Error())
		assert.Empty(t, gh.recorded())
	})

	t.Run("refuses a name that breaks GitHub's rules", func(t *testing.T) {
		t.Parallel()

		for _, name := range []string{"acme-org/..", "acme-org/../escape", "-acme/pinned-repo", "acme org/x", "pinned-repo", ""} {
			h := newLaunchHarness(t)
			gh := h.withGH()

			_, err := h.service().CloneRepo(t.Context(), name)
			require.ErrorIs(t, err, repo.ErrInvalid, name)
			assert.Empty(t, gh.recorded(), name)
		}
	})

	t.Run("a clone that fails tells nothing", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		gh := h.withGH()
		gh.stderr, gh.err = "\nGraphQL: Could not resolve to a Repository with the name 'acme-org/pinned-repo'.\n", errFakeClone

		heard := &heardClones{}
		h.cfg.Cloned = heard.cloned

		_, err := h.service().CloneRepo(t.Context(), "acme-org/pinned-repo")
		require.ErrorIs(t, err, errFakeClone)
		assert.Equal(t, "clone acme-org/pinned-repo: GraphQL: Could not resolve to a Repository with the name "+
			"'acme-org/pinned-repo'.: exit status 1", err.Error())
		assert.Empty(t, heard.heard())
	})

	t.Run("no GH runner", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)

		_, err := h.service().CloneRepo(t.Context(), "acme-org/pinned-repo")
		require.ErrorIs(t, err, ErrCloneUnavailable)
	})

	t.Run("an item's clone is told too", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		h.withGH()

		heard := &heardClones{}
		h.cfg.Cloned = heard.cloned

		_, err := h.service().Clone(t.Context(), h.orphanPR)
		require.NoError(t, err)
		assert.Equal(t, []string{"acme-org/missing-repo"}, heard.heard())
	})
}
