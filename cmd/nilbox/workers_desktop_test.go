//go:build desktop

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/core"
	"github.com/mrz1836/nilbox/internal/desktop"
)

// TestTheShellRunsTheTidyUpOfRemovedWorktreesPanes: the worker that archives a removed
// worktree's pane in Pane is among the work the shell runs from its start and cancels and
// waits for at its stop, so the worktree service's queue is drained while the app runs.
func TestTheShellRunsTheTidyUpOfRemovedWorktreesPanes(t *testing.T) {
	t.Parallel()

	c := &core.Core{PaneTidy: &core.PaneTidy{}}

	assert.Contains(t, shellWorkers(c), desktop.Worker(c.PaneTidy))
}
