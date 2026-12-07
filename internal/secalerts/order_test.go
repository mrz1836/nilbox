package secalerts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// orderRow is a row of owner/name, its state and severity, raised at newest: one alert, one
// unit.
func orderRow(owner, name string, state RowState, severity Severity, newest string) Row {
	return Row{
		Owner: owner, Name: name, State: state, Severity: severity, NewestAt: newest, Lines: []Context{},
		Alerts: []Alert{{Key: string(KindDependabot) + ":" + owner + "/" + name + "#1", Severity: severity, FirstSeenAt: newest}},
		Units:  []RowUnit{{Counts: SeverityCounts{}.plus(severity), Severity: severity, State: state, Pulls: []int{}}},
	}
}

// orderCard is a card of kind keyed key, its severity its worst row's, newest its newest's.
func orderCard(kind Kind, key string, rows ...Row) Card {
	c := Card{Key: key, Kind: kind, Title: key, Rows: rows, Repos: len(rows), States: stateCounts(rows)}

	c.Severity, c.NewestAt = rows[0].Severity, rows[0].NewestAt
	for _, r := range rows {
		if r.Severity.rank() < c.Severity.rank() {
			c.Severity = r.Severity
		}

		if r.NewestAt > c.NewestAt {
			c.NewestAt = r.NewestAt
		}

		if r.State.Asks() {
			c.ToDo++
		}
	}

	return c
}

// orderCards are cards in the Level order, as placeCards leaves them: a leaked secret, a
// critical advisory on two repositories, a high rule on one, and a low advisory on another.
func orderCards() []Card {
	cards := []Card{
		orderCard(KindDependabot, "dependabot:GHSA-crit",
			orderRow("acme-org", "web", RowToDo, SeverityCritical, "2026-11-20T10:00:00Z"),
			orderRow("Acme-Org", "api", RowFixing, SeverityHigh, "2026-11-21T10:00:00Z")),
		orderCard(KindCodeScanning, "code-scanning:CodeQL/go/a",
			orderRow("octo-user", "tools", RowToDo, SeverityHigh, "2026-11-27T10:00:00Z")),
		orderCard(KindDependabot, "dependabot:GHSA-low",
			orderRow("acme-org", "api", RowToDo, SeverityLow, "2026-11-28T09:00:00Z")),
		orderCard(KindSecretScanning, "secret-scanning:acme-org/web#4",
			orderRow("acme-org", "web", RowToDo, SeverityCritical, "2026-11-01T10:00:00Z")),
	}

	sortCards(cards)

	return cards
}

// shownKeys are the headings and card keys of sections, each card with its one row's
// repository in the Repo and Org orders.
func shownKeys(sections []Section) [][]string {
	out := make([][]string, 0, len(sections))

	for _, s := range sections {
		keys := make([]string, 0, 1+len(s.Cards))
		keys = append(keys, "# "+s.Heading)

		for _, c := range s.Cards {
			key := c.Key
			if s.Heading != "" {
				key += " @ " + c.Rows[0].Owner + "/" + c.Rows[0].Name
			}

			keys = append(keys, key)
		}

		out = append(out, keys)
	}

	return out
}

func TestEachOrderPutsTheLeakedSecretsFirst(t *testing.T) {
	t.Parallel()

	cards := orderCards()

	cases := []struct {
		order SortOrder
		want  [][]string
	}{
		{order: SortLevel, want: [][]string{
			{"# ", "secret-scanning:acme-org/web#4"},
			{"# ", "dependabot:GHSA-crit", "code-scanning:CodeQL/go/a", "dependabot:GHSA-low"},
		}},
		{order: SortRecent, want: [][]string{
			{"# ", "secret-scanning:acme-org/web#4"},
			{"# ", "dependabot:GHSA-low", "code-scanning:CodeQL/go/a", "dependabot:GHSA-crit"},
		}},
		{order: SortRepo, want: [][]string{
			{"# ", "secret-scanning:acme-org/web#4"},
			{"# Acme-Org/api", "dependabot:GHSA-crit @ Acme-Org/api", "dependabot:GHSA-low @ acme-org/api"},
			{"# acme-org/web", "dependabot:GHSA-crit @ acme-org/web"},
			{"# octo-user/tools", "code-scanning:CodeQL/go/a @ octo-user/tools"},
		}},
		{order: SortOrg, want: [][]string{
			{"# ", "secret-scanning:acme-org/web#4"},
			{
				"# Acme-Org", "dependabot:GHSA-crit @ Acme-Org/api", "dependabot:GHSA-low @ acme-org/api",
				"dependabot:GHSA-crit @ acme-org/web",
			},
			{"# octo-user", "code-scanning:CodeQL/go/a @ octo-user/tools"},
		}},
	}

	for _, c := range cases {
		t.Run(string(c.order), func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, shownKeys(sections(cards, c.order)))
		})
	}
}

func TestTheOrgOrderListsAnOwnersPinnedRepositoriesFirst(t *testing.T) {
	t.Parallel()

	pinned := orderRow("acme-org", "zeta", RowToDo, SeverityLow, "2026-11-20T10:00:00Z")
	pinned.Pinned = true
	cards := []Card{
		orderCard(KindDependabot, "dependabot:GHSA-a",
			orderRow("acme-org", "alpha", RowToDo, SeverityHigh, "2026-11-20T10:00:00Z"), pinned),
	}

	got := sections(cards, SortOrg)
	assert.Equal(t, [][]string{{"# acme-org", "dependabot:GHSA-a @ acme-org/zeta", "dependabot:GHSA-a @ acme-org/alpha"}},
		shownKeys(got))

	repo := sections(cards, SortRepo)
	require.Len(t, repo, 2)
	assert.Equal(t, "acme-org/zeta", repo[1].Heading)
	assert.True(t, repo[1].Pinned, "a repository heading says its repository is pinned")
}

func TestARepositorysCardIsItsOneRow(t *testing.T) {
	t.Parallel()

	got := sections(orderCards(), SortRepo)
	require.Len(t, got, 4)

	api := got[1].Cards[0]
	assert.Equal(t, "dependabot:GHSA-crit", api.Key, "the card keeps its key, so Fix… opens the whole card")
	assert.Equal(t, 1, api.Repos)
	assert.Equal(t, SeverityHigh, api.Severity, "the row's severity, not the card's")
	assert.Equal(t, "2026-11-21T10:00:00Z", api.NewestAt)
	assert.Equal(t, []StateCount{{State: RowFixing, Count: 1}}, api.States)
	assert.Zero(t, api.ToDo, "a fix runs there")
	assert.False(t, api.Asks)

	web := got[2].Cards[0]
	assert.Equal(t, 1, web.ToDo)
	assert.True(t, web.Asks)
}

func TestNoListShowsAnEmptySection(t *testing.T) {
	t.Parallel()

	for _, order := range SortOrders() {
		assert.Equal(t, []Section{}, sections([]Card{}, order), order)
	}

	assert.Equal(t, emptyShown(), showView(View{Open: []Card{}, Snoozed: []Card{}, Dismissed: []Card{}}, SortOrg))
}

func TestTheOrderIsKeptAcrossLaunches(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	before := r.cards(t)
	assert.Equal(t, SortLevel, before.Order, "Level until the user chooses")

	view, err := r.svc.SetSortOrder(t.Context(), SortRepo)
	require.NoError(t, err)
	assert.Equal(t, SortRepo, view.Order)
	assert.Equal(t, before.Badge, view.Badge, "the badge counts the same whatever the order")
	assert.Equal(t, before.Asking, view.Asking, "and so does its mark")
	assert.Equal(t, before.Open, view.Open, "the lists themselves stay in the Level order")
	require.NotEmpty(t, view.Shown.Open)
	assert.Equal(t, "acme-org/example-repo", view.Shown.Open[0].Heading)

	stored, ok, err := prefs.New(r.svc.prefsDB, nil).Get(t.Context(), KeySortOrder)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "repo", stored)

	r.restart()
	assert.Equal(t, SortRepo, r.cards(t).Order)
}

func TestAnUnknownOrderIsRefused(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	_, err := r.svc.SetSortOrder(t.Context(), "severity")
	require.ErrorIs(t, err, ErrUnknownOrder)
	assert.Equal(t, "Sort the Security tab by level, recent, repo, or org.", uierr.Message(err))

	_, ok, err := prefs.New(r.svc.prefsDB, nil).Get(t.Context(), KeySortOrder)
	require.NoError(t, err)
	assert.False(t, ok, "nothing stored")

	require.NoError(t, prefs.New(r.svc.prefsDB, nil).Set(t.Context(), KeySortOrder, "by-color"))
	assert.Equal(t, SortLevel, r.cards(t).Order, "a value this build doesn't know reads as Level")
}

func TestAFailedWriteKeepsTheOrder(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	_, err := r.svc.SetSortOrder(t.Context(), SortOrg)
	require.NoError(t, err)

	testutil.Exec(t, r.svc.prefsDB, `CREATE TRIGGER refuse_order BEFORE UPDATE ON prefs
		WHEN NEW.key = 'security.view.sort' BEGIN SELECT RAISE(ABORT, 'refused'); END`)

	_, err = r.svc.SetSortOrder(t.Context(), SortRecent)
	require.Error(t, err)
	assert.Equal(t, SortOrg, r.cards(t).Order)
}

func TestTheSwitchOffShowsNoSection(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	view, err := r.svc.SetSortOrder(t.Context(), SortRepo)
	require.NoError(t, err, "the order is kept while the tab is off")
	assert.Equal(t, emptyShown(), view.Shown)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
	assert.Equal(t, SortRepo, r.cards(t).Order)
}

func TestARepoHeadingNamesItsRepositoryAndItsTriage(t *testing.T) {
	t.Parallel()

	r := triageRig(t)

	_, err := r.svc.Dismiss(t.Context(), exampleTarget())
	require.NoError(t, err)

	view, err := r.svc.SetSortOrder(t.Context(), SortRepo)
	require.NoError(t, err)

	require.Len(t, view.Shown.Open, 1)
	assert.Equal(t, "acme-org/other-repo", view.Shown.Open[0].Heading)
	assert.Equal(t, "acme-org/other-repo", view.Shown.Open[0].Repo, "the key its triage takes")
	assert.Empty(t, view.Shown.Open[0].DismissedAt)

	require.Len(t, view.Shown.Dismissed, 1)
	dismissed := view.Shown.Dismissed[0]
	assert.Equal(t, "acme-org/example-repo", dismissed.Repo)
	assert.NotEmpty(t, dismissed.DismissedAt, "its own dismissal, which the heading restores")
	assert.Empty(t, dismissed.SnoozedUntil)
	assert.Len(t, dismissed.Cards, 2)

	view, err = r.svc.SetSortOrder(t.Context(), SortOrg)
	require.NoError(t, err)

	for _, s := range append(view.Shown.Open, view.Shown.Dismissed...) {
		assert.Empty(t, s.Repo, "an owner's heading names no repository")
		assert.Empty(t, s.DismissedAt)
	}
}
