//go:build unix

package procs_test

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/procs"
)

// startShell starts a shell running script, which prints a line once it is ready, and
// returns its PID and a channel that gets how it ended once it is reaped.
func startShell(t *testing.T, script string) (int, <-chan *os.ProcessState) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script) //nolint:gosec // the test's own script
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())

	_, err = out.Read(make([]byte, 1))
	require.NoError(t, err)

	ended := make(chan *os.ProcessState, 1)
	done := make(chan struct{})

	go func() {
		defer close(done)

		_ = cmd.Wait()
		ended <- cmd.ProcessState
	}()

	t.Cleanup(func() {
		_ = cmd.Process.Kill()

		<-done
	})

	return cmd.Process.Pid, ended
}

// signalOf is the signal that ended a process.
func signalOf(t *testing.T, state *os.ProcessState) syscall.Signal {
	t.Helper()

	status, ok := state.Sys().(syscall.WaitStatus)
	require.True(t, ok)

	return status.Signal()
}

func TestStopAsksFirst(t *testing.T) {
	t.Parallel()

	pid, ended := startShell(t, "echo ready; while :; do :; done")

	require.NoError(t, procs.Stop(t.Context(), []int{deadPID(t), pid}), "one already gone counts as stopped")
	assert.Equal(t, syscall.SIGTERM, signalOf(t, <-ended))
}

func TestStopKillsWhatIgnoresIt(t *testing.T) {
	t.Parallel()

	pid, ended := startShell(t, "trap '' TERM; echo ready; while :; do sleep 0.1; done")

	require.NoError(t, procs.Stop(t.Context(), []int{pid}))
	assert.Equal(t, syscall.SIGKILL, signalOf(t, <-ended))
}

func TestStopKillsNoneOnceItsContextEnds(t *testing.T) {
	t.Parallel()

	pid, _ := startShell(t, "trap '' TERM; echo ready; while :; do sleep 0.1; done")

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	require.ErrorIs(t, procs.Stop(ctx, []int{pid}), context.DeadlineExceeded)
	assert.True(t, procs.Alive(pid))
}

func TestStopRefusesAnInvalidPID(t *testing.T) {
	t.Parallel()

	for _, pid := range []int{0, -1, procs.MaxPID + 1} {
		require.Error(t, procs.Stop(t.Context(), []int{pid}), "pid %d", pid)
	}

	require.NoError(t, procs.Stop(t.Context(), nil))
}
