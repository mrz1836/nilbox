package secalerts

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// errNoListing is a listing of the clones that failed.
var errNoListing = errors.New("the clone root can't be read")

func TestARefusedListWaitsADayAndAFailedOneIsReadAgainAtOnce(t *testing.T) {
	t.Parallel()

	refused, failed := name(acmeOrg, "refused-repo"), name(acmeOrg, "failed-repo")
	r := newRig(t, refused, failed)
	r.gh.setREST(callCode, refused, restAnswer{status: http.StatusNotFound, body: githubtest.RepositoryNotFound})
	r.gh.setREST(callCode, failed, restAnswer{status: http.StatusServiceUnavailable, body: `{"message": "Down"}`})
	r.sweep(t)

	assert.Equal(t, ReadRefused, r.capOf(t, refused, ListCodeScanning).read)
	assert.Equal(t, ReadFailed, r.capOf(t, failed, ListCodeScanning).read)

	r.clock.Advance(30 * time.Minute)
	r.sweep(t)
	assert.Equal(t, 1, timesRead(r, callCode, refused), "a refusal is a paid request, so it waits")
	assert.Equal(t, 2, timesRead(r, callCode, failed), "a failure is tried again at the next sweep")

	r.checkNow(t)
	assert.Equal(t, 2, timesRead(r, callCode, refused), "Check now asks again")

	r.clock.Advance(RefusedFor)
	r.sweep(t)
	assert.Equal(t, 3, timesRead(r, callCode, refused), "and so does a sweep a day on")
}

func TestAGenericReadThatDidntListIsTriedAgainAtTheNextSweep(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callGeneric, exampleRepo(), restAnswer{status: http.StatusServiceUnavailable, body: `{"message": "Down"}`})
	r.sweep(t)
	require.Equal(t, ReadFailed, r.capOf(t, exampleRepo(), ListGenericSecrets).read)

	r.gh.setREST(callGeneric, exampleRepo(), list(`W/"g"`, secretAlert(4, "password")))
	r.clock.Advance(30 * time.Minute)
	r.sweep(t)
	assert.Equal(t, 2, timesRead(r, callGeneric, exampleRepo()), "a failed read waits no day")
	assert.Equal(t, map[int64]string{4: stateOpen}, r.alertStates(t, exampleRepo(), KindSecretScanning))

	r.clock.Advance(30 * time.Minute)
	r.sweep(t)
	assert.Equal(t, 2, timesRead(r, callGeneric, exampleRepo()), "a day from the read that listed")
}

func TestDependabotTurnedOffSaysSoAndKeepsItsAlertsShowing(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")))
	r.checkNow(t)

	r.gh.setGQL(exampleRepo(), listedRepo(false))
	r.clock.Advance(time.Hour)
	r.checkNow(t)

	c := r.capOf(t, exampleRepo(), ListDependabot)
	assert.Equal(t, ReadDisabled, c.read, "the read says Dependabot alerts are off there")
	assert.Equal(t, CapabilityDisabled, c.capability)

	view := r.cards(t)
	require.Len(t, view.Open, 1, "the alert last listed still shows")
	assert.Equal(t, ReadDisabled, view.Open[0].Rows[0].Read, "its row says why it can't be read now")
	assert.Equal(t, map[int64]string{1: stateOpen}, r.alertStates(t, exampleRepo(), KindDependabot), "never closed")

	st := r.status(t)
	assert.Equal(t, ListStatus{List: ListDependabot, Disabled: 1}, st.Lists[0])
	assert.Empty(t, st.Unreadable, "off is a read that says something")
}

func TestClonesThatCouldntBeListedLeaveThePinnedOnesReadAndTheClonesKept(t *testing.T) {
	t.Parallel()

	pinned := name(acmeOrg, "pinned-repo")
	r := newRig(t, exampleRepo())
	r.checkNow(t)

	r.repos.mu.Lock()
	r.repos.rules = reporules.Rules{Pinned: []string{"acme-org/pinned-repo"}}
	r.repos.err = errNoListing
	r.repos.mu.Unlock()
	r.clock.Advance(time.Hour)

	st := r.checkNow(t)
	assert.Equal(t, 1, timesRead(r, callCode, pinned), "the pinned repository is read")
	assert.Equal(t, 1, timesRead(r, callCode, exampleRepo()), "the clone isn't, this sweep")
	assert.Equal(t, 2, st.Repos, "though it is still followed")
	assert.Contains(t, st.Error, "the clone root can't be read", "and the listing's failure is told")
}

func TestASweepCountsOnlyWhatItStored(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(1, "go/a", "high")))
	testutil.Exec(t, r.svc.db, `CREATE TRIGGER refuse_code BEFORE UPDATE ON security_repo_caps
		WHEN NEW.list = 'code-scanning' BEGIN SELECT RAISE(ABORT, 'refused'); END`)

	require.Error(t, r.svc.sweep(t.Context(), false))

	events := r.events.All()
	require.NotEmpty(t, events)
	assert.Equal(t, event.SecurityUpdated{}, events[len(events)-1], "a read whose writes rolled back counts nothing")
	assert.Empty(t, r.alertStates(t, exampleRepo(), KindCodeScanning))
}

func TestARowSaysWhenGitHubListedPartOfItAndWhenItIsPinned(t *testing.T) {
	t.Parallel()

	busy := name("octo-user", "busy-repo")
	r := newRig(t, busy)
	r.repos.set([]repo.Name{busy}, reporules.Rules{Pinned: []string{"octo-user"}})
	r.gh.setGQL(busy, listedWith(true, 42, true, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")))
	r.checkNow(t)

	row := r.cards(t).Open[0].Rows[0]
	assert.True(t, row.Truncated, "more open on GitHub than it listed")
	assert.True(t, row.Pinned, "pinned by its owner")
}
