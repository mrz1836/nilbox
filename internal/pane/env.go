package pane

import (
	"slices"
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

// NewRunner returns the runner a Client runs its programs with by default: env as their whole
// environment, and output capped at OutputLimit. The client changes the shim's environment
// itself, whatever runner it is given (shimArgs).
func NewRunner(env []string) execpath.Exec {
	return execpath.Exec{Env: env, Limit: OutputLimit}
}

// shimArgs returns the arguments of envProgram that run the shim with words and --json in
// the environment its runner gives it, changed as every call needs: each PANE_* variable env
// names unset (a leaked one, from the app started inside a Pane tab, would join new panes to
// another's session), and both telemetry switches set. Only the variables' names reach the
// argument list, never a value of the app's.
func shimArgs(env []string, shim string, words []string) []string {
	var unset []string

	for _, kv := range env {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "PANE_") && !slices.Contains(unset, name) {
			unset = append(unset, name)
		}
	}

	args := make([]string, 0, 2*len(unset)+len(words)+4)
	for _, name := range unset {
		args = append(args, "-u", name)
	}

	args = append(args, telemetryOff, trackOff, shim)
	args = append(args, words...)

	return append(args, "--json")
}
