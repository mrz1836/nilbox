package launcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// errFixStore is a record of a fix that couldn't be stored.
var errFixStore = errors.New("the fix couldn't be recorded")

// fakeFixes records each fix the launches start, or fails: the first fails times, or every
// one with err.
type fakeFixes struct {
	mu    sync.Mutex
	fixes []StartedFix
	err   error
	fails int
}

func (f *fakeFixes) RecordFix(_ context.Context, fix StartedFix) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.fixes = append(f.fixes, fix)

	if f.fails > 0 {
		f.fails--

		return errFixStore
	}

	return f.err
}

// all returns a copy of the fixes recorded.
func (f *fakeFixes) all() []StartedFix {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]StartedFix(nil), f.fixes...)
}

// withFixes has the harness's launcher record the fixes it starts in a fake, which it
// returns.
func (h *launchHarness) withFixes() *fakeFixes {
	fixes := &fakeFixes{}
	h.cfg.Fixes = fixes

	return fixes
}

func TestAFixStartsInATaskNamedForWhatFixesItsAlert(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, starter, alert, task string }{
		{"a Go module", "Fix security alert", dependabotAlert, "sec-net-20260314"},
		{"a CodeQL rule", "Fix code scanning", codeAlert, "sec-clear-text-logging-20260314"},
		{"a secret's type", "Remove leaked secret", secretAlert, "sec-github-personal-access-20260314"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			h.withAlerts(t)

			req := h.alertRequest(t, tt.starter, tt.alert)

			preview, err := h.service().PreviewRepo(t.Context(), req)
			require.NoError(t, err)
			require.NotNil(t, preview.Worktree)
			assert.Equal(t, tt.task, preview.Worktree.Name, "the preview names the worktree the fix makes")
			assert.Equal(t, "worktree-"+tt.task, preview.Worktree.Branch)

			res, _, prompt := h.launchRepo(t, req)
			assert.Equal(t, tt.task, res.Worktree)
			assert.True(t, strings.HasPrefix(filepath.Base(res.ScriptPath), "repo-20260314-"),
				"its files are named for the task's day, so the seven-day pruning takes them")
			assert.Contains(t, prompt, tt.task, "the prompt names the worktree made")
			assert.Equal(t, tt.task, h.maker.ensures()[0].Task)
		})
	}
}

func TestAFixOfALongNamedAlertKeepsItsTaskShort(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)

	long := exampleAlerts()[dependabotAlert]
	long.Alert.Package = "github.com/acme-org/an-exceedingly-long-module-name/internal/transport/http2-server-implementation"
	code := exampleAlerts()[codeAlert]
	code.Alert.Rule = "js/insecure-randomness-used-for-a-security-sensitive-token"

	h.cfg.Alerts = fakeAlerts{open: map[string]OpenAlert{dependabotAlert: long, codeAlert: code}}

	res, _, _ := h.launchRepo(t, h.alertRequest(t, "Fix security alert", dependabotAlert))
	assert.Equal(t, "sec-http2-server-20260314", res.Worktree)

	res, _, _ = h.launchRepo(t, h.alertRequest(t, "Fix code scanning", codeAlert))
	assert.Equal(t, "sec-insecure-randomness-used-20260314", res.Worktree)
	assert.LessOrEqual(t, len(res.Worktree), maxTaskLen)
}

func TestASecondFixOfTheSameAlertTakesTheNextName(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	fixes := h.withFixes()

	req := h.alertRequest(t, "Fix security alert", dependabotAlert)

	first, _, _ := h.launchRepo(t, req)
	second, _, prompt := h.launchRepo(t, req)

	assert.Equal(t, "sec-net-20260314", first.Worktree)
	assert.Equal(t, "sec-net-20260314-2", second.Worktree, "the maker passes the name taken for the next free one")
	assert.Contains(t, prompt, "sec-net-20260314-2")

	got := fixes.all()
	require.Len(t, got, 2)
	assert.Equal(t, "worktree-sec-net-20260314-2", got[1].Branch, "each recorded under the branch its worktree took")
	assert.Equal(t, h.taskWorktree("sec-net-20260314-2"), got[1].Worktree)
}

func TestAFixThatStartsIsRecordedWithItsWorktree(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	fixes := h.withFixes()

	res, err := h.service().LaunchRepo(t.Context(), h.alertRequest(t, "Fix security alert", dependabotAlert))
	require.NoError(t, err)
	require.Nil(t, res.Hold)

	got := fixes.all()
	require.Len(t, got, 1)
	assert.Equal(t, StartedFix{
		Alert: dependabotAlert, Branch: "worktree-sec-net-20260314", Worktree: h.taskWorktree("sec-net-20260314"),
		At: fixedNow(),
	}, got[0], "the worktree's absolute folder, which the rows find its session by")
	assert.Empty(t, res.Notice)
	assert.True(t, filepath.IsAbs(got[0].Worktree))
	assert.Equal(t, "~/projects/."+brand.Slug+"/worktrees/example-repo/sec-net-20260314", res.Dir,
		"the window's own, with ~")
}

func TestAFixHeldBackAsItStartsRemovesItsWorktreeAndRecordsNothing(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	fixes := h.withFixes()
	discarded := &[]Worktree{}
	h.cfg.Worktrees = runningSoonMaker{
		fakeMaker: h.maker, discarded: discarded,
		appear: func() { h.ledger.setRunning(h.runningIn("s1", "sec-net-20260314")) },
	}

	res, err := h.service().LaunchRepo(t.Context(), h.alertRequest(t, "Fix security alert", dependabotAlert))
	require.NoError(t, err)
	require.NotNil(t, res.Hold, "a session started in its new worktree since the plan")
	assert.Equal(t, HoldRunning, res.Hold.Reason)
	require.Len(t, *discarded, 1, "the worktree it made, which no session started in")
	assert.Equal(t, h.taskWorktree("sec-net-20260314"), (*discarded)[0].Path)
	assert.Empty(t, fixes.all(), "nothing started, so no fix is recorded")
	assert.Empty(t, h.iterm.opened)
	assert.Empty(t, h.ledger.all())
}

func TestOnlyAFixThatStartsIsRecorded(t *testing.T) {
	t.Parallel()

	t.Run("an upgrade", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		fixes := h.withFixes()

		h.launchRepo(t, h.repoRequest(t))
		assert.Empty(t, fixes.all(), "a repository's launch with no alert is no fix")
	})

	t.Run("a fix held back", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		h.withAlerts(t)
		fixes := h.withFixes()
		h.ledger.setRunning(h.runningIn("s1", "sec-net-20260314"))

		res, err := h.service().LaunchRepo(t.Context(), h.alertRequest(t, "Fix security alert", dependabotAlert))
		require.NoError(t, err)
		require.NotNil(t, res.Hold)
		assert.Equal(t, HoldRunning, res.Hold.Reason)
		assert.Empty(t, fixes.all(), "nothing started, so nothing is recorded")

		req := h.alertRequest(t, "Fix security alert", dependabotAlert)
		req.Alongside = res.Hold.Key
		h.launchRepo(t, req)
		assert.Len(t, fixes.all(), 1, "confirmed, it starts and is recorded")
	})

	t.Run("a fix whose terminal failed", func(t *testing.T) {
		t.Parallel()

		h := newLaunchHarness(t)
		h.withAlerts(t)
		fixes := h.withFixes()
		h.iterm.err = errOpen

		_, err := h.service().LaunchRepo(t.Context(), h.alertRequest(t, "Fix security alert", dependabotAlert))
		require.ErrorIs(t, err, errOpen)
		assert.Empty(t, fixes.all())
	})
}

func TestAFixWhoseRecordFailsStillStartsAndSaysSo(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	fixes := h.withFixes()
	fixes.err = errFixStore

	res, _, _ := h.launchRepo(t, h.alertRequest(t, "Fix security alert", dependabotAlert))
	assert.Equal(t, "sec-net-20260314", res.Worktree, "the session started")
	assert.Len(t, fixes.all(), 2, "the record is tried once more")
	assert.Equal(t, unrecordedFix, res.Notice, "and the launch says it couldn't be recorded")
	assert.Contains(t, res.Notice, "couldn't record it")
}

func TestAFixWhoseRecordFailsOnceIsRecordedOnTheSecondTry(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	fixes := h.withFixes()
	fixes.fails = 1

	res, _, _ := h.launchRepo(t, h.alertRequest(t, "Fix security alert", dependabotAlert))
	assert.Len(t, fixes.all(), 2)
	assert.Empty(t, res.Notice, "recorded on the second try: nothing to say")
}

func TestAnUnrecordedFixKeepsWhatItsWorktreeWorkedAround(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	fixes := h.withFixes()
	fixes.err = errFixStore
	h.maker.notice = "The default branch couldn't be fetched, so it starts from the last one fetched."

	res, _, _ := h.launchRepo(t, h.alertRequest(t, "Fix security alert", dependabotAlert))
	assert.Equal(t, h.maker.notice+" "+unrecordedFix, res.Notice)
}

func TestAFixOfASampleAlertIsRefused(t *testing.T) {
	t.Parallel()

	for call, run := range repoCalls() {
		t.Run(call, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			h.withAlerts(t)
			fixes := h.withFixes()

			sample := exampleAlerts()
			open := sample[dependabotAlert]
			open.Sample = true
			sample[dependabotAlert] = open
			h.cfg.Alerts = fakeAlerts{open: sample}

			err := run(t.Context(), h.service(), h.alertRequest(t, "Fix security alert", dependabotAlert))
			require.ErrorIs(t, err, ErrSampleAlert)
			assert.Equal(t, "Fix is off on sample alerts: their repositories are samples, not yours.", uierr.Message(err))
			assert.Empty(t, h.iterm.opened, "nothing starts")
			assert.Empty(t, h.maker.ensures(), "no worktree is made")
			assert.Empty(t, fixes.all())
		})
	}
}

func TestResolveReposResolvesEachRepositoryOnItsOwnDefaults(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)

	other := filepath.Join(h.root, "other-repo")
	makeRepoDir(t, other)
	h.git.remotes[other] = "remote.origin.url https://github.com/octo-org/other-repo.git\n"
	require.NoError(t, os.MkdirAll(filepath.Join(h.root, "taken-repo"), 0o700))
	h.saveDefaults(t, launchdefaults.Input{Owner: "octo-org", Profiles: map[agent.ID]string{agent.Claude: "work"}})

	h.cfg.RepoFacts = fakeRepoFacts{facts: map[string]StoredRepo{
		"acme-org/archived-repo": {Found: true, Archived: true},
	}}

	got, err := h.service().ResolveRepos(t.Context(), RepoTargetsRequest{
		Repos: []string{
			exampleOwner, "octo-org/other-repo", "octo-org/pinned-repo", "acme-org/taken-repo", "acme-org/archived-repo",
			"not a name",
		},
		PromptID: h.promptID(t, "Fix security alert"),
	})
	require.NoError(t, err)
	require.Len(t, got, 6)

	assert.Equal(t, CloneTarget{Repo: exampleOwner, Cloned: true, Dir: "~/projects/example-repo"}, got[0].Clone)
	require.NotNil(t, got[0].Resolution)
	assert.Equal(t, profiles.DefaultName, got[0].Resolution.Profile.Value)
	assert.Equal(t, SourceApp, got[0].Resolution.Profile.Source, "the app's default profile")
	assert.Equal(t, "Fix security alert", got[0].Resolution.Prompt.Nickname)
	assert.Empty(t, got[0].Problem)

	assert.True(t, got[1].Clone.Cloned)
	require.NotNil(t, got[1].Resolution)
	assert.Equal(t, "work", got[1].Resolution.Profile.Value, "its org's profile, never the dialog's")
	assert.Equal(t, SourceOrg, got[1].Resolution.Profile.Source)

	assert.Equal(t, CloneTarget{
		Repo: "octo-org/pinned-repo", Dir: "~/projects/pinned-repo", Where: "~/projects",
	}, got[2].Clone, "not cloned: where Clone it would make it")
	require.NotNil(t, got[2].Resolution, "a repository with no clone still resolves")
	assert.Equal(t, "work", got[2].Resolution.Profile.Value)

	assert.True(t, got[3].Clone.Taken, "something is already where its clone would go")

	assert.Nil(t, got[4].Resolution)
	assert.Equal(t, "GitHub says acme-org/archived-repo is archived, so nothing can be pushed to it.", got[4].Problem)

	assert.Nil(t, got[5].Resolution)
	assert.Equal(t, `"not a name" isn't a GitHub repository's name.`, got[5].Problem)

	codex, err := h.service().ResolveRepos(t.Context(), RepoTargetsRequest{
		Repos: []string{"octo-org/other-repo"}, PromptID: h.promptID(t, "Fix security alert"), Agent: agent.Codex,
	})
	require.NoError(t, err)
	require.NotNil(t, codex[0].Resolution)
	assert.Equal(t, agent.Codex, codex[0].Resolution.Agent.ID, "the dialog's agent, the launch menu's layer")
	assert.Equal(t, profiles.DefaultName, codex[0].Resolution.Profile.Value, "Codex's own profile there, none chosen")

	for _, argv := range h.git.recorded() {
		assert.True(t, allowedGitArgv(argv), "only the remote lookups: %q", argv)
	}

	assert.Empty(t, h.maker.ensures())
	assert.Empty(t, h.iterm.opened)
}

func TestResolveReposRefusesWhatCantBeResolved(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)

	got, err := h.service().ResolveRepos(t.Context(), RepoTargetsRequest{
		Repos: []string{exampleOwner}, PromptID: 99_999,
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Nil(t, got[0].Resolution)
	assert.NotEmpty(t, got[0].Problem, "a prompt that is gone says so on the repository")

	empty, err := h.service().ResolveRepos(t.Context(), RepoTargetsRequest{PromptID: h.promptID(t, upgradeDeps)})
	require.NoError(t, err)
	assert.NotNil(t, empty)
	assert.Empty(t, empty)

	_, err = h.service().ResolveRepos(t.Context(), RepoTargetsRequest{Repos: make([]string, maxRepoTargets+1)})
	require.ErrorIs(t, err, ErrTooManyRepos)
}

// brokenFacts can't read what the inbox stored of one repository, and knows nothing of the
// rest.
type brokenFacts struct{ broken string }

func (b brokenFacts) RepoFacts(_ context.Context, name repo.Name) (StoredRepo, error) {
	if name.Key() == b.broken {
		return StoredRepo{}, errFixStore
	}

	return StoredRepo{}, nil
}

func TestResolveReposSaysWhatCantBeReadOfOneRepositoryOnItsOwnTarget(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)
	h.cfg.RepoFacts = brokenFacts{broken: "acme-org/broken-repo"}

	got, err := h.service().ResolveRepos(t.Context(), RepoTargetsRequest{
		Repos: []string{"acme-org/broken-repo", exampleOwner}, PromptID: h.promptID(t, "Fix security alert"),
	})
	require.NoError(t, err, "one repository that can't be read fails none of the others")
	require.Len(t, got, 2)
	assert.Nil(t, got[0].Resolution)
	assert.Contains(t, got[0].Problem, "Read what the inbox knows of acme-org/broken-repo")
	assert.NotNil(t, got[1].Resolution)
	assert.Empty(t, got[1].Problem)
}

// TestAFixsTaskMatchesWhatItsPlanTakes keeps the launcher's check of a task in step with
// the names a fix's task takes.
func TestAFixsTaskMatchesWhatItsPlanTakes(t *testing.T) {
	t.Parallel()

	for _, task := range []string{
		"deps-20260314", "sec-net-20260314", "sec-sdk-v2-20260314",
		prompts.AlertTask(prompts.Alert{Kind: prompts.AlertCodeScanning, Rule: strings.Repeat("ab-", 30)}, "20260314"),
	} {
		assert.True(t, validTask(task), task)
	}

	for _, task := range []string{
		"sec-20260314", "sec--20260314", "sec-Net-20260314", "sec-net-2026031", "fix-net-20260314",
		"sec-" + strings.Repeat("a", prompts.MaxAlertSlug+1) + "-20260314", "sec-net-20260314-2",
	} {
		assert.False(t, validTask(task), task)
	}
}
