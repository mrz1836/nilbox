package core

import (
	"context"
	"path/filepath"
	"slices"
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

// batchRig is a launcher wired to c's Security tab as core wires it (withSecurity), with the
// batch starter in its library, a terminal that opens every script, and worktrees made
// under a folder of their own, named as the worktree maker names a task's.
type batchRig struct {
	c       *Core
	cfg     launcher.Config
	opener  *scriptOpener
	service *launcher.Service
	prompt  int64
}

// newBatchRig is a batchRig over a seeded core, its code scanning alert open.
func newBatchRig(t *testing.T) *batchRig {
	t.Helper()

	c, _ := seedBound(t)
	home := testutil.RealTempDir(t)
	testutil.MakeClaudeDirs(t, home, ".claude", "projects/example-repo/.git")

	promptStore := prompts.NewStore(c.DB, nil)
	r := &batchRig{c: c, opener: &scriptOpener{id: terminal.ITerm2}}
	r.prompt = starterID(t, promptStore, prompts.StarterFixRepositoryAlerts)
	r.cfg = withSecurity(launcher.Config{
		Items:    launchItems{Store: inbox.NewStore(c.DB, nil)},
		Settings: settingsView[launcher.LaunchSettings]{settings: settings.NewService(c.DB, c.ProfileStore, home), part: launchSettings},
		Profiles: c.ProfileStore, Prompts: promptStore, Defaults: launchdefaults.NewStore(c.DB, nil), Git: originGit(),
		Finder:   testutil.Finder{Paths: map[string]string{claudeID: filepath.Join(home, "bin", claudeID)}},
		Registry: terminal.NewRegistry(r.opener), Paths: appdata.NewPaths(filepath.Join(t.TempDir(), "data")),
		Home: home, Worktrees: taskMaker{root: filepath.Join(home, "worktrees")}, Trust: trusters(home, nil),
	}, &launchAlerts{security: c.Security}, &securityClones{})
	r.service = launcher.NewService(r.cfg)

	return r
}

// request asks for a batch of the alerts keys on the seeded repository.
func (r *batchRig) request(keys ...string) launcher.RepoLaunchRequest {
	return launcher.RepoLaunchRequest{
		Repo: boundOwner + "/" + boundRepo, Dir: "~/projects/" + boundRepo, PromptID: r.prompt, Alerts: keys,
	}
}

// fixes are the seeded repository's fixes, each its kind, branch, and whether resolved.
func (r *batchRig) fixes(t *testing.T) []string {
	t.Helper()

	return testutil.Column[string](t, r.c.DB, `SELECT kind || ' ' || task_branch || ' ' || (closed_at IS NOT NULL)
		FROM security_fixes WHERE repo_owner = 'acme-org' AND repo_name = 'example-repo' ORDER BY id`)
}

// TestABatchLaunchedThroughCoresWiringClaimsItsAlerts launches a batch of the Security
// tab's open code scanning alert through the launcher wired as core wires it
// (withSecurity): its prompt holds the unit's line, and the batch is recorded with a claim
// on the alert, so a second launch of it is refused, its first's session at work or not.
func TestABatchLaunchedThroughCoresWiringClaimsItsAlerts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := newBatchRig(t)
	req := r.request(boundCodeAlert)

	preview, err := r.service.PreviewRepo(ctx, req)
	require.NoError(t, err)
	assert.Contains(t, preview.Prompt, "- [ ] [U1] Fix ", "the unit's line on the checklist")
	assert.Contains(t, preview.Prompt, " — 1 alert, worst low\n")

	res, err := r.service.LaunchRepo(ctx, req)
	require.NoError(t, err)
	require.Nil(t, res.Hold)
	require.Len(t, r.opener.opened(), 1, "the session started")
	assert.Empty(t, res.Notice, "and its batch was recorded")
	assert.Equal(t, "sec-example-repo-"+res.Worktree[len(res.Worktree)-8:], res.Worktree, "a batch's task names its repository")

	assert.Equal(t, []string{"batch worktree-" + res.Worktree + " 0"}, r.fixes(t))
	assert.Equal(t, []string{"code-scanning 2"}, testutil.Column[string](t, r.c.DB,
		`SELECT kind || ' ' || alert_number FROM security_fix_claims`), "a claim on the alert")

	// No session works in the batch's worktree here (it is idle, say): its claim holds all
	// the same, so a second launch of the alert, as a batch or alone, is refused.
	_, err = r.service.LaunchRepo(ctx, req)
	require.ErrorIs(t, err, secalerts.ErrBadBatch)
	assert.Equal(t, "Each fix ticked on acme-org/example-repo is already being handled, so there is nothing left to start.",
		uierr.Message(err))

	single := req
	single.PromptID, single.Alerts, single.Alert = starterID(t, prompts.NewStore(r.c.DB, nil), prompts.StarterFixCodeScanning),
		nil, boundCodeAlert
	_, err = r.service.LaunchRepo(ctx, single)
	require.ErrorIs(t, err, launcher.ErrAlertClaimed)
	assert.Equal(t, "The batch "+res.Worktree+" already took this alert on. Fix it alone once that batch is done with it.",
		uierr.Message(err))
	assert.Len(t, r.opener.opened(), 1, "neither started")
}

// stalePlans is a BatchReader that reads the alerts as the Security tab has them now, but
// plans the batch as it was planned before another launch recorded its own: the two
// launches raced.
type stalePlans struct {
	*launchAlerts

	plan launcher.PlannedBatch
}

func (s stalePlans) PlanBatch(context.Context, repo.Name, []string) (launcher.PlannedBatch, error) {
	return s.plan, nil
}

func TestOfTwoBatchLaunchesThatPlannedTheSameUnitsOneRecordsThem(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := newBatchRig(t)
	req := r.request(boundCodeAlert)
	name := repo.Name{Owner: boundOwner, Repo: boundRepo}

	// The second launch planned first, while the alert was free...
	planned, err := (&launchAlerts{security: r.c.Security}).PlanBatch(ctx, name, []string{boundCodeAlert})
	require.NoError(t, err)

	// ...then the first recorded it.
	first, err := r.service.LaunchRepo(ctx, req)
	require.NoError(t, err)

	cfg := r.cfg
	cfg.Batches = stalePlans{launchAlerts: &launchAlerts{security: r.c.Security}, plan: planned}

	second, err := launcher.NewService(cfg).LaunchRepo(ctx, req)
	require.NoError(t, err, "its session started before its record")
	assert.Len(t, r.opener.opened(), 2)
	assert.Equal(t, "The session started, but the Security tab didn't record its fix: The batch "+first.Worktree+
		" already took on some of these fixes, so this one isn't recorded. Its rows won't follow this session.",
		second.Notice)

	assert.Equal(t, []string{"batch worktree-" + first.Worktree + " 0"}, r.fixes(t), "one batch recorded")
	assert.Equal(t, []string{"code-scanning 2"}, testutil.Column[string](t, r.c.DB,
		`SELECT kind || ' ' || alert_number FROM security_fix_claims`), "its claim alone")
}

func TestPassTwoOfABatchTheSameDayTakesATaskOfItsOwn(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := newBatchRig(t)

	// A second code scanning alert, of another rule: pass 2's unit.
	_, err := r.c.DB.ExecContext(ctx, `INSERT INTO security_alerts (repo_owner, repo_name, kind, number, severity,
		group_key, first_seen_at, last_seen_at) VALUES ('acme-org', 'example-repo', 'code-scanning', 4, 'low',
		'CodeQL/go/b', ?, ?)`, time.Now(), time.Now())
	require.NoError(t, err)

	pass1, err := r.service.LaunchRepo(ctx, r.request(boundCodeAlert))
	require.NoError(t, err)

	// Pass 1's pull request merged and its branch was deleted: the clone has no such branch
	// (the fake maker never had one), but the Security tab still follows pass 1 by it.
	pass2, err := r.service.LaunchRepo(ctx, r.request("code-scanning:acme-org/example-repo#4"))
	require.NoError(t, err)
	assert.Empty(t, pass2.Notice, "recorded")
	assert.Equal(t, pass1.Worktree+"-2", pass2.Worktree, "the task pass 1 was recorded under is taken")

	assert.Equal(t, []string{
		"batch worktree-" + pass1.Worktree + " 0", "batch worktree-" + pass2.Worktree + " 0",
	}, r.fixes(t), "both followed, neither replaced")
	assert.Equal(t, []string{"code-scanning 2", "code-scanning 4"}, testutil.Column[string](t, r.c.DB,
		`SELECT kind || ' ' || alert_number FROM security_fix_claims ORDER BY id`))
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
