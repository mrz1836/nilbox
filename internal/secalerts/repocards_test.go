package secalerts

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The repository lens (repocards.go): a card per repository, its fix units grouped under it,
// what they count, and what is already happening about them; the view holding those alone.

// inRepoLens has r's Service keep the repository lens, and returns the view in it.
func inRepoLens(t *testing.T, r *rig) View {
	t.Helper()

	view, err := r.svc.SetLens(t.Context(), LensRepo)
	require.NoError(t, err)

	return view
}

// repoCardsIn are the repositories' cards of sections, in their order.
func repoCardsIn(sections []Section) []RepoCard {
	var out []RepoCard

	for _, s := range sections {
		out = append(out, s.Repos...)
	}

	return out
}

// repoCardOf is the card of r among cards, which must hold it.
func repoCardOf(t *testing.T, cards []RepoCard, r repo.Name) RepoCard {
	t.Helper()

	i := slices.IndexFunc(cards, func(c RepoCard) bool { return c.RepoKey == r.Key() })
	require.GreaterOrEqual(t, i, 0, "%s has a card", r)

	return cards[i]
}

// summaryOf is the unit keyed key on card, which must hold it.
func summaryOf(t *testing.T, card RepoCard, key string) UnitSummary {
	t.Helper()

	i := slices.IndexFunc(card.Units, func(u UnitSummary) bool { return u.Key == key })
	require.GreaterOrEqual(t, i, 0, "%s lists %s", card.Key, key)

	return card.Units[i]
}

// groupsOf are the groups card's units are listed under, each once, in their order.
func groupsOf(card RepoCard) []string {
	var out []string

	for _, u := range card.Units {
		if len(out) == 0 || out[len(out)-1] != u.Group {
			out = append(out, u.Group)
		}
	}

	return out
}

func TestTheExampleAPIIsOneCardOfTwentyFourFixes(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	view := inRepoLens(t, r)
	assert.Equal(t, LensRepo, view.Lens)
	assert.Empty(t, view.Open, "no card by fix in the repository lens")
	assert.Empty(t, view.Snoozed)
	assert.Empty(t, view.Dismissed)
	require.Len(t, view.Shown.Open, 1, "one section, under no heading")
	assert.Empty(t, view.Shown.Open[0].Heading)
	assert.Empty(t, view.Shown.Open[0].Cards)
	require.Len(t, view.Shown.Open[0].Repos, 1, "112 alerts, one card")
	assert.Equal(t, 1, view.Badge, "the badge counts the cards the lens shows")
	assert.Equal(t, 1, view.Asking)

	card := view.Shown.Open[0].Repos[0]
	assert.Equal(t, "repo:acme-org/example-api", card.Key)
	assert.Equal(t, "acme-org/example-api", card.RepoKey)
	assert.Equal(t, []string{"acme-org", "example-api"}, []string{card.Owner, card.Name})
	assert.True(t, card.Cloned)
	assert.False(t, card.Pinned)
	assert.Equal(t, EdgeYours, card.Edge, "every fix to do")
	assert.Equal(t, SeverityCritical, card.Severity)
	assert.Equal(t, 112, card.Alerts)
	assert.Equal(t, SeverityCounts{Critical: 4, High: 24, Medium: 74, Low: 10}, card.Counts, "a secret is critical")
	assert.Equal(t, KindCounts{Dependabot: 78, CodeScanning: 33, SecretScanning: 1}, card.Kinds)
	assert.Len(t, card.Units, 24, "24 fixes")
	assert.Equal(t, 24, card.ToDo)
	assert.Zero(t, card.Fixing)
	assert.Equal(t, []int{}, card.Pulls)
	assert.True(t, card.Asks)
	assert.Equal(t, "2026-10-27T09:00:00Z", card.OldestAt, "32 days before the sweep")
	assert.Equal(t, []SessionContext{}, card.Sessions)
	assert.Equal(t, "https://github.com/acme-org/example-api/security", card.URL,
		"alerts of every kind: the repository's Security page")

	assert.Equal(t, []string{
		"dependabot:go:go.mod", "dependabot:npm:tools/package.json", "dependabot:npm:web/package.json",
		"code-scanning:CodeQL", "secret-scanning",
	}, groupsOf(card), "Dependabot by ecosystem and manifest, code scanning by tool, the leaked secret last")

	web := summaryOf(t, card, "dependabot:npm:lodash:web/package.json")
	assert.Equal(t, "dependabot:npm/lodash", web.Card, "Also in opens its package's card")
	assert.Zero(t, web.AlsoIn, "on no other repository")
	assert.Equal(t, 6, web.AlertCount)
	assert.Equal(t, SeverityCounts{High: 2, Medium: 4}, web.Counts)
	assert.Equal(t, "4.17.21", web.To)
	assert.Equal(t, "https://github.com/acme-org/example-api/security/dependabot/1", web.URL,
		"its worst alert's page, the lowest number of its two high ones")

	sql := summaryOf(t, card, "code-scanning:CodeQL:go/sql-injection")
	assert.Equal(t, "https://github.com/acme-org/example-api/security/code-scanning/101", sql.URL)

	secret := summaryOf(t, card, "secret:201")
	assert.Equal(t, "secret-scanning:acme-org/example-api#201", secret.Card)
	assert.False(t, secret.Batchable, "a leaked secret is fixed alone")
	assert.Equal(t, "https://github.com/acme-org/example-api/security/secret-scanning/201", secret.URL)

	plan := planOf(t, r, exampleAPI())
	require.Len(t, plan.Units, len(card.Units))

	for _, u := range plan.Units {
		got := summaryOf(t, card, u.Key)
		assert.Equal(t, u.State, got.State, "%s reads as the Fix dialog reads it", u.Key)
		assert.Equal(t, u.Ticked, got.Ticked, u.Key)
		assert.Equal(t, u.Counts, got.Counts, u.Key)
		assert.Equal(t, u.URL, got.URL, "%s opens the page the Fix dialog's unit does", u.Key)
	}

	on, open, err := OpenCards(t.Context(), r.svc)
	require.NoError(t, err)
	assert.True(t, on)
	assert.Len(t, open, 23, "the menu bar reads the cards by fix whichever lens the tab shows")
}

func TestEachRowCountsItsAlertsBySeverityAndItsUnits(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	open := r.cards(t).Open
	lodash := cardOf(t, open, "dependabot:npm/lodash").Rows[0]
	assert.Equal(t, []RowUnit{
		{
			Counts: SeverityCounts{High: 2, Medium: 4}, Severity: SeverityHigh, State: RowToDo, Dev: true, Pulls: []int{},
			Alerts: []int{36, 37, 38, 39, 40, 41}, Clones: []string{},
		},
		{
			Counts: SeverityCounts{High: 2, Medium: 4}, Severity: SeverityHigh, State: RowToDo, Pulls: []int{},
			Alerts: []int{1, 2, 3, 4, 5, 6}, Clones: []string{},
		},
	}, lodash.Units, "one bump in each manifest, tools/package.json's on development dependencies alone, each naming its alerts")

	sql := cardOf(t, open, "code-scanning:CodeQL/go/sql-injection").Rows[0]
	assert.Equal(t, []RowUnit{{
		Counts: SeverityCounts{High: 14}, Severity: SeverityHigh, State: RowToDo, Pulls: []int{},
		Alerts: []int{101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112, 113, 114}, Clones: []string{},
	}}, sql.Units)

	for _, row := range lodash.Units {
		for _, n := range row.Alerts {
			assert.True(t, slices.ContainsFunc(cardOf(t, open, "dependabot:npm/lodash").Rows[0].Alerts,
				func(a Alert) bool { return a.Number == n }), "alert #%d is the row's", n)
		}
	}
}

func TestARowTheClonesRaiseNamesTheAdvisoriesOfItsUnit(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	row := rowNamed(openCard(t, r.cards(t), radiusCard), rr.quiet)
	require.NotNil(t, row)
	require.Len(t, row.Units, 1)
	assert.Equal(t, []int{}, row.Units[0].Alerts, "no alert of GitHub's there")
	assert.Equal(t, []string{ghsaRadius}, row.Units[0].Clones)
}

// alsoInGitHub lists lodash's two advisories in web/package.json on example-api and on
// other-repo, and a code scanning rule on example-api alone.
func alsoInGitHub() *unitsGitHub {
	lodash := func(owner string, number int, ghsa, sev string) github.DependabotAlert {
		return github.DependabotAlert{
			Number: number, GHSA: ghsa, Summary: "A flaw in lodash", Severity: sev, Package: lodashPkg,
			Ecosystem: npmEcosystem, VulnerableRange: "< 4.17.21", PatchedVersion: lodashFixed,
			ManifestPath: webManifest, Requirements: "= 4.17.15", Scope: "RUNTIME", CreatedAt: start.Add(-48 * time.Hour),
			URL: "https://github.com/" + owner + "/security/dependabot/1",
		}
	}

	return &unitsGitHub{
		dependabot: map[string][]github.DependabotAlert{
			exampleAPI().Key(): {lodash("acme-org/example-api", 1, "GHSA-l001-xxxx-xxxx", "HIGH"), lodash("acme-org/example-api", 2, "GHSA-l002-xxxx-xxxx", "MODERATE")},
			otherRepo().Key():  {lodash("acme-org/other-repo", 1, "GHSA-l001-xxxx-xxxx", "HIGH")},
		},
		code: map[string][]github.CodeScanningAlert{exampleAPI().Key(): {{
			Number: 9, State: "open", RuleID: "go/sql-injection", RuleName: "Database query built from user-controlled sources",
			SecuritySeverity: "high", Tool: "CodeQL", CreatedAt: start.Add(-24 * time.Hour),
			Location: github.AlertLocation{Path: "internal/store/query.go", StartLine: 88, EndLine: 88},
		}}},
	}
}

func TestAUnitSaysOnHowManyOtherRepositoriesItsFixIsNeeded(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, alsoInGitHub(), exampleAPI(), otherRepo())
	r.sweep(t)

	cards := repoCardsIn(inRepoLens(t, r).Shown.Open)
	require.Len(t, cards, 2)
	assert.Equal(t, []string{"repo:acme-org/example-api", "repo:acme-org/other-repo"}, []string{cards[0].Key, cards[1].Key},
		"the Level order: as bad, then more alerts first")

	api, other := repoCardOf(t, cards, exampleAPI()), repoCardOf(t, cards, otherRepo())
	assert.Equal(t, 1, summaryOf(t, api, "dependabot:npm:lodash:web/package.json").AlsoIn)
	assert.Equal(t, 1, summaryOf(t, other, "dependabot:npm:lodash:web/package.json").AlsoIn)
	assert.Zero(t, summaryOf(t, api, "code-scanning:CodeQL:go/sql-injection").AlsoIn)
	assert.Equal(t, "code-scanning:CodeQL/go/sql-injection", summaryOf(t, api, "code-scanning:CodeQL:go/sql-injection").Card)
}

func TestARepositorysCardOpensItsAlertsOnGitHub(t *testing.T) {
	t.Parallel()

	gh := alsoInGitHub() // example-api: lodash's two alerts and a rule's one; other-repo: lodash's one
	r := unitsRig(t, gh, exampleAPI(), otherRepo())
	r.sweep(t)

	cards := repoCardsIn(inRepoLens(t, r).Shown.Open)
	assert.Equal(t, "https://github.com/acme-org/other-repo/security/dependabot/1", repoCardOf(t, cards, otherRepo()).URL,
		"its one alert's page")

	api := repoCardOf(t, cards, exampleAPI())
	assert.Equal(t, "https://github.com/acme-org/example-api/security", api.URL, "two kinds: the Security page")
	assert.Empty(t, summaryOf(t, api, "code-scanning:CodeQL:go/sql-injection").URL, "GitHub named no page for the rule's alert")

	gh.change(func(g *unitsGitHub) { g.code = map[string][]github.CodeScanningAlert{} })
	r.sweep(t)

	api = repoCardOf(t, repoCardsIn(r.cards(t).Shown.Open), exampleAPI())
	assert.Equal(t, "https://github.com/acme-org/example-api/security/dependabot", api.URL,
		"Dependabot's alerts alone: their list")

	rr, radius := newRadiusRig(t)
	_, err := rr.svc.SetLens(t.Context(), LensRepo)
	require.NoError(t, err)

	quiet := repoCardOf(t, repoCardsIn(rr.cards(t).Shown.Open), radius.quiet)
	assert.Zero(t, quiet.Alerts)
	assert.Equal(t, "https://github.com/advisories/"+ghsaRadius, quiet.URL, "the clones alone raise it: the advisory's page")
}

// unitAlertsOf are the alerts of the unit keyed key on example-api in tab, which must read.
func unitAlertsOf(t *testing.T, r *rig, tab Tab, key string) []UnitAlert {
	t.Helper()

	alerts, err := r.svc.UnitAlerts(t.Context(), exampleAPI().String(), tab, key)
	require.NoError(t, err)
	require.NotNil(t, alerts)

	return alerts
}

// alertNumbers are the numbers of alerts, in order.
func alertNumbers(alerts []UnitAlert) []int {
	out := make([]int, 0, len(alerts))
	for _, a := range alerts {
		out = append(out, a.Number)
	}

	return out
}

func TestAUnitsLineListsItsAlertsEachWithItsPage(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	const web = "dependabot:npm:lodash:web/package.json"

	lodash := unitAlertsOf(t, r, TabOpen, web)
	assert.Equal(t, []int{1, 2, 3, 4, 5, 6}, alertNumbers(lodash), "worst first, then by number")
	assert.Equal(t, SeverityHigh, lodash[0].Severity)
	assert.Equal(t, SeverityMedium, lodash[5].Severity)
	assert.Equal(t, "https://github.com/acme-org/example-api/security/dependabot/4", lodash[3].URL)
	assert.Equal(t, "GHSA-p001-a003-xxxx", lodash[3].GHSA, "each its own advisory")

	sql := unitAlertsOf(t, r, TabOpen, "code-scanning:CodeQL:go/sql-injection")
	require.Len(t, sql, 14, "a place each")
	require.NotNil(t, sql[0].Location)
	assert.NotEmpty(t, sql[0].Location.Path)

	// Every line's list is the one its summary counts, led by the alert its name opens.
	card := repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI())
	for _, u := range card.Units {
		alerts := unitAlertsOf(t, r, TabOpen, u.Key)
		require.Len(t, alerts, u.AlertCount, u.Key)
		assert.Equal(t, u.URL, alerts[0].URL, "%s's name opens the first", u.Key)
	}

	assert.Equal(t, []UnitAlert{}, unitAlertsOf(t, r, TabOpen, "dependabot:npm:left-pad:web/package.json"), "no such unit")
	assert.Equal(t, []UnitAlert{}, unitAlertsOf(t, r, TabSnoozed, web), "nothing snoozed")
}

func TestAUnitsAlertsAreTheListsItsTriagePutsThemIn(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	const web = "dependabot:npm:lodash:web/package.json"

	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetAlert, Key: "dependabot:acme-org/example-api#3"}}, 3)
	require.NoError(t, err)

	assert.Equal(t, []int{3}, alertNumbers(unitAlertsOf(t, r, TabSnoozed, web)), "the one snoozed")
	assert.Equal(t, []int{1, 2, 4, 5, 6}, alertNumbers(unitAlertsOf(t, r, TabOpen, web)), "the rest stay open")

	_, err = r.svc.Dismiss(t.Context(), []Target{{Of: TargetRepo, Key: exampleAPI().Key()}})
	require.NoError(t, err)

	assert.Equal(t, []int{1, 2, 4, 5, 6}, alertNumbers(unitAlertsOf(t, r, TabDismissed, web)), "dismissed with the repository")
	assert.Equal(t, []UnitAlert{}, unitAlertsOf(t, r, TabOpen, web))
}

func TestAUnitsAlertsAreReadOnlyForARepositoryAndAListWhileTheTabIsOn(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	const web = "dependabot:npm:lodash:web/package.json"

	got, err := r.svc.UnitAlerts(t.Context(), "example-api", TabOpen, web)
	require.ErrorIs(t, err, ErrBadRepository)
	assert.Equal(t, "That repository isn't on the Security tab.", uierr.Message(err))
	assert.NotNil(t, got)

	got, err = r.svc.UnitAlerts(t.Context(), exampleAPI().String(), Tab("muted"), web)
	require.ErrorIs(t, err, ErrBadTab)
	assert.Equal(t, "That list isn't one of the Security tab's.", uierr.Message(err))
	assert.NotNil(t, got)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	assert.Equal(t, []UnitAlert{}, unitAlertsOf(t, r, TabOpen, web), "nothing while the tab is off")
}

func TestARepositorysPageIsItsOneAlertItsKindsListOrItsSecurityPage(t *testing.T) {
	t.Parallel()

	r := exampleRepo()
	page := "https://github.com/" + r.String() + "/security"
	one := func(url string, alerts int) UnitSummary { return UnitSummary{URL: url, AlertCount: alerts} }

	for _, tc := range []struct {
		name string
		card RepoCard
		want string
	}{
		{"one alert", RepoCard{Alerts: 1, Kinds: KindCounts{CodeScanning: 1}, Units: []UnitSummary{one("", 0), one("alert", 1)}}, "alert"},
		{"one alert with no page", RepoCard{Alerts: 1, Kinds: KindCounts{CodeScanning: 1}, Units: []UnitSummary{one("", 1)}}, page + "/code-scanning"},
		{"one fix the clones alone raise", RepoCard{Units: []UnitSummary{one("advisory", 0)}}, "advisory"},
		{"two the clones alone raise", RepoCard{Units: []UnitSummary{one("a", 0), one("b", 0)}}, page},
		{"Dependabot's", RepoCard{Alerts: 3, Kinds: KindCounts{Dependabot: 3}, Units: []UnitSummary{one("a", 3)}}, page + "/dependabot"},
		{"code scanning's", RepoCard{Alerts: 2, Kinds: KindCounts{CodeScanning: 2}, Units: []UnitSummary{one("a", 2)}}, page + "/code-scanning"},
		{"secrets", RepoCard{Alerts: 2, Kinds: KindCounts{SecretScanning: 2}, Units: []UnitSummary{one("a", 1), one("b", 1)}}, page + "/secret-scanning"},
		{"several kinds", RepoCard{Alerts: 2, Kinds: KindCounts{Dependabot: 1, SecretScanning: 1}, Units: []UnitSummary{one("a", 1), one("b", 1)}}, page},
	} {
		assert.Equal(t, tc.want, repoCardURL(r, &tc.card), tc.name)
	}
}

func TestARepositorysEdgeSaysWhoseMoveItIs(t *testing.T) {
	t.Parallel()

	r := cacheRig(t) // one alert, Dependabot's pull request #12 open
	card := repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleRepo())
	assert.Equal(t, EdgeWaiting, card.Edge, "waiting on Dependabot's pull request")
	assert.Equal(t, []int{12}, card.Pulls)
	assert.Zero(t, card.ToDo)
	assert.False(t, card.Asks)
	require.Len(t, card.Units, 1)
	assert.Equal(t, RowDependabotOpen, card.Units[0].State)

	r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: cacheWorktree})
	r.live.set(AgentSession{ID: "fix", Agent: agent.Claude, Repo: exampleRepo(), Dir: cacheWorktree, Active: true})

	card = repoCardOf(t, repoCardsIn(r.cards(t).Shown.Open), exampleRepo())
	assert.Equal(t, EdgeAgent, card.Edge, "an agent at work")
	assert.Equal(t, 1, card.Fixing)
	assert.Equal(t, RowFixing, card.Units[0].State)
	require.Len(t, card.Sessions, 1)
	assert.Equal(t, "fix", card.Sessions[0].ID)
}

func TestASetAsideRepositoryIsACardInItsList(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	_, err := r.svc.Dismiss(t.Context(), exampleTarget())
	require.NoError(t, err)

	view := inRepoLens(t, r)

	open := repoCardsIn(view.Shown.Open)
	require.Len(t, open, 1)
	assert.Equal(t, "acme-org/other-repo", open[0].RepoKey)
	assert.Empty(t, open[0].DismissedAt)

	dismissed := repoCardsIn(view.Shown.Dismissed)
	require.Len(t, dismissed, 1)
	assert.Equal(t, "acme-org/example-repo", dismissed[0].RepoKey)
	assert.Equal(t, EdgeNone, dismissed[0].Edge)
	assert.NotEmpty(t, dismissed[0].DismissedAt, "its own dismissal, which the card restores")
	assert.Len(t, dismissed[0].Units, 2, "the advisory and the rule")

	for _, u := range dismissed[0].Units {
		assert.Equal(t, RowDismissed, u.State)
	}

	assert.Equal(t, 1, view.Badge)
}

func TestTheRepositoryLensOrdersItsCards(t *testing.T) {
	t.Parallel()

	card := func(owner, name string, sev Severity, alerts int, newest string, pinned bool) RepoCard {
		r := repo.Name{Owner: owner, Repo: name}

		return RepoCard{
			Key: repoCardPrefix + r.Key(), Owner: owner, Name: name, RepoKey: r.Key(), Severity: sev, Alerts: alerts,
			NewestAt: newest, Pinned: pinned,
		}
	}

	level := []RepoCard{
		card("acme-org", "web", SeverityCritical, 3, "2026-11-20T10:00:00Z", false),
		card("Acme-Org", "api", SeverityHigh, 9, "2026-11-21T10:00:00Z", false),
		card("octo-user", "tools", SeverityHigh, 2, "2026-11-27T10:00:00Z", false),
		card("acme-org", "zeta", SeverityLow, 1, "2026-11-28T10:00:00Z", true),
	}
	sorted := slices.Clone(level)
	slices.SortFunc(sorted, compareRepoLevel)
	require.Equal(t, level, sorted, "the worst first, then more alerts")

	keys := func(sections []Section) [][]string {
		out := make([][]string, 0, len(sections))

		for _, s := range sections {
			row := []string{"# " + s.Heading}
			for _, c := range s.Repos {
				row = append(row, c.RepoKey)
			}

			out = append(out, row)
		}

		return out
	}

	assert.Equal(t, [][]string{{"# ", "acme-org/web", "acme-org/api", "octo-user/tools", "acme-org/zeta"}},
		keys(repoSections(level, SortLevel)))
	assert.Equal(t, [][]string{{"# ", "acme-org/zeta", "octo-user/tools", "acme-org/api", "acme-org/web"}},
		keys(repoSections(level, SortRecent)))
	assert.Equal(t, [][]string{{"# ", "acme-org/api", "acme-org/web", "acme-org/zeta", "octo-user/tools"}},
		keys(repoSections(level, SortRepo)), "A to Z")
	assert.Equal(t, [][]string{
		{"# acme-org", "acme-org/zeta", "acme-org/api", "acme-org/web"},
		{"# octo-user", "octo-user/tools"},
	}, keys(repoSections(level, SortOrg)), "an owner's pinned repositories first")
	assert.Equal(t, []Section{}, repoSections(nil, SortOrg), "no section for an empty list")
}

func TestTheRepositoryLensBreaksItsOrdersTies(t *testing.T) {
	t.Parallel()

	card := func(name string, toDo int, newest string) RepoCard {
		r := repo.Name{Owner: "acme-org", Repo: name}

		return RepoCard{
			Key: repoCardPrefix + r.Key(), Owner: r.Owner, Name: name, RepoKey: r.Key(), Severity: SeverityHigh, Alerts: 3,
			ToDo: toDo, NewestAt: newest,
		}
	}

	more := card("more", 2, "2026-11-01T10:00:00Z")
	newer := card("newer", 1, "2026-11-28T10:00:00Z")
	alpha := card("alpha", 1, "2026-11-20T10:00:00Z")
	beta := card("beta", 1, "2026-11-20T10:00:00Z")

	sorted := []RepoCard{beta, alpha, newer, more}
	slices.SortFunc(sorted, compareRepoLevel)
	assert.Equal(t, []RepoCard{more, newer, alpha, beta}, sorted,
		"at the same severity and alerts, more to do first, then the newest alert, then by key")

	recent := repoSections([]RepoCard{more, beta, alpha, newer}, SortRecent)
	require.Len(t, recent, 1)
	assert.Equal(t, []RepoCard{newer, alpha, beta, more}, recent[0].Repos,
		"the newest alert first, then by key, whatever the Level order put first")
}

func TestALeakedSecretStaysOnItsRepositorysCard(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	for _, order := range SortOrders() {
		_, err := r.svc.SetSortOrder(t.Context(), order)
		require.NoError(t, err)

		view := inRepoLens(t, r)
		assert.Len(t, repoCardsIn(view.Shown.Open), 1, "%s: no section of secrets first", order)

		for _, s := range view.Shown.Open {
			assert.Empty(t, s.Cards, order)
		}
	}
}

func TestTheRepositoryLensVersionsItsCards(t *testing.T) {
	t.Parallel()

	view := func(alerts int, lens Lens) View {
		return View{
			Open: []Card{}, Snoozed: []Card{}, Dismissed: []Card{}, Lens: lens,
			Shown: Shown{Open: []Section{{Cards: []Card{}, Repos: []RepoCard{{Key: "repo:acme-org/web", Alerts: alerts}}}}},
		}
	}

	version := func(v View) string {
		got, err := versionOf(v)
		require.NoError(t, err)

		return got
	}

	assert.NotEqual(t, version(view(1, LensRepo)), version(view(2, LensRepo)), "a repository's card is the view")
	assert.Equal(t, version(view(1, LensFix)), version(view(2, LensFix)), "the fix lens's sections are its lists, in order")
}

func TestThePinnedAndUnclonedRepositoryHasACard(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	r.repos.set([]repo.Name{otherRepo()}, reporules.Rules{Pinned: []string{exampleRepo().String()}, Muted: []string{}})
	r.checkNow(t)

	card := repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleRepo())
	assert.True(t, card.Pinned)
	assert.False(t, card.Cloned, "pinned alone, not cloned")
}

// markGitHub lists lodash on example-api: one advisory, high, in web/package.json, patched in
// 4.17.16, and one, of toolsSeverity, in tools/package.json, patched in 4.17.21, which a fix
// of the first never reaches.
func markGitHub(toolsSeverity string) *unitsGitHub {
	lodash := func(number int, ghsa, sev, manifest, patched string) github.DependabotAlert {
		return github.DependabotAlert{
			Number: number, GHSA: ghsa, Summary: "A flaw in lodash", Severity: sev, Package: lodashPkg,
			Ecosystem: npmEcosystem, VulnerableRange: "< " + patched, PatchedVersion: patched, ManifestPath: manifest,
			Requirements: "= 4.17.15", Scope: "RUNTIME", CreatedAt: start.Add(-48 * time.Hour),
			URL: "https://github.com/acme-org/example-api/security/dependabot/1",
		}
	}

	return &unitsGitHub{dependabot: map[string][]github.DependabotAlert{exampleAPI().Key(): {
		lodash(1, "GHSA-w001-xxxx-xxxx", "HIGH", webManifest, "4.17.16"),
		lodash(2, "GHSA-t001-xxxx-xxxx", toolsSeverity, "tools/package.json", lodashFixed),
	}}}
}

func TestTheBadgesMarkIsOneRuleInEitherLensAndTheMenuBar(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		tools string
		marks bool
	}{
		{tools: "LOW", marks: false},
		{tools: "MODERATE", marks: true},
	} {
		t.Run(tc.tools, func(t *testing.T) {
			t.Parallel()

			r := unitsRig(t, markGitHub(tc.tools), exampleAPI())
			r.sweep(t)

			// web/package.json's high advisory is being fixed; tools/package.json's is to do.
			worktree := "/work/example-api/.worktrees/sec-lodash"
			r.seedFix(t, fixSeed{
				kind: KindDependabot, group: "GHSA-w001-xxxx-xxxx", repo: exampleAPI(), branch: fixBranch, worktree: worktree,
			})
			r.live.set(AgentSession{ID: "fix", Agent: agent.Claude, Repo: exampleAPI(), Dir: worktree, Active: true})

			byFix := r.cards(t)
			row := cardOf(t, byFix.Open, "dependabot:npm/lodash").Rows[0]
			assert.Equal(t, RowToDo, row.State, "the fix covers one advisory of two, so the row is to do")
			assert.Equal(t, SeverityHigh, row.Severity)
			assert.Equal(t, tc.marks, row.Counts(), "the row marks the badge only for what is to do")
			assert.Equal(t, tc.marks, byFix.Asking == 1)

			on, open, err := OpenCards(t.Context(), r.svc)
			require.NoError(t, err)
			require.True(t, on)
			assert.Equal(t, tc.marks, cardOf(t, open, "dependabot:npm/lodash").Asks, "the menu bar lists it by the same rule")

			byRepo := inRepoLens(t, r)
			card := repoCardOf(t, repoCardsIn(byRepo.Shown.Open), exampleAPI())
			assert.Equal(t, tc.marks, card.Asks, "and so does the repository's card")
			assert.Equal(t, byFix.Asking, byRepo.Asking, "the same mark in either lens")
		})
	}
}
