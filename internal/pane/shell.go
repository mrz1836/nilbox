package pane

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/mrz1836/nilbox/internal/execpath"
)

// dsclProgram reads an account's shell from Directory Services.
const dsclProgram = "/usr/bin/dscl"

// LoginShell finds the shell Pane types a command into, as Pane does: $SHELL from env when
// that file exists, else the account's shell from Directory Services (dscl). It returns ""
// when neither names one. It does not use the app's own shell reader, which would pass a shell
// missing from /etc/shells off as zsh.
func LoginShell(env []string, run execpath.Runner) string {
	shell := envValue(env, "SHELL")

	if info, err := os.Stat(shell); shell != "" && err == nil && info.Mode().IsRegular() {
		return shell
	}

	user := cmp.Or(envValue(env, "USER"), envValue(env, "LOGNAME"))
	if user == "" || run == nil {
		return ""
	}

	return accountShell(run, user)
}

// envValue returns the value of the named variable in env, or "".
func envValue(env []string, name string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}

	return ""
}

// accountShell asks Directory Services for the shell of the account user.
func accountShell(run execpath.Runner, user string) string {
	stdout, _, err := run.Run(context.Background(), dsclProgram, ".", "-read", "/Users/"+user, "UserShell")
	if err != nil {
		return ""
	}

	for line := range strings.SplitSeq(string(stdout), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "UserShell:"); ok {
			return strings.TrimSpace(rest)
		}
	}

	return ""
}

// ShellSupported reports whether the typed command works in the shell at path: sh, bash, zsh,
// ksh, dash, and fish. Others (nu, xonsh, elvish, ...) are not.
func ShellSupported(path string) bool {
	switch filepath.Base(path) {
	case "sh", "bash", "zsh", "ksh", "dash", "fish":
		return true
	}

	return false
}
