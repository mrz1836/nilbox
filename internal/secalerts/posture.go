package secalerts

import (
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/clock"
)

// Where the open alerts stand, in either lens and under no filter: what the tab's posture
// strip says, from the fix units of the Open list (each repository's alerts as the changes
// that clear them). The window counts them again under its filter, from each unit's counts,
// and with none its sums equal these: a repository's card lists its units (UnitSummary), and
// a card's row its own (Row.Units), each saying when its oldest critical alert was raised
// (OldestCriticalAt), the posture's own found by its unit's key (OldestAlert.Unit).

// Posture is where the open alerts stand, unfiltered.
type Posture struct {
	// Alerts is how many alerts are open (the Open list's), Counts those by severity, a
	// leaked secret critical, and Kinds those by kind.
	Alerts int            `json:"alerts"`
	Counts SeverityCounts `json:"counts"`
	Kinds  KindCounts     `json:"kinds"`

	// Units is how many fix units clear them, each repository's apart (a package bumped on
	// four repositories is four), a unit the clones alone raise included; Fixes how many of
	// those hold an alert of each severity (a severity's "in N fixes"); and ToDo how many
	// still ask something of the user (RowState.Asks).
	Units int            `json:"units"`
	Fixes SeverityCounts `json:"fixes"`
	ToDo  int            `json:"toDo"`

	// Fixing is how many units a fix's agent session works on (RowFixing), and Pulls how many
	// pull requests are open about the units, each once: being handled, their alerts still
	// counted above, since handled isn't closed.
	Fixing int `json:"fixing"`
	Pulls  int `json:"pulls"`

	// OldestCritical is the oldest critical alert open, by when GitHub raised it (when the
	// app first saw it, for one GitHub gave no time), nil while none is open.
	OldestCritical *OldestAlert `json:"oldestCritical"`

	// Repos is how many repositories hold an open unit, the repository lens's Open cards, and
	// Cards how many cards by fix are open, the fix lens's.
	Repos int `json:"repos"`
	Cards int `json:"cards"`
}

// OldestAlert is the alert the posture names as its oldest critical: when it was raised, as
// RFC 3339, its key, its fix unit's key (Unit.Key, which the window finds it by under a
// filter, as two units can share a label on one repository) and what the unit changes
// (Unit.Label), and its repository.
type OldestAlert struct {
	At    string `json:"at"`
	Key   string `json:"key"`
	Unit  string `json:"unit"`
	Label string `json:"label"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// postureTally counts the Open list's fix units into the posture as a view's rows are built
// (unitSink.take): the posture's counts, the numbers of the pull requests open about each
// repository's units, by its key (every repository with a unit there, none open on most),
// and the oldest critical alert.
type postureTally struct {
	posture Posture
	pulls   map[string][]int
	oldest  oldestCritical
}

// add counts u, an Open unit of the repository keyed repo, in t.
func (t *postureTally) add(repo string, u placedUnit) {
	t.posture.add(&u)
	t.oldest.add(&u)

	numbers := t.pulls[repo]
	for _, n := range u.pulls {
		if !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}

	t.pulls[repo] = numbers
}

// postureOf is the posture t counted, cards being how many cards by fix are open: every pull
// request open about a unit, each once on its repository, not only what leads a unit's state.
func postureOf(t postureTally, cards int) Posture {
	out := t.posture
	out.Repos, out.Cards, out.Alerts = len(t.pulls), cards, out.Counts.Total()

	for _, numbers := range t.pulls {
		out.Pulls += len(numbers)
	}

	out.OldestCritical = t.oldest.alert()

	return out
}

// oldestCritical is the oldest critical alert of the units it was shown (add), of, and its
// unit, whose label names it.
type oldestCritical struct {
	found bool
	unit  placedUnit
	of    shownAlert
}

// add takes the critical alerts of u.
func (o *oldestCritical) add(u *placedUnit) {
	for i := range u.alerts {
		if a := &u.alerts[i]; a.row.severity == SeverityCritical && (!o.found || olderThan(*a, o.of)) {
			o.found, o.unit, o.of = true, *u, *a
		}
	}
}

// alert is the oldest critical alert o was shown, as the posture names it, nil for none.
func (o *oldestCritical) alert() *OldestAlert {
	if !o.found {
		return nil
	}

	unit := o.unit.whole()

	return &OldestAlert{
		At: clock.Format(o.of.newestAt()), Key: o.of.key(), Unit: unit.Key, Label: unit.Label, Owner: unit.Owner,
		Name: unit.Name,
	}
}

// add counts u, an open fix unit, in p: its alerts by severity and kind, and itself, by the
// severities it holds and by its state.
func (p *Posture) add(u *placedUnit) {
	p.Units++
	p.Counts = p.Counts.add(u.counts)
	p.Kinds = p.Kinds.plus(u.kind, len(u.alerts))
	p.Fixes = p.Fixes.add(u.counts.held())

	if u.context.State.Asks() {
		p.ToDo++
	}

	if u.context.State == RowFixing {
		p.Fixing++
	}
}

// held is c with each severity it counts any of as one, and every other as none.
func (c SeverityCounts) held() SeverityCounts {
	one := func(n int) int { return min(n, 1) }

	return SeverityCounts{Critical: one(c.Critical), High: one(c.High), Medium: one(c.Medium), Low: one(c.Low)}
}

// olderThan reports whether a was raised before b, the one with the lower key first of two
// raised at once.
func olderThan(a, b shownAlert) bool {
	at, bt := a.newestAt(), b.newestAt()
	if !at.Equal(bt) {
		return at.Before(bt)
	}

	return strings.Compare(a.key(), b.key()) < 0
}
