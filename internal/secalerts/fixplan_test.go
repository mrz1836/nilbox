package secalerts

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/secalertstest"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A repository's fix plan, read from what a sweep stored: the mockup's example-api, 112
// alerts that 24 fixes clear, 23 of them in one session.

// exampleAPI is acme-org/example-api, the repository of the 112 alerts.
func exampleAPI() repo.Name {
	return name(acmeOrg, "example-api")
}

// unitsGitHub is a GitHub in the process that lists, on every repository, the open alerts
// a test gives it, every list on and read whole.
type unitsGitHub struct {
	mu         sync.Mutex
	dependabot map[string][]github.DependabotAlert
	code       map[string][]github.CodeScanningAlert
	secrets    map[string][]github.SecretScanningAlert
}

func (g *unitsGitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, _ map[string][]string, _ map[string][]int,
) (map[string]github.RepoAlerts, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	out := map[string]github.RepoAlerts{}

	for _, r := range repos {
		alerts := append([]github.DependabotAlert{}, g.dependabot[r.Key()]...)
		out[r.Key()] = github.RepoAlerts{
			Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOn, Alerts: alerts, Open: len(alerts),
			FixPulls: map[string]github.AlertPull{}, Pulls: map[int]github.AlertPull{},
		}
	}

	return out, nil
}

func (g *unitsGitHub) CodeScanningAlerts(
	_ context.Context, r repo.Name, _ string,
) (*github.AlertList[github.CodeScanningAlert], error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return &github.AlertList[github.CodeScanningAlert]{Alerts: append([]github.CodeScanningAlert{}, g.code[r.Key()]...)}, nil
}

// SecretScanningAlerts lists the generic secrets on a read naming their types, and the rest
// on the default list's.
func (g *unitsGitHub) SecretScanningAlerts(
	_ context.Context, r repo.Name, _ string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	out := []github.SecretScanningAlert{}

	for _, a := range g.secrets[r.Key()] {
		if isGeneric(a.SecretType) == (len(types) > 0) {
			out = append(out, a)
		}
	}

	return &github.AlertList[github.SecretScanningAlert]{Alerts: out}, nil
}

func (g *unitsGitHub) AdvisoryRanges(context.Context, []string) (map[string]github.AdvisoryRanges, error) {
	return map[string]github.AdvisoryRanges{}, nil
}

// change changes what g lists, under its lock.
func (g *unitsGitHub) change(fn func(g *unitsGitHub)) {
	g.mu.Lock()
	defer g.mu.Unlock()

	fn(g)
}

// unitsRig is a rig whose Service reads gh, following clones.
func unitsRig(t *testing.T, gh *unitsGitHub, clones ...repo.Name) *rig {
	t.Helper()

	r := newRig(t, clones...)
	r.gitHub = gh
	r.svc = r.serviceOver(testutil.DB(t))
	byFix(t, r.svc)

	return r
}

// exampleAPIGitHub is a GitHub that lists example-api's 112 alerts, raised before the
// rig's start (secalertstest.ExampleAPIAlerts): 78 Dependabot alerts numbered from 1, the
// advisories of one package the same in every manifest; 33 code scanning alerts numbered
// from 101, each rule's places in their files' order; and a leaked generic API key, number
// 201.
func exampleAPIGitHub() *unitsGitHub {
	key := exampleAPI().Key()
	a := secalertstest.ExampleAPIAlerts(start)

	return &unitsGitHub{
		dependabot: map[string][]github.DependabotAlert{key: a.Dependabot},
		code:       map[string][]github.CodeScanningAlert{key: a.CodeScanning},
		secrets:    map[string][]github.SecretScanningAlert{key: a.Secrets},
	}
}

// planOf is the fix plan of r, which must read.
func planOf(t *testing.T, rg *rig, r repo.Name) FixPlan {
	t.Helper()

	plan, err := rg.svc.RepoFixPlan(t.Context(), r.String())
	require.NoError(t, err)

	return plan
}

// unitOf is the unit keyed key in plan, which must hold it.
func unitOf(t *testing.T, plan FixPlan, key string) Unit {
	t.Helper()

	i := slices.IndexFunc(plan.Units, func(u Unit) bool { return u.Key == key })
	require.GreaterOrEqual(t, i, 0, "%s is a unit", key)

	return plan.Units[i]
}

// batchableKeys are the keys of plan's units a batch may take, in its order.
func batchableKeys(plan FixPlan) []string {
	var out []string

	for _, u := range plan.Units {
		if u.Batchable {
			out = append(out, u.Key)
		}
	}

	return out
}

func TestTheExampleAPIsHundredAndTwelveAlertsAreTwentyFourFixes(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	open := r.cards(t).Open

	plan := planOf(t, r, exampleAPI())
	require.True(t, plan.Enabled)
	assert.Equal(t, "acme-org/example-api", plan.RepoKey)
	require.Len(t, plan.Units, 24, "112 alerts, 24 fixes")

	cards := map[string]bool{}
	for _, u := range plan.Units {
		cards[string(u.Kind)+":"+u.Ecosystem+"/"+packageKey(u.Ecosystem, u.Package)+u.Rule+u.SecretType] = true
	}

	assert.Len(t, open, len(cards),
		"the tab by fix: one card per package (each in every manifest), rule, or secret, where it was one per advisory (79)")
	assert.Len(t, open, 23, "the 17 bumps are 16 packages, lodash in two manifests; 6 rules; a secret")

	lodash := cardOf(t, open, "dependabot:npm/lodash")
	require.NotNil(t, lodash.Package)
	assert.Equal(t, "4.17.21", lodash.Package.To, "its title's version is the highest patched")
	assert.Len(t, lodash.Package.Advisories, 6, "six advisories, each once though two manifests hold it")
	assert.Equal(t, 12, lodash.Alerts)
	require.Len(t, lodash.Rows, 1, "one row for the repository, every manifest there")
	assert.Equal(t, []string{"tools/package.json", "web/package.json"}, rowManifests(lodash.Rows[0]))

	var (
		total  SeverityCounts
		byKind = map[Kind][2]int{}
	)

	for _, u := range plan.Units {
		total.Critical += u.Counts.Critical
		total.High += u.Counts.High
		total.Medium += u.Counts.Medium
		total.Low += u.Counts.Low
		got := byKind[u.Kind]
		byKind[u.Kind] = [2]int{got[0] + 1, got[1] + len(u.Alerts)}
	}

	assert.Equal(t, SeverityCounts{Critical: 4, High: 24, Medium: 74, Low: 10}, total, "a secret is critical")
	assert.Equal(t, 112, total.Total())
	assert.Equal(t, map[Kind][2]int{
		KindDependabot: {17, 78}, KindCodeScanning: {6, 33}, KindSecretScanning: {1, 1},
	}, byKind)

	batchable := batchableKeys(plan)
	assert.Len(t, batchable, 23, "every fix but the leaked secret")
	assert.Equal(t, FixScopes{
		All: ScopeCount{Units: 23, Alerts: 111}, CriticalHigh: ScopeCount{Units: 7, Alerts: 49},
		Runtime: ScopeCount{Units: 18, Alerts: 94}, Dependabot: ScopeCount{Units: 17, Alerts: 78},
		CodeScanning: ScopeCount{Units: 6, Alerts: 33},
	}, plan.Scopes)

	web := unitOf(t, plan, "dependabot:npm:lodash:web/package.json")
	assert.Len(t, web.Alerts, 6, "six advisories, one bump")
	assert.Equal(t, "4.17.21", web.To)
	assert.Equal(t, "4.17.15", web.Requires)
	assert.Equal(t, ScopeRuntime, web.Scope)
	assert.Equal(t, "2026-10-27T09:00:00Z", web.OldestAt, "32 days before the sweep")

	tools := unitOf(t, plan, "dependabot:npm:lodash:tools/package.json")
	assert.Len(t, tools.Alerts, 6, "the same advisories in another manifest are another bump")
	assert.Equal(t, ScopeDevelopment, tools.Scope)

	sql := unitOf(t, plan, "code-scanning:CodeQL:go/sql-injection")
	assert.Equal(t, 14, sql.Places)
	assert.Len(t, sql.Files, 6, "14 places in 6 files")

	secret := unitOf(t, plan, "secret:201")
	assert.False(t, secret.Batchable)
	assert.Equal(t, "Generic API key", secret.Label)

	tenWorst := []string{
		"dependabot:go:github.com/go-git/go-git/v5:go.mod", "dependabot:go:golang.org/x/crypto:go.mod",
		"dependabot:npm:@babel/traverse:tools/package.json", "code-scanning:CodeQL:go/sql-injection",
		"dependabot:npm:lodash:tools/package.json", "dependabot:npm:lodash:web/package.json",
		"dependabot:go:golang.org/x/net:go.mod", "dependabot:go:github.com/docker/docker:go.mod",
		"dependabot:npm:vite:web/package.json", "code-scanning:CodeQL:go/path-injection",
	}
	assert.Equal(t, tenWorst, batchable[:BatchWarnAbove])

	reversed := slices.Clone(batchable)
	slices.Reverse(reversed)

	all, err := PlanBatch(t.Context(), r.svc, "acme-org/example-api", reversed)
	require.NoError(t, err)
	assert.Equal(t, batchable, unitKeys(all.Units), "worst first, whatever order they were ticked in")
	assert.Equal(t, 111, all.Alerts)
	assert.Len(t, all.AlertKeys(), 111)
	assert.True(t, all.Large, "23 fixes in one session are warned of")
	assert.Empty(t, all.LeftOut)

	pass, err := PlanBatch(t.Context(), r.svc, "acme-org/example-api", batchable[:BatchWarnAbove])
	require.NoError(t, err)
	assert.Equal(t, tenWorst, unitKeys(pass.Units), "the 10 worst are pass 1")
	assert.False(t, pass.Large)

	_, err = PlanBatch(t.Context(), r.svc, "acme-org/example-api", append(slices.Clone(batchable), "secret:201"))
	require.ErrorIs(t, err, ErrBadBatch, "the secret stays out")
}

func TestAUnitSummaryCountsItsAlertsAndListsNone(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	plan := planOf(t, r, exampleAPI())
	sums := summaries(plan.Units)
	require.Len(t, sums, len(plan.Units))

	for i, s := range sums {
		u := plan.Units[i]
		assert.Equal(t, u.Key, s.Key)
		assert.Equal(t, len(u.Alerts), s.AlertCount)
		assert.Equal(t, len(u.Files), s.FileCount)
		assert.Equal(t, u.Counts, s.Counts)
		assert.Equal(t, u.Batchable, s.Batchable)
		assert.NotNil(t, s.AtLeast)
		assert.Equal(t, u.URL, s.URL, "%s names one page, its worst alert's", u.Key)
		assert.NotEmpty(t, s.URL, u.Key)
		sums[i].URL = ""
	}

	data, err := json.Marshal(sums)
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"alerts"`, "no alert one by one")
	assert.NotContains(t, string(data), "/security/", "nor any other alert's page")
	assert.NotContains(t, string(data), "internal/store/query.go", "nor a place of a rule")
	assert.Equal(t, 14, sums[slices.IndexFunc(sums, func(s UnitSummary) bool {
		return s.Key == "code-scanning:CodeQL:go/sql-injection"
	})].Places)
}

func TestAUnitSummaryNamesItsAdvisoriesByID(t *testing.T) {
	t.Parallel()

	u := Unit{
		Kind: KindDependabot,
		Alerts: []UnitAlert{
			{GHSA: "GHSA-bbbb-0000-0000", CVEs: []string{"CVE-2026-2", "CVE-2026-1"}},
			{GHSA: "GHSA-aaaa-0000-0000", CVEs: []string{}},
			{GHSA: "GHSA-bbbb-0000-0000", CVEs: []string{"CVE-2026-2"}},
		},
		Clones: []UnitClone{{GHSA: "GHSA-cccc-0000-0000"}},
	}

	assert.Equal(t, []string{
		"CVE-2026-1", "CVE-2026-2", "GHSA-aaaa-0000-0000", "GHSA-bbbb-0000-0000", "GHSA-cccc-0000-0000",
	}, u.Summary().IDs, "its alerts' and its clone rows' advisories, each once, A to Z")
	assert.Equal(t, []string{}, Unit{Kind: KindCodeScanning}.Summary().IDs, "a rule names none, never nil")

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	card := repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI())

	for _, u := range planOf(t, r, exampleAPI()).Units {
		for _, a := range u.Alerts {
			if a.GHSA != "" {
				assert.Contains(t, u.Summary().IDs, a.GHSA, "%s names its alerts' advisories", u.Key)
			}
		}

		assert.Equal(t, u.Summary().IDs, summaryOf(t, card, u.Key).IDs,
			"%s names the same advisories on its repository's card, which lists no alert", u.Key)
	}
}

func TestAUnitKeepsItsKeyFromOneSweepToTheNext(t *testing.T) {
	t.Parallel()

	gh := exampleAPIGitHub()
	r := unitsRig(t, gh, exampleAPI())
	r.sweep(t)

	before := planOf(t, r, exampleAPI())

	key := exampleAPI().Key()

	// GitHub closes lodash's first advisory in web/package.json and one place of
	// go/sql-injection, and raises a new advisory on axios, numbered past the rest.
	gh.change(func(g *unitsGitHub) {
		g.dependabot[key] = slices.DeleteFunc(g.dependabot[key], func(a github.DependabotAlert) bool { return a.Number == 1 })
		g.dependabot[key] = append(g.dependabot[key], github.DependabotAlert{
			Number: 300, CreatedAt: start, GHSA: "GHSA-p999-a000-xxxx", Summary: "A new flaw in axios", Severity: "HIGH",
			Package: "axios", Ecosystem: npmEcosystem, VulnerableRange: "< 1.8.2", PatchedVersion: "1.8.2",
			ManifestPath: webManifest, Requirements: "= 1.6.0", Scope: "RUNTIME",
		})
		g.code[key] = slices.DeleteFunc(g.code[key], func(a github.CodeScanningAlert) bool { return a.Number == 101 })
	})
	r.clock.Advance(time.Hour)
	r.sweep(t)

	after := planOf(t, r, exampleAPI())

	assert.Equal(t, slices.Sorted(slices.Values(unitKeys(before.Units))), slices.Sorted(slices.Values(unitKeys(after.Units))),
		"the same fixes, keyed the same")

	web := unitOf(t, after, "dependabot:npm:lodash:web/package.json")
	assert.Len(t, web.Alerts, 5)

	axios := unitOf(t, after, "dependabot:npm:axios:web/package.json")
	assert.Len(t, axios.Alerts, 5, "a new advisory joins the bump")
	assert.Equal(t, "1.8.2", axios.To, "which now moves to the newer fix")
	assert.Equal(t, SeverityHigh, axios.Severity)

	assert.Equal(t, 13, unitOf(t, after, "code-scanning:CodeQL:go/sql-injection").Places)
}

func TestAFixPlanReadsTheOpenListOfOneRepository(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "example-web")
	gh := exampleAPIGitHub()
	gh.dependabot[other.Key()] = []github.DependabotAlert{{
		Number: 1, GHSA: "GHSA-p001-a000-xxxx", Severity: "HIGH", Package: lodashPkg, Ecosystem: npmEcosystem,
		PatchedVersion: "4.17.21", ManifestPath: "package.json", Scope: "RUNTIME",
	}}

	r := unitsRig(t, gh, exampleAPI(), other)
	r.sweep(t)

	t.Run("one repository's units alone", func(t *testing.T) {
		t.Parallel()

		plan := planOf(t, r, other)
		assert.Equal(t, []string{"dependabot:npm:lodash:package.json"}, unitKeys(plan.Units))

		_, err := PlanBatch(t.Context(), r.svc, other.String(), []string{"dependabot:npm:axios:web/package.json"})
		require.ErrorIs(t, err, ErrBadBatch, "a unit of another repository is none of this one's")
		assert.Equal(t, "None of the fixes ticked is open on acme-org/example-web any more: look at it again.",
			uierr.Message(err))

		b, err := PlanBatch(t.Context(), r.svc, other.String(), []string{
			"dependabot:npm:axios:web/package.json", "dependabot:npm:lodash:package.json",
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"dependabot:npm:lodash:package.json"}, unitKeys(b.Units))
		assert.Equal(t, []string{"dependabot:npm:axios:web/package.json"}, leftOutKeys(b))
		assert.True(t, b.LeftOut[0].Gone)
	})

	t.Run("a repository the sweep doesn't read has none", func(t *testing.T) {
		t.Parallel()

		plan := planOf(t, r, name(acmeOrg, "example-elsewhere"))
		assert.True(t, plan.Enabled)
		assert.Empty(t, plan.Units)
		assert.NotNil(t, plan.Units)
	})

	t.Run("a name that is no repository", func(t *testing.T) {
		t.Parallel()

		_, err := r.svc.RepoFixPlan(t.Context(), "example-api")
		require.ErrorIs(t, err, ErrBadRepository)
		require.NotErrorIs(t, err, ErrBadBatch, "a plan read is no batch")
		assert.Equal(t, "That repository isn't on the Security tab.", uierr.Message(err))

		_, err = PlanBatch(t.Context(), r.svc, "example-api", []string{"dependabot:npm:lodash:package.json"})
		require.ErrorIs(t, err, ErrBadRepository)
	})
}

func TestAFixPlanLeavesOutWhatTheUsersTriageSetsAside(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetAlert, Key: "dependabot:acme-org/example-api#1"}}, 3)
	require.NoError(t, err)

	_, err = r.svc.Dismiss(t.Context(), []Target{{Of: TargetCard, Key: "code-scanning:CodeQL/js/incomplete-sanitization"}})
	require.NoError(t, err)

	plan := planOf(t, r, exampleAPI())
	assert.Len(t, plan.Units, 23, "the rule dismissed is no fix to do")
	assert.Len(t, unitOf(t, plan, "dependabot:npm:lodash:web/package.json").Alerts, 5, "the alert snoozed is left out")

	_, err = r.svc.Snooze(t.Context(), []Target{{Of: TargetRepo, Key: "acme-org/example-api"}}, 3)
	require.NoError(t, err)

	plan = planOf(t, r, exampleAPI())
	assert.Empty(t, plan.Units, "a repository set aside whole has nothing to fix")
	assert.NotNil(t, plan.Units)
}

func TestAFixPlanLeavesAFixAtWorkOutOfABatch(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	// braces' one advisory is alert 33 (lodash's six, axios's four, vite's seven, express's
	// four, path-to-regexp's three, undici's five, and follow-redirects' three come first).
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched("dependabot:acme-org/example-api#33")))
	r.live.set(r.fixSession(exampleAPI()))

	plan := planOf(t, r, exampleAPI())

	braces := unitOf(t, plan, "dependabot:npm:braces:web/package.json")
	assert.Equal(t, RowFixing, braces.State)
	require.NotNil(t, braces.Context.Session)
	assert.Equal(t, "s-fix", braces.Context.Session.ID)
	assert.False(t, braces.Batchable)
	assert.Equal(t, ScopeCount{Units: 22, Alerts: 110}, plan.Scopes.All, "the fix at work is in no scope")

	b, err := PlanBatch(t.Context(), r.svc, "acme-org/example-api", []string{
		"dependabot:npm:braces:web/package.json", "dependabot:npm:ws:web/package.json",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"dependabot:npm:ws:web/package.json"}, unitKeys(b.Units))
	assert.Equal(t, []string{"dependabot:npm:braces:web/package.json"}, leftOutKeys(b), "left out, and said so")
	assert.Equal(t, "A fix's session is at work on it.", b.LeftOut[0].Reason)

	_, err = PlanBatch(t.Context(), r.svc, "acme-org/example-api", []string{"dependabot:npm:braces:web/package.json"})
	require.ErrorIs(t, err, ErrBadBatch)
	assert.True(t, strings.HasPrefix(uierr.Message(err), "Each fix ticked on acme-org/example-api is already being handled"))
}

func TestAFixOfOneOfAUnitsAdvisoriesHandlesThoseItsFixReaches(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	// axios's first advisory is alert 7, of its four, each fixed in the same version; a fix
	// is recorded per advisory, and the bump it makes clears each.
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched("dependabot:acme-org/example-api#7")))
	r.live.set(r.fixSession(exampleAPI()))

	axios := unitOf(t, planOf(t, r, exampleAPI()), "dependabot:npm:axios:web/package.json")
	assert.Equal(t, RowFixing, axios.State, "the fix's version reaches each of its four advisories' fix")
	assert.Empty(t, states(axios.Partly))
	assert.False(t, axios.Ticked)
	assert.Equal(t, RowFixing, rowOf(t, r.cards(t), "dependabot:npm/axios", exampleAPI()).State,
		"and the package's row reads it so")

	_, err := PlanBatch(t.Context(), r.svc, "acme-org/example-api", []string{"dependabot:npm:axios:web/package.json"})
	require.ErrorIs(t, err, ErrBadBatch, "a batch leaves it out")
}

func TestABatchOnSampleAlertsIsRefused(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	src, _ := sampleSource(t)
	require.NoError(t, StandIn(t.Context(), r.svc, src))
	r.sweep(t)

	plan := planOf(t, r, sampleRepo())
	assert.True(t, plan.Samples, "the dialog may show a sample repository's units")
	require.NotEmpty(t, plan.Units)

	_, err := PlanBatch(t.Context(), r.svc, sampleRepo().String(), []string{plan.Units[0].Key})
	require.ErrorIs(t, err, ErrSampleRepository)
	assert.Equal(t, "Fix is off on sample alerts: their repositories are samples, not yours.", uierr.Message(err))
}

func TestAFixPlanTakesTheRowsTheClonesRaise(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	quiet := planOf(t, r, rr.quiet)
	require.Len(t, quiet.Units, 1, "no alert of GitHub's there, its clone requires a version the advisory covers")

	u := quiet.Units[0]
	assert.Equal(t, "dependabot:go:"+netModule+":go.mod", u.Key, "keyed as GitHub's alert there would be")
	assert.Empty(t, u.Alerts)
	require.Len(t, u.Clones, 1)
	assert.Equal(t, "dependabot:acme-org/quiet@"+ghsaRadius, u.Clones[0].Blast.Key)
	assert.Equal(t, "0.31.0", u.To)
	assert.True(t, u.Ticked)
	assert.Equal(t, ScopeCount{Units: 1}, quiet.Scopes.All, "a fix, never an alert")

	b, err := PlanBatch(t.Context(), r.svc, rr.quiet.String(), []string{u.Key})
	require.NoError(t, err)
	assert.Equal(t, []string{"dependabot:acme-org/quiet@" + ghsaRadius}, b.AlertKeys())

	indirect := planOf(t, r, rr.indirect)
	assert.Equal(t, []string{"dependabot:go:" + netModule + ":tools/go.mod"}, unitKeys(indirect.Units),
		"by the go.mod that requires it")

	assert.Empty(t, planOf(t, r, rr.fixed).Units, "fixed on GitHub, its clone behind: fetching it clears it")
	assert.Empty(t, planOf(t, r, rr.current).Units, "a clone past the range")

	_, err = r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: radiusCard}}, 3)
	require.NoError(t, err)

	assert.Empty(t, planOf(t, r, rr.quiet).Units, "the card snoozed takes its clone rows with it")
	assert.Empty(t, planOf(t, r, rr.alerted).Units)
}

func TestAFixPlanHoldsNothingWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	plan := planOf(t, r, exampleAPI())
	assert.False(t, plan.Enabled)
	assert.Empty(t, plan.Units)
	assert.NotNil(t, plan.Units)

	_, err := PlanBatch(t.Context(), r.svc, "acme-org/example-api", []string{"dependabot:npm:ws:web/package.json"})
	require.ErrorIs(t, err, ErrBadBatch)
	assert.Equal(t, "Security alerts are off, so there is nothing to fix.", uierr.Message(err))

	_, err = PlanBatch(t.Context(), r.svc, "acme-org/example-api", nil)
	assert.Equal(t, "Tick at least one fix.", uierr.Message(err), "the keys are checked before anything is read")
}
