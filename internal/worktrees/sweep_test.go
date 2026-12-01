package worktrees

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worklog"
)

// sweepFixture is a clone with one agent worktree of each kind the sweep tells apart.
type sweepFixture struct {
	repo     string
	gh       *fakeGitHub
	launches *fakeLaunches

	launchedPR, commitLinked, nameOnly, unlaunchedIssue, launchedIssue, changed, open string
}

// sweepWorktrees are the sweep fixture's agent worktrees, in the order it makes them, each
// with the remote-tracking branch its head is pushed to, "" for none.
func sweepWorktrees() [][2]string {
	return [][2]string{
		{"pr-1", "one"},
		{"pr-2", ""},
		{"pr-3", "three"},
		{"issue-4", "four"},
		{"issue-5", "five"},
		{"pr-6", "six"},
		{"pr-7", "seven"},
	}
}

// sweepRepos are the clone and agent worktrees newSweepFixture starts from, built once for
// the test binary by buildSweep and copied into each env that asks for them.
var sweepRepos = testutil.NewGitTemplate(buildSweep) //nolint:gochecknoglobals // built once for the whole test binary

// buildSweep builds, under the clone root, example-repo, whose origin is
// github.com/acme-org/example-repo, with each of sweepWorktrees as agentWorktree makes it,
// pushed as pushed records it, and returns each worktree's head by its name.
func buildSweep(b *testutil.GitBuild) map[string]string {
	repo := filepath.Join("projects", "example-repo")
	initOneCommit(b, repo, true)

	heads := map[string]string{}

	for _, wt := range sweepWorktrees() {
		name, as := wt[0], wt[1]
		path := filepath.Join(repo, ".claude", "worktrees", name)

		b.Git(repo, "worktree", "add", "-q", "-b", ownBranchPrefix+name, filepath.Join(b.Root, path))
		heads[name] = b.Commit(path, "fix.txt", name+"\n")

		if as != "" {
			b.Git(repo, "update-ref", "refs/remotes/origin/"+as, heads[name])
		}
	}

	return heads
}

// newSweepFixture copies the sweep's clone and agent worktrees into the env's home, under
// its folder's resolved path, which git's own worktree add records, and sets up what
// GitHub and the app's launches know of each.
func newSweepFixture(t *testing.T, e *env) *sweepFixture {
	t.Helper()

	heads := sweepRepos.Copy(t, resolvedPath(e.home))
	f := &sweepFixture{repo: filepath.Join(e.root, "example-repo"), gh: &fakeGitHub{}, launches: &fakeLaunches{}}
	worktree := func(name string) string { return filepath.Join(f.repo, ".claude", "worktrees", name) }

	// Launched by the app, and its pull request merged: cleaned up.
	f.launchedPR = worktree("pr-1")
	f.gh.set("example-repo", 1, pr(ItemMerged, "a different head"))
	f.launches.records = append(f.launches.records, launchOf(f.repo, "pr-1", item.KindPR, 1))

	// Not launched by the app, but HEAD is the merged pull request's head: cleaned up.
	f.commitLinked = worktree("pr-2")
	f.gh.set("example-repo", 2, pr(ItemMerged, heads["pr-2"]))

	// Not launched, and linked by its name alone: finished, but left for the user.
	f.nameOnly = worktree("pr-3")
	f.gh.set("example-repo", 3, pr(ItemMerged, "a different head"))

	// An issue not launched by the app: left for the user.
	f.unlaunchedIssue = worktree("issue-4")
	f.gh.set("example-repo", 4, closedIssue())

	// An issue the app launched, now closed: cleaned up.
	f.launchedIssue = worktree("issue-5")
	f.gh.set("example-repo", 5, closedIssue())
	f.launches.records = append(f.launches.records, launchOf(f.repo, "issue-5", item.KindIssue, 5))

	// Merged, but it holds uncommitted changes: needs a look.
	f.changed = worktree("pr-6")
	dirty(t, f.changed)
	f.gh.set("example-repo", 6, pr(ItemMerged, heads["pr-6"]))
	f.launches.records = append(f.launches.records, launchOf(f.repo, "pr-6", item.KindPR, 6))

	// Still open: nothing to do.
	f.open = worktree("pr-7")
	f.gh.set("example-repo", 7, pr(ItemOpen, heads["pr-7"]))

	return f
}

func TestSweepCleansUpMergedAndClosedWork(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newSweepFixture(t, e)
	events := &testutil.Events{}
	svc := e.linked(linkDeps{gh: f.gh, launches: f.launches, events: events, auto: true})

	assert.Zero(t, svc.LastSweep().Seq, "no sweep yet")

	report := svc.Sweep(t.Context())

	assert.Equal(t, 1, report.Seq)
	assert.True(t, report.Enabled)
	assert.Empty(t, report.Error)
	assert.Equal(t, listedAt().Format(time.RFC3339), report.At)
	assert.Empty(t, report.Failed)
	assert.Equal(t, 3, report.Leftover, "pr-3 and issue-4 are finished but left for the user, and pr-6 needs a look")
	assert.Equal(t, 4, report.WorktreeCount, "the four agent worktrees the sweep kept")

	cleaned := make([]string, 0, len(report.Cleaned))
	for _, r := range report.Cleaned {
		cleaned = append(cleaned, r.Item)
		assert.True(t, r.Removed)
	}

	assert.ElementsMatch(t, []string{"acme-org/example-repo#1", "acme-org/example-repo#2", "acme-org/example-repo#5"}, cleaned)

	paths := gitWorktreePaths(t, f.repo)
	for _, gone := range []string{f.launchedPR, f.commitLinked, f.launchedIssue} {
		assert.NotContains(t, paths, resolvedPath(gone))
	}

	for _, kept := range []string{f.nameOnly, f.unlaunchedIssue, f.changed, f.open} {
		assert.Contains(t, paths, resolvedPath(kept))
	}

	assert.NotContains(t, branches(t, f.repo), "worktree-pr-1")
	assert.ElementsMatch(t, []string{"example-repo/pr-1", "example-repo/pr-2", "example-repo/issue-5"}, f.launches.forgotten,
		"pr-2, linked by its commit, was recorded when found and forgotten when cleaned up")

	for _, r := range f.launches.all() {
		assert.NotContains(t, []string{"pr-1", "pr-2", "issue-5"}, r.Worktree, "no record names a removed worktree")

		if r.Worktree != "pr-6" {
			assert.Zero(t, r.Launches, "a worktree recorded when found counts no launch, so the sweep stays careful with it")
		}
	}

	assert.Equal(t, []event.Event{event.WorktreesUpdated{}}, events.All())
	assert.Equal(t, report, svc.LastSweep())

	again := svc.Sweep(t.Context())
	assert.Equal(t, 2, again.Seq)
	assert.Empty(t, again.Cleaned)
	assert.Equal(t, 3, again.Leftover)
	assert.Equal(t, 1, events.Count(), "nothing changed, so nobody is told")
}

func TestSweepOnlyCountsWhenAutomaticCleanupIsOff(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newSweepFixture(t, e)
	svc := e.linked(linkDeps{gh: f.gh, launches: f.launches})

	report := svc.Sweep(t.Context())
	assert.False(t, report.Enabled)
	assert.Empty(t, report.Cleaned)
	assert.Equal(t, 6, report.Leftover, "every finished worktree, and pr-6")
	assert.Equal(t, 7, report.WorktreeCount)
	assert.Len(t, gitWorktreePaths(t, f.repo), 8, "the main worktree and all seven agent worktrees stay")
}

func TestSweepCountsTheWorktreesOfEveryClone(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	plain := e.newRepo(t, "plain")
	feature := addWorktree(t, plain, filepath.Join(e.home, "wt", "feature"), "feature")
	events := &testutil.Events{}
	svc := e.linked(linkDeps{gh: &fakeGitHub{}, events: events, auto: true})

	report := svc.Sweep(t.Context())
	assert.Empty(t, report.Error)
	assert.Equal(t, 1, report.WorktreeCount, "a clone without agent worktrees still counts, though git never runs in it")
	assert.Equal(t, 1, events.Count(), "the first count is news")

	svc.Sweep(t.Context())
	assert.Equal(t, 1, events.Count(), "the same count is not")

	addWorktree(t, plain, filepath.Join(e.home, "wt", "second"), "second")
	assert.Equal(t, 2, svc.Sweep(t.Context()).WorktreeCount)
	assert.Equal(t, 2, events.Count(), "a new worktree is news")

	testutil.RunGit(t, plain, "worktree", "remove", feature)
	assert.Equal(t, 1, svc.Sweep(t.Context()).WorktreeCount)
	assert.Equal(t, 3, events.Count(), "so is one removed")
}

func TestCountWorktrees(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	wt := filepath.Join(e.home, "wt")

	// Two linked worktrees outside the root, one of them gone from disk but still
	// registered, as git lists it until pruned.
	alpha := e.newRepo(t, "alpha")
	addWorktree(t, alpha, filepath.Join(wt, "alpha-one"), "one")
	require.NoError(t, os.RemoveAll(addWorktree(t, alpha, filepath.Join(wt, "alpha-gone"), "gone")))

	// A linked worktree under the root counts with its clone, once, and so does the clone
	// reached through a symlink.
	addWorktree(t, alpha, filepath.Join(e.root, "alpha-wt"), "alpha-wt")
	require.NoError(t, os.Symlink(alpha, filepath.Join(e.root, "alpha-link")))

	// A registration without a gitdir file, which git does not list.
	require.NoError(t, os.MkdirAll(filepath.Join(alpha, ".git", "worktrees", "half-made"), 0o700))

	// A linked worktree under the root of a repository outside it brings that
	// repository's worktrees, as a listing shows them.
	outside := filepath.Join(e.home, "outside")
	testutil.InitRepo(t, outside)
	testutil.RunGit(t, outside, "commit", "-q", "--allow-empty", "-m", "init")
	addWorktree(t, outside, filepath.Join(e.root, "outside-wt"), "outside-wt")
	addWorktree(t, outside, filepath.Join(wt, "outside-two"), "outside-two")

	// Not counted: a clone without linked worktrees, a hidden clone, a directory that is
	// not a clone, and a .git file that points nowhere.
	e.newRepo(t, "beta")
	addWorktree(t, e.newRepo(t, ".hidden"), filepath.Join(wt, "hidden-wt"), "hidden")
	require.NoError(t, os.MkdirAll(filepath.Join(e.root, "notes"), 0o700))

	broken := filepath.Join(e.root, "broken")
	require.NoError(t, os.MkdirAll(broken, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(broken, ".git"), []byte("not a pointer\n"), 0o600))

	assert.Equal(t, 5, countWorktrees(cloneDirs(t, e.root)), "alpha's three and outside's two")
	assert.Equal(t, e.list(t).WorktreeCount, countWorktrees(cloneDirs(t, e.root)), "as a listing counts them")
	assert.Zero(t, countWorktrees(cloneDirs(t, filepath.Join(e.root, "missing"))))
}

func TestSweepReportsWhatItCouldNotRemove(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	repo := e.newGitHubRepo(t, "example-repo")
	path, head := agentWorktree(t, repo, "pr-1")
	gh := &fakeGitHub{}
	gh.set("example-repo", 1, pr(ItemMerged, head))

	// git reports the worktree's commit as of the listing; a commit made by the time it
	// is removed keeps it.
	svc := e.linked(linkDeps{gh: gh, auto: true})
	svc.run = scriptedGit(e.git, func(sub []string) (reply, bool) {
		if startsWith(sub, "worktree remove") {
			return reply{stderr: "fatal: '" + path + "' contains modified or untracked files, use --force to delete it", err: exitError{code: 128}}, true
		}

		return reply{}, false
	})

	report := svc.Sweep(t.Context())
	require.Len(t, report.Failed, 1)
	assert.Equal(t, reasonDirty, report.Failed[0].Reason)
	assert.Equal(t, 1, report.Leftover, "a worktree the sweep could not remove still needs the user")
}

func TestSweepForgetsLaunchesWhoseWorktreeIsGone(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	repo := e.newGitHubRepo(t, "example-repo")
	kept, head := agentWorktree(t, repo, "pr-1")
	pushed(t, repo, "one", head)
	removed, _ := agentWorktree(t, repo, "pr-2")
	testutil.RunGit(t, repo, "worktree", "remove", removed)

	elsewhere := filepath.Join(e.home, "elsewhere", "example-repo")
	require.NoError(t, os.MkdirAll(elsewhere, 0o700))

	launches := &fakeLaunches{records: []worklog.Record{
		launchOf(repo, "pr-1", item.KindPR, 1),
		launchOf(repo, "pr-2", item.KindPR, 2),
		launchOf(filepath.Join(e.root, "deleted-clone"), "pr-3", item.KindPR, 3),
		launchOf(elsewhere, "pr-4", item.KindPR, 4),
	}}

	gh := &fakeGitHub{}
	gh.set("example-repo", 1, pr(ItemOpen, head))

	e.linked(linkDeps{gh: gh, launches: launches, auto: true}).Sweep(t.Context())

	assert.ElementsMatch(t, []string{"example-repo/pr-2", "deleted-clone/pr-3"}, launches.forgotten,
		"a live worktree and a clone outside the root keep their records")
	assert.Contains(t, gitWorktreePaths(t, repo), resolvedPath(kept))
}

func TestSweepForgetsLaunchesWhenNoCloneIsLeft(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	launches := &fakeLaunches{records: []worklog.Record{launchOf(filepath.Join(e.root, "gone"), "pr-1", item.KindPR, 1)}}

	report := e.linked(linkDeps{gh: &fakeGitHub{}, launches: launches, auto: true}).Sweep(t.Context())
	assert.Empty(t, report.Error)
	assert.Zero(t, report.Leftover)
	assert.Equal(t, []string{"gone/pr-1"}, launches.forgotten)

	launches = &fakeLaunches{records: []worklog.Record{launchOf(filepath.Join(e.root, "gone"), "pr-1", item.KindPR, 1)}, forgetErr: errFakeLaunches}
	e.linked(linkDeps{gh: &fakeGitHub{}, launches: launches}).Sweep(t.Context())
	assert.Empty(t, launches.forgotten, "a failure to forget is only logged")
}

func TestSweepErrors(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	repo := e.newGitHubRepo(t, "example-repo")
	agentWorktree(t, repo, "pr-1")

	events := &testutil.Events{}
	gh := &fakeGitHub{err: errFakeGitHub}
	svc := e.linked(linkDeps{gh: gh, events: events, auto: true})

	report := svc.Sweep(t.Context())
	assert.Contains(t, report.Error, errFakeGitHub.Error())
	assert.Empty(t, report.Cleaned)
	assert.Equal(t, 1, events.Count(), "a new error is news")

	svc.settings = fakeSettings{err: errFakeSettings}

	report = svc.Sweep(t.Context())
	assert.Equal(t, uierr.Message(errFakeSettings), report.Error, "the report says what the user is told")
	assert.NotEmpty(t, report.At)

	svc.settings = fakeSettings{root: cloneRoot, auto: true}
	svc.run = scriptedGit(e.git, func(sub []string) (reply, bool) {
		if startsWith(sub, "worktree list") {
			return reply{err: errFakeStart}, true
		}

		return reply{}, false
	})

	report = svc.Sweep(t.Context())
	assert.Contains(t, report.Error, errFakeStart.Error())
}

func TestSweepClones(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	agent := e.newGitHubRepo(t, "agent")
	agentWorktree(t, agent, "pr-1")

	empty := e.newRepo(t, "empty")
	require.NoError(t, os.MkdirAll(filepath.Join(empty, ".claude", "worktrees"), 0o700))

	plain := e.newRepo(t, "plain")
	addWorktree(t, plain, filepath.Join(e.home, "wt", "plain"), "feature")

	recorded := e.newRepo(t, "recorded")

	hidden := filepath.Join(e.root, ".hidden")
	require.NoError(t, os.MkdirAll(filepath.Join(hidden, ".claude", "worktrees", "pr-1"), 0o700))

	notRepo := filepath.Join(e.root, "not-a-repo")
	require.NoError(t, os.MkdirAll(filepath.Join(notRepo, ".claude", "worktrees", "pr-1"), 0o700))

	require.NoError(t, os.WriteFile(filepath.Join(e.root, "file.txt"), []byte("x"), 0o600))

	launches := []worklog.Record{
		launchOf(recorded, "pr-9", item.KindPR, 9),
		launchOf(agent, "pr-1", item.KindPR, 1),
		launchOf(filepath.Join(e.home, "outside"), "pr-2", item.KindPR, 2),
	}

	svc := e.linked(linkDeps{})
	root, err := filepath.EvalSymlinks(e.root)
	require.NoError(t, err)

	clones := svc.sweepClones(t.Context(), rootsOf(t, e.root), localrepos.Found{Dirs: cloneDirs(t, e.root)}, launches)

	names := make([]string, 0, len(clones))
	for _, c := range clones {
		names = append(names, filepath.Base(c.Path))
	}

	assert.Equal(t, []string{"agent", "recorded"}, names,
		"only clones with agent worktrees or records, each once; not plain, empty, hidden, or not a repository")
	assert.Equal(t, map[string]repo.Name{"origin": {Owner: "acme-org", Repo: "agent"}}, clones[0].Remotes)

	missing := filepath.Join(root, "missing")
	assert.Empty(t, svc.sweepClones(t.Context(), rootsOf(t, missing), localrepos.Found{Dirs: cloneDirs(t, missing)}, nil))
}

func TestAZeroSweeperIgnoresAWake(t *testing.T) {
	t.Parallel()

	assert.NotPanics(t, Sweeper{}.Wake, "a sweeper never made, the zero value, ignores a wake")
}

func TestSweeperRunsUntilCanceled(t *testing.T) {
	t.Parallel()

	// The bubble's clock moves only when every goroutine in it is blocked, so an hour's
	// interval takes no real time and the count of sweeps is exact.
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t)
		svc := e.linked(linkDeps{gh: &fakeGitHub{}})

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			NewSweeper(svc, func(context.Context) time.Duration { return time.Hour }).Run(ctx)
		}()

		synctest.Wait()
		assert.Equal(t, 1, svc.LastSweep().Seq, "it sweeps at once")

		time.Sleep(2*time.Hour + time.Second)
		synctest.Wait()
		assert.Equal(t, 3, svc.LastSweep().Seq, "and then on every tick")

		cancel()
		<-done
	})
}

// panickingSettings panics when read.
type panickingSettings struct{}

func (panickingSettings) Get(context.Context) (SweepSettings, error) { panic("settings exploded") }

func TestSweeperSurvivesAPanicAndLogsFailures(t *testing.T) {
	t.Parallel()

	var logs testutil.Logs

	logger := slog.New(slog.NewTextHandler(&logs, nil))

	synctest.Test(t, func(t *testing.T) {
		svc := NewService(Config{Settings: panickingSettings{}, Git: execpath.Exec{}, Logger: logger})

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			NewSweeper(svc, func(context.Context) time.Duration { return time.Hour }).Run(ctx)
		}()

		time.Sleep(time.Hour + time.Second)
		synctest.Wait()
		cancel()
		<-done
	})

	assert.Equal(t, 2, strings.Count(logs.String(), "worktree sweep panicked"), "a panicking sweep is logged and the next one still runs")

	// The log gets the error itself; the report, what the user is told about it.
	svc := NewService(Config{Settings: fakeSettings{err: errFakeSettings}, Git: execpath.Exec{}, Logger: logger})
	require.ErrorIs(t, svc.sweepOnce(t.Context()), errFakeSettings)
	assert.Equal(t, uierr.Message(errFakeSettings), svc.LastSweep().Error)
}

// reviewFixture is a clone with agent worktrees of open pull requests the user reviewed,
// or not, around the latest session the app launched in each, and one of a pull request
// closed without merging.
type reviewFixture struct {
	repo     string
	gh       *fakeGitHub
	launches *fakeLaunches

	reviewed, reviewedEarlier, reviewedDirty, reviewedUnpushed, reviewedUnlaunched, closed string
}

// reviewedPR is an open pull request's state on GitHub whose head is head, and which the
// user approved or requested changes on at at.
func reviewedPR(head string, at time.Time) ItemState {
	s := pr(ItemOpen, head)
	s.ReviewedAt = at

	return s
}

// newReviewFixture makes the review fixture's worktrees in a fresh clone of the env.
func newReviewFixture(t *testing.T, e *env) *reviewFixture {
	t.Helper()

	f := &reviewFixture{repo: e.newGitHubRepo(t, "example-repo"), gh: &fakeGitHub{}, launches: &fakeLaunches{}}
	after, before := listedAt().Add(5*time.Minute), listedAt().Add(-time.Hour)

	var head string

	// launched makes the agent worktree name for pull request number, records the app's
	// launch there at listedAt, and pushes its head unless kept is set.
	launched := func(name string, number int, kept bool) (string, string) {
		path, made := agentWorktree(t, f.repo, name)
		if !kept {
			pushed(t, f.repo, name, made)
		}

		f.launches.records = append(f.launches.records, launchOf(f.repo, name, item.KindPR, number))

		return path, made
	}

	// Reviewed after the latest session started, and holds nothing: finished.
	f.reviewed, head = launched("pr-1", 1, false)
	f.gh.set("example-repo", 1, reviewedPR(head, after))

	// Reviewed before the latest session started, as when it is reviewed again: open.
	f.reviewedEarlier, head = launched("pr-2", 2, false)
	f.gh.set("example-repo", 2, reviewedPR(head, before))

	// Reviewed, but it holds uncommitted changes: open, never "needs a look".
	f.reviewedDirty, head = launched("pr-3", 3, false)
	dirty(t, f.reviewedDirty)
	f.gh.set("example-repo", 3, reviewedPR(head, after))

	// Reviewed, but its commit isn't on GitHub, nor the pull request's head: open.
	f.reviewedUnpushed, _ = launched("pr-4", 4, true)
	f.gh.set("example-repo", 4, reviewedPR("a different head", after))

	// Reviewed, but the app launched no session there: open.
	f.reviewedUnlaunched, head = agentWorktree(t, f.repo, "pr-5")
	pushed(t, f.repo, "pr-5", head)
	f.gh.set("example-repo", 5, reviewedPR(head, after))

	// Closed without merging, and holds nothing: finished.
	f.closed, head = launched("pr-6", 6, false)
	f.gh.set("example-repo", 6, pr(ItemClosed, head))

	return f
}

// stagesOf lists svc's worktrees and returns each linked one's stage and whether its item
// counts as reviewed, by its folder's name.
func stagesOf(t *testing.T, svc *Service) map[string]string {
	t.Helper()

	snap, err := svc.List(t.Context())
	require.NoError(t, err)

	out := map[string]string{}

	for _, wt := range rows(snap.Repos) {
		if wt.Item != nil {
			out[filepath.Base(wt.Path)] = fmt.Sprintf("%s reviewed=%t", wt.Stage, wt.Item.Reviewed)
		}
	}

	return out
}

func TestReviewedPullRequestsWorktreesAreFinishedWhileCleanupAfterReviewingIsOn(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newReviewFixture(t, e)

	assert.Equal(t, map[string]string{
		"pr-1": "finished reviewed=true",
		"pr-2": "active reviewed=false",
		"pr-3": "active reviewed=true",
		"pr-4": "active reviewed=true",
		"pr-5": "active reviewed=false",
		"pr-6": "finished reviewed=false",
	}, stagesOf(t, e.linked(linkDeps{gh: f.gh, launches: f.launches, reviews: true})))

	assert.Equal(t, map[string]string{
		"pr-1": "active reviewed=false",
		"pr-2": "active reviewed=false",
		"pr-3": "active reviewed=false",
		"pr-4": "active reviewed=false",
		"pr-5": "active reviewed=false",
		"pr-6": "finished reviewed=false",
	}, stagesOf(t, e.linked(linkDeps{gh: f.gh, launches: f.launches})), "with the setting off, an open pull request is open")
}

func TestSweepCleansUpReviewedPullRequestsWithCleanupAfterReviewingAlone(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newReviewFixture(t, e)
	svc := e.linked(linkDeps{gh: f.gh, launches: f.launches, reviews: true})

	report := svc.Sweep(t.Context())

	assert.True(t, report.Enabled, "cleanup after reviewing is automatic cleanup too")
	assert.Empty(t, report.Failed)
	require.Len(t, report.Cleaned, 1)
	assert.Equal(t, "acme-org/example-repo#1", report.Cleaned[0].Item)
	assert.Equal(t, 1, report.Leftover, "pr-6, closed, is finished but left while cleanup after merging is off")

	paths := gitWorktreePaths(t, f.repo)
	assert.NotContains(t, paths, resolvedPath(f.reviewed))

	for _, kept := range []string{f.reviewedEarlier, f.reviewedDirty, f.reviewedUnpushed, f.reviewedUnlaunched, f.closed} {
		assert.Contains(t, paths, resolvedPath(kept))
	}

	assert.NotContains(t, branches(t, f.repo), "worktree-pr-1", "its own branch went with it, every commit on GitHub")
	assert.Contains(t, f.launches.forgotten, "example-repo/pr-1", "its record went with it, so a later review makes a new worktree")
}

func TestSweepCleansUpClosedPullRequestsAfterMergingAlone(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newReviewFixture(t, e)
	svc := e.linked(linkDeps{gh: f.gh, launches: f.launches, auto: true})

	report := svc.Sweep(t.Context())

	assert.Empty(t, report.Failed)
	require.Len(t, report.Cleaned, 1)
	assert.Equal(t, "acme-org/example-repo#6", report.Cleaned[0].Item, "a pull request closed without merging is done too")

	paths := gitWorktreePaths(t, f.repo)
	assert.NotContains(t, paths, resolvedPath(f.closed))
	assert.Contains(t, paths, resolvedPath(f.reviewed), "a reviewed pull request is open while cleanup after reviewing is off")
}
