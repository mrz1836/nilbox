package secalerts

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/snooze"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// triageRig is a rig whose sweep found one advisory on two repositories, and a code
// scanning rule on one.
func triageRig(t *testing.T) *rig {
	t.Helper()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo(), other)
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")))
	r.gh.setGQL(other, listedWith(true, 1, false, depAlert(2, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")))
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(3, "go/a", "high")))
	r.checkNow(t)

	return r
}

// The cards the triage rig's sweep finds.
const (
	advisoryCard = "dependabot:GHSA-aaaa-aaaa-aaaa"
	ruleCard     = "code-scanning:CodeQL/go/a"
)

// advisoryRows returns the names of the repositories of the advisory's card in cards,
// sorted.
func advisoryRows(t *testing.T, cards []Card) []string {
	t.Helper()

	rows := cardOf(t, cards, advisoryCard).Rows
	out := make([]string, 0, len(rows))

	for _, row := range rows {
		out = append(out, row.Name)
	}

	slices.Sort(out)

	return out
}

func TestSnoozingACardSetsAsideTheAlertsItHoldsUntilItsTime(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	told := r.events.Count()

	view, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}}, 3)
	require.NoError(t, err)
	assert.Equal(t, []string{ruleCard}, keysOf(view.Open))
	assert.Equal(t, []string{advisoryCard}, keysOf(view.Snoozed))
	assert.Equal(t, "2026-12-01T09:00:00Z", view.Snoozed[0].SnoozedUntil, "three days, at the same time of day")
	assert.Equal(t, []string{"example-repo", "other-repo"}, advisoryRows(t, view.Snoozed))

	assert.Equal(t, event.SecurityUpdated{Open: 3, Cards: 2, Badge: 1}, r.events.All()[told], "the window is told")

	r.gh.setGQL(name(acmeOrg, "third-repo"), listedWith(true, 1, false,
		depAlert(4, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")))
	r.repos.set([]repo.Name{exampleRepo(), name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")}, r.repos.rules)
	r.checkNow(t)

	view = r.cards(t)
	assert.Equal(t, []string{"example-repo", "other-repo"}, advisoryRows(t, view.Snoozed),
		"the snooze keeps the alerts the card held when it was snoozed")
	assert.Equal(t, []string{"third-repo"}, advisoryRows(t, view.Open), "an alert that joins it later brings it back")
	assert.Empty(t, cardOf(t, view.Open, advisoryCard).SnoozedUntil, "the card is open there")
	assert.Equal(t, "2026-12-01T09:00:00Z", cardOf(t, view.Snoozed, advisoryCard).SnoozedUntil)

	_, err = r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}}, 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"example-repo", "other-repo", "third-repo"}, advisoryRows(t, r.cards(t).Snoozed),
		"snoozed again, it takes every alert it holds now")

	r.clock.Advance(3*24*time.Hour + time.Second)
	assert.Equal(t, []string{advisoryCard, ruleCard}, keysOf(r.cards(t).Open), "back on its own once its time is up")

	r.sweep(t)
	assert.Empty(t, r.svc.mustTriage(t), "and the sweep forgets the snooze that ended")
}

func TestSettingAsideOneAlertLeavesTheRestOfItsCard(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	alert := alertKey(KindDependabot, name(acmeOrg, "other-repo"), 2)

	view, err := r.svc.Dismiss(t.Context(), []Target{{Of: TargetAlert, Key: alert}})
	require.NoError(t, err)
	assert.Equal(t, []string{"example-repo"}, advisoryRows(t, view.Open))
	assert.Equal(t, []string{"other-repo"}, advisoryRows(t, view.Dismissed), "the card shows in both places")
	assert.NotEmpty(t, cardOf(t, view.Dismissed, advisoryCard).Rows[0].Alerts[0].DismissedAt)
	assert.Empty(t, cardOf(t, view.Dismissed, advisoryCard).DismissedAt, "the card itself isn't")

	view, err = r.svc.Snooze(t.Context(), []Target{{Of: TargetAlert, Key: alert}}, 1)
	require.NoError(t, err)
	assert.Empty(t, view.Dismissed, "a snooze replaces a dismissal")
	assert.Equal(t, []string{"other-repo"}, advisoryRows(t, view.Snoozed))

	view, err = r.svc.Dismiss(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}})
	require.NoError(t, err)
	assert.Equal(t, []string{"example-repo", "other-repo"}, advisoryRows(t, view.Dismissed),
		"a card's own triage takes every alert on it")
	assert.Empty(t, view.Snoozed)
}

func TestRestoreIsTheUndoOfEither(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	targets := []Target{{Of: TargetCard, Key: ruleCard}, {Of: TargetAlert, Key: alertKey(KindDependabot, exampleRepo(), 1)}}

	_, err := r.svc.Dismiss(t.Context(), targets)
	require.NoError(t, err)

	view, err := r.svc.Restore(t.Context(), targets)
	require.NoError(t, err)
	assert.Equal(t, []string{advisoryCard, ruleCard}, keysOf(view.Open))
	assert.Equal(t, []string{"example-repo", "other-repo"}, advisoryRows(t, view.Open))
	assert.Empty(t, view.Dismissed)

	_, err = r.svc.Restore(t.Context(), targets)
	require.ErrorIs(t, err, ErrNotSetAside, "bringing back what isn't set aside is refused, never told as done")
	assert.Equal(t, "That isn't set aside any more, so there is nothing to bring back.", uierr.Message(err))
}

func TestAnAlertOfACardSetAsideWholeComesBackWithItsCard(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	alert := alertKey(KindDependabot, exampleRepo(), 1)

	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}}, 3)
	require.NoError(t, err)

	_, err = r.svc.Restore(t.Context(), []Target{{Of: TargetAlert, Key: alert}})
	require.ErrorIs(t, err, ErrNotSetAside, "the alert has no triage of its own: only its card's")

	view, err := r.svc.Restore(t.Context(), []Target{{Of: TargetAlert, Key: alert}, {Of: TargetCard, Key: advisoryCard}})
	require.NoError(t, err, "one target set aside is enough")
	assert.Equal(t, []string{"example-repo", "other-repo"}, advisoryRows(t, view.Open))
	assert.Empty(t, view.Snoozed)
}

func TestTriageRefusesWhatItCannotDo(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	card := []Target{{Of: TargetCard, Key: advisoryCard}}

	for _, days := range []int{0, snooze.MaxDays + 1} {
		_, err := r.svc.Snooze(t.Context(), card, days)
		require.ErrorIs(t, err, snooze.ErrInvalidDays)
		assert.Equal(t, "Snooze for 1 to 365 days.", uierr.Message(err))
	}

	for _, targets := range [][]Target{nil, {{Of: "org", Key: acmeOrg}}, {{Of: TargetRepo, Key: advisoryCard}}, {{Of: TargetAlert}}} {
		_, err := r.svc.Dismiss(t.Context(), targets)
		require.ErrorIs(t, err, ErrBadTarget)
	}

	assert.Empty(t, r.svc.mustTriage(t), "nothing was set aside")
}

func TestTheTriageOfWhatIsGoneIsForgotten(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	_, err := r.svc.Dismiss(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}})
	require.NoError(t, err)

	// Triage kept before what it named went: a card and an alert no stored alert keys now.
	testutil.Exec(t, r.svc.db, `INSERT INTO security_triage (target, key, dismissed_at, updated_at)
		VALUES ('card', 'dependabot:GHSA-zzzz-zzzz-zzzz', ?, ?), ('alert', ?, ?, ?)`,
		r.clock.Now().UTC(), r.clock.Now().UTC(), alertKey(KindCodeScanning, exampleRepo(), 99),
		r.clock.Now().UTC(), r.clock.Now().UTC())

	r.sweep(t)
	assert.Equal(t, map[triageKey]bool{{of: TargetCard, key: advisoryCard}: true}, r.svc.mustTriage(t))
}

func TestOnlyWhatIsOpenIsSetAside(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	for _, target := range []Target{
		{Of: TargetCard, Key: "dependabot:GHSA-zzzz-zzzz-zzzz"},
		{Of: TargetAlert, Key: alertKey(KindCodeScanning, exampleRepo(), 99)},
		{Of: TargetAlert, Key: advisoryCard},
	} {
		_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}, target}, 3)
		require.ErrorIs(t, err, ErrBadTarget, target.Key)
		assert.Equal(t, "That card or alert isn't open on the Security tab any more.", uierr.Message(err))

		_, err = r.svc.Dismiss(t.Context(), []Target{target})
		require.ErrorIs(t, err, ErrBadTarget, target.Key)
	}

	assert.Empty(t, r.svc.mustTriage(t), "nothing was set aside")

	_, err := r.svc.Restore(t.Context(), []Target{{Of: TargetCard, Key: "dependabot:GHSA-zzzz-zzzz-zzzz"}})
	require.ErrorIs(t, err, ErrNotSetAside, "bringing back what is gone changes nothing, and says so")
}

// mustTriage returns what the database holds set aside.
func (s *Service) mustTriage(t *testing.T) map[triageKey]bool {
	t.Helper()

	triage, err := s.listTriage(t.Context())
	require.NoError(t, err)

	out := map[triageKey]bool{}
	for k := range triage {
		out[k] = true
	}

	return out
}
