package launcher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// isWarpHost stands in for a terminal that hosts launches: Warp, since none really does yet.
func isWarpHost(id terminal.ID) bool { return id == terminal.Warp }

func choices(iterm, warp bool) []terminal.Choice {
	return []terminal.Choice{
		{ID: terminal.ITerm2, Installed: iterm},
		{ID: terminal.Warp, Installed: warp},
		{ID: terminal.TerminalApp, Installed: true},
	}
}

func TestRunsTerminalUsesALaunchTerminalThatHostsNothingAsIs(t *testing.T) {
	t.Parallel()

	for _, launch := range terminal.All() {
		for _, runs := range []terminal.ID{"", terminal.ITerm2, terminal.TerminalApp, "no-such-terminal"} {
			assert.Equal(t, launch, RunsTerminal(launch, runs, choices(false, false)), "launch %q, runs %q", launch, runs)
			assert.Equal(t, launch, runsTerminal(func(terminal.ID) bool { return false }, launch, runs, nil))
		}
	}
}

func TestRunsTerminalWithAHost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		runs      terminal.ID
		installed []terminal.Choice
		want      terminal.ID
	}{
		{"set and installed", terminal.TerminalApp, choices(true, true), terminal.TerminalApp},
		{"set and installed, though not the first", terminal.TerminalApp, choices(true, true), terminal.TerminalApp},
		{"set but not installed", terminal.ITerm2, choices(false, true), terminal.TerminalApp},
		{"empty: the first installed", "", choices(true, true), terminal.ITerm2},
		{"empty: skips a terminal that isn't installed", "", choices(false, true), terminal.TerminalApp},
		{"a host itself is ignored", terminal.Warp, choices(true, true), terminal.ITerm2},
		{"an unknown terminal is ignored", "no-such-terminal", choices(true, true), terminal.ITerm2},
		{"nothing installed: the launch terminal", "", nil, terminal.Warp},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, runsTerminal(isWarpHost, terminal.Warp, tt.runs, tt.installed))
		})
	}
}

func TestRunsTerminalNeverPicksAHostWhenNoneHostsYet(t *testing.T) {
	t.Parallel()

	assert.False(t, terminal.HostsLaunches(terminal.ITerm2))
	assert.False(t, terminal.HostsLaunches(terminal.Warp))
	assert.False(t, terminal.HostsLaunches(terminal.TerminalApp))
}

// withHost registers fakes for iTerm2, Warp (the host, here), and Terminal.app, chooses Warp
// to launch in, and returns an opener that thinks only Warp hosts launches, with iTerm2 and
// Warp installed.
func withHost(t *testing.T, h *launchHarness) (*CommandOpener, *focusDriver, *focusDriver) {
	t.Helper()

	apps := t.TempDir()
	for _, bundle := range []string{"iTerm.app", "Warp.app"} {
		require.NoError(t, os.Mkdir(filepath.Join(apps, bundle), 0o750))
	}

	iterm, warp := withFocusers(t, h, terminal.Warp)
	opener := NewCommandOpener(h.service(), apps)
	opener.hosts = isWarpHost

	return opener, iterm, warp
}

func TestCommandOpenerKeepsRunsAwayFromAHost(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	opener, iterm, warp := withHost(t, h)
	path := writeRun(t, h)

	id, err := opener.Open(t.Context(), path)
	require.NoError(t, err)
	assert.Equal(t, terminal.ITerm2, id, "the first installed terminal that hosts nothing")
	assert.Equal(t, []string{path}, iterm.opened)
	assert.Empty(t, warp.opened, "never the host")

	opened, err := opener.OpenFolder(t.Context(), h.clone)
	require.NoError(t, err)
	assert.False(t, opened, "iTerm2 can't open a folder; the caller writes a script")
	assert.Empty(t, warp.opened)

	require.NoError(t, testutil.ErrOf(h.settings.SetRunsTerminal(t.Context(), terminal.TerminalApp)))

	id, err = opener.Open(t.Context(), path)
	require.NoError(t, err)
	assert.Equal(t, terminal.TerminalApp, id, "the runs terminal setting")
	assert.Equal(t, []string{path}, h.terminal.opened)
	assert.Equal(t, []string{path}, iterm.opened)
	assert.Empty(t, warp.opened)
}

func TestCommandOpenerFocusWithNoIDUsesTheRunsTerminal(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	opener, iterm, warp := withHost(t, h)
	tab := terminal.Tab{TTY: "/dev/ttys004", PID: 4100}

	require.NoError(t, opener.Focus(t.Context(), "", tab))
	assert.Equal(t, []terminal.Tab{tab}, iterm.tabs)
	assert.Empty(t, warp.tabs)

	require.NoError(t, opener.Focus(t.Context(), terminal.Warp, tab))
	assert.Equal(t, []terminal.Tab{tab}, warp.tabs, "a recorded ID is kept")
}

func TestCommandOpenerChangesNothingForATerminalThatHostsNothing(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	iterm, warp := withFocusers(t, h, terminal.Warp)
	tab := terminal.Tab{TTY: "/dev/ttys004", PID: 4100}

	require.NoError(t, testutil.ErrOf(h.settings.SetRunsTerminal(t.Context(), terminal.TerminalApp)))
	require.NoError(t, NewCommandOpener(h.service()).Focus(t.Context(), "", tab))
	assert.Equal(t, []terminal.Tab{tab}, warp.tabs, "the launch terminal, whatever the runs setting says")
	assert.Empty(t, iterm.tabs)
}
