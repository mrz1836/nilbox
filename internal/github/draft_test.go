package github

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/uierr"
)

func TestMarkPullReadySendsOneGatedMutation(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceGraphQL, http.StatusOK,
		`{"data":{"markPullRequestReadyForReview":{"pullRequest":{"isDraft":false,"updatedAt":"2026-06-15T12:00:05Z"}}}}`, nil)
	gate := &fakeGate{}
	client.Writes = gate

	at, err := client.MarkPullReady(t.Context(), NewToken(fakeToken), editRef(), "PR_x")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 6, 15, 12, 0, 5, 0, time.UTC), at, "its last activity, the change included")

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Equal(t, graphQLPath, sent[0].path)
	assert.Contains(t, sent[0].body["query"], "markPullRequestReadyForReview")
	assert.Contains(t, sent[0].body["query"], "updatedAt", "read in the same answer, at no cost")
	assert.Equal(t, map[string]any{"id": "PR_x"}, sent[0].body["variables"])
	assert.Equal(t, []string{ResourceGraphQL}, gate.allowed)
}

func TestConvertPullToDraftSendsOneGatedMutation(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceGraphQL, http.StatusOK,
		`{"data":{"convertPullRequestToDraft":{"pullRequest":{"isDraft":true,"updatedAt":"2026-06-15T12:00:05Z"}}}}`, nil)
	gate := &fakeGate{}
	client.Writes = gate

	at, err := client.ConvertPullToDraft(t.Context(), NewToken(fakeToken), editRef(), "PR_x")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 6, 15, 12, 0, 5, 0, time.UTC), at)

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Contains(t, sent[0].body["query"], "convertPullRequestToDraft")
	assert.Contains(t, sent[0].body["query"], "updatedAt")
	assert.Equal(t, []string{ResourceGraphQL}, gate.allowed)
}

func TestDraftChangeWithoutATimeReturnsZero(t *testing.T) {
	t.Parallel()

	client, _ := writeServer(t, ResourceGraphQL, http.StatusOK,
		`{"data":{"markPullRequestReadyForReview":{"pullRequest":{"isDraft":false}}}}`, nil)

	at, err := client.MarkPullReady(t.Context(), NewToken(fakeToken), editRef(), "PR_x")
	require.NoError(t, err, "the change went through all the same")
	assert.True(t, at.IsZero(), "no time when GitHub didn't say one")
}

func TestDraftChangeRefusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		draft  bool
		want   error
		words  string
	}{
		{
			name: "GitHub's own words", status: http.StatusOK, want: ErrGraphQL,
			body:  `{"errors":[{"message":"Pull request is not in draft state"}]}`,
			words: "GitHub didn't mark acme-org/example-repo#42 ready for review: Pull request is not in draft state",
		},
		{
			name: "left as it was", status: http.StatusOK, want: ErrEditIgnored,
			body:  `{"data":{"markPullRequestReadyForReview":{"pullRequest":{"isDraft":true}}}}`,
			words: "GitHub didn't mark acme-org/example-repo#42 ready for review.",
		},
		{
			name: "converted, left ready", status: http.StatusOK, draft: true, want: ErrEditIgnored,
			body:  `{"data":{"convertPullRequestToDraft":{"pullRequest":{"isDraft":false}}}}`,
			words: "GitHub didn't convert acme-org/example-repo#42 to a draft.",
		},
		{
			name: "no pull request", status: http.StatusOK, want: ErrMalformedResponse,
			body: `{"data":{"markPullRequestReadyForReview":null}}`,
		},
		{
			name: "refused over HTTP", status: http.StatusForbidden, want: nil,
			body:  `{"message":"Resource not accessible by integration"}`,
			words: "GitHub wouldn't change the draft status of acme-org/example-repo#42: Resource not accessible by integration.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _ := writeServer(t, ResourceGraphQL, tt.status, tt.body, nil)

			change := client.MarkPullReady
			if tt.draft {
				change = client.ConvertPullToDraft
			}

			at, err := change(t.Context(), NewToken(fakeToken), editRef(), "PR_x")
			require.Error(t, err)
			assert.True(t, at.IsZero(), "no time for a change that didn't go")

			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}

			if tt.words != "" {
				assert.Equal(t, tt.words, uierr.Message(err))
			}
		})
	}
}

func TestDraftChangeNeedsANodeID(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceGraphQL, http.StatusOK, `{}`, nil)

	_, err := client.MarkPullReady(t.Context(), NewToken(fakeToken), editRef(), "")
	require.ErrorIs(t, err, ErrInvalidItemRef)
	assert.Empty(t, rec.all(), "nothing is sent")
}
