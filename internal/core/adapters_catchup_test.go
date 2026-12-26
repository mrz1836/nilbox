package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/catchup"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/integrationprefs"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/localrepos/localrepostest"
	"github.com/mrz1836/nilbox/internal/manifests"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/scriptrun/scriptruntest"
	"github.com/mrz1836/nilbox/internal/scripts"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

var errCatchUp = errors.New("fake: failed")

// upgradeRepo is the repository the upgrade merges into.
var upgradeRepo = repo.Name{Owner: boundOwner, Repo: "sdk"} //nolint:gochecknoglobals // a constant name

// upgradeRig is the services a merged upgrade passes through, as core wires them, over real
// git: a clone of a bare repository that stands in for GitHub's, another clone that pushes
// to it, the inbox's outcomes, the catch-up, Repo scripts' pull, and the Deps page.
type upgradeRig struct {
	t       *testing.T
	home    string
	dir     string
	other   string
	events  *testutil.Events
	runs    *scriptruntest.Harness
	deps    *manifests.Service
	scripts *scripts.Service
	inbox   *catchUpOutcomes
	pulling *pullSwitch
	work    *cloneWork
}

// pullSwitch is the setting to pull after a merge.
type pullSwitch struct{ on bool }

func (s *pullSwitch) PullAfterMerge(context.Context) (bool, error) { return s.on, nil }

// scriptsOn is the settings with Repo scripts, and so Deps, turned on.
type scriptsOn struct{}

func (scriptsOn) Integrations(context.Context) (integrationprefs.Config, error) {
	cfg := integrationprefs.Decode(nil)
	cfg.Switches[integrationprefs.Scripts] = integrationprefs.SwitchOn

	return cfg, nil
}

// clonesIn lists the test's clones for the catch-up.
type clonesIn struct{ clones *localrepostest.Clones }

func (c clonesIn) CloneDirs(ctx context.Context) ([]string, error) {
	roots, err := c.clones.Roots(ctx)
	if err != nil {
		return nil, err
	}

	return c.clones.Dirs(ctx, roots)
}

// listedProcs are the processes running, or a failure to list them.
type listedProcs struct {
	list []procs.Process
	err  error
}

func (p listedProcs) Processes(context.Context) ([]procs.Process, error) { return p.list, p.err }

// namedAgents are the agents of the followed sessions' processes, by PID.
type namedAgents struct {
	named map[int]agent.ID
	err   error
}

func (n namedAgents) AgentProcesses(context.Context) (map[int]agent.ID, error) { return n.named, n.err }

// runFolders are the folders the routines' runs work in.
type runFolders []worktrees.RunFolder

func (r runFolders) RunFolders(context.Context) []worktrees.RunFolder { return r }

// newUpgradeRig builds an upgradeRig whose clone is level with GitHub.
func newUpgradeRig(t *testing.T) *upgradeRig {
	t.Helper()
	testutil.RequireGit(t)

	home := testutil.RealTempDir(t)
	r := &upgradeRig{
		t: t, home: home, dir: filepath.Join(home, "projects", "sdk"), other: filepath.Join(home, "other"),
		events: &testutil.Events{}, runs: scriptruntest.New(t, home, nil), pulling: &pullSwitch{on: true},
		work: &cloneWork{procs: listedProcs{}, agents: namedAgents{}, runs: runFolders{}},
	}

	bare := filepath.Join(home, "github.git")
	testutil.RunGit(t, home, "-c", "init.defaultBranch=main", "init", "-q", "--bare", bare)
	testutil.RunGit(t, home, "-c", "init.defaultBranch=main", "init", "-q", r.other)
	testutil.Commit(t, r.other, "go.mod", goModAt("v3.0.5"))
	testutil.RunGit(t, r.other, "remote", "add", "origin", bare)
	testutil.RunGit(t, r.other, "push", "-q", "origin", "main")
	testutil.RunGit(t, home, "clone", "-q", bare, r.dir)

	clones := localrepostest.New(filepath.Join(home, "projects"))
	clones.SetOrigin(r.dir, upgradeRepo)

	env := testutil.GitEnv(home)
	git := gitread.New(gitread.Config{Env: func() []string { return env }})
	moved := &clonesMoved{events: r.events}

	sweeps := worktrees.NewService(worktrees.Config{
		Git: execpath.Exec{Env: env}, Finder: git.GitFinder(), Guard: git, Home: home, Clones: r.runs.Locks,
	})
	r.scripts = scripts.NewService(scripts.Config{
		Clones: clones, BranchGit: git, Runs: r.runs.Engine, History: r.runs.Runs, DB: r.runs.DB,
		Settings: scriptsOn{}, Env: func() ([]string, bool) { return env, true }, Home: home,
		Working: func(ctx context.Context, dir string) (string, error) { return r.work.Working(ctx, dir) },
		Pulled:  moved.Pulled,
	})
	catching := catchup.NewService(catchup.Config{
		Clones: clonesIn{clones: clones}, Origins: clones, Git: git, Fetcher: worktrees.NewFetcher(sweeps),
		Puller: mergePuller{pulls: scripts.NewMergePulls(r.scripts)}, Switch: r.pulling, Listener: moved,
	})
	r.deps = manifests.NewService(manifests.Config{
		Clones: clones, Git: git, Upstream: depsUpstream{clones: catching}, DB: r.runs.DB, Home: home, Events: r.events,
	})
	moved.deps, moved.scripts = r.deps, r.scripts
	r.inbox = &catchUpOutcomes{clones: catching}

	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	ended := make(chan struct{})

	go func() {
		defer close(ended)

		catching.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-ended
	})

	return r
}

// goModAt is a go.mod that requires yaml at version.
func goModAt(version string) string {
	return "module github.com/acme-org/sdk\n\ngo 1.25.0\n\nrequire go.yaml.in/yaml/v3 " + version + "\n"
}

// merged merges an upgrade on GitHub, and has the inbox see it, returning its commit.
func (r *upgradeRig) merged() string {
	r.t.Helper()

	commit := testutil.Commit(r.t, r.other, "go.mod", goModAt("v3.0.6"))
	testutil.RunGit(r.t, r.other, "push", "-q", "origin", "main")

	r.inbox.Settle(r.t.Context(), []inbox.Outcome{{
		Kind: inbox.OutcomeMerged, Ref: item.Ref{Repo: upgradeRepo, Number: 146, Kind: item.KindPR},
		GitHub: inbox.GitHubFact{State: github.StateMerged, Base: "main"},
	}})

	return commit
}

// row is the clone's row on the Deps page as the window lists it, asking for no refresh.
func (r *upgradeRig) row() manifests.Clone {
	r.t.Helper()

	page, err := r.deps.List(r.t.Context(), false)
	require.NoError(r.t, err)
	require.Len(r.t, page.Clones, 1)

	return page.Clones[0]
}

// told waits until the window has been told, n times, that a clone moved.
func (r *upgradeRig) told(n int) {
	r.t.Helper()

	require.Eventually(r.t, func() bool {
		count := 0

		for _, e := range r.events.All() {
			if _, ok := e.(event.ClonesUpdated); ok {
				count++
			}
		}

		return count >= n
	}, 30*time.Second, 10*time.Millisecond)
}

// head is the commit the clone's own checkout is at.
func (r *upgradeRig) head() string {
	r.t.Helper()

	return strings.TrimSpace(testutil.RunGit(r.t, r.dir, "rev-parse", "HEAD"))
}

// TestAMergedUpgradeReachesDepsWithoutAClick is the whole of it: an upgrade merges on
// GitHub, and the clone, which last fetched before that, is pulled, and its row changed.
func TestAMergedUpgradeReachesDepsWithoutAClick(t *testing.T) {
	t.Parallel()

	r := newUpgradeRig(t)
	before := r.row()

	upgraded := r.merged()
	r.told(2) // the pull's end, and the catch-up's

	row := r.row()
	assert.NotEqual(t, before.Commit, row.Commit)
	assert.Equal(t, upgraded, row.Commit, "the page reads the merge, with no refresh asked")
	assert.Equal(t, upgraded, r.head(), "and the clone is at it")
	assert.Zero(t, row.Behind)
	assert.Empty(t, row.FetchError)
}

func TestAMergedUpgradeIsFetchedWhereItIsntPulled(t *testing.T) {
	t.Parallel()

	t.Run("the setting is off", func(t *testing.T) {
		t.Parallel()

		r := newUpgradeRig(t)
		r.pulling.on = false
		before := r.head()
		r.row()

		upgraded := r.merged()
		r.told(1)

		row := r.row()
		assert.Equal(t, upgraded, row.Commit, "the page reads the merge all the same")
		assert.Equal(t, before, r.head(), "the checkout is the user's")
		assert.Equal(t, 1, row.Behind)
		assert.Equal(t, "main", row.Branch)
		assert.Empty(t, row.HeldWhy)

		// The row's Pull brings it level, and the window hears of it.
		id, err := r.scripts.PullBranch(t.Context(), row.Dir, row.Branch)
		require.NoError(t, err)
		assert.Equal(t, scriptrun.StatusSucceeded, r.runs.Ended(id).Status)
		r.told(2)
		assert.Zero(t, r.row().Behind)
		assert.Equal(t, upgraded, r.head())
	})

	t.Run("an agent works in the clone", func(t *testing.T) {
		t.Parallel()

		r := newUpgradeRig(t)
		r.work.procs = listedProcs{list: []procs.Process{{PID: 7, Command: "2.1.319", Dir: r.dir}}}
		before := r.head()
		r.row()

		upgraded := r.merged()
		r.told(1)

		row := r.row()
		assert.Equal(t, upgraded, row.Commit)
		assert.Equal(t, before, r.head())
		assert.Equal(t, "Claude is running in the clone.", row.HeldWhy)
	})
}

func TestOnlyMergedPullRequestsReachTheCatchUp(t *testing.T) {
	t.Parallel()

	(*catchUpOutcomes)(nil).Settle(t.Context(), nil)
	(&catchUpOutcomes{}).Settle(t.Context(), []inbox.Outcome{{Kind: inbox.OutcomeMerged}})

	r := newUpgradeRig(t)
	ref := item.Ref{Repo: upgradeRepo, Number: 9, Kind: item.KindPR}
	r.inbox.Settle(t.Context(), []inbox.Outcome{
		{Kind: inbox.OutcomeSeenClosed, Ref: ref, GitHub: inbox.GitHubFact{State: github.StateClosed}},
		{Kind: inbox.OutcomeReviewed, Ref: ref},
		{
			Kind: inbox.OutcomeSeenClosed, Ref: item.Ref{Repo: upgradeRepo, Number: 9, Kind: item.KindIssue},
			GitHub: inbox.GitHubFact{State: github.StateClosed},
		},
	})

	time.Sleep(catchup.Settle + 200*time.Millisecond)
	assert.Zero(t, r.events.Count(), "nothing merged, so nothing is fetched")
}

func TestWhoWorksInAClone(t *testing.T) {
	t.Parallel()

	home := testutil.RealTempDir(t)
	clone := filepath.Join(home, "sdk")
	worktree := filepath.Join(clone, ".claude", "worktrees", "pr-7")
	inside := filepath.Join(clone, "internal")

	require.NoError(t, os.MkdirAll(filepath.Join(clone, ".git"), 0o700))
	require.NoError(t, os.MkdirAll(inside, 0o700))
	testutil.WriteFile(t, filepath.Join(worktree, ".git"), "gitdir: elsewhere\n")

	at := func(command, dir string) listedProcs {
		return listedProcs{list: []procs.Process{{PID: 7, PPID: 6, Command: command, Dir: dir}}}
	}

	for name, tt := range map[string]struct {
		work cloneWork
		want string
	}{
		"no one":                         {},
		"a shell":                        {work: cloneWork{procs: at("zsh", clone)}},
		"Claude Code started by hand":    {work: cloneWork{procs: at("claude", clone)}, want: "Claude is running in the clone"},
		"an agent in a folder of it":     {work: cloneWork{procs: at("claude", inside)}, want: "Claude is running in the clone"},
		"an agent in a worktree in it":   {work: cloneWork{procs: at("claude", worktree)}},
		"an agent in another clone":      {work: cloneWork{procs: at("claude", home)}},
		"Codex's daemon, which it keeps": {work: cloneWork{procs: listedProcs{list: []procs.Process{{PID: 7, PPID: 1, Command: string(agent.Codex), Dir: clone}}}}},
		"a session the app follows": {
			work: cloneWork{procs: at("node", clone), agents: namedAgents{named: map[int]agent.ID{7: agent.Codex}}},
			want: "Codex is running in the clone",
		},
		"a routine's run": {
			work: cloneWork{runs: runFolders{{Dir: clone, Agent: agent.Claude}}},
			want: "Claude is running in the clone in the background",
		},
		"a routine's run in a worktree": {work: cloneWork{runs: runFolders{{Dir: worktree, Agent: agent.Claude}}}},
		"an agent of a later build":     {work: cloneWork{runs: runFolders{{Dir: clone, Agent: "other"}}}, want: "An agent is running in the clone in the background"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := tt.work
			if w.procs == nil {
				w.procs = listedProcs{}
			}

			if w.agents == nil {
				w.agents = namedAgents{}
			}

			if w.runs == nil {
				w.runs = runFolders{}
			}

			got, err := w.Working(t.Context(), clone)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	_, err := cloneWork{procs: listedProcs{err: errCatchUp}, agents: namedAgents{}, runs: runFolders{}}.Working(t.Context(), clone)
	require.ErrorIs(t, err, errCatchUp, "no telling is no all-clear")

	_, err = cloneWork{procs: listedProcs{}, agents: namedAgents{err: errCatchUp}, runs: runFolders{}}.Working(t.Context(), clone)
	require.ErrorIs(t, err, errCatchUp)
}
