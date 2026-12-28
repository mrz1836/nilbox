package github

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
)

func TestLandedIsOnlyWhatTheDefaultBranchHolds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   bool
		err    error
	}{
		{name: "in its history", status: http.StatusOK, body: `{"status":"behind","ahead_by":0,"behind_by":2}`, want: true},
		{name: "with commits of its own", status: http.StatusOK, body: `{"status":"diverged","ahead_by":1,"behind_by":2}`},
		{name: "never left the private fork", status: http.StatusNotFound, body: `{"message":"Not Found"}`},
		{name: "an answer that doesn't say", status: http.StatusOK, body: `{}`, err: ErrMalformedResponse},
		{name: "GitHub failing", status: http.StatusBadGateway, body: `{}`, err: ErrUnexpectedStatus},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, rec := writeServer(t, ResourceCore, tt.status, tt.body, nil)

			got, err := client.Landed(t.Context(), NewToken(fakeToken), testAdvisory().Repo, headSHA)
			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.want, got)

			sent := rec.all()
			require.NotEmpty(t, sent)
			assert.Equal(t, http.MethodGet, sent[0].method)
			assert.Equal(t, "/repos/acme-org/example-repo/compare/HEAD..."+headSHA, sent[0].path)
		})
	}
}

func TestLandedChecksWhatItNames(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusOK, `{"ahead_by":0}`, nil)

	_, err := client.Landed(t.Context(), NewToken(fakeToken), testAdvisory().Repo, "main")
	require.ErrorIs(t, err, ErrInvalidWrite)

	_, err = client.Landed(t.Context(), NewToken(fakeToken), repo.Name{Owner: "..", Repo: "x"}, headSHA)
	require.ErrorIs(t, err, repo.ErrInvalid)

	assert.Empty(t, rec.all())
}
