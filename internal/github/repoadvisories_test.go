package github

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// advisoryPath is the REST path of the test's advisory.
const advisoryPath = "/repos/acme-org/example-repo/security-advisories/GHSA-2c3f-4g5h-6j7m"

// advisoryJSON is the test's advisory as GitHub answers it, in state.
func advisoryJSON(state string) string {
	return `{"ghsa_id":"GHSA-2c3f-4g5h-6j7m","cve_id":null,"summary":"A short read panics","description":"A crafted read","severity":"high",` +
		`"state":"` + state + `","html_url":"https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m",` +
		`"updated_at":"2026-12-21T19:52:58Z","published_at":null,` +
		`"private_fork":{"full_name":"acme-org/example-repo-ghsa-2c3f-4g5h-6j7m"},` +
		`"vulnerabilities":[{"package":{"ecosystem":"go","name":"example.com/acme/widget"},"patched_versions":"",` +
		`"vulnerable_functions":[],"vulnerable_version_range":"<= 1.2.0"}]}`
}

// testAdvisory names the test's advisory.
func testAdvisory() AdvisoryRef {
	return AdvisoryRef{Repo: repo.Name{Owner: filesOwner, Repo: exampleRepo}, GHSA: "GHSA-2c3f-4g5h-6j7m"}
}

// bodyOf is the body a request sent, as JSON.
func bodyOf(t *testing.T, sent sentWrite) string {
	t.Helper()

	raw, err := json.Marshal(sent.body)
	require.NoError(t, err)

	return string(raw)
}

func TestFetchAdvisoryReadsItFromTheRepositoryItIsFor(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusOK, advisoryJSON(AdvisoryTriage), map[string]string{"ETag": `W/"a1"`})

	got, err := client.FetchAdvisory(t.Context(), NewToken(fakeToken), testAdvisory(), "")
	require.NoError(t, err)
	assert.Equal(t, &RepoAdvisory{
		GHSA: "GHSA-2c3f-4g5h-6j7m", Summary: "A short read panics", Description: "A crafted read", Severity: "high", State: AdvisoryTriage,
		URL:  "https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m",
		Fork: repo.Name{Owner: filesOwner, Repo: forkRepo},
		Packages: []AdvisoryPackage{{
			Ecosystem: "go", Name: "example.com/acme/widget", Range: "<= 1.2.0", Functions: []string{},
		}},
		UpdatedAt: time.Date(2026, 12, 21, 19, 52, 58, 0, time.UTC), ETag: `W/"a1"`,
	}, got)

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Equal(t, http.MethodGet, sent[0].method)
	assert.Equal(t, advisoryPath, sent[0].path)
}

func TestFetchAdvisoryUnchangedSinceTheLastReadIsFree(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, `W/"a1"`, r.Header.Get("If-None-Match"))
		w.WriteHeader(http.StatusNotModified)
	})

	_, err := client.FetchAdvisory(t.Context(), NewToken(fakeToken), testAdvisory(), `W/"a1"`)
	require.ErrorIs(t, err, ErrNotModified)
	require.NotErrorIs(t, err, ErrAdvisoryHidden)
}

func TestAnAdvisoryTheAccountCantSee(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		headers map[string]string
		hidden  bool
		scope   bool
	}{
		{name: "not shown", status: http.StatusNotFound, hidden: true},
		{name: "refused", status: http.StatusForbidden, hidden: true},
		{
			name: "for want of a scope", status: http.StatusNotFound, hidden: true, scope: true,
			headers: map[string]string{"X-OAuth-Scopes": "gist", "X-Accepted-OAuth-Scopes": "repo, repository_advisories:read"},
		},
		{
			name: "with the scope that holds it", status: http.StatusNotFound, hidden: true,
			headers: map[string]string{"X-OAuth-Scopes": "repo", "X-Accepted-OAuth-Scopes": "repository_advisories:read"},
		},
		{name: "GitHub failing", status: http.StatusBadGateway},
		{name: "a token refused", status: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _ := writeServer(t, ResourceCore, tt.status, `{"message":"Not Found"}`, tt.headers)

			_, err := client.FetchAdvisory(t.Context(), NewToken(fakeToken), testAdvisory(), "")
			require.Error(t, err)
			assert.Equal(t, tt.hidden, errors.Is(err, ErrAdvisoryHidden))
			assert.Equal(t, tt.scope, errors.Is(err, ErrScopeRefused))
		})
	}
}

func TestAdvisoryRequestsCheckWhatTheyName(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusOK, `{}`, nil)
	gate := &fakeGate{}
	client.Writes = gate
	tok := NewToken(fakeToken)

	for _, ref := range []AdvisoryRef{
		{},
		{Repo: testAdvisory().Repo},
		{Repo: testAdvisory().Repo, GHSA: "GHSA-2c3f-4g5h-6j7m/forks"},
		{Repo: repo.Name{Owner: "..", Repo: exampleRepo}, GHSA: testAdvisory().GHSA},
	} {
		_, err := client.FetchAdvisory(t.Context(), tok, ref, "")
		require.ErrorIs(t, err, ErrInvalidWrite)

		_, err = client.FetchAdvisoryComments(t.Context(), tok, ref, "")
		require.ErrorIs(t, err, ErrInvalidWrite)

		_, err = client.AcceptAdvisory(t.Context(), tok, ref)
		require.ErrorIs(t, err, ErrInvalidWrite)

		_, err = client.AddAdvisoryComment(t.Context(), tok, ref, "text")
		require.ErrorIs(t, err, ErrInvalidWrite)
	}

	_, err := client.AddAdvisoryComment(t.Context(), tok, testAdvisory(), " \n")
	require.ErrorIs(t, err, ErrInvalidWrite, "a comment needs text")

	_, err = client.FetchForkPulls(t.Context(), tok, testAdvisory().Repo, "")
	require.ErrorIs(t, err, ErrInvalidItemRef, "only a private fork's pull requests are read")

	assert.Empty(t, rec.all(), "nothing is sent")
	assert.Empty(t, gate.allowed)
}

func TestAcceptAdvisorySendsOneGatedChange(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusOK, advisoryJSON(AdvisoryDraft), nil)
	gate := &fakeGate{}
	client.Writes = gate

	got, err := client.AcceptAdvisory(t.Context(), NewToken(fakeToken), testAdvisory())
	require.NoError(t, err)
	assert.Equal(t, AdvisoryDraft, got.State)

	sent := rec.all()
	require.Len(t, sent, 1)
	assert.Equal(t, http.MethodPatch, sent[0].method)
	assert.Equal(t, advisoryPath, sent[0].path)
	assert.JSONEq(t, `{"state":"draft"}`, bodyOf(t, sent[0]), "nothing but the state changes")
	assert.Equal(t, []string{ResourceCore}, gate.allowed)
}

func TestAcceptAdvisoryRefused(t *testing.T) {
	t.Parallel()

	ignored, _ := writeServer(t, ResourceCore, http.StatusOK, advisoryJSON(AdvisoryTriage), nil)

	_, err := ignored.AcceptAdvisory(t.Context(), NewToken(fakeToken), testAdvisory())
	require.ErrorIs(t, err, ErrEditIgnored)
	assert.Equal(t, "GitHub didn't accept GHSA-2c3f-4g5h-6j7m of acme-org/example-repo: it is still in triage.", uierr.Message(err))

	refused, _ := writeServer(t, ResourceCore, http.StatusForbidden, `{}`, nil)

	_, err = refused.AcceptAdvisory(t.Context(), NewToken(fakeToken), testAdvisory())
	require.ErrorIs(t, err, ErrAdvisoryHidden)
	assert.Equal(t, "GitHub wouldn't accept GHSA-2c3f-4g5h-6j7m of acme-org/example-repo: "+
		"it takes an admin or a security manager of the repository.", uierr.Message(err))

	other, _ := writeServer(t, ResourceCore, http.StatusOK, `{"ghsa_id":"GHSA-8p9q-r2v3-w4x5","state":"draft"}`, nil)

	_, err = other.AcceptAdvisory(t.Context(), NewToken(fakeToken), testAdvisory())
	require.ErrorIs(t, err, ErrMalformedResponse, "an answer about another advisory")
}

func TestSetAdvisoryPackagesSendsEveryPackageWhole(t *testing.T) {
	t.Parallel()

	const answered = `{"ghsa_id":"GHSA-2c3f-4g5h-6j7m","state":"draft","vulnerabilities":[` +
		`{"package":{"ecosystem":"go","name":"example.com/acme/widget"},"patched_versions":"1.2.1",` +
		`"vulnerable_functions":["Read"],"vulnerable_version_range":"< 1.2.1"},` +
		`{"package":{"ecosystem":"npm","name":"widget"},"patched_versions":"","vulnerable_version_range":"< 3"}]}`

	packages := []AdvisoryPackage{
		{Ecosystem: "go", Name: "example.com/acme/widget", Range: "< 1.2.1", Patched: "1.2.1", Functions: []string{"Read"}},
		{Ecosystem: "npm", Name: "widget", Range: "< 3"},
	}

	client, rec := writeServer(t, ResourceCore, http.StatusOK, answered, nil)
	gate := &fakeGate{}
	client.Writes = gate

	got, err := client.SetAdvisoryPackages(t.Context(), NewToken(fakeToken), testAdvisory(), packages)
	require.NoError(t, err)
	assert.Equal(t, "1.2.1", got.Packages[0].Patched)
	assert.JSONEq(t, `{"vulnerabilities":[`+
		`{"package":{"ecosystem":"go","name":"example.com/acme/widget"},"vulnerable_version_range":"< 1.2.1",`+
		`"patched_versions":"1.2.1","vulnerable_functions":["Read"]},`+
		`{"package":{"ecosystem":"npm","name":"widget"},"vulnerable_version_range":"< 3","patched_versions":"",`+
		`"vulnerable_functions":[]}]}`, bodyOf(t, rec.all()[0]),
		"GitHub replaces the list, so nothing of it is left out, and nothing else changes")
	assert.Equal(t, []string{ResourceCore}, gate.allowed)

	packages[1].Patched = "3.0.0"
	_, err = client.SetAdvisoryPackages(t.Context(), NewToken(fakeToken), testAdvisory(), packages)
	require.ErrorIs(t, err, ErrEditIgnored)

	_, err = client.SetAdvisoryPackages(t.Context(), NewToken(fakeToken), testAdvisory(), nil)
	require.ErrorIs(t, err, ErrInvalidWrite, "an empty list would wipe the advisory's")
	assert.Len(t, rec.all(), 2)
}

func TestPublishAdvisorySendsOneGatedChange(t *testing.T) {
	t.Parallel()

	client, rec := writeServer(t, ResourceCore, http.StatusOK, advisoryJSON(AdvisoryPublished), nil)
	gate := &fakeGate{}
	client.Writes = gate

	got, err := client.PublishAdvisory(t.Context(), NewToken(fakeToken), testAdvisory())
	require.NoError(t, err)
	assert.Equal(t, AdvisoryPublished, got.State)
	assert.JSONEq(t, `{"state":"published"}`, bodyOf(t, rec.all()[0]), "nothing but the state changes")
	assert.Equal(t, []string{ResourceCore}, gate.allowed)

	ignored, _ := writeServer(t, ResourceCore, http.StatusOK, advisoryJSON(AdvisoryDraft), nil)

	_, err = ignored.PublishAdvisory(t.Context(), NewToken(fakeToken), testAdvisory())
	require.ErrorIs(t, err, ErrEditIgnored)
	assert.Equal(t, "GitHub didn't publish GHSA-2c3f-4g5h-6j7m of acme-org/example-repo: it is still in draft.", uierr.Message(err))
}

func TestAdvisoryComments(t *testing.T) {
	t.Parallel()

	const comment = `{"id":7,"body":"Fix pushed","html_url":"https://github.com/x","created_at":"2026-12-21T19:54:41Z",` +
		`"user":{"login":"` + octoOther + `"}}`

	want := AdvisoryComment{
		ID: 7, Author: octoOther, Body: "Fix pushed", URL: "https://github.com/x",
		CreatedAt: time.Date(2026, 12, 21, 19, 54, 41, 0, time.UTC),
	}

	client, rec := writeServer(t, ResourceCore, http.StatusOK, `[`+comment+`,{"id":8,"body":"","user":null}]`, nil)

	got, err := client.FetchAdvisoryComments(t.Context(), NewToken(fakeToken), testAdvisory(), "")
	require.NoError(t, err)
	assert.Equal(t, []AdvisoryComment{want, {ID: 8}}, got.Comments)
	assert.Equal(t, advisoryPath+"/comments", rec.all()[0].path)

	client, rec = writeServer(t, ResourceCore, http.StatusCreated, comment, nil)
	gate := &fakeGate{}
	client.Writes = gate

	posted, err := client.AddAdvisoryComment(t.Context(), NewToken(fakeToken), testAdvisory(), "Fix pushed")
	require.NoError(t, err)
	assert.Equal(t, &want, posted)
	assert.Equal(t, http.MethodPost, rec.all()[0].method)
	assert.Equal(t, map[string]any{"body": "Fix pushed"}, rec.all()[0].body)
	assert.Equal(t, []string{ResourceCore}, gate.allowed)
}

func TestFetchForkPullsReadsOpenAndMergedOnes(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/repos/acme-org/"+forkRepo+"/pulls", r.URL.Path)
		assert.Equal(t, "all", r.URL.Query().Get("state"))

		_, _ = io.WriteString(w, `[{"number":2,"title":"A follow-up","html_url":"u2","state":"open","draft":true,"merged_at":null},`+
			`{"number":1,"title":"Bound the read","html_url":"u1","state":"closed","merged_at":"2026-12-27T10:00:00Z","head":{"sha":"abc123"}}]`)
	})

	got, err := client.FetchForkPulls(t.Context(), NewToken(fakeToken), repo.Name{Owner: filesOwner, Repo: forkRepo}, "")
	require.NoError(t, err)
	assert.Equal(t, []ForkPull{
		{Number: 2, Title: "A follow-up", URL: "u2", Open: true, Draft: true},
		{Number: 1, Title: "Bound the read", URL: "u1", Head: "abc123", MergedAt: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)},
	}, got.Pulls)
}
