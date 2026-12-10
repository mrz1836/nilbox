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

// openEnv returns the only variables `open` is given. `open` hands the whole environment of
// its caller to a Pane it starts, so every tab of Pane would carry the app's (API keys, an
// agent's config folder, and so on).
func openEnv() []string {
	return []string{"HOME", "PATH", "USER", "LOGNAME", "TMPDIR"}
}

// ErrDidNotStart is returned when Pane was opened but did not answer within twenty seconds, or
// could not be opened.
var ErrDidNotStart = errors.New("the Pane app did not start")

// ErrTabGone is returned by Show when Pane refuses to select the tab: its pane is archived or
// the tab is closed. Pane is not raised then.
var ErrTabGone = errors.New("that tab is gone from Pane")

// Running reports whether Pane answers: enough to decide to start it, and not enough to decide
// to write its config (see Quit).
func (c Client) Running(ctx context.Context) bool {
	_, err := c.Repos(ctx)

	return err == nil
}

// Start opens Pane and waits until it answers, for up to twenty seconds, asking every 250 ms
// on Client.Clock. background opens it without bringing it forward (open -g). On the first
// start of all it also waits for the shim to appear. It fails with ErrDidNotStart.
func (c Client) Start(ctx context.Context, app App, background bool) error {
	if err := c.open(ctx, app, background); err != nil {
		return fmt.Errorf("%w: %w", ErrDidNotStart, err)
	}

	clk := clock.Or(c.Clock)
	deadline := clk.Now().Add(startWait)

	pctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	for !shimReady(c.Shim) || !c.Running(pctx) {
		if err := c.wait(ctx, pctx, deadline.Sub(clk.Now())); err != nil {
			return err
		}
	}

	return nil
}

// wait sleeps one poll, and fails when the caller's context ended or no time is left.
func (c Client) wait(ctx, pctx context.Context, left time.Duration) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if left <= 0 || pctx.Err() != nil {
		return ErrDidNotStart
	}

	_ = clock.Sleep(pctx, min(pollEvery, left))

	return ctx.Err()
}

// Show selects a tab in Pane, then brings Pane forward. Pane refusing the selection (an
// archived pane, a closed tab) is ErrTabGone, and Pane is not raised. Both IDs must pass
// ValidID first.
func (c Client) Show(ctx context.Context, app App, paneID, panelID string) error {
	if !ValidID(paneID) || !ValidID(panelID) {
		return ErrBadID
	}

	if err := c.FocusTab(ctx, paneID, panelID); err != nil {
		if _, refused := errors.AsType[RefusedError](err); refused {
			return fmt.Errorf("%w: %w", ErrTabGone, err)
		}

		return err
	}

	return c.open(ctx, app, false)
}

// Quit reports whether Pane is certainly not running: its CLI says there is no Pane to
// reach (not a timeout, a closed connection, or an unreadable answer), and no process runs the
// app's own program. It is what to ask before writing Pane's config.
func (c Client) Quit(ctx context.Context, app App) bool {
	if _, err := c.Repos(ctx); !errors.Is(err, ErrNotRunning) {
		return false
	}

	stdout, _, err := c.Run.Run(ctx, psProgram, "-Ao", "comm")
	if err != nil {
		return false
	}

	program := app.Path + "/Contents/MacOS/Pane"

	for line := range strings.SplitSeq(string(stdout), "\n") {
		if strings.TrimSpace(line) == program {
			return false
		}
	}

	return true
}

// open opens the Pane at app.Path, with the telemetry switches and nothing else of the
// app's environment but the five variables a program needs.
func (c Client) open(ctx context.Context, app App, background bool) error {
	args := []string{"-i"}

	for _, name := range openEnv() {
		for _, kv := range c.Env {
			if strings.HasPrefix(kv, name+"=") {
				args = append(args, kv)

				break
			}
		}
	}

	args = append(args, openProgram)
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

// shimReady reports whether the shim at path is there to run.
func shimReady(path string) bool {
	info, err := os.Stat(path)

	return err == nil && execpath.Executable(info.Mode())
}
