package core

import (
	"path/filepath"
	"slices"
	"testing"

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
	"github.com/mrz1836/nilbox/internal/uierr"
)

// boundCodeAlert is the key of the open code scanning alert seedSecurity stores.
const boundCodeAlert = "code-scanning:acme-org/example-repo#2"

// starterID is the ID of the copy of the starter key in c's library, added when it holds
// none.
func starterID(t *testing.T, store *prompts.Store, key string) int64 {
	t.Helper()

	ctx := t.Context()

	library, err := store.Library(ctx)
	require.NoError(t, err)

	is := func(p prompts.Prompt) bool { return p.StarterKey == key }
	if !slices.ContainsFunc(library.Prompts, is) {
		_, err = prompts.NewService(prompts.Config{Store: store}).AddStarter(ctx, key)
		require.NoError(t, err)

		library, err = store.Library(ctx)
		require.NoError(t, err)
	}

	i := slices.IndexFunc(library.Prompts, is)
	require.GreaterOrEqual(t, i, 0)

	return library.Prompts[i].ID
}

// TestABatchLaunchedThroughCoresWiringClaimsItsAlerts launches a batch of the Security
// tab's open code scanning alert through the launcher wired as core wires it
// (withSecurity): its prompt holds the unit's line, and the batch is recorded with a claim
// on the alert, so a second batch of it is refused.
func TestABatchLaunchedThroughCoresWiringClaimsItsAlerts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	c, _ := seedBound(t)
	home := testutil.RealTempDir(t)
	testutil.MakeClaudeDirs(t, home, ".claude", "projects/example-repo/.git")

	promptStore := prompts.NewStore(c.DB, nil)
	batch := starterID(t, promptStore, prompts.StarterFixRepositoryAlerts)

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
	service := launcher.NewService(cfg)

	req := launcher.RepoLaunchRequest{
		Repo: boundOwner + "/" + boundRepo, Dir: "~/projects/" + boundRepo, PromptID: batch, Alerts: []string{boundCodeAlert},
	}

	preview, err := service.PreviewRepo(ctx, req)
	require.NoError(t, err)
	assert.Contains(t, preview.Prompt, "- [ ] [U1] Fix ", "the unit's line on the checklist")
	assert.Contains(t, preview.Prompt, " — 1 alert, worst low\n")

	res, err := service.LaunchRepo(ctx, req)
	require.NoError(t, err)
	require.Nil(t, res.Hold)
	require.Len(t, opener.opened(), 1, "the session started")
	assert.Empty(t, res.Notice, "and its batch was recorded")
	assert.Equal(t, "sec-example-repo-"+res.Worktree[len(res.Worktree)-8:], res.Worktree, "a batch's task names its repository")

	assert.Equal(t, []string{"batch batch:worktree-" + res.Worktree}, testutil.Column[string](t, c.DB,
		`SELECT kind || ' ' || group_key FROM security_fixes WHERE repo_owner = 'acme-org' AND repo_name = 'example-repo'`))
	assert.Equal(t, []string{"code-scanning 2"}, testutil.Column[string](t, c.DB,
		`SELECT kind || ' ' || alert_number FROM security_fix_claims`), "a claim on the alert")

	// No session works in the batch's worktree here, so its unit is still to do: only a
	// session at work there makes it read Fixing, and leaves it out of another batch.
	_, err = service.ResolveRepo(ctx, req)
	require.NoError(t, err)
}

func TestLaunchAlertsReadsABatchsAlertsAndUnits(t *testing.T) {
	t.Parallel()

	c, _ := seedBound(t)
	reader := &launchAlerts{security: c.Security}
	name := repo.Name{Owner: boundOwner, Repo: boundRepo}

	found, err := reader.OpenAlerts(t.Context(), []string{boundCodeAlert, "code-scanning:acme-org/example-repo#99"})
	require.NoError(t, err)
	require.Len(t, found, 2)
	assert.True(t, found[0].Found)
	assert.Equal(t, prompts.AlertCodeScanning, found[0].Alert.Kind)
	assert.Equal(t, name, found[0].Repo)
	assert.False(t, found[1].Found, "an alert not open")

	plan, err := reader.PlanBatch(t.Context(), name, []string{boundCodeAlert})
	require.NoError(t, err)
	require.Len(t, plan.Units, 1)
	assert.Equal(t, []string{boundCodeAlert}, plan.Units[0].Alerts)
	assert.Equal(t, prompts.AlertCodeScanning, plan.Units[0].Line.Kind)
	assert.Equal(t, 1, plan.Units[0].Line.Alerts)
	assert.NotNil(t, plan.LeftOut)

	_, err = reader.PlanBatch(t.Context(), name, []string{boundSecretAlert})
	require.ErrorIs(t, err, secalerts.ErrBadBatch, "a leaked secret, set aside besides, is in no batch")

	none := &launchAlerts{}
	found, err = none.OpenAlerts(t.Context(), []string{boundCodeAlert})
	require.NoError(t, err)
	assert.Equal(t, []launcher.FoundAlert{{}}, found, "no Security tab to read: nothing open")

	_, err = none.PlanBatch(t.Context(), name, []string{boundCodeAlert})
	require.ErrorIs(t, err, secalerts.ErrBadBatch)
	assert.Equal(t, "Security alerts are off, so there is nothing to fix.", uierr.Message(err))

	require.NoError(t, none.RecordFix(t.Context(), launcher.StartedFix{Units: []launcher.StartedUnit{{Key: "x"}}}),
		"no Security tab, nothing to record")
}

func TestPromptUnitNamesWhatEachKindOfUnitChanges(t *testing.T) {
	t.Parallel()

	bump := promptUnit(secalerts.Unit{
		Kind: secalerts.KindDependabot, Severity: secalerts.SeverityHigh, Ecosystem: "NPM", Package: "lodash",
		Manifest: "web/package.json", To: "4.17.21", AtLeast: []string{}, Files: []string{"ignored"}, Rule: "ignored",
		Alerts: make([]secalerts.UnitAlert, 6), Clones: make([]secalerts.UnitClone, 1),
	})
	assert.Equal(t, prompts.FixUnit{
		Kind: prompts.AlertDependabot, Severity: string(secalerts.SeverityHigh), Alerts: 6, Clones: 1, Package: "lodash", Ecosystem: "NPM",
		Manifest: "web/package.json", To: "4.17.21", AtLeast: []string{},
	}, bump)

	rule := promptUnit(secalerts.Unit{
		Kind: secalerts.KindCodeScanning, Severity: secalerts.SeverityMedium, Tool: "CodeQL", Rule: "go/sql-injection",
		Places: 14, Files: []string{"query.go", "report.go"}, Package: "ignored", Alerts: make([]secalerts.UnitAlert, 14),
	})
	assert.Equal(t, prompts.FixUnit{
		Kind: prompts.AlertCodeScanning, Severity: string(secalerts.SeverityMedium), Alerts: 14, Rule: "go/sql-injection", Tool: "CodeQL",
		Places: 14, Files: []string{"query.go", "report.go"},
	}, rule)

	assert.Equal(t, []string{"dependabot:acme-org/example-repo#1", "dependabot:acme-org/example-repo@GHSA-xxxx-xxxx-xxxx"},
		unitAlertKeys(secalerts.Unit{
			Alerts: []secalerts.UnitAlert{{Key: "dependabot:acme-org/example-repo#1"}},
			Clones: []secalerts.UnitClone{{Blast: secalerts.Blast{Key: "dependabot:acme-org/example-repo@GHSA-xxxx-xxxx-xxxx"}}},
		}))
}
