package secalerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The rules a batch's claims follow past a plain run: the latest list wins, ticks undone
// included, and the last one after the session ended is authoritative; a batch's lines are
// read by their tags through whatever lies between them; what a batch did with no pull
// request is given back once its repository was read since; what a batch holds blocks every
// other launch; and the newest batch is the one launched last.

func TestTheLatestListWinsAndTheLastOneAfterTheSessionEndedDecides(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// At work: lodash and the rule ticked.
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosLeft), false)
	r.follow(t)
	require.Equal(t, map[string]string{lodashWeb(): stateDone, loggingRule: stateDone, axios: stateInForce},
		claimStates(t, r.svc.db))

	// A minute on, the agent reverted the rule: its line unticked again, with why.
	r.clock.Advance(ProgressEvery)
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft+" — for the author: the fix broke the tests", axiosLeft), false)
	r.follow(t)
	assert.Equal(t, map[string]string{
		lodashWeb(): stateDone, loggingRule: "in force: the fix broke the tests", axios: stateInForce,
	}, claimStates(t, r.svc.db), "unticked while it works: in force again, with why")

	// It ends showing lodash unticked after all: the last list decides.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashLeft+" — for the author: the bump breaks the tests", loggingDone, axiosWhy), false)
	r.follow(t)
	assert.Equal(t, map[string]string{
		lodashWeb(): "released: the bump breaks the tests", loggingRule: stateDone,
		axios: "released: 1.7.4 drops the adapter web/src/api.ts uses",
	}, claimStates(t, r.svc.db), "a unit done earlier but unticked in the last list is given back, with its reason")

	unit := unitOf(t, planOf(t, r, exampleAPI()), lodashWeb())
	assert.Equal(t, RowToDo, unit.State)
	assert.Equal(t, "the bump breaks the tests", unit.Reason)
	assert.Empty(t, unit.DoneIn)
}

func TestABatchsChecklistIsReadThroughHeadingsAndNotesBetweenItsLines(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.say("s-batch", "Progress:\n\n"+fixlist.Marker+"\n### Dependencies\n"+lodashTicked+
		"\n  - the lockfile moved too\n\n### Code scanning\n"+loggingDone+"\n\n### Left\n"+axiosWhy+
		"\n\nRunning the checks next.", false)
	r.follow(t)

	assert.Equal(t, map[string]string{
		lodashWeb(): stateDone, loggingRule: stateDone, axios: "in force: 1.7.4 drops the adapter web/src/api.ts uses",
	}, claimStates(t, r.svc.db), "every line read by its tag, past the headings and the note")
}

func TestWhatABatchDidWithNoPullRequestIsGivenBackOnceItsRepositoryWasReadSince(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	task := "sec-example-api-20261128"

	// It ends having done lodash, and left the rest, opening no pull request.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosWhy), false)
	r.follow(t)
	require.Equal(t, stateDone, claimStates(t, r.svc.db)[lodashWeb()],
		"no read since it ended has asked for its branch's pull request yet")

	// A read of the repository since finds none from its branch: what it did is given back.
	r.clock.Advance(time.Minute)
	r.sweep(t)
	r.follow(t)

	assert.Equal(t, "done, released: "+NoPullRequest, claimStates(t, r.svc.db)[lodashWeb()])

	unit := unitOf(t, planOf(t, r, exampleAPI()), lodashWeb())
	assert.Equal(t, RowToDo, unit.State)
	assert.Equal(t, task, unit.ReleasedBy)
	assert.Equal(t, NoPullRequest, unit.Reason)
	assert.True(t, unit.Batchable, "to do again: another batch may take it")

	// Nothing held, the next read resolves it; it still says why for a day.
	r.sweep(t)
	require.Equal(t, []int{1}, testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`))

	b := followedBatch(t, r.cards(t))
	assert.Equal(t, BatchStopped, b.Stage)
	assert.Equal(t, []ReleasedUnit{
		{Key: lodashWeb(), Tag: 1, Reason: NoPullRequest},
		{Key: loggingRule, Tag: 2, Reason: Unticked},
		{Key: axios, Tag: 3, Reason: "1.7.4 drops the adapter web/src/api.ts uses"},
	}, b.Released)

	r.clock.Advance(JustFixed + time.Second)
	assert.Empty(t, r.cards(t).Batches, "not forever")
}

func TestWhatABatchHoldsBlocksEveryOtherLaunchUntilItIsGivenBack(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosLeft), false)
	r.follow(t)
	require.Equal(t, stateDone, claimStates(t, r.svc.db)[lodashWeb()])

	lodash := r.launchedBatch(batchOf1(t, r))
	key := lodash.Units[0].Alerts[0]

	held, err := ClaimedAlerts(t.Context(), r.svc, []string{key})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{key: "sec-example-api-20261128"}, held,
		"a unit done in the session is the batch's: no fix of one alert takes it")

	lodash.Branch, lodash.Worktree = batchBranch+"-2", batchWorktree+"-2"
	require.ErrorIs(t, RecordFix(t.Context(), r.svc, lodash), ErrClaimed, "nor does another batch, at its record")
}

// batchOf1 is a batch of lodash's unit in web/package.json alone, planned before the batch of
// the follow rig took it on, as a launch planned in another window.
func batchOf1(t *testing.T, r *rig) Batch {
	t.Helper()

	plan := planOf(t, r, exampleAPI())
	u := unitOf(t, plan, lodashWeb())

	return Batch{Owner: acmeOrg, Name: "example-api", RepoKey: "acme-org/example-api", Units: []Unit{u}}
}

func TestACardFollowsTheBatchStillUnderWayNotTheNewest(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	first := taskOf(batchBranch)
	second := taskOf(batchBranch + "-2")

	// A ends having done lodash, giving back the rule and axios.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosWhy), false)
	r.follow(t)
	require.Equal(t, stateDone, claimStates(t, r.svc.db)[lodashWeb()])

	// B, launched later, takes the two A gave back; no session of it is listed.
	r.clock.Advance(time.Hour)

	later := r.launchedBatch(batchOfUnits(t, r, loggingRule, axios))
	later.Branch, later.Worktree = batchBranch+"-2", batchWorktree+"-2"
	require.NoError(t, RecordFix(t.Context(), r.svc, later))

	// A is resumed in its worktree and waits for the user's approval.
	resumed := r.sessionNow(true, false)
	resumed.ID, resumed.NeedsYou = "s-resumed", true
	r.live.set(resumed, r.sessionNow(false, true))

	card, _ := r.exampleCard(t)
	require.NotNil(t, card.Batch)
	assert.Equal(t, first, card.Batch.Task, "the batch still under way, waiting for the user, not the newest")

	stages := map[string]BatchStage{}
	for _, b := range r.cards(t).Batches {
		stages[b.Task] = b.Stage
	}

	assert.Equal(t, map[string]BatchStage{first: BatchNeedsYou, second: BatchStopped}, stages)

	// By fix, each row follows the batch that holds it, and its units say which holds which.
	byFix, err := r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	lodash := rowOf(t, byFix, "dependabot:npm/lodash", exampleAPI())
	require.NotNil(t, lodash.Batch)
	assert.Equal(t, first, lodash.Batch.Task)

	done := make([]string, 0, len(lodash.Units))
	for _, u := range lodash.Units {
		done = append(done, u.DoneIn)
	}

	assert.Contains(t, done, first, "its manifest the batch did, done in it")

	axiosRow := rowOf(t, byFix, "dependabot:npm/axios", exampleAPI())
	require.NotNil(t, axiosRow.Batch)
	assert.Equal(t, second, axiosRow.Batch.Task, "the batch that holds it, not the one that gave it back")
	assert.Equal(t, [2]string{second, ""}, [2]string{axiosRow.Units[0].ClaimedBy, axiosRow.Units[0].DoneIn})
}

func TestTheNewestBatchIsTheOneLaunchedLastWhateverItsBranchIsNamed(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// The first batch, on its branch, ends leaving axios with why.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.follow(t)
	require.Equal(t, "released: 1.7.4 drops the adapter web/src/api.ts uses", claimStates(t, r.svc.db)[axios])

	// A later batch takes axios on, on a branch that sorts before the first's.
	r.clock.Advance(time.Hour)

	later := r.launchedBatch(batchOfUnits(t, r, axios))
	later.Branch, later.Worktree = batchBranch+"-10", batchWorktree+"-10"
	require.Less(t, later.Branch, batchBranch+"-2")
	require.NoError(t, RecordFix(t.Context(), r.svc, later))

	row := rowOf(t, r.cards(t), "dependabot:npm/axios", exampleAPI())
	require.NotNil(t, row.Batch)
	assert.Equal(t, RowBatch{Task: "sec-example-api-20261128-10", Units: 1, Released: []ReleasedUnit{}}, *row.Batch,
		"the batch launched last, not the one whose branch sorts last")
}
