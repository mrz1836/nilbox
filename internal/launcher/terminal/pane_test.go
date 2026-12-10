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

// recordingPanes is a PaneLauncher that records the launch it is given and answers as told.
type recordingPanes struct {
	got    Launch
	calls  int
	opened Opened
	err    error
}

func (r *recordingPanes) OpenLaunch(_ context.Context, l Launch) (Opened, error) {
	r.calls++
	r.got = l

	return r.opened, r.err
}

func TestPaneIDsAndOrder(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []ID{ITerm2, Warp, TerminalApp, Pane}, All(), "Pane comes last: only the user chooses it")
	assert.True(t, Valid(Pane))
	assert.Equal(t, "Pane", Name(Pane))
	assert.True(t, HostsLaunches(Pane))

	for _, id := range []ID{ITerm2, Warp, TerminalApp, Automatic, "kitty"} {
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
