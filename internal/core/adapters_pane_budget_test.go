package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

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

// runnerPane is the app's way to Pane as newPaneAccess builds it over an injected runner,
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
	p.paneAccess = newPaneAccess(Options{Runner: p.run, Home: home}, paneSettingsFake{}, environ,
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
		assert.Contains(t, got.Fix, "Repair or remove it while Pane is quit")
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
