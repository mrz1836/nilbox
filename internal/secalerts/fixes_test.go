package secalerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// How each kind clears, and what follows a fix, through real sweeps: a Dependabot alert
// after a merge, a code scanning alert after the next analysis, and a secret only once it
// is resolved on GitHub; and a fix resolved once its alerts close, or its pull request
// closes unmerged, so its branch is asked about no more.

const (
	// netGHSA is the advisory the fixes' Dependabot alerts are on.
	netGHSA = "GHSA-aaaa-aaaa-aaaa"

	// fixBranch is the task branch the fixes' launches recorded.
	fixBranch = "worktree-sec-net-2026-11-28"
)

func TestADependabotAlertClearsOnceGitHubClosesItAfterTheMerge(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	fix := r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch})
	alert := depAlert(1, netGHSA, "HIGH", "golang.org/x/net")

	r.gh.setGQL(exampleRepo(), withFixPulls(listedWith(true, 1, false, alert), fixPullAnswer(123, "OPEN", "")))
	r.sweep(t)

	row := rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowFixOpen, row.State, "the fix's pull request open, from the sweep's own query")
	assert.Equal(t, 123, row.Context.Pull.Number)

	r.clock.Advance(time.Hour)
	r.gh.setGQL(exampleRepo(), withFixPulls(listedWith(true, 1, false, alert), fixPullAnswer(123, "MERGED", "2026-11-28T09:58:00Z")))
	r.sweep(t)

	row = rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowWaiting, row.State, "merged, waiting for GitHub to close the alert")
	assert.Equal(t, "2026-11-28T09:58:00Z", row.Context.Pull.MergedAt)
	assert.Nil(t, r.fixClosedAt(t, fix), "the fix waits on its alert")
	r.notices.take()

	r.clock.Advance(2 * time.Minute)
	r.gh.setGQL(exampleRepo(), withFixPulls(listedRepo(true), fixPullAnswer(123, "MERGED", "2026-11-28T09:58:00Z")))
	r.sweep(t)

	assert.Empty(t, r.cards(t).Open, "GitHub closed it: it leaves the tab on its own")
	assert.Equal(t, map[int64]string{1: stateClosed}, r.alertStates(t, exampleRepo(), KindDependabot))
	assert.NotNil(t, r.fixClosedAt(t, fix), "its alerts closed: the fix is resolved, in the sweep's transaction")
	assert.Equal(t, []Notice{{
		Kind: NoticeFixed, Title: "A flaw in golang.org/x/net", Body: "GitHub closed the alert after #123 merged.",
		URL: "https://github.com/acme-org/example-repo/security/dependabot/1", Repo: exampleRepo(),
		Card: "dependabot:" + netGHSA,
	}}, r.notices.take(), "a fix's alert closed")

	r.sweep(t)

	queries, _ := r.gh.sent()
	assert.NotContains(t, queries[len(queries)-1], fixBranch, "a resolved fix's branch is asked about no more")
}

func TestACodeScanningAlertClearsAfterTheNextAnalysis(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	fix := r.seedFix(t, fixSeed{kind: KindCodeScanning, group: "CodeQL/go/a", repo: exampleRepo(), branch: fixBranch})

	r.gh.setGQL(exampleRepo(), withFixPulls(listedRepo(true), fixPullAnswer(8, "MERGED", "2026-11-28T08:58:00Z")))
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(4, "go/a", "high")))
	r.sweep(t)

	row := rowOf(t, r.cards(t), "code-scanning:CodeQL/go/a", exampleRepo())
	assert.Equal(t, RowWaiting, row.State, "merged, waiting for the next analysis")
	assert.Nil(t, r.fixClosedAt(t, fix))

	r.gh.setREST(callCode, exampleRepo(), list(`W/"2"`))
	r.sweep(t)

	assert.Empty(t, r.cards(t).Open, "the analysis of the merge's push closed it")
	assert.NotNil(t, r.fixClosedAt(t, fix))
}

func TestASecretClearsOnlyOnceItIsResolvedOnGitHub(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	fix := r.seedFix(t, fixSeed{
		kind: KindSecretScanning, group: "github_personal_access_token", repo: exampleRepo(), alertNumber: 3,
		branch: fixBranch,
	})
	secret := secretAlert(3, "github_personal_access_token")

	r.gh.setGQL(exampleRepo(), withFixPulls(listedRepo(true), fixPullAnswer(9, "MERGED", "2026-11-28T08:58:00Z")))
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"1"`, secret))
	r.sweep(t)

	key := "secret-scanning:acme-org/example-repo#3"
	assert.Equal(t, RowResolve, rowOf(t, r.cards(t), key, exampleRepo()).State,
		"a secret never closes on a merge: its last step is Resolve on GitHub")

	r.clock.Advance(time.Hour)
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"2"`, secret))
	r.sweep(t)

	assert.Equal(t, RowResolve, rowOf(t, r.cards(t), key, exampleRepo()).State, "still, however long after the merge")
	assert.Nil(t, r.fixClosedAt(t, fix))
	assert.Equal(t, 1, r.cards(t).Asking, "it still asks")

	r.gh.setREST(callSecret, exampleRepo(), list(`W/"3"`))
	r.sweep(t)

	assert.Empty(t, r.cards(t).Open, "resolved on GitHub, it leaves")
	assert.NotNil(t, r.fixClosedAt(t, fix))
}

func TestAFixWhosePullRequestStaysClosedUnmergedADayIsResolved(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	fix := r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch})
	alert := depAlert(1, netGHSA, "HIGH", "golang.org/x/net")
	answer := func(pull string) { r.gh.setGQL(exampleRepo(), withFixPulls(listedWith(true, 1, false, alert), pull)) }

	answer(fixPullAnswer(123, "CLOSED", ""))
	r.sweep(t)

	assert.Nil(t, r.fixClosedAt(t, fix), "closed unmerged just now: it may be reopened")
	assert.Equal(t, RowToDo, rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo()).State, "the row is to do again")

	r.clock.Advance(FixClosedFor - time.Hour)
	answer(fixPullAnswer(123, "OPEN", ""))
	r.sweep(t)
	assert.Equal(t, RowFixOpen, rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo()).State,
		"reopened within the day, it is followed as ever")

	r.clock.Advance(time.Hour)
	answer(fixPullAnswer(124, "CLOSED", ""))
	r.sweep(t)

	r.clock.Advance(FixClosedFor - time.Minute)
	r.sweep(t)
	assert.Nil(t, r.fixClosedAt(t, fix), "a day from when the newest pull request was first seen closed, not before")

	r.clock.Advance(time.Minute)
	r.sweep(t)
	assert.NotNil(t, r.fixClosedAt(t, fix), "closed unmerged for a day: the fix is done with")

	r.sweep(t)

	queries, _ := r.gh.sent()
	assert.Contains(t, queries[len(queries)-2], fixBranch)
	assert.NotContains(t, queries[len(queries)-1], fixBranch, "its branch is asked about no more")

	for _, n := range r.notices.take()[1:] {
		assert.NotEqual(t, NoticeFixed, n.Kind, "a fix that came to nothing is told of nowhere")
	}
}

func TestAFixWhoseAlertsClosedBeforeIsResolvedWithoutANotice(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.sweep(t)
	require.Equal(t, map[int64]string{1: stateClosed}, r.alertStates(t, exampleRepo(), KindDependabot))
	r.notices.take()

	// A fix recorded once its alert had closed, as a launch that raced GitHub's close.
	fix := r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch})
	r.sweep(t)

	assert.NotNil(t, r.fixClosedAt(t, fix), "no alert of its card open: resolved")
	assert.Empty(t, r.notices.take(), "with nothing to tell: none of its alerts closed now")
}

func TestAGenericSecretsFixIsResolvedByTheGenericRead(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	fix := r.seedFix(t, fixSeed{
		kind: KindSecretScanning, group: "password", repo: exampleRepo(), alertNumber: 5, branch: fixBranch,
	})
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"1"`))
	r.gh.setREST(callGeneric, exampleRepo(), list(`W/"g1"`, secretAlert(5, "password")))
	r.sweep(t)

	require.Equal(t, map[int64]string{5: stateOpen}, r.alertStates(t, exampleRepo(), KindSecretScanning))
	require.Nil(t, r.fixClosedAt(t, fix), "the default list, which never holds a generic secret, resolves nothing")

	r.clock.Advance(GenericEvery)
	r.gh.setREST(callGeneric, exampleRepo(), list(`W/"g2"`))
	r.sweep(t)

	assert.NotNil(t, r.fixClosedAt(t, fix), "the generic secrets' read no longer lists it: resolved")
	assert.Equal(t, NoticeFixed, r.notices.take()[1].Kind)
}

func TestAFixOnAPartialReadWaits(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	fix := r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch})

	partial := listedWith(true, 3, false)
	partial.errs = []map[string]any{{"message": "an alert couldn't be read", "path": []any{"r0", "vulnerabilityAlerts"}}}
	r.gh.setGQL(exampleRepo(), partial)
	r.sweep(t)

	assert.Nil(t, r.fixClosedAt(t, fix), "a read GitHub answered in part says nothing of the fix's alerts")

	queries, _ := r.gh.sent()
	assert.Contains(t, queries[0], fixBranch)
}

func TestTheRowsReadWhatIsHappeningAboutTheirAlerts(t *testing.T) {
	t.Parallel()

	other, third := name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")
	r := newRig(t, exampleRepo(), other, third)
	r.seedFix(t, fixSeed{
		kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: fixWorktree,
	})
	r.gh.setGQL(third, listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotPull(30, "MERGED", "2026-11-28T08:59:00Z"))))
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", "golang.org/x/net")))
	r.gh.setGQL(other, listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotFailed("Dependabot can't update golang.org/x/net within the module's constraints"))))
	r.live.set(AgentSession{
		ID: "s-fix", Agent: "claude", Repo: exampleRepo(), Dir: fixWorktree, Since: r.clock.Now(), CanFocus: true, Active: true,
	})
	r.sweep(t)

	view := r.cards(t)
	fixing := rowOf(t, view, "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowFixing, fixing.State, "the fix's session, by its task worktree")
	assert.Equal(t, "s-fix", fixing.Context.Session.ID)

	failed := rowOf(t, view, "dependabot:"+netGHSA, other)
	assert.Equal(t, RowDependabotFailed, failed.State)
	assert.Equal(t, "Dependabot can't update golang.org/x/net within the module's constraints",
		failed.Context.DependabotError.Title)

	waiting := rowOf(t, view, "dependabot:"+netGHSA, third)
	assert.Equal(t, RowWaiting, waiting.State, "Dependabot's own merged: waiting for GitHub")
	assert.Equal(t, RelatedDependabot, waiting.Context.Pull.By)

	assert.Equal(t, []StateCount{
		{State: RowFixing, Count: 1}, {State: RowWaiting, Count: 1}, {State: RowDependabotFailed, Count: 1},
	}, view.Open[0].States)
	assert.Equal(t, 1, view.Asking, "Dependabot couldn't on one repository: the card still asks")

	r.live.set()
	assert.Equal(t, RowToDo, rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo()).State,
		"the session ended without a pull request: to do again")
}
