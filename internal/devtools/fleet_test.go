package devtools_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestTheSampleFleetHoldsTheAlertsAskedFor(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	st, err := r.samples.Set(t.Context(), true, devtools.SampleSize{Alerts: 500})
	require.NoError(t, err)
	assert.Equal(t, devtools.SamplesState{On: true, Enabled: true, Repos: 8 + 75, Open: 500}, st,
		"the curated 128 and 372 more, over one repository for every five")
	assert.Zero(t, r.gh.calls.Load(), "no request to GitHub")

	view, err := r.svc.Cards(t.Context())
	require.NoError(t, err)

	kinds, widest, advisories := map[secalerts.Kind]int{}, 0, 0

	for _, c := range view.Open {
		kinds[c.Kind]++
		widest = max(widest, len(c.Rows))

		if c.Package != nil {
			advisories = max(advisories, len(c.Package.Advisories))
		}
	}

	assert.Greater(t, kinds[secalerts.KindDependabot], 50, "packages, each a card")
	assert.Greater(t, advisories, 1, "a package's card gathers its advisories")
	assert.Greater(t, kinds[secalerts.KindSecretScanning], 40, "secrets, each a card of its own")
	assert.GreaterOrEqual(t, kinds[secalerts.KindCodeScanning], 12, "a dozen rules, each a card")
	assert.Greater(t, widest, 6, "a rule's card gathers many rows")

	states := rowsByState(view)
	for _, s := range []secalerts.RowState{
		secalerts.RowToDo, secalerts.RowMaybeFixed, secalerts.RowDependabotOpen, secalerts.RowDependabotFailed,
		secalerts.RowWaiting, secalerts.RowFixing, secalerts.RowFixOpen, secalerts.RowBumped,
	} {
		assert.Greater(t, len(states[s]), 1, "rows %s, the fleet's among them", s)
	}

	assert.Empty(t, r.notices.all(), "the samples raise no banner")
}

func TestTheSampleFleetStoresAMonthOfClosings(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	st, err := r.samples.Set(t.Context(), true, devtools.SampleSize{Alerts: 500})
	require.NoError(t, err)
	assert.Equal(t, 500, st.Open, "the closed ones count for nothing open")
	assert.Zero(t, r.gh.calls.Load(), "no request to GitHub")

	db := testutil.DBAt(t, filepath.Join(r.dir, "security-samples.db"))
	now, day := samplesNow(), 24*time.Hour
	count := func(query string, args ...any) int {
		return testutil.Column[int](t, db, query, args...)[0]
	}

	assert.Equal(t, 37, count(`SELECT COUNT(*) FROM security_alerts
		WHERE state = 'closed' AND closed_at > ? AND closed_at < ?`, now.Add(-30*day), now.Add(-day)),
		"the history's, one for every ten of the fleet's 372, closed over the last 30 days")
	assert.Equal(t, 28, count(`SELECT COUNT(DISTINCT substr(closed_at, 1, 10)) FROM security_alerts
		WHERE state = 'closed' AND closed_at < ?`, now.Add(-day)), "on each date from 29 days back to 2")
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM security_alerts WHERE state = 'closed' AND closed_at >= ?`, now.Add(-day)),
		"and the curated alert only the first read lists, closed as they go in")

	assert.Zero(t, count(`SELECT COUNT(*) FROM security_alerts WHERE created_at < ?`, now.Add(-60*day)))
	assert.GreaterOrEqual(t, count(`SELECT COUNT(DISTINCT substr(created_at, 1, 10)) FROM security_alerts`), 55,
		"raised over the last 60 days")
	assert.Empty(t, r.notices.all(), "the history raises no banner")
}

func TestSamplesPutInAgainSwapStraightForTheNewOnes(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)
	empty := r.rows(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(r.dir, "security-samples.db"))

	st, err := r.samples.Set(t.Context(), true, devtools.SampleSize{Alerts: 228, Repos: 10})
	require.NoError(t, err)
	assert.Equal(t, devtools.SamplesState{On: true, Enabled: true, Repos: 18, Open: 228}, st)
	assert.Zero(t, r.gh.calls.Load(), "never through the user's own, which would sweep them")
	assert.FileExists(t, filepath.Join(r.dir, "security-samples-next.db"), "in a database of their own")
	assert.NoFileExists(t, filepath.Join(r.dir, "security-samples.db"), "the last ones' gone")

	st, err = r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)
	assert.Equal(t, devtools.CuratedSampleAlerts, st.Open, "and back to the curated set, in the first file again")
	assert.FileExists(t, filepath.Join(r.dir, "security-samples.db"))
	assert.NoFileExists(t, filepath.Join(r.dir, "security-samples-next.db"))

	_, err = r.samples.Set(t.Context(), false, devtools.SampleSize{})
	require.NoError(t, err)
	assert.Equal(t, empty, r.rows(t), "the user's tables are never written")

	matches, err := filepath.Glob(filepath.Join(r.dir, "security-samples*"))
	require.NoError(t, err)
	assert.Empty(t, matches)

	st, err = r.samples.Set(t.Context(), false, devtools.SampleSize{})
	require.NoError(t, err, "taking out none does nothing")
	assert.Equal(t, devtools.SamplesState{}, st)
}

func TestASampleSizeOutOfRangePutsNothingIn(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{Alerts: devtools.MaxSampleAlerts + 1})
	require.ErrorIs(t, err, devtools.ErrBadSampleSize)

	_, err = r.samples.Set(t.Context(), true, devtools.SampleSize{Repos: -1})
	require.ErrorIs(t, err, devtools.ErrBadSampleSize)
	assert.Equal(t, devtools.SamplesState{}, r.samples.State())
}
