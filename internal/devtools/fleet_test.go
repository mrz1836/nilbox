package devtools_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

func TestTheSampleFleetHoldsTheAlertsAskedFor(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	st, err := r.samples.Set(t.Context(), true, devtools.SampleSize{Alerts: 500})
	require.NoError(t, err)
	assert.Equal(t, devtools.SamplesState{On: true, Enabled: true, Repos: 7 + 97, Open: 500}, st,
		"the curated 16 and 484 more, over one repository for every five")
	assert.Zero(t, r.gh.calls.Load(), "no request to GitHub")

	view, err := r.svc.Cards(t.Context())
	require.NoError(t, err)

	kinds, widest := map[secalerts.Kind]int{}, 0

	for _, c := range view.Open {
		kinds[c.Kind]++
		widest = max(widest, len(c.Rows))
	}

	assert.Greater(t, kinds[secalerts.KindDependabot], 100, "advisories, each a card")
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

func TestSamplesPutInAgainSwapStraightForTheNewOnes(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)
	empty := r.rows(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(r.dir, "security-samples.db"))

	st, err := r.samples.Set(t.Context(), true, devtools.SampleSize{Alerts: 100, Repos: 10})
	require.NoError(t, err)
	assert.Equal(t, devtools.SamplesState{On: true, Enabled: true, Repos: 17, Open: 100}, st)
	assert.Zero(t, r.gh.calls.Load(), "never through the user's own, which would sweep them")
	assert.FileExists(t, filepath.Join(r.dir, "security-samples-next.db"), "in a database of their own")
	assert.NoFileExists(t, filepath.Join(r.dir, "security-samples.db"), "the last ones' gone")

	st, err = r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)
	assert.Equal(t, 16, st.Open, "and back to the curated set, in the first file again")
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
