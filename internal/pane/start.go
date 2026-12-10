package pane

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/execpath"
)

// How Start waits for a Pane it has opened: it asks every pollEvery, for up to startWait.
const (
	pollEvery = 250 * time.Millisecond
	startWait = 20 * time.Second
)

// The programs Start, Show, and Quit run, by absolute path.
const (
	envProgram  = "/usr/bin/env"
	openProgram = "/usr/bin/open"
	psProgram   = "/bin/ps"
)

// openEnv returns the only variables `open` is given, besides SHELL (open). `open` hands the
// whole environment of its caller to a Pane it starts, so every tab of Pane would carry the
// app's (API keys, an agent's config folder, and so on).
func openEnv() []string {
	return []string{"HOME", "PATH", "USER", "LOGNAME", "TMPDIR"}
}

// ErrDidNotStart is returned when Pane was opened but did not answer within twenty seconds, or
// could not be opened.
var ErrDidNotStart = errors.New("the Pane app did not start; open Pane yourself and try again")

// ErrTabGone is returned by Show when Pane refuses to select the tab because its pane is
// archived or gone. Pane is not raised then.
var ErrTabGone = errors.New("that tab is gone from Pane")

// Running reports whether Pane answers: enough to decide to start it, and not enough to decide
// to write its config (see Quit).
func (c Client) Running(ctx context.Context) bool {
	_, err := c.Repos(ctx)

	return err == nil
}

// Start opens Pane and waits until it answers, for up to twenty seconds, asking every 250 ms.
// The wait is on the real clock (clock.Sleep and a context timeout, which a test runs in a
// synctest bubble), so no clock the caller holds can end it at once or never. background opens
// Pane without bringing it forward (open -g). On the first start of all it also waits for the
// shim to appear. It fails with ErrDidNotStart.
func (c Client) Start(ctx context.Context, app App, background bool) error {
	if err := c.open(ctx, app, background); err != nil {
		return fmt.Errorf("%w: %w", ErrDidNotStart, err)
	}

	pctx, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()

	for !shimReady(c.Shim) || !c.Running(pctx) {
		if err := ctx.Err(); err != nil {
			return err
		}

		if pctx.Err() != nil {
			return ErrDidNotStart
		}

		_ = clock.Sleep(pctx, pollEvery)
	}

	return nil
}

// Show selects a tab in Pane, then brings Pane forward. Pane refusing the selection because
// the pane is archived or gone is ErrTabGone, and Pane is not raised; any other refusal is
// returned as it came. Both IDs must pass ValidID first.
func (c Client) Show(ctx context.Context, app App, paneID, panelID string) error {
	if !ValidID(paneID) || !ValidID(panelID) {
		return ErrBadID
	}

	if err := c.FocusTab(ctx, paneID, panelID); err != nil {
		if r, ok := errors.AsType[RefusedError](err); ok && gone(r) {
			return fmt.Errorf("%w: %w", ErrTabGone, err)
		}

		return err
	}

	return c.open(ctx, app, false)
}

// gone reports whether a refusal of `panes focus` says the tab can't be selected because it
// or its pane is gone: the pane is archived, or Pane has no such pane, or no such tab (one
// closed in a pane still there, or one that belongs to another pane).
func gone(r RefusedError) bool {
	switch r.Code {
	case "ERR_RUNPANE_PANE_NOT_FOUND", "ERR_RUNPANE_PANEL_NOT_FOUND":
		return true
	case "ERR_DAEMON_REQUEST_FAILED":
		if strings.Contains(r.Message, "is archived and cannot be focused") {
			return true
		}
	}

	return strings.Contains(r.Message, "does not belong to Pane")
}

// paneProgram is the end of the path of Pane's own program, in any copy of the app.
const paneProgram = "/Contents/MacOS/Pane"

// Quit reports whether Pane is certainly not running: its CLI says there is no Pane to
// reach, or is gone itself (~/.pane/bin removed), and not a timeout, a closed connection, or
// an unreadable answer; and no process anywhere runs a Pane's own program, a copy of the app
// other than the one found included. It is what to ask before writing Pane's config.
func (c Client) Quit(ctx context.Context) bool {
	_, err := c.Repos(ctx)

	return c.quitAfter(ctx, err)
}

// quitAfter is Quit given the error Repos answered with.
func (c Client) quitAfter(ctx context.Context, reposErr error) bool {
	if !errors.Is(reposErr, ErrNotRunning) && !errors.Is(reposErr, ErrNotInstalled) {
		return false
	}

	stdout, _, err := c.Run.Run(ctx, psProgram, "-Ao", "comm")
	if err != nil {
		return false
	}

	for line := range strings.SplitSeq(string(stdout), "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), paneProgram) {
			return false
		}
	}

	return true
}

// open opens the Pane at app.Path, with the telemetry switches and nothing else of the
// app's environment but what openArgs passes.
func (c Client) open(ctx context.Context, app App, background bool) error {
	args := append(openArgs(c.Env), openProgram)
	if background {
		args = append(args, "-g")
	}

	args = append(args, "--env", "DO_NOT_TRACK=1", "--env", "RUNPANE_TELEMETRY_DISABLED=1", "-a", app.Path)

	if _, stderr, err := c.Run.Run(ctx, envProgram, args...); err != nil {
		if msg := execpath.FirstLine(stderr); msg != "" {
			return fmt.Errorf("open: %w: %s", err, msg)
		}

		return fmt.Errorf("open: %w", err)
	}

	return nil
}

// openArgs are env's arguments that start `open` through env with a scrubbed environment:
// -i, the variables a program needs (openEnv), each as env has it, and SHELL when it is the
// shell LoginShell takes (envShell). Pane then types into the shell the launch checked, and,
// with no SHELL, falls back to the account's shell, as LoginShell does.
func openArgs(env []string) []string {
	args := []string{"-i"}

	for _, name := range openEnv() {
		if v, ok := envLookup(env, name); ok {
			args = append(args, name+"="+v)
		}
	}

	if shell := envShell(env); shell != "" {
		args = append(args, "SHELL="+shell)
	}

	return args
}

// shimReady reports whether the shim at path is there to run.
func shimReady(path string) bool {
	info, err := os.Stat(path)

	return err == nil && execpath.Executable(info.Mode())
}
