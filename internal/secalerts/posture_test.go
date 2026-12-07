package secalerts

import (
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// The posture (posture.go): where the open alerts stand under no filter, the same in either
// lens, and every number of it the sum of the cards of each, as the window counts it again
// under a filter.

// repoSums are the posture's numbers summed over cards, the repository lens's Open cards, but
// how many cards by fix are open, which the lens doesn't hold.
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

		var pulls []int

		for _, u := range c.Units {
			out.Fixes = out.Fixes.add(u.Counts.held())

			for _, n := range u.Pulls {
				if !slices.Contains(pulls, n) {
					pulls = append(pulls, n)
				}
			}
		}

		out.Pulls += len(pulls)
	}

	return out
}

// fixSums are the posture's numbers summed over cards, the fix lens's Open cards, from their
// rows' units: a pull request each once on its repository, whichever card's rows name it.
func fixSums(cards []Card) Posture {
	out := Posture{Cards: len(cards)}
	pulls := map[string][]int{}

	for _, c := range cards {
		for _, r := range c.Rows {
			for _, u := range r.Units {
				addRowUnit(&out, c.Kind, u)
				pulls[r.RepoKey] = union(pulls[r.RepoKey], u.Pulls)
			}
		}
	}

	for _, numbers := range pulls {
		out.Pulls += len(numbers)
	}

	out.Repos, out.Alerts = len(pulls), out.Counts.Total()

	return out
}

// addRowUnit counts u, a unit of a card of kind, in p, as the posture counts a unit.
func addRowUnit(p *Posture, kind Kind, u RowUnit) {
	p.Units++
	p.Counts = p.Counts.add(u.Counts)
	p.Kinds = p.Kinds.plus(kind, u.Counts.Total())
	p.Fixes = p.Fixes.add(u.Counts.held())

	if u.State.Asks() {
		p.ToDo++
	}

	if u.State == RowFixing {
		p.Fixing++
	}
}

// union is numbers with each of more it lacks, never nil.
func union(numbers, more []int) []int {
	if numbers == nil {
		numbers = []int{}
	}

	for _, n := range more {
		if !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}

	return numbers
}

// postureOfBoth is r's posture in the fix lens, which must be the same in the repository lens,
// and the sum of the Open cards of each, every number; the rig is left in the fix lens.
func postureOfBoth(t *testing.T, r *rig) Posture {
	t.Helper()

	byFix, err := r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	posture := byFix.Posture

	fix := fixSums(byFix.Open)
	fix.OldestCritical = posture.OldestCritical
	assert.Equal(t, posture, fix, "the fix lens's rows sum to it")

	byRepo := inRepoLens(t, r)
	assert.Equal(t, posture, byRepo.Posture, "the same in either lens")

	repoSum := repoSums(repoCardsIn(byRepo.Shown.Open))
	repoSum.Cards, repoSum.OldestCritical = posture.Cards, posture.OldestCritical
	assert.Equal(t, posture, repoSum, "the repository lens's cards sum to it")

	_, err = r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	return posture
}

func TestThePostureIsTheSumOfTheCardsInEitherLens(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	posture := postureOfBoth(t, r)

	assert.Equal(t, Posture{
		Alerts: 112, Counts: SeverityCounts{Critical: 4, High: 24, Medium: 74, Low: 10},
		Kinds: KindCounts{Dependabot: 78, CodeScanning: 33, SecretScanning: 1},
		Units: 24, Fixes: posture.Fixes, ToDo: 24, Repos: 1, Cards: 23,
		OldestCritical: &OldestAlert{
			At: "2026-10-29T09:00:00Z", Key: "dependabot:acme-org/example-api#42",
			Unit: "dependabot:npm:@babel/traverse:tools/package.json", Label: "@babel/traverse",
			Owner: "acme-org", Name: "example-api",
		},
	}, posture, "112 alerts, 24 fixes clear them; a secret is critical; the oldest critical 30 days old")
	assert.Equal(t, 4, posture.Fixes.Critical, "the critical alerts are in four fixes")
}

func TestEachUnitSaysWhenItsOldestCriticalAlertWasRaised(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	posture := postureOfBoth(t, r)
	oldest := posture.OldestCritical
	require.NotNil(t, oldest)

	// By repository: the posture's unit says its time, every unit of no critical alert none.
	byUnit := map[string]string{}

	for _, card := range repoCardsIn(inRepoLens(t, r).Shown.Open) {
		for _, u := range card.Units {
			assert.Equal(t, u.Counts.Critical == 0, u.OldestCriticalAt == "", u.Key)
			byUnit[u.Key] = u.OldestCriticalAt
		}
	}

	assert.Equal(t, oldest.At, byUnit[oldest.Unit], "the posture's oldest critical alert's unit")
	assert.Equal(t, oldest.At, slices.Min(criticalTimes(byUnit)))
	assert.Len(t, criticalTimes(byUnit), posture.Fixes.Critical)

	// By fix: each row's units say the same.
	view, err := r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	units := rowUnitsIn(view.Shown.Open)
	byRow := map[string]string{}

	for i, u := range units {
		assert.Equal(t, u.Counts.Critical == 0, u.OldestCriticalAt == "")
		byRow[strconv.Itoa(i)] = u.OldestCriticalAt
	}

	assert.ElementsMatch(t, criticalTimes(byUnit), criticalTimes(byRow))
}

// rowUnitsIn are the units of every row of sections' cards by fix, in order.
func rowUnitsIn(sections []Section) []RowUnit {
	var out []RowUnit

	for _, s := range sections {
		for _, c := range s.Cards {
			for _, row := range c.Rows {
				out = append(out, row.Units...)
			}
		}
	}

	return out
}

// criticalTimes are the times of byKey that aren't empty: the units' oldest critical alerts'.
func criticalTimes(byKey map[string]string) []string {
	var out []string

	for _, at := range byKey {
		if at != "" {
			out = append(out, at)
		}
	}

	return out
}

func TestThePostureFollowsWhatTriageSetsAside(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	// One of lodash's alerts in web/package.json snoozed alone splits its unit: the rest
	// stays open, one unit still.
	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetAlert, Key: "dependabot:acme-org/example-api#1"}}, 3)
	require.NoError(t, err)

	posture := postureOfBoth(t, r)
	assert.Equal(t, 111, posture.Alerts)
	assert.Equal(t, 24, posture.Units, "the unit stays open, one alert fewer")

	// A card snoozed whole takes its unit with it.
	_, err = r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: "code-scanning:CodeQL/go/sql-injection"}}, 3)
	require.NoError(t, err)

	posture = postureOfBoth(t, r)
	assert.Equal(t, 97, posture.Alerts)
	assert.Equal(t, 23, posture.Units)
	assert.Equal(t, 22, posture.Cards)
}

func TestThePostureLeavesOutARepositoryDismissedWhole(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, alsoInGitHub(), exampleAPI(), otherRepo())
	r.sweep(t)

	assert.Equal(t, 2, postureOfBoth(t, r).Repos)

	_, err := r.svc.Dismiss(t.Context(), []Target{{Of: TargetRepo, Key: otherRepo().Key()}})
	require.NoError(t, err)

	posture := postureOfBoth(t, r)
	assert.Equal(t, 1, posture.Repos)
	assert.Equal(t, 3, posture.Alerts, "example-api's two lodash advisories and its rule")
}

func TestThePostureCountsTheRowsTheClonesRaise(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	posture := postureOfBoth(t, r)
	assert.Equal(t, 1, posture.Alerts, "the clones raise no alert")
	assert.Equal(t, 4, posture.Units, "alerted's alert, quiet's and indirect's rows, and fixed's, behind")
	assert.Equal(t, 4, posture.Repos, "a repository its clone alone is behind on still has its card")
	assert.Equal(t, 3, posture.ToDo, "the one behind asks nothing")

	cards := repoCardsIn(inRepoLens(t, r).Shown.Open)
	card := repoCardOf(t, cards, rr.fixed)
	require.Len(t, card.Units, 1)
	assert.Equal(t, RowBehind, card.Units[0].State, "fixed on GitHub, the clone behind")
	assert.Equal(t, "dependabot:go:"+netModule+":go.mod", card.Units[0].Key)
	assert.Equal(t, 1, card.Units[0].CloneCount)

	quiet := repoCardOf(t, cards, rr.quiet)
	require.Len(t, quiet.Units, 1)
	assert.Equal(t, "dependabot:go:"+netModule+":go.mod", quiet.Units[0].Key, "the clone row's unit, keyed as GitHub's alert would be")
	assert.Equal(t, RowToDo, quiet.Units[0].State)
	assert.Equal(t, EdgeWaiting, card.Edge)
	assert.False(t, card.Units[0].Batchable)
}

func TestThePostureCountsWhatIsBeingHandled(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, alsoInGitHub(), exampleAPI(), otherRepo())
	r.sweep(t)

	posture := postureOfBoth(t, r)
	assert.Zero(t, posture.Fixing)
	assert.Zero(t, posture.Pulls)
	assert.Nil(t, posture.OldestCritical, "no critical alert open")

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

	posture = postureOfBoth(t, r)
	assert.Equal(t, 1, posture.Fixing, "example-api's lodash, its session at work")
	assert.Equal(t, 1, posture.Pulls, "other-repo's bump")
	assert.Equal(t, 1, posture.ToDo, "example-api's rule, and nothing else")
}

func TestThePostureCountsEveryPullRequestOpenAboutAUnit(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, alsoInGitHub(), exampleAPI(), otherRepo())
	r.sweep(t)

	// The fix's pull request leads the unit's state; a bump in the inbox is open about it too.
	for i, ghsa := range []string{"GHSA-l001-xxxx-xxxx", "GHSA-l002-xxxx-xxxx"} {
		r.seedFix(t, fixSeed{
			kind: KindDependabot, group: ghsa, repo: exampleAPI(), branch: fixBranch + string(rune('a'+i)),
			prNumber: 40, prState: PullOpen,
		})
	}

	r.items.set(InboxPull{
		ItemID: 9, Repo: exampleAPI(), Number: 31, Title: "Bump lodash from 4.17.15 to 4.17.21 in /web",
		Branch: "dependabot/npm_and_yarn/web/lodash",
	})

	posture := postureOfBoth(t, r)
	assert.Equal(t, 2, posture.Pulls, "the fix's and the bump, each once")

	card := repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI())
	lodash := summaryOf(t, card, "dependabot:npm:lodash:web/package.json")
	assert.Equal(t, RowFixOpen, lodash.State)
	assert.ElementsMatch(t, []int{40, 31}, lodash.Pulls)
	assert.ElementsMatch(t, []int{40, 31}, card.Pulls)
}

func TestThePostureIsEmptyWhileTheTabIsOff(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	assert.Equal(t, Posture{}, r.cards(t).Posture)
}

// didOf is what each unit of view's Open list says a batch did of it, in either lens: its
// state, and the batch it was done in or given back by, with why.
func didOf(view View) [][4]string {
	var out [][4]string

	for _, card := range repoCardsIn(view.Shown.Open) {
		for _, u := range card.Units {
			out = append(out, [4]string{string(u.State), u.DoneIn, u.ReleasedBy, u.Reason})
		}
	}

	for _, card := range view.Open {
		for _, row := range card.Rows {
			for _, u := range row.Units {
				out = append(out, [4]string{string(u.State), u.DoneIn, u.ReleasedBy, u.Reason})
			}
		}
	}

	return out
}

func TestThePostureCountsWhatABatchDidAndGaveBackTheSameInEitherLens(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	launched := postureOfBoth(t, r)

	// Its session ended having done lodash, left the logging rule unticked, and axios with
	// why, no pull request opened yet.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosWhy), false)
	r.follow(t)

	posture := postureOfBoth(t, r)
	assert.Equal(t, launched.Fixing-2, posture.Fixing, "what it did still Fixing, its batch not resolved")
	assert.Equal(t, launched.ToDo+2, posture.ToDo, "what it gave back To do")

	// Each unit says the same in either lens, what a batch did of it included.
	byFix, err := r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	task, reason := "sec-example-api-20261128", "1.7.4 drops the adapter web/src/api.ts uses"
	units := didOf(byFix)
	assert.Contains(t, units, [4]string{string(RowFixing), task, "", ""}, "done in its session")
	assert.Contains(t, units, [4]string{string(RowToDo), "", task, Unticked})
	assert.Contains(t, units, [4]string{string(RowToDo), "", task, reason})
	assert.ElementsMatch(t, units, didOf(inRepoLens(t, r)))
}
