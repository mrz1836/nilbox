// Package trash moves a file or a folder to the Trash through Finder, so Finder's Put Back
// works, for the packages that offer it on the user's click: a tool's copy (integrations),
// and a private fork's clone (forkclones). What may go is the caller's to decide; this only
// moves it. It is macOS's alone.
package trash

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

const (
	// Program is macOS's own program that runs a script, by its path.
	Program = "/usr/bin/osascript"

	// automationDenied is the AppleScript error macOS returns when the user hasn't let the
	// app control Finder.
	automationDenied = "-1743"
)

var (
	// ErrAutomationDenied is returned when the user hasn't let the app control Finder.
	ErrAutomationDenied = errors.New("not allowed to control Finder")

	// ErrNoFinder is returned where nothing runs Finder's scripts, and ErrRelative for a path
	// that isn't absolute: Finder would read it against a folder of its own.
	ErrNoFinder = errors.New("no Finder here")
	ErrRelative = errors.New("the path isn't absolute")
)

// Move moves path to the Trash with run. shown is how the user knows it. The path is passed
// to the script as an argument, never written into it. Finder follows a link and trashes
// what it points to, so a caller refuses one first.
func Move(ctx context.Context, run execpath.Runner, path, shown string) error {
	if run == nil {
		return uierr.New(brand.Name+" can't move files to the Trash here.", ErrNoFinder)
	}

	if !filepath.IsAbs(path) {
		return fmt.Errorf("move %q to the Trash: %w", path, ErrRelative)
	}

	_, stderr, err := run.Run(ctx, Program,
		"-e", "on run argv",
		"-e", `tell application "Finder" to delete (POSIX file (item 1 of argv) as alias)`,
		"-e", "end run",
		path)

	switch {
	case err == nil:
		return nil
	case strings.Contains(string(stderr), automationDenied):
		return uierr.New(brand.Name+" isn't allowed to control Finder, so it can't move this to the Trash.",
			fmt.Errorf("%w: %w", ErrAutomationDenied, err))
	default:
		return uierr.New(fmt.Sprintf("Finder couldn't move %s to the Trash: %s", shown, said(stderr, err)), err)
	}
}

// said is the first line of what the script printed, or err's words with none.
func said(stderr []byte, err error) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(stderr)), "\n")
	if line == "" {
		line = err.Error()
	}

	return textutil.Clip(line, maxSaid)
}

// maxSaid caps what an error repeats of the script's words.
const maxSaid = 200
