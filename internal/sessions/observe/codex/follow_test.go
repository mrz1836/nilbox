package codex

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/sessions"
)

// Rollout lines, as Codex writes them.
const (
	lineMeta      = `{"type":"session_meta","payload":{"id":"` + wordsThread + `","cwd":"/srv/wt/example-repo/pr-12"}}`
	lineStarted   = `{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`
	lineCompleted = `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":" Pushed the fix. "}}`
	lineAborted   = `{"type":"event_msg","payload":{"type":"turn_aborted","turn_id":"t1","reason":"interrupted"}}`
	lineSaid      = `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Running the tests."}]}}`
)

// commandDone is a rollout line saying a command finished, with status and exit code.
func commandDone(command, status string, exit int) string {
	return `{"type":"event_msg","payload":{"type":"item_completed","turn_id":"t1","item":{"type":"CommandExecution",` +
		`"id":"exec-1","command":` + command + `,"status":"` + status + `","exit_code":` + strconv.Itoa(exit) +
		`,"aggregated_output":"done"}}}`
}

// rolloutAt writes lines, each ended, as a rollout file at path.
func rolloutAt(t *testing.T, path string, lines ...string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(joinLines(lines...)), 0o600))
}

// appendTo adds raw text to the file at path.
func appendTo(t *testing.T, path, raw string) {
	t.Helper()

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the test's own temp file
	require.NoError(t, err)

	_, err = f.WriteString(raw)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// joinLines ends each line.
func joinLines(lines ...string) string {
	if len(lines) == 0 {
		return ""
	}

	return strings.Join(lines, "\n") + "\n"
}

// followed follows the rollout file at path once more with f, which it returns.
func followed(t *testing.T, f *rolloutFollow, path string) *rolloutFollow {
	t.Helper()

	f.path = path
	require.NoError(t, f.follow())

	return f
}

func TestFollowReadsTheLatestTurn(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		lines   []string
		state   sessions.State
		detail  string
		message string
	}{
		"no turn yet":       {lines: []string{lineMeta}},
		"a turn under way":  {lines: []string{lineMeta, lineStarted, lineSaid}, state: sessions.StateWorking, message: "Running the tests."},
		"a turn that ended": {lines: []string{lineMeta, lineStarted, lineSaid, lineCompleted}, state: sessions.StateIdle, message: "Pushed the fix."},
		"the next turn": {
			lines: []string{lineMeta, lineStarted, lineCompleted, lineStarted}, state: sessions.StateWorking, message: "Pushed the fix.",
		},
		"a turn stopped": {lines: []string{lineMeta, lineStarted, lineAborted}, state: sessions.StateIdle, detail: Interrupted},
		"the turn_ names": {
			lines: []string{
				lineMeta, `{"type":"event_msg","payload":{"type":"turn_started"}}`,
				`{"type":"event_msg","payload":{"type":"turn_complete","last_agent_message":null}}`,
			},
			state: sessions.StateIdle,
		},
		"an event's words in a command's output": {
			lines: []string{
				lineMeta, lineStarted,
				`{"type":"response_item","payload":{"type":"function_call_output","output":"{\"type\":\"task_complete\"}"}}`,
			},
			state: sessions.StateWorking,
		},
		"lines that are no events": {
			lines: []string{lineMeta, lineStarted, `not json`, `{"type":"response_item","payload":{"type":"task_complete"}}`},
			state: sessions.StateWorking,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "rollout.jsonl")
			rolloutAt(t, path, tc.lines...)

			f := followed(t, &rolloutFollow{}, path)
			assert.Equal(t, tc.state, f.state)
			assert.Equal(t, tc.detail, f.detail)
			assert.Equal(t, tc.message, f.message)
		})
	}
}

func TestFollowReadsOnlyWhatTheFileGained(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	rolloutAt(t, path, lineMeta, lineStarted)

	f := followed(t, &rolloutFollow{}, path)
	assert.Equal(t, sessions.StateWorking, f.state)

	read := f.offset
	followed(t, f, path)
	assert.Equal(t, read, f.offset, "nothing new, nothing read")

	appendTo(t, path, lineCompleted[:20])
	followed(t, f, path)
	assert.Equal(t, sessions.StateWorking, f.state, "a line Codex is still writing waits")
	assert.Equal(t, read, f.offset)

	appendTo(t, path, lineCompleted[20:]+"\n")
	followed(t, f, path)
	assert.Equal(t, sessions.StateIdle, f.state, "and is read whole once it ends")
}

func TestFollowReadsALongFilesEndFirst(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	long := `{"type":"response_item","payload":{"type":"function_call_output","output":"` +
		strings.Repeat("x", followFirstRead) + `"}}`
	rolloutAt(t, path, lineMeta, lineStarted, lineCompleted, long)

	f := followed(t, &rolloutFollow{}, path)
	assert.Empty(t, f.state, "the turn ended before the end read first, inside a line too long to weigh")

	appendTo(t, path, joinLines(lineStarted))
	followed(t, f, path)
	assert.Equal(t, sessions.StateWorking, f.state, "the line after it is read")
}

func TestFollowReadsAReplacedFileAnew(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	rolloutAt(t, path, lineMeta, lineStarted, lineCompleted)

	f := followed(t, &rolloutFollow{}, path)
	assert.Equal(t, sessions.StateIdle, f.state)

	replacement := filepath.Join(dir, "replacement.jsonl")
	rolloutAt(t, replacement, lineMeta, lineStarted)
	require.NoError(t, os.Rename(replacement, path))

	followed(t, f, path)
	assert.Equal(t, sessions.StateWorking, f.state)
	assert.Empty(t, f.message, "nothing of the file it replaced")
}

func TestFollowTellsACommandThatChangedGitHub(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	merge := `["/bin/zsh","-lc","gh pr merge 12 --squash"]`
	rolloutAt(t, path, lineMeta, lineStarted, commandDone(merge, "completed", 0))

	f := followed(t, &rolloutFollow{}, path)
	assert.False(t, f.takeActed(), "the first read's commands ran before the session was followed")

	for name, tc := range map[string]struct {
		line  string
		acted bool
	}{
		"a push":                     {line: commandDone(`["/bin/zsh","-lc","git push origin HEAD"]`, "completed", 0), acted: true},
		"a comment, as a line":       {line: commandDone(`"gh pr comment 12 --body 'Fixed.'"`, "completed", 0), acted: true},
		"a merge that failed":        {line: commandDone(merge, "failed", 1)},
		"a merge that exited badly":  {line: commandDone(merge, "completed", 1)},
		"a read":                     {line: commandDone(`["/bin/zsh","-lc","gh pr view 12"]`, "completed", 0)},
		"a command of another shape": {line: commandDone(`{"argv":["gh","pr","merge"]}`, "completed", 0)},
	} {
		appendTo(t, path, joinLines(tc.line))
		followed(t, f, path)
		assert.Equal(t, tc.acted, f.takeActed(), name)
	}

	assert.False(t, f.takeActed(), "each is told once")
}

func TestFollowLooksForTheFileAgainOnlyEveryRecheck(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root := filepath.Join(home, rolloutsDir)
	now := time.Unix(1794202015, 0)

	f := &rolloutFollow{}
	assert.False(t, f.locate(root, wordsThread, now), "no file yet")

	writeRollout(t, home, lineMeta, lineStarted)
	assert.False(t, f.locate(root, wordsThread, now.Add(time.Second)), "not looked for again so soon")
	assert.True(t, f.locate(root, wordsThread, now.Add(Recheck)))

	f.lost(now.Add(Recheck))
	assert.False(t, f.locate(root, wordsThread, now.Add(Recheck+time.Second)), "a file lost waits as one never found")
	assert.True(t, f.locate(root, wordsThread, now.Add(2*Recheck)))
}
