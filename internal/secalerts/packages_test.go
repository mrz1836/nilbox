package secalerts

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
)

// A Dependabot card is a package bump: every advisory of one package of one ecosystem, on
// every repository, a row each holding every manifest there, its advisories listed, its
// title's version the highest patched.

// rowManifests are the manifests row's alerts name, each once, A to Z.
func rowManifests(row Row) []string {
	out := make([]string, 0, len(row.Alerts))
	for _, a := range row.Alerts {
		out = append(out, a.ManifestPath)
	}

	slices.Sort(out)

	return slices.Compact(out)
}

// pkgAlert is Dependabot's alert number on r for pkg of ecosystem in manifest, of advisory
// ghsa, of severity, first patched in patched.
func pkgAlert(r repo.Name, number int, ghsa, ecosystem, pkg, manifest string, severity Severity, patched string) shownAlert {
	a := depUnitAlert(number, ghsa, pkg, manifest, severity)
	a.repo = r
	a.row.fields.Ecosystem, a.row.fields.PatchedVersion = ecosystem, patched
	a.row.fields.AdvisoryURL = "https://github.com/advisories/" + ghsa
	a.keys = alertKeys{}

	return a.keyed()
}

// placedOpen places alerts, none set aside, and returns the open list.
func placedOpen(t *testing.T, alerts []shownAlert) []Card {
	t.Helper()

	view, _, err := placeCards(t.Context(), alerts, placing{
		caps: map[capKey]capRow{}, triage: map[triageKey]triageRow{}, now: rowNow, facts: noFacts(rowNow),
	})
	require.NoError(t, err)

	return view.Open
}

func TestADependabotCardIsOnePackageAcrossItsAdvisoriesAndRepositories(t *testing.T) {
	t.Parallel()

	web, api := name(acmeOrg, "web-app"), name(acmeOrg, "example-api")
	alerts := []shownAlert{
		// lodash: three advisories, on two repositories, in two manifests on one.
		pkgAlert(web, 1, "GHSA-aaaa-aaaa-aaaa", "NPM", "lodash", "web/package.json", SeverityHigh, "4.17.12"),
		pkgAlert(web, 2, "GHSA-bbbb-bbbb-bbbb", "NPM", "lodash", "web/package-lock.json", SeverityCritical, lodashFixed),
		pkgAlert(web, 3, "GHSA-aaaa-aaaa-aaaa", "NPM", "lodash", "tools/package.json", SeverityHigh, "4.17.12"),
		pkgAlert(api, 4, "GHSA-cccc-cccc-cccc", "NPM", "lodash", "package.json", SeverityMedium, "4.17.19"),
		// requests in npm and in pip: the same name, two ecosystems, two cards.
		pkgAlert(api, 5, "GHSA-dddd-dddd-dddd", "NPM", "requests", "package.json", SeverityLow, "2.0.0"),
		pkgAlert(api, 6, "GHSA-eeee-eeee-eeee", "PIP", "Requests", "requirements.txt", SeverityLow, "2.31.0"),
		pkgAlert(api, 7, "GHSA-ffff-ffff-ffff", "PIP", "requests", "requirements-dev.txt", SeverityLow, "2.32.0"),
	}

	open := placedOpen(t, alerts)
	assert.ElementsMatch(t, []string{"dependabot:npm/lodash", "dependabot:npm/requests", "dependabot:pip/requests"},
		keysOf(open), "one card per package per ecosystem")

	lodash := cardOf(t, open, "dependabot:npm/lodash")
	assert.Equal(t, "npm/lodash", lodash.Group)
	assert.Equal(t, "lodash", lodash.Title, "titled by the package")
	assert.Equal(t, SeverityCritical, lodash.Severity, "its worst advisory's")
	assert.Equal(t, 4, lodash.Alerts)
	assert.Equal(t, 2, lodash.Repos)
	require.Len(t, lodash.Rows, 2, "a row per repository")
	assert.Equal(t, "web-app", lodash.Rows[0].Name, "the worst first")
	assert.Equal(t, []string{"tools/package.json", "web/package-lock.json", "web/package.json"}, rowManifests(lodash.Rows[0]),
		"its row holds every manifest there")
	assert.Equal(t, []string{"GHSA-bbbb-bbbb-bbbb", "GHSA-aaaa-aaaa-aaaa", "GHSA-aaaa-aaaa-aaaa"},
		[]string{lodash.Rows[0].Alerts[0].GHSA, lodash.Rows[0].Alerts[1].GHSA, lodash.Rows[0].Alerts[2].GHSA},
		"each alert names its advisory")

	require.NotNil(t, lodash.Package)
	assert.Equal(t, "NPM", lodash.Package.Ecosystem)
	assert.Equal(t, "lodash", lodash.Package.Name)
	assert.Equal(t, lodashFixed, lodash.Package.To, "the highest patched version clears every advisory")
	assert.Empty(t, lodash.Package.AtLeast)
	assert.False(t, lodash.Package.NoFix)
	assert.Zero(t, lodash.Package.Unpatched)
	assert.Equal(t, []PackageAdvisory{
		{
			GHSA: "GHSA-bbbb-bbbb-bbbb", CVEs: []string{}, Severity: SeverityCritical, Summary: "A flaw in lodash",
			URL: "https://github.com/advisories/GHSA-bbbb-bbbb-bbbb", PatchedVersion: lodashFixed, Alerts: 1,
		},
		{
			GHSA: "GHSA-aaaa-aaaa-aaaa", CVEs: []string{}, Severity: SeverityHigh, Summary: "A flaw in lodash",
			URL: "https://github.com/advisories/GHSA-aaaa-aaaa-aaaa", PatchedVersion: "4.17.12", Alerts: 2,
		},
		{
			GHSA: "GHSA-cccc-cccc-cccc", CVEs: []string{}, Severity: SeverityMedium, Summary: "A flaw in lodash",
			URL: "https://github.com/advisories/GHSA-cccc-cccc-cccc", PatchedVersion: "4.17.19", Alerts: 1,
		},
	}, lodash.Package.Advisories, "its advisories, worst first, each once")

	pip := cardOf(t, open, "dependabot:pip/requests")
	assert.Equal(t, 2, pip.Alerts, "pip's spellings of one name are one package")
	assert.Equal(t, "2.32.0", pip.Package.To)
	assert.Len(t, pip.Rows, 1)
}

func TestAPackageCardsBumpSaysWhatItMustReach(t *testing.T) {
	t.Parallel()

	r := exampleRepo()

	odd := placedOpen(t, []shownAlert{
		pkgAlert(r, 1, "GHSA-aaaa-aaaa-aaaa", "PIP", "example-lib", "requirements.txt", SeverityHigh, "1.0.post1"),
		pkgAlert(r, 2, "GHSA-bbbb-bbbb-bbbb", "PIP", "example-lib", "requirements.txt", SeverityHigh, "1.2.0"),
		pkgAlert(r, 3, "GHSA-cccc-cccc-cccc", "PIP", "example-lib", "requirements.txt", SeverityLow, ""),
	})[0].Package
	assert.Empty(t, odd.To, "versions that don't compare have no one version")
	assert.Equal(t, []string{"1.2.0", "1.0.post1"}, odd.AtLeast)
	assert.Equal(t, 1, odd.Unpatched, "an advisory with no fix released, which the bump leaves open")

	none := placedOpen(t, []shownAlert{
		pkgAlert(r, 4, "GHSA-dddd-dddd-dddd", "NPM", "example-lib", "package.json", SeverityHigh, ""),
	})[0].Package
	assert.True(t, none.NoFix, "no advisory has a fix released")
	assert.Equal(t, 1, none.Unpatched)
}

func TestAGoPackageCardRaisesOneCloneRowPerRepository(t *testing.T) {
	t.Parallel()

	const ghsaLater = "GHSA-r4d2-us00-xnet"

	alerted, second, quiet := name(acmeOrg, "alerted"), name(acmeOrg, "second"), name(acmeOrg, "quiet")
	r := newRig(t, alerted, second, quiet)
	r.withManifests(
		goClone(alerted, requires(netModule, "v0.30.0")),
		goClone(second, requires(netModule, "v0.32.0")),
		goClone(quiet, requires(netModule, "v0.30.0")),
	)

	// golang.org/x/net's two advisories: one below 0.31.0 on alerted, one below 0.33.0 on
	// second; quiet's clone is below both, with its alerts off.
	later := strings.ReplaceAll(goAlert(2, "CRITICAL", netModule, "GO", "< 0.33.0", "0.33.0"), ghsaRadius, ghsaLater)

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(second, listedWith(true, 1, false, later))
	r.gh.setGQL(quiet, listedRepo(false))
	r.checkNow(t)

	card := openCard(t, r.cards(t), radiusCard)
	assert.Equal(t, 3, card.Repos, "a row per repository")
	assert.Equal(t, 2, card.Alerts, "only GitHub's own alerts are alerts")
	assert.Equal(t, "0.33.0", card.Package.To, "the bump reaches what each advisory and each clone needs")
	assert.Len(t, card.Package.Advisories, 2)

	row := rowNamed(card, quiet)
	require.NotNil(t, row, "its clone alone raises a row")
	require.NotNil(t, row.Blast)
	assert.Equal(t, "dependabot:acme-org/quiet@"+ghsaLater, row.Blast.Key, "named by its worst advisory")
	assert.Equal(t, []string{ghsaLater, ghsaRadius}, row.Blast.Advisories, "one row for both advisories, the worst first")
	assert.Equal(t, SeverityCritical, row.Severity)
	assert.Len(t, row.Blast.Requires, 2, "go.mod, in each advisory's range")

	assert.Nil(t, rowNamed(card, alerted).Blast,
		"a repository with an alert of the package has its alerts' row alone, though its clone is below the other's fix")
	assert.Equal(t, 3, card.Blast.Checked, "every clone checked, counted once")
}

func TestTheRepoOrderNarrowsAPackageCardToItsRow(t *testing.T) {
	t.Parallel()

	web, api := name(acmeOrg, "web-app"), name(acmeOrg, "example-api")
	open := placedOpen(t, []shownAlert{
		pkgAlert(web, 1, "GHSA-aaaa-aaaa-aaaa", "NPM", "lodash", "package.json", SeverityHigh, "4.17.12"),
		pkgAlert(web, 2, "GHSA-bbbb-bbbb-bbbb", "NPM", "lodash", "package.json", SeverityCritical, lodashFixed),
		pkgAlert(api, 3, "GHSA-aaaa-aaaa-aaaa", "NPM", "lodash", "package.json", SeverityHigh, "4.17.12"),
	})

	byRepo := perRepo(open)
	require.Len(t, byRepo, 2)

	apiCard := byRepo[0].cards[0]
	assert.Equal(t, "dependabot:npm/lodash", apiCard.Key, "the card keeps its key")
	assert.Equal(t, "4.17.12", apiCard.Package.To, "the bump this repository needs")
	require.Len(t, apiCard.Package.Advisories, 1, "the advisories of its row alone")
	assert.Equal(t, "GHSA-aaaa-aaaa-aaaa", apiCard.Package.Advisories[0].GHSA)
	assert.Equal(t, 1, apiCard.Package.Advisories[0].Alerts)

	webCard := byRepo[1].cards[0]
	assert.Equal(t, lodashFixed, webCard.Package.To)
	assert.Len(t, webCard.Package.Advisories, 2)
	assert.Len(t, open[0].Package.Advisories, 2, "the card the Level order shows is as it was")
}
