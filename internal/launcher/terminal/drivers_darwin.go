//go:build darwin

package terminal

import (
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/procs"
)

// DefaultRegistry returns the terminal drivers for macOS: iTerm2 (the default), Warp,
// Terminal.app, and Pane. Each runs its programs through executor, and Warp's reads a
// session's focus link from its process with procs.EnvOf. Pane's opens launches and shows
// their tabs through panes, which core adapts over internal/pane, reading a session's tab
// from its process with procs.EnvOf too; nil means Pane can't be reached yet, and its
// launches fail with ErrNoPaneLauncher.
func DefaultRegistry(executor execpath.Runner, panes PaneLauncher) Registry {
	return NewRegistry(itermDriver{executor: executor}, warpDriver{executor: executor, env: procs.EnvOf},
		terminalAppDriver{executor: executor}, paneDriver{panes: panes, env: procs.EnvOf})
}
