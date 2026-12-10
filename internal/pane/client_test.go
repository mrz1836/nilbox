package pane

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/testutil"
)

const (
	paneA  = "6d74cb82-0fcc-4963-ad1a-8a7442564ed5"
	panelA = "2da09cb1-5ae2-4e5e-8c26-d1baaa94c5c2"
	holder = "a2ba4914-dab4-4353-b379-b67392bbccdb"

	// worktrees is the folder the recordings' worktrees are in.
	worktrees = "/tmp/example/." + brand.Slug + "/worktrees/example-repo"
)

// recorded replays a P0 fixture through a fake runpane, and holds the client to the argv the
// fixture recorded when check is true. The fake runs as a real child process.
func recorded(t *testing.T, fixture string, check bool) Client {
	t.Helper()

	file := filepath.Join("testdata", fixture+".json")
	run := testutil.LoadFakeRun(t, file)

	if check {
		body, err := os.ReadFile(file) //nolint:gosec // a fixture the test names
		require.NoError(t, err)

		var rec struct {
			Argv []string `json:"argv"`
		}

		require.NoError(t, json.Unmarshal(body, &rec))

		run.WantArgs = rec.Argv[1:]
	}

	path, env := testutil.FakeTool(t, "runpane", run)

	return Client{Run: NewRunner([]string{env}), Shim: path}
}

// answering is a client whose runpane answers every call with stdout and the exit, in
// process, and the runner that recorded the calls.
func answering(stdout string, exit int) (Client, *testutil.Runner) {
	r := &testutil.Runner{Stdout: stdout}
	if exit != 0 {
		r.Err = exitError(exit)
	}

	return Client{Run: r, Shim: "/shim/runpane"}, r
}

// shimArgv returns the shim's own argv (its path, its words, and --json) when argv runs it,
// through env after the client's changes to its environment, and false for any other
// program the client runs (open, dscl, ps).
func shimArgv(argv []string) ([]string, bool) {
	if len(argv) < 4 || argv[0] != envProgram || argv[1] == "-i" {
		return nil, false
	}

	i := slices.Index(argv, trackOff)
	if i < 1 || argv[i-1] != telemetryOff || i+1 >= len(argv) {
		return nil, false
	}

	return argv[i+1:], true
}

// isOpen reports whether argv runs open, through env with a scrubbed environment.
func isOpen(argv []string) bool {
	return len(argv) > 1 && argv[0] == envProgram && argv[1] == "-i"
}

// shimCall returns the shim's own argv within argv, which must run it.
func shimCall(t *testing.T, argv []string) []string {
	t.Helper()

	call, ok := shimArgv(argv)
	require.True(t, ok, "%v runs the shim through env", argv)

	return call
}

// shimCalls returns each call's shim argv.
func shimCalls(t *testing.T, calls [][]string) [][]string {
	t.Helper()

	out := make([][]string, 0, len(calls))
	for _, argv := range calls {
		out = append(out, shimCall(t, argv))
	}

	return out
}

var errKilled = errors.New("signal: killed")

// jsonFlag ends every call's argv.
const jsonFlag = "--json"

// exitError is the error a run that exited with code gives.
type exitError int

func (e exitError) Error() string { return "exit status" }
func (e exitError) ExitCode() int { return int(e) }

func TestReposReadsTheList(t *testing.T) {
	t.Parallel()

	c := recorded(t, "repos-list", true)

	got, err := c.Repos(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Repo{
		{ID: 1, Name: "other-repo", Path: "/tmp/example/other-repo"},
		{ID: 2, Name: "example-repo", Path: "/tmp/example/example-repo"},
	}, got, "unknown fields are ignored")
}

func TestReposNeverReturnsNil(t *testing.T) {
	t.Parallel()

	c, _ := answering(`{"ok":true,"repos":[]}`, 0)

	got, err := c.Repos(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestAddRepo(t *testing.T) {
	t.Parallel()

	for fixture, created := range map[string]bool{"repos-add-ok": true, "repos-add-again": false} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()

			c := recorded(t, fixture, true)

			repo, got, err := c.AddRepo(t.Context(), "/tmp/example/example-repo")
			require.NoError(t, err)
			assert.Equal(t, Repo{ID: 2, Name: "example-repo", Path: "/tmp/example/example-repo"}, repo)
			assert.Equal(t, created, got)
		})
	}
}

func TestPanes(t *testing.T) {
	t.Parallel()

	c := recorded(t, "panes-list-two", true)

	got, err := c.Panes(t.Context(), 2)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, PaneInfo{
		ID: "509e7129-01db-4ce9-bd06-bc7226bf81d0", Name: "example-repo main", Status: "running",
		WorktreePath: "/tmp/example/example-repo", RepoID: 2, Ownership: "external",
	}, got[0])
	assert.Equal(t, paneA, got[1].ID)
}

func TestPanesOfEveryRepositoryAndPaused(t *testing.T) {
	t.Parallel()

	c, r := answering(`{"ok":true,"panes":[{"id":"p1","name":"n","paused":true,"status":"paused","ownership":"pane"}]}`, 0)

	got, err := c.Panes(t.Context(), 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"/shim/runpane", "panes", "list", jsonFlag}, shimCall(t, r.Calls()[0]), "no --repo for 0")
	assert.True(t, got[0].Paused)

	c, _ = answering(`{"ok":true,"repo":{},"panes":[]}`, 0)
	got, err = c.Panes(t.Context(), 7)
	require.NoError(t, err)
	assert.NotNil(t, got)
}

func TestPanesRefusesAnIDOfTheWrongShape(t *testing.T) {
	t.Parallel()

	c, _ := answering(`{"ok":true,"panes":[{"id":"../etc"}]}`, 0)

	_, err := c.Panes(t.Context(), 0)
	require.ErrorIs(t, err, ErrUnreadable)
}

func TestAdopt(t *testing.T) {
	t.Parallel()

	c := recorded(t, "panes-adopt-launch-ok", true)

	got, err := c.Adopt(t.Context(), AdoptRequest{
		RepoID: 2, Path: worktrees + "/pr-1", Name: "example-repo #1",
		ToolCommand: "cd ~ && '/tmp/example/launch/c1.sh'", Agent: agent.Claude, Title: "Claude · Spike",
		Folder: brand.Name, Focus: true,
	})
	require.NoError(t, err)
	assert.Equal(t, Opened{PaneID: paneA, PanelID: panelA}, got)
}

func TestAdoptTheMainCheckoutWithoutFocus(t *testing.T) {
	t.Parallel()

	c := recorded(t, "panes-adopt-main-checkout", true)

	got, err := c.Adopt(t.Context(), AdoptRequest{
		RepoID: 2, Path: "/tmp/example/example-repo", Name: "example-repo main",
		ToolCommand: "cd ~ && '/tmp/example/launch/x1.sh'", Agent: agent.Codex, Title: "Codex · Spike", Folder: brand.Name,
	})
	require.NoError(t, err)
	assert.Equal(t, "509e7129-01db-4ce9-bd06-bc7226bf81d0", got.PaneID)
}

func TestAdoptHeldByAnArchivedPane(t *testing.T) {
	t.Parallel()

	c := recorded(t, "panes-adopt-archived-holder", true)

	_, err := c.Adopt(t.Context(), AdoptRequest{
		RepoID: 2, Path: worktrees + "/pr-2", Name: "example-repo #2",
		ToolCommand: "cd ~ && true", Agent: agent.Claude, Title: "Claude · Again", Folder: brand.Name,
	})

	held, ok := errors.AsType[HeldError](err)
	require.True(t, ok, "the item names the error though the top says only ok:false")
	assert.Equal(t, holder, held.PaneID)

	refused, ok := errors.AsType[RefusedError](err)
	require.True(t, ok, "a held folder is a refusal too")
	assert.Equal(t, "ERR_RUNPANE_PANE_CREATE_FAILED", refused.Code)
}

func TestAdoptHeldMessages(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		message string
		id      string
	}{
		"an ID": {
			`Could not create Pane "x": Worktree path is already registered by pane "x" (` + holder + `). No Pane was created.`, holder,
		},
		"a name with parentheses": {
			`Worktree path is already registered by pane "fix (urgent)" (` + holder + `). No Pane was created.`, holder,
		},
		"no ID":            {`Worktree path is already registered by another pane. No Pane was created.`, ""},
		"an ID of a shape": {`Worktree path is already registered by pane "x" (not an id!). No Pane was created.`, ""},
		"an empty ID":      {`Worktree path is already registered by pane "x" (). No Pane was created.`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			body, err := json.Marshal(map[string]any{
				"ok": false,
				"items": []any{map[string]any{
					"ok": false, "error": map[string]any{"code": "ERR_RUNPANE_PANE_CREATE_FAILED", "message": tc.message},
				}},
			})
			require.NoError(t, err)

			c, _ := answering(string(body), 1)

			_, err = c.Adopt(t.Context(), AdoptRequest{RepoID: 1, Path: "/p", Name: "n"})

			held, ok := errors.AsType[HeldError](err)
			require.True(t, ok)
			assert.Equal(t, tc.id, held.PaneID)
		})
	}
}

func TestAdoptRefusedForOtherReasons(t *testing.T) {
	t.Parallel()

	c := recorded(t, "error-adopt-not-a-worktree", false)

	_, err := c.Adopt(t.Context(), AdoptRequest{RepoID: 2, Path: "/tmp/example/notwt", Name: "x"})

	_, isHeld := errors.AsType[HeldError](err)
	assert.False(t, isHeld)

	refused, ok := errors.AsType[RefusedError](err)
	require.True(t, ok)
	assert.Contains(t, refused.Message, "not a git worktree")
}

func TestAdoptRefusesIDsOfTheWrongShapeAndEmptyAnswers(t *testing.T) {
	t.Parallel()

	for name, stdout := range map[string]string{
		"pane":     `{"ok":true,"items":[{"ok":true,"paneId":"a b","panelId":"c"}]}`,
		"panel":    `{"ok":true,"items":[{"ok":true,"paneId":"a","panelId":"../c"}]}`,
		"none":     `{"ok":true,"items":[]}`,
		"no ID":    `{"ok":true,"items":[{"ok":true}]}`,
		"no ok":    `{"items":[{"ok":true,"paneId":"a","panelId":"b"}]}`,
		"no cause": `{"ok":false,"items":[{"ok":true,"paneId":"a","panelId":"b"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c, _ := answering(stdout, 0)

			_, err := c.Adopt(t.Context(), AdoptRequest{RepoID: 1, Path: "/p", Name: "n"})
			require.ErrorIs(t, err, ErrUnreadable)
		})
	}
}

func TestAddTab(t *testing.T) {
	t.Parallel()

	c := recorded(t, "panels-create-shell", true)

	got, err := c.AddTab(t.Context(), TabRequest{
		PaneID: paneA, ToolCommand: "cd -- '" + worktrees + "/pr-1'", Title: "Shell", Focus: true,
	})
	require.NoError(t, err)
	assert.Equal(t, Opened{PaneID: paneA, PanelID: "9dec90bb-de26-4515-9b1d-8fcb817af17c"}, got)
}

func TestAddTabRefusesBadIDs(t *testing.T) {
	t.Parallel()

	c, r := answering(`{"ok":true,"paneId":"p","panelId":"bad id"}`, 0)

	_, err := c.AddTab(t.Context(), TabRequest{PaneID: "p"})
	require.ErrorIs(t, err, ErrUnreadable, "a tab ID read of the wrong shape")

	_, err = c.AddTab(t.Context(), TabRequest{PaneID: "--pane"})
	require.ErrorIs(t, err, ErrBadID)
	assert.Len(t, r.Calls(), 1, "a pane ID of the wrong shape runs nothing")
}

func TestAgentFlagIsForTheKnownAgentsAlone(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		agent agent.ID
		flag  []string
	}{
		{agent.Claude, []string{"--agent", "claude"}},
		{agent.Codex, []string{"--agent", "codex"}},
		{agent.Inherit, nil},
		{agent.ID("other"), nil},
	} {
		c, r := answering(`{"ok":true,"paneId":"p","panelId":"q","items":[{"ok":true,"paneId":"p","panelId":"q"}]}`, 0)

		_, err := c.AddTab(t.Context(), TabRequest{PaneID: "p", ToolCommand: "x", Agent: tc.agent, Title: "T", Focus: true})
		require.NoError(t, err)

		_, err = c.Adopt(t.Context(), AdoptRequest{RepoID: 1, Path: "/p", Name: "n", ToolCommand: "x", Agent: tc.agent})
		require.NoError(t, err)

		calls := r.Calls()
		for _, argv := range calls {
			if tc.flag == nil {
				assert.NotContains(t, argv, "--agent")
			} else {
				assert.Subset(t, argv, tc.flag)
			}
		}
	}
}

func TestEveryCallsArgv(t *testing.T) {
	t.Parallel()

	c, r := answering(`{"ok":true,"paneId":"p","panelId":"q","repos":[{"id":3,"name":"clone","path":"/clone"}],"panes":[],"repo":{"id":3,"name":"clone","path":"/clone"},"created":true,"items":[{"ok":true,"paneId":"p","panelId":"q"}]}`, 0)
	ctx := t.Context()
	shim := "/shim/runpane"

	_, err := c.Repos(ctx)
	require.NoError(t, err)
	_, _, err = c.AddRepo(ctx, "/clone")
	require.NoError(t, err)
	_, err = c.Panes(ctx, 3)
	require.NoError(t, err)
	_, err = c.Adopt(ctx, AdoptRequest{RepoID: 3, Path: "/wt", Name: "n", ToolCommand: "cmd", Agent: agent.Claude, Title: "T", Folder: "F", Focus: true})
	require.NoError(t, err)
	_, err = c.Adopt(ctx, AdoptRequest{RepoID: 3, Path: "/wt", Name: "n", ToolCommand: "cmd"})
	require.NoError(t, err)
	_, err = c.AddTab(ctx, TabRequest{PaneID: "p", ToolCommand: "cmd", Agent: agent.Codex, Title: "T"})
	require.NoError(t, err)
	require.NoError(t, c.Restore(ctx, "p"))
	require.NoError(t, c.OpenPage(ctx, "p", "https://github.com/example/example/pull/1"))
	require.NoError(t, c.Archive(ctx, "p"))
	require.NoError(t, c.FocusTab(ctx, "p", "q"))
	require.NoError(t, c.FocusTab(ctx, "p", ""))

	assert.Equal(t, [][]string{
		{shim, "repos", "list", jsonFlag},
		{shim, "repos", "add", "--path", "/clone", yesFlag, jsonFlag},
		{shim, "panes", "list", "--repo", "3", jsonFlag},
		{
			shim, "panes", "adopt", "--repo", "3", "--path", "/wt", "--name", "n", "--tool-command", "cmd", "--agent", "claude",
			"--title", "T", "--folder", "F", "--no-pinned", "--launch", "--focus", "--source", "user", "--yes", jsonFlag,
		},
		{
			shim, "panes", "adopt", "--repo", "3", "--path", "/wt", "--name", "n", "--tool-command", "cmd",
			"--no-pinned", "--launch", "--no-focus", "--source", "user", "--yes", jsonFlag,
		},
		{
			shim, "panels", "create", "--pane", "p", "--tool-command", "cmd", "--agent", "codex", "--title", "T",
			"--no-focus", "--source", "user", "--yes", jsonFlag,
		},
		{shim, "panes", "restore", "--pane", "p", "--yes", jsonFlag},
		{
			shim, "panels", "open", "--pane", "p", "--url", "https://github.com/example/example/pull/1",
			"--tab", "--no-focus", "--source", "user", "--yes", jsonFlag,
		},
		{shim, "panes", "archive", "--pane", "p", "--source", "user", "--yes", jsonFlag},
		{shim, "panes", "focus", "--pane", "p", "--panel", "q", "--source", "user", "--yes", jsonFlag},
		{shim, "panes", "focus", "--pane", "p", "--source", "user", "--yes", jsonFlag},
	}, shimCalls(t, r.Calls()))
}

func TestWritesRefuseBadIDsWithoutRunning(t *testing.T) {
	t.Parallel()

	c, r := answering(`{"ok":true}`, 0)
	ctx := t.Context()

	require.ErrorIs(t, c.Restore(ctx, "-x"), ErrBadID)
	require.ErrorIs(t, c.OpenPage(ctx, "a b", "https://example.com"), ErrBadID)
	require.ErrorIs(t, c.Archive(ctx, ""), ErrBadID)
	require.ErrorIs(t, c.FocusTab(ctx, "p", "bad id"), ErrBadID)
	require.ErrorIs(t, c.FocusTab(ctx, "bad id", "q"), ErrBadID)
	assert.Empty(t, r.Calls())
}

func TestRestore(t *testing.T) {
	t.Parallel()

	require.NoError(t, recorded(t, "panes-restore-ok", true).Restore(t.Context(), holder))
}

func TestRestoreOfAPaneThatIsNotArchived(t *testing.T) {
	t.Parallel()

	err := recorded(t, "error-restore-not-archived", true).Restore(t.Context(), paneA)

	refused, ok := errors.AsType[RefusedError](err)
	require.True(t, ok)
	assert.Empty(t, refused.Code, "Pane gives this refusal no code")
	assert.Equal(t, "Session not found or already active", refused.Message)
}

func TestOpenPage(t *testing.T) {
	t.Parallel()

	c := recorded(t, "panels-open-url-first", true)

	require.NoError(t, c.OpenPage(t.Context(), paneA, "https://github.com/example/example/pull/1"))
}

func TestArchive(t *testing.T) {
	t.Parallel()

	require.NoError(t, recorded(t, "panes-archive-worktree-kept", true).Archive(t.Context(), holder))
}

func TestArchiveBlockedKeepsItsCode(t *testing.T) {
	t.Parallel()

	err := recorded(t, "panes-archive-ok", true).Archive(t.Context(), holder)

	refused, ok := errors.AsType[RefusedError](err)
	require.True(t, ok)
	assert.Equal(t, "agent-busy", refused.Code)
	assert.Contains(t, refused.Message, "mid-turn")
}

func TestFocusTab(t *testing.T) {
	t.Parallel()

	require.NoError(t, recorded(t, "panes-focus-ok", true).FocusTab(t.Context(), paneA, panelA))
}

func TestFocusOfAnArchivedPaneIsRefused(t *testing.T) {
	t.Parallel()

	err := recorded(t, "panes-focus-archived", false).FocusTab(t.Context(), "444b3e82-10b2-4365-8578-66fa2c6f793d", "a0f19757-7794-4b13-93ca-aa6c1e35b3cc")

	refused, ok := errors.AsType[RefusedError](err)
	require.True(t, ok)
	assert.Equal(t, "ERR_DAEMON_REQUEST_FAILED", refused.Code)
}

func TestErrorsOfTheCLI(t *testing.T) {
	t.Parallel()

	t.Run("a quit Pane, with either of its two messages", func(t *testing.T) {
		t.Parallel()

		_, err := recorded(t, "repos-list-pane-quit", true).Repos(t.Context())
		require.ErrorIs(t, err, ErrNotRunning)

		_, err = recorded(t, "panes-list-pane-not-running", true).Panes(t.Context(), 0)
		require.ErrorIs(t, err, ErrNotRunning)
	})

	t.Run("the code the plan expected", func(t *testing.T) {
		t.Parallel()

		c, _ := answering(`{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_CONNECT_FAILED","message":"m"}}`, 1)

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrNotRunning)
	})

	t.Run("ENOENT that is not the daemon's socket is a refusal", func(t *testing.T) {
		t.Parallel()

		c, _ := answering(`{"ok":false,"error":{"code":"ENOENT","message":"no such file"}}`, 1)

		_, err := c.Repos(t.Context())
		require.NotErrorIs(t, err, ErrNotRunning)

		_, ok := errors.AsType[RefusedError](err)
		assert.True(t, ok)
	})

	for _, code := range []string{"ERR_RUNPANE_DAEMON_TIMEOUT", "ERR_RUNPANE_DAEMON_CLOSED"} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()

			c, _ := answering(`{"ok":false,"error":{"code":"`+code+`","message":"m"}}`, 1)

			err := c.Archive(t.Context(), "p")
			require.ErrorIs(t, err, ErrNotResponding)
		})
	}

	t.Run("a result Pane could not read", func(t *testing.T) {
		t.Parallel()

		c, _ := answering(`{"ok":false,"error":{"code":"ERR_RUNPANE_RESULT_UNREADABLE","message":"m"}}`, 1)

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrUnreadable)
	})

	t.Run("refusals keep their codes", func(t *testing.T) {
		t.Parallel()

		for fixture, code := range map[string]string{
			"error-unknown-repo": "ERR_RUNPANE_REPO_NOT_FOUND",
			"error-bad-flag":     "ERR_RUNPANE_FAILED",
		} {
			_, err := recorded(t, fixture, false).Panes(t.Context(), 0)

			refused, ok := errors.AsType[RefusedError](err)
			require.True(t, ok, fixture)
			assert.Equal(t, code, refused.Code)
		}

		err := recorded(t, "error-unknown-pane", true).Archive(t.Context(), "00000000-0000-0000-0000-000000000000")

		refused, ok := errors.AsType[RefusedError](err)
		require.True(t, ok)
		assert.Equal(t, "ERR_RUNPANE_PANE_NOT_FOUND", refused.Code)
		assert.NotContains(t, refused.Error(), "\n")
	})

	t.Run("the shim says Pane is gone", func(t *testing.T) {
		t.Parallel()

		path, env := testutil.FakeTool(t, "runpane", testutil.FakeRun{Stderr: "runpane: Pane is missing\n", Exit: 127})
		c := Client{Run: execpath.Exec{Env: []string{env}}, Shim: path}

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrNotInstalled)
	})

	t.Run("the shim can't be started", func(t *testing.T) {
		t.Parallel()

		c := Client{Run: execpath.Exec{}, Shim: filepath.Join(t.TempDir(), "runpane")}

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrNotInstalled)
	})

	t.Run("a run killed by a signal reads as no answer", func(t *testing.T) {
		t.Parallel()

		c := Client{Run: &testutil.Runner{Err: errKilled}, Shim: "/shim"}

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrNotResponding)
	})

	t.Run("unreadable output", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			stdout string
			exit   int
		}{
			"not JSON":                    {"Welcome", 0},
			"empty":                       {"", 0},
			"no ok":                       {`{"repos":[]}`, 0},
			"a failure with no JSON":      {"boom", 1},
			"ok false and no explanation": {`{"ok":false}`, 1},
			"the wrong shape":             {`{"ok":true,"repos":"many"}`, 0},
		} {
			c, _ := answering(tc.stdout, tc.exit)

			_, err := c.Repos(t.Context())
			require.ErrorIs(t, err, ErrUnreadable, name)
		}
	})

	t.Run("an answer of ok after a non-zero exit is believed", func(t *testing.T) {
		t.Parallel()

		c, _ := answering(`{"ok":true,"repos":[]}`, 1)

		_, err := c.Repos(t.Context())
		require.NoError(t, err)
	})
}

func TestOutputOverTheCapIsRefused(t *testing.T) {
	t.Parallel()

	path, env := testutil.FakeTool(t, "runpane", testutil.LoadFakeRun(t, filepath.Join("testdata", "panes-list-two.json")))
	c := Client{Run: execpath.Exec{Env: []string{env}, Limit: 100}, Shim: path}

	_, err := c.Panes(t.Context(), 2)
	require.ErrorIs(t, err, ErrUnreadable)

	c = Client{Run: &testutil.Runner{Stdout: `{"ok":true,"pad":"` + strings.Repeat("x", OutputLimit) + `"}`}, Shim: "/shim"}

	_, err = c.Repos(t.Context())
	require.ErrorIs(t, err, ErrUnreadable, "a runner with no cap of its own is held to the cap too")
}

func TestNewRunnerRunsInTheGivenEnvironmentAndCapsOutput(t *testing.T) {
	t.Parallel()

	r := NewRunner([]string{"A=1", "PANE_PANEL_ID=x"})

	assert.Equal(t, []string{"A=1", "PANE_PANEL_ID=x"}, r.Env, "the client changes the shim's environment itself")
	assert.Equal(t, OutputLimit, r.Limit)
}

// blocking is a runner that answers nothing until its context ends.
func blocking() *testutil.Runner {
	return &testutil.Runner{Script: func(ctx context.Context, _ []string) ([]byte, []byte, error) {
		<-ctx.Done()

		return nil, nil, ctx.Err()
	}}
}

func TestAReadGivesUpAtFifteenSecondsAndAWriteAtSixty(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		c := Client{Run: blocking(), Shim: "/shim"}

		start := time.Now()
		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrNotResponding)
		assert.Equal(t, 15*time.Second, time.Since(start))

		start = time.Now()
		_, err = c.Adopt(t.Context(), AdoptRequest{RepoID: 1, Path: "/p", Name: "n"})
		require.ErrorIs(t, err, ErrNotResponding, "unconfirmed: Pane may still finish")
		assert.Equal(t, 60*time.Second, time.Since(start))

		start = time.Now()
		_, err = c.AddTab(t.Context(), TabRequest{PaneID: "p"})
		require.ErrorIs(t, err, ErrNotResponding)
		assert.Equal(t, 60*time.Second, time.Since(start))

		c.ReadTimeout, c.WriteTimeout = time.Second, 2*time.Second

		start = time.Now()
		_, err = c.Panes(t.Context(), 0)
		require.ErrorIs(t, err, ErrNotResponding)
		assert.Equal(t, time.Second, time.Since(start))

		start = time.Now()

		require.ErrorIs(t, c.Archive(t.Context(), "p"), ErrNotResponding)
		assert.Equal(t, 2*time.Second, time.Since(start))
	})
}

func TestACancelledCallIsNotATimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		c := Client{Run: blocking(), Shim: "/shim"}

		go func() {
			time.Sleep(time.Second)
			cancel()
		}()

		_, err := c.Repos(ctx)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, ErrNotResponding)
	})
}

func TestReposAndAddRepoRefuseARepositoryTheyCannotUse(t *testing.T) {
	t.Parallel()

	for name, repo := range map[string]string{
		"no ID":        `{"name":"n","path":"/p"}`,
		"ID 0":         `{"id":0,"name":"n","path":"/p"}`,
		"negative ID":  `{"id":-1,"name":"n","path":"/p"}`,
		"no path":      `{"id":1,"name":"n"}`,
		"empty path":   `{"id":1,"name":"n","path":""}`,
		"an empty one": `{}`,
	} {
		c, _ := answering(`{"ok":true,"repos":[{"id":2,"path":"/ok"},`+repo+`]}`, 0)

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrUnreadable, name)

		c, _ = answering(`{"ok":true,"created":true,"repo":`+repo+`}`, 0)

		_, _, err = c.AddRepo(t.Context(), "/p")
		require.ErrorIs(t, err, ErrUnreadable, name)
	}

	c, _ := answering(`{"ok":true,"created":true}`, 0)

	_, _, err := c.AddRepo(t.Context(), "/p")
	require.ErrorIs(t, err, ErrUnreadable, "no repo at all")

	c, _ = answering(`{"ok":true,"repos":[{"id":1,"path":"/p"}],"repo":{"id":1,"path":"/p"}}`, 0)

	got, err := c.Repos(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Repo{{ID: 1, Path: "/p"}}, got, "a name is not required")
}

func TestARefusalWithNoMessageNamesItsReason(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Pane refused: the agent in that pane is still finishing", RefusedError{Code: "agent-busy"}.Error())
	assert.Equal(t, "Pane refused: a tab in that pane has input that was not sent", RefusedError{Code: "unsent-input"}.Error())
	assert.Equal(t, "Pane refused: ERR_X", RefusedError{Code: "ERR_X"}.Error())
	assert.Equal(t, "Pane refused: no reason given", RefusedError{}.Error())
	assert.Equal(t, "Pane refused: words", RefusedError{Code: "agent-busy", Message: "words"}.Error())
}

func TestTheSentinelsSayWhatToDo(t *testing.T) {
	t.Parallel()

	for err, hint := range map[error]string{
		ErrNeverStarted:  "open Pane once",
		ErrNotRunning:    "open Pane",
		ErrNotResponding: "quit and reopen Pane",
		ErrUnreadable:    "update Pane",
		ErrDidNotStart:   "open Pane yourself",
		ErrTooOld:        "update Pane",
	} {
		assert.Contains(t, err.Error(), hint)
	}

	assert.Contains(t, TooOldError{Have: "2.0.0"}.Error(), "update Pane")
}
