package github

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
)

// branchHeadsBody answers the branch heads query for a repository with the branch asked
// about, one without it, an empty one, and one GitHub could not find.
const branchHeadsBody = `{
  "data": {
    "r0": {"defaultBranchRef": {"name": "main", "target": {"oid": "1111111111111111111111111111111111111111"}},
      "branch": {"target": {"oid": "2222222222222222222222222222222222222222"}}},
    "r1": {"defaultBranchRef": {"name": "trunk", "target": {"oid": "3333333333333333333333333333333333333333"}},
      "branch": null},
    "r2": {"defaultBranchRef": null},
    "r3": null,
    "rateLimit": {"cost": 1}
  },
  "errors": [{"type": "NOT_FOUND", "path": ["r3"], "message": "Could not resolve to a Repository."}]
}`

func TestFetchBranchHeadsReadsWhereTheBranchesAre(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		query := readReleaseQuery(t, r)
		assert.True(t, strings.HasPrefix(query, "query BranchHeads {"), "a query, never a mutation")
		assert.Contains(t, query, `r0: repository(owner: "acme-org", name: "example-repo") { ...BranchHeadFields `+
			`branch: ref(qualifiedName: "refs/heads/develop") { target { oid } } }`)
		assert.Contains(t, query, `r2: repository(owner: "acme-org", name: "empty-repo") { ...BranchHeadFields }`)
		assert.Contains(t, query, "rateLimit { cost }", "the query reports its cost")
		assert.Equal(t, 4, releaseAliases(query), "a repository is asked about once")

		_, _ = io.WriteString(w, branchHeadsBody)
	})

	name := func(n string) repo.Name { return repo.Name{Owner: filesOwner, Repo: n} }

	got, err := client.FetchBranchHeads(t.Context(), NewToken(fakeToken), []BranchHeadsRequest{
		{Repo: name(exampleRepo), Branch: "develop"},
		{Repo: name("other-repo"), Branch: "develop"},
		{Repo: name("empty-repo")},
		{Repo: name("gone")},
		{Repo: repo.Name{Owner: "Acme-Org", Repo: "Example-Repo"}},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]BranchHeads{
		name(exampleRepo).Key():  {Default: "main", DefaultOID: sha1s("1"), BranchOID: sha1s("2")},
		name("other-repo").Key(): {Default: "trunk", DefaultOID: sha1s("3")},
		name("empty-repo").Key(): {},
	}, got, "one GitHub can't find is left out")
}

func TestFetchBranchHeadsAsksForAHundredAtATime(t *testing.T) {
	t.Parallel()

	var asked atomic.Int32

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)

		n := releaseAliases(readReleaseQuery(t, r))
		assert.LessOrEqual(t, n, branchHeadsBatch)

		_, _ = io.WriteString(w, answerEach(n, `{"defaultBranchRef": {"name": "main", "target": {"oid": "a"}}}`))
	})

	reqs := make([]BranchHeadsRequest, 0, 150)
	for _, r := range releaseRepos(150) {
		reqs = append(reqs, BranchHeadsRequest{Repo: r})
	}

	got, err := client.FetchBranchHeads(t.Context(), NewToken(fakeToken), reqs)
	require.NoError(t, err)
	assert.Len(t, got, 150)
	assert.EqualValues(t, 2, asked.Load())

	got, err = client.FetchBranchHeads(t.Context(), NewToken(fakeToken), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.EqualValues(t, 2, asked.Load(), "no repository asks nothing")
}

func TestFetchBranchHeadsFailsWithoutTheToken(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad "+fakeToken, http.StatusUnauthorized)
	})

	_, err := client.FetchBranchHeads(t.Context(), NewToken(fakeToken), []BranchHeadsRequest{{Repo: releaseRepos(1)[0]}})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), fakeToken)
}
