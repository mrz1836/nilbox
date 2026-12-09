package secalerts

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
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

	// URL is its page on GitHub, which its name's ↗ and its menu open (repoCardURL): its one
	// alert's, while it holds one; the list of its alerts' kind (its Dependabot alerts, say),
	// while they are all of one; else the repository's Security page.
	URL string `json:"url"`

	// Sessions are the agent sessions of the fixes launched for its alerts, each in its fix's
	// task worktree, newest first, those that ended lately included (as a row's), never nil.
	Sessions []SessionContext `json:"sessions"`

	// Batch is what the batch the card follows, the one still under way of those that took on
	// any of its units (RowBatch), did of them, as a card's row says it (Row.Batch): its task,
	// how many of the units here it took on, how many its session ticked done, and those it
	// gave back, with why; nil for none. Next is the next
	// pass the repository offers (View.Passes), on its Open card alone, nil for none.
	Batch *RowBatch `json:"batch"`
	Next  *NextPass `json:"next"`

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
func unitGroup(u *Unit) string {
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

// placedUnit is a fix unit of one repository's alerts in one place, as a view holds it:
// what it is made of, the key of the card by fix its alerts are on, what it holds (its
// alerts by severity, the worst of them and of its clone rows, and whether each alert is on
// a development dependency alone), what is already happening about it there (unitAt), the
// numbers of the pull requests open about it, and what a batch did of it (did: claims it,
// did it, or gave it back, and why), as the Fix dialog's plan names it. Its key, when a row
// plainly of one unit left it unworked (rowUnits), and its Unit, which a repository's card
// lists, are worked out for the repository lens alone (whole), with projects, which fold
// NuGet's lockfile.
type placedUnit struct {
	unitMembers

	projects map[string][]string
	kind     Kind
	card     string
	counts   SeverityCounts
	severity Severity
	dev      bool
	context  Context
	partly   []Context
	pulls    []int
	did      unitDid
}

// unitDid is what a batch did of a fix unit, as the Fix dialog's plan names it (Unit): the
// task of the batch that claims it in force, that did it in its session, or that gave it
// back, and why it did.
type unitDid struct {
	claimedBy  string
	doneIn     string
	releasedBy string
	reason     string
}

// whole is u's Unit, in its state, as a repository's card sums it up: its alerts and clone
// rows counted (len(u.alerts), len(u.radii)), never listed one by one, and what a batch did
// of it named, so it is no more batchable there than in the Fix dialog's plan.
func (u *placedUnit) whole() Unit {
	key, manifest := u.key, u.manifest

	switch {
	case key != "":
	case len(u.alerts) > 0:
		key, manifest = unitKeyOf(u.alerts[0], u.projects)
	default:
		key, manifest = radiusKeyOf(u.radii[0], u.projects)
	}

	unit := buildUnitOf(key, manifest, u.alerts, u.radii, false)
	unit.ClaimedBy, unit.DoneIn, unit.ReleasedBy, unit.Reason = u.did.claimedBy, u.did.doneIn, u.did.releasedBy, u.did.reason

	return withState(unit, u.context, u.partly)
}

// marks reports whether u counts toward the badge's mark (marks).
func (u *placedUnit) marks() bool {
	return marks(u.context.State, u.severity, u.dev)
}

// rowUnit is u as its card's row lists it.
func (u *placedUnit) rowUnit() RowUnit {
	pulls := u.pulls
	if pulls == nil {
		pulls = []int{}
	}

	alerts, clones := make([]int, 0, len(u.alerts)), make([]string, 0, len(u.radii))

	for i := range u.alerts {
		alerts = append(alerts, u.alerts[i].row.number)
	}

	for _, r := range u.radii {
		clones = append(clones, r.c.group)
	}

	slices.Sort(clones)

	_, critical := oldestRaised(u.alerts)

	return RowUnit{
		Counts: u.counts, Severity: u.severity, State: u.context.State, Dev: u.dev, Pulls: pulls,
		Alerts: alerts, Clones: slices.Compact(clones), OldestCriticalAt: stamp(critical),
		ClaimedBy: u.did.claimedBy, DoneIn: u.did.doneIn, ReleasedBy: u.did.releasedBy, Reason: u.did.reason,
	}
}

// marks reports whether a fix unit in state, its worst severity, of its alerts and its clone
// rows, being severity, and only on development dependencies when dev, counts toward the
// badge's mark (View.Asking): it asks something of the user (RowState.Asks), and it is neither
// low nor only on development dependencies. A card's row counts when one of its units does
// (Row.Counts), and a repository's card the same (RepoCard.Asks), so the mark agrees in either
// lens and with the menu bar.
func marks(state RowState, severity Severity, dev bool) bool {
	return state.Asks() && severity != SeverityLow && !dev
}

// unitSink takes a view's fix units as its cards' rows are built (rowUnits): it counts the
// Open list's into the posture (tally) in either lens, and, for the repository lens alone,
// keeps every list's by repository for the repositories' cards. It holds the .NET project
// files each repository's alerts in each place name (projectsByFolder), which fold NuGet's
// lockfile. A unit's alerts are always one card's on one repository, so a card's row groups
// its own into units, as RepoFixPlan groups a whole repository's, and weighs them once.
type unitSink struct {
	keeps    bool
	units    [3]map[string][]*placedUnit
	projects [3]map[string]map[string][]string
	tally    postureTally
}

// newUnitSink is an empty unitSink for the alerts of byPlace, each place's by card, keeping
// the units when keeps says so.
func newUnitSink(byPlace [3]map[string][]shownAlert, keeps bool) *unitSink {
	s := &unitSink{keeps: keeps, tally: postureTally{pulls: map[string][]int{}}}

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

// take takes u, a unit of the repository keyed repo in the place at, into p's sink, when p
// has one: counted into the posture from the Open list, and kept when the sink keeps units.
func (p placing) take(at place, repo string, u placedUnit) {
	if p.units == nil {
		return
	}

	if at == placeOpen {
		p.units.tally.add(repo, u)
	}

	if p.units.keeps {
		kept := u
		p.units.units[at][repo] = append(p.units.units[at][repo], &kept)
	}
}

// projectsOf are the .NET project files the alerts of the repository keyed repo in the place
// at name, by folder, from p's sink: none without one.
func (p placing) projectsOf(at place, repo string) map[string][]string {
	if p.units == nil {
		return nil
	}

	return p.units.projects[at][repo]
}

// rowUnits groups a card's row's alerts and clone rows (radii) on the repository keyed repo,
// in the place at, into fix units (groupMembers), each with what is already happening about
// it there (unitAt), weighed as the row was (w) when it is the row's one unit, as most rows
// are, takes them into p's sink, and returns them as the row lists them (Row.Units). Alerts
// and clone rows plainly of one unit (oneUnitWith) are that unit as they come, its key left to
// work out when asked. A clone row whose alert GitHub closed, its clone behind, is no unit here
// (behindUnits).
func (p placing) rowUnits(at place, repo string, alerts []shownAlert, radii []unitRadius, w weighed) []RowUnit {
	weighedRadii := len(radii)
	if slices.ContainsFunc(radii, noUnit) {
		radii = slices.DeleteFunc(slices.Clone(radii), noUnit)
	}

	if len(alerts) == 0 && len(radii) == 0 {
		return []RowUnit{}
	}

	projects, same := p.projectsOf(at, repo), len(radii) == weighedRadii

	if oneUnitWith(alerts, radii, projects) {
		return []RowUnit{p.rowUnit(at, repo, plainMembers(alerts, radii), projects, w, same)}
	}

	members := groupMembers(alerts, radii, projects)
	out := make([]RowUnit, 0, len(members))

	for _, m := range members {
		out = append(out, p.rowUnit(at, repo, m, projects, w, same && len(members) == 1))
	}

	return out
}

// plainMembers are alerts and radii, plainly one unit's (oneUnitWith), as that unit: the
// alerts by number, as they come, and the clone rows by advisory.
func plainMembers(alerts []shownAlert, radii []unitRadius) unitMembers {
	byNumber := func(a, b shownAlert) int { return cmp.Compare(a.row.number, b.row.number) }
	byAdvisory := func(a, b unitRadius) int { return strings.Compare(a.c.group, b.c.group) }

	if !slices.IsSortedFunc(alerts, byNumber) {
		slices.SortFunc(alerts, byNumber)
	}

	if !slices.IsSortedFunc(radii, byAdvisory) {
		radii = slices.Clone(radii)
		slices.SortFunc(radii, byAdvisory)
	}

	return unitMembers{alerts: alerts, radii: radii}
}

// rowUnit places m, a unit of the repository keyed repo in the place at (placeUnit), weighed as
// its row was (w) when own says that is the unit's own weighing, else on its own, takes it
// into p's sink, and returns it as its row lists it.
func (p placing) rowUnit(at place, repo string, m unitMembers, projects map[string][]string, w weighed, own bool) RowUnit {
	if !own {
		w = p.weigh(membersKind(m), m.alerts, m.radii)
	}

	u := p.placeUnit(repo, m, projects, at, w)
	p.take(at, repo, u)

	return u.rowUnit()
}

// behindUnits are the units of parts, the rows the clones alone raise of a card on the
// repository keyed repo in the place at whose alert GitHub closed there, each clone behind:
// fetching the clone clears them, and no change does, so each reads behind (RowBehind) and
// asks nothing, but the repository still has them to show in either lens. They are taken
// into p's sink, and returned as their row lists them.
func (p placing) behindUnits(at place, repo string, parts []unitRadius) []RowUnit {
	projects, byKey := p.projectsOf(at, repo), map[string]*unitMembers{}

	for _, r := range parts {
		if len(r.row.hits) == 0 {
			continue
		}

		key, manifest := radiusKeyOf(r, projects)
		if m, ok := byKey[key]; ok {
			m.radii = append(m.radii, r)
		} else {
			byKey[key] = &unitMembers{key: key, manifest: manifest, radii: []unitRadius{r}}
		}
	}

	out := make([]RowUnit, 0, len(byKey))

	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		m := byKey[key]
		u := placedUnit{
			unitMembers: *m, projects: projects, kind: KindDependabot, card: m.radii[0].card,
			severity: radiiSeverity(m.radii, SeverityLow), context: Context{State: RowBehind}, partly: []Context{},
		}
		p.take(at, repo, u)
		out = append(out, u.rowUnit())
	}

	return out
}

// placeUnit is the unit of m on the repository keyed repo, projects folding NuGet's lockfile,
// in the place at, weighed as w: its kind and card, its alerts counted, its worst severity,
// whether it is only on development dependencies, its state there, the pull requests open
// about it, and what a batch did of it, as the Fix dialog's plan says each (statedUnits): the
// batch that holds it (claimOn), claimed by or done in, its Fixing read while nothing says
// more, else what the newest batch that took it on did of it (batchDid).
func (p placing) placeUnit(repo string, m unitMembers, projects map[string][]string, at place, w weighed) placedUnit {
	claim := p.claimOn(repo, m)
	u := placedUnit{unitMembers: m, projects: projects, kind: membersKind(m), severity: SeverityLow}
	dev := u.kind == KindDependabot && len(m.alerts) > 0

	if len(m.alerts) > 0 {
		u.card = m.alerts[0].cardKey()
	} else {
		u.card = m.radii[0].card
	}

	for i := range m.alerts {
		a := &m.alerts[i]
		u.counts = u.counts.plus(a.row.severity)
		dev = dev && a.row.fields.Scope == ScopeDevelopment

		if a.row.severity.rank() < u.severity.rank() {
			u.severity = a.row.severity
		}
	}

	u.severity, u.dev = radiiSeverity(m.radii, u.severity), dev
	u.context, u.partly = p.unitAt(m, claim, at, w)
	u.pulls = openPullNumbers(w.pulls)

	if claim != nil {
		u.did.claimedBy, u.did.doneIn = claim.names()
	} else {
		u.did.doneIn, u.did.releasedBy, u.did.reason = p.batchDid(repo, m)
	}

	return u
}

// membersKind is the kind of the unit of m: its alerts', a Dependabot bump for clone rows
// alone.
func membersKind(m unitMembers) Kind {
	if len(m.alerts) > 0 {
		return m.alerts[0].kind
	}

	return KindDependabot
}

// radiiSeverity is the worse of worst and the worst of radii's advisories.
func radiiSeverity(radii []unitRadius, worst Severity) Severity {
	for _, r := range radii {
		if r.c.severity.rank() < worst.rank() {
			worst = r.c.severity
		}
	}

	return worst
}

// openPullNumbers are the numbers of the open ones among pulls, each once, in their order;
// nil for none.
func openPullNumbers(pulls []PullContext) []int {
	var out []int

	for _, p := range pulls {
		if p.State == PullOpen && !slices.Contains(out, p.Number) {
			out = append(out, p.Number)
		}
	}

	return out
}

// noUnit reports a clone row that makes no unit with others: GitHub closed its alert, its
// clone behind, or it names no go.mod.
func noUnit(r unitRadius) bool {
	return r.row.behind || len(r.row.hits) == 0
}

// unitAt is what is already happening about m, weighed as w, claim the batch's hold on it
// (claimOn, nil for none), in the place at: in the open list, unitState's, the claim's Fixing
// while that leaves it to do (heldClaim.over), as the Fix dialog's plan says it; set aside,
// the first context that covers it all the same, the claim's included, else its triage
// there, as a card's row there says it (weighed.lead).
func (p placing) unitAt(m unitMembers, claim *heldClaim, at place, w weighed) (Context, []Context) {
	state, partly := stateOf(w)
	state = claim.over(state)

	if state.State != RowToDo || at == placeOpen {
		return state, partly
	}

	triage := triageContexts(m.alerts, at, p)
	if len(m.alerts) == 0 {
		triage = cardTriageContexts(m.radii[0].card, at, p)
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
// place at, also being on how many repositories each card by fix holds a unit there
// (reposByCard): each unit summed up (placedUnit.summary), worst first, in its group
// (groupedOrder).
func buildRepoCard(key string, units []*placedUnit, at place, also map[string]int, p placing) RepoCard {
	sums := make([]UnitSummary, len(units))
	for i, u := range units {
		sums[i] = u.summary(max(0, also[u.card]-1), p.now)
	}

	r := units[0].repo()
	card := RepoCard{
		Key: repoCardPrefix + key, Owner: r.Owner, Name: r.Repo, RepoKey: key, Pinned: p.repoOf(r, key).pinned,
		Cloned: p.clonedRepo(key), Severity: SeverityLow, Units: make([]UnitSummary, 0, len(units)), Pulls: []int{},
	}

	var span alertSpan

	for _, i := range groupedOrder(sums) {
		card.add(&sums[i], units[i])
		span.add(units[i].alerts)
	}

	card.Alerts = card.Counts.Total()
	card.OldestAt, card.NewestAt = stamp(span.oldest), stamp(span.newest)
	card.URL = repoCardURL(r, &card)
	card.Edge = repoEdge(card.Units, at)
	card.Sessions, card.Batch = repoWork(key, units, p)

	if t, ok := p.repoTriage(key); ok && slices.ContainsFunc(units, func(u *placedUnit) bool {
		return slices.ContainsFunc(u.alerts, p.setAsideByRepo)
	}) {
		card.SnoozedUntil, card.DismissedAt = t.times()
	}

	return card
}

// summary is u as a repository's card lists it (Unit.Summary), on alsoIn other repositories,
// at now: its advisories' IDs (memberIDs), whether it is still waiting, and the pull requests
// open about it.
func (u *placedUnit) summary(alsoIn int, now time.Time) UnitSummary {
	unit := u.whole()
	sum := unitSummaryOf(&unit, len(u.alerts), len(u.radii))
	sum.IDs = memberIDs(u.alerts, u.radii)
	sum.Card, sum.AlsoIn, sum.StillWaiting, sum.Pulls = u.card, alsoIn, stillWaiting(sum.Context, now), u.rowUnit().Pulls

	return sum
}

// repo is the repository u is on.
func (u *placedUnit) repo() repo.Name {
	if len(u.alerts) > 0 {
		return u.alerts[0].repo
	}

	return u.radii[0].row.repo
}

// add lists sum, u summed up, on c, and counts it: its alerts, their severities and kind, its
// severity, whether it marks the badge, its state (tallyState), and the pull requests open
// about it.
func (c *RepoCard) add(sum *UnitSummary, u *placedUnit) {
	c.Units = append(c.Units, *sum)
	c.Counts = c.Counts.add(u.counts)
	c.Kinds = c.Kinds.plus(u.kind, len(u.alerts))
	c.Asks = c.Asks || u.marks()

	if u.severity.rank() < c.Severity.rank() {
		c.Severity = u.severity
	}

	tallyState(c, sum.Context)

	for _, n := range u.pulls {
		if !slices.Contains(c.Pulls, n) {
			c.Pulls = append(c.Pulls, n)
		}
	}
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

// repoWork is what is under way about units, the repository keyed key's, as a row says it
// (rowFacts.rowSessions, rowBatch): the sessions of the fixes launched for their alerts and
// clone rows, never nil, and what the batch it follows of those that took any of them on did
// of them (rowBatch), nil for none; read at once on a repository no fix is on.
func repoWork(key string, units []*placedUnit, p placing) ([]SessionContext, *RowBatch) {
	facts := p.facts
	if facts == nil || len(facts.fixesOn(key)) == 0 && len(facts.batchesOn(key)) == 0 {
		return []SessionContext{}, nil
	}

	var all []shownAlert

	for _, u := range units {
		all = append(all, u.alerts...)

		for _, rr := range u.radii {
			all = append(all, rr.row.alert(rr.c))
		}
	}

	return facts.rowSessions(all), facts.rowBatch(all)
}

// tallyState counts on card a unit whose state context sets: to do, or fixed in a session.
func tallyState(card *RepoCard, c Context) {
	if c.State.Asks() {
		card.ToDo++
	}

	if c.State == RowFixing {
		card.Fixing++
	}
}

// groupedOrder is the order of units, one repository's summed up, by their places: worst
// first (compareWorst, as compareUnits orders units), in groups (UnitSummary.Group),
// Dependabot's, then code scanning's, then the leaked secrets, each kind's groups where their
// worst unit comes, the units of each worst first.
func groupedOrder(units []UnitSummary) []int {
	type ranked struct {
		at, kind, group int
	}

	worst := make([]int, len(units))
	for i := range worst {
		worst[i] = i
	}

	slices.SortFunc(worst, func(a, b int) int {
		x, y := &units[a], &units[b]

		return compareWorst(x.Severity, x.Counts, x.Key, y.Severity, y.Counts, y.Key)
	})

	first := map[string]int{}
	order := make([]ranked, 0, len(units))

	for rank, i := range worst {
		g := units[i].Group
		if _, ok := first[g]; !ok {
			first[g] = rank
		}

		order = append(order, ranked{at: i, kind: kindRank(units[i].Kind), group: first[g]})
	}

	slices.SortStableFunc(order, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.group, b.group))
	})

	out := make([]int, 0, len(order))
	for _, r := range order {
		out = append(out, r.at)
	}

	return out
}

// kindRank is where kind comes in the order the Security tab lists the kinds (Kinds), after
// them for one this build doesn't know.
func kindRank(kind Kind) int {
	kinds := [...]Kind{KindDependabot, KindCodeScanning, KindSecretScanning}

	for i, k := range kinds {
		if k == kind {
			return i
		}
	}

	return len(kinds)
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

// repoCardURL is the page on GitHub of card, repository r's (RepoCard.URL): its one alert's
// while it holds one (its unit's, Unit.URL), as its one fix's advisory is while the clones
// alone raise it; the list of its alerts' kind while they are all of one; else r's Security
// page, which leads to each list.
func repoCardURL(r repo.Name, card *RepoCard) string {
	for i := range card.Units {
		u := &card.Units[i]
		if u.URL != "" && ((card.Alerts == 1 && u.AlertCount == 1) || (card.Alerts == 0 && len(card.Units) == 1)) {
			return u.URL
		}
	}

	return github.SecurityURL(r, string(onlyKind(card.Kinds)))
}

// onlyKind is the one kind alerts counted by k are all of, "" for none or for several.
func onlyKind(k KindCounts) Kind {
	switch total := k.Dependabot + k.CodeScanning + k.SecretScanning; {
	case total == 0:
		return ""
	case k.Dependabot == total:
		return KindDependabot
	case k.CodeScanning == total:
		return KindCodeScanning
	case k.SecretScanning == total:
		return KindSecretScanning
	default:
		return ""
	}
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
