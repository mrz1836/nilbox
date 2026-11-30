package inbox

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
)

// fromBranch is the user's open pull request number in repoName, opened from branch.
func fromBranch(repoName string, number int, branch string) github.Item {
	it := githubItem(repoName, number, "OWNER", true, false)
	it.HeadRef, it.State = branch, github.StateOpen

	return it
}

// branchLink is pull request number of example-repo as an issue's card links it from the
// issue's worktree branch.
func branchLink(number int, trusted bool) ClosingPull {
	return ClosingPull{
		Repo: "acme-org/example-repo", Number: number, Title: fmt.Sprintf("Item %d", number),
		URL: fmt.Sprintf("https://github.com/acme-org/example-repo/pull/%d", number), Trusted: trusted, LinkedBy: ClosingLinkBranch,
	}
}

// branchHarness refreshes an inbox of the user's pull request #20, opened from issue #6's
// worktree branch, and the issues #6 and #7 assigned to the user, with their details read.
// It returns the harness and each item's ID by number.
func branchHarness(t *testing.T) (*harness, map[int]int64) {
	t.Helper()

	h := newHarness(t)
	h.client.inbox = fetched(nil,
		[]github.Item{fromBranch(exampleRepo, 20, "worktree-issue-6")},
		[]github.Item{issue(exampleRepo, 6, "OWNER"), issue(exampleRepo, 7, "OWNER")},
	)
	h.client.details = map[string]github.ItemDetails{nodeID(6): {}, nodeID(7): {}}

	snap := h.refresh(t)

	return h, map[int]int64{
		20: itemByNumber(t, snap.Yours, 20).ID, 6: itemByNumber(t, snap.Yours, 6).ID, 7: itemByNumber(t, snap.Yours, 7).ID,
	}
}

func TestAPullFromAnIssuesWorktreeBranchLinksTheIssue(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	stranger := fromBranch(exampleRepo, 22, "worktree-issue-6")
	stranger.AuthorLogin, stranger.AuthorAssociation, stranger.IsCrossRepository = "stranger", "NONE", true

	closed := fromBranch(exampleRepo, 23, "worktree-issue-7")
	closed.State = github.StateClosed

	unsaid := fromBranch(exampleRepo, 24, "worktree-issue-7")
	unsaid.State = ""

	h.client.inbox = fetched(
		[]github.Item{stranger},
		[]github.Item{
			fromBranch(exampleRepo, 20, "worktree-issue-6"),
			fromBranch(exampleRepo, 21, "Worktree-Issue-7"),
			fromBranch("other-repo", 25, "worktree-issue-7"),
			fromBranch(exampleRepo, 26, "worktree-issue-7-2"),
			fromBranch(exampleRepo, 27, "worktree-pr-7"),
			closed, unsaid,
		},
		[]github.Item{issue(exampleRepo, 6, "OWNER"), issue(exampleRepo, 7, "OWNER"), issue(exampleRepo, 8, "OWNER")},
	)
	h.client.details = map[string]github.ItemDetails{nodeID(6): {}, nodeID(7): {}}

	snap := h.refresh(t)

	assert.Equal(t, []ClosingPull{branchLink(20, true), branchLink(22, false)},
		itemByNumber(t, snap.Yours, 6).Details.ClosingPulls,
		"both pull requests on #6's worktree branch link it, by number, and a stranger's from a fork isn't trusted")

	assert.Empty(t, itemByNumber(t, snap.Yours, 7).Details.ClosingPulls,
		"no branch names #7 exactly in its own repository, but those of a pull request closed unmerged or of no state said")

	assert.Nil(t, itemByNumber(t, snap.Yours, 8).Details, "an issue whose details no read brought links nothing")

	for _, it := range snap.Yours.Items {
		if it.Kind == item.KindPR && it.Details != nil {
			assert.Empty(t, it.Details.ClosingPulls, "a pull request's card finds its issues in theirs")
		}
	}
}

func TestGitHubsLinkWinsOverTheBranchs(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.client.inbox = fetched(nil,
		[]github.Item{fromBranch(exampleRepo, 20, "worktree-issue-6")},
		[]github.Item{issue(exampleRepo, 6, "OWNER")},
	)

	linked := closingPR("Acme-Org/Example-Repo", 20)
	linked.Title = "Item 20"
	h.client.details = map[string]github.ItemDetails{nodeID(6): {ClosingPulls: []github.ClosingPull{linked}}}

	pulls := itemByNumber(t, h.refresh(t).Yours, 6).Details.ClosingPulls

	require.Len(t, pulls, 1, "the pull request GitHub links is linked once")
	assert.Equal(t, ClosingLinkGitHub, pulls[0].LinkedBy)
}

func TestAMergedPullOutOfTheListsStillLinksItsIssue(t *testing.T) {
	t.Parallel()

	h, ids := branchHarness(t)

	// #20 merged into a branch other than the default, and left the lists; GitHub keeps #6
	// open.
	h.exec(t, `UPDATE items SET state = 'MERGED', reason_authored = 0 WHERE id = ?`, ids[20])

	snap, err := h.svc.Snapshot(t.Context())
	require.NoError(t, err)

	merged := branchLink(20, true)
	merged.Merged = true

	assert.Equal(t, []ClosingPull{merged}, itemByNumber(t, snap.Yours, 6).Details.ClosingPulls)
	assert.False(t, slices.ContainsFunc(snap.Yours.Items, func(it Item) bool { return it.Number == 20 }))
}

func TestAMergeOfABranchPullAsksGitHubNothingOfItsIssue(t *testing.T) {
	t.Parallel()

	h, _ := branchHarness(t)
	f := NewMergeFollower(h.svc, h.logs.Logger())

	h.svc.noteMerged(nodeID(20), 1, item.Ref{Repo: repo.Name{Owner: acmeOrg, Repo: exampleRepo}, Number: 20}, "development")
	assert.Empty(t, closingNumbers(t, h), "GitHub closes nothing when a pull request on the issue's branch merges")

	h.clock.Advance(closeSettle)
	f.pass(t.Context())

	for _, ids := range h.client.itemsIDs {
		assert.NotContains(t, ids, nodeID(6), "the issue is never read for the merge")
	}

	assert.False(t, f.closesOwed(), "the follow is over at once")
}

func TestTheWatchingListLinksABranchPullToo(t *testing.T) {
	t.Parallel()

	h, ids := branchHarness(t)

	items, err := h.svc.ItemsByID(t.Context(), []int64{ids[6], ids[7]})
	require.NoError(t, err)
	require.Len(t, items, 2)

	byNumber := map[int]Item{}
	for _, it := range items {
		byNumber[it.Number] = it
	}

	assert.Equal(t, []ClosingPull{branchLink(20, true)}, byNumber[6].Details.ClosingPulls)
	assert.Empty(t, byNumber[7].Details.ClosingPulls)
}
