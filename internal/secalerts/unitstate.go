package secalerts

import (
	"slices"
	"strings"
)

// What is already happening about a fix unit: what a card's row would say of its alerts
// and its clone rows together (workContexts), but each thing counts as handling the unit
// only when it covers every alert the change clears. A bump of lodash to 4.17.12 covers the
// advisory patched there but not the one patched in 4.17.21, so the unit stays to do, the
// bump beside it (Unit.Partly); one to 4.17.21 covers both, and the unit reads bumped. A
// card's row, of one advisory, reads as it always has.

// unitPart is one thing a unit clears, as unitState weighs it: an alert, or a row the
// clones raise (its stand-in alert), by its place among those weighed (at); whether a change
// must cover it (needed: an advisory
// with a patched version, since no bump clears one without, or any alert of a unit no fix
// is released for or of another kind); the numbers of its related pull requests; the
// sessions at work on its fixes; and, for a clone row, whether its clone may already be
// fixed.
type unitPart struct {
	at       int
	needed   bool
	pulls    map[int]bool
	sessions map[string]bool
	maybe    bool
}

// statedUnits is the units of grouped, in their order, each with what is already happening
// about it, by p, in the open list (unitState), the batch that holds it (claimOn: claimed
// by, or done in), whose Fixing it reads while nothing says more (heldClaim.over), else what
// a batch did of it (batchDid).
func statedUnits(grouped []groupedUnit, p placing) []Unit {
	out := make([]Unit, 0, len(grouped))

	for _, g := range grouped {
		context, partly := p.unitState(g)
		u := g.unit

		m := unitMembers{alerts: g.alerts, radii: g.radii}
		if claim := p.claimOn(u.RepoKey, m); claim != nil {
			u.ClaimedBy, u.DoneIn = claim.names()
			context = claim.over(context)
		} else {
			u.DoneIn, u.ReleasedBy, u.Reason = p.batchDid(u.RepoKey, m)
		}

		out = append(out, withState(u, context, partly))
	}

	return out
}

// unitState is what is already happening about g, by p's facts, in the open list: the first
// context, in the order of RowState, that covers every part the change must clear (covers),
// RowToDo when none does; and the contexts that cover only some, which leave it to do. It
// records each related pull request under the card of each part it relates to
// (relateByCard).
func (p placing) unitState(g groupedUnit) (Context, []Context) {
	return stateOf(p.weigh(g.unit.Kind, g.alerts, g.radii))
}

// stateOf is unitState's state of a unit weighed as w.
func stateOf(w weighed) (Context, []Context) {
	state, partly := Context{State: RowToDo}, []Context{}
	found := false

	for i, c := range w.contexts {
		switch {
		case !w.covering[i]:
			partly = append(partly, c)
		case !found:
			state, found = c, true
		}
	}

	return state, partly
}

// weighed is what is already happening about one repository's alerts and clone rows, each
// part weighed on its own: every context, in the order of RowState, and whether each covers
// every part the change must clear (covers); and their related pull requests, with the
// stand-in alerts of the clone rows among all.
type weighed struct {
	contexts []Context
	covering []bool
	pulls    []PullContext
	all      []shownAlert
}

// weigh weighs alerts of kind and radii, the clone rows that join them, by p's facts, as a
// fix unit's and a card's row are weighed alike: what applies to any part, and whether it
// covers each part the change must clear. It records each related pull request under the
// card of each part it relates to (relateByCard).
func (p placing) weigh(kind Kind, alerts []shownAlert, radii []unitRadius) weighed {
	facts := p.facts
	if facts == nil {
		facts = noFacts(p.now)
	}

	all, maybe := weighedAlerts(alerts, radii)
	w := weighed{all: all}
	w.pulls = facts.relatedPulls(w.all)
	w.contexts = facts.workContexts(w.all, w.pulls)

	if maybe {
		w.contexts = append(w.contexts, Context{State: RowMaybeFixed})
	}

	slices.SortStableFunc(w.contexts, func(a, b Context) int {
		return slices.Index(RowStates(), a.State) - slices.Index(RowStates(), b.State)
	})

	facts.relateByCard(w.all, w.pulls)

	// Each context of a part alone relates to it, so it covers it: the parts, and what
	// relates to each, are read only for a row of several with something to weigh, which
	// most rows aren't.
	w.covering = make([]bool, len(w.contexts))

	var parts []unitPart
	if len(w.all) > 1 && len(w.contexts) > 0 {
		parts = partsOf(kind, w.all, radii)

		for i := range parts {
			parts[i].read(facts, w.all)
		}
	}

	for i, c := range w.contexts {
		w.covering[i] = parts == nil || covers(c, parts)
	}

	return w
}

// weighedAlerts are alerts and the stand-in alerts of radii, the clone rows that join them,
// last (alerts itself while none joins them, which most rows are), and whether any of those
// clones may already be fixed.
func weighedAlerts(alerts []shownAlert, radii []unitRadius) (all []shownAlert, maybe bool) {
	if len(radii) == 0 {
		return alerts, false
	}

	all = make([]shownAlert, 0, len(alerts)+len(radii))
	all = append(all, alerts...)

	for _, r := range radii {
		all = append(all, r.row.alert(r.c))
		maybe = maybe || r.row.maybeFixed()
	}

	return all, maybe
}

// lead are w's contexts as a card's row says them, triage being the row's own in its place
// (snoozed or dismissed there): the first that covers every part first, which sets its
// state; with none, its triage, or, in the open list, to do; then every other, those that
// cover only some included, which its drawer lists; then its triage.
func (w weighed) lead(triage []Context) []Context {
	out := make([]Context, 0, len(w.contexts)+len(triage)+1)

	i := slices.Index(w.covering, true)
	if i < 0 {
		if len(triage) == 0 {
			out = append(out, Context{State: RowToDo})
		}

		out = append(out, triage...)

		return append(out, w.contexts...)
	}

	out = append(out, w.contexts[i])
	out = append(out, w.contexts[:i]...)
	out = append(out, w.contexts[i+1:]...)

	return append(out, triage...)
}

// partsOf are the parts of all, of kind: the alerts, then the stand-in alerts of radii, the
// clone rows that join them, last, what relates to each alone not yet read (unitPart.read).
func partsOf(kind Kind, all []shownAlert, radii []unitRadius) []unitPart {
	parts := make([]unitPart, 0, len(all))
	alerts := len(all) - len(radii)

	for i, a := range all {
		part := unitPart{at: i, needed: strings.TrimSpace(a.row.fields.PatchedVersion) != ""}
		if i >= alerts {
			part.maybe = radii[i-alerts].row.maybeFixed()
		}

		parts = append(parts, part)
	}

	// A code scanning rule or a secret is cleared whole, and a bump no fix is released for
	// clears nothing, so each of its parts counts.
	if kind != KindDependabot || !slices.ContainsFunc(parts, func(part unitPart) bool { return part.needed }) {
		for i := range parts {
			parts[i].needed = true
		}
	}

	return parts
}

// read reads, by facts, what relates to part alone, all being every part weighed with it:
// its related pull requests' numbers, Dependabot's own pull request of an alert of its
// advisory in its folder included (sameUpdate), and each merge that took it (mergedIn); and
// the sessions at work on its fixes. A fix of another advisory of its package whose fix
// reaches its own (reaching) counts as its own, its pull request and its session, since the
// bump it makes clears this one too, as a Fix… of a package's row launches for its furthest
// fix.
func (part *unitPart) read(facts *rowFacts, all []shownAlert) {
	a := all[part.at]
	one := all[part.at : part.at+1 : part.at+1]
	own := append(facts.relatedPulls(one), facts.mergedIn(a, all)...)
	reach := facts.reaching(a, all)

	for _, fix := range reach {
		if p, ok := facts.fixPull(fix); ok {
			own = append(own, p)
		}
	}

	part.pulls, part.sessions = make(map[int]bool, len(own)), map[string]bool{}

	for _, pull := range own {
		part.pulls[pull.Number] = true
	}

	for _, b := range all {
		if sameUpdate(a, b) && b.row.pull != nil && b.row.pull.Number > 0 {
			part.pulls[b.row.pull.Number] = true
		}
	}

	for _, c := range append(facts.fixSessions(one, own), facts.fixSessionsOf(reach, own)...) {
		part.sessions[c.Session.ID] = true
	}
}

// covers reports whether c, a context of a unit, covers every part of it the change must
// clear: a pull request related to each (and the session or routine on it), a fix's session
// at work on each one's fix, or each a clone row that may already be fixed. Dependabot
// saying it couldn't, which leaves the unit to do anyway, covers it as on a card's row.
func covers(c Context, parts []unitPart) bool {
	var has func(unitPart) bool

	switch {
	case c.State == RowDependabotFailed:
		return true
	case c.State == RowMaybeFixed:
		has = func(part unitPart) bool { return part.maybe }
	case c.State == RowFixing && c.Session != nil:
		has = func(part unitPart) bool { return part.sessions[c.Session.ID] }
	case c.Pull != nil:
		has = func(part unitPart) bool { return part.pulls[c.Pull.Number] }
	default:
		return true
	}

	return !slices.ContainsFunc(parts, func(part unitPart) bool { return part.needed && !has(part) })
}
