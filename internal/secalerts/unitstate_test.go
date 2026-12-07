package secalerts

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/reporules"
)

// What is already happening about a fix unit: only what covers every alert it clears
// handles it.

// fixedIn is a with its advisory first patched in version.
func fixedIn(a shownAlert, version string) shownAlert {
	a.row.fields.PatchedVersion = version

	return a.keyed()
}

// statePlacing is the placing a unit's state is read by, from facts, at rowNow.
func statePlacing(facts factsIn) placing {
	return placing{
		caps: map[capKey]capRow{}, triage: map[triageKey]triageRow{}, rules: reporules.Rules{}, now: rowNow,
		facts: facts.build(),
	}
}

// unitByKey is the unit keyed key among units, which must be there.
func unitByKey(t *testing.T, units []Unit, key string) Unit {
	t.Helper()

	i := slices.IndexFunc(units, func(u Unit) bool { return u.Key == key })
	require.GreaterOrEqual(t, i, 0, "%s is a unit", key)

	return units[i]
}

func TestAUnitIsHandledOnlyByWhatCoversEveryAlertItClears(t *testing.T) {
	t.Parallel()

	const lodashWeb = "dependabot:npm:lodash:web/package.json"

	// lodash in web/package.json: #1 patched in 4.17.12, #2 in 4.17.21.
	first := fixedIn(depUnitAlert(1, ghsaOne, lodashPkg, webManifest, SeverityHigh), "4.17.12")
	second := fixedIn(depUnitAlert(2, ghsaTwo, lodashPkg, webManifest, SeverityMedium), lodashFixed)
	unpatched := fixedIn(depUnitAlert(3, ghsaThree, lodashPkg, webManifest, SeverityLow), "")

	tests := []struct {
		name      string
		alerts    []shownAlert
		facts     factsIn
		state     RowState
		partly    []RowState
		batchable bool
	}{
		{name: "nothing: to do", alerts: []shownAlert{first, second}, state: RowToDo, partly: []RowState{}, batchable: true},
		{
			name: "a bump to the first fix covers one advisory: to do, the bump beside it", alerts: []shownAlert{first, second},
			facts: factsIn{pulls: []InboxPull{inboxPull(40, 45, "Bump lodash from 4.17.11 to 4.17.12 in /web", "dependabot/a")}},
			state: RowToDo, partly: []RowState{RowBumped}, batchable: true,
		},
		{
			name: "a bump to the unit's own version covers both", alerts: []shownAlert{first, second},
			facts: factsIn{pulls: []InboxPull{inboxPull(40, 45, "Bump lodash from 4.17.11 to 4.17.21 in /web", "dependabot/a")}},
			state: RowBumped, partly: []RowState{},
		},
		{
			name: "an advisory with no fix released is waited for by no bump", alerts: []shownAlert{first, second, unpatched},
			facts: factsIn{pulls: []InboxPull{inboxPull(40, 45, "Bump lodash from 4.17.11 to 4.17.21 in /web", "dependabot/a")}},
			state: RowBumped, partly: []RowState{},
		},
		{
			name: "one advisory's bump is its card's, as a row of it alone reads", alerts: []shownAlert{first},
			facts: factsIn{pulls: []InboxPull{inboxPull(40, 45, "Bump lodash from 4.17.11 to 4.17.12 in /web", "dependabot/a")}},
			state: RowBumped, partly: []RowState{},
		},
		{
			name: "a fix of one advisory: to do, its session beside it", alerts: []shownAlert{first, second},
			facts: factsIn{fixes: []fixRow{fixOf(first)}, sessions: []AgentSession{liveIn("s-fix", fixWorktree, 0)}},
			state: RowToDo, partly: []RowState{RowFixing}, batchable: true,
		},
		{
			name:   "Dependabot's pull request of one alert leaves the other to do",
			alerts: []shownAlert{withPull(first, 30, PullOpen, ""), second},
			state:  RowToDo, partly: []RowState{RowDependabotOpen}, batchable: true,
		},
		{
			name:   "Dependabot's pull request that both alerts name covers them",
			alerts: []shownAlert{withPull(first, 30, PullOpen, ""), withPull(second, 30, PullOpen, "")},
			state:  RowDependabotOpen, partly: []RowState{},
		},
		{
			name: "a bump merged to one advisory's fix: to do, the merge beside it", alerts: []shownAlert{first, second},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull: PullContext{
					Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump, BumpsTo: "4.17.12",
				},
				cards: map[string]bool{second.cardKey(): true},
			}}},
			state: RowToDo, partly: []RowState{RowWaiting}, batchable: true,
		},
		{
			name: "a bump merged to the unit's own version waits for GitHub", alerts: []shownAlert{first, second},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 45): {
				pull: PullContext{
					Number: 45, State: PullMerged, MergedAt: mergeTime, By: RelatedBump, BumpsTo: lodashFixed,
				},
				cards: map[string]bool{first.cardKey(): true},
			}}},
			state: RowWaiting, partly: []RowState{},
		},
		{
			name:   "Dependabot's merged pull request of one alert: to do, the merge beside it",
			alerts: []shownAlert{withPull(first, 30, PullOpen, ""), second},
			facts: factsIn{merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 30): {
				pull:  PullContext{Number: 30, State: PullMerged, MergedAt: mergeTime, By: RelatedDependabot},
				cards: map[string]bool{first.cardKey(): true},
			}}},
			state: RowToDo, partly: []RowState{RowWaiting}, batchable: true,
		},
		{
			name: "a fix's merged pull request takes its own advisory alone", alerts: []shownAlert{first, second},
			facts: factsIn{fixes: []fixRow{fixOf(first).opened(46)}, merged: map[pullKey]mergedPull{keyOfPull(exampleRepo(), 46): {
				pull:  PullContext{Number: 46, State: PullMerged, MergedAt: mergeTime, By: RelatedFix},
				cards: map[string]bool{first.cardKey(): true},
			}}},
			state: RowToDo, partly: []RowState{RowWaiting}, batchable: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			units := statedUnits(groupUnits(tt.alerts, nil), statePlacing(tt.facts))
			u := unitByKey(t, units, lodashWeb)

			assert.Equal(t, tt.state, u.State)
			assert.Equal(t, tt.state, u.Context.State, "the context that sets it")
			assert.Equal(t, tt.partly, states(u.Partly), "what covers some of it, beside it")
			assert.Equal(t, tt.batchable, u.Batchable)
			assert.Equal(t, tt.batchable, u.Ticked)
		})
	}
}

func TestAUnitsStateWeighsEachOfItsAlertsAndCloneRows(t *testing.T) {
	t.Parallel()

	const tools = "tools/package.json"

	// lodash's first advisory is fixed in 4.17.21, its second in 4.17.12: a fix of the second
	// reaches no further.
	webLodash := depUnitAlert(1, ghsaOne, lodashPkg, webManifest, SeverityHigh)
	toolsLodash := fixedIn(depUnitAlert(3, ghsaTwo, lodashPkg, tools, SeverityHigh), "4.17.12")
	axios := withPull(depUnitAlert(4, ghsaThree, "axios", webManifest, SeverityMedium), 30, PullOpen, "")
	lib := fixedIn(depUnitAlert(5, "GHSA-5555-5555-5555", "example-lib", tools, SeverityMedium), "2.0.0")
	net := withManifest(netAlert(6), goMod)
	net.row.fields.Ecosystem = ecosystemGo

	maybe := goRadius(false)
	maybe.row.current = false

	units := statedUnits(groupUnits([]shownAlert{
		webLodash, fixedIn(depUnitAlert(2, ghsaTwo, lodashPkg, webManifest, SeverityMedium), "4.17.12"), toolsLodash,
		axios, lib, net, secretUnitAlert(7),
	}, []unitRadius{maybe}), statePlacing(factsIn{
		fixes:    []fixRow{fixOf(toolsLodash)},
		sessions: []AgentSession{liveIn("s-fix", fixWorktree, 0)},
		pulls:    []InboxPull{inboxPull(50, 51, "Bump example-lib from 1.0.0 to 2.0.0 in /web", "dependabot/web")},
	}))

	tools1 := unitByKey(t, units, "dependabot:npm:lodash:tools/package.json")
	assert.Equal(t, RowFixing, tools1.State, "a fix's session at work on its one advisory")
	require.NotNil(t, tools1.Context.Session)
	assert.Equal(t, "s-fix", tools1.Context.Session.ID)
	assert.False(t, tools1.Batchable)

	web1 := unitByKey(t, units, "dependabot:npm:lodash:web/package.json")
	assert.Equal(t, RowToDo, web1.State, "the fix covers one of its two advisories alone")
	assert.Equal(t, []RowState{RowFixing}, states(web1.Partly))

	assert.Equal(t, RowDependabotOpen, unitByKey(t, units, "dependabot:npm:axios:web/package.json").State)

	libUnit := unitByKey(t, units, "dependabot:npm:example-lib:tools/package.json")
	assert.Equal(t, RowToDo, libUnit.State, "a bump in /web is no bump of tools/package.json")
	assert.Empty(t, libUnit.Partly)

	netUnit := unitByKey(t, units, "dependabot:go:golang.org/x/net:go.mod")
	assert.Len(t, netUnit.Clones, 1, "the clone row joins the bump of its package in its go.mod")
	assert.Equal(t, RowToDo, netUnit.State, "a clone row that may be fixed leaves GitHub's own alert to do")
	assert.Equal(t, []RowState{RowMaybeFixed}, states(netUnit.Partly))
	assert.True(t, netUnit.Ticked)

	secret := unitByKey(t, units, "secret:7")
	assert.Equal(t, RowToDo, secret.State)
	assert.False(t, secret.Batchable, "a secret is never batched")
	assert.False(t, secret.Ticked)
}

func TestAUnitOfCloneRowsAloneMayBeFixed(t *testing.T) {
	t.Parallel()

	maybe := goRadius(false)
	maybe.row.current = false

	u := statedUnits(groupUnits(nil, []unitRadius{maybe}), statePlacing(factsIn{}))[0]
	assert.Equal(t, RowMaybeFixed, u.State, "its clone behind GitHub's")
	assert.True(t, u.Batchable, "it may be ticked")
	assert.False(t, u.Ticked, "the Fix dialog leaves it unticked")

	u = statedUnits(groupUnits(nil, []unitRadius{goRadius(false)}), statePlacing(factsIn{}))[0]
	assert.Equal(t, RowToDo, u.State)
	assert.True(t, u.Ticked)
}

func TestAUnitRelatesEachPullRequestToTheAdvisoriesItCovers(t *testing.T) {
	t.Parallel()

	first := fixedIn(depUnitAlert(1, ghsaOne, lodashPkg, webManifest, SeverityHigh), lodashFixed)
	second := fixedIn(depUnitAlert(2, ghsaTwo, lodashPkg, webManifest, SeverityMedium), "4.17.12")

	// A bump to 4.17.12 covers the second advisory alone; it is related through a unit's
	// state and a row of both advisories alike.
	facts := factsIn{pulls: []InboxPull{inboxPull(40, 45, "Bump lodash from 4.17.11 to 4.17.12 in /web", "dependabot/a")}}

	p := statePlacing(facts)
	statedUnits(groupUnits([]shownAlert{first, second}, nil), p)
	assert.Equal(t, map[string]bool{second.cardKey(): true}, p.facts.related[keyOfPull(exampleRepo(), 45)].cards,
		"filed under the advisory it bumps alone")

	p = statePlacing(facts)
	row := buildRow([]shownAlert{first, second}, nil, placeOpen, p)
	assert.Equal(t, RowToDo, row.State, "a row of both is handled only once every alert is covered")
	assert.Equal(t, []RowState{RowBumped}, states(row.Lines), "the bump of one beside it")
	assert.True(t, row.Counts(), "so it still asks, and counts")
	assert.Equal(t, map[string]bool{second.cardKey(): true}, p.facts.related[keyOfPull(exampleRepo(), 45)].cards,
		"never under the first alert's card for being first")

	p = statePlacing(facts)
	buildRow([]shownAlert{second}, nil, placeOpen, p)
	assert.Equal(t, map[string]bool{second.cardKey(): true}, p.facts.related[keyOfPull(exampleRepo(), 45)].cards,
		"a card's row files it under its card, as ever")
}
