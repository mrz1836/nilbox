package devtools_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/sensitive"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The sample inbox read by the inbox itself: a real inbox.Service over a fresh database,
// its clock the samples' own, keeping its contract with GitHub as the inbox reads it.

// smallInbox is the size of the sample inbox the tests read when a full one would only
// take longer: ten items a list, the pull requests whose checks run at the start among
// them.
const smallInbox = 30

// arrivalLog records the arrivals an inbox tells.
type arrivalLog struct {
	mu   sync.Mutex
	told []inbox.Arrival
}

// Arrived records arrivals.
func (l *arrivalLog) Arrived(_ context.Context, arrivals []inbox.Arrival) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.told = append(l.told, arrivals...)
}

// all are the arrivals told so far.
func (l *arrivalLog) all() []inbox.Arrival {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]inbox.Arrival{}, l.told...)
}

// sampleInboxRig is the inbox reading the sample inbox: the service, the clock both read,
// the arrivals it told, and the items it stored outside a whole refresh, in rounds.
type sampleInboxRig struct {
	svc      *inbox.Service
	clock    *testutil.Clock
	arrivals *arrivalLog
	changed  chan []int64
}

// newSampleInboxRig returns the inbox over a fresh database, reading the sample inbox of
// size items made at inboxStart.
func newSampleInboxRig(t *testing.T, size int) *sampleInboxRig {
	t.Helper()

	rig := &sampleInboxRig{
		clock: testutil.NewClock(inboxStart()), arrivals: &arrivalLog{}, changed: make(chan []int64, 16),
	}

	rig.svc = inbox.NewService(inbox.Config{
		Pool: testutil.DB(t), Tokens: devtools.SampleTokens{}, Client: newSamples(t, size, rig.clock),
		Clock: rig.clock, Arrivals: rig.arrivals,
		Changed: func(ids []int64) {
			select {
			case rig.changed <- ids:
			default:
			}
		},
	})

	return rig
}

// refresh runs a whole refresh, which must store what the samples say.
func (r *sampleInboxRig) refresh(t *testing.T) inbox.Snapshot {
	t.Helper()

	snap, err := r.svc.Refresh(t.Context())
	require.NoError(t, err)
	require.Empty(t, snap.LastError)

	return snap
}

// snapshot reads the stored inbox.
func (r *sampleInboxRig) snapshot(t *testing.T) inbox.Snapshot {
	t.Helper()

	snap, err := r.svc.Snapshot(t.Context())
	require.NoError(t, err)

	return snap
}

// shownItems are the items of both of snap's lists.
func shownItems(snap inbox.Snapshot) []inbox.Item {
	return append(append([]inbox.Item{}, snap.ReviewRequested.Items...), snap.Yours.Items...)
}

// checksIn counts the pull requests of snap by their checks' state.
func checksIn(snap inbox.Snapshot) map[string]int {
	out := map[string]int{}

	for _, it := range shownItems(snap) {
		if it.Kind == item.KindPR && it.Details != nil {
			out[it.Details.Checks.State]++
		}
	}

	return out
}

// fileStatuses counts the pull requests of snap whose files are checked by where their
// check stands.
func fileStatuses(snap inbox.Snapshot) map[sensitive.Status]int {
	out := map[sensitive.Status]int{}

	for _, it := range shownItems(snap) {
		if it.Files != nil {
			out[it.Files.Status]++
		}
	}

	return out
}

func TestTheInboxReadsTheFullSampleInboxAsItWouldGitHub(t *testing.T) {
	t.Parallel()

	rig := newSampleInboxRig(t, devtools.MaxInboxSamples)
	first := rig.refresh(t)
	assertWholeInbox(t, first)

	// A refresh checks the files of twenty pull requests at most, the rest waiting for the
	// next, each a minute after the last.
	for range 3 {
		if fileStatuses(rig.snapshot(t))[sensitive.StatusPending] == 0 {
			break
		}

		rig.clock.Advance(time.Minute)
		rig.refresh(t)
	}

	assertFilesChecked(t, rig.snapshot(t))

	// Once the checks running at the start have all settled, none runs, and one of them
	// failed.
	rig.clock.Advance(15 * time.Minute)

	settled := checksIn(rig.refresh(t))
	assert.Equal(t, 5, checksIn(first)["PENDING"], "five pull requests' checks run as the samples start")
	assert.Zero(t, settled["PENDING"])
	assert.Equal(t, checksIn(first)["FAILURE"]+1, settled["FAILURE"], "one of them failed")
	assert.Equal(t, checksIn(first)["SUCCESS"]+4, settled["SUCCESS"], "and four passed")

	last := rig.snapshot(t)
	assert.Equal(t, first.ReviewRequested.Shown, last.ReviewRequested.Shown, "nothing left the lists")
	assert.Equal(t, first.Yours.Shown, last.Yours.Shown)
	assert.Empty(t, rig.arrivals.all(), "and, nothing on GitHub having moved, nothing arrived")
}

// assertWholeInbox checks that snap, the first refresh of the full sample inbox, holds it
// all: each list every item its searches returned, none taken out as left on GitHub, and
// more beyond them, each item with its details, and the account's own.
func assertWholeInbox(t *testing.T, snap inbox.Snapshot) {
	t.Helper()

	assert.Equal(t, sampleViewer, snap.Account.Login)
	assert.Contains(t, snap.Account.Avatar, "data:image/png;base64,", "the account's picture is drawn")
	assert.Equal(t, inbox.ProjectAccessOn, snap.ProjectAccess)
	assert.Empty(t, snap.ScopeWarning)

	assert.Len(t, snap.ReviewRequested.Items, 100)
	assert.Equal(t, 100, snap.ReviewRequested.Shown)
	assert.Greater(t, snap.ReviewRequested.Total, snap.ReviewRequested.Shown, "Review requested goes on on GitHub")
	assert.Len(t, snap.Yours.Items, 200)
	assert.Equal(t, 200, snap.Yours.Shown)
	assert.Greater(t, snap.Yours.Total, snap.Yours.Shown, "and so does Yours")

	for _, it := range snap.ReviewRequested.Items {
		assert.Contains(t, []inbox.ReviewRequest{inbox.ReviewRequestYou, inbox.ReviewRequestTeam}, it.ReviewRequest, it.Number)
	}

	var authored, assigned, projects int

	for _, it := range snap.Yours.Items {
		authored += boolCount(it.Authored && it.Kind == item.KindPR)
		assigned += boolCount(it.Assigned)

		if it.Details != nil {
			projects += boolCount(len(it.Details.Projects) > 0)
		}
	}

	assert.Equal(t, 100, authored, "the user's own pull requests")
	assert.Equal(t, 100, assigned, "what is assigned to them")
	assert.Positive(t, projects, "issues show the projects they are in")

	for _, it := range shownItems(snap) {
		assert.NotNil(t, it.Details, "%s#%d has its details", it.Repo, it.Number)
	}
}

// assertFilesChecked checks that snap holds every pull request whose files are checked
// checked: some flag sensitive files of each kind the samples change, some flag none, and
// the regenerated client's could list only some of its files; none of them is the user's.
func assertFilesChecked(t *testing.T, snap inbox.Snapshot) {
	t.Helper()

	statuses := fileStatuses(snap)
	assert.Zero(t, statuses[sensitive.StatusPending], "every pull request whose files are checked is checked")
	assert.Zero(t, statuses[sensitive.StatusFailed])
	assert.Positive(t, statuses[sensitive.StatusFlagged], "some change sensitive files")
	assert.Positive(t, statuses[sensitive.StatusClear], "and some don't")
	assert.Equal(t, 1, statuses[sensitive.StatusPartial], "the regenerated client changes more files than GitHub lists")

	categories := map[string]bool{}

	for _, it := range shownItems(snap) {
		if it.Files == nil {
			continue
		}

		assert.False(t, it.Authored, "the user's own pull requests are never checked")

		for _, group := range it.Files.Groups {
			categories[group.Category] = true
		}
	}

	for _, category := range []string{sensitive.CategoryWorkflows, sensitive.CategoryAgent, sensitive.CategoryTooling} {
		assert.True(t, categories[category], "a pull request changes %s files", category)
	}
}

func TestTheChecksFollowerSeesTheSampleChecksSettle(t *testing.T) {
	t.Parallel()

	rig := newSampleInboxRig(t, smallInbox)
	require.Equal(t, 5, checksIn(rig.refresh(t))["PENDING"], "five pull requests' checks run as the samples start")

	// Three minutes in, the follower reads them again, as it reads only the pull requests
	// whose checks ran when last read, and finds the first of them settled.
	rig.clock.Advance(3 * time.Minute)

	ctx, cancel := context.WithCancel(t.Context())
	follower := inbox.NewChecksFollower(rig.svc, func(context.Context) time.Duration { return time.Hour }, nil)

	var wg sync.WaitGroup

	wg.Go(func() { follower.Run(ctx) })

	var stored []int64

	select {
	case stored = <-rig.changed:
	case <-time.After(30 * time.Second):
	}

	cancel()
	wg.Wait()

	assert.Len(t, stored, 5, "the follower read the five pull requests whose checks ran")
	assert.Equal(t, 4, checksIn(rig.snapshot(t))["PENDING"], "and one of them settled")
	assert.Empty(t, rig.arrivals.all())
}

func TestTheInboxRefreshesASampleItemOnItsOwn(t *testing.T) {
	t.Parallel()

	rig := newSampleInboxRig(t, smallInbox)
	before := rig.refresh(t)

	// The first of Review requested asks the user by name, the seventh only through a team,
	// and the first of Yours is the user's own.
	for _, it := range []inbox.Item{before.ReviewRequested.Items[0], before.ReviewRequested.Items[6], before.Yours.Items[0]} {
		snap, err := rig.svc.RefreshItem(t.Context(), it.ID)
		require.NoError(t, err)

		assert.Len(t, snap.ReviewRequested.Items, len(before.ReviewRequested.Items),
			"reading %s#%d alone leaves the lists as they were", it.Repo, it.Number)
		assert.Len(t, snap.Yours.Items, len(before.Yours.Items))
	}
}

func TestTheInboxsEditsOfTheSamplesReachNothing(t *testing.T) {
	t.Parallel()

	rig := newSampleInboxRig(t, smallInbox)
	before := rig.refresh(t)

	requested := before.ReviewRequested.Items[0]
	require.Equal(t, inbox.ReviewRequestYou, requested.ReviewRequest)

	var assigned inbox.Item

	for _, it := range before.Yours.Items {
		if it.Assigned {
			assigned = it

			break
		}
	}

	require.NotZero(t, assigned.ID)

	_, err := rig.svc.Unassign(t.Context(), assigned.ID)
	assertRefused(t, err)

	_, err = rig.svc.RemoveReviewRequest(t.Context(), requested.ID)
	assertRefused(t, err)

	_, err = rig.svc.Nudge(t.Context(), inbox.NudgeRequest{ItemID: requested.ID, Body: "Any news on this one?"})
	assertRefused(t, err)

	after := rig.snapshot(t)
	assert.Equal(t, before.ReviewRequested.Items, after.ReviewRequested.Items, "the inbox stored nothing of them")
	assert.Equal(t, before.Yours.Items, after.Yours.Items)
}

// assertRefused checks that err is the samples refusing an edit, worded for the user.
func assertRefused(t *testing.T, err error) {
	t.Helper()

	require.ErrorIs(t, err, devtools.ErrSampleEdit)
	assert.Equal(t, "Sample mode sends nothing to GitHub, so nothing was changed there.", uierr.Message(err))
}

// boolCount is 1 for true and 0 for false.
func boolCount(b bool) int {
	if b {
		return 1
	}

	return 0
}
