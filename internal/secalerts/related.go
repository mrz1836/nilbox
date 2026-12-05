package secalerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/bump"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
)

// The chip on the inbox's pull requests that relate to an alert, open or just fixed
// (JustFixed): each exact and free, from what the app already holds. A pull request
// relates to an alert when its head branch is the task branch a fix's launch recorded in
// that repository (RelatedFix), when the alert's own Dependabot update names it
// (RelatedDependabot), or when its title bumps the advisory's package to its first patched
// version or past it, in a repository with that advisory open (RelatedBump). A row the
// clones alone raise (Row.Blast, not behind) relates as an open alert does, by the first
// rule and the third.

// Related is the inbox's pull requests that relate to a security alert, for the chip on
// their cards and in the review sheet's header. Every list is never nil; it is empty while
// the switch is off.
type Related struct {
	Enabled bool          `json:"enabled"`
	Pulls   []RelatedItem `json:"pulls"`
}

// RelatedItem is one of the inbox's pull requests and the alerts it relates to, a chip
// for each card.
type RelatedItem struct {
	ItemID int64  `json:"itemId"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Chips  []Chip `json:"chips"`
}

// Chip is one card a pull request relates to, as its chip says it: an advisory's GHSA ID
// and severity, a code scanning rule's tool and ID, or a secret's type; the alert's
// summary for its hover; and the card's key, which the window opens in the Security tab.
type Chip struct {
	// CardKey is the card to open, "" once every alert of it on the repository closed.
	CardKey  string    `json:"cardKey"`
	Kind     Kind      `json:"kind"`
	By       RelatedBy `json:"by"`
	Severity Severity  `json:"severity"`

	// GHSA is a Dependabot card's advisory, Tool and RuleID a code scanning card's rule,
	// and SecretType a secret's type, as GitHub names it; "" for the other kinds.
	GHSA       string `json:"ghsa"`
	Tool       string `json:"tool"`
	RuleID     string `json:"ruleId"`
	SecretType string `json:"secretType"`

	// Summary is the alert's one line, for the chip's hover, and URL its page on GitHub.
	Summary string `json:"summary"`
	URL     string `json:"url"`

	// Fixed reports every alert of the card on the repository closed: just fixed.
	Fixed bool `json:"fixed"`
}

// relatedAlert is an alert a pull request may relate to: open, or closed just now.
type relatedAlert struct {
	shownAlert

	closed bool
}

// Related returns the inbox's pull requests that relate to an open or just fixed alert,
// each with a chip for each card, by item. It asks GitHub nothing. While the switch is off,
// it holds none. The chips are built once per change of what they are built from, which
// every read shares (cache.go), so no caller changes what it returns.
func (s *Service) Related(ctx context.Context) (Related, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	out := Related{Pulls: []RelatedItem{}}

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return out, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return out, nil
	}

	out.Enabled = true

	src, err := s.readRelatedSource(ctx, cfg, s.now())
	if err != nil {
		return out, err
	}

	b, err := s.chipsBuilt(ctx, src)
	if err != nil {
		return out, err
	}

	s.rememberRelated(b.pulls)

	return b.related, nil
}

// chipsBuilt are the chips of src: as last built, while they have its key, else a build of
// their own, which every read with the same key shares while it runs.
func (s *Service) chipsBuilt(ctx context.Context, src *relatedSource) (*chipsBuild, error) {
	if last := s.chips.get(); last != nil && last.key == src.key {
		return last, nil
	}

	at := s.chips.start()

	return s.chips.flight.Do(ctx, src.key, func(context.Context) (*chipsBuild, error) {
		b, err := s.buildChips(src)
		if err == nil {
			s.chips.keep(at, b)
		}

		return b, err
	})
}

// buildChips builds the chips of src: every pull request of the inbox that relates to an
// alert, open or just fixed, or a row the clones alone raise, with a chip for each card,
// by item. It reads nothing the swap guards.
func (s *Service) buildChips(src *relatedSource) (*chipsBuild, error) {
	s.chips.builds.Add(1)

	alerts, facts, err := s.decodeChips(src)
	if err != nil {
		return nil, err
	}

	fixes := append(slices.Clone(facts.fixes), decodeFixes(src.resolved)...)
	onRepo := byRepoKey(alerts)
	out := Related{Enabled: true, Pulls: []RelatedItem{}}

	for _, p := range facts.byNumber {
		if chips := chipsOf(p, onRepo[p.Repo.Key()], fixes, facts); len(chips) > 0 {
			out.Pulls = append(out.Pulls, RelatedItem{ItemID: p.ItemID, Repo: p.Repo.String(), Number: p.Number, Chips: chips})
		}
	}

	slices.SortFunc(out.Pulls, func(a, b RelatedItem) int { return cmp.Compare(a.ItemID, b.ItemID) })

	return &chipsBuild{related: out, pulls: facts.related, key: src.key}, nil
}

// decodeChips decodes src: the alerts a pull request may relate to (relatedAlerts), and the
// facts the chips read, the merges aside.
func (s *Service) decodeChips(src *relatedSource) ([]relatedAlert, *rowFacts, error) {
	open, err := s.decodeOpen(src.alerts, src.alertsKey)
	if err != nil {
		return nil, nil, err
	}

	open = withoutGeneric(open, src.cfg.GenericSecrets)

	closed, err := closedOf(src.justClosed, src.cfg.GenericSecrets)
	if err != nil {
		return nil, nil, err
	}

	radii, err := s.radiusFrom(&src.baseSource, open, viewCapsOf(src.caps))
	if err != nil {
		return nil, nil, err
	}

	facts, err := factsFrom(src.now, s.home, src.fixes, nil, src.pulls)
	if err != nil {
		return nil, nil, err
	}

	return relatedAlerts(open, radii, closed), facts, nil
}

// byRepoKey is alerts by the key of their repository, each repository's in the order of
// alerts.
func byRepoKey(alerts []relatedAlert) map[string][]relatedAlert {
	out := map[string][]relatedAlert{}

	for _, a := range alerts {
		out[a.repoKey()] = append(out[a.repoKey()], a)
	}

	return out
}

// relatedAlerts are the alerts a pull request may relate to: the open ones (open), the
// rows the clones alone raise (radii), which relate as an open alert does, by a fix of one
// and a pull request that bumps the package there, and those closed just now (closed).
func relatedAlerts(open []shownAlert, radii map[string]cardRadius, closed []relatedAlert) []relatedAlert {
	alerts := make([]relatedAlert, 0, len(open)+len(closed))
	for _, a := range append(slices.Clone(open), radiusAlerts(radii)...) {
		alerts = append(alerts, relatedAlert{shownAlert: a})
	}

	return append(alerts, closed...)
}

// chipsOf returns the chips of p, one of the inbox's pull requests, a card each, in the
// order of RelatedBy, then by card: the cards of its repository's alerts among alerts (on
// its repository alone, as byRepoKey gathers them) it relates to, by the first rule, in the
// order of RelatedBy, that relates it to any alert of each, each worked out from every alert
// of the card there, so it is fixed only once none is open. Each pull request related is
// noted in facts, for a merge of it.
func chipsOf(p InboxPull, alerts []relatedAlert, fixes []fixRow, facts *rowFacts) []Chip {
	order := []RelatedBy{RelatedFix, RelatedDependabot, RelatedBump}
	how := map[string]RelatedBy{}
	to := pullTo(p, fixes, facts)

	for _, a := range alerts {
		by, ok := to.relatedBy(a)
		if was, seen := how[a.cardKey()]; ok && (!seen || slices.Index(order, by) < slices.Index(order, was)) {
			how[a.cardKey()] = by
		}
	}

	chips := make([]Chip, 0, len(how))

	for key, by := range how {
		chips = append(chips, chipOf(key, by, cardOn(alerts, key, p)))
		facts.relate(p.Repo, facts.pullContext(p.Repo, p.Number, by, pullRead{state: PullOpen}), key)
	}

	slices.SortFunc(chips, func(a, b Chip) int {
		return cmp.Or(
			cmp.Compare(slices.Index(order, a.By), slices.Index(order, b.By)),
			strings.Compare(a.CardKey+a.URL, b.CardKey+b.URL),
		)
	})

	return chips
}

// relating is one of the inbox's pull requests as the chips relate it: its repository's
// key, the fixes it is the pull request of, and the dependency update its title says, if
// any, each worked out once for every alert it is checked against.
type relating struct {
	pull   InboxPull
	repo   string
	fixes  []fixRow
	update bump.Update
	bumps  bool
}

// pullTo is p as the chips relate it, among fixes, by facts.
func pullTo(p InboxPull, fixes []fixRow, facts *rowFacts) relating {
	r := relating{pull: p, repo: p.Repo.Key()}
	r.update, r.bumps = facts.updates[pullKey{repo: r.repo, number: p.Number}]

	for _, f := range fixes {
		if fromFix(p, r.repo, f) {
			r.fixes = append(r.fixes, f)
		}
	}

	return r
}

// relatedBy is the first rule that relates r's pull request to alert a, false for none:
// from a fix of a's card, Dependabot's own for a, or, for a open, a bump of its package
// past the first patched version.
func (r relating) relatedBy(a relatedAlert) (RelatedBy, bool) {
	if a.repoKey() != r.repo {
		return "", false
	}

	switch {
	case slices.ContainsFunc(r.fixes, func(f fixRow) bool { return f.fixes(a.shownAlert) }):
		return RelatedFix, true
	case a.row.pull != nil && a.row.pull.Number == r.pull.Number:
		return RelatedDependabot, true
	case r.bumps && !a.closed && bumpsPast(r.update, a.shownAlert):
		return RelatedBump, true
	default:
		return "", false
	}
}

// fromFix reports whether p, on the repository keyed repo, is the pull request fix f
// opened: from its task branch, or the one the sweep found from it, in its repository,
// never one from a fork.
func fromFix(p InboxPull, repo string, f fixRow) bool {
	return !p.IsCrossRepository && f.key() == repo &&
		(p.Branch != "" && p.Branch == f.branch || f.prNumber == p.Number)
}

// cardOn returns every alert of the card key among alerts on p's repository, open or just
// fixed, whichever of them relates p to it.
func cardOn(alerts []relatedAlert, key string, p InboxPull) []relatedAlert {
	var out []relatedAlert

	repo := p.Repo.Key()

	for _, a := range alerts {
		if a.repoKey() == repo && a.cardKey() == key {
			out = append(out, a)
		}
	}

	return out
}

// chipOf is the chip of the card key, related by by, from alerts, every alert of it on one
// repository: its worst open alert's, or, once every one closed, the worst of those, fixed.
func chipOf(key string, by RelatedBy, alerts []relatedAlert) Chip {
	slices.SortStableFunc(alerts, func(a, b relatedAlert) int {
		return cmp.Or(compareTrue(!a.closed, !b.closed), cmp.Compare(a.row.severity.rank(), b.row.severity.rank()))
	})

	a := alerts[0]
	f := a.row.fields
	chip := Chip{CardKey: key, Kind: a.kind, By: by, Severity: a.row.severity, URL: a.row.url, Fixed: a.closed}

	if chip.Fixed {
		chip.CardKey = ""
	}

	switch a.kind {
	case KindDependabot:
		chip.GHSA, chip.Summary = a.row.group, f.Summary
	case KindCodeScanning:
		chip.Tool, chip.RuleID = f.Tool, cmp.Or(f.RuleID, f.RuleName)
		chip.Summary = cmp.Or(f.RuleDescription, f.RuleName, f.Message)
	case KindSecretScanning:
		chip.SecretType, chip.Summary = f.SecretType, cmp.Or(f.SecretTypeName, f.SecretType)
	}

	return chip
}

// closedOf decodes rows, alerts GitHub closed on the repositories the sweep reads, but the
// generic secrets' while their switch is off (generic).
func closedOf(rows []queries.ListClosedAlertsSinceRow, generic bool) ([]relatedAlert, error) {
	out := make([]relatedAlert, 0, len(rows))

	for _, r := range rows {
		a, err := decodeShown(queries.ListShownAlertsRow(r))
		if err != nil {
			return nil, err
		}

		if generic || a.list() != ListGenericSecrets {
			out = append(out, relatedAlert{shownAlert: a, closed: true})
		}
	}

	return out, nil
}
