package pane

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/execpath"
)

// dsclProgram reads an account's shell from Directory Services.
const dsclProgram = "/usr/bin/dscl"

// dsclWait is how long Directory Services has to answer.
const dsclWait = 3 * time.Second

// LoginShell finds the shell Pane types a command into, as Pane does: $SHELL from env when
// that file exists, else the account's shell from Directory Services (dscl). It returns ""
// when neither names one. It does not use the app's own shell reader, which would pass a shell
// missing from /etc/shells off as zsh. Directory Services gets three seconds to answer.
func LoginShell(ctx context.Context, env []string, run execpath.Runner) string {
	if shell := envShell(env); shell != "" {
		return shell
	}

	user := cmp.Or(envValue(env, "USER"), envValue(env, "LOGNAME"))
	if user == "" || run == nil {
		return ""
	}

	return accountShell(ctx, run, user)
}

// envShell returns $SHELL from env when that file exists and is a regular file, as Pane
// takes it, or "".
func envShell(env []string) string {
	shell := envValue(env, "SHELL")

	if info, err := os.Stat(shell); shell != "" && err == nil && info.Mode().IsRegular() {
		return shell
	}

	return ""
}

// envValue returns the value of the named variable in env, or "".
func envValue(env []string, name string) string {
	v, _ := envLookup(env, name)

	return v
}

// envLookup returns the value of the named variable in env, the first that sets it, and
// whether env sets it.
func envLookup(env []string, name string) (string, bool) {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v, true
		}
	}

	return "", false
}

// accountShell asks Directory Services for the shell of the account user.
func accountShell(ctx context.Context, run execpath.Runner, user string) string {
	ctx, cancel := context.WithTimeout(ctx, dsclWait)
	defer cancel()

	stdout, _, err := run.Run(ctx, dsclProgram, ".", "-read", "/Users/"+user, "UserShell")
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
