package secalerts

import (
	"cmp"
	"slices"
)

// How far a batch has got, as the window follows it: worked out from what is stored alone
// (its claims, done, released, and why; its pull request as the sweep or the inbox holds it,
// a merge the app saw included) and from its sessions as the sessions list them, so every
// moment of it reads the same after a restart.

// BatchProgress is how far a batch not resolved has got: its repository, its task, where it
// stands, how many of its units it took on and how many its session ticked done, those it
// gave back and why, its newest session (at work, else the newest of any), and its pull
// request once known.
type BatchProgress struct {
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	// Task names the batch, as its task worktree is named (sec-example-api-20261206), and
	// LaunchedAt is when it started, as RFC 3339.
	Task       string `json:"task"`
	LaunchedAt string `json:"launchedAt"`

	// Stage is where it stands; Units is how many units it took on, Done how many of them
	// its session ticked done, and Released those it gave back (one each), in the
	// checklist's order, never nil: "3 of 7" while it works, "5 fixed · 2 couldn't" after.
	Stage    BatchStage     `json:"stage"`
	Units    int            `json:"units"`
	Done     int            `json:"done"`
	Released []ReleasedUnit `json:"released"`

	// Session is its newest session at work, else the newest of any, nil when none is
	// listed; Pull its pull request, nil until the sweep or the inbox knows one.
	Session *SessionContext `json:"session"`
	Pull    *PullContext    `json:"pull"`
}

// ReleasedUnit is a unit a batch gave back: its key, its line's tag on the checklist (3 for
// [U3]), and the agent's reason for leaving it, "" when it gave none.
type ReleasedUnit struct {
	Key    string `json:"key"`
	Tag    int    `json:"tag"`
	Reason string `json:"reason"`
}

// RowBatch is what the batch a row or a repository's card follows did of the units among its
// alerts it took on: of the batches that took any on, the one still under way there, by where
// it stands (waiting for the user, then at work, then its pull request open or stopped, then
// merged), the newest within each; one that gave back all it took on there, or resolved, after
// (followRank). It holds its task, how many such units, how many its session ticked done, and
// those it gave back, which read to do again, with why.
type RowBatch struct {
	Task     string         `json:"task"`
	Units    int            `json:"units"`
	Done     int            `json:"done"`
	Released []ReleasedUnit `json:"released"`
}

// unitTally is how the units of some of a batch's claims stand: each unit once, in the
// order of the claims, done when every claim of it is done, given back when any is
// released and not done, with the first reason one holds.
type unitTally struct {
	units    int
	done     int
	released []ReleasedUnit
}

// tallyUnits tallies the units of claims, those of one batch, numbering each by its place
// among all, the batch's units in the order of its claims (its checklist's tags).
func tallyUnits(claims []fixClaim, all []string) unitTally {
	keys := fixClaims{list: claims}.units()
	t := unitTally{units: len(keys), released: []ReleasedUnit{}}

	for _, key := range keys {
		switch unitDone, unitReleased := unitStands(claims, key); {
		case unitDone:
			t.done++
		case unitReleased:
			t.released = append(t.released, ReleasedUnit{
				Key: key, Tag: slices.Index(all, key) + 1, Reason: firstReason(claims, key),
			})
		}
	}

	return t
}

// unitStands reports how the unit keyed key stands among claims: done when every claim of it
// is done and none released, given back when one is released, done or not.
func unitStands(claims []fixClaim, key string) (done, released bool) {
	of := func(c fixClaim) bool { return c.unitKey == key }

	done = !slices.ContainsFunc(claims, func(c fixClaim) bool { return of(c) && (!c.done || c.released) })
	released = slices.ContainsFunc(claims, func(c fixClaim) bool { return of(c) && c.released })

	return done, released
}

// newer reports whether a, a fix, was launched after b, or with it and recorded after it.
func newer(a, b fixRow) bool {
	if !a.launchedAt.Equal(b.launchedAt) {
		return a.launchedAt.After(b.launchedAt)
	}

	return a.id > b.id
}

// firstReason is the first reason any of claims of the unit keyed key (any, for "") holds,
// "" for none.
func firstReason(claims []fixClaim, key string) string {
	for _, c := range claims {
		if (key == "" || c.unitKey == key) && c.reason != "" {
			return c.reason
		}
	}

	return ""
}

// batchProgress is how far fix, a batch, has got, by f's facts.
func (f *rowFacts) batchProgress(fix fixRow) BatchProgress {
	t := tallyUnits(fix.claims.list, fix.claims.units())
	out := BatchProgress{
		Owner: fix.repo.Owner, Name: fix.repo.Repo, RepoKey: fix.key(), Task: taskOf(fix.branch), Units: t.units,
		Done: t.done, Released: t.released, LaunchedAt: stamp(fix.launchedAt),
	}

	session := f.batchSession(fix)
	if session != nil {
		out.Session = sessionContext(*session)
	}

	pull, hasPull := f.batchPull(fix)
	if hasPull {
		out.Pull = &pull
	}

	out.Stage = batchStage(session, out.Pull)

	return out
}

// batchStage is where a batch stands whose newest session is session (nil for none) and
// whose pull request is pull (nil for none known): needing the user or working while that
// session works, its pull request merged or not; else merged, its pull request merged; else
// its pull request open; else stopped.
func batchStage(session *AgentSession, pull *PullContext) BatchStage {
	working := session != nil && session.Active

	switch {
	case working && session.NeedsYou:
		return BatchNeedsYou
	case working:
		return BatchWorking
	case pull != nil && pull.State == PullMerged:
		return BatchMerged
	case pull != nil && pull.State == PullOpen:
		return BatchPullOpen
	default:
		return BatchStopped
	}
}

// batchSession is fix's newest session at work in its task worktree, else its newest of
// any, nil for none listed.
func (f *rowFacts) batchSession(fix fixRow) *AgentSession {
	sessions := f.sessionsIn(fix)
	if len(sessions) == 0 {
		return nil
	}

	i := max(slices.IndexFunc(sessions, func(a AgentSession) bool { return a.Active }), 0)

	return &sessions[i]
}

// batchPull is the pull request fix opened (fixPull), merged once the app saw it merge
// (security_merges), before a sweep reads it so.
func (f *rowFacts) batchPull(fix fixRow) (PullContext, bool) {
	pull, ok := f.fixPull(fix)
	if !ok {
		return PullContext{}, false
	}

	if m, merged := f.merged[keyOfPull(fix.repo, pull.Number)]; merged && pull.State != PullMerged {
		pull.State, pull.MergedAt = PullMerged, cmp.Or(m.pull.MergedAt, pull.MergedAt)
	}

	return pull, true
}

// batchesOn are the batches on the repository keyed key: those not resolved, then those
// resolved within JustFixed that gave back something they took on (gaveBack).
func (f *rowFacts) batchesOn(key string) []fixRow {
	var out []fixRow

	for _, fix := range append(slices.Clone(f.fixesOn(key)), f.gaveBack...) {
		if fix.batch && fix.key() == key {
			out = append(out, fix)
		}
	}

	return out
}

// batchesFollowed is how far each batch among f's fixes has got, and each resolved within
// JustFixed that gave back something it took on, so the reasons it gave stay said for that
// day, those on a repository in on alone, by repository, then as they started; never nil.
func (f *rowFacts) batchesFollowed(on map[string]bool) []BatchProgress {
	out := []BatchProgress{}

	for _, fix := range append(slices.Clone(f.fixes), f.gaveBack...) {
		if fix.batch && on[fix.key()] {
			out = append(out, f.batchProgress(fix))
		}
	}

	slices.SortStableFunc(out, func(a, b BatchProgress) int {
		return cmp.Or(cmp.Compare(a.RepoKey, b.RepoKey), cmp.Compare(a.LaunchedAt, b.LaunchedAt))
	})

	return out
}

// followedOf is the keys of the repositories caps, what the sweep knows of each list of
// each repository it reads, holds.
func followedOf(caps map[capKey]capRow) map[string]bool {
	out := make(map[string]bool, len(caps))

	for k := range caps {
		out[k.repo] = true
	}

	return out
}

// rowBatch is what the batch on alerts' repository a card or a row follows did of the units
// among alerts, one row's or one repository card's, it took on (followedBatch); nil for none.
func (f *rowFacts) rowBatch(alerts []shownAlert) *RowBatch {
	if len(alerts) == 0 {
		return nil
	}

	var (
		out  *RowBatch
		best followRank
	)

	for _, fix := range f.batchesOn(alerts[0].repoKey()) {
		if !fix.batch {
			continue
		}

		claims := slices.DeleteFunc(slices.Clone(fix.claims.list), func(c fixClaim) bool {
			return !slices.ContainsFunc(alerts, c.on)
		})
		if len(claims) == 0 {
			continue
		}

		rank := f.followRank(fix, slices.ContainsFunc(claims, func(c fixClaim) bool { return !c.released }))
		if out != nil && !rank.before(best) {
			continue
		}

		t := tallyUnits(claims, fix.claims.units())
		out, best = &RowBatch{Task: taskOf(fix.branch), Units: t.units, Done: t.done, Released: t.released}, rank
	}

	return out
}

// followRank is how a batch ranks among those that took on a card's or a row's units, for
// the one it follows: the batch still under way there first (not resolved, and holding some of
// them, in force or done in its session), then one that gave back all it took on there, then
// one resolved within JustFixed that gave something back; within each, by where it stands
// (waiting for the user, then at work, then its pull request open or stopped, then merged),
// then the newest first.
type followRank struct {
	tier  int
	stage int
	fix   fixRow
}

// stageOrder ranks stage for the batch a card or a row follows: the one that most wants the
// user, or most at work, first.
func stageOrder(stage BatchStage) int {
	switch stage {
	case BatchNeedsYou:
		return 0
	case BatchWorking:
		return 1
	case BatchPullOpen, BatchStopped:
		return 2
	case BatchMerged:
		return 3
	default:
		return 4
	}
}

// followRank is fix's rank (followRank) by f's facts, holds reporting it holds some of the
// units there: resolved when no fix on its repository that isn't resolved is it.
func (f *rowFacts) followRank(fix fixRow, holds bool) followRank {
	var pull *PullContext
	if p, ok := f.batchPull(fix); ok {
		pull = &p
	}

	tier := 0

	switch {
	case !slices.ContainsFunc(f.fixesOn(fix.key()), func(o fixRow) bool { return o.id == fix.id }):
		tier = 2
	case !holds:
		tier = 1
	}

	return followRank{tier: tier, stage: stageOrder(batchStage(f.batchSession(fix), pull)), fix: fix}
}

// before reports whether r ranks before o (followRank).
func (r followRank) before(o followRank) bool {
	if r.tier != o.tier {
		return r.tier < o.tier
	}

	if r.stage != o.stage {
		return r.stage < o.stage
	}

	return newer(r.fix, o.fix)
}
