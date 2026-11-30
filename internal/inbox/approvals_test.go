package inbox

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
)

// approvalHead is the head commit whose held runs the tests approve.
const approvalHead = "abc123"

// heldFork is a fork's pull request at approvalHead with no checks, its four runs held for
// the user's approval and a run a review started held on GitHub beside them.
func heldFork() github.ItemDetails {
	d := noChecks()
	d.HeadOID = approvalHead
	d.Checks.Held = []github.HeldRun{{Workflow: "CI"}, {Workflow: "CodeQL"}, {Workflow: "Lint"}, {Workflow: "Build"}, trigger()}
	d.Checks.Awaiting, d.Checks.AwaitingOnGitHub = 4, 1

	return d
}

// approvedNoChecks is heldFork once the user approved its four runs, before GitHub created
// their checks: no checks, and only the run on GitHub still held.
func approvedNoChecks() github.ItemDetails {
	d := noChecks()
	d.HeadOID = approvalHead
	d.Checks.Held = []github.HeldRun{trigger()}
	d.Checks.AwaitingOnGitHub = 1

	return d
}

// quiet is the fork's pull request #1, still open, with details d, its last activity days
// ago, as GitHub answers for it now: approving its runs moves no activity.
func quiet(d github.ItemDetails) *github.ItemUpdate {
	it := pr(1, "OWNER", true)
	it.State = github.StateOpen

	return &github.ItemUpdate{Found: true, Item: it, Details: d, RateLimit: itemRate()}
}

// approvalHarness refreshes an inbox of #1, a fork's pull request quiet for days whose
// head's details are d, and #2, with its checks passed, and returns the harness and #1's ID.
func approvalHarness(t *testing.T, d github.ItemDetails) (*harness, int64) {
	t.Helper()

	h := newHarness(t)
	h.client.inbox = fetched([]github.Item{pr(1, "OWNER", true), pr(2, "OWNER", false)}, nil, nil)
	h.client.details = map[string]github.ItemDetails{nodeID(1): d, nodeID(2): prDetails()}

	snap := h.refresh(t)

	return h, itemByNumber(t, snap.ReviewRequested, 1).ID
}

// approveHeld has the Actor record the user's approval of the held runs of the pull request
// with id on approvalHead, and returns the snapshot it answers with.
func approveHeld(t *testing.T, h *harness, id int64) Snapshot {
	t.Helper()

	snap, err := NewActor(h.svc).Act(t.Context(), id, func(context.Context, github.Token, PullTarget) (Acted, error) {
		return Acted{RunsApproved: true, RunsHead: approvalHead}, nil
	})
	require.NoError(t, err)

	return snap
}

// readAgain has the Actor store update as the review sheet's read of the pull request with
// id, and returns the snapshot it answers with.
func readAgain(t *testing.T, h *harness, id int64, update *github.ItemUpdate) Snapshot {
	t.Helper()

	snap, err := NewActor(h.svc).ReadPull(t.Context(), id,
		func(context.Context, github.Token, PullTarget) (PullRead, error) {
			return PullRead{Update: update}, nil
		})
	require.NoError(t, err)

	return snap
}

// checksOf is the checks the card of the pull request number in Review requested shows.
func checksOf(t *testing.T, snap Snapshot, number int) Checks {
	t.Helper()

	return itemByNumber(t, snap.ReviewRequested, number).Details.Checks
}

func TestApprovedRunsReadAsRunningUntilTheirChecksCome(t *testing.T) {
	t.Parallel()

	h, id := approvalHarness(t, heldFork())

	snap := approveHeld(t, h, id)
	assert.Equal(t, 4, checksOf(t, snap, 1).Awaiting, "until a read, the card holds the runs as GitHub last said")

	snap = readAgain(t, h, id, quiet(approvedNoChecks()))
	assert.Equal(t, Checks{State: github.RollupPending}, checksOf(t, snap, 1),
		"the sheet's read finds no checks yet, and the card shows them running, as GitHub is about to")
	assert.Equal(t, checksPassed, checksOf(t, snap, 2).State, "another card is as it was")

	kept := h.svc.snapshots.load()
	require.NotNil(t, kept)
	require.NotNil(t, kept.snap)
	assert.Empty(t, itemByNumber(t, kept.snap.ReviewRequested, 1).Details.Checks.State,
		"the snapshot kept holds what is stored; the mark is run state")

	h.clock.Advance(FollowInterval)
	h.client.items = map[string]*github.ItemUpdate{nodeID(1): quiet(approvedNoChecks())}

	require.NoError(t, h.svc.refreshRunning(t.Context()))
	assert.Equal(t, [][]string{{nodeID(1)}}, h.client.itemsIDs,
		"followed, though it was last active days ago and a run is still held on GitHub")

	running := approvedNoChecks()
	running.Checks.State, running.Checks.Pending = github.RollupPending, 4
	h.client.items[nodeID(1)] = quiet(running)
	h.clock.Advance(FollowInterval)

	require.NoError(t, h.svc.refreshRunning(t.Context()))
	require.Len(t, h.client.itemsIDs, 2)

	snap, err := h.svc.Snapshot(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Checks{State: github.RollupPending, Pending: 4}, checksOf(t, snap, 1),
		"the card shows the checks GitHub created")

	passed := approvedNoChecks()
	passed.Checks.State, passed.Checks.Passed = checksPassed, 4
	h.client.items[nodeID(1)] = quiet(passed)
	h.clock.Advance(FollowInterval)

	require.NoError(t, h.svc.refreshRunning(t.Context()))
	require.Len(t, h.client.itemsIDs, 3)

	h.clock.Advance(followUnchecked)
	require.NoError(t, h.svc.refreshRunning(t.Context()))
	assert.Len(t, h.client.itemsIDs, 3, "once its checks ended and the approval is over, a round asks GitHub nothing")

	snap, err = h.svc.Snapshot(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Checks{State: checksPassed, Passed: 4}, checksOf(t, snap, 1))
}

func TestAnApprovalWhoseChecksNeverComeEnds(t *testing.T) {
	t.Parallel()

	h, id := approvalHarness(t, heldFork())
	approveHeld(t, h, id)
	readAgain(t, h, id, quiet(approvedNoChecks()))
	h.client.items = map[string]*github.ItemUpdate{nodeID(1): quiet(approvedNoChecks())}

	for round := 1; round <= 3; round++ {
		h.clock.Advance(FollowInterval)
		require.NoError(t, h.svc.refreshRunning(t.Context()))
		require.Len(t, h.client.itemsIDs, round, "read every round while the approval holds")
	}

	snap, err := h.svc.Snapshot(t.Context())
	require.NoError(t, err)
	assert.Equal(t, github.RollupPending, checksOf(t, snap, 1).State)

	h.clock.Advance(FollowInterval)
	calls := h.events.Count()

	require.NoError(t, h.svc.refreshRunning(t.Context()))
	assert.Len(t, h.client.itemsIDs, 3, "past followUnchecked, a round asks GitHub nothing")
	assert.Equal(t, calls+1, h.events.Count(), "but tells the window, so the card shows no checks again")

	snap, err = h.svc.Snapshot(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Checks{}, checksOf(t, snap, 1), "GitHub never created them, so the card says so")

	h.clock.Advance(FollowInterval)
	require.NoError(t, h.svc.refreshRunning(t.Context()))
	assert.Equal(t, calls+1, h.events.Count(), "the window hears of it once")
}

func TestAnApprovalMarksOnlyTheHeadItApproved(t *testing.T) {
	t.Parallel()

	h, id := approvalHarness(t, heldFork())
	approveHeld(t, h, id)

	pushed := approvedNoChecks()
	pushed.HeadOID = "def456"

	snap := readAgain(t, h, id, quiet(pushed))
	assert.Equal(t, Checks{}, checksOf(t, snap, 1),
		"a push since brings a head whose checks the approval says nothing of")
}

func TestAnApprovalBesideOtherChecksIsFollowedAsTheyAre(t *testing.T) {
	t.Parallel()

	// Another app's check passed on the head while the workflow runs waited.
	held := heldFork()
	held.Checks.State, held.Checks.Passed = checksPassed, 1
	h, id := approvalHarness(t, held)
	approveHeld(t, h, id)

	started := approvedNoChecks()
	started.Checks.State, started.Checks.Passed = checksPassed, 1

	snap := readAgain(t, h, id, quiet(started))
	assert.Equal(t, Checks{State: checksPassed, Passed: 1}, checksOf(t, snap, 1),
		"a card with checks shows them as they are")

	h.clock.Advance(FollowInterval)
	h.client.items = map[string]*github.ItemUpdate{nodeID(1): quiet(started)}

	require.NoError(t, h.svc.refreshRunning(t.Context()))
	assert.Equal(t, [][]string{{nodeID(1)}}, h.client.itemsIDs, "and is followed until the approved runs' checks come")
}

func TestApprovedRunsLetGoOfAnApprovalOnceItIsOver(t *testing.T) {
	t.Parallel()

	var a approvedRuns

	at := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

	ids, over := a.follow(at)
	assert.Empty(t, ids)
	assert.False(t, over)

	a.add(2, "", at)
	a.add(1, approvalHead, at.Add(time.Minute))

	ids, over = a.follow(at.Add(followUnchecked - time.Second))
	assert.Equal(t, []int64{1, 2}, ids)
	assert.False(t, over)

	ids, over = a.follow(at.Add(followUnchecked))
	assert.Equal(t, []int64{1}, ids)
	assert.True(t, over, "the first is over")

	later := at.Add(followUnchecked + time.Minute)
	a.add(3, "", later)

	ids, over = a.follow(later)
	assert.Equal(t, []int64{3}, ids)
	assert.False(t, over, "adding the third let go of the second, over by then")
}
