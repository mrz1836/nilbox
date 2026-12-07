package secalerts

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// The chip on the inbox's pull requests: the three exact rules that relate one to an
// alert, open or just fixed.

// related returns the rig's related pull requests, which must read.
func (r *rig) related(t *testing.T) Related {
	t.Helper()

	got, err := r.svc.Related(t.Context())
	require.NoError(t, err)

	return got
}

// chipsOn returns the chips of the item with id, none when it relates to no alert.
func chipsOn(rel Related, id int64) []Chip {
	for _, p := range rel.Pulls {
		if p.ItemID == id {
			return p.Chips
		}
	}

	return nil
}

func TestAPullRequestRelatesToAnAlertByThreeExactRules(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.seedFix(t, fixSeed{kind: KindCodeScanning, group: "CodeQL/go/a", repo: exampleRepo(), branch: fixBranch})
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotPull(12, "OPEN", ""))))
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(4, "go/a", "high")))
	r.sweep(t)

	r.items.set(
		inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/go_modules/golang.org/x/net-0.31.0"),
		inboxPull(41, 20, "Stop logging the token", fixBranch),
		inboxPull(42, 45, "chore(deps): update module golang.org/x/net to v0.32.0", "renovate/golang.org-x-net"),
		inboxPull(43, 46, "Bump golang.org/x/net from 0.29.0 to 0.30.5", "renovate/old"),
		InboxPull{ItemID: 44, Repo: other, Number: 47, Title: "Bump golang.org/x/net from 0.30.0 to 0.31.0"},
		inboxPull(45, 48, "Tidy the readme", "docs"),
	)

	rel := r.related(t)
	require.True(t, rel.Enabled)

	assert.Equal(t, []Chip{{
		CardKey: netCard, Kind: KindDependabot, By: RelatedDependabot, Severity: SeverityHigh,
		GHSA: netGHSA, Summary: "A flaw in golang.org/x/net", URL: "https://github.com/acme-org/example-repo/security/dependabot/1",
	}}, chipsOn(rel, 40), "Dependabot's own: the alert's update names it")
	assert.Equal(t, []Chip{{
		CardKey: "code-scanning:CodeQL/go/a", Kind: KindCodeScanning, By: RelatedFix, Severity: SeverityHigh,
		Tool: "CodeQL", RuleID: "go/a", Summary: "A rule",
		URL: "https://github.com/acme-org/example-repo/security/code-scanning/4",
	}}, chipsOn(rel, 41), "from a fix: its head branch is the task branch the launch recorded")

	bumps := chipsOn(rel, 42)
	require.Len(t, bumps, 1, "it bumps the package past the first patched version, v or not")
	assert.Equal(t, RelatedBump, bumps[0].By)

	assert.Empty(t, chipsOn(rel, 43), "one short of the patched version relates to nothing")
	assert.Empty(t, chipsOn(rel, 44), "nor a bump in a repository without that advisory open")
	assert.Empty(t, chipsOn(rel, 45))
	assert.Len(t, rel.Pulls, 3)
}

func TestAPullRequestStillRelatesToAnAlertJustFixed(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotPull(12, "OPEN", ""))))
	r.sweep(t)

	r.items.set(
		inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x"),
		inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "renovate/net"),
	)

	r.clock.Advance(time.Hour)
	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.sweep(t)

	rel := r.related(t)
	chips := chipsOn(rel, 40)
	require.Len(t, chips, 1, "Dependabot's own pull request, its alert just fixed")
	assert.True(t, chips[0].Fixed)
	assert.Empty(t, chips[0].CardKey, "no card to open: the alert closed")
	assert.Empty(t, chipsOn(rel, 42), "a bump relates only where the advisory is open")

	r.clock.Advance(JustFixed + time.Second)
	assert.Empty(t, r.related(t).Pulls, "a day on, it is no longer just fixed")
}

func TestNoPullRequestRelatesWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotPull(14, "OPEN", ""))))
	r.sweep(t)
	r.items.set(inboxPull(40, 14, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x"))
	require.Len(t, r.related(t).Pulls, 1)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	assert.Equal(t, Related{Pulls: []RelatedItem{}}, r.related(t), "off means no chip")
}

func TestAChipIsFixedOnlyOnceEveryAlertOfItsCardThereClosed(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false,
		depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME", dependabotPull(12, "OPEN", "")),
		depAlert(2, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	r.items.set(inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/x"))

	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(2, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	chips := chipsOn(r.related(t), 40)
	require.Len(t, chips, 1)
	assert.False(t, chips[0].Fixed, "the alert its update names closed, but the card has another open there")
	assert.Equal(t, netCard, chips[0].CardKey, "so the card is there to open")
	assert.Equal(t, RelatedDependabot, chips[0].By)
}

func TestAChipNamesTheAdvisoriesItsPullRequestCovers(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())

	// golang.org/x/net's two advisories there: a low one fixed in 0.31.0, a critical one in
	// 0.33.0. A bump to 0.31.0 covers the low one alone.
	low := strings.ReplaceAll(goAlert(1, "LOW", netModule, "GO", "< 0.31.0", "0.31.0"), ghsaRadius, "GHSA-aaaa-aaaa-aaaa")
	critical := strings.ReplaceAll(goAlert(2, "CRITICAL", netModule, "GO", "< 0.33.0", "0.33.0"), ghsaRadius,
		"GHSA-bbbb-bbbb-bbbb")
	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false, low, critical))
	r.sweep(t)

	r.items.set(inboxPull(40, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "renovate/net"))

	chips := chipsOn(r.related(t), 40)
	require.Len(t, chips, 1, "one chip for the package's card")
	assert.Equal(t, radiusCard, chips[0].CardKey)
	assert.Equal(t, "GHSA-aaaa-aaaa-aaaa", chips[0].GHSA, "the advisory it covers, never the package's worst")
	assert.Equal(t, SeverityLow, chips[0].Severity)
}

func TestAForksPullRequestIsNoFixsWhateverItsBranch(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.seedFix(t, fixSeed{kind: KindCodeScanning, group: "CodeQL/go/a", repo: exampleRepo(), branch: fixBranch})
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(4, "go/a", "high")))
	r.sweep(t)

	fork := inboxPull(41, 20, "Stop logging the token", fixBranch)
	fork.IsCrossRepository = true
	r.items.set(fork)

	assert.Empty(t, r.related(t).Pulls, "a fork's branch is never the task branch")
}
