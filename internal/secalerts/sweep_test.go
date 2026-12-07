package secalerts

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// fixtureRig is a rig over githubtest's repositories, every one cloned, answered as the
// fixtures answer them: acme-org/example-repo's code scanning, secret scanning, and generic
// secrets the fixtures' too.
func fixtureRig(t *testing.T) *rig {
	t.Helper()

	r := newRig(t, githubtest.SecurityRepos()...)
	r.gh.fixtureGQL(t)
	r.gh.setREST(callCode, exampleRepo(), restAnswer{body: string(githubtest.CodeScanningAnswer()), etag: `W/"code"`})
	r.gh.setREST(callSecret, exampleRepo(), restAnswer{body: string(githubtest.SecretScanningAnswer()), etag: `W/"secret"`})
	r.gh.setREST(callGeneric, exampleRepo(),
		restAnswer{body: string(githubtest.GenericSecretScanningAnswer()), etag: `W/"generic"`})

	return r
}

// keysOf returns the cards' keys, in order.
func keysOf(cards []Card) []string {
	out := make([]string, 0, len(cards))
	for _, c := range cards {
		out = append(out, c.Key)
	}

	return out
}

// cardOf returns the card with key in cards.
func cardOf(t *testing.T, cards []Card, key string) Card {
	t.Helper()

	for _, c := range cards {
		if c.Key == key {
			return c
		}
	}

	require.Failf(t, "no such card", "%s is not among %v", key, keysOf(cards))

	return Card{}
}

func TestASweepReadsEveryRepositoryAndGroupsItsAlertsByWhatFixesThem(t *testing.T) {
	t.Parallel()

	r := fixtureRig(t)
	st := r.checkNow(t)

	queries, _ := r.gh.sent()
	require.Len(t, queries, 1, "eight repositories are one Dependabot query")
	assert.Equal(t, 1, r.gh.calls.Count(callPages), "and the one with more alerts than a page, one page query")
	assert.NotContains(t, queries[0], "pullRequests(headRefName:", "no fix was launched, so no branch is asked about")
	assert.Equal(t, 8, r.gh.calls.Count(callCode), "each repository's code scanning")
	assert.Equal(t, 8, r.gh.calls.Count(callSecret), "each repository's secret scanning")
	assert.Equal(t, 8, r.gh.calls.Count(callGeneric), "and its generic secrets, where secret scanning is on")

	for _, read := range r.gh.readsOf(callSecret) {
		assert.Contains(t, strings.Split(read.query, "&"), "hide_secret=true", "never the secret")
	}

	view := r.cards(t)
	assert.Equal(t, []string{
		// Every leaked secret first, one card each, the newest first.
		"secret-scanning:acme-org/example-repo#5", "secret-scanning:acme-org/example-repo#3",
		"secret-scanning:acme-org/example-repo#4", "secret-scanning:acme-org/example-repo#2",
		// Then by severity: a critical package on a development dependency alone.
		"dependabot:npm/example-yaml",
		// High: the package on two repositories before the rule on one.
		"dependabot:go/golang.org/x/net", "code-scanning:CodeQL/go/clear-text-logging",
		// Medium: GraphQL's MODERATE, and a rule with no security severity of its own whose
		// own severity is a warning, the newest first.
		"code-scanning:osv-scanner/GO-2026-4101", "dependabot:go/golang.org/x/crypto",
		"dependabot:go/github.com/acme-org/example-lib",
	}, keysOf(view.Open))
	assert.Empty(t, view.Snoozed)
	assert.Empty(t, view.Dismissed)

	net := cardOf(t, view.Open, "dependabot:go/golang.org/x/net")
	assert.Equal(t, SeverityHigh, net.Severity)
	assert.Equal(t, "go/golang.org/x/net", net.Group)
	assert.Equal(t, "golang.org/x/net", net.Title, "a package card is titled by its package")
	assert.Equal(t, &Package{
		Ecosystem: "GO", Name: "golang.org/x/net", To: netPatchedAt, AtLeast: []string{},
		Advisories: []PackageAdvisory{{
			GHSA: "GHSA-2c7w-hx9m-q4vf", CVEs: []string{"CVE-2026-41234"}, Severity: SeverityHigh,
			Summary: "Excessive memory use in an HTTP/2 server", URL: "https://github.com/advisories/GHSA-2c7w-hx9m-q4vf",
			PatchedVersion: netPatchedAt, Alerts: 2,
		}},
	}, net.Package)
	assert.Equal(t, 2, net.Repos)
	require.Len(t, net.Rows, 2)
	assert.Equal(t, "partial-repo", net.Rows[0].Name, "the newest row first")
	assert.Equal(t, "example-repo", net.Rows[1].Name)
	assert.True(t, net.Rows[1].Cloned)
	assert.Equal(t, ReadListed, net.Rows[1].Read)

	alert := net.Rows[1].Alerts[0]
	assert.Equal(t, "dependabot:acme-org/example-repo#7", alert.Key)
	assert.Equal(t, ScopeRuntime, alert.Scope)
	assert.Equal(t, &Pull{
		Number: 12, State: PullOpen, HeadRef: "dependabot/go_modules/golang.org/x/net-0.31.0", Checks: "FAILURE",
	}, alert.DependabotPull, "with its checks, read in the same query")

	yaml := cardOf(t, view.Open, "dependabot:npm/example-yaml")
	assert.True(t, yaml.DevelopmentOnly)
	assert.Equal(t, &DependabotError{
		Type: "security_update_not_possible", Title: "Dependabot cannot update example-yaml to a non-vulnerable version",
	}, yaml.Rows[0].Alerts[0].DependabotError)

	crypto := cardOf(t, view.Open, "dependabot:go/golang.org/x/crypto")
	assert.Equal(t, SeverityMedium, crypto.Severity, "GraphQL's MODERATE is medium")
	assert.Equal(t, githubtest.BusyAlertsOpen, crypto.Alerts, "the 130 alerts of one advisory on one repository, both pages, a row")
	assert.Equal(t, 1, crypto.Repos)

	osv := cardOf(t, view.Open, "code-scanning:osv-scanner/GO-2026-4101")
	assert.Equal(t, &Rule{
		Tool: "osv-scanner", ID: "GO-2026-4101", Name: "GO-2026-4101",
		Description: "golang.org/x/net: excessive memory use in an HTTP/2 server",
	}, osv.Rule)

	token := cardOf(t, view.Open, "secret-scanning:acme-org/example-repo#3")
	assert.Equal(t, &Secret{
		Type: "github_personal_access_token", TypeName: "GitHub Personal Access Token", Provider: "GitHub",
	}, token.Secret)
	assert.Equal(t, ValidityActive, token.Rows[0].Alerts[0].Validity)
	assert.True(t, token.Rows[0].Alerts[0].PushProtectionBypassed)
	assert.Equal(t, &Location{
		Path: "config/settings.yml", StartLine: 12, EndLine: 12,
		Commit: "7777777777777777777777777777777777777777",
	}, token.Rows[0].Alerts[0].Location)

	password := cardOf(t, view.Open, "secret-scanning:acme-org/example-repo#5")
	assert.True(t, password.Secret.Generic, "a generic secret's card is a secret's card")

	assert.Equal(t, 8, st.Repos)
	assert.Equal(t, 140, st.Open, "3, 130, and 1 Dependabot alerts, 2 code scanning, 2 secrets, and 2 generic ones")
	assert.Equal(t, "Dependabot alerts on 3 of 8 repositories, code scanning on 8, secret scanning on 8. 140 alerts open.",
		st.Summary)
	assert.Equal(t, "Dependabot alerts on 3 of 8 repositories, code scanning on 8, secret scanning on 8.", st.Learned,
		"what the sweeps can read, without the alerts open")
	assert.Equal(t, []ListStatus{
		{List: ListDependabot, Enabled: 3, Disabled: 1, Unknown: 4, Unreadable: 4},
		{List: ListCodeScanning, Enabled: 8},
		{List: ListSecretScanning, Enabled: 8},
		{List: ListGenericSecrets, Enabled: 8},
	}, st.Lists)
	assert.Equal(t, []Unreadable{
		{
			Owner: acmeOrg, Name: "gone-repo", List: ListDependabot, Read: ReadNotFound,
			Problem: "Could not resolve to a Repository with the name 'acme-org/gone-repo'.",
		},
		{
			Owner: acmeOrg, Name: "locked-repo", List: ListDependabot, Read: ReadRefused,
			Problem: "Resource not accessible by personal access token",
		},
		{Owner: acmeOrg, Name: "scoped-repo", List: ListDependabot, Read: ReadNeedsScope, Problem: st.Unreadable[2].Problem},
		{
			Owner: "octo-org", Name: "example-repo", List: ListDependabot, Read: ReadRefused,
			Problem: st.Unreadable[3].Problem,
		},
	}, unkeyed(st.Unreadable), "a repository whose alerts can't be read says so, never shows clean")
	require.Len(t, st.Scopes, 1)
	assert.Equal(t, ScopeProblem{
		Kind: KindDependabot, Scopes: []string{"repo"}, Command: "gh auth refresh -s repo", Problem: st.Unreadable[2].Problem,
	}, unkeyedScope(st.Scopes[0]), "the scope GitHub's words name, and the command that grants it")

	busy := r.capOf(t, name("octo-user", "busy-repo"), ListDependabot)
	assert.False(t, busy.truncated, "its next page read the rest")
	assert.Equal(t, githubtest.BusyAlertsOpen, busy.open, "GitHub's count, every one listed")
	assert.Equal(t, CapabilityEnabled, busy.capability, "alerts listed say they are on, whatever GitHub says of the setting")
	assert.Equal(t, CapabilityDisabled, r.capOf(t, name(acmeOrg, "other-repo"), ListDependabot).capability)

	events := r.events.All()
	require.NotEmpty(t, events)
	assert.Equal(t, event.SecurityUpdated{Open: 140, Cards: 10, Badge: 10, New: 140}, events[len(events)-1])
}

func TestASecondSweepAsksOnlyWhatChangedAndCountsNoAlertTwice(t *testing.T) {
	t.Parallel()

	r := fixtureRig(t)
	r.checkNow(t)

	r.clock.Advance(30 * time.Minute)
	r.sweep(t)

	codes := r.gh.readsOf(callCode)
	require.Len(t, codes, 16)

	for _, read := range codes[8:] {
		if read.repo == exampleRepo().String() {
			assert.Equal(t, `W/"code"`, read.ifNoneMatch, "each read is sent with its last answer's ETag")
		}
	}

	generic := r.gh.readsOf(callGeneric)
	assert.Len(t, generic, 8, "the generic secrets are read once a day")

	events := r.events.All()
	assert.Equal(t, event.SecurityUpdated{Open: 140, Cards: 10, Badge: 10}, events[len(events)-1],
		"a 304 keeps every alert, none new and none closed")

	r.clock.Advance(GenericEvery)
	r.sweep(t)
	assert.Len(t, r.gh.readsOf(callGeneric), 16, "and again a day later")
}

// closingCase is one way a second read of a repository answers, after a first that listed
// its alerts.
type closingCase struct {
	name string

	// second sets what the second read answers.
	second func(r *rig, at repo.Name)

	// kind is the kind of alert the case reads, and closed whether the second read closes
	// the alert the first listed and the second doesn't.
	kind   Kind
	closed bool
}

func TestAnAlertLeavesOnlyOnACompleteReadThatNoLongerListsIt(t *testing.T) {
	t.Parallel()

	both := []string{
		depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib"),
		depAlert(2, "GHSA-bbbb-bbbb-bbbb", "LOW", "other-lib"),
	}
	one := depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")

	cases := []closingCase{
		{
			name: "a complete list", kind: KindDependabot, closed: true,
			second: func(r *rig, at repo.Name) { r.gh.setGQL(at, listedWith(true, 1, false, one)) },
		},
		{
			name: "a complete list whose setting GitHub wouldn't say", kind: KindDependabot, closed: true,
			second: func(r *rig, at repo.Name) {
				a := listedWith(true, 1, false, one)
				a.setting = nil
				r.gh.setGQL(at, a)
			},
		},
		{
			name: "alerts turned off", kind: KindDependabot,
			second: func(r *rig, at repo.Name) { r.gh.setGQL(at, listedRepo(false)) },
		},
		{
			name: "cut short past it", kind: KindDependabot,
			second: func(r *rig, at repo.Name) { r.gh.setGQL(at, listedWith(true, 2, true, one)) },
		},
		{
			name: "fewer than GitHub counts", kind: KindDependabot,
			second: func(r *rig, at repo.Name) { r.gh.setGQL(at, listedWith(true, 2, false, one)) },
		},
		{
			name: "answered in part", kind: KindDependabot,
			second: func(r *rig, at repo.Name) {
				a := listedWith(true, 1, false, one)
				a.errs = []map[string]any{{"path": []any{"r0", "vulnerabilityAlerts", "nodes", 1}, "message": "Something went wrong"}}
				r.gh.setGQL(at, a)
			},
		},
		{
			name: "refused", kind: KindDependabot,
			second: func(r *rig, at repo.Name) {
				r.gh.setGQL(at, gqlRepo{
					data:    []byte(`{"isArchived": false, "defaultBranchRef": null, "vulnerabilityAlerts": null}`),
					setting: []byte(`{"hasVulnerabilityAlertsEnabled": true}`),
					errs: []map[string]any{{
						"type": "FORBIDDEN", "path": []any{"r0", "vulnerabilityAlerts"},
						"message": "Resource not accessible by personal access token",
					}},
				})
			},
		},
		{
			name: "not found", kind: KindDependabot,
			second: func(r *rig, at repo.Name) {
				r.gh.setGQL(at, gqlRepo{errs: []map[string]any{{"type": "NOT_FOUND", "path": []any{"r0"}, "message": "Gone"}}})
			},
		},
		{
			name: "a whole query that failed", kind: KindDependabot,
			second: func(r *rig, _ repo.Name) {
				r.gh.failGQL(&restAnswer{status: http.StatusBadGateway, body: `{"message": "Bad gateway"}`})
			},
		},
		{
			name: "a complete code scanning list", kind: KindCodeScanning, closed: true,
			second: func(r *rig, at repo.Name) {
				r.gh.setREST(callCode, at, list(`W/"2"`, codeAlert(1, "go/a", "high")))
			},
		},
		{
			name: "a code scanning list as it was (304)", kind: KindCodeScanning,
			second: func(*rig, repo.Name) {},
		},
		{
			name: "a code scanning list GitHub cut", kind: KindCodeScanning,
			second: func(r *rig, at repo.Name) {
				a := list(`W/"2"`, codeAlert(1, "go/a", "high"))
				a.headers = map[string]string{"Link": `<http://127.0.0.1/x?page=2>; rel="next"`}
				r.gh.setREST(callCode, at, a)
			},
		},
		{
			name: "code scanning turned off", kind: KindCodeScanning,
			second: func(r *rig, at repo.Name) {
				r.gh.setREST(callCode, at, restAnswer{status: http.StatusForbidden, body: githubtest.CodeScanningNotEnabled})
			},
		},
		{
			name: "code scanning refused", kind: KindCodeScanning,
			second: func(r *rig, at repo.Name) {
				r.gh.setREST(callCode, at, restAnswer{status: http.StatusNotFound, body: githubtest.RepositoryNotFound})
			},
		},
		{
			name: "code scanning failed", kind: KindCodeScanning,
			second: func(r *rig, at repo.Name) {
				r.gh.setREST(callCode, at, restAnswer{status: http.StatusServiceUnavailable, body: `{"message": "Down"}`})
			},
		},
		{
			name: "a secret list that leaves out a generic secret", kind: KindSecretScanning,
			second: func(r *rig, at repo.Name) {
				r.gh.setREST(callSecret, at, list(`W/"2"`, secretAlert(1, "github_personal_access_token")))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			at := exampleRepo()
			r := newRig(t, at)
			r.gh.setGQL(at, listedWith(true, 2, false, both...))
			r.gh.setREST(callCode, at, list(`W/"1"`, codeAlert(1, "go/a", "high"), codeAlert(2, "go/b", "low")))
			r.gh.setREST(callSecret, at, list(`W/"1"`, secretAlert(1, "github_personal_access_token")))
			r.gh.setREST(callGeneric, at, list(`W/"1"`, secretAlert(2, "password")))
			r.checkNow(t)
			require.Equal(t, map[int64]string{1: stateOpen, 2: stateOpen}, r.alertStates(t, at, tc.kind))

			tc.second(r, at)
			r.clock.Advance(time.Hour)
			r.checkNow(t)

			want := map[int64]string{1: stateOpen, 2: stateOpen}
			if tc.closed {
				want[2] = stateClosed
			}

			assert.Equal(t, want, r.alertStates(t, at, tc.kind))
		})
	}
}

func TestAGenericSecretClosesOnlyOnACompleteGenericRead(t *testing.T) {
	t.Parallel()

	at := exampleRepo()
	r := newRig(t, at)
	r.gh.setREST(callSecret, at, list(`W/"1"`, secretAlert(1, "github_personal_access_token")))
	r.gh.setREST(callGeneric, at, list(`W/"g1"`, secretAlert(2, "password"), secretAlert(3, "generic_api_key")))
	r.checkNow(t)

	r.gh.setREST(callGeneric, at, list(`W/"g2"`, secretAlert(3, "generic_api_key")))
	r.clock.Advance(time.Hour)
	r.sweep(t)
	assert.Equal(t, map[int64]string{1: stateOpen, 2: stateOpen, 3: stateOpen}, r.alertStates(t, at, KindSecretScanning),
		"a timed sweep reads the generic secrets once a day")

	r.checkNow(t)
	assert.Equal(t, map[int64]string{1: stateOpen, 2: stateClosed, 3: stateOpen}, r.alertStates(t, at, KindSecretScanning),
		"Check now reads them, and the complete generic list closes the one it no longer lists")

	r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = false })
	r.clock.Advance(2 * GenericEvery)
	r.checkNow(t)
	assert.Len(t, r.gh.readsOf(callGeneric), 2, "with Generic secrets off, none is read")
	assert.Equal(t, []string{"secret-scanning:acme-org/example-repo#1"}, keysOf(r.cards(t).Open),
		"nor shown, though still open")
	assert.Equal(t, []ListStatus{
		{List: ListDependabot, Enabled: 1}, {List: ListCodeScanning, Enabled: 1}, {List: ListSecretScanning, Enabled: 1},
	}, r.status(t).Lists)
}

func TestGenericSecretsAreReadOnlyWhereSecretScanningIsOn(t *testing.T) {
	t.Parallel()

	off := name(acmeOrg, "off-repo")
	r := newRig(t, exampleRepo(), off)
	r.gh.setREST(callSecret, off, restAnswer{status: http.StatusNotFound, body: githubtest.SecretScanningDisabled})
	r.checkNow(t)

	assert.Equal(t, []string{"acme-org/example-repo"}, r.gh.reposOf(callGeneric))
	assert.Equal(t, CapabilityDisabled, r.capOf(t, off, ListSecretScanning).capability)
	assert.Equal(t, CapabilityUnknown, r.capOf(t, off, ListGenericSecrets).capability)
}

func TestAListGitHubSaysIsOffIsAskedAgainAWeekLaterOrOnCheckNow(t *testing.T) {
	t.Parallel()

	off := name(acmeOrg, "off-repo")
	r := newRig(t, exampleRepo(), off)
	r.gh.setREST(callCode, off, restAnswer{status: http.StatusForbidden, body: githubtest.CodeScanningNotEnabled})
	r.sweep(t)

	c := r.capOf(t, off, ListCodeScanning)
	assert.Equal(t, CapabilityDisabled, c.capability)
	assert.Equal(t, ReadDisabled, c.read)
	assert.Equal(t, start, *c.checkedAt)

	r.clock.Advance(DisabledFor - time.Minute)
	r.sweep(t)
	assert.Equal(t, 1, timesRead(r, callCode, off), "a minute short of a week, it isn't asked again")
	assert.Equal(t, 2, timesRead(r, callCode, exampleRepo()))

	r.checkNow(t)
	assert.Equal(t, 2, timesRead(r, callCode, off), "Check now asks it again")

	r.clock.Advance(DisabledFor)
	r.gh.setREST(callCode, off, list(`W/"on"`, codeAlert(1, "go/a", "high")))
	r.sweep(t)
	assert.Equal(t, CapabilityEnabled, r.capOf(t, off, ListCodeScanning).capability, "a week on, it is asked again")
}

// timesRead is how many times the rig's fake GitHub was sent call on at.
func timesRead(r *rig, call string, at repo.Name) int {
	n := 0

	for _, got := range r.gh.reposOf(call) {
		if got == at.String() {
			n++
		}
	}

	return n
}

func TestAScopeRefusalTurnsOffTheListWhereItWasRefusedUntilCheckNow(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.gh.setREST(callSecret, exampleRepo(), restAnswer{
		status: http.StatusForbidden, body: githubtest.AlertsNotAccessible,
		headers: map[string]string{"X-OAuth-Scopes": "read:org, gist", "X-Accepted-OAuth-Scopes": "repo, security_events"},
	})
	r.sweep(t)

	st := r.status(t)
	require.Len(t, st.Scopes, 1)
	assert.Equal(t, ScopeProblem{
		Kind: KindSecretScanning, Scopes: []string{"repo", "security_events"},
		Command: "gh auth refresh -s security_events", Problem: "Resource not accessible by personal access token",
	}, unkeyedScope(st.Scopes[0]))

	r.clock.Advance(time.Hour)
	r.sweep(t)
	assert.Equal(t, 1, timesRead(r, callSecret, exampleRepo()), "no read is sent where the scope was missing")
	assert.Equal(t, 2, timesRead(r, callSecret, other), "the same list elsewhere is read as ever")
	assert.Equal(t, 2, timesRead(r, callCode, exampleRepo()), "and the other lists there")

	r.gh.setREST(callSecret, exampleRepo(), restAnswer{body: "[]"})
	r.checkNow(t)
	assert.Equal(t, 2, timesRead(r, callSecret, exampleRepo()), "Check now asks again")
	assert.Empty(t, r.status(t).Scopes)
}

func TestAQueryRefusedForWantOfAScopeTurnsDependabotOff(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.failGQL(&restAnswer{body: `{"data": null, "errors": [{"type": "INSUFFICIENT_SCOPES", "message": ` +
		`"Your token has not been granted the required scopes to execute this query. The 'vulnerabilityAlerts' field ` +
		`requires one of the following scopes: ['repo'], but your token has only been granted the: ['read:org'] scopes."}]}`})
	r.sweep(t)

	assert.Equal(t, ReadNeedsScope, r.capOf(t, exampleRepo(), ListDependabot).read)
	assert.Equal(t, "gh auth refresh -s repo", r.status(t).Scopes[0].Command)

	r.sweep(t)
	assert.Equal(t, 1, r.gh.calls.Count(callGraphQL), "the query isn't sent again until Check now")
}

func TestARepositoryThatLeavesTheSetStopsShowingWithoutClosing(t *testing.T) {
	t.Parallel()

	pinned := name(acmeOrg, "pinned-repo")
	r := newRig(t)
	r.repos.set(nil, reporules.Rules{Pinned: []string{"acme-org/pinned-repo", "octo-org"}})
	r.gh.setGQL(pinned, listedWith(true, 1, false, depAlert(4, "GHSA-cccc-cccc-cccc", "HIGH", "example-lib")))
	r.checkNow(t)

	view := r.cards(t)
	require.Len(t, view.Open, 1, "a pinned repository's alerts show though it isn't cloned, and a pinned org is no repository")
	assert.False(t, view.Open[0].Rows[0].Cloned)

	r.repos.set(nil, reporules.Rules{})
	r.clock.Advance(time.Hour)
	r.checkNow(t)
	assert.Empty(t, r.cards(t).Open, "unpinned, it stops showing")
	assert.Equal(t, map[int64]string{4: stateOpen}, r.alertStates(t, pinned, KindDependabot), "never recorded as closed")
	assert.Equal(t, 0, r.status(t).Repos)
	assert.Equal(t, "There are no repositories to read: none of your clones is on GitHub, and none is pinned.",
		r.status(t).Summary)
	assert.Equal(t, r.status(t).Summary, r.status(t).Learned)

	r.repos.set([]repo.Name{pinned}, reporules.Rules{})
	r.checkNow(t)

	view = r.cards(t)
	require.Len(t, view.Open, 1, "back, as a clone")
	assert.True(t, view.Open[0].Rows[0].Cloned)
	assert.Equal(t, "2026-11-28T09:00:00Z", view.Open[0].Rows[0].Alerts[0].FirstSeenAt, "first seen when it first was")

	var seen time.Time

	require.NoError(t, r.svc.db.QueryRowContext(t.Context(),
		`SELECT last_seen_at FROM security_alerts WHERE repo_name = 'pinned-repo' AND number = 4`).Scan(&seen))
	assert.Equal(t, start.Add(time.Hour), seen.UTC(), "seen again by the read that brought it back")
}

func TestAMutedRepositoryIsNeverRead(t *testing.T) {
	t.Parallel()

	quiet, loud := name(acmeOrg, "quiet-repo"), name(acmeOrg, "loud-repo")
	r := newRig(t)
	r.repos.set([]repo.Name{quiet, loud, exampleRepo()},
		reporules.Rules{Pinned: []string{"acme-org/loud-repo"}, Muted: []string{"acme-org", "acme-org/quiet-repo"}})
	r.checkNow(t)

	assert.Equal(t, []string{"acme-org/loud-repo"}, r.gh.reposOf(callCode),
		"a muted org's repositories are left out, but for one pinned itself")
}

func TestAClonesListingInPartKeepsTheClonesItMayHaveMissed(t *testing.T) {
	t.Parallel()

	away := name(acmeOrg, "away-repo")
	r := newRig(t, exampleRepo(), away)
	r.checkNow(t)

	r.repos.mu.Lock()
	r.repos.clones = Clones{Repos: []repo.Name{exampleRepo()}}
	r.repos.mu.Unlock()
	r.checkNow(t)
	assert.Equal(t, 2, r.status(t).Repos, "a clone in a location that couldn't be read is still followed")

	r.repos.mu.Lock()
	r.repos.rules = reporules.Rules{Muted: []string{"acme-org/away-repo"}}
	r.repos.mu.Unlock()
	r.checkNow(t)
	assert.Equal(t, 1, r.status(t).Repos, "unless it is muted now")
}

func TestTheRESTReadsWaitWhileTheBudgetIsLow(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	refill := start.Add(40 * time.Minute)
	r.budget.hold(refill)
	r.checkNow(t)

	assert.Equal(t, 1, r.gh.calls.Count(callGraphQL), "Dependabot's query spends GraphQL's budget")
	assert.Zero(t, r.gh.calls.Count(callCode)+r.gh.calls.Count(callSecret)+r.gh.calls.Count(callGeneric))
	assert.Equal(t, "2026-11-28T09:40:00Z", r.status(t).HeldUntil)

	r.budget.hold(time.Time{})
	r.checkNow(t)
	assert.Equal(t, 1, r.gh.calls.Count(callCode))
	assert.Empty(t, r.status(t).HeldUntil)
}

func TestARateLimitStopsTheRESTReadsLeft(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), restAnswer{status: http.StatusTooManyRequests, body: `{"message": "API rate limit exceeded"}`})
	r.checkNow(t)

	assert.Equal(t, ReadUnread, r.capOf(t, exampleRepo(), ListCodeScanning).read, "a rate limit isn't the list's")
	assert.Zero(t, r.gh.calls.Count(callSecret), "no other read is sent")
}

func TestSignedOutReadsNothingAndSaysSo(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.tokens.Fail(github.ErrNotLoggedIn)

	st := r.checkNow(t)
	assert.Zero(t, r.gh.calls.Len())
	assert.NotEmpty(t, st.Error)
	assert.Equal(t, ReadUnread, r.capOf(t, exampleRepo(), ListDependabot).read)
}

func TestTheSwitchOffReadsNothingAndShowsNothing(t *testing.T) {
	t.Parallel()

	r := fixtureRig(t)
	r.checkNow(t)
	calls := r.gh.calls.Len()

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	st := r.checkNow(t)
	assert.Equal(t, emptyStatus(), st)
	assert.Equal(t, calls, r.gh.calls.Len(), "no request")

	empty := View{
		Open: []Card{}, Snoozed: []Card{}, Dismissed: []Card{}, Lens: LensFix, Order: SortLevel, Shown: emptyShown(),
		Batches: []BatchProgress{}, Passes: []NextPass{},
	}
	version, err := versionOf(empty)
	require.NoError(t, err)

	empty.Version = version
	assert.Equal(t, empty, r.cards(t))
	assert.Zero(t, r.svc.every(t.Context()))
}

func TestAFixBranchIsAskedAboutUntilItsAlertCloses(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	testutil.Exec(t, r.svc.db, `INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, task_branch, launched_at)
		VALUES ('dependabot', 'GHSA-aaaa-aaaa-aaaa', 'acme-org', 'example-repo', 'worktree-sec-lib-2026-11-28', ?),
		('dependabot', 'GHSA-bbbb-bbbb-bbbb', 'acme-org', 'example-repo', 'worktree-sec-old-2026-11-01', ?)`, start, start)
	testutil.Exec(t, r.svc.db, `UPDATE security_fixes SET closed_at = ? WHERE task_branch = 'worktree-sec-old-2026-11-01'`, start)

	a := listedWith(true, 0, false)
	a.data = []byte(strings.Replace(string(a.data), `"isArchived": false,`, `"isArchived": false, "f0": {"nodes": [`+
		`{"number": 46, "state": "MERGED", "mergedAt": "2026-11-28T08:30:00Z", "isCrossRepository": false}]},`, 1))
	r.gh.setGQL(exampleRepo(), a)
	r.checkNow(t)

	queries, _ := r.gh.sent()
	require.Len(t, queries, 1)
	assert.Contains(t, queries[0], `f0: pullRequests(headRefName: "worktree-sec-lib-2026-11-28"`)
	assert.NotContains(t, queries[0], "worktree-sec-old", "a fix whose alert closed is resolved")

	type fix struct {
		number int64
		state  string
	}

	assert.Equal(t, []fix{{number: 46, state: "merged"}, {}}, testutil.Query(t, r.svc.db,
		func(f *fix) []any { return []any{&f.number, &f.state} },
		`SELECT pr_number, pr_state FROM security_fixes ORDER BY task_branch`))
}
