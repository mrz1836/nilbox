package secalerts

import (
	"errors"
	"fmt"
	"slices"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A batch is the fix units one agent session takes on one repository, in one worktree, for
// one pull request: the units to do alone, never a leaked secret, never one with no fix
// released, 1 to BatchMost of them, worst first, so "the 10 worst" and a batch's first pass
// are the same units.

const (
	// BatchWarnAbove is how many units one session takes before the Fix dialog warns that
	// large sessions stall: a batch of more may be split into passes of this many, worst
	// first.
	BatchWarnAbove = 10

	// BatchMost is the most units one session takes: the most items its checklist holds
	// (fixlist.MaxItems).
	BatchMost = fixlist.MaxItems
)

// ErrBadBatch is returned for a batch the rules refuse: no repository, no unit, too many,
// one not open there, a leaked secret, one with no fix released, or none still to do.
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

	// LeftOut are the units asked for that something already handles, worst first, each
	// with what does (its State and Context): a fix's session at work on it, a related pull
	// request open or merged, a routine. Never nil.
	LeftOut []Unit `json:"leftOut"`

	// Alerts is how many alerts its units clear, and Large reports more units than
	// BatchWarnAbove, which the Fix dialog warns of.
	Alerts int  `json:"alerts"`
	Large  bool `json:"large"`
}

// AlertKeys are the keys of the alerts b's units clear, in its units' order, and, for a
// unit the clones alone raise, which clears none, its row's key (Blast.Key): what a launch
// of the batch records as its fix's.
func (b Batch) AlertKeys() []string {
	out := []string{}

	for _, u := range b.Units {
		if u.Blast != nil {
			out = append(out, u.Blast.Key)

			continue
		}

		for _, a := range u.Alerts {
			out = append(out, a.Key)
		}
	}

	return out
}

// batchKeys checks the unit keys a batch is asked for: each once, in the order asked, 1 to
// BatchMost of them, or a worded error.
func batchKeys(keys []string) ([]string, error) {
	out := make([]string, 0, len(keys))

	for _, k := range keys {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}

	switch {
	case len(out) == 0:
		return nil, uierr.New("Tick at least one fix.", fmt.Errorf("%w: no unit", ErrBadBatch))
	case len(out) > BatchMost:
		return nil, uierr.New(
			fmt.Sprintf("One session takes %d fixes at most, and %d are ticked: take the worst %d, or split them.",
				BatchMost, len(out), BatchMost),
			fmt.Errorf("%w: %d units", ErrBadBatch, len(out)),
		)
	default:
		return out, nil
	}
}

// planBatch checks a batch of the units keys, asked for on r, against units, r's units as
// they are now, and returns it, worst first, or a worded error: each key must name a unit
// open on r, none a leaked secret, none a bump with no fix released, and at least one must
// be to do. A unit something already handles is left out, and the batch says so
// (Batch.LeftOut).
func planBatch(r repo.Name, units []Unit, keys []string) (Batch, error) {
	keys, err := batchKeys(keys)
	if err != nil {
		return Batch{}, err
	}

	b := Batch{Owner: r.Owner, Name: r.Repo, RepoKey: r.Key(), Units: []Unit{}, LeftOut: []Unit{}}

	for _, key := range keys {
		i := slices.IndexFunc(units, func(u Unit) bool { return u.Key == key })
		if i < 0 {
			return Batch{}, uierr.New(
				fmt.Sprintf("A fix ticked isn't open on %s any more: look at the repository again.", r),
				fmt.Errorf("%w: no unit %q on %s", ErrBadBatch, key, r),
			)
		}

		u := units[i]

		if err = batchRefuses(r, u); err != nil {
			return Batch{}, err
		}

		if !toDo(u.State) {
			b.LeftOut = append(b.LeftOut, u)

			continue
		}

		b.Units = append(b.Units, u)
		b.Alerts += u.Counts.Total()
	}

	if len(b.Units) == 0 {
		return Batch{}, uierr.New(
			fmt.Sprintf("Each fix ticked on %s is already being handled, so there is nothing left to start.", r),
			fmt.Errorf("%w: every unit on %s is handled", ErrBadBatch, r),
		)
	}

	slices.SortFunc(b.Units, compareUnits)
	slices.SortFunc(b.LeftOut, compareUnits)
	b.Large = len(b.Units) > BatchWarnAbove

	return b, nil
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
