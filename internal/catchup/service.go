package catchup

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Config holds a Service's dependencies. Clones, Origins, Git, and Fetcher are required.
type Config struct {
	Clones  Clones
	Origins Origins
	Git     Git
	Fetcher Fetcher

	// Branches reads the default branch the app stored, for a merge whose branch isn't
	// known. Without it, the clone's own word for it stands.
	Branches DefaultBranches

	// Puller pulls a clone after a merge while Switch says to. Without a Puller, a merge
	// only fetches; without a Switch, it pulls.
	Puller Puller
	Switch Switch

	// GitHub is asked where the branches are for CatchUp, which fails without it.
	GitHub GitHub

	// Listener hears what came of each merge's clones. Optional.
	Listener Listener

	Clock  clock.Clock
	Logger *slog.Logger
}

// errNoGitHub is CatchUp's error for a Service with no GitHub to ask.
var errNoGitHub = errors.New("there is no GitHub to ask")

// Service brings the clones up to date: the merges it hears of (Merged) as the desktop
// worker it is (Run), and every clone for a caller that asks (CatchUp). It is not bound.
type Service struct {
	clones   Clones
	origins  Origins
	git      Git
	fetcher  Fetcher
	branches DefaultBranches
	puller   Puller
	toggle   Switch
	github   GitHub
	listener Listener
	clock    clock.Clock
	logger   *slog.Logger

	wake chan struct{}

	// mu guards the merges waiting to be brought to their clones, by repository and branch,
	// and when each merge was heard of, by repository and number.
	mu    sync.Mutex
	due   map[jobKey]*job
	heard map[mergeKey]time.Time
}

// jobKey names a branch of a repository merges went into, its name folded; the branch is ""
// for the default one.
type jobKey struct {
	repo   string
	branch string
}

// mergeKey names a pull request, its repository's name folded.
type mergeKey struct {
	repo   string
	number int
}

// job is a branch whose clones are to be brought up to date at at, after the newest merge
// into it heard of: in every clone of the repository, or, tried before, in those the last
// try failed in (only).
type job struct {
	merge Merge
	at    time.Time
	tries int
	only  map[string]bool
}

// NewService returns a Service over cfg that has heard of no merge.
func NewService(cfg Config) *Service {
	return &Service{
		clones: cfg.Clones, origins: cfg.Origins, git: cfg.Git, fetcher: cfg.Fetcher, branches: cfg.Branches,
		puller: cfg.Puller, toggle: cfg.Switch, github: cfg.GitHub, listener: cfg.Listener, clock: clock.Or(cfg.Clock),
		logger: logging.Or(cfg.Logger), wake: make(chan struct{}, 1), due: map[jobKey]*job{},
		heard: map[mergeKey]time.Time{},
	}
}

// Merged has the clones of each merge's repository brought up to date Settle from now,
// once per pull request within Recent. It never waits.
func (s *Service) Merged(merges []Merge) {
	now := s.clock.Now()

	s.mu.Lock()

	for key, at := range s.heard {
		if now.Sub(at) >= Recent {
			delete(s.heard, key)
		}
	}

	added := false

	for _, m := range merges {
		key := mergeKey{repo: m.Repo.Key(), number: m.Number}
		if _, again := s.heard[key]; again || !m.Repo.Valid() {
			continue
		}

		s.heard[key] = now
		s.due[jobKey{repo: m.Repo.Key(), branch: m.Base}] = &job{merge: m, at: now.Add(Settle)}
		added = true
	}

	s.mu.Unlock()

	if !added {
		return
	}

	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run brings the clones of the merges heard of up to date, one branch at a time, until ctx
// ends. What a quit leaves undone isn't kept: the next merge, or Deps' Read again, makes up
// for it.
func (s *Service) Run(ctx context.Context) {
	for {
		key, j, wait := s.next()

		if j != nil {
			s.bring(ctx, key, j)
		}

		if !s.sleep(ctx, wait) {
			return
		}
	}
}

// next takes the job that is due, or returns how long until one is, negative for none.
func (s *Service) next() (jobKey, *job, time.Duration) {
	now := s.clock.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	wait := time.Duration(-1)

	for key, j := range s.due {
		left := j.at.Sub(now)
		if left <= 0 {
			delete(s.due, key)

			return key, j, 0
		}

		if wait < 0 || left < wait {
			wait = left
		}
	}

	return jobKey{}, nil, wait
}

// sleep waits for wait, or, when it is negative, to be woken, and reports whether ctx is
// still going.
func (s *Service) sleep(ctx context.Context, wait time.Duration) bool {
	var due <-chan time.Time

	if wait >= 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()

		due = timer.C
	}

	select {
	case <-ctx.Done():
		return false
	case <-s.wake:
		return true
	case <-due:
		return true
	}
}

// bring brings the clones of j's repository up to date with the branch it merged into,
// tells the Listener what came of each, and puts off those that failed for another try.
func (s *Service) bring(ctx context.Context, key jobKey, j *job) {
	dirs, err := s.clonesOf(ctx, j.merge.Repo, j.only)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't list the clones to bring up to date after a merge", "error", err)
		}

		return
	}

	pull := s.pulls(ctx)
	results := make([]Result, 0, len(dirs))

	for _, dir := range dirs {
		r := s.bringOne(ctx, dir, j.merge, pull)
		if ctx.Err() != nil {
			return
		}

		results = append(results, r)
	}

	if len(results) > 0 && s.listener != nil {
		s.listener.CaughtUp(results)
	}

	s.retry(key, j, results)
}

// retry puts off the clones results says couldn't be fetched for another try, after the
// next of retryAfter's waits, while there is one.
func (s *Service) retry(key jobKey, j *job, results []Result) {
	failed := map[string]bool{}

	for _, r := range results {
		if r.Problem != "" {
			failed[r.Dir] = true
		}
	}

	if waits := retryAfter(); len(failed) > 0 && j.tries < len(waits) {
		s.putOff(key, &job{merge: j.merge, at: s.clock.Now().Add(waits[j.tries]), tries: j.tries + 1, only: failed})
	}
}

// putOff keeps j to be tried again, unless a newer merge into its branch came meanwhile,
// which brings every clone up to date anyway.
func (s *Service) putOff(key jobKey, j *job) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, newer := s.due[key]; !newer {
		s.due[key] = j
	}
}

// pulls reads whether a clone is pulled after a merge. A switch that can't be read counts as
// off: a fetch changes nothing the user has checked out.
func (s *Service) pulls(ctx context.Context) bool {
	if s.puller == nil {
		return false
	}

	if s.toggle == nil {
		return true
	}

	on, err := s.toggle.PullAfterMerge(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't read whether to pull after a merge; only fetching", "error", err)
		}

		return false
	}

	return on
}

// bringOne brings the clone at dir up to date after merge: pulled when pull is set and it
// may be, which fetches origin's branch too, and otherwise fetched.
func (s *Service) bringOne(ctx context.Context, dir string, merge Merge, pull bool) Result {
	out := Result{Dir: dir}

	branch := s.branchOf(ctx, dir, merge)
	if branch == "" {
		out.Problem = "Couldn't tell which branch of this clone to fetch: no default branch is known for " +
			merge.Repo.String() + "."

		return out
	}

	if pull {
		err := s.puller.Pull(ctx, dir, branch, merge.Number)
		if err == nil {
			return out
		}

		if !errors.Is(err, ErrElsewhere) {
			out.Held = uierr.Message(err)

			s.logger.InfoContext(ctx, "a clone wasn't pulled after a merge", "repo", merge.Repo.String(), "error", err)
		}
	}

	if err := s.fetcher.Fetch(ctx, dir, branch); err != nil {
		out.Problem = uierr.Message(err)

		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't fetch a clone after a merge", "repo", merge.Repo.String(), "error", err)
		}
	}

	return out
}

// branchOf is the branch merge went into, or, when that isn't known, the default branch of
// the clone at dir, by the rule Deps reads it by (gitread.DefaultBranch); "" for none known.
func (s *Service) branchOf(ctx context.Context, dir string, merge Merge) string {
	if merge.Base != "" {
		return merge.Base
	}

	stored := ""

	if s.branches != nil {
		if branch, err := s.branches.DefaultBranch(ctx, merge.Repo); err == nil {
			stored = branch
		}
	}

	return gitread.DefaultBranch(ctx, s.git, dir, stored, func(branch string) bool {
		oid, err := s.git.TrackingCommit(ctx, dir, branch)

		return err == nil && oid != ""
	})
}

// clonesOf lists the folders of the clones whose origin is the repository name, or those of
// them in only, when it isn't nil. A clone whose origin can't be read is none of them.
func (s *Service) clonesOf(ctx context.Context, name repo.Name, only map[string]bool) ([]string, error) {
	dirs, err := s.clones.CloneDirs(ctx)
	if err != nil {
		return nil, err
	}

	match := make([]bool, len(dirs))

	each(dirs, originParallel, func(i int, dir string) {
		if only != nil && !only[dir] {
			return
		}

		origin, onGitHub, err := s.origins.Origin(ctx, dir)
		match[i] = err == nil && onGitHub && origin.Key() == name.Key()
	})

	out := []string{}

	for i, dir := range dirs {
		if match[i] {
			out = append(out, dir)
		}
	}

	return out, nil
}

// each calls fn for each of items, n at a time, and returns once all have.
func each[T any](items []T, n int, fn func(i int, item T)) {
	var wg sync.WaitGroup

	slots := make(chan struct{}, n)

	for i, item := range items {
		slots <- struct{}{}

		wg.Go(func() {
			defer func() { <-slots }()

			fn(i, item)
		})
	}

	wg.Wait()
}
