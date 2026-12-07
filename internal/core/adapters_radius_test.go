package core

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/manifests"
	"github.com/mrz1836/nilbox/internal/menubar"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// radiusGHSA is the Go advisory open on radiusOther alone, which the bound repository's
// clone requires a version of.
const radiusGHSA = "GHSA-bbbb-cccc-dddd"

// radiusCard is the card of the advisory's package, golang.org/x/net.
const radiusCard = "dependabot:go/golang.org/x/net"

// radiusOther is the repository the advisory's one alert is on.
func radiusOther() repo.Name {
	return repo.Name{Owner: boundOwner, Repo: "other-repo"}
}

// radiusGitHub answers Dependabot's query with the advisory's alert on radiusOther, and
// every other repository's alerts off, and every scanning list empty.
type radiusGitHub struct{}

func (radiusGitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, _ map[string][]string, _ map[string][]int,
) (map[string]github.RepoAlerts, error) {
	out := map[string]github.RepoAlerts{}

	for _, r := range repos {
		a := github.RepoAlerts{
			Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOff, Alerts: []github.DependabotAlert{},
			FixPulls: map[string]github.AlertPull{},
		}

		if r.Key() == radiusOther().Key() {
			a.Enabled, a.Open = github.AlertsTurnedOn, 1
			a.Alerts = []github.DependabotAlert{{
				Number: 4, CreatedAt: time.Now().Add(-time.Hour), URL: "https://github.com/acme-org/other-repo/security/dependabot/4",
				GHSA: radiusGHSA, CVEs: []string{}, Summary: "A flaw in golang.org/x/net", Severity: "HIGH",
				AdvisoryURL: "https://github.com/advisories/" + radiusGHSA, Package: "golang.org/x/net", Ecosystem: "GO",
				VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0", ManifestPath: "go.mod", Requirements: "= 0.30.0",
				Scope: "RUNTIME",
			}}
		}

		out[r.Key()] = a
	}

	return out, nil
}

func (radiusGitHub) CodeScanningAlerts(context.Context, repo.Name, string) (*github.AlertList[github.CodeScanningAlert], error) {
	return &github.AlertList[github.CodeScanningAlert]{Alerts: []github.CodeScanningAlert{}}, nil
}

func (radiusGitHub) SecretScanningAlerts(
	context.Context, repo.Name, string, ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	return &github.AlertList[github.SecretScanningAlert]{Alerts: []github.SecretScanningAlert{}}, nil
}

// AdvisoryRanges answers every advisory with the one range its alert names.
func (radiusGitHub) AdvisoryRanges(_ context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error) {
	out := map[string]github.AdvisoryRanges{}

	for _, ghsa := range ghsas {
		out[ghsa] = github.AdvisoryRanges{GHSA: ghsa, Found: true, Ranges: []github.AdvisoryRange{
			{Package: "golang.org/x/net", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0"},
		}}
	}

	return out, nil
}

// radiusRepos is the bound repository and radiusOther, cloned, with no rule.
type radiusRepos struct{}

func (radiusRepos) Clones(context.Context) (secalerts.Clones, error) {
	return secalerts.Clones{Repos: []repo.Name{{Owner: boundOwner, Repo: boundRepo}, radiusOther()}, Complete: true}, nil
}

func (radiusRepos) RepoRules(context.Context) (reporules.Rules, error) {
	return reporules.Rules{Pinned: []string{}, Muted: []string{}}, nil
}

// radiusManifests is the bound repository's clone requiring golang.org/x/net at a version
// the advisory covers.
type radiusManifests struct{}

func (radiusManifests) GoClones(context.Context) (secalerts.GoClones, error) {
	return goClones(manifests.GoClones{ReadAt: time.Now(), Clones: []manifests.GoClone{{
		Repo: repo.Name{Owner: boundOwner, Repo: boundRepo}, Dir: "~/projects/" + boundRepo, Tip: "origin/main",
		Modules: []manifests.GoModule{{
			Path: "go.mod", Read: true, Requires: []manifests.GoRequirement{{Module: "golang.org/x/net", Version: "v0.30.0"}},
		}},
	}}}), nil
}

// radiusSecurity is the Security tab over c's database, its reads answered by the fakes
// above, swept once, so the bound repository has a row the clones alone raise.
func radiusSecurity(t *testing.T, c *Core) *secalerts.Service {
	t.Helper()

	security := secalerts.NewService(secalerts.Config{
		Pool: c.DB, GitHub: radiusGitHub{}, Repos: radiusRepos{}, Manifests: radiusManifests{},
		Settings: securitySettings{prefs: prefsstore.New(c.DB, nil)},
	})

	_, err := security.CheckNow(t.Context())
	require.NoError(t, err)

	return security
}

func TestGoClonesHandTheSecurityTabTheDepsPagesRead(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	name := repo.Name{Owner: boundOwner, Repo: boundRepo}

	got := goClones(manifests.GoClones{ReadAt: at, Clones: []manifests.GoClone{
		{
			Repo: name, Dir: "~/projects/example-repo", Tip: "origin/main", Commit: "abc",
			Modules: []manifests.GoModule{
				{Path: "go.mod", Read: true, Requires: []manifests.GoRequirement{{Module: "golang.org/x/net", Version: "v0.30.0", Indirect: true}}},
				{Path: "tools/go.mod"},
			},
		},
		{Repo: radiusOther(), Tip: "HEAD", AtHead: true, Error: "Couldn't read it.", Truncated: true, Modules: []manifests.GoModule{}},
	}})

	assert.Equal(t, secalerts.GoClones{ReadAt: at, Clones: []secalerts.GoClone{
		{
			Repo: name, Tip: "origin/main", Commit: "abc", Modules: []secalerts.GoModule{
				{Path: "go.mod", Read: true, Requires: []secalerts.GoRequirement{{Module: "golang.org/x/net", Version: "v0.30.0", Indirect: true}}},
				{Path: "tools/go.mod", Requires: []secalerts.GoRequirement{}},
			},
		},
		{Repo: radiusOther(), Tip: "HEAD", AtHead: true, Problem: "Couldn't read it.", Truncated: true, Modules: []secalerts.GoModule{}},
	}}, got, "each clone's commit, and whether it has more go.mod files than the read takes, are carried")
}

func TestTheBlastRadiusHoldsNoNullLists(t *testing.T) {
	t.Parallel()

	c, _ := seedBound(t)
	security := radiusSecurity(t, c)
	key := "dependabot:acme-org/example-repo@" + radiusGHSA

	view, err := security.SetLens(t.Context(), secalerts.LensFix)
	require.NoError(t, err)

	i := slices.IndexFunc(view.Open, func(card secalerts.Card) bool { return card.Key == radiusCard })
	require.GreaterOrEqual(t, i, 0)
	require.NotNil(t, view.Open[i].Blast, "the card says what the clones said")

	j := slices.IndexFunc(view.Open[i].Rows, func(r secalerts.Row) bool { return r.Blast != nil })
	require.GreaterOrEqual(t, j, 0, "the clone with no alert has a row")
	assert.Equal(t, key, view.Open[i].Rows[j].Blast.Key)

	byRepo, err := security.SetLens(t.Context(), secalerts.LensRepo)
	require.NoError(t, err)

	// The menu bar lists the cards by fix whichever lens the tab shows.
	on, byFix, err := secalerts.OpenCards(t.Context(), security)
	require.NoError(t, err)

	menu := securityMenu(on, byFix)
	k := slices.IndexFunc(menu.Cards, func(c menubar.SecurityCard) bool { return c.Key == radiusCard })
	require.GreaterOrEqual(t, k, 0, "the menu bar's Security group lists the card its row with no alert asks on")
	assert.Contains(t, menu.Cards[k].Repos, boundOwner+"/"+boundRepo)

	open, err := security.OpenAlert(t.Context(), key)
	require.NoError(t, err)
	require.True(t, open.Found)

	related, err := security.Related(t.Context())
	require.NoError(t, err)

	for _, got := range []any{view, byRepo, open, related} {
		for _, path := range nullLists(reflect.ValueOf(got), "secalerts") {
			assert.Fail(t, "a list or map the window reads is null", path)
		}
	}
}

// TestABlastRowsFixLaunchedThroughCoresWiringIsRecorded launches a fix of a row the clones
// alone raise through the launcher wired as core wires it to the Security tab
// (withSecurity), naming the row by its own key, and finds its record: the advisory's fix on
// the repository, no alert of its own, on the task's branch.
func TestABlastRowsFixLaunchedThroughCoresWiringIsRecorded(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	c, _ := seedBound(t)
	security := radiusSecurity(t, c)
	home := testutil.RealTempDir(t)
	testutil.MakeClaudeDirs(t, home, ".claude", "projects/example-repo/.git", "projects/other-repo/.git")

	promptStore := prompts.NewStore(c.DB, nil)
	library, err := promptStore.Library(ctx)
	require.NoError(t, err)

	isFix := func(p prompts.Prompt) bool { return p.StarterKey == prompts.StarterFixSecurityAlert }
	if !slices.ContainsFunc(library.Prompts, isFix) {
		_, err = prompts.NewService(prompts.Config{Store: promptStore}).AddStarter(ctx, prompts.StarterFixSecurityAlert)
		require.NoError(t, err)

		library, err = promptStore.Library(ctx)
		require.NoError(t, err)
	}

	i := slices.IndexFunc(library.Prompts, isFix)
	require.GreaterOrEqual(t, i, 0)

	opener := &scriptOpener{id: terminal.ITerm2}
	worktrees, data := filepath.Join(home, "worktrees"), filepath.Join(t.TempDir(), "data")
	cfg := withSecurity(launcher.Config{
		Items:    launchItems{Store: inbox.NewStore(c.DB, nil)},
		Settings: settingsView[launcher.LaunchSettings]{settings: settings.NewService(c.DB, c.ProfileStore, home), part: launchSettings},
		Profiles: c.ProfileStore, Prompts: promptStore, Defaults: launchdefaults.NewStore(c.DB, nil), Git: originGit(),
		Finder:   testutil.Finder{Paths: map[string]string{claudeID: filepath.Join(home, "bin", claudeID)}},
		Registry: terminal.NewRegistry(opener), Paths: appdata.NewPaths(data),
		Home: home, Worktrees: taskMaker{root: worktrees}, Trust: trusters(home, nil),
	}, &launchAlerts{security: security}, &securityClones{})

	res, err := launcher.NewService(cfg).LaunchRepo(ctx, launcher.RepoLaunchRequest{
		Repo: boundOwner + "/" + boundRepo, Dir: "~/projects/" + boundRepo, PromptID: library.Prompts[i].ID,
		Alert: "dependabot:acme-org/example-repo@" + radiusGHSA,
	})
	require.NoError(t, err)
	require.Nil(t, res.Hold)
	require.Len(t, opener.opened(), 1, "the session started")
	assert.Empty(t, res.Notice, "and its fix was recorded")

	written, err := filepath.Glob(filepath.Join(data, "launch", "*.prompt.md"))
	require.NoError(t, err)
	require.Len(t, written, 1)

	prompt, err := os.ReadFile(written[0])
	require.NoError(t, err)
	assert.Contains(t, string(prompt), "GitHub shows no Dependabot alert of it on this repository",
		"the prompt says no alert is behind it")
	assert.Contains(t, string(prompt), "https://github.com/advisories/"+radiusGHSA, "and links the advisory")
	assert.NotContains(t, string(prompt), "the alert closes on its own")
	assert.True(t, strings.HasPrefix(res.Worktree, "sec-net-"), "a fix's task, named for the package: %s", res.Worktree)

	var (
		kind, group, branch, dir string
		number                   int
	)

	require.NoError(t, c.DB.QueryRowContext(ctx, `SELECT kind, group_key, alert_number, task_branch, worktree
		FROM security_fixes WHERE repo_owner = ? AND repo_name = ?`, boundOwner, boundRepo).
		Scan(&kind, &group, &number, &branch, &dir))
	assert.Equal(t, string(secalerts.KindDependabot), kind)
	assert.Equal(t, radiusGHSA, group, "the advisory's fix on the repository")
	assert.Zero(t, number, "no alert of its own")
	assert.Equal(t, "worktree-"+res.Worktree, branch)
	assert.Equal(t, filepath.Join(worktrees, res.Worktree), dir)

	_, err = launcher.NewService(cfg).LaunchRepo(ctx, launcher.RepoLaunchRequest{
		Repo: boundOwner + "/other-repo", Dir: "~/projects/other-repo", PromptID: library.Prompts[i].ID,
		Alert: "dependabot:acme-org/example-repo@" + radiusGHSA,
	})
	require.ErrorIs(t, err, launcher.ErrAlertElsewhere, "the row names another repository than the launch's")

	_, err = launcher.NewService(cfg).LaunchRepo(ctx, launcher.RepoLaunchRequest{
		Repo: boundOwner + "/other-repo", Dir: "~/projects/other-repo", PromptID: library.Prompts[i].ID,
		Alert: "dependabot:acme-org/other-repo@" + radiusGHSA,
	})
	require.ErrorIs(t, err, launcher.ErrAlertGone, "a repository with the alert open has no such row")
}
