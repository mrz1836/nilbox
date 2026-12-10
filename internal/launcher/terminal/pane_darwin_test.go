//go:build darwin

package terminal

import (
	"bufio"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestTheDefaultPaneDriverReadsASessionsTabFromItsProcess pins DefaultRegistry's Pane driver
// to procs.EnvOf: the tab is read from the session's own process, in a Pane tab, over the ref
// its record holds.
func TestTheDefaultPaneDriverReadsASessionsTabFromItsProcess(t *testing.T) {
	t.Parallel()

	// The test binary plays the agent: macOS hides the environment of its platform binaries,
	// such as /bin/sleep, from a caller that isn't root.
	path, fake := testutil.FakeTool(t, "agent", testutil.FakeRun{Stdout: "running\n", Sleep: time.Minute})

	env := append(os.Environ(), fake, "PANE_SESSION_ID="+testPaneID, "PANE_PANEL_ID="+testPanelID)
	cmd := exec.CommandContext(t.Context(), path) //nolint:gosec // the fake tool the test made
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Wait() }) // t.Context ends first, which stops it

	// The fake's first line comes from the program itself, so its environment is in place.
	_, err = bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)

	panes := &recordingPanes{}
	tab := Tab{TTY: "/dev/ttys004", PID: cmd.Process.Pid, Ref: PaneRef(otherPane, otherPanel)}

	require.NoError(t, DefaultRegistry(nil, panes).Focus(t.Context(), Pane, tab))
	assert.Equal(t, []string{testPaneID + "/" + testPanelID}, panes.shown, "the tab its process names, not its record's")
}
