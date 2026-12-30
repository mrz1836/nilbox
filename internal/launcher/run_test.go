package launcher

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The keys of the harness's failed runs: a release's on its tag, one on a branch of its own,
// one on another repository, and one on a fork's branch.
const (
	tagRun       = "acme-org/example-repo/4"
	branchRun    = "acme-org/example-repo/5"
	elsewhereRun = "acme-org/other-repo/6"
	forkRun      = "acme-org/example-repo/7"

	fixFailedRun = "Fix failed run"
	tagRunPage   = "https://github.com/acme-org/example-repo/actions/runs/4"
)

// errRunsDown is a read of the failed runs that failed.
var errRunsDown = errors.New("the failed runs can't be read")

// fakeRuns answers the failed runs by their keys, or fails.
type fakeRuns struct {
	runs map[string]FailedRun
	err  error
}

func (f fakeRuns) FailedRun(_ context.Context, key string) (FailedRun, bool, error) {
	run, ok := f.runs[key]

	return run, ok, f.err
}

// withRuns gives the harness's launcher the failed runs above.
func (h *launchHarness) withRuns() {
	example := repo.Name{Owner: acmeOrg, Repo: exampleRepo}
	tagged := prompts.Run{
		ID: 4, URL: tagRunPage, Workflow: "Release", File: ".github/workflows/release.yml", Ref: "v1.4.3", OnTag: true,
		Event: "push", Jobs: []prompts.RunJob{{Name: "Publish", Step: "Upload"}},
	}

	h.cfg.FailedRuns = fakeRuns{runs: map[string]FailedRun{
		tagRun: {Repo: example, Run: tagged, Title: "Release failed on v1.4.3"},
		branchRun: {
			Repo: example, Run: prompts.Run{ID: 5, URL: "https://github.com/acme-org/example-repo/actions/runs/5", Workflow: "CI", Ref: "release/1.4"},
			Title: "CI failed on release/1.4", From: "release/1.4",
		},
		elsewhereRun: {Repo: repo.Name{Owner: acmeOrg, Repo: "other-repo"}, Run: tagged, Title: "Release failed on v1.4.3"},
		forkRun:      {Repo: example, Fork: "octo-user/example-repo", Run: tagged, Title: "Release failed on main"},
	}}
	h.withFacts(StoredRepo{Found: true, DefaultBranch: "main", ViewerPermission: "ADMIN"})
}

// runRequest asks to fix the failed run key on the harness's clone with the prompt nickname.
func (h *launchHarness) runRequest(t *testing.T, nickname, key string) RepoLaunchRequest {
	t.Helper()

	req := h.repoRequest(t)
	req.PromptID, req.Run = h.promptID(t, nickname), key

	return req
}

func TestLaunchRepoFixesAFailedRunOnATagFromTheDefaultBranch(t *testing.T) {
	t.Parallel()

	const task = "run-release-v1-4-3-20260314"

	h := newLaunchHarness(t)
	h.withRuns()

	res, script, prompt := h.launchRepo(t, h.runRequest(t, fixFailedRun, tagRun))
	assert.Equal(t, task, res.Worktree)
	assert.Equal(t, []WorktreeRequest{{
		Clone: h.clone, Remote: "origin", Owner: acmeOrg, Name: exampleRepo, DefaultBranch: "main", Task: task,
	}}, h.maker.ensures())
	assert.Contains(t, script, "'--name=Fix failed run · example-repo'")

	assert.Contains(t, prompt, "Fix the failed Release workflow run in acme-org/example-repo, on the tag v1.4.3.\n"+tagRunPage)
	assert.Contains(t, prompt, "What failed: Publish (at Upload).")
	assert.Contains(t, prompt, "You are in a fresh worktree, "+task+", on a branch of its own, made from main")
	assert.Contains(t, prompt, "`gh pr create --repo acme-org/example-repo --base main`")

	started := h.ledger.all()
	require.Len(t, started, 1)
	assert.Equal(t, "Release failed on v1.4.3", started[0].Title, "the notification finds its session by what failed")
	assert.Equal(t, tagRunPage, started[0].URL)
	assert.Empty(t, started[0].Kind)
	assert.Equal(t, task, started[0].Worktree)
}

func TestLaunchRepoFixesAFailedRunOnABranchFromThatBranch(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withRuns()

	preview, err := h.service().PreviewRepo(t.Context(), h.runRequest(t, fixFailedRun, branchRun))
	require.NoError(t, err)
	require.NotNil(t, preview.Worktree)
	assert.False(t, preview.Worktree.BaseFromSettings)

	_, _, prompt := h.launchRepo(t, h.runRequest(t, fixFailedRun, branchRun))

	asked := h.maker.ensures()
	require.Len(t, asked, 1)
	assert.Equal(t, "release/1.4", asked[0].DefaultBranch)
	assert.Contains(t, prompt, "made from release/1.4, so your changes")
	assert.Contains(t, prompt, "`gh pr create --repo acme-org/example-repo --base release/1.4`")
}

func TestARepositoryLaunchRefusesARunItCantFix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, prompt, run string
		reader            RunReader
		want              error
		words             string
	}{
		{
			name: "a prompt for failed runs with no run", prompt: fixFailedRun, want: ErrNoRun,
			words: "“Fix failed run” fixes a failed workflow run: launch it from the run's notification.",
		},
		{
			name: "a run with another prompt", prompt: upgradeDeps, run: tagRun, want: ErrNoRun,
			words: "“Upgrade deps” isn't a prompt for failed workflow runs. Pick one that is to fix this run.",
		},
		{
			name: "a run the app forgot", prompt: fixFailedRun, run: "acme-org/example-repo/99", want: ErrRunGone,
			words: "That failed run isn't at hand any more. Close this and open it from its notification again.",
		},
		{
			name: "another repository's run", prompt: fixFailedRun, run: elsewhereRun, want: ErrRunElsewhere,
			words: "That run is on acme-org/other-repo, not acme-org/example-repo.",
		},
		{
			name: "a fork's run", prompt: fixFailedRun, run: forkRun, want: ErrForkRun,
			words: "That run is on a branch of octo-user/example-repo, a fork, so it can't be fixed from here. Fix it " +
				"from its pull request.",
		},
		{name: "runs that can't be read", prompt: fixFailedRun, run: tagRun, reader: fakeRuns{err: errRunsDown}, want: errRunsDown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			h.withRuns()

			if tt.reader != nil {
				h.cfg.FailedRuns = tt.reader
			}

			svc, req := h.service(), h.runRequest(t, tt.prompt, tt.run)

			_, err := svc.LaunchRepo(t.Context(), req)
			require.ErrorIs(t, err, tt.want)

			if tt.words != "" {
				assert.Equal(t, tt.words, uierr.Message(err))
			}

			_, err = svc.ResolveRepo(t.Context(), req)
			require.ErrorIs(t, err, tt.want)

			_, err = svc.PreviewRepo(t.Context(), req)
			require.ErrorIs(t, err, tt.want)

			assert.Empty(t, h.maker.ensures(), "nothing is made")
			assert.Empty(t, h.ledger.all())
		})
	}

	t.Run("without a reader", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)

		_, err := h.service().LaunchRepo(t.Context(), h.runRequest(t, fixFailedRun, tagRun))
		require.ErrorIs(t, err, ErrRunGone)
	})
}
