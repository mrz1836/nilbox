package secalerts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The order the Security tab shows its cards in, one choice for every list, which the user
// picks with the toggle at the right of the tab's header and the app keeps across launches.
// Every order lives here, the Level order's sortCards included: the window shows the
// sections a view's Shown holds as they come, and filters them, but never orders them.

// KeySortOrder is the preference the tab's order is kept under. Secalerts alone writes it
// (SetSortOrder), as it writes no other key; an unknown value reads as SortLevel.
const KeySortOrder = "security.view.sort"

// Shown is each list's cards as the tab shows them in the view's Order, in sections. Every
// list is never nil, and holds no section without a card.
type Shown struct {
	Open      []Section `json:"open"`
	Snoozed   []Section `json:"snoozed"`
	Dismissed []Section `json:"dismissed"`
}

// Section is a run of cards under one heading, in order: cards by fix (Cards) in the fix
// lens, and repositories' cards (Repos) in the repository lens, the other list empty.
type Section struct {
	// Heading is the repository its cards are on ("owner/name") in the Repo order, or the
	// owner they belong to in the Org order; "" for none: the leaked secrets, first in every
	// order of the fix lens, and every card of the Level and Recent orders, and of the
	// repository lens's A to Z order.
	Heading string `json:"heading"`

	// Pinned reports a repository heading's repository pinned, by its own rule or its
	// org's, which the Org order lists first within its owner.
	Pinned bool `json:"pinned"`

	// Repo names a Repo-order heading's repository for its triage, as a Target of
	// TargetRepo (owner/name in lower case), "" for every other section.
	Repo string `json:"repo"`

	// SnoozedUntil is when a Repo-order heading's repository's own snooze ends, and
	// DismissedAt when the user dismissed it whole, as RFC 3339, "" for none, and for a
	// section that triage doesn't put where it is (Row.SnoozedUntil and DismissedAt).
	SnoozedUntil string `json:"snoozedUntil"`
	DismissedAt  string `json:"dismissedAt"`

	// Cards are its cards by fix. In the Repo and Org orders each is a card's row for one
	// repository alone (Rows holds that one row), with the card's key, title, and part, and
	// its counts, severity, and times that row's; a leaked secret's card has one row anyway.
	// Repos are its repositories' cards (repocards.go). Neither is ever nil.
	Cards []Card     `json:"cards"`
	Repos []RepoCard `json:"repos"`
}

// emptyShown is Shown with every list empty.
func emptyShown() Shown {
	return Shown{Open: []Section{}, Snoozed: []Section{}, Dismissed: []Section{}}
}

// showView orders each of v's lists by order, in sections.
func showView(v View, order SortOrder) Shown {
	return Shown{Open: sections(v.Open, order), Snoozed: sections(v.Snoozed, order), Dismissed: sections(v.Dismissed, order)}
}

// sections orders cards, in the Level order as placeCards leaves them, by order: the
// leaked secrets first, in the order's own order, under no heading; then, for Level and
// Recent, every other card under no heading, and for Repo and Org, each card's rows one
// card each, under the heading of their repository or of its owner.
func sections(cards []Card, order SortOrder) []Section {
	out := []Section{}

	if order == SortRecent {
		cards = slices.Clone(cards)
		slices.SortStableFunc(cards, compareRecent)
	}

	secrets, rest := splitSecrets(cards)
	if len(secrets) > 0 {
		out = append(out, Section{Cards: secrets, Repos: []RepoCard{}})
	}

	switch order {
	case SortRepo:
		return append(out, byRepo(rest)...)
	case SortOrg:
		return append(out, byOrg(rest)...)
	case SortLevel, SortRecent:
	}

	if len(rest) > 0 {
		out = append(out, Section{Cards: rest, Repos: []RepoCard{}})
	}

	return out
}

// splitSecrets splits cards, each list in the order given, into the leaked secrets' and the
// rest.
func splitSecrets(cards []Card) (secrets, rest []Card) {
	secrets, rest = []Card{}, []Card{}

	for _, c := range cards {
		if c.Kind == KindSecretScanning {
			secrets = append(secrets, c)
		} else {
			rest = append(rest, c)
		}
	}

	return secrets, rest
}

// compareRecent orders the newest card first, by when its newest alert was raised, then by
// key. Every time is RFC 3339 in UTC (clock.Format), so its text sorts in time order.
func compareRecent(a, b Card) int {
	return cmp.Or(strings.Compare(b.NewestAt, a.NewestAt), strings.Compare(a.Key, b.Key))
}

// repoCards are the cards one repository's rows make, one card a row, and the
// repository's own triage where it puts any of them.
type repoCards struct {
	owner, name               string
	pinned                    bool
	cards                     []Card
	snoozedUntil, dismissedAt string
}

// key is the repository's owner/name in lower case, which orders it.
func (r repoCards) key() string {
	return strings.ToLower(r.owner + "/" + r.name)
}

// perRepo splits each card into one card per row, gathered by repository, each
// repository's in the Level order, the repositories A to Z by owner/name ignoring case.
func perRepo(cards []Card) []repoCards {
	by := map[string]*repoCards{}

	for _, c := range cards {
		for _, row := range c.Rows {
			key := strings.ToLower(row.Owner + "/" + row.Name)

			r, ok := by[key]
			if !ok {
				r = &repoCards{owner: row.Owner, name: row.Name}
				by[key] = r
			}

			r.pinned = r.pinned || row.Pinned
			r.snoozedUntil, r.dismissedAt = cmp.Or(r.snoozedUntil, row.SnoozedUntil), cmp.Or(r.dismissedAt, row.DismissedAt)
			r.cards = append(r.cards, narrowCard(c, row))
		}
	}

	out := make([]repoCards, 0, len(by))
	for _, r := range by {
		sortCards(r.cards)
		out = append(out, *r)
	}

	slices.SortFunc(out, func(a, b repoCards) int { return strings.Compare(a.key(), b.key()) })

	return out
}

// byRepo is the Repo order of cards: a section for each repository, A to Z, its cards one
// row each, in the Level order, each naming its repository and that repository's own
// triage where it puts the section.
func byRepo(cards []Card) []Section {
	repos := perRepo(cards)
	out := make([]Section, 0, len(repos))

	for _, r := range repos {
		out = append(out, Section{
			Heading: r.owner + "/" + r.name, Pinned: r.pinned, Repo: r.key(), Cards: r.cards, Repos: []RepoCard{},
			SnoozedUntil: r.snoozedUntil, DismissedAt: r.dismissedAt,
		})
	}

	return out
}

// byOrg is the Org order of cards: a section for each owner, A to Z, its repositories
// together, the pinned ones first, then A to Z by name, each repository's cards one row
// each, in the Level order.
func byOrg(cards []Card) []Section {
	repos := perRepo(cards)

	slices.SortStableFunc(repos, func(a, b repoCards) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.owner), strings.ToLower(b.owner)),
			compareTrue(a.pinned, b.pinned),
			strings.Compare(a.key(), b.key()),
		)
	})

	out := []Section{}

	for _, r := range repos {
		if n := len(out); n > 0 && strings.EqualFold(out[n-1].Heading, r.owner) {
			out[n-1].Cards = append(out[n-1].Cards, r.cards...)

			continue
		}

		out = append(out, Section{Heading: r.owner, Cards: slices.Clone(r.cards), Repos: []RepoCard{}})
	}

	return out
}

// narrowCard is c as one repository's row alone shows it: the card's key, kind, group,
// title, part, and triage, with row as its one row, and its severity, counts, and times
// that row's, a package's advisories and bump only the row's (narrowPackage); what the
// card says of the clones checked for its blast radius stays on the card the Level and
// Recent orders show.
func narrowCard(c Card, row Row) Card {
	out := c
	out.Rows, out.Blast = []Row{row}, nil
	out.Package = narrowPackage(c.Package, row)
	out.Repos, out.Alerts = 1, len(row.Alerts)
	out.Severity, out.NewestAt = row.Severity, row.NewestAt
	out.DevelopmentOnly = c.Kind == KindDependabot && row.DevelopmentOnly
	out.States = stateCounts(out.Rows)
	out.ToDo, out.Asks = 0, row.Counts()

	if row.State.Asks() {
		out.ToDo = 1
	}

	if first := firstSeen(row.Alerts); first != "" {
		out.FirstSeenAt = first
	}

	sumWork(&out)

	return out
}

// firstSeen is the earliest of alerts' first-seen times, "" for none.
func firstSeen(alerts []Alert) string {
	first := ""

	for _, a := range alerts {
		if first == "" || a.FirstSeenAt < first {
			first = a.FirstSeenAt
		}
	}

	return first
}

// viewPrefs are the tab's own choices a view is built in, each the value as kept, "" when
// none is: the order (KeySortOrder) and the lens (KeyLens). Both are part of the view's key.
type viewPrefs struct {
	Order string
	Lens  string
}

// keptView reads the tab's order and lens as kept.
func (s *Service) keptView(ctx context.Context) (viewPrefs, error) {
	order, _, err := s.prefs.Get(ctx, KeySortOrder)
	if err != nil {
		return viewPrefs{}, fmt.Errorf("read the Security tab's order: %w", err)
	}

	lens, _, err := s.prefs.Get(ctx, KeyLens)
	if err != nil {
		return viewPrefs{}, fmt.Errorf("read the Security tab's lens: %w", err)
	}

	return viewPrefs{Order: order, Lens: lens}, nil
}

// keptViewOrNone is the tab's order and lens as kept, for a view with nothing to show (the
// switch off): none, so the defaults, when they can't be read, which is logged, since the
// empty view still reads.
func (s *Service) keptViewOrNone(ctx context.Context) viewPrefs {
	prefs, err := s.keptView(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "could not read the Security tab's order and lens", "error", err)
	}

	return prefs
}

// orderOf is the tab's order kept as value: Level when none is kept, or one this build
// doesn't know.
func orderOf(value string) SortOrder {
	if order := SortOrder(value); order.Valid() {
		return order
	}

	return SortLevel
}

// SetSortOrder keeps order as the Security tab's order for every list, writing it and
// reading it back in one transaction, and returns the view in it. An order this build
// doesn't know is refused, and nothing is stored.
func (s *Service) SetSortOrder(ctx context.Context, order SortOrder) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if !order.Valid() {
		return View{}, uierr.New("Sort the Security tab by level, recent, repo, or org.",
			fmt.Errorf("%w: %q", ErrUnknownOrder, order))
	}

	if err := s.keepChoice(ctx, KeySortOrder, string(order), ErrUnknownOrder); err != nil {
		return View{}, fmt.Errorf("keep the Security tab's order: %w", err)
	}

	// The order written is in the view's key, so this is a view built in it.
	b, err := s.built(ctx)

	return b.view, err
}

// keepChoice writes value under key, one of the tab's own choices, and reads it back in one
// transaction on the Config's own pool, failing with unknown when it reads back otherwise.
func (s *Service) keepChoice(ctx context.Context, key, value string, unknown error) error {
	return store.InTx(ctx, s.prefsDB, func(tx *sql.Tx) error {
		p := s.prefs.WithTx(tx)

		if err := p.Set(ctx, key, value); err != nil {
			return err
		}

		stored, _, err := p.Get(ctx, key)
		if err == nil && stored != value {
			err = fmt.Errorf("%w: kept %q", unknown, stored)
		}

		return err
	})
}
