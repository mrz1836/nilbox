package terminal

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/testutil"
)

const (
	agentRan   = "agent ran\n"
	onceNotice = "example-repo #7: this session was started by " + brand.Name + " and has ended."
	lateNotice = "This launch from " + brand.Name + " didn't start in time, so it was dropped."
)

// onceRig is a launch script with the run-once guard, written the way a launch writes it,
// and the fake agent it execs.
type onceRig struct {
	script string
	work   string
	env    []string
}

// newOnceRig writes a run-once launch script at written, whose agent is a fake that prints
// agentRan, into a folder of its own, with a worktree it changes into.
func newOnceRig(t *testing.T, written time.Time, message string) onceRig {
	t.Helper()

	dir := t.TempDir()
	work := filepath.Join(dir, "worktree")
	require.NoError(t, os.Mkdir(work, 0o700))

	agent, env := testutil.FakeTool(t, "claude", testutil.FakeRun{Stdout: agentRan})

	s := Script{
		Dir: work, Binary: agent, PromptFile: "unused",
		RunOnce: &RunOnce{Message: message, LateMessage: lateNotice},
	}

	files, err := ScriptWriter{Random: fixedRandom()}.WriteWithPrompt(filepath.Join(dir, "launch"), "pr-7", s, "the prompt", written)
	require.NoError(t, err)

	return onceRig{script: files.Script, work: work, env: append(os.Environ(), env)}
}

// run runs the script with sh and returns what it printed.
func (r onceRig) run(t *testing.T) string {
	t.Helper()

	out, err := runSh(t, r.env, r.script)
	require.NoError(t, err)

	return string(out)
}

func (r onceRig) marker() string { return strings.TrimSuffix(r.script, ".command") + RanSuffix }

func TestRunOnceFirstRunReachesTheAgentAndTheSecondOnlySaysSo(t *testing.T) {
	t.Parallel()

	r := newOnceRig(t, time.Now(), onceNotice)

	assert.Equal(t, agentRan, r.run(t), "the first run reaches the agent")
	assert.FileExists(t, r.marker())

	assert.Equal(t, onceNotice+"\n", r.run(t), "the second run says so, exits 0, and starts nothing")
	assert.Equal(t, onceNotice+"\n", r.run(t), "and so does every later one")
}

func TestRunOnceStillAnswersWhenTheWorktreeIsGone(t *testing.T) {
	t.Parallel()

	r := newOnceRig(t, time.Now(), onceNotice)
	assert.Equal(t, agentRan, r.run(t))

	require.NoError(t, os.RemoveAll(r.work))
	assert.Equal(t, onceNotice+"\n", r.run(t), "the guard comes before the cd")
}

func TestRunOnceWithTheWorktreeGoneBeforeTheFirstRunFails(t *testing.T) {
	t.Parallel()

	r := newOnceRig(t, time.Now(), onceNotice)
	require.NoError(t, os.RemoveAll(r.work))

	out, err := runSh(t, r.env, r.script)
	require.Error(t, err, "a refused cd is the script's failure, as without the guard")
	assert.Empty(t, string(out))
}

func TestRunOnceTwoRunsAtOnceReachTheAgentOnce(t *testing.T) {
	t.Parallel()

	r := newOnceRig(t, time.Now(), onceNotice)

	const runs = 12

	outs := make([]string, runs)
	errs := make([]error, runs)

	var wg sync.WaitGroup

	for i := range runs {
		wg.Go(func() {
			out, err := runSh(t, r.env, r.script)

			outs[i], errs[i] = string(out), err
		})
	}

	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}

	agents, notices := 0, 0

	for _, out := range outs {
		switch out {
		case agentRan:
			agents++
		case onceNotice + "\n":
			notices++
		default:
			t.Errorf("unexpected output %q", out)
		}
	}

	assert.Equal(t, 1, agents, "exactly one run reaches the agent")
	assert.Equal(t, runs-1, notices)
}

func TestRunOnceAFirstRunAfterTheDeadlineStartsNothingAndUsesTheScriptUp(t *testing.T) {
	t.Parallel()

	r := newOnceRig(t, time.Now().Add(-RunOnceDeadline-time.Minute), onceNotice)

	assert.Equal(t, lateNotice+"\n", r.run(t), "too late: the late words, and no agent")
	assert.FileExists(t, r.marker(), "a late run uses the script up")
	assert.Equal(t, onceNotice+"\n", r.run(t), "the next run finds the marker first")
}

func TestRunOnceKeepsAMessageWithAnApostropheOnOneLine(t *testing.T) {
	t.Parallel()

	const message = "example-repo · Fix: it's done"

	r := newOnceRig(t, time.Now(), message+"\nrm -rf /")
	assert.Equal(t, agentRan, r.run(t))
	assert.Equal(t, message+" rm -rf /\n", r.run(t), "one line, printed as text, never run")
}

func TestRunOnceSurvivesTypedIntoAnInteractiveShell(t *testing.T) {
	t.Parallel()

	r := newOnceRig(t, time.Now(), onceNotice)
	home := t.TempDir()

	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-i")

	cmd.Env = append(append([]string(nil), r.env...), "HOME="+home)
	cmd.Dir = r.work
	cmd.Stdin = strings.NewReader(PaneCommand(r.script) + "\npwd\nexit\n")

	var stdout bytes.Buffer

	cmd.Stdout = &stdout

	require.NoError(t, cmd.Run())

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	require.Len(t, lines, 2, stdout.String())
	assert.Equal(t, "agent ran", lines[0])

	want, err := filepath.EvalSymlinks(home)
	require.NoError(t, err)

	got, err := filepath.EvalSymlinks(lines[1])
	require.NoError(t, err)
	assert.Equal(t, want, got, "the tab's shell is back in the home folder, not the worktree")
}

func TestRunOnceTheWriterNamesTheMarkerAndSetsTheDeadline(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	once := &RunOnce{Message: "again", LateMessage: "late"}
	s := Script{Dir: "/work/wt", Binary: "/work/bin/claude", PromptFile: "x", RunOnce: once}

	files, err := ScriptWriter{Random: fixedRandom()}.WriteWithPrompt(dir, "pr-7", s, "prompt", writeNow())
	require.NoError(t, err)

	base := filepath.Join(dir, "pr-7-20260314T150926Z-0a0b0c0d")
	assert.Equal(t, base+".command", files.Script)

	want := s
	want.PromptFile = files.Prompt
	want.RunOnce = &RunOnce{Marker: base + RanSuffix, Message: "again", LateMessage: "late", Deadline: writeNow().Add(RunOnceDeadline)}

	got, err := os.ReadFile(files.Script)
	require.NoError(t, err)
	assert.Equal(t, string(POSIXRenderer{}.Render(want)), string(got))
	assert.Empty(t, once.Marker, "the caller's guard is not changed")
	assert.NoFileExists(t, base+RanSuffix, "the script makes the marker, not the writer")

	explicit := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	s.RunOnce = &RunOnce{Message: "again", LateMessage: "late", Deadline: explicit}

	files, err = ScriptWriter{Random: bytes.NewReader([]byte{1, 2, 3, 4})}.WriteWithPrompt(dir, "pr-7", s, "prompt", writeNow())
	require.NoError(t, err)

	got, err = os.ReadFile(files.Script)
	require.NoError(t, err)
	assert.Contains(t, string(got), " -gt "+strconv.FormatInt(explicit.Unix(), 10)+" ]", "a deadline the caller set is kept")
}

func TestRunOnceIsIgnoredByARecordedScript(t *testing.T) {
	t.Parallel()

	s := followedRun()
	s.RunOnce = &RunOnce{Marker: "/data/x.ran", Message: "again", LateMessage: "late"}

	assert.Equal(t, string(POSIXRenderer{}.Render(followedRun())), string(POSIXRenderer{}.Render(s)),
		"a followed run never gets the guard")
}
