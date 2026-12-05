package launchdefaults_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// Values the copy and restore tests set.
const (
	opusModel   = "opus"
	exampleRepo = "example-repo"
)

// keptPath returns where a test's copy of the launch defaults goes.
func keptPath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "launch-defaults.json")
}

// keeping returns a Service over the harness's stores that keeps its copy at path.
func (h *harness) keeping(path string, logs *testutil.Logs) *launchdefaults.Service {
	cfg := launchdefaults.Config{
		Store: h.store, Profiles: h.known, Prompts: h.library, File: launchdefaults.NewFile(path, "v1.2.3", nil),
	}

	if logs != nil {
		cfg.Logger = logs.Logger()
	}

	return launchdefaults.NewService(cfg)
}

// load reads the copy at path.
func load(t *testing.T, path string) []launchdefaults.Kept {
	t.Helper()

	kept, err := launchdefaults.NewFile(path, "", nil).Load()
	require.NoError(t, err)

	return kept
}

// restoredID finds a restored prompt by its nickname alone, as promptID does, whatever UUID
// a default names it by.
func (h *harness) restoredID(_, nickname string) (int64, bool) {
	return h.promptID(nickname)
}

// nicknames finds the starters by nickname.
func (h *harness) promptID(nickname string) (int64, bool) {
	switch nickname {
	case "Review":
		return h.review, true
	case "Work on it":
		return h.work, true
	default:
		return 0, false
	}
}

func TestEveryChangeRewritesTheCopy(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	path := keptPath(t)
	svc := h.keeping(path, nil)
	on := true

	_, err := svc.Save(t.Context(), launchdefaults.Input{
		Owner: acme, Agent: agent.Codex, Profiles: map[agent.ID]string{agent.Claude: "work", agent.Codex: profileAlt},
		PRPromptID: &h.review, IssuePromptID: &h.work, Models: claude(opusModel), Effort: "xhigh",
		Worktree: &on, ExtraFlags: map[agent.ID]string{agent.Claude: "--verbose", agent.Codex: "--search"},
	})
	require.NoError(t, err)

	uuids := h.uuids(t)
	assert.Equal(t, []launchdefaults.Kept{{
		Owner: acme, Agent: agent.Codex, Profiles: map[agent.ID]string{agent.Claude: "work", agent.Codex: profileAlt},
		PRPrompt: "Review", IssuePrompt: "Work on it",
		PromptUUIDs: map[string]string{"pr": uuids["Review"], "issue": uuids["Work on it"]},
		Models:      claude(opusModel), Effort: "xhigh", Worktree: &on,
		ExtraArgs: map[agent.ID][]string{agent.Claude: {"--verbose"}, agent.Codex: {"--search"}},
	}}, load(t, path), "prompts are named by nickname, and by UUID beside it")

	_, err = svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, Models: claude("sonnet")})
	require.NoError(t, err)
	assert.Len(t, load(t, path), 2)

	_, err = svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo})
	require.NoError(t, err)
	assert.Len(t, load(t, path), 1, "saving nothing removes the repository's defaults")

	require.NoError(t, svc.Remove(t.Context(), acme, ""))
	assert.Empty(t, load(t, path))
}

func TestACopyThatCannotBeWrittenIsLoggedNotFailed(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	blocked := filepath.Join(t.TempDir(), "launch-defaults.json")
	require.NoError(t, os.Mkdir(blocked, appdata.PrivateDirPerm))
	require.NoError(t, os.WriteFile(filepath.Join(blocked, "inside"), nil, appdata.PrivateFilePerm))

	var logs testutil.Logs

	_, err := h.keeping(blocked, &logs).Save(t.Context(), launchdefaults.Input{Owner: acme, Models: claude(opusModel)})
	require.NoError(t, err, "the defaults are stored even when their copy cannot be written")
	assert.Contains(t, logs.String(), "could not save the copy of the launch defaults")
}

func TestARefusedChangeLeavesTheCopy(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	path := keptPath(t)

	_, err := h.keeping(path, nil).Save(t.Context(), launchdefaults.Input{Owner: acme, Models: claude("-x")})
	require.ErrorIs(t, err, launchdefaults.ErrInvalidDefaults)
	assert.NoFileExists(t, path)

	require.ErrorIs(t, h.keeping(path, nil).Remove(t.Context(), acme, ""), launchdefaults.ErrNotFound)
	assert.NoFileExists(t, path)
}

func TestLoadRefusesWhatIsNotACopy(t *testing.T) {
	t.Parallel()

	path := keptPath(t)
	file := launchdefaults.NewFile(path, "", nil)

	_, err := file.Load()
	require.ErrorIs(t, err, os.ErrNotExist)

	for text, want := range map[string]error{
		"{ not json":                                                                                  launchdefaults.ErrNotKept,
		`{"format": "other", "version": 1}`:                                                           launchdefaults.ErrNotKept,
		`{"format": "` + launchdefaults.KeptFormat + `"}`:                                             launchdefaults.ErrNotKept,
		`{"format": "` + launchdefaults.KeptFormat + `", "version": 3}`:                               launchdefaults.ErrNewerKept,
		`{"format": "` + launchdefaults.KeptFormat + `", "version": 1, "x":1}`:                        nil,
		`{"format": "` + launchdefaults.KeptFormat + `", "version": 2, "x":1}`:                        nil,
		`{"format": "` + launchdefaults.KeptFormat + `", "version": 2, "defaults": [{"models": []}]}`: launchdefaults.ErrNotKept,
	} {
		testutil.WriteFile(t, path, text)

		got, loadErr := file.Load()
		if want == nil {
			require.NoError(t, loadErr, text)
			assert.NotNil(t, got, "the list is never nil")

			continue
		}

		require.ErrorIs(t, loadErr, want, text)
	}
}

func TestRestoreMatchesPromptsByNickname(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	n, err := launchdefaults.Restore(t.Context(), h.store, []launchdefaults.Kept{
		{Owner: acme, Profiles: claude("gone"), PRPrompt: "Review", IssuePrompt: "Renamed away", PlanMode: new(false)},
		{
			Owner: acme, Name: exampleRepo, Effort: "huge", Agent: "example-agent",
			Models:    map[agent.ID]string{agent.Claude: "sonnet", agent.Codex: "-bad", "example-agent": "x"},
			Profiles:  map[agent.ID]string{"example-agent": "x", agent.Codex: profileAlt},
			ExtraArgs: map[agent.ID][]string{agent.Claude: {"--print"}, agent.Codex: {"--search"}, "example-agent": {"--x"}},
		},
		{Owner: "other-org", IssuePrompt: "Renamed away"},
		{Owner: "not an org!", Models: claude(opusModel)},
		{Owner: acme, Name: "../escape", Models: claude(opusModel)},
	}, h.restoredID)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 2)

	org := all[0]
	assert.Equal(t, acme, org.Owner)
	require.NotNil(t, org.PRPromptID)
	assert.Equal(t, h.review, *org.PRPromptID)
	assert.Nil(t, org.IssuePromptID, "a prompt no longer there inherits")
	assert.Equal(t, claude("gone"), org.Profiles, "a profile is kept by name, for when it is back")
	require.NotNil(t, org.PlanMode)
	assert.False(t, *org.PlanMode)

	repo := all[1]
	assert.Equal(t, claude("sonnet"), repo.Models, "a setting this build refuses is left out")
	assert.Empty(t, repo.Effort)
	assert.Empty(t, repo.Agent)
	assert.Equal(t, map[agent.ID]string{agent.Codex: profileAlt}, repo.Profiles, "only an agent this build knows")
	assert.Equal(t, map[agent.ID][]string{agent.Codex: {"--search"}}, repo.ExtraArgs)
}

func TestRestoreLeavesLaunchDefaultsThatExist(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	_, err := h.svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Models: claude(opusModel)})
	require.NoError(t, err)

	n, err := launchdefaults.Restore(t.Context(), h.store, []launchdefaults.Kept{{Owner: "other-org", Models: claude("sonnet")}}, h.restoredID)
	require.NoError(t, err)
	assert.Zero(t, n)

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestRestoreIsAllOrNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	_, err := h.db.ExecContext(t.Context(), `CREATE TRIGGER refuse_second BEFORE INSERT ON launch_defaults
WHEN NEW.owner = 'second-org' BEGIN SELECT RAISE(ABORT, 'refused by the test'); END`)
	require.NoError(t, err)

	_, err = launchdefaults.Restore(t.Context(), h.store, []launchdefaults.Kept{
		{Owner: acme, Models: claude(opusModel)}, {Owner: "second-org", Models: claude(opusModel)},
	}, h.restoredID)
	require.ErrorContains(t, err, "restore the launch defaults")

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, all)
}

func TestReadSnapshotReadsAnOlderSchema(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "older.db")

	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)

	for _, stmt := range []string{
		// Launch defaults before the coding tool could be chosen, and with no extra flags.
		`CREATE TABLE launch_defaults (owner TEXT, name TEXT, profile TEXT, pr_prompt_id INTEGER, issue_prompt_id INTEGER,
			model TEXT, effort TEXT, plan_mode INTEGER, worktree INTEGER)`,
		`INSERT INTO launch_defaults VALUES ('acme-org', '', 'work', 4, NULL, 'opus', 'xhigh', NULL, 1)`,
	} {
		_, err = raw.ExecContext(t.Context(), stmt)
		require.NoError(t, err, stmt)
	}

	require.NoError(t, raw.Close())

	got, err := launchdefaults.ReadSnapshot(t.Context(), path, func(id int64) (string, string) {
		if id == 4 {
			return "Review", ""
		}

		return "", ""
	})
	require.NoError(t, err)

	assert.Equal(t, []launchdefaults.Kept{{
		Owner: acme, Profiles: claude("work"), PRPrompt: "Review", Models: claude(opusModel), Effort: "xhigh",
		Worktree: new(true), ExtraArgs: map[agent.ID][]string{},
	}}, got, "an older backup's settings were Claude's, and its situations, which it had no columns for, inherit")

	_, err = launchdefaults.ReadSnapshot(t.Context(), filepath.Join(t.TempDir(), "missing.db"), nil)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLoadReadsAVersionOneCopy(t *testing.T) {
	t.Parallel()

	path := keptPath(t)
	testutil.WriteFile(t, path, `{"format": "`+launchdefaults.KeptFormat+`", "version": 1, "defaults": [
		{"owner": "acme-org", "name": "", "agent": "claude", "profile": "work", "prPrompt": "Review", "issuePrompt": "",
		 "model": "opus", "effort": "high", "planMode": null, "worktree": true, "extraArgs": ["--verbose"]},
		{"owner": "acme-org", "name": "example-repo", "agent": "", "profile": "", "model": "", "extraArgs": null}
	]}`)

	assert.Equal(t, []launchdefaults.Kept{
		{
			Owner: acme, Agent: agent.Claude, Profiles: claude("work"), PRPrompt: "Review", Models: claude(opusModel),
			Effort: "high", Worktree: new(true), ExtraArgs: map[agent.ID][]string{agent.Claude: {"--verbose"}},
		},
		{
			Owner: acme, Name: exampleRepo, Profiles: map[agent.ID]string{}, Models: map[agent.ID]string{},
			ExtraArgs: map[agent.ID][]string{},
		},
	}, load(t, path), "a version 1 copy's profile, model, and flags were Claude's")
}

func TestReadSnapshotReadsThePerAgentSchema(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	ids := h.ids(t)

	_, err := h.svc.Save(t.Context(), launchdefaults.Input{
		Owner: acme, Agent: agent.Codex, Profiles: map[agent.ID]string{agent.Codex: profileAlt}, PRPromptID: &h.review,
		ChecksPromptID: new(ids["Fix checks"]), ReviewPromptID: new(ids["Review & fix"]), RereviewPromptID: new(ids["Re-review"]),
		Models: map[agent.ID]string{agent.Codex: "gpt-6-sol"}, ExtraFlags: map[agent.ID]string{agent.Codex: "--search"},
	})
	require.NoError(t, err)

	backup := filepath.Join(t.TempDir(), "backup.db")
	_, err = h.db.ExecContext(t.Context(), "VACUUM INTO ?", backup)
	require.NoError(t, err)

	uuids := h.uuids(t)

	got, err := launchdefaults.ReadSnapshot(t.Context(), backup, func(id int64) (string, string) {
		for nickname, known := range ids {
			if known == id {
				return nickname, uuids[nickname]
			}
		}

		return "", ""
	})
	require.NoError(t, err)
	assert.Equal(t, []launchdefaults.Kept{{
		Owner: acme, Agent: agent.Codex, Profiles: map[agent.ID]string{agent.Codex: profileAlt}, PRPrompt: "Review",
		ChecksPrompt: "Fix checks", ReviewPrompt: "Review & fix", RereviewPrompt: "Re-review",
		PromptUUIDs: map[string]string{
			"pr": uuids["Review"], "checks": uuids["Fix checks"], "review": uuids["Review & fix"], "rereview": uuids["Re-review"],
		},
		Models: map[agent.ID]string{agent.Codex: "gpt-6-sol"}, ExtraArgs: map[agent.ID][]string{agent.Codex: {"--search"}},
	}}, got)
}

// ids returns the ID of each prompt in the harness's library, by nickname.
func (h *harness) ids(t *testing.T) map[string]int64 {
	t.Helper()

	all, err := h.library.All(t.Context())
	require.NoError(t, err)

	out := map[string]int64{}
	for _, p := range all {
		out[p.Nickname] = p.ID
	}

	return out
}

// uuids returns the UUID of each prompt in the harness's library, by nickname.
func (h *harness) uuids(t *testing.T) map[string]string {
	t.Helper()

	all, err := h.library.All(t.Context())
	require.NoError(t, err)

	out := map[string]string{}
	for _, p := range all {
		out[p.Nickname] = p.UUID
	}

	return out
}

// finder finds a prompt in ids by nickname alone, as a restore from before UUIDs does.
func finder(ids map[string]int64) launchdefaults.PromptMatcher {
	return func(_, nickname string) (int64, bool) {
		id, ok := ids[nickname]

		return id, ok
	}
}

// situationIDs returns d's default prompt for each situation, in the settings' order.
func situationIDs(d launchdefaults.Defaults) []*int64 {
	return []*int64{d.ChecksPromptID, d.ConflictsPromptID, d.ChangesPromptID, d.ReviewPromptID, d.RereviewPromptID}
}

func TestTheCopyKeepsTheSituationsPrompts(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	path := keptPath(t)
	ids := h.ids(t)
	svc := h.keeping(path, nil)

	_, err := svc.Save(t.Context(), launchdefaults.Input{
		Owner: acme, ChecksPromptID: new(ids["Fix checks"]), ConflictsPromptID: new(ids["Resolve conflicts"]),
		ChangesPromptID: new(ids["Address review"]), ReviewPromptID: new(ids["Review & fix"]), RereviewPromptID: new(ids["Re-review"]),
	})
	require.NoError(t, err)
	_, err = svc.Save(t.Context(), launchdefaults.Input{Owner: acme, Name: exampleRepo, PRPromptID: &h.review})
	require.NoError(t, err)

	kept := load(t, path)
	uuids := h.uuids(t)
	assert.Equal(t, []launchdefaults.Kept{
		{
			Owner: acme, ChecksPrompt: "Fix checks", ConflictsPrompt: "Resolve conflicts", ChangesPrompt: "Address review",
			ReviewPrompt: "Review & fix", RereviewPrompt: "Re-review", Profiles: map[agent.ID]string{},
			Models: map[agent.ID]string{}, ExtraArgs: map[agent.ID][]string{},
			PromptUUIDs: map[string]string{
				"checks": uuids["Fix checks"], "conflicts": uuids["Resolve conflicts"], "changes": uuids["Address review"],
				"review": uuids["Review & fix"], "rereview": uuids["Re-review"],
			},
		},
		{
			Owner: acme, Name: exampleRepo, PRPrompt: "Review", Profiles: map[agent.ID]string{},
			Models: map[agent.ID]string{}, ExtraArgs: map[agent.ID][]string{},
			PromptUUIDs: map[string]string{"pr": uuids["Review"]},
		},
	}, kept, "each situation's prompt is named by nickname, and by UUID beside it")

	data, err := os.ReadFile(path) //nolint:gosec // a file the test wrote
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(data), `"checksPrompt"`), "a row that inherits leaves them out")

	// Brought back into a database that lost them, each names its prompt there.
	other := newHarness(t)
	there := other.ids(t)

	n, err := launchdefaults.Restore(t.Context(), other.store, kept, finder(there))
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	all, err := other.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, []*int64{
		new(there["Fix checks"]), new(there["Resolve conflicts"]), new(there["Address review"]), new(there["Review & fix"]),
		new(there["Re-review"]),
	}, situationIDs(all[0]))
	assert.Equal(t, []*int64{nil, nil, nil, nil, nil}, situationIDs(all[1]))
}

func TestAnOlderCopyWithoutTheSituationsPromptsInherits(t *testing.T) {
	t.Parallel()

	path := keptPath(t)
	testutil.WriteFile(t, path, `{"format": "`+launchdefaults.KeptFormat+`", "version": 2, "defaults": [
		{"owner": "acme-org", "name": "", "agent": "", "profiles": {}, "prPrompt": "Review", "issuePrompt": "",
		 "models": {}, "effort": "", "planMode": null, "worktree": null, "extraArgs": {}}
	]}`)

	kept := load(t, path)
	assert.Equal(t, []launchdefaults.Kept{{
		Owner: acme, PRPrompt: "Review", Profiles: map[agent.ID]string{}, Models: map[agent.ID]string{},
		ExtraArgs: map[agent.ID][]string{},
	}}, kept)

	h := newHarness(t)

	_, err := launchdefaults.Restore(t.Context(), h.store, kept, h.restoredID)
	require.NoError(t, err)

	all, err := h.svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, &h.review, all[0].PRPromptID)
	assert.Equal(t, []*int64{nil, nil, nil, nil, nil}, situationIDs(all[0]), "each situation inherits")
}
