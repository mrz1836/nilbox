package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInboxQueriesAskEachSearch(t *testing.T) {
	t.Parallel()

	require.Len(t, inboxSplitQueries, len(inboxSearches))

	for i, s := range inboxSearches {
		t.Run(s.alias, func(t *testing.T) {
			t.Parallel()

			assert.NotContains(t, s.query, `"`, "written into the request as it is")
			assert.NotContains(t, s.query, `\`, "written into the request as it is")

			field := s.alias + `: search(query: "` + s.query + `", type: ISSUE, first: 100)`
			assert.Contains(t, inboxQuery, field, "the batched query asks every search")

			for j, query := range inboxSplitQueries {
				assert.Equal(t, i == j, strings.Contains(query, field), "split query %d", j)
			}

			split := inboxSplitQueries[i]
			assert.Equal(t, i == 0, strings.Contains(split, "viewer { login name url avatarUrl(size: 128) }"),
				"the viewer comes with the first request alone")
			assert.Contains(t, split, "rateLimit { cost remaining resetAt limit used }")
			assert.Contains(t, split, "fragment ItemFields on SearchResultItem")
			assert.Contains(t, split, "fragment RepoFields on Repository")

			var data graphQLData
			require.NoError(t, json.Unmarshal([]byte(`{"`+s.alias+`": {"issueCount": 7}}`), &data))
			assert.Equal(t, 7, s.field(&data).IssueCount, "the alias is the field its answer decodes into")
		})
	}
}

// splitServer answers FetchInboxSplit's requests from the recorded inbox: each request
// the search it asks for, the viewer when it asks, and a budget reading of its own, used
// counting up by search (assigned's last). A request whose search is in fail is answered
// with that status and an HTML body instead, as GitHub answers one it cut off. With
// together set, no answer goes until all four requests have arrived.
type splitServer struct {
	t        *testing.T
	data     map[string]json.RawMessage
	fail     map[string]int
	together bool

	arrived  atomic.Int32
	all      chan struct{}
	allOnce  sync.Once
	mu       sync.Mutex
	searches []string
}

// newSplitServer serves the recorded inbox's parts.
func newSplitServer(t *testing.T, fail map[string]int, together bool) *splitServer {
	t.Helper()

	var recorded struct {
		Data map[string]json.RawMessage `json:"data"`
	}

	require.NoError(t, json.Unmarshal(fixture(t, "inbox_response.json"), &recorded))

	return &splitServer{t: t, data: recorded.Data, fail: fail, together: together, all: make(chan struct{})}
}

// usedBy is the budget each search's request reports used: assigned's is the latest
// reading, though its request is neither the first nor the last.
var usedBy = map[string]int{"reviewRequested": 11, "authored": 12, "assigned": 14, "reviewed": 13} //nolint:gochecknoglobals // a fixed table

// serve answers one request.
func (s *splitServer) serve(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	assert.NoError(s.t, err)

	var req graphQLRequest
	assert.NoError(s.t, json.Unmarshal(raw, &req))

	alias := s.searchOf(req.Query)

	if s.together {
		if s.arrived.Add(1) == int32(len(inboxSearches)) {
			s.allOnce.Do(func() { close(s.all) })
		}

		select {
		case <-s.all:
		case <-time.After(5 * time.Second):
			s.t.Errorf("the %s request waited for the others, which never came", alias)
		}
	}

	if status := s.fail[alias]; status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write([]byte("<html><body>We couldn't respond to your request in time.</body></html>"))

		return
	}

	data := map[string]json.RawMessage{
		alias: s.data[alias],
		"rateLimit": json.RawMessage(fmt.Sprintf(
			`{"cost": 1, "limit": 5000, "remaining": %d, "used": %d, "resetAt": "2026-01-06T13:00:00Z"}`,
			5000-usedBy[alias], usedBy[alias],
		)),
	}

	if strings.Contains(req.Query, "viewer {") {
		data["viewer"] = s.data["viewer"]
	}

	body, err := json.Marshal(map[string]any{"data": data})
	assert.NoError(s.t, err)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-OAuth-Scopes", "repo, read:org")
	_, _ = w.Write(body)
}

// searchOf records and returns the one search a request's query asks.
func (s *splitServer) searchOf(query string) string {
	var asked []string

	for _, search := range inboxSearches {
		if strings.Contains(query, search.alias+": search(") {
			asked = append(asked, search.alias)
		}
	}

	if !assert.Len(s.t, asked, 1, "each request asks one search") {
		return ""
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.searches = append(s.searches, asked[0])

	return asked[0]
}

// asked returns the searches the requests asked, in no order.
func (s *splitServer) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.searches...)
}

func TestFetchInboxSplitReadsWhatTheBatchedQueryReads(t *testing.T) {
	t.Parallel()

	srv := newSplitServer(t, nil, true)

	split, err := newTestClient(t, srv.serve).FetchInboxSplit(t.Context(), NewToken(fakeToken))
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"reviewRequested", "authored", "assigned", "reviewed"}, srv.asked(),
		"one request per search, sent side by side")

	batched := fetchFixtureInbox(t)

	assert.Equal(t, batched.Viewer, split.Viewer)
	assert.Equal(t, batched.ReviewRequested, split.ReviewRequested)
	assert.Equal(t, batched.Authored, split.Authored)
	assert.Equal(t, batched.Assigned, split.Assigned)
	assert.Equal(t, batched.Reviewed, split.Reviewed, "with the head commit and the viewer's verdict")
	assert.Equal(t, "repo, read:org", split.OAuthScopes)

	assert.Equal(t, QueryRate{
		Cost: 4, Limit: 5000, Remaining: 4986, Used: 14,
		ResetAt: time.Date(2026, 1, 6, 13, 0, 0, 0, time.UTC),
	}, split.RateLimit, "the latest reading, with every request's cost")
}

func TestFetchInboxSplitFailsWhenAnySearchFails(t *testing.T) {
	t.Parallel()

	t.Run("cut off", func(t *testing.T) {
		t.Parallel()

		srv := newSplitServer(t, map[string]int{"assigned": http.StatusBadGateway}, false)

		inbox, err := newTestClient(t, srv.serve).FetchInboxSplit(t.Context(), NewToken(fakeToken))
		require.Error(t, err)
		assert.Nil(t, inbox, "a list read in part would drop the items the missing search returns")
		assert.True(t, TimedOut(err))
		assert.NotContains(t, err.Error(), fakeToken)
	})

	t.Run("refused", func(t *testing.T) {
		t.Parallel()

		srv := newSplitServer(t, map[string]int{"reviewRequested": http.StatusUnauthorized}, false)

		inbox, err := newTestClient(t, srv.serve).FetchInboxSplit(t.Context(), NewToken(fakeToken))
		require.Error(t, err)
		assert.Nil(t, inbox)

		status, ok := errors.AsType[*StatusError](err)
		require.True(t, ok)
		assert.Equal(t, http.StatusUnauthorized, status.StatusCode, "the refusal reaches the caller")
		assert.False(t, TimedOut(err))
	})
}

func TestTimedOut(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"none", nil, false},
		{"a bad gateway", &StatusError{StatusCode: http.StatusBadGateway}, true},
		{"a gateway timeout", &StatusError{StatusCode: http.StatusGatewayTimeout}, true},
		{"wrapped and redacted", Redact(fmt.Errorf("refresh the inbox: %w",
			&StatusError{StatusCode: http.StatusBadGateway}), NewToken(fakeToken)), true},
		{"a server error", &StatusError{StatusCode: http.StatusInternalServerError}, false},
		{"unavailable", &StatusError{StatusCode: http.StatusServiceUnavailable}, false},
		{"a rate limit", &StatusError{StatusCode: http.StatusTooManyRequests}, false},
		{"a refused token", &StatusError{StatusCode: http.StatusUnauthorized}, false},
		{"not GitHub's", errNotGitHubs, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, TimedOut(tt.err))

			if tt.want {
				assert.True(t, Retryable(tt.err), "every timed-out request is retryable")
			}
		})
	}
}
