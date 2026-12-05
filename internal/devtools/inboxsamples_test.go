package devtools_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/avatars"
	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The samples stand in for GitHub for the inbox, lend its token, and draw its pictures.
var (
	_ inbox.Client      = (*devtools.InboxSamples)(nil)
	_ inbox.TokenSource = devtools.SampleTokens{}
	_ avatars.Fetcher   = devtools.SamplePictures{}
)

// sampleViewer is the sample account's login.
const sampleViewer = "octo-user"

// inboxStart is when the tests make their sample inboxes.
func inboxStart() time.Time {
	return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
}

// newSamples returns the sample inbox of size items, made at the time clock reads, and
// read on it.
func newSamples(t *testing.T, size int, clock *testutil.Clock) *devtools.InboxSamples {
	t.Helper()

	samples, err := devtools.NewInboxSamples(size, clock.Now)
	require.NoError(t, err)

	return samples
}

// sampleTok is the token sample mode lends.
func sampleTok(t *testing.T) github.Token {
	t.Helper()

	tok, err := devtools.SampleTokens{}.Token(t.Context())
	require.NoError(t, err)

	return tok
}

// fetchSampleInbox reads the inbox's searches from samples.
func fetchSampleInbox(t *testing.T, samples *devtools.InboxSamples) *github.Inbox {
	t.Helper()

	in, err := samples.FetchInbox(t.Context(), sampleTok(t))
	require.NoError(t, err)

	return in
}

// listedItems are the items of the inbox's three lists, in order.
func listedItems(in *github.Inbox) []github.Item {
	out := make([]github.Item, 0, len(in.ReviewRequested.Items)+len(in.Authored.Items)+len(in.Assigned.Items))
	out = append(out, in.ReviewRequested.Items...)
	out = append(out, in.Authored.Items...)

	return append(out, in.Assigned.Items...)
}

// nodeIDsOf are the node IDs of items, in order.
func nodeIDsOf(items []github.Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.NodeID)
	}

	return out
}

// pullsOf are the pull requests among items.
func pullsOf(items []github.Item) []github.Item {
	out := make([]github.Item, 0, len(items))

	for _, it := range items {
		if it.IsPR {
			out = append(out, it)
		}
	}

	return out
}

// fetchSampleDetails reads the details of ids from samples, with opts.
func fetchSampleDetails(
	t *testing.T, samples *devtools.InboxSamples, ids []string, opts github.DetailOptions,
) *github.Details {
	t.Helper()

	details, err := samples.FetchDetails(t.Context(), sampleTok(t), ids, opts)
	require.NoError(t, err)

	return details
}

// sampleDetailsOf reads the details of every item the samples list, as of now.
func sampleDetailsOf(t *testing.T, samples *devtools.InboxSamples) (*github.Inbox, map[string]github.ItemDetails) {
	t.Helper()

	in := fetchSampleInbox(t, samples)

	return in, fetchSampleDetails(t, samples, nodeIDsOf(listedItems(in)), github.DetailOptions{}).Items
}

func TestNewInboxSamplesRefusesASizeOutOfRange(t *testing.T) {
	t.Parallel()

	for _, size := range []int{-1, devtools.MaxInboxSamples + 1} {
		samples, err := devtools.NewInboxSamples(size, nil)
		require.ErrorIs(t, err, devtools.ErrBadSampleSize, "%d items", size)
		assert.Nil(t, samples)
	}

	samples, err := devtools.NewInboxSamples(0, nil)
	require.NoError(t, err, "a nil clock reads the system's")

	in := fetchSampleInbox(t, samples)
	assert.Empty(t, listedItems(in))
	assert.Equal(t, sampleViewer, in.Viewer.Login, "an empty inbox still has its account")
}

func TestTheSampleInboxSplitsItsSizeAcrossTheLists(t *testing.T) {
	t.Parallel()

	tests := []struct {
		size  int
		lists [3]int
	}{
		{size: 0, lists: [3]int{0, 0, 0}},
		{size: 1, lists: [3]int{1, 0, 0}},
		{size: 2, lists: [3]int{1, 1, 0}},
		{size: 50, lists: [3]int{17, 17, 16}},
		{size: 299, lists: [3]int{100, 100, 99}},
		{size: devtools.MaxInboxSamples, lists: [3]int{100, 100, 100}},
	}

	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.size)+" items", func(t *testing.T) {
			t.Parallel()

			in := fetchSampleInbox(t, newSamples(t, tt.size, testutil.NewClock(inboxStart())))

			for i, list := range []github.SearchResult{in.ReviewRequested, in.Authored, in.Assigned} {
				require.Len(t, list.Items, tt.lists[i], "list %d", i)

				if len(list.Items) == 100 {
					assert.Greater(t, list.IssueCount, len(list.Items), "a full list goes on on GitHub")
				} else {
					assert.Equal(t, len(list.Items), list.IssueCount, "a list that fits a page counts what it holds")
				}
			}

			assert.NotNil(t, in.Reviewed.Items)
			assert.Empty(t, in.Reviewed.Items, "the user reviewed nothing the samples hold")
		})
	}
}

func TestTheSampleInboxIsAnAccountGitHubWouldServe(t *testing.T) {
	t.Parallel()

	in := fetchSampleInbox(t, newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart())))

	assert.Equal(t, sampleViewer, in.Viewer.Login)
	assert.NotEmpty(t, in.Viewer.Name)
	assert.Equal(t, "https://github.com/"+sampleViewer, in.Viewer.URL)
	assert.True(t, strings.HasPrefix(in.Viewer.AvatarURL, "https://"+github.DefaultAvatarHost+"/"), in.Viewer.AvatarURL)

	warning, err := github.CheckScopes(in.OAuthScopes)
	require.NoError(t, err)
	assert.Empty(t, warning, "the token's scopes are the inbox's")
	assert.Equal(t, github.ProjectScopeGranted, github.ProjectsScope(in.OAuthScopes), "and it reads projects")

	assert.Equal(t, 1, in.RateLimit.Cost)
	assert.Positive(t, in.RateLimit.Remaining)
	assert.Equal(t, inboxStart().Add(time.Hour), in.RateLimit.ResetAt)
}

func TestTheSampleInboxIsTheSameEachTime(t *testing.T) {
	t.Parallel()

	clock := testutil.NewClock(inboxStart())
	first, second := newSamples(t, devtools.MaxInboxSamples, clock), newSamples(t, devtools.MaxInboxSamples, clock)
	in := fetchSampleInbox(t, first)
	ids := nodeIDsOf(listedItems(in))

	assert.Equal(t, in, fetchSampleInbox(t, second), "the lists")

	opts := github.DetailOptions{Projects: true, Repository: true}
	assert.Equal(t, fetchSampleDetails(t, first, ids, opts), fetchSampleDetails(t, second, ids, opts), "the details")

	checks, err := first.FetchChecks(t.Context(), sampleTok(t), ids)
	require.NoError(t, err)

	again, err := second.FetchChecks(t.Context(), sampleTok(t), ids)
	require.NoError(t, err)
	assert.Equal(t, checks, again, "the checks")

	commits, err := first.FetchCommitAuthors(t.Context(), sampleTok(t), ids)
	require.NoError(t, err)

	commitsAgain, err := second.FetchCommitAuthors(t.Context(), sampleTok(t), ids)
	require.NoError(t, err)
	assert.Equal(t, commits, commitsAgain, "the commits")

	for _, pr := range pullsOf(listedItems(in)) {
		files, filesErr := first.FetchChangedFiles(t.Context(), sampleTok(t), pr.Ref(), "")
		require.NoError(t, filesErr)

		filesAgain, filesErr := second.FetchChangedFiles(t.Context(), sampleTok(t), pr.Ref(), "")
		require.NoError(t, filesErr)
		assert.Equal(t, files, filesAgain, "the files of %s", pr.Ref())
	}
}

func TestTheSampleInboxNamesEachItemOnce(t *testing.T) {
	t.Parallel()

	in, details := sampleDetailsOf(t, newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart())))
	items := listedItems(in)
	require.Len(t, items, devtools.MaxInboxSamples)

	ids, refs, repos, titles := map[string]bool{}, map[string]github.Item{}, map[string]bool{}, map[string]bool{}

	for _, it := range items {
		assert.False(t, ids[it.NodeID], "node ID %s is taken", it.NodeID)
		ids[it.NodeID] = true

		title := it.Ref().Repo.Key() + " " + it.Title
		assert.False(t, titles[title], "two items of %s are called %q", it.Ref().Repo, it.Title)
		titles[title] = true

		_, taken := refs[it.Ref().Key()]
		assert.False(t, taken, "%s is taken", it.Ref())
		refs[it.Ref().Key()] = it
		repos[it.Ref().Repo.Key()] = true

		page := "/issues/"
		if it.IsPR {
			page = "/pull/"
		}

		assert.Positive(t, it.Number)
		assert.Equal(t, "https://github.com/"+it.Ref().Repo.String()+page+strconv.Itoa(it.Number), it.URL)
	}

	assert.GreaterOrEqual(t, len(repos), 30, "the items are spread over some thirty repositories")

	// A pull request that closes an issue is one of the user's own the inbox lists, or one
	// whose number no item takes.
	for _, d := range details {
		for _, closing := range d.ClosingPulls {
			name, err := repo.Parse(closing.Repo)
			require.NoError(t, err)

			listed, ok := refs[item.Ref{Repo: name, Number: closing.Number}.Key()]
			if ok {
				assert.True(t, listed.IsPR, "#%d of %s is an issue", closing.Number, closing.Repo)
				assert.Equal(t, sampleViewer, listed.AuthorLogin)
			}
		}
	}
}

func TestTheSampleInboxHoldsEveryKindOfItem(t *testing.T) {
	t.Parallel()

	in, details := sampleDetailsOf(t, newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart())))

	people, bots, kinds := map[string]bool{}, map[string]bool{}, map[string]int{}

	for _, it := range listedItems(in) {
		d := details[it.NodeID]

		if it.AuthorType == "Bot" {
			bots[it.AuthorLogin] = true
			assert.True(t, strings.HasPrefix(it.AuthorAvatarURL, "https://"+github.DefaultAvatarHost+"/"), it.AuthorAvatarURL)
		} else {
			people[it.AuthorLogin] = true
			assert.Empty(t, it.AuthorAvatarURL, "a person's picture is asked for by login")
		}

		for _, label := range d.Labels {
			assert.Regexp(t, `^#[0-9a-f]{6}$`, label.Color, label.Name)
		}

		countKinds(kinds, it, d)
	}

	assert.LessOrEqual(t, len(people), 14, "a dozen people and the user")
	assert.Equal(t, map[string]bool{"dependabot": true, "renovate": true, "workflow-sync": true}, bots)

	for _, kind := range []string{
		"fork", "first-timer", "contributor", "none", "draft", "conflicting", "approved", "changes requested",
		"failing", "pending", "auto-merge", "held", "team only", "huge", "single file", "issue", "assigned pull",
		"sub-issues", "milestone", "closing pull", "parent", "no checks",
	} {
		assert.Positive(t, kinds[kind], "no sample is %s", kind)
	}

	assert.Greater(t, kinds["issue"], 80, "the assigned list is mostly issues")
}

// countKinds counts in kinds what kinds of sample it, with its details d, is.
func countKinds(kinds map[string]int, it github.Item, d github.ItemDetails) {
	for _, marks := range []map[string]bool{pullKinds(it, d), itemKinds(it, d)} {
		for kind, is := range marks {
			if is {
				kinds[kind]++
			}
		}
	}
}

// pullKinds are the kinds of pull request it, with its details d, is or isn't.
func pullKinds(it github.Item, d github.ItemDetails) map[string]bool {
	return map[string]bool{
		"contributor": it.IsCrossRepository && it.AuthorAssociation == "CONTRIBUTOR",
		"none":        it.IsCrossRepository && it.AuthorAssociation == "NONE",
		"team only":   it.IsPR && len(d.ReviewRequests.Users) == 0 && len(d.ReviewRequests.Teams) > 0,
		"single file": it.IsPR && d.ChangedFiles == 1, "assigned pull": it.IsPR && slices.Contains(d.Assignees, sampleViewer),
		"no checks": it.IsPR && d.Checks.State == "" && d.Checks.Awaiting == 0,
	}
}

// itemKinds are the other kinds of item it, with its details d, is or isn't.
func itemKinds(it github.Item, d github.ItemDetails) map[string]bool {
	return map[string]bool{
		"fork": it.IsCrossRepository, "first-timer": it.AuthorAssociation == "FIRST_TIME_CONTRIBUTOR", "draft": it.IsDraft,
		"conflicting": d.Mergeable == "CONFLICTING", "approved": d.Reviews.Decision == "APPROVED",
		"changes requested": d.Reviews.Decision == "CHANGES_REQUESTED", "failing": d.Checks.State == "FAILURE",
		"pending": d.Checks.State == "PENDING", "auto-merge": d.AutoMerge.On(), "held": d.Checks.Awaiting > 0,
		"huge": d.ChangedFiles > 3000, "issue": !it.IsPR, "sub-issues": d.SubIssues.Total > 0,
		"milestone": d.Issue.Milestone != nil, "closing pull": len(d.ClosingPulls) > 0, "parent": d.Issue.Parent != nil,
	}
}

func TestTheSampleDetailsAgreeWithTheLists(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart()))
	in := fetchSampleInbox(t, samples)
	ids := nodeIDsOf(listedItems(in))

	var progressed int

	details := fetchSampleDetails(t, samples, append(ids, "PR_not_a_sample"), github.DetailOptions{
		Progress: func(n int) { progressed += n },
	})

	require.Len(t, details.Items, len(ids), "every sample, and nothing for an ID the samples don't hold")
	assert.Equal(t, len(ids)+1, progressed, "every ID asked about is told")
	assert.Equal(t, 13, details.Requests, "in batches of 25")
	assert.Equal(t, 13, details.RateLimit.Cost)

	for _, it := range in.ReviewRequested.Items {
		r := details.Items[it.NodeID].ReviewRequests
		asked := slices.Contains(r.Users, sampleViewer) || (len(r.Users) < github.MaxReviewRequests && len(r.Teams) > 0)
		assert.True(t, asked, "%s still asks the user, by name or through a team", it.Ref())
	}

	for _, it := range in.Assigned.Items {
		assert.Contains(t, details.Items[it.NodeID].Assignees, sampleViewer, "%s is still assigned to the user", it.Ref())
	}

	for _, it := range listedItems(in) {
		d := details.Items[it.NodeID]

		assert.Nil(t, d.Projects, "%s: no projects unless asked", it.Ref())
		assert.Nil(t, d.Repo, "%s: no repository unless asked", it.Ref())
		assert.NotNil(t, d.Assignees, "%s: its assignees are read", it.Ref())

		if it.IsPR {
			assert.Regexp(t, `^[0-9a-f]{40}$`, d.HeadOID, it.Ref())
			assert.NotNil(t, d.ApprovingBots, it.Ref())
			assert.NotNil(t, d.ReviewRequests.Users, it.Ref())
			assert.NotNil(t, d.ReviewRequests.Teams, it.Ref())
		} else {
			assert.Empty(t, d.HeadOID, it.Ref())
			assert.Nil(t, d.ApprovingBots, it.Ref())
			assert.Nil(t, d.ReviewRequests.Users, it.Ref())
		}
	}
}

func TestTheSampleDetailsReadWhatTheyAreAskedFor(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart()))
	in := fetchSampleInbox(t, samples)
	details := fetchSampleDetails(t, samples, nodeIDsOf(listedItems(in)), github.DetailOptions{
		Projects: true, Repository: true, Batch: 10,
	})

	assert.Equal(t, 30, details.Requests, "in the batches asked for")

	var inProjects int

	for _, it := range listedItems(in) {
		d := details.Items[it.NodeID]

		require.NotNil(t, d.Repo, it.Ref())
		assert.Equal(t, github.DetailsRepo{Owner: it.RepoOwner, Name: it.RepoName, Repo: it.Repo}, *d.Repo)

		if it.IsPR {
			assert.Nil(t, d.Projects, "%s: a pull request is in no project", it.Ref())
		}

		if len(d.Projects) > 0 {
			inProjects++

			assert.NotEmpty(t, d.Projects[0].Title)
			assert.NotEmpty(t, d.Projects[0].Status)
		}
	}

	assert.Greater(t, inProjects, 30, "most issues are in a project")
}

func TestTheSampleInboxReadsAnItemAsItsListsDo(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart()))
	in, details := sampleDetailsOf(t, samples)
	items := listedItems(in)

	for _, it := range items {
		update, err := samples.FetchItem(t.Context(), sampleTok(t), it.NodeID, github.DetailOptions{})
		require.NoError(t, err)
		require.True(t, update.Found, it.Ref())

		listed := it
		if it.IsPR {
			listed.HeadOID = details[it.NodeID].HeadOID
		}

		assert.Equal(t, listed, update.Item, "%s: the searches' item, with its head", it.Ref())
		assert.Equal(t, details[it.NodeID], update.Details, it.Ref())
		assert.Equal(t, it.IsPR, update.VerdictRead, "%s: the user's verdict, none, is read with a pull request", it.Ref())
		assert.Nil(t, update.Item.Verdict)
	}

	gone, err := samples.FetchItem(t.Context(), sampleTok(t), "I_not_a_sample", github.DetailOptions{})
	require.NoError(t, err)
	assert.False(t, gone.Found, "an ID the samples don't hold is one GitHub can't find")

	updates, err := samples.FetchItems(t.Context(), sampleTok(t), nodeIDsOf(items), github.DetailOptions{})
	require.NoError(t, err)
	require.Len(t, updates.Items, github.ItemsMax, "at most a request's worth")

	for id, update := range updates.Items {
		assert.True(t, update.Found)
		assert.False(t, update.VerdictRead, "the followers' read reads no verdict")
		assert.Equal(t, details[id], update.Details, id)
	}
}

func TestTheSamplePullRequestsHaveHeadsAndFiles(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart()))
	in, details := sampleDetailsOf(t, samples)
	sensitive := map[string]bool{}

	for _, pr := range pullsOf(listedItems(in)) {
		d := details[pr.NodeID]

		head, err := samples.FetchPullHead(t.Context(), sampleTok(t), pr.Ref())
		require.NoError(t, err)
		assert.Equal(t, github.PullHead{
			Head: d.HeadOID, ChangedFiles: d.ChangedFiles, State: "open", HeadRepo: head.HeadRepo,
			MaintainerCanModify: head.MaintainerCanModify,
		}, *head, pr.Ref())

		if pr.IsCrossRepository {
			assert.Equal(t, pr.AuthorLogin+"/"+pr.RepoName, head.HeadRepo, "%s: its branch is in its author's fork", pr.Ref())
		} else {
			assert.Equal(t, pr.Ref().Repo.String(), head.HeadRepo, pr.Ref())
			assert.False(t, head.MaintainerCanModify)
		}

		files := changedFiles(t, samples, pr, d)
		for _, f := range files.Files {
			sensitive[f.Path] = sensitive[f.Path] || pr.IsCrossRepository
		}
	}

	assert.True(t, sensitive[".github/workflows/ci.yml"], "an outside pull request changes a workflow")
	assert.True(t, sensitive["CLAUDE.md"], "and one the agents' instructions")

	other, err := samples.FetchChangedFiles(t.Context(), sampleTok(t), in.ReviewRequested.Items[0].Ref(), "0123abcd")
	require.NoError(t, err)
	assert.Equal(t, "0123abcd", other.Head, "the files are listed at the head asked for")

	for _, ref := range []item.Ref{
		in.Assigned.Items[0].Ref(),
		{Repo: repo.Name{Owner: "acme-org", Repo: "example-repo"}, Number: 1, Kind: item.KindPR},
	} {
		_, err = samples.FetchPullHead(t.Context(), sampleTok(t), ref)
		assertNotFound(t, err, ref)

		_, err = samples.FetchChangedFiles(t.Context(), sampleTok(t), ref, "")
		assertNotFound(t, err, ref)
	}
}

// changedFiles lists the files of the pull request pr, with its details d, and checks they
// are its own: as many as it says, each once, at its head.
func changedFiles(t *testing.T, samples *devtools.InboxSamples, pr github.Item, d github.ItemDetails) *github.ChangedFiles {
	t.Helper()

	files, err := samples.FetchChangedFiles(t.Context(), sampleTok(t), pr.Ref(), "")
	require.NoError(t, err)

	assert.Equal(t, d.HeadOID, files.Head, pr.Ref())
	assert.Equal(t, d.ChangedFiles, files.Total, pr.Ref())
	assert.Len(t, files.Files, min(files.Total, 3000), pr.Ref())
	assert.Equal(t, files.Total <= 3000, files.Complete, pr.Ref())

	paths := map[string]bool{}

	for _, f := range files.Files {
		assert.False(t, paths[f.Path], "%s lists %s twice", pr.Ref(), f.Path)
		paths[f.Path] = true

		assert.Contains(t, []string{"added", "modified", "renamed", "removed"}, f.Status)
		assert.Equal(t, f.Status == "renamed", f.PreviousPath != "", f.Path)
	}

	return files
}

// assertNotFound checks that err is GitHub's 404, for ref.
func assertNotFound(t *testing.T, err error, ref item.Ref) {
	t.Helper()

	status, ok := errors.AsType[*github.StatusError](err)
	require.True(t, ok, "%s: %v", ref, err)
	assert.Equal(t, 404, status.StatusCode, ref)
}

func TestTheSampleChecksSettleOnSchedule(t *testing.T) {
	t.Parallel()

	clock := testutil.NewClock(inboxStart())
	samples := newSamples(t, devtools.MaxInboxSamples, clock)
	in, details := sampleDetailsOf(t, samples)

	var running []string

	for _, pr := range pullsOf(listedItems(in)) {
		if details[pr.NodeID].Checks.State == "PENDING" {
			running = append(running, pr.NodeID)
		}
	}

	require.Len(t, running, 5, "five pull requests' checks run as the samples start")

	for i := range 5 {
		due := inboxStart().Add(time.Duration(i+1) * 2 * time.Minute)

		clock.Set(due.Add(-time.Second))
		assert.Len(t, stillRunning(t, samples, running), 5-i, "a second before the %d-th settles", i+1)

		clock.Set(due)
		assert.Len(t, stillRunning(t, samples, running), 4-i, "as the %d-th settles", i+1)
	}

	clock.Advance(time.Hour)

	settled := fetchSampleDetails(t, samples, running, github.DetailOptions{})
	states := map[string]int{}

	for _, id := range running {
		states[settled.Items[id].Checks.State]++
	}

	assert.Equal(t, map[string]int{"SUCCESS": 4, "FAILURE": 1}, states, "one of them fails")
}

// stillRunning are the pull requests among ids whose checks still run as of now, as the
// details and the checks read them, which agree.
func stillRunning(t *testing.T, samples *devtools.InboxSamples, ids []string) []string {
	t.Helper()

	details := fetchSampleDetails(t, samples, ids, github.DetailOptions{})

	checks, err := samples.FetchChecks(t.Context(), sampleTok(t), ids)
	require.NoError(t, err)

	var running []string

	for _, id := range ids {
		d, h := details.Items[id].Checks, checks.Items[id]

		assert.Equal(t, d.State, h.Rollup, "the details and the checks agree")
		assert.Equal(t, details.Items[id].HeadOID, h.Head)
		assert.Len(t, h.Checks, d.Passed+d.Failed+d.Pending+d.Skipped)

		if _, done := h.Settled(); !done {
			running = append(running, id)

			assert.Equal(t, "PENDING", d.State)
		}
	}

	return running
}

func TestTheSampleInboxAnswersItsOtherReads(t *testing.T) {
	t.Parallel()

	clock := testutil.NewClock(inboxStart())
	samples := newSamples(t, devtools.MaxInboxSamples, clock)
	in, details := sampleDetailsOf(t, samples)
	ctx, tok := t.Context(), sampleTok(t)

	split, err := samples.FetchInboxSplit(ctx, tok)
	require.NoError(t, err)
	assert.Equal(t, in, split, "the searches sent one by one answer as they do together")

	limits, err := samples.FetchRateLimits(ctx, tok)
	require.NoError(t, err)
	assert.Equal(t, inboxStart().Add(time.Hour), limits.GraphQL.ResetAt)
	assert.Equal(t, inboxStart().Add(time.Hour), limits.Core.ResetAt)
	assert.Equal(t, inboxStart().Add(time.Minute), limits.Search.ResetAt)

	for _, rate := range []github.Rate{limits.Core, limits.GraphQL, limits.Search} {
		assert.Greater(t, rate.Remaining, rate.Used, "the budgets are healthy")
	}

	viewer, err := samples.FetchViewer(ctx, tok)
	require.NoError(t, err)
	assert.Equal(t, sampleViewer, viewer)

	commits, err := samples.FetchCommitAuthors(ctx, tok, nodeIDsOf(listedItems(in)))
	require.NoError(t, err)
	assert.Len(t, commits, len(pullsOf(listedItems(in))), "a pull request's commits, and an issue's none")

	for _, pr := range pullsOf(listedItems(in)) {
		got := commits[pr.NodeID]
		require.NotEmpty(t, got, pr.Ref())
		assert.LessOrEqual(t, len(got), github.RecentCommitsMax)
		assert.Equal(t, details[pr.NodeID].HeadOID, got[len(got)-1].OID, "%s: the newest is its head", pr.Ref())

		for _, c := range got {
			assert.Equal(t, pr.AuthorLogin, c.Login, "%s: its author pushed every commit", pr.Ref())
		}
	}

	watches, err := samples.FetchWatches(ctx, tok, []github.WatchSearch{{Key: "a", Query: "is:pr"}, {Key: "b", Query: "is:issue"}})
	require.NoError(t, err)
	assert.Equal(t, 1, watches.Requests)
	assert.Equal(t, map[string]github.WatchResult{"a": {Items: []github.WatchItem{}}, "b": {Items: []github.WatchItem{}}},
		watches.Results, "a routine's search finds nothing beyond the inbox")

	picture, err := samples.FetchAvatar(ctx, in.Viewer.AvatarURL)
	require.NoError(t, err)

	drawn, err := devtools.SamplePictures{}.FetchAvatar(ctx, in.Viewer.AvatarURL)
	require.NoError(t, err)
	assert.Equal(t, drawn, picture, "the account's picture is drawn as every other")
}

func TestTheSampleInboxRefusesEveryEdit(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart()))
	ref := fetchSampleInbox(t, samples).ReviewRequested.Items[0].Ref()
	ctx, tok := t.Context(), sampleTok(t)

	unassigned, err := samples.RemoveAssignee(ctx, tok, ref, sampleViewer)
	assertSampleEdit(t, err)
	assert.Nil(t, unassigned)

	unrequested, err := samples.RemoveReviewRequest(ctx, tok, ref, sampleViewer)
	assertSampleEdit(t, err)
	assert.Nil(t, unrequested)

	comment, err := samples.AddComment(ctx, tok, ref, "Any news on this one?")
	assertSampleEdit(t, err)
	assert.Nil(t, comment)
}

// assertSampleEdit checks that err is the sample inbox refusing an edit, in words for the
// user.
func assertSampleEdit(t *testing.T, err error) {
	t.Helper()

	require.ErrorIs(t, err, devtools.ErrSampleEdit)
	assert.Equal(t, "Sample mode sends nothing to GitHub, so nothing was changed there.", uierr.Message(err))
}

func TestSampleTokensLendOneToken(t *testing.T) {
	t.Parallel()

	tokens := devtools.SampleTokens{}

	first, err := tokens.Token(t.Context())
	require.NoError(t, err)
	assert.False(t, first.IsZero())

	tokens.Forget(first)

	again, err := tokens.Token(t.Context())
	require.NoError(t, err)
	assert.True(t, first.Same(again), "the same token, after it was given back too")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = tokens.Token(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestTheSampleInboxStopsWithItsContext(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, 3, testutil.NewClock(inboxStart()))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	tok := sampleTok(t)
	ref := item.Ref{Repo: repo.Name{Owner: "acme-org", Repo: "example-repo"}, Number: 1, Kind: item.KindPR}

	for name, read := range map[string]func() error{
		"inbox":   func() error { _, err := samples.FetchInbox(ctx, tok); return err },
		"details": func() error { _, err := samples.FetchDetails(ctx, tok, nil, github.DetailOptions{}); return err },
		"item":    func() error { _, err := samples.FetchItem(ctx, tok, "x", github.DetailOptions{}); return err },
		"items":   func() error { _, err := samples.FetchItems(ctx, tok, nil, github.DetailOptions{}); return err },
		"head":    func() error { _, err := samples.FetchPullHead(ctx, tok, ref); return err },
		"files":   func() error { _, err := samples.FetchChangedFiles(ctx, tok, ref, ""); return err },
		"limits":  func() error { _, err := samples.FetchRateLimits(ctx, tok); return err },
		"avatar":  func() error { _, err := samples.FetchAvatar(ctx, "x"); return err },
		"commits": func() error { _, err := samples.FetchCommitAuthors(ctx, tok, nil); return err },
		"watches": func() error { _, err := samples.FetchWatches(ctx, tok, nil); return err },
		"checks":  func() error { _, err := samples.FetchChecks(ctx, tok, nil); return err },
		"viewer":  func() error { _, err := samples.FetchViewer(ctx, tok); return err },
	} {
		require.ErrorIs(t, read(), context.Canceled, name)
	}
}

func TestTheSampleInboxIsSafeForConcurrentUse(t *testing.T) {
	t.Parallel()

	samples := newSamples(t, devtools.MaxInboxSamples, testutil.NewClock(inboxStart()))
	want := fetchSampleInbox(t, samples)
	ids := nodeIDsOf(listedItems(want))
	wantDetails := fetchSampleDetails(t, samples, ids, github.DetailOptions{Projects: true})
	tok := sampleTok(t)

	var wg sync.WaitGroup

	errs := make([]error, 8)

	for i := range errs {
		wg.Go(func() {
			// What a caller does with an answer is its own business.
			errs[i] = scribbleOver(t.Context(), samples, tok, ids)
		})
	}

	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}

	assert.Equal(t, want, fetchSampleInbox(t, samples), "no answer shares anything with the samples")
	assert.Equal(t, wantDetails, fetchSampleDetails(t, samples, ids, github.DetailOptions{Projects: true}))
}

// scribbleOver reads the inbox and the details of ids from samples, and changes everything
// in the answers it can reach.
func scribbleOver(ctx context.Context, samples *devtools.InboxSamples, tok github.Token, ids []string) error {
	in, err := samples.FetchInbox(ctx, tok)
	if err != nil {
		return err
	}

	details, err := samples.FetchDetails(ctx, tok, ids, github.DetailOptions{Projects: true})
	if err != nil {
		return err
	}

	for _, list := range []*github.SearchResult{&in.ReviewRequested, &in.Authored, &in.Assigned} {
		for i := range list.Items {
			list.Items[i].Title = "scribbled"
		}

		list.Items = list.Items[:0]
	}

	for _, d := range details.Items {
		scribbleDetails(d)
	}

	return nil
}

// scribbleDetails changes everything in d it can reach.
func scribbleDetails(d github.ItemDetails) {
	for _, words := range [][]string{d.Assignees, d.ReviewRequests.Users, d.ReviewRequests.Teams, d.ApprovingBots} {
		for i := range words {
			words[i] = "scribbled"
		}
	}

	for i := range d.Labels {
		d.Labels[i].Name = "scribbled"
	}

	for i := range d.Projects {
		d.Projects[i].Status = "scribbled"
		clear(d.Projects[i].Fields)
	}

	if d.Issue.Milestone != nil {
		d.Issue.Milestone.Title = "scribbled"
	}
}
