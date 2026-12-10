package terminal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/execpath"
)

const (
	testPaneID  = "6d74cb82-0fcc-4963-ad1a-8a7442564ed5"
	testPanelID = "2da09cb1-5ae2-4e5e-8c26-d1baaa94c5c2"
)

// recordingPanes is a PaneLauncher that records the launch it is given, and each tab it is
// asked to show as "<pane>/<tab>", and answers as told.
type recordingPanes struct {
	got    Launch
	calls  int
	opened Opened
	err    error
	shown  []string
}

func (r *recordingPanes) OpenLaunch(_ context.Context, l Launch) (Opened, error) {
	r.calls++
	r.got = l

	return r.opened, r.err
}

func (r *recordingPanes) ShowTab(_ context.Context, paneID, panelID string) error {
	r.shown = append(r.shown, paneID+"/"+panelID)

	return r.err
}

func TestPaneIDsAndOrder(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []ID{ITerm2, Warp, TerminalApp, Pane}, All(), "Pane comes last: only the user chooses it")
	assert.True(t, Valid(Pane))
	assert.Equal(t, "Pane", Name(Pane))
	assert.True(t, HostsLaunches(Pane))

	for _, id := range []ID{ITerm2, Warp, TerminalApp, "", "kitty"} {
		assert.False(t, HostsLaunches(id), id)
	}

	r := NewRegistry(paneDriver{}, &fakeDriver{id: Warp}, &fakeDriver{id: TerminalApp}, &fakeDriver{id: ITerm2})
	assert.Equal(t, []ID{ITerm2, Pane, TerminalApp, Warp}, r.IDs(), "IDs are sorted")

	d, err := r.Get(Pane)
	require.NoError(t, err)

	_, isHost := d.(Host)
	assert.True(t, isHost)
}

func TestPaneUnsetsTheCommitterAndTypesAScriptCommand(t *testing.T) {
	t.Parallel()

	d := paneDriver{}

	assert.Equal(t, []string{"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"}, d.Unset())

	d.Unset()[0] = "changed"
	assert.Equal(t, "GIT_COMMITTER_NAME", d.Unset()[0], "Unset returns a list of its own")
}

func TestPaneCommand(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `cd ~ && '/launch/pr-1.command'`, paneDriver{}.Command("/launch/pr-1.command"))
	assert.Equal(t, `cd ~ && '/launch dir/it'\''s.command'`, PaneCommand("/launch dir/it's.command"))
}

// TestPaneCommandRunsTheScriptInAShell proves the typed command's quoting against a real sh.
func TestPaneCommandRunsTheScriptInAShell(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "it's a dir")
	require.NoError(t, os.Mkdir(dir, 0o700))

	script := filepath.Join(dir, "s.command")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho ran\n"), 0o700)) //nolint:gosec // the script must be runnable

	out, _, err := execpath.Exec{}.Run(t.Context(), "/bin/sh", "-c", PaneCommand(script))
	require.NoError(t, err)
	assert.Equal(t, "ran\n", string(out))
}

func TestPaneShellCommandChangesIntoTheFolderAlone(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `cd -- '/work/example-repo'`, PaneShellCommand("/work/example-repo"))

	// A folder whose name a shell would read otherwise: a quote, a space, and a $.
	dir := filepath.Join(t.TempDir(), "-it's $HOME")
	require.NoError(t, os.Mkdir(dir, 0o700))

	out, _, err := execpath.Exec{}.Run(t.Context(), "/bin/sh", "-c", PaneShellCommand(dir)+" && pwd -P")
	require.NoError(t, err)

	want, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	assert.Equal(t, want+"\n", string(out))
}

func TestPaneOpenIsRefused(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, paneDriver{}.Open(t.Context(), "/launch/pr-1.command"), ErrHostNeedsLaunch)
}

func TestPaneOpenLaunchPassesTheLaunchAndTheAnswerThrough(t *testing.T) {
	t.Parallel()

	in := Launch{
		Script: "/launch/pr-1.command", Dir: "/work/pr-1", Clone: "/work/repo", Agent: "claude",
		Pane: "repo #1", Tab: "Claude · Review", Focus: true, Known: testPaneID + "/" + testPanelID,
		Page: "https://github.com/acme-org/repo/pull/1",
	}
	panes := &recordingPanes{opened: Opened{Ref: "a/b", Notice: "Added.", Unconfirmed: true}}

	got, err := paneDriver{panes: panes}.OpenLaunch(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, in, panes.got)
	assert.Equal(t, panes.opened, got)
	assert.Equal(t, 1, panes.calls)

	panes.err = ErrTerminalOpen
	_, err = paneDriver{panes: panes}.OpenLaunch(t.Context(), in)
	require.ErrorIs(t, err, ErrTerminalOpen)
}

func TestPaneOpenLaunchRefusesAnUnsafeScriptAndAMissingLauncher(t *testing.T) {
	t.Parallel()

	panes := &recordingPanes{}

	_, err := paneDriver{panes: panes}.OpenLaunch(t.Context(), Launch{Script: "relative.command"})
	require.ErrorIs(t, err, ErrInvalidScriptPath)
	assert.Zero(t, panes.calls)

	_, err = paneDriver{}.OpenLaunch(t.Context(), Launch{Script: "/launch/pr-1.command"})
	require.ErrorIs(t, err, ErrNoPaneLauncher)
}

func TestPaneRefRoundTrips(t *testing.T) {
	t.Parallel()

	ref := PaneRef(testPaneID, testPanelID)
	assert.Equal(t, testPaneID+"/"+testPanelID, ref)

	pane, panel, ok := ParsePaneRef(ref)
	assert.True(t, ok)
	assert.Equal(t, testPaneID, pane)
	assert.Equal(t, testPanelID, panel)
}

func TestPaneRefReadsAMalformedOneAsNone(t *testing.T) {
	t.Parallel()

	for _, ref := range []string{
		"", "/", "a", "a/", "/b", "a/b/c", "a b/c", "a/b c", "-a/b", "a/-b", "a/b\n", "a;rm/b", "../b",
		testPaneID + "/" + strings.Repeat("x", 129),
	} {
		_, _, ok := ParsePaneRef(ref)
		assert.False(t, ok, "%q", ref)
	}

	assert.Empty(t, PaneRef("", testPanelID))
	assert.Empty(t, PaneRef(testPaneID, "a b"))
	assert.Empty(t, PaneRef("a/b", testPanelID))
}

// otherPane and otherPanel are a second tab of Pane's, as a session's record may name one.
const (
	otherPane  = "444b3e82-10b2-4365-8578-66fa2c6f793d"
	otherPanel = "a0f19757-7794-4b13-93ca-aa6c1e35b3cc"
)

// paneEnv is the agents' processes' environments as the Pane driver's env reads them: each
// process's variables by PID. It records the names it was asked for.
type paneEnv struct {
	vars  map[int]map[string]string
	asked []string
}

func (e *paneEnv) read(pid int, name string) (string, bool) {
	e.asked = append(e.asked, name)
	value, ok := e.vars[pid][name]

	return value, ok
}

// inTab is a process's variables in the tab panelID of the pane paneID, of a Pane started
// from iTerm2.
func inTab(paneID, panelID string) map[string]string {
	return map[string]string{"PANE_SESSION_ID": paneID, "PANE_PANEL_ID": panelID, "TERM_PROGRAM": "iTerm.app"}
}

func TestPaneFocusShowsTheTabTheSessionsProcessRunsIn(t *testing.T) {
	t.Parallel()

	panes := &recordingPanes{}
	env := &paneEnv{vars: map[int]map[string]string{4100: inTab(testPaneID, testPanelID)}}

	r := NewRegistry(paneDriver{panes: panes, env: env.read})
	require.NoError(t, r.Focus(t.Context(), Pane, Tab{TTY: "/dev/ttys004", PID: 4100, Ref: PaneRef(otherPane, otherPanel)}))
	assert.Equal(t, []string{testPaneID + "/" + testPanelID}, panes.shown,
		"where its process runs now, even though its record names another tab")
	assert.Equal(t, []string{"PANE_PANEL_ID", "PANE_SESSION_ID"}, env.asked, "those two variables alone")
}

func TestPaneFocusShowsTheRecordedTabWhenTheProcessCantTell(t *testing.T) {
	t.Parallel()

	ref := PaneRef(testPaneID, testPanelID)
	env := &paneEnv{vars: map[int]map[string]string{
		4300: {"TERM_PROGRAM": "iTerm.app"},
		4400: {"PANE_PANEL_ID": otherPanel},
		4500: {"PANE_SESSION_ID": otherPane},
	}}

	for name, tab := range map[string]Tab{
		"no process: just launched, its PID not known yet, or ended": {Ref: ref},
		"a process whose environment can't be read":                  {PID: 4200, Ref: ref},
		"a process with no Pane variables":                           {PID: 4300, Ref: ref},
		"only the tab's variable":                                    {PID: 4400, Ref: ref},
		"only the pane's variable":                                   {PID: 4500, Ref: ref},
		"a PID that isn't one":                                       {PID: -1, Ref: ref},
	} {
		panes := &recordingPanes{}

		require.NoError(t, paneDriver{panes: panes, env: env.read}.Focus(t.Context(), tab), name)
		assert.Equal(t, []string{testPaneID + "/" + testPanelID}, panes.shown, name)
	}
}

func TestPaneFocusNeverShowsAnIDOfTheWrongShape(t *testing.T) {
	t.Parallel()

	ref := PaneRef(otherPane, otherPanel)

	// Each breaks one of a link ID's rules: not empty, a letter, a digit, or _ first, then
	// letters, digits, ., _, and - alone, and at most 128 of them.
	for name, bad := range map[string]string{
		"empty":                  "",
		"a hyphen first":         "-" + testPanelID,
		"a dot first":            "." + testPanelID,
		"a space":                "2da09cb1 5ae2",
		"a slash":                "2da09cb1/5ae2",
		"a semicolon":            "2da09cb1;rm",
		"a trailing newline":     testPanelID + "\n",
		"a letter beyond ASCII":  "2da09cb1-ä",
		"129 characters":         strings.Repeat("a", 129),
		"a shell's substitution": "$(true)",
	} {
		for _, broken := range []map[string]string{
			{"PANE_SESSION_ID": bad, "PANE_PANEL_ID": testPanelID},
			{"PANE_SESSION_ID": testPaneID, "PANE_PANEL_ID": bad},
		} {
			env := &paneEnv{vars: map[int]map[string]string{4100: broken}}

			panes := &recordingPanes{}
			require.NoError(t, paneDriver{panes: panes, env: env.read}.Focus(t.Context(), Tab{PID: 4100, Ref: ref}), name)
			assert.Equal(t, []string{otherPane + "/" + otherPanel}, panes.shown, "%s: the recorded tab instead", name)

			panes = &recordingPanes{}
			err := paneDriver{panes: panes, env: env.read}.Focus(t.Context(), Tab{PID: 4100})
			require.ErrorIs(t, err, ErrNotInPane, name)
			assert.Empty(t, panes.shown, "%s: Pane is asked nothing", name)

			if bad != "" {
				assert.NotContains(t, err.Error(), bad, "%s: the error never repeats what was read", name)
			}
		}

		for _, recorded := range []string{bad + "/" + testPanelID, testPaneID + "/" + bad} {
			panes := &recordingPanes{}
			err := paneDriver{panes: panes, env: (&paneEnv{}).read}.Focus(t.Context(), Tab{Ref: recorded})
			require.ErrorIs(t, err, ErrNotInPane, "%s, recorded", name)
			assert.Empty(t, panes.shown, "%s, recorded: Pane is asked nothing", name)
		}
	}

	longest := strings.Repeat("a", 128)
	panes := &recordingPanes{}
	require.NoError(t, paneDriver{panes: panes}.Focus(t.Context(), Tab{Ref: longest + "/" + longest}))
	assert.Equal(t, []string{longest + "/" + longest}, panes.shown, "128 characters is a link ID")
}

func TestPaneFocusWithNoTabOrNoWayToPane(t *testing.T) {
	t.Parallel()

	panes := &recordingPanes{}
	env := &paneEnv{vars: map[int]map[string]string{4100: {"TERM_PROGRAM": "iTerm.app"}}}

	err := paneDriver{panes: panes, env: env.read}.Focus(t.Context(), Tab{TTY: "/dev/ttys004", PID: 4100})
	require.ErrorIs(t, err, ErrNotInPane, "neither its process nor its record names a tab")
	assert.Empty(t, panes.shown)

	require.ErrorIs(t, paneDriver{}.Focus(t.Context(), Tab{Ref: PaneRef(testPaneID, testPanelID)}), ErrNoPaneLauncher)

	panes.err = ErrNoSuchTab
	require.ErrorIs(t, paneDriver{panes: panes}.Focus(t.Context(), Tab{Ref: PaneRef(testPaneID, testPanelID)}),
		ErrNoSuchTab, "what Pane's way says comes back as it is")
}
