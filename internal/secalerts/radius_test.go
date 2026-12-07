package secalerts

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// errFake is a read of the fakes that failed.
var errFake = errors.New("the fake failed")

// The blast radius's advisory, and the module it covers.
const (
	ghsaRadius = "GHSA-r4d1-us00-xnet"
	netModule  = "golang.org/x/net"
	radiusCard = "dependabot:go/" + netModule
)

// goAlert is one Dependabot alert's node on the blast radius's advisory, of severity, for
// package pkg of ecosystem in rng, first patched in patched, with no Dependabot update.
func goAlert(number int, severity, pkg, ecosystem, rng, patched string) string {
	ghsa := ghsaRadius

	return fmt.Sprintf(`{"number": %d, "createdAt": "2026-11-2%dT10:00:00Z", "vulnerableManifestPath": "go.mod",
		"vulnerableRequirements": "= 0.30.0", "dependencyScope": "RUNTIME",
		"securityAdvisory": {"ghsaId": %q, "summary": "A flaw in %s", "severity": %q,
			"permalink": "https://github.com/advisories/%s", "identifiers": []},
		"securityVulnerability": {"vulnerableVersionRange": %q, "package": {"name": %q, "ecosystem": %q},
			"firstPatchedVersion": {"identifier": %q}},
		"dependabotUpdate": null}`, number, number%10, ghsa, pkg, severity, ghsa, rng, pkg, ecosystem, patched)
}

// radiusAlert is a Go alert of the blast radius's advisory, of severity, on golang.org/x/net
// below 0.31.0.
func radiusAlert(number int, severity string) string {
	return goAlert(number, severity, netModule, "GO", "< 0.31.0", "0.31.0")
}

// requires is a requirement of module at version.
func requires(module, version string) GoRequirement {
	return GoRequirement{Module: module, Version: version}
}

// radiusRepos are the repositories of the blast radius's rig, every clone at the commit
// GitHub has but one: one with the advisory's alert open, one with none whose clone
// requires a version it covers (its alerts off), one past it, one requiring it // indirect
// in a second go.mod, one whose alert GitHub closed while its clone is behind, one pinned
// with no clone, one read at HEAD, and one whose go.mod replaces it.
type radiusRepos struct {
	alerted, quiet, current, indirect, fixed, pinned, atHead, replaced repo.Name
}

// newRadiusRig is a rig over radiusRepos, its clones' Go requirements read, swept twice:
// the alert of fixed listed open, then closed.
func newRadiusRig(t *testing.T) (*rig, radiusRepos) {
	t.Helper()

	rr := radiusRepos{
		alerted: name(acmeOrg, "alerted"), quiet: name(acmeOrg, "quiet"), current: name(acmeOrg, "current"),
		indirect: name(acmeOrg, "indirect"), fixed: name(acmeOrg, "fixed"), pinned: name(acmeOrg, "pinned"),
		atHead: name(acmeOrg, "at-head"), replaced: name(acmeOrg, "replaced"),
	}

	r := newRig(t)
	r.repos.set([]repo.Name{rr.alerted, rr.quiet, rr.current, rr.indirect, rr.fixed, rr.atHead, rr.replaced},
		reporules.Rules{Pinned: []string{rr.pinned.String()}, Muted: []string{}})

	headClone := goClone(rr.atHead, requires(netModule, "v0.30.0"))
	headClone.AtHead, headClone.Tip = true, "HEAD"

	indirect := GoClone{Repo: rr.indirect, Tip: "origin/main", Commit: defaultOID, Modules: []GoModule{
		{Path: "go.mod", Read: true, Requires: []GoRequirement{requires("golang.org/x/text", "v0.20.0")}},
		{Path: "tools/go.mod", Read: true, Requires: []GoRequirement{{Module: netModule, Version: "v0.29.0", Indirect: true}}},
	}}

	r.withManifests(
		goClone(rr.alerted, requires(netModule, "v0.30.0")),
		goClone(rr.quiet, requires(netModule, "v0.30.0"), requires("golang.org/x/text", "v0.20.0")),
		goClone(rr.current, requires(netModule, "v0.31.0")),
		indirect,
		behindGitHub(goClone(rr.fixed, requires(netModule, "v0.30.0"))),
		headClone,
		goClone(rr.replaced, requires(netModule, "")),
	)

	r.gh.setGQL(rr.alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(rr.fixed, listedWith(true, 1, false, radiusAlert(2, "HIGH")))
	r.gh.setGQL(rr.quiet, listedRepo(false))
	r.checkNow(t)

	r.gh.setGQL(rr.fixed, listedRepo(true))
	r.sweep(t)
	r.notices.take()

	return r, rr
}

// behindGitHub is c at a commit older than the one GitHub has (defaultOID).
func behindGitHub(c GoClone) GoClone {
	c.Commit = "0ld"

	return c
}

// rowNamed returns the row of r on card, nil for none.
func rowNamed(card Card, r repo.Name) *Row {
	for i, row := range card.Rows {
		if row.Owner == r.Owner && row.Name == r.Repo {
			return &card.Rows[i]
		}
	}

	return nil
}

// openCard returns the open card key in v, which must be there.
func openCard(t *testing.T, v View, key string) Card {
	t.Helper()

	i := slices.IndexFunc(v.Open, func(c Card) bool { return c.Key == key })
	require.GreaterOrEqual(t, i, 0, "%s is open", key)

	return v.Open[i]
}

func TestTheBlastRadiusRaisesRowsFromTheClonesAlone(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)
	card := openCard(t, r.cards(t), radiusCard)

	assert.Equal(t, 4, card.Repos, "the alert's, the one with no alert, the indirect one, and the one behind")
	assert.Equal(t, 1, card.Alerts, "only GitHub's own alert is an alert")
	assert.Equal(t, "acme-org/alerted", card.Rows[0].Owner+"/"+card.Rows[0].Name, "an alert's row before those the clones raise")

	alerted := rowNamed(card, rr.alerted)
	require.NotNil(t, alerted)
	assert.Nil(t, alerted.Blast, "a row of GitHub's alert")

	quiet := rowNamed(card, rr.quiet)
	require.NotNil(t, quiet, "no alert, but the clone requires 0.30.0")
	assert.Equal(t, RowToDo, quiet.State)
	assert.True(t, quiet.State.Ticked(), "to do and ticked like any other")
	assert.True(t, quiet.Counts(), "it counts toward the badge")
	assert.Empty(t, quiet.Alerts)
	assert.Equal(t, ReadDisabled, quiet.Read, "Dependabot alerts are off there")
	assert.True(t, quiet.Cloned)
	assert.Equal(t, SeverityHigh, quiet.Severity, "the advisory's")
	assert.Equal(t, &Blast{
		Key: "dependabot:acme-org/quiet@" + ghsaRadius, Advisories: []string{ghsaRadius}, Tip: "origin/main", Current: true,
		Alerts: CapabilityDisabled,
		Requires: []BlastRequirement{{
			ManifestPath: "go.mod", Module: netModule, Version: "v0.30.0", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0",
		}},
	}, quiet.Blast)

	indirect := rowNamed(card, rr.indirect)
	require.NotNil(t, indirect, "an // indirect requirement in a second go.mod counts")
	assert.Equal(t, RowToDo, indirect.State)
	assert.Equal(t, []BlastRequirement{{
		ManifestPath: "tools/go.mod", Module: netModule, Version: "v0.29.0", Indirect: true, VulnerableRange: "< 0.31.0",
		PatchedVersion: "0.31.0",
	}}, indirect.Blast.Requires)

	fixed := rowNamed(card, rr.fixed)
	require.NotNil(t, fixed, "fixed on GitHub, your clone is behind")
	assert.Equal(t, RowBehind, fixed.State)
	assert.False(t, fixed.State.Ticked(), "never ticked")
	assert.False(t, fixed.State.Asks(), "never asks")
	assert.False(t, fixed.Counts())
	assert.Empty(t, fixed.Lines)

	for _, gone := range []repo.Name{rr.current, rr.pinned, rr.atHead, rr.replaced} {
		assert.Nil(t, rowNamed(card, gone), "%s has no row", gone)
	}

	assert.Equal(t, &CardBlast{
		ReadAt: "2026-11-28T09:00:00Z", Checked: 4, Uncloned: []string{"acme-org/pinned"}, Archived: []string{},
		Unread: []string{"acme-org/at-head", "acme-org/replaced"},
	}, card.Blast, "the one past it is checked and clean; the pinned one, the one at HEAD, and the replaced one say so")

	assert.Equal(t, []StateCount{{State: RowBehind, Count: 1}, {State: RowToDo, Count: 3}}, card.States)
	assert.Equal(t, 3, card.ToDo)
	assert.Equal(t, 1, r.cards(t).Asking)
}

func TestABlastRowAsksOnlyAsATodoRowDoes(t *testing.T) {
	t.Parallel()

	alerted, quiet, fixed := name(acmeOrg, "alerted"), name(acmeOrg, "quiet"), name(acmeOrg, "fixed")

	for _, tt := range []struct {
		name     string
		severity string
		clones   []repo.Name
		asks     bool
	}{
		{name: "a high advisory's row with no alert asks", severity: "HIGH", clones: []repo.Name{alerted, quiet}, asks: true},
		{name: "a low one's never counts", severity: "LOW", clones: []repo.Name{alerted, quiet}},
		{name: "a clone behind never asks", severity: "CRITICAL", clones: []repo.Name{alerted, fixed}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newRig(t, tt.clones...)
			r.withManifests(goClone(quiet, requires(netModule, "v0.30.0")),
				behindGitHub(goClone(fixed, requires(netModule, "v0.30.0"))))

			// The alert's own row is handled: Dependabot's pull request is open.
			r.gh.setGQL(alerted, listedWith(true, 1, false, strings.Replace(
				goAlert(1, tt.severity, netModule, "GO", "< 0.31.0", "0.31.0"),
				`"dependabotUpdate": null`, `"dependabotUpdate": `+dependabotPull(12, "OPEN", ""), 1,
			)))
			r.gh.setGQL(fixed, listedWith(true, 1, false, radiusAlert(2, tt.severity)))
			r.checkNow(t)
			r.gh.setGQL(fixed, listedRepo(true))
			r.sweep(t)

			v := r.cards(t)
			card := openCard(t, v, radiusCard)
			assert.Equal(t, RowDependabotOpen, rowNamed(card, alerted).State)
			assert.Equal(t, tt.asks, card.Asks)
			assert.Equal(t, map[bool]int{true: 1, false: 0}[tt.asks], v.Asking)
			assert.Equal(t, 1, v.Badge, "the badge counts the card, asking or not")
		})
	}
}

func TestOnlyGoAdvisoriesHaveABlastRadius(t *testing.T) {
	t.Parallel()

	alerted, quiet := name(acmeOrg, "alerted"), name(acmeOrg, "quiet")
	r := newRig(t, alerted, quiet)
	manifests := r.withManifests(goClone(quiet, requires("lodash", "v4.17.0")))

	r.gh.setGQL(alerted, listedWith(true, 1, false, goAlert(1, "HIGH", "lodash", "NPM", "< 4.17.21", "4.17.21")))
	r.checkNow(t)

	card := openCard(t, r.cards(t), "dependabot:npm/lodash")
	assert.Nil(t, card.Blast, "an npm package's card has none")
	assert.Len(t, card.Rows, 1)
	assert.Zero(t, manifests.readCount(), "and no Go advisory open reads no clone")
}

func TestARangeOrAVersionThatCantBeReadIsNeverGuessed(t *testing.T) {
	t.Parallel()

	alerted, quiet, odd := name(acmeOrg, "alerted"), name(acmeOrg, "quiet"), name(acmeOrg, "odd")
	r := newRig(t, alerted, quiet, odd)
	r.withManifests(goClone(quiet, requires(netModule, "v0.30.0")),
		goClone(odd, requires(netModule, "master")))

	r.gh.setGQL(alerted, listedWith(true, 1, false, goAlert(1, "HIGH", netModule, "GO", "~> 0.30", "0.31.0")))
	r.checkNow(t)

	card := openCard(t, r.cards(t), radiusCard)
	assert.Len(t, card.Rows, 1, "no row the range can't say")
	assert.Equal(t, "~> 0.30", card.Blast.RangeProblem)
	assert.Equal(t, []string{"acme-org/odd", "acme-org/quiet"}, card.Blast.Unread)
	assert.Zero(t, card.Blast.Checked)
}

func TestTheBlastRadiusReadsTheClonesOnlyWhileAGoAdvisoryIsOpen(t *testing.T) {
	t.Parallel()

	alerted, quiet := name(acmeOrg, "alerted"), name(acmeOrg, "quiet")
	r := newRig(t, alerted, quiet)
	manifests := r.withManifests(goClone(quiet, requires(netModule, "v0.30.0")))

	r.checkNow(t)
	assert.Zero(t, manifests.readCount(), "nothing open, nothing read")

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.sweep(t)
	assert.Equal(t, 1, manifests.readCount(), "one read a sweep")

	r.cards(t)
	r.cards(t)
	_, err := r.svc.Related(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, manifests.readCount(), "a view reads what the sweep kept")

	manifests.fail(errFake)
	r.sweep(t)
	assert.NotNil(t, rowNamed(openCard(t, r.cards(t), radiusCard), quiet), "a read that failed keeps the last")
	assert.Contains(t, r.logs.String(), "the last read stands")

	manifests.fail(nil)
	r.gh.setGQL(alerted, listedRepo(true))
	r.sweep(t)
	assert.Nil(t, r.svc.keptRadius(), "with no Go advisory open, no read is kept")
}

func TestNoBannerAnnouncesABlastRow(t *testing.T) {
	t.Parallel()

	alerted, quiet, late := name(acmeOrg, "alerted"), name(acmeOrg, "quiet"), name(acmeOrg, "late")
	r := newRig(t, alerted, quiet)
	manifests := r.withManifests(goClone(quiet, requires(netModule, "v0.30.0")))

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "CRITICAL")))
	r.checkNow(t)
	r.notices.take()

	r.repos.set([]repo.Name{alerted, quiet, late}, reporules.Rules{Pinned: []string{}, Muted: []string{}})
	manifests.set(start, goClone(quiet, requires(netModule, "v0.30.0")),
		goClone(late, requires(netModule, "v0.30.0")))
	r.sweep(t)

	assert.NotNil(t, rowNamed(openCard(t, r.cards(t), radiusCard), late), "a new clone requiring it has a row")
	assert.Empty(t, r.notices.take(), "and no banner")
}

// refusingGitHub fails the test on any call: nothing that works the blast radius out asks
// GitHub anything.
type refusingGitHub struct {
	t *testing.T
}

func (g refusingGitHub) SecurityAlerts(
	context.Context, []repo.Name, map[string][]string, map[string][]int,
) (map[string]github.RepoAlerts, error) {
	g.t.Error("the blast radius asked GitHub for Dependabot's alerts")

	return nil, errFake
}

func (g refusingGitHub) CodeScanningAlerts(context.Context, repo.Name, string) (*github.AlertList[github.CodeScanningAlert], error) {
	g.t.Error("the blast radius asked GitHub for code scanning alerts")

	return nil, errFake
}

func (g refusingGitHub) SecretScanningAlerts(
	context.Context, repo.Name, string, ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	g.t.Error("the blast radius asked GitHub for secret scanning alerts")

	return nil, errFake
}

func (g refusingGitHub) AdvisoryRanges(context.Context, []string) (map[string]github.AdvisoryRanges, error) {
	g.t.Error("the blast radius asked GitHub for an advisory's ranges")

	return nil, errFake
}

func TestTheBlastRadiusAsksGitHubNothing(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	// The alerts as the sweeps stored them, with a GitHub that fails the test on any call.
	svc := NewService(Config{
		Pool: r.svc.db, GitHub: refusingGitHub{t: t}, Repos: r.repos, Settings: r.settings, Items: r.items,
		Sessions: r.live, Routines: r.routines, Notices: r.notices, Manifests: r.manifests, Clock: r.clock,
		Logger: r.logs.Logger(),
	})

	run := &sweepRun{s: svc, cfg: r.settings.cfg, now: svc.now()}
	require.NoError(t, run.readRadius(t.Context()), "working the blast radius out reads the clones alone")

	view, err := svc.Cards(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, rowNamed(openCard(t, view, radiusCard), rr.quiet))

	key := blastKey(rr.quiet, ghsaRadius)

	open, err := svc.OpenAlert(t.Context(), key)
	require.NoError(t, err)
	assert.True(t, open.Found)

	_, err = svc.Related(t.Context())
	require.NoError(t, err)

	worktree := filepath.Join(t.TempDir(), "sec-net-20261128")
	require.NoError(t, RecordFix(t.Context(), svc, LaunchedFix{
		Alert: key, Branch: "worktree-sec-net-20261128", Worktree: worktree, At: svc.now(),
	}))

	_, err = svc.Cards(t.Context())
	require.NoError(t, err)
}

func TestABlastRowOpensAsTheAlertAFixFillsItsPromptWith(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	open, err := r.svc.OpenAlert(t.Context(), blastKey(rr.quiet, ghsaRadius))
	require.NoError(t, err)
	require.True(t, open.Found)

	assert.Equal(t, KindDependabot, open.Kind)
	assert.Equal(t, repo.Name{Owner: open.Owner, Repo: open.Name}, rr.quiet)
	assert.False(t, open.Sample)
	assert.Equal(t, "dependabot:acme-org/quiet@"+ghsaRadius, open.Alert.Key, "named by the row's own key")
	assert.Zero(t, open.Alert.Number, "GitHub raised no alert")
	assert.Equal(t, "go.mod", open.Alert.ManifestPath)
	assert.Equal(t, "= 0.30.0", open.Alert.Requirements, "the clone's own requirement")
	assert.Equal(t, SeverityHigh, open.Alert.Severity)
	assert.Equal(t, "https://github.com/advisories/"+ghsaRadius, open.Alert.URL, "the advisory's page")
	require.NotNil(t, open.Advisory)
	assert.Equal(t, ghsaRadius, open.Advisory.GHSA)
	assert.Equal(t, netModule, open.Advisory.Package)
	assert.Equal(t, "< 0.31.0", open.Advisory.VulnerableRange)
	assert.Equal(t, "0.31.0", open.Advisory.PatchedVersion)

	for _, tt := range []struct {
		name string
		key  string
	}{
		{"a clone behind, fixed on GitHub", blastKey(rr.fixed, ghsaRadius)},
		{"a repository with the alert open", blastKey(rr.alerted, ghsaRadius)},
		{"a clone past the range", blastKey(rr.current, ghsaRadius)},
		{"a repository with no clone", blastKey(rr.pinned, ghsaRadius)},
		{"another advisory", blastKey(rr.quiet, "GHSA-aaaa-bbbb-cccc")},
	} {
		got, openErr := r.svc.OpenAlert(t.Context(), tt.key)
		require.NoError(t, openErr, tt.name)
		assert.False(t, got.Found, tt.name)
	}

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	off, err := r.svc.OpenAlert(t.Context(), blastKey(rr.quiet, ghsaRadius))
	require.NoError(t, err)
	assert.False(t, off.Found, "nothing while the Security tab is off")
}

func TestABlastKeyIsReadExactly(t *testing.T) {
	t.Parallel()

	r, ghsa, ok := parseBlastKey("dependabot:acme-org/example-repo@GHSA-abcd-1234-wxyz")
	assert.True(t, ok)
	assert.Equal(t, exampleRepo(), r)
	assert.Equal(t, "GHSA-abcd-1234-wxyz", ghsa)
	assert.Equal(t, "dependabot:acme-org/example-repo@GHSA-abcd-1234-wxyz", blastKey(name("Acme-Org", "Example-Repo"), ghsa))

	for _, bad := range []string{
		"", "dependabot:acme-org/example-repo#3", "code-scanning:acme-org/example-repo@GHSA-abcd-1234-wxyz",
		"dependabot:example-repo@GHSA-abcd-1234-wxyz", "dependabot:acme-org/example-repo@ghsa-abcd-1234-wxyz",
		"dependabot:acme-org/example-repo@GHSA-abcd-1234", "dependabot:acme-org/example-repo@GHSA-ABCD-1234-wxyz",
		"dependabot:acme-org/example-repo@GHSA-abcd-1234-wxyz-0000", "dependabot:acme-org/exa mple@GHSA-abcd-1234-wxyz",
	} {
		_, _, ok = parseBlastKey(bad)
		assert.False(t, ok, "%q isn't a row's key", bad)
	}
}

func TestAPackageIsProvidedByTheModuleThatHoldsIt(t *testing.T) {
	t.Parallel()

	reqs := []GoRequirement{
		requires("github.com/acme-org/kit", "v1.0.0"), requires("github.com/acme-org/kit/sub", "v0.2.0"),
		requires("golang.org/x/net", "v0.30.0"),
	}

	for _, tt := range []struct {
		pkg  string
		want string
	}{
		{"golang.org/x/net", "golang.org/x/net"},
		{"golang.org/x/net/http2", "golang.org/x/net"},
		{"github.com/acme-org/kit/sub/deep", "github.com/acme-org/kit/sub"},
		{"github.com/acme-org/kit/other", "github.com/acme-org/kit"},
		{"github.com/acme-org/kit/v2", ""},
		{"github.com/acme-org/kit/v2/x", ""},
		{"github.com/acme-org/kitten", ""},
		{"golang.org/x/netx", ""},
		{"Golang.org/x/net", ""},
	} {
		got, ok := providing(reqs, tt.pkg)
		assert.Equal(t, tt.want != "", ok, tt.pkg)
		assert.Equal(t, tt.want, got.Module, tt.pkg)
	}
}

func TestABlastRowsFixIsFollowedToItsEnd(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)
	ctx := t.Context()
	key := blastKey(rr.quiet, ghsaRadius)
	branch := "worktree-sec-net-20261128"
	worktree := filepath.Join(t.TempDir(), "sec-net-20261128")

	require.NoError(t, RecordFix(ctx, r.svc, LaunchedFix{Alert: key, Branch: branch, Worktree: worktree, At: r.clock.Now()}))

	stored := testutil.Map[string, string](t, r.svc.db,
		`SELECT kind || ' ' || group_key || ' #' || alert_number, task_branch FROM security_fixes`)
	assert.Equal(t, map[string]string{"dependabot " + ghsaRadius + " #0": branch}, stored,
		"recorded as the advisory's fix on the repository, no alert of its own")

	// Its session runs in the task worktree.
	r.live.set(AgentSession{ID: "s1", Agent: agent.Claude, Repo: rr.quiet, Dir: worktree, Since: r.clock.Now(), Active: true})
	quiet := rowOf(t, r.cards(t), radiusCard, rr.quiet)
	assert.Equal(t, RowFixing, quiet.State)
	require.NotNil(t, quiet.Context.Session)
	assert.Equal(t, "s1", quiet.Context.Session.ID)
	assert.False(t, quiet.Counts(), "a fix running asks nothing")

	// The session opened its pull request, which the sweep reads from the task branch.
	r.live.set()
	r.gh.setGQL(rr.quiet, withFixPulls(listedRepo(false), fixPullAnswer(41, "OPEN", "")))
	r.sweep(t)

	queries, _ := r.gh.sent()
	assert.Contains(t, queries[len(queries)-1], branch, "the fix's branch is asked about")

	quiet = rowOf(t, r.cards(t), radiusCard, rr.quiet)
	assert.Equal(t, RowFixOpen, quiet.State)
	assert.Equal(t, 41, quiet.Context.Pull.Number)

	// It merged: waiting for the clone to fetch it, and a day on, still waiting.
	r.gh.setGQL(rr.quiet, withFixPulls(listedRepo(false), fixPullAnswer(41, "MERGED", "2026-11-28T09:30:00Z")))
	r.sweep(t)

	quiet = rowOf(t, r.cards(t), radiusCard, rr.quiet)
	assert.Equal(t, RowWaiting, quiet.State)
	assert.False(t, quiet.StillWaiting)

	r.clock.Advance(25 * time.Hour)
	assert.True(t, rowOf(t, r.cards(t), radiusCard, rr.quiet).StillWaiting)

	// The clone fetched: its requirement is past the range, so the row is gone, its fix
	// resolved, and its branch asked about no more.
	r.manifests.set(r.clock.Now(), goClone(rr.alerted, requires(netModule, "v0.30.0")),
		goClone(rr.quiet, requires(netModule, "v0.31.0")))
	r.sweep(t)

	assert.Nil(t, rowNamed(openCard(t, r.cards(t), radiusCard), rr.quiet))

	closed := testutil.Map[string, int](t, r.svc.db,
		`SELECT task_branch, closed_at IS NOT NULL FROM security_fixes`)
	assert.Equal(t, map[string]int{branch: 1}, closed)

	r.sweep(t)

	queries, _ = r.gh.sent()
	assert.NotContains(t, queries[len(queries)-1], branch, "a resolved fix's branch isn't asked about")
	assert.Empty(t, r.notices.take(), "no banner tells a blast row's fix")
}

func TestABlastRowsFixIsResolvedOnceItsAdvisoryIsGone(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)
	worktree := filepath.Join(t.TempDir(), "sec-net-20261128")

	require.NoError(t, RecordFix(t.Context(), r.svc, LaunchedFix{
		Alert: blastKey(rr.quiet, ghsaRadius), Branch: "worktree-sec-net-20261128", Worktree: worktree, At: r.clock.Now(),
	}))

	r.sweep(t)
	assert.Equal(t, map[string]int{"worktree-sec-net-20261128": 0},
		testutil.Map[string, int](t, r.svc.db, `SELECT task_branch, closed_at IS NOT NULL FROM security_fixes`),
		"still vulnerable, still followed")

	r.gh.setGQL(rr.alerted, listedRepo(true))
	r.sweep(t)

	assert.Equal(t, map[string]int{"worktree-sec-net-20261128": 1},
		testutil.Map[string, int](t, r.svc.db, `SELECT task_branch, closed_at IS NOT NULL FROM security_fixes`),
		"the advisory open nowhere, nothing is left to follow")
}

func TestABlastKeysFixIsRefusedWithoutItsAdvisory(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)
	err := RecordFix(t.Context(), r.svc, LaunchedFix{
		Alert: blastKey(rr.quiet, "GHSA-aaaa-bbbb-cccc"), Branch: "worktree-sec-net-20261128",
		Worktree: filepath.Join(t.TempDir(), "x"), At: r.clock.Now(),
	})
	assert.ErrorIs(t, err, ErrUnknownAlert)
}

func TestABlastRowRelatesItsFixsAndABumpsPullRequest(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)
	branch := "worktree-sec-net-20261128"

	require.NoError(t, RecordFix(t.Context(), r.svc, LaunchedFix{
		Alert: blastKey(rr.quiet, ghsaRadius), Branch: branch, Worktree: filepath.Join(t.TempDir(), "x"), At: r.clock.Now(),
	}))

	r.items.set(
		InboxPull{ItemID: 7, Repo: rr.quiet, Number: 41, Title: "fix(deps): bump golang.org/x/net", Branch: branch},
		InboxPull{
			ItemID: 8, Repo: rr.indirect, Number: 9, Title: "Bump golang.org/x/net from 0.29.0 to 0.31.0 in /tools",
			Branch: "dependabot/go_modules/tools/golang.org/x/net-0.31.0",
		},
	)

	related, err := r.svc.Related(t.Context())
	require.NoError(t, err)

	by := map[int64]RelatedBy{}

	for _, p := range related.Pulls {
		require.Len(t, p.Chips, 1)
		assert.Equal(t, radiusCard, p.Chips[0].CardKey)
		by[p.ItemID] = p.Chips[0].By
	}

	assert.Equal(t, map[int64]RelatedBy{7: RelatedFix, 8: RelatedBump}, by)

	card := openCard(t, r.cards(t), radiusCard)
	assert.Equal(t, RowFixOpen, rowNamed(card, rr.quiet).State, "the fix's pull request, from its branch")
	assert.Equal(t, RowBumped, rowNamed(card, rr.indirect).State, "a pull request bumps it past the range")
}

func TestBlastRowsGoWhereTheirCardsTriagePutsIt(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	view, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: radiusCard}}, 3)
	require.NoError(t, err)

	assert.Equal(t, 0, view.Badge)
	assert.False(t, slices.ContainsFunc(view.Open, func(c Card) bool { return c.Key == radiusCard }),
		"no card comes back for its blast rows alone")

	i := slices.IndexFunc(view.Snoozed, func(c Card) bool { return c.Key == radiusCard })
	require.GreaterOrEqual(t, i, 0)

	quiet := rowNamed(view.Snoozed[i], rr.quiet)
	require.NotNil(t, quiet)
	assert.Equal(t, RowSnoozed, quiet.State)
	assert.NotEmpty(t, quiet.Context.SnoozedUntil, "with its card's snooze")
	assert.Equal(t, RowBehind, rowNamed(view.Snoozed[i], rr.fixed).State)
}

func TestTheRepoOrderGivesABlastRowItsOwnCard(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	view, err := r.svc.SetSortOrder(t.Context(), SortRepo)
	require.NoError(t, err)

	var quiet *Card

	for _, s := range view.Shown.Open {
		if s.Heading == rr.quiet.String() {
			quiet = &s.Cards[0]
		}
	}

	require.NotNil(t, quiet)
	assert.Equal(t, radiusCard, quiet.Key)
	assert.Equal(t, 1, quiet.ToDo)
	assert.Zero(t, quiet.Alerts)
	assert.Nil(t, quiet.Blast, "the card's word on the clones stays on the whole card")
	require.Len(t, quiet.Rows, 1)
	assert.NotNil(t, quiet.Rows[0].Blast)
}

// oneRepoGitHub lists its alerts on one repository alone, and none on the others.
type oneRepoGitHub struct {
	*memGitHub

	on repo.Name
}

func (g oneRepoGitHub) SecurityAlerts(
	ctx context.Context, repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
) (map[string]github.RepoAlerts, error) {
	out, err := g.memGitHub.SecurityAlerts(ctx, repos, fixBranches, pulls)

	for k, a := range out {
		if k != g.on.Key() {
			a.Alerts, a.Open = []github.DependabotAlert{}, 0
			out[k] = a
		}
	}

	return out, err
}

func TestASampleBlastRowIsASampleThatNoFixRecords(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := newRig(t, exampleRepo())
	src, gh := sampleSource(t)
	quiet := name(acmeOrg, "sample-quiet")

	repos := &fakeRepos{}
	repos.set([]repo.Name{sampleRepo(), quiet}, reporules.Rules{Pinned: []string{}, Muted: []string{}})

	manifests := &fakeManifests{}
	manifests.set(start, goClone(quiet, requires("example-lib", "v1.1.0")))
	src.GitHub, src.Repos, src.Manifests = oneRepoGitHub{memGitHub: gh, on: sampleRepo()}, repos, manifests

	require.NoError(t, StandIn(ctx, r.svc, src))
	r.checkNow(t)

	v := r.cards(t)
	assert.True(t, v.Samples)
	assert.NotNil(t, rowNamed(openCard(t, v, "dependabot:go/example-lib"), quiet), "samples have a blast radius too")

	key := blastKey(quiet, "GHSA-ssss-ssss-ssss")

	open, err := r.svc.OpenAlert(ctx, key)
	require.NoError(t, err)
	assert.True(t, open.Found)
	assert.True(t, open.Sample, "which the launcher refuses to fix")

	err = RecordFix(ctx, r.svc, LaunchedFix{
		Alert: key, Branch: "worktree-sec-example-lib-20261128", Worktree: filepath.Join(t.TempDir(), "x"), At: start,
	})
	require.ErrorIs(t, err, ErrSampleRepository)

	require.NoError(t, StandIn(ctx, r.svc, nil))
	assert.Nil(t, r.svc.keptRadius(), "putting the user's own back forgets the samples' clones")
}

func TestARepositorySetAsideWholeRaisesNoBlastRow(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)
	r.gh.setGQL(rr.quiet, listedWith(true, 1, false, depAlert(9, "GHSA-qqqq-qqqq-qqqq", "LOW", "example-lib")))
	r.sweep(t)

	require.NotNil(t, rowNamed(openCard(t, r.cards(t), radiusCard), rr.quiet), "its clone alone raises a row")

	view, err := r.svc.Dismiss(t.Context(), []Target{{Of: TargetRepo, Key: rr.quiet.Key()}})
	require.NoError(t, err)

	assert.Nil(t, rowNamed(openCard(t, view, radiusCard), rr.quiet), "a repository dismissed whole raises nothing in Open")

	for _, c := range append(view.Snoozed, view.Dismissed...) {
		if c.Key == radiusCard {
			assert.Nil(t, rowNamed(c, rr.quiet), "nor anywhere else")
		}
	}

	assert.Equal(t, []string{"dependabot:go/example-lib"}, keysOf(view.Dismissed), "its own alert is dismissed")

	view, err = r.svc.Restore(t.Context(), []Target{{Of: TargetRepo, Key: rr.quiet.Key()}})
	require.NoError(t, err)
	assert.NotNil(t, rowNamed(openCard(t, view, radiusCard), rr.quiet), "brought back, its clone raises the row again")
}
