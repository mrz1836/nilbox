package secalerts

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
)

// The repository lens (LensRepo): a card per repository in each list, the fix units that
// clear its alerts there grouped under it (Dependabot's by ecosystem and manifest, code
// scanning's by tool, the leaked secrets last), each as its line says it (UnitSummary, no
// alert one by one), with what they count and what is already happening about them. Its
// cards read the same alerts, triage, and states as the cards by fix: a unit is what the
// Fix dialog reads (RepoFixPlan), and a leaked secret stays inside its repository's card.

// RepoCard is one repository's alerts in one list, as the repository lens shows them.
type RepoCard struct {
	// Key names the card, repo:<owner>/<name>, the name in lower case; Owner and Name are the
	// repository as GitHub spells them, and RepoKey names it for its triage, as a Target of
	// TargetRepo (owner/name in lower case).
	Key     string `json:"key"`
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	// Pinned reports the repository pinned, by its own rule or its org's, and Cloned it among
	// the user's clones; one that isn't is pinned alone.
	Pinned bool `json:"pinned"`
	Cloned bool `json:"cloned"`

	// Edge is whose move it is (repoEdge): an agent's while one is at work on a unit, the
	// user's while a unit asks something of them, someone else's otherwise, none in the
	// Snoozed and Dismissed lists.
	Edge RepoEdge `json:"edge"`

	// Severity is the worst of its units' (a clone row's included), Alerts how many alerts it
	// holds, Counts those by severity (a leaked secret is critical), and Kinds those by kind.
	Severity Severity       `json:"severity"`
	Alerts   int            `json:"alerts"`
	Counts   SeverityCounts `json:"counts"`
	Kinds    KindCounts     `json:"kinds"`

	// Units are its fix units, grouped: Dependabot's groups, then code scanning's, then the
	// leaked secrets, each group where its worst unit comes worst first (compareUnits), its
	// units worst first within it. Never nil.
	Units []UnitSummary `json:"units"`

	// ToDo is how many of its units still ask something of the user (RowState.Asks), Fixing
	// how many a fix's agent session works on (RowFixing), and Pulls the numbers of the pull
	// requests open about its units, each once, in the order of its units (never nil). Asks
	// reports a unit that counts toward the badge's mark: it asks, and is neither low nor
	// only on development dependencies.
	ToDo   int   `json:"toDo"`
	Fixing int   `json:"fixing"`
	Pulls  []int `json:"pulls"`
	Asks   bool  `json:"asks"`

	// OldestAt is when its oldest alert was raised, and NewestAt its newest (GitHub's time,
	// else when the app first saw it), as RFC 3339, "" for a repository the clones alone
	// raise rows on.
	OldestAt string `json:"oldestAt"`
	NewestAt string `json:"newestAt"`

	// Sessions are the agent sessions of the fixes launched for its alerts, each in its fix's
	// task worktree, newest first, those that ended lately included (as a row's), never nil.
	Sessions []SessionContext `json:"sessions"`

	// SnoozedUntil is when the repository's own snooze ends, and DismissedAt when the user
	// dismissed it whole, as RFC 3339, "" for none and where its own triage doesn't put the
	// card (as Row.SnoozedUntil).
	SnoozedUntil string `json:"snoozedUntil"`
	DismissedAt  string `json:"dismissedAt"`
}

// KindCounts counts alerts by kind.
type KindCounts struct {
	Dependabot     int `json:"dependabot"`
	CodeScanning   int `json:"codeScanning"`
	SecretScanning int `json:"secretScanning"`
}

// plus is c with n alerts of kind more.
func (c KindCounts) plus(kind Kind, n int) KindCounts {
	switch kind {
	case KindDependabot:
		c.Dependabot += n
	case KindCodeScanning:
		c.CodeScanning += n
	case KindSecretScanning:
		c.SecretScanning += n
	}

	return c
}

// add is c and o summed.
func (c SeverityCounts) add(o SeverityCounts) SeverityCounts {
	return SeverityCounts{
		Critical: c.Critical + o.Critical, High: c.High + o.High, Medium: c.Medium + o.Medium, Low: c.Low + o.Low,
	}
}

// repoCardPrefix is the first word of a repository's card's key.
const repoCardPrefix = "repo:"

// unitGroup is the group a repository's card lists u under: Dependabot's by its ecosystem,
// in lower case, and its manifest (dependabot:<ecosystem>:<manifest>), code scanning's by its
// tool (code-scanning:<tool>), and every leaked secret in one (secret-scanning).
func unitGroup(u Unit) string {
	switch u.Kind {
	case KindDependabot:
		return string(KindDependabot) + ":" + strings.ToLower(u.Ecosystem) + ":" + u.Manifest
	case KindCodeScanning:
		return string(KindCodeScanning) + ":" + u.Tool
	case KindSecretScanning:
		return string(KindSecretScanning)
	default:
		return string(u.Kind)
	}
}

// placedUnit is a fix unit of one repository's alerts in one place, stated there (unitAt):
// the unit, the key of the card by fix its alerts are on, and what it was made of.
type placedUnit struct {
	unit   Unit
	card   string
	alerts []shownAlert
	radii  []unitRadius
}

// counts reports whether u counts toward the badge's mark, as a row does (Row.Counts): it
// asks something of the user, and it is neither low nor only on development dependencies.
func (u *placedUnit) counts() bool {
	return u.unit.State.Asks() && u.unit.Severity != SeverityLow && u.unit.Scope != ScopeDevelopment
}

// unitSink gathers a view's fix units as its cards' rows are built (addUnits), by place and
// repository, and holds the .NET project files each repository's alerts in each place name
// (projectsByFolder), which fold NuGet's lockfile. A unit's alerts are always one card's on
// one repository, so a card's row groups its own into units, as RepoFixPlan groups a whole
// repository's, and weighs them once.
type unitSink struct {
	units    [3]map[string][]*placedUnit
	projects [3]map[string]map[string][]string
}

// newUnitSink is an empty unitSink for the alerts of byPlace, each place's by card.
func newUnitSink(byPlace [3]map[string][]shownAlert) *unitSink {
	s := &unitSink{}

	for i, groups := range byPlace {
		s.units[i], s.projects[i] = map[string][]*placedUnit{}, projectsByRepo(groups)
	}

	return s
}

// projectsByRepo are the .NET project files the Dependabot alerts of groups, one place's by
// card, name, by repository and folder (projectsByFolder): none on most.
func projectsByRepo(groups map[string][]shownAlert) map[string]map[string][]string {
	manifests := map[string][]string{}

	for _, in := range groups {
		for _, a := range in {
			if m := a.row.fields.ManifestPath; a.kind == KindDependabot && dotnetProject(path.Base(m)) {
				manifests[a.repoKey()] = append(manifests[a.repoKey()], m)
			}
		}
	}

	out := make(map[string]map[string][]string, len(manifests))

	for key, m := range manifests {
		out[key] = projectsByFolder(m)
	}

	return out
}

// sorted has each repository's units worst first (compareUnits).
func (s *unitSink) sorted() [3]map[string][]*placedUnit {
	for _, byRepo := range s.units {
		for _, units := range byRepo {
			slices.SortFunc(units, func(a, b *placedUnit) int { return compareUnits(a.unit, b.unit) })
		}
	}

	return s.units
}

// addUnits groups a card's row's alerts and clone rows (radii) on the repository keyed repo,
// in the place at, into fix units (groupUnitsWith), each with what is already happening about
// it there (unitAt), weighed as the row was (w) when it is the row's one unit, as most rows
// are, and keeps them in p's sink; it returns how many units the row makes (Row.Units). A
// clone row whose alert GitHub closed, its clone behind, is no unit (groupUnits).
func (p placing) addUnits(at place, repo string, alerts []shownAlert, radii []unitRadius, w weighed) int {
	if p.units == nil {
		return 0
	}

	weighedRadii := len(radii)
	if slices.ContainsFunc(radii, noUnit) {
		radii = slices.DeleteFunc(slices.Clone(radii), noUnit)
	}

	if len(alerts) == 0 && len(radii) == 0 {
		return 0
	}

	projects := p.units.projects[at][repo]

	if len(radii) == 0 && oneUnit(alerts, projects) {
		p.keepUnit(at, repo, oneGroup(alerts, projects), w)

		return 1
	}

	grouped := groupUnitsWith(alerts, radii, projects)

	for _, g := range grouped {
		gw := w
		if len(grouped) > 1 || len(radii) != weighedRadii {
			gw = p.weigh(g.unit.Kind, g.alerts, g.radii)
		}

		p.keepUnit(at, repo, g, gw)
	}

	return len(grouped)
}

// keepUnit keeps in p's sink g, a fix unit of the repository keyed repo in the place at,
// weighed as w, stated there (unitAt).
func (p placing) keepUnit(at place, repo string, g groupedUnit, w weighed) {
	context, partly := p.unitAt(g, at, w)
	p.units.units[at][repo] = append(p.units.units[at][repo], &placedUnit{
		unit: withState(g.unit, context, partly), card: unitCard(g), alerts: g.alerts, radii: g.radii,
	})
}

// noUnit reports a clone row that makes no unit: GitHub closed its alert, its clone behind,
// or it names no go.mod.
func noUnit(r unitRadius) bool {
	return r.row.behind || len(r.row.hits) == 0
}

// unitCard is the key of the card by fix g's alerts are on, its clone rows' card for a unit
// of those alone.
func unitCard(g groupedUnit) string {
	if len(g.alerts) > 0 {
		return g.alerts[0].cardKey()
	}

	return g.radii[0].card
}

// unitAt is what is already happening about g, weighed as w, in the place at: in the open
// list, unitState's; set aside, the first context that covers it all the same, else its
// triage there, as a card's row there says it (weighed.lead).
func (p placing) unitAt(g groupedUnit, at place, w weighed) (Context, []Context) {
	state, partly := stateOf(w)
	if state.State != RowToDo || at == placeOpen {
		return state, partly
	}

	triage := triageContexts(g.alerts, at, p)
	if len(g.alerts) == 0 {
		triage = cardTriageContexts(g.radii[0].card, at, p)
	}

	if len(triage) > 0 {
		state = triage[0]
	}

	return state, partly
}

// repoLists are the repositories' cards of each place, each list in the Level order
// (compareRepoLevel), from pl's units.
func (pl placed) repoLists() [3][]RepoCard {
	var out [3][]RepoCard

	for i, units := range pl.units {
		also := reposByCard(units)
		out[i] = make([]RepoCard, 0, len(units))

		for _, key := range slices.Sorted(maps.Keys(units)) {
			out[i] = append(out[i], buildRepoCard(key, units[key], place(i), also, pl.p))
		}

		slices.SortFunc(out[i], compareRepoLevel)
	}

	return out
}

// reposByCard is on how many repositories units, one place's by repository, hold a unit of
// each card by fix, by the card's key: where that fix is needed.
func reposByCard(units map[string][]*placedUnit) map[string]int {
	out, last := map[string]int{}, map[string]string{}

	for key, list := range units {
		for _, u := range list {
			if last[u.card] != key {
				last[u.card] = key
				out[u.card]++
			}
		}
	}

	return out
}

// buildRepoCard builds the card of the repository keyed key from units, its fix units in the
// place at, worst first, also being on how many repositories each card by fix holds a unit
// there (reposByCard).
func buildRepoCard(key string, units []*placedUnit, at place, also map[string]int, p placing) RepoCard {
	r := repo.Name{Owner: units[0].unit.Owner, Repo: units[0].unit.Name}
	card := RepoCard{
		Key: repoCardPrefix + key, Owner: r.Owner, Name: r.Repo, RepoKey: key, Pinned: p.repoOf(r, key).pinned,
		Cloned: p.clonedRepo(key), Severity: SeverityLow, Units: make([]UnitSummary, 0, len(units)), Pulls: []int{},
	}

	var span alertSpan

	for _, u := range groupedOrder(units) {
		card.add(u, max(0, also[u.card]-1), p.now)
		span.add(u.alerts)
	}

	card.Alerts = card.Counts.Total()
	card.OldestAt, card.NewestAt = stamp(span.oldest), stamp(span.newest)
	card.Edge = repoEdge(card.Units, at)
	card.Sessions = repoSessions(key, units, p)

	if t, ok := p.repoTriage(key); ok && slices.ContainsFunc(units, func(u *placedUnit) bool {
		return slices.ContainsFunc(u.alerts, p.setAsideByRepo)
	}) {
		card.SnoozedUntil, card.DismissedAt = t.times()
	}

	return card
}

// add lists u on c, on alsoIn other repositories, at now, and counts it: its alerts, their
// severities and kind, its severity, whether it asks, and its state (tallyState).
func (c *RepoCard) add(u *placedUnit, alsoIn int, now time.Time) {
	sum := u.unit.Summary()
	sum.Card, sum.AlsoIn, sum.StillWaiting = u.card, alsoIn, stillWaiting(sum.Context, now)
	c.Units = append(c.Units, sum)
	c.Counts = c.Counts.add(u.unit.Counts)
	c.Kinds = c.Kinds.plus(u.unit.Kind, len(u.alerts))
	c.Asks = c.Asks || u.counts()

	if u.unit.Severity.rank() < c.Severity.rank() {
		c.Severity = u.unit.Severity
	}

	tallyState(c, sum.Context)
}

// alertSpan is when the oldest and the newest of some alerts were raised, zero for none.
type alertSpan struct {
	oldest, newest time.Time
}

// add widens s to alerts.
func (s *alertSpan) add(alerts []shownAlert) {
	for i := range alerts {
		raised := alerts[i].newestAt()
		if s.oldest.IsZero() || raised.Before(s.oldest) {
			s.oldest = raised
		}

		s.newest = later(s.newest, raised)
	}
}

// repoSessions are the sessions of the fixes launched for units' alerts and clone rows, the
// repository keyed key's, as a row's (rowFacts.rowSessions), never nil: none, read at once,
// on a repository no fix is on.
func repoSessions(key string, units []*placedUnit, p placing) []SessionContext {
	facts := p.facts
	if facts == nil || len(facts.fixesOn(key)) == 0 {
		return []SessionContext{}
	}

	var all []shownAlert

	for _, u := range units {
		all = append(all, u.alerts...)

		for _, rr := range u.radii {
			all = append(all, rr.row.alert(rr.c))
		}
	}

	return facts.rowSessions(all)
}

// tallyState counts on card a unit whose state context sets: to do, fixed in a session, or
// about an open pull request, each once.
func tallyState(card *RepoCard, c Context) {
	if c.State.Asks() {
		card.ToDo++
	}

	if c.State == RowFixing {
		card.Fixing++
	}

	if c.Pull != nil && c.Pull.State == PullOpen && !slices.Contains(card.Pulls, c.Pull.Number) {
		card.Pulls = append(card.Pulls, c.Pull.Number)
	}
}

// groupedOrder is units, one repository's worst first, in groups (unitGroup): Dependabot's,
// then code scanning's, then the leaked secrets, each kind's groups by their worst unit, the
// units of each in their order.
func groupedOrder(units []*placedUnit) []*placedUnit {
	type ranked struct {
		u           *placedUnit
		kind, group int
	}

	first := map[string]int{}
	order := make([]ranked, 0, len(units))

	for i, u := range units {
		g := unitGroup(u.unit)
		if _, ok := first[g]; !ok {
			first[g] = i
		}

		order = append(order, ranked{u: u, kind: slices.Index(Kinds(), u.unit.Kind), group: first[g]})
	}

	slices.SortStableFunc(order, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.group, b.group))
	})

	out := make([]*placedUnit, 0, len(order))
	for _, r := range order {
		out = append(out, r.u)
	}

	return out
}

// clonedRepo reports whether the repository keyed key is among the user's clones, as its
// lists' rows say.
func (p placing) clonedRepo(key string) bool {
	for _, l := range Lists() {
		if c, ok := p.caps[capKey{repo: key, list: l}]; ok {
			return c.cloned
		}
	}

	return false
}

// repoEdge is whose move it is on a repository's card of units in the place at: none set
// aside; an agent's while one works on a unit (a fix's session, one on its pull request, or
// a routine); the user's while a unit asks something of them; someone else's otherwise
// (GitHub's, a reviewer's).
func repoEdge(units []UnitSummary, at place) RepoEdge {
	if at != placeOpen {
		return EdgeNone
	}

	if slices.ContainsFunc(units, func(u UnitSummary) bool { return agentOn(u.State) }) {
		return EdgeAgent
	}

	if slices.ContainsFunc(units, func(u UnitSummary) bool { return u.State.Asks() }) {
		return EdgeYours
	}

	return EdgeWaiting
}

// agentOn reports a state an agent or a routine works in.
func agentOn(s RowState) bool {
	return s == RowFixing || s == RowSession || s == RowRoutine
}

// compareRepoLevel orders repositories' cards in the Level order: the worst first, then
// those with more alerts, then more units to do, then the newest, then by key.
func compareRepoLevel(a, b RepoCard) int {
	return cmp.Or(
		cmp.Compare(a.Severity.rank(), b.Severity.rank()),
		cmp.Compare(b.Alerts, a.Alerts),
		cmp.Compare(b.ToDo, a.ToDo),
		strings.Compare(b.NewestAt, a.NewestAt),
		strings.Compare(a.Key, b.Key),
	)
}

// showRepos orders each list of repositories' cards, each in the Level order, by order, in
// sections: one section under no heading for Level, Recent (the newest alert first), and Repo
// (A to Z by owner/name); and for Org a section per owner, A to Z, its pinned repositories
// first, then A to Z. A leaked secret stays on its repository's card.
func showRepos(lists [3][]RepoCard, order SortOrder) Shown {
	return Shown{
		Open: repoSections(lists[placeOpen], order), Snoozed: repoSections(lists[placeSnoozed], order),
		Dismissed: repoSections(lists[placeDismissed], order),
	}
}

// repoSections are cards, in the Level order, as order shows them.
func repoSections(cards []RepoCard, order SortOrder) []Section {
	if len(cards) == 0 {
		return []Section{}
	}

	cards = slices.Clone(cards)

	switch order {
	case SortRecent:
		slices.SortStableFunc(cards, func(a, b RepoCard) int {
			return cmp.Or(strings.Compare(b.NewestAt, a.NewestAt), strings.Compare(a.Key, b.Key))
		})
	case SortRepo:
		slices.SortFunc(cards, func(a, b RepoCard) int { return strings.Compare(a.Key, b.Key) })
	case SortOrg:
		return byOwner(cards)
	case SortLevel:
	}

	return []Section{{Cards: []Card{}, Repos: cards}}
}

// byOwner is the Org order of cards: a section for each owner, A to Z, its pinned
// repositories first, then A to Z by name.
func byOwner(cards []RepoCard) []Section {
	slices.SortFunc(cards, func(a, b RepoCard) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.Owner), strings.ToLower(b.Owner)),
			compareTrue(a.Pinned, b.Pinned),
			strings.Compare(a.Key, b.Key),
		)
	})

	out := []Section{}

	for _, c := range cards {
		if n := len(out); n > 0 && strings.EqualFold(out[n-1].Heading, c.Owner) {
			out[n-1].Repos = append(out[n-1].Repos, c)

			continue
		}

		out = append(out, Section{Heading: c.Owner, Cards: []Card{}, Repos: []RepoCard{c}})
	}

	return out
}

// repoBadge is the badge of open, the Open list's repositories' cards, and how many of them
// ask (View.Badge, View.Asking).
func repoBadge(open []RepoCard) (badge, asking int) {
	for _, c := range open {
		if c.Asks {
			asking++
		}
	}

	return len(open), asking
}
