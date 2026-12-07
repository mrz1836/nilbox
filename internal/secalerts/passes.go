package secalerts

import (
	"maps"
	"slices"

	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
)

// Passes: a batch of more than BatchWarnAbove units may be split into passes of that many,
// worst first, each launched on a click. Nothing stores a pass plan: what a pass leaves is
// simply to do. Once a batch on a repository has its pull request merged, and no batch there
// is still under way (a session of it at work, or what it holds not merged yet), the
// repository offers the next pass (NextPass), after the newest batch merged: the worst units
// still to do, in the order PlanBatch takes them, from the default branch the launch makes
// every batch's worktree from. Never while a pass's pull request is open or its session
// works, so two pull requests never fight over the same lockfile.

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

// lastBatches keeps rows, the newest batch merged on each repository as the sweep read it
// (ListLastMergedBatches), by its repository's key.
func (f *rowFacts) lastBatches(rows []queries.SecurityFix) {
	f.last = make(map[string]fixRow, len(rows))

	for _, row := range rows {
		fix := decodeFix(row)
		f.last[fix.key()] = fix
	}
}

// mergedPull is fix's pull request, merged, as the sweep read it, or, for one not resolved,
// as the app saw it merge (batchPull), with its number either way; false while it hasn't.
func (f *rowFacts) mergedPull(fix fixRow) (PullContext, bool) {
	pull, ok := f.batchPull(fix)
	if !ok || pull.State != PullMerged {
		return PullContext{}, false
	}

	return pull, true
}

// underWay reports whether a batch not resolved on the repository keyed key is still under
// way: a session of it at work, or something it holds (in force, or done) whose pull request
// hasn't merged, open or not opened yet. One that gave back all it held, as when its session
// ended with no pull request, is no longer.
func (f *rowFacts) underWay(key string) bool {
	return slices.ContainsFunc(f.fixesOn(key), func(fix fixRow) bool {
		if !fix.batch {
			return false
		}

		if slices.ContainsFunc(f.sessionsIn(fix), isActive) {
			return true
		}

		_, merged := f.mergedPull(fix)

		return !merged && fix.claims.anyHeld()
	})
}

// passAfter is the batch the repository keyed key's next pass follows, and its merged pull
// request: the newest batch there, by when it launched, whose pull request merged, as the
// sweep read it or the app saw it; false for none, or while a batch there is under way.
func (f *rowFacts) passAfter(key string) (fixRow, PullContext, bool) {
	if f.underWay(key) {
		return fixRow{}, PullContext{}, false
	}

	var (
		after fixRow
		pull  PullContext
		found bool
	)

	candidates := slices.Clone(f.fixesOn(key))
	if last, ok := f.last[key]; ok {
		candidates = append(candidates, last)
	}

	for _, fix := range candidates {
		merged, ok := f.mergedPull(fix)
		if fix.batch && ok && (!found || newer(fix, after)) {
			after, pull, found = fix, merged, true
		}
	}

	return after, pull, found
}

// nextPass is the next pass the repository keyed key offers, its units being units (stated,
// worst first): nil unless a batch there merged its pull request (passAfter), none there is
// under way, and a unit is still to do (Unit.Ticked).
func (f *rowFacts) nextPass(key string, units []Unit) *NextPass {
	last, pull, ok := f.passAfter(key)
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
		Owner: last.repo.Owner, Name: last.repo.Repo, RepoKey: key, After: taskOf(last.branch), Pull: pull.Number,
		Units: slices.Clone(left[:min(len(left), BatchWarnAbove)]), Left: len(left),
	}
}

// passes are the next passes p, the view's placing, offers among alerts, the open alerts of
// the view: one for each repository a batch of which merged its pull request (passAfter),
// none there under way, with a unit still to do, its units worked out as the Fix dialog's
// are (repoUnits); by repository, never nil.
func (p placing) passes(alerts []shownAlert) []NextPass {
	out := []NextPass{}

	if p.facts == nil {
		return out
	}

	unitsOf := p.asDialog()
	repos := map[string]fixRow{}
	maps.Copy(repos, p.facts.last)

	for _, fix := range p.facts.fixes {
		if fix.batch {
			repos[fix.key()] = fix
		}
	}

	for _, key := range slices.Sorted(maps.Keys(repos)) {
		if _, _, ok := p.facts.passAfter(key); !ok {
			continue
		}

		if next := p.facts.nextPass(key, unitsOf.unitsOn(alerts, key)); next != nil {
			out = append(out, *next)
		}
	}

	return out
}

// withPasses gives each of cards, the Open list's repositories' cards, the next pass its
// repository offers among passes (RepoCard.Next), so the repository lens offers it where
// the Fix dialog does.
func withPasses(cards []RepoCard, passes []NextPass) {
	for i := range cards {
		j := slices.IndexFunc(passes, func(n NextPass) bool { return n.RepoKey == cards[i].RepoKey })
		if j < 0 {
			continue
		}

		next := passes[j]
		next.Units = slices.Clone(next.Units)
		cards[i].Next = &next
	}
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
