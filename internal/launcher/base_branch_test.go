package launcher

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// develop is the base branch the tests set on acme-org/example-repo, as a repository whose
// work lands on an integration branch before it is merged into the default one, and
// defaultMain the default branch the inbox knows for it.
const (
	develop     = "develop"
	defaultMain = "main"
)

// errNoRemoteRef is git's answer to a fetch of a branch the remote doesn't have.
var errNoRemoteRef = errors.New("couldn't find remote ref develop")

// withBaseBranch sets acme-org/example-repo's base branch in its launch defaults, and has
// the inbox know its default branch as main.
func (h *launchHarness) withBaseBranch(t *testing.T) {
	t.Helper()

	h.saveDefaults(t, launchdefaults.Input{Owner: acmeOrg, Name: exampleRepo, BaseBranch: develop})
	h.exec(t, `UPDATE repos SET default_branch = 'main' WHERE owner = 'acme-org' AND name = 'example-repo'`)
}

func TestABaseBranchStartsAnIssuesWorktree(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBaseBranch(t)

	preview, err := h.service().Preview(t.Context(), LaunchRequest{ItemID: h.issue, Worktree: new(true)})
	require.NoError(t, err)
	assert.Equal(t, develop, preview.Resolution.BaseBranch)
	require.NotNil(t, preview.Worktree)
	assert.Equal(t, "origin/develop", preview.Worktree.Base)
	assert.True(t, preview.Worktree.BaseFromSettings, "the preview says where the branch came from")
	assert.Contains(t, preview.Prompt, "`gh pr create --repo acme-org/example-repo --base develop`")

	res, _ := h.launch(t, LaunchRequest{ItemID: h.issue, Worktree: new(true)})
	require.Len(t, h.maker.ensures(), 1)
	assert.Equal(t, develop, h.maker.ensures()[0].DefaultBranch, "the maker starts it from the base branch")
	assert.Contains(t, promptFor(t, res.ScriptPath),
		"If you open a pull request, open it against develop with `gh pr create --repo acme-org/example-repo --base develop`.")
}

func TestABaseBranchLeavesAPullRequestsLaunch(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBaseBranch(t)

	preview, err := h.service().Preview(t.Context(), LaunchRequest{ItemID: h.trustedPR, Worktree: new(true)})
	require.NoError(t, err)
	require.NotNil(t, preview.Worktree)
	assert.Equal(t, "the pull request's head", preview.Worktree.Base)
	assert.False(t, preview.Worktree.BaseFromSettings)

	h.launch(t, LaunchRequest{ItemID: h.trustedPR, Worktree: new(true)})
	require.Len(t, h.maker.ensures(), 1)
	assert.Equal(t, defaultMain, h.maker.ensures()[0].DefaultBranch,
		"a pull request's worktree starts at its head, and is handed GitHub's default branch as ever")
}

func TestABaseBranchStartsARepositorysTask(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withFacts(StoredRepo{Found: true, DefaultBranch: defaultMain, ViewerPermission: "WRITE"})
	h.saveDefaults(t, launchdefaults.Input{Owner: acmeOrg, Name: exampleRepo, BaseBranch: develop})

	resolved, err := h.service().ResolveRepo(t.Context(), h.repoRequest(t))
	require.NoError(t, err)
	assert.Equal(t, develop, resolved.BaseBranch)

	preview, err := h.service().PreviewRepo(t.Context(), h.repoRequest(t))
	require.NoError(t, err)
	require.NotNil(t, preview.Worktree)
	assert.Equal(t, "origin/develop", preview.Worktree.Base)
	assert.True(t, preview.Worktree.BaseFromSettings)
	assert.Contains(t, preview.Prompt, "--base develop`", "the preview fills the prompt in as the launch will")

	_, _, prompt := h.launchRepo(t, h.repoRequest(t))
	assert.Equal(t, develop, h.maker.ensures()[0].DefaultBranch)
	assert.Contains(t, prompt, "on a branch of its own, made from develop, so your changes stay out")
	assert.Contains(t, prompt, "open the pull request against develop with `gh pr create --repo acme-org/example-repo --base develop`")
	assert.Contains(t, prompt, "Never force-push, push to the default branch or develop, or merge anything.")
}

func TestABaseBranchStartsAnAlertsFix(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	h.saveDefaults(t, launchdefaults.Input{Owner: acmeOrg, Name: exampleRepo, BaseBranch: develop})

	_, _, prompt := h.launchRepo(t, h.alertRequest(t, "Fix security alert", dependabotAlert))
	assert.Equal(t, develop, h.maker.ensures()[0].DefaultBranch)
	assert.Contains(t, prompt, "--base develop`")
	assert.Contains(t, prompt, "the alert closes on its own once the fix reaches the default branch",
		"how an alert closes is GitHub's, on the default branch")

	data, _, err := NewAlertPromptSource(h.service()).AlertPreviewData(t.Context(), dependabotAlert)
	require.NoError(t, err)
	assert.Equal(t, develop, data.Values()["DefaultBranch"], "the prompt editor's preview matches the launch")
}

func TestARepositoryWithNoBaseBranchStartsFromItsDefaultBranch(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withFacts(StoredRepo{Found: true, DefaultBranch: defaultMain, ViewerPermission: "WRITE"})
	h.saveDefaults(t, launchdefaults.Input{Owner: acmeOrg, Effort: "high"})

	preview, err := h.service().PreviewRepo(t.Context(), h.repoRequest(t))
	require.NoError(t, err)
	assert.Empty(t, preview.Resolution.BaseBranch)
	require.NotNil(t, preview.Worktree)
	assert.Equal(t, "origin/main", preview.Worktree.Base)
	assert.False(t, preview.Worktree.BaseFromSettings)

	_, _, prompt := h.launchRepo(t, h.repoRequest(t))
	assert.Equal(t, defaultMain, h.maker.ensures()[0].DefaultBranch)
	assert.Contains(t, prompt, "--base main`")

	data, err := NewPromptSource(h.service()).PreviewData(t.Context(), h.issue)
	require.NoError(t, err)
	assert.Empty(t, data.Values()["DefaultBranch"], "an issue whose repository's default branch the inbox never read")
}

func TestAnIssuesPromptPreviewNamesTheBaseBranch(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withBaseBranch(t)

	data, err := NewPromptSource(h.service()).PreviewData(t.Context(), h.issue)
	require.NoError(t, err)
	assert.Equal(t, develop, data.Values()["DefaultBranch"])
}

func TestABaseBranchThatCantBeFetchedSaysWhereItWasSet(t *testing.T) {
	t.Parallel()

	unfetched := fmt.Errorf("%w: %w", ErrStartUnfetched,
		uierr.New("Couldn't fetch origin/develop.", fmt.Errorf("fetch origin/develop: %w", errNoRemoteRef)))

	h := newLaunchHarness(t)
	h.withFacts(StoredRepo{Found: true, DefaultBranch: defaultMain, ViewerPermission: "WRITE"})
	h.saveDefaults(t, launchdefaults.Input{Owner: acmeOrg, Name: exampleRepo, BaseBranch: develop})
	h.maker.err = unfetched

	_, err := h.service().LaunchRepo(t.Context(), h.repoRequest(t))
	require.ErrorIs(t, err, ErrStartUnfetched)
	assert.Equal(t, "Couldn't fetch origin/develop. This repository's base branch is set to develop in "+
		"Settings → Repositories → Launch defaults.", uierr.Message(err))

	// With no base branch set, the maker's own words stand.
	h = newLaunchHarness(t)
	h.withFacts(StoredRepo{Found: true, DefaultBranch: defaultMain, ViewerPermission: "WRITE"})
	h.maker.err = unfetched

	_, err = h.service().LaunchRepo(t.Context(), h.repoRequest(t))
	require.ErrorIs(t, err, ErrStartUnfetched)
	assert.Equal(t, "Couldn't fetch origin/develop.", uierr.Message(err))

	// Nor does any other failure of the maker name it.
	h = newLaunchHarness(t)
	h.withBaseBranch(t)
	h.maker.err = uierr.New("The worktree's folder is taken.", errOpen)

	_, err = h.service().Launch(t.Context(), LaunchRequest{ItemID: h.issue, Worktree: new(true)})
	require.Error(t, err)
	assert.Equal(t, "The worktree's folder is taken.", uierr.Message(err))
}
