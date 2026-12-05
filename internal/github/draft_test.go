package github

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/uierr"
)

func TestMarkPullReadySendsOneGatedMutation(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceGraphQL, http.StatusOK,
		`{"data":{"markPullRequestReadyForReview":{"pullRequest":{"isDraft":false}}}}`, nil)
	gate := &fakeGate{}
	client.Writes = gate

	require.NoError(t, client.MarkPullReady(t.Context(), NewToken(fakeToken), editRef(), "PR_x"))

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Equal(t, graphQLPath, sent[0].path)
	assert.Contains(t, sent[0].body["query"], "markPullRequestReadyForReview")
	assert.Equal(t, map[string]any{"id": "PR_x"}, sent[0].body["variables"])
	assert.Equal(t, []string{ResourceGraphQL}, gate.allowed)
}

func TestConvertPullToDraftSendsOneGatedMutation(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceGraphQL, http.StatusOK,
		`{"data":{"convertPullRequestToDraft":{"pullRequest":{"isDraft":true}}}}`, nil)
	gate := &fakeGate{}
	client.Writes = gate

	require.NoError(t, client.ConvertPullToDraft(t.Context(), NewToken(fakeToken), editRef(), "PR_x"))

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Contains(t, sent[0].body["query"], "convertPullRequestToDraft")
	assert.Equal(t, []string{ResourceGraphQL}, gate.allowed)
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

			err := change(t.Context(), NewToken(fakeToken), editRef(), "PR_x")
			require.Error(t, err)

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

	require.ErrorIs(t, client.MarkPullReady(t.Context(), NewToken(fakeToken), editRef(), ""), ErrInvalidItemRef)
	assert.Empty(t, rec.all(), "nothing is sent")
}
