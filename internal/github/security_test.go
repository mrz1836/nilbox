package github_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
)

// The names the fake GitHub counts its requests by.
const (
	graphQLCall        = "graphql"
	codeScanningCall   = "code-scanning"
	secretScanningCall = "secret-scanning"
)

// Two ETags of one answer: as a 200 gives it, and as a 304 echoes it.
const (
	scanWeakETag   = `W/"5ca1ab1e0042"`
	scanStrongETag = `"5ca1ab1e0042"`
)

// spend is one budget reading a client's answer carried, what its request spent, and what
// it was sent for.
type spend struct {
	resource string
	spent    int
	purpose  github.Purpose
}

// spends is a RateObserver that keeps every reading.
type spends struct {
	mu  sync.Mutex
	got []spend
}

func (s *spends) ObserveRate(reading github.RateReading, spent int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.got = append(s.got, spend{resource: reading.Resource, spent: spent, purpose: reading.Purpose})
}

// all returns the readings kept, in order.
func (s *spends) all() []spend {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.got)
}

// spentOn is what the readings s kept spent, when every one was counted for purpose, and -1
// when any was counted for anything else.
func spentOn(s *spends, purpose github.Purpose) int {
	total := 0

	for _, got := range s.all() {
		if got.purpose != purpose {
			return -1
		}

		total += got.spent
	}

	return total
}

// scanRequest is what the fake GitHub received of a REST read.
type scanRequest struct {
	path, query, ifNoneMatch string
}

// securityGitHub is a fake GitHub for the security reads: it counts each request by kind,
// keeps every GraphQL query and REST read it was sent, and answers with respond, under
// the budget headers GitHub sends with every answer.
type securityGitHub struct {
	calls githubtest.Calls

	mu      sync.Mutex
	queries []string
	reads   []scanRequest
}

// addQuery records a GraphQL request that sent query.
func (g *securityGitHub) addQuery(query string) {
	g.calls.Add(graphQLCall)

	g.mu.Lock()
	defer g.mu.Unlock()

	g.queries = append(g.queries, query)
}

// addRead records r, a REST read.
func (g *securityGitHub) addRead(r *http.Request) {
	kind := codeScanningCall
	if strings.Contains(r.URL.Path, "/secret-scanning/") {
		kind = secretScanningCall
	}

	g.calls.Add(kind)

	g.mu.Lock()
	defer g.mu.Unlock()

	g.reads = append(g.reads, scanRequest{path: r.URL.Path, query: r.URL.RawQuery, ifNoneMatch: r.Header.Get("If-None-Match")})
}

// sent returns the GraphQL queries and REST reads received, in order.
func (g *securityGitHub) sent() ([]string, []scanRequest) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return slices.Clone(g.queries), slices.Clone(g.reads)
}

// securityClient starts a fake GitHub that answers with respond, given what was sent: the
// query of a GraphQL request, "" for a REST one. It returns a client pointed at it, the
// fake, and the client's budget readings.
func securityClient(
	t *testing.T, respond func(w http.ResponseWriter, r *http.Request, query string),
) (*github.Client, *securityGitHub, *spends) {
	t.Helper()

	fake := &securityGitHub{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)

		query := ""
		resource := "core"

		switch r.URL.Path {
		case "/graphql":
			var body struct {
				Query string `json:"query"`
			}

			assert.NoError(t, json.Unmarshal(raw, &body))

			query, resource = body.Query, "graphql"
			fake.addQuery(query)
		default:
			fake.addRead(r)
		}

		w.Header().Set("X-Ratelimit-Resource", resource)
		w.Header().Set("X-Ratelimit-Limit", "5000")
		w.Header().Set("X-Ratelimit-Remaining", "4900")
		w.Header().Set("X-Ratelimit-Used", "100")
		w.Header().Set("X-Ratelimit-Reset", strconv.FormatInt(time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC).Unix(), 10))

		respond(w, r, query)
	}))
	t.Cleanup(srv.Close)

	rates := &spends{}

	return &github.Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: "test-agent/0.0.1", Rates: rates}, fake, rates
}

// answerWith writes body as a 200 with headers.
func answerWith(w http.ResponseWriter, status int, body string, headers map[string]string) {
	for k, v := range headers {
		w.Header().Set(k, v)
	}

	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// tok is the token every test client sends.
func tok() github.Token {
	return github.NewToken(githubtest.Token)
}

// nov is a time in November 2026, UTC, to the second.
func nov(day, hour, minute, second int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, second, 0, time.UTC)
}

func TestSecurityAlertsReadsEachRepository(t *testing.T) {
	t.Parallel()

	client, fake, rates := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusOK, string(githubtest.SecurityAlertsAnswer()), nil)
	})

	repos := githubtest.SecurityRepos()

	// The caller's own purpose never hides what the read is for.
	ctx := github.WithPurpose(t.Context(), github.PurposeInbox)

	got, err := client.SecurityAlerts(ctx, tok(), repos, githubtest.SecurityFixBranches())
	require.NoError(t, err)

	queries, _ := fake.sent()
	require.Len(t, queries, 1, "six repositories are one query")
	assert.Contains(t, queries[0], `r0: repository(owner: "acme-org", name: "example-repo") {`)
	assert.Contains(t, queries[0], `f2: pullRequests(headRefName: "worktree-sec-lib-2026-11-28", first: 1,`)
	assert.Contains(t, queries[0], `r4: repository(owner: "octo-user", name: "busy-repo") {
    ...SecurityRepoFields
    f0: pullRequests(headRefName: "worktree-sec-crypto-2026-11-25", first: 1,`)
	assert.Contains(t, queries[0], `r5: repository(owner: "octo-org", name: "example-repo") {
    ...SecurityRepoFields
  }`)

	assert.Equal(t, 1, spentOn(rates, github.PurposeSecurityDependabot), "the query costs what it reports, for the Dependabot read")

	require.Len(t, got, len(repos), "every repository asked about has an answer")

	assert.Equal(t, github.RepoAlerts{
		Repo: repos[0], Read: github.AlertsListed, Enabled: true,
		DefaultBranchOID: "1111111111111111111111111111111111111111", Open: 3,
		Alerts: []github.DependabotAlert{
			{
				Number: 7, CreatedAt: nov(20, 9, 15, 0),
				GHSA: "GHSA-2c7w-hx9m-q4vf", CVEs: []string{"CVE-2026-41234"},
				Summary: "Excessive memory use in an HTTP/2 server", Severity: "HIGH",
				AdvisoryURL: "https://github.com/advisories/GHSA-2c7w-hx9m-q4vf",
				Package:     "golang.org/x/net", Ecosystem: "GO", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0",
				ManifestPath: "go.mod", Requirements: "= 0.30.0", Scope: "RUNTIME",
				DependabotPull: &github.AlertPull{
					Number: 12, State: github.StateOpen, HeadRef: "dependabot/go_modules/golang.org/x/net-0.31.0",
				},
			},
			{
				Number: 8, CreatedAt: nov(27, 14, 2, 30),
				GHSA: "GHSA-8m4q-rv3w-p9jc", CVEs: []string{"CVE-2026-50011"},
				Summary: "Code injection when parsing untrusted documents", Severity: "CRITICAL",
				AdvisoryURL: "https://github.com/advisories/GHSA-8m4q-rv3w-p9jc",
				Package:     "example-yaml", Ecosystem: "NPM", VulnerableRange: "< 2.4.1", PatchedVersion: "2.4.1",
				ManifestPath: "web/package-lock.json", Requirements: "= 2.3.0", Scope: "DEVELOPMENT",
				DependabotError: &github.DependabotError{
					Type: "security_update_not_possible", Title: "Dependabot cannot update example-yaml to a non-vulnerable version",
				},
			},
			{
				Number: 9, CreatedAt: nov(28, 8, 0, 0),
				GHSA: "GHSA-w5xh-c3jq-7f2r", CVEs: []string{},
				Summary: "Unbounded recursion in the template parser", Severity: "LOW",
				AdvisoryURL: "https://github.com/advisories/GHSA-w5xh-c3jq-7f2r",
				Package:     "github.com/acme-org/example-lib", Ecosystem: "GO", VulnerableRange: ">= 1.0.0, < 1.2.3",
				ManifestPath: "go.mod", Requirements: "= 1.1.0",
			},
		},
		FixPulls: map[string]github.AlertPull{
			"worktree-sec-net-2026-11-20": {
				Number: 45, State: github.StateMerged, MergedAt: nov(21, 12, 18, 2), HeadRef: "worktree-sec-net-2026-11-20",
			},
			"worktree-sec-yaml-2026-11-27": {Number: 46, State: github.StateOpen, HeadRef: "worktree-sec-yaml-2026-11-27"},
		},
	}, got[repos[0].Key()], "a null node is dropped, and a fix branch with no pull request is left out")

	assert.Equal(t, github.RepoAlerts{
		Repo: repos[1], Read: github.AlertsListed, Archived: true,
		Alerts: []github.DependabotAlert{}, FixPulls: map[string]github.AlertPull{},
	}, got[repos[1].Key()], "alerts off list none, and say so")

	assert.Equal(t, github.RepoAlerts{
		Repo: repos[2], Read: github.AlertsRepoNotFound,
		Problem: "Could not resolve to a Repository with the name 'acme-org/gone-repo'.",
		Alerts:  []github.DependabotAlert{}, FixPulls: map[string]github.AlertPull{},
	}, got[repos[2].Key()], "a repository GitHub can't resolve is told apart from one with none open")

	assert.Equal(t, github.RepoAlerts{
		Repo: repos[3], Read: github.AlertsRefused, Problem: "Resource not accessible by personal access token",
		Alerts: []github.DependabotAlert{}, FixPulls: map[string]github.AlertPull{},
	}, got[repos[3].Key()], "alerts GitHub refused are unknown, never none")

	busy := got[repos[4].Key()]
	assert.Equal(t, github.AlertsListed, busy.Read)
	assert.True(t, busy.Truncated, "more open than the read lists")
	assert.Equal(t, 42, busy.Open)
	require.Len(t, busy.Alerts, 1)
	assert.Equal(t, "MODERATE", busy.Alerts[0].Severity)
	assert.Nil(t, busy.Alerts[0].DependabotPull)
	assert.Empty(t, busy.FixPulls, "a fork's pull request is never taken for the fix's")
	assert.NotNil(t, busy.FixPulls)

	sso := got[repos[5].Key()]
	assert.Equal(t, github.AlertsRefused, sso.Read, "a repository the organization's single sign-on hides is refused")
	assert.Contains(t, sso.Problem, "SAML enforcement")
}

// repositoryAliases finds each repository a Dependabot query asks about, by its alias.
var repositoryAliases = regexp.MustCompile(`(r\d+): repository\(owner: "([^"]+)", name: "([^"]+)"\)`)

// answerEachRepository answers a Dependabot query with every repository it asks about
// listed, none open, at a cost of one point, and returns the names it asked about.
func answerEachRepository(t *testing.T, w http.ResponseWriter, query string) []string {
	t.Helper()

	asked := repositoryAliases.FindAllStringSubmatch(query, -1)
	data := map[string]any{"rateLimit": map[string]int{"cost": 1}}
	names := make([]string, 0, len(asked))

	for _, m := range asked {
		names = append(names, m[2]+"/"+m[3])
		data[m[1]] = map[string]any{
			"hasVulnerabilityAlertsEnabled": true, "isArchived": false, "defaultBranchRef": nil,
			"vulnerabilityAlerts": map[string]any{"totalCount": 0, "pageInfo": map[string]bool{"hasNextPage": false}, "nodes": []any{}},
		}
	}

	// A handler runs off the test's goroutine, so it may not stop the test.
	raw, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		t.Errorf("encode the answer: %v", err)
		answerWith(w, http.StatusInternalServerError, "", nil)

		return names
	}

	answerWith(w, http.StatusOK, string(raw), nil)

	return names
}

func TestSecurityAlertsAsksFiftyRepositoriesAQuery(t *testing.T) {
	t.Parallel()

	var (
		mu    sync.Mutex
		sizes []int
		asked = map[string]int{}
	)

	client, fake, rates := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
		names := answerEachRepository(t, w, query)

		mu.Lock()
		defer mu.Unlock()

		sizes = append(sizes, len(names))
		for _, name := range names {
			asked[name]++
		}
	})

	repos := make([]repo.Name, 0, 99)
	for i := range 99 {
		repos = append(repos, repo.Name{Owner: "acme-org", Repo: fmt.Sprintf("repo-%02d", i)})
	}

	got, err := client.SecurityAlerts(t.Context(), tok(), repos, nil)
	require.NoError(t, err)

	assert.Equal(t, 2, fake.calls.Count(graphQLCall), "99 repositories are exactly two queries")
	assert.Equal(t, 2, fake.calls.Len(), "and nothing else")

	slices.Sort(sizes)
	assert.Equal(t, []int{49, 50}, sizes, "50 repositories a query")
	assert.Len(t, asked, 99)

	for name, n := range asked {
		assert.Equal(t, 1, n, "%s is asked about once", name)
	}

	require.Len(t, got, 99)

	for _, r := range repos {
		assert.Equal(t, github.AlertsListed, got[r.Key()].Read, r.String())
	}

	assert.Equal(t, 2, spentOn(rates, github.PurposeSecurityDependabot), "a point a query")
}

func TestSecurityAlertsHalveAQueryGitHubGivesUpOn(t *testing.T) {
	t.Parallel()

	var (
		mu    sync.Mutex
		sizes []int
	)

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
		mu.Lock()
		first := len(sizes) == 0
		sizes = append(sizes, len(repositoryAliases.FindAllString(query, -1)))
		mu.Unlock()

		if first {
			answerWith(w, http.StatusBadGateway, "<html>502</html>", nil)

			return
		}

		answerEachRepository(t, w, query)
	})

	repos := make([]repo.Name, 0, 50)
	for i := range 50 {
		repos = append(repos, repo.Name{Owner: "acme-org", Repo: fmt.Sprintf("repo-%02d", i)})
	}

	got, err := client.SecurityAlerts(t.Context(), tok(), repos, nil)
	require.NoError(t, err)
	assert.Len(t, got, 50)
	assert.Equal(t, 3, fake.calls.Count(graphQLCall))
	assert.Equal(t, []int{50, 25, 25}, sizes, "a query GitHub gave up on as too slow is sent again in halves")
}

func TestSecurityAlertsAsksAboutEachRepositoryOnceAndNeverAboutAName(t *testing.T) {
	t.Parallel()

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
		answerEachRepository(t, w, query)
	})

	got, err := client.SecurityAlerts(t.Context(), tok(), nil, nil)
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
	assert.Zero(t, fake.calls.Len(), "nothing to ask sends nothing")

	first := repo.Name{Owner: "Acme-Org", Repo: "Example-Repo"}
	invalid := repo.Name{Owner: "-acme-org", Repo: "example-repo"}

	got, err = client.SecurityAlerts(t.Context(), tok(), []repo.Name{first, invalid, {Owner: "acme-org", Repo: "example-repo"}},
		map[string][]string{"acme-org/example-repo": {"worktree-sec-a", "", "worktree-sec-a", "fix-\xff"}})
	require.NoError(t, err)

	queries, _ := fake.sent()
	require.Len(t, queries, 1)
	assert.Len(t, repositoryAliases.FindAllString(queries[0], -1), 1, "a repository named twice, in any case, is asked about once")
	assert.Equal(t, 1, strings.Count(queries[0], "pullRequests("), "a fix branch is asked about once, and never an empty one or one that isn't UTF-8")
	assert.NotContains(t, queries[0], invalid.Owner, "a name that can't be a repository's is never asked about")

	require.Len(t, got, 2)
	assert.Equal(t, first, got["acme-org/example-repo"].Repo, "answered under its key, as it was first asked about")
	assert.Equal(t, github.AlertsRepoNotFound, got[invalid.Key()].Read)
	assert.NotNil(t, got[invalid.Key()].Alerts)
}

func TestSecurityAlertsFailOnAnErrorAboutNoRepository(t *testing.T) {
	t.Parallel()

	listed := `"r0": {"hasVulnerabilityAlertsEnabled": true, "isArchived": false, "defaultBranchRef": null,
		"vulnerabilityAlerts": {"totalCount": 0, "pageInfo": {"hasNextPage": false}, "nodes": []}}`

	tests := []struct {
		name, body string
		want       error
	}{
		{
			name: "an error with no path",
			body: `{"data": {` + listed + `, "rateLimit": {"cost": 1}}, "errors": [{"type": "RATE_LIMITED", "message": "API rate limit exceeded"}]}`,
			want: github.ErrGraphQL,
		},
		{
			name: "an error about the rate limit field",
			body: `{"data": {` + listed + `, "rateLimit": null}, "errors": [{"path": ["rateLimit"], "message": "Something went wrong"}]}`,
			want: github.ErrGraphQL,
		},
		{
			name: "an error about a repository with no data",
			body: `{"data": null, "errors": [{"type": "NOT_FOUND", "path": ["r0"], "message": "Could not resolve"}]}`,
			want: github.ErrGraphQL,
		},
		{
			name: "a repository's answer that can't be read",
			body: `{"data": {"r0": "listed", "rateLimit": {"cost": 1}}}`,
			want: github.ErrMalformedResponse,
		},
		{
			name: "a fix branch's answer that can't be read",
			body: `{"data": {"r0": {"vulnerabilityAlerts": {"nodes": []}, "f0": {"nodes": "none"}}, "rateLimit": {"cost": 1}}}`,
			want: github.ErrMalformedResponse,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
				answerWith(w, http.StatusOK, tt.body, nil)
			})

			got, err := client.SecurityAlerts(t.Context(), tok(), []repo.Name{{Owner: "acme-org", Repo: "example-repo"}},
				map[string][]string{"acme-org/example-repo": {"worktree-sec-a"}})
			require.ErrorIs(t, err, tt.want)
			assert.Nil(t, got, "a passing problem never makes a repository look clean")
		})
	}
}

// scanningRead is one of the two scanning reads, as the tests send it.
type scanningRead struct {
	name, call, path, query string
	purpose                 github.Purpose
	answer                  []byte

	// read sends the read and returns how many alerts it listed, its ETag, and whether
	// GitHub cut the list.
	read func(ctx context.Context, c *github.Client, r repo.Name, etag string) (int, string, bool, error)
}

// scanningReads are both scanning reads of acme-org/example-repo.
func scanningReads() []scanningRead {
	return []scanningRead{
		{
			name: "code scanning", call: codeScanningCall, path: "/repos/acme-org/example-repo/code-scanning/alerts",
			query: "per_page=100&state=open", purpose: github.PurposeSecurityCodeScanning, answer: githubtest.CodeScanningAnswer(),
			read: func(ctx context.Context, c *github.Client, r repo.Name, etag string) (int, string, bool, error) {
				list, err := c.CodeScanningAlerts(ctx, tok(), r, etag)
				if err != nil {
					return 0, "", false, err
				}

				return len(list.Alerts), list.ETag, list.Truncated, nil
			},
		},
		{
			name: "secret scanning", call: secretScanningCall, path: "/repos/acme-org/example-repo/secret-scanning/alerts",
			query: "hide_secret=true&per_page=100&state=open", purpose: github.PurposeSecuritySecrets,
			answer: githubtest.SecretScanningAnswer(),
			read: func(ctx context.Context, c *github.Client, r repo.Name, etag string) (int, string, bool, error) {
				list, err := c.SecretScanningAlerts(ctx, tok(), r, etag)
				if err != nil {
					return 0, "", false, err
				}

				return len(list.Alerts), list.ETag, list.Truncated, nil
			},
		},
	}
}

// exampleRepo is acme-org/example-repo.
func exampleRepo() repo.Name {
	return repo.Name{Owner: "acme-org", Repo: "example-repo"}
}

func TestScanningReadsListTheOpenAlertsAndCostNothingWhileNothingChanged(t *testing.T) {
	t.Parallel()

	for _, kind := range scanningReads() {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()

			client, fake, rates := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				if r.Header.Get("If-None-Match") == scanWeakETag {
					answerWith(w, http.StatusNotModified, "", map[string]string{"ETag": scanStrongETag})

					return
				}

				answerWith(w, http.StatusOK, string(kind.answer), map[string]string{"ETag": scanWeakETag})
			})

			listed, etag, truncated, err := kind.read(t.Context(), client, exampleRepo(), "")
			require.NoError(t, err)
			assert.Equal(t, 2, listed)
			assert.Equal(t, scanWeakETag, etag, "the answer's ETag, for the next read")
			assert.False(t, truncated, "a list GitHub didn't cut")

			_, _, _, err = kind.read(t.Context(), client, exampleRepo(), etag)
			require.ErrorIs(t, err, github.ErrNotModified, "the caller keeps its last answer")

			_, reads := fake.sent()
			assert.Equal(t, []scanRequest{
				{path: kind.path, query: kind.query},
				{path: kind.path, query: kind.query, ifNoneMatch: scanWeakETag},
			}, reads, "the open alerts, a full page, and then only what changed")
			assert.Equal(t, 2, fake.calls.Count(kind.call))

			assert.Equal(t, []spend{
				{resource: "core", spent: 1, purpose: kind.purpose},
				{resource: "core", spent: 0, purpose: kind.purpose},
			}, rates.all(), "a 200 costs a point, and a 304 nothing")
		})
	}
}

func TestScanningReadsSayWhenGitHubCutTheList(t *testing.T) {
	t.Parallel()

	for _, kind := range scanningReads() {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()

			client, fake, _ := securityClient(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				next := "<http://" + r.Host + kind.path + "?page=2>; rel=\"next\", <http://" + r.Host + kind.path + "?page=4>; rel=\"last\""
				answerWith(w, http.StatusOK, string(kind.answer), map[string]string{"Link": next})
			})

			_, etag, truncated, err := kind.read(t.Context(), client, exampleRepo(), "")
			require.NoError(t, err)
			assert.True(t, truncated, "GitHub lists more than a page")
			assert.Empty(t, etag, "an answer without an ETag has none to send back")
			assert.Equal(t, 1, fake.calls.Len(), "the next page is never asked for")
		})
	}
}

func TestScanningReadsTellDisabledFromRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		headers map[string]string

		// want is the error the read returns; neither names the errors it must not match.
		want    error
		neither []error
	}{
		{
			name: "code scanning not enabled", status: http.StatusForbidden, body: githubtest.CodeScanningNotEnabled,
			want: github.ErrAlertsDisabled, neither: []error{github.ErrAlertsRefused, github.ErrRepositoryNotFound},
		},
		{
			name: "no analysis found", status: http.StatusNotFound, body: githubtest.CodeScanningNoAnalysis,
			want: github.ErrAlertsDisabled, neither: []error{github.ErrAlertsRefused, github.ErrRepositoryNotFound},
		},
		{
			name: "secret scanning disabled", status: http.StatusNotFound, body: githubtest.SecretScanningDisabled,
			want: github.ErrAlertsDisabled, neither: []error{github.ErrAlertsRefused, github.ErrRepositoryNotFound},
		},
		{
			name: "advanced security off", status: http.StatusForbidden,
			body: `{"message": "Advanced Security must be enabled for this repository to use code scanning."}`,
			want: github.ErrAlertsDisabled, neither: []error{github.ErrAlertsRefused},
		},
		{
			name: "refused for want of access", status: http.StatusForbidden, body: githubtest.AlertsNotAccessible,
			want: github.ErrAlertsRefused, neither: []error{github.ErrAlertsDisabled, github.ErrRepositoryNotFound},
		},
		{
			name: "refused by single sign-on", status: http.StatusForbidden,
			body: `{"message": "Resource protected by organization SAML enforcement. You must grant your Personal Access token access to this organization."}`,
			want: github.ErrAlertsRefused, neither: []error{github.ErrAlertsDisabled},
		},
		{
			name: "a repository GitHub can't find", status: http.StatusNotFound, body: githubtest.RepositoryNotFound,
			want: github.ErrRepositoryNotFound, neither: []error{github.ErrAlertsDisabled, github.ErrAlertsRefused},
		},
		{
			name: "a rate limit", status: http.StatusForbidden, body: `{"message": "API rate limit exceeded for user ID 101."}`,
			want: github.ErrUnexpectedStatus, neither: []error{github.ErrAlertsDisabled, github.ErrAlertsRefused},
		},
		{
			name: "a wait GitHub asks for", status: http.StatusForbidden, body: githubtest.AlertsNotAccessible,
			headers: map[string]string{"Retry-After": "60"},
			want:    github.ErrUnexpectedStatus, neither: []error{github.ErrAlertsRefused},
		},
		{
			name: "a token GitHub refused", status: http.StatusUnauthorized, body: `{"message": "Bad credentials"}`,
			want: github.ErrUnexpectedStatus, neither: []error{github.ErrAlertsDisabled, github.ErrAlertsRefused},
		},
		{
			name: "GitHub down", status: http.StatusServiceUnavailable, body: `{"message": "Service unavailable"}`,
			want: github.ErrUnexpectedStatus, neither: []error{github.ErrAlertsDisabled, github.ErrAlertsRefused},
		},
	}

	for _, kind := range scanningReads() {
		for _, tt := range tests {
			t.Run(kind.name+", "+tt.name, func(t *testing.T) {
				t.Parallel()

				client, _, rates := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
					answerWith(w, tt.status, tt.body, tt.headers)
				})

				_, _, _, err := kind.read(t.Context(), client, exampleRepo(), "")
				require.ErrorIs(t, err, tt.want)
				require.ErrorIs(t, err, github.ErrUnexpectedStatus, "GitHub's answer is kept")

				for _, other := range tt.neither {
					require.NotErrorIs(t, err, other)
				}

				assert.Equal(t, kind.purpose, rates.all()[0].purpose)
			})
		}
	}
}

func TestScanningReadsRefuseWhatTheyCannotRead(t *testing.T) {
	t.Parallel()

	for _, kind := range scanningReads() {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()

			for _, body := range []string{"null", `{"message": "not a list"}`, "[{"} {
				client, _, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
					answerWith(w, http.StatusOK, body, nil)
				})

				_, _, _, err := kind.read(t.Context(), client, exampleRepo(), "")
				require.ErrorIs(t, err, github.ErrMalformedResponse, body)
			}

			client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
				answerWith(w, http.StatusOK, "[]", nil)
			})

			_, _, _, err := kind.read(t.Context(), client, repo.Name{Owner: "acme-org", Repo: "../example-repo"}, "")
			require.ErrorIs(t, err, repo.ErrInvalid)
			assert.Zero(t, fake.calls.Len(), "a name that can't be a repository's is never sent")

			listed, _, _, err := kind.read(t.Context(), client, exampleRepo(), "")
			require.NoError(t, err)
			assert.Zero(t, listed, "none open")
		})
	}
}

func TestCodeScanningAlertsReadEachAlert(t *testing.T) {
	t.Parallel()

	client, _, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusOK, string(githubtest.CodeScanningAnswer()), nil)
	})

	list, err := client.CodeScanningAlerts(t.Context(), tok(), exampleRepo(), "")
	require.NoError(t, err)

	assert.Equal(t, []github.CodeScanningAlert{
		{
			Number: 15, State: "open", URL: "https://github.com/acme-org/example-repo/security/code-scanning/15",
			CreatedAt: nov(26, 7, 45, 12), UpdatedAt: nov(26, 7, 45, 12),
			RuleID: "GO-2026-4101", RuleName: "GO-2026-4101",
			RuleDescription: "golang.org/x/net: excessive memory use in an HTTP/2 server", RuleSeverity: "warning",
			Tool: "osv-scanner", Ref: "refs/heads/master",
			Location: github.AlertLocation{Path: "go.mod", StartLine: 9, EndLine: 9, Commit: "4444444444444444444444444444444444444444"},
			Message:  "Package golang.org/x/net@0.30.0 is vulnerable to GO-2026-4101.",
		},
		{
			Number: 14, State: "open", URL: "https://github.com/acme-org/example-repo/security/code-scanning/14",
			CreatedAt: nov(24, 16, 2, 11), UpdatedAt: nov(25, 8, 40, 0),
			RuleID: "go/clear-text-logging", RuleName: "go/clear-text-logging",
			RuleDescription: "Clear-text logging of sensitive information", RuleSeverity: "error", SecuritySeverity: "high",
			Tool: "CodeQL", Ref: "refs/heads/master",
			Location: github.AlertLocation{
				Path: "internal/auth/login.go", StartLine: 42, EndLine: 44, Commit: "5555555555555555555555555555555555555555",
			},
			Message: "Sensitive data returned by an access to Password flows to a logging call.",
		},
	}, list.Alerts)
}

func TestSecretScanningAlertsReadEachAlert(t *testing.T) {
	t.Parallel()

	client, _, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusOK, string(githubtest.SecretScanningAnswer()), nil)
	})

	list, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "")
	require.NoError(t, err)

	assert.Equal(t, []github.SecretScanningAlert{
		{
			Number: 3, State: "open", URL: "https://github.com/acme-org/example-repo/security/secret-scanning/3",
			CreatedAt: nov(26, 11, 20, 0), UpdatedAt: nov(26, 11, 21, 5),
			SecretType: "github_personal_access_token", SecretTypeName: "GitHub Personal Access Token",
			Location: github.AlertLocation{
				Path: "config/settings.yml", StartLine: 12, EndLine: 12, Commit: "7777777777777777777777777777777777777777",
			},
			MoreLocations: true, Validity: "active", PushProtectionBypassed: true,
		},
		{
			Number: 2, State: "open", URL: "https://github.com/acme-org/example-repo/security/secret-scanning/2",
			CreatedAt: nov(10, 18, 48, 51), UpdatedAt: nov(12, 2, 47, 13),
			SecretType: "slack_incoming_webhook_url", SecretTypeName: "Slack Incoming Webhook URL",
			Validity: "inactive", PubliclyLeaked: true, MultiRepo: true,
		},
	}, list.Alerts, "a location that isn't in a file has no path")
}

// secretParts are the pieces of githubtest.LeakedSecret, four characters each, starting
// at every one of its characters.
func secretParts() []string {
	secret := githubtest.LeakedSecret
	parts := make([]string, 0, len(secret))

	for i := 0; i+4 <= len(secret); i++ {
		parts = append(parts, secret[i:i+4])
	}

	return parts
}

func TestSecretScanningAlertsNeverKeepTheSecret(t *testing.T) {
	t.Parallel()

	answer := string(githubtest.SecretScanningAnswer())
	require.Equal(t, 1, strings.Count(answer, `"secret": "`+githubtest.LeakedSecret+`"`), "the answer holds the secret")

	without := strings.Replace(answer, githubtest.LeakedSecret, "", 1)
	for _, part := range secretParts() {
		require.NotContains(t, without, part, "the answer holds no part of the secret anywhere else")
	}

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusOK, answer, map[string]string{"ETag": scanWeakETag})
	})

	list, err := client.SecretScanningAlerts(t.Context(), tok(), exampleRepo(), "")
	require.NoError(t, err)
	require.Len(t, list.Alerts, 2)

	_, reads := fake.sent()
	require.Len(t, reads, 1)
	assert.Contains(t, strings.Split(reads[0].query, "&"), "hide_secret=true", "the read always asks GitHub to leave the secret out")

	encoded, err := json.Marshal(list) //nolint:musttag // the fields' own names, as a caller storing it would write them
	require.NoError(t, err)

	// The client logs nothing, so the decoded result, every way it can be written, is
	// everything a caller could keep or log.
	for _, kept := range []string{fmt.Sprintf("%#v", list), fmt.Sprintf("%+v", list.Alerts), string(encoded)} {
		for _, part := range secretParts() {
			assert.NotContains(t, kept, part, "no part of the secret survives the read")
		}
	}
}
