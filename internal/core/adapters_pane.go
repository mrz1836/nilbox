package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// paneSettings reads the settings a launch in Pane takes.
type paneSettings interface {
	Get(ctx context.Context) (settings.Settings, error)
}

// paneAccess is the app's way to Pane: it opens a launch there (terminal.PaneLauncher),
// words what goes wrong, and says whether Pane is ready for launches (Autopilot's
// readiness). It holds one lock per folder (withFolder), which a launch's steps and what
// tidies a folder's pane after the folder is removed both take, so they never interleave.
type paneAccess struct {
	prefs paneSettings

	// run starts runpane, open, and dscl; nil means pane.NewRunner(env).
	run execpath.Runner

	// env is the environment runpane runs in, which the login shell is found from.
	env []string

	home string
	log  *slog.Logger

	// dirs are the folders Pane.app is looked for in; nil means pane.AppDirs(home).
	dirs []string

	// open is how a launch is opened; nil means a pane.Launcher over the fields above.
	open func(ctx context.Context, l pane.Launch, o pane.Options) (pane.Result, error)

	mu      sync.Mutex
	folders map[string]*folderLock
}

// folderLock is the lock of one folder, and how many are holding or waiting for it.
type folderLock struct {
	slot chan struct{}
	refs int
}

var _ terminal.PaneLauncher = (*paneAccess)(nil)

// OpenLaunch opens the launch's script in Pane: a new tab of the folder's pane, one at a time
// per folder. Every error is worded for the window.
func (a *paneAccess) OpenLaunch(ctx context.Context, l terminal.Launch) (terminal.Opened, error) {
	set, err := a.prefs.Get(ctx)
	if err != nil {
		return terminal.Opened{}, err
	}

	launch := pane.Launch{
		Command: terminal.PaneCommand(l.Script), Dir: l.Dir, Clone: l.Clone, Agent: agent.ID(l.Agent), Pane: l.Pane,
		Tab: l.Tab, Focus: l.Focus, Page: l.Page,
	}

	if known, _, ok := terminal.ParsePaneRef(l.Known); ok {
		launch.KnownPane = known
	}

	var res pane.Result

	err = a.withFolder(ctx, l.Dir, func() error {
		var openErr error

		res, openErr = a.opener()(ctx, launch, pane.Options{AddClones: set.PaneAddsClones, Folder: brand.Name})

		return openErr
	})
	if err != nil {
		return terminal.Opened{}, paneWords(err)
	}

	return terminal.Opened{
		Ref: terminal.PaneRef(res.PaneID, res.PanelID), Notice: paneNotice(res, l.Clone), Unconfirmed: res.Unconfirmed,
	}, nil
}

// appDirs returns the folders Pane.app is looked for in.
func (a *paneAccess) appDirs() []string {
	if a.dirs != nil {
		return a.dirs
	}

	return pane.AppDirs(a.home)
}

// opener returns how a launch is opened.
func (a *paneAccess) opener() func(ctx context.Context, l pane.Launch, o pane.Options) (pane.Result, error) {
	if a.open != nil {
		return a.open
	}

	return pane.Launcher{Run: a.run, Env: a.env, Home: a.home, Dirs: a.appDirs(), Log: a.log}.Open
}

// withFolder runs fn while it holds the lock of dir, resolved, waiting its turn behind any
// other that holds it, or until ctx ends. It is the innermost lock: fn takes no other lock
// of the app's (neither `act` nor a clone's) and waits on nothing but Pane.
func (a *paneAccess) withFolder(ctx context.Context, dir string, fn func() error) error {
	key := paths.Resolved(dir)

	a.mu.Lock()

	if a.folders == nil {
		a.folders = map[string]*folderLock{}
	}

	lock := a.folders[key]
	if lock == nil {
		lock = &folderLock{slot: make(chan struct{}, 1)}
		a.folders[key] = lock
	}

	lock.refs++
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()

		if lock.refs--; lock.refs == 0 {
			delete(a.folders, key)
		}
	}()

	select {
	case lock.slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	defer func() { <-lock.slot }()

	return fn()
}

// paneNotice is the launch's notice for what Pane did or didn't confirm.
func paneNotice(res pane.Result, clone string) string {
	var notices []string

	if res.CloneAdded {
		notices = append(notices, fmt.Sprintf("Added %s to Pane so its items open there. Nothing in the clone was changed.",
			filepath.Base(clone)))
	}

	if res.Unconfirmed {
		notices = append(notices, "Pane didn't confirm the new tab in time. It may still open; if no tab appears in "+
			"Pane, launch again.")
	}

	return strings.Join(notices, " ")
}

// chooseElsewhere ends a sentence that sends the user to the terminal setting.
const (
	chooseElsewhere = "Choose another terminal in Settings → Launching."
	orElsewhere     = "or choose another terminal in Settings → Launching."
)

// paneWords words an error of Pane's for the window, leaving any other error as it came.
func paneWords(err error) error {
	if err == nil {
		return nil
	}

	if sentence := paneSentence(err); sentence != "" {
		return uierr.New(sentence, err)
	}

	return err
}

// paneSentence is the words for err when it is one of Pane's, or "".
func paneSentence(err error) string {
	if tooOld, ok := errors.AsType[pane.TooOldError](err); ok {
		return paneTooOld(tooOld.Have) + " Update Pane, then launch again."
	}

	if shell, ok := errors.AsType[pane.ShellError](err); ok {
		return paneShellWords(shell.Shell) + " " + chooseElsewhere
	}

	if clone, ok := errors.AsType[pane.CloneError](err); ok {
		return fmt.Sprintf("Pane doesn't have %s yet. Add it in Pane, or turn on Add clones to Pane in Settings → Launching.",
			filepath.Base(clone.Clone))
	}

	if refused, ok := errors.AsType[pane.RefusedError](err); ok && !errors.Is(err, pane.ErrArchivedHolder) {
		return "Pane refused the launch: " + strings.TrimPrefix(refused.Error(), "Pane refused: ")
	}

	return paneSentinelSentence(err)
}

// paneSentinelSentence is the words for err when it is one of Pane's plain errors, or "".
func paneSentinelSentence(err error) string {
	switch {
	case errors.Is(err, pane.ErrNotInstalled):
		return "Pane isn't installed. Install it, or choose another terminal in Settings → Launching."
	case errors.Is(err, pane.ErrDidNotStart), errors.Is(err, pane.ErrNeverStarted):
		return "Pane didn't start within 20 seconds. Open Pane once, then launch again."
	case errors.Is(err, pane.ErrRepoAgentsMd):
		return paneAgentsMdWords + " " + orElsewhere
	case errors.Is(err, pane.ErrArchivedHolder):
		return "Pane keeps an archived pane for this folder and wouldn't bring it back. Restore or delete it under " +
			"Archived Panes in Pane, then launch again."
	case errors.Is(err, pane.ErrUnreadable):
		return fmt.Sprintf("Pane answered in a way this version can't read. Update Pane and %s, then try again.", brand.Name)
	case errors.Is(err, pane.ErrNotRunning), errors.Is(err, pane.ErrNotResponding):
		return "Pane isn't answering. Wait a moment, or quit and reopen Pane, then launch again."
	}

	return ""
}

// paneAgentsMdWords starts the sentence about Pane's switch for writing into AGENTS.md files,
// which goes on with where else to go.
const paneAgentsMdWords = "Pane is set to write its instructions into your repositories' AGENTS.md files, which an " +
	"agent could commit into a pull request. Turn off \"Publish Pane instructions to AGENTS.md\" in Pane's settings,"

// paneTooOld says an installed Pane is older than the oldest that works.
func paneTooOld(have string) string {
	return fmt.Sprintf("Pane %s is older than %s, the oldest that keeps its analytics off when asked.", have,
		pane.MinVersion)
}

// paneShellWords says the login shell Pane types into isn't one a launch works in.
func paneShellWords(shell string) string {
	name := "its shell"
	if shell != "" {
		name = filepath.Base(shell)
	}

	return fmt.Sprintf("Pane runs your login shell, %s, and %s's launches need zsh, bash, sh, ksh, dash, or fish there.",
		name, brand.Name)
}

// problem says why Pane can't take a launch now, as readiness words it, or "" when nothing
// is in the way: a Pane that is too old, a login shell a launch doesn't work in, or Pane's
// switch for writing into AGENTS.md. It asks Pane nothing and never starts it.
func (a *paneAccess) problem(ctx context.Context) (found, fix string) {
	_, err := pane.Locate(a.appDirs()...)
	if tooOld, ok := errors.AsType[pane.TooOldError](err); ok {
		return strings.TrimSuffix(strings.TrimPrefix(paneTooOld(tooOld.Have), "Pane "), "."), "Update Pane."
	}

	run := a.run
	if run == nil {
		run = pane.NewRunner(a.env)
	}

	if shell := pane.LoginShell(ctx, a.env, run); !pane.ShellSupported(shell) {
		return strings.TrimSuffix(strings.TrimPrefix(paneShellWords(shell), "Pane "), "."), chooseElsewhere
	}

	if set, readErr := pane.ReadSettings(a.home); readErr == nil && set.RepoAgentsMd {
		return "is set to write its instructions into your repositories' AGENTS.md files, which an agent could commit " +
			"into a pull request", "Turn off \"Publish Pane instructions to AGENTS.md\" in Pane's settings, " + orElsewhere
	}

	return "", ""
}
