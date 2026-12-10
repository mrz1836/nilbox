package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/profiles"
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

func (p *paneOpens) Open(_ context.Context, l pane.Launch, o pane.Options) (pane.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.launch, p.options, p.calls = l, o, p.calls+1

	return p.res, p.err
}

// Check finds nothing in the way: the launches' own fakes answer for Pane.
func (*paneOpens) Check(context.Context) error { return nil }

// Show shows any tab: the launches' own fakes never show one.
func (*paneOpens) Show(context.Context, string, string) error { return nil }

// ListRunning lists no pane, and ArchiveAt archives none: the launches' own fakes are never
// tidied.
func (*paneOpens) ListRunning(context.Context) ([]pane.PaneInfo, error) {
	return []pane.PaneInfo{}, nil
}

func (*paneOpens) ArchiveAt(context.Context, []pane.PaneInfo, string) ([]string, error) {
	return []string{}, nil
}

// opening is a Pane that opens each launch as the function says, with nothing in the way.
type opening func(ctx context.Context, l pane.Launch, o pane.Options) (pane.Result, error)

func (f opening) Open(ctx context.Context, l pane.Launch, o pane.Options) (pane.Result, error) {
	return f(ctx, l, o)
}

func (opening) Check(context.Context) error { return nil }

func (opening) Show(context.Context, string, string) error { return nil }

func (opening) ListRunning(context.Context) ([]pane.PaneInfo, error) { return []pane.PaneInfo{}, nil }

func (opening) ArchiveAt(context.Context, []pane.PaneInfo, string) ([]string, error) {
	return []string{}, nil
}

func paneAccessOver(opens *paneOpens, set settings.Settings) *paneAccess {
	return &paneAccess{prefs: paneSettingsFake{set: set}, pane: opens}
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
				"one JSON object. Repair it while Pane is quit, or choose another terminal in Settings → Launching.",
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
	require.ErrorIs(t, err, terminal.ErrHostUnavailable, "no launch can open in Pane until it is installed")
	assert.Contains(t, uierr.Message(err), "Pane isn't installed.")

	opens.err = pane.CloneError{Clone: "/work/clones/example-repo"}

	_, err = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})
	require.ErrorAs(t, err, new(pane.CloneError))
	assert.NotErrorIs(t, err, terminal.ErrHostUnavailable, "another clone's launch may open")
}

func TestOnlyAPaneErrorThatHoldsForEveryLaunchSaysPaneCantTakeOne(t *testing.T) {
	t.Parallel()

	every := []error{
		pane.ErrNotInstalled,
		pane.TooOldError{Have: "2.4.200"},
		pane.ShellError{Shell: "/opt/homebrew/bin/nu"},
		pane.ErrAppUnreadable, pane.ErrConfigUnreadable, pane.ErrRepoAgentsMd, pane.ErrDidNotStart, pane.ErrUnreadable,
		pane.ErrNotRunning, fmt.Errorf("pane panes list: %w", pane.ErrNotResponding),
		fmt.Errorf("waiting: %w", context.DeadlineExceeded),
	}

	for _, err := range every {
		got := hostWide(err)
		require.ErrorIs(t, got, terminal.ErrHostUnavailable, "%v", err)
		require.ErrorIs(t, got, err, "the cause is kept")
		assert.Equal(t, uierr.Message(paneWords(err, "example-repo")), uierr.Message(paneWords(got, "example-repo")),
			"and worded as it was")
	}

	for _, err := range []error{
		pane.CloneError{Clone: "/work/clones/example-repo"},
		pane.RefusedError{Code: "ERR_X", Message: "No such worktree."},
		fmt.Errorf("%w: pane refused", pane.ErrArchivedHolder),
		folderBusyError{Holder: "the launch of example-repo #7"},
		fmt.Errorf("pane repos list: %w", context.Canceled), assert.AnError,
	} {
		assert.Equal(t, err, hostWide(err), "%v holds for this launch alone", err)
	}
}

func TestTheWholeOpenRunsUnderOneBudget(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var left time.Duration

		a := &paneAccess{prefs: paneSettingsFake{}}
		a.pane = opening(func(ctx context.Context, _ pane.Launch, _ pane.Options) (pane.Result, error) {
			d, ok := ctx.Deadline()
			require.True(t, ok, "the open runs under a deadline")

			left = time.Until(d)

			return pane.Result{PaneID: panePaneID, PanelID: panePanelID}, nil
		})

		_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})
		require.NoError(t, err)
		assert.Equal(t, terminal.PaneBudget, left, "starting Pane and every call share the one budget")
	})
}

// heldOpens is a Pane that holds each launch it is handed until the test releases it, and
// counts how many it holds at once; entered hears each launch's folder as it arrives. It
// records each folder it is asked to archive the panes of, and archives none.
type heldOpens struct {
	release chan struct{}
	entered chan string

	mu            sync.Mutex
	running, most int
	opened        []string
	archives      []string
}

func newHeldOpens() *heldOpens {
	return &heldOpens{release: make(chan struct{}), entered: make(chan string, 8)}
}

func (h *heldOpens) Open(_ context.Context, l pane.Launch, _ pane.Options) (pane.Result, error) {
	h.mu.Lock()
	h.running++
	h.most = max(h.most, h.running)
	h.opened = append(h.opened, l.Dir)
	h.mu.Unlock()

	h.entered <- l.Dir

	<-h.release

	h.mu.Lock()
	h.running--
	h.mu.Unlock()

	return pane.Result{PaneID: panePaneID, PanelID: panePanelID}, nil
}

func (*heldOpens) Check(context.Context) error { return nil }

func (*heldOpens) Show(context.Context, string, string) error { return nil }

func (*heldOpens) ListRunning(context.Context) ([]pane.PaneInfo, error) {
	return []pane.PaneInfo{}, nil
}

func (h *heldOpens) ArchiveAt(_ context.Context, _ []pane.PaneInfo, dir string) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.archives = append(h.archives, dir)

	return []string{}, nil
}

// asked returns the folders it was asked to archive the panes of.
func (h *heldOpens) asked() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return slices.Clone(h.archives)
}

// counts returns how many launches it was handed, and the most it held at once.
func (h *heldOpens) counts() (opened, most int) {
	h.mu.Lock()
	defer h.mu.Unlock()

	return len(h.opened), h.most
}

func TestASecondLaunchOnAFolderStillOpeningIsRefusedAtOnceInWords(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		held := newHeldOpens()
		a := &paneAccess{prefs: paneSettingsFake{}, pane: held}

		var wg sync.WaitGroup

		wg.Go(func() {
			_, err := a.OpenLaunch(t.Context(), terminal.Launch{
				Script: paneScript, Dir: paneDir, Pane: "example-repo #7", Tab: "Claude · Review",
			})
			assert.NoError(t, err)
		})

		synctest.Wait()

		_, err := a.OpenLaunch(t.Context(), terminal.Launch{
			Script: paneScript, Dir: paneDir, Pane: "example-repo #7", Tab: "Codex · Fix",
		})
		require.ErrorIs(t, err, errFolderBusy, "refused while the first still opens, without waiting")
		assert.Equal(t, "Pane is still opening the launch of example-repo #7 (Claude · Review) in this folder. "+
			"Launch again once its tab is open.", uierr.Message(err), "it names the launch still opening")

		opened, _ := held.counts()
		assert.Equal(t, 1, opened, "the second never reached Pane")

		close(held.release)
		wg.Wait()

		_, err = a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})
		require.NoError(t, err, "once the first has opened, the folder takes another")
		assert.Empty(t, a.busy, "an idle folder holds no lock")
	})
}

// paneHost is Pane's driver as the launcher sees it: a host that hands each launch to core's
// way to Pane, as the terminal package's own driver does on macOS.
type paneHost struct{ panes *paneAccess }

func (paneHost) ID() terminal.ID                    { return terminal.Pane }
func (paneHost) Open(context.Context, string) error { return terminal.ErrHostNeedsLaunch }
func (paneHost) Unset() []string                    { return []string{"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} }
func (paneHost) Command(script string) string       { return terminal.PaneCommand(script) }
func (h paneHost) OpenLaunch(ctx context.Context, l terminal.Launch) (terminal.Opened, error) {
	return h.panes.OpenLaunch(ctx, l)
}

// TestASecondLaunchWhileTheFirstOpensInPaneIsHeldAtOnce launches an item twice through the
// real launcher while Pane is still opening the first: the first isn't in the ledger yet (it
// is recorded once Pane has opened it), but the launcher counts it as running in its folder,
// so the second comes back at once with the running-session hold naming it, rather than
// waiting or adding a second agent's tab beside the first.
func TestASecondLaunchWhileTheFirstOpensInPaneIsHeldAtOnce(t *testing.T) {
	t.Parallel()

	r := newRoutineRig(t)
	held := newHeldOpens()
	recorded := sessions.NewStore(r.db)

	launch := launcher.NewService(launcher.Config{
		Items:    launchItems{Store: inbox.NewStore(r.db, nil)},
		Settings: settingsView[launcher.LaunchSettings]{settings: r.settings, part: launchSettings},
		Profiles: profiles.NewStore(r.db, nil), Prompts: r.prompts, Defaults: r.defaults, Git: originGit(),
		Finder:   r.deps.finder,
		Registry: terminal.NewRegistry(paneHost{panes: &paneAccess{prefs: r.settings, pane: held}}),
		Paths:    appdata.NewPaths(filepath.Join(t.TempDir(), "data")), Home: r.home, Worktrees: r.maker,
		Trust: trusters(r.home, nil), RunFolders: r.busy,
		Ledger: sessionLedger{ledger: sessions.NewLedger(sessions.Config{Store: recorded})},
	})

	_, err := r.settings.SetTerminal(t.Context(), terminal.Pane)
	require.NoError(t, err)

	var wg sync.WaitGroup

	wg.Go(func() {
		_, firstErr := launch.Launch(t.Context(), launcher.LaunchRequest{ItemID: r.pr})
		assert.NoError(t, firstErr)
	})

	<-held.entered

	live, err := recorded.Live(t.Context())
	require.NoError(t, err)
	require.Empty(t, live, "the first launch is recorded only once Pane has opened it")

	second, err := launch.Launch(t.Context(), launcher.LaunchRequest{ItemID: r.pr})
	require.NoError(t, err)
	require.NotNil(t, second.Hold, "held at once, not waiting behind the first or queued")
	assert.Equal(t, launcher.HoldRunning, second.Hold.Reason)
	require.Len(t, second.Hold.Running, 1)
	assert.Equal(t, agent.Claude, second.Hold.Running[0].Agent)
	assert.Equal(t, "is starting", second.Hold.Running[0].Doing, "the launch still opening")
	assert.Equal(t, "acme-org/example-repo", second.Hold.Running[0].Repo)

	close(held.release)
	wg.Wait()

	opened, _ := held.counts()
	assert.Equal(t, 1, opened, "only the first reached Pane")

	live, err = recorded.Live(t.Context())
	require.NoError(t, err)
	assert.Len(t, live, 1, "only the first is followed")
}

func TestTwoSpellingsOfOneFolderShareItsLock(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		target := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(target, link))

		held := newHeldOpens()
		a := &paneAccess{prefs: paneSettingsFake{}, pane: held}

		var wg sync.WaitGroup

		wg.Go(func() {
			_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: target, Pane: "example-repo #7"})
			assert.NoError(t, err)
		})

		synctest.Wait()

		for _, dir := range []string{link + string(filepath.Separator), target + string(filepath.Separator) + "."} {
			_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: dir})
			require.ErrorIs(t, err, errFolderBusy, "%s is the same folder", dir)
		}

		close(held.release)
		wg.Wait()

		opened, _ := held.counts()
		assert.Equal(t, 1, opened)
	})
}

func TestLaunchesOnDifferentFoldersOpenTogether(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		held := newHeldOpens()
		a := &paneAccess{prefs: paneSettingsFake{}, pane: held}

		var wg sync.WaitGroup

		for _, dir := range []string{paneDir, "/w/pr-8"} {
			wg.Go(func() {
				_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: dir})
				assert.NoError(t, err)
			})
		}

		synctest.Wait()

		_, most := held.counts()
		assert.Equal(t, 2, most, "neither waits for the other")

		close(held.release)
		wg.Wait()
	})
}

func TestATidyUpOfAFolderStillOpeningALaunchIsRefusedAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		held := newHeldOpens()
		a := &paneAccess{prefs: paneSettingsFake{}, pane: held}

		var wg sync.WaitGroup

		wg.Go(func() {
			_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir, Pane: "example-repo #7"})
			assert.NoError(t, err)
		})

		synctest.Wait()

		tidied := false
		err := a.withFolder(paneDir, "the tidy-up of example-repo #7", func() error {
			tidied = true

			return nil
		})

		var busy folderBusyError

		require.ErrorAs(t, err, &busy)
		assert.Equal(t, "the launch of example-repo #7", busy.Holder)
		assert.False(t, tidied, "the tidy-up never runs beside the launch's Pane calls")

		close(held.release)
		wg.Wait()

		require.NoError(t, a.withFolder(paneDir, "the tidy-up of example-repo #7", func() error { return nil }))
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

// readyPane gives the rig a real way to Pane over its own home: apps, Pane.app among them,
// looked for in the home's Applications folder alone, and shell as the login shell.
func readyPane(r *routineRig, shell string) {
	apps := []string{filepath.Join(r.deps.home, "Applications")}

	r.deps.apps = apps
	r.deps.panes = &paneAccess{pane: pane.Launcher{
		Env: []string{"SHELL=" + shell, "HOME=" + r.deps.home}, Home: r.deps.home, Dirs: apps,
	}}
}

func TestReadinessChecksPane(t *testing.T) {
	t.Parallel()

	need := autopilot.Need{Kind: autopilot.NeedTerminal}

	newChecks := func(t *testing.T, version, shell string) (*readyChecks, string) {
		t.Helper()

		r := newRoutineRig(t)
		r.deps.registry = terminal.NewRegistry(&scriptOpener{id: terminal.Pane})
		readyPane(r, shell)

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

func TestACloneAddedBeforeAFailureIsStillSaid(t *testing.T) {
	t.Parallel()

	opens := &paneOpens{
		res: pane.Result{CloneAdded: true},
		err: pane.ErrArchivedHolder,
	}
	a := paneAccessOver(opens, settings.Settings{PaneAddsClones: true})

	_, err := a.OpenLaunch(t.Context(), terminal.Launch{
		Script: paneScript, Dir: paneDir, Clone: "/work/clones/folder-name", Repo: ghRepo,
	})
	require.ErrorIs(t, err, pane.ErrArchivedHolder)

	msg := uierr.Message(err)
	assert.Contains(t, msg, "Pane keeps an archived pane for this folder")
	assert.Contains(t, msg, "Added example-repo to Pane", "the repository's name, not its clone's folder")
	assert.NotContains(t, msg, "folder-name")
}

func TestNoticesNameTheRepositoryNotItsFolder(t *testing.T) {
	t.Parallel()

	opens := &paneOpens{res: pane.Result{PaneID: panePaneID, PanelID: panePanelID, CloneAdded: true}}
	a := paneAccessOver(opens, settings.Settings{})

	got, err := a.OpenLaunch(t.Context(), terminal.Launch{
		Script: paneScript, Dir: paneDir, Clone: "/work/clones/folder-name", Repo: ghRepo,
	})
	require.NoError(t, err)
	assert.Contains(t, got.Notice, "Added example-repo to Pane")

	opens.err = pane.CloneError{Clone: "/work/clones/folder-name"}

	_, err = a.OpenLaunch(t.Context(), terminal.Launch{
		Script: paneScript, Dir: paneDir, Clone: "/work/clones/folder-name", Repo: ghRepo,
	})
	require.Error(t, err)
	assert.Contains(t, uierr.Message(err), "Pane doesn't have example-repo yet.")
}

// runnerPane is the app's way to Pane as core builds it (newPane) over an injected runner,
// with Pane 2.4.269 installed and started before in a home of the test's own, and a clone of
// example-repo that Pane has saved, with no pane.
type runnerPane struct {
	*paneAccess

	run         *testutil.Runner
	clone, shim string
}

// paneOverRunner builds a runnerPane whose environment is the login shell /bin/sh, the home,
// and env. answer answers each runpane call by its first two words ("repos list"); a call it
// gives no answer to adopts the clone.
func paneOverRunner(t *testing.T, answer func(ctx context.Context, words string) []byte, env ...string) runnerPane {
	t.Helper()

	home := t.TempDir()
	installPane(t, home, "2.4.269")

	p := runnerPane{shim: filepath.Join(home, ".pane", "bin", "runpane"), clone: filepath.Join(t.TempDir(), "example-repo")}
	require.NoError(t, os.MkdirAll(filepath.Dir(p.shim), 0o750))
	require.NoError(t, os.WriteFile(p.shim, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(p.shim, 0o700)) //nolint:gosec // the shim must be executable
	require.NoError(t, os.Mkdir(p.clone, 0o750))

	p.run = &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
		at := slices.Index(argv, p.shim)
		if argv[0] != "/usr/bin/env" || at < 0 || len(argv) < at+3 {
			t.Errorf("an unexpected program %v", argv)

			return nil, nil, assert.AnError
		}

		words := argv[at+1] + " " + argv[at+2]
		if out := answer(ctx, words); out != nil {
			return out, nil, nil
		}

		switch words {
		case "repos list":
			return []byte(`{"ok":true,"repos":[{"id":2,"name":"example-repo","path":"` + p.clone + `"}]}`), nil, nil
		case "panes list":
			return []byte(`{"ok":true,"panes":[]}`), nil, nil
		}

		return []byte(`{"ok":true,"items":[{"ok":true,"paneId":"` + panePaneID + `","panelId":"` + panePanelID + `"}]}`),
			nil, nil
	}}

	environ := append([]string{"SHELL=/bin/sh", "HOME=" + home}, env...)
	p.paneAccess, _ = newPane(Options{Runner: p.run, Home: home}, paneSettingsFake{}, environ,
		[]string{filepath.Join(home, "Applications")}, nil)

	return p
}

// answersAll leaves every runpane call to paneOverRunner's own answers.
func answersAll(context.Context, string) []byte { return nil }

func TestAPaneOpenStoppedBeforeItsTabIsWordedAndOneStoppedDuringItIsUnconfirmed(t *testing.T) {
	t.Parallel()

	const unconfirmed = "Pane didn't confirm the new tab. It may still open; if no tab appears in Pane, launch again."

	stopAt := func(at string, cancel context.CancelFunc) func(context.Context, string) []byte {
		return func(ctx context.Context, words string) []byte {
			if words != at {
				return nil
			}

			cancel()
			<-ctx.Done()

			return []byte(`{"ok":true}`)
		}
	}

	t.Run("stopped before the tab is asked for", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		p := paneOverRunner(t, stopAt("panes list", cancel))

		_, err := p.OpenLaunch(ctx, terminal.Launch{Script: paneScript, Dir: p.clone, Clone: p.clone, Repo: ghRepo})
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, "The launch was stopped before Pane was asked for its tab, so nothing started. Launch again.",
			uierr.Message(err))
	})

	t.Run("stopped while Pane makes the tab", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		p := paneOverRunner(t, stopAt("panes adopt", cancel))

		got, err := p.OpenLaunch(ctx, terminal.Launch{Script: paneScript, Dir: p.clone, Clone: p.clone, Repo: ghRepo})
		require.NoError(t, err)
		assert.Equal(t, terminal.Opened{Notice: unconfirmed, Unconfirmed: true}, got)
	})

	t.Run("an answer to the adopt that can't be read", func(t *testing.T) {
		t.Parallel()

		p := paneOverRunner(t, func(_ context.Context, words string) []byte {
			if words == "panes adopt" {
				return []byte(`{"ok":false,"error":{"code":"ERR_RUNPANE_RESULT_UNREADABLE","message":"x"}}`)
			}

			return nil
		})

		got, err := p.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: p.clone, Clone: p.clone, Repo: ghRepo})
		require.NoError(t, err)
		assert.Equal(t, terminal.Opened{Notice: unconfirmed, Unconfirmed: true}, got, "recorded, with its notice")
	})
}

// TestAnInjectedRunnerRunsEveryProgramOfPanes proves a core with Options.Runner never starts a
// real runpane, open, or dscl: they all go through the injected runner, and runpane runs with
// the environment pane.Client gives it on any runner, so a variable of the Pane tab the app
// was started from never reaches it.
func TestAnInjectedRunnerRunsEveryProgramOfPanes(t *testing.T) {
	t.Parallel()

	p := paneOverRunner(t, answersAll, "PANE_PANEL_ID=a-host-tab")

	got, err := p.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: p.clone, Clone: p.clone, Repo: ghRepo})
	require.NoError(t, err)
	assert.Equal(t, panePaneID+"/"+panePanelID, got.Ref)

	calls := p.run.Calls()
	require.NotEmpty(t, calls)

	for _, argv := range calls {
		assert.Equal(t, []string{
			"/usr/bin/env", "-u", "PANE_PANEL_ID", "RUNPANE_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1", p.shim,
		}, argv[:6], "runpane runs without the host tab's variable and with Pane's tracking off")
	}
}

func TestShowingATabGoneFromPaneIsWordedAndDoesNotRaisePane(t *testing.T) {
	t.Parallel()

	p := paneOverRunner(t, func(_ context.Context, words string) []byte {
		if words == "panes focus" {
			return []byte(`{"ok":false,"error":{"code":"ERR_DAEMON_REQUEST_FAILED",` +
				`"message":"Pane ` + panePaneID + ` is archived and cannot be focused"}}`)
		}

		return nil
	})

	err := p.ShowTab(t.Context(), panePaneID, panePanelID)
	require.ErrorIs(t, err, pane.ErrTabGone)
	assert.Equal(t, "That tab is gone from Pane: its pane was archived or the tab was closed.", uierr.Message(err))

	for _, argv := range p.run.Calls() {
		assert.Contains(t, argv, p.shim, "only Pane's CLI ran: Pane wasn't brought forward, so it shows no dialog")
	}
}

func TestShowingATabWordsWhatGoesWrong(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{
			"the tab gone", fmt.Errorf("%w: %w", pane.ErrTabGone, pane.RefusedError{Code: "ERR_RUNPANE_PANE_NOT_FOUND"}),
			"That tab is gone from Pane: its pane was archived or the tab was closed.",
		},
		{"did not start", pane.ErrDidNotStart, "Pane didn't start within 20 seconds. Open Pane, then try again."},
		{
			"not answering", fmt.Errorf("pane panes focus: %w", pane.ErrNotResponding),
			"Pane isn't answering. Wait a moment, or quit and reopen Pane, then try again.",
		},
		{
			"too old",
			pane.TooOldError{Have: "2.4.200"},
			"Pane 2.4.200 is older than 2.4.221, the oldest that keeps its analytics off when asked. " +
				"Update Pane, then try again.",
		},
		{
			"refused",
			pane.RefusedError{Code: "ERR_X", Message: "No such panel."},
			"Pane wouldn't show the tab: No such panel.",
		},
		{"not installed", pane.ErrNotInstalled, "Pane isn't installed, so its tab can't be shown."},
		{
			"an Info.plist it can't read", fmt.Errorf("%w: %w", pane.ErrAppUnreadable, pane.ErrUnreadable),
			"Pane's version can't be read from its Info.plist, so it can't be checked. Reinstall Pane, then try again.",
		},
		{
			"an answer it can't read", fmt.Errorf("pane panes focus: %w", pane.ErrUnreadable),
			"Pane answered in a way this version can't read. Update Pane and " + brand.Name + ", then try again.",
		},
	} {
		got := paneShowWords(tt.err)
		require.ErrorIs(t, got, tt.err, tt.name)
		assert.Equal(t, tt.want, uierr.Message(got), tt.name)
		assert.NotContains(t, uierr.Message(got), "launch again", "%s: the user asked to see a tab", tt.name)
		assert.NotContains(t, uierr.Message(got), "another terminal", "%s: no other terminal can show that tab", tt.name)
	}

	assert.Equal(t, assert.AnError, paneShowWords(assert.AnError), "any other error comes back as it came")

	require.NoError(t, paneShowWords(nil))
	assert.Equal(t, context.Canceled, paneShowWords(context.Canceled), "a click given up is no failure to word")
}

func TestReadinessReportsWhatLaunchesRefuse(t *testing.T) {
	t.Parallel()

	need := autopilot.Need{Kind: autopilot.NeedTerminal}

	newChecks := func(t *testing.T, shell string) (*readyChecks, string) {
		t.Helper()

		r := newRoutineRig(t)
		r.deps.registry = terminal.NewRegistry(&scriptOpener{id: terminal.Pane})
		readyPane(r, shell)

		_, err := r.settings.SetTerminal(t.Context(), terminal.Pane)
		require.NoError(t, err)
		installPane(t, r.deps.home, "2.4.269")

		return newReadyChecks(r.deps), r.deps.home
	}

	t.Run("an unreadable config", func(t *testing.T) {
		t.Parallel()

		checks, home := newChecks(t, "/bin/sh")
		require.NoError(t, os.MkdirAll(filepath.Join(home, ".pane"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(home, ".pane", "config.json"), []byte(`[1]`), 0o600))

		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level, "not 'ready'")
		assert.Contains(t, got.Found, "~/.pane/config.json, that can't be read")
		assert.Contains(t, got.Fix, "Repair it while Pane is quit")
		assert.NotContains(t, got.Fix, "remove", "removing it resets Pane's settings, analytics on")
	})

	t.Run("an unreadable Info.plist", func(t *testing.T) {
		t.Parallel()

		checks, home := newChecks(t, "/bin/sh")
		require.NoError(t, os.WriteFile(filepath.Join(home, "Applications", "Pane.app", "Contents", "Info.plist"),
			[]byte("bplist00"), 0o600))

		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level)
		assert.Contains(t, got.Found, "Info.plist whose version can't be read")
		assert.Contains(t, got.Fix, "Reinstall Pane")
	})

	t.Run("no login shell", func(t *testing.T) {
		t.Parallel()

		checks, _ := newChecks(t, "")

		got := oneCheck(t, checks, need, false)
		assert.Equal(t, autopilot.ReadyProblem, got.Level)
		assert.Equal(t, "has no login shell it can find, and "+brand.Name+"'s launches need zsh, bash, sh, ksh, dash, or "+
			"fish there", got.Found)
	})
}

// startingPane is a Pane 2.4.269 installed in a home of its own, quit, whose start, through
// the runner, waits until released.
type startingPane struct {
	run               *testutil.Runner
	home, clone, shim string
	opening, release  chan struct{}
	mu                sync.Mutex
	running           bool
}

// newStartingPane makes the home, Pane.app in its Applications folder, the shim, a config with
// analytics on and a six-hour pause, and the clone Pane has saved.
func newStartingPane(t *testing.T) *startingPane {
	t.Helper()

	home := t.TempDir()
	installPane(t, home, "2.4.269")

	p := &startingPane{
		home: home, clone: filepath.Join(t.TempDir(), "example-repo"), shim: filepath.Join(home, ".pane", "bin", "runpane"),
		opening: make(chan struct{}), release: make(chan struct{}),
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(p.shim), 0o750))
	require.NoError(t, os.WriteFile(p.shim, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(p.shim, 0o700)) //nolint:gosec // the shim must be executable
	require.NoError(t, os.WriteFile(filepath.Join(home, ".pane", "config.json"),
		[]byte(`{"analytics":{"enabled":true},"autoPauseAfterHours":6}`), 0o600))
	require.NoError(t, os.Mkdir(p.clone, 0o750))

	p.run = &testutil.Runner{Script: p.answer}

	return p
}

// answer is the runner's answer to argv: Pane's CLI by whether Pane runs, open (which waits
// for release, then starts Pane), and ps (no Pane process).
func (p *startingPane) answer(_ context.Context, argv []string) ([]byte, []byte, error) {
	switch {
	case len(argv) > 1 && argv[0] == "/usr/bin/env" && argv[1] == "-i":
		close(p.opening)
		<-p.release

		p.mu.Lock()
		p.running = true
		p.mu.Unlock()

		return nil, nil, nil
	case argv[0] == "/bin/ps":
		return []byte("/sbin/launchd\n"), nil, nil
	}

	at := slices.Index(argv, p.shim)
	if at < 0 || len(argv) < at+3 {
		return nil, nil, errNoPrograms
	}

	p.mu.Lock()
	running := p.running
	p.mu.Unlock()

	switch words := argv[at+1] + " " + argv[at+2]; {
	case !running:
		return []byte(`{"ok":false,"error":{"code":"ENOENT","message":"No Pane daemon socket at /tmp/x (ENOENT)."}}`),
			nil, nil
	case words == "repos list":
		return []byte(`{"ok":true,"repos":[{"id":2,"name":"example-repo","path":"` + p.clone + `"}]}`), nil, nil
	case words == "panes list":
		return []byte(`{"ok":true,"panes":[]}`), nil, nil
	}

	return []byte(`{"ok":true,"items":[{"ok":true,"paneId":"` + panePaneID + `","panelId":"` + panePanelID + `"}]}`),
		nil, nil
}

func TestSettingsPaneIsTheLaunchsPaneAndWaitsOutItsStart(t *testing.T) {
	t.Parallel()

	p := newStartingPane(t)
	access, settingsPane := newPane(Options{Runner: p.run, Home: p.home}, paneSettingsFake{},
		[]string{"SHELL=/bin/sh", "HOME=" + p.home}, []string{filepath.Join(p.home, "Applications")}, nil)

	got, err := settingsPane.Status(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Installed, "Pane.app found in the folders given")
	assert.Equal(t, "2.4.269", got.Version)
	assert.False(t, got.Running, "asked through the runner given, by the shim in the home")
	assert.True(t, got.Known)
	assert.Equal(t, 6, got.AutoPauseHours, "the home's config read")

	launched := make(chan error, 1)

	go func() {
		_, openErr := access.OpenLaunch(t.Context(), terminal.Launch{
			Script: paneScript, Dir: p.clone, Clone: p.clone, Repo: ghRepo,
		})
		launched <- openErr
	}()

	<-p.opening // the launch is starting Pane

	_, err = settingsPane.TurnOffAnalytics(t.Context())

	close(p.release)
	require.NoError(t, <-launched)

	require.ErrorIs(t, err, pane.ErrStarting, "the launch's start and a turn-off share one lock")
	assert.Equal(t, "Pane is starting for a launch. Try again in a moment.", uierr.Message(err))
}
