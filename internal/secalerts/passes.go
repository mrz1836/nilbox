package secalerts

import (
	"maps"
	"slices"

	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
)

// Passes: a batch of more than BatchWarnAbove units may be split into passes of that many,
// worst first, each launched on a click. Nothing stores a pass plan: what a pass leaves is
// simply to do. Once the newest batch on a repository has its pull request merged, and no
// batch there is still under way, the repository offers the next pass (NextPass): the worst
// units still to do, in the order PlanBatch takes them, from the default branch the launch
// makes every batch's worktree from. Never while the last pass's pull request is open, so
// two pull requests never fight over the same lockfile.

// NextPass is the next pass a repository offers: its repository, the last batch's task and
// its merged pull request's number, the keys of the units the next pass takes (at most
// BatchWarnAbove of those the Fix dialog ticks, worst first, as PlanBatch orders them; never
// nil), and how many units are still to do there in all.
type NextPass struct {
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	After string `json:"after"`
	Pull  int    `json:"pull"`

	Units []string `json:"units"`
	Left  int      `json:"left"`
}

// lastBatches keeps rows, the newest batch on each repository (ListLastBatches), by its
// repository's key.
func (f *rowFacts) lastBatches(rows []queries.SecurityFix) {
	f.last = make(map[string]fixRow, len(rows))

	for _, row := range rows {
		fix := decodeFix(row)
		f.last[fix.key()] = fix
	}
}

// pullMerged reports whether fix's pull request merged: as the sweep read it, or, for one not
// resolved, as the app saw it merge (batchPull).
func (f *rowFacts) pullMerged(fix fixRow) bool {
	if fix.prState == PullMerged {
		return true
	}

	pull, ok := f.batchPull(fix)

	return ok && pull.State == PullMerged
}

// underWay reports whether a batch not resolved on the repository keyed key hasn't had its
// pull request merged yet: its session works, its pull request is open, or it has none yet.
func (f *rowFacts) underWay(key string) bool {
	return slices.ContainsFunc(f.fixesOn(key), func(fix fixRow) bool { return fix.batch && !f.pullMerged(fix) })
}

// passAfter is the batch the repository keyed key's next pass follows: its newest batch,
// its pull request merged, with no batch there under way; false otherwise.
func (f *rowFacts) passAfter(key string) (fixRow, bool) {
	last, ok := f.last[key]
	if !ok || !f.pullMerged(last) || f.underWay(key) {
		return fixRow{}, false
	}

	return last, true
}

// nextPass is the next pass the repository keyed key offers, its units being units (stated,
// worst first): nil unless its newest batch's pull request merged, none there is under way,
// and a unit is still to do (Unit.Ticked).
func (f *rowFacts) nextPass(key string, units []Unit) *NextPass {
	last, ok := f.passAfter(key)
	if !ok {
		return nil
	}

	var left []string

	for _, u := range units {
		if u.Ticked {
			left = append(left, u.Key)
		}
	}

	if len(left) == 0 {
		return nil
	}

	return &NextPass{
		Owner: last.repo.Owner, Name: last.repo.Repo, RepoKey: key, After: taskOf(last.branch), Pull: last.prNumber,
		Units: slices.Clone(left[:min(len(left), BatchWarnAbove)]), Left: len(left),
	}
}

// passes are the next passes p, the view's placing, offers among alerts, the open alerts of
// the view: one for each repository whose newest batch's pull request merged, none there
// under way, with a unit still to do, its units worked out as the Fix dialog's are
// (repoUnits); by repository, never nil.
func (p placing) passes(alerts []shownAlert) []NextPass {
	out := []NextPass{}

	if p.facts == nil {
		return out
	}

	unitsOf := p.asDialog()

	for _, key := range slices.Sorted(maps.Keys(p.facts.last)) {
		if _, ok := p.facts.passAfter(key); !ok {
			continue
		}

		if next := p.facts.nextPass(key, unitsOf.unitsOn(alerts, key)); next != nil {
			out = append(out, *next)
		}
	}

	return out
}

// asDialog is p as the Fix dialog's units are placed by (repoUnits): the rows the clones
// raise on a repository set aside whole left out, and what each repository's rows share
// worked out afresh.
func (p placing) asDialog() placing {
	p.radii, p.repos = p.withoutReposSetAside(p.radii), map[string]repoFacts{}

	return p
}

// unitsOn are the units of the repository keyed key among alerts, every open alert, as the
// Fix dialog reads them (repoUnits): its alerts the user's triage leaves in the open list,
// and the rows the clones alone raise there that join their card in it, each stated.
func (p placing) unitsOn(alerts []shownAlert, key string) []Unit {
	var on []shownAlert

	for _, a := range alerts {
		if a.repoKey() == key && p.placeOf(a) == placeOpen {
			on = append(on, a)
		}
	}

	return statedUnits(groupUnits(on, openRadii(alerts, key, p)), p)
}
