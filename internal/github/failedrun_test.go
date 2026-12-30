package github

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
)

// The run the failed run tests look for: CI on a release branch, which ended 21 seconds before its
// notification.
const (
	failedWorkflow = "CI"
	failedOn       = "release/1.4"
	failedSHA      = "2222222222222222222222222222222222222222"
)

// failedAt is when the notification of the run the tests look for came.
func failedAt() time.Time {
	return time.Date(2026, time.December, 30, 19, 43, 57, 0, time.UTC)
}

// failedRunRequest asks for the run the failed run tests look for.
func failedRunRequest() FailedRunRequest {
	return FailedRunRequest{
		Repo:     repo.Name{Owner: filesOwner, Repo: "sdk"},
		Workflow: failedWorkflow, Branch: failedOn, At: failedAt(),
	}
}

// listedRun is one run as the REST API lists it, with change applied: by default the run
// the tests look for, CI's on failedOn, which failed.
func listedRun(id int64, change func(run *branchRun)) branchRun {
	run := branchRun{
		ID: id, WorkflowID: 9, Name: failedWorkflow, Path: ".github/workflows/ci.yml", DisplayTitle: "fix: close the pool",
		Event: pushEvent, Status: runCompleted, Conclusion: conclusionFailure, HeadBranch: failedOn, HeadSHA: failedSHA,
		RunAttempt: 1, CreatedAt: failedAt().Add(-5 * time.Minute), UpdatedAt: failedAt().Add(-21 * time.Second),
		SuiteID: fmt.Sprintf("CS_%d", id),
	}
	run.HeadRepository.FullName = "acme-org/sdk"

	if change != nil {
		change(&run)
	}

	return run
}

// failedJobsBody is the failed run query's answer on a branch: the job that failed at a
// step, and one that only sums the others up.
const failedJobsBody = `{"data": {
	"repository": {"defaultBranchRef": {"name": "main"}, "branch": {"name": "release/1.4"}, "tag": null},
	"suite": {"checkRuns": {"totalCount": 2, "nodes": [
		{"databaseId": 71, "name": "Lint", "steps": {"nodes": [
			{"name": "Set up job", "conclusion": "SUCCESS"}, {"name": "Run the linter", "conclusion": "FAILURE"},
			{"name": "Upload the report", "conclusion": "FAILURE"}]}},
		{"databaseId": 72, "name": "All checks passed", "steps": null}
	]}},
	"rateLimit": {"cost": 1}}}`

// failedRunServer answers the runs request with listed, the one for failed runs alone with
// failed, and the failed run query with jobs, recording each request.
type failedRunServer struct {
	listed, failed []branchRun
	jobs           string

	mu        sync.Mutex
	queries   []url.Values
	variables map[string]any
}

// ServeHTTP answers one request.
func (s *failedRunServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	setRateHeaders(w, ResourceCore, 4980, 20)

	if r.URL.Path == graphQLPath {
		var body struct {
			Variables map[string]any `json:"variables"`
		}

		_ = json.NewDecoder(r.Body).Decode(&body)
		s.variables = body.Variables
		_, _ = io.WriteString(w, s.jobs)

		return
	}

	s.queries = append(s.queries, r.URL.Query())

	runs := s.listed
	if r.URL.Query().Get("status") != "" {
		runs = s.failed
	}

	body, err := json.Marshal(struct {
		WorkflowRuns []branchRun `json:"workflow_runs"`
	}{runs})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)

		return
	}

	_, _ = w.Write(body)
}

func TestParseFailedRunReadsTheWorkflowAndTheBranch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		title string
		want  RunSubject
		ok    bool
	}{
		{title: "CI workflow run failed for release/1.4 branch", want: RunSubject{Workflow: failedWorkflow, Branch: failedOn}, ok: true},
		{title: "Release workflow run failed for v1.4.3 branch", want: RunSubject{Workflow: "Release", Branch: "v1.4.3"}, ok: true},
		{title: "CI workflow run, Attempt #2 failed for fix/pool branch", want: RunSubject{Workflow: "CI", Branch: "fix/pool"}, ok: true},
		{title: "CI workflow run failed at startup for release/1.4 branch", want: RunSubject{Workflow: failedWorkflow, Branch: failedOn}, ok: true},
		{
			title: "Test the workflow run helpers workflow run failed for release/1.4 branch",
			want:  RunSubject{Workflow: "Test the workflow run helpers", Branch: failedOn}, ok: true,
		},
		{title: "CI workflow run succeeded for main branch"},
		{title: "CI workflow run cancelled for main branch"}, //nolint:misspell // GitHub's own spelling
		{title: "workflow run failed for main branch"},
		{title: "CI workflow run failed for main branch, again"},
		{title: ""},
	}

	for _, tt := range tests {
		got, ok := ParseFailedRun(tt.title)
		assert.Equal(t, tt.ok, ok, tt.title)
		assert.Equal(t, tt.want, got, tt.title)
	}

	assert.Equal(t, "CI failed on release/1.4", RunSubject{Workflow: failedWorkflow, Branch: failedOn}.Words())
}

func TestFetchFailedRunReadsTheRunItsNotificationIsAbout(t *testing.T) {
	t.Parallel()

	srv := &failedRunServer{jobs: failedJobsBody, listed: []branchRun{
		// A run of another workflow that failed closer to the notification.
		listedRun(5, func(r *branchRun) {
			r.Name, r.WorkflowID, r.UpdatedAt = "Docs", 10, failedAt().Add(-2*time.Second)
		}),
		listedRun(4, nil),
		// An earlier failure of the same workflow, on the same branch.
		listedRun(3, func(r *branchRun) {
			r.CreatedAt, r.UpdatedAt = failedAt().Add(-2*time.Hour), failedAt().Add(-time.Hour)
		}),
		// A run GitHub shouldn't have listed, on another branch.
		listedRun(2, func(r *branchRun) { r.HeadBranch = "develop" }),
	}}
	client, rates := observingClient(t, srv.ServeHTTP)

	got, err := client.FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
	require.NoError(t, err)

	const page = "https://github.com/acme-org/sdk/actions/runs/4"

	assert.Equal(t, &FailedRun{
		ID: 4, URL: page, Workflow: "CI", File: ".github/workflows/ci.yml", Title: "fix: close the pool", Event: pushEvent,
		Ref: failedOn, Kind: RefBranch, Commit: failedSHA, DefaultBranch: "main", EndedAt: failedAt().Add(-21 * time.Second),
		Pulls: []int{}, JobCount: 2, Jobs: []FailedJob{
			{Name: "Lint", URL: page + "/job/71", Step: "Run the linter"},
			{Name: "All checks passed", URL: page + "/job/72"},
		},
	}, got)

	require.Len(t, srv.queries, 1, "one request finds a run the first page lists")
	assert.Equal(t, url.Values{"branch": {failedOn}, "per_page": {"50"}}, srv.queries[0])
	assert.Equal(t, "CS_4", srv.variables["suite"])
	assert.Equal(t, "refs/heads/"+failedOn, srv.variables["branch"])
	assert.Equal(t, "refs/tags/"+failedOn, srv.variables["tag"])

	spent := 0
	for _, r := range rates.all() {
		spent += r.spent
	}

	assert.Equal(t, 2, spent, "a REST request and a query of one point")
}

func TestFetchFailedRunSaysWhatTheRunWasOn(t *testing.T) {
	t.Parallel()

	jobs := func(branch, tag string) string {
		return fmt.Sprintf(`{"data": {"repository": {"defaultBranchRef": {"name": "main"}, "branch": %s, "tag": %s},
			"suite": null, "rateLimit": {"cost": 1}}}`, branch, tag)
	}
	ref := `{"name": "release/1.4"}`

	tests := []struct {
		name        string
		branch, tag string
		head        string
		kind        RefKind
		fork        repo.Name
	}{
		{name: "a branch", branch: ref, tag: jsonNull, head: "acme-org/sdk", kind: RefBranch},
		{name: "a tag", branch: jsonNull, tag: ref, head: "acme-org/sdk", kind: RefTag},
		{name: "a branch deleted since", branch: jsonNull, tag: jsonNull, head: "acme-org/sdk", kind: RefGone},
		{name: "a repository named in another case", branch: ref, tag: jsonNull, head: "Acme-Org/SDK", kind: RefBranch},
		{
			name: "a fork's branch, named as one of the repository's", branch: ref, tag: jsonNull, head: "octo-user/sdk",
			kind: RefGone, fork: repo.Name{Owner: "octo-user", Repo: "sdk"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := &failedRunServer{jobs: jobs(tt.branch, tt.tag), listed: []branchRun{
				listedRun(4, func(r *branchRun) { r.HeadRepository.FullName = tt.head }),
			}}

			got, err := newTestClient(t, srv.ServeHTTP).FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
			require.NoError(t, err)
			assert.Equal(t, tt.kind, got.Kind)
			assert.Equal(t, tt.fork, got.Fork)
			assert.Empty(t, got.Jobs)
			assert.NotNil(t, got.Jobs)
		})
	}
}

func TestFetchFailedRunSaysWhatBecameOfTheWorkflowSince(t *testing.T) {
	t.Parallel()

	newer := func(status, conclusion string) branchRun {
		return listedRun(8, func(r *branchRun) {
			r.CreatedAt, r.UpdatedAt = failedAt().Add(time.Hour), failedAt().Add(2*time.Hour)
			r.Status, r.Conclusion = status, conclusion
		})
	}
	again := func(status, conclusion string) branchRun {
		return listedRun(4, func(r *branchRun) {
			r.RunAttempt, r.UpdatedAt, r.Status, r.Conclusion = 2, failedAt().Add(time.Hour), status, conclusion
		})
	}

	tests := []struct {
		name   string
		listed []branchRun
		since  RunSince
		run    string
	}{
		{name: "nothing", listed: []branchRun{listedRun(4, nil)}},
		{name: "a newer run that passed", listed: []branchRun{newer(runCompleted, "success"), listedRun(4, nil)}, since: SincePassed, run: "8"},
		{name: "a newer run still going", listed: []branchRun{newer("in_progress", ""), listedRun(4, nil)}, since: SinceRunning, run: "8"},
		{name: "a newer run that failed too", listed: []branchRun{newer(runCompleted, conclusionFailure), listedRun(4, nil)}},
		{name: "the run itself, run again, passed", listed: []branchRun{again(runCompleted, "success")}, since: SincePassed, run: "4"},
		{name: "the run itself, being run again", listed: []branchRun{again("queued", "")}, since: SinceRunning, run: "4"},
		{
			name: "another workflow's newer run says nothing",
			listed: []branchRun{listedRun(8, func(r *branchRun) {
				r.WorkflowID, r.Name, r.Conclusion = 10, "Docs", "success"
				r.CreatedAt = failedAt().Add(time.Hour)
			}), listedRun(4, nil)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := &failedRunServer{jobs: failedJobsBody, listed: tt.listed}

			got, err := newTestClient(t, srv.ServeHTTP).FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
			require.NoError(t, err)
			assert.Equal(t, int64(4), got.ID)
			assert.Equal(t, tt.since, got.Since)

			want := ""
			if tt.run != "" {
				want = "https://github.com/acme-org/sdk/actions/runs/" + tt.run
			}

			assert.Equal(t, want, got.SinceURL)
		})
	}
}

func TestFetchFailedRunNamesTheRunsOwnPullRequests(t *testing.T) {
	t.Parallel()

	srv := &failedRunServer{jobs: failedJobsBody, listed: []branchRun{listedRun(4, func(r *branchRun) {
		require.NoError(t, json.Unmarshal([]byte(`[{"number": 14}, {"number": 0}]`), &r.PullRequests))
	})}}

	got, err := newTestClient(t, srv.ServeHTTP).FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
	require.NoError(t, err)
	assert.Equal(t, []int{14}, got.Pulls)
}

func TestFetchFailedRunLooksPastABusyBranchsFirstPage(t *testing.T) {
	t.Parallel()

	srv := &failedRunServer{jobs: failedJobsBody, failed: []branchRun{listedRun(4, nil)}, listed: []branchRun{
		listedRun(9, func(r *branchRun) {
			r.Conclusion, r.CreatedAt, r.UpdatedAt = "success", failedAt().Add(24*time.Hour), failedAt().Add(25*time.Hour)
		}),
	}}

	got, err := newTestClient(t, srv.ServeHTTP).FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
	require.NoError(t, err)
	assert.Equal(t, int64(4), got.ID)
	assert.Equal(t, SincePassed, got.Since, "the newest runs still say what became of it")
	require.Len(t, srv.queries, 2)
	assert.Equal(t, conclusionFailure, srv.queries[1].Get("status"))
}

func TestFetchFailedRunFailures(t *testing.T) {
	t.Parallel()

	later := listedRun(4, func(r *branchRun) { r.UpdatedAt = failedAt().Add(time.Hour) })

	tests := []struct {
		name string
		srv  *failedRunServer
		want error
	}{
		{name: "no such run", srv: &failedRunServer{}, want: ErrRunNotFound},
		{name: "a run that failed only later", srv: &failedRunServer{listed: []branchRun{later}}, want: ErrRunNotFound},
		{
			name: "no such repository", want: ErrRepositoryNotFound,
			srv: &failedRunServer{
				listed: []branchRun{listedRun(4, nil)},
				jobs:   `{"data": {"repository": null, "suite": null, "rateLimit": {"cost": 1}}}`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := newTestClient(t, tt.srv.ServeHTTP).FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
			require.ErrorIs(t, err, tt.want)
		})
	}

	t.Run("a repository the token can't see", func(t *testing.T) {
		t.Parallel()

		client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			setRateHeaders(w, ResourceCore, 4980, 20)
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message": "Not Found"}`)
		})

		_, err := client.FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
		require.ErrorIs(t, err, ErrRepositoryNotFound)
	})

	t.Run("an answer that isn't JSON", func(t *testing.T) {
		t.Parallel()

		client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			setRateHeaders(w, ResourceCore, 4980, 20)
			_, _ = io.WriteString(w, "<html>")
		})

		_, err := client.FetchFailedRun(t.Context(), NewToken(fakeToken), failedRunRequest())
		require.ErrorIs(t, err, ErrMalformedResponse)
	})
}

func TestFetchFailedRunSendsNothingItCantAsk(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("nothing is sent") })

	for name, change := range map[string]func(*FailedRunRequest){
		"no repository": func(r *FailedRunRequest) { r.Repo = repo.Name{} },
		"no workflow":   func(r *FailedRunRequest) { r.Workflow = "" },
		"no branch":     func(r *FailedRunRequest) { r.Branch = "" },
		"no time":       func(r *FailedRunRequest) { r.At = time.Time{} },
	} {
		req := failedRunRequest()
		change(&req)

		_, err := client.FetchFailedRun(t.Context(), NewToken(fakeToken), req)
		require.ErrorIs(t, err, ErrInvalidFailedRunRequest, name)
	}
}

// FuzzParseFailedRun checks that what a title names can stand in a run's words: a workflow,
// and a branch with no space.
func FuzzParseFailedRun(f *testing.F) {
	f.Add("CI workflow run failed for main branch")
	f.Add("CI workflow run, Attempt #2 failed for fix/pool branch")
	f.Add("workflow run failed for branch")

	f.Fuzz(func(t *testing.T, title string) {
		got, ok := ParseFailedRun(title)
		if !ok {
			return
		}

		if got.Workflow == "" || got.Branch == "" || strings.ContainsAny(got.Branch, " \t\n") {
			t.Errorf("%q named %+v", title, got)
		}
	})
}
