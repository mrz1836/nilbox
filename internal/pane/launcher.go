package pane

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/paths"
)

var (
	// ErrRepoAgentsMd is returned when Pane is set to write its instructions into repositories'
	// AGENTS.md files, which an agent could commit into a pull request.
	ErrRepoAgentsMd = errors.New("Pane is set to write into the repositories' AGENTS.md files") //nolint:staticcheck // a product name opens the sentence

	// ErrShellNotSupported is wrapped by ShellError.
	ErrShellNotSupported = errors.New("the login shell is not one a launch can be typed into")

	// ErrCloneNotInPane is wrapped by CloneError.
	ErrCloneNotInPane = errors.New("the clone is not saved in Pane")

	// ErrArchivedHolder is returned when an archived pane holds the folder and could not be
	// brought back.
	ErrArchivedHolder = errors.New("an archived pane holds the folder and could not be restored")
)

// ShellError is returned when the login shell Pane types into is not one of the shells a
// launch's command works in.
type ShellError struct {
	// Shell is the shell's path, or "" when none was found.
	Shell string
}

// Error names the shell.
func (e ShellError) Error() string {
	if e.Shell == "" {
		return ErrShellNotSupported.Error() + ": none was found"
	}

	return ErrShellNotSupported.Error() + ": " + e.Shell
}

// Unwrap returns ErrShellNotSupported.
func (ShellError) Unwrap() error { return ErrShellNotSupported }

// CloneError is returned when the clone is not saved in Pane and Options.AddClones is off.
type CloneError struct {
	// Clone is the clone's folder.
	Clone string
}

// Error names the clone.
func (e CloneError) Error() string { return ErrCloneNotInPane.Error() + ": " + e.Clone }

// Unwrap returns ErrCloneNotInPane.
func (CloneError) Unwrap() error { return ErrCloneNotInPane }

// Launch is a launch to open in Pane.
type Launch struct {
	// Command is what Pane types into the tab's shell.
	Command string

	// Dir is the folder the launch runs in, a worktree or the clone, and Clone is the
	// clone's folder.
	Dir, Clone string

	// Agent is the agent the tab runs; Pane is told of Claude and Codex only.
	Agent agent.ID

	// Pane is the pane's name and Tab the tab's title: names and numbers only.
	Pane, Tab string

	// Focus selects the new tab and brings Pane forward. False never raises Pane, and starts
	// one that isn't running in the background.
	Focus bool

	// KnownPane is the ID of the pane an earlier launch of Dir used, or "": the pane to bring
	// back when it was archived.
	KnownPane string

	// Page is a github.com URL to show beside the agent, opened once when the pane is made,
	// or "".
	Page string
}

// Options are what the app sets for every launch.
type Options struct {
	// AddClones saves a clone that Pane doesn't have yet.
	AddClones bool

	// Folder is the sidebar folder a new pane is put in.
	Folder string
}

// Result is where a launch opened.
type Result struct {
	// PaneID and PanelID name the pane and the tab. Both are empty when Unconfirmed.
	PaneID, PanelID string

	// CloneAdded is set when the launch saved the clone in Pane.
	CloneAdded bool

	// Unconfirmed is set when Pane may have opened the tab but didn't confirm it. It may still
	// open.
	Unconfirmed bool
}

// Launcher opens launches in Pane. The zero timeouts, runner, and logger mean the defaults.
type Launcher struct {
	// Run starts runpane and the programs Start, Show, and LoginShell run; nil means
	// NewRunner(Env).
	Run execpath.Runner

	// Env is the app's environment, which the login shell is found from and `open` is given
	// six variables of (HOME, PATH, USER, LOGNAME, TMPDIR, and SHELL).
	Env []string

	// Home is the user's home folder, where Pane keeps its config and its shim.
	Home string

	// Dirs are the folders Pane.app is looked for in, the folders apps are installed in.
	Dirs []string

	// Log receives what a launch carries on past: a refused restore, a failed page or show.
	Log *slog.Logger

	// Starting, shared by every copy of the launcher, is held while a launch starts Pane
	// (opens it and waits for it to answer) and while Service turns off one of its switches,
	// so a write of Pane's config never lands while Pane starts and reads it. nil holds
	// nothing.
	Starting *sync.Mutex
}

// Open runs a launch in Pane, in these steps. Before anything is asked of Pane, what Check
// checks. Then it starts Pane when it isn't running, finds or saves the clone, and finds a
// pane for the folder: one Pane lists, the one an earlier launch used (restored), a new one
// (adopted), or the archived one that holds the folder (restored). It opens the tab, brings
// Pane forward when asked, and shows the page. A new tab or adoption that Pane may still open
// is reported as Unconfirmed, not as an error.
func (l Launcher) Open(ctx context.Context, launch Launch, opts Options) (Result, error) {
	app, err := l.check(ctx)
	if err != nil {
		return Result{}, err
	}

	client := l.client()

	repos, err := l.running(ctx, client, app, launch.Focus)
	if err != nil {
		return Result{}, err
	}

	repo, added, err := l.cloneRepo(ctx, client, repos, launch.Clone, opts)
	if err != nil {
		return Result{}, err
	}

	res, err := l.openTab(ctx, client, app, repo, launch, opts)
	res.CloneAdded = added

	return res, err
}

// Check reports what would refuse a launch before Pane is asked anything, as Open refuses it:
// Pane must be installed and new enough, and its version readable (Locate), the login shell
// must be one a launch works in (ShellError), and Pane's config must be readable and its
// switch for writing into AGENTS.md off (ErrRepoAgentsMd). It asks Pane nothing and starts
// nothing.
func (l Launcher) Check(ctx context.Context) error {
	_, err := l.check(ctx)

	return err
}

// Show brings a tab of Pane forward, for Show in terminal: it selects the tab panelID of the
// pane paneID and raises Pane (Client.Show), starting Pane first when it isn't running,
// since the user asked to see it. It starts it in the background, so only a tab Pane selects
// brings it forward. Pane must be installed and new enough (Locate); the login shell and
// Pane's config aren't checked, since nothing is typed. Pane refusing the selection because
// the tab or its pane is gone is ErrTabGone, and Pane is not raised. Both IDs must pass
// ValidID before anything runs (ErrBadID).
func (l Launcher) Show(ctx context.Context, paneID, panelID string) error {
	if !ValidID(paneID) || !ValidID(panelID) {
		return ErrBadID
	}

	app, err := Locate(l.Dirs...)
	if err != nil {
		return err
	}

	client := l.client()

	if _, err = l.running(ctx, client, app, false); err != nil {
		return err
	}

	return client.Show(ctx, app, paneID, panelID)
}

// adopted is the ownership `panes list` gives a pane made of an existing folder (panes
// adopt), whose folder Pane keeps when it archives the pane.
const adopted = "external"

// ListRunning lists every repository's panes (Client.Panes with 0), for the tidy-up once the
// app has removed folders, one call however many. It never starts Pane: a Pane not installed
// or too old (Locate's errors), never started (ErrNeverStarted), or not running
// (ErrNotRunning) is asked nothing more.
func (l Launcher) ListRunning(ctx context.Context) ([]PaneInfo, error) {
	if _, err := Locate(l.Dirs...); err != nil {
		return nil, err
	}

	client := l.client()
	if !shimReady(client.Shim) {
		return nil, ErrNeverStarted
	}

	return client.Panes(ctx, 0)
}

// ArchiveAt archives each pane of panes, as ListRunning listed them, at dir that was made of
// an existing folder (an adopted pane, its ownership external), and returns the IDs it
// archived. Archiving an adopted pane keeps its folder, and Pane is never asked to force an
// archive or to remove a worktree (Client.Archive). A pane Pane made itself, and a pane of
// any other folder (the clone, a subfolder), are left alone, compared resolved (paths.Same).
// A pane Pane refuses to archive (a RefusedError: an agent still mid-turn, agent-busy, which
// is ErrAgentBusy too, or a tab's unsent input, unsent-input) or fails to is left as it is,
// its error joined into the one returned beside the IDs archived.
func (l Launcher) ArchiveAt(ctx context.Context, panes []PaneInfo, dir string) ([]string, error) {
	client := l.client()
	archived := []string{}

	var failed []error

	for _, p := range panes {
		if p.Ownership != adopted || !paths.Same(p.WorktreePath, dir) {
			continue
		}

		if err := client.Archive(ctx, p.ID); err != nil {
			failed = append(failed, fmt.Errorf("archive the pane %s: %w", p.ID, err))

			continue
		}

		archived = append(archived, p.ID)
	}

	return archived, errors.Join(failed...)
}

// check is Check, returning the Pane it found.
func (l Launcher) check(ctx context.Context) (App, error) {
	app, err := Locate(l.Dirs...)
	if err != nil {
		return app, err
	}

	if shell := LoginShell(ctx, l.Env, l.runner()); !ShellSupported(shell) {
		return app, ShellError{Shell: shell}
	}

	return app, l.checkAgentsMd()
}

// runner is the launcher's runner: Run, or NewRunner(Env).
func (l Launcher) runner() execpath.Runner {
	if l.Run != nil {
		return l.Run
	}

	return NewRunner(l.Env)
}

// client is the client of the launcher's Pane: its runner, its shim under Home, and Env.
func (l Launcher) client() Client {
	return Client{Run: l.runner(), Shim: shimPath(l.Home), Env: l.Env}
}

// checkAgentsMd refuses a launch while Pane writes its instructions into repositories. A
// Pane that has never been opened has no config, and so no such switch.
func (l Launcher) checkAgentsMd() error {
	set, err := ReadSettings(l.Home)

	switch {
	case errors.Is(err, ErrNeverStarted):
		return nil
	case err != nil:
		return err
	case set.RepoAgentsMd:
		return ErrRepoAgentsMd
	}

	return nil
}

// running returns Pane's repositories, starting Pane first when it isn't running (in the
// background when focus is false).
func (l Launcher) running(ctx context.Context, c Client, app App, focus bool) ([]Repo, error) {
	if shimReady(c.Shim) {
		repos, err := c.Repos(ctx)
		if err == nil {
			return repos, nil
		}

		if !errors.Is(err, ErrNotRunning) && !errors.Is(err, ErrNotInstalled) {
			return nil, err
		}
	}

	if err := l.start(ctx, c, app, !focus); err != nil {
		return nil, err
	}

	return c.Repos(ctx)
}

// start starts Pane holding Starting, so no turn-off writes Pane's config meanwhile.
func (l Launcher) start(ctx context.Context, c Client, app App, background bool) error {
	if l.Starting != nil {
		l.Starting.Lock()
		defer l.Starting.Unlock()
	}

	return c.Start(ctx, app, background)
}

// cloneRepo finds the clone among Pane's repositories, or saves it when opts allow.
func (Launcher) cloneRepo(ctx context.Context, c Client, repos []Repo, clone string, opts Options) (repo Repo, added bool, err error) {
	for _, r := range repos {
		if paths.Same(r.Path, clone) {
			return r, false, nil
		}
	}

	if !opts.AddClones {
		return Repo{}, false, CloneError{Clone: clone}
	}

	repo, created, err := c.AddRepo(ctx, paths.Resolved(clone))
	if err != nil {
		return Repo{}, false, err
	}

	return repo, created, nil
}

// openTab finds the pane for the launch's folder, opens the tab, and brings Pane forward and
// shows the page as the launch asks.
func (l Launcher) openTab(ctx context.Context, c Client, app App, repo Repo, launch Launch, opts Options) (Result, error) {
	panes, err := c.Panes(ctx, repo.ID)
	if err != nil {
		return Result{}, err
	}

	dir := paths.Resolved(launch.Dir)

	paneID, err := l.paneFor(ctx, c, panes, dir, launch)
	if err != nil {
		return Result{}, err
	}

	if paneID == "" {
		var opened Opened

		if opened, paneID, err = l.adopt(ctx, c, repo, panes, dir, launch, opts); err != nil {
			return unconfirmed(err)
		}

		if paneID == "" {
			l.finish(ctx, c, app, opened, launch, true)

			return Result{PaneID: opened.PaneID, PanelID: opened.PanelID}, nil
		}
	}

	if err = ctx.Err(); err != nil {
		return Result{}, err
	}

	opened, err := c.AddTab(ctx, TabRequest{
		PaneID: paneID, ToolCommand: launch.Command, Agent: launch.Agent, Title: launch.Tab, Focus: launch.Focus,
	})
	if err != nil {
		return unconfirmed(createError{err})
	}

	l.finish(ctx, c, app, opened, launch, false)

	return Result{PaneID: opened.PaneID, PanelID: opened.PanelID}, nil
}

// createError marks the error of the call that creates the tab (adopt, or a new tab): once
// that call has reached Pane, Pane may open the tab whatever the answer says.
type createError struct{ err error }

func (e createError) Error() string { return e.err.Error() }
func (e createError) Unwrap() error { return e.err }

// unconfirmed reads the error of the call that creates the tab as an unconfirmed launch
// unless it proves no tab opened (openedNone): Pane not answering in time, the launch's
// budget or its caller's context ending during the call, an answer this build can't read,
// IDs that fail their check, and output over the cap all leave a tab Pane may still open.
// Any other error, one before the creating call included (a restore that timed out, a
// budget spent before the call was sent), comes back as it is, without the mark.
func unconfirmed(err error) (Result, error) {
	created, marked := errors.AsType[createError](err)
	if !marked {
		return Result{}, err
	}

	if openedNone(created.err) {
		return Result{}, created.err
	}

	return Result{Unconfirmed: true}, nil
}

// openedNone reports an error of the call that creates the tab that proves Pane opened none:
// Pane refused it, or the request never reached Pane (Pane not running, the CLI missing, or
// an ID refused before anything ran).
func openedNone(err error) bool {
	if _, refused := errors.AsType[RefusedError](err); refused {
		return true
	}

	return errors.Is(err, ErrNotRunning) || errors.Is(err, ErrNotInstalled) || errors.Is(err, ErrBadID)
}

// paneFor returns the ID of the pane to add a tab to without adopting: the one Pane lists for
// dir, else the one an earlier launch used, once restored. It returns "" when the folder
// needs a pane made. A restore that is refused or whose pane is gone is logged, not shown.
func (l Launcher) paneFor(ctx context.Context, c Client, panes []PaneInfo, dir string, launch Launch) (string, error) {
	for _, p := range panes {
		if paths.Same(p.WorktreePath, dir) {
			return p.ID, nil
		}
	}

	if launch.KnownPane == "" {
		return "", nil
	}

	if err := c.Restore(ctx, launch.KnownPane); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}

		if errors.Is(err, ErrNotResponding) {
			return "", err
		}

		logging.Or(l.Log).Info("could not bring the pane of an earlier launch back; making a new one", "error", err)

		return "", nil
	}

	return launch.KnownPane, nil
}

// adopt makes a pane of dir with its first tab, and returns it with an empty holder. When Pane
// says another pane holds the folder it returns that pane's ID as the holder for the caller to
// add a tab to: the holder as it is when Pane lists it, else restored.
func (Launcher) adopt(ctx context.Context, c Client, repo Repo, panes []PaneInfo, dir string, launch Launch, opts Options) (Opened, string, error) {
	if err := ctx.Err(); err != nil {
		return Opened{}, "", err
	}

	opened, err := c.Adopt(ctx, AdoptRequest{
		RepoID: repo.ID, Path: dir, Name: launch.Pane, ToolCommand: launch.Command, Agent: launch.Agent,
		Title: launch.Tab, Folder: opts.Folder, Focus: launch.Focus,
	})
	if err == nil {
		return opened, "", nil
	}

	held, ok := errors.AsType[HeldError](err)
	if !ok {
		return Opened{}, "", createError{err}
	}

	holder, err := restoreHolder(ctx, c, held, panes)

	return Opened{}, holder, err
}

// restoreHolder returns the ID of the pane that holds the folder an adopt was refused for:
// the pane as Pane lists it, else the archived one, restored. An ID that can't be read, or a
// restore Pane refuses, is ErrArchivedHolder.
func restoreHolder(ctx context.Context, c Client, held HeldError, panes []PaneInfo) (string, error) {
	if held.PaneID == "" {
		return "", fmt.Errorf("%w: %w", ErrArchivedHolder, held)
	}

	for _, p := range panes {
		if p.ID == held.PaneID {
			return p.ID, nil
		}
	}

	err := c.Restore(ctx, held.PaneID)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}

	if _, refused := errors.AsType[RefusedError](err); refused {
		return "", fmt.Errorf("%w: %w", ErrArchivedHolder, err)
	}

	return held.PaneID, err
}

// finish brings Pane forward when the launch asks, and shows the page of a pane just made. A
// failure of either is logged: the launch has opened.
func (l Launcher) finish(ctx context.Context, c Client, app App, opened Opened, launch Launch, madePane bool) {
	log := logging.Or(l.Log)

	if launch.Focus {
		if err := c.Show(ctx, app, opened.PaneID, opened.PanelID); err != nil {
			log.Warn("could not bring Pane's new tab forward", "error", err)
		}
	}

	if launch.Page != "" && madePane {
		if err := c.OpenPage(ctx, opened.PaneID, launch.Page); err != nil {
			log.Warn("could not open the item's page in Pane", "error", err)
		}
	}
}
