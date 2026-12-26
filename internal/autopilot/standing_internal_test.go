package autopilot

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/autopilot/catalog"
)

func TestMatchStandingsSaysWhereEachStands(t *testing.T) {
	t.Parallel()

	r := newCmdRig(t, EngineConfig{})
	id := r.checks()
	waiting := r.match(id, StateWaiting, BlockAsk, step(catalog.StepNotify, ""))
	done := r.match(id, StateDone, "", step(catalog.StepNotify, ""))

	got, err := MatchStandings(t.Context(), r.svc, []int64{waiting, done, 999})
	require.NoError(t, err)
	assert.Equal(t, map[int64]MatchStanding{
		waiting: {State: StateWaiting, CreatedAt: cmdNow().UTC()},
		done:    {State: StateDone, CreatedAt: cmdNow().UTC(), ClosedAt: cmdNow().Add(-time.Hour).UTC()},
	}, got, "one the ledger doesn't hold is left out")

	// The user gives their OK, as the Autopilot tab's Approve does.
	require.NoError(t, r.e.approve(t.Context(), waiting))

	got, err = MatchStandings(t.Context(), r.svc, []int64{waiting})
	require.NoError(t, err)
	assert.Equal(t, StateQueued, got[waiting].State, "it no longer waits for them")

	got, err = MatchStandings(t.Context(), r.svc, nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	require.NoError(t, r.db.Close())

	_, err = MatchStandings(t.Context(), r.svc, []int64{waiting})
	require.Error(t, err)
}

func TestOpenProblemsAreTheKeysOfTheNoticesOfThoseThatStillHold(t *testing.T) {
	t.Parallel()

	r := newCmdRig(t, EngineConfig{})

	got, err := OpenProblems(t.Context(), r.svc)
	require.NoError(t, err)
	assert.Empty(t, got, "none before the engine ran")

	p := Problem{Key: "3:search_failed:abc", RoutineID: 3, Kind: ProblemSearchFailed, Since: cmdNow().Add(time.Nanosecond), Told: true}
	require.NoError(t, writeEngineState(t.Context(), r.e.prefs, engineState{Problems: []Problem{p}}))

	got, err = OpenProblems(t.Context(), r.svc)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{problemNoticeKey(p): true}, got, "the key its notice was told with, read back")

	require.NoError(t, r.db.Close())

	_, err = OpenProblems(t.Context(), r.svc)
	require.Error(t, err)
}
