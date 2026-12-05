package review

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// readyText is the composer's text as a draft is marked ready, which it posts as a comment
// first.
const readyText = "Ready for a look: the cache moved to the store package."

// ownDraft is the user's own draft, #7, in a merge state GitHub would merge it in once
// ready.
func ownDraft(t *testing.T) *harness {
	t.Helper()

	h := newHarness(t)
	h.inbox.pull.AuthorLogin, h.inbox.pull.ReviewRequested, h.inbox.pull.IsDraft = octoUser, false, true
	h.github.review = pullReview(headA, github.MergeStateClean)
	h.github.review.ViewerDidAuthor = true
	h.refreshed(t)

	return h
}

func TestDecideOffersToChangeTheDraft(t *testing.T) {
	t.Parallel()

	// The user's own draft: Ready for review is the button, first in the menu, and nothing
	// merges it.
	f := facts(github.MergeStateClean)
	f.Mine, f.Draft = true, true

	p := Decide(f, Prefs{Method: PrefRepo})
	assert.Equal(t, ActionMarkReady, p.Primary)
	assert.Equal(t, ActionMarkReady, p.Offers[0].Action, "first in the menu")

	ready, ok := p.offer(ActionMarkReady)
	require.True(t, ok)
	assert.Equal(t, "Ready for review", ready.Label)
	assert.True(t, ready.Enabled)
	assert.True(t, ready.CommentsFirst, "the user's words, if any, go first as a comment")
	assert.False(t, ready.Reviews)
	assert.False(t, slices.ContainsFunc(p.Offers, func(o Offer) bool { return o.Action.merges() }), "a draft offers no merge")

	_, ok = p.offer(ActionConvertToDraft)
	assert.False(t, ok, "it is a draft already")

	// Marked ready: Convert to draft, in the menu, never the button.
	f.Draft = false
	p = Decide(f, Prefs{Method: PrefRepo})

	back, ok := p.offer(ActionConvertToDraft)
	require.True(t, ok)
	assert.Equal(t, "Convert to draft", back.Label)
	assert.True(t, back.Enabled)
	assert.True(t, back.CommentsFirst)
	assert.NotEqual(t, ActionConvertToDraft, p.Primary)

	_, ok = p.offer(ActionMarkReady)
	assert.False(t, ok)

	// Held back until the sheet read it from GitHub.
	f.MergeState = ""
	back, _ = Decide(f, Prefs{Method: PrefRepo}).offer(ActionConvertToDraft)
	assert.False(t, back.Enabled)
	assert.Equal(t, "Wait for it to load from GitHub.", back.Reason)

	// Someone with write access may change another's; nobody else may.
	g := facts(github.MergeStateClean)
	g.Draft = true

	ready, ok = Decide(g, Prefs{Method: PrefRepo}).offer(ActionMarkReady)
	require.True(t, ok, "a maintainer may mark another's draft ready")
	assert.True(t, ready.Enabled)
	assert.NotEqual(t, ActionMarkReady, Decide(g, Prefs{Method: PrefRepo}).Primary, "only the author's own is the button")

	g.CanWrite = false

	for _, draft := range []bool{true, false} {
		g.Draft = draft
		p = Decide(g, Prefs{Method: PrefRepo})

		_, readies := p.offer(ActionMarkReady)
		_, drafts := p.offer(ActionConvertToDraft)
		assert.False(t, readies || drafts, "neither, without write access, a draft or not: %v", draft)
	}
}

func TestMarkingADraftReadyChangesItAndTellsTheInbox(t *testing.T) {
	t.Parallel()

	h := ownDraft(t)

	r, err := h.svc.Open(t.Context(), pullID)
	require.NoError(t, err)
	assert.Equal(t, ActionMarkReady, r.Primary, "the button of the user's own draft")

	res := h.act(t, ActRequest{Action: ActionMarkReady})
	assert.Equal(t, OutcomeMarkedReady, res.Outcome)
	assert.Equal(t, "Marked acme-org/example-repo#7 ready for review", res.Message)
	assert.Equal(t, []string{"Marked ready for review"}, res.Steps)
	assert.False(t, res.Commented)
	assert.False(t, res.LeftInbox, "it is still open")
	assert.Equal(t, []string{callState, callReady}, h.github.requests(), "the head first, then the change")
	assert.Empty(t, h.github.sent, "no comment")
	assert.Equal(t, []string{"Checking nothing was pushed since you opened it", "Marking it ready for review"},
		h.steps(t)[1:], "after the account's check")
	assert.Equal(t, Acted{DraftChanged: true, UpdatedAt: draftAt}, h.inbox.acted[0],
		"the inbox records it ready, and its activity at GitHub's time of the change")
}

func TestMarkingADraftReadyPostsYourWordsFirst(t *testing.T) {
	t.Parallel()

	h := ownDraft(t)

	res := h.act(t, ActRequest{Action: ActionMarkReady, Body: readyText})
	assert.Equal(t, []string{callState, callSubmit, callReady}, h.github.requests(), "the head, one comment, then the change")
	require.Len(t, h.github.sent, 1)
	assert.Equal(t, github.ReviewInput{Event: github.ReviewComment, Body: readyText, CommitID: headA}, h.github.sent[0])
	assert.Equal(t, OutcomeMarkedReady, res.Outcome)
	assert.Equal(t, "Marked acme-org/example-repo#7 ready for review with your comment", res.Message)
	assert.True(t, res.Commented)
	assert.Equal(t, Acted{
		Reviewed: true, ReviewedAt: testNow, ReviewEvent: github.ReviewComment, DraftChanged: true, UpdatedAt: draftAt,
	}, h.inbox.acted[0], "its activity is the later of the comment and the change")
}

func TestConvertingToADraftChangesItBack(t *testing.T) {
	t.Parallel()

	h := ownHarness(t, github.MergeStateClean)

	r, err := h.svc.Open(t.Context(), pullID)
	require.NoError(t, err)
	assert.NotEqual(t, ActionConvertToDraft, r.Primary, "never the button")

	res := h.act(t, ActRequest{Action: ActionConvertToDraft})
	assert.Equal(t, OutcomeConvertedToDraft, res.Outcome)
	assert.Equal(t, "Converted acme-org/example-repo#7 to a draft", res.Message)
	assert.Equal(t, []string{callState, callDraft}, h.github.requests())
	assert.Equal(t, Acted{DraftChanged: true, Draft: true, UpdatedAt: draftAt}, h.inbox.acted[0],
		"the inbox records it a draft")
}

func TestAChangeOfTheDraftThatFailsAfterTheCommentSaysBoth(t *testing.T) {
	t.Parallel()

	h := ownDraft(t)
	h.github.draftErr = uierr.New("GitHub didn't mark acme-org/example-repo#7 ready for review: Pull request is closed", errGateShut)

	res, err := h.svc.Act(t.Context(), ActRequest{ItemID: pullID, Action: ActionMarkReady, Head: headA, Body: readyText})
	require.NoError(t, err, "the comment is on GitHub, so the sheet hears a result")
	assert.Equal(t, OutcomeCommentedNotChanged, res.Outcome)
	assert.Equal(t, "Commented on acme-org/example-repo#7, but it wasn't marked ready: "+
		"GitHub didn't mark acme-org/example-repo#7 ready for review: Pull request is closed", res.Message)
	assert.True(t, res.Commented)
	assert.Equal(t, Acted{Reviewed: true, ReviewedAt: testNow, ReviewEvent: github.ReviewComment, UpdatedAt: testNow},
		h.inbox.acted[0], "the draft as it was, its activity the comment's")

	// Without words, the failure is the action's error, with nothing to record.
	h = ownDraft(t)
	h.github.draftErr = errGateShut

	_, err = h.svc.Act(t.Context(), ActRequest{ItemID: pullID, Action: ActionMarkReady, Head: headA})
	require.ErrorIs(t, err, errGateShut)
}
