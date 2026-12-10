package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worklog"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// paneFolders is what Open in terminal reads to find a folder's pane in Pane (OpenShell):
// the repository locations, which hold the folder's clone; the app's records of its item
// worktrees, which say which worktrees are the app's and name their panes as a launch does;
// and the sessions ledger, for where the folder's newest launch in Pane opened and what it
// was. Each nil reads none.
type paneFolders struct {
	reader  *localrepos.Reader
	records worktreeRecords
	ledger  paneLedger
}

// worktreeRecords lists the app's records of its item worktrees (worklog.Store).
type worktreeRecords interface {
	Worktrees(ctx context.Context) ([]worklog.Record, error)
}

// paneLedger is what Open in terminal reads of the sessions ledger (sessions.Ledger): the ref
// of the newest tab a launch in a folder opened in a terminal, and the newest session
// launched in a folder.
type paneLedger interface {
	NewestTerminalRef(ctx context.Context, dir, terminal string) (string, error)
	NewestIn(ctx context.Context, dir string) (sessions.Record, error)
}

// shellTab is the title of the shell tab Open in terminal opens in Pane, and shellHolder
// names that open as what holds its folder's lock.
const (
	shellTab    = "Shell"
	shellHolder = "a shell tab"
)

var (
	// errNoKnownClone is OpenShell's reason for a folder in no clone the repository
	// locations hold, of which Pane can't make a pane.
	errNoKnownClone = errors.New("the folder is in no clone the repository locations hold")

	// errBackslash is OpenShell's reason for a folder whose path holds a backslash: fish reads
	// \\ and \' as escapes even inside single quotes, so the typed cd can't name such a folder
	// in every shell Pane may type into.
	errBackslash = errors.New("the folder's path holds a backslash, which not every shell's quoting keeps")

	// errShellUnconfirmed is the cause of the words for a shell tab Pane didn't confirm.
	errShellUnconfirmed = errors.New("Pane didn't confirm the shell tab") //nolint:staticcheck // a product name opens the sentence
)

var _ shellHost = (*paneAccess)(nil)

// OpenShell opens a shell tab in dir in Pane, for Open in terminal while Pane is the launch
// terminal: in the pane of the app's worktree that holds dir, else of the clone that does
// (shellPlace), found as a launch finds its pane (pane.Launcher.Open: the same refusals
// first, Pane started when it is quit, the clone added under Add clones to Pane, then the
// pane Pane lists, else the one the folder's newest launch recorded, restored, else the
// folder adopted with the shell as its first tab, named as a launch names it), under the
// folder's lock, which it takes as a launch does and never waits for. The tab types
// `cd -- '<dir>'` (terminal.PaneShellCommand) and is brought forward. It reports false, with
// the reason, when the folder goes to the runs terminal instead: Pane isn't the launch
// terminal (no reason then), the folder is in no clone the repository locations hold, its
// path holds a backslash, or Pane can't (not installed or too old, not starting, a login
// shell or Pane's AGENTS.md switch a launch refuses, the clone missing with Add clones off, a
// refusal, the folder busy). A tab Pane didn't confirm is taken, with words for the user,
// since Pane may still open it. A clone it saves in Pane is logged, and the clone's next
// launch says so.
func (a *paneAccess) OpenShell(ctx context.Context, dir string) (bool, error) {
	set, err := a.prefs.Get(ctx)
	if err != nil || set.Terminal != terminal.Pane {
		return false, err
	}

	if err = terminal.CheckFolder(dir); err != nil {
		return false, err
	}

	if strings.ContainsRune(dir, '\\') {
		return false, fmt.Errorf("%w: %s", errBackslash, dir)
	}

	roots, err := rootsOf(set, a.home, a.folders.reader)
	if err != nil {
		return false, err
	}

	place, ok := a.folders.place(ctx, dir, roots)
	if !ok {
		return false, fmt.Errorf("%w: %s", errNoKnownClone, dir)
	}

	// One budget for the whole open, as a launch's.
	ctx, cancel := context.WithTimeout(ctx, terminal.PaneBudget)
	defer cancel()

	launch := pane.Launch{
		Command: terminal.PaneShellCommand(dir), Dir: place.folder, Clone: place.clone, Pane: place.name, Tab: shellTab,
		Focus: true, KnownPane: a.folders.knownPane(ctx, place.folder),
	}

	var res pane.Result

	err = a.withFolder(place.folder, shellHolder, func() error {
		var openErr error

		res, openErr = a.pane.Open(ctx, launch, pane.Options{AddClones: set.PaneAddsClones, Folder: brand.Name})

		return openErr
	})

	if res.CloneAdded {
		a.owe(place.clone)
		logging.Or(a.log).InfoContext(ctx, "Open in terminal added a clone to Pane; its next launch says so",
			"folder", place.clone)
	}

	switch {
	case err != nil:
		return false, err
	case res.Unconfirmed:
		return true, uierr.New("Pane didn't confirm the new tab. It may still open; if no tab appears in Pane, "+
			"open the terminal again.", errShellUnconfirmed)
	default:
		return true, nil
	}
}

// owe remembers that Open in terminal saved clone in Pane, which the clone's next launch says
// (settle).
func (a *paneAccess) owe(clone string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.owed == nil {
		a.owed = map[string]bool{}
	}

	a.owed[paths.Resolved(clone)] = true
}

// settle reports whether Open in terminal saved clone in Pane since its last launch said so,
// and forgets it: the launch asking says so now.
func (a *paneAccess) settle(clone string) bool {
	key := paths.Resolved(clone)

	a.mu.Lock()
	defer a.mu.Unlock()

	owed := a.owed[key]
	delete(a.owed, key)

	return owed
}

// shellPlace is where Open in terminal opens a shell: the folder whose pane it opens in,
// that folder's clone, and the name a pane it makes of the folder takes.
type shellPlace struct {
	folder, clone, name string
}

// place returns where a shell in dir opens: the worktree or the clone that holds dir (the
// nearest folder at or above it with a .git, as dir spells it, gitTop), whose clone the
// repository locations hold. A worktree is its own pane's folder only when it is the app's
// (appWorktree): any other, as a tool made it, and a subfolder of the clone, open in the
// clone's pane, a shell tab changed into dir, so the app adopts no worktree whose removal its
// tidy-up never hears of (PaneTidy).
func (f paneFolders) place(ctx context.Context, dir string, roots localrepos.Roots) (shellPlace, bool) {
	top, clone, ok := gitTop(dir, roots)
	if !ok {
		return shellPlace{}, false
	}

	records := f.worktrees(ctx)

	if paths.Same(top, clone) {
		return shellPlace{folder: top, clone: clone, name: f.cloneName(ctx, top, clone, records)}, true
	}

	if !appWorktree(top, clone, records) {
		return shellPlace{folder: clone, clone: clone, name: f.cloneName(ctx, clone, clone, records)}, true
	}

	return shellPlace{folder: top, clone: clone, name: f.worktreeName(ctx, top, clone, records)}, true
}

// gitTop returns the worktree or the clone that holds dir, the nearest folder at or above it
// with a .git, as dir spells it, and the clone its git is in, resolved, when the repository
// locations hold that clone. A folder in no clone the locations hold, in a submodule, or
// whose git can't be read, has none. It reads only .git entries and the files they point
// through (localrepos.CommonDir), never runs git.
func gitTop(dir string, roots localrepos.Roots) (top, clone string, ok bool) {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			common := localrepos.CommonDir(d)
			if filepath.Base(common) != ".git" || !roots.Holds(filepath.Dir(common)) {
				return "", "", false
			}

			return d, filepath.Dir(common), true
		}

		if filepath.Dir(d) == d {
			return "", "", false
		}
	}
}

// appWorktree reports a worktree of clone the app made: one a record names, or one under the
// folder the app makes the clone's worktrees in (worktrees.ManagedRoot), as a repository's
// launch's, which has no record.
func appWorktree(worktree, clone string, records []worklog.Record) bool {
	for _, r := range records {
		if paths.Same(r.ClonePath, clone) && paths.Same(r.Dir(), worktree) {
			return true
		}
	}

	root := paths.Resolved(worktrees.ManagedRoot(clone))

	return strings.HasPrefix(paths.Resolved(worktree), root+string(filepath.Separator))
}

// cloneName names the clone's pane as a launch in the clone names it, "<repo>": the
// repository a record of one of its worktrees, else the newest session launched in folder
// (the clone, as spelled), names; else the clone's folder name.
func (f paneFolders) cloneName(ctx context.Context, folder, clone string, records []worklog.Record) string {
	for _, r := range records {
		if paths.Same(r.ClonePath, clone) {
			return r.Name
		}
	}

	if s, ok := f.newestIn(ctx, folder); ok {
		return s.Name
	}

	return filepath.Base(clone)
}

// worktreeName names an app's worktree's pane as the launch that made it names it: an item's
// "<repo> #<n>", by the worktree's record, else by the newest session launched there, and a
// repository's launch's "<repo> · <prompt name>", by that session. A worktree neither names is
// named by its folders, "example-repo · deps-20261210". Names and numbers only, as every
// pane's.
func (f paneFolders) worktreeName(ctx context.Context, worktree, clone string, records []worklog.Record) string {
	for _, r := range records {
		if paths.Same(r.ClonePath, clone) && paths.Same(r.Dir(), worktree) {
			return fmt.Sprintf("%s #%d", r.Name, r.Number)
		}
	}

	if s, ok := f.newestIn(ctx, worktree); ok {
		if s.IsRepo() {
			return s.Name + " · " + s.Title
		}

		return fmt.Sprintf("%s #%d", s.Name, s.Number)
	}

	return filepath.Base(clone) + " · " + filepath.Base(worktree)
}

// newestIn is the newest session launched in folder, and false when none was or the ledger
// can't be read.
func (f paneFolders) newestIn(ctx context.Context, folder string) (sessions.Record, bool) {
	if f.ledger == nil {
		return sessions.Record{}, false
	}

	s, err := f.ledger.NewestIn(ctx, folder)
	if err != nil || s.Name == "" {
		return sessions.Record{}, false
	}

	return s, true
}

// knownPane is the pane the newest launch in folder recorded in Pane, or "" when none did,
// or it can't be read.
func (f paneFolders) knownPane(ctx context.Context, folder string) string {
	if f.ledger == nil {
		return ""
	}

	ref, err := f.ledger.NewestTerminalRef(ctx, folder, string(terminal.Pane))
	if err != nil {
		return ""
	}

	paneID, _, _ := terminal.ParsePaneRef(ref)

	return paneID
}

// worktrees is the app's records of its item worktrees, or none when they can't be read.
func (f paneFolders) worktrees(ctx context.Context) []worklog.Record {
	if f.records == nil {
		return nil
	}

	records, err := f.records.Worktrees(ctx)
	if err != nil {
		return nil
	}

	return records
}
