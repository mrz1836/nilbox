package secalerts

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/securityprefs"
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

// statusOnUpdate reads the status as each event.SecurityUpdated is told, as a window does on
// hearing it, and keeps whether it said a sweep reads.
type statusOnUpdate struct {
	svc *Service

	mu       sync.Mutex
	sweeping []bool
}

// Emit reads the status on an event.SecurityUpdated.
func (s *statusOnUpdate) Emit(e event.Event) {
	if _, ok := e.(event.SecurityUpdated); !ok || s.svc == nil {
		return
	}

	st, err := s.svc.Status(context.Background())
	if err != nil {
		return
	}

	s.mu.Lock()
	s.sweeping = append(s.sweeping, st.Sweeping)
	s.mu.Unlock()
}

func TestTheStatusReadOnHearingASweepEndedSaysItReadsNoMore(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	heard := &statusOnUpdate{}
	svc := r.serviceTelling(r.svc.db, heard)
	heard.svc = svc

	require.NoError(t, svc.sweep(t.Context(), true))

	heard.mu.Lock()
	defer heard.mu.Unlock()

	require.NotEmpty(t, heard.sweeping, "the sweep told the window it ended")
	assert.False(t, heard.sweeping[len(heard.sweeping)-1],
		"the window, reading the status as it hears that, never says Checking… for a sweep that ended")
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

func TestASweepThatFailsLeavesNoProgress(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.tokens.Fail(github.ErrNotLoggedIn)

	err := r.svc.sweep(t.Context(), true)
	require.ErrorIs(t, err, ErrSignedOut)

	st := r.status(t)
	assert.False(t, st.Sweeping)
	assert.Nil(t, st.Progress, "a sweep that stopped signed out says it reads no more")
}

// panickingGitHub is a GitHub whose Dependabot read panics.
type panickingGitHub struct {
	GitHub
}

func (panickingGitHub) SecurityAlerts(
	context.Context, []repo.Name, map[string][]string, map[string][]int,
) (map[string]github.RepoAlerts, error) {
	panic("the read broke")
}

func TestASweepThatPanicsLeavesNoProgress(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gitHub = panickingGitHub{GitHub: r.gitHub}
	r.restart()

	assert.Panics(t, func() { _ = r.svc.sweep(t.Context(), true) }, "the periodic runner recovers it")

	st := r.status(t)
	assert.False(t, st.Sweeping)
	assert.Nil(t, st.Progress, "the tab never says Checking… for a sweep that stopped")
}

func TestASweepSwitchedOffMidReadLeavesNoProgress(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.mu.Lock()
	r.gh.arrived, r.gh.gate = make(chan struct{}, 16), make(chan struct{})
	r.gh.mu.Unlock()

	done := make(chan error, 1)

	go func() { done <- r.svc.sweep(t.Context(), false) }()

	<-r.gh.arrived
	require.NotNil(t, r.status(t).Progress)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.svc.changed(false)
	close(r.gh.gate)
	require.NoError(t, <-done)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
	assert.Nil(t, r.status(t).Progress, "turned off as it read, it reads no more")
}

func TestSecretScanningOnlyAdminsSeeIsNoFailedRead(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), withPermission("WRITE"))
	r.gh.setREST(callSecret, exampleRepo(), notFound())

	r.sweep(t)

	st := r.status(t)
	require.Len(t, st.AdminOnly, 1, "expected where the viewer isn't an admin, from the first sweep")
	assert.Empty(t, st.Unreadable)
	assert.NotContains(t, r.logs.String(), "couldn't be read", "no failed read logged")

	for _, e := range r.progress.All() {
		p, ok := e.(event.SecurityProgress)
		require.True(t, ok)
		assert.Zero(t, p.Failed, "never counted as a failed read")
		assert.Empty(t, p.Failures)
	}

	// Where the viewer is an admin, the same refusal is a failed read.
	admin := newRig(t, exampleRepo())
	admin.gh.setGQL(exampleRepo(), withPermission("ADMIN"))
	admin.gh.setREST(callSecret, exampleRepo(), notFound())
	admin.sweep(t)
	assert.Contains(t, admin.logs.String(), "couldn't be read")
}
