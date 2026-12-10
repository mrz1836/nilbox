package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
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
	"github.com/mrz1836/nilbox/internal/shellenv"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// paneSettings reads the settings a launch in Pane takes.
type paneSettings interface {
	Get(ctx context.Context) (settings.Settings, error)
}

// paneAccess is the app's way to Pane: it opens a launch there (terminal.PaneLauncher),
// words what goes wrong, and says whether Pane is ready for launches (Autopilot's
// readiness). It holds one lock per folder (withFolder), which a launch's steps and what
// tidies a folder's pane after the folder is removed both take, so they never interleave;
// one that finds the folder busy is refused at once, never queued.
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

	// mu guards busy, which names, by resolved folder, what holds that folder's lock now.
	mu   sync.Mutex
	busy map[string]string
}

// errFolderBusy is wrapped by folderBusyError.
var errFolderBusy = errors.New("Pane is still busy in this folder") //nolint:staticcheck // a product name opens the sentence

// folderBusyError is returned when something else holds a folder's lock: a launch still
// opening there. The app never waits for it (a launch fails at once, naming what holds it),
// so a second launch can't add a tab beside one whose session isn't recorded yet.
type folderBusyError struct {
	// Holder names what holds the lock, as "the launch of example-repo #7 (Claude · Review)".
	Holder string
}

// Error names the holder.
func (e folderBusyError) Error() string { return errFolderBusy.Error() + ": " + e.Holder }

// Unwrap returns errFolderBusy.
func (folderBusyError) Unwrap() error { return errFolderBusy }

var _ terminal.PaneLauncher = (*paneAccess)(nil)

// newPaneAccess is the app's way to Pane over its options: the environment it runs runpane in
// is this process's less the agent sessions' own variables, and an injected runner
// (Options.Runner) runs every program of Pane's, as it does the terminals', so no real one is
// started under it.
func newPaneAccess(opts Options, prefs paneSettings, logger *slog.Logger) *paneAccess {
	a := &paneAccess{
		prefs: prefs, env: shellenv.Without(os.Environ(), agent.SessionEnv()...), home: opts.Home, log: logger,
	}

	if opts.Runner != nil {
		a.run = telemetryOff{inner: opts.Runner}
	}

	return a
}

// telemetryOff runs an injected runner with what pane.NewRunner's environment adds to runpane:
// Pane's tracking off. A runner that is not Exec can't be given an environment, so runpane is
// started through env, which sets it.
type telemetryOff struct {
	inner execpath.Runner
}

// Run runs name with args, runpane through env with the telemetry switches set.
func (t telemetryOff) Run(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error) {
	if filepath.Base(name) != "runpane" {
		return t.inner.Run(ctx, name, args...)
	}

	words := append(pane.Env(nil), name)

	return t.inner.Run(ctx, "/usr/bin/env", append(words, args...)...)
}

// OpenLaunch opens the launch's script in Pane: a new tab of the folder's pane, one launch at
// a time per folder, a second refused at once while the first opens. Every error is worded
// for the window.
func (a *paneAccess) OpenLaunch(ctx context.Context, l terminal.Launch) (terminal.Opened, error) {
	set, err := a.prefs.Get(ctx)
	if err != nil {
		return terminal.Opened{}, paneWords(err, repoName(l))
	}

	// One budget for the whole open: starting Pane, and every call. The script's own
	// deadline is longer (terminal.RunOnceDeadline).
	ctx, cancel := context.WithTimeout(ctx, terminal.PaneBudget)
	defer cancel()

	launch := pane.Launch{
		Command: terminal.PaneCommand(l.Script), Dir: l.Dir, Clone: l.Clone, Agent: agent.ID(l.Agent), Pane: l.Pane,
		Tab: l.Tab, Focus: l.Focus, Page: l.Page,
	}

	if known, _, ok := terminal.ParsePaneRef(l.Known); ok {
		launch.KnownPane = known
	}

	var res pane.Result

	err = a.withFolder(l.Dir, launchHolder(l), func() error {
		var openErr error

		res, openErr = a.opener()(ctx, launch, pane.Options{AddClones: set.PaneAddsClones, Folder: brand.Name})

		return openErr
	})
	if err != nil {
		words := paneWords(err, repoName(l))

		// The clone was saved before something else failed: the user is told, as they are of a
		// launch that worked.
		if res.CloneAdded {
			return terminal.Opened{}, uierr.New(uierr.Message(words)+" "+addedNotice(repoName(l)), err)
		}

		return terminal.Opened{}, words
	}

	return terminal.Opened{
		Ref: terminal.PaneRef(res.PaneID, res.PanelID), Notice: paneNotice(res, repoName(l)), Unconfirmed: res.Unconfirmed,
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

// withFolder runs fn while it holds the lock of dir, resolved, for holder (what takes it, in
// words). When something else holds it, fn doesn't run: it returns a folderBusyError naming
// that one, at once. It is the innermost lock: fn takes no other lock of the app's (neither
// `act` nor a clone's) and waits on nothing but Pane.
func (a *paneAccess) withFolder(dir, holder string, fn func() error) error {
	key := paths.Resolved(dir)

	a.mu.Lock()

	if held, busy := a.busy[key]; busy {
		a.mu.Unlock()

		return folderBusyError{Holder: held}
	}

	if a.busy == nil {
		a.busy = map[string]string{}
	}

	a.busy[key] = holder
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()

		delete(a.busy, key)
	}()

	return fn()
}

// launchHolder names a launch as what holds its folder's lock: its pane's name and its tab's
// title, as "the launch of example-repo #7 (Claude · Review)".
func launchHolder(l terminal.Launch) string {
	name := cmp.Or(l.Pane, repoName(l))
	if l.Tab == "" {
		return "the launch of " + name
	}

	return "the launch of " + name + " (" + l.Tab + ")"
}

// repoName is the repository's name for the words of a launch: the launch's own, else its
// clone's folder.
func repoName(l terminal.Launch) string {
	if l.Repo != "" {
		return l.Repo
	}

	return filepath.Base(l.Clone)
}

// addedNotice says the clone of the repository was saved in Pane.
func addedNotice(repo string) string {
	return fmt.Sprintf("Added %s to Pane so its items open there. Nothing in the clone was changed.", repo)
}

// paneNotice is the launch's notice for what Pane did or didn't confirm.
func paneNotice(res pane.Result, repo string) string {
	var notices []string

	if res.CloneAdded {
		notices = append(notices, addedNotice(repo))
	}

	if res.Unconfirmed {
		notices = append(notices, "Pane didn't confirm the new tab. It may still open; if no tab appears in "+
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
func paneWords(err error, repo string) error {
	if err == nil {
		return nil
	}

	if sentence := paneSentence(err, repo); sentence != "" {
		return uierr.New(sentence, err)
	}

	return err
}

// paneSentence is the words for err when it is one of Pane's, or "".
func paneSentence(err error, repo string) string {
	if busy, ok := errors.AsType[folderBusyError](err); ok {
		return fmt.Sprintf("Pane is still opening %s in this folder. Launch again once its tab is open.", busy.Holder)
	}

	if tooOld, ok := errors.AsType[pane.TooOldError](err); ok {
		return paneTooOld(tooOld.Have) + " Update Pane, then launch again."
	}

	if shell, ok := errors.AsType[pane.ShellError](err); ok {
		return paneShellWords(shell.Shell) + " " + chooseElsewhere
	}

	if clone, ok := errors.AsType[pane.CloneError](err); ok {
		if repo == "" {
			repo = filepath.Base(clone.Clone)
		}

		return fmt.Sprintf("Pane doesn't have %s yet. Add it in Pane, or turn on Add clones to Pane in Settings → Launching.",
			repo)
	}

	if refused, ok := errors.AsType[pane.RefusedError](err); ok && !errors.Is(err, pane.ErrArchivedHolder) {
		return "Pane refused the launch: " + strings.TrimPrefix(refused.Error(), "Pane refused: ")
	}

	return paneSentinelSentence(err)
}

// paneSentinelSentence is the words for err when it is one of Pane's plain errors, or "".
func paneSentinelSentence(err error) string {
	switch {
	case errors.Is(err, pane.ErrConfigUnreadable):
		return paneConfigWords + " " + orElsewhere
	case errors.Is(err, pane.ErrAppUnreadable):
		return paneAppWords + " " + orElsewhere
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
	case errors.Is(err, pane.ErrNotRunning), errors.Is(err, pane.ErrNotResponding),
		errors.Is(err, context.DeadlineExceeded):
		return "Pane isn't answering. Wait a moment, or quit and reopen Pane, then launch again."
	case errors.Is(err, context.Canceled):
		return "The launch was stopped before Pane was asked for its tab, so nothing started. Launch again."
	}

	return ""
}

// paneAgentsMdWords starts the sentence about Pane's switch for writing into AGENTS.md files,
// which goes on with where else to go.
const paneAgentsMdWords = "Pane is set to write its instructions into your repositories' AGENTS.md files, which an " +
	"agent could commit into a pull request. Turn off \"Publish Pane instructions to AGENTS.md\" in Pane's settings,"

// paneConfigWords and paneAppWords say what is wrong with a file of Pane's the app reads,
// and what to do; each goes on with where else to go.
const (
	paneConfigWords = "Pane's settings file, ~/.pane/config.json, can't be read: it must be an ordinary file under " +
		"1 MiB holding one JSON object. Repair or remove it while Pane is quit,"
	paneAppWords = "Pane's version can't be read from its Info.plist, so it can't be checked. Reinstall Pane," //nolint:gosec // words, not a credential
)

// paneTooOld says an installed Pane is older than the oldest that works.
func paneTooOld(have string) string {
	return fmt.Sprintf("Pane %s is older than %s, the oldest that keeps its analytics off when asked.", have,
		pane.MinVersion)
}

// paneShellWords says the login shell Pane types into isn't one a launch works in.
func paneShellWords(shell string) string {
	if shell == "" {
		return fmt.Sprintf("No login shell could be found for Pane, and %s's launches need zsh, bash, sh, ksh, dash, "+
			"or fish there. Set one with chsh.", brand.Name)
	}

	return fmt.Sprintf("Pane runs your login shell, %s, and %s's launches need zsh, bash, sh, ksh, dash, or fish there.",
		filepath.Base(shell), brand.Name)
}

// problem says why Pane can't take a launch now, as readiness words it, or "" when nothing
// is in the way: a Pane that is too old, a login shell a launch doesn't work in, or Pane's
// switch for writing into AGENTS.md. It asks Pane nothing and never starts it.
func (a *paneAccess) problem(ctx context.Context) (found, fix string) {
	_, err := pane.Locate(a.appDirs()...)
	if tooOld, ok := errors.AsType[pane.TooOldError](err); ok {
		return strings.TrimSuffix(strings.TrimPrefix(paneTooOld(tooOld.Have), "Pane "), "."), "Update Pane."
	}

	if errors.Is(err, pane.ErrAppUnreadable) {
		return "has an Info.plist whose version can't be read, so it can't be checked", "Reinstall Pane, " + orElsewhere
	}

	run := a.run
	if run == nil {
		run = pane.NewRunner(a.env)
	}

	if shell := pane.LoginShell(ctx, a.env, run); !pane.ShellSupported(shell) {
		return shellProblem(shell), chooseElsewhere
	}

	set, err := pane.ReadSettings(a.home)

	switch {
	case errors.Is(err, pane.ErrConfigUnreadable):
		return "has a settings file, ~/.pane/config.json, that can't be read: it must be an ordinary file under 1 MiB " +
			"holding one JSON object", "Repair or remove it while Pane is quit, " + orElsewhere
	case err == nil && set.RepoAgentsMd:
		return "is set to write its instructions into your repositories' AGENTS.md files, which an agent could commit " +
			"into a pull request", "Turn off \"Publish Pane instructions to AGENTS.md\" in Pane's settings, " + orElsewhere
	}

	return "", ""
}

// shellProblem is what readiness says of a login shell a launch doesn't work in.
func shellProblem(shell string) string {
	if shell == "" {
		return "has no login shell it can find, and " + brand.Name + "'s launches need zsh, bash, sh, ksh, dash, or fish there"
	}

	return strings.TrimSuffix(strings.TrimPrefix(paneShellWords(shell), "Pane "), ".")
}
