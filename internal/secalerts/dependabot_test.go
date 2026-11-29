package secalerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

// netPackage is the package the Dependabot tests' alerts are on.
const netPackage = "golang.org/x/net"

func TestDependabotsPullRequestIsFollowedFromOpenToMergedToGone(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())

	var merged []MergedPull

	r.svc.onMerged = func(pulls []MergedPull) { merged = append(merged, pulls...) }

	key := "dependabot:" + netGHSA
	named := func(update string) gqlRepo {
		return listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", update))
	}

	// The alert's update names Dependabot's #2, open: nothing is stored yet, so nothing is
	// read by number.
	r.gh.setGQL(exampleRepo(), named(dependabotPull(2, "OPEN", "")))
	r.sweep(t)

	row := rowOf(t, r.cards(t), key, exampleRepo())
	assert.Equal(t, RowDependabotOpen, row.State, "Dependabot #2 is open")
	assert.False(t, row.State.Ticked(), "never ticked for a fix of its own")

	queries, _ := r.gh.sent()
	require.Len(t, queries, 1)
	assert.NotContains(t, queries[0], "pullRequest(number:", "no pull request known before the first read")

	// Still named and open: the read asks #2 by its number too, an object, no connection.
	r.gh.setGQL(exampleRepo(), withNumberedPulls(named(dependabotPull(2, "OPEN", "")), numberedPull(2, "OPEN", "", "PENDING")))
	r.sweep(t)

	queries, _ = r.gh.sent()
	require.Len(t, queries, 2)
	assert.Contains(t, queries[1], "p0: pullRequest(number: 2) {", "the open pull request the alert named, by number")
	assert.Equal(t, RowDependabotOpen, rowOf(t, r.cards(t), key, exampleRepo()).State)

	// The update names it no more, as once it merged and before GitHub closes the alert: the
	// read of #2 by its number says it merged.
	mergedAt := "2026-11-29T04:58:11Z"
	r.gh.setGQL(exampleRepo(), withNumberedPulls(named("null"), numberedPull(2, "MERGED", mergedAt, "SUCCESS")))
	r.sweep(t)

	row = rowOf(t, r.cards(t), key, exampleRepo())
	assert.Equal(t, RowWaiting, row.State, "#2 merged · waiting for GitHub, never to do again")
	require.NotNil(t, row.Context.Pull)
	assert.Equal(t, 2, row.Context.Pull.Number)
	assert.Equal(t, PullMerged, row.Context.Pull.State)
	assert.Equal(t, RelatedDependabot, row.Context.Pull.By)
	assert.Equal(t, mergedAt, row.Context.Pull.MergedAt)
	assert.False(t, row.State.Ticked(), "no Fix… inviting a duplicate fix")
	assert.Equal(t, &Pull{
		Number: 2, State: PullMerged, MergedAt: mergedAt, HeadRef: "dependabot/go_modules/golang.org/x/net-0.31.0",
		Checks: "SUCCESS",
	}, row.Alerts[0].DependabotPull, "the last pull request the alert named, kept")

	at, err := time.Parse(time.RFC3339, mergedAt)
	require.NoError(t, err)
	assert.Equal(t, []MergedPull{{Repo: exampleRepo(), Number: 2, At: at}}, merged,
		"its merge has the repository read again")

	rereads, err := r.svc.relatedMerges(t.Context(), merged)
	require.NoError(t, err)
	assert.Equal(t, []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}}, rereads,
		"read again 2 minutes on, as for a fix's merge")
	assert.Equal(t, []int64{2}, testutil.Column[int64](t, r.svc.db, `SELECT number FROM security_merges`),
		"recorded in security_merges")

	// A merged pull request is known for good: it is read by number no more.
	r.sweep(t)

	queries, _ = r.gh.sent()
	require.Len(t, queries, 4)
	assert.NotContains(t, queries[3], "pullRequest(number:")
	assert.Equal(t, RowWaiting, rowOf(t, r.cards(t), key, exampleRepo()).State, "still waiting for GitHub")

	// GitHub closes the alert: the card is gone.
	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.sweep(t)

	assert.Empty(t, r.cards(t).Open, "gone once GitHub closed the alert")
	assert.Equal(t, map[int64]string{1: stateClosed}, r.alertStates(t, exampleRepo(), KindDependabot))
}

func TestAPullRequestGitHubCantFindByNumberKeepsTheReadWhole(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	named := listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME",
		dependabotPull(2, "OPEN", "")))
	r.gh.setGQL(exampleRepo(), named)
	r.sweep(t)

	gone := withNumberedPulls(listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", "null")),
		"null")
	gone.errs = []map[string]any{gqlError("NOT_FOUND", "Could not resolve to a PullRequest with the number of 2.", "r0", "p0")}
	r.gh.setGQL(exampleRepo(), gone)
	r.sweep(t)

	assert.Equal(t, ReadListed, r.capOf(t, exampleRepo(), ListDependabot).read)
	assert.Empty(t, r.capOf(t, exampleRepo(), ListDependabot).problem, "the read is whole")

	row := rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowDependabotOpen, row.State, "the pull request kept as it was last known")
}

// fixAtWork is the fix's session in fixWorktree, on example-repo, at work when active.
func fixAtWork(active bool) AgentSession {
	return AgentSession{
		ID: "s-fix", Agent: "claude", Repo: exampleRepo(), Dir: fixWorktree, Active: active, CanFocus: true,
	}
}

func TestAFixWhoseSessionStopsWithNoPullRequestKnownHasItsRepositoryReadOnce(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: fixWorktree})
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", netPackage)))
	r.sweep(t)

	settled := func() []rereadRepo {
		t.Helper()

		due, err := r.svc.settledFixes(t.Context())
		require.NoError(t, err)

		return due
	}

	// A session that was idle when first looked at tells no change: nothing is read.
	r.live.set(fixAtWork(false))
	assert.Empty(t, settled(), "the first look can't tell a change")

	r.live.set(fixAtWork(true))
	assert.Empty(t, settled(), "at work: Fixing, nothing to read")
	assert.Equal(t, RowFixing, rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo()).State)

	// It goes idle with no pull request known: its repository is read once, at once.
	r.live.set(fixAtWork(false))

	due := settled()
	assert.Equal(t, []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}}, due)
	assert.Empty(t, settled(), "once per change, never in a loop")

	r.gh.setGQL(exampleRepo(), withFixPulls(listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", netPackage)),
		`{"nodes": [{"number": 215, "state": "OPEN", "mergedAt": null, "isCrossRepository": false,
			"statusCheckRollup": {"state": "PENDING"}, "reviewDecision": "REVIEW_REQUIRED"}]}`))

	still, err := r.svc.reread(t.Context(), due)
	require.NoError(t, err)
	assert.True(t, still[exampleRepo().Key()])

	queries, _ := r.gh.sent()
	require.Len(t, queries, 2, "one subset read, about a point")
	assert.Contains(t, queries[1], fixBranch)

	row := rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowFixOpen, row.State, "#215 is open, the session riding along")
	assert.Equal(t, 215, row.Context.Pull.Number)
	assert.Equal(t, ChecksRunning, row.Context.Pull.ChecksState, "its checks from the same read")
	assert.Equal(t, "REVIEW_REQUIRED", row.Context.Pull.Review)
	require.Len(t, row.Sessions, 1)
	assert.Equal(t, "s-fix", row.Sessions[0].ID)

	// At work again and settled again, its pull request known now: nothing to read.
	r.live.set(fixAtWork(true))
	assert.Empty(t, settled())
	r.live.set(fixAtWork(false))
	assert.Empty(t, settled(), "the last read holds its pull request")
}

func TestAFixWhoseSessionStopsWithItsPullRequestInTheInboxReadsNothing(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: fixWorktree})
	r.items.set(InboxPull{ItemID: 41, Repo: exampleRepo(), Number: 215, Branch: fixBranch})

	r.live.set(fixAtWork(true))
	_, err := r.svc.settledFixes(t.Context())
	require.NoError(t, err)

	r.live.set(fixAtWork(false))
	due, err := r.svc.settledFixes(t.Context())
	require.NoError(t, err)
	assert.Empty(t, due, "the inbox holds #215 already")
}

func TestARelatedPullRequestTheInboxDoesntHoldIsHandedToItOnce(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.svc.onPulls = func(pulls []PullRef) { r.svc.readInbox(t.Context(), pulls) }

	open := func(nodes ...string) gqlRepo { return listedWith(true, len(nodes), false, nodes...) }
	dep12 := depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(12, "OPEN", ""))

	r.gh.setGQL(exampleRepo(), open(dep12))
	r.sweep(t)
	assert.Equal(t, [][]PullRef{{{Repo: exampleRepo(), Number: 12}}}, r.inbox.calls(),
		"Dependabot's #12, newly found, handed to the inbox: one read")

	r.sweep(t)
	r.sweep(t)
	assert.Len(t, r.inbox.calls(), 1, "none again while it is unchanged")

	// The inbox holds #12 now, and another alert's Dependabot pull request appears, with a
	// merged one beside it, which is never handed.
	r.items.set(InboxPull{ItemID: 40, Repo: exampleRepo(), Number: 12})
	r.gh.setGQL(exampleRepo(), open(dep12,
		depAlertWith(2, "GHSA-bbbb-bbbb-bbbb", "HIGH", "golang.org/x/text", "RUNTIME", dependabotPull(14, "OPEN", "")),
		depAlertWith(3, "GHSA-cccc-cccc-cccc", "HIGH", "golang.org/x/crypto", "RUNTIME",
			dependabotPull(15, "MERGED", "2026-11-28T08:59:00Z"))))
	r.sweep(t)
	assert.Equal(t, [][]PullRef{{{Repo: exampleRepo(), Number: 12}}, {{Repo: exampleRepo(), Number: 14}}}, r.inbox.calls(),
		"one more read, of the newly found one alone")

	// A fix's pull request found from its branch is handed too, once.
	r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: fixWorktree})
	r.gh.setGQL(exampleRepo(), withFixPulls(open(dep12), fixPullAnswer(215, "OPEN", "")))
	r.sweep(t)
	r.sweep(t)

	calls := r.inbox.calls()
	require.Len(t, calls, 3)
	assert.Equal(t, []PullRef{{Repo: exampleRepo(), Number: 215}}, calls[2])
}

func TestNoPullRequestIsHandedToTheInboxWhileSamplesStandIn(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	found := []PullRef{{Repo: exampleRepo(), Number: 12}}

	assert.Equal(t, found, r.svc.unheldPulls(t.Context(), found), "the user's own would be handed")

	r.restart()
	r.svc.swap.Lock()
	r.svc.sample = true
	r.svc.swap.Unlock()

	assert.Empty(t, r.svc.unheldPulls(t.Context(), found), "a sample's never")
}

func TestAStartHandsTheInboxNothingAlreadyStored(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.svc.onPulls = func(pulls []PullRef) { r.svc.readInbox(t.Context(), pulls) }

	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(12, "OPEN", ""))))
	r.sweep(t)
	require.Len(t, r.inbox.calls(), 1, "newly stored: handed once")

	// The app starts again, #12 unchanged: the inbox read it, or had the chance, already.
	r.restart()
	r.svc.onPulls = func(pulls []PullRef) { r.svc.readInbox(t.Context(), pulls) }
	r.sweep(t)
	r.sweep(t)
	assert.Len(t, r.inbox.calls(), 1, "a start hands nothing stored before, so it costs no refresh")

	// Dependabot opens another for it: newly stored, handed once.
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(13, "OPEN", ""))))
	r.sweep(t)
	r.sweep(t)

	calls := r.inbox.calls()
	require.Len(t, calls, 2)
	assert.Equal(t, []PullRef{{Repo: exampleRepo(), Number: 13}}, calls[1])
}

func TestAReopenedAlertKeepsNoneOfItsOldPullRequest(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	key := "dependabot:" + netGHSA
	unnamed := listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", "null"))

	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(3, "OPEN", ""))))
	r.sweep(t)

	r.gh.setGQL(exampleRepo(), withNumberedPulls(unnamed, numberedPull(3, "MERGED", "2026-11-29T04:58:11Z", "")))
	r.sweep(t)
	require.Equal(t, RowWaiting, rowOf(t, r.cards(t), key, exampleRepo()).State)

	// GitHub closes the alert, then opens it again, as a revert bringing the vulnerable version
	// back does, its update naming nothing.
	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.sweep(t)
	require.Empty(t, r.cards(t).Open)

	r.gh.setGQL(exampleRepo(), unnamed)
	r.sweep(t)

	row := rowOf(t, r.cards(t), key, exampleRepo())
	assert.Equal(t, RowToDo, row.State, "to do again, never its old merge waiting for GitHub")
	assert.Nil(t, row.Alerts[0].DependabotPull, "the closed alert's pull request isn't kept")
	assert.False(t, row.StillWaiting)
}

// mergedAndRecorded has r's Dependabot #2, which alert 1 of netGHSA on example-repo named,
// merge, as the read of it by number says, the others of nodes listed beside it, and
// records the merge in security_merges, as the Sweeper does.
func (r *rig) mergedAndRecorded(t *testing.T, nodes ...string) {
	t.Helper()

	var merged []MergedPull

	r.svc.onMerged = func(pulls []MergedPull) { merged = append(merged, pulls...) }

	r.gh.setGQL(exampleRepo(), listedWith(true, 1+len(nodes), false, append([]string{
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(2, "OPEN", "")),
	}, nodes...)...))
	r.sweep(t)

	r.gh.setGQL(exampleRepo(), withNumberedPulls(listedWith(true, 1+len(nodes), false, append([]string{
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", "null"),
	}, nodes...)...), numberedPull(2, "MERGED", "2026-11-29T04:58:11Z", "")))
	r.sweep(t)

	_, err := r.svc.relatedMerges(t.Context(), merged)
	require.NoError(t, err)
	require.Equal(t, []int64{2}, testutil.Column[int64](t, r.svc.db, `SELECT number FROM security_merges`))
}

func TestAnAlertReopenedBeforeTheCleanUpIsToDoAtOnce(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	key := "dependabot:" + netGHSA

	r.mergedAndRecorded(t)

	// GitHub closes the alert, as a re-read after the merge finds, which never prunes: the
	// merge is still recorded.
	r.gh.setGQL(exampleRepo(), listedRepo(true))
	_, err := r.svc.reread(t.Context(), []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}})
	require.NoError(t, err)
	require.Empty(t, r.cards(t).Open)
	require.Len(t, testutil.Column[int64](t, r.svc.db, `SELECT number FROM security_merges`), 1)

	// GitHub opens it again before any clean-up: the read that finds it open forgets the merge.
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", "null")))
	_, err = r.svc.reread(t.Context(), []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}})
	require.NoError(t, err)

	row := rowOf(t, r.cards(t), key, exampleRepo())
	assert.Equal(t, RowToDo, row.State, "to do at once, never the old merge waiting for GitHub")
	assert.Empty(t, row.Pulls)
	assert.Empty(t, testutil.Column[int64](t, r.svc.db, `SELECT number FROM security_merges`), "the merge is forgotten")
}

func TestAMergeStillWaitsForAnAlertOfItsCardThatNeverClosed(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	key := "dependabot:" + netGHSA
	second := depAlertWith(4, netGHSA, "HIGH", netPackage, "RUNTIME", "null")
	r.mergedAndRecorded(t, second)

	// GitHub closes alert 4 alone, then opens it again; alert 1 never closed.
	stillOpen := withNumberedPulls(listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", "null")),
		numberedPull(2, "MERGED", "2026-11-29T04:58:11Z", ""))
	r.gh.setGQL(exampleRepo(), stillOpen)
	r.sweep(t)

	both := stillOpen
	both.data = withNumberedPulls(listedWith(true, 2, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", "null"), second),
		numberedPull(2, "MERGED", "2026-11-29T04:58:11Z", "")).data
	r.gh.setGQL(exampleRepo(), both)
	r.sweep(t)

	assert.Equal(t, RowWaiting, rowOf(t, r.cards(t), key, exampleRepo()).State,
		"the merge still waits for the alert that never closed")
	assert.Equal(t, []int64{2}, testutil.Column[int64](t, r.svc.db, `SELECT number FROM security_merges`))
}
