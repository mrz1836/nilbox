package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
)

// GitHub notifies whoever started a workflow run that it failed with a thread that names no
// run: its subject has no URL, and only its title says which workflow failed, and on which
// branch, as in "CI workflow run failed for main branch", a tag called a branch too. The app
// reads the two from the title (ParseFailedRun), and finds the run by them and by when the
// thread was updated, seconds after the run ended (FetchFailedRun), only when the user asks.

const (
	// branchRunsMax is how many of a branch's runs the search for a failed one lists, the
	// newest first.
	branchRunsMax = 50

	// failedJobsMax is how many of a run's failed jobs are read, and jobStepsMax how many
	// steps of each, among which the one that failed is found.
	failedJobsMax = 20
	jobStepsMax   = 100

	// runNoticeSkew is how long after a run's notification its end may still be, for clocks
	// that disagree. Measured in December 2026, the notification came 21 to 28 seconds after
	// the run ended.
	runNoticeSkew = time.Minute

	// conclusionSuccess is a run that passed.
	conclusionSuccess = "success"

	// githubSite is GitHub's website, which a run's and a job's page are under.
	githubSite = "https://github.com/"
)

// failedRunTitle is the title of a notification about a workflow run that failed: the
// workflow's name, and the branch or the tag it ran on, neither of whose names can hold a
// space.
var failedRunTitle = regexp.MustCompile(`^(.+) workflow run(?:, Attempt #[0-9]+)? failed(?: at startup)? for (\S+) branch$`)

var (
	// ErrInvalidFailedRunRequest is returned for a FailedRunRequest without a repository, a
	// workflow, a branch, or a time; it is never sent.
	ErrInvalidFailedRunRequest = errors.New("invalid failed run request")

	// ErrRunNotFound is returned when GitHub lists no failed run of the workflow on the
	// branch, by the time asked about.
	ErrRunNotFound = errors.New("GitHub lists no such failed workflow run")
)

// RunSubject is the failed workflow run a notification is about, as its title names it.
// Every field is a plain value.
type RunSubject struct {
	// Workflow is the workflow's name, and Branch the branch it ran on, or the tag, which
	// GitHub calls a branch too.
	Workflow string
	Branch   string
}

// ParseFailedRun reads which workflow run failed from the title of a notification about it,
// and reports false for any other title, such as one about a run that succeeded.
func ParseFailedRun(title string) (RunSubject, bool) {
	m := failedRunTitle.FindStringSubmatch(title)
	if m == nil {
		return RunSubject{}, false
	}

	return RunSubject{Workflow: m[1], Branch: m[2]}, true
}

// Words says what failed in a few words, as in "CI failed on main": how a session that fixes
// the run is titled, by which the run's notification finds it.
func (s RunSubject) Words() string {
	return s.Workflow + " failed on " + s.Branch
}

// FailedRunRequest asks for the workflow run a notification says failed.
type FailedRunRequest struct {
	RunSubject

	Repo repo.Name

	// At is when the notification was updated, seconds after the run ended.
	At time.Time
}

// valid reports whether r can be sent.
func (r FailedRunRequest) valid() bool {
	return r.Repo.Valid() && r.Workflow != "" && r.Branch != "" && !r.At.IsZero()
}

// RefKind is what a workflow run ran on.
type RefKind string

// What a workflow run ran on, as the repository stands now.
const (
	// RefBranch is a branch the repository has.
	RefBranch RefKind = "branch"

	// RefTag is a tag the repository has.
	RefTag RefKind = "tag"

	// RefGone is a name that is neither any more, as a branch deleted once it merged.
	RefGone RefKind = "gone"
)

// RunSince is what became of a failed run's workflow on its branch since it failed.
type RunSince string

// What became of a workflow on a branch since a run of it failed.
const (
	// SinceNothing is no newer run, or one that failed too.
	SinceNothing RunSince = ""

	// SinceRunning is a newer run, or the run itself run again, still going.
	SinceRunning RunSince = "running"

	// SincePassed is a newer run, or the run itself run again, that passed.
	SincePassed RunSince = "passed"
)

// FailedRun is a workflow run that failed, as of now. Its URLs are built from the
// repository's name and GitHub's numbers, never an address GitHub sent.
type FailedRun struct {
	ID  int64
	URL string

	// Workflow is the workflow's name, and File its file in the repository, as in
	// .github/workflows/ci.yml.
	Workflow string
	File     string

	// Title is what the run is titled, the headline of its commit or its pull request's
	// title, and Event what started it, in GitHub's words, such as push.
	Title string
	Event string

	// Ref is the branch or the tag it ran on, Kind which of the two, and Commit the commit's
	// full SHA.
	Ref    string
	Kind   RefKind
	Commit string

	// Fork is the fork the run's branch is in, or zero when it is in the repository itself.
	Fork repo.Name

	// DefaultBranch is the repository's default branch.
	DefaultBranch string

	// EndedAt is when it ended.
	EndedAt time.Time

	// Pulls are the numbers of the open pull requests GitHub says the run is for, from a
	// branch of the repository's own; empty for none.
	Pulls []int

	// Jobs are the jobs that failed, at most failedJobsMax of the JobCount that did.
	Jobs     []FailedJob
	JobCount int

	// Since is what became of the workflow on the branch since, and SinceURL the page of the
	// run that says so, "" for nothing.
	Since    RunSince
	SinceURL string
}

// FailedJob is one job of a workflow run that failed.
type FailedJob struct {
	Name string
	URL  string

	// Step is the first step that failed, "" when GitHub names none, as for a job that never
	// started.
	Step string
}

// FetchFailedRun finds the workflow run a notification says failed, and reads what failed in
// it. It lists the branch's newest runs with one REST request (GET
// /repos/{owner}/{name}/actions/runs), and, only when the run isn't among them, the branch's
// newest failed ones with one more; then one GraphQL query of one point reads its failed
// jobs, whether its ref is a branch or a tag, and the default branch. A run GitHub doesn't
// list fails with ErrRunNotFound, and a repository GitHub can't find, or the token can't see,
// with ErrRepositoryNotFound.
func (c *Client) FetchFailedRun(ctx context.Context, tok Token, req FailedRunRequest) (*FailedRun, error) {
	run, err := c.fetchFailedRun(ctx, tok, req)

	return run, Redact(err, tok)
}

// fetchFailedRun finds the run, then reads what failed in it.
func (c *Client) fetchFailedRun(ctx context.Context, tok Token, req FailedRunRequest) (*FailedRun, error) {
	if !req.valid() {
		return nil, fmt.Errorf("%w: %q %q %q", ErrInvalidFailedRunRequest, req.Repo.String(), req.Workflow, req.Branch)
	}

	runs, err := c.branchRuns(ctx, tok, req, "")
	if err != nil {
		return nil, err
	}

	found, ok := pickFailedRun(runs, req)
	if !ok {
		// A busy branch has had more runs since than one page lists.
		failed, listErr := c.branchRuns(ctx, tok, req, conclusionFailure)
		if listErr != nil {
			return nil, listErr
		}

		if found, ok = pickFailedRun(failed, req); !ok {
			return nil, fmt.Errorf("%w: %s on %s in %s", ErrRunNotFound, req.Workflow, req.Branch, req.Repo)
		}
	}

	out := found.failedRun(req.Repo)
	out.Since, out.SinceURL = sinceFailed(runs, found, req.Repo)

	if err = c.readFailedJobs(ctx, tok, req.Repo, found.SuiteID, out); err != nil {
		return nil, err
	}

	return out, nil
}

// branchRuns lists the newest workflow runs on req's branch, or, with status, those with
// that status or conclusion.
func (c *Client) branchRuns(ctx context.Context, tok Token, req FailedRunRequest, status string) ([]branchRun, error) {
	query := url.Values{}
	query.Set("branch", req.Branch)
	query.Set("per_page", strconv.Itoa(branchRunsMax))

	if status != "" {
		query.Set("status", status)
	}

	path := "/repos/" + url.PathEscape(req.Repo.Owner) + "/" + url.PathEscape(req.Repo.Repo) + "/actions/runs?" +
		query.Encode()

	raw, _, err := c.do(ctx, tok, http.MethodGet, path, nil)
	if status, ok := errors.AsType[*StatusError](err); ok && status.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w %s: %w", ErrRepositoryNotFound, req.Repo, err)
	}

	if err != nil {
		return nil, fmt.Errorf("read the workflow runs of %s on %s: %w", req.Repo, req.Branch, err)
	}

	var body struct {
		WorkflowRuns []branchRun `json:"workflow_runs"`
	}

	if err = json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("%w: decode the workflow runs: %w", ErrMalformedResponse, err)
	}

	// GitHub filters by the branch; the answer is checked again, so another's never counts.
	return slices.DeleteFunc(body.WorkflowRuns, func(r branchRun) bool {
		return r.ID <= 0 || r.HeadBranch != req.Branch
	}), nil
}

// branchRun is one workflow run as the REST API lists it. GitHub's nulls decode to zero
// values.
type branchRun struct {
	ID           int64     `json:"id"`
	WorkflowID   int64     `json:"workflow_id"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	DisplayTitle string    `json:"display_title"`
	Event        string    `json:"event"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	HeadBranch   string    `json:"head_branch"`
	HeadSHA      string    `json:"head_sha"`
	RunAttempt   int       `json:"run_attempt"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	SuiteID      string    `json:"check_suite_node_id"`
	PullRequests []struct {
		Number int `json:"number"`
	} `json:"pull_requests"`
	HeadRepository struct {
		FullName string `json:"full_name"`
	} `json:"head_repository"`
}

// failed reports a run that concluded in failure, timed out, or never started.
func (r branchRun) failed() bool {
	return WorkflowRun{Conclusion: r.Conclusion}.Failed()
}

// since is what r says of a workflow that failed before it.
func (r branchRun) since() RunSince {
	switch {
	case r.Status != runCompleted:
		return SinceRunning
	case r.Conclusion == conclusionSuccess:
		return SincePassed
	default:
		return SinceNothing
	}
}

// failedRun is r, on name, as the client returns it, before what failed in it is read.
func (r branchRun) failedRun(name repo.Name) *FailedRun {
	out := &FailedRun{
		ID: r.ID, URL: runURL(name, r.ID), Workflow: r.Name, File: r.Path, Title: r.DisplayTitle, Event: r.Event,
		Ref: r.HeadBranch, Kind: RefGone, Commit: strings.ToLower(r.HeadSHA), EndedAt: r.UpdatedAt.UTC(),
		Pulls: []int{}, Jobs: []FailedJob{},
	}

	if head, err := repo.Parse(r.HeadRepository.FullName); err == nil && head.Key() != name.Key() {
		out.Fork = head
	}

	for _, p := range r.PullRequests {
		if p.Number > 0 {
			out.Pulls = append(out.Pulls, p.Number)
		}
	}

	return out
}

// pickFailedRun finds, among a branch's runs, the one req's notification is about: the
// workflow's failed run that ended last by the time the notification came. When there is
// none, the run was run again since, which moved its end and maybe how it went: the newest
// run of the workflow's started by then that has been.
func pickFailedRun(runs []branchRun, req FailedRunRequest) (branchRun, bool) {
	by := req.At.Add(runNoticeSkew)

	failed, ok := latestRun(runs, func(r branchRun) (time.Time, bool) {
		return r.UpdatedAt, r.Name == req.Workflow && r.failed() && !r.UpdatedAt.After(by)
	})
	if ok {
		return failed, true
	}

	return latestRun(runs, func(r branchRun) (time.Time, bool) {
		return r.CreatedAt, r.Name == req.Workflow && r.RunAttempt > 1 && !r.CreatedAt.After(by)
	})
}

// latestRun returns the run among runs whose time, as at gives it, is the latest, of those at
// counts, and false when it counts none.
func latestRun(runs []branchRun, at func(r branchRun) (time.Time, bool)) (branchRun, bool) {
	var (
		latest branchRun
		when   time.Time
		found  bool
	)

	for _, r := range runs {
		if t, counts := at(r); counts && (!found || t.After(when)) {
			latest, when, found = r, t, true
		}
	}

	return latest, found
}

// sinceFailed says what became of the workflow since the run found, by its newest run on the
// branch among runs, or by found itself, run again; with that run's page.
func sinceFailed(runs []branchRun, found branchRun, name repo.Name) (RunSince, string) {
	newest := found

	for _, r := range runs {
		if r.WorkflowID == found.WorkflowID && r.CreatedAt.After(newest.CreatedAt) {
			newest = r
		}
	}

	since := newest.since()
	if since == SinceNothing {
		return since, ""
	}

	return since, runURL(name, newest.ID)
}

// runURL is the page of the workflow run id of the repository name.
func runURL(name repo.Name, id int64) string {
	return githubSite + url.PathEscape(name.Owner) + "/" + url.PathEscape(name.Repo) + "/actions/runs/" +
		strconv.FormatInt(id, 10)
}

// failedRunQuery reads, in one query of one point, a run's failed jobs with their steps, by
// its check suite, whose latest check runs are the latest attempt's; whether its ref is a
// branch or a tag of the repository now; and the default branch.
const failedRunQuery = `query FailedRun($owner: String!, $name: String!, $suite: ID!, $branch: String!, $tag: String!, $jobs: Int!, $steps: Int!) {
  repository(owner: $owner, name: $name) {
    defaultBranchRef { name }
    branch: ref(qualifiedName: $branch) { name }
    tag: ref(qualifiedName: $tag) { name }
  }
  suite: node(id: $suite) {
    ... on CheckSuite {
      checkRuns(first: $jobs, filterBy: {checkType: LATEST, conclusions: [FAILURE, TIMED_OUT, STARTUP_FAILURE]}) {
        totalCount
        nodes { databaseId name steps(first: $steps) { nodes { name conclusion } } }
      }
    }
  }
  rateLimit { cost }
}
`

// failedRunData is the failed run query's data object.
type failedRunData struct {
	Repository *struct {
		DefaultBranchRef *struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
		Branch *struct{} `json:"branch"`
		Tag    *struct{} `json:"tag"`
	} `json:"repository"`
	Suite *struct {
		CheckRuns struct {
			TotalCount int             `json:"totalCount"`
			Nodes      []failedJobNode `json:"nodes"`
		} `json:"checkRuns"`
	} `json:"suite"`
}

// failedJobNode is one failed job as the failed run query reads it: a check run with its
// steps, null for one that never started.
type failedJobNode struct {
	DatabaseID int64  `json:"databaseId"`
	Name       string `json:"name"`
	Steps      *struct {
		Nodes []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
		} `json:"nodes"`
	} `json:"steps"`
}

// failedJob is n as the client returns it, a job of the run whose page is run.
func (n failedJobNode) failedJob(run string) FailedJob {
	job := FailedJob{Name: n.Name}
	if n.DatabaseID > 0 {
		job.URL = run + "/job/" + strconv.FormatInt(n.DatabaseID, 10)
	}

	if n.Steps == nil {
		return job
	}

	for _, s := range n.Steps.Nodes {
		if s.Conclusion == "FAILURE" || s.Conclusion == "TIMED_OUT" {
			job.Step = s.Name

			break
		}
	}

	return job
}

// readFailedJobs fills in out's failed jobs, what its ref is, and the default branch, with
// the failed run query on its check suite. A name that is both a tag's and a branch's reads
// as the tag, which GitHub's own answer can't tell apart.
func (c *Client) readFailedJobs(ctx context.Context, tok Token, name repo.Name, suite string, out *FailedRun) error {
	body := graphQLRequest{Query: failedRunQuery, Variables: map[string]any{
		"owner": name.Owner, "name": name.Repo, "suite": suite,
		"branch": "refs/heads/" + out.Ref, "tag": "refs/tags/" + out.Ref, "jobs": failedJobsMax, "steps": jobStepsMax,
	}}

	resp, _, err := postGraphQL[failedRunData](ctx, c, tok, "failed run", body, unlessData)
	if err != nil {
		return err
	}

	found := resp.Data.Repository
	if found == nil {
		return fmt.Errorf("%w %s", ErrRepositoryNotFound, name)
	}

	switch {
	case out.Fork.Valid():
		// The ref is the fork's, whatever the repository has by its name.
	case found.Tag != nil:
		out.Kind = RefTag
	case found.Branch != nil:
		out.Kind = RefBranch
	}

	if found.DefaultBranchRef != nil {
		out.DefaultBranch = found.DefaultBranchRef.Name
	}

	if resp.Data.Suite == nil {
		return nil
	}

	jobs := resp.Data.Suite.CheckRuns
	out.JobCount = jobs.TotalCount

	for _, j := range jobs.Nodes {
		out.Jobs = append(out.Jobs, j.failedJob(out.URL))
	}

	return nil
}
