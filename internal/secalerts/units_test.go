package secalerts

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The fix units: what clears a repository's alerts, each change once, keyed by what it
// changes.

// The advisories the units' cases raise.
const (
	ghsaOne   = "GHSA-1111-1111-1111"
	ghsaTwo   = "GHSA-2222-2222-2222"
	ghsaThree = "GHSA-3333-3333-3333"
	ghsaGo    = "GHSA-gggg-gggg-gggg"
)

// The packages, ecosystems, manifests, and versions the units' cases name most.
const (
	lodashPkg    = "lodash"
	npmEcosystem = "NPM"
	webManifest  = "web/package.json"
	goMod        = "go.mod"
	netPatchedAt = "0.31.0"
)

// depUnitAlert is Dependabot's alert number on example-repo: the advisory ghsa on the npm
// package pkg in manifest, of sev, on a runtime dependency, patched in 4.17.21, raised an
// hour before rowNow.
func depUnitAlert(number int, ghsa, pkg, manifest string, sev Severity) shownAlert {
	created := rowNow.Add(-time.Hour)

	return shownAlert{
		repo: exampleRepo(), kind: KindDependabot,
		row: alertRow{
			number: number, severity: sev, group: ghsa, url: "https://example.test/dependabot/" + strconv.Itoa(number),
			createdAt: &created,
			fields: fields{
				Summary: "A flaw in " + pkg, Package: pkg, Ecosystem: npmEcosystem, ManifestPath: manifest, Scope: ScopeRuntime,
				Requirements: "= 4.17.15", VulnerableRange: "< 4.17.21", PatchedVersion: "4.17.21",
			},
		},
		firstSeenAt: rowNow,
	}.keyed()
}

// codeUnitAlert is code scanning's alert number on example-repo: tool's rule, of sev,
// pointing at line of path.
func codeUnitAlert(number int, tool, rule, path string, line int, sev Severity) shownAlert {
	return shownAlert{
		repo: exampleRepo(), kind: KindCodeScanning,
		row: alertRow{
			number: number, severity: sev, group: tool + "/" + rule,
			fields: fields{
				Tool: tool, RuleID: rule, RuleName: "The rule " + rule, Message: "Found it",
				Location: &Location{Path: path, StartLine: line, EndLine: line},
			},
		},
		firstSeenAt: rowNow,
	}.keyed()
}

// The type of the secret the units' cases leak, and its name, as GitHub names them.
const (
	leakedType     = "generic_api_key"
	leakedTypeName = "Generic API key"
)

// secretUnitAlert is the secret alert number on example-repo, a generic API key found in
// deploy/staging.env.
func secretUnitAlert(number int) shownAlert {
	return shownAlert{
		repo: exampleRepo(), kind: KindSecretScanning,
		row: alertRow{
			number: number, severity: SeverityCritical, group: leakedType,
			fields: fields{
				SecretType: leakedType, SecretTypeName: leakedTypeName,
				Location: &Location{Path: "deploy/staging.env", StartLine: 4, EndLine: 4},
			},
		},
		firstSeenAt: rowNow,
	}.keyed()
}

// withScope is a on a dependency of scope.
func withScope(a shownAlert, scope Scope) shownAlert {
	a.row.fields.Scope = scope

	return a
}

// raisedAt is a, GitHub having raised it at t, or giving no time for the zero time.
func raisedAt(a shownAlert, t time.Time) shownAlert {
	a.row.createdAt = timeOrNil(t)

	return a
}

// goRadius is the row the clones alone raise on example-repo for golang.org/x/net's
// advisory ghsaGo, required at v0.30.0 by go.mod and tools/go.mod, high, its clone behind
// GitHub's when behind.
func goRadius(behind bool) unitRadius {
	newest := netAlert(9)
	newest.row.group, newest.row.fields.Ecosystem = ghsaGo, ecosystemGo

	return unitRadius{
		card: cardKey(KindDependabot, ghsaGo, exampleRepo(), 0),
		c:    cardRadius{group: ghsaGo, severity: SeverityHigh, newest: newest},
		row: radiusRow{
			repo: exampleRepo(), behind: behind, tip: "origin/main", current: true, alerts: CapabilityEnabled,
			hits: []BlastRequirement{
				{ManifestPath: goMod, Module: "golang.org/x/net", Version: "v0.30.0", VulnerableRange: "< 0.31.0", PatchedVersion: netPatchedAt},
				{ManifestPath: "tools/go.mod", Module: "golang.org/x/net", Version: "v0.30.0", VulnerableRange: "< 0.31.0", PatchedVersion: netPatchedAt},
			},
		},
	}
}

// unitKeys are the keys of units, in order.
func unitKeys(units []Unit) []string {
	out := make([]string, 0, len(units))
	for _, u := range units {
		out = append(out, u.Key)
	}

	return out
}

// unitAlertNumbers are the numbers of u's alerts, in order.
func unitAlertNumbers(u Unit) []int {
	out := make([]int, 0, len(u.Alerts))
	for _, a := range u.Alerts {
		out = append(out, a.Number)
	}

	return out
}

func TestUnitsGroupARepositorysAlertsByWhatClearsThem(t *testing.T) {
	t.Parallel()

	const (
		web   = "web/package.json"
		tools = "tools/package.json"
	)

	tests := []struct {
		name   string
		alerts []shownAlert
		radii  []unitRadius
		keys   []string
		check  func(t *testing.T, units []Unit)
	}{
		{
			name: "one package's advisories in one manifest are one bump",
			alerts: []shownAlert{
				depUnitAlert(1, ghsaOne, lodashPkg, web, SeverityHigh), depUnitAlert(2, ghsaTwo, lodashPkg, web, SeverityMedium),
				depUnitAlert(3, ghsaThree, lodashPkg, web, SeverityHigh),
			},
			keys: []string{"dependabot:npm:lodash:web/package.json"},
			check: func(t *testing.T, units []Unit) {
				t.Helper()

				u := units[0]
				assert.Equal(t, KindDependabot, u.Kind)
				assert.Equal(t, lodashPkg, u.Label)
				assert.Equal(t, "NPM", u.Ecosystem, "as GitHub writes it; the key folds it")
				assert.Equal(t, lodashPkg, u.Package)
				assert.Equal(t, web, u.Manifest)
				assert.Equal(t, "4.17.15", u.Requires, "as people read it")
				assert.Equal(t, ScopeRuntime, u.Scope)
				assert.Equal(t, []int{1, 3, 2}, unitAlertNumbers(u), "worst first, then by number")
				assert.Equal(t, SeverityCounts{High: 2, Medium: 1}, u.Counts)
				assert.Equal(t, SeverityHigh, u.Severity)
				assert.Equal(t, ghsaOne, u.Alerts[0].GHSA, "each alert names its advisory")
				assert.Equal(t, "dependabot:acme-org/example-repo#1", u.Alerts[0].Key)
				assert.Equal(t, "A flaw in lodash", u.Alerts[0].Summary)
				assert.Equal(t, "acme-org", u.Owner)
				assert.Equal(t, "example-repo", u.Name)
				assert.Equal(t, "acme-org/example-repo", u.RepoKey)
				assert.Nil(t, u.Blast)
				assert.Empty(t, u.Files)
				assert.NotNil(t, u.Files, "never nil")
			},
		},
		{
			name: "the same package in two manifests is two bumps",
			alerts: []shownAlert{
				depUnitAlert(1, ghsaOne, lodashPkg, web, SeverityHigh), depUnitAlert(2, ghsaTwo, lodashPkg, web, SeverityHigh),
				depUnitAlert(3, ghsaOne, lodashPkg, tools, SeverityHigh),
			},
			keys: []string{"dependabot:npm:lodash:web/package.json", "dependabot:npm:lodash:tools/package.json"},
			check: func(t *testing.T, units []Unit) {
				t.Helper()
				assert.Equal(t, []int{1, 2}, unitAlertNumbers(units[0]), "more alerts cleared first")
				assert.Equal(t, []int{3}, unitAlertNumbers(units[1]))
			},
		},
		{
			name: "the scope: development only when each alert is, runtime when any is",
			alerts: []shownAlert{
				withScope(depUnitAlert(1, ghsaOne, "vite", web, SeverityMedium), ScopeDevelopment),
				withScope(depUnitAlert(2, ghsaTwo, "vite", web, SeverityMedium), ScopeDevelopment),
				withScope(depUnitAlert(3, ghsaOne, lodashPkg, tools, SeverityLow), ScopeDevelopment),
				withScope(depUnitAlert(4, ghsaTwo, lodashPkg, tools, SeverityLow), ScopeRuntime),
				withScope(depUnitAlert(5, ghsaThree, "braces", web, SeverityLow), ScopeUnknown),
				withScope(depUnitAlert(6, ghsaOne, "braces", web, SeverityLow), ScopeDevelopment),
			},
			keys: []string{
				"dependabot:npm:vite:web/package.json", "dependabot:npm:braces:web/package.json",
				"dependabot:npm:lodash:tools/package.json",
			},
			check: func(t *testing.T, units []Unit) {
				t.Helper()
				assert.Equal(t, ScopeDevelopment, units[0].Scope)
				assert.Equal(t, ScopeUnknown, units[1].Scope, "one unknown, the rest development")
				assert.Equal(t, ScopeRuntime, units[2].Scope)
			},
		},
		{
			name: "a rule across files is one change, its places counted",
			alerts: []shownAlert{
				codeUnitAlert(11, "CodeQL", "go/sql-injection", "internal/store/query.go", 88, SeverityHigh),
				codeUnitAlert(12, "CodeQL", "go/sql-injection", "internal/api/search.go", 53, SeverityHigh),
				codeUnitAlert(13, "CodeQL", "go/sql-injection", "internal/store/query.go", 140, SeverityHigh),
				codeUnitAlert(14, "CodeQL", "go/path-injection", "internal/files/serve.go", 33, SeverityMedium),
				codeUnitAlert(15, "Semgrep", "go/sql-injection", "cmd/migrate/main.go", 64, SeverityHigh),
			},
			keys: []string{
				"code-scanning:CodeQL:go/sql-injection", "code-scanning:Semgrep:go/sql-injection",
				"code-scanning:CodeQL:go/path-injection",
			},
			check: func(t *testing.T, units []Unit) {
				t.Helper()

				u := units[0]
				assert.Equal(t, KindCodeScanning, u.Kind)
				assert.Equal(t, "CodeQL", u.Tool)
				assert.Equal(t, "go/sql-injection", u.Rule)
				assert.Equal(t, "go/sql-injection", u.Label)
				assert.Equal(t, "The rule go/sql-injection", u.RuleName)
				assert.Equal(t, 3, u.Places)
				assert.Equal(t, []string{"internal/api/search.go", "internal/store/query.go"}, u.Files, "each once, A to Z")
				assert.Equal(t, []int{11, 12, 13}, unitAlertNumbers(u))
				assert.Equal(t, "internal/store/query.go", u.Alerts[0].Location.Path, "each alert's place")
				assert.Empty(t, u.Package)
				assert.Equal(t, 1, units[1].Places, "another tool's rule of the same ID is a change of its own")
			},
		},
		{
			name: "a rule with no ID is keyed by its name, as its card is",
			alerts: []shownAlert{func() shownAlert {
				a := codeUnitAlert(21, "Trivy", "", "Dockerfile", 1, SeverityLow)
				a.row.group, a.row.fields.RuleName = "Trivy/Root user", "Root user"

				return a.keyed()
			}()},
			keys: []string{"code-scanning:Trivy:Root user"},
		},
		{
			name:   "each secret is a unit of its own, whatever its type",
			alerts: []shownAlert{secretUnitAlert(8), secretUnitAlert(7)},
			keys:   []string{"secret:7", "secret:8"},
			check: func(t *testing.T, units []Unit) {
				t.Helper()

				u := units[0]
				assert.Equal(t, KindSecretScanning, u.Kind)
				assert.Equal(t, "Generic API key", u.Label)
				assert.Equal(t, "generic_api_key", u.SecretType)
				require.NotNil(t, u.Where)
				assert.Equal(t, "deploy/staging.env", u.Where.Path)
				assert.Equal(t, SeverityCounts{Critical: 1}, u.Counts)
			},
		},
		{
			name:   "a row the clones alone raise is a bump of its own, and clears no alert",
			alerts: []shownAlert{withManifest(netAlert(1), goMod)},
			radii:  []unitRadius{goRadius(false)},
			keys:   []string{"dependabot::golang.org/x/net:go.mod", "clones:" + ghsaGo},
			check: func(t *testing.T, units []Unit) {
				t.Helper()

				u := units[1]
				assert.Equal(t, KindDependabot, u.Kind)
				require.NotNil(t, u.Blast)
				assert.Equal(t, "dependabot:acme-org/example-repo@"+ghsaGo, u.Blast.Key, "the key a fix names it by")
				assert.Len(t, u.Blast.Requires, 2, "each go.mod that requires it")
				assert.Equal(t, "golang.org/x/net", u.Package)
				assert.Equal(t, goMod, u.Manifest, "the shallowest go.mod")
				assert.Equal(t, ecosystemGo, u.Ecosystem)
				assert.Equal(t, "0.30.0", u.Requires)
				assert.Empty(t, u.Alerts, "no alert of GitHub's")
				assert.NotNil(t, u.Alerts)
				assert.Equal(t, SeverityCounts{}, u.Counts, "counted as a fix, never as an alert")
				assert.Equal(t, SeverityHigh, u.Severity, "its card's")
				assert.Empty(t, u.OldestAt)
			},
		},
		{
			name:  "a row the clones raise where GitHub closed the alert, the clone behind, is no change",
			radii: []unitRadius{goRadius(true)},
			keys:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			units := unitsOf(tt.alerts, tt.radii)

			assert.Equal(t, tt.keys, unitKeys(units))

			if tt.check != nil {
				tt.check(t, units)
			}
		})
	}
}

func TestUnitsComeWorstFirstThenByAlertsClearedThenByKey(t *testing.T) {
	t.Parallel()

	alerts := []shownAlert{
		depUnitAlert(1, ghsaOne, "low-one", "package.json", SeverityLow),
		depUnitAlert(2, ghsaOne, "medium-two", "package.json", SeverityMedium),
		depUnitAlert(3, ghsaTwo, "medium-two", "package.json", SeverityLow),
		depUnitAlert(4, ghsaOne, "medium-one", "package.json", SeverityMedium),
		depUnitAlert(5, ghsaOne, "critical-one", "package.json", SeverityCritical),
		depUnitAlert(6, ghsaOne, "b-medium-high", "package.json", SeverityMedium),
		depUnitAlert(7, ghsaTwo, "b-medium-high", "package.json", SeverityMedium),
		depUnitAlert(8, ghsaOne, "a-medium-low", "package.json", SeverityMedium),
		depUnitAlert(9, ghsaTwo, "a-medium-low", "package.json", SeverityLow),
		codeUnitAlert(10, "CodeQL", "go/one", "main.go", 1, SeverityMedium),
	}

	want := []string{
		"dependabot:npm:critical-one:package.json",
		"dependabot:npm:b-medium-high:package.json", // two alerts, both medium
		"dependabot:npm:a-medium-low:package.json",  // two alerts, one medium
		"dependabot:npm:medium-two:package.json",    // the same counts: by key
		"code-scanning:CodeQL:go/one",
		"dependabot:npm:medium-one:package.json",
		"dependabot:npm:low-one:package.json",
	}

	assert.Equal(t, want, unitKeys(unitsOf(alerts, nil)))

	reversed := slices.Clone(alerts)
	slices.Reverse(reversed)

	assert.Equal(t, unitsOf(alerts, nil), unitsOf(reversed, nil), "the same units whatever order the alerts come in")
}

func TestAUnitKeepsItsKeyWhileItsAlertsComeAndGo(t *testing.T) {
	t.Parallel()

	const web = "web/package.json"

	// A sweep finds lodash's three advisories, a rule at two places, and a secret.
	first := []shownAlert{
		depUnitAlert(1, ghsaOne, lodashPkg, web, SeverityHigh), depUnitAlert(2, ghsaTwo, lodashPkg, web, SeverityMedium),
		depUnitAlert(3, ghsaThree, lodashPkg, web, SeverityMedium),
		codeUnitAlert(11, "CodeQL", "go/sql-injection", "a.go", 1, SeverityHigh),
		codeUnitAlert(12, "CodeQL", "go/sql-injection", "b.go", 2, SeverityHigh),
		secretUnitAlert(7),
	}

	// The next finds the first advisory closed, a new one raised later, the rule at another
	// place instead of one, the secret as it was, and lists them in another order.
	later := rowNow.Add(time.Hour)
	second := []shownAlert{
		secretUnitAlert(7),
		codeUnitAlert(14, "CodeQL", "go/sql-injection", "c.go", 3, SeverityHigh),
		raisedAt(depUnitAlert(40, "GHSA-4444-4444-4444", lodashPkg, web, SeverityLow), later),
		depUnitAlert(3, ghsaThree, lodashPkg, web, SeverityMedium), depUnitAlert(2, ghsaTwo, lodashPkg, web, SeverityMedium),
		codeUnitAlert(12, "CodeQL", "go/sql-injection", "b.go", 2, SeverityHigh),
	}

	before, after := unitsOf(first, nil), unitsOf(second, nil)

	assert.ElementsMatch(t, unitKeys(before), unitKeys(after))
	assert.Equal(t, []string{
		"secret:7", "dependabot:npm:lodash:web/package.json", "code-scanning:CodeQL:go/sql-injection",
	}, unitKeys(before))
	assert.Equal(t, []string{
		"secret:7", "code-scanning:CodeQL:go/sql-injection", "dependabot:npm:lodash:web/package.json",
	}, unitKeys(after), "lodash, its high advisory closed, is medium now: the order moves, the keys don't")
	assert.Equal(t, []int{2, 3, 40}, unitAlertNumbers(after[2]))
}

func TestAUnitsOldestAlertIsGitHubsTimeElseWhenTheAppFirstSawIt(t *testing.T) {
	t.Parallel()

	old := rowNow.Add(-30 * 24 * time.Hour)
	units := unitsOf([]shownAlert{
		raisedAt(depUnitAlert(1, ghsaOne, lodashPkg, "package.json", SeverityHigh), old),
		raisedAt(depUnitAlert(2, ghsaTwo, lodashPkg, "package.json", SeverityHigh), time.Time{}),
		raisedAt(depUnitAlert(3, ghsaOne, "axios", "package.json", SeverityHigh), time.Time{}),
	}, nil)

	require.Len(t, units, 2)
	assert.Equal(t, "2026-10-29T12:00:00Z", units[0].OldestAt, "lodash's oldest, as GitHub raised it")
	assert.Equal(t, "2026-11-28T12:00:00Z", units[1].OldestAt, "axios's, when the app first saw it")
	assert.Equal(t, "2026-11-28T12:00:00Z", units[0].Alerts[1].CreatedAt, "an alert GitHub gave no time")
}

func TestABumpMovesToTheHighestPatchedVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		patched []string
		to      string
		atLeast []string
		noFix   bool
	}{
		{name: "the highest by semantic versioning", patched: []string{"4.17.19", "4.17.21", "4.17.12"}, to: "4.17.21"},
		{name: "never by the text", patched: []string{"4.17.9", "4.17.10"}, to: "4.17.10"},
		{name: "a leading v aside, as written", patched: []string{"v0.31.0", "0.33.0", "v0.17.0"}, to: "0.33.0"},
		{name: "one version spelled two ways is the first A to Z", patched: []string{"v1.2.3", "1.2.3"}, to: "1.2.3"},
		{name: "build metadata changes nothing", patched: []string{"1.2.3+build.1", "1.2.3"}, to: "1.2.3"},
		{name: "a pre-release past a release", patched: []string{"2.0.0-rc.1", "1.9.9"}, to: "2.0.0-rc.1"},
		{name: "a release past its pre-release", patched: []string{"2.0.0-rc.1", "2.0.0"}, to: "2.0.0"},
		{name: "pre-releases by their words", patched: []string{"2.0.0-beta", "2.0.0-rc1"}, to: "2.0.0-rc1"},
		{
			name:    "Go's pseudo-versions by their times",
			patched: []string{"v0.0.0-20240101000000-abcdef123456", "v0.0.0-20231201000000-123456abcdef"},
			to:      "v0.0.0-20240101000000-abcdef123456",
		},
		{
			name:    "a release past a pseudo-version of its base",
			patched: []string{"v0.0.0-20240101000000-abcdef123456", "v0.1.0"}, to: "v0.1.0",
		},
		{name: "a version semver can't read is at least itself", patched: []string{"1.0.post1"}, atLeast: []string{"1.0.post1"}},
		{
			name:    "any that can't be read lists each, those that read first, lowest first",
			patched: []string{"1.0.post1", "1.2.0", "0.9.0", "1.2.0", "2024.01.15"},
			atLeast: []string{"0.9.0", "1.2.0", "1.0.post1", "2024.01.15"},
		},
		{name: "a short version can't be read", patched: []string{"1.2", "1.3.0"}, atLeast: []string{"1.3.0", "1.2"}},
		{name: "an advisory with no fix is left out", patched: []string{"", "4.17.21", " "}, to: "4.17.21"},
		{name: "none patched is no fix", patched: []string{"", ""}, noFix: true},
		{name: "nothing at all is no fix", patched: nil, noFix: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			to, atLeast, noFix := patchTo(tt.patched)

			assert.Equal(t, tt.to, to)
			assert.Equal(t, append([]string{}, tt.atLeast...), atLeast, "never nil")
			assert.Equal(t, tt.noFix, noFix)
		})
	}
}

func TestADependabotUnitSaysWhatItsBumpMovesTo(t *testing.T) {
	t.Parallel()

	const (
		web  = "web/package.json"
		reqs = "requirements.txt"
	)

	patchedAt := func(a shownAlert, v string) shownAlert {
		a.row.fields.PatchedVersion = v

		return a.keyed()
	}

	units := unitsOf([]shownAlert{
		patchedAt(depUnitAlert(1, ghsaOne, lodashPkg, web, SeverityHigh), "4.17.19"),
		patchedAt(depUnitAlert(2, ghsaTwo, lodashPkg, web, SeverityHigh), "4.17.21"),
		patchedAt(depUnitAlert(3, ghsaThree, lodashPkg, web, SeverityMedium), "4.17.12"),
		patchedAt(depUnitAlert(4, ghsaOne, "axios", web, SeverityMedium), "1.7.4"),
		patchedAt(depUnitAlert(5, ghsaTwo, "axios", web, SeverityLow), ""),
		patchedAt(depUnitAlert(6, ghsaOne, "example-lib", reqs, SeverityMedium), "1.0.post1"),
		patchedAt(depUnitAlert(7, ghsaOne, "left-pad", web, SeverityLow), ""),
	}, []unitRadius{goRadius(false)})

	byKey := map[string]Unit{}
	for _, u := range units {
		byKey[u.Key] = u
	}

	lodash := byKey["dependabot:npm:lodash:web/package.json"]
	assert.Equal(t, "4.17.21", lodash.To)
	assert.Empty(t, lodash.AtLeast)
	assert.False(t, lodash.NoFix)
	assert.Zero(t, lodash.Unpatched)

	axios := byKey["dependabot:npm:axios:web/package.json"]
	assert.Equal(t, "1.7.4", axios.To)
	assert.Equal(t, 1, axios.Unpatched, "one advisory a bump leaves open")

	lib := byKey["dependabot:npm:example-lib:requirements.txt"]
	assert.Empty(t, lib.To)
	assert.Equal(t, []string{"1.0.post1"}, lib.AtLeast)
	assert.False(t, lib.NoFix)

	pad := byKey["dependabot:npm:left-pad:web/package.json"]
	assert.True(t, pad.NoFix, "no fix released yet")
	assert.Empty(t, pad.To)
	assert.Equal(t, 1, pad.Unpatched)

	clones := byKey["clones:"+ghsaGo]
	assert.Equal(t, netPatchedAt, clones.To, "a row the clones raise bumps to its go.mods' patched version")
	assert.Zero(t, clones.Unpatched, "it clears no alert, so it leaves none open")

	code := unitsOf([]shownAlert{codeUnitAlert(9, "CodeQL", "go/one", "main.go", 1, SeverityLow)}, nil)[0]
	assert.False(t, code.NoFix, "only a bump has a version")
	assert.NotNil(t, code.AtLeast)
}
