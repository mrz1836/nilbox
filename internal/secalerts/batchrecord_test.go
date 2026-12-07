package secalerts

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A batch's launch records one fix and a claim for each alert its units clear (RecordFix
// with units), and every row of those alerts follows the batch's session from then on, in
// the cards and in the units; no other batch takes them on meanwhile, and the batch is done
// once each alert it still claims is closed.

// The task branch and worktree a batch's launch on example-api made.
const (
	batchBranch   = "worktree-sec-example-api-20261128"
	batchWorktree = "/work/example-api/.worktrees/sec-example-api-20261128"
)

// launchedBatch is the record of a launch of b on its task branch, now.
func (r *rig) launchedBatch(b Batch) LaunchedFix {
	units := make([]LaunchedUnit, 0, len(b.Units))

	for _, u := range b.Units {
		keys := make([]string, 0, len(u.Alerts)+len(u.Clones))

		for _, a := range u.Alerts {
			keys = append(keys, a.Key)
		}

		for _, c := range u.Clones {
			keys = append(keys, c.Blast.Key)
		}

		units = append(units, LaunchedUnit{Key: u.Key, Alerts: keys})
	}

	return LaunchedFix{Units: units, Branch: batchBranch, Worktree: batchWorktree, At: r.clock.Now()}
}

// batchSession is the agent session a batch's launch started in its task worktree, on on.
func (r *rig) batchSession(on repo.Name) AgentSession {
	return AgentSession{
		ID: "s-batch", Agent: "claude", Repo: on, Dir: batchWorktree, Since: r.clock.Now(), CanFocus: true, Active: true,
	}
}

// batchOfUnits is the batch of the units keys on example-api, which must plan.
func batchOfUnits(t *testing.T, r *rig, keys ...string) Batch {
	t.Helper()

	b, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), keys)
	require.NoError(t, err)

	return b
}

// countRows counts the rows query returns.
func countRows(t *testing.T, r *rig, query string) int {
	t.Helper()

	return testutil.Column[int](t, r.svc.db, query)[0]
}

func TestABatchOfTheExampleAPIClaimsEachAlertItsUnitsClear(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	plan := planOf(t, r, exampleAPI())
	b := batchOfUnits(t, r, batchableKeys(plan)...)
	require.Len(t, b.Units, 23)

	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))
	assert.Equal(t, 1, countRows(t, r, `SELECT COUNT(*) FROM security_fixes`), "one fix")
	assert.Equal(t, 111, countRows(t, r, `SELECT COUNT(*) FROM security_fix_claims`), "a claim for each alert")
	assert.Equal(t, []string{"batch batch:" + batchBranch + " 0"}, testutil.Column[string](t, r.svc.db,
		`SELECT kind || ' ' || group_key || ' ' || alert_number FROM security_fixes`))

	r.live.set(r.batchSession(exampleAPI()))

	for _, card := range r.cards(t).Open {
		row := rowOf(t, r.cards(t), card.Key, exampleAPI())

		if card.Kind == KindSecretScanning {
			assert.Equal(t, RowToDo, row.State, "the leaked secret is never batched")

			continue
		}

		assert.Equal(t, RowFixing, row.State, "%s: the batch's session is at work on it", card.Key)
		require.NotNil(t, row.Context.Session, card.Key)
		assert.Equal(t, "s-batch", row.Context.Session.ID)
	}

	for _, u := range planOf(t, r, exampleAPI()).Units {
		if u.Kind == KindSecretScanning {
			assert.Equal(t, RowToDo, u.State, "the secret is fixed alone, still to do")

			continue
		}

		assert.Equal(t, RowFixing, u.State, u.Key)
		assert.False(t, u.Batchable, "%s: claimed, so no other batch takes it", u.Key)
	}

	_, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), batchableKeys(plan))
	require.ErrorIs(t, err, ErrBadBatch, "a second batch can't claim them")
	assert.Equal(t, "Each fix ticked on acme-org/example-api is already being handled, so there is nothing left to start.",
		uierr.Message(err))

	_, err = BatchOfAlerts(t.Context(), r.svc, exampleAPI().String(), b.AlertKeys())
	require.ErrorIs(t, err, ErrBadBatch, "nor a launch of their alerts")
}

// assertBatchOnTheCard checks that each unit of card, example-api's in the repository lens,
// reads state and names the batch on batchBranch, no longer batchable, but the leaked secret's
// and those keyed free (their claims released), each still to do and named by no batch.
func assertBatchOnTheCard(t *testing.T, card RepoCard, state RowState, free ...string) {
	t.Helper()

	for _, u := range card.Units {
		if u.Kind == KindSecretScanning || slices.Contains(free, u.Key) {
			assert.Equal(t, RowToDo, u.State, "lens A: %s", u.Key)
			assert.Empty(t, u.ClaimedBy, u.Key)
			assert.Equal(t, u.Kind != KindSecretScanning, u.Batchable, u.Key)

			continue
		}

		assert.Equal(t, state, u.State, "lens A: %s", u.Key)
		assert.Equal(t, taskOf(batchBranch), u.ClaimedBy, "lens A: %s names its batch", u.Key)
		assert.False(t, u.Batchable, "lens A: %s is claimed", u.Key)
	}
}

// assertBatchInTheRows checks that each row of cards, the fix lens's, on example-api, and
// each unit of it, reads state, but the leaked secret's, still to do.
func assertBatchInTheRows(t *testing.T, cards []Card, state RowState) {
	t.Helper()

	for _, c := range cards {
		want := state
		if c.Kind == KindSecretScanning {
			want = RowToDo
		}

		for _, row := range c.Rows {
			assert.Equal(t, want, row.State, "lens B: the row of %s", c.Key)

			for _, u := range row.Units {
				assert.Equal(t, want, u.State, "lens B: a unit of %s", c.Key)
			}
		}
	}
}

// inFixLens has r's Service keep the fix lens, and returns the view in it.
func inFixLens(t *testing.T, r *rig) View {
	t.Helper()

	view, err := r.svc.SetLens(t.Context(), LensFix)
	require.NoError(t, err)

	return view
}

// unitStates are the states of units, in their order.
func unitStates(units []RowUnit) []RowState {
	out := make([]RowState, 0, len(units))
	for _, u := range units {
		out = append(out, u.State)
	}

	return out
}

// TestABatchOfTheExampleAPIReadsTheSameInEitherLens records the 23-unit batch of example-api
// and reads what it claims the same in either lens: on the repository's card (its units, which
// name the batch, and its counts), in each row and its units in the fix lens, in the Fix
// dialog's plan, and in the posture of each, the leaked secret alone still to do. A claim in
// force reads Fixing whatever its session does, at work, ended, or not followed; a claim
// released reads to do again, though no fix changed; and the batch's pull request open says
// more than its claims.
func TestABatchOfTheExampleAPIReadsTheSameInEitherLens(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	b := batchOfUnits(t, r, batchableKeys(planOf(t, r, exampleAPI()))...)
	require.Len(t, b.Units, 23)
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))
	require.Equal(t, 1, countRows(t, r, `SELECT COUNT(*) FROM security_fixes`), "one fix")
	require.Equal(t, 111, countRows(t, r, `SELECT COUNT(*) FROM security_fix_claims`), "a claim for each alert")

	web := dependabotUnitKey(npmEcosystem, lodashPkg, webManifest)
	ended := r.batchSession(exampleAPI())
	ended.Active, ended.Ended = false, true

	for name, sessions := range map[string][]AgentSession{
		"its session at work": {r.batchSession(exampleAPI())},
		"its session ended":   {ended},
		"no session followed": nil,
	} {
		r.live.set(sessions...)

		card := repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI())
		require.Len(t, card.Units, 24)
		assert.Equal(t, 23, card.Fixing, "%s: the batch claims every unit but the secret", name)
		assert.Equal(t, 1, card.ToDo, "%s: the leaked secret, never batched", name)
		assertBatchOnTheCard(t, card, RowFixing)
		assertBatchInTheRows(t, inFixLens(t, r).Open, RowFixing)
		assert.Equal(t, RowFixing, unitOf(t, planOf(t, r, exampleAPI()), web).State, "%s: the plan agrees", name)

		if session := summaryOf(t, card, web).Context.Session; len(sessions) > 0 && assert.NotNil(t, session, name) {
			assert.Equal(t, "s-batch", session.ID, "%s: the batch's session beside it", name)
		} else {
			assert.Nil(t, session, name)
		}

		posture := postureOfBoth(t, r)
		assert.Equal(t, 23, posture.Fixing, "%s: both lenses count the batch's units Fixing", name)
		assert.Equal(t, 1, posture.ToDo, name)
	}

	// From here no session is at work, whichever case ran last: the claims alone hold.
	r.live.set(ended)

	// A claim released claims nothing: its unit reads to do again in either lens, the view
	// built again from the claims alone, since no fix changed; the row of its package, whose
	// other manifest the batch still claims, is to do with it.
	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fix_claims SET released_at = ? WHERE unit_key = ?`,
		r.clock.Now(), web)
	require.NoError(t, err)

	assertBatchOnTheCard(t, repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI()), RowFixing, web)

	row := rowOf(t, inFixLens(t, r), "dependabot:npm/lodash", exampleAPI())
	assert.Equal(t, RowToDo, row.State, "lens B: one of its units is to do again")
	assert.ElementsMatch(t, []RowState{RowToDo, RowFixing}, unitStates(row.Units))

	posture := postureOfBoth(t, r)
	assert.Equal(t, 22, posture.Fixing)
	assert.Equal(t, 2, posture.ToDo)

	// Its pull request open, no session at work, every unit it still claims reads it open in
	// either lens, the released one still to do.
	_, err = r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET pr_number = 41, pr_state = 'open'`)
	require.NoError(t, err)

	assertBatchOnTheCard(t, repoCardOf(t, repoCardsIn(inRepoLens(t, r).Shown.Open), exampleAPI()), RowFixOpen, web)

	posture = postureOfBoth(t, r)
	assert.Zero(t, posture.Fixing, "a pull request open says more than the claims")
	assert.Equal(t, 2, posture.ToDo)
	assert.Equal(t, 1, posture.Pulls, "the batch's one pull request")
}

func TestABatchClaimsItsUnitsAlertsAlone(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	web, tools := dependabotUnitKey(npmEcosystem, lodashPkg, webManifest), dependabotUnitKey(npmEcosystem, lodashPkg, "tools/package.json")
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(batchOfUnits(t, r, web))))
	r.live.set(r.batchSession(exampleAPI()))

	plan := planOf(t, r, exampleAPI())
	assert.Equal(t, RowFixing, unitOf(t, plan, web).State)
	assert.Equal(t, RowToDo, unitOf(t, plan, tools).State,
		"the same advisories in another manifest are another unit, which the batch didn't claim")
	assert.True(t, unitOf(t, plan, tools).Batchable)

	row := rowOf(t, r.cards(t), "dependabot:npm/lodash", exampleAPI())
	assert.Equal(t, RowToDo, row.State, "the package's row, of both manifests, is handled only in part")
	assert.Contains(t, states(row.Lines), RowFixing, "the batch's session is in its drawer")

	b, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), []string{web, tools})
	require.NoError(t, err, "a second batch takes the unit the first left")
	assert.Equal(t, []string{tools}, unitKeys(b.Units))
	require.Len(t, b.LeftOut, 1)
	assert.Equal(t, LeftOut{
		Key: web, Label: lodashPkg, Manifest: webManifest, State: RowFixing, Context: unitOf(t, plan, web).Context,
		Reason: "The batch sec-example-api-20261128 already took it on.",
	}, b.LeftOut[0], "a unit its batch's session is at work on is named by its batch")
}

func TestABatchIsDoneOnceEachAlertItStillClaimsCloses(t *testing.T) {
	t.Parallel()

	gh := exampleAPIGitHub()
	r := unitsRig(t, gh, exampleAPI())
	r.sweep(t)

	web, logging := dependabotUnitKey(npmEcosystem, lodashPkg, webManifest), "code-scanning:CodeQL:go/clear-text-logging"
	b := batchOfUnits(t, r, web, logging)
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))

	id := testutil.Column[int64](t, r.svc.db, `SELECT id FROM security_fixes`)[0]
	resolved := func() bool {
		return testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes WHERE id = ?`, id)[0] == 1
	}

	// lodash's six alerts in web/package.json close: the rule's places stay open.
	gh.change(func(g *unitsGitHub) {
		key := exampleAPI().Key()
		g.dependabot[key] = slices.DeleteFunc(g.dependabot[key], func(a github.DependabotAlert) bool {
			return a.Package == lodashPkg && a.ManifestPath == webManifest
		})
	})
	r.sweep(t)
	assert.False(t, resolved(), "the code scanning alerts it claims are still open")

	// The session leaves the rule undone, and says why: the batch claims lodash's alone.
	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fix_claims SET released_at = ?,
		reason = 'a false positive' WHERE kind = 'code-scanning'`, r.clock.Now().UTC())
	require.NoError(t, err)

	r.live.set(r.batchSession(exampleAPI()))
	assert.Equal(t, RowToDo, unitOf(t, planOf(t, r, exampleAPI()), logging).State,
		"a unit the batch released is to do again, its session at work or not")

	r.sweep(t)
	assert.True(t, resolved(), "every alert it still claims closed")
}

func TestABatchWithEveryClaimInForceWaitsForEachKind(t *testing.T) {
	t.Parallel()

	gh := exampleAPIGitHub()
	r := unitsRig(t, gh, exampleAPI())
	r.sweep(t)

	b := batchOfUnits(t, r, "dependabot:npm:ws:web/package.json", "code-scanning:CodeQL:js/incomplete-sanitization")
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))

	resolved := func() bool {
		return testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`)[0] == 1
	}

	gh.change(func(g *unitsGitHub) {
		key := exampleAPI().Key()
		g.dependabot[key] = slices.DeleteFunc(g.dependabot[key], func(a github.DependabotAlert) bool { return a.Package == "ws" })
	})
	r.sweep(t)
	assert.False(t, resolved(), "the code scanning alerts it claims are open")
	r.notices.take()

	// Its pull request merged; the next read closes the rule's alerts too.
	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET pr_number = 215, pr_state = 'merged',
		merged_at = ?`, r.clock.Now().UTC())
	require.NoError(t, err)

	gh.change(func(g *unitsGitHub) {
		key := exampleAPI().Key()
		g.code[key] = slices.DeleteFunc(g.code[key], func(a github.CodeScanningAlert) bool {
			return a.RuleID == "js/incomplete-sanitization"
		})
	})
	r.sweep(t)
	assert.True(t, resolved(), "both kinds' alerts closed")

	assert.Equal(t, []Notice{{
		Kind: NoticeFixed, Title: "4 alerts fixed on acme-org/example-api",
		Body: "GitHub closed the alerts of the batch's 2 fixes after #215 merged.",
		URL:  "https://github.com/acme-org/example-api/pull/215", Repo: exampleAPI(),
	}}, r.notices.take(), "the batch's notice names the batch, and counts the alerts an earlier read closed too")
}

func TestABatchOfTheRowsTheClonesRaiseClaimsTheirUnit(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	u := planOf(t, r, rr.quiet).Units[0]
	b, err := PlanBatch(t.Context(), r.svc, rr.quiet.String(), []string{u.Key})
	require.NoError(t, err)

	launched := r.launchedBatch(b)
	launched.Worktree = launchedWorktree
	require.NoError(t, RecordFix(t.Context(), r.svc, launched))
	assert.Equal(t, []string{"dependabot 0 " + ghsaRadius + " dependabot:go:" + netModule + ":go.mod"},
		testutil.Column[string](t, r.svc.db,
			`SELECT kind || ' ' || alert_number || ' ' || advisory || ' ' || unit_key FROM security_fix_claims`),
		"the unit, with no alert of GitHub's")

	r.live.set(r.fixSession(rr.quiet))

	assert.Equal(t, RowFixing, planOf(t, r, rr.quiet).Units[0].State)

	row := rowNamed(openCard(t, r.cards(t), radiusCard), rr.quiet)
	require.NotNil(t, row)
	assert.Equal(t, RowFixing, row.State, "its row on the package's card follows the batch")

	indirect := planOf(t, r, rr.indirect)
	require.Len(t, indirect.Units, 1)
	assert.NotEqual(t, RowFixing, indirect.Units[0].State, "another repository's rows are its own")

	// Its session gone, its claim still holds the rows: Fixing on the card and in the plan.
	r.live.set()

	assert.Equal(t, RowFixing, planOf(t, r, rr.quiet).Units[0].State)

	row = rowNamed(openCard(t, r.cards(t), radiusCard), rr.quiet)
	require.NotNil(t, row)
	assert.Equal(t, RowFixing, row.State, "the claim, with no session at work")
}

func TestABatchOfTheRowsTheClonesRaiseIsResolvedOnceItsClonesAreClean(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	b, err := PlanBatch(t.Context(), r.svc, rr.quiet.String(), []string{planOf(t, r, rr.quiet).Units[0].Key})
	require.NoError(t, err)

	launched := r.launchedBatch(b)
	require.NoError(t, RecordFix(t.Context(), r.svc, launched))

	resolved := func() bool {
		return testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`)[0] == 1
	}

	// Its pull request merged: the clone hasn't fetched it yet, so the row is still raised.
	r.gh.setGQL(rr.quiet, withFixPulls(listedRepo(false), fixPullAnswer(41, "MERGED", "2026-11-28T09:30:00Z")))
	r.sweep(t)
	assert.False(t, resolved(), "the clone still requires a version the advisory covers")

	// The clone fetched: it requires the fixed version, so nothing is left to follow.
	r.manifests.set(r.clock.Now(), goClone(rr.alerted, requires(netModule, "v0.30.0")),
		goClone(rr.quiet, requires(netModule, "v0.31.0")))
	r.sweep(t)
	assert.True(t, resolved(), "resolved as a fix of one such row is")

	r.sweep(t)

	queries, _ := r.gh.sent()
	assert.NotContains(t, queries[len(queries)-1], launched.Branch, "a resolved batch's branch isn't asked about")
}

func TestABatchOfTheRowsTheClonesRaiseIsResolvedOnceItsAdvisoryIsGone(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	b, err := PlanBatch(t.Context(), r.svc, rr.quiet.String(), []string{planOf(t, r, rr.quiet).Units[0].Key})
	require.NoError(t, err)
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))

	r.sweep(t)
	assert.Equal(t, []int{0}, testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`),
		"still vulnerable, still followed")

	r.gh.setGQL(rr.alerted, listedRepo(true))
	r.sweep(t)
	assert.Equal(t, []int{1}, testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`),
		"the advisory open nowhere, nothing is left to follow")
}

func TestRecordFixRefusesABatchItCantRecord(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	lodash := LaunchedUnit{Key: dependabotUnitKey(npmEcosystem, lodashPkg, webManifest), Alerts: []string{"dependabot:acme-org/example-api#1"}}
	batch := func(units ...LaunchedUnit) LaunchedFix {
		return LaunchedFix{Units: units, Branch: batchBranch, Worktree: batchWorktree, At: r.clock.Now()}
	}

	tests := map[string]struct {
		fix  LaunchedFix
		want error
	}{
		"no unit":         {fix: batch(), want: ErrBadFix},
		"a unit of none":  {fix: batch(LaunchedUnit{Key: "dependabot:npm:ws:web/package.json"}), want: ErrBadFix},
		"a unit unkeyed":  {fix: batch(LaunchedUnit{Alerts: lodash.Alerts}), want: ErrBadFix},
		"no alert's key":  {fix: batch(LaunchedUnit{Key: "x", Alerts: []string{"dependabot:acme-org/example-api"}}), want: ErrBadFix},
		"a leaked secret": {fix: batch(LaunchedUnit{Key: "secret:201", Alerts: []string{"secret-scanning:acme-org/example-api#201"}}), want: ErrBadFix},
		"two repositories": {
			fix:  batch(lodash, LaunchedUnit{Key: "y", Alerts: []string{"dependabot:acme-org/other-repo#1"}}),
			want: ErrBadFix,
		},
		"an alert never stored": {
			fix: batch(LaunchedUnit{Key: lodash.Key, Alerts: []string{"dependabot:acme-org/example-api#999"}}), want: ErrUnknownAlert,
		},
		"no branch": {fix: LaunchedFix{Units: []LaunchedUnit{lodash}, Worktree: batchWorktree}, want: ErrBadFix},
		"a relative worktree": {
			fix: LaunchedFix{Units: []LaunchedUnit{lodash}, Branch: batchBranch, Worktree: "sec-x"}, want: ErrBadFix,
		},
		"an alert beside its units": {
			fix:  LaunchedFix{Alert: lodash.Alerts[0], Units: []LaunchedUnit{lodash}, Branch: batchBranch, Worktree: batchWorktree},
			want: ErrBadFix,
		},
	}

	for name, tt := range tests {
		require.ErrorIs(t, RecordFix(t.Context(), r.svc, tt.fix), tt.want, name)
	}

	assert.Equal(t, 0, countRows(t, r, `SELECT COUNT(*) FROM security_fixes`), "nothing recorded")
}

func TestABatchRecordedAgainIsKeptAndABranchStillFollowedIsNeverTaken(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	first := r.launchedBatch(batchOfUnits(t, r, "dependabot:npm:ws:web/package.json"))
	require.NoError(t, RecordFix(t.Context(), r.svc, first))
	require.NoError(t, RecordFix(t.Context(), r.svc, first), "a record tried again")

	claims := func() []string {
		return testutil.Column[string](t, r.svc.db, `SELECT unit_key || ' #' || alert_number FROM security_fix_claims ORDER BY id`)
	}
	wsClaims := []string{"dependabot:npm:ws:web/package.json #34", "dependabot:npm:ws:web/package.json #35"}
	assert.Equal(t, wsClaims, claims(), "the same launch, kept as it was")

	r.clock.Advance(time.Hour)

	later := r.launchedBatch(batchOfUnits(t, r, "dependabot:npm:braces:web/package.json"))
	err := RecordFix(t.Context(), r.svc, later)
	require.ErrorIs(t, err, ErrBranchTaken, "the branch's fix is still followed")
	assert.Equal(t, "Another fix still followed holds the branch "+batchBranch+", so this batch isn't recorded.",
		uierr.Message(err))
	assert.Equal(t, wsClaims, claims(), "never replaced while it isn't resolved")

	resolveAll := func() {
		_, execErr := r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET closed_at = ?`, r.clock.Now().UTC())
		require.NoError(t, execErr)
	}

	resolveAll()
	require.NoError(t, RecordFix(t.Context(), r.svc, later))
	assert.Equal(t, []string{"dependabot:npm:braces:web/package.json #33"}, claims(),
		"a resolved fix on the branch is its past's place: its claims replace the old ones")

	resolveAll()

	single := r.launched("dependabot:acme-org/example-api#1")
	single.Branch = batchBranch
	require.NoError(t, RecordFix(t.Context(), r.svc, single))
	assert.Empty(t, claims(), "a fix of a card on the branch claims nothing")
	assert.Equal(t, []string{"dependabot"}, testutil.Column[string](t, r.svc.db, `SELECT kind FROM security_fixes`))
}

func TestAClaimInForceLeavesItsUnitOutWhateverItsSessionDoes(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	web := dependabotUnitKey(npmEcosystem, lodashPkg, webManifest)
	tools := dependabotUnitKey(npmEcosystem, lodashPkg, "tools/package.json")

	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(batchOfUnits(t, r, web))))

	const task = "sec-example-api-20261128"

	// No session follows the batch: it is idle, or the app was restarted. Its claims hold, and
	// its unit reads its Fixing, never to do while no launch may take it on.
	unit := unitOf(t, planOf(t, r, exampleAPI()), web)
	assert.Equal(t, RowFixing, unit.State)
	assert.Nil(t, unit.Context.Session, "no session to name")
	assert.Equal(t, task, unit.ClaimedBy)
	assert.False(t, unit.Batchable)
	assert.False(t, unit.Ticked)
	assert.Equal(t, task, unit.Summary().ClaimedBy)
	assert.Empty(t, unitOf(t, planOf(t, r, exampleAPI()), tools).ClaimedBy, "the other manifest's unit is free")

	_, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), []string{web})
	require.ErrorIs(t, err, ErrBadBatch, "a second batch can't take it")

	b, err := PlanBatch(t.Context(), r.svc, exampleAPI().String(), []string{web, tools})
	require.NoError(t, err)
	assert.Equal(t, []string{tools}, unitKeys(b.Units))
	require.Len(t, b.LeftOut, 1)
	assert.Equal(t, RowFixing, b.LeftOut[0].State)
	assert.Equal(t, "The batch "+task+" already took it on.", b.LeftOut[0].Reason)

	claimed, err := ClaimedAlerts(t.Context(), r.svc, []string{
		"dependabot:acme-org/example-api#1", "dependabot:acme-org/example-api#7",
		"secret-scanning:acme-org/example-api#201", "not a key",
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"dependabot:acme-org/example-api#1": task}, claimed,
		"a fix of one of its alerts alone checks it too")

	for end, set := range map[string][2]string{
		"done":     {`UPDATE security_fix_claims SET done_at = ?`, `UPDATE security_fix_claims SET done_at = NULL`},
		"released": {`UPDATE security_fix_claims SET released_at = ?`, `UPDATE security_fix_claims SET released_at = NULL`},
	} {
		_, err = r.svc.db.ExecContext(t.Context(), set[0], r.clock.Now().UTC())
		require.NoError(t, err)

		assert.Empty(t, unitOf(t, planOf(t, r, exampleAPI()), web).ClaimedBy, "a claim %s holds nothing", end)

		_, err = r.svc.db.ExecContext(t.Context(), set[1])
		require.NoError(t, err)
	}

	_, err = r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET closed_at = ?`, r.clock.Now().UTC())
	require.NoError(t, err)
	assert.Empty(t, unitOf(t, planOf(t, r, exampleAPI()), web).ClaimedBy, "nor does a resolved batch's")
}

func TestOfTwoBatchesThatPlannedTheSameUnitsOneRecordsThem(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	web := dependabotUnitKey(npmEcosystem, lodashPkg, webManifest)
	first, second := batchOfUnits(t, r, web, "dependabot:npm:ws:web/package.json"), batchOfUnits(t, r, web)

	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(first)))

	late := r.launchedBatch(second)
	late.Branch, late.Worktree = batchBranch+"-2", batchWorktree+"-2"

	err := RecordFix(t.Context(), r.svc, late)
	require.ErrorIs(t, err, ErrClaimed, "checked again in the record's own transaction")
	assert.Equal(t, "The batch sec-example-api-20261128 already took on some of these fixes, so this one isn't recorded.",
		uierr.Message(err))
	assert.Equal(t, []string{batchBranch}, testutil.Column[string](t, r.svc.db, `SELECT task_branch FROM security_fixes`),
		"the second records nothing")
	assert.Equal(t, 8, countRows(t, r, `SELECT COUNT(*) FROM security_fix_claims`), "lodash's six and ws's two, the first's")
}

func TestOpenAlertsReadsEachInTheOrderAsked(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	open, err := OpenAlerts(t.Context(), r.svc, []string{
		"code-scanning:acme-org/example-api#101", "dependabot:acme-org/example-api#999", "dependabot:acme-org/example-api#1",
	})
	require.NoError(t, err)
	require.Len(t, open, 3)
	assert.True(t, open[0].Found)
	assert.Equal(t, KindCodeScanning, open[0].Kind)
	assert.False(t, open[1].Found, "an alert not open")
	assert.True(t, open[2].Found)
	assert.Equal(t, "dependabot:acme-org/example-api#1", open[2].Alert.Key)
}

func TestBatchOfAlertsTakesEachUnitThatHoldsOneWhole(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	b, err := BatchOfAlerts(t.Context(), r.svc, exampleAPI().String(), []string{
		"code-scanning:acme-org/example-api#101", "dependabot:acme-org/example-api#1", "dependabot:acme-org/example-api#2",
		"dependabot:acme-org/example-api#999",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"code-scanning:CodeQL:go/sql-injection", dependabotUnitKey(npmEcosystem, lodashPkg, webManifest)},
		unitKeys(b.Units), "each unit whole, worst first")
	assert.Equal(t, 20, b.Alerts, "the rule's 14 places and lodash's 6 advisories")
	require.Len(t, b.LeftOut, 1)
	assert.True(t, b.LeftOut[0].Gone)
	assert.Equal(t, "dependabot:acme-org/example-api#999", b.LeftOut[0].Key, "an alert no unit holds")

	_, err = BatchOfAlerts(t.Context(), r.svc, exampleAPI().String(), []string{"dependabot:acme-org/example-api#999"})
	require.ErrorIs(t, err, ErrBadBatch)
	assert.Equal(t, "None of the alerts asked for is open on acme-org/example-api any more: look at it again.",
		uierr.Message(err))

	_, err = BatchOfAlerts(t.Context(), r.svc, exampleAPI().String(), []string{"secret-scanning:acme-org/example-api#201"})
	require.ErrorIs(t, err, ErrBadBatch, "a leaked secret is never batched")
}

func TestABatchNamesWhatItLeavesOutAsASentenceDoes(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	web := dependabotUnitKey(npmEcosystem, lodashPkg, webManifest)
	tools := dependabotUnitKey(npmEcosystem, lodashPkg, "tools/package.json")

	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(batchOfUnits(t, r, web, tools))))

	b, err := BatchOfAlerts(t.Context(), r.svc, exampleAPI().String(), []string{
		"dependabot:acme-org/example-api#1", "dependabot:acme-org/example-api#36", "dependabot:acme-org/example-api#7",
		"code-scanning:acme-org/example-api#999", "dependabot:acme-org/quiet@GHSA-2c6m-9xrv-q8fj",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"dependabot:npm:axios:web/package.json"}, unitKeys(b.Units))
	assert.Equal(t, []string{
		"lodash in tools/package.json", "lodash in web/package.json", "code scanning alert #999",
		"GHSA-2c6m-9xrv-q8fj, which the clones raised",
	}, b.LeftOutNames(), "a package left out twice names its manifests, and no key is shown as it is")

	alone := Batch{LeftOut: []LeftOut{
		{Key: web, Label: lodashPkg, Manifest: webManifest}, {Key: "code-scanning:CodeQL:go/x", Gone: true},
	}}
	assert.Equal(t, []string{lodashPkg, "a fix no longer open"}, alone.LeftOutNames())
}

func TestABatchsPullRequestRelatesToTheCardsOfWhatItClaims(t *testing.T) {
	t.Parallel()

	r := unitsRig(t, exampleAPIGitHub(), exampleAPI())
	r.sweep(t)

	b := batchOfUnits(t, r, "dependabot:npm:ws:web/package.json", "code-scanning:CodeQL:go/clear-text-logging")
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))

	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET pr_number = 41, pr_state = 'open'`)
	require.NoError(t, err)

	cards, err := r.svc.cardsOfPulls(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"dependabot:npm/ws": true, "code-scanning:CodeQL/go/clear-text-logging": true},
		cards[keyOfPull(exampleAPI(), 41)])
}

func TestUnitCardIsTheCardOfAUnitsPackage(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]string{
		"dependabot:go:golang.org/x/net:tools/go.mod":                  "dependabot:go/golang.org/x/net",
		"dependabot:maven:org.apache.logging.log4j:log4j-core:pom.xml": "dependabot:maven/org.apache.logging.log4j:log4j-core",
		"code-scanning:CodeQL:go/sql-injection":                        "",
		"dependabot:npm":                                               "",
		"dependabot:npm:lodash":                                        "",
	} {
		assert.Equal(t, want, unitCard(key), key)
	}
}
