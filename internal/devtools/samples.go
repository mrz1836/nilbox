package devtools

import (
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

// The Security tab's sample alerts: a stand-in for everything the tab reads, so a build
// from source shows every kind of card and every state a row can be in without a real
// alert, and without a request to GitHub. Eight repositories, seven of them cloned and one pinned
// without a clone, one of them acme-org/example-api, whose 112 alerts take more fixes than one
// session should (exampleapi.go); Dependabot alerts from critical to low, on runtime and development
// dependencies, Dependabot's pull requests open with their checks failing, passing, and
// running, one that Dependabot couldn't update, one another pull request bumps, merges
// waiting for GitHub, and a fix whose session is at work with its pull request open beside
// it; code scanning alerts, one whose fix's session went idle with its pull request open,
// its session riding along, and one whose fix merged; and
// leaked secrets, one still active, one inactive whose fix merged, to resolve on GitHub,
// and a generic one; and the clones' Go requirements, so a Go advisory's blast radius has
// clones with no alert that require a version it covers: one whose Dependabot alerts are
// off (acme-org/billing, whose secret scanning only its admins see), one current with
// GitHub (acme-org/web, on the logfmt advisory), and one behind it (octo-user/notes, on the
// jwt advisory); and one whose alert GitHub closed while its clone is behind (octo-user/site,
// whose alert only the samples' first read lists). Every time is counted back from when the
// samples go in.

// The sample repositories, by owner and name.
const (
	sampleOrg  = "acme-org"
	sampleUser = "octo-user"
)

// sampleRepos are the repositories the samples read: acme-org/infra is pinned without a
// clone, and octo-user/notes has one list GitHub refuses and one it refuses for want of a
// scope, so its rows say they can't be read.
func sampleRepoNames() (web, api, infra, tools, notes repo.Name) {
	return repo.Name{Owner: sampleOrg, Repo: "web"}, repo.Name{Owner: sampleOrg, Repo: "api"},
		repo.Name{Owner: sampleOrg, Repo: "infra"}, repo.Name{Owner: sampleUser, Repo: "tools"},
		repo.Name{Owner: sampleUser, Repo: "notes"}
}

// sampleRadiusNames are the two clones only a Go advisory's blast radius raises a row on:
// acme-org/billing, with Dependabot's alerts off, and octo-user/site, whose alert of the
// YAML advisory GitHub closes after the samples' first read.
func sampleRadiusNames() (billing, site repo.Name) {
	return repo.Name{Owner: sampleOrg, Repo: "billing"}, repo.Name{Owner: sampleUser, Repo: "site"}
}

// The sample advisories, rules, and branches.
const (
	ghsaNet     = "GHSA-samp-0001-net0"
	ghsaYAML    = "GHSA-samp-0002-yaml"
	ghsaJWT     = "GHSA-samp-0003-jwt0"
	ghsaLog     = "GHSA-samp-0004-log0"
	ghsaBuild   = "GHSA-samp-0005-npm0"
	ruleLogging = "go/clear-text-logging"
	ruleXSS     = "js/xss"
	rulePath    = "go/path-injection"

	branchNet  = "worktree-sec-net-sample"
	branchXSS  = "worktree-sec-xss-sample"
	branchPath = "worktree-sec-path-injection-sample"
	branchKey  = "worktree-sec-slack-token-sample"
)

// reviewRequired is GitHub's review decision on a pull request that waits for a review.
const reviewRequired = "REVIEW_REQUIRED"

// sampleSet is the samples as of now: what GitHub answers for each repository, and what
// the app already knows of them (the fixes launched, the session running, and the inbox's
// pull requests), the fixes' worktrees under dir.
type sampleSet struct {
	now        time.Time
	dependabot map[string]github.RepoAlerts
	code       map[string]sampleList[github.CodeScanningAlert]
	secrets    map[string]sampleList[github.SecretScanningAlert]
	generic    map[string]sampleList[github.SecretScanningAlert]
	fixPulls   map[string]map[string]github.AlertPull
	byNumber   map[string]map[int]github.AlertPull
	fixes      []secalerts.Fix
	sessions   []secalerts.AgentSession
	pulls      []secalerts.InboxPull
	clones     []repo.Name
	pinned     []string

	// goClones are the clones' Go requirements; firstOnly the repositories whose Dependabot
	// alerts only the first read lists, so the next finds them closed; and reads counts the
	// Dependabot reads.
	goClones  []secalerts.GoClone
	firstOnly map[string]bool
	reads     *atomic.Int32

	// history is the fleet's alerts closed over the last 30 days, played back into the
	// samples' database as they go in (replayHistory); nil without a fleet.
	history *sampleHistory
}

// sampleList is one repository's REST list: its alerts, or the error GitHub answers with.
type sampleList[T any] struct {
	alerts []T
	err    error
}

// ago is now less d.
func (s *sampleSet) ago(d time.Duration) time.Time {
	return s.now.Add(-d).UTC().Truncate(time.Second)
}

// newSampleSet builds the samples as of now, at size, the fixes' worktrees under dir: the
// curated set, and the fleet beyond it the size asks for (addFleet).
func newSampleSet(now time.Time, dir string, size SampleSize) *sampleSet {
	web, api, infra, tools, notes := sampleRepoNames()
	s := &sampleSet{
		now: now, dependabot: map[string]github.RepoAlerts{}, code: map[string]sampleList[github.CodeScanningAlert]{},
		secrets: map[string]sampleList[github.SecretScanningAlert]{}, generic: map[string]sampleList[github.SecretScanningAlert]{},
		fixPulls: map[string]map[string]github.AlertPull{}, byNumber: map[string]map[int]github.AlertPull{}, clones: []repo.Name{web, api, tools, notes},
		pinned: []string{infra.String()}, firstOnly: map[string]bool{}, reads: &atomic.Int32{},
	}

	s.addDependabot(web, api, infra, tools, notes)
	s.addRadius(web, api, tools, notes)
	s.addCode(web, api, tools, notes)
	s.addSecrets(web, api, tools, notes)
	s.addExampleAPI()
	s.addFixes(dir, web, api, tools)
	s.addInbox(tools, notes)
	s.addFleet(size, dir)

	return s
}

// addDependabot adds each repository's Dependabot alerts.
func (s *sampleSet) addDependabot(web, api, infra, tools, notes repo.Name) {
	net := func(r repo.Name, number int, raised time.Duration) github.DependabotAlert {
		return s.advisory(r, number, raised, ghsaNet, "CRITICAL", "golang.org/x/net", "GO",
			"Excessive memory growth in the HTTP/2 server of golang.org/x/net", "< 0.31.0", "0.31.0", "= 0.30.0")
	}

	webNet := net(web, 7, 3*time.Hour)
	webYAML := s.advisory(web, 8, 26*time.Hour, ghsaYAML, "HIGH", "gopkg.in/yaml.v3", "GO",
		"Unbounded alias expansion in gopkg.in/yaml.v3", "< 3.0.2", "3.0.2", "= 3.0.1")
	webYAML.DependabotError = &github.DependabotError{
		Type:  "security_update_not_possible",
		Title: "The latest possible version that can be installed is 3.0.1 because of the module's other requirements",
	}
	webBuild := s.advisory(web, 9, 5*24*time.Hour, ghsaBuild, "MODERATE", "example-bundler", "NPM",
		"Prototype pollution in example-bundler's option parser", "< 4.2.1", "4.2.1", "^4.1.0")
	webBuild.ManifestPath, webBuild.Scope = "web/package-lock.json", "DEVELOPMENT"
	webBuild.DependabotPull = &github.AlertPull{
		Number: 19, State: github.StateOpen, HeadRef: "dependabot/npm_and_yarn/web/example-bundler-4.2.1", Checks: "PENDING",
	}

	toolsNet := net(tools, 11, 2*time.Hour)
	toolsNet.DependabotPull = &github.AlertPull{
		Number: 12, State: github.StateOpen, HeadRef: "dependabot/go_modules/golang.org/x/net-0.33.0", Checks: "FAILURE",
	}
	toolsJWT := s.advisory(tools, 13, 3*24*time.Hour, ghsaJWT, "MODERATE", "github.com/example/jwt", "GO",
		"Token audience isn't checked by github.com/example/jwt", "< 2.4.0", "2.4.0", "= 2.3.1")
	toolsJWT.DependabotPull = &github.AlertPull{
		Number: 15, State: github.StateMerged, MergedAt: s.ago(50 * time.Hour), HeadRef: "dependabot/go_modules/jwt-2.4.0",
	}
	toolsLog := s.advisory(tools, 14, 6*24*time.Hour, ghsaLog, "LOW", "github.com/example/logfmt", "GO",
		"Log lines can be forged with a newline in github.com/example/logfmt", "< 1.0.4", "1.0.4", "= 1.0.3")
	toolsLog.Scope = "DEVELOPMENT"

	apiJWT := s.advisory(api, 4, 4*24*time.Hour, ghsaJWT, "MODERATE", "github.com/example/jwt", "GO",
		"Token audience isn't checked by github.com/example/jwt", "< 2.4.0", "2.4.0", "= 2.3.0")
	apiJWT.DependabotPull = &github.AlertPull{
		Number: 21, State: github.StateMerged, MergedAt: s.ago(8 * time.Minute), HeadRef: "dependabot/go_modules/jwt-2.4.0",
	}

	s.listDependabot(web, webNet, webYAML, webBuild)
	s.listDependabot(api, net(api, 3, 3*time.Hour), apiJWT)
	infraNet := net(infra, 2, 3*time.Hour)
	infraNet.DependabotPull = &github.AlertPull{
		Number: 8, State: github.StateOpen, HeadRef: "dependabot/go_modules/golang.org/x/net-0.31.0", Checks: "SUCCESS",
	}

	s.listDependabot(infra, infraNet)
	s.listDependabot(tools, toolsNet, toolsJWT, toolsLog)
	s.listDependabot(notes, net(notes, 5, 3*time.Hour))
}

// addRadius adds the clones' Go requirements, and the rows only a Go advisory's blast radius
// raises: billing requires golang.org/x/net at a version its advisory covers, with
// Dependabot's alerts off; site, its clone behind GitHub, still requires gopkg.in/yaml.v3
// at one the YAML advisory covers, its alert of it listed by the first read alone; web,
// its clone current, requires github.com/example/logfmt at one its advisory covers, with
// no alert yet; and notes, its clone behind, requires github.com/example/jwt at one its
// advisory covers, with no alert, so it may already be fixed.
func (s *sampleSet) addRadius(web, api, tools, notes repo.Name) {
	billing, site := sampleRadiusNames()
	s.clones = append(s.clones, billing, site)

	siteYAML := s.advisory(site, 3, 2*24*time.Hour, ghsaYAML, "HIGH", "gopkg.in/yaml.v3", "GO",
		"Unbounded alias expansion in gopkg.in/yaml.v3", "< 3.0.2", "3.0.2", "= 3.0.1")
	s.listDependabot(site, siteYAML)
	s.firstOnly[site.Key()] = true
	s.dependabot[billing.Key()] = github.RepoAlerts{
		Repo: billing, Read: github.AlertsListed, Enabled: github.AlertsTurnedOff, DefaultBranchOID: sampleCommit,
		ViewerPermission: "WRITE", Alerts: []github.DependabotAlert{}, FixPulls: map[string]github.AlertPull{},
	}

	// Its secret scanning alerts are its admins' alone, so GitHub's refusal is expected.
	s.secrets[billing.Key()] = sampleList[github.SecretScanningAlert]{err: fmt.Errorf("%w: %w", github.ErrAlertsRefused,
		&github.StatusError{StatusCode: 404, Message: "Not Found"})}

	net, yaml := "golang.org/x/net", "gopkg.in/yaml.v3"
	jwt, logfmt := "github.com/example/jwt", "github.com/example/logfmt"
	s.goClones = []secalerts.GoClone{
		sampleGoClone(web, req(net, "v0.30.0"), req(yaml, "v3.0.1"), req(logfmt, "v1.0.2")),
		sampleGoClone(api, req(net, "v0.30.0"), req(jwt, "v2.3.0")),
		sampleGoClone(tools, req(net, "v0.30.0"), req(jwt, "v2.3.1"), req(logfmt, "v1.0.3")),
		behind(sampleGoClone(notes, req(net, "v0.30.0"), req(jwt, "v2.2.0"))),
		sampleGoClone(billing, req(net, "v0.30.0"), req(yaml, "v3.0.2")),
		behind(sampleGoClone(site, req(net, "v0.31.0"), req(yaml, "v3.0.1"))),
	}
}

// sampleCommit is the default branch's newest commit on GitHub in every sample repository,
// and a clone's at origin/main unless it is behind.
const sampleCommit = "0a1b2c3d4e5f"

// sampleGoClone is r's clone at origin/main, at GitHub's newest commit, with its root
// go.mod requiring requires.
func sampleGoClone(r repo.Name, requires ...secalerts.GoRequirement) secalerts.GoClone {
	return secalerts.GoClone{
		Repo: r, Tip: "origin/main", Commit: sampleCommit,
		Modules: []secalerts.GoModule{{Path: "go.mod", Read: true, Requires: requires}},
	}
}

// behind is c at an older commit than GitHub's newest.
func behind(c secalerts.GoClone) secalerts.GoClone {
	c.Commit = "9f8e7d6c5b4a"

	return c
}

// req is a requirement of module at version.
func req(module, version string) secalerts.GoRequirement {
	return secalerts.GoRequirement{Module: module, Version: version}
}

// advisory is one Dependabot alert, number on r, raised d ago, of an advisory: its GHSA ID,
// severity as GraphQL names it, package and ecosystem, summary, range, first patched
// version, and what go.mod requires, on a runtime dependency.
func (s *sampleSet) advisory(
	r repo.Name, number int, raised time.Duration, ghsa, severity, pkg, ecosystem, summary, vulnerable, patched, requires string,
) github.DependabotAlert {
	return github.DependabotAlert{
		Number: number, CreatedAt: s.ago(raised), URL: github.DependabotAlertURL(r, number),
		GHSA: ghsa, CVEs: []string{cveOf(ghsa)}, Summary: summary, Severity: severity,
		AdvisoryURL: "https://github.com/advisories/" + ghsa, Package: pkg, Ecosystem: ecosystem,
		VulnerableRange: vulnerable, PatchedVersion: patched, ManifestPath: "go.mod", Requirements: requires,
		Scope: "RUNTIME",
	}
}

// cveOf is the CVE ID of the advisory ghsa, worked out from its GHSA ID alone, so every
// alert of one advisory names the same CVE: a seven-digit number from a hash of the ID.
func cveOf(ghsa string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(ghsa))

	return "CVE-2026-" + strconv.FormatUint(1_000_000+h.Sum64()%9_000_000, 10)
}

// listDependabot has r's Dependabot read list alerts.
func (s *sampleSet) listDependabot(r repo.Name, alerts ...github.DependabotAlert) {
	s.dependabot[r.Key()] = github.RepoAlerts{
		Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOn, DefaultBranchOID: sampleCommit,
		ViewerPermission: "ADMIN", Alerts: alerts, Open: len(alerts), FixPulls: map[string]github.AlertPull{},
	}
}

// addCode adds each repository's code scanning alerts: notes's GitHub refuses.
func (s *sampleSet) addCode(web, api, tools, notes repo.Name) {
	s.code[api.Key()] = sampleList[github.CodeScanningAlert]{alerts: []github.CodeScanningAlert{
		s.rule(api, 11, 30*time.Hour, ruleLogging, "Clear-text logging of sensitive information", "high",
			"internal/auth/session.go", 88, "This logs the session token, which is sensitive, in clear text."),
	}}
	s.code[web.Key()] = sampleList[github.CodeScanningAlert]{alerts: []github.CodeScanningAlert{
		s.rule(web, 17, 2*24*time.Hour, ruleXSS, "Reflected cross-site scripting", "medium",
			"web/src/search.ts", 42, "Cross-site scripting vulnerability due to a user-provided value."),
	}}
	s.code[tools.Key()] = sampleList[github.CodeScanningAlert]{alerts: []github.CodeScanningAlert{
		s.rule(tools, 3, 4*24*time.Hour, rulePath, "Uncontrolled data used in path expression", "high",
			"cmd/fetch/main.go", 57, "This path depends on a user-provided value."),
	}}
	s.code[notes.Key()] = sampleList[github.CodeScanningAlert]{err: fmt.Errorf("%w: %w", github.ErrAlertsRefused,
		&github.StatusError{StatusCode: 403, Message: "Resource not accessible by integration"})}
}

// rule is one CodeQL alert, number on r, raised d ago, of a rule, its severity, and where.
func (s *sampleSet) rule(
	r repo.Name, number int, raised time.Duration, id, name, severity, path string, line int, message string,
) github.CodeScanningAlert {
	return github.CodeScanningAlert{
		Number: number, State: "open", URL: "https://github.com/" + r.String() + "/security/code-scanning/" + strconv.Itoa(number),
		CreatedAt: s.ago(raised), UpdatedAt: s.ago(raised), RuleID: id, RuleName: name, RuleDescription: name,
		RuleSeverity: "error", SecuritySeverity: severity, Tool: "CodeQL", Ref: "refs/heads/main",
		Location: github.AlertLocation{Path: path, StartLine: line, EndLine: line, Commit: "9f8e7d6c5b4a"}, Message: message,
	}
}

// addSecrets adds each repository's secret scanning alerts: an active token leaked in
// public past push protection, an inactive one whose fix merged, and a generic secret;
// notes's GitHub refuses for want of a scope.
func (s *sampleSet) addSecrets(web, api, tools, notes repo.Name) {
	active := s.secret(web, 1, 5*time.Hour, "github_personal_access_token", "GitHub Personal Access Token",
		"deploy/release.sh", 14, "active")
	active.PubliclyLeaked, active.MultiRepo, active.PushProtectionBypassed, active.MoreLocations = true, true, true, true

	s.secrets[web.Key()] = sampleList[github.SecretScanningAlert]{alerts: []github.SecretScanningAlert{active}}
	s.secrets[api.Key()] = sampleList[github.SecretScanningAlert]{alerts: []github.SecretScanningAlert{
		s.secret(api, 2, 9*24*time.Hour, "slack_api_token", "Slack API Token", "scripts/notify.py", 6, "inactive"),
	}}
	s.secrets[tools.Key()] = sampleList[github.SecretScanningAlert]{alerts: []github.SecretScanningAlert{}}
	s.secrets[notes.Key()] = sampleList[github.SecretScanningAlert]{err: fmt.Errorf("%w: %w", github.ErrAlertsRefused,
		&github.ScopeError{Accepted: []string{"repo", "security_events"}, Err: &github.StatusError{
			StatusCode: 404, Message: "Not Found",
		}})}

	s.generic[tools.Key()] = sampleList[github.SecretScanningAlert]{alerts: []github.SecretScanningAlert{
		s.secret(tools, 4, 20*time.Hour, "generic_api_key", "Generic API key", "config/dev.env", 3, "unknown"),
	}}
}

// secret is one secret scanning alert, number on r, raised d ago, of a type, where GitHub
// first found it, and its validity. It holds no secret: the client never reads one.
func (s *sampleSet) secret(
	r repo.Name, number int, raised time.Duration, typ, typeName, path string, line int, validity string,
) github.SecretScanningAlert {
	return github.SecretScanningAlert{
		Number: number, State: "open",
		URL:       "https://github.com/" + r.String() + "/security/secret-scanning/" + strconv.Itoa(number),
		CreatedAt: s.ago(raised), UpdatedAt: s.ago(raised), SecretType: typ, SecretTypeName: typeName,
		Location: github.AlertLocation{Path: path, StartLine: line, EndLine: line, Commit: "1a2b3c4d5e6f"},
		Validity: validity,
	}
}

// addFixes adds the fixes launched: one running in its task worktree under dir, with its
// session; one whose pull request is open; one whose pull request merged, waiting for the
// next analysis; and the inactive secret's, merged, to resolve on GitHub.
func (s *sampleSet) addFixes(dir string, web, api, tools repo.Name) {
	running := filepath.Join(dir, "samples", "worktrees", "api-"+branchNet)

	s.fixes = []secalerts.Fix{
		{
			Kind: secalerts.KindDependabot, Group: ghsaNet, Repo: api, Branch: branchNet, Worktree: running,
			LaunchedAt: s.ago(14 * time.Minute),
		},
		{
			Kind: secalerts.KindCodeScanning, Group: "CodeQL/" + ruleXSS, Repo: web, Branch: branchXSS,
			Worktree: filepath.Join(dir, "samples", "worktrees", "web-"+branchXSS), LaunchedAt: s.ago(5 * time.Hour),
		},
		{
			Kind: secalerts.KindCodeScanning, Group: "CodeQL/" + rulePath, Repo: tools, Branch: branchPath,
			Worktree: filepath.Join(dir, "samples", "worktrees", "tools-"+branchPath), LaunchedAt: s.ago(26 * time.Hour),
		},
		{
			Kind: secalerts.KindSecretScanning, Group: "slack_api_token", Repo: api, Alert: 2, Branch: branchKey,
			Worktree: filepath.Join(dir, "samples", "worktrees", "api-"+branchKey), LaunchedAt: s.ago(3 * time.Hour),
		},
	}

	s.fixPulls[web.Key()] = map[string]github.AlertPull{branchXSS: {
		Number: 123, State: github.StateOpen, HeadRef: branchXSS, Checks: "SUCCESS", Review: reviewRequired,
	}}
	s.fixPulls[tools.Key()] = map[string]github.AlertPull{branchPath: {
		Number: 31, State: github.StateMerged, MergedAt: s.ago(40 * time.Minute), HeadRef: branchPath,
	}}
	s.fixPulls[api.Key()] = map[string]github.AlertPull{
		branchKey: {Number: 58, State: github.StateMerged, MergedAt: s.ago(2 * time.Hour), HeadRef: branchKey},

		// The running fix opened its pull request already, its session still at work.
		branchNet: {Number: 77, State: github.StateOpen, HeadRef: branchNet, Checks: "PENDING", Review: reviewRequired},
	}

	// The net fix's session is at work, so its row is Fixing with #77 beside it; the XSS fix's
	// finished its turn, so its row reads #123 open, its session riding along.
	// Each carries what the window's session panel shows of a session it can't find in its
	// own list, as it can't a sample's: the prompt it started with, when, and that its tab
	// can be brought forward, as a session in the terminal's can.
	s.sessions = []secalerts.AgentSession{
		{
			ID: "sample-fix-session", Agent: agent.Claude, Repo: api, Dir: running, Prompt: "Fix security alert",
			LaunchedAt: s.ago(14 * time.Minute), Active: true, Since: s.ago(4 * time.Minute), CanFocus: true,
		},
		{
			ID: "sample-idle-session", Agent: agent.Claude, Repo: web,
			Dir: filepath.Join(dir, "samples", "worktrees", "web-"+branchXSS), Prompt: "Fix code scanning",
			LaunchedAt: s.ago(5 * time.Hour), Since: s.ago(3 * time.Hour), CanFocus: true,
		},
	}
}

// addInbox adds the inbox's pull requests the samples relate to: Dependabot's own, its
// checks failing, and another that bumps the package past the patched version. Neither is
// an item the inbox holds, so a click on one opens it on GitHub.
func (s *sampleSet) addInbox(tools, notes repo.Name) {
	s.pulls = []secalerts.InboxPull{
		{
			Repo: tools, Number: 12, Title: "Bump golang.org/x/net from 0.30.0 to 0.33.0",
			URL: "https://github.com/" + tools.String() + "/pull/12", Branch: "dependabot/go_modules/golang.org/x/net-0.33.0",
			Checks: "FAILURE", Review: reviewRequired,
		},
		{
			Repo: notes, Number: 45, Title: "Bump golang.org/x/net from 0.30.0 to 0.31.0",
			URL: "https://github.com/" + notes.String() + "/pull/45", Branch: "deps-net", Checks: "SUCCESS",
		},
	}
}

// sampleGitHub answers the Security tab's reads from the samples, asking GitHub nothing
// (secalerts.GitHub).
type sampleGitHub struct {
	set *sampleSet
}

// SecurityAlerts answers each repository's Dependabot read, with the fix branches' pull
// requests asked about.
func (g sampleGitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
) (map[string]github.RepoAlerts, error) {
	out := map[string]github.RepoAlerts{}
	first := g.set.reads.Add(1) == 1

	for _, r := range repos {
		a, ok := g.set.dependabot[r.Key()]
		if !ok {
			out[r.Key()] = github.RepoAlerts{
				Repo: r, Read: github.AlertsRepoNotFound, FixPulls: map[string]github.AlertPull{}, Pulls: map[int]github.AlertPull{},
			}

			continue
		}

		a.Alerts = g.set.listed(r, a, first)
		a.Open = len(a.Alerts)
		a.FixPulls, a.Pulls = g.set.askedPulls(r, fixBranches[r.Key()], pulls[r.Key()])
		out[r.Key()] = a
	}

	return out, nil
}

// askedPulls are the pull requests a read of r asks about beside its alerts, as the samples
// hold them: the newest of each of branches, and each of numbers read by its number.
func (s *sampleSet) askedPulls(r repo.Name, branches []string, numbers []int) (map[string]github.AlertPull, map[int]github.AlertPull) {
	fixes, pulls := map[string]github.AlertPull{}, map[int]github.AlertPull{}

	for _, branch := range branches {
		if p, found := s.fixPulls[r.Key()][branch]; found {
			fixes[branch] = p
		}
	}

	for _, number := range numbers {
		if p, found := s.pullOf(r, number); found {
			pulls[number] = p
		}
	}

	return fixes, pulls
}

// listed are the alerts a, r's Dependabot answer, lists on a read, the first or not: none
// after the first for a repository whose alerts only the first lists.
func (s *sampleSet) listed(r repo.Name, a github.RepoAlerts, first bool) []github.DependabotAlert {
	if s.firstOnly[r.Key()] && !first {
		return []github.DependabotAlert{}
	}

	return slices.Clone(a.Alerts)
}

// AdvisoryRanges answers each advisory the samples' alerts name with every range they name
// of it, and any other as one GitHub doesn't know.
func (g sampleGitHub) AdvisoryRanges(_ context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error) {
	out := map[string]github.AdvisoryRanges{}

	for _, ghsa := range ghsas {
		ranges := g.set.rangesOf(ghsa)
		out[ghsa] = github.AdvisoryRanges{GHSA: ghsa, Found: len(ranges) > 0, Ranges: ranges}
	}

	return out, nil
}

// rangesOf are the ranges in Go's ecosystem the samples' alerts of the advisory ghsa name,
// each once, never nil.
func (s *sampleSet) rangesOf(ghsa string) []github.AdvisoryRange {
	out := []github.AdvisoryRange{}

	for _, key := range slices.Sorted(maps.Keys(s.dependabot)) {
		for _, alert := range s.dependabot[key].Alerts {
			rng := github.AdvisoryRange{
				Package: alert.Package, VulnerableRange: alert.VulnerableRange, PatchedVersion: alert.PatchedVersion,
			}

			if alert.GHSA == ghsa && alert.Ecosystem == "GO" && !slices.Contains(out, rng) {
				out = append(out, rng)
			}
		}
	}

	return out
}

// CodeScanningAlerts answers r's code scanning read.
func (g sampleGitHub) CodeScanningAlerts(_ context.Context, r repo.Name, _ string) (*github.AlertList[github.CodeScanningAlert], error) {
	return answer(g.set.code, r, "code")
}

// SecretScanningAlerts answers r's secret scanning read: the generic types' when types are
// named, the default list's otherwise.
func (g sampleGitHub) SecretScanningAlerts(
	_ context.Context, r repo.Name, _ string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	if len(types) > 0 {
		if _, ok := g.set.generic[r.Key()]; !ok {
			return &github.AlertList[github.SecretScanningAlert]{Alerts: []github.SecretScanningAlert{}, ETag: `W/"generic"`}, nil
		}

		return answer(g.set.generic, r, "generic")
	}

	return answer(g.set.secrets, r, "secret")
}

// answer is r's list from lists, with an ETag of its own, or the error it answers with; a
// repository the samples don't hold has no list.
func answer[T any](lists map[string]sampleList[T], r repo.Name, kind string) (*github.AlertList[T], error) {
	l, ok := lists[r.Key()]
	if !ok {
		return &github.AlertList[T]{Alerts: []T{}, ETag: `W/"` + kind + `-none"`}, nil
	}

	if l.err != nil {
		return nil, l.err
	}

	return &github.AlertList[T]{Alerts: slices.Clone(l.alerts), ETag: `W/"` + kind + `-` + r.Key() + `"`}, nil
}

// sampleRepos is the samples' repositories (secalerts.Repos): their clones, and
// acme-org/infra pinned.
type sampleRepos struct {
	set *sampleSet
}

// Clones lists the samples' clones, whole, each where a clone root of ~/projects would
// put it, which a sample row's drawer names.
func (r sampleRepos) Clones(context.Context) (secalerts.Clones, error) {
	dirs := make(map[string]secalerts.CloneDir, len(r.set.clones))

	for _, clone := range r.set.clones {
		dir := "~/projects/" + clone.Repo
		dirs[clone.Key()] = secalerts.CloneDir{Path: dir, Display: dir}
	}

	return secalerts.Clones{Repos: slices.Clone(r.set.clones), Complete: true, Dirs: dirs}, nil
}

// RepoRules pins the samples' pinned repository, and mutes none.
func (r sampleRepos) RepoRules(context.Context) (reporules.Rules, error) {
	return reporules.Rules{Pinned: slices.Clone(r.set.pinned), Muted: []string{}}, nil
}

// sampleManifests is the samples' clones' Go requirements (secalerts.Manifests), read as
// the samples go in.
type sampleManifests struct {
	set *sampleSet
}

// GoClones returns them.
func (m sampleManifests) GoClones(context.Context) (secalerts.GoClones, error) {
	return secalerts.GoClones{Clones: slices.Clone(m.set.goClones), ReadAt: m.set.now}, nil
}

// sampleSessions is the samples' session running (secalerts.Sessions).
type sampleSessions struct {
	set *sampleSet
}

// Live returns the session running in the fix's task worktree.
func (s sampleSessions) List(context.Context) ([]secalerts.AgentSession, error) {
	return slices.Clone(s.set.sessions), nil
}

// Checklist returns nothing: a sample's session said nothing, and no batch's follower reads
// one while samples stand in.
func (s sampleSessions) Checklist(context.Context, string) (string, bool, error) {
	return "", false, nil
}

// sampleItems is the samples' pull requests in the inbox (secalerts.Items).
type sampleItems struct {
	set *sampleSet
}

// Pulls returns them.
func (i sampleItems) Pulls(context.Context) ([]secalerts.InboxPull, error) {
	return slices.Clone(i.set.pulls), nil
}

// pullOf is r's pull request number as the samples hold it, read by its number: one an
// alert's update named, or one it names no more (byNumber).
func (s *sampleSet) pullOf(r repo.Name, number int) (github.AlertPull, bool) {
	if p, ok := s.byNumber[r.Key()][number]; ok {
		return p, true
	}

	for _, alert := range s.dependabot[r.Key()].Alerts {
		if p := alert.DependabotPull; p != nil && p.Number == number {
			return *p, true
		}
	}

	return github.AlertPull{}, false
}
