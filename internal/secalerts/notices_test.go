package secalerts

import (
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
	}, told[0], "never a critical alert too, though a secret ranks critical")
	assert.Equal(t, Notice{
		Kind: NoticeCritical, Title: "2 critical alerts already open",
		Body: "Found on a first read of example-repo and other-repo.",
	}, told[1])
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
	}, told[0], "a leaked secret first")
	assert.Equal(t, Notice{
		Kind: NoticeCritical, Title: "A flaw in golang.org/x/net",
		Body: "Fixed in golang.org/x/net 0.31.0 · on example-repo and other-repo",
		URL:  "https://github.com/advisories/GHSA-aaaa-aaaa-aaaa",
	}, told[1], "a card on many repositories opens its advisory")
	assert.Equal(t, Notice{
		Kind: NoticeHigh, Title: "go/clear-text-logging", Body: "CodeQL go/clear-text-logging in main.go:3",
		URL: "https://github.com/acme-org/example-repo/security/code-scanning/5", Repo: other,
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

	fixed := notices(tally{fixed: []fixedAlerts{{
		fix: fixRow{repo: exampleRepo(), prNumber: 0}, alerts: []changedAlert{high},
	}}})
	assert.Equal(t, []Notice{{
		Kind: NoticeFixed, Title: "High", Body: "GitHub closed the alert.", URL: "https://example.test/3", Repo: exampleRepo(),
	}}, fixed, "a fix whose pull request didn't merge, its alert closed anyway")
}
