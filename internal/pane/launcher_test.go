package pane

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/testutil"
)

const (
	launchDir   = "/tmp/example/." + brand.Slug + "/worktrees/example-repo/pr-1"
	launchClone = "/tmp/example/example-repo"
	launchPage  = "https://github.com/acme-org/example-repo/pull/1"
	typed       = "cd ~ && '/launch/pr-1.command'"
	otherPanel  = "9dec90bb-de26-4515-9b1d-8fcb817af17c"
)

// fixture returns the recorded answer in testdata.
func fixture(t *testing.T, name string) (stdout string, exit int) {
	t.Helper()

	body, err := os.ReadFile(filepath.Join("testdata", name+".json")) //nolint:gosec // a fixture the test names
	require.NoError(t, err)

	var rec struct {
		Stdout string `json:"stdout"`
		Exit   int    `json:"exit"`
	}

	require.NoError(t, json.Unmarshal(body, &rec))

	return rec.Stdout, rec.Exit
}

// paneRig is a Pane that answers what the launch asks, by command, and records every call.
type paneRig struct {
	t       *testing.T
	home    string
	apps    string
	shell   string
	running bool
	ps      string // what ps lists, one program a line
	onOpen  func() // runs as Pane is opened, before it runs, when set
	answers map[string]string
	exits   map[string]int
	mu      sync.Mutex
	run     *testutil.Runner
}

// newPaneRig is a Pane 2.4.269 that is running and has answered before (its shim is there),
// with the clone saved, no panes, and every write answering as recorded.
func newPaneRig(t *testing.T) *paneRig {
	t.Helper()

	r := &paneRig{
		t: t, home: t.TempDir(), apps: t.TempDir(), shell: "/bin/sh", running: true,
		answers: map[string]string{}, exits: map[string]int{},
	}

	install(t, r.apps, plist("2.4.269"))
	r.writeShim()

	r.answer("repos list", "repos-list")
	r.answer("panes list", "panes-list-empty")
	r.answer("panes adopt", "panes-adopt-launch-ok")
	r.answer("panels create", "panels-create-shell")
	r.answer("panes restore", "panes-restore-ok")
	r.answer("panes focus", "panes-focus-ok")
	r.answer("panels open", "panels-open-url-first")
	r.answer("repos add", "repos-add-ok")

	r.run = &testutil.Runner{Script: r.script}

	return r
}

// answer makes a command answer with a recorded fixture.
func (r *paneRig) answer(command, name string) {
	r.t.Helper()

	if name == "panes-list-empty" {
		r.answers[command], r.exits[command] = `{"ok":true,"panes":[]}`, 0

		return
	}

	r.answers[command], r.exits[command] = fixture(r.t, name)
}

// raw makes a command answer with text and an exit status.
func (r *paneRig) raw(command, stdout string, exit int) {
	r.answers[command], r.exits[command] = stdout, exit
}

func (r *paneRig) writeShim() {
	r.t.Helper()

	path := shimPath(r.home)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(r.t, os.WriteFile(path, []byte("x"), 0o600))
	require.NoError(r.t, os.Chmod(path, 0o700)) //nolint:gosec // the shim must be executable
}

func (r *paneRig) script(_ context.Context, argv []string) ([]byte, []byte, error) {
	// onOpen runs before the rig is locked, so it may wait while others call Pane.
	if isOpen(argv) && r.onOpen != nil {
		r.onOpen()
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	call, isShim := shimArgv(argv)
	if !isShim {
		return r.program(argv)
	}

	if !r.running {
		return []byte(reposNotUp), nil, exitError(1)
	}

	key := call[1] + " " + call[2]

	out, ok := r.answers[key]
	if !ok {
		r.t.Errorf("unexpected call %v", argv)

		return nil, nil, errBoom
	}

	if code := r.exits[key]; code != 0 {
		return []byte(out), nil, exitError(code)
	}

	return []byte(out), nil, nil
}

// program answers a program other than the shim, with the rig locked: open starts Pane (and
// writes the shim on its first start), dscl names the login shell, and ps lists r.ps.
func (r *paneRig) program(argv []string) ([]byte, []byte, error) {
	switch {
	case isOpen(argv):
		r.running = true

		if _, err := os.Stat(shimPath(r.home)); err != nil {
			r.writeShim()
		}

		return nil, nil, nil
	case argv[0] == dsclProgram:
		return []byte("UserShell: " + r.shell + "\n"), nil, nil
	case argv[0] == psProgram:
		return []byte(r.ps), nil, nil
	}

	r.t.Errorf("unexpected program %v", argv)

	return nil, nil, errBoom
}

// launcher is the Launcher over the rig, with SHELL naming a file that exists.
func (r *paneRig) launcher() Launcher {
	return Launcher{
		Run:  r.run,
		Home: r.home,
		Dirs: []string{r.apps},
		Env: []string{
			"HOME=" + r.home, "PATH=/usr/bin:/bin", "USER=example", "LOGNAME=example", "TMPDIR=/var/tmp/x",
			"SHELL=" + r.shell,
		},
	}
}

// commands lists the calls, as "panes adopt", "open", and so on, in order.
func (r *paneRig) commands() []string {
	var out []string

	for _, argv := range r.run.Calls() {
		if call, ok := shimArgv(argv); ok {
			out = append(out, call[1]+" "+call[2])
		} else if isOpen(argv) {
			out = append(out, "open")
		}
	}

	return out
}

// call returns the argv of the first call of command, without the shim.
func (r *paneRig) call(command string) []string {
	r.t.Helper()

	for _, argv := range r.run.Calls() {
		if call, ok := shimArgv(argv); ok && call[1]+" "+call[2] == command {
			return call[1:]
		}
	}

	r.t.Fatalf("no %q call among %v", command, r.commands())

	return nil
}

// flag returns the word after name in argv.
func flag(t *testing.T, argv []string, name string) string {
	t.Helper()

	i := slices.Index(argv, name)
	require.GreaterOrEqual(t, i, 0, "%s in %v", name, argv)
	require.Less(t, i+1, len(argv))

	return argv[i+1]
}

func testLaunch() Launch {
	return Launch{
		Command: typed, Dir: launchDir, Clone: launchClone, Agent: agent.Claude,
		Pane: "example-repo #1", Tab: "Claude · Spike",
	}
}

// testOptions are the options a launch normally has.
func testOptions() Options { return Options{AddClones: true, Folder: brand.Name} }

func TestLaunchRefusesBeforeAskingPaneAnything(t *testing.T) {
	t.Parallel()

	t.Run("not installed", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		l := r.launcher()
		l.Dirs = []string{t.TempDir()}

		_, err := l.Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrNotInstalled)
		assert.Empty(t, r.commands())
	})

	t.Run("too old", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
		install(t, r.apps, plist("2.4.220"))

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrTooOld)
		assert.Empty(t, r.commands())
	})

	t.Run("a login shell outside the list", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.shell = filepath.Join(t.TempDir(), "nu")
		require.NoError(t, os.WriteFile(r.shell, []byte("x"), 0o600))

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrShellNotSupported)

		var se ShellError

		require.ErrorAs(t, err, &se)
		assert.Equal(t, r.shell, se.Shell)
		assert.Empty(t, r.commands())
	})

	t.Run("no login shell found", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.shell = ""
		l := r.launcher()
		l.Env = []string{"HOME=" + r.home}

		_, err := l.Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrShellNotSupported)
		assert.Empty(t, r.commands())
	})

	for _, saved := range []bool{true, false} {
		t.Run("AGENTS.md switch on, clone in Pane "+map[bool]string{true: "yes", false: "no"}[saved], func(t *testing.T) {
			t.Parallel()

			r := newPaneRig(t)

			if !saved {
				r.raw("repos list", `{"ok":true,"repos":[]}`, 0)
			}

			require.NoError(t, os.MkdirAll(filepath.Join(r.home, ".pane"), 0o750))
			require.NoError(t, os.WriteFile(configPath(r.home), []byte(`{"agentContext":{"managedAgentsMd":true}}`), 0o600))

			_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
			require.ErrorIs(t, err, ErrRepoAgentsMd)
			assert.Empty(t, r.commands(), "refused every time, before any call to Pane")
		})
	}

	t.Run("an unreadable config", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		require.NoError(t, os.MkdirAll(filepath.Join(r.home, ".pane"), 0o750))
		require.NoError(t, os.WriteFile(configPath(r.home), []byte(`[1]`), 0o600))

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrUnreadable)
		assert.Empty(t, r.commands())
	})
}

func TestLaunchStartsPaneWhenItIsNotRunning(t *testing.T) {
	t.Parallel()

	for _, focus := range []bool{true, false} {
		t.Run("focus "+map[bool]string{true: "yes", false: "no"}[focus], func(t *testing.T) {
			t.Parallel()

			r := newPaneRig(t)
			r.running = false

			launch := testLaunch()
			launch.Focus = focus

			res, err := r.launcher().Open(t.Context(), launch, testOptions())
			require.NoError(t, err)
			assert.Equal(t, paneA, res.PaneID)

			assert.Equal(t, "repos list", r.commands()[0], "Pane is asked first")
			assert.Equal(t, "open", r.commands()[1])

			open := r.run.Calls()[1]
			assert.Equal(t, !focus, slices.Contains(open, "-g"), "started in the background when nothing asked for focus")

			want := 1
			if focus {
				want = 2 // Show raises Pane again, after the new tab
			}

			assert.Equal(t, want, strings.Count(","+strings.Join(r.commands(), ",")+",", ",open,"), "Pane is started once")
		})
	}
}

func TestLaunchOfAPaneThatNeverRanStartsItAndWaitsForTheShim(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.running = false
	require.NoError(t, os.RemoveAll(filepath.Dir(shimPath(r.home))))

	res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.NoError(t, err)
	assert.Equal(t, paneA, res.PaneID)
	assert.Equal(t, "open", r.commands()[0], "no shim, so nothing is run before Pane starts")
}

func TestLaunchWhenPaneDoesNotStart(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.running = false
	r.run.Script = func(ctx context.Context, argv []string) ([]byte, []byte, error) {
		if isOpen(argv) {
			return nil, []byte("no such app"), errBoom
		}

		return r.script(ctx, argv)
	}

	_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.ErrorIs(t, err, ErrDidNotStart)

	// A Pane never opened (no shim, no config) is started like any other, so a launch never
	// fails with ErrNeverStarted: only with ErrDidNotStart, when it doesn't start.
	require.NoError(t, os.RemoveAll(filepath.Join(r.home, ".pane")))

	_, err = r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.ErrorIs(t, err, ErrDidNotStart)
	require.NotErrorIs(t, err, ErrNeverStarted)
}

func TestLaunchUsesTheCloneThatIsSaved(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)

	res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.NoError(t, err)
	assert.False(t, res.CloneAdded)
	assert.NotContains(t, r.commands(), "repos add")
	assert.Equal(t, "2", flag(t, r.call("panes list"), "--repo"), "the repository the clone is saved as")
}

func TestLaunchWithTheCloneMissing(t *testing.T) {
	t.Parallel()

	t.Run("AddClones on, and it is new", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("repos list", `{"ok":true,"repos":[{"id":1,"name":"other-repo","path":"/tmp/example/other-repo"}]}`, 0)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.True(t, res.CloneAdded)
		assert.Contains(t, r.commands(), "repos add")
	})

	t.Run("AddClones on, and Pane had it already", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("repos list", `{"ok":true,"repos":[]}`, 0)
		r.answer("repos add", "repos-add-again")

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.False(t, res.CloneAdded, "added only when Pane says it created it")
		assert.Contains(t, r.commands(), "repos add")
	})

	t.Run("AddClones off", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("repos list", `{"ok":true,"repos":[]}`, 0)

		_, err := r.launcher().Open(t.Context(), testLaunch(), Options{Folder: brand.Name})
		require.ErrorIs(t, err, ErrCloneNotInPane)

		var ce CloneError

		require.ErrorAs(t, err, &ce)
		assert.Equal(t, launchClone, ce.Clone)
		assert.NotContains(t, r.commands(), "repos add")
		assert.NotContains(t, r.commands(), "panes adopt")
	})
}

func TestLaunchInTheCloneAdoptsItBesidePanesMainPane(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	// As P0 recorded it: the repository has a pane of an item's worktree listed, and Pane's own
	// main pane for the clone is not listed at all.
	r.raw("panes list", `{"ok":true,"panes":[{"id":"`+paneA+`","name":"example-repo #1","worktreePath":"`+launchDir+
		`","repoId":2,"ownership":"external"}]}`, 0)

	launch := testLaunch()
	launch.Dir = launchClone
	launch.Pane = "example-repo"

	res, err := r.launcher().Open(t.Context(), launch, testOptions())
	require.NoError(t, err)
	assert.Equal(t, paneA, res.PaneID)

	adopt := r.call("panes adopt")
	assert.Equal(t, paths.Resolved(launchClone), flag(t, adopt, "--path"), "Pane's own main pane is never listed, so the clone is adopted")
	assert.Equal(t, "example-repo", flag(t, adopt, "--name"))
	assert.NotContains(t, r.commands(), "panels create", "no tab is added to the item's pane")
}

func TestLaunchFindsThePaneAWayAtATime(t *testing.T) {
	t.Parallel()

	t.Run("i. listed: a tab is added", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes list", "panes-list-two")

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.Equal(t, Result{PaneID: paneA, PanelID: otherPanel}, res)
		assert.Equal(t, []string{"repos list", "panes list", "panels create"}, r.commands())

		tab := r.call("panels create")
		assert.Equal(t, paneA, flag(t, tab, "--pane"))
		assert.Equal(t, typed, flag(t, tab, "--tool-command"))
		assert.Equal(t, "claude", flag(t, tab, "--agent"))
		assert.Equal(t, "Claude · Spike", flag(t, tab, "--title"))
		assert.Contains(t, tab, "--no-focus")
	})

	t.Run("ii. known: restored, then a tab", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		launch := testLaunch()
		launch.KnownPane = holder

		res, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, paneA, res.PaneID)
		assert.Equal(t, []string{"repos list", "panes list", "panes restore", "panels create"}, r.commands())
		assert.Equal(t, holder, flag(t, r.call("panes restore"), "--pane"))
		assert.Equal(t, holder, flag(t, r.call("panels create"), "--pane"))
	})

	t.Run("ii failing: falls through to adopting", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes restore", "error-restore-not-archived")

		launch := testLaunch()
		launch.KnownPane = holder

		res, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err, "a refused restore is never shown")
		assert.Equal(t, paneA, res.PaneID)
		assert.Equal(t, []string{"repos list", "panes list", "panes restore", "panes adopt"}, r.commands())
	})

	t.Run("iii. adopted, with the folder, unpinned, and the command", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.Equal(t, Result{PaneID: paneA, PanelID: panelA}, res)
		assert.Equal(t, []string{"repos list", "panes list", "panes adopt"}, r.commands())

		adopt := r.call("panes adopt")
		assert.Equal(t, "2", flag(t, adopt, "--repo"))
		assert.Equal(t, paths.Resolved(launchDir), flag(t, adopt, "--path"), "Pane is given the resolved folder")
		assert.Equal(t, "example-repo #1", flag(t, adopt, "--name"))
		assert.Equal(t, typed, flag(t, adopt, "--tool-command"))
		assert.Equal(t, "claude", flag(t, adopt, "--agent"))
		assert.Equal(t, "Claude · Spike", flag(t, adopt, "--title"))
		assert.Equal(t, brand.Name, flag(t, adopt, "--folder"))
		assert.Contains(t, adopt, "--no-pinned")
		assert.Contains(t, adopt, "--no-focus")
	})

	t.Run("iv. held by an archived pane: restored by the ID in the message, then a tab", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes adopt", "panes-adopt-archived-holder")
		r.raw("panels create", `{"ok":true,"paneId":"`+holder+`","panelId":"`+otherPanel+`"}`, 0)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.Equal(t, holder, res.PaneID)
		assert.Equal(t, []string{"repos list", "panes list", "panes adopt", "panes restore", "panels create"}, r.commands())
		assert.Equal(t, holder, flag(t, r.call("panes restore"), "--pane"))
		assert.Equal(t, holder, flag(t, r.call("panels create"), "--pane"))
	})

	t.Run("iv. held with no usable ID: the held words", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("panes adopt", `{"ok":false,"items":[{"ok":false,"error":{"code":"ERR_RUNPANE_PANE_CREATE_FAILED",`+
			`"message":"Worktree path is already registered by another pane."}}]}`, 1)

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrArchivedHolder)
		assert.NotContains(t, r.commands(), "panes restore")
	})

	t.Run("iv. held by a pane Panes lists: taken as it is, no restore", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		// Pane lists the holder under a folder that does not match the launch's by path.
		r.raw("panes list", `{"ok":true,"panes":[{"id":"`+holder+`","name":"x","worktreePath":"/elsewhere/pr-1","repoId":2}]}`, 0)
		r.answer("panes adopt", "panes-adopt-archived-holder")

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.Equal(t, paneA, res.PaneID, "the tab Pane opened")
		assert.NotContains(t, r.commands(), "panes restore")
		assert.Equal(t, holder, flag(t, r.call("panels create"), "--pane"))
	})

	t.Run("iv. the restore refused: the held words", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes adopt", "panes-adopt-archived-holder")
		r.answer("panes restore", "error-restore-not-archived")

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrArchivedHolder)
		assert.NotContains(t, r.commands(), "panels create")
	})

	t.Run("an adopt Pane refuses for another reason", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes adopt", "error-adopt-not-a-worktree")

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrArchivedHolder)
	})
}

func TestLaunchBringsPaneForwardOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	t.Run("after an adopt", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		launch := testLaunch()
		launch.Focus = true

		_, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, []string{"repos list", "panes list", "panes adopt", "panes focus", "open"}, r.commands())
		assert.Contains(t, r.call("panes adopt"), "--focus")

		focus := r.call("panes focus")
		assert.Equal(t, paneA, flag(t, focus, "--pane"))
		assert.Equal(t, panelA, flag(t, focus, "--panel"))
	})

	t.Run("after a new tab", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes list", "panes-list-two")

		launch := testLaunch()
		launch.Focus = true

		_, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, []string{"repos list", "panes list", "panels create", "panes focus", "open"}, r.commands())
		assert.Contains(t, r.call("panels create"), "--focus")
		assert.Equal(t, otherPanel, flag(t, r.call("panes focus"), "--panel"))
	})

	t.Run("a Show failure leaves the launch a success", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes focus", "panes-focus-archived")

		var logs testutil.Logs

		l := r.launcher()
		l.Log = logs.Logger()

		launch := testLaunch()
		launch.Focus = true

		res, err := l.Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, paneA, res.PaneID)
		assert.NotContains(t, r.commands(), "open", "Pane is not raised after a refused focus")
		assert.Contains(t, logs.String(), "could not bring")
	})

	t.Run("not asked: no focus, nothing raised", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.NotContains(t, r.commands(), "panes focus")
		assert.NotContains(t, r.commands(), "open")
	})
}

func TestLaunchShowsThePageAfterAnAdoptOnly(t *testing.T) {
	t.Parallel()

	t.Run("adopted", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		launch := testLaunch()
		launch.Page = launchPage

		_, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, []string{"repos list", "panes list", "panes adopt", "panels open"}, r.commands())

		page := r.call("panels open")
		assert.Equal(t, paneA, flag(t, page, "--pane"))
		assert.Equal(t, launchPage, flag(t, page, "--url"))
	})

	t.Run("a pane that was already there", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes list", "panes-list-two")

		launch := testLaunch()
		launch.Page = launchPage

		_, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.NotContains(t, r.commands(), "panels open")
	})

	t.Run("a failure leaves the launch a success", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panels open", "error-bad-flag")

		var logs testutil.Logs

		l := r.launcher()
		l.Log = logs.Logger()

		launch := testLaunch()
		launch.Page = launchPage

		res, err := l.Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, paneA, res.PaneID)
		assert.Contains(t, logs.String(), "could not open the item's page")
	})

	t.Run("not asked", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		_, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.NotContains(t, r.commands(), "panels open")
	})
}

func TestLaunchThatPaneDoesNotConfirmIsUnconfirmedNotAnError(t *testing.T) {
	t.Parallel()

	const timedOut = `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"slow"}}`

	t.Run("an adopt", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("panes adopt", timedOut, 1)

		launch := testLaunch()
		launch.Focus = true
		launch.Page = launchPage

		res, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.NoError(t, err)
		assert.Equal(t, Result{Unconfirmed: true}, res)
		assert.NotContains(t, r.commands(), "panes focus")
		assert.NotContains(t, r.commands(), "panels open")
	})

	t.Run("a new tab", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes list", "panes-list-two")
		r.raw("panels create", timedOut, 1)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.Equal(t, Result{Unconfirmed: true}, res)
	})

	// Once the call that creates the tab has reached Pane, Pane may open the tab whatever
	// the answer says: every answer that doesn't say no is an unconfirmed tab.
	for name, answer := range map[string]struct {
		stdout string
		exit   int
	}{
		"Pane can't read its own answer": {`{"ok":false,"error":{"code":"ERR_RUNPANE_RESULT_UNREADABLE","message":"x"}}`, 1},
		"an answer that isn't JSON":      {"Segmentation fault", 139},
		"IDs of the wrong shape":         {`{"ok":true,"items":[{"ok":true,"paneId":"../x","panelId":"y z"}]}`, 0},
		"an adopt that answers no item":  {`{"ok":true,"items":[]}`, 0},
		"output over the cap":            {`{"ok":true,"pad":"` + strings.Repeat("x", OutputLimit) + `"}`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newPaneRig(t)
			r.raw("panes adopt", answer.stdout, answer.exit)

			res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
			require.NoError(t, err)
			assert.Equal(t, Result{Unconfirmed: true}, res)
		})
	}

	t.Run("a new tab whose answer names no tab", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes list", "panes-list-two")
		r.raw("panels create", `{"ok":true,"paneId":"`+paneA+`"}`, 0)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.NoError(t, err)
		assert.Equal(t, Result{Unconfirmed: true}, res, "the tab may still have opened")
	})

	t.Run("the launch stopped while Pane works on it", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		run := r.run.Script
		r.run.Script = func(c context.Context, argv []string) ([]byte, []byte, error) {
			if call, ok := shimArgv(argv); ok && call[1]+" "+call[2] == "panes adopt" {
				cancel() // the request has reached Pane, and then the launch is stopped

				<-c.Done()

				return nil, nil, c.Err()
			}

			return run(c, argv)
		}

		res, err := r.launcher().Open(ctx, testLaunch(), testOptions())
		require.NoError(t, err)
		assert.True(t, res.Unconfirmed, "the tab may still open")
	})
}

func TestLaunchWhoseTabPaneSurelyDidNotOpenFails(t *testing.T) {
	t.Parallel()

	t.Run("Pane refusing", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes list", "panes-list-two")
		r.raw("panels create", `{"ok":false,"error":{"code":"ERR_X","message":"no"}}`, 1)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.Error(t, err)
		assert.False(t, res.Unconfirmed)

		var refused RefusedError

		require.ErrorAs(t, err, &refused)
	})

	t.Run("Pane gone before the adopt", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("panes adopt", `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_CONNECT_FAILED","message":"x"}}`, 1)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrNotRunning, "the request never reached Pane")
		assert.False(t, res.Unconfirmed)
	})

	t.Run("the CLI gone before the adopt", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("panes adopt", "", exitShimGone)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrNotInstalled, "the request never reached Pane")
		assert.False(t, res.Unconfirmed)
	})

	t.Run("the launch stopped before the tab was asked for", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		res, err := r.launcher().Open(ctx, testLaunch(), testOptions())
		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, res.Unconfirmed)
		assert.NotContains(t, r.commands(), "panes adopt", "nothing that could open a tab was asked of Pane")
	})
}

func TestLaunchComparesResolvedPaths(t *testing.T) {
	t.Parallel()

	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(target, link))

	resolved, err := filepath.EvalSymlinks(target)
	require.NoError(t, err)

	r := newPaneRig(t)
	r.raw("panes list", `{"ok":true,"panes":[{"id":"`+paneA+`","name":"x","worktreePath":"`+resolved+`","repoId":2}]}`, 0)

	launch := testLaunch()
	launch.Dir = link

	res, err := r.launcher().Open(t.Context(), launch, testOptions())
	require.NoError(t, err)
	assert.Equal(t, paneA, res.PaneID)
	assert.NotContains(t, r.commands(), "panes adopt", "the linked folder is the listed pane's folder")
}

const timedOutAnswer = `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"slow"}}`

func TestARestoreThatTimesOutIsAFailureNeverUnconfirmed(t *testing.T) {
	t.Parallel()

	t.Run("an archived holder", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes adopt", "panes-adopt-archived-holder")
		r.raw("panes restore", timedOutAnswer, 1)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrNotResponding)
		assert.False(t, res.Unconfirmed, "no tab was asked for")
		assert.NotContains(t, r.commands(), "panels create")
	})

	t.Run("the pane an earlier launch used", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("panes restore", timedOutAnswer, 1)

		launch := testLaunch()
		launch.KnownPane = holder

		res, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.ErrorIs(t, err, ErrNotResponding)
		assert.False(t, res.Unconfirmed)
		assert.NotContains(t, r.commands(), "panes adopt")
	})
}

func TestABudgetThatRunsOutDuringTheCreatingCallIsUnconfirmed(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newPaneRig(t)

		// A budget shorter than a write's own timeout, so the budget is what ends the call.
		const budget = 30 * time.Second

		ctx, cancel := context.WithTimeout(t.Context(), budget)
		defer cancel()

		run := r.run.Script
		r.run.Script = func(c context.Context, argv []string) ([]byte, []byte, error) {
			if call, ok := shimArgv(argv); ok && call[1]+" "+call[2] == "panes adopt" {
				<-c.Done() // Pane never answers: the launch's whole budget ends first

				return nil, nil, c.Err()
			}

			return run(c, argv)
		}

		start := time.Now()

		res, err := r.launcher().Open(ctx, testLaunch(), testOptions())
		require.NoError(t, err)
		assert.True(t, res.Unconfirmed, "the tab may still open")
		assert.Equal(t, budget, time.Since(start), "ended by the budget, not the write's timeout")
	})
}

func TestABudgetSpentBeforeTheCreatingCallSendsNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newPaneRig(t)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		<-ctx.Done()

		res, err := r.launcher().Open(ctx, testLaunch(), testOptions())
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.False(t, res.Unconfirmed)
		assert.NotContains(t, r.commands(), "panes adopt")
	})
}

func TestACloneAddedBeforeALaterFailureStillSaysSo(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.raw("repos list", `{"ok":true,"repos":[]}`, 0)
	r.answer("panes adopt", "error-adopt-not-a-worktree")

	res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.Error(t, err)
	assert.True(t, res.CloneAdded, "the clone was saved before the adopt failed")
}

// focuses is the command that selects a tab, as paneRig names it.
const focuses = "panes focus"

// opens returns the calls of open, each without the scrubbed environment env gives it.
func (r *paneRig) opens() [][]string {
	var out [][]string

	for _, argv := range r.run.Calls() {
		if isOpen(argv) {
			out = append(out, argv[slices.Index(argv, openProgram):])
		}
	}

	return out
}

func TestShowSelectsTheTabThenBringsPaneForward(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)

	require.NoError(t, r.launcher().Show(t.Context(), paneA, panelA))
	assert.Equal(t, []string{asksRunning, focuses, "open"}, r.commands())

	focus := r.call(focuses)
	assert.Equal(t, paneA, flag(t, focus, "--pane"))
	assert.Equal(t, panelA, flag(t, focus, "--panel"), "the tab, as the recording selected it")
	assert.Equal(t, "user", flag(t, focus, "--source"))
	assert.Equal(t, []string{"--yes", "--json"}, focus[len(focus)-2:])

	assert.Equal(t, [][]string{{
		openProgram, "--env", "DO_NOT_TRACK=1", "--env", "RUNPANE_TELEMETRY_DISABLED=1", "-a", filepath.Join(r.apps, "Pane.app"),
	}}, r.opens(), "then Pane is brought forward, by its path")
}

func TestShowStartsAPaneThatIsQuitInTheBackgroundThenBringsItForward(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.running = false

	require.NoError(t, r.launcher().Show(t.Context(), paneA, panelA))

	commands := r.commands()
	assert.Equal(t, []string{asksRunning, "open"}, commands[:2], "started, since the user asked to see it")
	assert.Equal(t, []string{focuses, "open"}, commands[len(commands)-2:], "then the tab is shown")
	assert.Contains(t, r.opens()[0], "-g", "in the background: only a tab Pane selects brings it forward")
	assert.NotContains(t, r.opens()[1], "-g")
}

func TestShowOfATabGoneFromPaneDoesNotBringPaneForward(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]string{
		"its pane archived":                    "panes-focus-archived",
		"its pane not there":                   "error-unknown-pane",
		"the tab closed, its pane still there": "panes-focus-panel-gone",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newPaneRig(t)
			r.answer(focuses, answer)

			err := r.launcher().Show(t.Context(), paneA, panelA)
			require.ErrorIs(t, err, ErrTabGone)
			assert.Equal(t, []string{asksRunning, focuses}, r.commands(), "Pane is not raised, so it shows no dialog")
		})
	}

	t.Run("the tab another pane's", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw(focuses, `{"ok":false,"error":{"message":"Panel `+panelA+` does not belong to Pane `+paneA+`"}}`, 1)

		require.ErrorIs(t, r.launcher().Show(t.Context(), paneA, panelA), ErrTabGone)
		assert.Equal(t, []string{asksRunning, focuses}, r.commands())
	})

	t.Run("a quit Pane, started for a tab gone", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.running = false
		r.answer(focuses, "panes-focus-panel-gone")

		require.ErrorIs(t, r.launcher().Show(t.Context(), paneA, panelA), ErrTabGone)
		require.Len(t, r.opens(), 1, "only the start")
		assert.Contains(t, r.opens()[0], "-g", "which leaves Pane behind the window")
	})
}

func TestShowRefusesBeforeAskingPaneAnything(t *testing.T) {
	t.Parallel()

	t.Run("IDs of the wrong shape", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		for _, ids := range [][2]string{{"", panelA}, {paneA, ""}, {"-x", panelA}, {paneA, "a b"}} {
			require.ErrorIs(t, r.launcher().Show(t.Context(), ids[0], ids[1]), ErrBadID)
		}

		assert.Empty(t, r.run.Calls())
	})

	t.Run("not installed", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		l := r.launcher()
		l.Dirs = []string{t.TempDir()}

		require.ErrorIs(t, l.Show(t.Context(), paneA, panelA), ErrNotInstalled)
		assert.Empty(t, r.run.Calls())
	})

	t.Run("too old", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
		install(t, r.apps, plist("2.4.220"))

		require.ErrorIs(t, r.launcher().Show(t.Context(), paneA, panelA), ErrTooOld)
		assert.Empty(t, r.run.Calls())
	})
}

func TestShowPassesAnyOtherRefusalOnAndDoesNotBringPaneForward(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.answer(focuses, "error-bad-flag")

	err := r.launcher().Show(t.Context(), paneA, panelA)

	var refused RefusedError

	require.ErrorAs(t, err, &refused)
	require.NotErrorIs(t, err, ErrTabGone)
	assert.Equal(t, []string{asksRunning, focuses}, r.commands())
}

// The calls a tidy-up makes, as paneRig names them.
const (
	listsPanes = "panes list"
	archives   = "panes archive"
)

// tidy lists the rig's panes and archives the adopted ones at launchDir, as the tidy-up
// after a removal does.
func (r *paneRig) tidy() ([]string, error) {
	l := r.launcher()

	panes, err := l.ListRunning(r.t.Context())
	if err != nil {
		return nil, err
	}

	return l.ArchiveAt(r.t.Context(), panes, launchDir)
}

// paneAt is a pane as panes list gives it: id, of folder, owned as ownership says.
func paneAt(id, folder, ownership string) string {
	return `{"id":"` + id + `","name":"x","status":"running","worktreePath":"` + folder + `","repoId":2,"ownership":"` +
		ownership + `"}`
}

func TestArchiveAtArchivesTheAdoptedPaneListedAtTheFolderAlone(t *testing.T) {
	t.Parallel()

	t.Run("as Pane lists a clone's pane beside a worktree's", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer(listsPanes, "panes-list-two")
		r.answer(archives, "panes-archive-after-worktree-removed")

		archived, err := r.tidy()
		require.NoError(t, err)
		assert.Equal(t, []string{paneA}, archived, "the worktree's pane, not the clone's")
		assert.Equal(t, []string{listsPanes, archives}, r.commands(), "Pane is asked nothing else, and not started")

		assert.Equal(t, append(strings.Fields(listsPanes), jsonFlag), r.call(listsPanes), "every repository's panes")
		assert.Equal(t, append(strings.Fields(archives), "--pane", paneA, "--source", "user", yesFlag, jsonFlag),
			r.call(archives), "never --force, never --remove-worktree")
	})

	t.Run("a pane Pane made, and one of another folder, are left", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw(listsPanes, `{"ok":true,"panes":[`+strings.Join([]string{
			paneAt("made-by-pane", launchDir, "pane"),
			paneAt("the-clone", launchClone, adopted),
			paneAt("a-subfolder", launchDir+"/tools", adopted),
			paneAt("a-sibling", launchDir+"0", adopted),
			paneAt("no-folder", "", adopted),
			paneAt(paneA, launchDir+"/", adopted),
		}, ",")+`]}`, 0)
		r.answer(archives, "panes-archive-after-worktree-removed")

		archived, err := r.tidy()
		require.NoError(t, err)
		assert.Equal(t, []string{paneA}, archived)
		assert.Equal(t, []string{listsPanes, archives}, r.commands())
	})

	t.Run("no pane at the folder", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)

		archived, err := r.tidy()
		require.NoError(t, err)
		assert.NotNil(t, archived)
		assert.Empty(t, archived)
		assert.Equal(t, []string{listsPanes}, r.commands())
	})
}

func TestListRunningNeverStartsPane(t *testing.T) {
	t.Parallel()

	t.Run("not installed", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		l := r.launcher()
		l.Dirs = []string{t.TempDir()}

		_, err := l.ListRunning(t.Context())
		require.ErrorIs(t, err, ErrNotInstalled)
		assert.Empty(t, r.run.Calls())
	})

	t.Run("too old", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		require.NoError(t, os.RemoveAll(filepath.Join(r.apps, "Pane.app")))
		install(t, r.apps, plist("2.4.220"))

		_, err := r.tidy()
		require.ErrorIs(t, err, ErrTooOld)
		assert.Empty(t, r.run.Calls())
	})

	t.Run("never started", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		require.NoError(t, os.Remove(shimPath(r.home)))

		_, err := r.tidy()
		require.ErrorIs(t, err, ErrNeverStarted)
		assert.Empty(t, r.run.Calls())
	})

	t.Run("quit", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.running = false

		archived, err := r.tidy()
		require.ErrorIs(t, err, ErrNotRunning)
		assert.Empty(t, archived)
		assert.Equal(t, []string{listsPanes}, r.commands(), "asked once, and never opened")
	})
}

func TestArchiveAtLeavesAPanePaneRefusesToArchive(t *testing.T) {
	t.Parallel()

	for code, recording := range map[string]string{
		"agent-busy":   "panes-archive-ok",
		"unsent-input": "panes-archive-unsent-input",
	} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()

			r := newPaneRig(t)
			r.answer(listsPanes, "panes-list-two")
			r.answer(archives, recording)

			archived, err := r.tidy()

			refused, ok := errors.AsType[RefusedError](err)
			require.True(t, ok, "%v", err)
			assert.Equal(t, code, refused.Code)
			assert.Equal(t, code == "agent-busy", errors.Is(err, ErrAgentBusy), "an agent still busy, and only that")
			assert.Contains(t, err.Error(), paneA, "it names the pane it left")
			assert.Empty(t, archived)
			assert.Equal(t, []string{listsPanes, archives}, r.commands(), "asked once, never forced")
		})
	}

	t.Run("not answering", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer(listsPanes, "panes-list-two")
		r.raw(archives, `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"x"}}`, 1)

		archived, err := r.tidy()
		require.ErrorIs(t, err, ErrNotResponding)
		assert.Empty(t, archived)
	})
}
