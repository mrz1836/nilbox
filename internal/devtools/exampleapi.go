package devtools

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
)

// The curated set's acme-org/example-api: a repository with more fixes than one session
// should take, so a build from source shows a repository's card and its Fix dialog at their
// largest (the warning above ten fixes, Take the 10 worst, passes) on any size of samples.
// Its 112 open alerts are the ones the tab's design is drawn on, and the shape of the tests'
// fixture of the same name (secalertstest.ExampleAPIAlerts): 78 Dependabot alerts in 17
// bumps, lodash's six advisories in two manifests among them; 33 code scanning alerts of six
// rules; and a leaked generic API key, fixed alone, so 24 fixes clear them and a batch may
// take 23. Its Go modules are ones no other sample clone requires, so their advisories'
// blast radius raises no row elsewhere. Its clone has no Go requirements read, so the blast
// radius raises none on it either.

// exampleAPIRepo is acme-org/example-api.
func exampleAPIRepo() repo.Name {
	return repo.Name{Owner: sampleOrg, Repo: "example-api"}
}

// exampleAPIOpen is how many alerts example-api holds open.
const exampleAPIOpen = 112

// The words of example-api's ecosystems and manifests.
const (
	apiNPM     = "NPM"
	apiGo      = "GO"
	apiWeb     = "web/package.json"
	apiTools   = "tools/package.json"
	apiGoMod   = "go.mod"
	apiLodash  = "lodash"
	apiMedium  = "medium"
	apiPerDays = 3
)

// apiDep is one of example-api's Dependabot fixes: the package of eco in manifest, required
// at from, patched in to, one advisory per letter of sevs (c, h, m, l), on a development
// dependency when dev, the first raised age days before the samples go in and each next
// apiPerDays days later, a day before at the latest.
type apiDep struct {
	eco, pkg, manifest, from, to, sevs string
	dev                                bool
	age                                int
}

// apiRule is one of example-api's code scanning fixes: CodeQL's rule, named name, of sev, at
// each line of each file, raised age days before the samples go in.
type apiRule struct {
	rule, name, sev string
	places          map[string][]int
	age             int
}

// exampleAPIDeps are example-api's 17 Dependabot fixes, 78 alerts: lodash is in two
// manifests, with the same six advisories in each.
func exampleAPIDeps() []apiDep {
	return []apiDep{
		{eco: apiNPM, pkg: apiLodash, manifest: apiWeb, from: "4.17.15", to: "4.17.21", sevs: "hhmmmm", age: 32},
		{eco: apiNPM, pkg: "axios", manifest: apiWeb, from: "1.6.0", to: "1.7.4", sevs: "mmmm", age: 21},
		{eco: apiNPM, pkg: "vite", manifest: apiWeb, from: "5.0.10", to: "5.4.12", sevs: "mmmmmml", dev: true, age: 18},
		{eco: apiNPM, pkg: "express", manifest: apiWeb, from: "4.18.2", to: "4.20.0", sevs: "mmml", age: 26},
		{eco: apiNPM, pkg: "path-to-regexp", manifest: apiWeb, from: "0.1.7", to: "0.1.12", sevs: "mmm", age: 24},
		{eco: apiNPM, pkg: "undici", manifest: apiWeb, from: "5.26.3", to: "5.28.5", sevs: "mmmml", age: 15},
		{eco: apiNPM, pkg: "follow-redirects", manifest: apiWeb, from: "1.15.2", to: "1.15.6", sevs: "mml", age: 29},
		{eco: apiNPM, pkg: "braces", manifest: apiWeb, from: "3.0.2", to: "3.0.3", sevs: "m", dev: true, age: 12},
		{eco: apiNPM, pkg: "ws", manifest: apiWeb, from: "8.13.0", to: "8.17.1", sevs: "mm", age: 9},
		{eco: apiNPM, pkg: apiLodash, manifest: apiTools, from: "4.17.19", to: "4.17.21", sevs: "hhmmmm", dev: true, age: 32},
		{eco: apiNPM, pkg: "@babel/traverse", manifest: apiTools, from: "7.22.5", to: "7.23.2", sevs: "c", dev: true, age: 30},
		{eco: apiNPM, pkg: "webpack-dev-server", manifest: apiTools, from: "4.15.1", to: "5.2.1", sevs: "mm", dev: true, age: 7},
		{eco: apiGo, pkg: "golang.org/x/text", manifest: apiGoMod, from: "v0.14.0", to: "0.21.0", sevs: "hmmmml", age: 19},
		{eco: apiGo, pkg: "golang.org/x/crypto", manifest: apiGoMod, from: "v0.22.0", to: "0.31.0", sevs: "chhm", age: 14},
		{eco: apiGo, pkg: "github.com/docker/docker", manifest: apiGoMod, from: "v24.0.7", to: "26.1.5", sevs: "mmmmmmlll", age: 27},
		{eco: apiGo, pkg: "github.com/golang-jwt/jwt/v4", manifest: apiGoMod, from: "v4.5.0", to: "4.5.2", sevs: "mmm", age: 11},
		{eco: apiGo, pkg: "github.com/go-git/go-git/v5", manifest: apiGoMod, from: "v5.11.0", to: "5.13.0", sevs: "chhhmmmmmmll", age: 22},
	}
}

// exampleAPIRules are example-api's six code scanning fixes, 33 alerts.
func exampleAPIRules() []apiRule {
	return []apiRule{
		{rule: "go/sql-injection", name: "Database query built from user-controlled sources", sev: "high", age: 20, places: map[string][]int{
			"internal/store/query.go": {88, 102, 140, 177}, "internal/store/report.go": {41, 66},
			"internal/api/search.go": {53, 91, 130}, "internal/api/export.go": {22, 48}, "internal/admin/users.go": {77, 115},
			"cmd/migrate/main.go": {64},
		}},
		{rule: "go/path-injection", name: "Uncontrolled data used in path expression", sev: apiMedium, age: 20, places: map[string][]int{
			"internal/files/serve.go": {33, 58, 71}, "internal/files/upload.go": {40, 96}, "internal/api/assets.go": {27},
		}},
		{rule: "go/clear-text-logging", name: "Clear-text logging of sensitive information", sev: apiMedium, age: 16, places: map[string][]int{
			"internal/auth/session.go": {112, 140}, "internal/auth/token.go": {61, 88},
		}},
		{rule: "go/incorrect-integer-conversion", name: "Incorrect conversion between integer types", sev: apiMedium, age: 13, places: map[string][]int{
			"internal/api/paging.go": {19, 44}, "internal/store/ids.go": {31},
		}},
		{rule: "js/xss-through-dom", name: "DOM text reinterpreted as HTML", sev: apiMedium, age: 10, places: map[string][]int{
			"web/src/components/Preview.tsx": {48, 73}, "web/src/lib/markdown.ts": {22, 57},
		}},
		{rule: "js/incomplete-sanitization", name: "Incomplete string escaping or encoding", sev: apiMedium, age: 8, places: map[string][]int{
			"web/src/lib/csv.ts": {14, 39},
		}},
	}
}

// addExampleAPI adds example-api, cloned: its Dependabot alerts numbered from 1 in the order
// of its fixes, the advisories of one package the same in every manifest; its code scanning
// alerts numbered from 101, each rule's places in their files' order; and its leaked generic
// API key, number 201, on the generic secrets' list.
func (s *sampleSet) addExampleAPI() {
	r := exampleAPIRepo()
	s.clones = append(s.clones, r)

	s.listDependabot(r, s.exampleAPIDependabot(r)...)
	s.code[r.Key()] = sampleList[github.CodeScanningAlert]{alerts: s.exampleAPICode(r)}
	s.secrets[r.Key()] = sampleList[github.SecretScanningAlert]{alerts: []github.SecretScanningAlert{}}
	s.generic[r.Key()] = sampleList[github.SecretScanningAlert]{alerts: []github.SecretScanningAlert{
		s.secret(r, 201, 48*time.Hour, "generic_api_key", "Generic API key", "deploy/staging.env", 4, "active"),
	}}
}

// exampleAPIDependabot are example-api's 78 Dependabot alerts on r.
func (s *sampleSet) exampleAPIDependabot(r repo.Name) []github.DependabotAlert {
	var out []github.DependabotAlert

	ghsaOf := map[string]int{}

	for _, d := range exampleAPIDeps() {
		if _, ok := ghsaOf[d.pkg]; !ok {
			ghsaOf[d.pkg] = len(ghsaOf) + 1
		}

		for j, sev := range d.sevs {
			ghsa := fmt.Sprintf("GHSA-x%03d-a%03d-api0", ghsaOf[d.pkg], j)
			raised := time.Duration(max(1, d.age-apiPerDays*j)) * 24 * time.Hour
			alert := s.advisory(r, len(out)+1, raised, ghsa, apiSeverity(sev), d.pkg, d.eco,
				"A flaw in "+d.pkg, "< "+d.to, d.to, "= "+d.from)
			alert.ManifestPath = d.manifest

			if d.dev {
				alert.Scope = "DEVELOPMENT"
			}

			out = append(out, alert)
		}
	}

	return out
}

// exampleAPICode are example-api's 33 code scanning alerts on r.
func (s *sampleSet) exampleAPICode(r repo.Name) []github.CodeScanningAlert {
	var out []github.CodeScanningAlert

	for _, c := range exampleAPIRules() {
		for _, file := range slices.Sorted(maps.Keys(c.places)) {
			for _, line := range c.places[file] {
				out = append(out, s.rule(r, 101+len(out), time.Duration(c.age)*24*time.Hour, c.rule, c.name, c.sev,
					file, line, "Found by "+c.rule+"."))
			}
		}
	}

	return out
}

// apiSeverity is GraphQL's word for a severity's letter.
func apiSeverity(letter rune) string {
	switch letter {
	case 'c':
		return "CRITICAL"
	case 'h':
		return "HIGH"
	case 'l':
		return "LOW"
	default:
		return "MODERATE"
	}
}
