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

// choices lists the terminals as Registry.Installed does, Pane, the one that hosts launches,
// last: iTerm2 and Warp installed as given, Terminal.app always, and Pane installed.
func choices(iterm, warp bool) []terminal.Choice {
	return []terminal.Choice{
		{ID: terminal.ITerm2, Installed: iterm},
		{ID: terminal.Warp, Installed: warp},
		{ID: terminal.TerminalApp, Installed: true},
		{ID: terminal.Pane, Installed: true},
	}
}

func TestRunsTerminalUsesALaunchTerminalThatHostsNothingAsIs(t *testing.T) {
	t.Parallel()

	for _, launch := range []terminal.ID{terminal.ITerm2, terminal.Warp, terminal.TerminalApp} {
		require.False(t, terminal.HostsLaunches(launch), launch)

		for _, runs := range []*terminal.ID{
			nil, new(terminal.ITerm2), new(terminal.TerminalApp), new(terminal.ID("no-such-terminal")),
		} {
			assert.Equal(t, launch, RunsTerminal(launch, runs, choices(true, true)), "launch %q, runs %v", launch, runs)
			assert.Equal(t, launch, RunsTerminal(launch, runs, nil), "whatever is installed")
		}
	}
}

func TestRunsTerminalWithPaneChosen(t *testing.T) {
	t.Parallel()

	require.True(t, terminal.HostsLaunches(terminal.Pane))

	tests := []struct {
		name      string
		runs      *terminal.ID
		installed []terminal.Choice
		want      terminal.ID
	}{
		{"set, installed, and not the first", new(terminal.TerminalApp), choices(true, true), terminal.TerminalApp},
		{"set, installed, and the first", new(terminal.ITerm2), choices(true, true), terminal.ITerm2},
		{"set but not installed", new(terminal.ITerm2), choices(false, true), terminal.Warp},
		{"automatic: the first installed", nil, choices(true, true), terminal.ITerm2},
		{"automatic: skips a terminal that isn't installed", nil, choices(false, true), terminal.Warp},
		{"automatic: Terminal.app is always installed", nil, choices(false, false), terminal.TerminalApp},
		{"Pane itself is ignored", new(terminal.Pane), choices(true, true), terminal.ITerm2},
		{"an unknown terminal is ignored", new(terminal.ID("no-such-terminal")), choices(true, true), terminal.ITerm2},
		{"nothing installed: the launch terminal", nil, nil, terminal.Pane},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, RunsTerminal(terminal.Pane, tt.runs, tt.installed))
		})
	}
}

// withPane registers fakes for iTerm2, Warp, Terminal.app, and Pane, chooses Pane to launch in,
// and returns an opener that finds iTerm2, Warp, and Pane installed.
func withPane(t *testing.T, h *launchHarness) (opener *CommandOpener, iterm, warp, pane *focusDriver) {
	t.Helper()

	apps := t.TempDir()
	for _, bundle := range []string{"iTerm.app", "Warp.app", "Pane.app"} {
		require.NoError(t, os.Mkdir(filepath.Join(apps, bundle), 0o750))
	}

	iterm, warp, pane = &focusDriver{id: terminal.ITerm2}, &focusDriver{id: terminal.Warp}, &focusDriver{id: terminal.Pane}
	h.cfg.Registry = terminal.NewRegistry(iterm, warp, h.terminal, pane)
	require.NoError(t, testutil.ErrOf(h.settings.SetTerminal(t.Context(), terminal.Pane)))

	h.cfg.AppDirs = []string{apps}

	return NewCommandOpener(h.service()), iterm, warp, pane
}

func TestCommandOpenerKeepsRunsAwayFromPane(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	opener, iterm, warp, pane := withPane(t, h)
	path := writeRun(t, h)

	id, err := opener.Open(t.Context(), path)
	require.NoError(t, err)
	assert.Equal(t, terminal.ITerm2, id, "the first installed terminal that hosts nothing")
	assert.Equal(t, []string{path}, iterm.opened)
	assert.Empty(t, pane.opened, "never the host")

	opened, err := opener.OpenFolder(t.Context(), h.clone)
	require.NoError(t, err)
	assert.False(t, opened, "iTerm2 can't open a folder; the caller writes a script")
	assert.Empty(t, pane.opened)

	require.NoError(t, testutil.ErrOf(h.settings.SetRunsTerminal(t.Context(), new(terminal.TerminalApp))))

	id, err = opener.Open(t.Context(), path)
	require.NoError(t, err)
	assert.Equal(t, terminal.TerminalApp, id, "the runs terminal setting")
	assert.Equal(t, []string{path}, h.terminal.opened)
	assert.Equal(t, []string{path}, iterm.opened)
	assert.Empty(t, warp.opened)
	assert.Empty(t, pane.opened)
}

func TestCommandOpenerFocusWithNoIDUsesTheRunsTerminal(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	opener, iterm, warp, pane := withPane(t, h)
	tab := terminal.Tab{TTY: "/dev/ttys004", PID: 4100}

	require.NoError(t, opener.Focus(t.Context(), "", tab))
	assert.Equal(t, []terminal.Tab{tab}, iterm.tabs)
	assert.Empty(t, pane.tabs)

	require.NoError(t, opener.Focus(t.Context(), terminal.Warp, tab))
	assert.Equal(t, []terminal.Tab{tab}, warp.tabs, "a recorded ID is kept")
}

func TestCommandOpenerChangesNothingForATerminalThatHostsNothing(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	iterm, warp := withFocusers(t, h, terminal.Warp)
	tab := terminal.Tab{TTY: "/dev/ttys004", PID: 4100}

	require.NoError(t, testutil.ErrOf(h.settings.SetRunsTerminal(t.Context(), new(terminal.TerminalApp))))
	require.NoError(t, NewCommandOpener(h.service()).Focus(t.Context(), "", tab))
	assert.Equal(t, []terminal.Tab{tab}, warp.tabs, "the launch terminal, whatever the runs setting says")
	assert.Empty(t, iterm.tabs)
}

func TestCommandOpenerRunsTerminalIsTheLaunchTerminalWhenItHostsNothing(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	withFocusers(t, h, terminal.ITerm2)

	id, err := NewCommandOpener(h.service()).RunsTerminal(t.Context())
	require.NoError(t, err)
	assert.Equal(t, terminal.ITerm2, id)
}

func TestCommandOpenerRunsTerminalWithPaneIsWhereARunOpens(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	opener, iterm, _, pane := withPane(t, h)

	id, err := opener.RunsTerminal(t.Context())
	require.NoError(t, err)
	assert.Equal(t, terminal.ITerm2, id, "not Pane, the launch terminal")

	id, err = h.service().RunsTerminal(t.Context())
	require.NoError(t, err)
	assert.Equal(t, terminal.ITerm2, id, "the window is told the same, through the bound service")
	assert.Empty(t, iterm.opened, "saying where a run goes opens nothing")
	assert.Empty(t, pane.opened)
}

func TestCommandOpenerOpensAFolderInAWarpChosenToRunIn(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	warp := &folderDriver{id: terminal.Warp}
	h.cfg.Registry = terminal.NewRegistry(h.iterm, warp, h.terminal, &focusDriver{id: terminal.Pane})

	apps := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(apps, "Warp.app"), 0o750))
	require.NoError(t, testutil.ErrOf(h.settings.SetTerminal(t.Context(), terminal.Pane)))
	require.NoError(t, testutil.ErrOf(h.settings.SetRunsTerminal(t.Context(), new(terminal.Warp))))

	h.cfg.AppDirs = []string{apps}

	opened, err := NewCommandOpener(h.service()).OpenFolder(t.Context(), h.clone)
	require.NoError(t, err)
	assert.True(t, opened)
	assert.Equal(t, []string{h.clone}, warp.folders, "Warp, the runs terminal, opens the folder itself")
	assert.Empty(t, h.iterm.opened)
}

func TestCommandOpenerFallsBackWhenTheRunsTerminalIsNotInstalled(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	_, iterm, warp, pane := withPane(t, h)

	require.NoError(t, testutil.ErrOf(h.settings.SetRunsTerminal(t.Context(), new(terminal.ITerm2))))

	// No app installed but Terminal.app, which comes with the system.
	h.cfg.AppDirs = []string{t.TempDir()}

	id, err := NewCommandOpener(h.service()).Open(t.Context(), writeRun(t, h))
	require.NoError(t, err)
	assert.Equal(t, terminal.TerminalApp, id, "iTerm2 is set but not installed")
	assert.Empty(t, iterm.opened)
	assert.Empty(t, warp.opened)
	assert.Empty(t, pane.opened)
}

// TestCommandOpenerRefusesPaneWhenNoOtherTerminalIsRegistered: with Pane chosen and no other
// terminal to open a followed run in, a run is refused in words, never opened in Pane.
func TestCommandOpenerRefusesPaneWhenNoOtherTerminalIsRegistered(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	pane := &focusDriver{id: terminal.Pane}
	h.cfg.Registry = terminal.NewRegistry(pane)
	require.NoError(t, testutil.ErrOf(h.settings.SetTerminal(t.Context(), terminal.Pane)))

	apps := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(apps, "Pane.app"), 0o750))

	h.cfg.AppDirs = []string{apps}
	opener := NewCommandOpener(h.service())

	_, err := opener.Open(t.Context(), writeRun(t, h))
	require.ErrorIs(t, err, ErrNoRunsTerminal)
	assert.Empty(t, pane.opened, "never the host")

	_, err = opener.RunsTerminal(t.Context())
	require.ErrorIs(t, err, ErrNoRunsTerminal, "only Pane is installed")

	h.cfg.Registry = terminal.NewRegistry()

	_, err = NewCommandOpener(h.service()).RunsTerminal(t.Context())
	require.ErrorIs(t, err, terminal.ErrUnsupportedOS, "a registry with no drivers")
}
