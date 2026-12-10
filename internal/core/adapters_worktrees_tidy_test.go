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
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// archives is the call that archives a pane, as shellPane names it.
const archives = "panes archive"

// paneEntry is a pane as panes list gives it: id, of folder, owned as ownership says.
func paneEntry(id, folder, ownership string) string {
	return `{"id":"` + id + `","name":"x","worktreePath":"` + paths.Resolved(folder) + `","repoId":2,"ownership":"` +
		ownership + `"}`
}

// panesOf is a panes list answer of panes.
func panesOf(panes ...string) string {
	return `{"ok":true,"panes":[` + strings.Join(panes, ",") + `]}`
}

// claimed is the launcher's claims, as a test sets them: every folder in it is opening a launch.
type claimed map[string]bool

func (c claimed) Opening(dir string) bool { return c[paths.Resolved(dir)] }

// removedTidy is a shellPane whose worktree the app has just removed, and the tidy-up over
// its Pane, logging into logs.
func removedTidy(t *testing.T) (*shellPane, *paneTidy, *testutil.Logs) {
	t.Helper()

	p := newShellPane(t)
	require.NoError(t, os.RemoveAll(p.worktree))

	logs := &testutil.Logs{}

	return p, &paneTidy{panes: p.access, log: logs.Logger()}, logs
}

func TestTheTidyUpArchivesTheAdoptedPaneOfTheRemovedFolderAlone(t *testing.T) {
	t.Parallel()

	p, tidy, logs := removedTidy(t)
	p.answers[listsPanes] = panesOf(
		paneEntry("made-by-pane", p.worktree, "pane"),
		paneEntry("the-clone", p.clone, "external"),
		paneEntry("a-subfolder", p.nested, "external"),
		paneEntry(panePaneID, p.worktree, "external"),
	)

	tidy.Removed(t.Context(), p.worktree)

	assert.Equal(t, []string{listsPanes, archives}, p.commands(), "Pane is never started, nor asked anything more")

	archive := p.call(archives)
	assert.Equal(t, panePaneID, after(t, archive, "--pane"), "the adopted pane of that exact folder")
	assert.NotContains(t, archive, "--force")
	assert.NotContains(t, archive, "--remove-worktree")
	assert.Contains(t, logs.String(), "archived the pane of a removed worktree in Pane")
	assert.NotContains(t, logs.String(), "level=WARN")
}

func TestTheTidyUpNeverStartsPane(t *testing.T) {
	t.Parallel()

	t.Run("not installed", func(t *testing.T) {
		t.Parallel()

		p, tidy, _ := removedTidy(t)
		p.access, _ = newPane(Options{Runner: p.run, Home: p.home}, paneSettingsFake{set: p.set},
			[]string{"SHELL=/bin/sh", "HOME=" + p.home}, []string{t.TempDir()}, nil)
		tidy.panes = p.access

		tidy.Removed(t.Context(), p.worktree)
		assert.Empty(t, p.run.Calls(), "nothing is run")
	})

	t.Run("never started", func(t *testing.T) {
		t.Parallel()

		p, tidy, _ := removedTidy(t)
		require.NoError(t, os.Remove(p.shim))

		tidy.Removed(t.Context(), p.worktree)
		assert.Empty(t, p.run.Calls(), "nothing is run")
	})

	t.Run("quit", func(t *testing.T) {
		t.Parallel()

		p, tidy, logs := removedTidy(t)
		p.running = false

		tidy.Removed(t.Context(), p.worktree)
		assert.Equal(t, []string{listsPanes}, p.commands(), "asked once, never opened")
		assert.Contains(t, logs.String(), "no Pane to tidy after a removed worktree")
	})
}

func TestTheTidyUpLeavesAFolderMadeAgain(t *testing.T) {
	t.Parallel()

	p, tidy, logs := removedTidy(t)
	p.answers[listsPanes] = listing(panePaneID, p.worktree)

	// A launch on the same item made the worktree again, at the same path, before a bulk
	// removal's end told of it.
	gitWorktree(t, p.clone, p.worktree, "pr-7")

	tidy.Removed(t.Context(), p.worktree)
	assert.Empty(t, p.run.Calls(), "the pane may run the new launch's agent, so Pane is asked nothing")
	assert.Contains(t, logs.String(), "its folder is there again")
}

func TestTheTidyUpLeavesAFolderALaunchIsOpening(t *testing.T) {
	t.Parallel()

	t.Run("claimed by the launcher", func(t *testing.T) {
		t.Parallel()

		p, tidy, logs := removedTidy(t)
		p.answers[listsPanes] = listing(panePaneID, p.worktree)
		tidy.claims = claimed{paths.Resolved(p.worktree): true}

		tidy.Removed(t.Context(), p.worktree)
		assert.Empty(t, p.run.Calls(), "Pane is asked nothing")
		assert.Contains(t, logs.String(), "a launch is opening in its folder")
	})

	t.Run("its folder's lock in Pane held by a launch", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			held := newHeldOpens()
			logs := &testutil.Logs{}
			tidy := &paneTidy{panes: &paneAccess{prefs: paneSettingsFake{}, pane: held}, log: logs.Logger()}

			var wg sync.WaitGroup

			wg.Go(func() {
				_, err := tidy.panes.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir, Pane: "example-repo #7"})
				assert.NoError(t, err)
			})

			synctest.Wait()

			start := time.Now()

			tidy.Removed(t.Context(), paneDir)
			assert.Zero(t, time.Since(start), "left at once, never waiting for the launch")
			assert.Empty(t, held.asked(), "Pane is asked nothing")
			assert.Contains(t, logs.String(), "the launch of example-repo #7")

			close(held.release)
			wg.Wait()
		})
	})
}

// archiving is a Pane that holds each archive it is asked for until the test lets it go,
// saying as each arrives, and opens any launch.
type archiving struct {
	opening

	asked   chan string
	release chan struct{}
}

func (a archiving) ArchiveFolder(_ context.Context, dir string) ([]string, error) {
	a.asked <- dir

	<-a.release

	return []string{panePaneID}, nil
}

func TestALaunchOnAFolderBeingTidiedIsRefusedAtOnceInWords(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		gone := filepath.Join(t.TempDir(), "pr-7")
		slow := archiving{
			opening: func(context.Context, pane.Launch, pane.Options) (pane.Result, error) {
				return pane.Result{PaneID: panePaneID, PanelID: panePanelID}, nil
			},
			asked: make(chan string, 1), release: make(chan struct{}),
		}
		tidy := &paneTidy{panes: &paneAccess{prefs: paneSettingsFake{}, pane: slow}}

		var wg sync.WaitGroup

		wg.Go(func() { tidy.Removed(t.Context(), gone) })

		assert.Equal(t, gone, <-slow.asked)

		_, err := tidy.panes.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: gone})
		require.ErrorIs(t, err, errFolderBusy, "refused while the tidy-up asks Pane, without waiting")
		assert.Equal(t, "Pane is still archiving the pane of the worktree removed from this folder. Launch again in a moment.",
			uierr.Message(err))

		close(slow.release)
		wg.Wait()

		_, err = tidy.panes.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: gone})
		require.NoError(t, err, "once the tidy-up is done, the folder takes the launch")
	})
}

func TestTheTidyUpLogsWhatPaneRefusedOrFailedAndGoesOn(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		answer, want string
	}{
		"an agent still mid-turn": {
			`{"ok":false,"paneId":"` + panePaneID + `","blocked":{"code":"agent-busy","message":"Claude · Review ` +
				`(panel ` + panePanelID + `) is mid-turn. Archiving would stop it."}}`,
			`level=INFO msg="Pane kept the pane of a removed worktree; it stays until archived in Pane"`,
		},
		"a tab's unsent input": {
			`{"ok":false,"paneId":"` + panePaneID + `","blocked":{"code":"unsent-input"}}`,
			`level=INFO msg="Pane kept the pane of a removed worktree; it stays until archived in Pane"`,
		},
		"Pane not answering": {
			`{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"timed out"}}`,
			`level=WARN msg="could not archive the pane of a removed worktree in Pane"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p, tidy, logs := removedTidy(t)
			p.answers[listsPanes] = listing(panePaneID, p.worktree)
			p.answers[archives] = tt.answer

			tidy.Removed(t.Context(), p.worktree)

			assert.Equal(t, []string{listsPanes, archives}, p.commands(), "asked once, never forced")
			assert.Contains(t, logs.String(), tt.want)
			assert.NotContains(t, logs.String(), "archived the pane")
		})
	}
}

// realWorktrees makes the clone at clone a real repository, with one commit, and returns the
// worktree service over the settings' repository locations, running real git, whose Removed
// is tidy.
func realWorktrees(t *testing.T, clone, home string, prefs *settings.Service, tidy *paneTidy) *worktrees.Service {
	t.Helper()

	require.NoError(t, os.RemoveAll(clone))
	testutil.InitRepo(t, clone)
	testutil.Commit(t, clone, "README.md", "example\n")

	return worktrees.NewService(worktrees.Config{
		Settings: settingsView[worktrees.SweepSettings]{settings: prefs, part: sweepSettings},
		Git:      execpath.Exec{Env: testutil.GitEnv(home)}, Finder: execpath.Search{}, Home: home, Removed: tidy,
	})
}

func TestARemovalStaysDoneWhenPaneKeepsThePane(t *testing.T) {
	t.Parallel()

	p, tidy, logs := removedTidy(t)
	home := testutil.RealTempDir(t)
	prefs := settings.NewService(testutil.DB(t), profiles.NewStore(testutil.DB(t), nil), home)
	clone := filepath.Join(home, "projects", ghRepo)
	svc := realWorktrees(t, clone, home, prefs, tidy)
	worktree := filepath.Join(home, "worktrees", "pr-7")
	testutil.RunGit(t, clone, "worktree", "add", "-q", "--detach", worktree)

	p.answers[listsPanes] = listing(panePaneID, worktree)
	p.answers[archives] = `{"ok":false,"paneId":"` + panePaneID + `","blocked":{"code":"agent-busy"}}`

	res, err := svc.Remove(t.Context(), clone, worktree, nil)
	require.NoError(t, err, "Pane keeping the pane never fails the removal")
	assert.True(t, res.Removed)
	assert.NoDirExists(t, worktree)

	assert.Equal(t, panePaneID, after(t, p.call(archives), "--pane"), "told once the worktree was gone")
	assert.Contains(t, logs.String(), "Pane kept the pane of a removed worktree")
}

// livePane is a Pane 2.4.269, installed and started before in a home of its own, with the
// clone saved, that keeps its panes as Pane does: an adopt makes one, an archive sets it
// aside and a restore brings it back, panes list leaves out the archived ones, and a new tab
// opens only in a pane that isn't archived.
type livePane struct {
	t           *testing.T
	run         *testutil.Runner
	clone, shim string
	apps        []string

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
		apps: []string{filepath.Join(home, "Applications")}, panes: map[string]*livePaneOf{},
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(p.shim), 0o750))
	require.NoError(t, os.WriteFile(p.shim, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(p.shim, 0o700)) //nolint:gosec // the shim must be executable

	p.run = &testutil.Runner{Script: p.answer}

	return p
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

	if archived {
		return `{"ok":true,"paneId":"` + id + `","archived":true,"worktreeCleanup":"not-applicable"}`
	}

	return `{"ok":true}`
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

// commands lists the calls since the first skip, as "panes adopt" and "open", in order.
func (p *livePane) commands(skip int) []string {
	var out []string

	for _, argv := range p.run.Calls()[skip:] {
		if at := slices.Index(argv, p.shim); at >= 0 {
			out = append(out, argv[at+1]+" "+argv[at+2])
		} else {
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
// the worktree service with real git, the sessions ledger, and core's way to Pane, with Pane
// faked: the removal archives the worktree's pane, the next launch makes the worktree again,
// and Pane brings that same pane back by the ref the first launch recorded and opens the new
// tab in it, rather than adopting the folder anew (which Pane refuses while an archived pane
// holds it).
func TestARemovedWorktreesPaneIsArchivedThenRestoredForTheItemsNextLaunch(t *testing.T) {
	t.Parallel()

	r := newRoutineRig(t)
	ctx := t.Context()
	live := newLivePane(t, r.home, r.clone)

	access, _ := newPane(Options{Runner: live.run, Home: r.home}, r.settings,
		[]string{"SHELL=/bin/sh", "HOME=" + r.home}, live.apps, nil)
	store := sessions.NewStore(r.db)
	ledger := sessionLedger{ledger: sessions.NewLedger(sessions.Config{Store: store})}
	tidy := &paneTidy{panes: access}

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
	tidy.claims = launcher.NewFolderClaims(launch)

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
	assert.Equal(t, []string{listsPanes, archives}, live.commands(asked), "Pane is told once the worktree is gone")
	assert.True(t, live.archived(panePaneID))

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

func TestTheTidyUpGivesPaneTenSeconds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p, tidy, logs := removedTidy(t)
		answer := p.run.Script
		p.run.Script = func(ctx context.Context, argv []string) ([]byte, []byte, error) {
			if strings.Contains(strings.Join(argv, " "), " "+listsPanes+" ") {
				<-ctx.Done() // a Pane that never answers

				return nil, nil, ctx.Err()
			}

			return answer(ctx, argv)
		}

		start := time.Now()

		tidy.Removed(t.Context(), p.worktree)
		assert.Equal(t, 10*time.Second, time.Since(start), "the tidy-up's own bound, not the CLI's 15-second read")
		assert.Equal(t, []string{listsPanes}, p.commands())
		assert.Contains(t, logs.String(), "could not archive the pane of a removed worktree in Pane")
		assert.Contains(t, logs.String(), context.DeadlineExceeded.Error())
	})
}
