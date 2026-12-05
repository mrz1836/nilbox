package secalerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// exampleTarget is acme-org/example-repo set aside whole, named as the window names it.
func exampleTarget() []Target {
	return []Target{{Of: TargetRepo, Key: exampleRepo().Key()}}
}

func TestDismissingARepositorySetsAsideEveryAlertOnItNowAndLater(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	other := otherRepo()

	view, err := r.svc.Dismiss(t.Context(), []Target{{Of: TargetRepo, Key: "Acme-Org/Example-Repo"}})
	require.NoError(t, err, "a repository is named in any case")
	assert.Equal(t, map[triageKey]bool{{of: TargetRepo, key: "acme-org/example-repo"}: true}, r.svc.mustTriage(t),
		"kept under its key")

	assert.Equal(t, []string{advisoryCard}, keysOf(view.Open), "every card of the repository's alerts leaves Open")
	assert.Equal(t, []string{other.Repo}, advisoryRows(t, view.Open), "the advisory's other repository stays")
	assert.ElementsMatch(t, []string{advisoryCard, ruleCard}, keysOf(view.Dismissed))
	assert.Equal(t, 1, view.Badge)

	dismissed := rowOf(t, View{Open: view.Dismissed}, advisoryCard, exampleRepo())
	assert.Equal(t, "acme-org/example-repo", dismissed.RepoKey)
	assert.Equal(t, RowDismissed, dismissed.State)
	assert.NotEmpty(t, dismissed.DismissedAt, "the repository's own dismissal, where it puts the row")
	assert.Empty(t, dismissed.SnoozedUntil)
	assert.Empty(t, cardOf(t, view.Dismissed, advisoryCard).DismissedAt, "no card was dismissed")
	assert.Empty(t, dismissed.Alerts[0].DismissedAt, "nor the alert itself")
	assert.Empty(t, rowOf(t, view, advisoryCard, other).DismissedAt, "the other repository isn't")

	// GitHub raises a new critical alert on the repository dismissed, and one on another.
	r.gh.setGQL(exampleRepo(), listedWith(true, 2, false,
		depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib"), depAlert(4, "GHSA-bbbb-bbbb-bbbb", "CRITICAL", "other-lib")))
	r.gh.setGQL(other, listedWith(true, 2, false,
		depAlert(2, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib"), depAlert(5, "GHSA-cccc-cccc-cccc", "CRITICAL", "third-lib")))
	r.notices.take()
	r.clock.Advance(time.Minute)
	r.checkNow(t)

	view = r.cards(t)
	assert.ElementsMatch(t, []string{advisoryCard, "dependabot:GHSA-cccc-cccc-cccc"}, keysOf(view.Open))
	assert.Contains(t, keysOf(view.Dismissed), "dependabot:GHSA-bbbb-bbbb-bbbb", "a later alert joins it in Dismissed")

	told := r.notices.take()
	require.Len(t, told, 1, "no banner for the repository dismissed, one for the other")
	assert.Equal(t, "dependabot:GHSA-cccc-cccc-cccc", told[0].Card)

	view, err = r.svc.Restore(t.Context(), exampleTarget())
	require.NoError(t, err)
	assert.Empty(t, view.Dismissed, "Restore brings every alert back")
	assert.ElementsMatch(t, []string{
		advisoryCard, ruleCard, "dependabot:GHSA-bbbb-bbbb-bbbb", "dependabot:GHSA-cccc-cccc-cccc",
	}, keysOf(view.Open))
}

func TestSnoozingARepositoryEndsOnItsOwn(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	view, err := r.svc.Snooze(t.Context(), exampleTarget(), 2)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{advisoryCard, ruleCard}, keysOf(view.Snoozed))

	snoozed := rowOf(t, View{Open: view.Snoozed}, ruleCard, exampleRepo())
	assert.Equal(t, RowSnoozed, snoozed.State)
	assert.Equal(t, "2026-11-30T09:00:00Z", snoozed.SnoozedUntil, "two days, at the same time of day")
	assert.Empty(t, snoozed.DismissedAt)

	view, err = r.svc.Dismiss(t.Context(), exampleTarget())
	require.NoError(t, err)
	assert.Empty(t, view.Snoozed, "a dismissal replaces the snooze")
	assert.ElementsMatch(t, []string{advisoryCard, ruleCard}, keysOf(view.Dismissed))

	_, err = r.svc.Snooze(t.Context(), exampleTarget(), 2)
	require.NoError(t, err)

	r.clock.Advance(2*24*time.Hour + time.Second)
	assert.Empty(t, r.cards(t).Snoozed, "back on its own once its time is up")

	r.sweep(t)
	assert.Empty(t, r.svc.mustTriage(t), "and the sweep forgets the snooze that ended")
}

func TestTheMostSpecificTriageWins(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	other := otherRepo()
	alert := alertKey(KindDependabot, exampleRepo(), 1)

	_, err := r.svc.Dismiss(t.Context(), exampleTarget())
	require.NoError(t, err)

	view, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetAlert, Key: alert}}, 3)
	require.NoError(t, err)
	assert.Equal(t, []string{exampleRepo().Repo}, advisoryRows(t, view.Snoozed), "the alert's own snooze before its repository's")
	assert.Equal(t, []string{ruleCard}, keysOf(view.Dismissed), "the repository's other alert stays dismissed")
	assert.Empty(t, rowOf(t, View{Open: view.Snoozed}, advisoryCard, exampleRepo()).SnoozedUntil,
		"the row is where its alert's own triage puts it, not its repository's")
	assert.NotEmpty(t, rowOf(t, View{Open: view.Dismissed}, ruleCard, exampleRepo()).DismissedAt)

	view, err = r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}}, 1)
	require.NoError(t, err)
	assert.Equal(t, []string{exampleRepo().Repo, other.Repo}, advisoryRows(t, view.Snoozed), "the card's before either")
	assert.Equal(t, "2026-11-29T09:00:00Z", cardOf(t, view.Snoozed, advisoryCard).SnoozedUntil)

	view, err = r.svc.Restore(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}, {Of: TargetAlert, Key: alert}})
	require.NoError(t, err)
	assert.Equal(t, []string{other.Repo}, advisoryRows(t, view.Open))
	assert.Equal(t, []string{exampleRepo().Repo}, advisoryRows(t, view.Dismissed), "back to its repository's dismissal")
	assert.Empty(t, view.Snoozed)
	assert.Empty(t, rowOf(t, view, advisoryCard, other).DismissedAt)
}

func TestARepositoryIsSetAsideOnlyWithAnAlertOpen(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	quiet := name(acmeOrg, "quiet-repo")
	r.repos.set([]repo.Name{exampleRepo(), otherRepo(), quiet}, r.repos.rules)
	r.checkNow(t)

	tests := []struct {
		name    string
		key     string
		message string
	}{
		{name: "a repository with no alert open", key: quiet.Key(), message: "That card or alert isn't open on the Security tab any more."},
		{name: "a repository the sweep doesn't read", key: "acme-org/unknown-repo", message: "That card or alert isn't open on the Security tab any more."},
		{name: "a card's key", key: advisoryCard, message: "That repository isn't on the Security tab."},
		{name: "an owner alone", key: "acme-org", message: "That repository isn't on the Security tab."},
		{name: "a name that can't be a repository's", key: "-acme-org/example-repo", message: "That repository isn't on the Security tab."},
	}

	for _, tt := range tests {
		_, err := r.svc.Dismiss(t.Context(), []Target{{Of: TargetRepo, Key: tt.key}})
		require.ErrorIs(t, err, ErrBadTarget, tt.name)
		assert.Equal(t, tt.message, uierr.Message(err), tt.name)
	}

	assert.Empty(t, r.svc.mustTriage(t), "nothing was set aside")

	_, err := r.svc.Restore(t.Context(), exampleTarget())
	require.ErrorIs(t, err, ErrNotSetAside, "a repository not set aside has nothing to bring back")
}

func TestARepositorysTriageIsKeptWhileTheSweepFollowsIt(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	other := otherRepo()

	_, err := r.svc.Dismiss(t.Context(), exampleTarget())
	require.NoError(t, err)

	// GitHub closes every alert on it.
	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.gh.setREST(callCode, exampleRepo(), list(`W/"2"`))
	r.clock.Advance(time.Minute)
	r.sweep(t)

	assert.Equal(t, map[triageKey]bool{{of: TargetRepo, key: exampleRepo().Key()}: true}, r.svc.mustTriage(t),
		"kept while none is open, for the alerts GitHub raises there later")

	// It is no longer cloned: once its closed alerts are forgotten, so is its triage. (A
	// closed alert of an advisory still open elsewhere is kept for the blast radius, so the
	// advisory closes on the other repository too.)
	r.repos.set([]repo.Name{other}, reporules.Rules{Pinned: []string{}, Muted: []string{}})
	r.gh.setGQL(other, listedRepo(true))
	r.clock.Advance(ClosedKept + time.Hour)
	r.sweep(t)

	assert.Empty(t, r.svc.mustTriage(t), "a repository the sweep no longer reads, with no alert stored, is forgotten")
}

// otherRepo is acme-org/other-repo, the triage rig's second repository.
func otherRepo() repo.Name {
	return name(acmeOrg, "other-repo")
}
