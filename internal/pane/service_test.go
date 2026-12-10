package pane

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// asksRunning is the one command Status asks Pane: whether it answers.
const asksRunning = "repos list"

// reposClosed is Pane closing the connection before it answered.
const reposClosed = `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_CLOSED","message":"m"}}`

// paneProcess is what ps lists while the rig's Pane runs, answering or not.
const paneProcess = "/sbin/launchd\n/Applications/Pane.app/Contents/MacOS/Pane\n"

// quitFirst is a turn-off's refusal while Pane may be running, naming tab.
func quitFirst(tab string) string {
	return "Quit Pane first: it rewrites its settings while it runs. Or turn this off in Pane → Settings → " + tab + "."
}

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

// reinstall replaces the rig's Pane.app with one of version.
func (r *paneRig) reinstall(version string) {
	r.t.Helper()

	require.NoError(r.t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
	install(r.t, r.apps, plist(version))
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
	assert.False(t, got.NotAnswering, "its CLI finds no Pane, and ps lists none")
	assert.True(t, got.Known)
	assert.Equal(t, []string{asksRunning}, r.commands())
}

func TestStatusOfAPaneRunningButNotAnswering(t *testing.T) {
	t.Parallel()

	for name, set := range map[string]func(r *paneRig){
		"a timeout":              func(r *paneRig) { r.raw(asksRunning, reposTimedOut, 1) },
		"a closed connection":    func(r *paneRig) { r.raw(asksRunning, reposClosed, 1) },
		"an unreadable answer":   func(r *paneRig) { r.raw(asksRunning, "garbage", 1) },
		"no Pane, but a process": func(r *paneRig) { r.quit().ps = paneProcess },
	} {
		r := newPaneRig(t)
		set(r)

		got, err := r.service().Status(t.Context())
		require.NoError(t, err, name)
		assert.False(t, got.Running, name)
		assert.True(t, got.NotAnswering, name)
	}
}

func TestStatusWaitsThreeSecondsForPane(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newPaneRig(t)
		l := r.launcher()
		l.Run = &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
			if _, ok := shimArgv(argv); ok {
				<-ctx.Done() // Pane never answers

				return nil, nil, ctx.Err()
			}

			return r.script(ctx, argv)
		}}

		start := time.Now()

		got, err := NewService(l).Status(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 3*time.Second, time.Since(start), "not a read's 15 s")
		assert.True(t, got.NotAnswering)
	})
}

func TestStatusOfAPaneThatIsNotInstalled(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	l := r.launcher()
	l.Dirs = []string{t.TempDir()}

	got, err := NewService(l).Status(t.Context())
	require.NoError(t, err)
	assert.False(t, got.Installed)
	assert.False(t, got.Known, "no config")
	assert.Equal(t, "/bin/sh", got.Shell)
	assert.Empty(t, r.commands(), "a Pane that isn't installed is never asked")
}

func TestStatusOfAPaneTooOld(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.reinstall("2.4.220")
	r.writeConfig(`{"analytics":{"enabled":false}}`)

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Installed)
	assert.True(t, got.TooOld)
	assert.Equal(t, "2.4.220", got.Version)
	assert.False(t, got.Running, "a Pane too old is never asked, as a launch never asks it")
	assert.False(t, got.NotAnswering)
	assert.True(t, got.Known, "its config is read all the same")
	assert.False(t, got.Analytics)
	assert.Empty(t, r.commands())
}

func TestStatusOfAPaneNeverStartedHasPanesDefaults(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	require.NoError(t, os.RemoveAll(filepath.Join(r.home, ".pane")))

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Status{
		Installed: true, Version: "2.4.269", Shell: "/bin/sh", ShellSupported: true,
		Analytics: true, Attribution: true, Footer: true, Notify: true, AutoPause: true, AutoPauseHours: 48,
	}, got, "not running and not known, with what its first start applies")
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

func TestStatusWordsAnInfoPlistItCannotRead(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
	install(t, r.apps, "bplist00")

	_, err := r.service().Status(t.Context())
	require.ErrorIs(t, err, ErrAppUnreadable)
	assert.Equal(t, appWords, uierr.Message(err))
}

func TestStatusOfAConfigItCannotReadStillSaysTheRest(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.writeConfig(`[1]`)

	got, err := r.service().Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Status{
		Installed: true, Version: "2.4.269", Running: true, Shell: "/bin/sh", ShellSupported: true,
		ConfigError: configWords,
	}, got, "not known, every switch off")
	assert.NotContains(t, got.ConfigError, "remove", "removing it resets Pane's settings, analytics on")
}

func TestTurnOffRefusesUnlessPaneIsCertainlyQuit(t *testing.T) {
	t.Parallel()

	const before = `{"analytics":{"enabled":true},"gitAttributionEnabled":true}`

	for name, set := range map[string]func(r *paneRig){
		"running":            func(*paneRig) {},
		"a timeout":          func(r *paneRig) { r.raw(asksRunning, reposTimedOut, 1) },
		"a closed answer":    func(r *paneRig) { r.raw(asksRunning, reposClosed, 1) },
		"an unreadable one":  func(r *paneRig) { r.raw(asksRunning, "garbage", 1) },
		"its process listed": func(r *paneRig) { r.quit().ps = paneProcess },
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
				set(r)
				r.writeConfig(before)

				err := turn.off(r.service())
				require.ErrorIs(t, err, ErrRunning)
				assert.Equal(t, quitFirst(turn.tab), uierr.Message(err))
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

func TestTurnOffWritesWithPanesCLIGoneAndNoPaneRunning(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.raw(asksRunning, "", exitShimGone) // env found no shim: ~/.pane/bin was removed
	r.writeConfig(`{}`)

	_, err := r.service().TurnOffAnalytics(t.Context())
	require.NoError(t, err)
	assert.JSONEq(t, `{"analytics":{"enabled":false}}`, r.config())
}

func TestTurnOffRefusesAPaneThatIsNotInstalled(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
	r.writeConfig(`{}`)

	_, err := r.service().TurnOffAttribution(t.Context())
	require.ErrorIs(t, err, ErrNotInstalled)
	assert.Equal(t, notInstalledWords, uierr.Message(err))
	assert.JSONEq(t, `{}`, r.config(), "a config an uninstalled Pane left needs no change")
	assert.Empty(t, r.commands())
}

func TestTurnOffRefusesAnalyticsOfAPaneTooOld(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	r.reinstall("2.4.220")
	r.writeConfig(`{}`)

	_, err := r.service().TurnOffAnalytics(t.Context())
	require.ErrorIs(t, err, ErrTooOld)
	assert.Equal(t, "Update Pane first: before 2.4.221 Pane can turn its analytics back on by itself.",
		uierr.Message(err))
	assert.JSONEq(t, `{}`, r.config())

	got, err := r.service().TurnOffAttribution(t.Context())
	require.NoError(t, err, "its attribution can be turned off")
	assert.False(t, got.Attribution)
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

	t.Run("an analytics setting that isn't an object", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t).quit()
		r.writeConfig(`{"analytics":"on"}`)

		_, err := r.service().TurnOffAnalytics(t.Context())
		require.ErrorIs(t, err, ErrAnalyticsShape)
		assert.Equal(t, "Pane's analytics setting isn't one "+brand.Name+" can change. Turn it off in Pane → Settings → "+
			"Privacy instead.", uierr.Message(err))
	})

	t.Run("an unreadable config", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t).quit()
		r.writeConfig(`[1]`)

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

func TestATurnOffIsRefusedWhileALaunchStartsPane(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	r.writeConfig(`{}`)

	opening, release := make(chan struct{}), make(chan struct{})
	r.onOpen = func() {
		close(opening)
		<-release
	}

	l := r.launcher()
	l.Starting = new(sync.Mutex)

	launched := make(chan error, 1)

	go func() {
		_, err := l.Open(t.Context(), testLaunch(), testOptions())
		launched <- err
	}()

	<-opening // Pane is being opened, and isn't running yet

	_, err := NewService(l).TurnOffAnalytics(t.Context())

	close(release)
	require.NoError(t, <-launched)

	require.ErrorIs(t, err, ErrStarting)
	assert.Equal(t, "Pane is starting for a launch. Try again in a moment.", uierr.Message(err))
	assert.JSONEq(t, `{}`, r.config(), "nothing is written while Pane starts")
}

func TestALaunchStartsPaneOnlyOnceATurnOffIsDone(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()

	opened := make(chan struct{})
	r.onOpen = func() { close(opened) }

	l := r.launcher()
	l.Starting = new(sync.Mutex)
	l.Starting.Lock() // a turn-off under way

	launched := make(chan error, 1)

	go func() {
		_, err := l.Open(t.Context(), testLaunch(), testOptions())
		launched <- err
	}()

	early := false

	select {
	case <-opened:
		early = true
	case <-time.After(100 * time.Millisecond):
	}

	l.Starting.Unlock()
	<-opened
	require.NoError(t, <-launched)
	assert.False(t, early, "Pane was opened while a turn-off held the lock")
}

// turnKey marks a context with the turn-off that makes a call.
type turnKey struct{}

// turnOffCalls records which turn-off made each call to Pane, in order, and holds each
// turn-off's first call until the other's first call comes, or a short wait passes.
type turnOffCalls struct {
	mu    sync.Mutex
	order []string
	seen  map[string]bool
	both  chan struct{}
}

func (c *turnOffCalls) call(ctx context.Context) {
	id, _ := ctx.Value(turnKey{}).(string)

	c.mu.Lock()
	first := !c.seen[id]
	c.seen[id] = true
	c.order = append(c.order, id)

	if first && len(c.seen) == 2 {
		close(c.both)
	}
	c.mu.Unlock()

	if first {
		select {
		case <-c.both:
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// runs counts the runs of one turn-off's calls in a row.
func (c *turnOffCalls) runs() int {
	n := 0

	for i, id := range c.order {
		if i == 0 || c.order[i-1] != id {
			n++
		}
	}

	return n
}

func TestTwoTurnOffsRunOneAfterTheOther(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t).quit()
	r.writeConfig(`{"analytics":{"enabled":true,"id":"x"},"other":1}`)

	calls := &turnOffCalls{seen: map[string]bool{}, both: make(chan struct{})}
	l := r.launcher()
	l.Run = &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
		calls.call(ctx)

		return r.script(ctx, argv)
	}}
	s := NewService(l)

	var wg sync.WaitGroup

	for id, off := range map[string]func(context.Context) (Status, error){
		"analytics": s.TurnOffAnalytics, "attribution": s.TurnOffAttribution,
	} {
		wg.Go(func() {
			_, err := off(context.WithValue(t.Context(), turnKey{}, id))
			assert.NoError(t, err, id)
		})
	}

	wg.Wait()

	assert.Equal(t, 2, calls.runs(), "each turn-off's calls come together: %v", calls.order)
	assert.JSONEq(t, `{"analytics":{"enabled":false,"id":"x"},"gitAttributionEnabled":false,"enableCommitFooter":false,`+
		`"other":1}`, r.config(), "both written, nothing else changed")
}
