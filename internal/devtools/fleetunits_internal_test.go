package devtools

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

// unit is a Dependabot fix unit of the samples: a package in one manifest of a repository.
type unit struct {
	repo, pkg, manifest string
}

// dependabotUnits are the Dependabot alerts s lists open, by unit.
func dependabotUnits(s *sampleSet) map[unit][]github.DependabotAlert {
	out := map[unit][]github.DependabotAlert{}

	for key, a := range s.dependabot {
		for _, alert := range a.Alerts {
			u := unit{repo: key, pkg: alert.Package, manifest: alert.ManifestPath}
			out[u] = append(out[u], alert)
		}
	}

	return out
}

// advisoriesOf are the advisories of alerts, each once.
func advisoriesOf(alerts []github.DependabotAlert) []string {
	out := []string{}

	for _, a := range alerts {
		if !slices.Contains(out, a.GHSA) {
			out = append(out, a.GHSA)
		}
	}

	return out
}

func TestTheFleetMakesFixUnits(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		size   SampleSize
		blocks int
	}{
		{SampleSize{Alerts: curatedOpen + 99}, 0},
		{SampleSize{Alerts: curatedOpen + 100}, 1},
		{SampleSize{Alerts: 500}, 1},
		{SampleSize{Alerts: 2000}, 3},
		{SampleSize{Alerts: MaxSampleAlerts}, 19},
		{SampleSize{Alerts: 3000, Repos: 4}, 2},
	} {
		t.Run(fmt.Sprintf("%+v", tc.size), func(t *testing.T) {
			t.Parallel()

			s := newSampleSet(fleetNow(), "/samples", tc.size)
			units := dependabotUnits(s)

			assert.Equal(t, max(tc.size.Alerts, curatedOpen), openAlerts(t, s), "the blocks are among the alerts asked for")
			assert.Len(t, webLodash(units), tc.blocks, "a package with six advisories in one manifest, a block each")

			for _, web := range webLodash(units) {
				assertMonorepoLodash(t, units, web)
			}

			if tc.blocks == 0 {
				return
			}

			assertManifestShapes(t, units)
			assertWidestRule(t, s)
			assertToolsModule(t, s)
		})
	}
}

// webLodash are the units of units that are lodash in a web app's package.json.
func webLodash(units map[unit][]github.DependabotAlert) []unit {
	out := []unit{}

	for u := range units {
		if u.pkg == "lodash" && u.manifest == "web/package.json" {
			out = append(out, u)
		}
	}

	return out
}

// assertMonorepoLodash checks web, lodash in a web app's package.json: six advisories, on
// runtime dependencies, with one pull request of Dependabot's open for them all, and three
// of them again in the repository's tools/package.json, on development dependencies.
func assertMonorepoLodash(t *testing.T, units map[unit][]github.DependabotAlert, web unit) {
	t.Helper()

	assert.Len(t, advisoriesOf(units[web]), 6, "six advisories in %s's package.json", web.repo)
	assert.Len(t, units[web], 6, "an alert each")

	pulls := map[int]bool{}

	for _, a := range units[web] {
		assert.Equal(t, "RUNTIME", a.Scope)
		require.NotNil(t, a.DependabotPull)

		pulls[a.DependabotPull.Number] = true
	}

	assert.Len(t, pulls, 1, "one pull request of Dependabot's for the package in its manifest")

	tools := units[unit{repo: web.repo, pkg: "lodash", manifest: "tools/package.json"}]
	assert.Len(t, advisoriesOf(tools), 3, "the same package in the repository's other package.json")

	for _, a := range tools {
		assert.Equal(t, "DEVELOPMENT", a.Scope)
		assert.Contains(t, advisoriesOf(units[web]), a.GHSA)
	}
}

// pkgKey is a package of an ecosystem on a repository, whichever manifest requires it.
type pkgKey struct {
	repo, pkg, ecosystem string
}

// assertManifestShapes checks that every ecosystem has a package required by two manifests
// of one repository, and alerts read from several manifests; that some alert has no
// patched version; and that a Python package's patched version is one SemVer can't read.
func assertManifestShapes(t *testing.T, units map[unit][]github.DependabotAlert) {
	t.Helper()

	manifests := map[string]map[string]bool{}
	byPackage := map[pkgKey]map[string]bool{}
	noPatch, postRelease := false, false

	for u, alerts := range units {
		ecosystem := alerts[0].Ecosystem
		addTo(byPackage, pkgKey{repo: u.repo, pkg: u.pkg, ecosystem: ecosystem}, u.manifest)
		addTo(manifests, ecosystem, u.manifest)

		none, post := patchShapes(alerts)
		noPatch, postRelease = noPatch || none, postRelease || post
	}

	twice := map[string]bool{}
	for k, in := range byPackage {
		twice[k.ecosystem] = twice[k.ecosystem] || len(in) > 1
	}

	for _, ecosystem := range []string{"GO", "NPM", "PIP", "MAVEN"} {
		assert.True(t, twice[ecosystem], "a %s package in two manifests of one repository", ecosystem)
		assert.Greater(t, len(manifests[ecosystem]), 1, "%s's alerts read from several manifests", ecosystem)
	}

	assert.True(t, noPatch, "a package no version fixes")
	assert.True(t, postRelease, "a patched version SemVer can't read")
}

// addTo adds v to m's set under k.
func addTo[K comparable](m map[K]map[string]bool, k K, v string) {
	if m[k] == nil {
		m[k] = map[string]bool{}
	}

	m[k][v] = true
}

// patchShapes reports whether one of alerts has no patched version, and whether one is a
// Python package's patched in a post-release, which SemVer can't read.
func patchShapes(alerts []github.DependabotAlert) (noPatch, postRelease bool) {
	for _, a := range alerts {
		noPatch = noPatch || a.PatchedVersion == ""
		postRelease = postRelease || (a.Ecosystem == "PIP" && a.PatchedVersion == "1.0.post1")
	}

	return noPatch, postRelease
}

// assertWidestRule checks that a rule is found at eight places or more in four files or
// more of one repository.
func assertWidestRule(t *testing.T, s *sampleSet) {
	t.Helper()

	widest, files := 0, 0

	for _, l := range s.code {
		for _, paths := range pathsByRule(l.alerts) {
			if len(paths) > widest {
				widest, files = len(paths), len(slices.Compact(slices.Sorted(slices.Values(paths))))
			}
		}
	}

	assert.GreaterOrEqual(t, widest, 8, "a rule found at many places in one repository")
	assert.GreaterOrEqual(t, files, 4, "across several files")
}

// pathsByRule are the files alerts were found in, one for each alert, by rule.
func pathsByRule(alerts []github.CodeScanningAlert) map[string][]string {
	out := map[string][]string{}

	for _, a := range alerts {
		out[a.RuleID] = append(out[a.RuleID], a.Location.Path)
	}

	return out
}

// assertToolsModule checks that the first block's Go module is required by its clone's
// root go.mod and by a tools module's, so both of its manifests' alerts have a requirement
// behind them.
func assertToolsModule(t *testing.T, s *sampleSet) {
	t.Helper()

	i := slices.IndexFunc(s.goClones, func(c secalerts.GoClone) bool { return c.Repo == fleetRepo(1) })
	require.GreaterOrEqual(t, i, 0, "the block's second repository is cloned")

	requires := map[string]string{}

	for _, m := range s.goClones[i].Modules {
		for _, r := range m.Requires {
			if r.Module == "github.com/example/rpcx" {
				requires[m.Path] = r.Version
			}
		}
	}

	assert.Equal(t, map[string]string{"go.mod": "v1.2.0", "tools/go.mod": "v1.2.0"}, requires)
}
