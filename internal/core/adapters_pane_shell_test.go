package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worklog"
)

// The calls of Pane's CLI a shell's open makes, as shellPane names them.
const (
	listsRepos = "repos list"
	listsPanes = "panes list"
	adopts     = "panes adopt"
	addsTab    = "panels create"
	restores   = "panes " + "restore"
	selects    = "panes focus"
	opensPane  = "open"
)

// paneHolder is an archived pane's ID, as a launch's ref recorded it.
const paneHolder = "a2ba4914-dab4-4353-b379-b67392bbccdb"

// tabRefs is where each folder's newest launch in Pane opened, by folder.
type tabRefs map[string]string

func (r tabRefs) NewestTerminalRef(_ context.Context, dir, term string) (string, error) {
	if term != string(terminal.Pane) {
		return "", nil
	}

	return r[dir], nil
}

// launchedIn is the sessions ledger as Open in terminal reads it: refs, and the newest
// session launched in each folder.
type launchedIn struct {
	tabRefs

	newest map[string]sessions.Record
}

func (l launchedIn) NewestIn(_ context.Context, dir string) (sessions.Record, error) {
	if s, ok := l.newest[dir]; ok {
		return s, nil
	}

	return sessions.Record{}, sessions.ErrNotFound
}

// shellPane is a Pane 2.4.269, installed and started before in a home of its own, answering
// its CLI as a test sets it, with the clone example-repo saved in it; the clone, in a clone
// root whose name needs quoting, with a worktree of the app's beside it and a subfolder in
// it; and core's way to Pane over them, with Pane the launch terminal.
type shellPane struct {
	t      *testing.T
	access *paneAccess
	run    *testutil.Runner
	set    settings.Settings

	home, shim              string
	clone, worktree, nested string

	// records are the app's records of its item worktrees, refs where each folder's newest
	// launch in Pane opened, and launched the newest session launched in each folder.
	records  *worktreeList
	refs     tabRefs
	launched map[string]sessions.Record

	mu      sync.Mutex
	running bool
	answers map[string]string
}

// worktreeList is the app's records of its item worktrees, or the error reading them gives.
type worktreeList struct {
	records []worklog.Record
	err     error
}

func (l *worktreeList) Worktrees(context.Context) ([]worklog.Record, error) { return l.records, l.err }

func newShellPane(t *testing.T) *shellPane {
	t.Helper()

	home := t.TempDir()
	installPane(t, home, "2.4.269")

	root := filepath.Join(t.TempDir(), "it's projects")
	p := &shellPane{
		t: t, home: home, shim: filepath.Join(home, ".pane", "bin", "runpane"), running: true,
		clone:    filepath.Join(root, ghRepo),
		worktree: filepath.Join(root, "."+brand.Slug, "worktrees", ghRepo, "pr-7"),
		answers:  map[string]string{listsPanes: `{"ok":true,"panes":[]}`},
		records:  &worktreeList{}, refs: tabRefs{}, launched: map[string]sessions.Record{},
	}
	p.nested = filepath.Join(p.clone, "tools", "api")

	require.NoError(t, os.MkdirAll(filepath.Dir(p.shim), 0o750))
	require.NoError(t, os.WriteFile(p.shim, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(p.shim, 0o700)) //nolint:gosec // the shim must be executable

	gitClone(t, p.clone)
	gitWorktree(t, p.clone, p.worktree, "pr-7")
	require.NoError(t, os.MkdirAll(p.nested, 0o750))

	p.run = &testutil.Runner{Script: p.answer}
	p.set = settings.Settings{Terminal: terminal.Pane, CloneRoot: root, PaneAddsClones: true}
	p.build("/bin/sh")

	return p
}

// build makes core's way to Pane over the rig, with shell as the login shell, and the
// app's records of its worktrees and launches it keeps.
func (p *shellPane) build(shell string) {
	p.access, _ = newPane(Options{Runner: p.run, Home: p.home}, paneSettingsFake{set: p.set},
		[]string{"SHELL=" + shell, "HOME=" + p.home}, []string{filepath.Join(p.home, "Applications")}, nil)
	p.access.folders = paneFolders{records: p.records, ledger: launchedIn{tabRefs: p.refs, newest: p.launched}}
}

// gitClone makes dir a clone, as git leaves one: a folder with a .git folder in it.
func gitClone(t *testing.T, dir string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git"), 0o750))
}

// gitWorktree makes dir a linked worktree of clone named name, as git leaves one: a .git file
// pointing at the worktree's folder in the clone's git folder, whose commondir points back.
func gitWorktree(t *testing.T, clone, dir, name string) {
	t.Helper()

	admin := filepath.Join(clone, ".git", "worktrees", name)
	require.NoError(t, os.MkdirAll(admin, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(admin, "commondir"), []byte("../..\n"), 0o600))
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+admin+"\n"), 0o600))
}

// listing is a panes list answer of one pane, id, of folder.
func listing(id, folder string) string {
	return `{"ok":true,"panes":[{"id":"` + id + `","name":"x","worktreePath":"` + paths.Resolved(folder) +
		`","repoId":2,"ownership":"external"}]}`
}

// answer answers the runner's argv: open starts Pane, and Pane's CLI answers by its first two
// words, from answers, else as a Pane with the clone saved does.
func (p *shellPane) answer(_ context.Context, argv []string) ([]byte, []byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(argv) > 1 && argv[0] == "/usr/bin/env" && argv[1] == "-i" {
		p.running = true

		return nil, nil, nil
	}

	at := slices.Index(argv, p.shim)
	if at < 0 || len(argv) < at+3 {
		p.t.Errorf("an unexpected program %v", argv)

		return nil, nil, errNoPrograms
	}

	if !p.running {
		return []byte(`{"ok":false,"error":{"code":"ENOENT","message":"No Pane daemon socket at /tmp/x (ENOENT)."}}`),
			nil, nil
	}

	words := argv[at+1] + " " + argv[at+2]
	if out, ok := p.answers[words]; ok {
		return []byte(out), nil, nil
	}

	return []byte(p.usual(words, argv)), nil, nil
}

// usual is what a running Pane with the clone saved answers the call of command, argv.
func (p *shellPane) usual(command string, argv []string) string {
	switch command {
	case listsRepos:
		return `{"ok":true,"repos":[{"id":2,"name":"example-repo","path":"` + paths.Resolved(p.clone) + `"}]}`
	case addsTab:
		return `{"ok":true,"paneId":"` + argv[slices.Index(argv, "--pane")+1] + `","panelId":"` + panePanelID + `"}`
	case adopts:
		return `{"ok":true,"items":[{"ok":true,"paneId":"` + panePaneID + `","panelId":"` + panePanelID + `"}]}`
	case "repos add":
		return `{"ok":true,"created":true,"repo":{"id":2,"name":"example-repo","path":"` + paths.Resolved(p.clone) + `"}}`
	default:
		return `{"ok":true}`
	}
}

// noTerminals reports an OS with no terminal drivers, where neither the runs terminal nor
// Show in terminal can open anything.
func noTerminals() bool {
	return len(terminal.DefaultRegistry(nil, nil).IDs()) == 0
}

// commands lists the calls, as "panes adopt" and "open", in order.
func (p *shellPane) commands() []string {
	var out []string

	for _, argv := range p.run.Calls() {
		if at := slices.Index(argv, p.shim); at >= 0 {
			out = append(out, argv[at+1]+" "+argv[at+2])
		} else {
			out = append(out, opensPane)
		}
	}

	return out
}

// call returns the words of the first call of command, after the shim.
func (p *shellPane) call(command string) []string {
	p.t.Helper()

	for _, argv := range p.run.Calls() {
		if at := slices.Index(argv, p.shim); at >= 0 && argv[at+1]+" "+argv[at+2] == command {
			return argv[at+1:]
		}
	}

	p.t.Fatalf("no %q call among %v", command, p.commands())

	return nil
}

// after returns the word after name in argv.
func after(t *testing.T, argv []string, name string) string {
	t.Helper()

	i := slices.Index(argv, name)
	require.GreaterOrEqual(t, i, 0, "%s in %v", name, argv)
	require.Less(t, i+1, len(argv))

	return argv[i+1]
}

func TestOpenInTerminalAddsAShellTabToTheListedPaneOfTheWorktree(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.answers[listsPanes] = listing(panePaneID, p.worktree)

	took, err := p.access.OpenShell(t.Context(), p.worktree)
	require.NoError(t, err)
	assert.True(t, took)
	assert.Equal(t, []string{listsRepos, listsPanes, addsTab, selects, opensPane}, p.commands(),
		"a new tab in the folder's pane, then shown, with Pane brought forward")

	tab := p.call(addsTab)
	assert.Equal(t, panePaneID, after(t, tab, "--pane"))
	assert.Equal(t, "cd -- '"+strings.ReplaceAll(p.worktree, "'", `'\''`)+"'", after(t, tab, "--tool-command"),
		"the folder, quoted for the shell, and nothing else: no launch script, no guard")
	assert.Equal(t, "Shell", after(t, tab, "--title"))
	assert.Contains(t, tab, "--focus")
	assert.NotContains(t, tab, "--agent", "a shell, not an agent")

	focus := p.call(selects)
	assert.Equal(t, panePaneID, after(t, focus, "--pane"))
	assert.Equal(t, panePanelID, after(t, focus, "--panel"), "the new tab is the one shown")
}

func TestOpenInTerminalRestoresTheWorktreesArchivedPaneByItsKnownRef(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.refs[p.worktree] = terminal.PaneRef(paneHolder, panePanelID)

	took, err := p.access.OpenShell(t.Context(), p.worktree)
	require.NoError(t, err)
	assert.True(t, took)
	assert.Equal(t, []string{listsRepos, listsPanes, restores, addsTab, selects, opensPane}, p.commands())
	assert.Equal(t, paneHolder, after(t, p.call(restores), "--pane"), "the pane its newest launch recorded")
	assert.Equal(t, paneHolder, after(t, p.call(addsTab), "--pane"))
}

func TestOpenInTerminalAdoptsAWorktreeWithNoPaneWithTheShellAsItsFirstTab(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.records.records = []worklog.Record{itemWorktree(p.clone, "pr-7", p.worktree, 7)}

	took, err := p.access.OpenShell(t.Context(), p.worktree)
	require.NoError(t, err)
	assert.True(t, took)
	assert.Equal(t, []string{listsRepos, listsPanes, adopts, selects, opensPane}, p.commands())

	adopt := p.call(adopts)
	assert.Equal(t, "2", after(t, adopt, "--repo"))
	assert.Equal(t, paths.Resolved(p.worktree), after(t, adopt, "--path"))
	assert.Equal(t, "example-api #7", after(t, adopt, "--name"), "as a launch on the item names it, from its record")
	assert.Equal(t, terminal.PaneShellCommand(p.worktree), after(t, adopt, "--tool-command"))
	assert.Equal(t, "Shell", after(t, adopt, "--title"))
	assert.Equal(t, brand.Name, after(t, adopt, "--folder"))
	assert.Contains(t, adopt, "--no-pinned")
	assert.Contains(t, adopt, "--focus")
	assert.NotContains(t, adopt, "--agent", "the pane's first tab is the shell")
}

func TestOpenInTerminalOpensAClonesFolderAndASubfolderOfOneInTheClonesPane(t *testing.T) {
	t.Parallel()

	for name, dir := range map[string]func(p *shellPane) string{
		"the clone (Release, Hooks)": func(p *shellPane) string { return p.clone },
		"a subfolder of it (Deps)":   func(p *shellPane) string { return p.nested },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := newShellPane(t)
			p.answers[listsPanes] = listing(paneHolder, p.clone)

			took, err := p.access.OpenShell(t.Context(), dir(p))
			require.NoError(t, err)
			assert.True(t, took)

			tab := p.call(addsTab)
			assert.Equal(t, paneHolder, after(t, tab, "--pane"), "the clone's pane")
			assert.Equal(t, terminal.PaneShellCommand(dir(p)), after(t, tab, "--tool-command"), "in the folder asked for")
		})
	}

	t.Run("adopted, named for the repository", func(t *testing.T) {
		t.Parallel()

		p := newShellPane(t)
		p.records.records = []worklog.Record{itemWorktree(p.clone, "pr-7", p.worktree, 7)}

		_, err := p.access.OpenShell(t.Context(), p.nested)
		require.NoError(t, err)

		adopt := p.call(adopts)
		assert.Equal(t, paths.Resolved(p.clone), after(t, adopt, "--path"), "the clone, not its subfolder")
		assert.Equal(t, "example-api", after(t, adopt, "--name"), "the repository a record of the clone names")
	})
}

// itemWorktree is the app's record of the worktree name, at dir, of the clone, for pull
// request number of acme-org/example-api, as a launch made it.
func itemWorktree(clone, name, dir string, number int) worklog.Record {
	return worklog.Record{
		ClonePath: clone, Worktree: name, Path: dir, Owner: boundOwner, Name: "example-api", Kind: item.KindPR,
		Number: number,
	}
}

func TestOpenInTerminalNamesAPaneWithNoRecordByItsFolder(t *testing.T) {
	t.Parallel()

	for name, records := range map[string]*worktreeList{
		"no record":                            {},
		"a record of another of its worktrees": {records: []worklog.Record{itemWorktree("", "pr-8", "", 8)}},
		"a record of another clone's":          {records: []worklog.Record{itemWorktree("/elsewhere/example-repo", "pr-7", "", 7)}},
		"records that can't be read":           {err: assert.AnError},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := newShellPane(t)
			p.records.err = records.err

			for _, r := range records.records {
				if r.ClonePath == "" {
					r.ClonePath, r.Path = p.clone, filepath.Join(filepath.Dir(p.worktree), r.Worktree)
				}

				p.records.records = append(p.records.records, r)
			}

			_, err := p.access.OpenShell(t.Context(), p.worktree)
			require.NoError(t, err)
			assert.Equal(t, "example-repo · pr-7", after(t, p.call(adopts), "--name"), "the clone's and the worktree's folders")
		})
	}
}

func TestOpenInTerminalOpensAWorktreeTheAppDidntMakeInTheClonesPane(t *testing.T) {
	t.Parallel()

	// A worktree a tool made beside the clone: no record, and outside the app's own folder.
	foreignOf := func(p *shellPane) string {
		dir := filepath.Join(filepath.Dir(p.clone), "example-repo-feature")
		gitWorktree(p.t, p.clone, dir, "feature")

		return dir
	}

	t.Run("listed", func(t *testing.T) {
		t.Parallel()

		p := newShellPane(t)
		foreign := foreignOf(p)
		p.answers[listsPanes] = listing(paneHolder, p.clone)

		took, err := p.access.OpenShell(t.Context(), foreign)
		require.NoError(t, err)
		assert.True(t, took)

		tab := p.call(addsTab)
		assert.Equal(t, paneHolder, after(t, tab, "--pane"), "the clone's pane")
		assert.Equal(t, terminal.PaneShellCommand(foreign), after(t, tab, "--tool-command"), "changed into the worktree")
	})

	t.Run("adopted", func(t *testing.T) {
		t.Parallel()

		p := newShellPane(t)
		foreign := foreignOf(p)

		_, err := p.access.OpenShell(t.Context(), foreign)
		require.NoError(t, err)

		adopt := p.call(adopts)
		assert.Equal(t, paths.Resolved(p.clone), after(t, adopt, "--path"), "never the worktree, which nothing tidies")
		assert.Equal(t, ghRepo, after(t, adopt, "--name"))
	})
}

func TestOpenInTerminalAdoptsAWorktreeItsRecordNamesWherever(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	// A worktree Claude Code made in the clone before the app made its own: a record of the
	// app's, outside its folder.
	legacy := filepath.Join(p.clone, ".claude", "worktrees", "pr-9")
	gitWorktree(t, p.clone, legacy, "pr-9")
	p.records.records = []worklog.Record{itemWorktree(p.clone, "pr-9", legacy, 9)}

	_, err := p.access.OpenShell(t.Context(), legacy)
	require.NoError(t, err)

	adopt := p.call(adopts)
	assert.Equal(t, paths.Resolved(legacy), after(t, adopt, "--path"), "the worktree, not the clone it is in")
	assert.Equal(t, "example-api #9", after(t, adopt, "--name"))
}

func TestOpenInTerminalNamesAPaneAsTheLaunchThatMadeItsWorktree(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		session sessions.Record
		want    string
	}{
		"a repository's launch": {
			session: sessions.Record{Name: "example-api", Title: "Upgrade dependencies"}, want: "example-api · Upgrade dependencies",
		},
		"an item's launch, no record": {
			session: sessions.Record{Name: "example-api", Kind: item.KindIssue, Number: 31, Title: "Fix the cache"},
			want:    "example-api #31",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := newShellPane(t)
			deps := filepath.Join(filepath.Dir(p.worktree), "deps-20261210")
			gitWorktree(t, p.clone, deps, "deps-20261210")
			p.launched[deps] = c.session

			_, err := p.access.OpenShell(t.Context(), deps)
			require.NoError(t, err)

			adopt := p.call(adopts)
			assert.Equal(t, paths.Resolved(deps), after(t, adopt, "--path"), "the app's worktree, made by a launch")
			assert.Equal(t, c.want, after(t, adopt, "--name"))
		})
	}
}

func TestAClonePaneSavesForOpenInTerminalIsToldOfByItsNextLaunch(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.answers[listsRepos] = `{"ok":true,"repos":[]}`

	logs := &testutil.Logs{}
	p.access.log = logs.Logger()

	took, err := p.access.OpenShell(t.Context(), p.worktree)
	require.NoError(t, err)
	assert.True(t, took)
	assert.Contains(t, p.commands(), "repos add", "the clone saved")
	assert.Contains(t, logs.String(), "Open in terminal added a clone to Pane")

	p.access.pane = &paneOpens{res: pane.Result{PaneID: panePaneID, PanelID: panePanelID}}

	launch := terminal.Launch{Script: paneScript, Dir: p.worktree, Clone: p.clone, Repo: ghRepo}

	got, err := p.access.OpenLaunch(t.Context(), launch)
	require.NoError(t, err)
	assert.Equal(t, "Added example-repo to Pane so its items open there. Nothing in the clone was changed.", got.Notice,
		"the next launch on the clone says so, as one that saved it")

	got, err = p.access.OpenLaunch(t.Context(), launch)
	require.NoError(t, err)
	assert.Empty(t, got.Notice, "once")
}

// TestOpenInTerminalHoldsThePaneFoldersLockAcrossPanesCalls proves a shell's open and a
// launch never interleave their calls to Pane on one pane's folder: the lock is the folder's
// whose pane it opens in, the clone for a subfolder of it, held while Pane is asked, and
// either one finding it held is refused at once.
func TestOpenInTerminalHoldsThePaneFoldersLockAcrossPanesCalls(t *testing.T) {
	t.Parallel()

	t.Run("a shell opening in a subfolder holds back a launch in the clone", func(t *testing.T) {
		t.Parallel()

		p := newShellPane(t)
		held := newHeldOpens()
		p.access.pane = held

		shell := make(chan error, 1)

		go func() {
			_, err := p.access.OpenShell(t.Context(), p.nested)
			shell <- err
		}()

		assert.Equal(t, p.clone, <-held.entered, "the clone's pane, under the clone's lock")

		_, err := p.access.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: p.clone, Clone: p.clone})
		require.ErrorIs(t, err, errFolderBusy)
		assert.Equal(t, "Pane is still opening a shell tab in this folder. Launch again once its tab is open.",
			uierr.Message(err))

		close(held.release)
		require.NoError(t, <-shell)

		_, err = p.access.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: p.clone, Clone: p.clone})
		require.NoError(t, err, "and let go once Pane answered")
	})

	t.Run("a launch opening in the clone sends a shell in a subfolder to the runs terminal", func(t *testing.T) {
		t.Parallel()

		p := newShellPane(t)
		held := newHeldOpens()
		p.access.pane = held

		launched := make(chan error, 1)

		go func() {
			_, err := p.access.OpenLaunch(t.Context(), terminal.Launch{
				Script: paneScript, Dir: p.clone, Clone: p.clone, Pane: ghRepo,
			})
			launched <- err
		}()

		<-held.entered

		took, reason := p.access.OpenShell(t.Context(), p.nested)
		assert.False(t, took)
		require.ErrorIs(t, reason, errFolderBusy)
		assert.Contains(t, reason.Error(), "the launch of example-repo")

		opened, _ := held.counts()
		assert.Equal(t, 1, opened, "the shell never reached Pane")

		close(held.release)
		require.NoError(t, <-launched)
	})
}

func TestOpenInTerminalStartsAPaneThatIsQuit(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.running = false

	took, err := p.access.OpenShell(t.Context(), p.worktree)
	require.NoError(t, err)
	assert.True(t, took)

	commands := p.commands()
	assert.Equal(t, []string{listsRepos, opensPane}, commands[:2], "started, since the user asked for a terminal")
	assert.Equal(t, []string{listsPanes, adopts, selects, opensPane}, commands[len(commands)-4:], "then as when it runs")
	assert.NotContains(t, p.run.Calls()[1], "-g", "in front")
}

func TestOpenInTerminalSaysWhenPaneDidNotConfirmTheTab(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.answers[adopts] = `{"ok":false,"error":{"code":"ERR_RUNPANE_RESULT_UNREADABLE","message":"x"}}`

	took, err := p.access.OpenShell(t.Context(), p.worktree)
	assert.True(t, took, "Pane may still open it, so no second terminal is opened beside it")
	require.ErrorIs(t, err, errShellUnconfirmed)
	assert.Equal(t, "Pane didn't confirm the new tab. It may still open; if no tab appears in Pane, open the terminal "+
		"again.", uierr.Message(err))
}

func TestOpenInTerminalLeavesTheFolderToTheRunsTerminalWhenPaneCant(t *testing.T) {
	t.Parallel()

	elsewhere := filepath.Join(t.TempDir(), "other-repo")
	gitClone(t, elsewhere)

	tests := []struct {
		name        string
		setup       func(p *shellPane)
		dir         func(t *testing.T, p *shellPane) string
		wantErr     error
		askedForTab bool
	}{
		{
			name:    "a folder in no clone",
			dir:     func(t *testing.T, _ *shellPane) string { return t.TempDir() },
			wantErr: errNoKnownClone,
		},
		{
			name:    "a clone the repository locations don't hold",
			dir:     func(*testing.T, *shellPane) string { return elsewhere },
			wantErr: errNoKnownClone,
		},
		{
			// fish reads \\ and \' as escapes even inside single quotes, so a quoted path with a
			// backslash may name another folder there.
			name: "a folder whose path holds a backslash",
			dir: func(t *testing.T, p *shellPane) string {
				dir := filepath.Join(p.clone, `it\s`)
				require.NoError(t, os.Mkdir(dir, 0o750))

				return dir
			},
			wantErr: errBackslash,
		},
		{
			name: "a login shell a launch can't type into",
			setup: func(p *shellPane) {
				nu := filepath.Join(p.t.TempDir(), "nu")
				require.NoError(p.t, os.WriteFile(nu, []byte("x"), 0o600))
				p.build(nu)
			},
			wantErr: pane.ErrShellNotSupported,
		},
		{
			name: "Pane's AGENTS.md switch on",
			setup: func(p *shellPane) {
				require.NoError(p.t, os.WriteFile(filepath.Join(p.home, ".pane", "config.json"),
					[]byte(`{"agentContext":{"managedAgentsMd":true}}`), 0o600))
			},
			wantErr: pane.ErrRepoAgentsMd,
		},
		{
			name: "the clone missing, with Add clones to Pane off",
			setup: func(p *shellPane) {
				p.answers[listsRepos] = `{"ok":true,"repos":[]}`
				p.set.PaneAddsClones = false
				p.build("/bin/sh")
			},
			wantErr: pane.ErrCloneNotInPane,
		},
		{
			name: "Pane refusing",
			setup: func(p *shellPane) {
				p.answers[listsPanes] = listing(panePaneID, p.worktree)
				p.answers[addsTab] = `{"ok":false,"error":{"code":"ERR_RUNPANE_FAILED","message":"No."}}`
			},
			wantErr:     pane.RefusedError{Code: "ERR_RUNPANE_FAILED", Message: "No."},
			askedForTab: true,
		},
		{
			name: "Pane not installed",
			setup: func(p *shellPane) {
				require.NoError(p.t, os.RemoveAll(filepath.Join(p.home, "Applications", "Pane.app")))
			},
			wantErr: pane.ErrNotInstalled,
		},
		{
			name: "the folder busy with a launch",
			setup: func(p *shellPane) {
				p.access.busy = map[string]string{paths.Resolved(p.worktree): "the launch of example-repo #7"}
			},
			wantErr: errFolderBusy,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := newShellPane(t)
			if tt.setup != nil {
				tt.setup(p)
			}

			dir := p.worktree
			if tt.dir != nil {
				dir = tt.dir(t, p)
			}

			p.fallsBack(t, dir, tt.wantErr, tt.askedForTab)
		})
	}
}

// fallsBack opens the terminal in dir through the runs' terminal with p's Pane as the launch
// terminal, and checks the folder went to the runs terminal, silently, with want, the
// reason, logged, and no tab of Pane's opened or shown; asked reports a tab Pane was asked
// for, and refused.
func (p *shellPane) fallsBack(t *testing.T, dir string, want error, asked bool) {
	t.Helper()

	r := newFolderRig(t)
	logs := &testutil.Logs{}
	r.runs.host, r.runs.logger = p.access, logs.Logger()

	err := r.runs.OpenFolder(t.Context(), "run-0", dir)

	if asked {
		assert.Contains(t, p.commands(), addsTab, "asked, and refused")
	} else {
		assert.NotContains(t, p.commands(), adopts, "Pane is asked for no tab")
		assert.NotContains(t, p.commands(), addsTab, "Pane is asked for no tab")
	}

	assert.NotContains(t, p.commands(), selects, "nor shown one")
	assert.Contains(t, logs.String(), "Open in terminal went to the runs terminal", "why is logged")
	assert.Contains(t, logs.String(), want.Error())

	took, reason := p.access.OpenShell(t.Context(), dir)
	assert.False(t, took)
	require.ErrorIs(t, reason, want)

	if noTerminals() {
		require.ErrorIs(t, err, terminal.ErrUnsupportedOS, "the runs terminal was asked")

		return
	}

	require.NoError(t, err, "silently: the user sees the terminal they asked for, not an error")
	assert.Len(t, r.scripts(t, "run-0"), 1, "the runs terminal (iTerm2) opens it, as it does every folder")
	assert.Equal(t, "osascript", r.runner.Calls()[len(r.runner.Calls())-1][0])
}

func TestOpenInTerminalIsTheRunsTerminalsWhileAnotherIsTheLaunchTerminal(t *testing.T) {
	t.Parallel()

	p := newShellPane(t)
	p.set.Terminal = terminal.ITerm2
	p.build("/bin/sh")

	took, reason := p.access.OpenShell(t.Context(), p.worktree)
	assert.False(t, took)
	require.NoError(t, reason, "nothing to log")
	assert.Empty(t, p.run.Calls(), "Pane is asked nothing")
}

func TestALaunchOnAFolderOpeningAShellTabIsRefusedAtOnceInWords(t *testing.T) {
	t.Parallel()

	a := paneAccessOver(&paneOpens{}, settings.Settings{})
	a.busy = map[string]string{paths.Resolved(paneDir): shellHolder}

	_, err := a.OpenLaunch(t.Context(), terminal.Launch{Script: paneScript, Dir: paneDir})
	require.ErrorIs(t, err, errFolderBusy)
	assert.Equal(t, "Pane is still opening a shell tab in this folder. Launch again once its tab is open.",
		uierr.Message(err))
}

// TestTheAppsOpenInTerminalAndShowInTerminalReachPane starts the whole app, with Pane the
// launch terminal, installed in an apps folder of the test's own (Options.AppDirs), and
// every program run by a fake: Open in terminal reaches Pane through the terminal the runs
// open in, naming the pane it makes from the worktrees' records and finding the folder's
// pane again by the ref its launch recorded, and Show in terminal reaches Pane through the
// sessions' terminals.
func TestTheAppsOpenInTerminalAndShowInTerminalReachPane(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")

	opts := testOptions(t)
	installPane(t, opts.Home, "2.4.269")
	opts.AppDirs = []string{filepath.Join(opts.Home, "Applications")}

	p := &shellPane{
		t: t, home: opts.Home, shim: filepath.Join(opts.Home, ".pane", "bin", "runpane"), running: true,
		clone:   filepath.Join(t.TempDir(), "projects", ghRepo),
		answers: map[string]string{listsPanes: `{"ok":true,"panes":[]}`},
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(p.shim), 0o750))
	require.NoError(t, os.WriteFile(p.shim, []byte("x"), 0o600))
	require.NoError(t, os.Chmod(p.shim, 0o700)) //nolint:gosec // the shim must be executable
	gitClone(t, p.clone)

	// Pane's CLI and open answer as Pane does; every other program is refused, as no test runs one.
	p.run = &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
		if slices.Contains(argv, p.shim) || (len(argv) > 1 && argv[1] == "-i") {
			return p.answer(ctx, argv)
		}

		return nil, []byte("not run"), errNoPrograms
	}}
	opts.Runner = p.run

	c := bootstrap(t, opts)

	_, err := c.Settings.SetCloneRoot(t.Context(), filepath.Dir(p.clone))
	require.NoError(t, err)
	_, err = c.Settings.SetTerminal(t.Context(), terminal.Pane)
	require.NoError(t, err)

	launched := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	require.NoError(t, worklog.New(c.DB, nil).Record(t.Context(), worklog.Record{
		ClonePath: p.clone, Worktree: "pr-7", Path: filepath.Join(t.TempDir(), "pr-7"), Owner: boundOwner,
		Name: "example-api", Kind: item.KindPR, Number: 7, CreatedAt: launched,
	}))

	require.NoError(t, c.Hooks.OpenTerminal(t.Context(), p.clone))
	assert.Equal(t, "example-api", after(t, p.call(adopts), "--name"), "named from the worktrees' records")
	assert.Equal(t, terminal.PaneShellCommand(p.clone), after(t, p.call(adopts), "--tool-command"))

	require.NoError(t, sessions.NewStore(c.DB).Insert(t.Context(), sessions.Record{
		ID: "s1", AgentSessionID: "s1", Agent: agent.Claude, Terminal: string(terminal.Pane),
		TerminalRef: terminal.PaneRef(paneHolder, panePanelID), Owner: boundOwner, Name: "example-api",
		Kind: item.KindPR, Number: 7, Dir: p.clone, LaunchedAt: launched,
	}))

	require.NoError(t, c.Hooks.OpenTerminal(t.Context(), p.clone))
	assert.Equal(t, paneHolder, after(t, p.call(restores), "--pane"), "the folder's pane, by the ref its launch recorded")
	assert.Equal(t, paneHolder, after(t, p.call(addsTab), "--pane"))

	opened := len(p.run.Calls())
	err = c.Sessions.Focus(t.Context(), "s1")

	if noTerminals() {
		assert.Equal(t, "This terminal can't show a session's tab.", uierr.Message(err), "no terminal here")

		return
	}

	require.NoError(t, err)

	shown := p.commands()[opened:]
	assert.Equal(t, []string{listsRepos, selects, opensPane}, shown, "Show in terminal reaches Pane's driver")

	focus := p.run.Calls()[opened+1]
	assert.Equal(t, paneHolder, after(t, focus, "--pane"), "by the ref the session's launch recorded")
	assert.Equal(t, panePanelID, after(t, focus, "--panel"))
}

// TestTheSetupLooksForTheTerminalsWhereTheAppDoes: the first-run setup's terminals are the
// ones installed in the app's own folders (Options.AppDirs), as a launch's and readiness's
// are, never /Applications behind a test's back.
func TestTheSetupLooksForTheTerminalsWhereTheAppDoes(t *testing.T) {
	t.Parallel()

	if noTerminals() {
		t.Skip("no terminal can be installed on this OS")
	}

	opts := testOptions(t)
	elsewhere := t.TempDir()
	installPane(t, elsewhere, "2.4.269")
	opts.AppDirs = []string{filepath.Join(elsewhere, "Applications")}

	c := bootstrap(t, opts)

	installed := map[terminal.ID]bool{}
	for _, choice := range c.Setup.Terminals(t.Context()) {
		installed[choice.ID] = choice.Installed
	}

	assert.Equal(t, map[terminal.ID]bool{
		terminal.ITerm2: false, terminal.Warp: false, terminal.TerminalApp: true, terminal.Pane: true,
	}, installed, "Pane in the app's folder alone, and Terminal.app, which every Mac has")
}

// shellTaking is a shellHost that answers as told and counts its calls.
type shellTaking struct {
	took  bool
	err   error
	calls int
}

func (s *shellTaking) OpenShell(context.Context, string) (bool, error) {
	s.calls++

	return s.took, s.err
}

func TestTerminalRunsLeaveAFolderPaneTookToPane(t *testing.T) {
	t.Parallel()

	for name, host := range map[string]*shellTaking{
		"opened":              {took: true},
		"Pane didn't confirm": {took: true, err: uierr.New("Pane didn't confirm the new tab.", errShellUnconfirmed)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newFolderRig(t)
			require.NoError(t, os.Mkdir(r.dir, 0o700))
			r.runs.host = host
			before := len(r.runner.Calls())

			err := r.runs.OpenFolder(t.Context(), "run-0", r.dir)
			require.ErrorIs(t, err, host.err)
			assert.Equal(t, 1, host.calls)
			assert.Empty(t, r.scripts(t, "run-0"), "no script for the runs terminal")
			assert.Len(t, r.runner.Calls(), before, "the runs terminal is never asked")
		})
	}
}
