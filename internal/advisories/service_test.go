package advisories

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var errOffline = errors.New("the fake is offline")

func TestOpenAsksGitHubNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	a, err := h.svc.Open(t.Context(), testFork)
	require.NoError(t, err)
	assert.Equal(t, Advisory{
		Fork: testFork, Repo: testRepo, GHSA: testGHSA, URL: "https://github.com/" + testRepo + "/security/advisories/" + testGHSA,
		Packages: []Package{}, Suggested: []Package{}, Comments: []Comment{}, Pulls: []Pull{}, Steps: []Step{}, Offers: []Offer{}, Stale: true,
	}, a, "never read: only where it is")

	h.read(t)
	asked := h.github.calls.Len()

	a, err = h.svc.Open(t.Context(), testFork)
	require.NoError(t, err)
	assert.True(t, a.Known)
	assert.Equal(t, "A short read panics", a.Summary)
	assert.Equal(t, StepAccept, a.Next)
	assert.Equal(t, asked, h.github.calls.Len(), "from what was read")

	for _, fork := range []string{testRepo, "not a name", ""} {
		_, err = h.svc.Open(t.Context(), fork)
		require.Error(t, err, fork)
	}
}

func TestRefreshReadsOnceInAWhileAndAnUnchangedAdvisoryIsFree(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	for range 3 {
		_, err := h.svc.Refresh(t.Context(), testFork)
		require.NoError(t, err)
	}

	assert.Equal(t, 1, h.github.calls.Count(callAdvisory+" "+testGHSA+" of "+testRepo), "asked of the public repository, once")
	assert.Zero(t, h.github.calls.Count(callReleases), "no release matters before the fix merged")

	for _, p := range h.github.purposes {
		assert.Equal(t, github.PurposeAdvisories, p)
	}

	h.clock.Advance(refreshAfter)

	a, err := h.svc.Refresh(t.Context(), testFork)
	require.NoError(t, err)
	assert.Equal(t, 2, h.github.calls.Count(callAdvisory+" "+testGHSA+" of "+testRepo))
	assert.Equal(t, "A short read panics", a.Summary, "a 304 keeps what was read")
	assert.False(t, a.Stale)
}

func TestAnAdvisoryGitHubDoesntConfirmOnlyLinks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		set  func(*fakeGitHub)
		says string
	}{
		{
			name: "hidden", set: func(g *fakeGitHub) { g.advisoryErr = github.ErrAdvisoryHidden },
			says: "GitHub doesn't show you GHSA-2c3f-4g5h-6j7m of acme-org/example-repo. It takes an admin or a security " +
				"manager of the repository, or someone the advisory names.",
		},
		{
			name: "for want of a scope",
			set: func(g *fakeGitHub) {
				g.advisoryErr = errors.Join(github.ErrAdvisoryHidden, &github.ScopeError{Err: errOffline})
			},
			says: "Your GitHub sign-in can't read security advisories. Run gh auth refresh -s repo in a terminal, then read it again.",
		},
		{
			name: "another fork", set: func(g *fakeGitHub) { g.advisory.Fork = repo.Name{Owner: "acme-org", Repo: "other"} },
			says: "GitHub doesn't name " + testFork + " as the private fork of GHSA-2c3f-4g5h-6j7m of acme-org/example-repo.",
		},
		{
			name: "no fork, while it is open", set: func(g *fakeGitHub) { g.advisory.Fork = repo.Name{} },
			says: "GitHub doesn't name " + testFork + " as the private fork of GHSA-2c3f-4g5h-6j7m of acme-org/example-repo.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			tt.set(h.github)

			a := h.read(t)
			assert.False(t, a.Known)
			assert.Equal(t, tt.says, a.Problem)
			assert.NotEmpty(t, a.URL)
			assert.Empty(t, a.Steps)
			assert.Empty(t, a.Offers)
			assert.Empty(t, a.Summary)
			assert.Equal(t, 1, h.github.calls.Len(), "nothing more is asked")

			_, err := h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionAccept})
			require.ErrorIs(t, err, ErrNotOffered)
			assert.Equal(t, tt.says, uierr.Message(err))
			assert.Zero(t, h.github.calls.Count(callAccept))
		})
	}
}

func TestAFailedReadKeepsWhatWasRead(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.read(t)
	h.github.advisoryErr = errOffline

	_, err := h.svc.ReadAgain(t.Context(), testFork)
	require.ErrorIs(t, err, errOffline)

	a, err := h.svc.Open(t.Context(), testFork)
	require.NoError(t, err)
	assert.True(t, a.Known)
}

func TestAcceptTurnsTheReportIntoADraft(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	a := h.read(t)

	res, err := h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionAccept, UpdatedAt: a.UpdatedAt})
	require.NoError(t, err)
	assert.Equal(t, "Accepted GHSA-2c3f-4g5h-6j7m of acme-org/example-repo as a draft", res.Message)
	assert.Equal(t, StateDraft, res.Advisory.State)
	assert.Equal(t, StepReview, res.Advisory.Next)
	assert.Equal(t, 1, h.github.calls.Count(callAccept))
	assert.Equal(t, []event.Event{event.AdvisoriesUpdated{}}, h.events.All())

	_, err = h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionAccept, UpdatedAt: res.Advisory.UpdatedAt})
	require.ErrorIs(t, err, ErrNotOffered)
	assert.Equal(t, reasonAccepted, uierr.Message(err))
	assert.Equal(t, 1, h.github.calls.Count(callAccept), "accepted once")
}

func TestAcceptStopsWhenTheReportChanged(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	a := h.read(t)
	h.github.advisory.UpdatedAt, h.github.advisory.ETag = testNow, `"a9"`

	_, err := h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionAccept, UpdatedAt: a.UpdatedAt})
	require.ErrorIs(t, err, ErrChanged)
	assert.Equal(t, "GHSA-2c3f-4g5h-6j7m of acme-org/example-repo changed since you opened it. Look again, then try once more.",
		uierr.Message(err))
	assert.Zero(t, h.github.calls.Count(callAccept))
}

func TestAcceptRefusedLeavesTheReport(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	a := h.read(t)
	req := ActRequest{Fork: testFork, Action: ActionAccept, UpdatedAt: a.UpdatedAt}

	h.github.writeErr = errOffline
	_, err := h.svc.Act(t.Context(), req)
	require.ErrorIs(t, err, errOffline)

	h.account.err = errOffline
	_, err = h.svc.Act(t.Context(), req)
	require.ErrorIs(t, err, errOffline, "another account's token is never used")

	h.account.err = nil
	assert.Equal(t, StateTriage, h.read(t).State)
	assert.Empty(t, h.events.All())
}

func TestCommentPostsTheTextOnce(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.read(t)

	_, err := h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionComment, Body: " \n"})
	require.ErrorIs(t, err, ErrNotOffered)

	res, err := h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionComment, Body: "Fixed in the private fork"})
	require.NoError(t, err)
	assert.Equal(t, []string{"Fixed in the private fork"}, h.github.posted)
	require.Len(t, res.Advisory.Comments, 1)
	assert.Equal(t, "octo-user", res.Advisory.Comments[0].Author)

	assert.Len(t, h.read(t).Comments, 1, "the next read lists it once")

	h.github.advisory.State, h.github.advisory.ETag = github.AdvisoryPublished, `"a3"`

	_, err = h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionComment, Body: "Too late"})
	require.ErrorIs(t, err, ErrNotOffered, "decided again on a fresh read")
	assert.Len(t, h.github.posted, 1)
}

func TestAMergedFixWaitsForItsRelease(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.github.advisory.State = github.AdvisoryDraft
	h.merge()
	h.github.release = &github.LatestRelease{Tag: "v1.2.0", URL: "r0", PublishedAt: testNow.Add(-48 * time.Hour)}

	a := h.read(t)
	assert.Equal(t, StepRelease, a.Next)
	assert.Empty(t, a.Release.Tag, "a release from before the merge doesn't have the fix")

	list, err := h.svc.Unfinished(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Unfinished{{
		Fork: testFork, Repo: testRepo, GHSA: testGHSA, Next: StepRelease, Says: "needs a release",
		MergedAt: "2026-12-28T08:00:00Z",
	}}, list)

	h.github.release = &github.LatestRelease{Tag: "v1.2.1", URL: "r1", PublishedAt: testNow}

	a = h.read(t)
	assert.Equal(t, Release{Tag: "v1.2.1", URL: "r1", At: "2026-12-28T09:00:00Z"}, a.Release)
	assert.Equal(t, StepVersions, a.Next)

	asked := h.github.calls.Count(callReleases)
	h.read(t)
	assert.Equal(t, asked, h.github.calls.Count(callReleases), "a release once known isn't asked for again")

	// Published, its fork deleted: it is over, and leaves the list.
	h.github.advisory.State, h.github.advisory.Fork, h.github.advisory.ETag = github.AdvisoryPublished, repo.Name{}, `"a5"`
	h.github.pullsErr = github.ErrAdvisoryHidden

	a = h.read(t)
	assert.True(t, a.Known)
	assert.Equal(t, StepNone, a.Next)
	assert.Len(t, a.Pulls, 1, "what the deleted fork held stays")

	list, err = h.svc.Unfinished(t.Context())
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestAFixIsNotMergedWhileAnotherPullRequestIsOpen(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.merge()
	h.github.pulls = append(h.github.pulls, github.ForkPull{Number: 2, Open: true})

	assert.NotContains(t, done(Plan{Steps: h.read(t).Steps}), StepMerge)
}

func TestRecordMergedKeepsOnlyAdvisoryForks(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	fork, err := repo.Parse(testFork)
	require.NoError(t, err)

	RecordMerged(t.Context(), h.svc, map[repo.Name]time.Time{{Owner: "acme-org", Repo: "example-repo"}: testNow})
	assert.Empty(t, h.events.All())

	RecordMerged(t.Context(), h.svc, map[repo.Name]time.Time{fork: testNow.Add(-time.Hour)})
	assert.Equal(t, []event.Event{event.AdvisoriesUpdated{}}, h.events.All())
	assert.Zero(t, h.github.calls.Len(), "GitHub is asked nothing")

	list, err := h.svc.Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1, "listed though it was never read")
	assert.Equal(t, "needs a release", list[0].Says)

	RecordMerged(t.Context(), h.svc, map[repo.Name]time.Time{fork: {}})

	list, err = h.svc.Unfinished(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "2026-12-28T08:00:00Z", list[0].MergedAt, "the first time stands")
}

func TestKeptAdvisoriesArePruned(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.read(t)

	unfinished := repo.Name{Owner: "acme-org", Repo: "other-ghsa-8p9q-r2v3-w4x5"}
	RecordMerged(t.Context(), h.svc, map[repo.Name]time.Time{unfinished: testNow})

	h.clock.Advance(unusedFor + time.Hour)
	require.NoError(t, h.svc.store.save(t.Context(), kept{fork: repo.Name{Owner: "acme-org", Repo: "third-ghsa-m7j6-h5g4-f3c2"}},
		h.svc.now()))

	k, err := h.svc.store.load(t.Context(), repo.Name{Owner: "acme-org", Repo: "example-repo-ghsa-2c3f-4g5h-6j7m"})
	require.NoError(t, err)
	assert.Zero(t, k.fetchedAt, "one nobody looked at goes")

	list, err := h.svc.Unfinished(t.Context())
	require.NoError(t, err)
	assert.Len(t, list, 1, "one that still needs finishing stays")
}

func TestStandingOfSaysWhatIsLeftOfThePrivateFork(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	fork, err := repo.Parse(testFork)
	require.NoError(t, err)

	st, err := StandingOf(t.Context(), h.svc, fork, false)
	require.NoError(t, err)
	assert.Equal(t, Standing{Merged: []string{}}, st)
	assert.False(t, st.Over(), "one never read isn't over")
	assert.Zero(t, h.github.calls.Len())

	h.merge()
	h.github.pulls[0].Head = "abc"
	h.github.pulls = append(h.github.pulls, github.ForkPull{Number: 2, Head: "def"})
	h.read(t)

	// Published, its fork deleted: the heads that merged are still known.
	h.github.advisory.State, h.github.advisory.Fork, h.github.advisory.ETag = github.AdvisoryPublished, repo.Name{}, `"p1"`
	h.github.pullsErr = github.ErrAdvisoryHidden
	h.clock.Advance(refreshAfter)

	st, err = StandingOf(t.Context(), h.svc, fork, true)
	require.NoError(t, err)
	assert.Equal(t, Standing{State: StatePublished, Known: true, Merged: []string{"abc"}}, st)
	assert.True(t, st.Over())

	_, err = StandingOf(t.Context(), h.svc, repo.Name{Owner: "acme-org", Repo: "example-repo"}, false)
	require.ErrorIs(t, err, ErrNotFork)
}
