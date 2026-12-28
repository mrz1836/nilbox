package review

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
)

// advisoryPull is storedPull on a security advisory's private fork, where GitHub gives it
// the number 1, as it does the first in every repository.
func advisoryPull() StoredPull {
	p := storedPull()
	p.Name, p.Number = "example-repo-ghsa-2c3f-4g5h-6j7m", 1
	p.URL = "https://github.com/acme-org/example-repo-ghsa-2c3f-4g5h-6j7m/pull/1"

	return p
}

// merging are the actions that merge a pull request, or say when to.
func merging() []Action {
	return []Action{
		ActionApproveMerge, ActionApproveAutoMerge, ActionMerge, ActionAutoMerge, ActionApproveMergeBypass, ActionMergeBypass,
	}
}

func TestAnAdvisoryForksPullRequestOffersNoMerge(t *testing.T) {
	t.Parallel()

	for _, status := range []string{
		github.MergeStateClean, github.MergeStateHasHooks, github.MergeStateUnstable, github.MergeStateBlocked,
		github.MergeStateBehind, github.MergeStateDirty, github.MergeStateUnknown,
	} {
		for _, mine := range []bool{false, true} {
			f := facts(status)
			f.Advisory, f.Mine, f.CanBypass, f.CanUpdateBranch = true, mine, true, true
			f.ReviewRequired = true

			p := Decide(f, Prefs{Method: PrefRepo, BypassOwn: true})

			for _, action := range merging() {
				if o, ok := p.offer(action); ok {
					assert.False(t, o.Enabled, "%s: %s", status, action)
				}
			}

			merge, ok := p.offer(ActionMerge)
			require.True(t, ok, "the merge says where it is instead")
			assert.Equal(t, "GitHub merges this only from its security advisory's page.", merge.Reason)

			_, ok = p.offer(ActionUpdateBranch)
			assert.False(t, ok, "%s: nothing updates its branch", status)

			assert.NotContains(t, merging(), p.Primary, status)
			assert.False(t, ownAwaitsApproval(f, p.Offers), "no routine merges it past the rules")
		}
	}
}

func TestAnAdvisoryForksPullRequestIsApproved(t *testing.T) {
	t.Parallel()

	f := facts(github.MergeStateBlocked)
	f.Advisory, f.ReviewRequired = true, true

	p := Decide(f, Prefs{Method: PrefRepo})
	assert.Equal(t, ActionApprove, p.Primary, "the button approves, and merges nothing")
	assert.Equal(t, Readiness{
		State: ReadyBlocked, Sentence: "An approval · then it merges from its security advisory", Needs: []string{"an approval"},
	}, p.Readiness)

	f.ReviewRequired, f.ApprovedAtHead = false, true

	p = Decide(f, Prefs{Method: PrefRepo})
	assert.Equal(t, Readiness{
		State: ReadyMerge, Sentence: "Ready to merge from its security advisory", Needs: []string{},
	}, p.Readiness, "BLOCKED by the public repository's rules, which the advisory's merge doesn't wait on")

	f.MergeState = github.MergeStateDirty
	assert.Equal(t, "Conflicts with main", Decide(f, Prefs{}).Readiness.Sentence)

	for _, status := range []string{"", github.MergeStateUnknown} {
		f.MergeState = status
		assert.Equal(t, ReadyUnknown, Decide(f, Prefs{}).Readiness.State, "not read, or not worked out, yet")
	}

	f.Draft = true
	assert.Equal(t, ReadyDraft, Decide(f, Prefs{}).Readiness.State)
}

func TestTheSheetComparesNothingOnAnAdvisorysFork(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.inbox.pull = advisoryPull()
	h.github.review.MergeState = github.MergeStateBlocked

	r := h.refreshed(t)
	assert.Equal(t, []string{""}, h.github.compared,
		"its base is the public repository's, where refs/pull/1/head is another pull request's")
	assert.False(t, r.Behind)
	assert.Equal(t, &AdvisoryFork{
		GHSA: "GHSA-2c3f-4g5h-6j7m", Repo: "acme-org/example-repo",
		URL: "https://github.com/acme-org/example-repo/security/advisories/GHSA-2c3f-4g5h-6j7m",
	}, r.Advisory)
	assert.Equal(t, ActionApprove, r.Primary)

	_, err := h.svc.Act(t.Context(), ActRequest{ItemID: pullID, Head: headA, Action: ActionMerge, Accept: true})
	require.ErrorIs(t, err, ErrNotOffered)
	assert.Empty(t, h.github.merges, "GitHub is sent no merge")
}

func TestAWrongCountAnOlderBuildCachedIsNotShown(t *testing.T) {
	t.Parallel()

	c := &cached{head: headA, context: pullContext{Head: headA, State: github.StateOpen, BehindBy: 267, MergeState: github.MergeStateBlocked}}

	r := build(advisoryPull(), c, nil, Prefs{Method: PrefRepo})
	assert.False(t, r.Behind)
	assert.Zero(t, r.BehindBy)

	other := build(storedPull(), c, nil, Prefs{Method: PrefRepo})
	assert.True(t, other.Behind, "any other pull request's count stands")
	assert.Nil(t, other.Advisory)
}
