package secalerts

import (
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// The refresh of one card, as the card's Refresh asks it: its repositories alone, for its
// kind alone, never the rest of the sweep.

// openCardOfKind returns the card of kind in view's Open list, which must hold one.
func openCardOfKind(t *testing.T, view View, kind Kind) Card {
	t.Helper()

	i := slices.IndexFunc(view.Open, func(c Card) bool { return c.Kind == kind })
	require.GreaterOrEqual(t, i, 0, "a %s card is open", kind)

	return view.Open[i]
}

// readCounts are how many reads of each kind the fake GitHub has answered.
type readCounts struct{ gql, code, secret, generic int }

// counts returns how many reads of each kind r's fake GitHub has answered.
func (r *rig) counts() readCounts {
	return readCounts{
		gql: r.gh.calls.Count(callGraphQL), code: r.gh.calls.Count(callCode),
		secret: r.gh.calls.Count(callSecret), generic: r.gh.calls.Count(callGeneric),
	}
}

func TestARefreshReadsACodeScanningCardsListsAloneWithTheirETags(t *testing.T) {
	t.Parallel()

	other, third := name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")
	r := newRig(t, exampleRepo(), other, third)
	r.gh.setREST(callCode, exampleRepo(), list(`"e1"`, codeAlert(1, "go/sql-injection", "high")))
	r.gh.setREST(callCode, other, list(`"e2"`, codeAlert(4, "go/sql-injection", "high")))
	r.gh.setREST(callCode, third, list(`"e3"`, codeAlert(2, "go/path-injection", "high")))
	r.sweep(t)

	card := openCardOfKind(t, r.cards(t), KindCodeScanning)
	require.Len(t, card.Rows, 2)

	before := r.counts()

	_, err := r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)

	after := r.counts()
	assert.Equal(t, before.gql, after.gql, "no Dependabot query for a code scanning card")
	assert.Equal(t, before.secret, after.secret, "no secret list")
	assert.Equal(t, before.generic, after.generic)
	assert.Equal(t, before.code+2, after.code, "the card's two repositories, never the third")

	reads := r.gh.readsOf(callCode)[before.code:]
	got := map[string]string{}

	for _, read := range reads {
		got[read.repo] = read.ifNoneMatch
	}

	assert.Equal(t, map[string]string{"acme-org/example-repo": `"e1"`, "acme-org/other-repo": `"e2"`}, got,
		"each sent with its list's ETag, so a list that hasn't changed costs nothing")
}

func TestARefreshReadsADependabotCardsRepositoriesAloneInOneQuery(t *testing.T) {
	t.Parallel()

	other, third := name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")
	r := newRig(t, exampleRepo(), other, third)
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "golang.org/x/net")))
	r.gh.setGQL(other, listedWith(true, 1, false, depAlert(3, "GHSA-aaaa-aaaa-aaaa", "HIGH", "golang.org/x/net")))
	r.sweep(t)

	card := openCardOfKind(t, r.cards(t), KindDependabot)
	before := r.counts()

	_, err := r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)

	after := r.counts()
	assert.Equal(t, before.gql+1, after.gql, "one Dependabot query")
	assert.Equal(t, before.code, after.code, "no REST list for a Dependabot card")
	assert.Equal(t, before.secret, after.secret)

	queries, _ := r.gh.sent()
	last := queries[len(queries)-1]
	assert.Contains(t, last, `"example-repo"`)
	assert.Contains(t, last, `"other-repo"`)
	assert.NotContains(t, last, `"third-repo"`, "only the card's repositories")
}

func TestARefreshReadsASecretsListsOnItsRepositoryAlone(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.gh.setREST(callSecret, exampleRepo(), list(`"s1"`, secretAlert(2, "github_personal_access_token")))
	r.sweep(t)

	card := openCardOfKind(t, r.cards(t), KindSecretScanning)
	before := r.counts()

	_, err := r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)

	after := r.counts()
	assert.Equal(t, before.secret+1, after.secret, "the secret's list, on its repository alone")
	assert.Equal(t, []string{"acme-org/example-repo"}, r.gh.reposOf(callSecret)[before.secret:])
	assert.Equal(t, before.generic+1, after.generic, "and the generic secrets, their switch on")
	assert.Equal(t, before.code, after.code)
	assert.Equal(t, before.gql, after.gql)

	r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = false })
	before = r.counts()

	_, err = r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)
	assert.Equal(t, before.generic, r.counts().generic, "no generic secrets while their switch is off")
}

func TestARefreshShowsACardWhoseAlertsClosedGone(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), list(`"e1"`, codeAlert(1, "go/sql-injection", "high")))
	r.sweep(t)

	card := openCardOfKind(t, r.cards(t), KindCodeScanning)
	r.gh.setREST(callCode, exampleRepo(), list(`"e2"`))

	told := len(r.events.All())

	view, err := r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)

	assert.Empty(t, view.Open, "the view the refresh returns shows the fix")
	assert.Equal(t, map[int64]string{1: stateClosed}, r.alertStates(t, exampleRepo(), KindCodeScanning))

	events := r.events.All()
	require.Len(t, events, told+1, "the window hears it, as from any sweep")
	assert.Equal(t, event.SecurityUpdated{Closed: 1}, events[told])
}

func TestARefreshAsksAgainAListGitHubRefusedAsCheckNowDoes(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), list(`"e1"`, codeAlert(1, "go/sql-injection", "high")))
	r.sweep(t)

	r.gh.setREST(callCode, exampleRepo(), restAnswer{status: http.StatusForbidden, body: githubtest.AlertsNotAccessible})
	r.sweep(t)
	require.Equal(t, ReadRefused, r.capOf(t, exampleRepo(), ListCodeScanning).read)

	card := openCardOfKind(t, r.cards(t), KindCodeScanning)
	r.gh.setREST(callCode, exampleRepo(), list(`"e2"`))

	code := r.counts().code
	r.sweep(t)
	require.Equal(t, code, r.counts().code, "a timed sweep waits a day to ask a refused list again")

	_, err := r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)
	assert.Equal(t, code+1, r.counts().code, "the refresh asks it at once")
	assert.Equal(t, ReadListed, r.capOf(t, exampleRepo(), ListCodeScanning).read)
}

func TestARefreshReadsNothingForACardNotShownNorWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), list(`"e1"`, codeAlert(1, "go/sql-injection", "high")))
	r.sweep(t)

	card := openCardOfKind(t, r.cards(t), KindCodeScanning)
	before := r.counts()

	view, err := r.svc.Refresh(t.Context(), "code-scanning:CodeQL/go/gone")
	require.NoError(t, err)
	assert.Equal(t, before, r.counts(), "no card, nothing to read")
	assert.Equal(t, r.cards(t), view, "the view as it stands")

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	view, err = r.svc.Refresh(t.Context(), card.Key)
	require.NoError(t, err)
	assert.Equal(t, before, r.counts(), "off: nothing is read")
	assert.Empty(t, view.Open, "and the view is empty, as the tab is while off")
}
