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

	r.live.set(r.sessionNow(false, false))
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosLeft), false)
	r.follow(t)

	assert.Equal(t, BatchStopped, followedBatch(t, r.freshView(t)).Stage, "no session at work, no pull request known")

	lodash := unitOf(t, planOf(t, r, exampleAPI()), lodashWeb())
	assert.Equal(t, RowToDo, lodash.State, "its session idle and no pull request known, as any fix's")
	assert.Equal(t, task, lodash.DoneIn)
	assert.False(t, lodash.Batchable, "but its session did it: no other batch takes it on")
	assert.False(t, lodash.Ticked)

	b, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), []string{lodashWeb(), axios})
	require.NoError(t, err)
	assert.Equal(t, []string{axios}, unitKeys(b.Units))
	require.Len(t, b.LeftOut, 1)
	assert.Equal(t, "The batch "+task+" already did it.", b.LeftOut[0].Reason)
}
