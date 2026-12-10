package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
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

// paneLauncher opens launches in Pane, checks what would refuse one, shows a tab of it, and
// lists Pane's panes and archives those of a folder the app removed: pane.Launcher.
type paneLauncher interface {
	Open(ctx context.Context, l pane.Launch, o pane.Options) (pane.Result, error)
	Check(ctx context.Context) error
	Show(ctx context.Context, paneID, panelID string) error
	ListRunning(ctx context.Context) ([]pane.PaneInfo, error)
	ArchiveAt(ctx context.Context, panes []pane.PaneInfo, dir string) ([]string, error)
}

// paneAccess is the app's way to Pane: it opens a launch there (terminal.PaneLauncher),
// words what goes wrong, and says whether Pane is ready for launches (Autopilot's
// readiness). It holds one lock per folder (withFolder), which a launch's steps and what
// tidies a folder's pane after the folder is removed both take, so they never interleave;
// one that finds the folder busy is refused at once, never queued.
type paneAccess struct {
	prefs paneSettings

	// pane reaches Pane, for a launch and for readiness alike.
	pane paneLauncher

	// home is the user's home folder, which the repository locations' ~ stands for.
	home string

	// folders finds and names the pane of a folder Open in terminal opens a shell in. Core
	// sets it once the sessions are followed.
	folders paneFolders

	// log hears what Open in terminal does that the window isn't told at once.
	log *slog.Logger

	// mu guards busy, which names, by resolved folder, what holds that folder's lock now, and
	// owed, the resolved clones Open in terminal saved in Pane, whose next launch says so.
	mu   sync.Mutex
	busy map[string]string
	owed map[string]bool
}

// errFolderBusy is wrapped by folderBusyError.
var errFolderBusy = errors.New("Pane is still busy in this folder") //nolint:staticcheck // a product name opens the sentence

// folderBusyError is returned when something else holds a folder's lock: a launch whose
// calls to Pane are still under way there. The app never waits for it: the caller fails at
// once, naming what holds it. The lock keeps one folder's calls to Pane, a launch's and a
// tidy-up's, from interleaving, and is let go once Pane has answered, before the launch's
// session is recorded; what keeps a second launch from opening a tab beside one whose session
// isn't recorded yet is the launcher's own claim on the folder, which lasts until then.
type folderBusyError struct {
	// Holder names what holds the lock, as "the launch of example-repo #7 (Claude · Review)".
	Holder string
}

// Error names the holder.
func (e folderBusyError) Error() string { return errFolderBusy.Error() + ": " + e.Holder }

// Unwrap returns errFolderBusy.
func (folderBusyError) Unwrap() error { return errFolderBusy }

var _ terminal.PaneLauncher = (*paneAccess)(nil)

// newPane is the app's one Pane, which a launch and Open in terminal open in (the access,
// reading the settings they take from prefs) and Settings → Pane reads and changes (the
// service), over one pane.Launcher, so both share its Starting lock: a turn-off never writes
// Pane's config while a launch starts Pane. Its environment is environ less the agent
// sessions' own variables, it looks for Pane.app in apps, and an injected runner
// (Options.Runner) runs every program of Pane's, as it does the terminals', so no real one is
// started under it (nil runs them with pane.NewRunner's).
func newPane(opts Options, prefs paneSettings, environ, apps []string, logger *slog.Logger) (*paneAccess, *pane.Service) {
	l := pane.Launcher{
		Run: opts.Runner, Env: shellenv.Without(environ, agent.SessionEnv()...), Home: opts.Home, Dirs: apps, Log: logger,
		Starting: new(sync.Mutex),
	}

	return &paneAccess{prefs: prefs, pane: l, home: opts.Home, log: logger}, pane.NewService(l)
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

		res, openErr = a.pane.Open(ctx, launch, pane.Options{AddClones: set.PaneAddsClones, Folder: brand.Name})

		return openErr
	})

	// A clone Open in terminal saved in Pane is told of by the clone's next launch, as one
	// the launch saved itself.
	res.CloneAdded = a.settle(l.Clone) || res.CloneAdded

	if err != nil {
		err = hostWide(err)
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

// ShowTab selects the tab panelID of the pane paneID in Pane and brings Pane forward,
// starting Pane first when it isn't running, for Show in terminal. Every error is worded for
// the window (paneShowWords).
func (a *paneAccess) ShowTab(ctx context.Context, paneID, panelID string) error {
	return paneShowWords(a.pane.Show(ctx, paneID, panelID))
}

// paneShowWords words an error of showing a tab of Pane's for the window, each sentence about
// that tab, never about choosing another terminal, which can't show it: the tab gone from
// Pane (its pane archived or not there, or the tab closed), Pane not installed, too old, its
// version or its answer unreadable, not starting, or not answering, and a refusal. Any other
// error comes back as it came.
func paneShowWords(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}

	if sentence := paneShowSentence(err); sentence != "" {
		return uierr.New(sentence, err)
	}

	return err
}

// paneShowSentence is the words for err when it is one of Pane's, or "".
func paneShowSentence(err error) string {
	if tooOld, ok := errors.AsType[pane.TooOldError](err); ok {
		return paneTooOld(tooOld.Have) + " Update Pane, then try again."
	}

	switch {
	case errors.Is(err, pane.ErrTabGone):
		return "That tab is gone from Pane: its pane was archived or the tab was closed."
	case errors.Is(err, pane.ErrNotInstalled):
		return "Pane isn't installed, so its tab can't be shown."
	case errors.Is(err, pane.ErrAppUnreadable):
		return "Pane's version can't be read from its Info.plist, so it can't be checked. Reinstall Pane, then try again."
	case errors.Is(err, pane.ErrUnreadable):
		return fmt.Sprintf("Pane answered in a way this version can't read. Update Pane and %s, then try again.", brand.Name)
	case errors.Is(err, pane.ErrDidNotStart):
		return "Pane didn't start within 20 seconds. Open Pane, then try again."
	case errors.Is(err, pane.ErrNotRunning), errors.Is(err, pane.ErrNotResponding),
		errors.Is(err, context.DeadlineExceeded):
		return "Pane isn't answering. Wait a moment, or quit and reopen Pane, then try again."
	}

	if refused, ok := errors.AsType[pane.RefusedError](err); ok {
		return "Pane wouldn't show the tab: " + strings.TrimPrefix(refused.Error(), "Pane refused: ")
	}

	return ""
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

// hostWide wraps err in terminal.ErrHostUnavailable when it holds for every launch in Pane
// until something outside the app changes, not for this launch's folder or clone alone: Pane
// not installed, too old, or its version or settings unreadable, the login shell, Pane's
// AGENTS.md switch, Pane not starting, not answering, or answering in a way this build can't
// read, and the open's whole budget spent. Several launches at once stop at it.
func hostWide(err error) error {
	_, tooOld := errors.AsType[pane.TooOldError](err)
	_, shell := errors.AsType[pane.ShellError](err)

	switch {
	case tooOld, shell, errors.Is(err, pane.ErrNotInstalled), errors.Is(err, pane.ErrAppUnreadable),
		errors.Is(err, pane.ErrConfigUnreadable), errors.Is(err, pane.ErrRepoAgentsMd),
		errors.Is(err, pane.ErrDidNotStart), errors.Is(err, pane.ErrUnreadable), errors.Is(err, pane.ErrNotRunning),
		errors.Is(err, pane.ErrNotResponding), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", terminal.ErrHostUnavailable, err)
	default:
		return err
	}
}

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
		if busy.Holder == tidyHolder {
			return "Pane is still archiving this worktree's old pane. Launch again in a few seconds."
		}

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
	case errors.Is(err, pane.ErrDidNotStart):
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
// and what to do; each goes on with where else to go. The config is repaired, never removed:
// without it Pane starts from its defaults, analytics on.
const (
	paneConfigWords = "Pane's settings file, ~/.pane/config.json, can't be read: it must be an ordinary file under " +
		"1 MiB holding one JSON object. Repair it while Pane is quit,"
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
// is in the way: what refuses a launch before Pane is asked anything (pane.Launcher.Check),
// a Pane too old or whose version can't be read, a login shell a launch doesn't work in, or
// Pane's config unreadable or set to write into AGENTS.md files. It asks Pane nothing and
// never starts it.
func (a *paneAccess) problem(ctx context.Context) (found, fix string) {
	err := a.pane.Check(ctx)

	if tooOld, ok := errors.AsType[pane.TooOldError](err); ok {
		return strings.TrimSuffix(strings.TrimPrefix(paneTooOld(tooOld.Have), "Pane "), "."), "Update Pane."
	}

	if shell, ok := errors.AsType[pane.ShellError](err); ok {
		return shellProblem(shell.Shell), chooseElsewhere
	}

	switch {
	case errors.Is(err, pane.ErrAppUnreadable):
		return "has an Info.plist whose version can't be read, so it can't be checked", "Reinstall Pane, " + orElsewhere
	case errors.Is(err, pane.ErrConfigUnreadable):
		return "has a settings file, ~/.pane/config.json, that can't be read: it must be an ordinary file under 1 MiB " +
			"holding one JSON object", "Repair it while Pane is quit, " + orElsewhere
	case errors.Is(err, pane.ErrRepoAgentsMd):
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
