package devtools

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

// The Security tab's sample alerts at scale: beyond the curated set (samples.go), a fleet of
// repositories whose alerts are made up from small pools, so the tab can be tried, measured,
// and profiled with hundreds or thousands of alerts (SampleSize). Seven in ten are
// Dependabot's, on advisories each raised on one to six repositories, some with
// Dependabot's pull request open (its checks running, failing, or passing) or merged, some
// Dependabot couldn't update, a few on development dependencies alone; two in ten are code
// scanning alerts of a dozen rules, so a few cards hold many rows; one in ten is a leaked
// secret, each a card of its own. The Go advisories reach clones with no alert of theirs,
// so their blast radius raises rows too, some on clones behind GitHub; a few advisories
// have a fix launched, with its session at work; and some of Dependabot's pull requests are
// in the inbox, so the related chips have pull requests to read. Beside them, blocks of fix
// units (fleetunits.go): a package with several advisories in one manifest, one package in
// two manifests of a repository, and rules found at many places across files. Every alert
// was raised within the last 60 days, and a history of alerts closed over the last 30
// (fleethistory.go) is played back as the samples go in, so a trend has its openings and its
// closings. Every repository, alert, pull request, fix, and session is worked out from its
// index, so one size always gives the same fleet, and every time is counted back from when
// the samples go in.

// curatedOpen is how many alerts the curated set holds open once swept twice.
const curatedOpen = CuratedSampleAlerts

// The fleet's alert numbers start past the curated set's, Dependabot's pull requests past
// them, and its fixes' pull requests past those, each kind counted per repository.
const (
	fleetDependabotBase = 100
	fleetCodeBase       = 200
	fleetSecretBase     = 300
	fleetPullBase       = 500
	fleetFixPullBase    = 900
)

// fleetRaisedHours is how many hours back the fleet's alerts were raised at most: 60 days.
const fleetRaisedHours = 60 * 24

// raisedAgo is how long before the samples go in the fleet's alert n of a kind was raised:
// an hour to 60 days, spread by n.
func raisedAgo(n int) time.Duration {
	return time.Duration(1+n%(fleetRaisedHours-1)) * time.Hour
}

// fleetSize is the size of the fleet a SampleSize asks for: its alerts, and the repositories
// they spread over.
type fleetSize struct {
	alerts, repos int
}

// fleetOf is the fleet beyond the curated set that size asks for: none when its alerts are
// the curated set's or fewer.
func fleetOf(size SampleSize) fleetSize {
	alerts := max(size.Alerts-curatedOpen, 0)
	if alerts == 0 {
		return fleetSize{}
	}

	repos := size.Repos
	if repos == 0 {
		repos = (alerts + alertsPerFleetRepo - 1) / alertsPerFleetRepo
	}

	return fleetSize{alerts: alerts, repos: repos}
}

// kinds splits the fleet's alerts by kind: seven in ten Dependabot's, two code scanning, and
// one a secret.
func (f fleetSize) kinds() (dependabot, code, secrets int) {
	for i := range f.alerts {
		switch i % 10 {
		case 7, 8:
			code++
		case 9:
			secrets++
		default:
			dependabot++
		}
	}

	return dependabot, code, secrets
}

// fleetWords and fleetParts name the fleet's repositories, a word and a part, numbered from
// their second round on.
func fleetWords() []string {
	return []string{
		"billing", "search", "ledger", "notify", "catalog", "ingest", "report", "media", "gateway", "profile",
		"invoice", "orders", "pricing", "routing", "storage", "metrics", "audit", "session", "basket", "shipping",
	}
}

func fleetParts() []string {
	return []string{"api", "web", "worker", "cli", "sdk", "jobs", "proxy", "ui", "sync", "admin"}
}

// fleetRepo is the fleet's repository i: acme-org's, but every fifth octo-user's. Its name
// is the fleet's alone, a word and a part joined by a hyphen, which no curated repository's
// has, and never repeats across owners, as a clone's folder is named by it alone.
func fleetRepo(i int) repo.Name {
	words, parts := fleetWords(), fleetParts()
	name := words[i%len(words)] + "-" + parts[(i/len(words))%len(parts)]

	if round := i / (len(words) * len(parts)); round > 0 {
		name += "-" + strconv.Itoa(round+1)
	}

	owner := sampleOrg
	if i%5 == 4 {
		owner = sampleUser
	}

	return repo.Name{Owner: owner, Repo: name}
}

// fleetCloned reports whether the fleet's repository i is cloned: all but every tenth, which
// is pinned without a clone.
func fleetCloned(i int) bool {
	return i%10 != 9
}

// fleetBehind reports whether the clone of the fleet's repository i is behind GitHub: one in
// six.
func fleetBehind(i int) bool {
	return i%6 == 3
}

// fleet is what addFleet builds up: each repository's Dependabot alerts, its root go.mod's
// requirements and its other go.mod files, and the next number of each kind of alert and
// pull request on it.
type fleet struct {
	size       fleetSize
	dependabot map[int][]github.DependabotAlert
	requires   map[int][]secalerts.GoRequirement
	modules    map[int][]secalerts.GoModule
	numbers    map[string]int
}

// next is the next number of kind on the fleet's repository i, counted from base.
func (f *fleet) next(kind string, i, base int) int {
	key := kind + "@" + strconv.Itoa(i)
	f.numbers[key]++

	return base + f.numbers[key]
}

// require has the fleet's repository i's clone require module at version, once.
func (f *fleet) require(i int, module, version string) {
	for _, r := range f.requires[i] {
		if r.Module == module {
			return
		}
	}

	f.requires[i] = append(f.requires[i], req(module, version))
}

// requireIn has the fleet's repository i's clone require module at version, once, in the
// go.mod at path: its root one, or another of its own.
func (f *fleet) requireIn(i int, path, module, version string) {
	if path == "go.mod" {
		f.require(i, module, version)

		return
	}

	at := slices.IndexFunc(f.modules[i], func(m secalerts.GoModule) bool { return m.Path == path })
	if at < 0 {
		f.modules[i] = append(f.modules[i], secalerts.GoModule{Path: path, Read: true})
		at = len(f.modules[i]) - 1
	}

	mod := &f.modules[i][at]
	if !slices.ContainsFunc(mod.Requires, func(r secalerts.GoRequirement) bool { return r.Module == module }) {
		mod.Requires = append(mod.Requires, req(module, version))
	}
}

// addFleet adds the fleet size asks for beyond the curated set, the fixes' worktrees under
// dir: its blocks of fix units first, taken from its Dependabot and code scanning alerts,
// then the rest, and its history.
func (s *sampleSet) addFleet(size SampleSize, dir string) {
	fs := fleetOf(size)
	if fs.alerts == 0 {
		return
	}

	f := &fleet{
		size: fs, dependabot: map[int][]github.DependabotAlert{}, requires: map[int][]secalerts.GoRequirement{},
		modules: map[int][]secalerts.GoModule{}, numbers: map[string]int{},
	}
	dependabot, code, secrets := fs.kinds()
	units, finds := fleetUnits(), fleetFinds()

	for block := range fleetUnitBlocks(fs) {
		s.addFleetUnits(f, block, units, finds)

		dependabot, code = dependabot-len(units), code-len(finds)
	}

	s.addFleetAdvisories(f, dependabot, dir)
	s.addFleetCode(f, code)
	s.addFleetSecrets(f, secrets)
	s.addFleetHistory(f)
	s.addFleetRepos(f)
}

// addFleetRepos lists each of the fleet's repositories: cloned, with its go.mod files'
// requirements, or pinned without a clone, and with its Dependabot alerts, none for a
// repository without.
func (s *sampleSet) addFleetRepos(f *fleet) {
	for i := range f.size.repos {
		r := fleetRepo(i)

		alerts := f.dependabot[i]
		if alerts == nil {
			alerts = []github.DependabotAlert{}
		}

		s.listDependabot(r, alerts...)

		if !fleetCloned(i) {
			s.pinned = append(s.pinned, r.String())

			continue
		}

		s.clones = append(s.clones, r)

		if len(f.requires[i]) == 0 && len(f.modules[i]) == 0 {
			continue
		}

		clone := sampleGoClone(r, f.requires[i]...)
		clone.Modules = append(clone.Modules, f.modules[i]...)

		if fleetBehind(i) {
			clone = behind(clone)
		}

		s.goClones = append(s.goClones, clone)
	}
}

// fleetRows is how many repositories each advisory is raised on, in turn.
func fleetRows() []int {
	return []int{1, 2, 3, 1, 4, 2, 6, 1, 3, 5}
}

// addFleetAdvisories raises count Dependabot alerts, advisory by advisory, each on its
// share of the fleet's repositories in turn, with the Go advisories' blast radius, the
// fixes launched for a few, and the inbox's pull requests of some of Dependabot's.
func (s *sampleSet) addFleetAdvisories(f *fleet, count int, dir string) {
	rows := fleetRows()

	for a, placed := 0, 0; placed < count; a++ {
		adv := fleetAdvisoryOf(a)
		k := min(rows[a%len(rows)], count-placed, f.size.repos)
		start := (a * 7) % f.size.repos

		s.raiseAdvisory(f, a, start, k, adv)

		if adv.ecosystem == "GO" && a%4 == 1 {
			s.addFleetRadius(f, start+k, adv)
		}

		if a%40 == 7 {
			s.addFleetFix(dir, fleetRepo(start), a, adv)
		}

		placed += k
	}
}

// raiseAdvisory raises advisory a on k of the fleet's repositories from start on, a Go
// advisory's clones requiring its package at a version it covers.
func (s *sampleSet) raiseAdvisory(f *fleet, a, start, k int, adv fleetAdvisory) {
	for j := range k {
		i := (start + j) % f.size.repos
		f.dependabot[i] = append(f.dependabot[i], s.fleetAlert(f, i, a, j, adv))

		if adv.ecosystem == "GO" && fleetCloned(i) {
			f.require(i, adv.pkg, adv.goVersion)
		}
	}
}

// addFleetRadius has the two cloned repositories from from on require the advisory's
// package at a version it covers, with no alert of it: rows only its blast radius raises.
func (s *sampleSet) addFleetRadius(f *fleet, from int, adv fleetAdvisory) {
	for n, i := 0, from; n < 2 && i < from+f.size.repos; i++ {
		at := i % f.size.repos
		if !fleetCloned(at) || hasAdvisory(f.dependabot[at], adv.ghsa) {
			continue
		}

		f.require(at, adv.pkg, adv.goVersion)

		n++
	}
}

// hasAdvisory reports whether alerts hold one of the advisory ghsa.
func hasAdvisory(alerts []github.DependabotAlert, ghsa string) bool {
	for _, a := range alerts {
		if a.GHSA == ghsa {
			return true
		}
	}

	return false
}

// fleetAlert is the Dependabot alert of advisory a, the j-th of its rows, on the fleet's
// repository i: on a development dependency now and then, with Dependabot's pull request open
// or merged for some, and one Dependabot couldn't update for others. Some of the open pull
// requests are in the inbox.
func (s *sampleSet) fleetAlert(f *fleet, i, a, j int, adv fleetAdvisory) github.DependabotAlert {
	r := fleetRepo(i)
	alert := s.advisory(r, f.next("dependabot", i, fleetDependabotBase), raisedAgo(a*37+j*11),
		adv.ghsa, adv.severity, adv.pkg, adv.ecosystem, adv.summary, adv.vulnerable, adv.patched, adv.requires)
	alert.ManifestPath = adv.manifestOn(i)

	if (a+j)%7 == 3 {
		alert.Scope = "DEVELOPMENT"
	}

	if (a+j)%13 == 5 {
		alert.DependabotError = &github.DependabotError{
			Type: "security_update_not_possible", Title: "The fix needs a newer version than the manifest's other requirements allow",
		}

		return alert
	}

	switch (a*3 + j) % 5 {
	case 0:
		pull := github.AlertPull{
			Number: f.next("pulls", i, fleetPullBase), State: github.StateOpen, Checks: fleetChecks(a + j),
			HeadRef: "dependabot/" + adv.branchPart() + "-" + adv.patched,
		}
		alert.DependabotPull = &pull

		if (a+j)%3 == 0 {
			s.pulls = append(s.pulls, secalerts.InboxPull{
				Repo: r, Number: pull.Number, Title: "Bump " + adv.pkg + " from " + adv.from + " to " + adv.patched,
				URL: "https://github.com/" + r.String() + "/pull/" + strconv.Itoa(pull.Number), Branch: pull.HeadRef,
				Checks: pull.Checks, Review: reviewRequired,
			})
		}
	case 1:
		alert.DependabotPull = &github.AlertPull{
			Number: f.next("pulls", i, fleetPullBase), State: github.StateMerged, MergedAt: s.ago(time.Duration(1+a%48) * time.Hour),
			HeadRef: "dependabot/" + adv.branchPart() + "-" + adv.patched,
		}
	case 2:
		s.addFleetBump(f, i, a+j, adv)
	}

	return alert
}

// addFleetBump has every other of the alerts it is asked about bumped past its patched
// version by a pull request of someone's own in the inbox, not Dependabot's, the n-th.
func (s *sampleSet) addFleetBump(f *fleet, i, n int, adv fleetAdvisory) {
	if n%2 != 0 {
		return
	}

	r := fleetRepo(i)
	number := f.next("pulls", i, fleetPullBase)

	s.pulls = append(s.pulls, secalerts.InboxPull{
		Repo: r, Number: number, Title: "Bump " + adv.pkg + " from " + adv.from + " to " + adv.patched,
		URL: "https://github.com/" + r.String() + "/pull/" + strconv.Itoa(number), Branch: "deps-" + strconv.Itoa(number),
		Checks: fleetChecks(n), Review: reviewRequired,
	})
}

// fleetChecks is the checks of a Dependabot pull request, in turn: running, failing, or
// passing.
func fleetChecks(n int) string {
	return []string{"PENDING", "FAILURE", "SUCCESS"}[n%3]
}

// addFleetFix adds a fix launched for advisory a on r, in its task worktree under dir: its
// pull request open for every other one, and its session at work for the rest.
func (s *sampleSet) addFleetFix(dir string, r repo.Name, a int, adv fleetAdvisory) {
	branch := "worktree-sec-fleet-" + strconv.Itoa(a)
	worktree := filepath.Join(dir, "samples", "worktrees", r.Repo+"-"+branch)
	launched := s.ago(time.Duration(10+a%300) * time.Minute)

	s.fixes = append(s.fixes, secalerts.Fix{
		Kind: secalerts.KindDependabot, Group: adv.ghsa, Repo: r, Branch: branch, Worktree: worktree, LaunchedAt: launched,
	})

	if a%80 == 7 {
		s.sessions = append(s.sessions, secalerts.AgentSession{
			ID: "fleet-session-" + strconv.Itoa(a), Agent: agent.Claude, Repo: r, Dir: worktree, Prompt: "Fix security alert",
			LaunchedAt: launched, Active: true, Since: s.ago(2 * time.Minute), CanFocus: true,
		})

		return
	}

	if s.fixPulls[r.Key()] == nil {
		s.fixPulls[r.Key()] = map[string]github.AlertPull{}
	}

	s.fixPulls[r.Key()][branch] = github.AlertPull{
		Number: fleetFixPullBase + a, State: github.StateOpen, HeadRef: branch, Checks: fleetChecks(a), Review: reviewRequired,
	}
}

// fleetAdvisory is one of the fleet's advisories: its GHSA ID, severity, package and
// ecosystem, summary, range, first patched version, what a manifest requires (from, and in
// a go.mod goVersion), and the manifests it is read from (fleetManifests).
type fleetAdvisory struct {
	ghsa, severity, pkg, ecosystem, summary        string
	vulnerable, patched, requires, from, goVersion string
}

// fleetManifests are the manifests an ecosystem's alerts are read from, the root's most
// often: Go's root go.mod alone, which the clones' requirements are read from, and for the
// others a folder's too, so an ecosystem has several manifests across the fleet.
func fleetManifests(ecosystem string) []string {
	switch ecosystem {
	case "GO":
		return []string{"go.mod"}
	case "NPM":
		return []string{"package-lock.json", "package-lock.json", "web/package-lock.json", "packages/ui/package-lock.json"}
	case "PIP":
		return []string{"requirements.txt", "requirements.txt", "services/worker/requirements.txt"}
	default:
		return []string{"pom.xml", "pom.xml", "server/pom.xml"}
	}
}

// manifestOn is the manifest the advisory's alert on the fleet's repository i is read
// from.
func (a fleetAdvisory) manifestOn(i int) string {
	manifests := fleetManifests(a.ecosystem)

	return manifests[i%len(manifests)]
}

// branchPart is the part of Dependabot's branch that names the advisory's ecosystem and
// package.
func (a fleetAdvisory) branchPart() string {
	switch a.ecosystem {
	case "GO":
		return "go_modules/" + a.pkg
	case "NPM":
		return "npm_and_yarn/" + a.pkg
	case "PIP":
		return "pip/" + a.pkg
	default:
		return "maven/" + a.pkg
	}
}

// fleetStems and fleetProblems make the fleet's packages and summaries.
func fleetStems() []string {
	return []string{
		"netkit", "yamlish", "jwtlite", "logfmtx", "grpcish", "sqlish", "cachekit", "authz",
		"mimekit", "imgproc", "xmlish", "tarball", "zipkit", "oauthx", "cronish", "semverx",
	}
}

func fleetProblems() []string {
	return []string{
		"Denial of service through crafted input", "Path traversal when extracting archives",
		"Prototype pollution in option parsing", "Improper certificate validation",
		"Regular expression denial of service", "Uncontrolled resource consumption",
		"Cross-site scripting in rendered output", "Signature check can be bypassed",
	}
}

// fleetAdvisoryOf is the fleet's advisory a: four in ten on Go modules, three on npm
// packages, two on Python's, one on Maven's; critical to low; a package of fleetStems at a
// version of its own, so one package has several advisories, each with its range.
func fleetAdvisoryOf(a int) fleetAdvisory {
	stems := fleetStems()
	stem := stems[a%len(stems)]
	major, minor := 1+(a/len(stems))%5, a%9
	patched := fmt.Sprintf("%d.%d.4", major, minor)
	from := fmt.Sprintf("%d.%d.3", major, minor)

	adv := fleetAdvisory{
		ghsa: fmt.Sprintf("GHSA-flt%d-%04d-smpl", a%10, a), severity: fleetSeverity(a),
		vulnerable: "< " + patched, patched: patched, requires: "= " + from, from: from, goVersion: "v" + from,
	}

	switch a % 10 {
	case 0, 1, 2, 3:
		adv.ecosystem, adv.pkg = "GO", "github.com/example/"+stem
	case 4, 5, 6:
		adv.ecosystem, adv.pkg = "NPM", "example-"+stem
		adv.requires = "^" + from
	case 7, 8:
		adv.ecosystem, adv.pkg = "PIP", stem+"-py"
	default:
		adv.ecosystem, adv.pkg = "MAVEN", "com.example:"+stem
	}

	problems := fleetProblems()
	adv.summary = problems[a%len(problems)] + " in " + adv.pkg

	return adv
}

// fleetSeverity is advisory a's severity as GraphQL names it: one in ten critical, three
// high, four moderate, and two low.
func fleetSeverity(a int) string {
	switch (a * 3) % 10 {
	case 0:
		return "CRITICAL"
	case 1, 2, 3:
		return "HIGH"
	case 4, 5, 6, 7:
		return "MODERATE"
	default:
		return "LOW"
	}
}

// fleetRule is one of the fleet's code scanning rules: its ID, name, security severity,
// and where it finds its alerts.
type fleetRule struct {
	id, name, severity, path, message string
}

func fleetRules() []fleetRule {
	return []fleetRule{
		{
			"go/sql-injection", "Database query built from user-controlled sources", "critical", "internal/store/query.go",
			"This query depends on a user-provided value.",
		},
		{"js/xss", "Reflected cross-site scripting", "high", "web/src/render.ts", "Cross-site scripting due to a user-provided value."},
		{
			"go/path-injection", "Uncontrolled data used in path expression", "high", "cmd/server/files.go",
			"This path depends on a user-provided value.",
		},
		{
			"py/clear-text-logging-sensitive-data", "Clear-text logging of sensitive information", "high",
			"app/logging.py", "This logs sensitive data in clear text.",
		},
		{
			"js/prototype-pollution", "Prototype-polluting assignment", "medium", "web/src/merge.ts",
			"This assignment may alter Object.prototype.",
		},
		{
			"go/incomplete-hostname-regexp", "Incomplete regular expression for hostnames", "medium", "internal/net/allow.go",
			"This regular expression has an unescaped dot.",
		},
		{
			"js/insecure-randomness", "Insecure randomness", "medium", "web/src/token.ts",
			"This uses a cryptographically insecure random number.",
		},
		{
			"py/weak-cryptographic-algorithm", "Use of a broken or weak cryptographic algorithm", "high", "app/crypto.py",
			"This uses a weak cryptographic algorithm.",
		},
		{
			"go/unsafe-quoting", "Potentially unsafe quoting", "critical", "internal/shell/run.go",
			"This string may break out of its quotes.",
		},
		{
			"js/missing-rate-limiting", "Missing rate limiting", "low", "server/routes.js",
			"This route handler performs a file system access, but is not rate-limited.",
		},
		{
			"go/allocation-size-overflow", "Size computation for allocation may overflow", "medium", "internal/codec/decode.go",
			"This allocation's size may overflow.",
		},
		{
			"actions/untrusted-checkout", "Checkout of untrusted code in a privileged context", "high", ".github/workflows/ci.yml",
			"This workflow checks out code from a pull request with write access.",
		},
	}
}

// addFleetCode raises count code scanning alerts of the fleet's rules, each on a repository
// in turn, so a rule's card gathers many rows, and a row now and then holds two alerts.
func (s *sampleSet) addFleetCode(f *fleet, count int) {
	rules := fleetRules()

	for c := range count {
		rule := rules[c%len(rules)]
		i := (c*5 + c/len(rules)) % f.size.repos
		r := fleetRepo(i)

		s.addCodeAlert(r, s.rule(r, f.next("code", i, fleetCodeBase), raisedAgo(c*29+1), rule.id, rule.name,
			rule.severity, rule.path, 10+(c*7)%400, rule.message))
	}
}

// addCodeAlert adds alert to r's code scanning list.
func (s *sampleSet) addCodeAlert(r repo.Name, alert github.CodeScanningAlert) {
	list := s.code[r.Key()]
	list.alerts = append(list.alerts, alert)
	s.code[r.Key()] = list
}

// fleetSecretTypes are the fleet's secrets' types and their names.
func fleetSecretTypes() [][2]string {
	return [][2]string{
		{"github_personal_access_token", "GitHub Personal Access Token"},
		{"aws_access_key_id", "Amazon AWS Access Key ID"},
		{"slack_api_token", "Slack API Token"},
		{"stripe_api_key", "Stripe API Key"},
		{"google_api_key", "Google API Key"},
		{"npm_access_token", "npm Access Token"},
	}
}

// addFleetSecrets raises count leaked secrets, each on a repository in turn and a card of
// its own: active, inactive, or unknown in turn, a quarter leaked in public.
func (s *sampleSet) addFleetSecrets(f *fleet, count int) {
	types := fleetSecretTypes()
	validities := []string{"active", "inactive", "unknown"}

	for k := range count {
		i := (k * 3) % f.size.repos
		r := fleetRepo(i)
		typ := types[k%len(types)]

		alert := s.secret(r, f.next("secret", i, fleetSecretBase), raisedAgo(k*17), typ[0], typ[1],
			"config/settings-"+strconv.Itoa(k%9)+".env", 1+k%40, validities[k%len(validities)])
		alert.PubliclyLeaked = k%4 == 0

		list := s.secrets[r.Key()]
		list.alerts = append(list.alerts, alert)
		s.secrets[r.Key()] = list
	}
}
