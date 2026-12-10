package pane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

const (
	reposOK       = `{"ok":true,"repos":[]}`
	reposNotUp    = `{"ok":false,"error":{"code":"ENOENT","message":"No Pane daemon socket at /tmp/x (ENOENT)."}}`
	reposTimedOut = `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"slow"}}`
	focusOK       = `{"ok":true,"paneId":"p","panelId":"q","focused":true}`
)

func testApp() App { return App{Path: "/Applications/Pane.app"} }

// yesFlag ends a write's argv, before --json.
const yesFlag = "--yes"

// errBoom is a failure with no meaning of its own.
var errBoom = errors.New("boom")

// shimFile makes an executable file for the shim and returns its path.
func shimFile(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "runpane")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(path, 0o700)) //nolint:gosec // the shim must be executable

	return path
}

// fakePane answers the shim by what it is asked, and records every call.
type fakePane struct {
	mu      sync.Mutex
	shim    func(argv []string) string // the shim's answer
	open    error                      // what opening Pane fails with
	ps      string
	psErr   error
	started []time.Time
}

func (f *fakePane) runner() *testutil.Runner {
	return &testutil.Runner{Script: func(_ context.Context, argv []string) ([]byte, []byte, error) {
		f.mu.Lock()
		defer f.mu.Unlock()

		if call, ok := shimArgv(argv); ok {
			f.started = append(f.started, time.Now())

			return []byte(f.shim(call)), nil, nil
		}

		switch argv[0] {
		case envProgram:
			return nil, nil, f.open
		case psProgram:
			return []byte(f.ps), nil, f.psErr
		}

		return nil, nil, errBoom
	}}
}

// client is a client of the fake, in an environment whose SHELL names a regular file.
func (f *fakePane) client(t *testing.T) (Client, *testutil.Runner) {
	t.Helper()

	r := f.runner()

	return Client{Run: r, Shim: shimFile(t), Env: []string{
		"HOME=/home/example", "PATH=/usr/bin:/bin", "USER=example", "LOGNAME=example", "TMPDIR=/var/tmp/x",
		"ANTHROPIC_API_KEY=secret", "CLAUDE_CONFIG_DIR=/home/example/.cfg", "PANE_PANEL_ID=leak", "SHELL=" + loginShell(t),
	}}, r
}

// loginShell makes a regular file that stands for the login shell $SHELL names.
func loginShell(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "zsh")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))

	return path
}

func TestStartOpensPaneWithAScrubbedEnvironment(t *testing.T) {
	t.Parallel()

	for _, background := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			f := &fakePane{shim: func([]string) string { return reposOK }}
			c, r := f.client(t)

			require.NoError(t, c.Start(t.Context(), testApp(), background))

			open := []string{
				envProgram, "-i", "HOME=/home/example", "PATH=/usr/bin:/bin", "USER=example", "LOGNAME=example",
				"TMPDIR=/var/tmp/x", "SHELL=" + envValue(c.Env, "SHELL"), openProgram,
			}
			if background {
				open = append(open, "-g")
			}

			open = append(open, "--env", "DO_NOT_TRACK=1", "--env", "RUNPANE_TELEMETRY_DISABLED=1", "-a", "/Applications/Pane.app")

			assert.Equal(t, open, r.Calls()[0], "background %v", background)

			for _, kv := range r.Calls()[0] {
				assert.NotContains(t, kv, "secret")
				assert.NotContains(t, kv, "CLAUDE_CONFIG_DIR")
				assert.NotContains(t, kv, "PANE_PANEL_ID")
			}
		})
	}
}

func TestStartHandsPaneTheShellALaunchChecked(t *testing.T) {
	t.Parallel()

	for name, shellOf := range map[string]func(t *testing.T) string{
		"a regular file": loginShell,
		"a file that isn't there": func(t *testing.T) string {
			t.Helper()

			return filepath.Join(t.TempDir(), "zsh")
		},
		"a folder": func(t *testing.T) string {
			t.Helper()

			return t.TempDir()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				f := &fakePane{shim: func([]string) string { return reposOK }}
				c, r := f.client(t)
				c.Env = append(slices.DeleteFunc(slices.Clone(c.Env), func(kv string) bool {
					return strings.HasPrefix(kv, "SHELL=")
				}), "SHELL="+shellOf(t))

				require.NoError(t, c.Start(t.Context(), testApp(), true))

				// With no SHELL, Pane takes the account's shell, as the check does with none.
				checked := LoginShell(t.Context(), c.Env, nil)
				assert.Equal(t, checked, envValue(r.Calls()[0], "SHELL"), "Pane types into the shell the launch checked")
			})
		})
	}
}

func TestStartWaitsUntilPaneAnswersOnTheThirdPoll(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		polls := 0
		f := &fakePane{}
		f.shim = func([]string) string {
			polls++
			if polls < 3 {
				return reposNotUp
			}

			return reposOK
		}
		c, _ := f.client(t)

		start := time.Now()

		require.NoError(t, c.Start(t.Context(), testApp(), false))
		assert.Equal(t, 3, polls)
		assert.Equal(t, 2*pollEvery, time.Since(start))
	})
}

func TestStartGivesUpAtTwentySeconds(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]string{"not up": reposNotUp, "slow": reposTimedOut, "garbage": "x"} {
		synctest.Test(t, func(t *testing.T) {
			f := &fakePane{shim: func([]string) string { return answer }}
			c, _ := f.client(t)

			start := time.Now()
			err := c.Start(t.Context(), testApp(), false)
			require.ErrorIs(t, err, ErrDidNotStart, name)
			assert.Equal(t, 20*time.Second, time.Since(start), name)
		})
	}
}

func TestStartWaitsForTheShimOnTheFirstStart(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakePane{shim: func([]string) string { return reposOK }}
		c, _ := f.client(t)
		shim := c.Shim
		require.NoError(t, os.Remove(shim))

		go func() {
			time.Sleep(3100 * time.Millisecond)

			_ = os.WriteFile(shim, []byte("x"), 0o700) //nolint:gosec // the shim must be executable
		}()

		start := time.Now()

		require.NoError(t, c.Start(t.Context(), testApp(), false))
		assert.Equal(t, 3250*time.Millisecond, time.Since(start), "the first poll after the shim appeared")

		f.mu.Lock()
		defer f.mu.Unlock()

		require.Len(t, f.started, 1, "the shim was never run before it was there")
	})
}

func TestStartFailsWhenOpenFails(t *testing.T) {
	t.Parallel()

	f := &fakePane{open: errBoom, shim: func([]string) string { return reposOK }}
	c, r := f.client(t)

	err := c.Start(t.Context(), testApp(), false)
	require.ErrorIs(t, err, ErrDidNotStart)
	assert.Len(t, r.Calls(), 1, "no polling after a failed open")
}

func TestStartStopsWhenCancelled(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakePane{shim: func([]string) string { return reposNotUp }}
		c, _ := f.client(t)

		ctx, cancel := context.WithCancel(t.Context())

		go func() {
			time.Sleep(time.Second)
			cancel()
		}()

		require.ErrorIs(t, c.Start(ctx, testApp(), false), context.Canceled)
	})
}

func TestRunning(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string { return reposOK }}
	c, _ := f.client(t)
	assert.True(t, c.Running(t.Context()))

	f = &fakePane{shim: func([]string) string { return reposNotUp }}
	c, _ = f.client(t)
	assert.False(t, c.Running(t.Context()))
}

func TestShowSelectsTheTabThenRaisesPane(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string { return focusOK }}
	c, r := f.client(t)

	require.NoError(t, c.Show(t.Context(), testApp(), "p", "q"))

	calls := r.Calls()
	require.Len(t, calls, 2)
	assert.Equal(t, []string{c.Shim, "panes", "focus", "--pane", "p", "--panel", "q", "--source", "user", yesFlag, jsonFlag},
		shimCall(t, calls[0]))
	assert.Equal(t, []string{
		envProgram, "-i", "HOME=/home/example", "PATH=/usr/bin:/bin", "USER=example", "LOGNAME=example",
		"TMPDIR=/var/tmp/x", "SHELL=" + envValue(c.Env, "SHELL"), openProgram, "--env", "DO_NOT_TRACK=1", "--env",
		"RUNPANE_TELEMETRY_DISABLED=1",
		"-a", "/Applications/Pane.app",
	}, calls[1])
}

func TestShowOfAGoneTabDoesNotRaisePane(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string {
		return `{"ok":false,"error":{"code":"ERR_DAEMON_REQUEST_FAILED","message":"Pane p is archived and cannot be focused"}}`
	}}
	c, r := f.client(t)

	err := c.Show(t.Context(), testApp(), "p", "q")
	require.ErrorIs(t, err, ErrTabGone)
	assert.Len(t, r.Calls(), 1, "open is not run")
}

func TestShowReturnsOtherErrorsAsTheyAre(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string { return reposNotUp }}
	c, r := f.client(t)

	err := c.Show(t.Context(), testApp(), "p", "q")
	require.ErrorIs(t, err, ErrNotRunning)
	require.NotErrorIs(t, err, ErrTabGone)
	assert.Len(t, r.Calls(), 1)
}

func TestShowRefusesIDsOfTheWrongShape(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string { return focusOK }}
	c, r := f.client(t)

	for _, ids := range [][2]string{{"bad id", "q"}, {"p", "--x"}, {"", "q"}, {"p", ""}} {
		require.ErrorIs(t, c.Show(t.Context(), testApp(), ids[0], ids[1]), ErrBadID)
	}

	assert.Empty(t, r.Calls(), "neither command runs")
}

func TestQuit(t *testing.T) {
	t.Parallel()

	program := testApp().Path + "/Contents/MacOS/Pane"

	for name, tc := range map[string]struct {
		answer string
		ps     string
		psErr  error
		want   bool
	}{
		"quit and no process":                 {reposNotUp, "/sbin/launchd\n/usr/bin/ssh\n", nil, true},
		"quit but a process":                  {reposNotUp, "/sbin/launchd\n" + program + "\n", nil, false},
		"quit, but another copy of Pane runs": {reposNotUp, "/Users/example/Applications/Pane.app/Contents/MacOS/Pane\n", nil, false},
		"a timeout":                           {reposTimedOut, "", nil, false},
		"a closed connection":                 {`{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_CLOSED","message":"m"}}`, "", nil, false},
		"an unreadable answer":                {"garbage", "", nil, false},
		"running":                             {reposOK, "", nil, false},
		"quit but ps can't be read":           {reposNotUp, "", errBoom, false},
	} {
		f := &fakePane{shim: func([]string) string { return tc.answer }, ps: tc.ps, psErr: tc.psErr}
		c, _ := f.client(t)

		assert.Equal(t, tc.want, c.Quit(t.Context()), name)
	}

	// The CLI gone (~/.pane/bin removed: env finds no shim) is no answer either way, so ps
	// alone decides.
	for name, tc := range map[string]struct {
		ps   string
		want bool
	}{
		"the CLI gone and no process": {"/sbin/launchd\n", true},
		"the CLI gone but a process":  {program + "\n", false},
	} {
		r := &testutil.Runner{Script: func(_ context.Context, argv []string) ([]byte, []byte, error) {
			if argv[0] == psProgram {
				return []byte(tc.ps), nil, nil
			}

			return nil, nil, exitError(exitShimGone)
		}}

		assert.Equal(t, tc.want, Client{Run: r, Shim: "/nowhere/runpane"}.Quit(t.Context()), name)
	}
}

func TestLoginShell(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	unlisted := filepath.Join(dir, "nu")
	require.NoError(t, os.WriteFile(unlisted, []byte("x"), 0o600))

	dscl := func(out string, err error) *testutil.Runner {
		return &testutil.Runner{Stdout: out, Err: err}
	}

	t.Run("$SHELL naming an existing file is taken even if /etc/shells lacks it", func(t *testing.T) {
		t.Parallel()

		r := dscl("UserShell: /bin/zsh\n", nil)

		assert.Equal(t, unlisted, LoginShell(t.Context(), []string{"SHELL=" + unlisted, "USER=example"}, r))
		assert.Empty(t, r.Calls())
	})

	t.Run("a missing file falls back to the account's shell", func(t *testing.T) {
		t.Parallel()

		r := dscl("UserShell: /bin/fish\n", nil)

		got := LoginShell(t.Context(), []string{"SHELL=" + filepath.Join(dir, "missing"), "USER=example"}, r)
		assert.Equal(t, "/bin/fish", got)
		assert.Equal(t, [][]string{{dsclProgram, ".", "-read", "/Users/example", "UserShell"}}, r.Calls())
	})

	t.Run("no $SHELL, and LOGNAME for the user", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "/bin/bash", LoginShell(t.Context(), []string{"LOGNAME=example"}, dscl("UserShell: /bin/bash", nil)))
	})

	t.Run("a folder is no shell", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "/bin/sh", LoginShell(t.Context(), []string{"SHELL=" + dir, "USER=u"}, dscl("UserShell: /bin/sh\n", nil)))
	})

	t.Run("nothing to go on", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, LoginShell(t.Context(), nil, dscl("UserShell: /bin/sh\n", nil)))
		assert.Empty(t, LoginShell(t.Context(), []string{"USER=u"}, dscl("", errBoom)))
		assert.Empty(t, LoginShell(t.Context(), []string{"USER=u"}, dscl("garbage\n", nil)))
		assert.Empty(t, LoginShell(t.Context(), []string{"USER=u"}, nil))
	})
}

func TestShellSupported(t *testing.T) {
	t.Parallel()

	for shell, want := range map[string]bool{
		"/bin/sh": true, "/bin/bash": true, "/bin/zsh": true, "/bin/ksh": true, "/bin/dash": true,
		"/opt/homebrew/bin/fish": true, "zsh": true,
		"/opt/homebrew/bin/nu": false, "/usr/local/bin/xonsh": false, "/usr/local/bin/elvish": false,
		"": false, "/bin/zsh/": true, "/bin/zshx": false,
	} {
		assert.Equal(t, want, ShellSupported(shell), shell)
	}
}

func TestShowOfAPaneThatIsNotThereIsGone(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string {
		return `{"ok":false,"error":{"code":"ERR_RUNPANE_PANE_NOT_FOUND","message":"No Pane found with id p."}}`
	}}
	c, r := f.client(t)

	require.ErrorIs(t, c.Show(t.Context(), testApp(), "p", "q"), ErrTabGone)
	assert.Len(t, r.Calls(), 1)
}

func TestShowOfATabClosedInAPaneStillThereIsGone(t *testing.T) {
	t.Parallel()

	// The fixture is written by hand from Pane's bundle: no recording of it was kept.
	c := recorded(t, "panes-focus-panel-gone", true)

	err := c.Show(t.Context(), App{Path: filepath.Join(t.TempDir(), "Pane.app")}, paneA,
		"9dec90bb-de26-4515-9b1d-8fcb817af17c")
	require.ErrorIs(t, err, ErrTabGone, "and so open never runs: the replay answers that one command alone")
}

func TestShowPassesOtherRefusalsThroughUnchanged(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]string{
		"another code":                  `{"ok":false,"error":{"code":"ERR_RUNPANE_FAILED","message":"Unknown option"}}`,
		"the archived code, other text": `{"ok":false,"error":{"code":"ERR_DAEMON_REQUEST_FAILED","message":"The window is busy"}}`,
		"no code":                       `{"ok":false,"error":{"message":"is archived and cannot be focused"}}`,
	} {
		f := &fakePane{shim: func([]string) string { return answer }}
		c, r := f.client(t)

		err := c.Show(t.Context(), testApp(), "p", "q")
		require.NotErrorIs(t, err, ErrTabGone, name)

		_, ok := errors.AsType[RefusedError](err)
		assert.True(t, ok, name)
		assert.Len(t, r.Calls(), 1, "%s: Pane is not raised", name)
	}
}

func TestStartWithNoEnvironmentRunsOpenWithNone(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakePane{shim: func([]string) string { return reposOK }}
		c, r := f.client(t)
		c.Env = nil

		require.NoError(t, c.Start(t.Context(), testApp(), true))
		assert.Equal(t, []string{
			envProgram, "-i", openProgram, "-g", "--env", "DO_NOT_TRACK=1", "--env", "RUNPANE_TELEMETRY_DISABLED=1",
			"-a", "/Applications/Pane.app",
		}, r.Calls()[0])
	})
}

func TestStartEndsAtTwentySecondsEvenWhenAskingBlocks(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
			if isOpen(argv) {
				return nil, nil, nil
			}

			<-ctx.Done() // Pane never answers

			return nil, nil, ctx.Err()
		}}
		c := Client{Run: r, Shim: shimFile(t)}

		start := time.Now()

		require.ErrorIs(t, c.Start(t.Context(), testApp(), false), ErrDidNotStart)
		assert.Equal(t, 20*time.Second, time.Since(start), "not the 15 s of a read after the 20 s")
	})
}

func TestLoginShellGivesDirectoryServicesThreeSeconds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := &testutil.Runner{Script: func(ctx context.Context, _ []string) ([]byte, []byte, error) {
			<-ctx.Done()

			return nil, nil, ctx.Err()
		}}

		start := time.Now()

		assert.Empty(t, LoginShell(t.Context(), []string{"USER=u"}, r))
		assert.Equal(t, 3*time.Second, time.Since(start))
	})
}
