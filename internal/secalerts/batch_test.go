package secalerts

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A batch's rules: one repository, the units to do alone, no secret, a fix released, 1 to
// 50 units, warned above 10, worst first.

// batchUnit is a Dependabot unit keyed key on example-repo, clearing n alerts of sev, in
// state.
func batchUnit(key string, sev Severity, n int, state RowState) Unit {
	u := Unit{
		Key: key, Kind: KindDependabot, Owner: exampleRepo().Owner, Name: exampleRepo().Repo, RepoKey: exampleRepo().Key(),
		Label: key, Package: key, Manifest: "package.json", To: "1.0.0", AtLeast: []string{}, Files: []string{},
		Alerts: []UnitAlert{}, Severity: sev, State: state, Context: Context{State: state},
	}

	for i := range n {
		u.Counts = u.Counts.plus(sev)
		u.Alerts = append(u.Alerts, UnitAlert{Key: key + "#" + strconv.Itoa(i+1), Number: i + 1, Severity: sev})
	}

	u.Batchable = batchable(u)

	return u
}

// manyUnits are n units to do, medium, each clearing one alert, keyed u01, u02, ...
func manyUnits(n int) ([]Unit, []string) {
	units, keys := make([]Unit, 0, n), make([]string, 0, n)

	for i := range n {
		key := fmt.Sprintf("u%02d", i+1)
		units = append(units, batchUnit(key, SeverityMedium, 1, RowToDo))
		keys = append(keys, key)
	}

	return units, keys
}

// batchKeysOf are the keys of b's units, in order.
func batchKeysOf(b Batch) []string {
	return unitKeys(b.Units)
}

func TestABatchHoldsToItsRules(t *testing.T) {
	t.Parallel()

	secret := batchUnit("secret:7", SeverityCritical, 1, RowToDo)
	secret.Kind, secret.Batchable = KindSecretScanning, false

	noFix := batchUnit("left-pad", SeverityLow, 1, RowToDo)
	noFix.NoFix, noFix.To, noFix.Batchable = true, "", false

	units := []Unit{
		batchUnit(lodashPkg, SeverityHigh, 6, RowToDo),
		batchUnit("axios", SeverityMedium, 4, RowToDo),
		batchUnit("vite", SeverityMedium, 7, RowFixing),
		batchUnit("express", SeverityMedium, 4, RowFixOpen),
		batchUnit("undici", SeverityMedium, 5, RowDependabotOpen),
		batchUnit("ws", SeverityMedium, 2, RowWaiting),
		batchUnit("braces", SeverityMedium, 1, RowDependabotFailed),
		batchUnit("clones:GHSA-gggg-gggg-gggg", SeverityHigh, 0, RowMaybeFixed),
		batchUnit("golang.org/x/crypto", SeverityCritical, 4, RowToDo),
		secret, noFix,
	}

	tests := []struct {
		name    string
		keys    []string
		want    []string
		leftOut []string
		alerts  int
		refused string
	}{
		{
			name: "the units to do, worst first whatever order they're ticked in",
			keys: []string{"axios", lodashPkg, "golang.org/x/crypto"}, want: []string{"golang.org/x/crypto", lodashPkg, "axios"},
			alerts: 14,
		},
		{
			name: "Dependabot couldn't, and a row the clones raise that may be fixed, are to do",
			keys: []string{"braces", "clones:GHSA-gggg-gggg-gggg"}, want: []string{"clones:GHSA-gggg-gggg-gggg", "braces"},
			alerts: 1,
		},
		{
			name: "a unit something handles is left out, and the batch says which",
			keys: []string{"vite", lodashPkg, "express", "undici", "ws"}, want: []string{lodashPkg},
			leftOut: []string{"vite", "undici", "express", "ws"}, alerts: 6,
		},
		{name: "each key counts once", keys: []string{lodashPkg, lodashPkg}, want: []string{lodashPkg}, alerts: 6},
		{name: "none ticked", keys: nil, refused: "Tick at least one fix."},
		{
			name: "a key not open on the repository", keys: []string{lodashPkg, "dependabot:npm:gone:package.json"},
			refused: "A fix ticked isn't open on acme-org/example-repo any more: look at the repository again.",
		},
		{
			name: "never a leaked secret", keys: []string{lodashPkg, "secret:7"},
			refused: "A leaked secret is never fixed with others: revoke it first, then fix it alone.",
		},
		{
			name: "never a bump with no fix released", keys: []string{"left-pad"},
			refused: "No fix is released yet for left-pad in package.json, so no bump clears it.",
		},
		{
			name: "none still to do", keys: []string{"vite", "express"},
			refused: "Each fix ticked on acme-org/example-repo is already being handled, so there is nothing left to start.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			b, err := planBatch(exampleRepo(), units, tt.keys)

			if tt.refused != "" {
				require.ErrorIs(t, err, ErrBadBatch)
				assert.Equal(t, tt.refused, uierr.Message(err))

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, batchKeysOf(b))
			assert.Equal(t, append([]string{}, tt.leftOut...), unitKeys(b.LeftOut), "never nil")
			assert.Equal(t, tt.alerts, b.Alerts)
			assert.Equal(t, "acme-org/example-repo", b.RepoKey)
			assert.False(t, b.Large)

			for _, u := range b.LeftOut {
				assert.Equal(t, u.State, u.Context.State, "what handles it")
			}
		})
	}
}

func TestABatchTakesOneToFiftyUnitsAndWarnsAboveTen(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 50, BatchMost, "the cap is the checklist's")
	assert.Equal(t, fixlist.MaxItems, BatchMost)

	units, keys := manyUnits(BatchMost + 1)

	b, err := planBatch(exampleRepo(), units, keys[:BatchWarnAbove])
	require.NoError(t, err)
	assert.False(t, b.Large, "ten is no warning")

	b, err = planBatch(exampleRepo(), units, keys[:BatchWarnAbove+1])
	require.NoError(t, err)
	assert.True(t, b.Large, "eleven is")

	b, err = planBatch(exampleRepo(), units, keys[:BatchMost])
	require.NoError(t, err)
	assert.Len(t, b.Units, BatchMost)

	_, err = planBatch(exampleRepo(), units, keys)
	require.ErrorIs(t, err, ErrBadBatch)
	assert.Equal(t, "One session takes 50 fixes at most, and 51 are ticked: take the worst 50, or split them.",
		uierr.Message(err))
}

func TestTheTenWorstAreABatchsFirstPass(t *testing.T) {
	t.Parallel()

	// Fourteen packages, each of a severity in turn, with one to three advisories.
	var alerts []shownAlert

	for i := range 14 {
		sev := Severities()[i%len(Severities())]
		for j := range i%3 + 1 {
			number := i*10 + j + 1
			alerts = append(alerts, depUnitAlert(number, "GHSA-"+strconv.Itoa(number), fmt.Sprintf("pkg-%02d", i), "package.json", sev))
		}
	}

	units := unitsOf(alerts, nil)
	require.Len(t, units, 14)

	keys := unitKeys(units)
	reversed := slices.Clone(keys)
	slices.Reverse(reversed)

	b, err := planBatch(exampleRepo(), units, reversed)
	require.NoError(t, err)
	assert.Equal(t, keys, batchKeysOf(b), "the batch in the units' own order")
	assert.True(t, b.Large)

	worst, err := planBatch(exampleRepo(), units, keys[:BatchWarnAbove])
	require.NoError(t, err)
	assert.Equal(t, batchKeysOf(b)[:BatchWarnAbove], batchKeysOf(worst), "the 10 worst are pass 1")
}

func TestABatchNamesTheAlertsItClearsAndTheRowsTheClonesRaise(t *testing.T) {
	t.Parallel()

	units := unitsOf([]shownAlert{
		depUnitAlert(2, ghsaTwo, lodashPkg, "package.json", SeverityHigh),
		depUnitAlert(1, ghsaOne, lodashPkg, "package.json", SeverityHigh),
		codeUnitAlert(5, "CodeQL", "go/one", "main.go", 3, SeverityMedium),
	}, []unitRadius{goRadius(false)})

	b, err := planBatch(exampleRepo(), units, unitKeys(units))
	require.NoError(t, err)

	assert.Equal(t, []string{
		"dependabot:acme-org/example-repo#1", "dependabot:acme-org/example-repo#2",
		"dependabot:acme-org/example-repo@" + ghsaGo, "code-scanning:acme-org/example-repo#5",
	}, b.AlertKeys())
	assert.Equal(t, 3, b.Alerts, "a row the clones raise counts as a fix, never an alert")
}

func TestAUnitsStateIsItsAlertsRowsAlone(t *testing.T) {
	t.Parallel()

	const (
		web   = "web/package.json"
		tools = "tools/package.json"
	)

	webLodash := depUnitAlert(1, ghsaOne, lodashPkg, web, SeverityHigh)
	toolsLodash := depUnitAlert(3, ghsaTwo, lodashPkg, tools, SeverityHigh)
	axios := withPull(depUnitAlert(4, ghsaThree, "axios", web, SeverityMedium), 30, PullOpen, "")
	lib := depUnitAlert(5, "GHSA-5555-5555-5555", "example-lib", tools, SeverityMedium)
	lib.row.fields.PatchedVersion = "2.0.0"

	maybe := goRadius(false)
	maybe.row.current = false

	grouped := groupUnits([]shownAlert{
		webLodash, depUnitAlert(2, ghsaTwo, lodashPkg, web, SeverityMedium), toolsLodash, axios, lib.keyed(),
		secretUnitAlert(7),
	}, []unitRadius{maybe})

	facts := factsIn{
		fixes:    []fixRow{fixOf(webLodash)},
		sessions: []AgentSession{liveIn("s-fix", fixWorktree, 0)},
		pulls:    []InboxPull{inboxPull(50, 51, "Bump example-lib from 1.0.0 to 2.0.0 in /web", "dependabot/web")},
	}.build()

	units := statedUnits(grouped, placing{
		caps: map[capKey]capRow{}, triage: map[triageKey]triageRow{}, rules: reporules.Rules{}, now: rowNow, facts: facts,
	})

	byKey := map[string]Unit{}
	for _, u := range units {
		byKey[u.Key] = u
	}

	web1 := byKey["dependabot:npm:lodash:web/package.json"]
	assert.Equal(t, RowFixing, web1.State, "a fix's session at work on one of its advisories")
	require.NotNil(t, web1.Context.Session)
	assert.Equal(t, "s-fix", web1.Context.Session.ID)
	assert.False(t, web1.Batchable)

	tools1 := byKey["dependabot:npm:lodash:tools/package.json"]
	assert.Equal(t, RowToDo, tools1.State, "the fix is of another advisory, so not this unit's")
	assert.True(t, tools1.Batchable)

	assert.Equal(t, RowDependabotOpen, byKey["dependabot:npm:axios:web/package.json"].State)
	assert.False(t, byKey["dependabot:npm:axios:web/package.json"].Batchable)

	libUnit := byKey["dependabot:npm:example-lib:tools/package.json"]
	assert.Equal(t, RowToDo, libUnit.State, "a bump in /web is no bump of tools/package.json")
	assert.True(t, libUnit.Batchable)

	clones := byKey["clones:"+ghsaGo]
	assert.Equal(t, RowMaybeFixed, clones.State, "its clone behind GitHub's")
	assert.True(t, clones.Batchable, "it may be ticked")

	secret := byKey["secret:7"]
	assert.Equal(t, RowToDo, secret.State)
	assert.False(t, secret.Batchable, "a secret is never batched")
}
