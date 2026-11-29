package secalerts

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
)

func TestASweepTellsHowFarItHasGotAndTheStatusSaysSoMeanwhile(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.gh.setREST(callCode, other, restAnswer{status: http.StatusInternalServerError, body: `{"message": "Server Error"}`})

	r.gh.mu.Lock()
	r.gh.arrived, r.gh.gate = make(chan struct{}, 16), make(chan struct{})
	r.gh.mu.Unlock()

	done := make(chan error, 1)

	go func() { done <- r.svc.sweep(t.Context(), false) }()

	<-r.gh.arrived

	st := r.status(t)
	require.True(t, st.Sweeping)
	require.NotNil(t, st.Progress, "a window opened mid-sweep sees where it stands")
	assert.Equal(t, event.SecurityScanning, st.Progress.Phase, "the code and secret scanning lists")
	assert.Equal(t, 2, st.Progress.Total, "of two repositories")
	assert.False(t, st.Progress.Reread)
	assert.NotEmpty(t, st.Progress.Reading, "the repositories being read now, and since when")
	assert.NotEmpty(t, st.Progress.Reading[0].Since)
	assert.NotNil(t, st.Progress.Failures)

	close(r.gh.gate)
	require.NoError(t, <-done)

	assert.Nil(t, r.status(t).Progress, "none once the sweep ended")

	told := r.progress.All()
	require.NotEmpty(t, told, "the window heard how far it got")
	assert.Equal(t, event.SecurityProgress{
		Phase: event.SecurityFindingRepos, StartedAt: "2026-11-28T09:00:00Z",
		Reading: []event.SecurityRead{}, Failures: []event.SecurityRead{},
	}, told[0], "first the repositories being worked out")

	for _, e := range told {
		p, ok := e.(event.SecurityProgress)
		require.True(t, ok)
		assert.LessOrEqual(t, p.Done, p.Total)
		assert.LessOrEqual(t, len(p.Reading), RestParallel)
	}
}

func TestASweepsProgressNamesTheReadsThatFailed(t *testing.T) {
	t.Parallel()

	p := newSweepProgress(nil, true, start)
	p.start(event.SecurityScanning, 3)
	p.begin(exampleRepo(), start)

	for range event.MaxSecurityFailures + 2 {
		p.fail(exampleRepo(), "GitHub answered 500", start)
	}

	p.end(exampleRepo())

	snap := p.snapshot()
	assert.True(t, snap.Reread)
	assert.Equal(t, 1, snap.Done)
	assert.Empty(t, snap.Reading, "its reads ended")
	assert.Equal(t, event.MaxSecurityFailures+2, snap.Failed)
	require.Len(t, snap.Failures, event.MaxSecurityFailures, "the first few, named")
	assert.Equal(t, event.SecurityRead{
		Repo: "acme-org/example-repo", Since: "2026-11-28T09:00:00Z",
		Problem: "GitHub answered 500",
	}, snap.Failures[0])

	var nothing *sweepProgress

	nothing.start(event.SecurityDependabot, 1)
	nothing.end(exampleRepo())
	nothing.stop()
}
