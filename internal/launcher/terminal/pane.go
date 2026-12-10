package terminal

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// appPane names Pane in error messages and sentences.
const appPane = "Pane"

// PaneBudget is the whole time a launch may spend opening in Pane: starting Pane, and every
// call to it (a launch never waits behind another of its folder: core refuses it at once).
// Core gives the open one context with this deadline, and RunOnceDeadline is longer than it
// by a margin, so a launch reported as opened is always a script that can still start.
const PaneBudget = 90 * time.Second

// ErrHostNeedsLaunch is returned by a host's Open: a host can't run a bare script, it needs
// the launch (Host.OpenLaunch).
var ErrHostNeedsLaunch = errors.New("this terminal opens launches itself, not a script")

// ErrNoPaneLauncher is returned when Pane is asked to open a launch and nothing was given to
// reach it.
// It is worded for the window, so it can never reach it raw.
var ErrNoPaneLauncher = uierr.New("This build can't reach Pane. Choose another terminal in Settings → Launching.",
	errNoPaneLauncher)

// errNoPaneLauncher is what ErrNoPaneLauncher is worded over.
var errNoPaneLauncher = errors.New("no way to reach Pane was given")

// PaneLauncher opens a launch in Pane. Core adapts internal/pane over it, so this package
// doesn't import that one.
type PaneLauncher interface {
	// OpenLaunch runs l's script in Pane and says where.
	OpenLaunch(ctx context.Context, l Launch) (Opened, error)
}

// paneDriver is the Pane host.
type paneDriver struct {
	panes PaneLauncher
}

var _ Host = paneDriver{}

// ID returns Pane.
func (paneDriver) ID() ID { return Pane }

// Open is refused: a launch is opened with OpenLaunch.
func (paneDriver) Open(context.Context, string) error { return ErrHostNeedsLaunch }

// Unset returns the variables Pane's own attribution sets in the tabs it runs, which every
// script run in Pane unsets so the user stays the committer.
func (paneDriver) Unset() []string { return []string{"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} }

// Command returns what Pane types for the script (PaneCommand).
func (paneDriver) Command(script string) string { return PaneCommand(script) }

// OpenLaunch hands the launch to Pane's launcher, unchanged, and returns what it reports.
func (d paneDriver) OpenLaunch(ctx context.Context, l Launch) (Opened, error) {
	if err := validateScriptPath(l.Script); err != nil {
		return Opened{}, err
	}

	if d.panes == nil {
		return Opened{}, ErrNoPaneLauncher
	}

	return d.panes.OpenLaunch(ctx, l)
}

// PaneCommand is the command Pane types into its tab's shell to run the script: it leaves
// the worktree the tab's shell starts in for the home folder, then runs the script, which
// changes into the worktree in its own process. The word forms (~, &&, single quotes) mean
// the same in sh, bash, zsh, ksh, dash, and fish 3 or newer.
func PaneCommand(script string) string {
	return "cd ~ && " + textutil.ShellQuote(script)
}

// paneIDPattern is the shape of a pane's or a tab's ID in a pane:// link.
var paneIDPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

// PaneRef is the locator recorded for a tab of Pane: "<pane ID>/<tab ID>". It is "" unless
// both IDs have the shape of a link's.
func PaneRef(paneID, panelID string) string {
	if !paneIDPattern.MatchString(paneID) || !paneIDPattern.MatchString(panelID) {
		return ""
	}

	return paneID + "/" + panelID
}

// ParsePaneRef splits a PaneRef into its pane and tab IDs. Anything else, including an empty
// string, reads as no ref.
func ParsePaneRef(ref string) (paneID, panelID string, ok bool) {
	paneID, panelID, found := strings.Cut(ref, "/")
	if !found || !paneIDPattern.MatchString(paneID) || !paneIDPattern.MatchString(panelID) {
		return "", "", false
	}

	return paneID, panelID, true
}
