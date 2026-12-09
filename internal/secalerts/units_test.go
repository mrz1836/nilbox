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
	lodashFixed  = "4.17.21"

	// mergeTime is when the units' and the rows' cases' merges merged, a minute before rowNow.
	mergeTime = "2026-11-28T11:59:00Z"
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
		card: newest.cardKey(),
		c:    &cardRadius{group: ghsaGo, key: newest.cardKey(), severity: SeverityHigh, newest: newest},
		row: radiusRow{
			repo: exampleRepo(), behind: behind, tip: "origin/main", current: true, alerts: CapabilityEnabled,
			hits: []BlastRequirement{
				{ManifestPath: goMod, Module: netPackage, Version: "v0.30.0", VulnerableRange: "< 0.31.0", PatchedVersion: netPatchedAt},
				{ManifestPath: "tools/go.mod", Module: netPackage, Version: "v0.30.0", VulnerableRange: "< 0.31.0", PatchedVersion: netPatchedAt},
			},
		},
	}
}

// goNetAlert is Dependabot's alert number on example-repo for golang.org/x/net in go.mod,
// in Go's ecosystem, first patched in patched.
func goNetAlert(number int, patched string) shownAlert {
	a := withManifest(netAlert(number), goMod)
	a.row.fields.Ecosystem, a.row.fields.PatchedVersion = ecosystemGo, patched

	return a.keyed()
}

// depIn is Dependabot's alert number on example-repo for pkg of ecosystem in manifest.
func depIn(number int, ecosystem, pkg, manifest string) shownAlert {
	a := depUnitAlert(number, "GHSA-"+strconv.Itoa(number), pkg, manifest, SeverityMedium)
	a.row.fields.Ecosystem = ecosystem

	return a.keyed()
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
				assert.Empty(t, u.Clones)
				assert.NotNil(t, u.Clones)
				assert.Equal(t, []string{web}, u.Manifests)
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
			name: "a rule with neither ID nor name is a unit per alert, keyed by its number, as its card is",
			alerts: []shownAlert{func() shownAlert {
				a := codeUnitAlert(22, "Trivy", "", "Dockerfile", 1, SeverityLow)
				a.row.group = "Trivy/#22"

				return a.keyed()
			}()},
			keys: []string{"code-scanning:Trivy:#22"},
		},
		{
			name:   "a row the clones raise joins the bump of its package in its go.mod",
			alerts: []shownAlert{goNetAlert(1, "0.31.0")},
			radii:  []unitRadius{goRadius(false)},
			keys:   []string{"dependabot:go:golang.org/x/net:go.mod"},
			check: func(t *testing.T, units []Unit) {
				t.Helper()

				u := units[0]
				assert.Equal(t, []int{1}, unitAlertNumbers(u), "GitHub's alert")
				require.Len(t, u.Clones, 1, "and the advisory the clones raise, labeled apart")
				assert.Equal(t, ghsaGo, u.Clones[0].GHSA)
				assert.Equal(t, "dependabot:acme-org/example-repo@"+ghsaGo, u.Clones[0].Blast.Key, "the key a fix names it by")
				assert.Len(t, u.Clones[0].Blast.Requires, 2, "each go.mod that requires it")
				assert.Equal(t, SeverityCounts{High: 1}, u.Counts, "never counted as an alert")
				assert.Equal(t, []string{goMod}, u.Manifests)
			},
		},
		{
			name:   "a row the clones raise raises the version its unit bumps to",
			alerts: []shownAlert{goNetAlert(1, "0.29.0")},
			radii:  []unitRadius{goRadius(false)},
			keys:   []string{"dependabot:go:golang.org/x/net:go.mod"},
			check: func(t *testing.T, units []Unit) {
				t.Helper()
				assert.Equal(t, netPatchedAt, units[0].To, "0.31.0, the clone row's, past GitHub's 0.29.0")
			},
		},
		{
			name:  "a row the clones raise with no unit of its package there is one of its own, keyed alike",
			radii: []unitRadius{goRadius(false)},
			keys:  []string{"dependabot:go:golang.org/x/net:go.mod"},
			check: func(t *testing.T, units []Unit) {
				t.Helper()

				u := units[0]
				assert.Equal(t, KindDependabot, u.Kind)
				assert.Len(t, u.Clones, 1)
				assert.Equal(t, netPackage, u.Package)
				assert.Equal(t, goMod, u.Manifest, "the shallowest go.mod")
				assert.Equal(t, ecosystemGo, u.Ecosystem)
				assert.Equal(t, "0.30.0", u.Requires)
				assert.Equal(t, netPatchedAt, u.To)
				assert.Empty(t, u.Alerts, "no alert of GitHub's")
				assert.NotNil(t, u.Alerts)
				assert.Equal(t, SeverityCounts{}, u.Counts, "counted as a fix, never as an alert")
				assert.Equal(t, SeverityHigh, u.Severity, "its advisory's")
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

func TestALockfileFoldsIntoItsManifestsUnit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		alerts    []shownAlert
		keys      []string
		manifests [][]string
	}{
		{
			name: "npm's lockfile and its package.json are one bump",
			alerts: []shownAlert{
				depIn(1, npmEcosystem, lodashPkg, "web/package-lock.json"), depIn(2, npmEcosystem, lodashPkg, webManifest),
			},
			keys:      []string{"dependabot:npm:lodash:web/package.json"},
			manifests: [][]string{{"web/package-lock.json", webManifest}},
		},
		{
			name:      "a lockfile alone is keyed by its manifest all the same, so the key stays as alerts come and go",
			alerts:    []shownAlert{depIn(1, npmEcosystem, lodashPkg, "yarn.lock")},
			keys:      []string{"dependabot:npm:lodash:package.json"},
			manifests: [][]string{{"yarn.lock"}},
		},
		{
			name: "each ecosystem's lockfile, its manifest",
			alerts: []shownAlert{
				depIn(1, "NPM", "a", "pnpm-lock.yaml"), depIn(2, "NPM", "b", "npm-shrinkwrap.json"),
				depIn(3, "PIP", "c", "poetry.lock"), depIn(4, "PIP", "d", "app/uv.lock"), depIn(5, "PIP", "e", "pdm.lock"),
				depIn(6, "PIP", "f", "Pipfile.lock"), depIn(7, "GO", "g", "go.sum"), depIn(8, "RUST", "h", "Cargo.lock"),
				depIn(9, "COMPOSER", "i", "composer.lock"), depIn(10, "RUBYGEMS", "j", "Gemfile.lock"),
			},
			keys: []string{
				"dependabot:composer:i:composer.json", "dependabot:go:g:go.mod", "dependabot:npm:a:package.json",
				"dependabot:npm:b:package.json", "dependabot:pip:c:pyproject.toml", "dependabot:pip:d:app/pyproject.toml",
				"dependabot:pip:e:pyproject.toml", "dependabot:pip:f:Pipfile", "dependabot:rubygems:j:Gemfile",
				"dependabot:rust:h:Cargo.toml",
			},
		},
		{
			name: "two manifests of one folder stay two",
			alerts: []shownAlert{
				depIn(1, "PIP", "requests", "requirements.txt"), depIn(2, "PIP", "requests", "requirements-dev.txt"),
			},
			keys: []string{"dependabot:pip:requests:requirements-dev.txt", "dependabot:pip:requests:requirements.txt"},
		},
		{
			name: "NuGet's lockfile is its folder's one project's",
			alerts: []shownAlert{
				depIn(1, "NUGET", "Newtonsoft.Json", "src/App/packages.lock.json"),
				depIn(2, "NUGET", "Newtonsoft.Json", "src/App/App.csproj"),
			},
			keys:      []string{"dependabot:nuget:newtonsoft.json:src/App/App.csproj"},
			manifests: [][]string{{"src/App/App.csproj", "src/App/packages.lock.json"}},
		},
		{
			name: "NuGet's lockfile stays apart where its folder's project isn't one",
			alerts: []shownAlert{
				depIn(1, "NUGET", "Newtonsoft.Json", "src/packages.lock.json"),
				depIn(2, "NUGET", "Newtonsoft.Json", "src/App.csproj"), depIn(3, "NUGET", "Newtonsoft.Json", "src/Tools.csproj"),
				depIn(4, "NUGET", "Newtonsoft.Json", "lib/packages.lock.json"),
			},
			keys: []string{
				"dependabot:nuget:newtonsoft.json:lib/packages.lock.json", "dependabot:nuget:newtonsoft.json:src/App.csproj",
				"dependabot:nuget:newtonsoft.json:src/Tools.csproj", "dependabot:nuget:newtonsoft.json:src/packages.lock.json",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			units := unitsOf(tt.alerts, nil)
			keys := unitKeys(units)
			slices.Sort(keys)

			assert.Equal(t, tt.keys, keys)

			for i, want := range tt.manifests {
				assert.Equal(t, want, units[i].Manifests, "every file it covers")
			}
		})
	}
}

func TestAPackageIsKeyedAsItsEcosystemComparesNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		alerts []shownAlert
		keys   []string
		label  string
	}{
		{
			name:   "pip's names, as PEP 503 normalizes them",
			alerts: []shownAlert{depIn(1, "PIP", "PyYAML", "requirements.txt"), depIn(2, "PIP", "pyyaml", "requirements.txt")},
			keys:   []string{"dependabot:pip:pyyaml:requirements.txt"}, label: "PyYAML",
		},
		{
			name: "pip's runs of -, _, and .",
			alerts: []shownAlert{
				depIn(1, "PIP", "zope.interface", "requirements.txt"), depIn(2, "PIP", "Zope_Interface", "requirements.txt"),
				depIn(3, "PIP", "zope--interface", "requirements.txt"),
			},
			keys: []string{"dependabot:pip:zope-interface:requirements.txt"}, label: "zope.interface",
		},
		{
			name:   "NuGet's in lower case",
			alerts: []shownAlert{depIn(1, "NUGET", "Newtonsoft.Json", "App.csproj"), depIn(2, "NUGET", "newtonsoft.json", "App.csproj")},
			keys:   []string{"dependabot:nuget:newtonsoft.json:App.csproj"}, label: "Newtonsoft.Json",
		},
		{
			name:   "crates.io's in lower case, _ as -",
			alerts: []shownAlert{depIn(1, "RUST", "Serde_JSON", "Cargo.toml"), depIn(2, "RUST", "serde-json", "Cargo.toml")},
			keys:   []string{"dependabot:rust:serde-json:Cargo.toml"}, label: "Serde_JSON",
		},
		{
			name:   "the ecosystem in lower case, however GitHub writes it",
			alerts: []shownAlert{depIn(1, "NPM", lodashPkg, webManifest), depIn(2, "npm", lodashPkg, webManifest)},
			keys:   []string{"dependabot:npm:lodash:web/package.json"}, label: lodashPkg,
		},
		{
			name: "npm's as written, since it tells case apart",
			alerts: []shownAlert{
				depIn(1, npmEcosystem, "JSONStream", "package.json"), depIn(2, npmEcosystem, "jsonstream", "package.json"),
			},
			keys: []string{"dependabot:npm:JSONStream:package.json", "dependabot:npm:jsonstream:package.json"},
		},
		{
			name: "Maven's group:artifact, the manifest last",
			alerts: []shownAlert{
				depIn(1, "MAVEN", "org.apache.logging.log4j:log4j-core", "pom.xml"),
				depIn(2, "MAVEN", "org.apache.logging.log4j:log4j-core", "modules/api/pom.xml"),
			},
			keys: []string{
				"dependabot:maven:org.apache.logging.log4j:log4j-core:modules/api/pom.xml",
				"dependabot:maven:org.apache.logging.log4j:log4j-core:pom.xml",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			units := unitsOf(tt.alerts, nil)
			keys := unitKeys(units)
			slices.Sort(keys)

			assert.Equal(t, tt.keys, keys)

			if tt.label != "" {
				assert.Equal(t, tt.label, units[0].Label, "the newest advisory's spelling, as GitHub writes it")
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
	assert.Empty(t, units[0].OldestCriticalAt, "no critical alert")
}

func TestAUnitsOldestCriticalAlertIsItsOwn(t *testing.T) {
	t.Parallel()

	old, older := rowNow.Add(-10*24*time.Hour), rowNow.Add(-30*24*time.Hour)
	units := unitsOf([]shownAlert{
		raisedAt(depUnitAlert(1, ghsaOne, lodashPkg, "package.json", SeverityCritical), old),
		raisedAt(depUnitAlert(2, ghsaTwo, lodashPkg, "package.json", SeverityHigh), older),
		raisedAt(depUnitAlert(3, ghsaThree, lodashPkg, "package.json", SeverityCritical), time.Time{}),
	}, nil)

	require.Len(t, units, 1)
	assert.Equal(t, "2026-10-29T12:00:00Z", units[0].OldestAt, "its high alert, the oldest of any severity")
	assert.Equal(t, "2026-11-18T12:00:00Z", units[0].OldestCriticalAt, "its oldest critical alert")
	assert.Equal(t, units[0].OldestCriticalAt, units[0].Summary().OldestCriticalAt)
}

func TestAUnitOpensItsWorstAlertOnGitHub(t *testing.T) {
	t.Parallel()

	units := unitsOf([]shownAlert{
		depUnitAlert(4, ghsaOne, lodashPkg, webManifest, SeverityMedium),
		depUnitAlert(9, ghsaTwo, lodashPkg, webManifest, SeverityHigh),
		depUnitAlert(7, ghsaThree, lodashPkg, webManifest, SeverityHigh),
	}, nil)

	require.Len(t, units, 1)
	assert.Equal(t, "https://example.test/dependabot/7", units[0].URL, "the worst, the lowest number of the worst")
	assert.Equal(t, units[0].Alerts[0].URL, units[0].URL, "the alert its list leads with")
	assert.Equal(t, units[0].URL, units[0].Summary().URL, "its line opens it")

	nameless := depUnitAlert(2, ghsaTwo, lodashPkg, webManifest, SeverityCritical)
	nameless.row.url = ""
	units = unitsOf([]shownAlert{nameless, depUnitAlert(5, ghsaOne, lodashPkg, webManifest, SeverityLow)}, nil)
	require.Len(t, units, 1)
	assert.Equal(t, "https://example.test/dependabot/5", units[0].URL, "an alert with no page is passed over")

	nameless = depUnitAlert(2, ghsaOne, lodashPkg, webManifest, SeverityCritical)
	nameless.row.url = ""
	units = unitsOf([]shownAlert{nameless}, nil)
	require.Len(t, units, 1)
	assert.Empty(t, units[0].URL, "no page to open")
}

func TestAUnitOfCloneRowsAloneOpensTheirWorstAdvisory(t *testing.T) {
	t.Parallel()

	// radius is goRadius on the advisory ghsa, of sev, whose page is on GitHub's advisories.
	radius := func(ghsa string, sev Severity) unitRadius {
		r := goRadius(false)
		newest := r.c.newest
		newest.row.fields.AdvisoryURL = "https://github.com/advisories/" + ghsa
		r.c = &cardRadius{group: ghsa, key: r.c.key, severity: sev, newest: newest}

		return r
	}

	units := unitsOf(nil, []unitRadius{
		radius(ghsaThree, SeverityMedium), radius(ghsaTwo, SeverityHigh), radius(ghsaOne, SeverityHigh),
	})
	require.Len(t, units, 1)
	assert.Empty(t, units[0].Alerts, "GitHub raised none")
	assert.Equal(t, "https://github.com/advisories/"+ghsaOne, units[0].URL, "the worst advisory, the first A to Z")

	units = unitsOf(nil, []unitRadius{goRadius(false)})
	require.Len(t, units, 1)
	assert.Empty(t, units[0].URL, "an advisory with no page")

	units = unitsOf([]shownAlert{goNetAlert(3, netPatchedAt)}, []unitRadius{radius(ghsaOne, SeverityCritical)})
	require.Len(t, units, 1)
	assert.Equal(t, "https://example.test/a", units[0].URL, "an alert of GitHub's comes before an advisory the clones raise")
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
			name: "a numbered pre-release below a word", patched: []string{"1.0.0-alpha.beta", "1.0.0-alpha.1"},
			to: "1.0.0-alpha.beta",
		},
		{
			name: "pre-release numbers by their numbers", patched: []string{"1.0.0-rc.10", "1.0.0-rc.9"},
			to: "1.0.0-rc.10",
		},
		{
			name: "a longer pre-release past its start", patched: []string{"1.0.0-alpha.1", "1.0.0-alpha"},
			to: "1.0.0-alpha.1",
		},
		{
			name: "empty build metadata can't be read", patched: []string{"1.2.3+", "1.0.0"},
			atLeast: []string{"1.0.0", "1.2.3+"},
		},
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
			name:    "any that can't be read: the highest that reads, which covers the rest that do, then each that doesn't",
			patched: []string{"1.0.post1", "1.2.0", "0.9.0", "1.2.0", "2024.01.15"},
			atLeast: []string{"1.2.0", "1.0.post1", "2024.01.15"},
		},
		{name: "a short version can't be read", patched: []string{"1.2", "1.3.0"}, atLeast: []string{"1.3.0", "1.2"}},
		{
			name:    "one version spelled with and without v is one",
			patched: []string{"v1.2.3", "1.2.3", "1.0.post1", "v1.0.post1"}, atLeast: []string{"1.2.3", "1.0.post1"},
		},
		{
			name:    "those that can't be read in natural order",
			patched: []string{"1.10", "1.9", "1.9.post2", "1.9.post10", "2.0rc1"},
			atLeast: []string{"1.9", "1.9.post2", "1.9.post10", "1.10", "2.0rc1"},
		},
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

	clones := byKey["dependabot:go:golang.org/x/net:go.mod"]
	assert.Equal(t, netPatchedAt, clones.To, "a row the clones raise bumps to its go.mod's patched version")
	assert.Zero(t, clones.Unpatched, "it clears no alert, so it leaves none open")

	code := unitsOf([]shownAlert{codeUnitAlert(9, "CodeQL", "go/one", "main.go", 1, SeverityLow)}, nil)[0]
	assert.False(t, code.NoFix, "only a bump has a version")
	assert.NotNil(t, code.AtLeast)
}
