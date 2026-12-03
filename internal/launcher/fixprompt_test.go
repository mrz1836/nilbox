package launcher

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/trust"
)

// TestPromptDataNamesWhereAPullRequestsBranchIs checks a pull request's prompt says
// whether its branch is in a fork, and names the repository it is in only when that is the
// repository itself: a fork's name and whether it takes a maintainer's push aren't known
// from what the inbox stores.
func TestPromptDataNamesWhereAPullRequestsBranchIs(t *testing.T) {
	t.Parallel()

	policy := trust.NewPolicy(nil)

	same := launchItemRow{StoredItem{
		Kind: item.KindPR, Number: 7, Owner: acmeOrg, Name: exampleRepo, HeadRef: "fix-widget",
		AuthorAssociation: trust.AssociationMember,
	}}
	d := same.promptData(policy, "", "default", "octo-user", nil)
	assert.False(t, d.IsFork)
	assert.Equal(t, "acme-org/example-repo", d.HeadRepo)
	assert.False(t, d.MaintainerCanModify)
	assert.False(t, d.OutsideContributor)
	assert.False(t, d.FullAccessOverride, "only the plan lifts the restriction")

	fork := same
	fork.IsCrossRepository = true
	d = fork.promptData(policy, "", "default", "octo-user", nil)
	assert.True(t, d.IsFork)
	assert.Empty(t, d.HeadRepo, "a fork's name isn't known from the inbox")
	assert.True(t, d.OutsideContributor, "every fork's pull request is an outside contributor's")

	issue := launchItemRow{StoredItem{Kind: item.KindIssue, Number: 3, Owner: acmeOrg, Name: exampleRepo}}
	d = issue.promptData(policy, "", "default", "octo-user", nil)
	assert.False(t, d.IsFork)
	assert.Empty(t, d.HeadRepo, "an issue has no branch")
}

// TestAFixPassPushesOnlyWhereItsLaunchMay launches Fix on a teammate's pull request and on
// an outside contributor's from a fork, and reads the one push each prompt allows: the
// teammate's branch is pushed to through the clone's remote, and the fork's nowhere, as it
// stands, with the restriction lifted while the launch can't name the fork, and for a
// routine, which never lifts it.
func TestAFixPassPushesOnlyWhereItsLaunchMay(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	fix := h.promptID(t, "Fix")

	res, _ := h.launch(t, LaunchRequest{ItemID: h.trustedPR, PromptID: fix})
	assert.Equal(t, "Fix", res.Prompt)

	teammate := promptFor(t, res.ScriptPath)
	assert.True(t, fixlist.InPrompt(teammate), "the launch is a fix pass")
	assert.Contains(t, teammate, "push once, with `git push origin HEAD:refs/heads/feature-branch`.")

	tests := []struct {
		name     string
		override bool
		routine  bool
		says     string
	}{
		{name: "as it stands", says: "push nothing: this pull request comes from a fork or from outside the repository's members"},
		{
			name: "with the restriction lifted", override: true,
			says: "push nothing: the branch is in the author's fork, which this launch couldn't find",
		},
		{
			name: "for a routine", override: true, routine: true,
			says: "push nothing: this pull request comes from a fork or from outside the repository's members",
		},
	}

	for _, tt := range tests {
		outside := newLaunchHarness(t)

		req := LaunchRequest{ItemID: outside.outsidePR, PromptID: outside.promptID(t, "Fix"), FullAccessOverride: tt.override}
		if tt.routine {
			req = routineOf(req)
		}

		ran, err := outside.service().Launch(t.Context(), req)
		require.NoError(t, err, tt.name)

		prompt := promptFor(t, ran.ScriptPath)
		assert.Contains(t, prompt, tt.says, tt.name)
		assert.NotContains(t, prompt, "git push", tt.name)
	}
}

// errPassRefused is what fakePasses refuses a pass with.
var errPassRefused = errors.New("refused by the test")

// fakePasses records the fix passes a launch reports.
type fakePasses struct {
	mu     sync.Mutex
	passes []StartedPass
	fail   int
}

// RecordPass records pass, refusing it while fail counts down.
func (f *fakePasses) RecordPass(_ context.Context, pass StartedPass) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.fail > 0 {
		f.fail--

		return errPassRefused
	}

	f.passes = append(f.passes, pass)

	return nil
}

// TestALaunchOfFixRecordsItsPass checks a launch whose prompt asks for a fix list records
// its pass, with the session the app follows, the head and the folder it started at, and
// whether it may change files, and a launch of any other prompt records none.
func TestALaunchOfFixRecordsItsPass(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.exec(t, `INSERT INTO item_details (item_id, head_oid, fetched_at) VALUES (?, ?, ?)`, h.trustedPR,
		"ABCDEF0123456789ABCDEF0123456789ABCDEF01", fixedNow())
	h.exec(t, `INSERT INTO prefs (key, value, updated_at) VALUES ('inbox.viewer', 'octo-user', ?)`, fixedNow())

	passes := &fakePasses{fail: 1}
	h.cfg.Passes = passes

	res, _ := h.launch(t, LaunchRequest{ItemID: h.trustedPR, PromptID: h.promptID(t, "Fix")})
	require.Len(t, passes.passes, 1, "recorded on the second try")

	got := passes.passes[0]
	assert.Equal(t, StartedPass{
		SessionID: testSessionID, ItemID: h.trustedPR, Repo: got.Repo, Number: 7,
		Head: "abcdef0123456789abcdef0123456789abcdef01",
		Dir:  worktreeOf(WorktreeRequest{Clone: h.clone, Kind: item.KindPR, Number: 7}), Writes: true,
		Tell: true, Own: true, At: fixedNow(),
	}, got, "octo-user's own pull request, at the head the inbox read, told as the settings say")
	assert.Equal(t, "acme-org/example-repo", got.Repo.String())
	assert.Equal(t, testSessionID, res.SessionID)

	_, _ = h.launch(t, LaunchRequest{ItemID: h.trustedPR, PromptID: h.promptID(t, "Review")})
	assert.Len(t, passes.passes, 1, "Review is no fix pass")

	outside := newLaunchHarness(t)
	outsidePasses := &fakePasses{}
	outside.cfg.Passes = outsidePasses

	_, _ = outside.launch(t, LaunchRequest{ItemID: outside.outsidePR, PromptID: outside.promptID(t, "Fix")})
	require.Len(t, outsidePasses.passes, 1)
	assert.False(t, outsidePasses.passes[0].Writes, "an outside contributor's pass only plans")
	assert.False(t, outsidePasses.passes[0].Tell, "and tells no one the user didn't tick the box for")
}

// TestAFixLaunchTellsTheAuthorAsAsked checks a fix pass's launch asks to tell the author as
// the user chose at launch, else as the settings say on a teammate's pull request, never on
// an outside contributor's the user didn't tick the box for, and never for a routine.
func TestAFixLaunchTellsTheAuthorAsAsked(t *testing.T) {
	t.Parallel()

	no, yes := false, true

	for _, tt := range []struct {
		name    string
		setting bool
		req     func(h *launchHarness) LaunchRequest
		want    bool
	}{
		{name: "the settings' yes", setting: true, want: true, req: func(h *launchHarness) LaunchRequest {
			return LaunchRequest{ItemID: h.trustedPR}
		}},
		{name: "the settings' no", req: func(h *launchHarness) LaunchRequest { return LaunchRequest{ItemID: h.trustedPR} }},
		{name: "the box unticked", setting: true, req: func(h *launchHarness) LaunchRequest {
			return LaunchRequest{ItemID: h.trustedPR, TellAuthor: &no}
		}},
		{name: "the box ticked", want: true, req: func(h *launchHarness) LaunchRequest {
			return LaunchRequest{ItemID: h.trustedPR, TellAuthor: &yes}
		}},
		{name: "an outside contributor's, by the settings", setting: true, req: func(h *launchHarness) LaunchRequest {
			return LaunchRequest{ItemID: h.outsidePR, FullAccessOverride: true}
		}},
		{name: "an outside contributor's, ticked", want: true, req: func(h *launchHarness) LaunchRequest {
			return LaunchRequest{ItemID: h.outsidePR, FullAccessOverride: true, TellAuthor: &yes}
		}},
		{name: "a routine's", setting: true, req: func(h *launchHarness) LaunchRequest {
			return LaunchRequest{ItemID: h.trustedPR, TellAuthor: &yes, Routine: &RoutineLaunch{Name: "Fix teammates"}}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			_, err := h.settings.SetFixTellAuthor(t.Context(), tt.setting)
			require.NoError(t, err)

			passes := &fakePasses{}
			h.cfg.Passes = passes

			req := tt.req(h)
			req.PromptID = h.promptID(t, "Fix")
			_, _ = h.launch(t, req)

			require.Len(t, passes.passes, 1)
			assert.Equal(t, tt.want, passes.passes[0].Tell)
		})
	}
}
