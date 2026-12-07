package secalerts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// The posture (posture.go): where the open alerts stand under no filter, the same in either
// lens, and the sum of the cards of each.

// repoSums are the posture's counts summed over cards, the repository lens's Open cards.
func repoSums(cards []RepoCard) Posture {
	out := Posture{Repos: len(cards)}

	for _, c := range cards {
		out.Alerts += c.Alerts
		out.Counts = out.Counts.add(c.Counts)
		out.Kinds.Dependabot += c.Kinds.Dependabot
		out.Kinds.CodeScanning += c.Kinds.CodeScanning
		out.Kinds.SecretScanning += c.Kinds.SecretScanning
		out.Units += len(c.Units)
		out.ToDo += c.ToDo
		out.Fixing += c.Fixing
		out.Pulls += len(c.Pulls)

		for _, u := range c.Units {
			out.Fixes = out.Fixes.add(u.Counts.held())
		}
	}

	return out
}

// fixSums are the posture's counts summed over cards, the fix lens's Open cards, from their
// rows.
func fixSums(cards []Card) Posture {
	out := Posture{Cards: len(cards)}

	for _, c := range cards {
		for _, r := range c.Rows {
			out.Counts = out.Counts.add(r.Severities)
			out.Kinds = out.Kinds.plus(c.Kind, r.Severities.Total())
			out.Units += r.Units
		}
	}

	out.Alerts = out.Counts.Total()

	return out
}

func TestThePostureIsTheSumOfTheCardsInEitherLens(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	byFix := r.cards(t)
	posture := byFix.Posture

	assert.Equal(t, Posture{
		Alerts: 112, Counts: SeverityCounts{Critical: 4, High: 24, Medium: 74, Low: 10},
		Kinds: KindCounts{Dependabot: 78, CodeScanning: 33, SecretScanning: 1},
		Units: 24, Fixes: posture.Fixes, ToDo: 24, Repos: 1, Cards: 23,
		OldestCritical: &OldestAlert{
			At: "2026-10-29T09:00:00Z", Key: "dependabot:acme-org/example-api#42", Label: "@babel/traverse",
			Owner: "acme-org", Name: "example-api",
		},
	}, posture, "112 alerts, 24 fixes clear them; a secret is critical; the oldest critical 30 days old")
	assert.Equal(t, 4, posture.Fixes.Critical, "the critical alerts are in four fixes")

	fixSum := fixSums(byFix.Open)
	assert.Equal(t, posture.Counts, fixSum.Counts, "the rows' severities sum to the tiles")
	assert.Equal(t, posture.Kinds, fixSum.Kinds)
	assert.Equal(t, posture.Units, fixSum.Units, "the rows' units sum to the fixes")
	assert.Equal(t, posture.Cards, fixSum.Cards)

	byRepo := inRepoLens(t, r)
	assert.Equal(t, posture, byRepo.Posture, "the same in either lens")

	repoSum := repoSums(repoCardsIn(byRepo.Shown.Open))
	assert.Equal(t, posture.Alerts, repoSum.Alerts)
	assert.Equal(t, posture.Counts, repoSum.Counts)
	assert.Equal(t, posture.Kinds, repoSum.Kinds)
	assert.Equal(t, posture.Units, repoSum.Units)
	assert.Equal(t, posture.Fixes, repoSum.Fixes)
	assert.Equal(t, posture.ToDo, repoSum.ToDo)
	assert.Equal(t, posture.Repos, repoSum.Repos)
}

func TestThePostureCountsWhatIsBeingHandled(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, alsoInGitHub(), exampleAPI(), otherRepo())
	r.sweep(t)

	view := r.cards(t)
	assert.Zero(t, view.Posture.Fixing)
	assert.Zero(t, view.Posture.Pulls)
	assert.Nil(t, view.Posture.OldestCritical, "no critical alert open")

	worktree := "/work/example-api/.worktrees/sec-lodash"
	r.seedFix(t, fixSeed{
		kind: KindDependabot, group: "GHSA-l001-xxxx-xxxx", repo: exampleAPI(), branch: fixBranch, worktree: worktree,
	})
	r.seedFix(t, fixSeed{kind: KindDependabot, group: "GHSA-l002-xxxx-xxxx", repo: exampleAPI(), branch: fixBranch + "-2", worktree: worktree})
	r.live.set(AgentSession{ID: "fix", Agent: agent.Claude, Repo: exampleAPI(), Dir: worktree, Active: true})
	r.items.set(InboxPull{
		ItemID: 9, Repo: otherRepo(), Number: 31, Title: "Bump lodash from 4.17.15 to 4.17.21 in /web",
		Branch: "dependabot/npm_and_yarn/web/lodash",
	})

	view = r.cards(t)
	assert.Equal(t, 1, view.Posture.Fixing, "example-api's lodash, its session at work")
	assert.Equal(t, 1, view.Posture.Pulls, "other-repo's bump")
	assert.Equal(t, 1, view.Posture.ToDo, "example-api's rule, and nothing else")

	sum := repoSums(repoCardsIn(inRepoLens(t, r).Shown.Open))
	assert.Equal(t, view.Posture.Fixing, sum.Fixing)
	assert.Equal(t, view.Posture.Pulls, sum.Pulls)
	assert.Equal(t, view.Posture.ToDo, sum.ToDo)
	require.Equal(t, view.Posture.Units, sum.Units)
}

func TestThePostureIsEmptyWhileTheTabIsOff(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	assert.Equal(t, Posture{}, r.cards(t).Posture)
}
