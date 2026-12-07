package secalerts

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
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

	return withState(u, Context{State: state, Pull: &PullContext{Number: 12}}, []Context{})
}

// leftOutKeys are the keys of what b leaves out, in order.
func leftOutKeys(b Batch) []string {
	out := make([]string, 0, len(b.LeftOut))
	for _, l := range b.LeftOut {
		out = append(out, l.Key)
	}

	return out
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

	const gone = "dependabot:npm:gone:package.json"

	units := []Unit{
		batchUnit(lodashPkg, SeverityHigh, 6, RowToDo),
		batchUnit("axios", SeverityMedium, 4, RowToDo),
		batchUnit("vite", SeverityMedium, 7, RowFixing),
		batchUnit("express", SeverityMedium, 4, RowFixOpen),
		batchUnit("undici", SeverityMedium, 5, RowDependabotOpen),
		batchUnit("ws", SeverityMedium, 2, RowWaiting),
		batchUnit("braces", SeverityMedium, 1, RowDependabotFailed),
		batchUnit("dependabot:go:golang.org/x/net:go.mod", SeverityHigh, 0, RowMaybeFixed),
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
			name: "Dependabot couldn't, and clone rows that may be fixed, are to do",
			keys: []string{"braces", "dependabot:go:golang.org/x/net:go.mod"},
			want: []string{"dependabot:go:golang.org/x/net:go.mod", "braces"}, alerts: 1,
		},
		{
			name: "a unit something handles is left out, and the batch says which",
			keys: []string{"vite", lodashPkg, "express", "undici", "ws"}, want: []string{lodashPkg},
			leftOut: []string{"vite", "undici", "express", "ws"}, alerts: 6,
		},
		{
			name: "a unit no longer open is left out too, after those handled",
			keys: []string{gone, lodashPkg, "vite"}, want: []string{lodashPkg}, leftOut: []string{"vite", gone}, alerts: 6,
		},
		{name: "each key counts once", keys: []string{lodashPkg, lodashPkg}, want: []string{lodashPkg}, alerts: 6},
		{name: "none ticked", keys: nil, refused: "Tick at least one fix."},
		{
			name: "none still open", keys: []string{gone, "dependabot:npm:closed:package.json"},
			refused: "None of the fixes ticked is open on acme-org/example-repo any more: look at it again.",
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
		{
			name: "none handled or open", keys: []string{"vite", gone},
			refused: "Each fix ticked on acme-org/example-repo is already being handled or no longer open, " +
				"so there is nothing left to start.",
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
			assert.Equal(t, append([]string{}, tt.leftOut...), leftOutKeys(b), "never nil")
			assert.Equal(t, tt.alerts, b.Alerts)
			assert.Equal(t, "acme-org/example-repo", b.RepoKey)
			assert.False(t, b.Large)

			for _, l := range b.LeftOut {
				assert.NotEmpty(t, l.Reason, "said why in words")
				assert.Equal(t, l.State, l.Context.State, "what handles it")
				assert.Equal(t, l.Key == gone, l.Gone)
			}
		})
	}
}

func TestABatchSaysWhyItLeavesEachUnitOut(t *testing.T) {
	t.Parallel()

	units := []Unit{
		batchUnit(lodashPkg, SeverityHigh, 1, RowToDo), batchUnit("vite", SeverityMedium, 1, RowFixing),
		batchUnit("express", SeverityMedium, 1, RowFixOpen), batchUnit("undici", SeverityMedium, 1, RowDependabotOpen),
		batchUnit("ws", SeverityMedium, 1, RowBumped), batchUnit("axios", SeverityMedium, 1, RowWaiting),
	}

	b, err := planBatch(exampleRepo(), units, []string{lodashPkg, "vite", "express", "undici", "ws", "axios", "gone"})
	require.NoError(t, err)

	reasons := map[string]string{}
	for _, l := range b.LeftOut {
		reasons[l.Key] = l.Reason
	}

	assert.Equal(t, map[string]string{
		"vite":    "A fix's session is at work on it.",
		"express": "Its fix's pull request #12 is open.",
		"undici":  "Dependabot's pull request #12 is open.",
		"ws":      "Pull request #12 bumps it.",
		"axios":   "Pull request #12 merged; GitHub hasn't closed its alerts yet.",
		"gone":    "It isn't open here any more: closed, snoozed, or dismissed since.",
	}, reasons)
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
	assert.Equal(t, "One session takes 50 fixes at most, and 51 of those ticked are still to do: take the worst 50, "+
		"or split them.", uierr.Message(err))

	// The cap is on what is left: 52 ticked, one handled and one gone, is 50 to do.
	units[0] = batchUnit(units[0].Key, SeverityMedium, 1, RowFixing)

	b, err = planBatch(exampleRepo(), units, append(slices.Clone(keys), "gone"))
	require.NoError(t, err)
	assert.Len(t, b.Units, BatchMost)
	assert.Equal(t, []string{"u01", "gone"}, leftOutKeys(b))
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
