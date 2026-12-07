package secalerts

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// What a sweep tells the user: a notice per card new alerts joined, of the kind its worst
// one raises; a first read's alerts summed up, one notice of each kind; a fix's alerts
// closed; and never a low-severity, development-only, or medium alert.

// kinds are the kinds of notices, in order.
func kinds(notices []Notice) []NoticeKind {
	out := make([]NoticeKind, 0, len(notices))
	for _, n := range notices {
		out = append(out, n.Kind)
	}

	return out
}

func TestAFirstReadSumsUpWhatIsAlreadyOpen(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false,
		depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net"),
		depAlert(2, "GHSA-bbbb-bbbb-bbbb", "HIGH", "golang.org/x/text")))
	r.gh.setGQL(other, listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net")))
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"1"`, secretAlert(3, "github_personal_access_token"),
		secretAlert(4, "aws_access_key_id")))
	r.gh.setREST(callCode, other, list(`W/"1"`, codeAlert(5, "go/low", "low")))

	r.sweep(t)

	told := r.notices.take()
	assert.Equal(t, []NoticeKind{NoticeSecret, NoticeCritical, NoticeHigh}, kinds(told),
		"one notice of each kind, never one per alert, and nothing for the low one")
	assert.Equal(t, Notice{
		Kind: NoticeSecret, Title: "2 leaked secrets already open", Body: "Found on a first read of the repository's alerts.",
		Repo: exampleRepo(),
	}, told[0], "never a critical alert too, though a secret ranks critical; two secrets, two cards: it names none")
	assert.Equal(t, Notice{
		Kind: NoticeCritical, Title: "2 critical alerts already open",
		Body: "Found on a first read of example-repo and other-repo.", Card: netCard,
	}, told[1], "both on one card, which it names")
	assert.Equal(t, "1 high alert already open", told[2].Title)
	assert.Equal(t, "https://github.com/acme-org/example-repo/security/dependabot/2", told[2].URL,
		"one alert alone opens its page")

	r.sweep(t)
	assert.Empty(t, r.notices.take(), "nothing new, nothing told")
}

func TestANewAlertIsToldOncePerCard(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.sweep(t)
	require.Empty(t, r.notices.take(), "nothing open, nothing told")

	r.gh.setGQL(exampleRepo(), listedWith(true, 4, false,
		depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net"),
		depAlertWith(2, "GHSA-dddd-dddd-dddd", "CRITICAL", "example.com/devtool", "DEVELOPMENT", "null"),
		depAlert(3, "GHSA-mmmm-mmmm-mmmm", "MODERATE", "example.com/middling"),
		depAlert(4, "GHSA-llll-llll-llll", "LOW", "example.com/minor")))
	r.gh.setGQL(other, listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net")))
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"1"`, secretAlert(7, "github_personal_access_token")))
	r.gh.setREST(callCode, other, list(`W/"1"`, codeAlert(5, "go/clear-text-logging", "high")))
	r.sweep(t)

	told := r.notices.take()
	require.Equal(t, []NoticeKind{NoticeSecret, NoticeCritical, NoticeHigh}, kinds(told),
		"the advisory on two repositories once, the secret as a secret alone, the high code scanning alert; the "+
			"development-only, medium, and low ones never")

	assert.Equal(t, Notice{
		Kind: NoticeSecret, Title: "github_personal_access_token", Body: "In config.yml:1",
		URL: "https://github.com/acme-org/example-repo/security/secret-scanning/7", Repo: exampleRepo(),
		Card: "secret-scanning:acme-org/example-repo#7",
	}, told[0], "a leaked secret first")
	assert.Equal(t, Notice{
		Kind: NoticeCritical, Title: "A flaw in golang.org/x/net",
		Body: "Fixed in golang.org/x/net 0.31.0 · on example-repo and other-repo",
		URL:  "https://github.com/advisories/GHSA-aaaa-aaaa-aaaa", Card: netCard,
	}, told[1], "a card on many repositories opens its advisory")
	assert.Equal(t, Notice{
		Kind: NoticeHigh, Title: "go/clear-text-logging", Body: "CodeQL go/clear-text-logging in main.go:3",
		URL: "https://github.com/acme-org/example-repo/security/code-scanning/5", Repo: other,
		Card: "code-scanning:CodeQL/go/clear-text-logging",
	}, told[2])
}

func TestTheSweepTheSwitchAsksForSumsUpEvenWhatWasReadBefore(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.sweep(t)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.svc.changed(false)
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net")))

	r.clock.Advance(24 * time.Hour)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
	r.svc.changed(true)
	require.NoError(t, r.svc.timed(t.Context()))

	assert.Equal(t, []Notice{{
		Kind: NoticeCritical, Title: "1 critical alert already open", Body: "Found on a first read of the repository's alerts.",
		URL: "https://github.com/acme-org/example-repo/security/dependabot/1", Repo: exampleRepo(),
		Card: netCard,
	}}, r.notices.take(), "the first sweep after the switch turns on finds what is open already")
}

func TestTheSwitchOffTellsNothing(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net")))

	r.sweep(t)
	assert.Empty(t, r.notices.take())
	assert.Zero(t, r.gh.calls.Count(callGraphQL))
}

func TestNoticesOfATally(t *testing.T) {
	t.Parallel()

	low := changedAlert{repo: exampleRepo(), kind: KindDependabot, row: alertRow{
		number: 1, severity: SeverityLow, group: "GHSA-llll", fields: fields{Summary: "Minor"},
	}}
	dev := changedAlert{repo: exampleRepo(), kind: KindDependabot, row: alertRow{
		number: 2, severity: SeverityCritical, group: "GHSA-dddd", fields: fields{Summary: "Dev", Scope: ScopeDevelopment},
	}}
	high := changedAlert{repo: exampleRepo(), kind: KindDependabot, row: alertRow{
		number: 3, severity: SeverityHigh, group: "GHSA-hhhh", url: "https://example.test/3", fields: fields{Summary: "High"},
	}}

	assert.Empty(t, notices(tally{
		opened: []changedAlert{low, dev},
		fixed:  []fixedAlerts{{fix: fixRow{repo: exampleRepo()}, alerts: []changedAlert{low, dev}}},
	}), "a low alert and a development-only one never raise one, closed or new")

	many := make([]changedAlert, 0, 5)

	for i, r := range []string{"a-repo", "b-repo", "c-repo", "d-repo", "e-repo"} {
		a := high
		a.repo, a.row.number = name(acmeOrg, r), i+1
		many = append(many, a)
	}

	told := notices(tally{opened: many})
	require.Len(t, told, 1, "one card, once")
	assert.Equal(t, "on a-repo, b-repo, c-repo, and 2 more", told[0].Body, "naming the first three")
	assert.Equal(t, NoticeHigh, told[0].Kind)
	assert.Equal(t, "dependabot:/GHSA-hhhh", told[0].Card, "a click opens its card, its advisory in the place of the package it names none of")

	lodash := high
	lodash.row.fields.Package, lodash.row.fields.Ecosystem = "lodash", "NPM"
	other := lodash
	other.row.number, other.row.group, other.row.severity = 4, "GHSA-jjjj", SeverityCritical

	one := notices(tally{opened: []changedAlert{lodash, other}})
	require.Len(t, one, 1, "two advisories of one package are one card, told once")
	assert.Equal(t, NoticeCritical, one[0].Kind, "as its worst alert")
	assert.Equal(t, "dependabot:npm/lodash", one[0].Card)

	lodash.row.fields.PatchedVersion, other.row.fields.PatchedVersion = "4.17.21", "4.17.12"
	bumped := notices(tally{opened: []changedAlert{lodash, other}})
	require.Len(t, bumped, 1)
	assert.Equal(t, "Fixed in lodash 4.17.21", bumped[0].Body,
		"the bump that clears the card, never the worst advisory's own fix, which clears it alone")

	firsts := make([]changedAlert, 0, 2)

	for i, group := range []string{"GHSA-hhhh", "GHSA-iiii"} {
		a := high
		a.row.number, a.row.group, a.first = 10+i, group, true
		firsts = append(firsts, a)
	}

	summed := notices(tally{opened: firsts})
	require.Len(t, summed, 1)
	assert.Equal(t, "2 high alerts already open", summed[0].Title)
	assert.Empty(t, summed[0].Card, "summed up across cards, it names none: a click opens the tab")
	assert.Empty(t, summed[0].URL, "nor a page")

	fixed := notices(tally{fixed: []fixedAlerts{{
		fix: fixRow{repo: exampleRepo(), prNumber: 0}, alerts: []changedAlert{high},
	}}})
	assert.Equal(t, []Notice{{
		Kind: NoticeFixed, Title: "High", Body: "GitHub closed the alert.", URL: "https://example.test/3", Repo: exampleRepo(),
		Card: "dependabot:/GHSA-hhhh",
	}}, fixed, "a fix whose pull request didn't merge, its alert closed anyway")
}

func TestAListThatListedBeforeIsNoFirstReadAfterARefusal(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(1, "go/a", "high")))
	r.sweep(t)
	require.Equal(t, []NoticeKind{NoticeHigh}, kinds(r.notices.take()))

	r.gh.setREST(callCode, exampleRepo(), restAnswer{status: http.StatusNotFound, body: `{"message": "Not Found"}`})
	r.checkNow(t)
	require.Equal(t, ReadRefused, r.capOf(t, exampleRepo(), ListCodeScanning).read)

	r.gh.setREST(callCode, exampleRepo(), list(`W/"2"`, codeAlert(1, "go/a", "high"), codeAlert(2, "go/b", "high")))
	r.checkNow(t)

	told := r.notices.take()
	require.Len(t, told, 1)
	assert.Equal(t, "go/b", told[0].Title, "listed once, refused once, listed again: a new alert is told as new")
}

func TestTheGenericSecretsTurnedOnAgainAreAFirstRead(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.sweep(t)
	require.NotNil(t, r.capOf(t, exampleRepo(), ListGenericSecrets).firstListedAt, "the generic secrets listed")

	r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = false })
	r.clock.Advance(time.Hour)
	r.sweep(t)
	assert.Nil(t, r.capOf(t, exampleRepo(), ListGenericSecrets).firstListedAt, "off, they forget they ever listed")

	r.gh.setREST(callGeneric, exampleRepo(), list(`W/"g1"`, secretAlert(5, "password")))
	r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = true })
	r.clock.Advance(GenericEvery)
	r.sweep(t)

	assert.Equal(t, []Notice{{
		Kind: NoticeSecret, Title: "1 leaked secret already open", Body: "Found on a first read of the repository's alerts.",
		URL: "https://github.com/acme-org/example-repo/security/secret-scanning/5", Repo: exampleRepo(),
		Card: "secret-scanning:acme-org/example-repo#5",
	}}, r.notices.take(), "what turning them on again finds was there already: summed up")
}

func TestACheckNowBeforeTheSwitchOnSweepIsThatSweep(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.sweep(t)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.svc.changed(false)
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "CRITICAL", "golang.org/x/net")))
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
	r.svc.changed(true)
	require.Equal(t, asked, r.svc.every(t.Context()), "the switch turned on asks for its sweep")

	r.checkNow(t)
	assert.Equal(t, "1 critical alert already open", r.notices.take()[0].Title,
		"the Check now that took the slot first is the switch's sweep, all it finds summed up")
	assert.Equal(t, 30*time.Minute, r.svc.every(t.Context()), "which is asked for no more")

	queries := r.gh.calls.Count(callGraphQL)
	require.NoError(t, r.svc.sweepWith(t.Context(), sweepOpts{switchOn: true}))
	assert.Equal(t, queries, r.gh.calls.Count(callGraphQL),
		"the timed sweep that waited for that one reads nothing: no second full sweep follows")
}

func TestNoBannerTellsOfARepositorySetAside(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "LOW", "golang.org/x/net")))
	r.sweep(t)
	r.notices.take()

	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetRepo, Key: exampleRepo().Key()}}, 7)
	require.NoError(t, err)

	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "LOW", "golang.org/x/net"),
		depAlert(2, "GHSA-bbbb-bbbb-bbbb", "CRITICAL", "example.com/lib")))
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"1"`, secretAlert(7, "github_personal_access_token")))
	r.clock.Advance(time.Minute)
	r.sweep(t)

	assert.Empty(t, r.notices.take(), "a new critical alert and a leaked secret join the repository in Snoozed, untold")
	assert.Empty(t, r.cards(t).Open)

	_, err = r.svc.Restore(t.Context(), []Target{{Of: TargetRepo, Key: exampleRepo().Key()}})
	require.NoError(t, err)

	r.gh.setGQL(exampleRepo(), listedWith(true, 3, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "LOW", "golang.org/x/net"),
		depAlert(2, "GHSA-bbbb-bbbb-bbbb", "CRITICAL", "example.com/lib"),
		depAlert(3, "GHSA-cccc-cccc-cccc", "CRITICAL", "example.com/other")))
	r.clock.Advance(time.Minute)
	r.sweep(t)

	assert.Equal(t, []NoticeKind{NoticeCritical}, kinds(r.notices.take()), "brought back, it is told of again")
}
