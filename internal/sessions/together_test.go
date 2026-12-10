package sessions_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// together is a ledger whose sessions end when a test says, and the Together over it, whose
// clock stands at endedNow until a test moves it.
type together struct {
	store  *sessions.Store
	clock  *testutil.Clock
	follow *toggle
	events *testutil.Events
	svc    *sessions.Together
}

// endedNow is where the clock of a together stands: a day after launched.
func endedNow() time.Time {
	return launched().Add(24 * time.Hour)
}

func newTogether(t *testing.T) *together {
	t.Helper()

	tg := &together{
		store: sessions.NewStore(testutil.DB(t)), clock: testutil.NewClock(endedNow()), follow: &toggle{on: true},
		events: &testutil.Events{},
	}
	tg.svc = sessions.NewTogether(sessions.Config{
		Store: tg.store, Clock: tg.clock, Switch: tg.follow, Events: tg.events, Home: "/srv",
	})

	return tg
}

// inFolder is a Claude session on pull request number in a worktree of its own, pr-<number>.
func inFolder(id string, number int) sessions.Record {
	r := record(id, number)
	r.Worktree = "pr-" + strconv.Itoa(number)
	r.Dir = "/srv/wt/example-repo/" + r.Worktree

	return r
}

// add records r as launched.
func (tg *together) add(t *testing.T, r sessions.Record) {
	t.Helper()

	require.NoError(t, tg.store.Insert(t.Context(), r))
}

// end ends the session id at at.
func (tg *together) end(t *testing.T, id string, at time.Time) {
	t.Helper()

	_, err := tg.store.Apply(t.Context(), at, []sessions.Observation{{ID: id, State: sessions.StateEnded}})
	require.NoError(t, err)
}

// ended records r and ends it ago before endedNow.
func (tg *together) ended(t *testing.T, r sessions.Record, ago time.Duration) {
	t.Helper()

	tg.add(t, r)
	tg.end(t, r.ID, endedNow().Add(-ago))
}

// resume records a session that carries on the conversation of id, in its folder (number's),
// as the app's Resume does, launched ago before endedNow.
func (tg *together) resume(t *testing.T, id string, number int, ago time.Duration) {
	t.Helper()

	again := inFolder(id+"-again", number)
	again.AgentSessionID, again.ResumedFrom, again.LaunchedAt = id, id, endedNow().Add(-ago)
	tg.add(t, again)
}

// ids returns the IDs of what EndedTogether returns now, in its order.
func (tg *together) ids(t *testing.T) []string {
	t.Helper()

	got, err := tg.svc.EndedTogether(t.Context())
	require.NoError(t, err)
	require.NotNil(t, got, "the window gets [], never null")

	out := make([]string, 0, len(got))
	for _, s := range got {
		out = append(out, s.ID)
	}

	return out
}

func TestABurstOfSessionsEndedTogetherIsReturnedNewestEndFirst(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("a", 1), 10*time.Minute)
	tg.ended(t, inFolder("b", 2), 10*time.Minute-50*time.Second)
	tg.ended(t, inFolder("c", 3), 10*time.Minute-100*time.Second)
	tg.ended(t, inFolder("early", 4), 20*time.Minute)

	assert.Equal(t, []string{"c", "b", "a"}, tg.ids(t), "each within 2 minutes of the last end; the one ended 10 "+
		"minutes before is not of it")

	got, err := tg.svc.EndedTogether(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "acme-org/example-repo", got[0].Repo)
	assert.Equal(t, 3, got[0].Number)
	assert.Equal(t, "~/wt/example-repo/pr-3", got[0].Dir, "as the window shows a session")
	assert.Equal(t, clock.Format(endedNow().Add(-10*time.Minute+100*time.Second)), got[0].EndedAt)
	assert.True(t, got[0].CanResume)
}

func TestABurstsEndsAllLieWithinTwoMinutesOfItsLastSoNoChainGrowsPastIt(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("a", 1), 10*time.Minute)
	tg.ended(t, inFolder("b", 2), 10*time.Minute-sessions.BurstGap)
	tg.ended(t, inFolder("c", 3), 10*time.Minute-2*sessions.BurstGap-time.Second)

	assert.Equal(t, []string{"b", "a"}, tg.ids(t), "exactly 2 minutes apart is together; c ended a second too late")

	chain := newTogether(t)
	chain.ended(t, inFolder("a", 1), 10*time.Minute)
	chain.ended(t, inFolder("b", 2), 10*time.Minute-90*time.Second)
	chain.ended(t, inFolder("c", 3), 10*time.Minute-180*time.Second)

	assert.Equal(t, []string{"c", "b"}, chain.ids(t), "a ended 90 seconds before b, but 3 minutes before c")
}

func TestASingleEndedSessionIsNoBurst(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	assert.Empty(t, tg.ids(t), "none at all is [] too")

	tg.ended(t, inFolder("a", 1), time.Minute)
	tg.ended(t, inFolder("b", 2), 10*time.Minute)

	assert.Empty(t, tg.ids(t), "two that ended 9 minutes apart")
}

func TestOnlyTheNewestBurstCounts(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("old1", 1), 2*time.Hour)
	tg.ended(t, inFolder("old2", 2), 2*time.Hour-time.Minute)
	tg.ended(t, inFolder("new1", 3), time.Hour)
	tg.ended(t, inFolder("new2", 4), time.Hour-30*time.Second)
	tg.ended(t, inFolder("alone", 5), 5*time.Minute)

	assert.Equal(t, []string{"new2", "new1"}, tg.ids(t), "a session that ended alone since is no burst, and hides none")
}

func TestResumingTheNewestBurstLeavesNoOlderBurstInItsPlace(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("old1", 1), 6*time.Hour)
	tg.ended(t, inFolder("old2", 2), 6*time.Hour-time.Minute)
	tg.ended(t, inFolder("new1", 3), time.Hour)
	tg.ended(t, inFolder("new2", 4), time.Hour-30*time.Second)
	tg.ended(t, inFolder("new3", 5), time.Hour-40*time.Second)

	require.Equal(t, []string{"new3", "new2", "new1"}, tg.ids(t))

	tg.resume(t, "new3", 5, 10*time.Minute)
	tg.resume(t, "new2", 4, 9*time.Minute)

	assert.Equal(t, []string{"new1"}, tg.ids(t), "one left for the user to resume, as one held back is, keeps it shown")

	tg.resume(t, "new1", 3, 8*time.Minute)

	assert.Empty(t, tg.ids(t), "every one resumed: the burst from 6 hours before doesn't take its place")

	// A resumed session that ends alone later is no burst of its own either.
	tg.end(t, "new1-again", endedNow().Add(-time.Minute))
	assert.Empty(t, tg.ids(t))
}

func TestASessionResumedOrSupersededSinceDropsOut(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		tg.ended(t, inFolder(id, i+1), 10*time.Minute-time.Duration(i)*10*time.Second)
	}

	require.Equal(t, []string{"e", "d", "c", "b", "a"}, tg.ids(t))

	// a is resumed: its conversation runs again in its folder.
	tg.resume(t, "a", 1, time.Minute)

	// b is superseded: a newer session of its folder launched since, and ended long before.
	newer := inFolder("b-newer", 2)
	newer.LaunchedAt = launched().Add(time.Minute)
	tg.add(t, newer)
	tg.end(t, "b-newer", launched().Add(2*time.Minute))

	// c's folder holds another session that hasn't ended, another conversation.
	busy := inFolder("c-busy", 3)
	busy.LaunchedAt = launched().Add(-time.Hour)
	tg.add(t, busy)

	// d's conversation carries on in another folder.
	elsewhere := inFolder("d-elsewhere", 40)
	elsewhere.AgentSessionID = "d"
	tg.add(t, elsewhere)

	assert.Equal(t, []string{"e"}, tg.ids(t), "only e is left to resume")
}

func TestASessionEndedMoreThanADayAgoDropsOut(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("a", 1), sessions.ReviveWindow+30*time.Second)
	tg.ended(t, inFolder("b", 2), sessions.ReviveWindow-30*time.Second)
	tg.ended(t, inFolder("c", 3), sessions.ReviveWindow-60*time.Second)

	assert.Equal(t, []string{"c", "b"}, tg.ids(t), "a ended more than a day ago")

	tg.clock.Advance(time.Minute)
	assert.Empty(t, tg.ids(t), "b is over a day old now, and c alone is no burst")
}

func TestBackgroundRunsAndRepositoriesNeverEndTogetherAndAnUnnamedSessionIsNeverResumed(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)

	run := inFolder("run", 1)
	run.RunID, run.Terminal = 7, ""
	tg.add(t, run)
	_, _, err := tg.store.SetRunState(t.Context(), "run", sessions.RunUpdate{State: sessions.StateEnded},
		endedNow().Add(-5*time.Minute))
	require.NoError(t, err)

	tg.ended(t, repoRecord("repo"), 5*time.Minute-10*time.Second)
	tg.ended(t, inFolder("item", 4), 5*time.Minute-20*time.Second)

	assert.Empty(t, tg.ids(t), "a background run's and a repository's ended beside it, but neither ends together")

	unnamed := inFolder("unnamed", 3)
	unnamed.AgentSessionID = ""
	tg.ended(t, unnamed, 5*time.Minute-30*time.Second)

	assert.Equal(t, []string{"item"}, tg.ids(t), "a session the agent never named ended with it, and can't be resumed")
}

func TestADismissedBurstDropsOutUntilANewerBurst(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("a", 1), 30*time.Minute)
	tg.ended(t, inFolder("b", 2), 30*time.Minute-time.Minute-time.Second/2)

	got, err := tg.svc.EndedTogether(t.Context())
	require.NoError(t, err)
	require.Len(t, got, 2)

	require.NoError(t, tg.svc.Dismiss(t.Context(), got[0].EndedAt))
	assert.Equal(t, []event.Event{event.SessionsUpdated{}}, tg.events.All(), "the window and the menu bar are told")
	assert.Empty(t, tg.ids(t), "dismissed, though the window got b's end to the second alone")

	tg.ended(t, inFolder("c", 3), 30*time.Minute-2*time.Minute)
	assert.Empty(t, tg.ids(t), "a session that ends alone after a dismissed burst doesn't bring it back")

	require.NoError(t, tg.svc.Dismiss(t.Context(), clock.Format(endedNow().Add(-time.Hour))))
	assert.Empty(t, tg.ids(t), "a dismissal never goes back in time")

	tg.ended(t, inFolder("d", 4), 5*time.Minute)
	tg.ended(t, inFolder("e", 5), 4*time.Minute)
	assert.Equal(t, []string{"e", "d"}, tg.ids(t), "a newer burst comes back, and the dismissed one doesn't with it")

	require.ErrorIs(t, tg.svc.Dismiss(t.Context(), "yesterday"), sessions.ErrInvalidEnd)
	assert.Equal(t, []string{"e", "d"}, tg.ids(t))
}

func TestNoSessionsEndTogetherWhileSessionsAreNotFollowed(t *testing.T) {
	t.Parallel()

	tg := newTogether(t)
	tg.ended(t, inFolder("a", 1), 5*time.Minute)
	tg.ended(t, inFolder("b", 2), 4*time.Minute)

	tg.follow.set(false)
	assert.Empty(t, tg.ids(t), "what the ledger holds may be stale")

	tg.follow.set(true)
	assert.Equal(t, []string{"b", "a"}, tg.ids(t))
}

func TestEndedTogetherSaysWhenItCantBeRead(t *testing.T) {
	t.Parallel()

	switchFails := sessions.NewTogether(sessions.Config{Store: seeded(t), Switch: &toggle{err: assert.AnError}})
	_, err := switchFails.EndedTogether(t.Context())
	require.ErrorIs(t, err, assert.AnError)

	storeFails := sessions.NewTogether(sessions.Config{Store: sessions.NewStore(testutil.ClosedDB(t))})
	_, err = storeFails.EndedTogether(t.Context())
	require.ErrorContains(t, err, "read the sessions that ended")
}
