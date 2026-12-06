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
// clones raise (its stand-in alert); whether a change must cover it (needed: an advisory
// with a patched version, since no bump clears one without, or any alert of a unit no fix
// is released for or of another kind); the numbers of its related pull requests; the
// sessions at work on its fixes; and, for a clone row, whether its clone may already be
// fixed.
type unitPart struct {
	alert    shownAlert
	needed   bool
	pulls    map[int]bool
	sessions map[string]bool
	maybe    bool
}

// statedUnits is the units of grouped, in their order, each with what is already happening
// about it, by p, in the open list (unitState).
func statedUnits(grouped []groupedUnit, p placing) []Unit {
	out := make([]Unit, 0, len(grouped))

	for _, g := range grouped {
		context, partly := p.unitState(g)
		out = append(out, withState(g.unit, context, partly))
	}

	return out
}

// unitState is what is already happening about g, by p's facts, in the open list: the first
// context, in the order of RowState, that covers every part the change must clear (covers),
// RowToDo when none does; and the contexts that cover only some, which leave it to do. It
// records each related pull request under the card of each part it relates to
// (relateByCard).
func (p placing) unitState(g groupedUnit) (Context, []Context) {
	facts := p.facts
	if facts == nil {
		facts = noFacts(p.now)
	}

	parts := unitParts(g, facts)
	all := make([]shownAlert, 0, len(parts))

	for _, part := range parts {
		all = append(all, part.alert)
	}

	pulls := facts.relatedPulls(all)
	contexts := facts.workContexts(all, pulls)

	if slices.ContainsFunc(parts, func(part unitPart) bool { return part.maybe }) {
		contexts = append(contexts, Context{State: RowMaybeFixed})
	}

	slices.SortStableFunc(contexts, func(a, b Context) int {
		return slices.Index(RowStates(), a.State) - slices.Index(RowStates(), b.State)
	})

	facts.relateByCard(all, pulls)

	state, partly := Context{State: RowToDo}, []Context{}
	found := false

	for _, c := range contexts {
		switch {
		case !covers(c, parts):
			partly = append(partly, c)
		case !found:
			state, found = c, true
		}
	}

	return state, partly
}

// unitParts are g's parts: its alerts, then its clone rows' stand-in alerts, each with what
// relates to it alone, by facts.
func unitParts(g groupedUnit, facts *rowFacts) []unitPart {
	parts := make([]unitPart, 0, len(g.alerts)+len(g.radii))

	for _, a := range g.alerts {
		parts = append(parts, unitPart{alert: a, needed: strings.TrimSpace(a.row.fields.PatchedVersion) != ""})
	}

	for _, r := range g.radii {
		stand := r.row.alert(r.c)
		parts = append(parts, unitPart{
			alert: stand, needed: strings.TrimSpace(stand.row.fields.PatchedVersion) != "", maybe: r.row.maybeFixed(),
		})
	}

	// A code scanning rule or a secret is cleared whole, and a bump no fix is released for
	// clears nothing, so each of its parts counts.
	if g.unit.Kind != KindDependabot || !slices.ContainsFunc(parts, func(part unitPart) bool { return part.needed }) {
		for i := range parts {
			parts[i].needed = true
		}
	}

	for i := range parts {
		parts[i].read(facts)
	}

	return parts
}

// read reads, by facts, what relates to part alone: its related pull requests' numbers, and
// the sessions at work on its fixes.
func (part *unitPart) read(facts *rowFacts) {
	one := []shownAlert{part.alert}
	own := facts.relatedPulls(one)

	part.pulls, part.sessions = make(map[int]bool, len(own)), map[string]bool{}

	for _, pull := range own {
		part.pulls[pull.Number] = true
	}

	for _, c := range facts.fixSessions(one, own) {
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
