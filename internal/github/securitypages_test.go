package github_test

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
)

// pageAdvisory is the advisory every alert of the paging tests is raised on.
const pageAdvisory = `{"ghsaId": "GHSA-2c7w-hx9m-q4vf", "identifiers": []}`

// pageCursor finds the cursor a page query asks from.
var pageCursor = regexp.MustCompile(`after: "([^"]*)"`)

// alertNodes are count alerts' nodes, numbered first on.
func alertNodes(first, count int) string {
	nodes := make([]string, 0, count)
	for i := range count {
		nodes = append(nodes, listedAlert(first+i, pageAdvisory))
	}

	return strings.Join(nodes, ", ")
}

// alertsPage is one page of a repository's open alerts, of which GitHub counts total: its
// nodes, and the cursor of the page after it, "" for none.
func alertsPage(total int, nodes, next string) string {
	pageInfo := `{"hasNextPage": false, "endCursor": "end"}`
	if next != "" {
		pageInfo = `{"hasNextPage": true, "endCursor": ` + strconv.Quote(next) + `}`
	}

	return `{"totalCount": ` + strconv.Itoa(total) + `, "pageInfo": ` + pageInfo + `, "nodes": [` + nodes + `]}`
}

// firstPage is a Dependabot query's answer about one repository, r0, whose first page of
// alerts is page.
func firstPage(page string) string {
	return `{"data": {"r0": {"isArchived": false, "defaultBranchRef": null, "vulnerabilityAlerts": ` + page + `},
		"e0": {"hasVulnerabilityAlertsEnabled": true}, "rateLimit": {"cost": 1}}}`
}

// nextPage is a page query's answer about one repository, r0, whose page of alerts is page.
func nextPage(page string) string {
	return `{"data": {"r0": {"vulnerabilityAlerts": ` + page + `}, "rateLimit": {"cost": 1}}}`
}

// isPageQuery reports whether query reads the pages after the first.
func isPageQuery(query string) bool {
	return strings.HasPrefix(query, "query SecurityAlertPages ")
}

func TestSecurityAlertsReadEveryPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string

		// first answers the first page, and page each page after it, by its cursor.
		first string
		page  func(cursor string) string

		// queries is how many queries the read sends, listed how many alerts it keeps, and
		// truncated and partial what it says of them.
		queries, listed    int
		truncated, partial bool
	}{
		{
			name:    "a second page holds the rest",
			first:   alertsPage(150, alertNodes(1, 100), "page-2"),
			page:    func(string) string { return alertsPage(150, alertNodes(101, 50), "") },
			queries: 2, listed: 150,
		},
		{
			name:  "pages up to the cap",
			first: alertsPage(5000, alertNodes(1, 100), "page-2"),
			page: func(cursor string) string {
				n, _ := strconv.Atoi(strings.TrimPrefix(cursor, "page-"))

				return alertsPage(5000, alertNodes(100*(n-1)+1, 100), "page-"+strconv.Itoa(n+1))
			},
			queries: 10, listed: 1000, truncated: true,
		},
		{
			name:    "a count that changed between pages",
			first:   alertsPage(150, alertNodes(1, 100), "page-2"),
			page:    func(string) string { return alertsPage(149, alertNodes(101, 49), "") },
			queries: 2, listed: 149, partial: true,
		},
		{
			name:    "a page that repeats an alert of the one before",
			first:   alertsPage(150, alertNodes(1, 100), "page-2"),
			page:    func(string) string { return alertsPage(150, alertNodes(100, 50), "") },
			queries: 2, listed: 149, partial: true,
		},
		{
			name:    "an alert a page leaves null",
			first:   alertsPage(150, alertNodes(1, 100), "page-2"),
			page:    func(string) string { return alertsPage(150, alertNodes(101, 49)+", null", "") },
			queries: 2, listed: 149, partial: true,
		},
		{
			name:    "a next page without a cursor",
			first:   `{"totalCount": 150, "pageInfo": {"hasNextPage": true, "endCursor": null}, "nodes": [` + alertNodes(1, 100) + `]}`,
			queries: 1, listed: 100, truncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, fake, rates := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
				if isPageQuery(query) {
					answerWith(w, http.StatusOK, nextPage(tt.page(pageCursor.FindStringSubmatch(query)[1])), nil)

					return
				}

				answerWith(w, http.StatusOK, firstPage(tt.first), nil)
			})

			got, err := client.SecurityAlerts(t.Context(), tok(), []repo.Name{exampleRepo()}, nil, nil)
			require.NoError(t, err)

			answer := got[exampleRepo().Key()]
			assert.Equal(t, github.AlertsListed, answer.Read)
			assert.Len(t, answer.Alerts, tt.listed)
			assert.Equal(t, tt.truncated, answer.Truncated)
			assert.Equal(t, tt.partial, answer.Partial, "a list read whole closes what it leaves out, and no other")

			assertListedOnce(t, answer.Alerts)

			queries, _ := fake.sent()
			assert.Len(t, queries, tt.queries)
			assert.Equal(t, tt.queries, spentOn(rates, github.PurposeSecurityDependabot),
				"a page query of one repository is one connection, and costs a point, for the Dependabot read")
			assertPagesInTurn(t, queries[1:])
		})
	}
}

func TestSecurityAlertsReadThePagesOfFiftyRepositoriesAQuery(t *testing.T) {
	t.Parallel()

	repos := numberedRepos(60)

	var (
		mu    sync.Mutex
		pages []int
	)

	client, _, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
		asked := answerTwoPagesEach(w, query)

		if isPageQuery(query) {
			mu.Lock()
			defer mu.Unlock()

			pages = append(pages, asked)
		}
	})

	got, err := client.SecurityAlerts(t.Context(), tok(), repos, nil, nil)
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()

	assert.ElementsMatch(t, []int{50, 10}, pages, "the pages of 60 repositories are two page queries")

	for _, r := range repos {
		assert.Len(t, got[r.Key()].Alerts, 101, r.String())
		assert.False(t, got[r.Key()].Truncated, r.String())
		assert.False(t, got[r.Key()].Partial, r.String())
	}
}

func TestSecurityAlertsLeaveARepositoryPartialWhenItsNextPageFails(t *testing.T) {
	t.Parallel()

	busy, quiet := exampleRepo(), repo.Name{Owner: "acme-org", Repo: "quiet-repo"}

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
		if isPageQuery(query) {
			answerWith(w, http.StatusInternalServerError, `{"message": "Something went wrong"}`, nil)

			return
		}

		answerWith(w, http.StatusOK, `{"data": {
			"r0": {"isArchived": false, "vulnerabilityAlerts": `+alertsPage(150, alertNodes(1, 100), "page-2")+`},
			"r1": {"isArchived": false, "vulnerabilityAlerts": `+alertsPage(1, alertNodes(1, 1), "")+`},
			"rateLimit": {"cost": 1}}}`, nil)
	})

	got, err := client.SecurityAlerts(t.Context(), tok(), []repo.Name{busy, quiet}, nil, nil)
	require.NoError(t, err, "a page that fails fails no read")

	assert.Equal(t, github.AlertsListed, got[busy.Key()].Read, "what the first page listed stands")
	assert.Len(t, got[busy.Key()].Alerts, 100)
	assert.True(t, got[busy.Key()].Partial, "the rest unread, nothing missing from it is taken for closed")
	assert.NotEmpty(t, got[busy.Key()].Problem)

	assert.False(t, got[quiet.Key()].Partial, "a repository whose list fit on one page is whole")
	assert.Equal(t, 2, fake.calls.Count(graphQLCall), "a page that failed is never asked for again in the same read")
}

// failingSecond answers a Dependabot query of the repositories of numberedRepos(51), which
// are two queries, the second asking about repo-050 alone: the first with every repository
// listed, and the second with fail.
func failingSecond(t *testing.T, fail func(w http.ResponseWriter, r *http.Request)) func(http.ResponseWriter, *http.Request, string) {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request, query string) {
		if strings.Contains(query, `name: "repo-050"`) {
			fail(w, r)

			return
		}

		answerEachRepository(t, w, query)
	}
}

func TestSecurityAlertsKeepTheQueriesThatWentThrough(t *testing.T) {
	t.Parallel()

	repos := numberedRepos(51)

	tests := []struct {
		name string
		fail func(w http.ResponseWriter, r *http.Request)
		read github.AlertsRead

		// problem is in the words the failed repository's answer holds.
		problem string
	}{
		{
			name: "a query GitHub failed",
			fail: func(w http.ResponseWriter, _ *http.Request) {
				answerWith(w, http.StatusInternalServerError, `{"message": "Something went wrong"}`, nil)
			},
			read: github.AlertsFailed, problem: "500",
		},
		{
			name: "a query GitHub answered with an error about no repository",
			fail: func(w http.ResponseWriter, _ *http.Request) {
				answerWith(w, http.StatusOK, `{"data": null, "errors": [{"type": "RATE_LIMITED", "message": "API rate limit exceeded"}]}`, nil)
			},
			read: github.AlertsFailed, problem: "API rate limit exceeded",
		},
		{
			name: "a query GitHub refused for want of a scope",
			fail: func(w http.ResponseWriter, _ *http.Request) {
				answerWith(w, http.StatusOK, `{"data": null, "errors": [{"type": "INSUFFICIENT_SCOPES", "path": ["r0"],
					"message": "The 'vulnerabilityAlerts' field requires one of the following scopes: ['repo']"}]}`, nil)
			},
			read: github.AlertsNeedScope, problem: "requires one of the following scopes: ['repo']",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, fake, _ := securityClient(t, failingSecond(t, tt.fail))

			got, err := client.SecurityAlerts(t.Context(), tok(), repos, nil, nil)
			require.NoError(t, err, "a query that failed beside one that went through fails no read")
			require.Len(t, got, len(repos))
			assert.Equal(t, 2, fake.calls.Count(graphQLCall))

			for _, r := range repos[:50] {
				assert.Equal(t, github.AlertsListed, got[r.Key()].Read, "%s, in the query that went through, is listed", r)
			}

			failed := got[repos[50].Key()]
			assert.Equal(t, tt.read, failed.Read)
			assert.Contains(t, failed.Problem, tt.problem)
			assert.NotContains(t, failed.Problem, githubtest.Token, "the token never reaches the words")
			assert.Empty(t, failed.Alerts)
			assert.NotNil(t, failed.Alerts)
			assert.Equal(t, github.AlertsSettingUnknown, failed.Enabled)
		})
	}
}

func TestSecurityAlertsFailWhenEveryQueryFailed(t *testing.T) {
	t.Parallel()

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusInternalServerError, `{"message": "Something went wrong"}`, nil)
	})

	got, err := client.SecurityAlerts(t.Context(), tok(), numberedRepos(51), nil, nil)
	require.Error(t, err, "GitHub down is the read failing, never every repository failing alone")
	assert.Nil(t, got)
	assert.Equal(t, 2, fake.calls.Count(graphQLCall))
}

func TestSecurityAlertsFailWhenTheCallerGivesUp(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client, _, _ := securityClient(t, failingSecond(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
		answerWith(w, http.StatusInternalServerError, "", nil)
	}))

	got, err := client.SecurityAlerts(ctx, tok(), numberedRepos(51), nil, nil)
	require.ErrorIs(t, err, context.Canceled, "a read the caller gave up on is never taken for a query that failed")
	assert.Nil(t, got)
}

// assertListedOnce checks that no alert of alerts is listed twice.
func assertListedOnce(t *testing.T, alerts []github.DependabotAlert) {
	t.Helper()

	numbers := map[int]bool{}

	for _, a := range alerts {
		assert.False(t, numbers[a.Number], "alert %d is listed once", a.Number)
		numbers[a.Number] = true
	}
}

// assertPagesInTurn checks that each of queries, the page queries a read sent in order,
// asks for the page after the one before: page-2, page-3, and on.
func assertPagesInTurn(t *testing.T, queries []string) {
	t.Helper()

	for i, query := range queries {
		assert.True(t, isPageQuery(query))
		assert.Equal(t, "page-"+strconv.Itoa(i+2), pageCursor.FindStringSubmatch(query)[1], "each page from the one before's end")
	}
}

// answerTwoPagesEach answers query, a Dependabot query or a page query, with each
// repository it asks about holding 101 open alerts: the first 100 on its first page, and
// the last on its second. It returns how many repositories the query asked about.
func answerTwoPagesEach(w http.ResponseWriter, query string) int {
	asked := repositoryAliases.FindAllStringSubmatch(query, -1)
	fields := make([]string, 0, len(asked))

	for _, m := range asked {
		answer := `{"isArchived": false, "vulnerabilityAlerts": ` + alertsPage(101, alertNodes(1, 100), "page-2") + `}`
		if isPageQuery(query) {
			answer = `{"vulnerabilityAlerts": ` + alertsPage(101, alertNodes(101, 1), "") + `}`
		}

		fields = append(fields, strconv.Quote(m[1])+": "+answer)
	}

	answerWith(w, http.StatusOK, `{"data": {`+strings.Join(fields, ", ")+`, "rateLimit": {"cost": 1}}}`, nil)

	return len(asked)
}
