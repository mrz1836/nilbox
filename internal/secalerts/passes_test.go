package secalerts

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// A batch of more than ten units splits into passes of ten, worst first, each on a click:
// once a pass's pull request merges with units still to do, the repository offers the next
// ten, in the order PlanBatch takes them, and never while a pass is under way.

// closeAlerts has gh list none of the alerts keys, example-api's, any more.
func closeAlerts(gh *unitsGitHub, keys []string) {
	gh.change(func(g *unitsGitHub) {
		repoKey := exampleAPI().Key()

		for _, key := range keys {
			kind, _, number, _ := parseAlertKey(key)

			switch kind {
			case KindDependabot:
				g.dependabot[repoKey] = slices.DeleteFunc(g.dependabot[repoKey],
					func(a github.DependabotAlert) bool { return a.Number == number })
			case KindCodeScanning:
				g.code[repoKey] = slices.DeleteFunc(g.code[repoKey],
					func(a github.CodeScanningAlert) bool { return a.Number == number })
			case KindSecretScanning:
			}
		}
	})
}

func TestTheNextPassIsOfferedOnceTheLastPassMergedWithUnitsStillToDo(t *testing.T) {
	t.Parallel()

	gh := exampleAPIGitHub()
	r := unitsRig(t, gh, exampleAPI())
	r.sweep(t)

	keys := batchableKeys(planOf(t, r, exampleAPI()))
	require.Len(t, keys, 23, "worst first")

	// Pass 1: the ten worst.
	first := batchOfUnits(t, r, keys[:BatchWarnAbove]...)
	require.Equal(t, keys[:BatchWarnAbove], unitKeys(first.Units))
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(first)))
	r.live.set(r.batchSession(exampleAPI()))

	assert.Empty(t, r.freshView(t).Passes, "none while its session works")
	assert.Nil(t, planOf(t, r, exampleAPI()).Next)

	// Its session ticks nine and leaves the tenth, and its pull request opens.
	lines := make([]string, 0, BatchWarnAbove)
	for i := 1; i < BatchWarnAbove; i++ {
		lines = append(lines, fmt.Sprintf("- [x] [U%d] Fix it (abc%04d)", i, i))
	}

	lines = append(lines, "- [ ] [U10] Bump it — for the author: the bump breaks the build")

	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lines...), false)
	r.follow(t)
	r.setPull(t, PullOpen)

	assert.Empty(t, r.freshView(t).Passes, "never while the last pass's pull request is open")
	assert.Nil(t, planOf(t, r, exampleAPI()).Next)

	// It merges: the next ten, worst first, the unit it gave back among them.
	r.setPull(t, PullMerged)

	left := keys[BatchWarnAbove-1:]
	want := NextPass{
		Owner: acmeOrg, Name: "example-api", RepoKey: "acme-org/example-api", After: "sec-example-api-20261128", Pull: 215,
		Units: left[:BatchWarnAbove], Left: len(left),
	}
	assert.Equal(t, []NextPass{want}, r.freshView(t).Passes, "fix the next 10 of 14")

	plan := planOf(t, r, exampleAPI())
	require.NotNil(t, plan.Next)
	assert.Equal(t, want, *plan.Next, "the dialog opens on them")

	second := batchOfUnits(t, r, want.Units...)
	assert.Equal(t, want.Units, unitKeys(second.Units), "in the order PlanBatch takes them")

	// GitHub closes what pass 1 did: the batch is resolved, and the offer stays.
	var done []string

	for _, u := range first.Units[:BatchWarnAbove-1] {
		for _, a := range u.Alerts {
			done = append(done, a.Key)
		}
	}

	closeAlerts(gh, done)
	r.sweep(t)
	require.Equal(t, []int{1}, testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`),
		"pass 1 is done: what it kept closed")
	assert.Equal(t, []NextPass{want}, r.freshView(t).Passes, "read from what is stored, the batch resolved")

	// Pass 2 starts: nothing is offered while it is under way.
	r.clock.Advance(time.Hour)

	launched := r.launchedBatch(second)
	launched.Branch, launched.Worktree = batchBranch+"-2", batchWorktree+"-2"
	require.NoError(t, RecordFix(t.Context(), r.svc, launched))

	assert.Empty(t, r.freshView(t).Passes)
	assert.Nil(t, planOf(t, r, exampleAPI()).Next)
}

func TestNoPassIsOfferedWhileTheMergedBatchsSessionStillWorks(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)
	r.setPull(t, PullMerged)

	v := r.freshView(t)
	assert.Equal(t, BatchWorking, followedBatch(t, v).Stage, "its session at work comes before its merge")
	assert.Empty(t, v.Passes, "no pass while it works, merged or not")

	r.live.set(r.sessionNow(false, true))
	v = r.freshView(t)
	assert.Equal(t, BatchMerged, followedBatch(t, v).Stage)
	assert.Len(t, v.Passes, 1, "once it ended")
}

func TestANextPassNamesAMergeTheAppSawOnlyThroughTheInbox(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)

	// The sweep never read its pull request: the inbox holds it from its branch, and saw it
	// merge.
	r.items.set(InboxPull{ItemID: 7, Repo: exampleAPI(), Number: 216, Title: "Fix security alerts", Branch: batchBranch})
	assert.Equal(t, BatchPullOpen, followedBatch(t, r.cards(t)).Stage, "the view relates it, from its branch")

	_, err := r.svc.relatedMerges(t.Context(), []MergedPull{{Repo: exampleAPI(), Number: 216, At: r.clock.Now()}})
	require.NoError(t, err)
	require.Equal(t, []int{1}, testutil.Column[int](t, r.svc.db, `SELECT COUNT(*) FROM security_merges`))
	require.Equal(t, []int{0}, testutil.Column[int](t, r.svc.db, `SELECT pr_number FROM security_fixes`))

	v := r.freshView(t)
	require.Len(t, v.Passes, 1)
	assert.Equal(t, 216, v.Passes[0].Pull, "the number the inbox and the merge name")
	assert.Equal(t, BatchMerged, followedBatch(t, v).Stage)
}

func TestPassesResumeOnceABatchThatNeverOpenedAPullRequestGaveBackWhatItHeld(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// Pass 1 merged.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)
	r.setPull(t, PullMerged)
	require.Len(t, r.freshView(t).Passes, 1)

	// Pass 2 starts, does one unit, and ends with no pull request: under way, no offer.
	r.clock.Advance(time.Hour)

	next := r.freshView(t).Passes[0]
	second := r.launchedBatch(batchOfUnits(t, r, next.Units...))
	second.Branch, second.Worktree = batchBranch+"-2", batchWorktree+"-2"
	require.NoError(t, RecordFix(t.Context(), r.svc, second))

	ended := r.sessionNow(false, true)
	ended.ID, ended.Dir, ended.Since = "s-pass-2", second.Worktree, r.clock.Now()
	r.live.set(ended, r.sessionNow(false, true))
	r.live.say("s-pass-2", checklist("- [x] [U1] did the first (abc1234)"), false)
	r.follow(t)
	assert.Empty(t, r.freshView(t).Passes, "pass 2 still holds what it did")

	// A read since finds no pull request from its branch: it gives all back, and the offer
	// after pass 1 is back.
	r.clock.Advance(time.Minute)
	r.sweep(t)
	r.follow(t)

	passes := r.freshView(t).Passes
	require.Len(t, passes, 1)
	assert.Equal(t, "sec-example-api-20261128", passes[0].After)
	assert.Equal(t, next.Units, passes[0].Units, "pass 2's units to do again, worst first")
}

func TestANextPassFollowsAMergedBatchNeverOneClosedUnmerged(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// The whole batch was done in one pass and merged: nothing is left of it, but the rest
	// of the repository's units, never in a pass, are still to do.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)
	r.setPull(t, PullMerged)

	passes := r.freshView(t).Passes
	require.Len(t, passes, 1, "a merged batch offers the worst still to do")
	assert.Equal(t, 20, passes[0].Left)

	// Its pull request closed unmerged instead: no pass follows it.
	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET pr_state = 'closed', merged_at = NULL,
		pr_closed_at = ?`, r.clock.Now().UTC())
	require.NoError(t, err)

	assert.Empty(t, r.freshView(t).Passes)
	assert.Nil(t, planOf(t, r, exampleAPI()).Next)
}
