package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// tidyWait is how long a test with real git waits for the tidy-up's worker to reach Pane,
// or for a removal to return, before it fails rather than hangs.
const tidyWait = 30 * time.Second

// realWorktrees makes the clone at clone a real repository, with one commit, and returns the
// worktree service over the settings' repository locations, running real git, whose Removed
// is tidy.
func realWorktrees(t *testing.T, clone, home string, prefs *settings.Service, tidy *PaneTidy) *worktrees.Service {
	t.Helper()

	require.NoError(t, os.RemoveAll(clone))
	testutil.InitRepo(t, clone)
	testutil.Commit(t, clone, "README.md", "example\n")

	return worktrees.NewService(worktrees.Config{
		Settings: settingsView[worktrees.SweepSettings]{settings: prefs, part: sweepSettings},
		Git:      execpath.Exec{Env: testutil.GitEnv(home)}, Finder: execpath.Search{}, Home: home, Removed: tidy,
	})
}

// realClone is a home of its own with the settings over it, and the clone example-repo in
// its default repository location, whose worktrees, at names, are made with real git.
func realClone(t *testing.T, tidy *PaneTidy, names ...string) (*worktrees.Service, string, []string) {
	t.Helper()

	home := testutil.RealTempDir(t)
	db := testutil.DB(t)
	clone := filepath.Join(home, "projects", ghRepo)
	svc := realWorktrees(t, clone, home, settings.NewService(db, profiles.NewStore(db, nil), home), tidy)

	made := make([]string, 0, len(names))
	for _, name := range names {
		dir := filepath.Join(home, "worktrees", name)
		testutil.RunGit(t, clone, "worktree", "add", "-q", "--detach", dir)
		made = append(made, dir)
	}

	return svc, clone, made
}

// within waits for done, failing the test after tidyWait rather than hanging.
func within[T any](t *testing.T, done <-chan T, what string) T {
	t.Helper()

	select {
	case v := <-done:
		return v
	case <-time.After(tidyWait):
		require.FailNow(t, what+" took over "+tidyWait.String())

		var zero T

		return zero
	}
}

func TestARemovalStaysDoneWhenPaneKeepsThePane(t *testing.T) {
	t.Parallel()

	p, tidy, logs := removedTidy(t)
	svc, clone, made := realClone(t, tidy, "pr-7")
	p.answers[listsPanes] = listing(panePaneID, made[0])

	told := make(chan struct{}, 1)

	answering(p, archives, func(context.Context) ([]byte, error) {
		told <- struct{}{}

		return []byte(`{"ok":false,"paneId":"` + panePaneID + `","blocked":{"code":"unsent-input"}}`), nil
	})

	stop := working(t, tidy)
	defer stop()

	res, err := svc.Remove(t.Context(), clone, made[0], nil)
	require.NoError(t, err, "Pane keeping the pane never fails the removal")
	assert.True(t, res.Removed)
	assert.NoDirExists(t, made[0])

	within(t, told, "the tidy-up")

	// Pane's answer is handed over a moment before the worker logs what it made of it:
	// stopping the worker in between would cut that off as a quit.
	require.Eventually(t, func() bool {
		return strings.Contains(logs.String(), "Pane kept the pane of a removed worktree")
	}, tidyWait, 10*time.Millisecond, "the tidy-up says Pane kept the pane")
	stop()

	assert.Equal(t, panePaneID, after(t, p.call(archives), "--pane"), "told once the worktree was gone")
}

// TestABulkRemovalNeverWaitsOnAHungPane removes three worktrees in one call while Pane hangs
// on the tidy-up's first call: the removal returns with all three removed, and the tidy-up
// goes on once Pane answers.
func TestABulkRemovalNeverWaitsOnAHungPane(t *testing.T) {
	t.Parallel()

	p, tidy, _ := removedTidy(t)
	svc, clone, made := realClone(t, tidy, "pr-7", "pr-8", "pr-9")

	answered := make(chan struct{})
	told := make(chan struct{}, 1)

	answering(p, listsPanes, func(ctx context.Context) ([]byte, error) {
		select {
		case <-answered:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		return []byte(panesOf(paneEntry(panePaneID, made[0], "external"))), nil
	})
	answering(p, archives, func(context.Context) ([]byte, error) {
		told <- struct{}{}

		return []byte(`{"ok":true}`), nil
	})

	stop := working(t, tidy)
	defer stop()

	removed := make(chan []worktrees.RemoveResult, 1)

	go func() {
		results, err := svc.RemoveAllClean(t.Context(), picksIn(clone, made))
		assert.NoError(t, err)

		removed <- results
	}()

	results := within(t, removed, "the removal, with Pane hung,")
	require.Len(t, results, 3)

	for _, res := range results {
		assert.True(t, res.Removed, res.DisplayPath)
	}

	close(answered)
	within(t, told, "the tidy-up, once Pane answered,")
	stop()

	assert.Contains(t, p.commands(), archives)
}

// picksIn picks each of dirs, worktrees of clone, with no branch.
func picksIn(clone string, dirs []string) []worktrees.Pick {
	picks := make([]worktrees.Pick, 0, len(dirs))
	for _, dir := range dirs {
		picks = append(picks, worktrees.Pick{RepoPath: clone, Path: dir})
	}

	return picks
}

// livePane is a Pane 2.4.269, installed and started before in a home of its own, with the
// clone saved, that keeps its panes as Pane does: an adopt makes one, an archive sets it
// aside and a restore brings it back, panes list leaves out the archived ones, and a new tab
// opens only in a pane that isn't archived. archived hears each pane it archives.
type livePane struct {
	t           *testing.T
	run         *testutil.Runner
	clone, shim string
	apps        []string
	told        chan string

	mu    sync.Mutex
	panes map[string]*livePaneOf
	order []string
	tabs  int
}

// livePaneOf is one of a livePane's panes: its folder, and whether it is archived.
type livePaneOf struct {
	folder   string
	archived bool
}

func newLivePane(t *testing.T, home, clone string) *livePane {
	t.Helper()

	installPane(t, home, "2.4.269")

	p := &livePane{
		t: t, clone: clone, shim: filepath.Join(home, ".pane", "bin", "runpane"),
		apps: []string{filepath.Join(home, "Applications")}, panes: map[string]*livePaneOf{}, told: make(chan string, 8),
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(p.shim), 0o750))
	require.NoError(t, os.WriteFile(p.shim, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(p.shim, 0o700)) //nolint:gosec // the shim must be executable

	p.run = &testutil.Runner{Script: p.answer}

	return p
}

// adopted gives the Pane an adopted pane, id, of folder.
func (p *livePane) adopted(id, folder string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.panes[id], p.order = &livePaneOf{folder: paths.Resolved(folder)}, append(p.order, id)
}

// answer answers Pane's CLI as Pane does, and open as a Pane that is already running.
func (p *livePane) answer(_ context.Context, argv []string) ([]byte, []byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(argv) > 1 && argv[0] == "/usr/bin/env" && argv[1] == "-i" {
		return nil, nil, nil
	}

	at := slices.Index(argv, p.shim)
	if at < 0 || len(argv) < at+3 {
		p.t.Errorf("an unexpected program %v", argv)

		return nil, nil, errNoPrograms
	}

	if out := p.cli(argv[at+1:]); out != "" {
		return []byte(out), nil, nil
	}

	p.t.Errorf("an unexpected call %v", argv[at+1:])

	return nil, nil, errNoPrograms
}

// cli is Pane's answer to the call words, or "" for a call this Pane doesn't know; the
// caller holds mu.
func (p *livePane) cli(words []string) string {
	flag := func(name string) string { return words[slices.Index(words, name)+1] }

	switch words[0] + " " + words[1] {
	case listsRepos:
		return `{"ok":true,"repos":[{"id":2,"name":"example-repo","path":"` + paths.Resolved(p.clone) + `"}]}`
	case listsPanes:
		return p.listed()
	case adopts:
		p.panes[panePaneID], p.order = &livePaneOf{folder: flag("--path")}, append(p.order, panePaneID)

		return `{"ok":true,"items":[{"ok":true,"paneId":"` + panePaneID + `","panelId":"` + p.tab() + `"}]}`
	case addsTab:
		if open := p.panes[flag("--pane")]; open != nil && !open.archived {
			return `{"ok":true,"paneId":"` + flag("--pane") + `","panelId":"` + p.tab() + `"}`
		}

		return `{"ok":false,"error":{"code":"ERR_RUNPANE_PANE_NOT_FOUND","message":"No such pane."}}`
	case restores:
		return p.setArchived(flag("--pane"), false)
	case archives:
		return p.setArchived(flag("--pane"), true)
	case selects:
		return `{"ok":true}`
	}

	return ""
}

// listed is panes list's answer: every pane not archived, as adopted; the caller holds mu.
func (p *livePane) listed() string {
	var listed []string

	for _, id := range p.order {
		if !p.panes[id].archived {
			listed = append(listed, paneEntry(id, p.panes[id].folder, "external"))
		}
	}

	return panesOf(listed...)
}

// setArchived archives the pane id, or restores it, as Pane answers that: a restore of a
// pane that isn't archived is refused with no code. The caller holds mu.
func (p *livePane) setArchived(id string, archived bool) string {
	held := p.panes[id]
	if held == nil || held.archived == archived {
		return `{"ok":false,"error":{"message":"Session not found or already active"}}`
	}

	held.archived = archived

	if !archived {
		return `{"ok":true}`
	}

	select {
	case p.told <- id:
	default:
	}

	return `{"ok":true,"paneId":"` + id + `","archived":true,"worktreeCleanup":"not-applicable"}`
}

// tab is the ID of the next tab opened; the caller holds mu.
func (p *livePane) tab() string {
	p.tabs++

	return "tab-" + strconv.Itoa(p.tabs)
}

// archived reports whether the pane id is archived.
func (p *livePane) archived(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.panes[id] != nil && p.panes[id].archived
}

// commands lists Pane's calls since the first skip of the runner's, as "panes adopt" and
// "open", in order; another program's call is left out.
func (p *livePane) commands(skip int) []string {
	var out []string

	for _, argv := range p.run.Calls()[skip:] {
		switch at := slices.Index(argv, p.shim); {
		case at >= 0:
			out = append(out, argv[at+1]+" "+argv[at+2])
		case len(argv) > 1 && argv[1] == "-i":
			out = append(out, opensPane)
		}
	}

	return out
}

// madeWorktree is a launch's worktree of pull request 7 as git leaves one: made, detached, in
// the clone with real git when it isn't there, and found when it is.
type madeWorktree struct {
	git        execpath.Runner
	clone, dir string
}

func (m madeWorktree) PlanWorktree(context.Context, launcher.WorktreeRequest) (launcher.Worktree, error) {
	return launcher.Worktree{Path: m.dir}, nil
}

func (m madeWorktree) EnsureWorktree(ctx context.Context, req launcher.WorktreeRequest) (launcher.Worktree, error) {
	if _, err := os.Stat(m.dir); err == nil {
		return launcher.Worktree{Path: m.dir, Head: req.Head, Action: launcher.WorktreeResume}, nil
	}

	if _, stderr, err := m.git.Run(ctx, "git", "-C", m.clone, "worktree", "add", "-q", "--detach", m.dir); err != nil {
		return launcher.Worktree{}, fmt.Errorf("%w: %s", err, stderr)
	}

	return launcher.Worktree{Path: m.dir, Head: req.Head, Action: launcher.WorktreeCreate}, nil
}

// TestARemovedWorktreesPaneIsArchivedThenRestoredForTheItemsNextLaunch launches a pull
// request in Pane, removes its worktree, and launches it again, through the real launcher,
// the worktree service with real git, the sessions ledger, and core's way to Pane with its
// tidy-up's worker running, with Pane faked: the removal archives the worktree's pane, the
// next launch makes the worktree again, and Pane brings that same pane back by the ref the
// first launch recorded and opens the new tab in it, rather than adopting the folder anew
// (which Pane refuses while an archived pane holds it).
func TestARemovedWorktreesPaneIsArchivedThenRestoredForTheItemsNextLaunch(t *testing.T) {
	t.Parallel()

	r := newRoutineRig(t)
	ctx := t.Context()
	live := newLivePane(t, r.home, r.clone)

	access, _ := newPane(Options{Runner: live.run, Home: r.home}, r.settings,
		[]string{"SHELL=/bin/sh", "HOME=" + r.home}, live.apps, nil)
	store := sessions.NewStore(r.db)
	ledger := sessionLedger{ledger: sessions.NewLedger(sessions.Config{Store: store})}
	tidy := newPaneTidy(access, nil)

	svc := realWorktrees(t, r.clone, r.home, r.settings, tidy)
	dir := r.maker.dir
	require.NoError(t, os.Remove(dir), "the launch makes the worktree")

	made := madeWorktree{git: execpath.Exec{Env: testutil.GitEnv(r.home)}, clone: r.clone, dir: dir}
	launch := launcher.NewService(launcher.Config{
		Items:    launchItems{Store: inbox.NewStore(r.db, nil)},
		Settings: settingsView[launcher.LaunchSettings]{settings: r.settings, part: launchSettings},
		Profiles: profiles.NewStore(r.db, nil), Prompts: r.prompts, Defaults: r.defaults, Git: originGit(),
		Finder: r.deps.finder, Registry: terminal.NewRegistry(paneHost{panes: access}),
		Paths: appdata.NewPaths(filepath.Join(t.TempDir(), "data")), Home: r.home, Worktrees: made,
		Trust: trusters(r.home, nil), RunFolders: r.busy, Ledger: ledger, Refs: ledger,
	})

	stop := working(t, tidy)
	defer stop()

	_, err := r.settings.SetTerminal(ctx, terminal.Pane)
	require.NoError(t, err)

	first, err := launch.Launch(ctx, launcher.LaunchRequest{ItemID: r.pr})
	require.NoError(t, err)
	require.Nil(t, first.Hold)
	assert.Equal(t, []string{listsRepos, listsPanes, adopts, selects, opensPane}, live.commands(0),
		"the first launch adopts the worktree's folder")

	recorded, err := store.Get(ctx, first.SessionID)
	require.NoError(t, err)
	assert.Equal(t, terminal.PaneRef(panePaneID, "tab-1"), recorded.TerminalRef)

	// Its agent ends, and the worktree is removed: its pane is archived, its folder kept.
	_, err = store.Apply(ctx, time.Now(), []sessions.Observation{{ID: first.SessionID, State: sessions.StateEnded}})
	require.NoError(t, err)

	asked := len(live.run.Calls())

	res, err := svc.Remove(ctx, r.clone, dir, nil)
	require.NoError(t, err)
	require.True(t, res.Removed)
	assert.NoDirExists(t, dir)
	assert.Equal(t, panePaneID, within(t, live.told, "the tidy-up"))
	assert.Equal(t, []string{listsPanes, archives}, live.commands(asked), "Pane is told once the worktree is gone")

	// The item's next launch makes the worktree again and gets the same pane back.
	asked = len(live.run.Calls())

	second, err := launch.Launch(ctx, launcher.LaunchRequest{ItemID: r.pr})
	require.NoError(t, err)
	require.Nil(t, second.Hold)
	assert.DirExists(t, dir, "made again")
	assert.Equal(t, []string{listsRepos, listsPanes, restores, addsTab, selects, opensPane}, live.commands(asked),
		"restored by the ref the first launch recorded, then a new tab in it; never adopted anew")
	assert.False(t, live.archived(panePaneID))

	again, err := store.Get(ctx, second.SessionID)
	require.NoError(t, err)
	assert.Equal(t, terminal.PaneRef(panePaneID, "tab-2"), again.TerminalRef, "the new tab, in the same pane")
}

// TestTheAppArchivesARemovedWorktreesPaneInPane starts the whole app, with Pane installed in
// an apps folder of the test's own and running, every git command run by real git in a home
// of the test's own, and Pane's CLI faked: a worktree of a clone in the default repository
// location, which Pane holds a pane of, is removed through the bound worktree service, and
// the app's tidy-up worker archives that pane.
func TestTheAppArchivesARemovedWorktreesPaneInPane(t *testing.T) {
	t.Parallel()

	opts := testOptions(t)
	clone := filepath.Join(opts.Home, "projects", ghRepo)
	live := newLivePane(t, opts.Home, clone)
	opts.AppDirs = live.apps

	// Pane's CLI answers as Pane does, git runs, and every other program is refused, as no
	// test runs one.
	git := execpath.Exec{Env: testutil.GitEnv(opts.Home)}
	live.run = &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
		switch {
		case slices.Contains(argv, live.shim):
			return live.answer(ctx, argv)
		case filepath.Base(argv[0]) == "git":
			return git.Run(ctx, argv[0], argv[1:]...)
		}

		return nil, []byte("not run"), errNoPrograms
	}}
	opts.Runner = live.run

	c := bootstrap(t, opts)

	testutil.InitRepo(t, clone)
	testutil.Commit(t, clone, "README.md", "example\n")

	worktree := worktrees.ManagedPath(clone, "pr-7")
	testutil.RunGit(t, clone, "worktree", "add", "-q", "--detach", worktree)
	live.adopted(panePaneID, worktree)

	stop := working(t, c.PaneTidy)
	defer stop()

	res, err := c.Worktrees.Remove(t.Context(), clone, worktree, nil)
	require.NoError(t, err)
	require.True(t, res.Removed)
	assert.NoDirExists(t, worktree)

	assert.Equal(t, panePaneID, within(t, live.told, "the app's tidy-up"))
	assert.Equal(t, []string{listsPanes, archives}, live.commands(0), "Pane is never started, only listed and asked")
	assert.True(t, live.archived(panePaneID))
}
