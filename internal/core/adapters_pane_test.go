package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/sessions/observe/claude"
	"github.com/mrz1836/nilbox/internal/sessions/observe/codex"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

const (
	paneScript  = "/data/launch/pr-7.command"
	paneDir     = "/w/pr-7"
	panePaneID  = "6d74cb82-0fcc-4963-ad1a-8a7442564ed5"
	panePanelID = "2da09cb1-5ae2-4e5e-8c26-d1baaa94c5c2"
)

// paneSettingsFake answers the settings a launch in Pane reads.
type paneSettingsFake struct {
	set settings.Settings
	err error
}

func (f paneSettingsFake) Get(context.Context) (settings.Settings, error) { return f.set, f.err }

// paneOpens is a fake of how a launch is opened, recording what it was given.
type paneOpens struct {
	mu      sync.Mutex
	launch  pane.Launch
	options pane.Options
	calls   int
	res     pane.Result
	err     error
}

func (p *paneOpens) open(_ context.Context, l pane.Launch, o pane.Options) (pane.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.launch, p.options, p.calls = l, o, p.calls+1

	return p.res, p.err
}

func paneAccessOver(opens *paneOpens, set settings.Settings) *paneAccess {
	return &paneAccess{prefs: paneSettingsFake{set: set}, open: opens.open, home: "/home/example"}
}

func TestEveryPaneErrorIsWordedForTheWindow(t *testing.T) {
	t.Parallel()

	const elsewhere = "Choose another terminal in Settings → Launching."

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			"not installed", pane.ErrNotInstalled,
			"Pane isn't installed. Install it, or choose another terminal in Settings → Launching.",
		},
		{
			"too old",
			pane.TooOldError{Have: "2.4.200"},
			"Pane 2.4.200 is older than 2.4.221, the oldest that keeps its analytics off when asked. " +
				"Update Pane, then launch again.",
		},
		{"did not start", pane.ErrDidNotStart, "Pane didn't start within 20 seconds. Open Pane once, then launch again."},
		{"never started", pane.ErrNeverStarted, "Pane didn't start within 20 seconds. Open Pane once, then launch again."},
		{
			"clone missing",
			pane.CloneError{Clone: "/work/clones/example-repo"},
			"Pane doesn't have example-repo yet. Add it in Pane, or turn on Add clones to Pane in Settings → Launching.",
		},
		{
			"refused",
			pane.RefusedError{Code: "ERR_X", Message: "No such worktree."},
			"Pane refused the launch: No such worktree.",
		},
		{
			"unreadable", pane.ErrUnreadable,
			"Pane answered in a way this version can't read. Update Pane and " + brand.Name + ", then try again.",
		},
		{
			"AGENTS.md", pane.ErrRepoAgentsMd,
			"Pane is set to write its instructions into your repositories' AGENTS.md files, which an agent could commit " +
				"into a pull request. Turn off \"Publish Pane instructions to AGENTS.md\" in Pane's settings, or " +
				"choose another terminal in Settings → Launching.",
		},
		{
			"shell",
			pane.ShellError{Shell: "/opt/homebrew/bin/nu"},
			"Pane runs your login shell, nu, and " + brand.Name + "'s launches need zsh, bash, sh, ksh, dash, or fish there. " +
				elsewhere,
		},
		{
			"no shell",
			pane.ShellError{},
			"No login shell could be found for Pane, and " + brand.Name + "'s launches need zsh, bash, sh, ksh, dash, or " +
				"fish there. Set one with chsh. " + elsewhere,
		},
		{
			"unreadable config", fmt.Errorf("%w: %w", pane.ErrConfigUnreadable, pane.ErrUnreadable),
			"Pane's settings file, ~/.pane/config.json, can't be read: it must be an ordinary file under 1 MiB holding " +
				"one JSON object. Repair or remove it while Pane is quit, or choose another terminal in Settings → Launching.",
		},
		{
			"unreadable Info.plist", fmt.Errorf("%w: %w", pane.ErrAppUnreadable, pane.ErrUnreadable),
			"Pane's version can't be read from its Info.plist, so it can't be checked. Reinstall Pane, or choose another " +
				"terminal in Settings → Launching.",
		},
		{
			"the launch's budget ran out", fmt.Errorf("waiting: %w", context.DeadlineExceeded),
			"Pane isn't answering. Wait a moment, or quit and reopen Pane, then launch again.",
		},
		{
			"archived holder", fmt.Errorf("%w: pane refused", pane.ErrArchivedHolder),
			"Pane keeps an archived pane for this folder and wouldn't bring it back. Restore or delete it under " +
				"Archived Panes in Pane, then launch again.",
		},
		{
			"not running", pane.ErrNotRunning,
			"Pane isn't answering. Wait a moment, or quit and reopen Pane, then launch again.",
		},
		{
			"not responding", fmt.Errorf("pane panes list: %w", pane.ErrNotResponding),
			"Pane isn't answering. Wait a moment, or quit and reopen Pane, then launch again.",
		},
		{
			"stopped before the tab was asked for", fmt.Errorf("pane repos list: %w", context.Canceled),
			"The launch was stopped before Pane was asked for its tab, so nothing started. Launch again.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := paneWords(tt.err, "example-repo")
			require.Error(t, got)
			assert.Equal(t, tt.want, uierr.Message(got))
			require.ErrorIs(t, got, tt.err, "the cause is kept for the logs")
		})
	}

	require.NoError(t, paneWords(nil, ""))

	assert.Equal(t, assert.AnError, paneWords(assert.AnError, ""), "any other error comes through as it was")
	assert.Equal(t, "Pane refused the launch: "+pane.RefusedError{Code: "agent-busy"}.Error()[len("Pane refused: "):],
		uierr.Message(paneWords(pane.RefusedError{Code: "agent-busy"}, "")), "a refusal with no message says its reason")
}

// TestAHostsLaunchIsFollowedForAsLongAsItsScriptCanStart pins the times a launch in Pane
// lives by, across the packages it passes through: the open's whole budget (core) ends
// before the deadline the launch writes into its script (terminal), the launch records that
// same deadline with the session (launcher, then core's ledger adapter), and each agent's
// follower counts the session as starting until just past it (sessions), though the
// agent's own grace after the launch is shorter.
func TestAHostsLaunchIsFollowedForAsLongAsItsScriptCanStart(t *testing.T) {
	t.Parallel()

	launchedAt := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	plan := launcher.Plan{
		Kind: item.KindPR, Number: 7, Agent: agent.Claude, Dir: "/w/pr-7", Binary: "/usr/local/bin/claude",
		RunOnce: &terminal.RunOnce{Message: "ended", LateMessage: "too late"},
	}

	files, err := launcher.WriteLaunchFiles(appdata.NewPaths(t.TempDir()), plan, "Review it", launchedAt, nil)
	require.NoError(t, err)

	script, err := os.ReadFile(files.Script)
	require.NoError(t, err)

	written := regexp.MustCompile(`-gt ([0-9]+) \]`).FindSubmatch(script)
	require.NotNil(t, written, "the script carries its deadline")

	unix, err := strconv.ParseInt(string(written[1]), 10, 64)
	require.NoError(t, err)

	deadline := time.Unix(unix, 0)
	assert.Equal(t, unix, files.StartBy.Unix(), "the deadline the launch records is the script's own")
	assert.Greater(t, deadline.Sub(launchedAt), terminal.PaneBudget,
		"a launch Pane reports as opened, however long the open took, is a script that can still start")

	ledger := sessions.NewLedger(sessions.Config{Store: sessions.NewStore(testutil.DB(t))})
	require.NoError(t, sessionLedger{ledger: ledger}.Started(t.Context(), launcher.StartedSession{
		ID: "s1", Agent: agent.Claude, Terminal: string(terminal.Pane), Owner: boundOwner, Name: ghRepo,
		Kind: item.KindPR, Number: 7, Dir: plan.Dir, LaunchedAt: launchedAt, StartBy: files.StartBy,
	}))

	followed, err := ledger.Get(t.Context(), "s1")
	require.NoError(t, err)

	for name, grace := range map[string]time.Duration{"Claude Code": claude.Grace, "Codex": codex.Grace} {
		assert.True(t, followed.Starting(deadline, grace), "%s's follower waits for a script started at its deadline",
			name)
		assert.False(t, followed.Starting(deadline.Add(sessions.StartMargin+time.Second), grace),
			"%s's follower gives up once the script can no longer start", name)
	}
}

func TestTheTerminalWithNoPaneLauncherIsWorded(t *testing.T) {
	t.Parallel()

	d, err := terminal.NewRegistry(&scriptOpener{id: terminal.Pane}).Get(terminal.Pane)
	require.NoError(t, err)
	assert.Equal(t, terminal.Pane, d.ID())
	assert.Equal(t, "This build can't reach Pane. Choose another terminal in Settings → Launching.",
		uierr.Message(terminal.ErrNoPaneLauncher))
}

func TestOpenLaunchHandsPaneTheLaunchAndAnswersWithTheRef(t *testing.T) {
	t.Parallel()

	opens := &paneOpens{res: pane.Result{PaneID: panePaneID, PanelID: panePanelID}}
	a := paneAccessOver(opens, settings.Settings{PaneAddsClones: true})

	got, err := a.OpenLaunch(t.Context(), terminal.Launch{
		Script: paneScript, Dir: "/work/wt/pr-7", Clone: "/work/example-repo", Agent: claudeID,
		Pane: "example-repo #7", Tab: "Claude · Review", Focus: true, Known: "6d74cb82/2da09cb1", Page: "https://github.com/x/y/pull/7",
	})
	require.NoError(t, err)
	assert.Equal(t, terminal.Opened{Ref: panePaneID + "/" + panePanelID}, got)

	assert.Equal(t, "cd ~ && '/data/launch/pr-7.command'", opens.launch.Command, "the driver's command")
	assert.Equal(t, "/work/wt/pr-7", opens.launch.Dir)
	assert.Equal(t, "/work/example-repo", opens.launch.Clone)
	assert.Equal(t, claudeID, string(opens.launch.Agent))
	assert.Equal(t, "example-repo #7", opens.launch.Pane)
	assert.Equal(t, "Claude · Review", opens.launch.Tab)
	assert.True(t, opens.launch.Focus)
	assert.Equal(t, "6d74cb82", opens.launch.KnownPane, "the pane half of the ref")
	assert.Equal(t, "https://github.com/x/y/pull/7", opens.launch.Page)
	assert.Equal(t, pane.Options{AddClones: true, Folder: brand.Name}, opens.options)
}

func TestOpenLaunchReadsTheAddClonesSettingEachTime(t *testing.T) {
	t.Parallel()

	opens := &paneOpens{res: pane.Result{PaneID: panePaneID, PanelID: panePanelID}}
	a := paneAccessOver(opens, settings.Settings{PaneAddsClones: false})

	_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: "/work/wt/pr-7"})
	require.NoError(t, err)
	assert.False(t, opens.options.AddClones)
	assert.Empty(t, opens.launch.KnownPane, "no ref, no pane")

	a.prefs = paneSettingsFake{set: settings.Settings{PaneAddsClones: true}}
	_, err = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: "/work/wt/pr-7", Known: "not a ref"})
	require.NoError(t, err)
	assert.True(t, opens.options.AddClones)
	assert.Empty(t, opens.launch.KnownPane, "a malformed ref reads as none")

	a.prefs = paneSettingsFake{err: assert.AnError}
	_, err = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: "/work/wt/pr-7"})
	require.ErrorIs(t, err, assert.AnError)
}

func TestOpenLaunchSaysWhenItAddedTheCloneAndWhenPaneDidNotConfirm(t *testing.T) {
	t.Parallel()

	opens := &paneOpens{res: pane.Result{PaneID: panePaneID, PanelID: panePanelID, CloneAdded: true}}
	a := paneAccessOver(opens, settings.Settings{PaneAddsClones: true})

	got, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir, Clone: "/work/example-repo"})
	require.NoError(t, err)
	assert.Equal(t, "Added example-repo to Pane so its items open there. Nothing in the clone was changed.", got.Notice)
	assert.False(t, got.Unconfirmed)

	opens.res = pane.Result{Unconfirmed: true}

	got, err = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})
	require.NoError(t, err)
	assert.Equal(t, terminal.Opened{
		Notice:      "Pane didn't confirm the new tab. It may still open; if no tab appears in Pane, launch again.",
		Unconfirmed: true,
	}, got, "no ref for a tab nobody confirmed")

	opens.res = pane.Result{PaneID: panePaneID, PanelID: panePanelID, CloneAdded: true, Unconfirmed: true}

	got, err = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir, Clone: "/c/r"})
	require.NoError(t, err)
	assert.Contains(t, got.Notice, "Added r to Pane")
	assert.Contains(t, got.Notice, "didn't confirm", "neither notice is lost")
}

func TestOpenLaunchWordsAnErrorFromPane(t *testing.T) {
	t.Parallel()

	opens := &paneOpens{err: pane.ErrNotInstalled}
	a := paneAccessOver(opens, settings.Settings{})

	_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})
	require.ErrorIs(t, err, pane.ErrNotInstalled)
	assert.Contains(t, uierr.Message(err), "Pane isn't installed.")
}

func TestTwoLaunchesOnOneFolderRunOneAfterTheOther(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var (
			running, most atomic.Int32
			order         []string
			mu            sync.Mutex
		)

		note := func(s string) {
			mu.Lock()
			defer mu.Unlock()

			order = append(order, s)
		}

		release := make(chan struct{})
		a := &paneAccess{prefs: paneSettingsFake{}, home: "/home/example"}
		a.open = func(_ context.Context, l pane.Launch, _ pane.Options) (pane.Result, error) {
			now := running.Add(1)
			most.Store(max(most.Load(), now))

			note("start " + l.Tab)

			<-release

			note("end " + l.Tab)
			running.Add(-1)

			return pane.Result{PaneID: panePaneID, PanelID: panePanelID}, nil
		}

		var wg sync.WaitGroup

		for _, tab := range []string{"first", "second"} {
			wg.Go(func() {
				_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir, Tab: tab})
				assert.NoError(t, err)
			})

			synctest.Wait()
		}

		assert.Equal(t, int32(1), running.Load(), "the second waits behind the first")

		release <- struct{}{}

		synctest.Wait()

		release <- struct{}{}

		wg.Wait()

		assert.Equal(t, int32(1), most.Load(), "never two at once on one folder")
		assert.Equal(t, []string{"start first", "end first", "start second", "end second"}, order)
		assert.Empty(t, a.folders, "an idle folder's lock is let go")
	})
}

func TestLaunchesOnDifferentFoldersDoNotWaitForEachOther(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var running atomic.Int32

		release := make(chan struct{})
		a := &paneAccess{prefs: paneSettingsFake{}, home: "/home/example"}
		a.open = func(context.Context, pane.Launch, pane.Options) (pane.Result, error) {
			running.Add(1)
			<-release

			return pane.Result{}, nil
		}

		var wg sync.WaitGroup

		for _, dir := range []string{paneDir, "/w/pr-8"} {
			wg.Go(func() {
				_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: dir})
				assert.NoError(t, err)
			})
		}

		synctest.Wait()
		assert.Equal(t, int32(2), running.Load())
		close(release)
		wg.Wait()
	})
}

func TestALaunchAndATidyUpOfOneFolderNeverInterleave(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		a := &paneAccess{prefs: paneSettingsFake{}, home: "/home/example"}
		a.open = func(context.Context, pane.Launch, pane.Options) (pane.Result, error) {
			<-release

			return pane.Result{}, nil
		}

		var (
			wg      sync.WaitGroup
			tidied  atomic.Bool
			elapsed atomic.Bool
		)

		var launchErr error

		wg.Go(func() {
			_, launchErr = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})

			elapsed.Store(true)
		})

		synctest.Wait()

		wg.Go(func() {
			assert.NoError(t, a.withFolder(t.Context(), paneDir, func() error {
				assert.True(t, elapsed.Load(), "the launch has finished before the tidy-up starts")
				tidied.Store(true)

				return nil
			}))
		})

		synctest.Wait()
		assert.False(t, tidied.Load(), "the tidy-up waits for the launch's Pane calls")

		close(release)
		wg.Wait()
		require.NoError(t, launchErr)
		assert.True(t, tidied.Load())
	})
}

func TestAWaitingLaunchStopsWhenItsContextEnds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		a := &paneAccess{prefs: paneSettingsFake{}, home: "/home/example"}

		var wg sync.WaitGroup

		wg.Go(func() {
			assert.NoError(t, a.withFolder(t.Context(), paneDir, func() error {
				<-hold

				return nil
			}))
		})

		synctest.Wait()

		ctx, cancel := context.WithCancel(t.Context())

		wg.Go(func() {
			assert.ErrorIs(t, a.withFolder(ctx, paneDir, func() error { return nil }), context.Canceled)
		})

		synctest.Wait()
		cancel()

		synctest.Wait()
		close(hold)
		wg.Wait()
		assert.Empty(t, a.folders)
	})
}

// installPane puts a Pane.app of the version in the rig's own Applications folder.
func installPane(t *testing.T, home, version string) {
	t.Helper()

	contents := filepath.Join(home, "Applications", "Pane.app", "Contents")
	require.NoError(t, os.MkdirAll(contents, 0o750))

	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleShortVersionString</key><string>` + version + `</string></dict></plist>`
	require.NoError(t, os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o600))
}

func TestReadinessChecksPane(t *testing.T) {
	t.Parallel()

	need := autopilot.Need{Kind: autopilot.NeedTerminal}

	newChecks := func(t *testing.T, version, shell string) (*readyChecks, string) {
		t.Helper()

		r := newRoutineRig(t)
		r.deps.registry = terminal.NewRegistry(&scriptOpener{id: terminal.Pane})
		r.deps.panes = &paneAccess{
			home: r.deps.home, env: []string{"SHELL=" + shell, "HOME=" + r.deps.home},
			dirs: []string{filepath.Join(r.deps.home, "Applications")},
		}

		_, err := r.settings.SetTerminal(t.Context(), terminal.Pane)
		require.NoError(t, err)

		if version != "" {
			installPane(t, r.deps.home, version)
		}

		return newReadyChecks(r.deps), r.deps.home
	}

	t.Run("not installed", func(t *testing.T) {
		t.Parallel()

		checks, _ := newChecks(t, "", "/bin/sh")
		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level)
		assert.Equal(t, "Pane", got.Label)
		assert.Equal(t, "isn't installed", got.Found)
		assert.Equal(t, "Choose another terminal in Settings → Launching.", got.Fix)
	})

	t.Run("ready", func(t *testing.T) {
		t.Parallel()

		checks, _ := newChecks(t, "2.4.269", "/bin/sh")
		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyOK, got.Level)
		assert.Equal(t, "installed", got.Found)
	})

	t.Run("too old", func(t *testing.T) {
		t.Parallel()

		checks, _ := newChecks(t, "2.4.200", "/bin/sh")
		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level)
		assert.Equal(t, "2.4.200 is older than 2.4.221, the oldest that keeps its analytics off when asked", got.Found)
		assert.Equal(t, "Update Pane.", got.Fix)
	})

	t.Run("a login shell outside the list", func(t *testing.T) {
		t.Parallel()

		nu := filepath.Join(t.TempDir(), "nu")
		require.NoError(t, os.WriteFile(nu, []byte("x"), 0o600))

		checks, _ := newChecks(t, "2.4.269", nu)
		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level)
		assert.Equal(t, "runs your login shell, nu, and "+brand.Name+"'s launches need zsh, bash, sh, ksh, dash, or fish there",
			got.Found)
		assert.Equal(t, "Choose another terminal in Settings → Launching.", got.Fix)
	})

	t.Run("Pane writing into AGENTS.md", func(t *testing.T) {
		t.Parallel()

		checks, home := newChecks(t, "2.4.269", "/bin/sh")
		require.NoError(t, os.MkdirAll(filepath.Join(home, ".pane"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(home, ".pane", "config.json"),
			[]byte(`{"agentContext":{"managedAgentsMd":true}}`), 0o600))

		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level)
		assert.Contains(t, got.Found, "AGENTS.md files, which an agent could commit into a pull request")
		assert.Contains(t, got.Fix, `Turn off "Publish Pane instructions to AGENTS.md"`)
	})
}
