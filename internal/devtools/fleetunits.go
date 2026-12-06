package devtools

import (
	"fmt"
	"strconv"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

// The fleet's fix units: beside its advisories, each raised once on a repository, blocks of
// alerts shaped as a repository's fixes are, so the tab's grouping of a repository's alerts
// into the fixes that clear them (a package in one manifest, a rule) has something to
// group. Each block holds, on two of the fleet's repositories: a package with six advisories
// in a web app's package.json, with Dependabot's pull request for them failing, and three of
// them again in a tools folder's package.json as a development dependency, a monorepo's two
// manifests of one package; a Python package in two requirements files, its patched version
// one SemVer can't read (1.0.post1); a Go module with three advisories in the root go.mod
// and one in a tools module's; a Maven package in two pom.xml files; an npm package no
// version fixes yet; and two code scanning rules found at many places across several files.
// The advisories are the same in every block, as one advisory is raised across an account.

const (
	// fleetUnitsFrom is the fewest alerts a fleet holds blocks of fix units at, and
	// fleetUnitsEvery how many of its alerts each block stands for beyond the first.
	fleetUnitsFrom  = 100
	fleetUnitsEvery = 500

	// unitDependabot and unitCode are how many Dependabot and code scanning alerts a block
	// holds, which the fleet's own count of each gives up.
	unitDependabot = 18
	unitCode       = 13
)

// fleetUnitBlocks is how many blocks of fix units a fleet of size f holds: none below
// fleetUnitsFrom alerts, else one for every fleetUnitsEvery, at least one, as many as its
// repositories hold two at a time.
func fleetUnitBlocks(f fleetSize) int {
	if f.alerts < fleetUnitsFrom {
		return 0
	}

	return min(max(f.alerts/fleetUnitsEvery, 1), f.repos/2)
}

// fleetUnit is one Dependabot alert of a block: its advisory, the manifest that requires
// the package, whether it is a development dependency there, whether Dependabot's pull
// request for the manifest is open on it, and which of the block's two repositories it is
// on.
type fleetUnit struct {
	adv      fleetAdvisory
	manifest string
	dev      bool
	pull     bool
	second   bool
}

// unitGHSA is the ID of a block's advisory n, in GitHub's form, tagged with the package's
// short name.
func unitGHSA(n int, tag string) string {
	return fmt.Sprintf("GHSA-unit-%04d-%s", n, tag)
}

// lodashAdvisories are lodash's six advisories, each with the first version it is fixed in,
// all covering the 4.17.10 a package.json requires.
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
			vulnerable: "< " + a.patched, patched: a.patched, requires: "^4.17.10", from: "4.17.10",
		})
	}

	return out
}

// rpcxAdvisories are a Go module's three advisories, all covering the v1.2.0 its go.mod
// files require.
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
			summary: a.summary, vulnerable: a.vulnerable, patched: a.patched, requires: "= 1.2.0", from: "1.2.0",
			goVersion: "v1.2.0",
		})
	}

	return out
}

// fleetUnits are a block's Dependabot alerts, in order.
func fleetUnits() []fleetUnit {
	lodash, rpcx := lodashAdvisories(), rpcxAdvisories()
	out := make([]fleetUnit, 0, unitDependabot)

	for _, adv := range lodash {
		out = append(out, fleetUnit{adv: adv, manifest: "web/package.json", pull: true})
	}

	for _, n := range []int{0, 2, 4} {
		out = append(out, fleetUnit{adv: lodash[n], manifest: "tools/package.json", dev: true})
	}

	yamlkit := fleetAdvisory{
		ghsa: unitGHSA(7, "pyml"), severity: "HIGH", pkg: "example-yamlkit", ecosystem: "PIP",
		summary: "Loading untrusted YAML runs code in example-yamlkit", vulnerable: "< 1.0.post1", patched: "1.0.post1",
		requires: "== 1.0", from: "1.0",
	}
	out = append(out,
		fleetUnit{adv: yamlkit, manifest: "requirements.txt"},
		fleetUnit{adv: yamlkit, manifest: "services/worker/requirements.txt"},
	)

	for _, adv := range rpcx {
		out = append(out, fleetUnit{adv: adv, manifest: "go.mod", second: true})
	}

	xmlkit := fleetAdvisory{
		ghsa: unitGHSA(11, "xmlk"), severity: "HIGH", pkg: "com.example:xmlkit", ecosystem: "MAVEN",
		summary: "XML external entities are expanded by com.example:xmlkit", vulnerable: "< 2.9.1", patched: "2.9.1",
		requires: "= 2.9.0", from: "2.9.0",
	}
	leftpad := fleetAdvisory{
		ghsa: unitGHSA(12, "lpad"), severity: "MODERATE", pkg: "example-leftpad", ecosystem: "NPM",
		summary: "Uncontrolled recursion in example-leftpad, which no release fixes yet", vulnerable: "<= 2.3.0",
		requires: "^2.3.0", from: "2.3.0",
	}

	return append(out,
		fleetUnit{adv: rpcx[0], manifest: "tools/go.mod", second: true},
		fleetUnit{adv: xmlkit, manifest: "pom.xml", second: true},
		fleetUnit{adv: xmlkit, manifest: "server/pom.xml", second: true},
		fleetUnit{adv: leftpad, manifest: "package-lock.json", second: true},
	)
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
	out := make([]fleetFind, 0, unitCode)

	for _, at := range []struct {
		path string
		line int
	}{
		{"web/src/render.ts", 12},
		{"web/src/render.ts", 48},
		{"web/src/search.ts", 21},
		{"web/src/search.ts", 77},
		{"web/src/profile.tsx", 9},
		{"web/src/profile.tsx", 133},
		{"web/src/admin/table.tsx", 40},
		{"web/src/admin/table.tsx", 41},
	} {
		out = append(out, fleetFind{rule: xss, path: at.path, line: at.line})
	}

	for _, at := range []struct {
		path string
		line int
	}{
		{"internal/store/query.go", 31},
		{"internal/store/query.go", 87},
		{"internal/store/report.go", 14},
		{"internal/store/report.go", 52},
		{"cmd/admin/export.go", 66},
	} {
		out = append(out, fleetFind{rule: sql, path: at.path, line: at.line, second: true})
	}

	return out
}

// blockRepo is the fleet's repository the block numbered block puts an alert on: its
// first, 2×block, or its second, the one after.
func blockRepo(block int, second bool) int {
	if second {
		return 2*block + 1
	}

	return 2 * block
}

// addFleetUnits adds the fleet's block of fix units numbered block: the Go module's go.mod
// files requiring it on a clone, and Dependabot's pull request for the web app's lodash in
// the inbox.
func (s *sampleSet) addFleetUnits(f *fleet, block int) {
	web := blockRepo(block, false)
	pull := github.AlertPull{
		Number: f.next("pulls", web, fleetPullBase), State: github.StateOpen, Checks: "FAILURE",
		HeadRef: "dependabot/npm_and_yarn/web/lodash-4.17.21",
	}

	for n, u := range fleetUnits() {
		i := blockRepo(block, u.second)
		f.dependabot[i] = append(f.dependabot[i], s.unitAlert(f, i, raisedAgo(block*53+n*97), u, pull))

		if u.adv.ecosystem == "GO" && fleetCloned(i) {
			f.requireIn(i, u.manifest, u.adv.pkg, u.adv.goVersion)
		}
	}

	r := fleetRepo(web)
	s.pulls = append(s.pulls, secalerts.InboxPull{
		Repo: r, Number: pull.Number, Title: "Bump lodash from 4.17.10 to 4.17.21 in /web",
		URL: "https://github.com/" + r.String() + "/pull/" + strconv.Itoa(pull.Number), Branch: pull.HeadRef,
		Checks: pull.Checks, Review: reviewRequired,
	})

	for n, find := range fleetFinds() {
		i := blockRepo(block, find.second)
		r := fleetRepo(i)

		s.addCodeAlert(r, s.rule(r, f.next("code", i, fleetCodeBase), raisedAgo(block*31+n*113), find.rule.id,
			find.rule.name, find.rule.severity, find.path, find.line, find.rule.message))
	}
}

// unitAlert is u's alert on the fleet's repository i, raised d ago, with pull, Dependabot's
// pull request for its manifest, when u has one.
func (s *sampleSet) unitAlert(f *fleet, i int, d time.Duration, u fleetUnit, pull github.AlertPull) github.DependabotAlert {
	alert := s.advisory(fleetRepo(i), f.next("dependabot", i, fleetDependabotBase), d, u.adv.ghsa, u.adv.severity,
		u.adv.pkg, u.adv.ecosystem, u.adv.summary, u.adv.vulnerable, u.adv.patched, u.adv.requires)
	alert.ManifestPath = u.manifest

	if u.dev {
		alert.Scope = "DEVELOPMENT"
	}

	if u.pull {
		alert.DependabotPull = &pull
	}

	return alert
}
