package launcher

import (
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
