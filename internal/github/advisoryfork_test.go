package github

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// forkRepo is a security advisory's temporary private fork of example-repo.
const forkRepo = "example-repo-ghsa-2c3f-4g5h-6j7m"

// forkPullID is the node ID of the pull request on forkRepo.
const forkPullID = "PR_fork"

// forkRef is a pull request on forkRepo.
func forkRef() item.Ref {
	return item.Ref{Repo: repo.Name{Owner: filesOwner, Repo: forkRepo}, Number: 1, Kind: item.KindPR}
}

// forkAnswers are what the fake GitHub answers, one per request in turn, past the last of
// which every request gets the last.
type forkAnswers []string

// forkServer answers each GraphQL request with the next of answers, recording what it got,
// with a GraphQL budget reading.
func forkServer(t *testing.T, answers forkAnswers) (*Client, *writeRecorder) {
	t.Helper()

	rec := &writeRecorder{}

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		assert.NoError(t, err)

		sent := sentWrite{method: r.Method, path: r.URL.Path}
		if len(raw) > 0 {
			assert.NoError(t, json.Unmarshal(raw, &sent.body))
		}

		rec.mu.Lock()
		n := len(rec.got)
		rec.got = append(rec.got, sent)
		rec.mu.Unlock()

		setRateHeaders(w, ResourceGraphQL, 4990, 10)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, answers[min(n, len(answers)-1)])
	})

	return client, rec
}

// forkPull is the pull request's fields as the fake GitHub answers them, assigned to
// assignees and labeled labels (JSON arrays of nodes).
func forkPull(assignees, labels string) string {
	return `{"id":"` + forkPullID + `","updatedAt":"2026-12-21T23:50:00Z","assignees":{"nodes":` + assignees +
		`},"labels":{"nodes":` + labels + `}}`
}

// forkIDsAnswer is the ID query's answer: the pull request, the repository's own fields
// (labels by alias), and the rest of the data (people by alias), each a JSON fragment that
// starts with a comma when given.
func forkIDsAnswer(pull, repoFields, rest string) string {
	return `{"data":{"repository":{"issueOrPullRequest":` + pull + repoFields + `}` + rest +
		`,"rateLimit":{"cost":1,"remaining":4990,"resetAt":"2026-12-22T00:00:00Z","limit":5000,"used":10}}}`
}

func TestAnAdvisoryForksPullRequestIsNeverMergedNorUpdated(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{`{}`})
	gate := &fakeGate{}
	client.Writes = gate
	tok := NewToken(fakeToken)

	_, mergeErr := client.MergePull(t.Context(), tok, forkRef(), MergeInput{SHA: headSHA, Method: MergeMethodSquash})
	_, autoErr := client.EnableAutoMerge(t.Context(), tok, forkRef(), forkPullID, MergeMethodSquash, headSHA)
	_, updateErr := client.UpdateBranch(t.Context(), tok, forkRef(), headSHA)

	for _, err := range []error{mergeErr, autoErr} {
		require.ErrorIs(t, err, ErrAdvisoryFork)
		require.ErrorIs(t, err, ErrNotMergeable, "nothing was merged, and nothing is to be tried again")
		assert.Equal(t, "GitHub merges this only from its security advisory's page.", uierr.Message(err))
	}

	require.ErrorIs(t, updateErr, ErrAdvisoryFork)
	assert.Equal(t, "GitHub doesn't update a branch on a security advisory's private fork.", uierr.Message(updateErr))

	assert.Empty(t, rec.all(), "GitHub is asked nothing")
	assert.Empty(t, gate.allowed, "nor is the write gate")
}

func TestAdvisoryURL(t *testing.T) {
	t.Parallel()

	parent, ghsa, ok := forkRef().Repo.Advisory()
	require.True(t, ok)
	assert.Equal(t, "https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m",
		AdvisoryURL(parent, ghsa))
}

func TestAssigningOnAnAdvisoryForkReadsTheIDsAndSendsOneGatedMutation(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		forkIDsAnswer(forkPull(`[]`, `[]`), "", `,"u0":{"id":"U_me"}`),
		`{"data":{"addAssigneesToAssignable":{"assignable":` + forkPull(`[{"login":"octo-me"}]`, `[]`) + `}}}`,
	})
	gate := &fakeGate{}
	client.Writes = gate

	edited, err := client.AddAssignees(t.Context(), NewToken(fakeToken), forkRef(), []string{"octo-me"})
	require.NoError(t, err)
	assert.Equal(t, []string{"octo-me"}, edited.Assignees)
	assert.Equal(t, time.Date(2026, 12, 21, 23, 50, 0, 0, time.UTC), edited.UpdatedAt)

	sent := rec.all()
	require.Len(t, sent, 2, "one read of the IDs, one mutation, and no REST request")

	for _, s := range sent {
		assert.Equal(t, graphQLPath, s.path)
	}

	assert.Contains(t, sent[0].body["query"], "issueOrPullRequest(number: $number)")
	assert.Contains(t, sent[0].body["query"], "u0: user(login: $u0) { id }")
	assert.Contains(t, sent[0].body["query"], "rateLimit", "the read counts what it costs")
	vars, err := json.Marshal(sent[0].body["variables"])
	require.NoError(t, err)
	assert.JSONEq(t, `{"owner":"`+filesOwner+`","name":"`+forkRepo+`","number":1,"u0":"octo-me"}`, string(vars))

	assert.Contains(t, sent[1].body["query"], "addAssigneesToAssignable")
	assert.Equal(t, map[string]any{"id": forkPullID, "ids": []any{"U_me"}}, sent[1].body["variables"])
	assert.Equal(t, []string{ResourceGraphQL}, gate.allowed, "only the mutation goes through the write gate")
}

func TestUnassigningOnAnAdvisoryForkSendsTheRemoval(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		forkIDsAnswer(forkPull(`[{"login":"octo-me"}]`, `[]`), "", `,"u0":{"id":"U_me"}`),
		`{"data":{"removeAssigneesFromAssignable":{"assignable":` + forkPull(`[]`, `[]`) + `}}}`,
	})

	edited, err := client.RemoveAssignee(t.Context(), NewToken(fakeToken), forkRef(), "octo-me")
	require.NoError(t, err)
	assert.Equal(t, []string{}, edited.Assignees)

	sent := rec.all()
	require.Len(t, sent, 2)
	assert.Contains(t, sent[1].body["query"], "removeAssigneesFromAssignable")
}

func TestAssigningSomeoneGitHubHasNoAccountForOnAnAdvisoryForkSendsNothing(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		`{"data":{"repository":{"issueOrPullRequest":` + forkPull(`[]`, `[]`) + `},"u0":null},` +
			`"errors":[{"type":"NOT_FOUND","path":["u0"],"message":"Could not resolve to a User with the login of 'ghost'."}]}`,
	})
	gate := &fakeGate{}
	client.Writes = gate

	_, err := client.AddAssignees(t.Context(), NewToken(fakeToken), forkRef(), []string{"ghost"})
	require.ErrorIs(t, err, ErrEditIgnored)
	assert.Equal(t, "GitHub didn't assign ghost to acme-org/"+forkRepo+"#1. They may not be someone it can be assigned to.",
		uierr.Message(err))
	assert.Len(t, rec.all(), 1, "no mutation with no one in it")
	assert.Empty(t, gate.allowed)
}

func TestAnAdvisoryForksRefusalSaysWhatGitHubSaid(t *testing.T) {
	t.Parallel()

	client, _ := forkServer(t, forkAnswers{
		forkIDsAnswer(forkPull(`[]`, `[]`), "", `,"u0":{"id":"U_me"}`),
		`{"data":null,"errors":[{"type":"FORBIDDEN","message":"Resource not accessible by integration"}]}`,
	})

	_, err := client.AddAssignees(t.Context(), NewToken(fakeToken), forkRef(), []string{"octo-me"})
	require.ErrorIs(t, err, ErrGraphQL)
	assert.Equal(t, "GitHub didn't assign octo-me to acme-org/"+forkRepo+"#1: Resource not accessible by integration.",
		uierr.Message(err))
}

func TestAnAdvisoryForksPullRequestGitHubCantFindIsGone(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		`{"data":{"repository":null,"u0":null},"errors":[{"type":"NOT_FOUND","path":["repository"],` +
			`"message":"Could not resolve to a Repository with the name 'acme-org/` + forkRepo + `'."}]}`,
	})

	_, err := client.AddAssignees(t.Context(), NewToken(fakeToken), forkRef(), []string{"octo-me"})
	require.ErrorIs(t, err, ErrPullGone)
	assert.Equal(t, "GitHub could not find acme-org/"+forkRepo+"#1, or your account cannot see it.", uierr.Message(err))
	assert.Len(t, rec.all(), 1)
}

func TestLabelingOnAnAdvisoryForkGoesThroughGraphQL(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		forkIDsAnswer(forkPull(`[]`, `[]`), `,"l0":{"id":"LA_bug"}`, ""),
		`{"data":{"addLabelsToLabelable":{"labelable":` + forkPull(`[]`, `[{"name":"bug","color":"D73A4A"}]`) + `}}}`,
	})

	labels, err := client.AddLabels(t.Context(), NewToken(fakeToken), forkRef(), []string{"bug"})
	require.NoError(t, err)
	assert.Equal(t, []Label{{Name: "bug", Color: "#d73a4a"}}, labels)

	sent := rec.all()
	require.Len(t, sent, 2)
	assert.Contains(t, sent[0].body["query"], "l0: label(name: $l0) { id }")
	assert.Contains(t, sent[1].body["query"], "addLabelsToLabelable")
	assert.Equal(t, map[string]any{"id": forkPullID, "ids": []any{"LA_bug"}}, sent[1].body["variables"])
}

func TestLabelingOnAnAdvisoryForkWithALabelTheRepositoryLacksSaysSo(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{forkIDsAnswer(forkPull(`[]`, `[]`), `,"l0":null`, "")})

	_, err := client.AddLabels(t.Context(), NewToken(fakeToken), forkRef(), []string{"nope"})
	require.ErrorIs(t, err, ErrEditIgnored)
	assert.Len(t, rec.all(), 1)
}

func TestUnlabelingOnAnAdvisoryForkSendsTheRemovalAndKeepsTheRest(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		forkIDsAnswer(forkPull(`[]`, `[{"name":"bug","color":"d73a4a"},{"name":"security","color":"ee0701"}]`),
			`,"l0":{"id":"LA_bug"}`, ""),
		`{"data":{"removeLabelsFromLabelable":{"labelable":` + forkPull(`[]`, `[{"name":"security","color":"ee0701"}]`) + `}}}`,
	})

	labels, err := client.RemoveLabel(t.Context(), NewToken(fakeToken), forkRef(), "bug")
	require.NoError(t, err)
	assert.Equal(t, []Label{{Name: "security", Color: "#ee0701"}}, labels)

	sent := rec.all()
	require.Len(t, sent, 2)
	assert.Contains(t, sent[1].body["query"], "removeLabelsFromLabelable")
}

func TestUnlabelingOnAnAdvisoryForkALabelTheRepositoryLacksLeavesItAsItIs(t *testing.T) {
	t.Parallel()

	client, rec := forkServer(t, forkAnswers{
		forkIDsAnswer(forkPull(`[]`, `[{"name":"security","color":"ee0701"}]`), `,"l0":null`, ""),
	})

	labels, err := client.RemoveLabel(t.Context(), NewToken(fakeToken), forkRef(), "nope")
	require.NoError(t, err)
	assert.Equal(t, []Label{{Name: "security", Color: "#ee0701"}}, labels, "the labels as they are")
	assert.Len(t, rec.all(), 1)
}

func TestCommentingOnAnAdvisoryForkGoesOnItsAdvisory(t *testing.T) {
	t.Parallel()

	const url = "https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m#advisory-comment-9"

	client, rec := writeServer(t, ResourceCore, http.StatusCreated,
		`{"id":9,"html_url":"`+url+`","body":"I'm reviewing this","created_at":"2026-12-28T19:11:05Z"}`, nil)
	gate := &fakeGate{}
	client.Writes = gate

	comment, err := client.AddComment(t.Context(), NewToken(fakeToken), forkRef(), "I'm reviewing this")
	require.NoError(t, err)
	assert.Equal(t, &Comment{ID: 9, URL: url, CreatedAt: time.Date(2026, 12, 28, 19, 11, 5, 0, time.UTC)}, comment)

	sent := rec.all()
	require.Len(t, sent, 1, "GitHub takes no comment on the fork, so it isn't asked")
	assert.Equal(t, http.MethodPost, sent[0].method)
	assert.Equal(t, advisoryPath+"/comments", sent[0].path)
	assert.Equal(t, map[string]any{"body": "I'm reviewing this"}, sent[0].body)
	assert.Equal(t, []string{ResourceCore}, gate.allowed)
}

func TestACommentAnAdvisoryRefusesIsARefusal(t *testing.T) {
	t.Parallel()

	client, _ := writeServer(t, ResourceCore, http.StatusForbidden, `{"message":"Forbidden"}`, nil)

	_, err := client.AddComment(t.Context(), NewToken(fakeToken), forkRef(), "I'm reviewing this")
	require.ErrorIs(t, err, ErrAdvisoryHidden)
	assert.True(t, IsRefused(err), "trying again on its own won't change it")
	assert.Contains(t, uierr.Message(err), "GHSA-2c3f-4g5h-6j7m")
}
