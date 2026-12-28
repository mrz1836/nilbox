package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The Security tab's Dependabot read (SecurityAlerts) asks about each repository under
// securityRepoPrefix and its index, as in r0, and about whether its alerts are on under
// securityEnabledPrefix and the same index, as in e0, apart, since GitHub may refuse that
// field, which can't be null, and would null the whole repository with it. Each fix branch
// asked about in a repository is under securityFixPrefix and its index, as in f0, and each
// pull request read by its number under securityPullPrefix and its index, as in p0.
//
// A repository is one connection of at most securityAlertsMax open alerts, and each fix
// branch one more of a single pull request; a pull request read by its number is an object,
// no connection. GitHub prices a query at a point per hundred connections, whatever each
// one's first asks for, so a page of a hundred alerts costs what a page of thirty did. So a
// query holds at most securityBatch repositories and at most securityConnections
// connections, and a repository whose fix branches alone pass that is asked about in a
// query of its own, which costs more. Measured in November 2026, all 99 of a fleet's
// repositories in one such query cost 1 point. At most securityParallel queries are in
// flight, and one GitHub gives up on as too slow is halved (sendHalving), as the release
// queries are.
//
// A repository with more open alerts than one page holds has the rest read in page queries
// (securitypages.go), at most securityBatch repositories a query, a connection each, until
// none has a next page or each has had securityPagesMax pages read, its first included.
const (
	securityBatch         = 50
	securityConnections   = 100
	securityParallel      = statesParallel
	securityAlertsMax     = 100
	securityPagesMax      = 10
	securityRepoPrefix    = "r"
	securityEnabledPrefix = "e"
	securityFixPrefix     = "f"
	securityPullPrefix    = "p"
)

// securityAlertsSelection is what the Dependabot read asks of a page of a repository's open
// alerts, the first page and every page after it alike: how many are open, whether more
// follow and where the next page starts, and each alert on the page.
const securityAlertsSelection = `totalCount
    pageInfo { hasNextPage endCursor }
    nodes { ...SecurityAlertFields }`

// securityAlertFragment is what the Dependabot read asks of each open alert: its advisory,
// the vulnerable package and versions, the manifest that requires it, and what Dependabot
// did about it (its pull request, with its checks' overall state, an object that adds no
// connection, or why it couldn't open one).
const securityAlertFragment = `
fragment SecurityAlertFields on RepositoryVulnerabilityAlert {
  number createdAt vulnerableManifestPath vulnerableRequirements dependencyScope
  securityAdvisory { ghsaId summary severity permalink identifiers { type value } }
  securityVulnerability { vulnerableVersionRange package { name ecosystem } firstPatchedVersion { identifier } }
  dependabotUpdate { pullRequest { number state mergedAt headRefName statusCheckRollup { state } } error { errorType title } }
}
`

// securityRepoFragment is what the Dependabot read asks of each repository, with
// securityAlertsMax and securityAlertsSelection in place of its verbs: whether it is
// archived, the viewer's access to it (viewerPermission, which can be null, so a refusal of
// it nulls nothing else, and which adds no connection), its default branch's newest commit,
// and the first page of its open alerts.
const securityRepoFragment = `
fragment SecurityRepoFields on Repository {
  isArchived viewerPermission
  defaultBranchRef { target { oid } }
  vulnerabilityAlerts(states: OPEN, first: %d) {
    %s
  }
}
`

// securityFixField is what the Dependabot read asks of one fix branch, with its alias and
// its name, written by graphQLString, in place of its verbs: the newest pull request whose
// head branch has that name, with whether it came from another repository (a fork), its
// checks' overall state, and its review decision.
const securityFixField = "    %s: pullRequests(headRefName: %s, first: 1, orderBy: {field: CREATED_AT, direction: DESC}) " +
	"{ nodes { number state mergedAt isCrossRepository statusCheckRollup { state } reviewDecision } }\n"

// securityPullField is what the Dependabot read asks of one pull request it reads by its
// number, with its alias and its number in place of its verbs: an alert's Dependabot pull
// request the caller knows of, which the alert's update may no longer name, as once it
// merged and before GitHub closed the alert. An object, so it adds no connection.
const securityPullField = "    %s: pullRequest(number: %d) { number state mergedAt headRefName statusCheckRollup { state } }\n"

// The types of an advisory's identifiers, as GitHub names them.
const (
	identifierCVE  = "CVE"
	identifierGHSA = "GHSA"
)

// githubWebURL is GitHub's website, which an alert's page is on.
const githubWebURL = "https://github.com"

// AlertsRead says how SecurityAlerts' read of one repository went.
type AlertsRead string

// How the read of one repository's Dependabot alerts went.
const (
	// AlertsListed is a repository GitHub answered with its open alerts listed, none
	// among them when none are open (or Dependabot alerts are off: RepoAlerts.Enabled).
	// RepoAlerts.Partial says when GitHub left part of the list unanswered.
	AlertsListed AlertsRead = "listed"

	// AlertsRepoNotFound is a repository GitHub could not resolve, or hides from the
	// token: its alias came back null with a NOT_FOUND error, or with no error at all. A
	// name that can't be a repository's (repo.Name.Valid) is never asked about, and reads
	// as one too.
	AlertsRepoNotFound AlertsRead = "not-found"

	// AlertsRefused is a repository GitHub resolved, or says it won't show, but whose
	// alerts it refused: an error on a field under it, as on its alerts for an account
	// without access to them, or a FORBIDDEN on the repository itself, as an
	// organization's SAML single sign-on the token wasn't authorized for. Nothing about its
	// alerts is known, which is never the same as none.
	AlertsRefused AlertsRead = "refused"

	// AlertsNeedScope is a repository whose alerts GitHub refused for want of a scope the
	// token lacks (INSUFFICIENT_SCOPES), which RepoAlerts.Problem names in GitHub's words:
	// refused, but for a reason `gh auth refresh -s <scope>` mends. A whole query refused so,
	// beside others GitHub answered, reads as this for each repository it asked about.
	AlertsNeedScope AlertsRead = "needs-scope"

	// AlertsFailed is a repository whose query failed for a reason not about it alone, as
	// GitHub erring on the whole query, its rate limit, or the network, while another
	// query of the same read went through: nothing about its alerts is known, which is never
	// the same as none. RepoAlerts.Problem says why, in words for the user.
	AlertsFailed AlertsRead = "failed"
)

// AlertsSetting is whether Dependabot alerts are on for a repository, as far as GitHub
// said.
type AlertsSetting string

// Whether Dependabot alerts are on for a repository.
const (
	// AlertsTurnedOn and AlertsTurnedOff are what GitHub said
	// (hasVulnerabilityAlertsEnabled).
	AlertsTurnedOn  AlertsSetting = "on"
	AlertsTurnedOff AlertsSetting = "off"

	// AlertsSettingUnknown is a repository GitHub didn't say it of: one it refused the
	// setting of, as it may to an account without admin rights, couldn't resolve, or that
	// was never asked about.
	AlertsSettingUnknown AlertsSetting = "unknown"
)

// RepoAlerts is what SecurityAlerts read of one repository: Dependabot's open alerts on
// it, what Dependabot did about each, and the pull requests of the fix branches asked
// about.
type RepoAlerts struct {
	// Repo is the repository, as it was asked about.
	Repo repo.Name

	// Read says how the read went. The fields from Archived on hold GitHub's answer only
	// when it is AlertsListed; otherwise they are zero, and Alerts and FixPulls empty.
	Read AlertsRead

	// Problem is GitHub's own words for a read that isn't AlertsListed, or that is but
	// Partial; "" when it gave none.
	Problem string

	// Partial reports a listed repository GitHub left part of unanswered: an error under
	// it, as on one of its alerts or a fix branch, an alert it left null or without an
	// advisory, which is never kept, or fewer alerts than its own count; a page after the
	// first that failed or erred; or a count that changed between pages, which can shift a
	// page's cursor past an alert still open. Alerts and FixPulls hold what did come back,
	// so a caller shows them but never takes an alert missing from them for one closed, nor
	// a fix branch missing for one without a pull request.
	Partial bool

	// Enabled is whether Dependabot alerts are on, read apart from the rest, so GitHub
	// refusing it leaves the alerts readable: a repository with them off lists none, which
	// says nothing of what is open in it.
	Enabled AlertsSetting

	// Archived reports an archived repository.
	Archived bool

	// ViewerPermission is the viewer's access to the repository, as GitHub words it (ADMIN,
	// MAINTAIN, WRITE, TRIAGE, or READ), "" when it didn't say: GitHub shows a repository's
	// secret scanning alerts to its admins, so a refused read of them elsewhere is expected.
	// Unlike the fields above, it is read whenever the repository resolved, its alerts
	// refused or not.
	ViewerPermission string

	// DefaultBranchOID is the default branch's newest commit, "" for an empty repository.
	DefaultBranchOID string

	// Alerts are the open alerts GitHub listed, every page of them up to securityPagesMax
	// pages of a hundred, in GitHub's order, each once, with its advisory's GHSA ID. Never
	// nil.
	Alerts []DependabotAlert

	// Open is how many open alerts GitHub counts (totalCount) on the first page, and
	// Truncated reports more open than the read lists (pageInfo.hasNextPage) once it has
	// read securityPagesMax pages, or GitHub gave a next page no cursor, or a page after the
	// first couldn't be read (which is Partial too): the rest are on GitHub alone.
	Open      int
	Truncated bool

	// FixPulls holds, by the fix branch's name, the newest pull request from it in the
	// repository itself. A branch with none is left out, and so is one whose newest pull
	// request came from a fork, which is never taken for the fix's. Never nil.
	FixPulls map[string]AlertPull

	// Pulls holds, by number, the pull requests the read was asked to read by their number
	// (an alert's Dependabot pull request its update may no longer name) that GitHub
	// answered. One it couldn't find, or answered null, is left out, and an error about one
	// says nothing of the alerts: the read stays whole. Never nil.
	Pulls map[int]AlertPull
}

// DependabotAlert is one open Dependabot alert on a repository.
type DependabotAlert struct {
	// Number is the alert's number in its repository, CreatedAt when GitHub raised it, and
	// URL its page on GitHub.
	Number    int
	CreatedAt time.Time
	URL       string

	// GHSA is the advisory's GitHub ID, as GHSA-xxxx-xxxx-xxxx, never "", and CVEs its CVE
	// IDs, none when it has none (never nil). Summary is its one line, Severity its
	// severity as GitHub's GraphQL names it (CRITICAL, HIGH, MODERATE, or LOW), and
	// AdvisoryURL its page on GitHub.
	GHSA        string
	CVEs        []string
	Summary     string
	Severity    string
	AdvisoryURL string

	// Package and Ecosystem name the vulnerable package, as golang.org/x/net and GO.
	// VulnerableRange is the versions the advisory covers, as GitHub writes them (< 0.31.0,
	// or >= 1.0.0, < 1.2.3), and PatchedVersion the first that is fixed, "" when none is.
	Package         string
	Ecosystem       string
	VulnerableRange string
	PatchedVersion  string

	// ManifestPath is the manifest that requires the package (go.mod, web/package.json),
	// Requirements what it requires there (= 0.30.0), and Scope whether it is a RUNTIME or
	// a DEVELOPMENT dependency, "" when GitHub doesn't say.
	ManifestPath string
	Requirements string
	Scope        string

	// DependabotPull is the pull request Dependabot opened for the alert, nil when it
	// opened none, and DependabotError why it couldn't open one, nil when it didn't say.
	DependabotPull  *AlertPull
	DependabotError *DependabotError
}

// AlertPull is a pull request an alert's read names: Dependabot's for an alert, or the
// newest from a fix branch.
type AlertPull struct {
	Number int

	// State is StateOpen, StateClosed, or StateMerged, and MergedAt when it merged, zero
	// unless it did.
	State    string
	MergedAt time.Time

	// HeadRef is its head branch's name.
	HeadRef string

	// Checks is GitHub's overall result of its head commit's checks (statusCheckRollup's
	// state: SUCCESS, FAILURE, ERROR, PENDING, or EXPECTED), "" when it has none. Review is
	// its review decision (APPROVED, CHANGES_REQUESTED, or REVIEW_REQUIRED), read of a fix
	// branch's pull request alone, "" when none is required.
	Checks string
	Review string
}

// DependabotError is why Dependabot couldn't open a pull request for an alert, in its own
// words: its type (as security_update_not_possible) and its one-line title.
type DependabotError struct {
	Type  string
	Title string
}

// DependabotAlertURL is the page of alert number of repository r on GitHub.
func DependabotAlertURL(r repo.Name, number int) string {
	return githubWebURL + "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/security/dependabot/" +
		strconv.Itoa(number)
}

// SecurityURL is repository r's Security page on GitHub, or with a list (dependabot,
// code-scanning, or secret-scanning, as the page's own path names them), that list of its
// alerts, its open ones as GitHub shows them first.
func SecurityURL(r repo.Name, list string) string {
	out := githubWebURL + "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/security"
	if list == "" {
		return out
	}

	return out + "/" + url.PathEscape(list)
}

// AdvisoryURL is the page of repository r's own security advisory ghsa (a GHSA ID) on
// GitHub, where the pull requests of its temporary private fork are merged.
func AdvisoryURL(r repo.Name, ghsa string) string {
	return githubWebURL + "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/security/advisories/" +
		url.PathEscape(ghsa)
}

// PullURL is the page of pull request number of repository r on GitHub, for one an alert's
// read names that the inbox doesn't hold.
func PullURL(r repo.Name, number int) string {
	return githubWebURL + "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/pull/" + strconv.Itoa(number)
}

// SecurityAlerts reads, for each repository, Dependabot's open alerts on it, a hundred a
// page, up to securityPagesMax pages, with what Dependabot did about each, whether its
// alerts are on, whether it is archived, and its default branch's newest commit; for each
// fix branch fixBranches names under the repository's Key, the newest pull request from
// that branch; and each pull request pulls names by number under the repository's Key,
// read whatever the alerts' updates name, which adds no connection. The answers are keyed
// by each repository's Key, and every repository asked about has one, which says how its
// read went (RepoAlerts.Read and Partial), so a repository GitHub can't resolve, won't show
// the alerts of, or answered in part is never taken for one with fewer open; a repository
// named twice is asked about once.
//
// A query that fails for a reason not about one repository leaves its repositories
// AlertsFailed, or AlertsNeedScope when GitHub refused it for want of a scope, while the
// other queries' answers stand, so one bad query never keeps the rest of a fleet from being
// read; a page after the first that fails leaves its repositories Partial. The call fails
// as a whole only when ctx ends, or when every query failed, as for GitHub down or a token
// it refused: then its error is the first query's, and one GitHub refused for want of a
// scope matches ErrScopeRefused too. The repositories are asked about at most 50 to a
// query, and at most a hundred connections, so 99 without fix branches cost two queries of
// a point each, at most four queries at a time; every request is counted for
// PurposeSecurityDependabot.
func (c *Client) SecurityAlerts(
	ctx context.Context, tok Token, repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
) (map[string]RepoAlerts, error) {
	ctx = WithPurpose(ctx, PurposeSecurityDependabot)
	asks, out := securityAsks(repos, fixBranches, pulls)

	answers, err := c.readSecurityBatches(ctx, tok, asks)
	if err != nil {
		return nil, Redact(err, tok)
	}

	if err = c.readAlertPages(ctx, tok, answers); err != nil {
		return nil, Redact(err, tok)
	}

	for key, answer := range answers {
		out[key] = answer.alerts
	}

	return out, nil
}

// securityAnswer is one repository's answer as the Dependabot read builds it: what the
// caller gets, and where its next page of alerts starts, "" when none is to be read.
type securityAnswer struct {
	alerts RepoAlerts
	cursor string
}

// readSecurityBatches sends asks in queries (securityChunks), side by side, each halved
// when GitHub gives up on it as too slow, and returns every answer by repository key. A
// query that fails answers each of its repositories as failedAlerts says; the call fails
// only when ctx ends, or when every query failed, with the first query's error.
func (c *Client) readSecurityBatches(ctx context.Context, tok Token, asks []securityAsk) (map[string]securityAnswer, error) {
	chunks := securityChunks(asks)
	failures := make([]error, len(chunks))

	answers, err := fanOut(ctx, indexes(len(chunks)), securityParallel,
		func(ctx context.Context, i int) (map[string]securityAnswer, error) {
			answer, err := sendHalving(ctx, chunks[i], func(ctx context.Context, asks []securityAsk) (map[string]securityAnswer, error) {
				return c.fetchSecurityAlerts(ctx, tok, asks)
			})
			if err == nil || ctx.Err() != nil {
				return answer, err
			}

			failures[i] = err

			return failedAlerts(chunks[i], Redact(err, tok)), nil
		})
	if err != nil {
		return nil, err
	}

	if len(chunks) > 0 && !slices.Contains(failures, nil) {
		return nil, failures[0]
	}

	return answers, nil
}

// indexes are 0 to n-1, in order.
func indexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}

	return out
}

// failedAlerts answers each repository of asks, whose query failed with err: AlertsNeedScope
// when GitHub refused it for want of a scope, AlertsFailed otherwise, each with err's words.
func failedAlerts(asks []securityAsk, err error) map[string]securityAnswer {
	read := AlertsFailed
	if errors.Is(err, ErrScopeRefused) {
		read = AlertsNeedScope
	}

	out := make(map[string]securityAnswer, len(asks))

	for _, ask := range asks {
		answer := emptyRepoAlerts(ask.repo, read)
		answer.Problem = uierr.Message(err)
		out[ask.repo.Key()] = securityAnswer{alerts: answer}
	}

	return out
}

// securityAsk is one repository a Dependabot query asks about, with its fix branches and
// the pull requests it reads by number.
type securityAsk struct {
	repo     repo.Name
	branches []string
	pulls    []int
}

// connections is how many connections asking about a's repository adds to a query: its
// alerts, and one per fix branch; a pull request read by number is an object, none.
func (a securityAsk) connections() int {
	return 1 + len(a.branches)
}

// securityAsks returns what the Dependabot read asks about repos: each repository once,
// with the fix branches fixBranches and the pull requests pulls name under its Key, and
// the answers of those it never asks about, a name that can't be a repository's, which
// read as not found.
func securityAsks(
	repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
) ([]securityAsk, map[string]RepoAlerts) {
	out := map[string]RepoAlerts{}
	asks := make([]securityAsk, 0, len(repos))

	for _, r := range uniqueBy(repos, repo.Name.Key) {
		if !r.Valid() {
			out[r.Key()] = emptyRepoAlerts(r, AlertsRepoNotFound)

			continue
		}

		asks = append(asks, securityAsk{
			repo: r, branches: fixBranchNames(fixBranches[r.Key()]), pulls: pullNumbers(pulls[r.Key()]),
		})
	}

	return asks, out
}

// pullNumbers returns the pull requests a query reads by number: each once, in order, but
// a number no pull request can have.
func pullNumbers(numbers []int) []int {
	return uniqueBy(slices.DeleteFunc(slices.Clone(numbers), func(n int) bool { return n <= 0 }),
		strconv.Itoa)
}

// securityChunks splits asks, in order, into queries of at most securityBatch
// repositories and securityConnections connections, closing a query early when the next
// repository's fix branches would take it past the connections. A repository whose own
// connections pass them is a query by itself.
func securityChunks(asks []securityAsk) [][]securityAsk {
	var out [][]securityAsk

	start, conns := 0, 0

	for i, ask := range asks {
		if i > start && (i-start == securityBatch || conns+ask.connections() > securityConnections) {
			out, start, conns = append(out, asks[start:i]), i, 0
		}

		conns += ask.connections()
	}

	if start < len(asks) {
		out = append(out, asks[start:])
	}

	return out
}

// fixBranchNames returns the fix branches a query asks about: each once, in order, but an
// empty name, and one that isn't valid UTF-8, which a query could only ask about
// rewritten, and so about another branch.
func fixBranchNames(branches []string) []string {
	return uniqueBy(slices.DeleteFunc(slices.Clone(branches), func(b string) bool {
		return b == "" || !utf8.ValidString(b)
	}), func(b string) string { return b })
}

// emptyRepoAlerts is the answer about r that lists nothing, read as read says, its setting
// unknown.
func emptyRepoAlerts(r repo.Name, read AlertsRead) RepoAlerts {
	return RepoAlerts{
		Repo: r, Read: read, Enabled: AlertsSettingUnknown, Alerts: []DependabotAlert{}, FixPulls: map[string]AlertPull{},
		Pulls: map[int]AlertPull{},
	}
}

// fetchSecurityAlerts sends one Dependabot query and returns its answers by repository
// key.
func (c *Client) fetchSecurityAlerts(ctx context.Context, tok Token, asks []securityAsk) (map[string]securityAnswer, error) {
	query, err := securityAlertsQuery(asks)
	if err != nil {
		return nil, err
	}

	resp, _, err := postGraphQL[map[string]json.RawMessage](ctx, c, tok, "security alerts",
		graphQLRequest{Query: query}, aboutOneRepository)
	if err != nil {
		return nil, err
	}

	out := make(map[string]securityAnswer, len(asks))

	for i, ask := range asks {
		alias := batchAlias(securityRepoPrefix, i)

		answer, err := repoAlerts(ask, (*resp.Data)[alias], errorsAbout(resp.Errors, alias))
		if err != nil {
			return nil, fmt.Errorf("%w: decode the security alerts of %s: %w", ErrMalformedResponse, ask.repo, err)
		}

		answer.alerts.Enabled = alertsSetting((*resp.Data)[batchAlias(securityEnabledPrefix, i)])
		out[ask.repo.Key()] = answer
	}

	return out, nil
}

// aboutOneRepository fails a Dependabot query on any GraphQL error but one about a single
// repository, which names one of a repository's aliases first in its path and came with
// the other repositories' data: such an error only leaves that alias, or a field under it,
// null.
func aboutOneRepository(e graphQLError, hasData bool) bool {
	top := e.top()

	return !hasData || (!isBatchAlias(top, securityRepoPrefix) && !isBatchAlias(top, securityEnabledPrefix))
}

// isBatchAlias reports whether name is an alias batchAlias writes with prefix: prefix and
// a decimal index.
func isBatchAlias(name, prefix string) bool {
	index, ok := strings.CutPrefix(name, prefix)
	if !ok || index == "" {
		return false
	}

	for _, c := range index {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}

// errorsAbout returns the errors of errs whose path starts at alias.
func errorsAbout(errs []graphQLError, alias string) []graphQLError {
	var out []graphQLError

	for _, e := range errs {
		if e.top() == alias {
			out = append(out, e)
		}
	}

	return out
}

// alertsSetting reads whether a repository's alerts are on from raw, its answer under its
// setting's alias: unknown when it is null, as when GitHub refused it.
func alertsSetting(raw json.RawMessage) AlertsSetting {
	var answer struct {
		HasVulnerabilityAlertsEnabled *bool `json:"hasVulnerabilityAlertsEnabled"`
	}

	if isNull(raw) || json.Unmarshal(raw, &answer) != nil || answer.HasVulnerabilityAlertsEnabled == nil {
		return AlertsSettingUnknown
	}

	if *answer.HasVulnerabilityAlertsEnabled {
		return AlertsTurnedOn
	}

	return AlertsTurnedOff
}

// repoAlerts reads the answer about ask's repository, raw, given errs, the errors about
// it. A null answer is a repository GitHub couldn't resolve, or refused (unreadRepo); one
// whose alerts are null is one whose alerts it refused; and a listed one with an error
// under it, or alerts it can't keep, is Partial.
func repoAlerts(ask securityAsk, raw json.RawMessage, errs []graphQLError) (securityAnswer, error) {
	if isNull(raw) {
		read, problem := unreadRepo(errs)
		out := emptyRepoAlerts(ask.repo, read)
		out.Problem = problem

		return securityAnswer{alerts: out}, nil
	}

	var r securityRepo
	if err := json.Unmarshal(raw, &r); err != nil {
		return securityAnswer{}, err
	}

	// An error on the viewer's access alone leaves it unknown, and one on a pull request
	// read by its number leaves that one out: neither says anything of the alerts.
	errs = slices.DeleteFunc(slices.Clone(errs), func(e graphQLError) bool {
		return aboutViewerPermission(e) || aboutNumberedPull(e)
	})

	if r.VulnerabilityAlerts == nil {
		out := emptyRepoAlerts(ask.repo, refusedRead(errs))
		out.Problem, out.ViewerPermission = firstProblem(errs), r.ViewerPermission

		return securityAnswer{alerts: out}, nil
	}

	fixes, pulls, err := askedPulls(raw, ask)
	if err != nil {
		return securityAnswer{}, err
	}

	return listedRepoAlerts(ask, r, errs, fixes, pulls), nil
}

// listedRepoAlerts is the answer about ask's repository, r, whose alerts GitHub listed, given
// errs, the errors about it that say something of them, and the pull requests read beside
// them: Partial with an error under it, or alerts it can't keep, and with the cursor of its
// next page when GitHub has one.
func listedRepoAlerts(
	ask securityAsk, r securityRepo, errs []graphQLError, fixes map[string]AlertPull, pulls map[int]AlertPull,
) securityAnswer {
	listed := r.VulnerabilityAlerts
	alerts, dropped := listed.alerts(ask.repo)

	out := RepoAlerts{
		Repo: ask.repo, Read: AlertsListed, Archived: r.IsArchived, ViewerPermission: r.ViewerPermission,
		Alerts: alerts, Open: listed.TotalCount, Truncated: listed.PageInfo.HasNextPage, FixPulls: fixes,
		Pulls:   pulls,
		Partial: len(errs) > 0 || dropped > 0 || len(alerts) < min(listed.TotalCount, securityAlertsMax),
	}

	if out.Partial {
		out.Problem = firstProblem(errs)
	}

	if r.DefaultBranchRef != nil && r.DefaultBranchRef.Target != nil {
		out.DefaultBranchOID = r.DefaultBranchRef.Target.OID
	}

	return securityAnswer{alerts: out, cursor: listed.nextCursor()}
}

// askedPulls reads, from raw, the answer about ask's repository, the pull requests it asked
// about beside its alerts: the newest of each fix branch (fixPulls), and those it read by
// their numbers (numberedPulls).
func askedPulls(raw json.RawMessage, ask securityAsk) (map[string]AlertPull, map[int]AlertPull, error) {
	fixes, err := fixPulls(raw, ask.branches)
	if err != nil {
		return nil, nil, err
	}

	pulls, err := numberedPulls(raw, ask.pulls)
	if err != nil {
		return nil, nil, err
	}

	return fixes, pulls, nil
}

// aboutViewerPermission reports an error on a repository's viewerPermission alone, which
// can be null, so it leaves the rest of the repository as it is.
func aboutViewerPermission(e graphQLError) bool {
	if len(e.Path) != 2 {
		return false
	}

	field, _ := e.Path[1].(string)

	return field == "viewerPermission"
}

// aboutNumberedPull reports an error on a pull request read by its number, or a field of
// one, as one GitHub can't find: it leaves that pull request null, and says nothing of the
// repository's alerts.
func aboutNumberedPull(e graphQLError) bool {
	if len(e.Path) < 2 {
		return false
	}

	field, _ := e.Path[1].(string)

	return isBatchAlias(field, securityPullPrefix)
}

// numberedPulls reads, from raw, a repository's answer, each pull request of numbers, which
// the query read under securityPullPrefix and its index, by its number. One whose answer is
// missing or null, or that has no number, is left out.
func numberedPulls(raw json.RawMessage, numbers []int) (map[int]AlertPull, error) {
	out := make(map[int]AlertPull, len(numbers))
	if len(numbers) == 0 {
		return out, nil
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}

	for j := range numbers {
		answer := fields[batchAlias(securityPullPrefix, j)]
		if isNull(answer) {
			continue
		}

		var p graphQLAlertPull
		if err := json.Unmarshal(answer, &p); err != nil {
			return nil, err
		}

		if pull, ok := p.pull(p.HeadRefName); ok {
			out[pull.Number] = pull
		}
	}

	return out, nil
}

// unreadRepo says why a repository's alias came back null, from errs, the errors about it:
// not found on a NOT_FOUND about the repository itself, or with no error at all; otherwise
// refused (refusedRead), as for a FORBIDDEN on the repository, or an error on a field under
// it that can't be null, which nulls the repository with it. The problem is GitHub's own
// words.
func unreadRepo(errs []graphQLError) (AlertsRead, string) {
	for _, e := range errs {
		if e.Type == errorNotFound && len(e.Path) == 1 {
			return AlertsRepoNotFound, truncate(e.Message)
		}
	}

	if len(errs) == 0 {
		return AlertsRepoNotFound, ""
	}

	return refusedRead(errs), firstProblem(errs)
}

// refusedRead is how a read GitHub refused, with errs, went: for want of a scope when one
// of errs says so, and refused otherwise.
func refusedRead(errs []graphQLError) AlertsRead {
	if scopeRefused(errs) {
		return AlertsNeedScope
	}

	return AlertsRefused
}

// firstProblem is the message of the first of errs, "" when there is none.
func firstProblem(errs []graphQLError) string {
	if len(errs) == 0 {
		return ""
	}

	return truncate(errs[0].Message)
}

// fixPulls reads, from raw, a repository's answer, the newest pull request of each of
// branches, which the query asked about under securityFixPrefix and its index. A branch
// whose answer is missing or null, lists none, or lists one from a fork is left out.
func fixPulls(raw json.RawMessage, branches []string) (map[string]AlertPull, error) {
	out := make(map[string]AlertPull, len(branches))
	if len(branches) == 0 {
		return out, nil
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}

	for j, branch := range branches {
		pull, ok, err := fixPull(fields[batchAlias(securityFixPrefix, j)], branch)
		if err != nil {
			return nil, err
		}

		if ok {
			out[branch] = pull
		}
	}

	return out, nil
}

// fixPull reads answer, a fix branch's connection of pull requests, for its newest pull
// request, whose head branch is branch; ok is false when the answer is missing or null,
// lists none, or lists one from a fork.
func fixPull(answer json.RawMessage, branch string) (AlertPull, bool, error) {
	if isNull(answer) {
		return AlertPull{}, false, nil
	}

	var conn struct {
		Nodes []*struct {
			graphQLAlertPull

			IsCrossRepository bool `json:"isCrossRepository"`
		} `json:"nodes"`
	}

	if err := json.Unmarshal(answer, &conn); err != nil {
		return AlertPull{}, false, err
	}

	if len(conn.Nodes) == 0 || conn.Nodes[0] == nil || conn.Nodes[0].IsCrossRepository {
		return AlertPull{}, false, nil
	}

	pull, ok := conn.Nodes[0].pull(branch)

	return pull, ok, nil
}

// securityAlertsQuery asks about each repository under its own alias, about each of its
// fix branches under one of its own, and about whether its alerts are on under another
// alias of the repository. The repository is written by repoField and each branch by
// graphQLString, so none can break out of its argument; fixBranchNames has already dropped
// every name graphQLString would refuse.
func securityAlertsQuery(asks []securityAsk) (string, error) {
	var b strings.Builder

	b.WriteString("query SecurityAlerts {\n")

	for i, ask := range asks {
		if err := writeSecurityAsk(&b, i, ask); err != nil {
			return "", err
		}
	}

	// The query's own cost, so the API budget counts it; the key is not an alias, so no
	// repository looks it up.
	b.WriteString("  rateLimit { cost }\n}\n")
	fmt.Fprintf(&b, securityRepoFragment, securityAlertsMax, securityAlertsSelection)
	b.WriteString(securityAlertFragment)

	return b.String(), nil
}

// writeSecurityAsk writes the fields that ask about ask's repository, the i-th of its
// query, to b: the repository with its fix branches, and whether its alerts are on.
func writeSecurityAsk(b *strings.Builder, i int, ask securityAsk) error {
	field, err := repoField(batchAlias(securityRepoPrefix, i), ask.repo)
	if err != nil {
		return err
	}

	fmt.Fprintf(b, "  %s {\n    ...SecurityRepoFields\n", field)

	for j, branch := range ask.branches {
		ref, refErr := graphQLString(branch)
		if refErr != nil {
			return fmt.Errorf("encode a fix branch of %s: %w", ask.repo, refErr)
		}

		fmt.Fprintf(b, securityFixField, batchAlias(securityFixPrefix, j), ref)
	}

	for j, number := range ask.pulls {
		fmt.Fprintf(b, securityPullField, batchAlias(securityPullPrefix, j), number)
	}

	b.WriteString("  }\n")

	if field, err = repoField(batchAlias(securityEnabledPrefix, i), ask.repo); err != nil {
		return err
	}

	fmt.Fprintf(b, "  %s { hasVulnerabilityAlertsEnabled }\n", field)

	return nil
}

// securityRepo is one aliased repository of the Dependabot query, its fix branches aside
// (fixPulls reads them). GitHub's nulls decode to zero values, and a null
// vulnerabilityAlerts to nil: alerts GitHub refused.
type securityRepo struct {
	IsArchived       bool   `json:"isArchived"`
	ViewerPermission string `json:"viewerPermission"`
	DefaultBranchRef *struct {
		Target *struct {
			OID string `json:"oid"`
		} `json:"target"`
	} `json:"defaultBranchRef"`
	VulnerabilityAlerts *graphQLVulnerabilityAlerts `json:"vulnerabilityAlerts"`
}

// graphQLVulnerabilityAlerts is a repository's open alerts, a page of them, how many there
// are, and where the next page starts.
type graphQLVulnerabilityAlerts struct {
	TotalCount int `json:"totalCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []*graphQLVulnerabilityAlert `json:"nodes"`
}

// nextCursor is where the page after this one starts, "" when GitHub has none, or gave no
// cursor for it, or one that isn't valid UTF-8, which no query could send back as it is.
func (a *graphQLVulnerabilityAlerts) nextCursor() string {
	if !a.PageInfo.HasNextPage || !utf8.ValidString(a.PageInfo.EndCursor) {
		return ""
	}

	return a.PageInfo.EndCursor
}

// alerts converts the page's alerts on repository r, and counts those it drops: a null
// node, and one without a number or an advisory's GHSA ID, which no card can be made of.
func (a *graphQLVulnerabilityAlerts) alerts(r repo.Name) (alerts []DependabotAlert, dropped int) {
	alerts = make([]DependabotAlert, 0, len(a.Nodes))

	for _, n := range a.Nodes {
		if n == nil || n.Number <= 0 {
			dropped++

			continue
		}

		if alert := n.alert(r); alert.GHSA != "" {
			alerts = append(alerts, alert)
		} else {
			dropped++
		}
	}

	return alerts, dropped
}

// graphQLVulnerabilityAlert is one Dependabot alert. GitHub's nulls decode to zero values,
// and a null object to nil.
type graphQLVulnerabilityAlert struct {
	Number                 int                      `json:"number"`
	CreatedAt              time.Time                `json:"createdAt"`
	VulnerableManifestPath string                   `json:"vulnerableManifestPath"`
	VulnerableRequirements string                   `json:"vulnerableRequirements"`
	DependencyScope        string                   `json:"dependencyScope"`
	SecurityAdvisory       *graphQLAdvisory         `json:"securityAdvisory"`
	SecurityVulnerability  *graphQLVulnerability    `json:"securityVulnerability"`
	DependabotUpdate       *graphQLDependabotUpdate `json:"dependabotUpdate"`
}

// alert converts the alert, one of repository r's.
func (n *graphQLVulnerabilityAlert) alert(r repo.Name) DependabotAlert {
	out := DependabotAlert{
		Number: n.Number, CreatedAt: n.CreatedAt.UTC(), URL: DependabotAlertURL(r, n.Number), CVEs: []string{},
		ManifestPath: n.VulnerableManifestPath, Requirements: n.VulnerableRequirements, Scope: n.DependencyScope,
	}

	n.SecurityAdvisory.addTo(&out)
	n.SecurityVulnerability.addTo(&out)
	n.DependabotUpdate.addTo(&out)

	return out
}

// graphQLAdvisory is an alert's advisory.
type graphQLAdvisory struct {
	GHSAID      string `json:"ghsaId"`
	Summary     string `json:"summary"`
	Severity    string `json:"severity"`
	Permalink   string `json:"permalink"`
	Identifiers []struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"identifiers"`
}

// addTo sets what the advisory says on alert: its IDs, its GHSA ID read from its
// identifiers when ghsaId is empty, its summary, severity, and page. A nil advisory says
// nothing.
func (a *graphQLAdvisory) addTo(alert *DependabotAlert) {
	if a == nil {
		return
	}

	alert.GHSA, alert.Summary, alert.Severity, alert.AdvisoryURL = a.GHSAID, a.Summary, a.Severity, a.Permalink

	for _, id := range a.Identifiers {
		switch {
		case id.Value == "":
		case id.Type == identifierGHSA && alert.GHSA == "":
			alert.GHSA = id.Value
		case id.Type == identifierCVE && !slices.Contains(alert.CVEs, id.Value):
			alert.CVEs = append(alert.CVEs, id.Value)
		}
	}
}

// graphQLVulnerability is the vulnerable package of an alert, and its versions.
type graphQLVulnerability struct {
	VulnerableVersionRange string `json:"vulnerableVersionRange"`
	Package                struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	} `json:"package"`
	FirstPatchedVersion *struct {
		Identifier string `json:"identifier"`
	} `json:"firstPatchedVersion"`
}

// addTo sets the package and its versions on alert. A nil vulnerability says nothing.
func (v *graphQLVulnerability) addTo(alert *DependabotAlert) {
	if v == nil {
		return
	}

	alert.Package, alert.Ecosystem, alert.VulnerableRange = v.Package.Name, v.Package.Ecosystem, v.VulnerableVersionRange

	if v.FirstPatchedVersion != nil {
		alert.PatchedVersion = v.FirstPatchedVersion.Identifier
	}
}

// graphQLDependabotUpdate is what Dependabot did about an alert: its pull request, or why
// it couldn't open one.
type graphQLDependabotUpdate struct {
	PullRequest *graphQLAlertPull `json:"pullRequest"`
	Error       *struct {
		ErrorType string `json:"errorType"`
		Title     string `json:"title"`
	} `json:"error"`
}

// addTo sets Dependabot's pull request and error on alert. A nil update says nothing.
func (u *graphQLDependabotUpdate) addTo(alert *DependabotAlert) {
	if u == nil {
		return
	}

	if u.PullRequest != nil {
		if pull, ok := u.PullRequest.pull(u.PullRequest.HeadRefName); ok {
			alert.DependabotPull = &pull
		}
	}

	if u.Error != nil {
		alert.DependabotError = &DependabotError{Type: u.Error.ErrorType, Title: u.Error.Title}
	}
}

// graphQLAlertPull is a pull request an alert's read names. HeadRefName is asked of
// Dependabot's and of one read by its number alone; a fix branch's is the branch asked
// about. ReviewDecision is asked of a fix branch's alone.
type graphQLAlertPull struct {
	Number            int        `json:"number"`
	State             string     `json:"state"`
	MergedAt          *time.Time `json:"mergedAt"`
	HeadRefName       string     `json:"headRefName"`
	ReviewDecision    string     `json:"reviewDecision"`
	StatusCheckRollup *struct {
		State string `json:"state"`
	} `json:"statusCheckRollup"`
}

// pull converts the pull request, whose head branch is headRef; ok is false for one
// without a number.
func (p *graphQLAlertPull) pull(headRef string) (AlertPull, bool) {
	if p.Number <= 0 {
		return AlertPull{}, false
	}

	out := AlertPull{Number: p.Number, State: p.State, HeadRef: headRef, Review: p.ReviewDecision}
	if p.StatusCheckRollup != nil {
		out.Checks = p.StatusCheckRollup.State
	}

	if p.MergedAt != nil {
		out.MergedAt = p.MergedAt.UTC()
	}

	return out, true
}
