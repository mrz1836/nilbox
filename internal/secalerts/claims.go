package secalerts

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
)

// A batch is one session that fixes many fix units of one repository, in one worktree, for
// one pull request (security_fixes' kind 'batch'). Where the fix of a card is for every
// alert of that card on its repository, a batch is for what it claims alone
// (security_fix_claims): each alert its units clear, by kind and number, and each row the
// clones alone raise there, by its advisory. A claim released, as when the session left its
// unit undone, claims nothing, so its alerts read to do again; a batch is done once a
// complete read leaves each alert it still claims closed.

const (
	// fixKindBatch is the kind security_fixes keeps a batch under, beside the kinds of
	// alert a card's fix is of.
	fixKindBatch = "batch"

	// batchGroupPrefix starts a batch's group: batch:<task branch>, one per branch.
	batchGroupPrefix = "batch:"
)

// claimKey names a claimed alert on its batch's repository: its kind and number.
type claimKey struct {
	kind   Kind
	number int
}

// fixClaim is one thing a batch took on, as security_fix_claims keeps it: its kind and an
// alert's number, or, for a row the clones alone raise, which has no alert of GitHub's, its
// advisory (number 0); the key of its fix unit, whether the session released it (left it
// undone) or ticked it done, and the agent's reason for leaving it, "" for none.
type fixClaim struct {
	kind     Kind
	number   int
	advisory string
	unitKey  string
	released bool
	done     bool
	reason   string
}

// on reports whether c is a claim of a, an alert on its batch's repository, whatever its
// state: by its kind and number, or, for the stand-in alert of a row the clones alone raise
// (numbered 0), by its advisory.
func (c fixClaim) on(a shownAlert) bool {
	if c.number > 0 {
		return a.kind == c.kind && a.row.number == c.number
	}

	return a.row.number == 0 && a.kind == KindDependabot && a.row.group == c.advisory
}

// inForce reports a claim neither released nor done, which, while its fix isn't resolved, no
// other launch takes on.
func (c fixClaim) inForce() bool {
	return !c.released && !c.done
}

// takes reports whether c, in force, takes on any of m's alerts, a fix unit's, by kind and
// number, or of its rows the clones alone raise, by advisory.
func (c fixClaim) takes(m unitMembers) bool {
	return c.inForce() && c.of(m)
}

// holds reports whether c, not released (in force, or done in its batch's session), holds
// any of m's alerts or rows the clones alone raise: no launch takes those on.
func (c fixClaim) holds(m unitMembers) bool {
	return !c.released && c.of(m)
}

// of reports whether c, whatever its state, is of any of m's alerts, by kind and number, or
// of its rows the clones alone raise, by advisory.
func (c fixClaim) of(m unitMembers) bool {
	if c.number > 0 {
		return slices.ContainsFunc(m.alerts, func(a shownAlert) bool { return a.kind == c.kind && a.row.number == c.number })
	}

	return slices.ContainsFunc(m.radii, func(r unitRadius) bool { return r.c.group == c.advisory })
}

// heldClaim is a batch's hold on a fix unit or a card's row, its claims there not released:
// the batch's task, which names it (Unit.ClaimedBy while any of them is in force, Unit.DoneIn
// once its session did them all, done), and the Fixing it sets (claimContext).
type heldClaim struct {
	task    string
	done    bool
	context Context
}

// names is who a unit c holds is claimed by and done in: the batch's task as ClaimedBy while
// a claim of it is in force, as DoneIn once its session did them all.
func (c *heldClaim) names() (claimedBy, doneIn string) {
	if c.done {
		return "", c.task
	}

	return c.task, ""
}

// over is what is happening about a unit a claim in force holds, state being what its alerts
// say: the claim's Fixing while state leaves it to do (toDo), since no launch takes it on;
// state when it says more, a pull request's or a session at work.
func (c *heldClaim) over(state Context) Context {
	if c == nil || !toDo(state.State) {
		return state
	}

	return c.context
}

// claimOn is the hold of the batch on the repository keyed repo, not resolved, whose claims
// not released hold any of what m, a fix unit there or a card's row, clears (fixClaim.holds),
// in force or done in its session (done, when none of them is in force), nil for none: what a
// batch holds, no launch takes on, so it reads the batch's Fixing until the batch resolves or
// gives it back, the same in the Fix dialog's plan (statedUnits), on a repository's card
// (placeUnit), and on a card's row (claimedLead). Its Fixing has the batch's newest session
// beside it, whatever that session is doing, none while no session is followed there.
func (p placing) claimOn(repo string, m unitMembers) *heldClaim {
	if p.facts == nil {
		return nil
	}

	for _, fix := range p.facts.fixesOn(repo) {
		if !fix.batch || !slices.ContainsFunc(fix.claims.list, func(c fixClaim) bool { return c.holds(m) }) {
			continue
		}

		claim := &heldClaim{
			task: taskOf(fix.branch), context: Context{State: RowFixing},
			done: !slices.ContainsFunc(fix.claims.list, func(c fixClaim) bool { return c.takes(m) }),
		}
		if sessions := p.facts.sessionsIn(fix); fix.worktree != "" && len(sessions) > 0 {
			claim.context.Session = sessionContext(sessions[0])
		}

		return claim
	}

	return nil
}

// claimedLead is contexts, what a card's row's alerts and clone rows (m) on the repository
// keyed repo say as lead orders them, with the Fixing of the batch that holds any of m
// (claimOn) put first when what leads leaves the row for the user (unhandled), one of its
// units, units, reads Fixing, and none is still for the user: so the row is to do only while
// a launch may still take one of its units on, as each unit is.
func (p placing) claimedLead(contexts []Context, repo string, m unitMembers, units []RowUnit) []Context {
	unhandledUnit := func(u RowUnit) bool { return unhandled(u.State) }
	fixing := func(u RowUnit) bool { return u.State == RowFixing }

	if len(contexts) > 0 && !unhandled(contexts[0].State) || slices.ContainsFunc(units, unhandledUnit) ||
		!slices.ContainsFunc(units, fixing) {
		return contexts
	}

	claim := p.claimOn(repo, m)
	if claim == nil {
		return contexts
	}

	out := make([]Context, 0, len(contexts)+1)
	out = append(out, claim.context)

	for _, c := range contexts {
		if c != (Context{State: RowToDo}) {
			out = append(out, c)
		}
	}

	return out
}

// unhandled reports a state that leaves a row or a fix unit for the user to launch: to do
// (toDo), or its triage alone in the list that sets it aside.
func unhandled(s RowState) bool {
	return toDo(s) || s == RowSnoozed || s == RowDismissed
}

// batchDid is what the newest batch on the repository keyed repo, by when it launched, that
// took on any of what m, a fix unit there, clears did of it, among those not resolved and
// those resolved within JustFixed that gave something back (batchesOn): the batch's task as
// done in (every one of those claims done), or as gave back, with the first reason a claim of
// it holds; all "" for none, and for one that still claims any in force (claimOn). The same
// in the Fix dialog's plan (statedUnits) and on a repository's card (placeUnit).
func (p placing) batchDid(repo string, m unitMembers) (doneIn, releasedBy, reason string) {
	if p.facts == nil {
		return "", "", ""
	}

	var (
		newest fixRow
		found  bool
	)

	for _, fix := range p.facts.batchesOn(repo) {
		took := claimsOf(fix, m)
		if len(took) == 0 || (found && !newer(fix, newest)) {
			continue
		}

		newest, found = fix, true

		switch {
		case slices.ContainsFunc(took, fixClaim.inForce):
			doneIn, releasedBy, reason = "", "", ""
		case !slices.ContainsFunc(took, func(c fixClaim) bool { return c.released }):
			doneIn, releasedBy, reason = taskOf(fix.branch), "", ""
		default:
			doneIn, releasedBy, reason = "", taskOf(fix.branch), firstReason(took, "")
		}
	}

	return doneIn, releasedBy, reason
}

// claimsOf are the claims of fix, a batch, of what m clears, whatever their state: its
// alerts, by kind and number, and its rows the clones alone raise, by advisory (fixClaim.of);
// none for a fix of one card.
func claimsOf(fix fixRow, m unitMembers) []fixClaim {
	if !fix.batch {
		return nil
	}

	var out []fixClaim

	for _, c := range fix.claims.list {
		if c.of(m) {
			out = append(out, c)
		}
	}

	return out
}

// fixClaims are a batch's claims, in the order recorded, and those not released indexed:
// its alerts by kind and number, and the rows the clones alone raise by their advisories. A
// batch's claims are worked out once, when its fix is decoded, and never changed after.
type fixClaims struct {
	list   []fixClaim
	alerts map[claimKey]bool
	clones map[string]bool
}

// claimsByFix decodes rows, claims as ListUnresolvedClaims or ListClaimsResolvedSince lists
// them, by the id of their fix.
func claimsByFix(rows []queries.SecurityFixClaim) map[int64]fixClaims {
	out := map[int64]fixClaims{}

	for _, r := range rows {
		c := out[r.FixID]
		if c.alerts == nil {
			c.alerts, c.clones = map[claimKey]bool{}, map[string]bool{}
		}

		claim := fixClaim{
			kind: Kind(r.Kind), number: int(r.AlertNumber), advisory: r.Advisory, unitKey: r.UnitKey,
			released: r.ReleasedAt != nil, done: r.DoneAt != nil, reason: r.Reason,
		}
		c.list = append(c.list, claim)

		switch {
		case claim.released:
		case claim.number > 0:
			c.alerts[claimKey{kind: claim.kind, number: claim.number}] = true
		default:
			c.clones[claim.advisory] = true
		}

		out[r.FixID] = c
	}

	return out
}

// covers reports whether c claims a, an alert on its batch's repository, unreleased: by its
// kind and number, or, for the stand-in alert of a row the clones alone raise (numbered 0),
// by its advisory.
func (c fixClaims) covers(a shownAlert) bool {
	if a.row.number > 0 {
		return c.alerts[claimKey{kind: a.kind, number: a.row.number}]
	}

	return a.kind == KindDependabot && c.clones[a.row.group]
}

// units are the keys of c's units, each once, in the order of its claims: the order of the
// batch's checklist, whose line [U1] is the first.
func (c fixClaims) units() []string {
	var out []string

	for _, claim := range c.list {
		if !slices.Contains(out, claim.unitKey) {
			out = append(out, claim.unitKey)
		}
	}

	return out
}

// anyInForce reports whether any of c's claims is neither done nor released.
func (c fixClaims) anyInForce() bool {
	return slices.ContainsFunc(c.list, fixClaim.inForce)
}

// anyDone reports whether any of c's claims is done and not released, and anyHeld whether
// any is not released, in force or done: what the batch still holds.
func (c fixClaims) anyDone() bool {
	return slices.ContainsFunc(c.list, func(claim fixClaim) bool { return claim.done && !claim.released })
}

func (c fixClaims) anyHeld() bool {
	return slices.ContainsFunc(c.list, func(claim fixClaim) bool { return !claim.released })
}

// has reports whether c claims an alert of kind, released or not.
func (c fixClaims) has(kind Kind) bool {
	return slices.ContainsFunc(c.list, func(claim fixClaim) bool { return claim.kind == kind })
}

// kinds are the kinds of alert c claims, released or not, each once.
func (c fixClaims) kinds() []Kind {
	var out []Kind

	for _, claim := range c.list {
		if !slices.Contains(out, claim.kind) {
			out = append(out, claim.kind)
		}
	}

	return out
}

// unitCard is the key of the package card of the Dependabot unit keyed key
// (dependabot:<ecosystem>:<package>:<manifest>, dependabotUnitKey): dependabot:<ecosystem>/
// <package>, "" for a key that isn't a Dependabot unit's. The manifest is a path, the last
// part, so a Maven package's group:artifact stays whole.
func unitCard(key string) string {
	rest, ok := strings.CutPrefix(key, string(KindDependabot)+":")
	if !ok {
		return ""
	}

	ecosystem, rest, ok := strings.Cut(rest, ":")
	if !ok {
		return ""
	}

	i := strings.LastIndexByte(rest, ':')
	if i < 0 {
		return ""
	}

	return string(KindDependabot) + ":" + ecosystem + "/" + rest[:i]
}

// batchDone reports whether fix, a batch on stored's repository, is done with, by its stored
// alerts of each kind: each alert it still claims stored and none of them open, at least one
// of them stored; or nothing claimed at all, every claim released. A row the clones alone
// raise has no alert to close, so a batch claiming nothing else is the clones' read's to
// resolve (cloneBatchDone).
func batchDone(ctx context.Context, fix fixRow, stored *storedKinds) (bool, error) {
	var found, waiting bool

	for _, claim := range fix.claims.list {
		if claim.released {
			continue
		}

		if claim.number == 0 {
			waiting = true

			continue
		}

		state, err := stored.state(ctx, claim.kind, claim.number)
		if err != nil || state == stateOpen {
			return false, err
		}

		found = found || state != ""
	}

	return found || !waiting, nil
}

// storedKinds reads the stored alerts of one repository through q, once per kind.
type storedKinds struct {
	q    *queries.Queries
	r    repo.Name
	read map[Kind][]queries.ListRepoAlertsRow
}

// done reports whether fix is done with as a complete read of kind's list on the
// repository, one owns says holds a group, leaves the stored alerts: a fix there of a card
// of kind, one of those owns, when fixDone says so; a batch there claiming an alert of kind
// when batchDone says so; any other is no read's of kind to resolve.
func (s *storedKinds) done(ctx context.Context, fix fixRow, kind Kind, owns func(group string) bool) (bool, error) {
	switch {
	case fix.key() != s.r.Key():
		return false, nil
	case fix.batch && fix.claims.has(kind):
		return batchDone(ctx, fix, s)
	case fix.batch || fix.kind != kind || !owns(fix.group):
		return false, nil
	}

	stored, err := s.of(ctx, kind)
	if err != nil {
		return false, err
	}

	return fixDone(fix, stored), nil
}

// state is the stored state of alert number of kind on the repository, "" for one not
// stored.
func (s *storedKinds) state(ctx context.Context, kind Kind, number int) (string, error) {
	rows, err := s.of(ctx, kind)
	if err != nil {
		return "", err
	}

	i := slices.IndexFunc(rows, func(a queries.ListRepoAlertsRow) bool { return int(a.Number) == number })
	if i < 0 {
		return "", nil
	}

	return rows[i].State, nil
}

// of returns the stored alerts of kind on the repository, read once.
func (s *storedKinds) of(ctx context.Context, kind Kind) ([]queries.ListRepoAlertsRow, error) {
	if rows, ok := s.read[kind]; ok {
		return rows, nil
	}

	rows, err := s.q.ListRepoAlerts(ctx, queries.ListRepoAlertsParams{RepoOwner: s.r.Owner, RepoName: s.r.Repo, Kind: string(kind)})
	if err != nil {
		return nil, fmt.Errorf("read the stored %s alerts of %s: %w", kind, s.r, err)
	}

	s.read[kind] = rows

	return rows, nil
}

// withClaims are fixes, each batch given its claims among claims, by its id.
func withClaims(fixes []fixRow, claims []queries.SecurityFixClaim) []fixRow {
	if !slices.ContainsFunc(fixes, func(f fixRow) bool { return f.batch }) {
		return fixes
	}

	by := claimsByFix(claims)

	for i := range fixes {
		if fixes[i].batch {
			fixes[i].claims = by[fixes[i].id]
		}
	}

	return fixes
}

// anyBatch reports whether rows, stored fixes, hold a batch, whose claims must be read too.
func anyBatch(rows []queries.SecurityFix) bool {
	return slices.ContainsFunc(rows, func(f queries.SecurityFix) bool { return f.Kind == fixKindBatch })
}

// unresolvedFixes reads the fixes not resolved through q, each batch with its claims.
func unresolvedFixes(ctx context.Context, q *queries.Queries) ([]fixRow, error) {
	rows, err := q.ListUnresolvedFixes(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fixes launched: %w", err)
	}

	var claims []queries.SecurityFixClaim

	if anyBatch(rows) {
		if claims, err = q.ListUnresolvedClaims(ctx); err != nil {
			return nil, fmt.Errorf("read the alerts the fixes launched claim: %w", err)
		}
	}

	return decodeFixes(rows, claims), nil
}
