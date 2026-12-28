package advisories

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/flight"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// refreshAfter is how long a read counts as current, so a panel opened again at once asks
// GitHub nothing.
const refreshAfter = 20 * time.Second

var (
	// ErrNotFork is returned for a repository that isn't a security advisory's private fork.
	ErrNotFork = errors.New("the repository is no security advisory's private fork")

	// ErrNotOffered is returned for an action the panel doesn't offer now; nothing is sent.
	ErrNotOffered = errors.New("the action isn't available for the advisory now")

	// ErrChanged is returned for an action on an advisory that changed since the user saw it;
	// nothing is sent.
	ErrChanged = errors.New("the advisory changed since it was shown")

	// ErrVersions is returned for versions that can't be right; nothing is sent.
	ErrVersions = errors.New("the versions can't be right")
)

// Account runs call with a token of the account whose inbox is shown, borrowed again once
// when GitHub refuses it, and refuses, in the user's words, one of any other account.
type Account interface {
	As(ctx context.Context, call func(ctx context.Context, tok github.Token) error) error
}

// Reviews says whether every open pull request of the repository fork the inbox holds is
// approved, false when it holds none.
type Reviews interface {
	Approved(ctx context.Context, fork repo.Name) (bool, error)
}

// GitHub is what the service asks GitHub. *github.Client implements it.
type GitHub interface {
	FetchAdvisory(ctx context.Context, tok github.Token, ref github.AdvisoryRef, etag string) (*github.RepoAdvisory, error)
	FetchAdvisoryComments(
		ctx context.Context, tok github.Token, ref github.AdvisoryRef, etag string,
	) (*github.AdvisoryComments, error)
	FetchForkPulls(ctx context.Context, tok github.Token, fork repo.Name, etag string) (*github.ForkPulls, error)
	FetchLatestReleases(ctx context.Context, tok github.Token, repos []repo.Name) (map[string]github.LatestRelease, error)
	AcceptAdvisory(ctx context.Context, tok github.Token, ref github.AdvisoryRef) (*github.RepoAdvisory, error)
	AddAdvisoryComment(
		ctx context.Context, tok github.Token, ref github.AdvisoryRef, body string,
	) (*github.AdvisoryComment, error)
	SetAdvisoryPackages(
		ctx context.Context, tok github.Token, ref github.AdvisoryRef, packages []github.AdvisoryPackage,
	) (*github.RepoAdvisory, error)
	PublishAdvisory(ctx context.Context, tok github.Token, ref github.AdvisoryRef) (*github.RepoAdvisory, error)
}

// Config holds a Service's dependencies. Events, Clock, and Logger may be nil.
type Config struct {
	Pool    *sql.DB
	Account Account
	Reviews Reviews
	GitHub  GitHub

	// Events hears an event.AdvisoriesUpdated whenever what the app knows of one changed.
	Events event.Sink
	Clock  clock.Clock
	Logger *slog.Logger
}

// Service is the advisories as the window binds them. It is safe for concurrent use.
type Service struct {
	account Account
	reviews Reviews
	github  GitHub
	store   *viewStore
	events  event.Sink
	clock   clock.Clock
	logger  *slog.Logger

	// reads reads each advisory once at a time, and changing holds one change, or one read's
	// store, of any advisory at a time, so no read overwrites what an action just learned.
	reads    flight.Group[Advisory]
	changing sync.Mutex
}

// NewService returns a Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{
		account: cfg.Account, reviews: cfg.Reviews, github: cfg.GitHub, store: newViewStore(cfg.Pool),
		events: event.Or(cfg.Events), clock: clock.Or(cfg.Clock), logger: logging.Or(cfg.Logger),
	}
}

// target is an advisory by its private fork.
type target struct {
	fork repo.Name
	ref  github.AdvisoryRef
}

// targetOf reads fork, "owner/name", as an advisory's private fork.
func targetOf(fork string) (target, error) {
	name, err := repo.Parse(fork)
	if err != nil {
		return target{}, err
	}

	parent, ghsa, ok := name.Advisory()
	if !ok {
		return target{}, fmt.Errorf("%w: %s", ErrNotFork, name)
	}

	return target{fork: name, ref: github.AdvisoryRef{Repo: parent, GHSA: ghsa}}, nil
}

// Open returns the advisory of the private fork named fork as it was last read, with no
// request: at once, and offline.
func (s *Service) Open(ctx context.Context, fork string) (Advisory, error) {
	t, err := targetOf(fork)
	if err != nil {
		return Advisory{}, err
	}

	k, err := s.store.load(ctx, t.fork)
	if err != nil {
		return Advisory{}, err
	}

	return s.build(ctx, t, k)
}

// Refresh reads the advisory of the private fork named fork from GitHub and returns it. One
// read in the last 20 seconds is served as it is.
func (s *Service) Refresh(ctx context.Context, fork string) (Advisory, error) {
	return s.refresh(ctx, fork, false)
}

// ReadAgain reads it however recently it was read: the user asked, or is back from GitHub.
func (s *Service) ReadAgain(ctx context.Context, fork string) (Advisory, error) {
	return s.refresh(ctx, fork, true)
}

// RecordMerged records in s the pull requests seen merged that were on an advisory's private
// fork, by repository, each with when, so their advisories are finished from here once they
// left the inbox. Any other repository's is left alone. It asks GitHub nothing. It is no
// method, so the window can't call it.
func RecordMerged(ctx context.Context, s *Service, merged map[repo.Name]time.Time) {
	told := false

	for fork, at := range merged {
		if _, _, ok := fork.Advisory(); !ok {
			continue
		}

		if at.IsZero() {
			at = s.now()
		}

		if err := s.store.merged(ctx, fork, at.UTC(), s.now()); err != nil {
			s.logger.WarnContext(ctx, "could not keep that an advisory's fix merged", "error", err)

			continue
		}

		told = true
	}

	if told {
		s.events.Emit(event.AdvisoriesUpdated{})
	}
}

// refresh reads the advisory of fork, one read of it at a time; without force, one read
// within refreshAfter is served as it is.
func (s *Service) refresh(ctx context.Context, fork string, force bool) (Advisory, error) {
	t, err := targetOf(fork)
	if err != nil {
		return Advisory{}, err
	}

	if !force {
		k, loadErr := s.store.load(ctx, t.fork)
		if loadErr != nil {
			return Advisory{}, loadErr
		}

		if !k.fetchedAt.IsZero() && s.now().Sub(k.fetchedAt) < refreshAfter {
			return s.build(ctx, t, k)
		}
	}

	return s.reads.Do(ctx, t.fork.Key(), func(ctx context.Context) (Advisory, error) {
		return s.read(github.WithPurpose(ctx, github.PurposeAdvisories), t)
	})
}

// read reads the whole advisory t from GitHub and keeps what it found.
func (s *Service) read(ctx context.Context, t target) (Advisory, error) {
	return s.readWith(ctx, t, s.fetch)
}

// readWith reads the advisory t from GitHub with fetch and keeps what it found.
func (s *Service) readWith(
	ctx context.Context, t target, fetch func(context.Context, github.Token, target, *kept) error,
) (Advisory, error) {
	s.changing.Lock()
	defer s.changing.Unlock()

	k, err := s.store.load(ctx, t.fork)
	if err != nil {
		return Advisory{}, err
	}

	merged, before := !k.mergedAt.IsZero(), nextOf(t, k)

	err = s.account.As(ctx, func(ctx context.Context, tok github.Token) error {
		return fetch(ctx, tok, t, &k)
	})
	if err != nil {
		return Advisory{}, err
	}

	if err = s.keep(ctx, &k); err != nil {
		return Advisory{}, err
	}

	// Its card in the inbox says what it waits on once its fix merged, so it hears only that.
	if !k.mergedAt.IsZero() && (!merged || nextOf(t, k) != before) {
		s.events.Emit(event.AdvisoriesUpdated{})
	}

	return s.build(ctx, t, k)
}

// keep stores k as read now.
func (s *Service) keep(ctx context.Context, k *kept) error {
	k.fetchedAt = s.now()

	return s.store.save(ctx, *k, k.fetchedAt)
}

// fetch reads what changed of the advisory t since k was read, into k: the advisory, then,
// once it names the fork, its comments and the fork's pull requests, and, once the fix
// merged, the repository's newest release. One GitHub doesn't show, or that names another
// fork, is a problem k says, no error.
func (s *Service) fetch(ctx context.Context, tok github.Token, t target, k *kept) error {
	if err := s.fetchAdvisory(ctx, tok, t, k); err != nil || !k.view.Known {
		return err
	}

	if err := s.fetchComments(ctx, tok, t, k); err != nil {
		return err
	}

	if err := s.fetchPulls(ctx, tok, t, k); err != nil {
		return err
	}

	return s.fetchRelease(ctx, tok, t, k)
}

// fetchAdvisory reads the advisory t itself into k. One GitHub doesn't show, or that names
// another fork, is a problem k says (view.Known), no error.
func (s *Service) fetchAdvisory(ctx context.Context, tok github.Token, t target, k *kept) error {
	got, err := s.github.FetchAdvisory(ctx, tok, t.ref, k.view.AdvisoryTag)

	switch {
	case errors.Is(err, github.ErrNotModified):
	case errors.Is(err, github.ErrAdvisoryHidden):
		k.view = view{Problem: hiddenWords(t, err)}
	case err != nil:
		return err
	default:
		k.view.take(t, got)
	}

	return nil
}

// fetchStep reads into k what can still change of the advisory t once its fix merged: the
// advisory, and the release it waits on. Its comments and the fork's pull requests are left
// as they were, for the panel to read. Before a read knew the fix merged, it reads the whole.
func (s *Service) fetchStep(ctx context.Context, tok github.Token, t target, k *kept) error {
	if k.mergedAt.IsZero() || k.fetchedAt.IsZero() || !k.view.Known {
		return s.fetch(ctx, tok, t, k)
	}

	if err := s.fetchAdvisory(ctx, tok, t, k); err != nil || !k.view.Known {
		return err
	}

	return s.fetchRelease(ctx, tok, t, k)
}

// take takes what GitHub answered about the advisory t into v, keeping what other reads
// found. The advisory names its private fork until it is over, when GitHub may have deleted
// the fork: from then on it needn't.
func (v *view) take(t target, got *github.RepoAdvisory) {
	state := State(got.State)
	gone := got.Fork == repo.Name{} && state.over()

	if got.Fork.Key() != t.fork.Key() && !gone {
		*v = view{Problem: fmt.Sprintf("GitHub doesn't name %s as the private fork of %s.", t.fork, t.ref)}

		return
	}

	v.Known, v.Problem = true, ""
	v.CVE, v.Summary, v.Description, v.Severity, v.State = got.CVE, got.Summary, got.Description, got.Severity, state
	v.UpdatedAt, v.AdvisoryTag = stamp(got.UpdatedAt), got.ETag
	v.Packages = make([]Package, 0, len(got.Packages))

	for _, p := range got.Packages {
		v.Packages = append(v.Packages, Package{Ecosystem: p.Ecosystem, Name: p.Name, Range: p.Range, Patched: p.Patched})
	}
}

// hiddenWords says why GitHub doesn't show the advisory t.
func hiddenWords(t target, err error) string {
	if errors.Is(err, github.ErrScopeRefused) {
		return "Your GitHub sign-in can't read security advisories. Run gh auth refresh -s repo in a terminal, then read it again."
	}

	return fmt.Sprintf("GitHub doesn't show you %s. It takes an admin or a security manager of the repository, or "+
		"someone the advisory names.", t.ref)
}

// fetchComments reads the comments into k; a list GitHub won't show leaves the last one.
func (s *Service) fetchComments(ctx context.Context, tok github.Token, t target, k *kept) error {
	got, err := s.github.FetchAdvisoryComments(ctx, tok, t.ref, k.view.CommentsTag)
	if unchanged(err) {
		return nil
	}

	if err != nil {
		return err
	}

	k.view.CommentsTag = got.ETag
	k.view.Comments = make([]Comment, 0, len(got.Comments))

	for _, c := range got.Comments {
		k.view.Comments = append(k.view.Comments, commentOf(c))
	}

	return nil
}

// commentOf converts a comment.
func commentOf(c github.AdvisoryComment) Comment {
	return Comment{ID: c.ID, Author: c.Author, Body: c.Body, URL: c.URL, At: stamp(c.CreatedAt)}
}

// fetchPulls reads the fork's pull requests into k, and when the fix merged: when the last of
// them did, once none is open. A fork GitHub deleted leaves the last list.
func (s *Service) fetchPulls(ctx context.Context, tok github.Token, t target, k *kept) error {
	got, err := s.github.FetchForkPulls(ctx, tok, t.fork, k.view.PullsTag)
	if unchanged(err) {
		return nil
	}

	if err != nil {
		return err
	}

	k.view.PullsTag = got.ETag
	k.view.Pulls = make([]Pull, 0, len(got.Pulls))

	var last time.Time

	open := false

	for _, p := range got.Pulls {
		k.view.Pulls = append(k.view.Pulls, Pull{
			Number: p.Number, Title: p.Title, URL: p.URL, Head: p.Head, Open: p.Open, Draft: p.Draft,
			MergedAt: stamp(p.MergedAt),
		})
		open = open || p.Open

		if p.MergedAt.After(last) {
			last = p.MergedAt
		}
	}

	if !open && !last.IsZero() {
		k.mergedAt = last
	}

	return nil
}

// fetchRelease reads the repository's newest release into k, once the fix merged and until
// one published since is known.
func (s *Service) fetchRelease(ctx context.Context, tok github.Token, t target, k *kept) error {
	if k.mergedAt.IsZero() || k.view.Release.Tag != "" || k.view.State.over() {
		return nil
	}

	got, err := s.github.FetchLatestReleases(ctx, tok, []repo.Name{t.ref.Repo})
	if err != nil {
		return err
	}

	if r, ok := got[t.ref.Repo.Key()]; ok && r.PublishedAt.After(k.mergedAt) {
		k.view.Release = Release{Tag: r.Tag, URL: r.URL, At: stamp(r.PublishedAt)}
	}

	return nil
}

// unchanged reports an answer that leaves what the last read found: nothing changed, or
// GitHub no longer shows it.
func unchanged(err error) bool {
	return errors.Is(err, github.ErrNotModified) || errors.Is(err, github.ErrAdvisoryHidden)
}

// build is the advisory t as the panel shows it, from k.
func (s *Service) build(ctx context.Context, t target, k kept) (Advisory, error) {
	approved, err := s.reviews.Approved(ctx, t.fork)
	if err != nil {
		return Advisory{}, err
	}

	plan := Decide(factsOf(t, k, approved))
	v := k.view

	return Advisory{
		Fork: t.fork.String(), Repo: t.ref.Repo.String(), GHSA: t.ref.GHSA, URL: github.AdvisoryURL(t.ref.Repo, t.ref.GHSA),
		Known: v.Known, Problem: v.Problem, CVE: v.CVE, Summary: v.Summary, Description: v.Description, Severity: v.Severity,
		State: v.State, Packages: textutil.NonNil(v.Packages), Suggested: suggested(v.Packages, v.Release.Tag), Comments: textutil.NonNil(v.Comments), Pulls: textutil.NonNil(v.Pulls),
		Release: v.Release, Steps: plan.Steps, Next: plan.Next, Offers: plan.Offers,
		UpdatedAt: v.UpdatedAt, FetchedAt: stamp(k.fetchedAt), Stale: s.now().Sub(k.fetchedAt) >= refreshAfter,
	}, nil
}

// factsOf is what Decide needs of k, with whether its fix is approved.
func factsOf(t target, k kept, approved bool) Facts {
	v := k.view
	f := Facts{
		Known: v.Known, State: v.State, Approved: approved, Merged: !k.mergedAt.IsZero(), Release: v.Release.Tag,
		Packages: len(v.Packages), Repo: t.ref.Repo.String(),
	}

	for _, p := range v.Pulls {
		if p.Open {
			f.Open++
		}
	}

	for _, p := range v.Packages {
		f.Uncovered = cmp.Or(f.Uncovered, uncovered(p.Range, p.Patched))

		switch out, ok := released(v.Release.Tag, p.Patched); {
		case p.Patched == "":
			f.Unpatched++
		case !ok:
			f.Unreadable = true
		case !out && f.Unreleased == "":
			f.Unreleased = p.Patched
		}
	}

	return f
}

// changedSince refuses an action on an advisory whose last change isn't the one the user
// saw.
func changedSince(t target, saw, now string) error {
	if saw == now {
		return nil
	}

	return uierr.New(fmt.Sprintf("%s changed since you opened it. Look again, then try once more.", t.ref),
		fmt.Errorf("%w: %s, not %s", ErrChanged, now, saw))
}

// now returns the current time in UTC.
func (s *Service) now() time.Time {
	return s.clock.Now().UTC()
}

// stamp writes t as the window reads times, or "" for the zero time.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return clock.Format(t)
}
