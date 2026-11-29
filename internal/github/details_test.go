package github

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// detailsRequest is the body FetchDetails sends.
type detailsRequest struct {
	Query     string `json:"query"`
	Variables struct {
		IDs []string `json:"ids"`
	} `json:"variables"`
}

// readDetailsRequest decodes a details request body.
func readDetailsRequest(t *testing.T, r *http.Request) detailsRequest {
	t.Helper()

	raw, err := io.ReadAll(r.Body)
	assert.NoError(t, err)

	var req detailsRequest
	assert.NoError(t, json.Unmarshal(raw, &req))

	return req
}

func TestFetchDetailsReadsEachItem(t *testing.T) {
	t.Parallel()

	body := fixture(t, "details_response.json")
	ids := []string{"PR_fakeNodeIdPassing", "PR_fakeNodeIdFailing", "PR_fakeNodeIdNoChecks", "I_fakeNodeIdIssue", "PR_fakeNodeIdGone"}

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/graphql", r.URL.Path)
		assert.Equal(t, "Bearer "+fakeToken, r.Header.Get("Authorization"))

		req := readDetailsRequest(t, r)
		assert.Contains(t, req.Query, "nodes(ids: $ids)")
		assert.Contains(t, req.Query, "statusCheckRollup")
		assert.Contains(t, req.Query, "headRefOid")
		assert.Equal(t, ids, req.Variables.IDs)

		_, _ = w.Write(body)
	})

	details, err := client.FetchDetails(t.Context(), NewToken(fakeToken), ids, DetailOptions{})
	require.NoError(t, err)

	assert.Equal(t, 1, details.Requests)
	assert.Equal(t, QueryRate{
		Cost: 1, Limit: 5000, Remaining: 4980, Used: 20, ResetAt: time.Date(2026, 1, 10, 13, 0, 0, 0, time.UTC),
	}, details.RateLimit)

	assert.Equal(t, map[string]ItemDetails{
		"PR_fakeNodeIdPassing": {
			Labels:       []Label{{Name: "enhancement", Color: "#a2eeef"}, {Name: "odd-color"}},
			Comments:     4,
			Additions:    120,
			Deletions:    30,
			ChangedFiles: 6,
			Commits:      3,
			HeadOID:      "1111111111111111111111111111111111111111",
			Mergeable:    "MERGEABLE",
			// The rollup reads SUCCESS while two workflow runs wait for approval: the fork's
			// own, which the user can approve, and one a review started in the base
			// repository, which waits for approval on GitHub. An app's suite that ended
			// ACTION_REQUIRED has no run, and is the app's failed check; a run with no
			// conclusion yet waits for nothing. Each held run comes with its workflow's name,
			// "" when GitHub gave none.
			Checks: Checks{
				State: "SUCCESS", Rollup: RollupSuccess, Passed: 15, Skipped: 15, Awaiting: 1, AwaitingOnGitHub: 1,
				Held: []HeldRun{{}, {Workflow: "Auto-merge Trigger", OnGitHub: true}},
			},
			// Asked: octo-user, the team, and octo-approver again. Reviewed and not asked
			// again: octo-second and octo-commenter. The author's own reply, the
			// dismissed, the pending, and the ghost reviews do not count.
			Reviews: Reviews{Decision: "APPROVED", Reviewers: 5, Reviewed: 2, Approvals: 2},
			// Who is asked, in GitHub's order; the null requests are skipped.
			ReviewRequests: ReviewRequests{Users: []string{"octo-user", "Octo-Approver"}, Teams: []string{"reviewers"}},
			// Who it is assigned to, in GitHub's order.
			Assignees:     []string{octoUser, "octo-second"},
			ApprovingBots: []string{},
		},
		"PR_fakeNodeIdFailing": {
			Labels:         []Label{{Name: "needs-work", Color: "#ffd700"}},
			Comments:       14,
			Additions:      937,
			Deletions:      40,
			ChangedFiles:   8,
			Commits:        6,
			HeadOID:        "2222222222222222222222222222222222222222",
			Mergeable:      "CONFLICTING",
			Checks:         Checks{State: "FAILURE", Rollup: RollupFailure, Passed: 18, Failed: 5, Pending: 4},
			Reviews:        Reviews{Decision: "CHANGES_REQUESTED", Reviewers: 1, Reviewed: 1, ChangesRequested: 1},
			ReviewRequests: noRequests(),
			// GitHub counts three assignees but returned one, so who they all are is unknown.
			ApprovingBots: []string{},
		},
		"PR_fakeNodeIdNoChecks": {
			Labels:         []Label{},
			Additions:      2,
			Deletions:      2,
			ChangedFiles:   2,
			Commits:        1,
			HeadOID:        "3333333333333333333333333333333333333333",
			Mergeable:      "UNKNOWN",
			ReviewRequests: noRequests(),
			Assignees:      []string{},
			ApprovingBots:  []string{},
		},
		"I_fakeNodeIdIssue": {
			Labels:    []Label{{Name: "bug", Color: "#d73a4a"}},
			Comments:  7,
			Assignees: []string{"Octo-User"},
		},
	}, details.Items, "the unresolvable item is left out, not a failure")
}

func TestFetchDetailsReadsWhichBotsApproved(t *testing.T) {
	t.Parallel()

	body := `{"data":{
  "nodes":[{"__typename":"PullRequest","id":"PR_fakeNodeIdBots","author":{"login":"dependabot"},
    "latestReviews":{"nodes":[
      {"state":"APPROVED","author":{"__typename":"Bot","login":"Acme-Org-Automerge"}},
      {"state":"APPROVED","author":{"__typename":"User","login":"example-automerge"}},
      {"state":"COMMENTED","author":{"__typename":"Bot","login":"example-helper"}},
      {"state":"DISMISSED","author":{"__typename":"Bot","login":"example-merger"}},
      {"state":"APPROVED","author":{"__typename":"Bot","login":""}},
      {"state":"APPROVED","author":null},
      null]},
    "reviewRequests":{"nodes":[]},"labels":{"nodes":[]}},
   {"__typename":"PullRequest","id":"PR_fakeNodeIdNoBots","author":{"login":"octo-author"},
    "latestReviews":{"nodes":[{"state":"APPROVED","author":{"__typename":"User","login":"octo-approver"}}]},
    "reviewRequests":{"nodes":[]},"labels":{"nodes":[]}}],
  "rateLimit":{"cost":1,"limit":5000,"remaining":4999,"used":1,"resetAt":"2026-01-10T13:00:00Z"}}}`

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		req := readDetailsRequest(t, r)
		assert.Contains(t, req.Query, "latestReviews(first: 50) { nodes { state body author { __typename login } } }",
			"each review's author comes with its type, and its text, at no extra point")

		_, _ = io.WriteString(w, body)
	})

	details, err := client.FetchDetails(t.Context(), NewToken(fakeToken),
		[]string{"PR_fakeNodeIdBots", "PR_fakeNodeIdNoBots"}, DetailOptions{})
	require.NoError(t, err)

	assert.Equal(t, []string{"acme-org-automerge"}, details.Items["PR_fakeNodeIdBots"].ApprovingBots,
		"only a bot's standing approval: never a person's of a bot's login, a comment, or a dismissed approval")
	assert.Equal(t, 2, details.Items["PR_fakeNodeIdBots"].Reviews.Approvals, "a bot's approval counts as any other")
	assert.Equal(t, []string{}, details.Items["PR_fakeNodeIdNoBots"].ApprovingBots, "no bot approved")
}

func TestFetchDetailsCountsTheReviewsThatSaySomething(t *testing.T) {
	t.Parallel()

	body := `{"data":{
  "nodes":[{"__typename":"PullRequest","id":"PR_fakeNodeIdSaid","author":{"login":"dependabot"},
    "totalCommentsCount":2,
    "latestReviews":{"nodes":[
      {"state":"APPROVED","body":"✅ Auto-approving a patch update","author":{"__typename":"Bot","login":"acme-org-automerge"}},
      {"state":"APPROVED","body":"","author":{"__typename":"User","login":"octo-approver"}},
      {"state":"COMMENTED","body":"  \n ","author":{"__typename":"User","login":"octo-blank"}},
      {"state":"CHANGES_REQUESTED","body":"Please add a test.","author":{"__typename":"User","login":"octo-reviewer"}},
      {"state":"DISMISSED","body":"Looks wrong.","author":{"__typename":"User","login":"octo-dismissed"}},
      {"state":"COMMENTED","body":"Answered below.","author":{"__typename":"Bot","login":"dependabot"}},
      {"state":"PENDING","body":"A draft not sent","author":{"__typename":"User","login":"octo-user"}},
      {"state":"COMMENTED","body":"A ghost's note","author":null},
      null]},
    "reviewRequests":{"nodes":[]},"labels":{"nodes":[]}},
   {"__typename":"Issue","id":"I_fakeNodeIdIssue","comments":{"totalCount":3},"labels":{"nodes":[]}}],
  "rateLimit":{"cost":1,"limit":5000,"remaining":4999,"used":1,"resetAt":"2026-01-10T13:00:00Z"}}}`

	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	})

	details, err := client.FetchDetails(t.Context(), NewToken(fakeToken),
		[]string{"PR_fakeNodeIdSaid", "I_fakeNodeIdIssue"}, DetailOptions{})
	require.NoError(t, err)

	pull := details.Items["PR_fakeNodeIdSaid"]
	assert.Equal(t, 2, pull.Comments, "GitHub's own count, which leaves a review's text out")
	assert.Equal(t, 5, pull.ReviewTexts,
		"every latest review with text, the author's, a dismissed one's, and a ghost's included, but no draft")
	assert.Zero(t, details.Items["I_fakeNodeIdIssue"].ReviewTexts, "an issue has no reviews")
}

// noRequests is a pull request that asks no one to review it.
func noRequests() ReviewRequests {
	return ReviewRequests{Users: []string{}, Teams: []string{}}
}

func TestFetchDetailsBatchesTheIDsSideBySide(t *testing.T) {
	t.Parallel()

	var (
		mu       sync.Mutex
		requests atomic.Int32
		sizes    []int
	)

	ids := make([]string, 100)
	for i := range ids {
		ids[i] = fmt.Sprintf("I_fakeNodeId%d", i)
	}

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		req := readDetailsRequest(t, r)

		mu.Lock()

		sizes = append(sizes, len(req.Variables.IDs))

		mu.Unlock()

		nodes := make([]string, 0, len(req.Variables.IDs))
		for _, id := range req.Variables.IDs {
			nodes = append(nodes, fmt.Sprintf(`{"__typename":"Issue","id":%q,"comments":{"totalCount":1},"labels":{"nodes":[]}}`, id))
		}

		_, _ = fmt.Fprintf(w, `{"data":{"nodes":[%s],"rateLimit":{"cost":%d,"limit":5000,"remaining":%d,"used":%d,"resetAt":"2026-01-10T13:00:00Z"}}}`,
			strings.Join(nodes, ","), n, 5000-n*10, n*10)
	})

	details, err := client.FetchDetails(t.Context(), NewToken(fakeToken), ids, DetailOptions{})
	require.NoError(t, err)

	assert.Equal(t, []int{25, 25, 25, 25}, sizes, "a large inbox gets bigger batches, not more requests")
	assert.Equal(t, 4, details.Requests)
	assert.Len(t, details.Items, 100)
	assert.Equal(t, 1+2+3+4, details.RateLimit.Cost, "the cost adds up across requests")
	assert.Equal(t, 4960, details.RateLimit.Remaining, "the budget is the lowest reading, the latest")
}

func TestFetchDetailsTellsEachAnsweredBatch(t *testing.T) {
	t.Parallel()

	ids := make([]string, 60)
	for i := range ids {
		ids[i] = fmt.Sprintf("I_fakeNodeId%d", i)
	}

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		req := readDetailsRequest(t, r)

		nodes := make([]string, 0, len(req.Variables.IDs))
		for _, id := range req.Variables.IDs {
			nodes = append(nodes, fmt.Sprintf(`{"__typename":"Issue","id":%q,"comments":{"totalCount":1},"labels":{"nodes":[]}}`, id))
		}

		_, _ = fmt.Fprintf(w, `{"data":{"nodes":[%s],"rateLimit":{"cost":1,"limit":5000,"remaining":4990,"used":10,"resetAt":"2026-01-10T13:00:00Z"}}}`,
			strings.Join(nodes, ","))
	})

	var (
		mu   sync.Mutex
		told []int
	)

	_, err := client.FetchDetails(t.Context(), NewToken(fakeToken), ids, DetailOptions{Progress: func(n int) {
		mu.Lock()
		defer mu.Unlock()

		told = append(told, n)
	}})
	require.NoError(t, err)

	sum := 0
	for _, n := range told {
		sum += n
	}

	assert.Len(t, told, len(detailsBatches(ids)), "once a batch")
	assert.Equal(t, len(ids), sum, "every item read is counted once")
}

func TestDetailsBatches(t *testing.T) {
	t.Parallel()

	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("I_fakeNodeId%d", i)
		}

		return out
	}

	sizes := func(batches [][]string) []int {
		out := make([]int, 0, len(batches))
		for _, b := range batches {
			out = append(out, len(b))
		}

		return out
	}

	tests := []struct {
		items int
		want  []int
	}{
		{items: 0, want: []int{}},
		{items: 3, want: []int{3}},
		{items: 10, want: []int{10}},
		{items: 20, want: []int{10, 10}},
		{items: 41, want: []int{11, 11, 11, 8}},
		{items: 100, want: []int{25, 25, 25, 25}},
		{items: 130, want: []int{25, 25, 25, 25, 25, 5}},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.items), func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, sizes(detailsBatches(ids(tt.items))))
		})
	}
}

func TestDetailsAdd(t *testing.T) {
	t.Parallel()

	first := &Details{
		Items:     map[string]ItemDetails{"I_a": {Comments: 1}},
		RateLimit: QueryRate{Cost: 1, Limit: 5000, Remaining: 4990},
		Requests:  1,
	}

	first.Add(nil)
	assert.Equal(t, 1, first.Requests, "nothing to add")

	first.Add(&Details{Items: map[string]ItemDetails{"I_b": {Comments: 2}}, RateLimit: QueryRate{Cost: 2, Limit: 5000, Remaining: 4995}, Requests: 1})
	assert.Equal(t, QueryRate{Cost: 3, Limit: 5000, Remaining: 4990}, first.RateLimit, "the lower reading is kept")

	first.Add(&Details{Items: map[string]ItemDetails{}, RateLimit: QueryRate{Cost: 1, Limit: 5000, Remaining: 4980}, Requests: 1})
	assert.Equal(t, QueryRate{Cost: 4, Limit: 5000, Remaining: 4980}, first.RateLimit)
	assert.Equal(t, 3, first.Requests)
	assert.Len(t, first.Items, 2)

	// Adding to nothing takes the other's reading, whatever it is.
	empty := &Details{}
	empty.Add(&Details{RateLimit: QueryRate{Cost: 1, Limit: 5000, Remaining: 4999}, Requests: 1})
	assert.Equal(t, QueryRate{Cost: 1, Limit: 5000, Remaining: 4999}, empty.RateLimit)
	assert.NotNil(t, empty.Items)

	// An answer with no requests behind it does not replace a reading.
	empty.Add(&Details{})
	assert.Equal(t, 4999, empty.RateLimit.Remaining)
}

func TestFetchDetailsWithoutIDs(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("nothing is requested without IDs")
	})

	details, err := client.FetchDetails(t.Context(), NewToken(fakeToken), nil, DetailOptions{})
	require.NoError(t, err)
	assert.Zero(t, details.Requests)
	assert.Empty(t, details.Items)
}

func TestFetchDetailsFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{name: "server error", status: http.StatusBadGateway, body: `{"message":"bad gateway"}`, wantErr: ErrUnexpectedStatus},
		{name: "errors without data", status: http.StatusOK, body: `{"errors":[{"message":"timeout"}]}`, wantErr: ErrGraphQL},
		{name: "neither data nor errors", status: http.StatusOK, body: `{}`, wantErr: ErrMalformedResponse},
		{name: "not json", status: http.StatusOK, body: `<html>`, wantErr: ErrMalformedResponse},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			})

			_, err := client.FetchDetails(t.Context(), NewToken(fakeToken), []string{"I_fakeNodeId1"}, DetailOptions{})
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestCheckOutcomes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		state string
		run   outcome
		other outcome
	}{
		{"SUCCESS", outcomePassed, outcomePassed},
		{"NEUTRAL", outcomePassed, outcomePending},
		{"SKIPPED", outcomeSkipped, outcomePending},
		{"FAILURE", outcomeFailed, outcomeFailed},
		{"ERROR", outcomePending, outcomeFailed},
		{"TIMED_OUT", outcomeFailed, outcomePending},
		{"CANCELLED", outcomeFailed, outcomePending}, //nolint:misspell // GitHub's enum value
		{"ACTION_REQUIRED", outcomeFailed, outcomePending},
		{"STARTUP_FAILURE", outcomeFailed, outcomePending},
		{"STALE", outcomeFailed, outcomePending},
		{"QUEUED", outcomePending, outcomePending},
		{"IN_PROGRESS", outcomePending, outcomePending},
		{"WAITING", outcomePending, outcomePending},
		{"PENDING", outcomePending, outcomePending},
		{"EXPECTED", outcomePending, outcomePending},
		{"SOMETHING_NEW", outcomePending, outcomePending},
	}

	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.run, checkRunOutcome(tt.state), "check run")
			assert.Equal(t, tt.other, statusOutcome(tt.state), "commit status")
		})
	}
}

func TestLabelColor(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"0e8a16":  "#0e8a16",
		"FBCA04":  "#fbca04",
		"":        "",
		"fff":     "",
		"0e8a1g":  "",
		"#0e8a16": "",
	}

	for in, want := range tests {
		assert.Equal(t, want, labelColor(in), in)
	}
}

func TestDetailsNodeSkipsWhatIsNotAnItem(t *testing.T) {
	t.Parallel()

	for _, n := range []*detailsNode{nil, {TypeName: typePullRequest}, {TypeName: "Discussion", ID: "D_fakeNodeId"}} {
		_, _, ok := n.details()
		assert.False(t, ok)
	}
}

func TestReviewerKey(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "user:octo-user", reviewerKey("User", "Octo-User", ""))
	assert.Equal(t, "user:octo-bot", reviewerKey("Bot", "octo-bot", ""))
	assert.Equal(t, "team:reviewers", reviewerKey("Team", "", "Reviewers"))
	assert.Empty(t, reviewerKey("Team", "", ""))
	assert.Empty(t, reviewerKey("User", "", ""))
}

func TestMaxReviewRequestsIsWhatTheDetailsAskFor(t *testing.T) {
	t.Parallel()

	assert.Contains(t, detailFieldsFragment, "reviewRequests(first: "+strconv.Itoa(MaxReviewRequests)+")")
	assert.Equal(t, 1, strings.Count(detailFieldsFragment, "reviewRequests("), "the fragment reads them once")
}

func TestTheDetailsReadTheAssigneesAsTheSheetsDo(t *testing.T) {
	t.Parallel()

	// The sheets' queries spread DetailFields beside their own assignees, which GraphQL
	// merges only when the two ask alike, for every assignee GitHub allows.
	assignees := "assignees(first: " + strconv.Itoa(MaxAssignees) + ") { totalCount nodes { login } }"

	assert.Equal(t, 2, strings.Count(detailFieldsFragment, assignees), "a pull request's and an issue's")
	assert.Equal(t, 2, strings.Count(detailFieldsFragment, "assignees("), "and no other")
	assert.Contains(t, issueViewFragments, assignees)
	assert.Contains(t, reviewFieldsFragment, assignees)
}

func TestAssigneesReadCompletely(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		node string
		want []string
	}{
		{name: "not read", node: `{}`, want: nil},
		{name: "null", node: `{"assignees": null}`, want: nil},
		{name: "no one", node: `{"assignees": {"totalCount": 0, "nodes": []}}`, want: []string{}},
		{
			name: "everyone",
			node: `{"assignees": {"totalCount": 2, "nodes": [{"login": "octo-user"}, {"login": "octo-other"}]}}`,
			want: []string{octoUser, "octo-other"},
		},
		{
			name: "fewer than GitHub counts",
			node: `{"assignees": {"totalCount": 2, "nodes": [{"login": "octo-user"}, null]}}`,
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var n detailsNode
			require.NoError(t, json.Unmarshal([]byte(tt.node), &n))
			assert.Equal(t, tt.want, allLogins(n.Assignees))
		})
	}
}
