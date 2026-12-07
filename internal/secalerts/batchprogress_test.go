package secalerts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each moment of a batch's life, as the window follows it (the plan's Following it: launched,
// working, needing approval, ended with its pull request open, ended with some unticked), is
// read from what is stored and what the sessions say alone: every view here is built by a
// Service started again over the same database, holding nothing in memory.

// followedBatch is the view's progress of the one batch it follows, which it must hold.
func followedBatch(t *testing.T, v View) BatchProgress {
	t.Helper()

	require.Len(t, v.Batches, 1)

	return v.Batches[0]
}

// freshView is the view of a Service started again over the rig's database.
func (r *rig) freshView(t *testing.T) View {
	t.Helper()

	r.restart()

	return r.cards(t)
}

// setPull records the batch's pull request #215 as the sweep would, in state.
func (r *rig) setPull(t *testing.T, state PullState) {
	t.Helper()

	merged := any(nil)
	if state == PullMerged {
		merged = r.clock.Now().UTC()
	}

	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET pr_number = 215, pr_state = ?, merged_at = ?`,
		string(state), merged)
	require.NoError(t, err)
}

func TestEachMomentOfABatchIsReadFromWhatIsStored(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	task := "sec-example-api-20261128"

	// Launched: its session at work, nothing ticked yet.
	b := followedBatch(t, r.freshView(t))
	assert.Equal(t, BatchProgress{
		Owner: acmeOrg, Name: "example-api", RepoKey: "acme-org/example-api", Task: task,
		LaunchedAt: start.Format("2006-01-02T15:04:05Z"), Stage: BatchWorking, Units: 3, Done: 0,
		Released: []ReleasedUnit{}, Session: sessionContext(r.batchSession(exampleAPI())),
	}, b, "Claude working · 0 of 3")

	// Working: what it ticks fills in.
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosLeft), false)
	r.follow(t)

	v := r.freshView(t)
	b = followedBatch(t, v)
	assert.Equal(t, BatchWorking, b.Stage)
	assert.Equal(t, 1, b.Done, "1 of 3")

	plan := planOf(t, r, exampleAPI())
	lodash := unitOf(t, plan, lodashWeb())
	assert.Equal(t, task, lodash.DoneIn, "Done in session")
	assert.Equal(t, RowFixing, lodash.State)
	assert.Equal(t, task, unitOf(t, plan, axios).ClaimedBy, "one not done yet is still claimed")
	assert.Empty(t, unitOf(t, plan, axios).DoneIn)

	row := rowOf(t, v, "dependabot:npm/lodash", exampleAPI())
	assert.Equal(t, &RowBatch{Task: task, Units: 1, Done: 1, Released: []ReleasedUnit{}}, row.Batch,
		"the package's row: the one of its manifests the batch took on, done")
	assert.Nil(t, rowOf(t, v, "dependabot:npm/vite", exampleAPI()).Batch, "a row no batch took on")

	// Needs approval.
	waiting := r.sessionNow(true, false)
	waiting.NeedsYou = true
	r.live.set(waiting)

	assert.Equal(t, BatchNeedsYou, followedBatch(t, r.freshView(t)).Stage, "Claude needs your approval")

	// Ended, its pull request open, every line ticked.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)
	r.setPull(t, PullOpen)

	b = followedBatch(t, r.freshView(t))
	assert.Equal(t, BatchPullOpen, b.Stage)
	assert.Equal(t, [2]int{3, 3}, [2]int{b.Done, b.Units}, "3 of 3 ticked")
	assert.Empty(t, b.Released)
	require.NotNil(t, b.Pull)
	assert.Equal(t, 215, b.Pull.Number)

	plan = planOf(t, r, exampleAPI())
	assert.Equal(t, RowFixOpen, unitOf(t, plan, axios).State, "what it did follows its pull request")
	assert.False(t, unitOf(t, plan, axios).Batchable)

	// Merged: waiting for GitHub.
	r.setPull(t, PullMerged)
	assert.Equal(t, BatchMerged, followedBatch(t, r.freshView(t)).Stage)
}

func TestABatchThatLeftSomeUnitsSaysWhichAndWhy(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	task := "sec-example-api-20261128"
	reason := "1.7.4 drops the adapter web/src/api.ts uses"

	// Ended, its pull request open, two lines ticked and one left with why.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.follow(t)
	r.setPull(t, PullOpen)

	v := r.freshView(t)
	b := followedBatch(t, v)
	assert.Equal(t, BatchPullOpen, b.Stage)
	assert.Equal(t, [2]int{2, 3}, [2]int{b.Done, b.Units}, "2 fixed")
	assert.Equal(t, []ReleasedUnit{{Key: axios, Tag: 3, Reason: reason}}, b.Released, "1 couldn't, and why")

	plan := planOf(t, r, exampleAPI())
	left := unitOf(t, plan, axios)
	assert.Equal(t, RowToDo, left.State, "back to To do")
	assert.Equal(t, task, left.ReleasedBy)
	assert.Equal(t, reason, left.Reason, "with the agent's reason on its line")
	assert.Empty(t, left.ClaimedBy)
	assert.Empty(t, left.DoneIn)
	assert.True(t, left.Batchable)

	summary := left.Summary()
	assert.Equal(t, [3]string{"", task, reason}, [3]string{summary.DoneIn, summary.ReleasedBy, summary.Reason})

	done := unitOf(t, plan, loggingRule)
	assert.Equal(t, RowFixOpen, done.State)
	assert.Equal(t, task, done.DoneIn)

	row := rowOf(t, v, "dependabot:npm/axios", exampleAPI())
	assert.Equal(t, RowToDo, row.State, "the row of what it left is to do")
	assert.Equal(t, &RowBatch{Task: task, Units: 1, Released: []ReleasedUnit{{Key: axios, Tag: 3, Reason: reason}}},
		row.Batch, "and says why")

	// A batch of what it left takes it on; what the first did it leaves out, and why.
	b2, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), []string{axios, lodashWeb()})
	require.NoError(t, err)
	assert.Equal(t, []string{axios}, unitKeys(b2.Units))
	require.Len(t, b2.LeftOut, 1)
	assert.Equal(t, "Its fix's pull request #215 is open.", b2.LeftOut[0].Reason)
}

func TestAUnitDoneInASessionWithNoPullRequestYetIsLeftOutOfAnotherBatch(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	task := "sec-example-api-20261128"

	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosLeft), false)
	r.follow(t)

	assert.Equal(t, BatchStopped, followedBatch(t, r.freshView(t)).Stage, "its session ended, no pull request known")

	lodash := unitOf(t, planOf(t, r, exampleAPI()), lodashWeb())
	assert.Equal(t, RowFixing, lodash.State, "its batch's until it resolves or gives it back, not to do")
	assert.Equal(t, task, lodash.DoneIn)
	assert.Empty(t, lodash.ClaimedBy)
	assert.False(t, lodash.Batchable, "its session did it: no other batch takes it on")
	assert.False(t, lodash.Ticked)

	b, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), []string{lodashWeb(), axios})
	require.NoError(t, err)
	assert.Equal(t, []string{axios}, unitKeys(b.Units))
	require.Len(t, b.LeftOut, 1)
	assert.Equal(t, "The batch "+task+" already did it.", b.LeftOut[0].Reason)
}

// exampleCard is example-api's card in the repository lens, read by a Service started again
// over the rig's database, and the posture, the same in either lens and the sum of each's
// cards (postureOfBoth). The rig is left in the repository lens.
func (r *rig) exampleCard(t *testing.T) (RepoCard, Posture) {
	t.Helper()

	r.restart()
	posture := postureOfBoth(t, r)

	return repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI()), posture
}

// claimedAs is how u, a unit a batch took on, reads: its state, and the batch it is claimed
// by and done in.
func claimedAs(u UnitSummary) [3]string {
	return [3]string{string(u.State), u.ClaimedBy, u.DoneIn}
}

func TestEachMomentOfABatchReadsTheSameOnItsRepositorysCard(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	task := "sec-example-api-20261128"
	fixing := string(RowFixing)

	// Launched: every unit it took on is Fixing, claimed by it, none done yet.
	card, launched := r.exampleCard(t)
	assert.Equal(t, &RowBatch{Task: task, Units: 3, Released: []ReleasedUnit{}}, card.Batch, "0 of 3")
	assert.Equal(t, EdgeAgent, card.Edge)

	for _, key := range []string{lodashWeb(), loggingRule, axios} {
		assert.Equal(t, [3]string{fixing, task, ""}, claimedAs(summaryOf(t, card, key)), key)
	}

	// Working: what it ticks is done in its session, and still Fixing until the batch resolves.
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosLeft), false)
	r.follow(t)

	card, posture := r.exampleCard(t)
	assert.Equal(t, 1, card.Batch.Done, "1 of 3")
	assert.Equal(t, [3]string{fixing, "", task}, claimedAs(summaryOf(t, card, lodashWeb())), "done in session")
	assert.Equal(t, [3]string{fixing, task, ""}, claimedAs(summaryOf(t, card, axios)))
	assert.Equal(t, [2]int{launched.Fixing, launched.ToDo}, [2]int{posture.Fixing, posture.ToDo},
		"a unit done in its session still counts as Fixing, in either lens")

	// Needs approval: the same.
	waiting := r.sessionNow(true, false)
	waiting.NeedsYou = true
	r.live.set(waiting)

	card, posture = r.exampleCard(t)
	assert.Equal(t, 1, card.Batch.Done)
	assert.Equal(t, EdgeAgent, card.Edge)
	assert.Equal(t, launched.Fixing, posture.Fixing)

	// Ended, its pull request open, every line ticked: each unit follows the pull request, and
	// no next pass is offered while it is open.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)
	r.setPull(t, PullOpen)

	card, posture = r.exampleCard(t)
	assert.Equal(t, &RowBatch{Task: task, Units: 3, Done: 3, Released: []ReleasedUnit{}}, card.Batch, "3 of 3")
	assert.Equal(t, [3]string{string(RowFixOpen), "", task}, claimedAs(summaryOf(t, card, axios)))
	assert.Contains(t, card.Pulls, 215)
	assert.Nil(t, card.Next)
	assert.Equal(t, launched.Fixing-3, posture.Fixing)

	// Merged: the card offers the next pass, as the view does.
	r.setPull(t, PullMerged)

	r.restart()
	v := inRepoLens(t, r)
	require.Len(t, v.Passes, 1)
	assert.Equal(t, &v.Passes[0], repoCardOf(t, repoCardsIn(v.Shown.Open), exampleAPI()).Next)
}

func TestWhatABatchGaveBackReadsToDoOnItsRepositorysCard(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	task := "sec-example-api-20261128"
	reason := "1.7.4 drops the adapter web/src/api.ts uses"
	_, launched := r.exampleCard(t)

	// Ended, its pull request open, two lines ticked and one left with why.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.follow(t)
	r.setPull(t, PullOpen)

	card, posture := r.exampleCard(t)
	left := []ReleasedUnit{{Key: axios, Tag: 3, Reason: reason}}
	assert.Equal(t, &RowBatch{Task: task, Units: 3, Done: 2, Released: left}, card.Batch, "2 fixed · 1 couldn't")

	axiosUnit := summaryOf(t, card, axios)
	assert.Equal(t, RowToDo, axiosUnit.State, "back to To do")
	assert.Equal(t, [3]string{"", task, reason}, [3]string{axiosUnit.ClaimedBy, axiosUnit.ReleasedBy, axiosUnit.Reason})
	assert.Equal(t, launched.ToDo+1, posture.ToDo, "a unit given back counts as To do, in either lens")
	assert.Equal(t, launched.Fixing-3, posture.Fixing, "the two it did follow its pull request")

	// The fix lens's row of it says the same, unit and row.
	byFix, err := r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	row := rowOf(t, byFix, "dependabot:npm/axios", exampleAPI())
	require.Len(t, row.Units, 1)
	assert.Equal(t, [3]string{"", task, reason}, [3]string{row.Units[0].DoneIn, row.Units[0].ReleasedBy, row.Units[0].Reason})
	assert.Equal(t, card.Batch.Released, row.Batch.Released)
}
