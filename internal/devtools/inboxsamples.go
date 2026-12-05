package devtools

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The sample inbox: a GitHub of its own making that the inbox reads in sample mode, so a
// build from source runs on a large, realistic inbox fully offline, with nothing sent to
// GitHub. Its account is octo-user, and its items are in three dozen repositories of
// acme-org and octo-user: pull requests that ask for the user's review, from the team, from
// outside contributors on forks (some of them first-timers whose workflow runs wait for a
// maintainer's approval), and from Dependabot, Renovate, and an untrusted bot that syncs
// CI workflows; the user's own pull requests, drafts, conflicts, approvals, changes
// requested, failing checks, and auto-merge among them; and what is assigned to the user,
// issues with labels, projects, sub-issues, milestones, and closing pull requests, and a
// few pull requests. Its ages run from minutes to months, and its sizes from one file to a
// regenerated client of thousands.
//
// Everything is fixed when the samples are made, counted back from then, so a later
// refresh finds nothing new and tells no arrival: the items, their numbers, titles, times,
// and heads. Only the checks move: a few pull requests' checks are still running when the
// samples start, and each settles on a schedule (pendingStep), so the checks follower has
// a little to follow, and then nothing. The details read live agree with the searches, so
// the inbox's reads of what the user left on GitHub (its dropLeft) take nothing out, and
// a full list counts more beyond its page, so the window says the list goes on on GitHub.
// Some outside pull requests change files the inbox flags, workflows and agent
// instructions among them. Every edit is refused: sample mode sends nothing to GitHub.

// MaxInboxSamples is the most items the sample inbox lists: GitHub returns at most 100 per
// search, and the inbox's lists are three searches.
const MaxInboxSamples = 300

// sampleScopes are the sample account's scopes, as GitHub reports a token's: the inbox's
// own, and read:project, so issues show the projects they are in.
const sampleScopes = "repo, read:org, read:project"

// sampleToken is the token SampleTokens lends: a placeholder no account issued, which
// the sample inbox never sends anywhere.
const sampleToken = "sample-token-not-real"

// sampleEditMessage is what the user is told of an edit in sample mode.
const sampleEditMessage = "Sample mode sends nothing to GitHub, so nothing was changed there."

// detailsBatch is how many items one of FetchDetails' requests asks about, as the GitHub
// client batches them; checksBatch is FetchChecks', and listedFilesMax the most changed
// files GitHub lists of one pull request.
const (
	detailsBatch   = 25
	checksBatch    = 25
	listedFilesMax = 3000
)

// ErrSampleEdit is the cause of every edit the sample inbox refuses: sample mode sends
// nothing to GitHub.
var ErrSampleEdit = errors.New("sample mode sends nothing to GitHub")

// InboxSamples is the sample inbox, standing in for GitHub (inbox.Client): it answers each
// read from the samples, as of the time its clock reads, and refuses every edit. It is
// safe for concurrent use: nothing in it changes once it is made, and every answer is a
// copy of its own.
type InboxSamples struct {
	set *inboxSet
	now func() time.Time
}

// NewInboxSamples returns the sample inbox of size items, from none to MaxInboxSamples (an
// ErrBadSampleSize outside), its times counted back from what now reads as it is made; nil
// is time.Now.
func NewInboxSamples(size int, now func() time.Time) (*InboxSamples, error) {
	if err := (SampleSizes{Inbox: size}).Check(); err != nil {
		return nil, err
	}

	if now == nil {
		now = time.Now
	}

	return &InboxSamples{set: newInboxSet(size, now().UTC()), now: now}, nil
}

// FetchInbox answers the inbox's searches in one request: the three lists, a full one
// counting more beyond its page, and the pull requests the user reviewed, which hold none.
func (s *InboxSamples) FetchInbox(ctx context.Context, _ github.Token) (*github.Inbox, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return s.set.inbox(s.at()), nil
}

// FetchInboxSplit answers the inbox's searches as FetchInbox does, as though each were
// sent on its own.
func (s *InboxSamples) FetchInboxSplit(ctx context.Context, tok github.Token) (*github.Inbox, error) {
	return s.FetchInbox(ctx, tok)
}

// FetchDetails answers the details of each of ids the samples hold, as of now, with an
// issue's projects when opts asks for them and each item's repository when it asks for
// that, in batches as GitHub is asked, telling opts.Progress of each. An ID the samples
// don't hold is left out, as GitHub leaves out one it can't resolve.
func (s *InboxSamples) FetchDetails(
	ctx context.Context, _ github.Token, ids []string, opts github.DetailOptions,
) (*github.Details, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	at := s.at()
	out := &github.Details{Items: make(map[string]github.ItemDetails, len(ids))}

	size := detailsBatch
	if opts.Batch > 0 {
		size = min(opts.Batch, detailsBatch)
	}

	for batch := range slices.Chunk(ids, size) {
		s.set.detailsInto(out.Items, batch, at, opts)
		out.Requests++

		if opts.Progress != nil {
			opts.Progress(len(batch))
		}
	}

	out.RateLimit = sampleRate(at, out.Requests)

	return out, nil
}

// FetchItem answers one item as of now, as the inbox's searches and FetchDetails read it,
// with its head commit and, for a pull request, the user's verdict, which is none; an ID
// the samples don't hold is one GitHub could not find.
func (s *InboxSamples) FetchItem(
	ctx context.Context, _ github.Token, id string, opts github.DetailOptions,
) (*github.ItemUpdate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	at := s.at()

	it, ok := s.set.byID[id]
	if !ok {
		return &github.ItemUpdate{RateLimit: sampleRate(at, 1)}, nil
	}

	update := s.set.update(it, at, opts)
	update.VerdictRead = it.item.IsPR

	return &update, nil
}

// FetchItems answers the first github.ItemsMax of ids in one request, each as FetchItem
// does but for the verdict, which it never reads, leaving out those the samples don't hold.
func (s *InboxSamples) FetchItems(
	ctx context.Context, _ github.Token, ids []string, opts github.DetailOptions,
) (*github.ItemUpdates, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	at := s.at()
	asked := ids[:min(len(ids), github.ItemsMax)]
	out := &github.ItemUpdates{Items: make(map[string]github.ItemUpdate, len(asked)), RateLimit: sampleRate(at, 1)}

	for _, id := range asked {
		if it, ok := s.set.byID[id]; ok {
			out.Items[id] = s.set.update(it, at, opts)
		}
	}

	return out, nil
}

// FetchPullHead answers where a sample pull request stands: its head commit, how many
// files it changes, that it is open, and the repository its branch is in, a fork's with
// whether its author lets maintainers push there. Anything else is not found.
func (s *InboxSamples) FetchPullHead(ctx context.Context, _ github.Token, ref item.Ref) (*github.PullHead, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	it, err := s.set.pull(ref)
	if err != nil {
		return nil, err
	}

	return &github.PullHead{
		Head: it.head, ChangedFiles: it.files.total, State: "open", HeadRepo: it.headRepo,
		MaintainerCanModify: it.canPush,
	}, nil
}

// FetchChangedFiles lists the files a sample pull request changes, at head, the head asked
// for (its own when head is ""): every one, or the first 3,000 of one that changes more.
func (s *InboxSamples) FetchChangedFiles(
	ctx context.Context, _ github.Token, ref item.Ref, head string,
) (*github.ChangedFiles, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	it, err := s.set.pull(ref)
	if err != nil {
		return nil, err
	}

	files, complete := it.files.listed()

	return &github.ChangedFiles{Head: cmp.Or(head, it.head), Total: it.files.total, Files: files, Complete: complete}, nil
}

// FetchRateLimits answers healthy budgets, the core and GraphQL ones renewed an hour
// after now, and the search budget a minute after, as GitHub renews it.
func (s *InboxSamples) FetchRateLimits(ctx context.Context, _ github.Token) (*github.RateLimits, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	at := s.at()
	hour := at.Add(time.Hour).Truncate(time.Second)

	return &github.RateLimits{
		Core:    github.Rate{Limit: 5000, Used: 312, Remaining: 4688, ResetAt: hour},
		GraphQL: github.Rate{Limit: 5000, Used: 214, Remaining: 4786, ResetAt: hour},
		Search:  github.Rate{Limit: 30, Used: 3, Remaining: 27, ResetAt: at.Add(time.Minute).Truncate(time.Second)},
	}, nil
}

// FetchAvatar draws the picture at rawURL, whatever it names, as SamplePictures does.
func (s *InboxSamples) FetchAvatar(ctx context.Context, rawURL string) (*github.Avatar, error) {
	return SamplePictures{}.FetchAvatar(ctx, rawURL)
}

// FetchCommitAuthors answers the newest commits of each sample pull request in ids, oldest
// first, up to github.RecentCommitsMax, the last at its head, each its author's.
func (s *InboxSamples) FetchCommitAuthors(
	ctx context.Context, _ github.Token, ids []string,
) (map[string][]github.CommitAuthor, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	out := make(map[string][]github.CommitAuthor, len(ids))

	for _, id := range ids {
		if it, ok := s.set.byID[id]; ok && it.item.IsPR {
			out[id] = it.commitAuthors()
		}
	}

	return out, nil
}

// FetchWatches answers each of the routines' searches with nothing found, in one request:
// the samples hold no item beyond the inbox's own lists.
func (s *InboxSamples) FetchWatches(
	ctx context.Context, _ github.Token, searches []github.WatchSearch,
) (*github.Watches, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	out := &github.Watches{Results: make(map[string]github.WatchResult, len(searches))}

	for _, search := range searches {
		out.Results[search.Key] = github.WatchResult{Items: []github.WatchItem{}}
	}

	if len(searches) > 0 {
		out.Requests = 1
		out.RateLimit = sampleRate(s.at(), 1)
	}

	return out, nil
}

// FetchChecks answers the checks of each sample pull request in ids on its head commit, as
// of now, in batches as GitHub is asked: what FetchDetails counts of them, run by run.
func (s *InboxSamples) FetchChecks(ctx context.Context, _ github.Token, ids []string) (*github.ChecksRead, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	at := s.at()
	out := &github.ChecksRead{Items: make(map[string]github.HeadChecks, len(ids))}

	for _, id := range ids {
		if it, ok := s.set.byID[id]; ok && it.item.IsPR {
			out.Items[id] = it.checks.at(at, it.head)
		}
	}

	if len(ids) > 0 {
		out.Requests = (len(ids) + checksBatch - 1) / checksBatch
		out.RateLimit = sampleRate(at, out.Requests)
	}

	return out, nil
}

// FetchViewer answers the sample account's login.
func (s *InboxSamples) FetchViewer(ctx context.Context, _ github.Token) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	return sampleUser, nil
}

// RemoveAssignee refuses: sample mode sends nothing to GitHub.
func (s *InboxSamples) RemoveAssignee(context.Context, github.Token, item.Ref, string) (*github.Edited, error) {
	return nil, sampleEditRefused()
}

// RemoveReviewRequest refuses: sample mode sends nothing to GitHub.
func (s *InboxSamples) RemoveReviewRequest(context.Context, github.Token, item.Ref, string) (*github.Edited, error) {
	return nil, sampleEditRefused()
}

// AddComment refuses: sample mode sends nothing to GitHub.
func (s *InboxSamples) AddComment(context.Context, github.Token, item.Ref, string) (*github.Comment, error) {
	return nil, sampleEditRefused()
}

// at is now as the samples' clock reads it, in UTC.
func (s *InboxSamples) at() time.Time {
	return s.now().UTC()
}

// sampleEditRefused is the error every edit of the sample inbox fails with, worded for the
// user.
func sampleEditRefused() error {
	return uierr.New(sampleEditMessage, ErrSampleEdit)
}

// sampleRate is a healthy GraphQL budget as of at, cost points spent by the requests it
// came with, renewed an hour after at.
func sampleRate(at time.Time, cost int) github.QueryRate {
	return github.QueryRate{
		Cost: cost, Limit: 5000, Remaining: 4786, Used: 214, ResetAt: at.Add(time.Hour).Truncate(time.Second),
	}
}

// SampleTokens lends sample mode's one token (inbox.TokenSource): a placeholder no account
// issued, which the sample inbox never sends anywhere.
type SampleTokens struct{}

// Token lends the sample token, unless ctx is done.
func (SampleTokens) Token(ctx context.Context) (github.Token, error) {
	if err := ctx.Err(); err != nil {
		return github.Token{}, err
	}

	return github.NewToken(sampleToken), nil
}

// Forget does nothing: the sample inbox never refuses its token, and there is no other to
// lend.
func (SampleTokens) Forget(github.Token) {}
