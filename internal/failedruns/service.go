package failedruns

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// maxKept is how many of the runs found last are remembered, for the launch that follows.
const maxKept = 50

// ErrInvalidRequest is returned for a Request that names no run to look for.
var ErrInvalidRequest = errors.New("invalid failed run request")

// RefKind is what a workflow run ran on, as the repository stands now.
type RefKind string

// What a workflow run ran on: a branch the repository has, a tag it has, or a name that is
// neither any more, as a branch deleted once it merged, or that is a fork's.
const (
	RefBranch = RefKind(github.RefBranch)
	RefTag    = RefKind(github.RefTag)
	RefGone   = RefKind(github.RefGone)
)

// Since is what became of a failed run's workflow on its branch since it failed.
type Since string

// What became of a workflow since: nothing newer, or a newer run that failed too; a newer
// run, or the run itself run again, still going; or one that passed.
const (
	SinceNothing = Since(github.SinceNothing)
	SinceRunning = Since(github.SinceRunning)
	SincePassed  = Since(github.SincePassed)
)

// Client finds a failed run on GitHub. *github.Client implements it.
type Client interface {
	FetchFailedRun(ctx context.Context, tok github.Token, req github.FailedRunRequest) (*github.FailedRun, error)
}

// Config holds a Service's dependencies, both required.
type Config struct {
	Client Client
	Tokens github.Tokens
}

// Service finds failed runs, and remembers the latest it found. It is safe for concurrent
// use.
type Service struct {
	client Client
	tokens github.Tokens

	mu sync.Mutex

	// kept are the runs found last, the latest last, each key once.
	kept []Run
}

// NewService returns a Service with cfg's dependencies.
func NewService(cfg Config) *Service {
	return &Service{client: cfg.Client, tokens: cfg.Tokens}
}

// Request names a failed run the way its notification does. Every field is required.
type Request struct {
	// Repo is the repository, "owner/name".
	Repo string `json:"repo"`

	// Workflow is the workflow's name, and Branch the branch or the tag it ran on, as the
	// notification's title names them.
	Workflow string `json:"workflow"`
	Branch   string `json:"branch"`

	// At is when the notification was last updated, as RFC 3339.
	At string `json:"at"`
}

// Run is a workflow run that failed, as the dialog shows it. Every link in it is built from
// the repository's name and GitHub's numbers.
type Run struct {
	// Key names the run to a launch that fixes it: "owner/name/<id>".
	Key string `json:"key"`

	// ID is GitHub's ID of the run, Repo its repository, "owner/name", and URL its page.
	ID   int64  `json:"id"`
	Repo string `json:"repo"`
	URL  string `json:"url"`

	// Workflow is the workflow's name, and File its file in the repository.
	Workflow string `json:"workflow"`
	File     string `json:"file"`

	// Title is its commit's headline, or its pull request's title, and Event what started
	// it, in GitHub's words.
	Title string `json:"title"`
	Event string `json:"event"`

	// Ref is the branch or the tag it ran on, RefKind which, as the repository stands now,
	// and Commit its commit's full SHA.
	Ref     string  `json:"ref"`
	RefKind RefKind `json:"refKind"`
	Commit  string  `json:"commit"`

	// Fork is the fork its branch is in, "owner/name", or "" when it is in the repository.
	Fork string `json:"fork"`

	// StartsFrom is the branch a fix of it starts from, and opens its pull request against:
	// the run's own, when that is a branch of the repository's other than the default one,
	// or "" for the branch the repository's launches start from.
	StartsFrom string `json:"startsFrom"`

	// EndedAt is when it ended, as RFC 3339.
	EndedAt string `json:"endedAt"`

	// Pulls are the numbers of the open pull requests it is for; never null.
	Pulls []int `json:"pulls"`

	// Jobs are the jobs that failed, never null, and JobCount how many did, which may be more.
	Jobs     []Job `json:"jobs"`
	JobCount int   `json:"jobCount"`

	// Since is what became of the workflow on the branch since it failed, and SinceURL the
	// page of the run that says so, "" for nothing.
	Since    Since  `json:"since"`
	SinceURL string `json:"sinceUrl"`
}

// Job is one job of a run that failed.
type Job struct {
	Name string `json:"name"`
	URL  string `json:"url"`

	// Step is the first step that failed, or "" when GitHub names none.
	Step string `json:"step"`
}

// Find asks GitHub for the failed run req's notification is about, and what failed in it:
// one REST request and one GraphQL point, and one REST request more on a branch so busy its
// first page doesn't list the run.
func (s *Service) Find(ctx context.Context, req Request) (Run, error) {
	ask, err := req.parse()
	if err != nil {
		return Run{}, err
	}

	found, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (*github.FailedRun, error) {
		return s.client.FetchFailedRun(ctx, tok, ask)
	})
	if err != nil {
		return Run{}, worded(err, req)
	}

	run := shown(ask.Repo, found)
	s.keep(run)

	return run, nil
}

// parse reads req as the client asks for it.
func (req Request) parse() (github.FailedRunRequest, error) {
	name, err := repo.Parse(req.Repo)
	if err != nil {
		return github.FailedRunRequest{}, uierr.New(fmt.Sprintf("%q isn't a GitHub repository's name.", req.Repo),
			fmt.Errorf("%w: %w", ErrInvalidRequest, err))
	}

	at, err := time.Parse(time.RFC3339, req.At)
	if err != nil {
		return github.FailedRunRequest{}, fmt.Errorf("%w: when it failed: %w", ErrInvalidRequest, err)
	}

	if req.Workflow == "" || req.Branch == "" {
		return github.FailedRunRequest{}, fmt.Errorf("%w: no workflow or no branch", ErrInvalidRequest)
	}

	return github.FailedRunRequest{
		Repo: name, Workflow: req.Workflow, Branch: req.Branch, At: at,
	}, nil
}

// worded gives err, why the run req names couldn't be read, words for the window where its
// own wouldn't help: a run GitHub no longer lists, and a repository the token can't see.
func worded(err error, req Request) error {
	switch {
	case errors.Is(err, github.ErrRunNotFound):
		return uierr.New(fmt.Sprintf("GitHub lists no failed %s run on %s any more. It may have been deleted.", req.Workflow,
			req.Branch), err)
	case errors.Is(err, github.ErrRepositoryNotFound):
		return uierr.New(fmt.Sprintf("GitHub couldn't find %s, or your account can't see its workflow runs.", req.Repo), err)
	default:
		return fmt.Errorf("find the failed run: %w", err)
	}
}

// shown is found, on name, as the dialog shows it.
func shown(name repo.Name, found *github.FailedRun) Run {
	run := Run{
		Key: name.String() + "/" + strconv.FormatInt(found.ID, 10), ID: found.ID, Repo: name.String(), URL: found.URL,
		Workflow: found.Workflow, File: found.File, Title: found.Title, Event: found.Event, Ref: found.Ref,
		RefKind: RefKind(found.Kind), Commit: found.Commit, EndedAt: clock.Format(found.EndedAt), Pulls: append([]int{}, found.Pulls...),
		Jobs: make([]Job, 0, len(found.Jobs)), JobCount: max(found.JobCount, len(found.Jobs)), Since: Since(found.Since),
		SinceURL: found.SinceURL,
	}

	if found.Fork.Valid() {
		run.Fork = found.Fork.String()
	}

	if found.Kind == github.RefBranch && found.Ref != found.DefaultBranch {
		run.StartsFrom = found.Ref
	}

	for _, j := range found.Jobs {
		run.Jobs = append(run.Jobs, Job(j))
	}

	return run
}

// keep remembers run as the latest found, in place of an earlier read of it, dropping the
// oldest past maxKept.
func (s *Service) keep(run Run) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.kept = append(slices.DeleteFunc(s.kept, func(r Run) bool { return r.Key == run.Key }), run)
	if extra := len(s.kept) - maxKept; extra > 0 {
		s.kept = slices.Delete(s.kept, 0, extra)
	}
}

// Found returns the run with key as s last found it, and false for one it didn't, or that
// maxKept others have been found since. It asks GitHub nothing.
//
// It is a function, not a bound method, so the window never reaches it: the launcher reads
// it, from Go, for the run a launch fixes.
func Found(s *Service, key string) (Run, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	i := slices.IndexFunc(s.kept, func(r Run) bool { return r.Key == key })
	if i < 0 {
		return Run{}, false
	}

	return s.kept[i], true
}
