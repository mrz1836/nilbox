package secalerts

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A batch is the fix units one agent session takes on one repository, in one worktree, for
// one pull request: the units still to do alone, never a leaked secret, never one with no
// fix released, 1 to BatchMost of them, worst first, so "the 10 worst" and a batch's first
// pass are the same units.

const (
	// BatchWarnAbove is how many units one session takes before the Fix dialog warns that
	// large sessions stall: a batch of more may be split into passes of this many, worst
	// first.
	BatchWarnAbove = 10

	// BatchMost is the most units one session takes: the most items its checklist holds
	// (fixlist.MaxItems).
	BatchMost = fixlist.MaxItems
)

// ErrBadBatch is returned for a batch the rules refuse: no unit, a leaked secret, one with
// no fix released, more than BatchMost still to do, or none.
var ErrBadBatch = errors.New("not a batch of fixes")

// Batch is the fix units one session takes on one repository, as PlanBatch checked them.
type Batch struct {
	// Owner and Name are its repository, and RepoKey the repository's key (repo.Name.Key).
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	// Units are the units it takes, worst first (compareUnits), each with its alerts; never
	// nil, never empty.
	Units []Unit `json:"units"`

	// LeftOut are the units asked for that it leaves out, and why: those something already
	// handles, worst first, then those no longer open there, in the order asked. Never nil.
	LeftOut []LeftOut `json:"leftOut"`

	// Alerts is how many alerts its units clear, and Large reports more units than
	// BatchWarnAbove, which the Fix dialog warns of.
	Alerts int  `json:"alerts"`
	Large  bool `json:"large"`
}

// LeftOut is a unit a batch was asked for and leaves out: its key, label, and a Dependabot
// unit's manifest; Gone for one no longer open on the repository (its alerts closed, or set
// aside since the dialog opened), whose label is "", its key an alert's when a launch named
// the alert (BatchOfAlerts); else what already handles it (its State and Context); and
// Reason, why in words.
type LeftOut struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Manifest string   `json:"manifest"`
	Gone     bool     `json:"gone"`
	State    RowState `json:"state"`
	Context  Context  `json:"context"`
	Reason   string   `json:"reason"`
}

// LeftOutNames names what b leaves out, in its order, as a sentence lists them: a unit by
// its label, a Dependabot unit's with its manifest when another left out has the same label
// (lodash in web/package.json, lodash in tools/package.json); an alert no unit holds any
// more by its kind and number (Dependabot alert #7), or a row the clones raise by its
// advisory; and a unit no longer open, which names nothing more, as "a fix no longer open".
func (b Batch) LeftOutNames() []string {
	labels := map[string]int{}
	for _, l := range b.LeftOut {
		labels[l.Label]++
	}

	out := make([]string, 0, len(b.LeftOut))

	for _, l := range b.LeftOut {
		switch {
		case l.Label != "" && labels[l.Label] > 1 && l.Manifest != "":
			out = append(out, l.Label+" in "+l.Manifest)
		case l.Label != "":
			out = append(out, l.Label)
		default:
			out = append(out, goneName(l.Key))
		}
	}

	return out
}

// goneName names key, of something a batch was asked for that is no longer open: an
// alert's by its kind and number, a row's the clones raise by its advisory, and a unit's as
// "a fix no longer open".
func goneName(key string) string {
	if _, ghsa, ok := parseBlastKey(key); ok {
		return ghsa + ", which the clones raised"
	}

	kind, _, number, ok := parseAlertKey(key)
	if !ok {
		return "a fix no longer open"
	}

	noun := map[Kind]string{
		KindDependabot: "Dependabot alert", KindCodeScanning: "code scanning alert", KindSecretScanning: "leaked secret",
	}[kind]

	return noun + " #" + strconv.Itoa(number)
}

// AlertKeys are the keys of the alerts b's units clear, in its units' order, each unit's
// alerts then its clone rows' (Blast.Key, which clear no alert of GitHub's): what a launch
// of the batch records as its fix's.
func (b Batch) AlertKeys() []string {
	out := []string{}

	for _, u := range b.Units {
		for _, a := range u.Alerts {
			out = append(out, a.Key)
		}

		for _, c := range u.Clones {
			out = append(out, c.Blast.Key)
		}
	}

	return out
}

// batchKeys are the unit keys a batch is asked for, each once, in the order asked, or a
// worded error for none.
func batchKeys(keys []string) ([]string, error) {
	out := make([]string, 0, len(keys))

	for _, k := range keys {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}

	if len(out) == 0 {
		return nil, uierr.New("Tick at least one fix.", fmt.Errorf("%w: no unit", ErrBadBatch))
	}

	return out, nil
}

// planBatch checks a batch of the units keys, asked for on r, against units, r's units as
// they are now, and returns it, worst first, or a worded error: none may be a leaked secret
// or a bump with no fix released. A unit something already handles, and one no longer open
// there, is left out, and the batch says why (Batch.LeftOut); of what is left, 1 to
// BatchMost.
func planBatch(r repo.Name, units []Unit, keys []string) (Batch, error) {
	keys, err := batchKeys(keys)
	if err != nil {
		return Batch{}, err
	}

	b := Batch{Owner: r.Owner, Name: r.Repo, RepoKey: r.Key(), Units: []Unit{}, LeftOut: []LeftOut{}}

	var (
		handled []Unit
		gone    []LeftOut
	)

	for _, key := range keys {
		i := slices.IndexFunc(units, func(u Unit) bool { return u.Key == key })
		if i < 0 {
			gone = append(gone, LeftOut{
				Key: key, Gone: true, Reason: "It isn't open here any more: closed, snoozed, or dismissed since.",
			})

			continue
		}

		u := units[i]

		if err = batchRefuses(r, u); err != nil {
			return Batch{}, err
		}

		if u.handled() {
			handled = append(handled, u)

			continue
		}

		b.Units = append(b.Units, u)
		b.Alerts += u.Counts.Total()
	}

	byWorst := func(a, b Unit) int { return compareUnits(&a, &b) }
	slices.SortFunc(b.Units, byWorst)
	slices.SortFunc(handled, byWorst)

	for _, u := range handled {
		b.LeftOut = append(b.LeftOut, LeftOut{
			Key: u.Key, Label: u.Label, Manifest: u.Manifest, State: u.State, Context: u.Context, Reason: handledReason(u),
		})
	}

	b.LeftOut = append(b.LeftOut, gone...)

	if err = checkLeft(r, b, len(handled) > 0, len(gone) > 0); err != nil {
		return Batch{}, err
	}

	b.Large = len(b.Units) > BatchWarnAbove

	return b, nil
}

// checkLeft is the worded error for b, the batch planBatch made on r, when what is left of
// it can't start: nothing (every unit asked for handled, or gone, or both), or more than
// BatchMost; nil otherwise.
func checkLeft(r repo.Name, b Batch, handled, gone bool) error {
	switch n := len(b.Units); {
	case n == 0 && gone && !handled:
		return uierr.New(fmt.Sprintf("None of the fixes ticked is open on %s any more: look at it again.", r),
			fmt.Errorf("%w: no unit asked for is open on %s", ErrBadBatch, r))
	case n == 0 && gone:
		return uierr.New(
			fmt.Sprintf("Each fix ticked on %s is already being handled or no longer open, so there is nothing left to start.", r),
			fmt.Errorf("%w: every unit on %s is handled or gone", ErrBadBatch, r),
		)
	case n == 0:
		return uierr.New(
			fmt.Sprintf("Each fix ticked on %s is already being handled, so there is nothing left to start.", r),
			fmt.Errorf("%w: every unit on %s is handled", ErrBadBatch, r),
		)
	case n > BatchMost:
		return uierr.New(
			fmt.Sprintf("One session takes %d fixes at most, and %d of those ticked are still to do: take the worst %d, or split them.",
				BatchMost, n, BatchMost),
			fmt.Errorf("%w: %d units", ErrBadBatch, n),
		)
	default:
		return nil
	}
}

// handled reports whether something already handles u, which a batch leaves out: it isn't
// to do, a batch claims it in force, or a batch's session did it.
func (u Unit) handled() bool {
	return !toDo(u.State) || u.ClaimedBy != "" || u.DoneIn != ""
}

// handledReason is why u, a unit something handles, is left out of a batch, in words: the
// batch that claims it or did it while it reads that batch's Fixing, or what its state says
// (contextReason), a pull request's saying more.
func handledReason(u Unit) string {
	switch {
	case u.ClaimedBy != "" && (toDo(u.State) || u.State == RowFixing):
		return "The batch " + u.ClaimedBy + " already took it on."
	case u.DoneIn != "" && (toDo(u.State) || u.State == RowFixing):
		return "The batch " + u.DoneIn + " already did it."
	default:
		return contextReason(u.Context)
	}
}

// contextReason is why a unit whose state c sets is left out of a batch, in words.
func contextReason(c Context) string {
	pull := ""
	if c.Pull != nil {
		pull = " #" + strconv.Itoa(c.Pull.Number)
	}

	switch c.State {
	case RowFixing:
		return "A fix's session is at work on it."
	case RowSession:
		return "A session is at work on its pull request" + pull + "."
	case RowRoutine:
		return "An Autopilot routine is on its pull request" + pull + "."
	case RowFixOpen:
		return "Its fix's pull request" + pull + " is open."
	case RowDependabotOpen:
		return "Dependabot's pull request" + pull + " is open."
	case RowBumped:
		return "Pull request" + pull + " bumps it."
	case RowWaiting, RowResolve:
		return "Pull request" + pull + " merged; GitHub hasn't closed its alerts yet."
	case RowBehind, RowMaybeFixed, RowDependabotFailed, RowSnoozed, RowDismissed, RowToDo:
		return "Something already handles it."
	default:
		return "Something already handles it."
	}
}

// batchRefuses is the worded error for u, a unit on r, when no batch may take it whatever
// is happening about it: a leaked secret, or a bump with no fix released; nil otherwise.
func batchRefuses(r repo.Name, u Unit) error {
	switch {
	case u.Kind == KindSecretScanning:
		return uierr.New("A leaked secret is never fixed with others: revoke it first, then fix it alone.",
			fmt.Errorf("%w: the secret %q on %s", ErrBadBatch, u.Key, r))
	case u.NoFix:
		return uierr.New(fmt.Sprintf("No fix is released yet for %s, so no bump clears it.", packageIn(u)),
			fmt.Errorf("%w: no fix released for %q on %s", ErrBadBatch, u.Key, r))
	default:
		return nil
	}
}

// packageIn is u's package as a sentence names it: in its manifest, when GitHub named one.
func packageIn(u Unit) string {
	if u.Manifest == "" {
		return u.Package
	}

	return u.Package + " in " + u.Manifest
}
