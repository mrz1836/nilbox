package pane

import (
	"strings"

	"github.com/mrz1836/nilbox/internal/execpath"
)

// OutputLimit is the most of a command's output the client holds, in bytes.
const OutputLimit = 4 << 20

// The switches that keep Pane's CLI from reporting usage.
const (
	telemetryOff = "RUNPANE_TELEMETRY_DISABLED=1"
	trackOff     = "DO_NOT_TRACK=1"
)

// Env returns base without any PANE_* variable (a leaked one, from the app started inside a
// Pane tab, would join new panes to another's session) and with both telemetry switches set,
// once each. base is not changed.
func Env(base []string) []string {
	out := make([]string, 0, len(base)+2)

	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")

		if name == "RUNPANE_TELEMETRY_DISABLED" || name == "DO_NOT_TRACK" || strings.HasPrefix(name, "PANE_") {
			continue
		}

		out = append(out, kv)
	}

	return append(out, telemetryOff, trackOff)
}

// NewRunner returns the runner a Client runs the shim with: base through Env, and output
// capped at OutputLimit.
func NewRunner(base []string) execpath.Exec {
	return execpath.Exec{Env: Env(base), Limit: OutputLimit}
}
