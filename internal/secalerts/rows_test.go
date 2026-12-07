package secalerts

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/bump"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
)

// The rows' states, worked out from the facts a view reads, one table case per context of
// the plan's 6.4.

// rowNow is the moment the rows are worked out at.
var rowNow = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a fixed test time

// netAlert is a Dependabot alert on example-repo for golang.org/x/net, fixed in 0.31.0.
func netAlert(number int) shownAlert {
	return shownAlert{
		repo: exampleRepo(), kind: KindDependabot,
		row: alertRow{
			number: number, severity: SeverityHigh, group: "GHSA-aaaa-aaaa-aaaa", url: "https://example.test/a",
			fields: fields{Summary: "A flaw in golang.org/x/net", Package: "golang.org/x/net", PatchedVersion: "0.31.0"},
		},
		firstSeenAt: rowNow.Add(-time.Hour),
	}
}

// codeAlertOn is a code scanning alert on example-repo, of CodeQL's go/clear-text-logging.
func codeAlertOn(number int) shownAlert {
	return shownAlert{
		repo: exampleRepo(), kind: KindCodeScanning,
		row: alertRow{
			number: number, severity: SeverityCritical, group: "CodeQL/go/clear-text-logging",
			fields: fields{Tool: "CodeQL", RuleID: "go/clear-text-logging"},
		},
		firstSeenAt: rowNow,
	}
}

// secretOn is a secret scanning alert on example-repo.
func secretOn(number int) shownAlert {
	return shownAlert{
		repo: exampleRepo(), kind: KindSecretScanning,
		row:         alertRow{number: number, severity: SeverityCritical, group: "github_personal_access_token"},
		firstSeenAt: rowNow,
	}
}

// withPull is a with Dependabot's pull request number in state, merged at mergedAt.
func withPull(a shownAlert, number int, state PullState, mergedAt string) shownAlert {
	a.row.pull = &Pull{Number: number, State: state, MergedAt: mergedAt}

	return a
}

// withError is a with Dependabot saying it couldn't open a pull request.
func withError(a shownAlert) shownAlert {
	a.row.depError = &DependabotError{Type: "security_update_not_possible", Title: "No version satisfies it"}

	return a
}

// fixWorktree is the task worktree the fixes' launches made.
const fixWorktree = "/work/example-repo/.worktrees/sec-net"

// fixOf is a fix for a's card, from task branch worktree-sec-net, in fixWorktree.
func fixOf(a shownAlert) fixRow {
	return fixRow{
		id: 1, kind: a.kind, group: a.row.group, repo: a.repo, alertNumber: a.row.number, branch: "worktree-sec-net",
		worktree: fixWorktree,
	}
}

// merged is a fix whose pull request number merged at at.
func (f fixRow) merged(number int, at time.Time) fixRow {
	f.prNumber, f.prState, f.mergedAt = number, PullMerged, &at

	return f
}

// opened is a fix whose pull request number is open.
func (f fixRow) opened(number int) fixRow {
	f.prNumber, f.prState = number, PullOpen

	return f
}

// inboxPull is the inbox's pull request number on example-repo, item id, titled title, from
// branch.
func inboxPull(id int64, number int, title, branch string) InboxPull {
	return InboxPull{
		ItemID: id, Repo: exampleRepo(), Number: number, Title: title, Branch: branch,
		URL: "https://github.com/acme-org/example-repo/pull/" + strconv.Itoa(number),
	}
}

// rowHome is the home folder the rows read a folder written with ~ under.
const rowHome = "/Users/example"

// withWorktree is f in the task worktree dir.
func withWorktree(f fixRow, dir string) fixRow {
	f.worktree = dir

	return f
}

// withPatched is a, its advisory's first patched version version.
func withPatched(a shownAlert, version string) shownAlert {
	a.row.fields.PatchedVersion = version

	return a
}

// withManifest is a, raised on the manifest at path.
func withManifest(a shownAlert, path string) shownAlert {
	a.row.fields.ManifestPath = path

	return a
}

// liveIn is a session running in dir, on item (0 for a repository's launch).
func liveIn(id, dir string, item int64) AgentSession {
	return AgentSession{
		ID: id, Agent: agent.Claude, ItemID: item, Repo: exampleRepo(), Dir: dir, Since: rowNow.Add(-4 * time.Minute),
		Prompt: "Fix security alert", LaunchedAt: rowNow.Add(-15 * time.Minute), CanFocus: true, Active: true,
	}
}

// facts are the facts of a view, as a case gives them.
type factsIn struct {
	fixes    []fixRow
	pulls    []InboxPull
	sessions []AgentSession
	routines map[int64]RoutineOn
	merged   map[pullKey]mergedPull
}

// build is f's facts at rowNow.
func (f factsIn) build() *rowFacts {
	out := noFacts(rowNow)
	out.home = rowHome
	out.fixes, out.sessions = f.fixes, f.sessions
	out.addPulls(f.pulls)

	if f.routines != nil {
		out.routines = f.routines
	}

	if f.merged != nil {
		out.merged = f.merged
	}

	return out
}

// states are the states of contexts, in order.
func states(contexts []Context) []RowState {
	out := make([]RowState, 0, len(contexts))
	for _, c := range contexts {
		out = append(out, c.State)
	}

	return out
}

func TestTheFirstContextThatAppliesSetsTheRowsState(t *testing.T) {
	t.Parallel()

	const worktree = fixWorktree

	tests := []struct {
		name   string
		alerts []shownAlert
		at     place
		facts  factsIn
		state  RowState
		lines  []RowState
		check  func(t *testing.T, row Row)
	}{
		{
			name: "nothing applies: to do", alerts: []shownAlert{netAlert(1)}, state: RowToDo, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, Context{State: RowToDo}, row.Context)
				assert.True(t, row.State.Ticked())
			},
		},
		{
			name: "a fix's session running in its task worktree", alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes:    []fixRow{fixOf(netAlert(1)).opened(7)},
				sessions: []AgentSession{liveIn("s-fix", worktree, 0), liveIn("s-else", "/work/elsewhere", 0)},
			},
			state: RowFixing, lines: []RowState{RowFixOpen},
			check: func(t *testing.T, row Row) {
				t.Helper()
				require.NotNil(t, row.Context.Session)
				assert.Equal(t, "s-fix", row.Context.Session.ID, "the session in the fix's worktree alone")
				assert.Equal(t, agent.Claude, row.Context.Session.Agent)
				assert.Equal(t, "2026-11-28T11:56:00Z", row.Context.Session.Since)
				assert.True(t, row.Context.Session.CanFocus)
				assert.Equal(t, worktree, row.Context.Session.Dir, "what the window's panel shows of it")
				assert.Equal(t, "Fix security alert", row.Context.Session.Prompt)
				assert.Equal(t, "2026-11-28T11:45:00Z", row.Context.Session.LaunchedAt)
				require.NotNil(t, row.Context.Pull)
				assert.Equal(t, 7, row.Context.Pull.Number, "with the pull request it opened")
			},
		},
		{
			name: "a fix's task worktree written with ~ is its session's folder", alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes:    []fixRow{withWorktree(fixOf(netAlert(1)), "~/projects/example-repo/.worktrees/sec-net")},
				sessions: []AgentSession{liveIn("s-fix", rowHome+"/projects/example-repo/.worktrees/sec-net", 0)},
			},
			state: RowFixing, lines: []RowState{},
		},
		{
			name: "a session in ~ form, the fix's folder absolute", alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes:    []fixRow{withWorktree(fixOf(netAlert(1)), rowHome+"/projects/example-repo/.worktrees/sec-net")},
				sessions: []AgentSession{liveIn("s-fix", "~/projects/example-repo/.worktrees/sec-net", 0)},
			},
			state: RowFixing, lines: []RowState{},
		},
		{
			name:   "a fork's pull request from a branch of the task's name is no fix's",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes: []fixRow{fixOf(netAlert(1))},
				pulls: []InboxPull{{
					ItemID: 41, Repo: exampleRepo(), Number: 123, Title: "Fix the flaw", Branch: "worktree-sec-net",
					IsCrossRepository: true,
				}},
			},
			state: RowToDo, lines: []RowState{},
		},
		{
			name:   "a fix's session after its pull request merged is done with the fix",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes:    []fixRow{fixOf(netAlert(1)).merged(7, rowNow.Add(-time.Minute))},
				sessions: []AgentSession{liveIn("s-fix", worktree, 0)},
			},
			state: RowWaiting, lines: []RowState{},
		},
		{
			name: "a session on a related pull request", alerts: []shownAlert{withPull(netAlert(1), 12, PullOpen, "")},
			facts: factsIn{
				pulls:    []InboxPull{inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x")},
				sessions: []AgentSession{liveIn("s-pr", "/work/example-repo", 40)},
			},
			state: RowSession, lines: []RowState{RowDependabotOpen},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, "s-pr", row.Context.Session.ID)
				assert.Equal(t, 12, row.Context.Pull.Number, "on #12")
			},
		},
		{
			name: "an Autopilot routine on a related pull request", alerts: []shownAlert{withPull(netAlert(1), 12, PullOpen, "")},
			facts: factsIn{
				pulls:    []InboxPull{inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x")},
				routines: map[int64]RoutineOn{40: {RoutineID: 3, Routine: "Fix Dependabot", Next: "Fix the checks · when its checks fail"}},
			},
			state: RowRoutine, lines: []RowState{RowDependabotOpen},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, &RoutineContext{ID: 3, Name: "Fix Dependabot", Next: "Fix the checks · when its checks fail"},
					row.Context.Routine)
			},
		},
		{
			name:   "your fix's pull request open, from its branch, its checks and review from the inbox",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes: []fixRow{fixOf(netAlert(1))},
				pulls: []InboxPull{{
					ItemID: 41, Repo: exampleRepo(), Number: 123, Title: "Fix the flaw", Branch: "worktree-sec-net",
					Checks: "PENDING", Review: "REVIEW_REQUIRED",
				}},
			},
			state: RowFixOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, &PullContext{
					Repo: "acme-org/example-repo", Number: 123, URL: "https://github.com/acme-org/example-repo/pull/123",
					State: PullOpen, By: RelatedFix, ItemID: 41, Title: "Fix the flaw", Checks: "PENDING", ChecksState: ChecksRunning,
					Review: "REVIEW_REQUIRED",
				}, row.Context.Pull)
			},
		},
		{
			name:   "Dependabot's pull request open, its checks failing, an auto-merge bot's approval pending",
			alerts: []shownAlert{withPull(netAlert(1), 12, PullOpen, "")},
			facts: factsIn{pulls: []InboxPull{{
				ItemID: 40, Repo: exampleRepo(), Number: 12, Title: "Bump golang.org/x/net from 0.30.0 to 0.31.0",
				Checks: "FAILURE", MergeBot: "auto-merge-bot",
			}}},
			state: RowDependabotOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()

				pull := row.Context.Pull
				assert.True(t, pull.ChecksFailing, "Fix checks on #12 is offered")
				assert.True(t, pull.AutoMergePending)
				assert.Equal(t, "0.31.0", pull.BumpsTo)
				assert.Equal(t, RelatedDependabot, pull.By)
			},
		},
		{
			name: "Dependabot's pull request the inbox doesn't hold", alerts: []shownAlert{withPull(netAlert(1), 12, PullOpen, "")},
			state: RowDependabotOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, &PullContext{
					Repo: "acme-org/example-repo", Number: 12, URL: "https://github.com/acme-org/example-repo/pull/12",
					State: PullOpen, By: RelatedDependabot, ChecksState: ChecksNone,
				}, row.Context.Pull, "its number and its page, no checks known")
			},
		},
		{
			name: "Dependabot's pull request the inbox doesn't hold, its checks as the sweep read them",
			alerts: []shownAlert{func() shownAlert {
				a := withPull(netAlert(1), 12, PullOpen, "")
				a.row.pull.Checks = "PENDING"

				return a
			}()},
			state: RowDependabotOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, ChecksRunning, row.Context.Pull.ChecksState, "#12 · checks running")
				assert.Equal(t, []PullContext{*row.Context.Pull}, row.Pulls)
			},
		},
		{
			name: "the inbox's read of the checks is newer than the sweep's",
			alerts: []shownAlert{func() shownAlert {
				a := withPull(netAlert(1), 12, PullOpen, "")
				a.row.pull.Checks = "PENDING"

				return a
			}()},
			facts: factsIn{pulls: []InboxPull{{ItemID: 40, Repo: exampleRepo(), Number: 12, Checks: "FAILURE"}}},
			state: RowDependabotOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, ChecksFailing, row.Context.Pull.ChecksState)
				assert.True(t, row.Context.Pull.ChecksFailing)
			},
		},
		{
			name:   "your fix's pull request the inbox doesn't hold, its checks and review as the sweep read them",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{fixes: []fixRow{func() fixRow {
				f := fixOf(netAlert(1)).opened(215)
				f.prChecks, f.prReview = "SUCCESS", "APPROVED"

				return f
			}()}},
			state: RowFixOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()

				pull := row.Context.Pull
				assert.Equal(t, 215, pull.Number)
				assert.Equal(t, ChecksPassing, pull.ChecksState)
				assert.Equal(t, "APPROVED", pull.Review)
				assert.Zero(t, pull.ItemID, "on GitHub, not the review sheet, until the inbox holds it")
			},
		},
		{
			name:   "a fix's session at work with its pull request known: fixing, the pull request beside it",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes:    []fixRow{fixOf(netAlert(1))},
				pulls:    []InboxPull{inboxPull(41, 215, "fix(deps): bump golang.org/x/net to 0.31.0", "worktree-sec-net")},
				sessions: []AgentSession{liveIn("s-fix", worktree, 0)},
			},
			state: RowFixing, lines: []RowState{RowFixOpen},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, 215, row.Context.Pull.Number, "the row names #215 while the session runs")
				assert.Equal(t, int64(41), row.Context.Pull.ItemID, "which opens the review sheet")
				assert.Equal(t, 215, row.Lines[0].Pull.Number, "and the drawer lists it")
				require.Len(t, row.Sessions, 1)
				assert.Equal(t, "s-fix", row.Sessions[0].ID)
				require.Len(t, row.Pulls, 1)
				assert.Equal(t, "acme-org/example-repo", row.Pulls[0].Repo)
			},
		},
		{
			name:   "a fix's session gone idle: its pull request, the session riding along",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes: []fixRow{fixOf(netAlert(1))},
				pulls: []InboxPull{inboxPull(41, 215, "fix(deps): bump golang.org/x/net to 0.31.0", "worktree-sec-net")},
				sessions: []AgentSession{func() AgentSession {
					s := liveIn("s-fix", worktree, 0)
					s.Active = false

					return s
				}()},
			},
			state: RowFixOpen, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, 215, row.Context.Pull.Number, "#215 is open")
				require.Len(t, row.Sessions, 1, "the session's tag still shows beside it")
				assert.False(t, row.Sessions[0].Active)
			},
		},
		{
			name:   "a fix's session that ended with no pull request: to do again, the session riding along",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{
				fixes: []fixRow{fixOf(netAlert(1))},
				sessions: []AgentSession{func() AgentSession {
					s := liveIn("s-fix", worktree, 0)
					s.Active, s.Ended = false, true

					return s
				}(), liveIn("s-elsewhere", "/work/elsewhere", 0)},
			},
			state: RowToDo, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				require.Len(t, row.Sessions, 1, "only the fix's own")
				assert.True(t, row.Sessions[0].Ended)
			},
		},
		{
			name:   "an idle session on a related pull request leaves the row to it",
			alerts: []shownAlert{withPull(netAlert(1), 12, PullOpen, "")},
			facts: factsIn{
				pulls: []InboxPull{inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x")},
				sessions: []AgentSession{func() AgentSession {
					s := liveIn("s-pr", "/work/example-repo", 40)
					s.Active = false

					return s
				}()},
			},
			state: RowDependabotOpen, lines: []RowState{},
		},
		{
			name: "another pull request bumps the package past the first patched version", alerts: []shownAlert{netAlert(1)},
			facts: factsIn{pulls: []InboxPull{
				inboxPull(42, 45, "build(deps): bump golang.org/x/net from 0.30.0 to 0.32.0", "renovate/net"),
				inboxPull(43, 46, "Bump golang.org/x/net from 0.29.0 to 0.30.1", "renovate/old"),
				inboxPull(44, 47, "Bump golang.org/x/text from 0.30.0 to 0.40.0", "renovate/text"),
			}},
			state: RowBumped, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, 45, row.Context.Pull.Number, "#45 bumps it to 0.32.0; not one short of it, nor another package")
				assert.Equal(t, "0.32.0", row.Context.Pull.BumpsTo)
			},
		},
		{
			name:   "a bump in another manifest's folder isn't this manifest's",
			alerts: []shownAlert{withManifest(netAlert(1), "tools/go.mod")},
			facts: factsIn{pulls: []InboxPull{
				inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /web", "dependabot/web"),
				inboxPull(43, 46, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /tools/go", "dependabot/deeper"),
			}},
			state: RowToDo, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Empty(t, row.Pulls, "neither /web's nor a folder below tools relates to tools/go.mod")
			},
		},
		{
			name:   "a bump in the manifest's own folder is its, and one that names no folder may be",
			alerts: []shownAlert{withManifest(netAlert(1), "tools/go.mod")},
			facts: factsIn{pulls: []InboxPull{
				inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /tools", "dependabot/tools"),
				inboxPull(43, 46, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /web", "dependabot/web"),
				inboxPull(44, 47, "fix(deps): update module golang.org/x/net to v0.31.0", "renovate/net"),
			}},
			state: RowBumped, lines: []RowState{RowBumped},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, 45, row.Context.Pull.Number)
				assert.Equal(t, 47, row.Lines[0].Pull.Number, "a title naming no folder can't tell, so it relates as ever")
				assert.Len(t, row.Pulls, 2)
			},
		},
		{
			name:   "a bump at the root is a root manifest's",
			alerts: []shownAlert{withManifest(netAlert(1), goMod)},
			facts: factsIn{pulls: []InboxPull{
				inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /", "dependabot/root"),
				inboxPull(43, 46, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /tools", "dependabot/tools"),
			}},
			state: RowBumped, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, 45, row.Context.Pull.Number, "/ is the root; /tools isn't")
			},
		},
		{
			name:   "a bump at the root is no manifest's below it",
			alerts: []shownAlert{withManifest(netAlert(1), "tools/go.mod")},
			facts: factsIn{pulls: []InboxPull{
				inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0 in /", "dependabot/root"),
			}},
			state: RowToDo, lines: []RowState{},
		},
		{
			name:   "a bump to a version semantic versioning can't read counts when it is the patched one, as written",
			alerts: []shownAlert{withPatched(netAlert(1), "0.31")},
			facts: factsIn{pulls: []InboxPull{
				inboxPull(42, 45, "Bump golang.org/x/net from 0.30 to 0.31", "renovate/net"),
				inboxPull(43, 46, "Bump golang.org/x/net from 0.30 to 0.32", "renovate/later"),
			}},
			state: RowBumped, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, 45, row.Context.Pull.Number, "0.32 can't be compared with 0.31, so it counts for nothing")
			},
		},
		{
			name: "Dependabot couldn't", alerts: []shownAlert{withError(netAlert(1))},
			state: RowDependabotFailed, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, "No version satisfies it", row.Context.DependabotError.Title)
				assert.True(t, row.State.Ticked(), "to do, ticked for Fix")
				assert.True(t, row.State.Asks())
			},
		},
		{
			name: "merged, waiting for GitHub", alerts: []shownAlert{withPull(netAlert(1), 12, PullMerged, "2026-11-28T11:50:00Z")},
			state: RowWaiting, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, "2026-11-28T11:50:00Z", row.Context.Pull.MergedAt)
				assert.False(t, row.StillWaiting)
				assert.False(t, row.State.Asks())
			},
		},
		{
			name:   "still waiting a day after the merge",
			alerts: []shownAlert{withPull(netAlert(1), 12, PullMerged, "2026-11-27T11:50:00Z")},
			state:  RowWaiting, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.True(t, row.StillWaiting, "a row still waiting after a day says so")
			},
		},
		{
			name:   "a merge the app saw, before a sweep reads it",
			alerts: []shownAlert{withPull(netAlert(1), 12, PullOpen, "")},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 12): {
				pull:  PullContext{Number: 12, State: PullMerged, MergedAt: mergeTime, By: RelatedDependabot},
				cards: map[string]bool{netAlert(1).cardKey(): true},
			}}},
			state: RowWaiting, lines: []RowState{},
		},
		{
			name:   "a bump that merged and left the inbox still relates, and says so a day on",
			alerts: []shownAlert{netAlert(1)},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull:  PullContext{Number: 45, State: PullMerged, MergedAt: "2026-11-27T11:59:00Z", By: RelatedBump},
				cards: map[string]bool{netAlert(1).cardKey(): true},
			}}},
			state: RowWaiting, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, RelatedBump, row.Context.Pull.By)
				assert.True(t, row.StillWaiting)
			},
		},
		{
			name:   "a bump that merged in another manifest's folder isn't this manifest's",
			alerts: []shownAlert{withManifest(netAlert(1), "tools/go.mod")},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull:  PullContext{Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump},
				cards: map[string]bool{netAlert(1).cardKey(): true}, dir: "/web",
			}}},
			state: RowToDo, lines: []RowState{},
		},
		{
			name: "a card's row, of every manifest there, is to do while a bump merged in one folder leaves another",
			alerts: []shownAlert{
				withManifest(netAlert(1), "tools/go.mod"), withManifest(netAlert(2), "web/go.mod"),
			},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull:  PullContext{Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump},
				cards: map[string]bool{netAlert(1).cardKey(): true}, dir: "/web",
			}}},
			state: RowToDo, lines: []RowState{RowWaiting},
		},
		{
			name: "a card's row waits on a bump merged in the folder of each of its manifests",
			alerts: []shownAlert{
				withManifest(netAlert(1), "web/go.mod"), withManifest(netAlert(2), "web/go.mod"),
			},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull:  PullContext{Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump},
				cards: map[string]bool{netAlert(1).cardKey(): true}, dir: "/web",
			}}},
			state: RowWaiting, lines: []RowState{},
		},
		{
			name: "a merge recorded on the card of an alert that isn't the row's first covers that one alone",
			alerts: []shownAlert{netAlert(1), func() shownAlert {
				a := netAlert(2)
				a.row.group, a.row.fields.Package = "GHSA-bbbb-bbbb-bbbb", "example-lib"

				return a
			}()},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull:  PullContext{Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump},
				cards: map[string]bool{"dependabot:/example-lib": true},
			}}},
			state: RowToDo, lines: []RowState{RowWaiting},
		},
		{
			name: "a bump merged to one advisory's fix of a package's two: to do, the merge beside it",
			alerts: []shownAlert{netAlert(1), func() shownAlert {
				a := netAlert(2)
				a.row.group, a.row.fields.PatchedVersion = "GHSA-bbbb-bbbb-bbbb", laterFixed

				return a
			}()},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull: PullContext{
					Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump, BumpsTo: "0.31.0",
				},
				cards: map[string]bool{netAlert(1).cardKey(): true},
			}}},
			state: RowToDo, lines: []RowState{RowWaiting},
		},
		{
			name: "a bump merged to the furthest fix of a package's two waits for GitHub",
			alerts: []shownAlert{netAlert(1), func() shownAlert {
				a := netAlert(2)
				a.row.group, a.row.fields.PatchedVersion = "GHSA-bbbb-bbbb-bbbb", laterFixed

				return a
			}()},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull: PullContext{
					Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump, BumpsTo: laterFixed,
				},
				cards: map[string]bool{netAlert(1).cardKey(): true},
			}}},
			state: RowWaiting, lines: []RowState{},
		},
		{
			name: "Dependabot's pull request of one advisory of a package's two: to do and counted, it beside it",
			alerts: []shownAlert{withPull(netAlert(1), 30, PullOpen, ""), func() shownAlert {
				a := netAlert(2)
				a.row.group, a.row.fields.PatchedVersion = "GHSA-bbbb-bbbb-bbbb", laterFixed

				return a
			}()},
			state: RowToDo, lines: []RowState{RowDependabotOpen},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.True(t, row.Counts(), "in the badge's mark and the menu bar")
			},
		},
		{
			name: "a bump open to one advisory's fix of a package's two: to do, it beside it",
			alerts: []shownAlert{netAlert(1), func() shownAlert {
				a := netAlert(2)
				a.row.group, a.row.fields.PatchedVersion = "GHSA-bbbb-bbbb-bbbb", laterFixed

				return a
			}()},
			facts: factsIn{pulls: []InboxPull{inboxPull(40, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "renovate/net")}},
			state: RowToDo, lines: []RowState{RowBumped},
		},
		{
			name: "a bump merged short of each advisory's fix waits for none",
			alerts: []shownAlert{func() shownAlert {
				a := netAlert(2)
				a.row.group, a.row.fields.PatchedVersion = "GHSA-bbbb-bbbb-bbbb", laterFixed

				return a
			}()},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull: PullContext{
					Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump, BumpsTo: "0.31.0",
				},
				cards: map[string]bool{netAlert(1).cardKey(): true},
			}}},
			state: RowToDo, lines: []RowState{},
		},
		{
			name:   "a merge waiting comes before Dependabot couldn't, which no longer asks for a fix",
			alerts: []shownAlert{withError(netAlert(1))},
			facts:  factsIn{fixes: []fixRow{fixOf(netAlert(1)).merged(7, rowNow.Add(-time.Minute))}},
			state:  RowWaiting, lines: []RowState{RowDependabotFailed},
		},
		{
			name: "code scanning's fix merged, waiting for the next analysis", alerts: []shownAlert{codeAlertOn(4)},
			facts: factsIn{fixes: []fixRow{fixOf(codeAlertOn(4)).merged(8, rowNow.Add(-time.Minute))}},
			state: RowWaiting, lines: []RowState{},
		},
		{
			name: "a secret's fix merged: resolve it on GitHub", alerts: []shownAlert{secretOn(3)},
			facts: factsIn{fixes: []fixRow{fixOf(secretOn(3)).merged(9, rowNow.Add(-time.Minute))}},
			state: RowResolve, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.True(t, row.State.Asks(), "a secret never closes on a merge: it still asks")
				assert.False(t, row.State.Ticked(), "but is fixed already")
			},
		},
		{
			name: "a secret's fix for another secret", alerts: []shownAlert{secretOn(3)},
			facts: factsIn{fixes: []fixRow{fixOf(secretOn(5)).merged(9, rowNow.Add(-time.Minute))}},
			state: RowToDo, lines: []RowState{},
		},
		{
			name: "snoozed", alerts: []shownAlert{netAlert(1)}, at: placeSnoozed, state: RowSnoozed, lines: []RowState{},
			check: func(t *testing.T, row Row) {
				t.Helper()
				assert.Equal(t, "2026-11-30T12:00:00Z", row.Context.SnoozedUntil)
			},
		},
		{
			name: "snoozed with a fix running", alerts: []shownAlert{netAlert(1)}, at: placeSnoozed,
			facts: factsIn{
				fixes: []fixRow{fixOf(netAlert(1))}, sessions: []AgentSession{liveIn("s-fix", worktree, 0)},
			},
			state: RowFixing, lines: []RowState{RowSnoozed},
		},
		{
			name: "dismissed", alerts: []shownAlert{netAlert(1)}, at: placeDismissed, state: RowDismissed, lines: []RowState{},
		},
		{
			name:   "every context that applies, in order",
			alerts: []shownAlert{withError(withPull(netAlert(1), 12, PullOpen, ""))},
			facts: factsIn{
				fixes: []fixRow{fixOf(netAlert(1)).opened(7)},
				pulls: []InboxPull{
					inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x"),
					inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.1", "renovate/net"),
				},
				sessions: []AgentSession{liveIn("s-fix", worktree, 0), liveIn("s-pr", "/work/example-repo", 40)},
				routines: map[int64]RoutineOn{42: {RoutineID: 3, Routine: "Merge bumps"}},
			},
			state: RowFixing,
			lines: []RowState{RowSession, RowRoutine, RowFixOpen, RowDependabotOpen, RowBumped, RowDependabotFailed},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			until := rowNow.Add(48 * time.Hour)
			p := placing{
				caps: map[capKey]capRow{}, now: rowNow, facts: tt.facts.build(),
				triage: map[triageKey]triageRow{
					{of: TargetCard, key: tt.alerts[0].cardKey()}: {snoozedUntil: &until, held: map[string]bool{
						tt.alerts[0].key(): true,
					}},
				},
				rules: reporules.Rules{},
			}

			row := buildRow(tt.alerts, nil, tt.at, p)

			assert.Equal(t, tt.state, row.State)
			assert.Equal(t, tt.state, row.Context.State, "the context that sets it")
			assert.Equal(t, tt.lines, states(row.Lines), "the rest, for the drawer")

			if tt.check != nil {
				tt.check(t, row)
			}
		})
	}
}

func TestABumpReachesTheManifestsOfItsFolder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		ecosystem, pkg, manifest, folder string
		bumps                            bool
	}{
		{ecosystem: "NPM", pkg: "lodash", manifest: "web/package.json", folder: " in /web", bumps: true},
		{ecosystem: "NPM", pkg: "lodash", manifest: "web/package-lock.json", folder: " in /web", bumps: true},
		{ecosystem: "NPM", pkg: "lodash", manifest: "tools/package.json", folder: " in /web"},
		{ecosystem: "NPM", pkg: "lodash", manifest: "web/sub/package.json", folder: " in /web"},
		{ecosystem: "NPM", pkg: "lodash", manifest: "tools/package.json", folder: "", bumps: true},
		{ecosystem: "GO", pkg: netPackage, manifest: "go.mod", folder: " in /", bumps: true},
		{ecosystem: "GO", pkg: netPackage, manifest: "tools/go.mod", folder: " in /"},
		{ecosystem: "GO", pkg: netPackage, manifest: "tools/go.mod", folder: "", bumps: true},
		{ecosystem: "MAVEN", pkg: "com.example:lib", manifest: "android/gradle/libs.versions.toml", folder: " in /android", bumps: true},
		{ecosystem: "MAVEN", pkg: "com.example:lib", manifest: "android/app/build.gradle", folder: " in /android", bumps: true},
		{ecosystem: "MAVEN", pkg: "com.example:lib", manifest: "server/pom.xml", folder: " in /android"},
		{ecosystem: "NUGET", pkg: "Example.Lib", manifest: "src/App/App.csproj", folder: " in /src", bumps: true},
		{ecosystem: "PIP", pkg: "example-lib", manifest: "backend/requirements/prod.txt", folder: " in /backend", bumps: true},
		{ecosystem: "PIP", pkg: "example-lib", manifest: "backend2/requirements.txt", folder: " in /backend"},
		{ecosystem: "PIP", pkg: "example-lib", manifest: "requirements/prod.txt", folder: " in /", bumps: true},
		{ecosystem: "RUST", pkg: "example-lib", manifest: "crates/core/Cargo.toml", folder: " in /", bumps: true},
		{ecosystem: "ACTIONS", pkg: "actions/checkout", manifest: ".github/workflows/ci.yml", folder: " in /", bumps: true},
		{ecosystem: "RUBYGEMS", pkg: "example-lib", manifest: "app/Gemfile", folder: " in /"},
		{ecosystem: "PIP", pkg: "Example_Lib", manifest: "requirements.txt", folder: " in /", bumps: true},
	}

	for _, tt := range tests {
		title := "Bump " + tt.pkg + " from 1.0.0 to 2.0.0" + tt.folder
		if tt.ecosystem == "PIP" {
			title = "Bump example.lib from 1.0.0 to 2.0.0" + tt.folder
		}

		u, ok := bump.Parse(title)
		require.True(t, ok, title)

		a := shownAlert{repo: exampleRepo(), kind: KindDependabot, row: alertRow{number: 1, group: "GHSA-aaaa-aaaa-aaaa", fields: fields{
			Package: tt.pkg, Ecosystem: tt.ecosystem, ManifestPath: tt.manifest, PatchedVersion: "2.0.0",
		}}}

		assert.Equal(t, tt.bumps, bumpsPast(u, a), "%s %q for %s", tt.ecosystem, title, tt.manifest)
	}
}

func TestARecordedMergeKnowsTheFolderItsTitleNames(t *testing.T) {
	t.Parallel()

	for title, want := range map[string]string{
		"Bump golang.org/x/net from 0.30.0 to 0.31.0 in /web":          "/web",
		"Bump golang.org/x/net from 0.30.0 to 0.31.0 in /tools/go":     "/tools/go",
		"Bump golang.org/x/net from 0.30.0 to 0.31.0 in /":             "/",
		"Bump golang.org/x/net from 0.30.0 to 0.31.0":                  "",
		"fix(deps): update module golang.org/x/net to v0.31.0":         "",
		"Bump the go-deps group in /web with 3 updates":                "/web",
		"Fix the flaw in the session handler, which a scan pointed at": "",
		"": "",
	} {
		pull, err := store.EncodeJSON(PullContext{Number: 45, Title: title})
		require.NoError(t, err)

		m, err := decodeMerge(queries.SecurityMerge{
			RepoOwner: exampleRepo().Owner, RepoName: exampleRepo().Repo, Number: 45, Pull: pull,
			Cards: `["` + netAlert(1).cardKey() + `"]`,
		})
		require.NoError(t, err)
		assert.Equal(t, want, m.dir, "%q", title)
	}
}

func TestACardCountsItsRowsByStateAndTheBadgeEveryOpenCardMarkedForThoseThatAsk(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	third := name(acmeOrg, "third-repo")
	on := func(a shownAlert, r repo.Name) shownAlert { a.repo = r; return a }

	low := codeAlertOn(9)
	low.row.severity, low.row.group = SeverityLow, "CodeQL/go/low"

	dev := netAlert(5)
	dev.row.group, dev.row.fields.Package, dev.row.fields.Scope = "GHSA-dddd-dddd-dddd", "example-dev", ScopeDevelopment

	handled := netAlert(6)
	handled.row.group, handled.row.fields.Package = "GHSA-hhhh-hhhh-hhhh", "example-handled"
	handled = withPull(handled, 30, PullOpen, "")

	alerts := []shownAlert{
		netAlert(1), withPull(on(netAlert(2), other), 12, PullOpen, ""), withError(on(netAlert(3), third)),
		low, dev, handled,
	}

	view, n, err := placeCards(t.Context(), alerts, placing{
		caps: map[capKey]capRow{}, triage: map[triageKey]triageRow{}, now: rowNow, facts: noFacts(rowNow),
	})
	require.NoError(t, err)

	var net Card

	for _, c := range view.Open {
		if c.Key == netAlert(1).cardKey() {
			net = c
		}
	}

	assert.Equal(t, []StateCount{
		{State: RowDependabotOpen, Count: 1},
		{State: RowDependabotFailed, Count: 1},
		{State: RowToDo, Count: 1},
	}, net.States, "what the card's one line sums up")
	assert.True(t, net.Asks)
	assert.Equal(t, 1, view.Asking, "a low card, a development-only one, and one every repository handles, left out")
	assert.Equal(t, 4, view.Badge, "the badge counts every open card, as the Open list does")
	assert.Equal(t, 4, n.badge)
}

func TestTheBadgesMarkCountsRowsNotDevelopmentOnlyAndCardsSortByRepositoriesToDo(t *testing.T) {
	t.Parallel()

	other, third := name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")
	on := func(a shownAlert, r repo.Name, pkg string) shownAlert {
		a.repo, a.row.group, a.row.fields.Package = r, "GHSA-"+pkg, pkg
		return a
	}
	dev := func(a shownAlert) shownAlert {
		a.row.fields.Scope = ScopeDevelopment
		return a
	}

	// A card whose one row asking is on a development dependency, the other handled.
	devAsks := []shownAlert{
		dev(on(netAlert(1), exampleRepo(), "example-dev")), withPull(on(netAlert(2), other, "example-dev"), 12, PullOpen, ""),
	}
	// A card on three repositories, one of them to do.
	wide := []shownAlert{
		on(netAlert(3), exampleRepo(), "example-wide"), withPull(on(netAlert(4), other, "example-wide"), 13, PullOpen, ""),
		withPull(on(netAlert(5), third, "example-wide"), 14, PullOpen, ""),
	}
	// A card on two repositories, both to do.
	narrow := []shownAlert{on(netAlert(6), exampleRepo(), "example-narrow"), on(netAlert(7), other, "example-narrow")}

	view, _, err := placeCards(t.Context(), append(append(devAsks, wide...), narrow...), placing{
		caps: map[capKey]capRow{}, triage: map[triageKey]triageRow{}, now: rowNow, facts: noFacts(rowNow),
	})
	require.NoError(t, err)

	keys := make([]string, 0, len(view.Open))
	for _, c := range view.Open {
		keys = append(keys, c.Key)
	}

	assert.Equal(t, []string{"dependabot:/example-narrow", "dependabot:/example-dev", "dependabot:/example-wide"}, keys,
		"within one level, the cards with more repositories to do first")
	assert.Equal(t, 2, view.Asking, "the card whose one row asking is development-only stops asking")
	assert.Equal(t, 3, view.Badge, "though the badge still counts it")

	for _, c := range view.Open {
		if c.Key == "dependabot:/example-dev" {
			assert.False(t, c.Asks)
			assert.Equal(t, 1, c.ToDo, "though its row is still to do")
			assert.False(t, c.DevelopmentOnly, "and the card isn't development-only as a whole")
		}
	}
}
