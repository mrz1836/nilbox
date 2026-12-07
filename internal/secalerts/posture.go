package secalerts

import (
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/clock"
)

// Where the open alerts stand, in either lens and under no filter: what the tab's posture
// strip says, from the fix units of the Open list (each repository's alerts as the changes
// that clear them). The window counts them again under its filter, from each row's and each
// unit's counts, and with none its sums equal these: a repository's card counts its units,
// and a card's row its alerts by severity and its units (Row.Severities, Row.Units).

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
// RFC 3339, its key, what its fix unit changes (Unit.Label), and its repository.
type OldestAlert struct {
	At    string `json:"at"`
	Key   string `json:"key"`
	Label string `json:"label"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// postureOf is the posture of open, the Open list's fix units by repository, cards being how
// many cards by fix are open.
func postureOf(open map[string][]*placedUnit, cards int) Posture {
	out := Posture{Repos: len(open), Cards: cards}

	var oldest oldestCritical

	for _, list := range open {
		for _, u := range list {
			out.add(u)
			oldest.add(u)
		}

		out.Pulls += len(openPulls(list))
	}

	out.Alerts = out.Counts.Total()
	out.OldestCritical = oldest.alert()

	return out
}

// openPulls are the numbers of the pull requests open about units, one repository's, each
// once, in their order.
func openPulls(units []*placedUnit) []int {
	var out []int

	for _, u := range units {
		if c := u.unit.Context; c.Pull != nil && c.Pull.State == PullOpen && !slices.Contains(out, c.Pull.Number) {
			out = append(out, c.Pull.Number)
		}
	}

	return out
}

// oldestCritical is the oldest critical alert of the units it was shown (add), of, and its
// unit.
type oldestCritical struct {
	unit *placedUnit
	of   shownAlert
}

// add takes the critical alerts of u.
func (o *oldestCritical) add(u *placedUnit) {
	for _, a := range u.alerts {
		if a.row.severity == SeverityCritical && (o.unit == nil || olderThan(a, o.of)) {
			o.unit, o.of = u, a
		}
	}
}

// alert is the oldest critical alert o was shown, as the posture names it, nil for none.
func (o *oldestCritical) alert() *OldestAlert {
	if o.unit == nil {
		return nil
	}

	return &OldestAlert{
		At: clock.Format(o.of.newestAt()), Key: o.of.key(), Label: o.unit.unit.Label, Owner: o.unit.unit.Owner,
		Name: o.unit.unit.Name,
	}
}

// add counts u, an open fix unit, in p: its alerts by severity and kind, and itself, by the
// severities it holds and by its state.
func (p *Posture) add(u *placedUnit) {
	p.Units++
	p.Counts = p.Counts.add(u.unit.Counts)
	p.Kinds = p.Kinds.plus(u.unit.Kind, len(u.alerts))
	p.Fixes = p.Fixes.add(u.unit.Counts.held())

	if u.unit.State.Asks() {
		p.ToDo++
	}

	if u.unit.State == RowFixing {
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
