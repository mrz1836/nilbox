package secalerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A fix's launch records it (RecordFix), and its row follows it from then on, through
// every state it comes to: its session running, its pull request open, merged and waiting
// for GitHub (a secret's to resolve on GitHub), and gone once GitHub closes the alert.

const (
	// netAlertKey is the Dependabot alert the fixes below are launched for.
	netAlertKey = "dependabot:acme-org/example-repo#1"

	// launchedBranch and launchedWorktree are the task branch and worktree a fix's launch
	// made.
	launchedBranch   = "worktree-sec-net-20261128"
	launchedWorktree = "/work/example-repo/.worktrees/sec-net-20261128"
)

// launched is the fix a launch of alert started: its task branch, its worktree, and now.
func (r *rig) launched(alert string) LaunchedFix {
	return LaunchedFix{Alert: alert, Branch: launchedBranch, Worktree: launchedWorktree, At: r.clock.Now()}
}

// fixSession is the agent session a fix's launch started in its task worktree, on repo.
func (r *rig) fixSession(on repo.Name) AgentSession {
	return AgentSession{
		ID: "s-fix", Agent: "claude", Repo: on, Dir: launchedWorktree, Since: r.clock.Now(), CanFocus: true, Active: true,
	}
}

func TestARowFollowsItsRecordedFixThroughEveryState(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	alert := depAlert(1, netGHSA, "HIGH", "golang.org/x/net")
	card := "dependabot:" + netGHSA
	answer := func(pull string) {
		if pull == "" {
			r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, alert))

			return
		}

		r.gh.setGQL(exampleRepo(), withFixPulls(listedWith(true, 1, false, alert), pull))
	}

	answer("")
	r.sweep(t)
	r.notices.take()
	require.Equal(t, RowToDo, rowOf(t, r.cards(t), card, exampleRepo()).State, "to do, ticked for Fix")

	told := len(r.events.All())
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched(netAlertKey)))
	assert.Len(t, r.events.All(), told+1, "the window hears the tab changed")
	assert.Equal(t, RowToDo, rowOf(t, r.cards(t), card, exampleRepo()).State,
		"recorded, but no session follows it yet")

	// 1. The fix's session runs in its task worktree.
	r.live.set(r.fixSession(exampleRepo()))

	row := rowOf(t, r.cards(t), card, exampleRepo())
	assert.Equal(t, RowFixing, row.State, "the fix's session, found by its task worktree")
	require.NotNil(t, row.Context.Session)
	assert.Equal(t, "s-fix", row.Context.Session.ID)
	assert.Nil(t, row.Context.Pull, "no pull request yet")

	// The next sweep asks about the recorded branch, and finds its pull request open.
	answer(fixPullAnswer(123, "OPEN", ""))
	r.sweep(t)

	queries, _ := r.gh.sent()
	assert.Contains(t, queries[len(queries)-1], launchedBranch, "the sweep asks about the fix's branch")

	row = rowOf(t, r.cards(t), card, exampleRepo())
	assert.Equal(t, RowFixing, row.State, "still working while its session runs")
	require.NotNil(t, row.Context.Pull)
	assert.Equal(t, 123, row.Context.Pull.Number, "with its pull request")

	// 2. The session ends: the pull request is what is happening.
	r.live.set()

	row = rowOf(t, r.cards(t), card, exampleRepo())
	assert.Equal(t, RowFixOpen, row.State)
	assert.Equal(t, RelatedFix, row.Context.Pull.By)
	assert.Equal(t, 0, r.cards(t).Asking, "being handled: the card stops asking")
	assert.Equal(t, 1, r.cards(t).Badge, "though the tab still counts it open")

	// 3. It merges: waiting for GitHub to close the alert, a day on still waiting.
	r.clock.Advance(time.Hour)
	answer(fixPullAnswer(123, "MERGED", "2026-11-28T10:58:00Z"))
	r.sweep(t)

	row = rowOf(t, r.cards(t), card, exampleRepo())
	assert.Equal(t, RowWaiting, row.State)
	assert.False(t, row.StillWaiting)

	r.clock.Advance(WaitingFor + time.Hour)
	r.sweep(t)
	row = rowOf(t, r.cards(t), card, exampleRepo())
	assert.Equal(t, RowWaiting, row.State)
	assert.True(t, row.StillWaiting, "still waiting after a day, it says so")

	// 4. GitHub closes it: the card leaves the tab on its own.
	r.gh.setGQL(exampleRepo(), withFixPulls(listedRepo(true), fixPullAnswer(123, "MERGED", "2026-11-28T10:58:00Z")))
	r.sweep(t)

	assert.Empty(t, r.cards(t).Open, "closed and gone")

	fixes, err := r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	assert.Empty(t, fixes, "the fix is resolved with its alert")
}

func TestASecretsRowFollowsItsFixToResolveOnGitHub(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	key := "secret-scanning:acme-org/example-repo#3"
	secret := secretAlert(3, "github_personal_access_token")

	r.gh.setREST(callSecret, exampleRepo(), list(`W/"1"`, secret))
	r.sweep(t)
	require.Equal(t, RowToDo, rowOf(t, r.cards(t), key, exampleRepo()).State)

	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched(key)))
	r.live.set(r.fixSession(exampleRepo()))
	assert.Equal(t, RowFixing, rowOf(t, r.cards(t), key, exampleRepo()).State, "the secret's own fix, by its number")

	r.live.set()
	r.gh.setGQL(exampleRepo(), withFixPulls(listedRepo(true), fixPullAnswer(9, "OPEN", "")))
	r.gh.setREST(callSecret, exampleRepo(), list(`W/"2"`, secret))
	r.sweep(t)
	assert.Equal(t, RowFixOpen, rowOf(t, r.cards(t), key, exampleRepo()).State)

	r.gh.setGQL(exampleRepo(), withFixPulls(listedRepo(true), fixPullAnswer(9, "MERGED", "2026-11-28T08:58:00Z")))
	r.sweep(t)
	assert.Equal(t, RowResolve, rowOf(t, r.cards(t), key, exampleRepo()).State,
		"a secret never closes on a merge: Resolve on GitHub")
	assert.Equal(t, 1, r.cards(t).Asking, "and it asks until the user resolves it")

	r.gh.setREST(callSecret, exampleRepo(), list(`W/"3"`))
	r.sweep(t)
	assert.Empty(t, r.cards(t).Open, "resolved on GitHub, it leaves")
}

func TestRecordFixKeepsTheFixOfItsAlertsCard(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false,
		depAlert(1, netGHSA, "HIGH", "golang.org/x/net"), depAlert(2, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched("dependabot:Acme-Org/Example-Repo#2")))
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched(netAlertKey)), "the same branch again is kept as it was")

	fixes, err := r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	require.Len(t, fixes, 1)

	got := decodeFix(fixes[0])
	assert.Equal(t, KindDependabot, got.kind)
	assert.Equal(t, netGHSA, got.group, "the card's group: a fix of one alert is its card's on the repository")
	assert.Equal(t, exampleRepo().Key(), got.repo.Key())
	assert.Equal(t, 0, got.alertNumber, "only a secret's fix names its alert")
	assert.Equal(t, launchedBranch, got.branch)
	assert.Equal(t, launchedWorktree, got.worktree)
	assert.Equal(t, r.clock.Now().UTC(), fixes[0].LaunchedAt.UTC())
}

func TestAFixOnABranchTakenAgainReplacesThePastOne(t *testing.T) {
	t.Parallel()

	const otherGHSA = "GHSA-bbbb-bbbb-bbbb"

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false,
		depAlert(1, netGHSA, "HIGH", "golang.org/x/net"), depAlert(2, otherGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	unresolved := func() []fixRow {
		t.Helper()

		rows, err := r.svc.q.ListUnresolvedFixes(t.Context())
		require.NoError(t, err)

		out := make([]fixRow, 0, len(rows))
		for _, row := range rows {
			out = append(out, decodeFix(row))
		}

		return out
	}

	// The morning's fix of the first advisory, on the day's branch.
	morning := r.launched(netAlertKey)
	require.NoError(t, RecordFix(t.Context(), r.svc, morning))

	fixes := unresolved()
	require.Len(t, fixes, 1)
	require.Equal(t, netGHSA, fixes[0].group)

	// The same fix recorded again, unresolved, of the same card: kept as it was.
	r.clock.Advance(time.Hour)
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched(netAlertKey)))
	stored, err := r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, morning.At.UTC(), stored[0].LaunchedAt.UTC(), "an unresolved fix of the same card stays as it was")

	// Its pull request merged and its alert closed: the fix is done with. Its branch is
	// deleted once merged, so the afternoon's fix of the other advisory on golang.org/x/net
	// takes the same name again.
	require.NoError(t, r.svc.q.SetFixPull(t.Context(), queries.SetFixPullParams{
		PRNumber: 123, PRState: string(PullMerged), MergedAt: new(r.clock.Now().UTC()),
		RepoOwner: exampleRepo().Owner, RepoName: exampleRepo().Repo, TaskBranch: launchedBranch,
	}))
	_, err = r.svc.q.ResolveFix(t.Context(), queries.ResolveFixParams{ClosedAt: new(r.clock.Now().UTC()), ID: stored[0].ID})
	require.NoError(t, err)
	require.Empty(t, unresolved())

	r.clock.Advance(4 * time.Hour)
	afternoon := r.launched("dependabot:acme-org/example-repo#2")
	require.NoError(t, RecordFix(t.Context(), r.svc, afternoon))

	fixes = unresolved()
	require.Len(t, fixes, 1, "the branch's new fix is the current one")
	assert.Equal(t, otherGHSA, fixes[0].group)
	assert.Equal(t, 0, fixes[0].prNumber, "the past fix's pull request is forgotten")
	assert.Empty(t, fixes[0].prState)
	assert.Nil(t, fixes[0].mergedAt)

	stored, err = r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	assert.Equal(t, afternoon.At.UTC(), stored[0].LaunchedAt.UTC())

	// An unresolved fix of another card on the branch is the branch's past too.
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launched(netAlertKey)))

	fixes = unresolved()
	require.Len(t, fixes, 1)
	assert.Equal(t, netGHSA, fixes[0].group)
}

func TestRecordFixRefusesWhatIsNoFix(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	tests := map[string]struct {
		edit func(*LaunchedFix)
		want error
	}{
		"no alert":            {func(f *LaunchedFix) { f.Alert = "" }, ErrBadFix},
		"a kind not known":    {func(f *LaunchedFix) { f.Alert = "example-kind:acme-org/example-repo#1" }, ErrBadFix},
		"no number":           {func(f *LaunchedFix) { f.Alert = "dependabot:acme-org/example-repo" }, ErrBadFix},
		"a number that isn't": {func(f *LaunchedFix) { f.Alert = "dependabot:acme-org/example-repo#01" }, ErrBadFix},
		"no repository":       {func(f *LaunchedFix) { f.Alert = "dependabot:example-repo#1" }, ErrBadFix},
		"no branch":           {func(f *LaunchedFix) { f.Branch = "" }, ErrBadFix},
		"a relative worktree": {func(f *LaunchedFix) { f.Worktree = "sec-net-20261128" }, ErrBadFix},
		"an alert never stored": {
			func(f *LaunchedFix) { f.Alert = "dependabot:acme-org/example-repo#9" }, ErrUnknownAlert,
		},
	}

	for name, tt := range tests {
		f := r.launched(netAlertKey)
		tt.edit(&f)

		require.ErrorIs(t, RecordFix(t.Context(), r.svc, f), tt.want, name)
	}

	fixes, err := r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	assert.Empty(t, fixes)
}

func TestRecordFixRefusesASampleAlertsFix(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	src, _ := sampleSource(t)
	require.NoError(t, StandIn(t.Context(), r.svc, src))
	r.checkNow(t)

	const sample = "dependabot:acme-org/sample-repo#9"

	open, err := r.svc.OpenAlert(t.Context(), sample)
	require.NoError(t, err)
	require.True(t, open.Found)
	assert.True(t, open.Sample, "an open alert of a source standing in is a sample, which no launch fixes")

	err = RecordFix(t.Context(), r.svc, LaunchedFix{
		Alert: sample, Branch: launchedBranch, Worktree: launchedWorktree, At: start,
	})
	require.ErrorIs(t, err, ErrSampleRepository)
	assert.Equal(t, "Fix is off on sample alerts: their repositories are samples, not yours.", uierr.Message(err))

	fixes, err := r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	assert.Len(t, fixes, 1, "the samples' own fix alone, none recorded on them")

	require.NoError(t, StandIn(t.Context(), r.svc, nil))

	fixes, err = r.svc.q.ListUnresolvedFixes(t.Context())
	require.NoError(t, err)
	assert.Empty(t, fixes, "nothing recorded in the user's own tables")
}

func TestOpenAlertSaysWhetherItIsASample(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	open, err := r.svc.OpenAlert(t.Context(), netAlertKey)
	require.NoError(t, err)
	require.True(t, open.Found)
	assert.False(t, open.Sample, "the user's own alert")

	assert.IsType(t, event.SecurityUpdated{}, lastSecurityEvent(t, r))
}

func TestParseAlertKeyReadsWhatAlertKeyWrites(t *testing.T) {
	t.Parallel()

	for _, kind := range Kinds() {
		key := alertKey(kind, name("Acme-Org", "Example-Repo"), 42)

		gotKind, gotRepo, gotNumber, ok := parseAlertKey(key)
		require.True(t, ok, key)
		assert.Equal(t, kind, gotKind)
		assert.Equal(t, "acme-org/example-repo", gotRepo.Key())
		assert.Equal(t, 42, gotNumber)
	}

	for _, bad := range []string{"", "dependabot", "dependabot:", "dependabot:a/b#", "dependabot:a/b#-1", "dependabot:a/b#x"} {
		_, _, _, ok := parseAlertKey(bad)
		assert.False(t, ok, bad)
	}
}
