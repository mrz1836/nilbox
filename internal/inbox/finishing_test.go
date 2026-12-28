package inbox

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// errNoAdvisories fails the reads of what is left.
var errNoAdvisories = errors.New("the advisories can't be read")

// fakeFinishes says what is left of advisories, by their private fork.
type fakeFinishes struct {
	left map[string]Finishing
	err  error

	// merged is what the inbox knew of each fork's merge as it asked.
	merged map[string]time.Time
}

func (f *fakeFinishes) Finishing(_ context.Context, fork repo.Name, merged time.Time) (Finishing, bool, error) {
	if f.merged == nil {
		f.merged = map[string]time.Time{}
	}

	f.merged[fork.Key()] = merged
	got, ok := f.left[fork.Key()]

	return got, ok, f.err
}

// forkName is the private fork of the tests' advisory.
func forkName() repo.Name { return repo.Name{Owner: acmeOrg, Repo: advisoryFork} }

// finishRig is a Service whose inbox holds a merged pull request of the private fork, #2,
// with an older one, #1, and an ordinary pull request of the user's, #7, over finishes that
// say the advisory waits on a release.
type finishRig struct {
	svc      *Service
	finishes *fakeFinishes
	clock    *testutil.Clock
	events   *testutil.Events
	first    int64
	fix      int64
	mine     int64
}

func newFinishRig(t *testing.T, edit func(items []FixtureItem)) *finishRig {
	t.Helper()

	const viewer = "octo-user"

	pull := func(name string, number int, at time.Time) FixtureItem {
		return FixtureItem{
			IsPR: true, NodeID: name + "#" + strconv.Itoa(number), Number: number, Title: "Bound the read",
			CreatedAt: forkPullAt, UpdatedAt: at, RepoOwner: acmeOrg, RepoName: name, AuthorLogin: "octo-other",
			State:   github.StateOpen,
			Details: &github.ItemDetails{HeadOID: "head"},
		}
	}

	items := []FixtureItem{
		pull(advisoryFork, 1, forkPullAt), pull(advisoryFork, 2, forkPullAt.Add(30*time.Minute)),
		pull("example-api", 7, forkPullAt.Add(time.Hour)),
	}
	items[1].State = github.StateMerged
	items[2].Authored = true

	if edit != nil {
		edit(items)
	}

	db := testutil.DB(t)
	clk := testutil.NewClock(forkPullAt.Add(2 * time.Hour))

	ids, err := StoreFixture(t.Context(), db, Fixture{Viewer: viewer, At: forkPullAt, Items: items})
	require.NoError(t, err)

	r := &finishRig{
		finishes: &fakeFinishes{left: map[string]Finishing{forkName().Key(): {
			Step: FinishRelease, MergedAt: forkPullAt.Add(30 * time.Minute), At: forkPullAt.Add(30 * time.Minute),
		}}},
		clock: clk, events: &testutil.Events{}, first: ids[0], fix: ids[1], mine: ids[2],
	}
	r.svc = NewService(Config{Pool: db, Clock: clk, Events: r.events, Finishing: r.finishes})
	require.NoError(t, r.svc.prefs.Set(t.Context(), prefViewer, viewer))

	return r
}

// snap is the inbox as the window reads it.
func (r *finishRig) snap(t *testing.T) Snapshot {
	t.Helper()

	snap, err := r.svc.Snapshot(t.Context())
	require.NoError(t, err)

	return snap
}

// ids are the items of l, in order.
func ids(l List) []int64 {
	out := make([]int64, 0, len(l.Items))
	for _, it := range l.Items {
		out = append(out, it.ID)
	}

	return out
}

func TestAnAdvisoryLeftToFinishHasOneCardInYours(t *testing.T) {
	t.Parallel()

	r := newFinishRig(t, nil)
	snap := r.snap(t)

	assert.Empty(t, snap.ReviewRequested.Items)
	assert.Equal(t, []int64{r.mine, r.fix}, ids(snap.Yours), "one card, the merged one's, by its last activity")
	assert.Equal(t, 2, snap.Yours.Shown)
	assert.Equal(t, 2, snap.NeedsYou(r.clock.Now()), "it counts as anything of the user's")

	it := snap.Yours.Items[1]
	assert.Equal(t, &Finish{Step: FinishRelease, Says: "Release the fix", MergedAt: "2026-12-28T08:30:00Z"}, it.Finish)
	assert.Equal(t, "GHSA-2c3f-4g5h-6j7m", it.Advisory)
	assert.Equal(t, "acme-org/example-repo", it.AdvisoryRepo)
	assert.Equal(t, "https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m", it.URL)
	assert.Equal(t, "2026-12-28T08:30:00Z", it.UpdatedAt, "the merge is its last activity")
	assert.Equal(t, ReviewRequestNone, it.ReviewRequest)
	assert.Nil(t, snap.Yours.Items[0].Finish, "no other item has one")
	assert.Equal(t, forkPullAt.Add(30*time.Minute), r.finishes.merged[forkName().Key()], "the merge the inbox knows")

	// A read that says when it merged is believed over its last activity.
	at := forkPullAt.Add(20 * time.Minute)
	_, err := r.svc.db.ExecContext(t.Context(), "UPDATE items SET closed_at = ? WHERE id = ?", at, r.fix)
	require.NoError(t, err)
	AdvisoriesChanged(r.svc)
	r.snap(t)
	assert.Equal(t, at, r.finishes.merged[forkName().Key()])
}

func TestTheAdvisorysCardMovesOnAndGoesOnceItIsOver(t *testing.T) {
	t.Parallel()

	r := newFinishRig(t, nil)
	r.snap(t)

	// A release came out: the card moves on, up the list, and reads as news.
	require.NoError(t, r.svc.MarkSeen(t.Context(), []int64{r.fix}))
	assert.False(t, r.snap(t).Yours.Items[1].Unread)

	r.finishes.left[forkName().Key()] = Finishing{Step: FinishVersions, MergedAt: forkPullAt, At: forkPullAt.Add(3 * time.Hour)}
	assert.Equal(t, FinishRelease, r.snap(t).Yours.Items[1].Finish.Step, "the kept snapshot, until told")

	told := r.events.Count()

	AdvisoriesChanged(r.svc)
	assert.Equal(t, told+1, r.events.Count(), "the window and the menu bar hear")

	snap := r.snap(t)
	assert.Equal(t, []int64{r.fix, r.mine}, ids(snap.Yours))
	assert.Equal(t, "Set the versions", snap.Yours.Items[0].Finish.Says)
	assert.True(t, snap.Yours.Items[0].Unread)

	// Published: nothing is left, and the card goes.
	delete(r.finishes.left, forkName().Key())
	AdvisoriesChanged(r.svc)
	assert.Equal(t, []int64{r.mine}, ids(r.snap(t).Yours))
}

func TestTheAdvisorysCardIsSetAsideAsAnyItems(t *testing.T) {
	t.Parallel()

	r := newFinishRig(t, nil)

	snap, err := r.svc.Snooze(t.Context(), r.fix, 1)
	require.NoError(t, err)
	assert.Equal(t, 1, snap.NeedsYou(r.clock.Now()))
	assert.Equal(t, 2, snap.NeedsYou(r.clock.Now().Add(25*time.Hour)), "it comes back on its own")

	snap, err = r.svc.Dismiss(t.Context(), r.fix)
	require.NoError(t, err)
	assert.Equal(t, 1, snap.NeedsYou(r.clock.Now().Add(25*time.Hour)))

	snap, err = r.svc.Restore(t.Context(), r.fix)
	require.NoError(t, err)
	assert.Equal(t, 2, snap.NeedsYou(r.clock.Now()))

	snap, err = r.svc.Pin(t.Context(), r.fix)
	require.NoError(t, err)
	assert.Equal(t, []int64{r.fix, r.mine}, ids(snap.Yours), "pinned, it comes first")
}

func TestTheAdvisorysCardTakesThePublicRepositorysRule(t *testing.T) {
	t.Parallel()

	r := newFinishRig(t, nil)

	require.NoError(t, r.svc.prefs.Set(t.Context(), reporules.PrefMuted, `["acme-org/example-repo"]`))

	snap := r.snap(t)
	assert.Equal(t, reporules.RuleMuted, snap.Yours.Items[1].RepoRule)
	assert.Equal(t, 1, snap.NeedsYou(r.clock.Now()))
}

func TestAPullRequestStillListedGivesWayToTheAdvisorysCard(t *testing.T) {
	t.Parallel()

	// GitHub's search trails the merge: the pull request is still asked of the user.
	r := newFinishRig(t, func(items []FixtureItem) {
		items[1].State, items[1].ReviewRequested = github.StateOpen, true
	})

	snap := r.snap(t)
	assert.Empty(t, snap.ReviewRequested.Items)
	assert.Equal(t, []int64{r.mine, r.fix}, ids(snap.Yours), "never in both")

	// One opened since is still to review: it keeps its own card, whose panel says the rest.
	r.finishes.left[forkName().Key()] = Finishing{Step: FinishRelease, Open: []int{2}}
	AdvisoriesChanged(r.svc)

	snap = r.snap(t)
	assert.Equal(t, []int64{r.fix}, ids(snap.ReviewRequested))
	assert.Nil(t, snap.ReviewRequested.Items[0].Finish)
	assert.Equal(t, []int64{r.mine}, ids(snap.Yours))
}

func TestTheInboxKeepsItsListsWhenTheAdvisoriesCantBeRead(t *testing.T) {
	t.Parallel()

	r := newFinishRig(t, nil)
	r.finishes.err = errNoAdvisories

	assert.Equal(t, []int64{r.mine}, ids(r.snap(t).Yours))
}

func TestForkPulls(t *testing.T) {
	t.Parallel()

	r := newFinishRig(t, nil)
	st := NewStore(r.svc.db, r.clock)

	got, err := st.ForkPulls(t.Context(), []repo.Name{{Owner: "ACME-org", Repo: advisoryFork}})
	require.NoError(t, err)
	assert.ElementsMatch(t, []int64{r.first, r.fix}, got, "GitHub's names ignore case")

	got, err = st.ForkPulls(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestFinishStepsSayTheNextMove(t *testing.T) {
	t.Parallel()

	for step, says := range map[FinishStep]string{
		FinishAccept: "Accept the report", FinishRelease: "Release the fix", FinishVersions: "Set the versions",
		FinishPublish: "Publish the advisory",
	} {
		assert.Equal(t, says, step.Says())
	}
}
