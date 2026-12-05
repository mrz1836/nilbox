package github

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchPullBodyReadsTheDescriptionInOnePoint(t *testing.T) {
	t.Parallel()

	client, calls := graphQLServer(t, http.StatusOK, `{"data":{"node":{"__typename":"PullRequest",
		"body":"Adds a cache.\r\n","state":"OPEN","viewerCanUpdate":true,"updatedAt":"2026-11-09T17:42:03Z"},
		"rateLimit":{"cost":1,"remaining":4990,"resetAt":"2026-11-09T18:00:00Z","limit":5000,"used":10}}}`, nil)
	rates := &recordRates{}
	client.Rates = rates

	body, err := client.FetchPullBody(t.Context(), NewToken(fakeToken), "PR_kw1")
	require.NoError(t, err)
	assert.Equal(t, &PullBody{
		Body: "Adds a cache.\r\n", Open: true, CanUpdate: true, UpdatedAt: time.Date(2026, 11, 9, 17, 42, 3, 0, time.UTC),
	}, body, "the author's line ends as they are, with the pull request's last activity")
	assert.Equal(t, 1, *calls)

	observed := rates.all()
	require.NotEmpty(t, observed)
	assert.Equal(t, 1, observed[len(observed)-1].spent, "the query spends the point it reports")
}

func TestFetchPullBodyReadsAMergedOrGonePullRequest(t *testing.T) {
	t.Parallel()

	merged, _ := graphQLServer(t, http.StatusOK, `{"data":{"node":{"__typename":"PullRequest","body":"",
		"state":"MERGED","viewerCanUpdate":false},"rateLimit":{"cost":1}}}`, nil)

	body, err := merged.FetchPullBody(t.Context(), NewToken(fakeToken), "PR_kw1")
	require.NoError(t, err)
	assert.Equal(t, &PullBody{}, body, "neither open nor editable")

	gone, _ := graphQLServer(t, http.StatusOK, `{"data":{"node":null,"rateLimit":{"cost":1}},
		"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a node"}]}`, nil)

	body, err = gone.FetchPullBody(t.Context(), NewToken(fakeToken), "PR_kw1")
	require.NoError(t, err)
	assert.Equal(t, &PullBody{Gone: true}, body)

	issue, _ := graphQLServer(t, http.StatusOK, `{"data":{"node":{"__typename":"Issue"},"rateLimit":{"cost":1}}}`, nil)

	_, err = issue.FetchPullBody(t.Context(), NewToken(fakeToken), "I_kw1")
	require.ErrorIs(t, err, ErrMalformedResponse, "an issue has no pull request's description")

	_, err = issue.FetchPullBody(t.Context(), NewToken(fakeToken), "")
	require.ErrorIs(t, err, ErrInvalidItemRef)
}

func TestEditPullBodySendsOneGatedEdit(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusOK,
		`{"number":42,"body":"Adds a cache.","updated_at":"2026-11-09T17:04:05Z"}`, nil)
	gate := &fakeGate{}
	client.Writes = gate

	at, err := client.EditPullBody(t.Context(), NewToken(fakeToken), editRef(), "Adds a cache.\n\nThe list.")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 11, 9, 17, 4, 5, 0, time.UTC), at, "GitHub's stamp of the edit")

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Equal(t, http.MethodPatch, sent[0].method)
	assert.Equal(t, "/repos/acme-org/example-repo/pulls/42", sent[0].path)
	assert.Equal(t, map[string]any{"body": "Adds a cache.\n\nThe list."}, sent[0].body, "only the description changes")
	assert.Equal(t, []string{ResourceCore}, gate.allowed, "through the write gate")
}

func TestEditPullBodyRefusals(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusForbidden, `{"message":"Must have admin rights to Repository."}`, nil)

	bad := editRef()
	bad.Number = 0
	_, err := client.EditPullBody(t.Context(), NewToken(fakeToken), bad, "x")
	require.ErrorIs(t, err, ErrInvalidItemRef)
	assert.Empty(t, rec.all(), "nothing is sent for a pull request that can't be one")

	_, err = client.EditPullBody(t.Context(), NewToken(fakeToken), editRef(), "x")
	require.ErrorIs(t, err, ErrUnexpectedStatus)
	assert.Equal(t, "GitHub wouldn't change the description of acme-org/example-repo#42: Must have admin rights to "+
		"Repository.", uierrText(err))
	assert.True(t, IsRefused(err), "sending it again won't change GitHub's mind")

	missing, _ := writeServer(t, ResourceCore, http.StatusNotFound, `{"message":"Not Found"}`, nil)
	_, err = missing.EditPullBody(t.Context(), NewToken(fakeToken), editRef(), "x")
	assert.Contains(t, uierrText(err), "so its description wasn't changed")

	odd, _ := writeServer(t, ResourceCore, http.StatusOK, `not json`, nil)
	at, err := odd.EditPullBody(t.Context(), NewToken(fakeToken), editRef(), "x")
	require.NoError(t, err, "the edit went through")
	assert.True(t, at.IsZero(), "an answer that can't be read leaves the edit's time unsaid")
}

func TestIsRefused(t *testing.T) {
	t.Parallel()

	status := func(code int, message string, retry time.Duration) error {
		return fmt.Errorf("edit the description: %w", &StatusError{StatusCode: code, Message: message, RetryAfter: retry})
	}

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "forbidden", err: status(http.StatusForbidden, "Must have admin rights to Repository.", 0), want: true},
		{name: "an item GitHub can't find", err: status(http.StatusNotFound, "Not Found", 0), want: true},
		{name: "a deleted item", err: status(http.StatusGone, "", 0), want: true},
		{name: "unprocessable", err: status(http.StatusUnprocessableEntity, "Validation Failed", 0), want: true},
		{name: "refused before sending", err: fmt.Errorf("%w: text too long", ErrInvalidWrite), want: true},
		{name: "its token redacted", err: Redact(status(http.StatusNotFound, "", 0), NewToken(fakeToken)), want: true},
		{name: "a rate limit", err: status(http.StatusForbidden, "You have exceeded a secondary rate limit.", 0)},
		{name: "wait and try again", err: status(http.StatusForbidden, "", time.Minute)},
		{name: "too many requests", err: status(http.StatusTooManyRequests, "", 0)},
		{name: "a refused token", err: status(http.StatusUnauthorized, "Bad credentials", 0)},
		{name: "GitHub failing", err: status(http.StatusBadGateway, "", 0)},
		{name: "no answer", err: errNoAnswer},
		{name: "none", err: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, IsRefused(tt.err))
		})
	}
}
