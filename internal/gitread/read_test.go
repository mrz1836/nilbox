package gitread

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// fixture is a clone of a local bare origin, isolated from the user's git config:
//
//   - origin has main at second, the annotated tag v1.0.0 on first, the lightweight tag
//     v1.1.0 on second, and the tag release-notes;
//   - the clone's main follows origin's and has third on top, unpushed, tagged v1.2.0
//     only here; one file is changed and one is untracked;
//   - the worktree feature has the branch feature, and the worktree detached is detached
//     at second, with a merge in progress.
type fixture struct {
	git    *Git
	origin string

	// clone, feature, and detached are the worktrees' folders.
	clone    string
	feature  string
	detached string

	// first, second, and third are the commits on main, oldest first.
	first  string
	second string
	third  string
}

// fixtureCommits are the commits a fixture's build makes on main, oldest first.
type fixtureCommits struct {
	first  string
	second string
	third  string
}

// fixtureRepos are the origin, clone, and worktrees newFixture starts from, built once for
// the test binary by buildFixture and copied into each test that asks for them.
var fixtureRepos = testutil.NewGitTemplate(buildFixture) //nolint:gochecknoglobals // built once for the whole test binary

// buildFixture builds what a fixture describes: origin.git, clone, feature, and detached.
func buildFixture(b *testutil.GitBuild) fixtureCommits {
	origin := filepath.Join(b.Root, "origin.git")

	b.Git(".", "-c", "init.defaultBranch="+mainBranch, "init", "-q", "--bare", origin)
	b.Git(".", "-c", "init.defaultBranch="+mainBranch, "init", "-q", "clone")

	var c fixtureCommits

	c.first = b.Commit("clone", "one.txt", "one\n")
	b.Git("clone", "tag", "-a", "v1.0.0", "-m", "v1.0.0")
	c.second = b.Commit("clone", "two.txt", "two\n")
	b.Git("clone", "tag", "v1.1.0")
	b.Git("clone", "tag", "release-notes")
	b.Git("clone", "remote", "add", "origin", origin)
	b.Git("clone", "push", "-q", "-u", "origin", mainBranch, "--tags")

	c.third = b.Commit("clone", "three.txt", "three\n")
	b.Git("clone", "tag", "v1.2.0")

	b.Git("clone", "worktree", "add", "-q", "-b", "feature", filepath.Join(b.Root, "feature"))
	b.Git("clone", "worktree", "add", "-q", "--detach", filepath.Join(b.Root, "detached"), c.second)

	b.WriteFile(filepath.Join("clone", ".git", "worktrees", "detached", "MERGE_HEAD"), c.third+"\n")

	b.WriteFile(filepath.Join("clone", "one.txt"), "changed\n")
	b.WriteFile(filepath.Join("clone", "notes.txt"), "untracked\n")

	return c
}

// newFixture copies a fixture into a fresh folder, under its resolved path, which git's
// own worktree add records, or skips the test without git.
func newFixture(t *testing.T) fixture {
	t.Helper()

	env := testutil.Git(t)
	root := t.TempDir()
	c := fixtureRepos.Copy(t, resolved(t, root))

	return fixture{
		git:      New(Config{Env: func() []string { return env }}),
		origin:   filepath.Join(root, "origin.git"),
		clone:    filepath.Join(root, "clone"),
		feature:  filepath.Join(root, "feature"),
		detached: filepath.Join(root, "detached"),
		first:    c.first, second: c.second, third: c.third,
	}
}

// resolved returns path with every symbolic link resolved, as git prints a worktree's folder.
func resolved(t *testing.T, path string) string {
	t.Helper()

	out, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)

	return out
}

// TestReadsARealClone runs every helper, and so every allowlisted command, against real
// git. The subtests only read, so they share one fixture.
func TestReadsARealClone(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	g := f.git

	t.Run("the current branch", func(t *testing.T) {
		t.Parallel()

		got, err := g.CurrentBranch(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, mainBranch, got)

		got, err = g.CurrentBranch(t.Context(), f.feature)
		require.NoError(t, err)
		assert.Equal(t, "feature", got)

		got, err = g.CurrentBranch(t.Context(), f.detached)
		require.NoError(t, err)
		assert.Empty(t, got, "a detached HEAD has no branch")
	})

	t.Run("an operation in progress", func(t *testing.T) {
		t.Parallel()

		got, err := g.InProgress(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, OperationNone, got)

		got, err = g.InProgress(t.Context(), f.detached)
		require.NoError(t, err)
		assert.Equal(t, OperationMerging, got, "a linked worktree's state is its own")

		got, err = g.InProgress(t.Context(), f.feature)
		require.NoError(t, err)
		assert.Equal(t, OperationNone, got)
	})

	t.Run("uncommitted changes", func(t *testing.T) {
		t.Parallel()

		got, err := g.Changes(t.Context(), f.clone)
		require.NoError(t, err)
		assert.ElementsMatch(t, []Change{{Code: " M", Path: "one.txt"}, {Code: "??", Path: "notes.txt"}}, got)

		got, err = g.Changes(t.Context(), f.feature)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("entries, with what the index holds", func(t *testing.T) {
		t.Parallel()

		staged := strings.TrimSpace(testutil.RunGit(t, f.clone, "rev-parse", ":one.txt"))

		got, err := g.Entries(t.Context(), f.clone)
		require.NoError(t, err)
		assert.ElementsMatch(t, []Entry{{Code: ".M", Index: staged, Path: "one.txt"}, {Code: "??", Path: "notes.txt"}}, got)

		got, err = g.Entries(t.Context(), f.feature)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("a branch checked out elsewhere", func(t *testing.T) {
		t.Parallel()

		got, err := g.CheckedOutElsewhere(t.Context(), f.clone, "feature")
		require.NoError(t, err)
		assert.Equal(t, []string{resolved(t, f.feature)}, got)

		got, err = g.CheckedOutElsewhere(t.Context(), f.clone, mainBranch)
		require.NoError(t, err)
		assert.Empty(t, got, "the folder asked about doesn't count")

		got, err = g.CheckedOutElsewhere(t.Context(), f.feature, mainBranch)
		require.NoError(t, err)
		assert.Equal(t, []string{resolved(t, f.clone)}, got)
	})

	t.Run("branches here and on origin", func(t *testing.T) {
		t.Parallel()

		local, err := g.LocalBranch(t.Context(), f.clone, mainBranch)
		require.NoError(t, err)
		assert.Equal(t, f.third, local)

		tracking, err := g.TrackingBranch(t.Context(), f.clone, mainBranch)
		require.NoError(t, err)
		assert.Equal(t, f.second, tracking)

		missing, err := g.LocalBranch(t.Context(), f.clone, "nope")
		require.NoError(t, err)
		assert.Empty(t, missing)

		missing, err = g.TrackingBranch(t.Context(), f.clone, "feature")
		require.NoError(t, err)
		assert.Empty(t, missing, "feature was never on origin")
	})

	t.Run("commits the clone has", func(t *testing.T) {
		t.Parallel()

		has, err := g.HasCommit(t.Context(), f.clone, f.first)
		require.NoError(t, err)
		assert.True(t, has)

		has, err = g.HasCommit(t.Context(), f.clone, headSHA)
		require.NoError(t, err)
		assert.False(t, has)
	})

	t.Run("the upstream", func(t *testing.T) {
		t.Parallel()

		got, err := g.Upstream(t.Context(), f.clone, mainBranch)
		require.NoError(t, err)
		assert.Equal(t, Upstream{Remote: "origin", Ref: "refs/heads/main"}, got)

		got, err = g.Upstream(t.Context(), f.clone, "feature")
		require.NoError(t, err)
		assert.Equal(t, Upstream{}, got)
	})

	t.Run("unpushed commits", func(t *testing.T) {
		t.Parallel()

		got, err := g.Unpushed(t.Context(), f.clone, mainBranch)
		require.NoError(t, err)
		assert.Equal(t, 1, got)

		_, err = g.Unpushed(t.Context(), f.clone, "feature")
		require.Error(t, err, "without origin's branch there is nothing to count against")
	})

	t.Run("the commits between two", func(t *testing.T) {
		t.Parallel()

		got, err := g.CommitsBetween(t.Context(), f.clone, f.first, f.third)
		require.NoError(t, err)
		assert.Equal(t, 2, got)

		got, err = g.CommitsBetween(t.Context(), f.clone, f.third, f.first)
		require.NoError(t, err)
		assert.Zero(t, got, "the newer commit has every commit the older one has")

		_, err = g.CommitsBetween(t.Context(), f.clone, f.first, otherSHA)
		require.Error(t, err, "a commit the clone lacks can't be counted to")
	})

	t.Run("the checked out commit", func(t *testing.T) {
		t.Parallel()

		got, err := g.Head(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, f.third, got)

		got, err = g.Head(t.Context(), f.detached)
		require.NoError(t, err)
		assert.Equal(t, f.second, got, "a detached worktree's commit")
	})

	t.Run("the files the commits between two changed", func(t *testing.T) {
		t.Parallel()

		got, err := g.ChangedFiles(t.Context(), f.clone, f.first, f.third)
		require.NoError(t, err)
		assert.Equal(t, []string{"three.txt", "two.txt"}, got, "never the changed file the worktree holds uncommitted")

		got, err = g.ChangedFiles(t.Context(), f.clone, f.third, f.third)
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.NotNil(t, got)

		_, err = g.ChangedFiles(t.Context(), f.clone, f.first, otherSHA)
		require.Error(t, err, "a commit the clone lacks can't be compared")
	})

	t.Run("ancestors", func(t *testing.T) {
		t.Parallel()

		yes, err := g.IsAncestor(t.Context(), f.clone, f.first, f.third)
		require.NoError(t, err)
		assert.True(t, yes)

		yes, err = g.IsAncestor(t.Context(), f.clone, f.third, f.second)
		require.NoError(t, err)
		assert.False(t, yes)

		_, err = g.IsAncestor(t.Context(), f.clone, headSHA, f.third)
		require.Error(t, err, "a commit the clone lacks is not a no")
	})

	t.Run("version tags here and on origin", func(t *testing.T) {
		t.Parallel()

		local, err := g.LocalVersionTags(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, []string{"v1.0.0", "v1.1.0", "v1.2.0"}, local)

		remote, err := g.RemoteVersionTags(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, []string{"v1.0.0", "v1.1.0"}, remote)
	})

	t.Run("a version tag's commit here", func(t *testing.T) {
		t.Parallel()

		got, err := g.LocalTagCommit(t.Context(), f.clone, "v1.0.0")
		require.NoError(t, err)
		assert.Equal(t, f.first, got, "an annotated tag is peeled")

		got, err = g.LocalTagCommit(t.Context(), f.clone, "v1.1.0")
		require.NoError(t, err)
		assert.Equal(t, f.second, got)

		got, err = g.LocalTagCommit(t.Context(), f.clone, "v9.9.9")
		require.NoError(t, err)
		assert.Empty(t, got, "a tag the clone lacks is no commit")

		_, err = g.LocalTagCommit(t.Context(), f.clone, "release-notes")
		require.ErrorIs(t, err, ErrGitCommandNotAllowed, "only version tags")
	})

	t.Run("origin's branches and tags", func(t *testing.T) {
		t.Parallel()

		refs, err := g.RemoteRefs(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{mainBranch: f.second}, refs.Heads)
		require.Contains(t, refs.Tags, "v1.0.0")
		assert.Equal(t, f.first, refs.Tags["v1.0.0"].Commit, "an annotated tag is peeled")
		assert.NotEqual(t, f.first, refs.Tags["v1.0.0"].Object)
		assert.Equal(t, RemoteTag{Object: f.second, Commit: f.second}, refs.Tags["v1.1.0"])
		assert.Contains(t, refs.Tags, "release-notes")
		assert.NotContains(t, refs.Tags, "v1.2.0")
	})

	t.Run("a tag's commit on origin", func(t *testing.T) {
		t.Parallel()

		got, err := g.RemoteTagCommit(t.Context(), f.clone, "v1.0.0")
		require.NoError(t, err)
		assert.Equal(t, f.first, got, "the annotated tag's commit, not the tag")

		got, err = g.RemoteTagCommit(t.Context(), f.clone, "v1.1.0")
		require.NoError(t, err)
		assert.Equal(t, f.second, got)

		got, err = g.RemoteTagCommit(t.Context(), f.clone, "v1.2.0")
		require.NoError(t, err)
		assert.Empty(t, got, "v1.2.0 is only in the clone")
	})

	t.Run("hooks", func(t *testing.T) {
		t.Parallel()

		hooks, err := g.HooksDir(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(f.clone, ".git", "hooks"), hooks)

		paths, err := g.HookPaths(t.Context(), f.clone)
		require.NoError(t, err)
		assert.Equal(t, HookPaths{
			Toplevel: resolved(t, f.clone), Hooks: filepath.Join(f.clone, ".git", "hooks"),
			CommonDir: filepath.Join(f.clone, ".git"),
		}, paths)

		linked, err := g.HookPaths(t.Context(), f.feature)
		require.NoError(t, err)
		assert.Equal(t, resolved(t, f.feature), linked.Toplevel)
		assert.Equal(t, resolved(t, paths.CommonDir), resolved(t, linked.CommonDir), "worktrees share the common git folder")
		assert.Equal(t, resolved(t, filepath.Dir(paths.Hooks)), resolved(t, filepath.Dir(linked.Hooks)))
	})

	t.Run("an unreadable folder", func(t *testing.T) {
		t.Parallel()

		_, err := g.CurrentBranch(t.Context(), filepath.Join(f.clone, "missing"))
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrGitCommandNotAllowed)
	})
}

// manifestRepo is a repository of manifests, built by newManifestRepo: go.mod, then
// go.sum, then a*b/package.json, then axb/package.json, then README.md, each committed
// alone with its name as the subject, pushed to the bare origin; then big/package.json,
// two mebibytes, committed only here.
type manifestRepo struct {
	git    *Git
	root   string
	origin string
	repo   string

	// mod is the commit that added go.mod, head the one that added README.md, and big the
	// one on top of it.
	mod  string
	head string
	big  string
}

// newManifestRepo builds a manifestRepo, or skips the test without git.
func newManifestRepo(t *testing.T) manifestRepo {
	t.Helper()

	env := testutil.Git(t)
	root := resolved(t, t.TempDir())
	m := manifestRepo{
		git: New(Config{Env: func() []string { return env }}), root: root,
		origin: filepath.Join(root, "origin.git"), repo: filepath.Join(root, "repo"),
	}

	testutil.RunGit(t, root, "-c", "init.defaultBranch="+mainBranch, "init", "-q", "--bare", m.origin)
	testutil.InitRepo(t, m.repo)

	m.mod = testutil.Commit(t, m.repo, goMod, "module example.com/m\n")
	testutil.Commit(t, m.repo, goSum, "example.com/x v1.0.0 h1:abc=\n")
	testutil.Commit(t, m.repo, "a*b/package.json", "{}\n")
	testutil.Commit(t, m.repo, "axb/package.json", "{\"name\": \"x\"}\n")
	m.head = testutil.Commit(t, m.repo, "README.md", "readme\n")

	testutil.RunGit(t, m.repo, "remote", "add", "origin", m.origin)
	testutil.RunGit(t, m.repo, "push", "-q", "-u", "origin", mainBranch)

	m.big = testutil.Commit(t, m.repo, "big/package.json", strings.Repeat("x", 2<<20))

	return m
}

// TestReadsManifestsInARealClone runs the reads Deps makes against real git: the commit a
// branch on origin names, a commit's tree, the newest commit to change a manifest or its
// lockfile, a blob's contents, whether a clone is shallow, and where FETCH_HEAD is.
func TestReadsManifestsInARealClone(t *testing.T) {
	t.Parallel()

	m := newManifestRepo(t)
	g, ctx := m.git, t.Context()

	tip, err := g.TrackingCommit(ctx, m.repo, mainBranch)
	require.NoError(t, err)
	assert.Equal(t, m.head, tip, "origin's main as last pushed, not the commit on top")

	tip, err = g.TrackingCommit(ctx, m.repo, "nope")
	require.NoError(t, err)
	assert.Empty(t, tip)

	entries, err := g.Tree(ctx, m.repo, m.big, nil)
	require.NoError(t, err)

	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
	}

	assert.Equal(t, []string{"README.md", "a*b/package.json", "axb/package.json", "big/package.json", goMod, goSum}, paths)

	mod := strings.TrimSpace(testutil.RunGit(t, m.repo, "rev-parse", m.big+":go.mod"))
	assert.Equal(t, TreeEntry{Path: goMod, Mode: "100644", Type: blobType, Object: mod, Size: 21}, entries[4])
	assert.True(t, entries[4].Regular())
	assert.Equal(t, int64(2<<20), entries[3].Size)

	kept, err := g.Tree(ctx, m.repo, m.big, func(path string) bool { return strings.HasSuffix(path, goMod) })
	require.NoError(t, err)
	assert.Equal(t, entries[4:5], kept)

	contents, err := g.Blob(ctx, m.repo, mod)
	require.NoError(t, err)
	assert.Equal(t, "module example.com/m\n", string(contents))

	_, err = g.Blob(ctx, m.repo, entries[3].Object)
	require.ErrorIs(t, err, execpath.ErrOutputLimit, "git is stopped past the cap")
}

func TestReadsTheNewestChangeToAManifest(t *testing.T) {
	t.Parallel()

	m := newManifestRepo(t)

	for _, tt := range []struct {
		name, from, manifest, lockfile, want string
	}{
		{name: "the manifest alone", from: m.head, manifest: goMod, want: goMod},
		{name: "its lockfile changed since", from: m.head, manifest: goMod, lockfile: goSum, want: goSum},
		{name: "from before the lockfile", from: m.mod, manifest: goMod, lockfile: goSum, want: goMod},
		{
			name: "a folder named like a pattern is only itself", from: m.head, manifest: "a*b/package.json",
			want: "a*b/package.json",
		},
		{name: "a newer commit elsewhere doesn't count", from: m.big, manifest: goMod, want: goMod},
		{name: "a path no commit changed", from: m.head, manifest: "web/go.mod"},
	} {
		got, err := m.git.LastChange(t.Context(), m.repo, tt.from, tt.manifest, tt.lockfile)
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, got.Subject, tt.name)
		assert.Equal(t, tt.want == "", got.At.IsZero(), tt.name)
	}
}

func TestReadsAShallowCloneAndWhenItFetched(t *testing.T) {
	t.Parallel()

	m := newManifestRepo(t)
	shallow := filepath.Join(m.root, "shallow")
	testutil.RunGit(t, m.root, "clone", "-q", "--depth", "1", "file://"+m.origin, shallow)

	yes, err := m.git.Shallow(t.Context(), shallow)
	require.NoError(t, err)
	assert.True(t, yes)

	yes, err = m.git.Shallow(t.Context(), m.repo)
	require.NoError(t, err)
	assert.False(t, yes)

	got, err := m.git.LastChange(t.Context(), shallow, m.head, goMod, goSum)
	require.NoError(t, err)
	assert.Equal(t, "README.md", got.Subject, "the history stops at the shallow commit, which reads as the first")

	fetchHead, err := m.git.FetchHead(t.Context(), m.repo)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(m.repo, ".git", "FETCH_HEAD"), fetchHead)

	_, err = os.Lstat(fetchHead)
	require.ErrorIs(t, err, fs.ErrNotExist, "a clone that never fetched has none")

	testutil.RunGit(t, shallow, "fetch", "-q", "origin")

	fetchHead, err = m.git.FetchHead(t.Context(), shallow)
	require.NoError(t, err)

	_, err = os.Lstat(fetchHead)
	require.NoError(t, err, "every fetch writes it")
}

func TestIndexLocked(t *testing.T) {
	t.Parallel()

	env := testutil.Git(t)
	dir := filepath.Join(t.TempDir(), "clone")
	testutil.InitRepo(t, dir)

	g := New(Config{Env: func() []string { return env }})

	locked, err := g.IndexLocked(t.Context(), dir)
	require.NoError(t, err)
	assert.False(t, locked)

	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "index.lock"), nil, 0o600))

	locked, err = g.IndexLocked(t.Context(), dir)
	require.NoError(t, err)
	assert.True(t, locked)
}

func TestReadsSigningConfig(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	got, err := f.git.Signing(t.Context(), f.clone)
	require.NoError(t, err)
	assert.Equal(t, Signing{}, got)
	assert.False(t, got.Signed())

	testutil.RunGit(t, f.clone, "config", "tag.gpgSign", "yes")
	testutil.RunGit(t, f.clone, "config", "gpg.format", "ssh")
	testutil.RunGit(t, f.clone, "config", "user.signingkey", "~/keys/signing.pub")

	got, err = f.git.Signing(t.Context(), f.clone)
	require.NoError(t, err)
	assert.Equal(t, Signing{SignTags: true, Format: "ssh", Key: "~/keys/signing.pub"}, got, "git reads yes as true")
	assert.True(t, got.Signed())

	testutil.RunGit(t, f.clone, "config", "tag.gpgSign", "false")
	testutil.RunGit(t, f.clone, "config", "tag.forceSignAnnotated", "1")

	got, err = f.git.Signing(t.Context(), f.clone)
	require.NoError(t, err)
	assert.Equal(t, Signing{SignAnnotated: true, Format: "ssh", Key: "~/keys/signing.pub"}, got)
	assert.True(t, got.Signed())

	testutil.RunGit(t, f.clone, "config", "tag.forceSignAnnotated", "maybe")

	_, err = f.git.Signing(t.Context(), f.clone)
	require.Error(t, err, "a value git can't read as a boolean")
}

func TestReadsAnSSHCommandBeforeAskingOrigin(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	// origin is a local folder, so git runs no ssh; the clone's choice only has to be
	// read and the answer still come back.
	testutil.RunGit(t, f.clone, "config", "core.sshCommand", "ssh -o IdentityAgent=none")

	got, err := f.git.RemoteVersionTags(t.Context(), f.clone)
	require.NoError(t, err)
	assert.Equal(t, []string{"v1.0.0", "v1.1.0"}, got)
}

func TestReadsHooksMovedByHooksPath(t *testing.T) {
	t.Parallel()

	env := testutil.Git(t)
	g := New(Config{Env: func() []string { return env }})
	repo := filepath.Join(t.TempDir(), "repo")
	sub := filepath.Join(repo, "sub")

	testutil.InitRepo(t, repo)
	require.NoError(t, os.Mkdir(sub, 0o700))

	shared := t.TempDir()
	testutil.RunGit(t, repo, "config", "core.hooksPath", shared)

	got, err := g.HooksDir(t.Context(), repo)
	require.NoError(t, err)
	assert.Equal(t, shared, got, "core.hooksPath is left alone, so git names the real folder")

	testutil.RunGit(t, repo, "config", "core.hooksPath", "githooks")

	paths, err := g.HookPaths(t.Context(), sub)
	require.NoError(t, err)
	assert.Equal(t, resolved(t, repo), paths.Toplevel)
	assert.Equal(t, filepath.Join(repo, "githooks"), paths.Hooks, "a relative hooksPath is the top folder's")
	assert.Equal(t, filepath.Join(repo, ".git"), paths.CommonDir)
}

func TestReadsANewRepository(t *testing.T) {
	t.Parallel()

	env := testutil.Git(t)
	g := New(Config{Env: func() []string { return env }})
	repo := filepath.Join(t.TempDir(), "repo")

	testutil.InitRepo(t, repo)

	branch, err := g.CurrentBranch(t.Context(), repo)
	require.NoError(t, err)
	assert.Equal(t, mainBranch, branch, "a branch with no commits yet is still the current one")

	local, err := g.LocalBranch(t.Context(), repo, mainBranch)
	require.NoError(t, err)
	assert.Empty(t, local)

	tags, err := g.LocalVersionTags(t.Context(), repo)
	require.NoError(t, err)
	assert.Empty(t, tags)

	_, err = g.RemoteRefs(t.Context(), repo)
	require.Error(t, err, "there is no origin to ask")

	head, err := g.OriginHead(t.Context(), repo)
	require.NoError(t, err)
	assert.Empty(t, head, "no origin, so no origin HEAD")
}

func TestReadsOriginHead(t *testing.T) {
	t.Parallel()

	env := testutil.Git(t)
	g := New(Config{Env: func() []string { return env }})
	root := t.TempDir()
	origin, repo := filepath.Join(root, "origin.git"), filepath.Join(root, "repo")

	testutil.RunGit(t, root, "-c", "init.defaultBranch=trunk", "init", "-q", "--bare", origin)
	testutil.InitRepo(t, repo)
	testutil.Commit(t, repo, "one.txt", "one\n")
	testutil.RunGit(t, repo, "switch", "-q", "-c", "trunk")
	testutil.RunGit(t, repo, "remote", "add", "origin", origin)
	testutil.RunGit(t, repo, "push", "-q", "-u", "origin", "trunk")
	testutil.RunGit(t, repo, "switch", "-q", "-c", "feature")

	head, err := g.OriginHead(t.Context(), repo)
	require.NoError(t, err)
	assert.Empty(t, head, "a pushed branch sets no origin HEAD")

	testutil.RunGit(t, repo, "remote", "set-head", "origin", "trunk")

	head, err = g.OriginHead(t.Context(), repo)
	require.NoError(t, err)
	assert.Equal(t, "trunk", head, "read from the clone's own ref, on any branch")

	cloned := filepath.Join(root, "cloned")
	testutil.RunGit(t, root, "clone", "-q", origin, cloned)

	head, err = g.OriginHead(t.Context(), cloned)
	require.NoError(t, err)
	assert.Equal(t, "trunk", head, "git clone writes it")
}

func TestWorktreesAndTipsAreAllACloneHolds(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	ctx := t.Context()

	folders, err := f.git.Worktrees(ctx, f.clone)
	require.NoError(t, err)
	require.Len(t, folders, 3)
	assert.Equal(t, paths.Resolved(f.clone), paths.Resolved(folders[0]), "its own first")

	for i, folder := range folders {
		folders[i] = paths.Resolved(folder)
	}

	assert.ElementsMatch(t, []string{paths.Resolved(f.clone), paths.Resolved(f.feature), paths.Resolved(f.detached)}, folders)

	tips, err := f.git.Tips(ctx, f.clone)
	require.NoError(t, err)
	assert.Equal(t, Tips{Branches: map[string]string{
		"refs/heads/main": f.third, "refs/heads/feature": f.third, "refs/remotes/origin/main": f.second,
	}}, tips)

	testutil.RunGit(t, f.clone, "stash", "push", "-q")

	tips, err = f.git.Tips(ctx, f.feature)
	require.NoError(t, err)
	assert.True(t, tips.Stashed, "from any of its worktrees")
	assert.Len(t, tips.Branches, 3, "and the stash is no branch")
}

func TestTipsRefusesAnAnswerItCantRead(t *testing.T) {
	t.Parallel()

	tips, err := parseTips(nil)
	require.NoError(t, err)
	assert.Empty(t, tips.Branches)

	for _, out := range []string{"nonsense\n", "123 refs/heads/main\n", strings.Repeat("a", 40) + " \n"} {
		_, err = parseTips([]byte(out))
		require.ErrorIs(t, err, errOutput, out)
	}
}
