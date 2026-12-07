// Package secalertstest holds the Security tab's shared test fixtures: the redesign's
// acme-org/example-api, whose 112 open alerts 24 fix units clear, a repository of as many
// bumps as a batch takes, each at its longest, and a fake GitHub that lists them. Only tests
// import it.
package secalertstest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
)

// Alerts are one repository's open alerts as GitHub lists them.
type Alerts struct {
	Dependabot   []github.DependabotAlert
	CodeScanning []github.CodeScanningAlert
	Secrets      []github.SecretScanningAlert
}

// ExampleAPI is acme-org/example-api, the repository of the 112 alerts.
func ExampleAPI() repo.Name {
	return repo.Name{Owner: "acme-org", Repo: "example-api"}
}

// The mockup's units of example-api, each a package's advisories in one manifest, a rule's
// places, or the leaked secret.
type (
	// depSpec is a Dependabot unit: the package of eco in manifest, required at from,
	// patched in to, one advisory per letter of sevs (c, h, m, l), on a development
	// dependency when dev, the first raised age days before the sweep and each next three
	// days later, a day before it at the latest.
	depSpec struct {
		eco, pkg, manifest, from, to, sevs string
		dev                                bool
		age                                int
	}

	// codeSpec is a code scanning unit: CodeQL's rule, named name, of sev, at each line of
	// each file, raised age days before the sweep.
	codeSpec struct {
		rule, name, sev string
		places          map[string][]int
		age             int
	}
)

// The words of the fixture's ecosystems, manifests, and secret.
const (
	npm     = "NPM"
	golang  = "GO"
	web     = "web/package.json"
	tools   = "tools/package.json"
	goMod   = "go.mod"
	lodash  = "lodash"
	netPkg  = "golang.org/x/net"
	medium  = "medium"
	codeQL  = "CodeQL"
	apiPage = "https://github.com/acme-org/example-api/security/"

	// genericKind is the type GitHub names a leaked generic API key by.
	genericKind = "generic_api_key"
)

// exampleAPIDeps are example-api's Dependabot units: 78 alerts in 17 bumps. lodash is in two
// manifests, with the same six advisories in each.
func exampleAPIDeps() []depSpec {
	return []depSpec{
		{eco: npm, pkg: lodash, manifest: web, from: "4.17.15", to: "4.17.21", sevs: "hhmmmm", age: 32},
		{eco: npm, pkg: "axios", manifest: web, from: "1.6.0", to: "1.7.4", sevs: "mmmm", age: 21},
		{eco: npm, pkg: "vite", manifest: web, from: "5.0.10", to: "5.4.12", sevs: "mmmmmml", dev: true, age: 18},
		{eco: npm, pkg: "express", manifest: web, from: "4.18.2", to: "4.20.0", sevs: "mmml", age: 26},
		{eco: npm, pkg: "path-to-regexp", manifest: web, from: "0.1.7", to: "0.1.12", sevs: "mmm", age: 24},
		{eco: npm, pkg: "undici", manifest: web, from: "5.26.3", to: "5.28.5", sevs: "mmmml", age: 15},
		{eco: npm, pkg: "follow-redirects", manifest: web, from: "1.15.2", to: "1.15.6", sevs: "mml", age: 29},
		{eco: npm, pkg: "braces", manifest: web, from: "3.0.2", to: "3.0.3", sevs: "m", dev: true, age: 12},
		{eco: npm, pkg: "ws", manifest: web, from: "8.13.0", to: "8.17.1", sevs: "mm", age: 9},
		{eco: npm, pkg: lodash, manifest: tools, from: "4.17.19", to: "4.17.21", sevs: "hhmmmm", dev: true, age: 32},
		{eco: npm, pkg: "@babel/traverse", manifest: tools, from: "7.22.5", to: "7.23.2", sevs: "c", dev: true, age: 30},
		{eco: npm, pkg: "webpack-dev-server", manifest: tools, from: "4.15.1", to: "5.2.1", sevs: "mm", dev: true, age: 7},
		{eco: golang, pkg: netPkg, manifest: goMod, from: "v0.25.0", to: "0.33.0", sevs: "hmmmml", age: 19},
		{eco: golang, pkg: "golang.org/x/crypto", manifest: goMod, from: "v0.22.0", to: "0.31.0", sevs: "chhm", age: 14},
		{eco: golang, pkg: "github.com/docker/docker", manifest: goMod, from: "v24.0.7", to: "26.1.5", sevs: "mmmmmmlll", age: 27},
		{eco: golang, pkg: "github.com/golang-jwt/jwt/v4", manifest: goMod, from: "v4.5.0", to: "4.5.2", sevs: "mmm", age: 11},
		{eco: golang, pkg: "github.com/go-git/go-git/v5", manifest: goMod, from: "v5.11.0", to: "5.13.0", sevs: "chhhmmmmmmll", age: 22},
	}
}

// exampleAPICode are example-api's code scanning units: 33 alerts in 6 rules.
func exampleAPICode() []codeSpec {
	return []codeSpec{
		{rule: "go/sql-injection", name: "Database query built from user-controlled sources", sev: "high", age: 20, places: map[string][]int{
			"internal/store/query.go": {88, 102, 140, 177}, "internal/store/report.go": {41, 66},
			"internal/api/search.go": {53, 91, 130}, "internal/api/export.go": {22, 48}, "internal/admin/users.go": {77, 115},
			"cmd/migrate/main.go": {64},
		}},
		{rule: "go/path-injection", name: "Uncontrolled data used in path expression", sev: medium, age: 20, places: map[string][]int{
			"internal/files/serve.go": {33, 58, 71}, "internal/files/upload.go": {40, 96}, "internal/api/assets.go": {27},
		}},
		{rule: "go/clear-text-logging", name: "Clear-text logging of sensitive information", sev: medium, age: 16, places: map[string][]int{
			"internal/auth/session.go": {112, 140}, "internal/auth/token.go": {61, 88},
		}},
		{rule: "go/incorrect-integer-conversion", name: "Incorrect conversion between integer types", sev: medium, age: 13, places: map[string][]int{
			"internal/api/paging.go": {19, 44}, "internal/store/ids.go": {31},
		}},
		{rule: "js/xss-through-dom", name: "DOM text reinterpreted as HTML", sev: medium, age: 10, places: map[string][]int{
			"web/src/components/Preview.tsx": {48, 73}, "web/src/lib/markdown.ts": {22, 57},
		}},
		{rule: "js/incomplete-sanitization", name: "Incomplete string escaping or encoding", sev: medium, age: 8, places: map[string][]int{
			"web/src/lib/csv.ts": {14, 39},
		}},
	}
}

// graphQLSeverity is GraphQL's word for a severity's letter.
func graphQLSeverity(letter rune) string {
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

// ExampleAPIAlerts are example-api's 112 open alerts as GitHub lists them, raised before
// now: 78 Dependabot alerts numbered from 1 in the order of its units, the advisories of
// one package the same in every manifest; 33 code scanning alerts numbered from 101, each
// rule's places in their files' order; and a leaked generic API key, number 201.
func ExampleAPIAlerts(now time.Time) Alerts {
	return Alerts{
		Dependabot: exampleAPIDependabot(now), CodeScanning: exampleAPICodeScanning(now),
		Secrets: []github.SecretScanningAlert{{ //nolint:gosec // a fixture's alert of a secret it never holds, no credential
			Number: 201, State: "open", URL: apiPage + "secret-scanning/201", CreatedAt: now.Add(-48 * time.Hour),
			SecretType: genericKind, SecretTypeName: "Generic API key",
			Location: github.AlertLocation{Path: "deploy/staging.env", StartLine: 4, EndLine: 4}, Validity: "active",
		}},
	}
}

// exampleAPIDependabot are example-api's 78 Dependabot alerts, raised before now.
func exampleAPIDependabot(now time.Time) []github.DependabotAlert {
	var out []github.DependabotAlert

	ghsaOf := map[string]int{}

	for _, d := range exampleAPIDeps() {
		if _, ok := ghsaOf[d.pkg]; !ok {
			ghsaOf[d.pkg] = len(ghsaOf) + 1
		}

		scope := "RUNTIME"
		if d.dev {
			scope = "DEVELOPMENT"
		}

		for j, sev := range d.sevs {
			number := len(out) + 1
			out = append(out, github.DependabotAlert{
				Number: number, CreatedAt: now.Add(-time.Duration(max(1, d.age-3*j)) * 24 * time.Hour),
				URL:  fmt.Sprintf(apiPage+"dependabot/%d", number),
				GHSA: fmt.Sprintf("GHSA-p%03d-a%03d-xxxx", ghsaOf[d.pkg], j), Summary: "A flaw in " + d.pkg,
				Severity: graphQLSeverity(sev), Package: d.pkg, Ecosystem: d.eco, VulnerableRange: "< " + d.to,
				PatchedVersion: d.to, ManifestPath: d.manifest, Requirements: "= " + d.from, Scope: scope,
			})
		}
	}

	return out
}

// exampleAPICodeScanning are example-api's 33 code scanning alerts, raised before now.
func exampleAPICodeScanning(now time.Time) []github.CodeScanningAlert {
	var out []github.CodeScanningAlert

	for _, c := range exampleAPICode() {
		for _, file := range slices.Sorted(maps.Keys(c.places)) {
			for _, line := range c.places[file] {
				number := 101 + len(out)
				out = append(out, github.CodeScanningAlert{
					Number: number, State: "open", URL: fmt.Sprintf(apiPage+"code-scanning/%d", number),
					CreatedAt: now.Add(-time.Duration(c.age) * 24 * time.Hour), RuleID: c.rule, RuleName: c.name,
					SecuritySeverity: c.sev, Tool: codeQL, Location: github.AlertLocation{Path: file, StartLine: line, EndLine: line},
					Message: "Found by " + c.rule,
				})
			}
		}
	}

	return out
}

// LongBumps are n Dependabot alerts on r, raised before now, each a package of its own in a
// manifest of its own, so each is a fix unit, every name far longer than a checklist's line
// takes: n bumps at their longest, as a batch of the most units a session takes would be.
func LongBumps(r repo.Name, n int, now time.Time) Alerts {
	out := make([]github.DependabotAlert, 0, n)

	for i := range n {
		long := fmt.Sprintf("%s-%02d", strings.Repeat("an-exceedingly-long-name", 10), i)
		out = append(out, github.DependabotAlert{
			Number: i + 1, CreatedAt: now.Add(-time.Hour), URL: fmt.Sprintf("https://github.com/%s/security/dependabot/%d", r, i+1),
			GHSA: fmt.Sprintf("GHSA-l%03d-xxxx-xxxx", i), Summary: "A flaw", Severity: "CRITICAL",
			Package: "@acme-org/" + long, Ecosystem: npm, VulnerableRange: "< 10.0.0",
			PatchedVersion: "10.0.0-" + strings.Repeat("rc", 60), ManifestPath: "packages/" + long + "/package.json",
			Requirements: "= 1.0.0", Scope: "RUNTIME",
		})
	}

	return Alerts{Dependabot: out}
}

// GitHub is a fake of the Security tab's GitHub, in the process, that lists each
// repository's open alerts as it is given them, every list on and read whole, and no pull
// request. It is safe for concurrent use.
type GitHub struct {
	mu     sync.Mutex
	byRepo map[string]Alerts
}

// NewGitHub is a GitHub that lists byRepo's alerts, by repository key (repo.Name.Key).
func NewGitHub(byRepo map[string]Alerts) *GitHub {
	return &GitHub{byRepo: maps.Clone(byRepo)}
}

// SecurityAlerts lists each of repos' Dependabot alerts, read whole.
func (g *GitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, _ map[string][]string, _ map[string][]int,
) (map[string]github.RepoAlerts, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	out := map[string]github.RepoAlerts{}

	for _, r := range repos {
		alerts := slices.Clone(g.byRepo[r.Key()].Dependabot)
		out[r.Key()] = github.RepoAlerts{
			Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOn, Alerts: alerts, Open: len(alerts),
			FixPulls: map[string]github.AlertPull{}, Pulls: map[int]github.AlertPull{},
		}
	}

	return out, nil
}

// CodeScanningAlerts lists r's code scanning alerts.
func (g *GitHub) CodeScanningAlerts(_ context.Context, r repo.Name, _ string) (*github.AlertList[github.CodeScanningAlert], error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return &github.AlertList[github.CodeScanningAlert]{Alerts: slices.Clone(g.byRepo[r.Key()].CodeScanning)}, nil
}

// SecretScanningAlerts lists r's leaked secrets, the generic ones on a read naming their
// types and the rest on the default list's.
func (g *GitHub) SecretScanningAlerts(
	_ context.Context, r repo.Name, _ string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	out := []github.SecretScanningAlert{}

	for _, a := range g.byRepo[r.Key()].Secrets {
		if slices.Contains(github.GenericSecretTypes(), a.SecretType) == (len(types) > 0) {
			out = append(out, a)
		}
	}

	return &github.AlertList[github.SecretScanningAlert]{Alerts: out}, nil
}

// AdvisoryRanges knows no advisory's ranges.
func (g *GitHub) AdvisoryRanges(context.Context, []string) (map[string]github.AdvisoryRanges, error) {
	return map[string]github.AdvisoryRanges{}, nil
}
