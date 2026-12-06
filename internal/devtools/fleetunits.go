package devtools

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

// The fleet's fix units: beside its advisories, each raised once on a repository, blocks of
// alerts shaped as a repository's fixes are, so the tab's grouping of a repository's alerts
// into the fixes that clear them (a package in one manifest, a rule) has something to
// group. A block's packages are each required by manifests at a version of their own, and a
// manifest holds an alert of every advisory of its package whose range covers that version
// and of no other, as GitHub raises them: lodash at 4.17.10 in a web app's package.json, all
// six of its advisories, with Dependabot's pull request for them failing, and at 4.17.17 in
// a tools folder's package.json, as a development dependency, the three that still cover
// it, a monorepo's two manifests of one package; a Python package at 1.0 in two requirements
// files, patched in a version SemVer can't read (1.0.post1); a Go module at v1.2.0 in the
// root go.mod, its three advisories, and at v1.3.2 in a tools module's, the one that covers
// that; a Maven package in two pom.xml files; an npm package no version fixes yet; and two
// code scanning rules found at many places across several files. The advisories are the
// same in every block, as one advisory is raised across an account. A block is on two of
// the fleet's repositories, lodash, the Python package, and the cross-site scripting on the
// first, the rest on the second, or on its one repository when the fleet has only one.

const (
	// fleetUnitsFrom is the fewest alerts a fleet holds blocks of fix units at, and
	// fleetUnitsEvery how many of its alerts each block stands for beyond the first. A
	// block takes the place of len(fleetUnits()) of the fleet's Dependabot alerts and
	// len(fleetFinds()) of its code scanning alerts, which a fleet of fleetUnitsFrom alerts
	// holds several times over.
	fleetUnitsFrom  = 100
	fleetUnitsEvery = 500
)

// fleetUnitBlocks is how many blocks of fix units a fleet of size f holds: none below
// fleetUnitsFrom alerts, else one for every fleetUnitsEvery, at least one, and no more than
// its repositories hold two at a time, or one on a fleet of a single repository.
func fleetUnitBlocks(f fleetSize) int {
	if f.alerts < fleetUnitsFrom {
		return 0
	}

	return min(max(f.alerts/fleetUnitsEvery, 1), max(f.repos/2, 1))
}

// blockRepo is the fleet's repository of size f the block numbered block puts an alert on:
// its first, 2×block, or its second, the one after, which is the first on a fleet of one
// repository.
func blockRepo(f fleetSize, block int, second bool) int {
	if second && f.repos > 1 {
		return 2*block + 1
	}

	return 2 * block
}

// unitPackage is a package a block's manifests require: its advisories, and each manifest
// that requires it.
type unitPackage struct {
	advisories []fleetAdvisory
	manifests  []unitManifest
}

// unitManifest is a manifest of a block that requires a package: its path, the version it
// resolves and what it requires, whether the package is a development dependency there,
// whether Dependabot's pull request for it is open, and which of the block's two
// repositories holds it.
type unitManifest struct {
	path, version, requires string
	dev, pull, second       bool
}

// fleetUnit is one Dependabot alert of a block: an advisory, and the manifest whose
// version it covers.
type fleetUnit struct {
	adv fleetAdvisory
	at  unitManifest
}

// unitGHSA is the ID of a block's advisory n, in GitHub's form, tagged with the package's
// short name.
func unitGHSA(n int, tag string) string {
	return fmt.Sprintf("GHSA-unit-%04d-%s", n, tag)
}

// unitPackages are the packages a block's manifests require.
func unitPackages() []unitPackage {
	return []unitPackage{
		{
			advisories: lodashAdvisories(),
			manifests: []unitManifest{
				{path: "web/package.json", version: "4.17.10", requires: "^4.17.10", pull: true},
				{path: "tools/package.json", version: "4.17.17", requires: "^4.17.17", dev: true},
			},
		},
		{
			advisories: []fleetAdvisory{{
				ghsa: unitGHSA(7, "pyml"), severity: "HIGH", pkg: "example-yamlkit", ecosystem: "PIP",
				summary: "Loading untrusted YAML runs code in example-yamlkit", vulnerable: "< 1.0.post1", patched: "1.0.post1",
			}},
			manifests: []unitManifest{
				{path: "requirements.txt", version: "1.0", requires: "== 1.0"},
				{path: "services/worker/requirements.txt", version: "1.0", requires: "== 1.0"},
			},
		},
		{
			advisories: rpcxAdvisories(),
			manifests: []unitManifest{
				{path: "go.mod", version: "1.2.0", requires: "= 1.2.0", second: true},
				{path: "tools/go.mod", version: "1.3.2", requires: "= 1.3.2", second: true},
			},
		},
		{
			advisories: []fleetAdvisory{{
				ghsa: unitGHSA(11, "xmlk"), severity: "HIGH", pkg: "com.example:xmlkit", ecosystem: "MAVEN",
				summary: "XML external entities are expanded by com.example:xmlkit", vulnerable: "< 2.9.1", patched: "2.9.1",
			}},
			manifests: []unitManifest{
				{path: "pom.xml", version: "2.9.0", requires: "= 2.9.0", second: true},
				{path: "server/pom.xml", version: "2.9.0", requires: "= 2.9.0", second: true},
			},
		},
		{
			advisories: []fleetAdvisory{{
				ghsa: unitGHSA(12, "lpad"), severity: "MODERATE", pkg: "example-leftpad", ecosystem: "NPM",
				summary: "Uncontrolled recursion in example-leftpad, which no release fixes yet", vulnerable: "<= 2.3.0",
			}},
			manifests: []unitManifest{{path: "package-lock.json", version: "2.3.0", requires: "^2.3.0", second: true}},
		},
	}
}

// lodashAdvisories are lodash's six advisories, each with the first version it is fixed in.
func lodashAdvisories() []fleetAdvisory {
	advisories := []struct{ severity, patched, summary string }{
		{"CRITICAL", "4.17.11", "Prototype pollution in lodash's merge"},
		{"HIGH", "4.17.21", "Command injection through lodash's template"},
		{"HIGH", "4.17.16", "Prototype pollution in lodash's zipObjectDeep"},
		{"MODERATE", "4.17.21", "Regular expression denial of service in lodash's trim"},
		{"MODERATE", "4.17.12", "Prototype pollution in lodash's defaultsDeep"},
		{"LOW", "4.17.19", "Denial of service through lodash's toNumber"},
	}
	out := make([]fleetAdvisory, 0, len(advisories))

	for n, a := range advisories {
		out = append(out, fleetAdvisory{
			ghsa: unitGHSA(n+1, "lods"), severity: a.severity, pkg: "lodash", ecosystem: "NPM", summary: a.summary,
			vulnerable: "< " + a.patched, patched: a.patched,
		})
	}

	return out
}

// rpcxAdvisories are a Go module's three advisories.
func rpcxAdvisories() []fleetAdvisory {
	advisories := []struct{ severity, vulnerable, patched, summary string }{
		{"HIGH", "< 1.2.3", "1.2.3", "Denial of service through oversized frames in github.com/example/rpcx"},
		{"MODERATE", "< 1.3.0", "1.3.0", "Headers leak across redirects in github.com/example/rpcx"},
		{"LOW", ">= 1.1.0, < 1.4.1", "1.4.1", "A malformed request panics the server of github.com/example/rpcx"},
	}
	out := make([]fleetAdvisory, 0, len(advisories))

	for n, a := range advisories {
		out = append(out, fleetAdvisory{
			ghsa: unitGHSA(8+n, "rpcx"), severity: a.severity, pkg: "github.com/example/rpcx", ecosystem: "GO",
			summary: a.summary, vulnerable: a.vulnerable, patched: a.patched,
		})
	}

	return out
}

// fleetUnits are a block's Dependabot alerts: for each manifest of each of its packages,
// one for every advisory of the package whose range covers the manifest's version.
func fleetUnits() []fleetUnit {
	out := []fleetUnit{}

	for _, p := range unitPackages() {
		for _, m := range p.manifests {
			for _, adv := range p.advisories {
				if coversVersion(adv.vulnerable, m.version) {
					out = append(out, fleetUnit{adv: adv, at: m})
				}
			}
		}
	}

	return out
}

// sampleVersion is a version as the samples write one: its release's numbers, and its
// post-release's number, -1 for none, so 1.0 < 1.0.post1 < 1.0.1, as Python orders them.
type sampleVersion struct {
	release []int
	post    int
}

// parseSampleVersion reads a version as the samples write one (1.2.3, v1.2.3, 1.0,
// 1.0.post1); ok is false for anything else.
func parseSampleVersion(raw string) (v sampleVersion, ok bool) {
	release, post, hasPost := strings.Cut(strings.TrimPrefix(raw, "v"), ".post")
	v.post = -1

	for part := range strings.SplitSeq(release, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return sampleVersion{}, false
		}

		v.release = append(v.release, n)
	}

	if hasPost {
		n, err := strconv.Atoi(post)
		if err != nil {
			return sampleVersion{}, false
		}

		v.post = n
	}

	return v, true
}

// compareSampleVersions compares a and b, their releases first, a missing number taken
// for 0, then their post-releases.
func compareSampleVersions(a, b sampleVersion) int {
	for i := range max(len(a.release), len(b.release)) {
		if c := cmp.Compare(numberAt(a.release, i), numberAt(b.release, i)); c != 0 {
			return c
		}
	}

	return cmp.Compare(a.post, b.post)
}

// numberAt is numbers' i-th, or 0 past its end.
func numberAt(numbers []int, i int) int {
	if i < len(numbers) {
		return numbers[i]
	}

	return 0
}

// coversVersion reports whether rng, a range as the samples write one (< 1.2.3,
// <= 2.3.0, >= 1.1.0, < 1.4.1), covers version: every comparison of it holds. A range or a
// version it can't read covers nothing.
func coversVersion(rng, version string) bool {
	v, ok := parseSampleVersion(version)
	if !ok {
		return false
	}

	for term := range strings.SplitSeq(rng, ",") {
		op, bound, _ := strings.Cut(strings.TrimSpace(term), " ")

		b, okBound := parseSampleVersion(bound)
		if !okBound || !holds(op, compareSampleVersions(v, b)) {
			return false
		}
	}

	return true
}

// holds reports whether a version that compares with a bound as c meets the bound under
// op.
func holds(op string, c int) bool {
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	case "=", "==":
		return c == 0
	default:
		return false
	}
}

// fleetFind is one code scanning alert of a block: its rule, where, and which of the
// block's two repositories it is on.
type fleetFind struct {
	rule   fleetRule
	path   string
	line   int
	second bool
}

// fleetFinds are a block's code scanning alerts: cross-site scripting at eight places in
// four files of the first repository, and SQL injection at five in three of the second.
func fleetFinds() []fleetFind {
	rules := fleetRules()
	sql, xss := rules[0], rules[1]
	places := []fleetFind{
		{path: "web/src/render.ts", line: 12},
		{path: "web/src/render.ts", line: 48},
		{path: "web/src/search.ts", line: 21},
		{path: "web/src/search.ts", line: 77},
		{path: "web/src/profile.tsx", line: 9},
		{path: "web/src/profile.tsx", line: 133},
		{path: "web/src/admin/table.tsx", line: 40},
		{path: "web/src/admin/table.tsx", line: 41},
		{path: "internal/store/query.go", line: 31, second: true},
		{path: "internal/store/query.go", line: 87, second: true},
		{path: "internal/store/report.go", line: 14, second: true},
		{path: "internal/store/report.go", line: 52, second: true},
		{path: "cmd/admin/export.go", line: 66, second: true},
	}

	for n := range places {
		places[n].rule = xss
		if places[n].second {
			places[n].rule = sql
		}
	}

	return places
}

// addFleetUnits adds the fleet's block of fix units numbered block, units and finds its
// Dependabot and code scanning alerts: the Go module's go.mod files requiring it on a
// clone, and Dependabot's pull request for the web app's lodash in the inbox.
func (s *sampleSet) addFleetUnits(f *fleet, block int, units []fleetUnit, finds []fleetFind) {
	web := blockRepo(f.size, block, false)
	pull := github.AlertPull{
		Number: f.next("pulls", web, fleetPullBase), State: github.StateOpen, Checks: "FAILURE",
		HeadRef: "dependabot/npm_and_yarn/web/lodash-4.17.21",
	}

	for n, u := range units {
		i := blockRepo(f.size, block, u.at.second)
		f.dependabot[i] = append(f.dependabot[i], s.unitAlert(f, i, raisedAgo(block*53+n*97), u, pull))

		if u.adv.ecosystem == "GO" && fleetCloned(i) {
			f.requireIn(i, u.at.path, u.adv.pkg, "v"+u.at.version)
		}
	}

	r := fleetRepo(web)
	s.pulls = append(s.pulls, secalerts.InboxPull{
		Repo: r, Number: pull.Number, Title: "Bump lodash from 4.17.10 to 4.17.21 in /web",
		URL: "https://github.com/" + r.String() + "/pull/" + strconv.Itoa(pull.Number), Branch: pull.HeadRef,
		Checks: pull.Checks, Review: reviewRequired,
	})

	for n, find := range finds {
		i := blockRepo(f.size, block, find.second)
		r := fleetRepo(i)

		s.addCodeAlert(r, s.rule(r, f.next("code", i, fleetCodeBase), raisedAgo(block*31+n*113), find.rule.id,
			find.rule.name, find.rule.severity, find.path, find.line, find.rule.message))
	}
}

// unitAlert is u's alert on the fleet's repository i, raised d ago, with pull, Dependabot's
// pull request for its manifest, when its manifest has one.
func (s *sampleSet) unitAlert(f *fleet, i int, d time.Duration, u fleetUnit, pull github.AlertPull) github.DependabotAlert {
	alert := s.advisory(fleetRepo(i), f.next("dependabot", i, fleetDependabotBase), d, u.adv.ghsa, u.adv.severity,
		u.adv.pkg, u.adv.ecosystem, u.adv.summary, u.adv.vulnerable, u.adv.patched, u.at.requires)
	alert.ManifestPath = u.at.path

	if u.at.dev {
		alert.Scope = "DEVELOPMENT"
	}

	if u.at.pull {
		alert.DependabotPull = &pull
	}

	return alert
}
