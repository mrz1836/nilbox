package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestTheSecurityTabsKindsAreThePromptLibrarys(t *testing.T) {
	t.Parallel()

	kinds := make([]prompts.AlertKind, 0, len(secalerts.Kinds()))
	for _, k := range secalerts.Kinds() {
		kinds = append(kinds, prompts.AlertKind(k))
	}

	assert.Equal(t, prompts.AlertKinds(), kinds, "an alert's kind is named alike in both, in the same order")
}

func TestPromptAlertFillsInEachKindOfAlertFromItsCard(t *testing.T) {
	t.Parallel()

	dependabot := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindDependabot, Owner: boundOwner, Name: boundRepo,
		Alert: secalerts.Alert{
			URL: "https://github.com/acme-org/example-repo/security/dependabot/7", Severity: secalerts.SeverityHigh,
			ManifestPath: "go.mod", Requirements: "= 0.30.0",
		},
		Advisory: &secalerts.Advisory{
			GHSA: "GHSA-2c6m-9xrv-q8fj", CVEs: []string{"CVE-2026-1", "CVE-2026-2"}, Package: "golang.org/x/net",
			Ecosystem: "Go", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0",
		},
	})
	assert.Equal(t, prompts.Alert{
		Kind: prompts.AlertDependabot, URL: "https://github.com/acme-org/example-repo/security/dependabot/7",
		Severity: "high", Advisory: "GHSA-2c6m-9xrv-q8fj", CVE: "CVE-2026-1, CVE-2026-2", Package: "golang.org/x/net",
		Ecosystem: "Go", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0", ManifestPath: "go.mod",
		Requires: "0.30.0",
	}, dependabot, "GitHub's = left off an exact version")

	code := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindCodeScanning,
		Alert: secalerts.Alert{
			Severity: secalerts.SeverityMedium, Message: "Sensitive data flows to a log.",
			Location: &secalerts.Location{Path: "internal/auth/login.go", StartLine: 42, EndLine: 44},
		},
		Rule: &secalerts.Rule{Tool: "CodeQL", ID: "go/clear-text-logging", Name: "Clear-text logging"},
	})
	assert.Equal(t, prompts.Alert{
		Kind: prompts.AlertCodeScanning, Severity: "medium", Rule: "go/clear-text-logging", Tool: "CodeQL",
		Message: "Sensitive data flows to a log.", Location: "internal/auth/login.go:42-44",
	}, code)

	secret := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindSecretScanning,
		Alert:  secalerts.Alert{Severity: secalerts.SeverityCritical, Location: &secalerts.Location{Path: ".env"}},
		Secret: &secalerts.Secret{Type: "password", Generic: true},
	})
	assert.Equal(t, prompts.Alert{
		Kind: prompts.AlertSecretScanning, Severity: "critical", Location: ".env", SecretType: "password",
	}, secret, "a type with no name for people is named as GitHub keys it, and a generic one has no provider")

	blast := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindDependabot, NoAlert: true,
		Alert: secalerts.Alert{URL: "https://github.com/advisories/GHSA-2c6m-9xrv-q8fj", Severity: secalerts.SeverityHigh},
	})
	assert.True(t, blast.NoAlert, "a row the clones alone raise has no alert behind it")
	assert.Equal(t, "https://github.com/advisories/GHSA-2c6m-9xrv-q8fj", blast.URL, "its page is the advisory's")
}

func TestLaunchAlertsReadsTheSecurityTabsOpenAlert(t *testing.T) {
	t.Parallel()

	c, _ := seedBound(t)
	reader := &launchAlerts{security: c.Security}

	open, found, err := reader.OpenAlert(t.Context(), "code-scanning:acme-org/example-repo#2")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, launcher.OpenAlert{
		Repo:  repo.Name{Owner: boundOwner, Repo: boundRepo},
		Alert: prompts.Alert{Kind: prompts.AlertCodeScanning, Severity: "low"},
	}, open)

	_, found, err = reader.OpenAlert(t.Context(), "code-scanning:acme-org/example-repo#99")
	require.NoError(t, err)
	assert.False(t, found, "an alert not open")

	_, found, err = (&launchAlerts{}).OpenAlert(t.Context(), "code-scanning:acme-org/example-repo#2")
	require.NoError(t, err)
	assert.False(t, found, "no Security tab to read")
}

func TestLaunchAlertsRecordsEachFixThatStarts(t *testing.T) {
	t.Parallel()

	c, _ := seedBound(t)
	reader := &launchAlerts{security: c.Security}
	worktree := filepath.Join(t.TempDir(), "sec-clear-text-logging-20261128")
	at := time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC)

	require.NoError(t, reader.RecordFix(t.Context(), launcher.StartedFix{
		Alert: "code-scanning:acme-org/example-repo#2", Branch: "worktree-sec-clear-text-logging-20261128",
		Worktree: worktree, At: at,
	}))

	var kind, group, branch, dir string

	require.NoError(t, c.DB.QueryRowContext(t.Context(),
		`SELECT kind, group_key, task_branch, worktree FROM security_fixes WHERE repo_owner = ? AND repo_name = ?`,
		boundOwner, boundRepo).Scan(&kind, &group, &branch, &dir))
	assert.Equal(t, string(secalerts.KindCodeScanning), kind)
	assert.NotEmpty(t, group, "the card's group, read from the stored alert")
	assert.Equal(t, "worktree-sec-clear-text-logging-20261128", branch)
	assert.Equal(t, worktree, dir)

	require.NoError(t, (&launchAlerts{}).RecordFix(t.Context(), launcher.StartedFix{Alert: "x"}),
		"no Security tab, nothing to record")
}

// taskMaker makes a repository's launch's task worktree under root, on its own branch, and
// records what it was asked.
type taskMaker struct {
	root string
}

func (m taskMaker) PlanWorktree(_ context.Context, req launcher.WorktreeRequest) (launcher.Worktree, error) {
	return m.task(req), nil
}

func (m taskMaker) EnsureWorktree(_ context.Context, req launcher.WorktreeRequest) (launcher.Worktree, error) {
	wt := m.task(req)

	return wt, os.MkdirAll(wt.Path, 0o700)
}

// task is the task worktree req asks for: under its base, or, as the worktree maker names
// one, the first of <base>-2, <base>-3, and on that req.Taken doesn't name.
func (m taskMaker) task(req launcher.WorktreeRequest) launcher.Worktree {
	name := req.Task
	for n := 2; slices.Contains(req.Taken, name); n++ {
		name = req.Task + "-" + strconv.Itoa(n)
	}

	return launcher.Worktree{
		Path: filepath.Join(m.root, name), Branch: "worktree-" + name, Action: launcher.WorktreeCreate,
		Base: "origin/main", Task: name, DefaultBranch: "main",
	}
}

// TestAFixLaunchedThroughCoresWiringIsRecordedOnTheSecurityTab launches a fix of a security
// alert through the launcher wired as core wires it to the Security tab (withSecurity), and
// finds its record in security_fixes: the alert read, the task's branch, and its absolute
// worktree.
func TestAFixLaunchedThroughCoresWiringIsRecordedOnTheSecurityTab(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	c, _ := seedBound(t)
	home := testutil.RealTempDir(t)
	testutil.MakeClaudeDirs(t, home, ".claude", "projects/example-repo/.git")

	promptStore := prompts.NewStore(c.DB, nil)
	library, err := promptStore.Library(ctx)
	require.NoError(t, err)

	i := slices.IndexFunc(library.Prompts, func(p prompts.Prompt) bool { return p.StarterKey == prompts.StarterFixCodeScanning })
	if i < 0 {
		_, err = prompts.NewService(prompts.Config{Store: promptStore}).AddStarter(ctx, prompts.StarterFixCodeScanning)
		require.NoError(t, err)

		library, err = promptStore.Library(ctx)
		require.NoError(t, err)

		i = slices.IndexFunc(library.Prompts, func(p prompts.Prompt) bool { return p.StarterKey == prompts.StarterFixCodeScanning })
	}

	require.GreaterOrEqual(t, i, 0)

	opener := &scriptOpener{id: terminal.ITerm2}
	worktrees := filepath.Join(home, "worktrees")
	cfg := withSecurity(launcher.Config{
		Items:    launchItems{Store: inbox.NewStore(c.DB, nil)},
		Settings: settingsView[launcher.LaunchSettings]{settings: settings.NewService(c.DB, c.ProfileStore, home), part: launchSettings},
		Profiles: c.ProfileStore, Prompts: promptStore, Defaults: launchdefaults.NewStore(c.DB, nil), Git: originGit(),
		Finder:   testutil.Finder{Paths: map[string]string{claudeID: filepath.Join(home, "bin", claudeID)}},
		Registry: terminal.NewRegistry(opener), Paths: appdata.NewPaths(filepath.Join(t.TempDir(), "data")),
		Home: home, Worktrees: taskMaker{root: worktrees}, Trust: trusters(home, nil),
	}, &launchAlerts{security: c.Security}, &securityClones{})

	res, err := launcher.NewService(cfg).LaunchRepo(ctx, launcher.RepoLaunchRequest{
		Repo: boundOwner + "/" + boundRepo, Dir: "~/projects/" + boundRepo, PromptID: library.Prompts[i].ID,
		Alert: "code-scanning:acme-org/example-repo#2",
	})
	require.NoError(t, err)
	require.Nil(t, res.Hold)
	require.Len(t, opener.opened(), 1, "the session started")
	assert.Empty(t, res.Notice, "and its fix was recorded")

	var kind, group, branch, dir string

	require.NoError(t, c.DB.QueryRowContext(ctx,
		`SELECT kind, group_key, task_branch, worktree FROM security_fixes WHERE repo_owner = ? AND repo_name = ?`,
		boundOwner, boundRepo).Scan(&kind, &group, &branch, &dir))
	assert.Equal(t, string(secalerts.KindCodeScanning), kind)
	assert.Equal(t, "CodeQL/go/a", group, "the alert's card")
	assert.Equal(t, "worktree-"+res.Worktree, branch)
	assert.True(t, strings.HasPrefix(res.Worktree, "sec-"), "a fix's task: %s", res.Worktree)
	assert.Equal(t, filepath.Join(worktrees, res.Worktree), dir, "the worktree's absolute folder")
}
