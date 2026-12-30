package failedruns

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// errOffline is GitHub not answering.
var errOffline = errors.New("dial tcp: no route to host")

// fakeClient answers every request with run or err, recording what was asked.
type fakeClient struct {
	run   github.FailedRun
	err   error
	asked []github.FailedRunRequest
}

func (f *fakeClient) FetchFailedRun(_ context.Context, _ github.Token, req github.FailedRunRequest,
) (*github.FailedRun, error) {
	f.asked = append(f.asked, req)

	if f.err != nil {
		return nil, f.err
	}

	run := f.run

	return &run, nil
}

// exampleRun is a release's run that failed, on its tag.
func exampleRun() github.FailedRun {
	return github.FailedRun{
		ID: 4, URL: "https://github.com/acme-org/sdk/actions/runs/4", Workflow: "Release",
		File: ".github/workflows/release.yml", Title: "fix: close the pool", Event: "push", Ref: "v1.4.3",
		Kind: github.RefTag, Commit: "2222222222222222222222222222222222222222", DefaultBranch: "main",
		EndedAt: time.Date(2026, time.December, 30, 19, 43, 36, 0, time.UTC),
		Jobs: []github.FailedJob{
			{Name: "Publish", URL: "https://github.com/acme-org/sdk/actions/runs/4/job/71", Step: "Upload"},
		},
		JobCount: 1,
	}
}

// exampleRequest asks for exampleRun as its notification names it.
func exampleRequest() Request {
	return Request{Repo: "acme-org/sdk", Workflow: "Release", Branch: "v1.4.3", At: "2026-12-30T19:43:57Z"}
}

// newService returns a Service over client, with a token to borrow.
func newService(client Client) *Service {
	return NewService(Config{Client: client, Tokens: &githubtest.Tokens{}})
}

func TestFindShowsTheRunAndKeepsItForTheLaunch(t *testing.T) {
	t.Parallel()

	client := &fakeClient{run: exampleRun()}
	svc := newService(client)

	got, err := svc.Find(t.Context(), exampleRequest())
	require.NoError(t, err)
	assert.Equal(t, Run{
		Key: "acme-org/sdk/4", ID: 4, Repo: "acme-org/sdk", URL: "https://github.com/acme-org/sdk/actions/runs/4",
		Workflow: "Release", File: ".github/workflows/release.yml", Title: "fix: close the pool", Event: "push",
		Ref: "v1.4.3", RefKind: RefTag, Commit: "2222222222222222222222222222222222222222",
		EndedAt: "2026-12-30T19:43:36Z", Pulls: []int{}, JobCount: 1, Jobs: []Job{
			{Name: "Publish", URL: "https://github.com/acme-org/sdk/actions/runs/4/job/71", Step: "Upload"},
		},
	}, got)
	assert.Equal(t, []github.FailedRunRequest{{
		Repo: repo.Name{Owner: "acme-org", Repo: "sdk"}, Workflow: "Release", Branch: "v1.4.3",
		At: time.Date(2026, time.December, 30, 19, 43, 57, 0, time.UTC),
	}}, client.asked)

	kept, ok := Found(svc, got.Key)
	assert.True(t, ok)
	assert.Equal(t, got, kept)

	_, ok = Found(svc, "acme-org/sdk/5")
	assert.False(t, ok, "a run never found")
	assert.Len(t, client.asked, 1, "the launch asks GitHub nothing more")
}

func TestAFixStartsFromTheRunsOwnBranchAlone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ref  string
		kind github.RefKind
		want string
	}{
		{name: "a branch of its own", ref: "release/1.4", kind: github.RefBranch, want: "release/1.4"},
		{name: "the default branch", ref: "main", kind: github.RefBranch},
		{name: "a tag, which takes no commit", ref: "v1.4.3", kind: github.RefTag},
		{name: "a branch deleted since", ref: "fix/pool", kind: github.RefGone},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			run := exampleRun()
			run.Ref, run.Kind = tt.ref, tt.kind

			got, err := newService(&fakeClient{run: run}).Find(t.Context(), exampleRequest())
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.StartsFrom)
		})
	}
}

func TestFindNamesAForksRun(t *testing.T) {
	t.Parallel()

	run := exampleRun()
	run.Ref, run.Kind, run.Fork = "main", github.RefGone, repo.Name{Owner: "octo-user", Repo: "sdk"}

	got, err := newService(&fakeClient{run: run}).Find(t.Context(), exampleRequest())
	require.NoError(t, err)
	assert.Equal(t, "octo-user/sdk", got.Fork)
	assert.Empty(t, got.StartsFrom)
}

func TestTheOldestRunFoundIsForgottenPastTheCap(t *testing.T) {
	t.Parallel()

	client := &fakeClient{run: exampleRun()}
	svc := newService(client)

	for id := range int64(maxKept + 1) {
		client.run.ID = id + 1

		_, err := svc.Find(t.Context(), exampleRequest())
		require.NoError(t, err)
	}

	_, ok := Found(svc, "acme-org/sdk/1")
	assert.False(t, ok)

	for _, id := range []int{2, maxKept + 1} {
		_, ok = Found(svc, "acme-org/sdk/"+strconv.Itoa(id))
		assert.True(t, ok, id)
	}

	// Found again, a run takes one place, its newest read.
	client.run.ID, client.run.Since = 2, github.SincePassed

	_, err := svc.Find(t.Context(), exampleRequest())
	require.NoError(t, err)
	assert.Len(t, svc.kept, maxKept)

	kept, ok := Found(svc, "acme-org/sdk/2")
	assert.True(t, ok)
	assert.Equal(t, SincePassed, kept.Since)
}

func TestFindSaysWhyItCant(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "a run GitHub no longer lists", err: github.ErrRunNotFound,
			want: "GitHub lists no failed Release run on v1.4.3 any more. It may have been deleted.",
		},
		{
			name: "a repository the token can't see", err: github.ErrRepositoryNotFound,
			want: "GitHub couldn't find acme-org/sdk, or your account can't see its workflow runs.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := newService(&fakeClient{err: tt.err}).Find(t.Context(), exampleRequest())
			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.want, uierr.Message(err))
		})
	}

	_, err := newService(&fakeClient{err: errOffline}).Find(t.Context(), exampleRequest())
	require.ErrorIs(t, err, errOffline)
}

func TestFindRefusesARequestThatNamesNoRun(t *testing.T) {
	t.Parallel()

	client := &fakeClient{run: exampleRun()}
	svc := newService(client)

	for name, change := range map[string]func(*Request){
		"no repository":    func(r *Request) { r.Repo = "sdk" },
		"no workflow":      func(r *Request) { r.Workflow = "" },
		"no branch":        func(r *Request) { r.Branch = "" },
		"no time":          func(r *Request) { r.At = "" },
		"a time not a day": func(r *Request) { r.At = "yesterday" },
	} {
		req := exampleRequest()
		change(&req)

		_, err := svc.Find(t.Context(), req)
		require.ErrorIs(t, err, ErrInvalidRequest, name)
	}

	assert.Empty(t, client.asked)
}
