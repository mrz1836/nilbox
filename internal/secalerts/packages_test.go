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

// ghsaLater is golang.org/x/net's second advisory in the package cards' radius cases: below
// laterFixed, medium, so its fix is the furthest though it isn't the worst.
const (
	ghsaLater  = "GHSA-r4d2-us00-xnet"
	laterFixed = "0.33.0"
)

// laterAlert is Dependabot's alert number on ghsaLater.
func laterAlert(number int) string {
	return strings.ReplaceAll(goAlert(number, "MODERATE", netModule, "GO", "< 0.33.0", laterFixed), ghsaRadius, ghsaLater)
}

func TestAGoPackageCardRaisesOneCloneRowPerRepository(t *testing.T) {
	t.Parallel()

	alerted, second, quiet := name(acmeOrg, "alerted"), name(acmeOrg, "second"), name(acmeOrg, "quiet")
	r := newRig(t, alerted, second, quiet)
	r.withManifests(
		goClone(alerted, requires(netModule, "v0.30.0")),
		goClone(second, requires(netModule, "v0.32.0")),
		goClone(quiet, requires(netModule, "v0.30.0")),
	)

	// golang.org/x/net's two advisories: one below 0.31.0 (high) on alerted, one below 0.33.0
	// (medium) on second; quiet's clone is below both, with its alerts off, and alerted's is
	// below the second's fix too, with no alert of it.
	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(second, listedWith(true, 1, false, laterAlert(2)))
	r.gh.setGQL(quiet, listedRepo(false))
	r.checkNow(t)

	view := r.cards(t)
	card := openCard(t, view, radiusCard)
	assert.Equal(t, 3, card.Repos, "a row per repository")
	assert.Equal(t, 2, card.Alerts, "only GitHub's own alerts are alerts")
	assert.Equal(t, laterFixed, card.Package.To, "the bump reaches what each advisory and each clone needs")
	assert.Len(t, card.Package.Advisories, 2)

	row := rowNamed(card, quiet)
	require.NotNil(t, row, "its clone alone raises a row")
	require.NotNil(t, row.Blast)
	assert.Equal(t, "dependabot:acme-org/quiet@"+ghsaLater, row.Blast.Key,
		"named by the advisory whose fix is the furthest, which a fix bumps to, though it isn't the worst")
	assert.Equal(t, []string{ghsaRadius, ghsaLater}, row.Blast.Advisories, "one row for both advisories, the worst first")
	assert.Equal(t, SeverityHigh, row.Severity)
	assert.Equal(t, []BlastRequirement{{
		ManifestPath: "go.mod", Module: netModule, Version: "v0.30.0", VulnerableRange: "< 0.33.0", PatchedVersion: laterFixed,
	}}, row.Blast.Requires, "its go.mod once, with the furthest fix it needs")

	withAlert := rowNamed(card, alerted)
	require.NotNil(t, withAlert)
	assert.Nil(t, withAlert.Blast, "a row of GitHub's alert")
	require.NotNil(t, withAlert.Raised, "and what its clone alone raises of the other advisory, on the same row")
	assert.Equal(t, "dependabot:acme-org/alerted@"+ghsaLater, withAlert.Raised.Key)
	assert.Equal(t, []string{ghsaLater}, withAlert.Raised.Advisories)
	assert.Len(t, withAlert.Alerts, 1, "never counted as an alert")
	assert.Equal(t, SeverityHigh, withAlert.Severity)

	for _, section := range byRepo(view.Open) {
		if section.Repo == alerted.Key() {
			narrowed := section.Cards[0].Package
			assert.Equal(t, laterFixed, narrowed.To, "its bump reaches what its clone needs, the furthest of all")
			assert.Len(t, narrowed.Advisories, 2, "its alert's advisory, and the one its clone raises")
		}
	}

	assert.Equal(t, 3, card.Blast.Checked, "every clone checked, counted once")

	open, err := r.svc.OpenAlert(t.Context(), withAlert.Raised.Key)
	require.NoError(t, err)
	require.True(t, open.Found, "a fix of the row launched by it bumps to the furthest fix")
	assert.Equal(t, laterFixed, open.Advisory.PatchedVersion)
}

func TestAnAdvisoryOfTwoModulesRaisesEachClonesRowOnTheCardOfTheModuleItRequires(t *testing.T) {
	t.Parallel()

	const (
		one = "example.com/one"
		two = "example.com/two"
	)

	alertOne, alertTwo, quiet := name(acmeOrg, "alert-one"), name(acmeOrg, "alert-two"), name(acmeOrg, "quiet")
	r := newRig(t, alertOne, alertTwo, quiet)
	r.withManifests(
		goClone(alertOne, requires(one, "v1.0.0")),
		goClone(alertTwo, requires(two, "v2.0.0")),
		goClone(quiet, requires(one, "v1.0.0")),
	)

	// One advisory covers both modules: one below 1.2.0, two below 2.3.0.
	r.gh.setGQL(alertOne, listedWith(true, 1, false, goAlert(1, "HIGH", one, "GO", "< 1.2.0", "1.2.0")))
	r.gh.setGQL(alertTwo, listedWith(true, 1, false, goAlert(2, "HIGH", two, "GO", "< 2.3.0", "2.3.0")))
	r.gh.setGQL(quiet, listedRepo(false))
	r.checkNow(t)

	view := r.cards(t)
	cardOne, cardTwo := openCard(t, view, "dependabot:go/"+one), openCard(t, view, "dependabot:go/"+two)

	assert.Nil(t, rowNamed(cardTwo, quiet), "quiet requires one alone, though the advisory's newest alert is two's")
	assert.Equal(t, "2.3.0", cardTwo.Package.To, "the second module's card is bumped as its own module needs")

	row := rowNamed(cardOne, quiet)
	require.NotNil(t, row, "its clone's row is on the card of the module it requires")
	assert.Equal(t, one, row.Blast.Requires[0].Module)
	assert.Equal(t, "1.2.0", cardOne.Package.To, "never the other module's version")
}

func TestAPackageCardsCloneRowsGoWhereTheirAdvisorysAlertsAre(t *testing.T) {
	t.Parallel()

	alerted, second, quiet := name(acmeOrg, "alerted"), name(acmeOrg, "second"), name(acmeOrg, "quiet")
	r := newRig(t, alerted, second, quiet)
	r.withManifests(
		goClone(alerted, requires(netModule, "v0.32.0")),
		goClone(second, requires(netModule, "v0.32.0")),
		goClone(quiet, requires(netModule, "v0.30.0")),
	)

	// The card snoozed while it held the first advisory alone; the second's alert opens after.
	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(second, listedRepo(true))
	r.gh.setGQL(quiet, listedRepo(false))
	r.checkNow(t)

	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: radiusCard}}, 3)
	require.NoError(t, err)

	r.gh.setGQL(second, listedWith(true, 1, false, laterAlert(2)))
	r.checkNow(t)

	view := r.cards(t)

	open := openCard(t, view, radiusCard)
	require.NotNil(t, rowNamed(open, second), "the new advisory's alert shows")

	shown := rowNamed(open, quiet)
	require.NotNil(t, shown, "and the clone row it raises")
	assert.Equal(t, []string{ghsaLater}, shown.Blast.Advisories, "raised by the advisory that shows alone")

	ownClone := rowNamed(open, alerted)
	require.NotNil(t, ownClone, "alerted's clone is below the new advisory's fix too")
	assert.Empty(t, ownClone.Alerts, "its snoozed alert stays snoozed")
	assert.Equal(t, []string{ghsaLater}, ownClone.Blast.Advisories)

	i := slices.IndexFunc(view.Snoozed, func(c Card) bool { return c.Key == radiusCard })
	require.GreaterOrEqual(t, i, 0)

	snoozed := rowNamed(view.Snoozed[i], alerted)
	require.NotNil(t, snoozed)
	assert.Len(t, snoozed.Alerts, 1, "its alert, where the card's snooze put it")

	held := rowNamed(view.Snoozed[i], quiet)
	require.NotNil(t, held, "the clone row of the snoozed advisory stays snoozed with it")
	assert.Equal(t, []string{ghsaRadius}, held.Blast.Advisories)
	assert.Equal(t, RowSnoozed, held.State)
}

func TestAPackageCardsCheckCountsEachRepositoryOnce(t *testing.T) {
	t.Parallel()

	names := []string{"acme-org/a-repo", "acme-org/b-repo", "acme-org/c-repo"}
	first, second := newMemberSets(names), newMemberSets(names)

	// a-repo checked for the first advisory, unread for the second; b-repo checked for both;
	// c-repo uncloned for both.
	first.checked.add(0)
	first.checked.add(1)
	second.checked.add(1)
	second.unread.add(0)
	first.uncloned.add(2)
	second.uncloned.add(2)

	got := mergedBlast([]cardRadius{
		{group: "GHSA-aaaa-aaaa-aaaa", said: first, card: CardBlast{ReadAt: "2026-12-06T09:00:00Z"}},
		{group: "GHSA-bbbb-bbbb-bbbb", said: second},
	})
	require.NotNil(t, got)
	assert.Equal(t, 1, got.Checked, "b-repo alone: a-repo couldn't be told for one of them")
	assert.Equal(t, []string{"acme-org/a-repo"}, got.Unread, "a-repo once, as unread")
	assert.Equal(t, []string{"acme-org/c-repo"}, got.Uncloned, "c-repo once")
	assert.Equal(t, []string{}, got.Archived)
	assert.Equal(t, "2026-12-06T09:00:00Z", got.ReadAt)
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
