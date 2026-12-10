package pane

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/uierr"
)

// asksRunning is the one command Status asks Pane: whether it answers.
const asksRunning = "repos list"

// reposClosed is Pane closing the connection before it answered.
const reposClosed = `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_CLOSED","message":"m"}}`

// paneProcess is what ps lists while the rig's Pane runs, answering or not.
const paneProcess = "/sbin/launchd\n/Applications/Pane.app/Contents/MacOS/Pane\n"

// service is the Service over the rig's Pane.
func (r *paneRig) service() *Service { return NewService(r.launcher()) }

// writeConfig writes body as the rig's Pane config.
func (r *paneRig) writeConfig(body string) {
	r.t.Helper()

	require.NoError(r.t, os.MkdirAll(filepath.Join(r.home, ".pane"), 0o750))
	require.NoError(r.t, os.WriteFile(configPath(r.home), []byte(body), 0o600))
}

// config returns the rig's Pane config as it is on disk.
func (r *paneRig) config() string {
	r.t.Helper()

	data, err := os.ReadFile(configPath(r.home))
	require.NoError(r.t, err)

	return string(data)
}

// quit makes the rig's Pane quit: the CLI finds no Pane, and ps lists none.
func (r *paneRig) quit() *paneRig {
	r.running = false

	return r
}

func TestStatusOfAPaneThatIsInstalledAndRunning(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.writeConfig(`{}`)

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Status{
		Installed: true, Version: "2.4.269", Running: true, Known: true,
		Analytics: true, Attribution: true, Footer: true, Notify: true, AutoPause: true, AutoPauseHours: 48,
		Shell: "/bin/sh", ShellSupported: true,
	}, got, "Pane's defaults for every key the config leaves out")
	assert.Equal(t, []string{asksRunning}, r.commands(), "Pane is asked only whether it runs")
}

func TestStatusOfAPaneThatIsQuit(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	r.writeConfig(`{}`)

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Installed)
	assert.False(t, got.Running)
	assert.True(t, got.Known)
	assert.Equal(t, []string{asksRunning}, r.commands())
}

func TestStatusOfAPaneThatIsNotInstalled(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	l := r.launcher()
	l.Dirs = []string{t.TempDir()}

	got, err := NewService(l).Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Status{Shell: "/bin/sh", ShellSupported: true}, got, "no Pane, no config, nothing known")
	assert.Empty(t, r.commands(), "a Pane that isn't installed is never asked")
}

func TestStatusOfAPaneTooOld(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
	install(t, r.apps, plist("2.4.220"))
	r.writeConfig(`{"analytics":{"enabled":false}}`)

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Installed)
	assert.True(t, got.TooOld)
	assert.Equal(t, "2.4.220", got.Version)
	assert.False(t, got.Running, "a Pane too old is never asked, as a launch never asks it")
	assert.True(t, got.Known, "its config is read all the same")
	assert.False(t, got.Analytics)
	assert.Empty(t, r.commands())
}

func TestStatusOfAPaneNeverStarted(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	require.NoError(t, os.RemoveAll(filepath.Join(r.home, ".pane")))

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Status{
		Installed: true, Version: "2.4.269", Shell: "/bin/sh", ShellSupported: true,
	}, got, "not running and not known, with every switch off")
	assert.Empty(t, r.commands(), "no shim yet, so nothing to ask")
}

func TestStatusReadsEachSwitchOnAndOff(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body string
		read func(Status) bool
	}{
		"analytics":      {`{"analytics":{"enabled":%t}}`, func(s Status) bool { return s.Analytics }},
		"attribution":    {`{"gitAttributionEnabled":%t}`, func(s Status) bool { return s.Attribution }},
		"footer":         {`{"enableCommitFooter":%t}`, func(s Status) bool { return s.Footer }},
		"notify":         {`{"notify":{"enabled":%t}}`, func(s Status) bool { return s.Notify }},
		"repo AGENTS.md": {`{"agentContext":{"managedAgentsMd":%t}}`, func(s Status) bool { return s.RepoAgentsMd }},
		"auto-pause":     {`{"autoPauseEnabled":%t}`, func(s Status) bool { return s.AutoPause }},
	} {
		for _, on := range []bool{true, false} {
			r := newPaneRig(t)
			r.writeConfig(fmt.Sprintf(tc.body, on))

			got, err := r.service().Status(t.Context())
			require.NoError(t, err, name)
			assert.Equal(t, on, tc.read(got), "%s %v", name, on)
		}
	}
}

func TestStatusReadsAutoPausesHours(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.writeConfig(`{"autoPauseEnabled":true,"autoPauseAfterHours":12}`)

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.True(t, got.AutoPause)
	assert.Equal(t, 12, got.AutoPauseHours)
}

func TestStatusNamesTheLoginShellAndWhetherALaunchWorksInIt(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.shell = filepath.Join(t.TempDir(), "nu")
	require.NoError(t, os.WriteFile(r.shell, []byte("x"), 0o600))

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, r.shell, got.Shell)
	assert.False(t, got.ShellSupported)

	r = newPaneRig(t)
	l := r.launcher()
	l.Env = []string{"HOME=" + r.home}

	got, err = NewService(l).Status(t.Context())
	require.NoError(t, err)
	assert.Empty(t, got.Shell, "none found")
	assert.False(t, got.ShellSupported)
}

func TestStatusWordsWhatItCannotRead(t *testing.T) {
	t.Parallel()

	t.Run("Info.plist", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
		install(t, r.apps, "bplist00")

		_, err := r.service().Status(t.Context())
		require.ErrorIs(t, err, ErrAppUnreadable)
		assert.Equal(t, appWords, uierr.Message(err))
	})

	t.Run("config.json", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.writeConfig(`[1]`)

		_, err := r.service().Status(t.Context())
		require.ErrorIs(t, err, ErrConfigUnreadable)
		assert.Equal(t, configWords, uierr.Message(err))
	})
}

func TestTurnOffRefusesUnlessPaneIsCertainlyQuit(t *testing.T) {
	t.Parallel()

	const before = `{"analytics":{"enabled":true},"gitAttributionEnabled":true}`

	for name, tc := range map[string]struct {
		set func(r *paneRig)
	}{
		"running":           {func(*paneRig) {}},
		"a timeout":         {func(r *paneRig) { r.raw(asksRunning, reposTimedOut, 1) }},
		"a closed answer":   {func(r *paneRig) { r.raw(asksRunning, reposClosed, 1) }},
		"an unreadable one": {func(r *paneRig) { r.raw(asksRunning, "garbage", 1) }},
		"its process listed": {func(r *paneRig) {
			r.quit()
			r.ps = paneProcess
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, turn := range []struct {
				tab string
				off func(*Service) error
			}{
				{"Privacy", func(s *Service) error { _, err := s.TurnOffAnalytics(t.Context()); return err }},
				{"Worktrees & Git", func(s *Service) error { _, err := s.TurnOffAttribution(t.Context()); return err }},
			} {
				r := newPaneRig(t)
				tc.set(r)
				r.writeConfig(before)

				err := turn.off(r.service())
				require.ErrorIs(t, err, ErrRunning)
				assert.Equal(t, "Quit Pane first: it rewrites its settings while it runs. Or turn this off in Pane → "+
					"Settings → "+turn.tab+".", uierr.Message(err))
				assert.JSONEq(t, before, r.config(), "nothing is written")
			}
		})
	}
}

func TestTurnOffAnalyticsWritesWhilePaneIsQuitAndReturnsTheNewStatus(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	r.writeConfig(`{"analytics":{"enabled":true,"id":"x"},"gitAttributionEnabled":true,"other":1}`)

	got, err := r.service().TurnOffAnalytics(t.Context())
	require.NoError(t, err)
	assert.False(t, got.Analytics)
	assert.True(t, got.Attribution, "only the one switch")
	assert.True(t, got.Known)
	assert.JSONEq(t, `{"analytics":{"enabled":false,"id":"x"},"gitAttributionEnabled":true,"other":1}`, r.config())
}

func TestTurnOffAttributionTurnsOffTheFooterToo(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	r.writeConfig(`{"analytics":{"enabled":true}}`)

	got, err := r.service().TurnOffAttribution(t.Context())
	require.NoError(t, err)
	assert.False(t, got.Attribution)
	assert.False(t, got.Footer)
	assert.True(t, got.Analytics)
	assert.JSONEq(t, `{"analytics":{"enabled":true},"gitAttributionEnabled":false,"enableCommitFooter":false}`,
		r.config())
}

func TestTurnOffReportsWhatItCannotDo(t *testing.T) {
	t.Parallel()

	t.Run("a failed write", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t).quit()
		r.writeConfig(`{}`)

		dir := filepath.Join(r.home, ".pane")
		require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // a folder nothing can be created in
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // so the folder can be removed

		if f, err := os.CreateTemp(dir, "probe"); err == nil {
			_ = f.Close() // running as a user a read-only folder doesn't stop

			t.Skip("the folder can be written regardless")
		}

		_, err := r.service().TurnOffAnalytics(t.Context())
		require.Error(t, err)
		assert.Equal(t, "Pane's settings file couldn't be saved. Turn this off in Pane → Settings → Privacy instead.",
			uierr.Message(err))
		assert.JSONEq(t, `{}`, r.config(), "the file is left whole")
	})

	t.Run("an unreadable config", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t).quit()
		r.writeConfig(`{"analytics":"on"}`)

		_, err := r.service().TurnOffAnalytics(t.Context())
		require.ErrorIs(t, err, ErrUnreadable)
		assert.Equal(t, configWords, uierr.Message(err))
	})

	t.Run("no config yet", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t).quit()

		_, err := r.service().TurnOffAttribution(t.Context())
		require.ErrorIs(t, err, ErrNeverStarted)
		assert.Equal(t, neverStartedWords, uierr.Message(err))
	})
}
