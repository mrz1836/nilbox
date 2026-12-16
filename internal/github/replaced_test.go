package github

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The workflows of the tests below: PR Management, whose runs a newer one cancels
// (concurrency: cancel-in-progress), and two others.
const (
	wfManage = 10
	wfCI     = 20
	wfDocs   = 30
)

// The keys and words the answers below are written with, and what a check reads as: its
// state, then where it counts.
const (
	typenameKey  = "__typename"
	skippedState = "SKIPPED"

	replacedSkipped   = CheckRunCanceled + " " + CheckSkipped
	canceledFailed    = CheckRunCanceled + " " + CheckFailed
	succeededPassed   = RollupSuccess + " " + CheckPassed
	supersededSkipped = RollupFailure + " " + CheckSkipped
	failureFailed     = RollupFailure + " " + CheckFailed
)

// runSuite is a head commit suite with ID id of a run of the workflow wf, ended in
// conclusion, "" while it runs.
func runSuite(id int64, conclusion string, wf int64) *graphQLSuite {
	return &graphQLSuite{
		ID: "S" + strconv.FormatInt(id, 10), DatabaseID: id, Conclusion: conclusion,
		WorkflowRun: &graphQLSuiteRun{
			DatabaseID: 9000 + id, Event: eventPullRequest,
			Workflow: &graphQLWorkflow{DatabaseID: wf, Name: "workflow " + strconv.FormatInt(wf, 10)},
		},
	}
}

// appSuite is an app's own suite with ID id, ended in conclusion, "" for none yet, as the
// suites a code coverage app or a review bot makes and never runs stay.
func appSuite(id int64, conclusion string) *graphQLSuite {
	return &graphQLSuite{ID: "S" + strconv.FormatInt(id, 10), DatabaseID: id, Conclusion: conclusion}
}

// withStatus is suite s with the status the details query reads, as QUEUED or IN_PROGRESS.
func withStatus(s *graphQLSuite, status string) *graphQLSuite {
	s.Status = status

	return s
}

// rollupOf is a rollup in state, with its check runs and statuses counted by state.
func rollupOf(state string, runs, statuses []graphQLStateCount) *graphQLRollup {
	return &graphQLRollup{
		State:    state,
		Contexts: graphQLContextCounts{CheckRunCountsByState: runs, StatusContextCountsByState: statuses},
	}
}

// headSuitesJSON is a headSuites answer: the head commit's suites, of which it has total.
func headSuitesJSON(total int, suites []*graphQLSuite) map[string]any {
	return map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{
		"checkSuites": graphQLSuiteList{TotalCount: total, Nodes: suites},
	}}}}
}

// cardChecks is what a card counts of a pull request whose head has rollup and suites, of
// which it has total, read the way GitHub answers the details.
func cardChecks(t *testing.T, rollup *graphQLRollup, total int, suites ...*graphQLSuite) Checks {
	t.Helper()

	raw, err := json.Marshal(map[string]any{
		typenameKey: typePullRequest, "statusCheckRollup": rollup, "headSuites": headSuitesJSON(total, suites),
	})
	require.NoError(t, err)

	var n detailsNode
	require.NoError(t, json.Unmarshal(raw, &n))

	return n.checks()
}

func TestACardCountsACanceledRunANewerRunReplacedAsSkipped(t *testing.T) {
	t.Parallel()

	// The head commit as GitHub left it when a second pull_request event, four seconds after
	// the first, started PR Management again and its concurrency group canceled the first
	// run: an earlier run passed, the canceled one, the run that replaced it, two other
	// workflows' runs, and two apps' suites that never ran.
	replacedHead := func() []*graphQLSuite {
		return []*graphQLSuite{
			appSuite(1, ""), appSuite(2, ""),
			runSuite(3, RollupSuccess, wfManage), runSuite(4, RollupSuccess, wfCI), runSuite(5, skippedState, wfDocs),
			runSuite(6, CheckRunCanceled, wfManage), runSuite(7, RollupSuccess, wfCI), runSuite(8, RollupSuccess, wfManage),
		}
	}
	replacedRuns := []graphQLStateCount{{CheckRunCanceled, 1}, {skippedState, 19}, {RollupSuccess, 8}}
	oneStatus := []graphQLStateCount{{RollupSuccess, 1}}

	tests := []struct {
		name   string
		rollup *graphQLRollup
		total  int
		suites []*graphQLSuite
		want   Checks
	}{
		{
			name:   "a newer run replaced it and passed",
			rollup: rollupOf(RollupFailure, replacedRuns, oneStatus), total: 8, suites: replacedHead(),
			want: Checks{State: RollupSuccess, Rollup: RollupFailure, Passed: 9, Skipped: 20},
		},
		{
			name: "the newer run still runs",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{CheckRunCanceled, 1}, {"IN_PROGRESS", 1}, {RollupSuccess, 2}}, nil),
			total: 2, suites: []*graphQLSuite{runSuite(6, CheckRunCanceled, wfManage), runSuite(8, "", wfManage)},
			want: Checks{State: RollupPending, Rollup: RollupFailure, Passed: 2, Pending: 1, Skipped: 1},
		},
		{
			name:   "only a status GitHub expects is still to report",
			rollup: rollupOf(RollupFailure, replacedRuns, []graphQLStateCount{{RollupExpected, 1}}),
			total:  8, suites: replacedHead(),
			want: Checks{State: RollupExpected, Rollup: RollupFailure, Passed: 8, Pending: 1, Skipped: 20},
		},
		{
			name:   "a workflow name stands in for an ID GitHub didn't give",
			rollup: rollupOf(RollupFailure, []graphQLStateCount{{CheckRunCanceled, 1}, {RollupSuccess, 1}}, nil),
			total:  2,
			suites: func() []*graphQLSuite {
				older, newer := runSuite(6, CheckRunCanceled, 0), runSuite(8, RollupSuccess, 0)
				older.WorkflowRun.Workflow.Name, newer.WorkflowRun.Workflow.Name = "CI", "CI"

				return []*graphQLSuite{older, newer}
			}(),
			want: Checks{State: RollupSuccess, Rollup: RollupFailure, Passed: 1, Skipped: 1},
		},
		{
			name:   "a run held for approval ran no check",
			rollup: rollupOf(RollupFailure, replacedRuns, oneStatus), total: 9,
			suites: append(replacedHead(), runSuite(9, SuiteAwaitsApproval, wfDocs)),
			want: Checks{
				State: RollupSuccess, Rollup: RollupFailure, Passed: 9, Skipped: 20, AwaitingOnGitHub: 1,
				Held: []HeldRun{{Workflow: "workflow 30", OnGitHub: true}},
			},
		},
		{
			// The newer run ran the same jobs again, on the same commit, and its checks of the
			// same names speak for the older run's, as GitHub's merge box reads them.
			name: "the replaced run's own failure counts as skipped once the newer run finished",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 2}, {RollupSuccess, 3}}, nil),
			total: 2, suites: []*graphQLSuite{runSuite(6, RollupFailure, wfManage), runSuite(8, RollupSuccess, wfManage)},
			want: Checks{State: RollupSuccess, Rollup: RollupFailure, Passed: 3, Skipped: 3},
		},
		{
			// A run canceled by a newer one whose last job, which reports the others' results,
			// still ran and failed on their being canceled, beside two apps' suites that never
			// ran, as GitHub leaves a dependency update's head commit.
			name: "a replaced run's report of its canceled jobs",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 3}, {skippedState, 27}, {RollupSuccess, 19}}, nil),
			total: 4,
			suites: []*graphQLSuite{
				withStatus(appSuite(1, ""), "QUEUED"), withStatus(appSuite(2, ""), "QUEUED"),
				runSuite(6, CheckRunCanceled, wfCI), runSuite(8, RollupSuccess, wfCI),
			},
			want: Checks{State: RollupSuccess, Rollup: RollupFailure, Passed: 19, Skipped: 31},
		},
		{
			// The head commit of a dependency update as GitHub left it while the newer run of
			// CI went: two pull_request events seconds apart started CI and PR Management
			// twice, their concurrency groups canceled the first runs, and CI's canceled run's
			// last job, which reports the others' results, still ran and failed on their being
			// canceled. The newer run hasn't reached its own report yet, so no check of its
			// name speaks for the failure, but the run that reported it never reached a verdict.
			name: "a canceled run's report of its canceled jobs while the newer run goes",
			rollup: rollupOf(RollupFailure, []graphQLStateCount{
				{RollupFailure, 1}, {CheckRunCanceled, 2}, {"IN_PROGRESS", 1}, {skippedState, 34}, {RollupSuccess, 19},
			}, nil),
			total: 8,
			suites: []*graphQLSuite{
				withStatus(appSuite(1, ""), "QUEUED"), withStatus(appSuite(2, ""), "QUEUED"),
				runSuite(3, skippedState, wfDocs), runSuite(5, CheckRunCanceled, wfCI), runSuite(6, CheckRunCanceled, wfManage),
				runSuite(7, RollupSuccess, wfDocs), runSuite(8, RollupSuccess, wfManage),
				withStatus(runSuite(9, "", wfCI), "IN_PROGRESS"),
			},
			want: Checks{State: RollupPending, Rollup: RollupFailure, Passed: 19, Pending: 1, Skipped: 37},
		},
		{
			// Another workflow's run still going may hold the failure, which the counts can't
			// tell from the canceled run's, so only the canceled runs count as skipped.
			name: "a canceled run's report beside another workflow's run still going",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 2}, {"IN_PROGRESS", 2}, {RollupSuccess, 3}}, nil),
			total: 3,
			suites: []*graphQLSuite{
				runSuite(6, CheckRunCanceled, wfCI), withStatus(runSuite(7, "", wfDocs), "IN_PROGRESS"),
				withStatus(runSuite(9, "", wfCI), "IN_PROGRESS"),
			},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 3, Failed: 1, Pending: 2, Skipped: 2},
		},
		{
			name: "a canceled run's report with no newer run still fails",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 2}, {RollupSuccess, 3}}, nil),
			total: 2, suites: []*graphQLSuite{runSuite(6, CheckRunCanceled, wfCI), runSuite(8, RollupSuccess, wfManage)},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 3, Failed: 3},
		},
		{
			name: "the replaced run's own failure still counts while the newer run goes",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 2}, {"IN_PROGRESS", 1}, {RollupSuccess, 2}}, nil),
			total: 2,
			suites: []*graphQLSuite{
				runSuite(6, RollupFailure, wfManage), withStatus(runSuite(8, "", wfManage), "IN_PROGRESS"),
			},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 2, Failed: 1, Pending: 1, Skipped: 2},
		},
		{
			name: "the replaced run's own failure still counts while the newer run waits for approval",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 2}, {RollupSuccess, 2}}, nil),
			total:  2,
			suites: []*graphQLSuite{runSuite(6, RollupFailure, wfManage), runSuite(8, SuiteAwaitsApproval, wfManage)},
			want: Checks{
				State: RollupFailure, Rollup: RollupFailure, Passed: 2, Failed: 1, Skipped: 2, AwaitingOnGitHub: 1,
				Held: []HeldRun{{Workflow: "workflow 10", OnGitHub: true}},
			},
		},
		{
			name: "a newer run that failed keeps every failure",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 2}, {CheckRunCanceled, 1}, {RollupSuccess, 2}}, nil),
			total: 2, suites: []*graphQLSuite{runSuite(6, CheckRunCanceled, wfManage), runSuite(8, RollupFailure, wfManage)},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 2, Failed: 3},
		},
		{
			// An app's suite that started may hold a failed check run, so only the canceled
			// runs, which a suite still going is taken not to hold, count as skipped.
			name: "an app's suite still going may hold a failure",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{RollupFailure, 1}, {CheckRunCanceled, 3}, {"IN_PROGRESS", 1}, {RollupSuccess, 19}}, nil),
			total: 3,
			suites: []*graphQLSuite{
				withStatus(appSuite(1, ""), "IN_PROGRESS"), runSuite(6, CheckRunCanceled, wfCI), runSuite(8, RollupSuccess, wfCI),
			},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 19, Failed: 1, Pending: 1, Skipped: 3},
		},
		{
			name:   "a commit status's error still fails",
			rollup: rollupOf("ERROR", replacedRuns, []graphQLStateCount{{"ERROR", 1}}),
			total:  8, suites: replacedHead(),
			want: Checks{State: "ERROR", Rollup: "ERROR", Passed: 8, Failed: 1, Skipped: 20},
		},
		{
			name:   "no newer run, as when someone canceled it",
			rollup: rollupOf(RollupFailure, []graphQLStateCount{{CheckRunCanceled, 1}, {RollupSuccess, 1}}, nil),
			total:  2, suites: []*graphQLSuite{runSuite(6, CheckRunCanceled, wfManage), runSuite(8, RollupSuccess, wfCI)},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 1, Failed: 1},
		},
		{
			name:   "an older run doesn't replace it",
			rollup: rollupOf(RollupFailure, []graphQLStateCount{{CheckRunCanceled, 1}, {RollupSuccess, 1}}, nil),
			total:  2, suites: []*graphQLSuite{runSuite(3, RollupSuccess, wfManage), runSuite(6, CheckRunCanceled, wfManage)},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 1, Failed: 1},
		},
		{
			// The counts don't say whose canceled runs they are, so another suite that may
			// hold one keeps them all failing.
			name: "another workflow's run that failed may hold one",
			rollup: rollupOf(RollupFailure,
				[]graphQLStateCount{{CheckRunCanceled, 1}, {RollupFailure, 1}, {RollupSuccess, 2}}, nil),
			total: 3,
			suites: []*graphQLSuite{
				runSuite(6, CheckRunCanceled, wfManage), runSuite(7, RollupFailure, wfCI), runSuite(8, RollupSuccess, wfManage),
			},
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 2, Failed: 2},
		},
		{
			name:   "an app's own suite that GitHub canceled",
			rollup: rollupOf(RollupFailure, replacedRuns, oneStatus), total: 9,
			suites: append(replacedHead(), appSuite(9, CheckRunCanceled)),
			want:   Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 9, Failed: 1, Skipped: 19},
		},
		{
			name:   "more suites than were read",
			rollup: rollupOf(RollupFailure, replacedRuns, oneStatus), total: 51, suites: replacedHead(),
			want: Checks{State: RollupFailure, Rollup: RollupFailure, Passed: 9, Failed: 1, Skipped: 19},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, cardChecks(t, tt.rollup, tt.total, tt.suites...))
		})
	}
}

func TestACardWithoutChecksHasNoneToReplace(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Checks{}, cardChecks(t, nil, 1, runSuite(6, CheckRunCanceled, wfManage)))
}

// checkRunJSON is a rollup's check run named name, ended in conclusion, of the suite with
// ID suite of a run of the workflow wf.
func checkRunJSON(name, conclusion string, suite, wf int64) map[string]any {
	return map[string]any{
		typenameKey: "CheckRun", "name": name, "conclusion": conclusion, "status": "COMPLETED",
		"checkSuite": map[string]any{
			"id": "S" + strconv.FormatInt(suite, 10), "databaseId": suite,
			"workflowRun": map[string]any{"workflow": graphQLWorkflow{DatabaseID: wf, Name: "workflow " + strconv.FormatInt(wf, 10)}},
		},
	}
}

// endedIn is check run c, made by checkRunJSON, with its suite ended in conclusion, as the
// check lists read it.
func endedIn(c map[string]any, conclusion string) map[string]any {
	suite, ok := c["checkSuite"].(map[string]any)
	if ok {
		suite["conclusion"] = conclusion
	}

	return c
}

func TestTheReviewSheetMarksEachReplacedRun(t *testing.T) {
	t.Parallel()

	// Suite 4 is a run canceled before it ran a check, which suite 6 replaced; suite 9 one
	// no newer run replaced. Suite 8 is the newer run of suite 3's workflow, which only the
	// check list names, as when the commit has more suites than were read. Suite 1 is a run
	// of suite 2's workflow that failed before the newer runs, which GitHub didn't cancel.
	raw, err := json.Marshal(map[string]any{
		"checkList": map[string]any{"contexts": map[string]any{"nodes": []any{
			checkRunJSON("PR Management (Same Repo)", CheckRunCanceled, 2, wfManage),
			checkRunJSON("PR Management (Same Repo)", RollupSuccess, 5, wfManage),
			checkRunJSON("lint", CheckRunCanceled, 3, wfCI),
			checkRunJSON("lint", RollupSuccess, 8, wfCI),
			checkRunJSON("test", CheckRunCanceled, 7, wfDocs),
			checkRunJSON("All tests passed", RollupFailure, 2, wfManage),
			checkRunJSON("All tests passed", RollupSuccess, 5, wfManage),
			endedIn(checkRunJSON("Report", RollupFailure, 2, wfManage), CheckRunCanceled),
			endedIn(checkRunJSON("Paths", RollupSuccess, 2, wfManage), CheckRunCanceled),
			endedIn(checkRunJSON("Summary", RollupFailure, 1, wfManage), RollupFailure),
			map[string]any{typenameKey: "StatusContext", "context": "ci/legacy", "state": RollupSuccess},
		}}},
		"headSuites": headSuitesJSON(8, []*graphQLSuite{
			runSuite(1, RollupFailure, wfManage),
			runSuite(2, CheckRunCanceled, wfManage), runSuite(3, CheckRunCanceled, wfCI),
			runSuite(4, CheckRunCanceled, 40), runSuite(5, RollupSuccess, wfManage), runSuite(6, RollupSuccess, 40),
			runSuite(7, CheckRunCanceled, wfDocs), runSuite(9, CheckRunCanceled, 50),
		}),
	})
	require.NoError(t, err)

	var n reviewNode
	require.NoError(t, json.Unmarshal(raw, &n))

	outcomes := map[string][]string{}
	for _, c := range n.checks() {
		outcomes[c.Name] = append(outcomes[c.Name], c.State+" "+c.Outcome)
	}

	assert.Equal(t, map[string][]string{
		"PR Management (Same Repo)": {replacedSkipped, succeededPassed},
		"lint":                      {replacedSkipped, succeededPassed},
		"test":                      {canceledFailed},
		"All tests passed":          {supersededSkipped, succeededPassed},
		"Report":                    {supersededSkipped},
		"Paths":                     {succeededPassed},
		"Summary":                   {failureFailed},
		"ci/legacy":                 {succeededPassed},
	}, outcomes, "a canceled run, a failure in a canceled run, or one the newer run has a check of the same name "+
		"for, counts as skipped")

	assert.Equal(t, []UnrunSuite{{Name: "workflow 50", Conclusion: CheckRunCanceled, RunID: 9009}}, n.unrun(),
		"a run that ran no check before a newer run replaced it isn't listed")
}

func TestTheCheckNamesMarkEachReplacedRun(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(map[string]any{
		typenameKey: typePullRequest, "id": "PR_1", "headRefOid": sha1s("1"),
		"checkList": map[string]any{"state": RollupFailure, "contexts": map[string]any{
			"totalCount": 7,
			"nodes": []any{
				checkRunJSON("PR Management (Same Repo)", CheckRunCanceled, 2, wfManage),
				checkRunJSON("PR Management (Same Repo)", RollupSuccess, 5, wfManage),
				checkRunJSON("test", CheckRunCanceled, 7, wfCI),
				checkRunJSON("All tests passed", RollupFailure, 2, wfManage),
				checkRunJSON("All tests passed", RollupSuccess, 5, wfManage),
				endedIn(checkRunJSON("Report", RollupFailure, 1, wfManage), RollupFailure),
				endedIn(checkRunJSON("Summary", RollupFailure, 2, wfManage), CheckRunCanceled),
			},
		}},
	})
	require.NoError(t, err)

	var n checksNode
	require.NoError(t, json.Unmarshal(raw, &n))

	_, h, ok := n.headChecks()
	require.True(t, ok)

	outcomes := make([]string, 0, len(h.Checks))
	for _, c := range h.Checks {
		outcomes = append(outcomes, c.Conclusion+" "+c.Outcome)
	}

	assert.Equal(t, []string{
		replacedSkipped, succeededPassed, canceledFailed, supersededSkipped, succeededPassed, failureFailed,
		supersededSkipped,
	}, outcomes)
	assert.Equal(t, RollupFailure, h.Rollup, "the rollup is GitHub's, which only says when every check finished")
}

func TestAMergePastTheRulesLooksPastAReplacedRun(t *testing.T) {
	t.Parallel()

	replaced := checkRunJSON("All tests passed", CheckRunCanceled, 2, wfManage)
	newer := checkRunJSON("All tests passed", RollupSuccess, 5, wfManage)
	status := map[string]any{typenameKey: "StatusContext", "context": "ci/legacy", "state": RollupSuccess}

	tests := []struct {
		name     string
		total    int
		contexts []any
		want     string
		kept     bool
	}{
		{name: "the newer run passed", total: 3, contexts: []any{replaced, newer, status}, want: RollupSuccess},
		{
			name: "the newer run still runs", total: 3,
			contexts: []any{replaced, map[string]any{
				typenameKey: "CheckRun", "name": "All tests passed", "conclusion": nil, "status": "IN_PROGRESS",
				"checkSuite": newer["checkSuite"],
			}, status},
			want: RollupPending,
		},
		{
			name: "a status GitHub expects", total: 3,
			contexts: []any{replaced, newer, map[string]any{typenameKey: "StatusContext", "context": "ci/legacy", "state": "EXPECTED"}},
			want:     RollupExpected,
		},
		{
			name: "another check failed", total: 3,
			contexts: []any{replaced, newer, checkRunJSON("lint", RollupFailure, 6, wfCI)},
			want:     RollupFailure,
		},
		{
			name: "a status errored", total: 3,
			contexts: []any{replaced, newer, map[string]any{typenameKey: "StatusContext", "context": "ci/legacy", "state": "ERROR"}},
			want:     RollupFailure,
		},
		{name: "not every check was read", total: 4, contexts: []any{replaced, newer, status}, want: RollupFailure},
		{
			name: "no newer run", total: 2,
			contexts: []any{replaced, status},
			want:     RollupFailure, kept: true,
		},
		{
			name: "the replaced run's failure beside the newer run's check of its name", total: 3,
			contexts: []any{checkRunJSON("All tests passed", RollupFailure, 2, wfManage), newer, status},
			want:     RollupSuccess,
		},
		{
			name: "the replaced run's failure the newer run has no check of", total: 3,
			contexts: []any{endedIn(checkRunJSON("Report", RollupFailure, 2, wfManage), RollupFailure), newer, status},
			want:     RollupFailure, kept: true,
		},
		{
			name: "a canceled run's failure while the newer run goes", total: 3,
			contexts: []any{
				endedIn(checkRunJSON("Report", RollupFailure, 2, wfManage), CheckRunCanceled),
				map[string]any{
					typenameKey: "CheckRun", "name": "test", "conclusion": nil, "status": "IN_PROGRESS",
					"checkSuite": newer["checkSuite"],
				},
				status,
			},
			want: RollupPending,
		},
		{
			name: "a canceled run's failure with no newer run", total: 2,
			contexts: []any{endedIn(checkRunJSON("Report", RollupFailure, 2, wfManage), CheckRunCanceled), status},
			want:     RollupFailure, kept: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			n := ownNode(t)
			set(t, n, "statusCheckRollup", map[string]any{
				"state": RollupFailure, "contexts": map[string]any{"totalCount": tt.total, "nodes": tt.contexts},
			})

			raw, err := json.Marshal(n)
			require.NoError(t, err)

			own, err := decodeOwnMerge(raw, &graphQLActor{Login: octoUser})
			require.NoError(t, err)

			assert.Equal(t, tt.want, own.Rollup)
			assert.Equal(t, !tt.kept, own.Contexts[0].Replaced, "the canceled run is replaced only by a newer run")
		})
	}
}

func TestOnlyANewerRunOfTheSameWorkflowReplacesOne(t *testing.T) {
	t.Parallel()

	newest := newestSuites{}
	newest.add(workflowKey{id: wfManage}, 5)
	newest.add(workflowKey{id: wfManage}, 3)
	newest.add(workflowKey{}, 9)
	newest.add(workflowKey{id: wfCI}, 0)

	assert.True(t, newest.replaced(workflowKey{id: wfManage}, 3), "an older run of the workflow")
	assert.False(t, newest.replaced(workflowKey{id: wfManage}, 5), "its newest run")
	assert.False(t, newest.replaced(workflowKey{id: wfCI}, 3), "another workflow's run")
	assert.False(t, newest.replaced(workflowKey{}, 3), "an app's suite, which has no workflow")
	assert.False(t, newest.replaced(workflowKey{id: wfManage}, 0), "a suite GitHub gave no ID")
	assert.False(t, newest.replacedRun(RollupFailure, workflowKey{id: wfManage}, 3),
		"a failure needs the newer run's check of its name")
	assert.True(t, newest.replacedRun(CheckRunCanceled, workflowKey{id: wfManage}, 3))

	names := newestNames{}
	names.add(workflowKey{id: wfManage}, "test", 5)
	names.add(workflowKey{id: wfManage}, "test", 3)
	names.add(workflowKey{}, "test", 9)
	names.add(workflowKey{id: wfCI}, "test", 0)

	assert.True(t, names.superseded(workflowKey{id: wfManage}, "test", 3), "an older run's check of the name")
	assert.False(t, names.superseded(workflowKey{id: wfManage}, "test", 5), "the newest run's own")
	assert.False(t, names.superseded(workflowKey{id: wfManage}, "lint", 3), "a name the newer run doesn't have")
	assert.False(t, names.superseded(workflowKey{id: wfCI}, "test", 3), "another workflow's check of the name")
	assert.False(t, names.superseded(workflowKey{}, "test", 3), "an app's check, which has no workflow")
	assert.False(t, names.superseded(workflowKey{id: wfManage}, "test", 0), "a suite GitHub gave no ID")

	assert.True(t, newest.failedInCanceled(CheckRunCanceled, RollupFailure, workflowKey{id: wfManage}, 3),
		"a failure in a canceled run a newer one replaced")
	assert.True(t, newest.failedInCanceled(CheckRunCanceled, "TIMED_OUT", workflowKey{id: wfManage}, 3))
	assert.False(t, newest.failedInCanceled(CheckRunCanceled, RollupSuccess, workflowKey{id: wfManage}, 3),
		"a pass in a canceled run counts as it ended")
	assert.False(t, newest.failedInCanceled(RollupFailure, RollupFailure, workflowKey{id: wfManage}, 3),
		"a failure in a run that ended failing, not canceled")
	assert.False(t, newest.failedInCanceled(CheckRunCanceled, RollupFailure, workflowKey{id: wfManage}, 5),
		"a failure in the newest run, canceled with none to replace it")

	runs := commitRuns{suites: newest, names: names}
	assert.True(t, runs.replaced(workflowKey{id: wfManage}, 3, "", "test", RollupFailure), "superseded by its name")
	assert.True(t, runs.replaced(workflowKey{id: wfManage}, 3, "", "lint", CheckRunCanceled), "canceled in a replaced run")
	assert.True(t, runs.replaced(workflowKey{id: wfManage}, 3, CheckRunCanceled, "lint", RollupFailure),
		"failed in a canceled run a newer one replaced")
	assert.False(t, runs.replaced(workflowKey{id: wfManage}, 3, RollupFailure, "lint", RollupFailure), "neither")
	assert.Equal(t, workflowKey{}, (*graphQLWorkflow)(nil).key())
	assert.Equal(t, workflowKey{name: "CI"}, (&graphQLWorkflow{Name: "CI"}).key())
}
