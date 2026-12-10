package terminal

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/procs"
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

// PanePanelEnv is the variable Pane sets, in every tab it opens, to that tab's ID, which an
// agent started there inherits. Show in terminal reads it from a session's agent process:
// set, the session runs in Pane, whatever TERM_PROGRAM says, since a Pane started from
// another terminal hands that terminal's on to its tabs.
const PanePanelEnv = "PANE_PANEL_ID"

// paneSessionEnv is the variable Pane sets, in every tab it opens, to the tab's pane's ID
// (Pane calls a pane a session).
const paneSessionEnv = "PANE_SESSION_ID"

// ErrNotInPane is returned when no tab of Pane's is known for a session: its process
// names none (or none of a link's shape), and its record holds no ref.
var ErrNotInPane = errors.New("no Pane tab is known for the session")

// PaneLauncher opens a launch in Pane, and shows a tab of it. Core adapts internal/pane
// over it, so this package doesn't import that one.
type PaneLauncher interface {
	// OpenLaunch runs l's script in Pane and says where.
	OpenLaunch(ctx context.Context, l Launch) (Opened, error)

	// ShowTab selects the tab panelID of the pane paneID in Pane and brings Pane forward,
	// starting Pane first when it isn't running.
	ShowTab(ctx context.Context, paneID, panelID string) error
}

// paneDriver is the Pane host.
type paneDriver struct {
	panes PaneLauncher

	// env reads one environment variable of a running process, as procs.EnvOf does.
	env func(pid int, name string) (string, bool)
}

var (
	_ Host    = paneDriver{}
	_ Focuser = paneDriver{}
)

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

// Focus brings forward the Pane tab a session runs in: by the IDs Pane gave its agent's
// process (PANE_SESSION_ID and PANE_PANEL_ID, read through env), while it runs and both
// can be read, else by the ref its launch recorded (Tab.Ref), as for a session just
// launched, whose process isn't known yet, or one that ended, whose tab Pane keeps. Pane
// selects the tab, starting first when it isn't running, and is brought forward. No usable
// ID either way is ErrNotInPane, and Pane is asked nothing.
func (d paneDriver) Focus(ctx context.Context, tab Tab) error {
	if d.panes == nil {
		return ErrNoPaneLauncher
	}

	paneID, panelID, err := paneTab(tab, d.env)
	if err != nil {
		return err
	}

	return d.panes.ShowTab(ctx, paneID, panelID)
}

// paneTab returns the IDs of the pane and the tab that tab tells: the ones the process
// tab.PID inherited from its tab, when env reads both and each has a link's shape (a
// session's process says where it runs now), else the ones tab.Ref holds (ParsePaneRef).
// Nothing read is kept, and the error never repeats it. It is pure but for env.
func paneTab(tab Tab, env func(pid int, name string) (string, bool)) (paneID, panelID string, err error) {
	if env != nil && procs.ValidPID(tab.PID) {
		if panel, ok := env(tab.PID, PanePanelEnv); ok && paneIDPattern.MatchString(panel) {
			if p, found := env(tab.PID, paneSessionEnv); found && paneIDPattern.MatchString(p) {
				return p, panel, nil
			}
		}
	}

	if p, panel, ok := ParsePaneRef(tab.Ref); ok {
		return p, panel, nil
	}

	return "", "", ErrNotInPane
}

// PaneCommand is the command Pane types into its tab's shell to run the script: it leaves
// the worktree the tab's shell starts in for the home folder, then runs the script, which
// changes into the worktree in its own process. The word forms (~, &&, single quotes) mean
// the same in sh, bash, zsh, ksh, dash, and fish 3 or newer.
func PaneCommand(script string) string {
	return "cd ~ && " + textutil.ShellQuote(script)
}

// PaneShellCommand is the command Pane types into the shell tab Open in terminal opens in
// dir: it changes into dir and runs nothing else. It is no launch script, and needs no guard
// against running twice: Pane typing it again after a restart only changes into dir again.
// The word forms mean the same in every shell PaneCommand's do.
func PaneShellCommand(dir string) string {
	return "cd -- " + textutil.ShellQuote(dir)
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
