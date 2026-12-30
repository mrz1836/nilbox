package launcher

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/fence"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// fakeHost is a terminal that hosts launches: it records each launch it is handed and
// answers as told, and its plain Open is refused as Pane's is.
type fakeHost struct {
	mu       sync.Mutex
	id       terminal.ID
	launches []terminal.Launch
	opened   terminal.Opened
	err      error

	// tabs are the tabs it was asked to bring forward (Focus).
	tabs []terminal.Tab

	// during, when set, runs while the host opens the launch.
	during func()
}

func (h *fakeHost) ID() terminal.ID { return h.id }

func (*fakeHost) Open(context.Context, string) error { return terminal.ErrHostNeedsLaunch }

func (*fakeHost) Unset() []string { return []string{"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} }

func (*fakeHost) Command(script string) string { return "host " + script }

func (h *fakeHost) OpenLaunch(_ context.Context, l terminal.Launch) (terminal.Opened, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.launches = append(h.launches, l)

	if h.during != nil {
		h.during()
	}

	return h.opened, h.err
}

// Focus records the tab it was asked to bring forward.
func (h *fakeHost) Focus(_ context.Context, tab terminal.Tab) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.tabs = append(h.tabs, tab)

	return nil
}

func (h *fakeHost) all() []terminal.Launch {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]terminal.Launch(nil), h.launches...)
}

// shown returns the tabs it was asked to bring forward so far.
func (h *fakeHost) shown() []terminal.Tab {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]terminal.Tab(nil), h.tabs...)
}

// fakeRefs answers the newest ref of a folder, by folder, and records what it was asked.
type fakeRefs struct {
	refs  map[string]string
	asked [][2]string
	err   error
}

func (f *fakeRefs) NewestTerminalRef(_ context.Context, dir, term string) (string, error) {
	f.asked = append(f.asked, [2]string{dir, term})

	return f.refs[dir], f.err
}

// withPaneHost registers a host under terminal.Pane beside the harness's fakes, chooses it,
// and returns it.
func withPaneHost(t *testing.T, h *launchHarness) *fakeHost {
	t.Helper()

	host := &fakeHost{id: terminal.Pane}
	h.cfg.Registry = terminal.NewRegistry(h.iterm, h.terminal, host)

	require.NoError(t, testutil.ErrOf(h.settings.SetTerminal(t.Context(), terminal.Pane)))

	return host
}

func TestAHostsPlanUnsetsTheCommitterAndOthersDoNot(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)

	plain, err := h.service().Preview(t.Context(), LaunchRequest{ItemID: h.trustedPR})
	require.NoError(t, err)
	assert.NotContains(t, plain.Env, "unset GIT_COMMITTER_NAME")
	assert.NotContains(t, plain.Env, "unset GIT_COMMITTER_EMAIL")

	_ = withPaneHost(t, h)

	got, err := h.service().Preview(t.Context(), LaunchRequest{ItemID: h.trustedPR})
	require.NoError(t, err)
	assert.Equal(t, terminal.Pane, got.Terminal)
	assert.Contains(t, got.Env, "unset GIT_COMMITTER_NAME", "the Preview lists them as unset lines")
	assert.Contains(t, got.Env, "unset GIT_COMMITTER_EMAIL")
	assert.Equal(t, 1, strings.Count(strings.Join(got.Env, "\n"), "unset GIT_COMMITTER_NAME"), "once")
}

func TestAHostsScriptHasTheGuardAndOthersDoNot(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)

	_, plain := h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	assert.NotContains(t, plain, ".ran")
	assert.NotContains(t, plain, "unset GIT_COMMITTER_NAME")

	_ = withPaneHost(t, h)
	h.cfg.NewID = func() string { return takenOverID }

	res, script := h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	base := strings.TrimSuffix(res.ScriptPath, ".command")

	assert.Contains(t, script, "if ! (set -C; : > '"+base+".ran') 2>/dev/null; then printf '%s\\n' "+
		"'example-repo #7: this session was started by "+brand.Name+" and has ended.")
	assert.Contains(t, script, `if [ "$(/bin/date +%s)" -gt `)
	assert.Contains(t, script, "This launch from "+brand.Name+" didn'\\''t start in time")
	assert.Contains(t, script, "\nunset GIT_COMMITTER_NAME\nunset GIT_COMMITTER_EMAIL\n")
	assert.Less(t, strings.Index(script, ".ran"), strings.Index(script, "cd -- "), "the guard comes before the cd")
}

func TestARepositorysLaunchGuardNamesNoNumber(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	_ = withPaneHost(t, h)

	_, script, _ := h.launchRepo(t, h.repoRequest(t))

	assert.Contains(t, script, "example-repo · Upgrade dependencies: this launch from "+brand.Name+" has ended. "+
		"Launch it again from "+brand.Name+" to start a new one.")
	assert.NotContains(t, script, "Resume")
	assert.NotContains(t, script, "example-repo #")
}

func TestAHostsTabTitleNamesTheAgentAndThePrompt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		nickname string
		title    string
		resumed  bool
		want     string
	}{
		{name: "a launch, by the prompt's nickname", nickname: "Review", title: "Review a pull request", want: "Claude · Review"},
		{name: "a launch with no nickname, by the prompt's name", title: "Review a pull request", want: "Claude · Review a pull request"},
		{name: "a launch with neither, by the agent alone", want: "Claude"},
		{name: "a resume", nickname: "Review", title: "Review a pull request", resumed: true, want: "Claude · Resume"},
		{name: "a resume of a prompt with neither", resumed: true, want: "Claude · Resume"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := planned{res: Resolution{
				Agent:  agent.Agent{ID: agent.Claude, Name: "Claude"},
				Prompt: PromptChoice{Nickname: tt.nickname, Name: tt.title},
			}}

			assert.Equal(t, tt.want, p.tabTitle(tt.resumed))
		})
	}
}

func TestStartOpensTheLaunchInAHostForAnItem(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)

	res, _ := h.launch(t, LaunchRequest{ItemID: h.trustedPR})

	launches := host.all()
	require.Len(t, launches, 1)

	l := launches[0]
	assert.Equal(t, res.ScriptPath, l.Script)
	assert.Equal(t, worktreeOf(WorktreeRequest{Clone: h.clone, Kind: item.KindPR, Number: 7}), l.Dir)
	assert.Equal(t, h.clone, l.Clone)
	assert.Equal(t, string(agent.Claude), l.Agent)
	assert.Equal(t, exampleRepo+" #7", l.Pane)
	assert.Equal(t, "Claude · Review", l.Tab)
	assert.True(t, l.Focus)
	assert.Empty(t, l.Known)
	assert.Empty(t, l.Page, "off unless asked")
	assert.Empty(t, h.iterm.opened, "no script is opened in another terminal")
	assert.Equal(t, terminal.Pane, res.Terminal)
}

func TestStartOpensAnIssuesAndAClonesLaunchesWithTheirNames(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)

	_, _ = h.launch(t, LaunchRequest{ItemID: h.issue, Worktree: new(false)})

	launches := host.all()
	require.Len(t, launches, 1)
	assert.Equal(t, exampleRepo, launches[0].Pane, "a launch in the clone is named by the repository")
	assert.Equal(t, h.clone, launches[0].Dir)
}

func TestStartOpensAResumeAndATakeOverInTheHost(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	first := h.ledger.all()[0]

	h.ledger.resumable = map[string]ResumableSession{testSessionID: {
		ID: first.ID, AgentSessionID: first.AgentSessionID, Agent: agent.Claude, Profile: profiles.DefaultName,
		ItemID: h.trustedPR, Dir: first.Dir, Worktree: first.Worktree,
	}}
	h.cfg.NewID = func() string { return takenOverID }

	res, err := h.service().Resume(t.Context(), ResumeRequest{SessionID: testSessionID})
	require.NoError(t, err)
	assert.Contains(t, scriptOf(t, res), ".ran", "a resume's script has the guard too")

	launches := host.all()
	require.Len(t, launches, 2)
	assert.Equal(t, res.ScriptPath, launches[1].Script)
	assert.Equal(t, first.Dir, launches[1].Dir)
	assert.Equal(t, exampleRepo+" #7", launches[1].Pane)
	assert.Equal(t, "Claude · Resume", launches[1].Tab)
	assert.True(t, launches[1].Focus)

	takes, _ := h.backgroundRun(t, h.trustedPR, fence.EditTest)
	taken, err := h.service().TakeOver(t.Context(), TakeOverRequest{SessionID: testSessionID})
	require.NoError(t, err)
	assert.Equal(t, []int64{42}, takes.runs())

	launches = host.all()
	require.Len(t, launches, 4, "launch, resume, the run's launch, and the take over")

	took := launches[3]
	assert.Equal(t, taken.ScriptPath, took.Script)
	assert.Equal(t, first.Dir, took.Dir, "in the run's worktree")
	assert.Equal(t, h.clone, took.Clone)
	assert.Equal(t, exampleRepo+" #7", took.Pane)
	assert.Equal(t, "Claude · Resume", took.Tab)
	assert.True(t, took.Focus, "a take over is asked for")
	assert.Equal(t, exampleRepo, took.Repo)
	assert.Contains(t, scriptOf(t, taken), ".ran", "its script has the guard too")
}

func TestAClonesLaunchIsNamedByTheRepositoryAlone(t *testing.T) {
	t.Parallel()

	var row launchItemRow

	res := Resolution{Prompt: PromptChoice{Name: "Upgrade deps"}}
	row.Name, row.Kind, row.Number, row.Title = exampleRepo, item.KindPR, 7, "CI failed on main"
	clone := planned{row: row, res: res}
	assert.Equal(t, exampleRepo, clone.paneName(), "an item's launch in the clone")

	row.Kind, row.Number = "", 0
	clone = planned{row: row, res: res}
	assert.Equal(t, exampleRepo, clone.paneName(), "a repository's launch with its worktree off")
	assert.Equal(t, exampleRepo+" · Upgrade deps", clone.subjectName(), "the guard's words still name the launch")

	clone.worktree = &Worktree{}
	assert.Equal(t, exampleRepo+" · Upgrade deps", clone.paneName(), "in its own worktree it is named by its prompt, never what it fixes")

	row.Kind, row.Number = item.KindPR, 7
	assert.Equal(t, exampleRepo+" #7", planned{row: row, worktree: &Worktree{}}.paneName())
}

func TestNoPageForAnItemWhoseAddressIsNotGitHubs(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	require.NoError(t, testutil.ErrOf(h.settings.SetPaneShowsItem(t.Context(), true)))

	odd := storedItem(exampleRepo, item.KindPR, 31, "OWNER", false)
	odd.URL = "https://example.com/acme-org/" + exampleRepo + "/pull/31"

	_, _ = h.launch(t, LaunchRequest{ItemID: h.store(t, odd)[0]})

	launches := host.all()
	require.Len(t, launches, 1)
	assert.Empty(t, launches[0].Page, "an address outside https://github.com/ is never handed to the host")
}

func TestStartOpensARepositorysLaunchInTheHost(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)

	res, _, _ := h.launchRepo(t, h.repoRequest(t))

	launches := host.all()
	require.Len(t, launches, 1)
	assert.Equal(t, res.ScriptPath, launches[0].Script)
	assert.Equal(t, h.taskWorktree(res.Worktree), launches[0].Dir)
	assert.Equal(t, exampleRepo+" · Upgrade dependencies", launches[0].Pane)
	assert.Empty(t, launches[0].Page, "a repository's launch never has a page")
}

func TestARoutinesLaunchNeverTakesFocus(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)

	_, _ = h.launch(t, routineOf(LaunchRequest{ItemID: h.trustedPR}))
	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR})

	launches := host.all()
	require.Len(t, launches, 2)
	assert.False(t, launches[0].Focus, "a routine's launch")
	assert.True(t, launches[1].Focus, "a click's")
}

func TestKnownIsTheFoldersNewestRefOrNone(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	dir := worktreeOf(WorktreeRequest{Clone: h.clone, Kind: item.KindPR, Number: 7})
	refs := &fakeRefs{refs: map[string]string{dir: "pane-1/tab-9"}}
	h.cfg.Refs = refs

	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	_, _ = h.launch(t, LaunchRequest{ItemID: h.issue})

	launches := host.all()
	require.Len(t, launches, 2)
	assert.Equal(t, "pane-1/tab-9", launches[0].Known)
	assert.Empty(t, launches[1].Known, "none for a folder with no ref")
	assert.Equal(t, [2]string{dir, "pane"}, refs.asked[0], "asked of the folder, in the host's terminal")

	refs.err = assert.AnError
	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	assert.Empty(t, host.all()[2].Known, "a failed read only costs finding the pane")
}

func TestPageIsSetOnlyWithTheSettingOnAndOnlyForAnItem(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)

	require.NoError(t, testutil.ErrOf(h.settings.SetPaneShowsItem(t.Context(), true)))

	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	_, _ = h.launch(t, LaunchRequest{ItemID: h.issue})
	h.launchRepo(t, h.repoRequest(t))

	launches := host.all()
	require.Len(t, launches, 3)
	assert.Equal(t, itemURL(t, h, h.trustedPR), launches[0].Page, "the item's own address")
	assert.Equal(t, itemURL(t, h, h.issue), launches[1].Page)
	assert.True(t, strings.HasPrefix(launches[0].Page, "https://github.com/"))
	assert.Empty(t, launches[2].Page, "never for a repository's launch")
}

// itemURL is the stored address of the item with id.
func itemURL(t *testing.T, h *launchHarness, id int64) string {
	t.Helper()

	rows, err := h.service().loadItems(t.Context(), []int64{id})
	require.NoError(t, err)
	require.Len(t, rows, 1)

	return rows[0].URL
}

func TestTheLedgerRecordsTheHostTheRefAndBothNotices(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	host.opened = terminal.Opened{Ref: "pane-1/tab-2", Notice: "Added the repository.", Unconfirmed: true}
	h.maker.notice = "Couldn't fetch origin/main."

	res, _ := h.launch(t, LaunchRequest{ItemID: h.trustedPR})

	started := h.ledger.all()
	require.Len(t, started, 1)
	assert.Equal(t, "pane", started[0].Terminal)
	assert.Equal(t, "pane-1/tab-2", started[0].TerminalRef)
	assert.Equal(t, "Couldn't fetch origin/main. Added the repository.", started[0].Notice, "neither notice is lost")
	assert.Equal(t, started[0].Notice, res.Notice)
}

func TestTheLedgerRecordsUntilWhenAHostsScriptCanStartItsAgent(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)

	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR})
	require.Len(t, h.ledger.all(), 1)
	assert.True(t, h.ledger.all()[0].StartBy.IsZero(), "a terminal that runs the script at once has no deadline")

	host := withPaneHost(t, h)
	host.opened = terminal.Opened{Unconfirmed: true}

	_, script := h.launch(t, LaunchRequest{ItemID: h.trustedPR})

	started := h.ledger.all()
	require.Len(t, started, 2)

	deadline := regexp.MustCompile(`-gt ([0-9]+) \]`).FindStringSubmatch(script)
	require.NotNil(t, deadline, "the script carries its deadline")
	assert.Equal(t, deadline[1], strconv.FormatInt(started[1].StartBy.Unix(), 10),
		"the session is recorded with the deadline its script was written with, unconfirmed tab or not")
	assert.Equal(t, terminal.RunOnceDeadline, started[1].StartBy.Sub(started[1].LaunchedAt))
}

func TestALaunchStoppedWhileTheHostOpensItsTabIsStillRecorded(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	host.opened = terminal.Opened{Notice: "Pane didn't confirm the new tab.", Unconfirmed: true}
	host.during = cancel // the window gave up on the launch while the host was opening it

	res, err := h.service().Launch(ctx, LaunchRequest{ItemID: h.trustedPR, Worktree: new(true)})
	require.NoError(t, err)
	assert.Equal(t, "Pane didn't confirm the new tab.", res.Notice)

	started := h.ledger.all()
	require.Len(t, started, 1, "the tab may still open, so its session is followed")
	assert.Equal(t, res.SessionID, started[0].ID)
	assert.Equal(t, "Pane didn't confirm the new tab.", started[0].Notice, "recorded with its notice")

	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()

	require.Len(t, h.sessions.sessions, 1, "the worktree's latest session is recorded too")
	assert.Equal(t, "pr-7", h.sessions.sessions[0].worktree)
	assert.Equal(t, agent.Claude, h.sessions.sessions[0].agent)
}

func TestAHostThatFailsFailsTheLaunchAndRecordsNothing(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	host.err = terminal.ErrTerminalOpen

	_, err := h.service().Launch(t.Context(), LaunchRequest{ItemID: h.trustedPR})
	require.ErrorIs(t, err, terminal.ErrTerminalOpen)
	assert.Empty(t, h.ledger.all())
}
