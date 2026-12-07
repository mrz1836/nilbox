package secalerts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/semver"
	"github.com/mrz1836/nilbox/internal/store"
)

// The blast radius of a Go advisory: which of the user's clones without an open alert of it
// require its module at a version it covers, from the clones alone, asking GitHub nothing
// but the advisory's own ranges (advisories.go). A sweep that finds a Go advisory open
// reads the clones' Go requirements (Manifests: the Deps page's own read of the clones, at
// origin's default branch, which runs local git alone and no git at all while that read is
// under five minutes old) and keeps the read in memory, never stored; each view works the
// rows out from it, running nothing. A clone whose go.mod requires the package at a version
// one of the advisory's ranges covers is current when its origin/<default> is the commit
// GitHub's Dependabot read last saw on the default branch, and behind otherwise (either
// unknown included):
//
//   - with Dependabot alerts on there, no alert of it, and the clone current, the row says
//     "No alert yet, but the clone requires 0.30.0": to do, and ticked like any other,
//     which a fix launches on by the row's own key (Blast.Key);
//   - with alerts on, no alert, and the clone behind, it says "Your clone is behind GitHub ·
//     GitHub shows no alert, so it may already be fixed" (RowMaybeFixed): it asks nothing,
//     and the Fix dialog leaves it unticked, though it may be ticked;
//   - with alerts off, or GitHub not saying, it says "Dependabot alerts are off here, but
//     the clone requires 0.30.0" (or "may be off"), and "clone behind GitHub" when it is:
//     to do, and ticked;
//   - with an alert of it GitHub closed there and the clone behind, it says "Fixed on GitHub
//     · your clone is behind" (RowBehind), and never asks; with the clone current, GitHub's
//     decision (a dismissal, say) stands, and there is no row;
//   - a repository with no clone, an archived one, a clone that couldn't be read or told
//     (read at HEAD, a go.mod unread, its go.mod files past the read's cap, a requirement
//     whose version or range can't be read), and one whose Dependabot read wasn't listed
//     whole (refused, cut short, or answered in part), where no alert says nothing, are
//     left out, never guessed, and the card says so (Card.Blast).
//
// Only Go's modules (GitHub's GO ecosystem) are read, and only the go.mod files Go itself
// builds: none under testdata or vendor, nor a folder whose name starts with _ or ..

// ecosystemGo is the ecosystem GitHub names Go's modules by, the one the blast radius reads.
const ecosystemGo = "GO"

// blastSeparator joins a row's repository and its advisory in its key (blastKey).
const blastSeparator = "@"

// Manifests reads the Go modules every clone in the repository locations requires, at
// origin's default branch as the clone last fetched it, from the Deps page's read of the
// clones: one under five minutes old is served as it is, running no git, and any other is
// read again, which runs local git alone, never a request. Core adapts the Deps page's
// service.
type Manifests interface {
	GoClones(ctx context.Context) (GoClones, error)
}

// GoClones is a read of the clones' Go requirements: every clone read, and when.
type GoClones struct {
	Clones []GoClone
	ReadAt time.Time
}

// GoClone is one clone as a read of the clones found it: its origin's repository, what was
// read (as in "origin/main"; AtHead reports its HEAD read instead, since it has no
// origin/<default>) and its commit, why it couldn't be read ("" when it could), its go.mod
// files, and whether it has more than the read takes (Truncated), so one missing may yet
// require the package.
type GoClone struct {
	Repo      repo.Name
	Tip       string
	Commit    string
	AtHead    bool
	Problem   string
	Truncated bool
	Modules   []GoModule
}

// GoModule is one go.mod of a clone: its path in the clone, whether it was read whole, and,
// when it was, every module it requires.
type GoModule struct {
	Path     string
	Read     bool
	Requires []GoRequirement
}

// GoRequirement is a module a go.mod requires: its path, the version the build uses ("" when
// the go.mod alone can't tell it, as for one replaced by a folder), and whether it is only
// // indirect.
type GoRequirement struct {
	Module   string
	Version  string
	Indirect bool
}

// Blast is what a row the clones alone raised says, on a Go package's card, of a
// repository with no open alert of the package: its key, which a fix's launch names it by
// in place of an alert's (dependabot:owner/name@GHSA-..., the advisory its worst row is
// of), the advisories its clone is raised by, that one first (Advisories, never nil), what
// was read of its clone (as in "origin/main"), whether that is the commit GitHub has on the
// default branch (Current; behind otherwise, or when either isn't known), whether
// Dependabot alerts are on there (Alerts), and each go.mod there that requires the package
// at a version an advisory covers, the shallowest first, each once.
type Blast struct {
	Key        string             `json:"key"`
	Advisories []string           `json:"advisories"`
	Tip        string             `json:"tip"`
	Current    bool               `json:"current"`
	Alerts     Capability         `json:"alerts"`
	Requires   []BlastRequirement `json:"requires"`
}

// BlastRequirement is one go.mod of a clone that requires an advisory's package at a
// version it covers: the go.mod's path, the module it requires and the version the build
// uses (as go.mod writes it, as in v0.30.0), whether it is only // indirect, and the range
// it is in and the first version that fixes it ("" when none does).
type BlastRequirement struct {
	ManifestPath    string `json:"manifestPath"`
	Module          string `json:"module"`
	Version         string `json:"version"`
	Indirect        bool   `json:"indirect"`
	VulnerableRange string `json:"vulnerableRange"`
	PatchedVersion  string `json:"patchedVersion"`
}

// CardBlast is what a Go advisory's card says of the clones checked for it: when they were
// read; how many repositories without an alert of it were checked; the repositories left
// out, each as owner/name: those with no clone, the archived ones, and those whose clone
// couldn't be read or told (read at HEAD, a go.mod that couldn't be read, more go.mod
// files than the read takes, a requirement of the package whose version the go.mod alone
// can't tell, or a range that can't be read) or whose Dependabot read wasn't listed whole,
// so no alert there says nothing; the first of the advisory's ranges that can't be read,
// "" when each could, which no clone is checked against; and whether GitHub's own list of
// the advisory's ranges couldn't be read whole (RangesPartial), so a clone found clean is
// clean of the ranges its alerts name, and may be covered by another.
type CardBlast struct {
	ReadAt        string   `json:"readAt"`
	Checked       int      `json:"checked"`
	Uncloned      []string `json:"uncloned"`
	Archived      []string `json:"archived"`
	Unread        []string `json:"unread"`
	RangeProblem  string   `json:"rangeProblem"`
	RangesPartial bool     `json:"rangesPartial"`
}

// vulnerable is one package an advisory covers, as an alert of it says: its package, its
// range as written and as read (ok false for one that can't be), and its first patched
// version.
type vulnerable struct {
	pkg     string
	rng     string
	parsed  semver.Range
	ok      bool
	patched string
}

// cardRadius is the blast radius of one Go advisory: its rows, each joining the card of the
// module it requires (radiusRow.card), the package cards its open alerts are on (cards), the
// key of its newest open alert's card (key; on a view of it by card, radiiByCard, that card's),
// what the card says of it, and the same by
// repository (said, which a card of several advisories joins, so each repository counts
// once), those found clean (clean, by key, kept only for a radius that resolves fixes by
// it: keepClean), the advisory's worst severity, and its newest open alert, whose advisory
// a row's synthetic alert carries.
type cardRadius struct {
	group     string
	key       string
	cards     []pkgCard
	rows      []radiusRow
	card      CardBlast
	said      memberSets
	clean     map[string]bool
	keepClean bool
	severity  Severity
	newest    shownAlert
}

// memberSets are, of the repositories the sweep reads (names, owner/name each, in the order
// of their keys, shared by every advisory's), those an advisory's blast radius checked and
// those it left out, uncloned, archived, or unread, each a set of their places in names.
type memberSets struct {
	names                               []string
	checked, uncloned, archived, unread bitSet
}

// newMemberSets are the empty sets of names.
func newMemberSets(names []string) memberSets {
	n := (len(names) + 63) / 64

	return memberSets{
		names: names, checked: make(bitSet, n), uncloned: make(bitSet, n), archived: make(bitSet, n),
		unread: make(bitSet, n),
	}
}

// joined is s with each set of o added.
func (s memberSets) joined(o memberSets) memberSets {
	return memberSets{
		names: s.names, checked: s.checked.or(o.checked), uncloned: s.uncloned.or(o.uncloned),
		archived: s.archived.or(o.archived), unread: s.unread.or(o.unread),
	}
}

// bitSet is a set of small numbers, one bit each.
type bitSet []uint64

// add adds i to s.
func (s bitSet) add(i int) {
	if i >= 0 && i/64 < len(s) {
		s[i/64] |= 1 << (i % 64)
	}
}

// or is a new set of every number in s or o.
func (s bitSet) or(o bitSet) bitSet {
	out := make(bitSet, max(len(s), len(o)))
	copy(out, s)

	for i, w := range o {
		out[i] |= w
	}

	return out
}

// without is a new set of the numbers in s that aren't in o.
func (s bitSet) without(o bitSet) bitSet {
	out := slices.Clone(s)

	for i := range min(len(out), len(o)) {
		out[i] &^= o[i]
	}

	return out
}

// count is how many numbers s holds.
func (s bitSet) count() int {
	n := 0
	for _, w := range s {
		n += bits.OnesCount64(w)
	}

	return n
}

// of is the names whose places s holds, in order, never nil.
func (s bitSet) of(names []string) []string {
	out := make([]string, 0, s.count())

	for i, name := range names {
		if i/64 < len(s) && s[i/64]&(1<<(i%64)) != 0 {
			out = append(out, name)
		}
	}

	return out
}

// radiusRow is one repository on a Go advisory's card the clones alone raised: its
// repository and its place among those the sweep reads (member, radiusMember.index),
// whether GitHub closed its alert of the advisory (behind), what was read of
// its clone and whether that is GitHub's default branch (current), whether Dependabot
// alerts are on there, and each go.mod that requires the package at a version the
// advisory covers.
type radiusRow struct {
	repo    repo.Name
	member  int
	card    string
	behind  bool
	tip     string
	current bool
	alerts  Capability
	hits    []BlastRequirement
}

// maybeFixed reports a row with Dependabot alerts on, no alert of the advisory, and its
// clone behind GitHub: GitHub's newer commits may already have fixed it.
func (r radiusRow) maybeFixed() bool {
	return !r.behind && r.alerts == CapabilityEnabled && !r.current
}

// alert is the row's stand-in alert, as the rows' context reads one: its repository, the
// advisory's group, and the advisory's fields with the package, range, manifest, and
// version of its first go.mod, numbered 0, since GitHub raised none, on the card the row
// joins (c.key).
func (r radiusRow) alert(c *cardRadius) shownAlert {
	f := c.newest.row.fields
	first := r.hits[0]
	f.Package, f.VulnerableRange, f.PatchedVersion = first.Module, first.VulnerableRange, first.PatchedVersion
	f.ManifestPath, f.Requirements, f.Scope = first.ManifestPath, "= "+strings.TrimPrefix(first.Version, "v"), ScopeUnknown

	out := shownAlert{
		repo: r.repo, kind: KindDependabot, firstSeenAt: c.newest.firstSeenAt,
		row: alertRow{severity: c.severity, group: c.group, fields: f, url: f.AdvisoryURL},
	}

	card := cmp.Or(r.card, c.key)
	if card == "" {
		return out.keyed()
	}

	out.keys = alertKeys{repo: r.repo.Key(), alert: alertKey(KindDependabot, r.repo, 0), card: card}

	return out
}

// blastKey is the key a row the clones alone raised is named by, for a fix's launch: the
// advisory ghsa on repository r, dependabot:owner/name@GHSA-..., the name in lower case.
func blastKey(r repo.Name, ghsa string) string {
	return string(KindDependabot) + ":" + r.Key() + blastSeparator + ghsa
}

// parseBlastKey reads a row's key (blastKey) as its repository and its advisory, reporting
// false for one that isn't one.
func parseBlastKey(key string) (repo.Name, string, bool) {
	rest, ok := strings.CutPrefix(key, string(KindDependabot)+":")
	if !ok {
		return repo.Name{}, "", false
	}

	name, ghsa, ok := strings.Cut(rest, blastSeparator)
	if !ok || !validGHSA(ghsa) {
		return repo.Name{}, "", false
	}

	r, err := repo.Parse(name)
	if err != nil {
		return repo.Name{}, "", false
	}

	return r, ghsa, true
}

// validGHSA reports a GitHub advisory ID as GitHub writes one: GHSA, then three groups of
// four lower-case letters and digits, joined by hyphens.
func validGHSA(id string) bool {
	parts := strings.Split(id, "-")
	if len(parts) != 4 || parts[0] != "GHSA" {
		return false
	}

	for _, p := range parts[1:] {
		if len(p) != 4 || strings.ContainsFunc(p, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }) {
			return false
		}
	}

	return true
}

// isGoAdvisory reports an open Dependabot alert on one of Go's modules.
func isGoAdvisory(a shownAlert) bool {
	return a.kind == KindDependabot && strings.EqualFold(a.row.fields.Ecosystem, ecosystemGo)
}

// keepRadius keeps read as the clones' Go requirements the rows read, nil for none, which
// the next view is built from (s.gen).
func (s *Service) keepRadius(read *GoClones) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if read != nil || s.radius != nil {
		s.gen++
	}

	s.radius = read
}

// keptRadius is the clones' Go requirements the last sweep read, nil for none.
func (s *Service) keptRadius() *GoClones {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.radius
}

// readRadius reads, once a Go advisory is open on a repository the sweep reads, the ranges
// of the open Go advisories not yet kept (readAdvisories) and the clones' Go requirements,
// keeping that read in memory for the rows, and resolves the fixes of rows the clones alone
// raised that it shows done; with none open, it reads nothing, and keeps none, resolving
// those fixes whose advisory is open nowhere. A read that fails is logged, and the last
// read stands.
func (r *sweepRun) readRadius(ctx context.Context) error {
	s := r.s

	alerts, err := s.shownAlerts(ctx, r.cfg)
	if err != nil {
		return err
	}

	if s.manifests == nil || !slices.ContainsFunc(alerts, isGoAdvisory) {
		s.keepRadius(nil)

		return s.resolveRadiusFixes(ctx, alerts, nil, r.now)
	}

	r.progress.start(event.SecurityClones, 0)

	if err = r.readAdvisories(ctx, goGroups(alerts)); err != nil {
		return err
	}

	read, err := s.manifests.GoClones(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		s.logger.WarnContext(ctx, "couldn't read the clones' Go modules for the Security tab; the last read stands",
			"error", err)

		return nil
	}

	s.keepRadius(&read)

	return s.resolveRadiusFixes(ctx, alerts, &read, r.now)
}

// radiusOf works out, from read, the blast radius of each Go advisory card among open (the
// open alerts of the repositories the sweep reads), by card key, reading the alerts GitHub
// closed there, the advisories' ranges kept, and what the sweep knows of the repositories:
// none without a read, or with no Go advisory open. It asks GitHub nothing, and runs
// nothing.
func (s *Service) radiusOf(ctx context.Context, read *GoClones, open []shownAlert) (map[string]cardRadius, error) {
	if read == nil || !slices.ContainsFunc(open, isGoAdvisory) {
		return map[string]cardRadius{}, nil
	}

	caps, err := s.listCaps(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := readClosed(ctx, s.q, s.now())
	if err != nil {
		return nil, err
	}

	shut, err := s.decodeClosed(rows, closedRowsKey(rows))
	if err != nil {
		return nil, err
	}

	kept, err := s.listAdvisories(ctx)
	if err != nil {
		return nil, err
	}

	return radius(read, open, shut, caps, kept, true), nil
}

// radius works out the blast radius of each Go advisory among open from read, by advisory:
// for each repository the sweep reads (caps' Dependabot rows) with no open alert of the
// advisory, its clones' go.mod files, checked against every package and range the advisory
// covers, as kept (GitHub's own list of them) and as its alerts, open or closed, name, its
// rows joining the package card of its newest open alert. The alerts are gathered by
// advisory, and what each repository says whatever the advisory (membersOf), once, not for
// each advisory again. With keepClean, each keeps the repositories it found clean, which
// only the resolution of the rows' fixes reads.
func radius(
	read *GoClones, open, closed []shownAlert, caps map[capKey]capRow, kept map[string]advisory, keepClean bool,
) map[string]cardRadius {
	set := membersOf(caps, read)
	openBy, closedBy := byAdvisory(open), byAdvisory(closed)
	out := map[string]cardRadius{}

	names := make([]string, len(set))
	for i, m := range set {
		names[i] = m.display
	}

	for _, group := range goGroups(open) {
		c := cardRadius{
			group: group, clean: map[string]bool{}, keepClean: keepClean, said: newMemberSets(names),
			card: CardBlast{
				ReadAt: clock.Format(read.ReadAt), Uncloned: []string{}, Archived: []string{}, Unread: []string{},
			},
		}
		vulns, alerted, shut := c.gather(openBy[group], closedBy[group])
		vulns = c.addKept(vulns, kept)
		c.card.RangeProblem = rangeProblem(vulns)
		c.key = c.newest.cardKey()
		c.cards = packageCards(openBy[group])

		for i := range set {
			if m := &set[i]; !alerted[m.key] {
				c.check(m, vulns, shut[m.key])
			}
		}

		c.rows = c.byCard(c.rows)
		out[group] = c
	}

	return out
}

// pkgCard is a package card an advisory's open alerts are on: its key, and the package
// its alerts name.
type pkgCard struct {
	key, pkg string
}

// packageCards are the package cards alerts, an advisory's open ones, are on, each once, by
// key.
func packageCards(alerts []shownAlert) []pkgCard {
	var out []pkgCard

	for _, a := range alerts {
		key := a.cardKey()
		if !slices.ContainsFunc(out, func(c pkgCard) bool { return c.key == key }) {
			out = append(out, pkgCard{key: key, pkg: alertPackage(a.row.group, a.row.fields)})
		}
	}

	slices.SortFunc(out, func(a, b pkgCard) int { return strings.Compare(a.key, b.key) })

	return out
}

// cardOf is the key of the package card the requirement of module joins: the card of c's
// advisory whose package module provides (the module itself, or a package in it), so the
// clones of an advisory of two modules each join the card of the module they require; else,
// for a module none of its alerts names, the card of its newest open alert.
func (c *cardRadius) cardOf(module string) string {
	for _, card := range c.cards {
		if provides(module, card.pkg) || samePackage(ecosystemGo, module, card.pkg) {
			return card.key
		}
	}

	return c.key
}

// byCard is rows, each split by the card each of its go.mod requirements joins (cardOf): a
// row for each card, holding its requirements alone, in the order they were.
func (c *cardRadius) byCard(rows []radiusRow) []radiusRow {
	out := make([]radiusRow, 0, len(rows))

	for _, r := range rows {
		start := len(out)

		for _, hit := range r.hits {
			card := c.cardOf(hit.Module)
			i := slices.IndexFunc(out[start:], func(o radiusRow) bool { return o.card == card })

			if i < 0 {
				split := r
				split.card, split.hits = card, nil
				out = append(out, split)
				i = len(out) - 1 - start
			}

			out[start+i].hits = append(out[start+i].hits, hit)
		}
	}

	return out
}

// byAdvisory are the Dependabot alerts among alerts, by their advisory, each advisory's in
// the order of alerts.
func byAdvisory(alerts []shownAlert) map[string][]shownAlert {
	out := map[string][]shownAlert{}

	for _, a := range alerts {
		if a.kind == KindDependabot {
			out[a.row.group] = append(out[a.row.group], a)
		}
	}

	return out
}

// goGroups are the advisories of the Go alerts among open, each once, in order.
func goGroups(open []shownAlert) []string {
	var out []string

	seen := map[string]bool{}

	for _, a := range open {
		if isGoAdvisory(a) && !seen[a.row.group] {
			seen[a.row.group] = true
			out = append(out, a.row.group)
		}
	}

	slices.Sort(out)

	return out
}

// radiusMember is a repository the sweep reads as every Go advisory's card checks it: its
// key, its name as a card names it (owner/name), its place among them (index, in the order
// of their keys), its clones as read, its Dependabot row, and why it is left out before its
// clones are read (out), each worked out once for every card.
type radiusMember struct {
	member

	key, display string
	index        int
	clones       []GoClone
	cp           capRow
	out          leftOutAs
}

// leftOutAs is why a repository is left out of every card's radius before its clones are
// read, in the order leftOut tells it: not at all, archived, cloned but its clone not read,
// or not cloned.
type leftOutAs int

// The reasons a repository is left out.
const (
	leftIn leftOutAs = iota
	leftArchived
	leftUnread
	leftUncloned
)

// membersOf is the repositories the sweep reads, by caps' Dependabot rows, in order of
// their keys, each with its clones in read.
func membersOf(caps map[capKey]capRow, read *GoClones) []radiusMember {
	clones := map[string][]GoClone{}
	for _, c := range read.Clones {
		clones[c.Repo.Key()] = append(clones[c.Repo.Key()], c)
	}

	var out []radiusMember

	for k, c := range caps {
		if k.list != ListDependabot {
			continue
		}

		m := radiusMember{
			name: c.repo, cloned: c.cloned, key: k.repo, display: c.repo.String(), clones: clones[k.repo], cp: c,
		}

		switch {
		case c.archived:
			m.out = leftArchived
		case len(m.clones) == 0 && m.cloned:
			m.out = leftUnread
		case len(m.clones) == 0:
			m.out = leftUncloned
		}

		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b radiusMember) int { return strings.Compare(a.key, b.key) })

	for i := range out {
		out[i].index = i
	}

	return out
}

// gather reads c's advisory from open and closed, its alerts open and closed: its newest
// open alert and worst severity, every Go package and range its alerts name, the
// repositories with an alert of it open, and those with one closed, by key.
func (c *cardRadius) gather(open, closed []shownAlert) (vulns []vulnerable, alerted, shut map[string]bool) {
	alerted, shut = map[string]bool{}, map[string]bool{}
	c.severity = SeverityLow

	for _, a := range open {
		alerted[a.repoKey()] = true
		c.weigh(a)
		vulns = addVulnerable(vulns, a.row.fields)
	}

	for _, a := range closed {
		shut[a.repoKey()] = true
		vulns = addVulnerable(vulns, a.row.fields)
	}

	return vulns, alerted, shut
}

// weigh takes a, an open alert of c's advisory, for c's newest if it is newer, and its
// severity for c's if it is worse.
func (c *cardRadius) weigh(a shownAlert) {
	if c.newest.row.group == "" || a.newestAt().After(c.newest.newestAt()) {
		c.newest = a
	}

	if a.row.severity.rank() < c.severity.rank() {
		c.severity = a.row.severity
	}
}

// addKept adds to vulns every range of c's advisory GitHub listed, as kept, and reports on
// c's card when that list isn't known whole: never read, unknown to GitHub, or longer than
// was read.
func (c *cardRadius) addKept(vulns []vulnerable, kept map[string]advisory) []vulnerable {
	a, ok := kept[c.group]
	c.card.RangesPartial = !ok || !a.found || a.truncated

	for _, r := range a.ranges {
		vulns = addRange(vulns, r.Package, r.VulnerableRange, r.PatchedVersion)
	}

	return vulns
}

// addVulnerable adds the Go package and range f names to vulns, once each.
func addVulnerable(vulns []vulnerable, f fields) []vulnerable {
	if !strings.EqualFold(f.Ecosystem, ecosystemGo) {
		return vulns
	}

	return addRange(vulns, f.Package, f.VulnerableRange, f.PatchedVersion)
}

// addRange adds pkg's range rng, first fixed in patched, to vulns, once each.
func addRange(vulns []vulnerable, pkg, rng, patched string) []vulnerable {
	if pkg == "" || slices.ContainsFunc(vulns, func(v vulnerable) bool { return v.pkg == pkg && v.rng == rng }) {
		return vulns
	}

	parsed, ok := semver.ParseRange(rng)

	return append(vulns, vulnerable{pkg: pkg, rng: rng, parsed: parsed, ok: ok, patched: patched})
}

// rangeProblem is the first of vulns' ranges that can't be read, "" when each could.
func rangeProblem(vulns []vulnerable) string {
	for _, v := range vulns {
		if !v.ok {
			return cmp.Or(v.rng, "(none)")
		}
	}

	return ""
}

// check checks m, a repository the sweep reads with no alert of c's advisory open, its
// Dependabot row cp, through its clones against vulns: left out when archived, or with no
// clone; a row, or none, when a go.mod of them requires a package at a version a range
// covers (hit); clean when each was read whole and none does, unread when one couldn't be
// told.
func (c *cardRadius) check(m *radiusMember, vulns []vulnerable, shut bool) {
	if c.leftOut(m) {
		return
	}

	hits, clone, unknown := clonesHits(m.clones, vulns)

	switch {
	case len(hits) == 0 && unknown:
		c.card.Unread = append(c.card.Unread, m.display)
		c.said.unread.add(m.index)
	case len(hits) == 0:
		c.card.Checked++
		c.said.checked.add(m.index)

		if c.keepClean && !c.card.RangesPartial {
			c.clean[m.key] = true
		}
	case !shut && !alertsReadWhole(m.cp):
		c.card.Unread = append(c.card.Unread, m.display) // no alert there says nothing
		c.said.unread.add(m.index)
	default:
		c.card.Checked++
		c.said.checked.add(m.index)
		c.hit(m, clone, sortedHits(hits), shut)
	}
}

// leftOut reports, and says on c's card, m, one repository, left out before its clones are
// read: archived, or with no clone (one cloned since the read, or off it, unread).
func (c *cardRadius) leftOut(m *radiusMember) bool {
	switch m.out {
	case leftArchived:
		c.card.Archived = append(c.card.Archived, m.display)
		c.said.archived.add(m.index)
	case leftUnread:
		c.card.Unread = append(c.card.Unread, m.display)
		c.said.unread.add(m.index)
	case leftUncloned:
		c.card.Uncloned = append(c.card.Uncloned, m.display)
		c.said.uncloned.add(m.index)
	case leftIn:
		return false
	default:
		return false
	}

	return true
}

// hit adds the row of m, whose clone requires the package at a version the advisory covers
// (hits), as its Dependabot row has it: with an alert of it GitHub closed there (shut),
// fixed on GitHub when the clone is behind, and none when it is current, GitHub's decision
// standing; otherwise a row with no alert, as its alerts and its clone stand.
func (c *cardRadius) hit(m *radiusMember, clone GoClone, hits []BlastRequirement, shut bool) {
	current := clone.Commit != "" && clone.Commit == m.cp.defaultOID

	if shut && current {
		return
	}

	c.rows = append(c.rows, radiusRow{
		repo: m.name, member: m.index, behind: shut, tip: clone.Tip, current: current, alerts: m.cp.capability,
		hits: hits,
	})
}

// alertsReadWhole reports cp, a repository's Dependabot row, read whole as its last read
// stands: listed, neither cut short nor answered in part, or with the alerts off. Only
// there does no alert of an advisory say GitHub raised none.
func alertsReadWhole(cp capRow) bool {
	return cp.read == ReadListed && !cp.truncated && cp.problem == "" || cp.read == ReadDisabled
}

// clonesHits are the requirements of a package of vulns at a version its range covers in
// clones, one repository's, the clone the first is in, and whether any part of them
// couldn't be told (cloneHits).
func clonesHits(clones []GoClone, vulns []vulnerable) ([]BlastRequirement, GoClone, bool) {
	var (
		hits    []BlastRequirement
		first   GoClone
		unknown bool
	)

	for _, clone := range clones {
		found, untold := cloneHits(clone, vulns)
		unknown = unknown || untold

		if len(found) > 0 && len(hits) == 0 {
			first = clone
		}

		hits = append(hits, found...)
	}

	return hits, first, unknown
}

// cloneHits are clone's go.mod files that require a package of vulns at a version its
// range covers, but those in a folder Go ignores (goIgnored), and whether any part of it
// couldn't be told: the clone unread or read at HEAD, more go.mod files than the read
// takes, a go.mod unread, or a requirement of a package whose version, or whose range,
// can't be read.
func cloneHits(clone GoClone, vulns []vulnerable) ([]BlastRequirement, bool) {
	if clone.Problem != "" || clone.AtHead {
		return nil, true
	}

	var hits []BlastRequirement

	unknown := clone.Truncated

	for _, mod := range clone.Modules {
		if goIgnored(mod.Path) {
			continue
		}

		found, untold := moduleHits(mod, vulns)
		hits, unknown = append(hits, found...), unknown || untold
	}

	return hits, unknown
}

// goIgnored reports a go.mod at path, in its clone, in a folder the go command ignores: one
// named testdata or vendor, or whose name starts with _ or ., at any depth.
func goIgnored(path string) bool {
	dirs := strings.Split(path, "/")

	for _, dir := range dirs[:len(dirs)-1] {
		if dir == "testdata" || dir == "vendor" || strings.HasPrefix(dir, "_") || strings.HasPrefix(dir, ".") {
			return true
		}
	}

	return false
}

// moduleHits are the requirements of mod, one go.mod, of a package of vulns at a version
// its range covers, once each, and whether it couldn't be told: unread, or a requirement of
// a package whose version, or whose range, can't be read.
func moduleHits(mod GoModule, vulns []vulnerable) ([]BlastRequirement, bool) {
	if !mod.Read {
		return nil, true
	}

	var (
		hits    []BlastRequirement
		unknown bool
	)

	for _, v := range vulns {
		req, ok := providing(mod.Requires, v.pkg)
		if !ok {
			continue
		}

		version, readable := semver.Parse(req.Version)

		switch {
		case !readable || !v.ok:
			unknown = true
		case v.parsed.Contains(version) && !slices.ContainsFunc(hits, sameRequirement(mod.Path, req.Module)):
			hits = append(hits, BlastRequirement{
				ManifestPath: mod.Path, Module: req.Module, Version: req.Version, Indirect: req.Indirect,
				VulnerableRange: v.rng, PatchedVersion: v.patched,
			})
		}
	}

	return hits, unknown
}

// sameRequirement reports a hit on module in the go.mod at path.
func sameRequirement(path, module string) func(BlastRequirement) bool {
	return func(h BlastRequirement) bool { return h.ManifestPath == path && h.Module == module }
}

// providing is the requirement among requires whose module provides the package pkg, as
// the go command resolves one: the module itself, or, of those whose path starts pkg's at
// a path element (and not at a major version's, as golang.org/x/mod/v2 is a module of its
// own), the longest.
func providing(requires []GoRequirement, pkg string) (GoRequirement, bool) {
	var (
		best  GoRequirement
		found bool
	)

	for _, r := range requires {
		if provides(r.Module, pkg) && (!found || len(r.Module) > len(best.Module)) {
			best, found = r, true
		}
	}

	return best, found
}

// provides reports whether module provides the package pkg: pkg is module, or a package
// in it, never in another major version of it.
func provides(module, pkg string) bool {
	if module == pkg {
		return true
	}

	rest, ok := strings.CutPrefix(pkg, module+"/")
	if !ok || module == "" {
		return false
	}

	first, _, _ := strings.Cut(rest, "/")

	return !majorVersion(first)
}

// majorVersion reports a path element that names a module's major version, as v2 does.
func majorVersion(elem string) bool {
	digits, ok := strings.CutPrefix(elem, "v")

	return ok && digits != "" && !strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' })
}

// sortedHits is hits, the shallowest go.mod first, then by path.
func sortedHits(hits []BlastRequirement) []BlastRequirement {
	slices.SortStableFunc(hits, func(a, b BlastRequirement) int {
		return cmp.Or(
			cmp.Compare(strings.Count(a.ManifestPath, "/"), strings.Count(b.ManifestPath, "/")),
			strings.Compare(a.ManifestPath, b.ManifestPath),
		)
	})

	return hits
}

// radiusRowOf is the row of the advisory ghsa's blast radius on r, from radii, and whether
// it has one.
func radiusRowOf(radii map[string]cardRadius, ghsa string, r repo.Name) (cardRadius, radiusRow, bool) {
	c, ok := radii[ghsa]
	if !ok {
		return cardRadius{}, radiusRow{}, false
	}

	for _, row := range c.rows {
		if row.repo.Key() == r.Key() {
			return c, row, true
		}
	}

	return cardRadius{}, radiusRow{}, false
}

// radiusAlerts are the stand-in alerts of the rows of radii no alert of GitHub's is
// behind, for what relates to them: a fix's pull request, and one that bumps the package.
func radiusAlerts(radii map[string]cardRadius) []shownAlert {
	var out []shownAlert

	for _, key := range slices.Sorted(maps.Keys(radii)) {
		c := radii[key]

		for _, row := range c.rows {
			if !row.behind {
				out = append(out, row.alert(&c))
			}
		}
	}

	return out
}

// radiusPartsByRepo are the rows radii (the views of a card's advisories' blast radii) raise,
// by the key of their repository, each repository's in the order of radii, then of their
// rows.
func radiusPartsByRepo(radii []cardRadius) map[string][]unitRadius {
	out := map[string][]unitRadius{}

	for i := range radii {
		c := &radii[i]

		for _, row := range c.rows {
			k := row.repo.Key()
			out[k] = append(out[k], unitRadius{card: c.key, c: c, row: row})
		}
	}

	return out
}

// buildRadiusRow builds the row of parts, the rows the advisories of the card key's blast
// radii raise on one repository with no alert of the package, in the place at: those whose
// alert GitHub closed there, its clone behind, are left out while any other stands, and a
// row of only those says so and nothing else; any other's state is what is happening about
// its advisories there, each weighed on its own (a fix of one, a related pull request,
// weigh), then that it may already be fixed (RowMaybeFixed), then its card's own triage
// where that puts it, to do otherwise. Its Blast is blastOf's, its severity its worst
// advisory's.
func buildRadiusRow(key string, parts []unitRadius, at place, p placing) Row {
	if len(parts) > 1 && slices.ContainsFunc(parts, func(r unitRadius) bool { return !r.row.behind }) {
		parts = slices.DeleteFunc(slices.Clone(parts), func(r unitRadius) bool { return r.row.behind })
	}

	r := parts[0].row
	repoKey := r.repo.Key()
	shared := p.repoOf(r.repo, repoKey)
	row := Row{
		Owner: r.repo.Owner, Name: r.repo.Repo, RepoKey: repoKey, Cloned: true, Pinned: shared.pinned,
		Read: ReadUnread, Severity: SeverityLow, Alerts: []Alert{}, AdminOnly: shared.adminOnly,
		Sessions: []SessionContext{}, Pulls: []PullContext{},
		Dir: p.dirs[repoKey].Path, DisplayDir: p.dirs[repoKey].Display, Blast: blastOf(parts),
	}

	for _, part := range parts {
		if part.c.severity.rank() < row.Severity.rank() {
			row.Severity = part.c.severity
		}
	}

	if cp, ok := p.caps[capKey{repo: repoKey, list: ListDependabot}]; ok {
		row.Read, row.Problem, row.Truncated = cp.read, cp.problem, cp.truncated
	}

	if r.behind {
		stateRow(&row, []Context{{State: RowBehind}}, p.now)
		row.Units = p.behindUnits(at, repoKey, parts)

		return row
	}

	facts := p.facts
	if facts == nil {
		facts = noFacts(p.now)
	}

	w := p.weigh(KindDependabot, nil, parts)
	row.Units = p.rowUnits(at, repoKey, nil, parts, w)
	stateRow(&row, p.claimedLead(w.lead(cardTriageContexts(key, at, p)), repoKey, unitMembers{radii: parts}, row.Units), p.now)
	facts.setWork(&row, w.all, w.pulls)

	return row
}

// blastOf is the Blast of parts, one repository's rows the clones alone raise: named by the
// advisory whose fix is the furthest (furthest), so a fix launched by it bumps far enough
// for each; each advisory, worst first, then by GHSA ID; and each go.mod and module once,
// with the furthest fix any advisory needs there, the shallowest first.
func blastOf(parts []unitRadius) *Blast {
	parts = slices.Clone(parts)
	slices.SortStableFunc(parts, func(a, b unitRadius) int {
		return cmp.Or(cmp.Compare(a.c.severity.rank(), b.c.severity.rank()), strings.Compare(a.c.group, b.c.group))
	})

	lead := parts[0].row
	out := &Blast{
		Key: blastKey(lead.repo, parts[furthest(parts)].c.group), Advisories: make([]string, 0, len(parts)),
		Tip: lead.tip, Current: lead.current, Alerts: lead.alerts, Requires: make([]BlastRequirement, 0, len(lead.hits)),
	}

	for _, part := range parts {
		if !slices.Contains(out.Advisories, part.c.group) {
			out.Advisories = append(out.Advisories, part.c.group)
		}

		for _, hit := range part.row.hits {
			i := slices.IndexFunc(out.Requires, func(q BlastRequirement) bool {
				return q.ManifestPath == hit.ManifestPath && q.Module == hit.Module
			})

			switch {
			case i < 0:
				out.Requires = append(out.Requires, hit)
			case laterFix(hit.PatchedVersion, out.Requires[i].PatchedVersion):
				out.Requires[i] = hit
			}
		}
	}

	out.Requires = sortedHits(out.Requires)

	return out
}

// furthest is the place among parts of the one whose fix (its go.mod files' first patched
// version) is the highest by precedence, the first of those alike, so parts sorted worst
// first name the worst when none is further; 0 when none reads as a semantic version.
func furthest(parts []unitRadius) int {
	best, version := 0, ""

	for i, part := range parts {
		for _, hit := range part.row.hits {
			if laterFix(hit.PatchedVersion, version) {
				best, version = i, hit.PatchedVersion
			}
		}
	}

	return best
}

// laterFix reports whether patched, a first patched version, is past than, by precedence (a
// leading v aside), a version that reads as none never past one that does, and none past
// "".
func laterFix(patched, than string) bool {
	if _, ok := semver.Parse(strings.TrimPrefix(patched, "v")); !ok {
		return false
	}

	if than == "" {
		return true
	}

	c, ok := semver.Compare(strings.TrimPrefix(patched, "v"), strings.TrimPrefix(than, "v"))

	return !ok || c > 0
}

// cardTriageContexts is the triage of the card key in the place at, for a row with no alert
// of its own: snoozed with the card's own snooze, or dismissed.
func cardTriageContexts(key string, at place, p placing) []Context {
	switch at {
	case placeSnoozed:
		until := ""
		if t, ok := activeTriage(p.triage, TargetCard, key, p.now); ok && t.snoozedUntil != nil {
			until = formatTime(t.snoozedUntil)
		}

		return []Context{{State: RowSnoozed, SnoozedUntil: until}}
	case placeDismissed:
		return []Context{{State: RowDismissed}}
	case placeOpen:
		return nil
	default:
		return nil
	}
}

// radiiByCard are radii by the key of each package card they join, each card's in the order
// of their advisories: a view of each advisory's radius for each card its alerts are on (its
// newest's, with none), keyed by that card (cardRadius.key), with its rows that join it
// alone, and what it says of the clones checked.
func radiiByCard(radii map[string]cardRadius) map[string][]cardRadius {
	out := map[string][]cardRadius{}

	for _, group := range slices.Sorted(maps.Keys(radii)) {
		c := radii[group]
		keys := c.cardKeys()

		for _, key := range keys {
			view := c
			view.key = key

			if len(keys) > 1 {
				view.rows = slices.DeleteFunc(slices.Clone(c.rows), func(r radiusRow) bool { return cmp.Or(r.card, c.key) != key })
			}

			out[key] = append(out[key], view)
		}
	}

	return out
}

// cardKeys are the keys of the package cards c's alerts are on, its newest's with none.
func (c *cardRadius) cardKeys() []string {
	if len(c.cards) == 0 {
		return []string{c.key}
	}

	keys := make([]string, 0, len(c.cards))
	for _, card := range c.cards {
		keys = append(keys, card.key)
	}

	return keys
}

// radiusPlaces are the places the rows of each advisory's blast radius join each card in, by
// radiusAt, among the places byPlace, each place's alerts by card, holds the advisory's own
// alerts on it in (radiusPlace): so the clone rows of an advisory whose alerts were showing
// show, and those of one whose alerts the card's triage holds are held with them.
func radiusPlaces(byPlace [3]map[string][]shownAlert, p placing) map[string]place {
	out := map[string]place{}

	for key, radii := range p.radiusCards {
		for _, c := range radii {
			in := [3]bool{}
			for i := range byPlace {
				in[i] = slices.ContainsFunc(byPlace[i][key], func(a shownAlert) bool { return a.row.group == c.group })
			}

			if at, ok := radiusPlace(key, in, p); ok {
				out[radiusAt(key, c.group)] = at
			}
		}
	}

	return out
}

// radiusAt is the key the place of the advisory ghsa's clone rows on the card key is kept by.
func radiusAt(key, ghsa string) string {
	return key + "\x00" + ghsa
}

// radiusPlace is the place the rows of an advisory's blast radius join the card key in,
// among the places the advisory's alerts on it are in (in): the card's own triage's, while
// that place holds them, else the open list, else the first place that holds them.
func radiusPlace(key string, in [3]bool, p placing) (place, bool) {
	if t, ok := activeTriage(p.triage, TargetCard, key, p.now); ok && in[t.place()] {
		return t.place(), true
	}

	for i, holds := range in {
		if holds {
			return place(i), true
		}
	}

	return placeOpen, false
}

// advisoriesStored reads keys, every stored alert's, and alerts, the open ones of the
// repositories the sweep reads: which repositories have an alert of each advisory stored
// (stored, by repository key and advisory), which advisories any alert stored names
// (known), and which are open (open).
func advisoriesStored(keys []queries.ListAlertKeysRow, alerts []shownAlert) (stored, known, open map[string]bool) {
	stored, known, open = map[string]bool{}, map[string]bool{}, map[string]bool{}

	for _, k := range keys {
		if Kind(k.Kind) == KindDependabot {
			stored[repoOf(k.RepoOwner, k.RepoName).Key()+"\x00"+k.GroupKey] = true
			known[k.GroupKey] = true
		}
	}

	for _, a := range alerts {
		if a.kind == KindDependabot {
			open[a.row.group] = true
		}
	}

	return stored, known, open
}

// cardBlastOf is c's part of its card: every list never nil.
func cardBlastOf(c cardRadius) *CardBlast {
	out := c.card
	out.Uncloned, out.Archived, out.Unread = nonNil(out.Uncloned), nonNil(out.Archived), nonNil(out.Unread)

	return &out
}

// mergedBlast is what radii, the blast radii of a package card's advisories, say of the
// clones checked, as one: c's own for one; for several, every repository checked counted
// once, each left out named once, in the order of their keys, the first range that can't be
// read, and whether any's ranges are known only in part; nil for none.
func mergedBlast(radii []cardRadius) *CardBlast {
	switch len(radii) {
	case 0:
		return nil
	case 1:
		return cardBlastOf(radii[0])
	}

	out := &CardBlast{ReadAt: radii[0].card.ReadAt}
	said := radii[0].said

	for _, c := range radii {
		if c.said.names != nil {
			said = said.joined(c.said)
		}

		out.RangeProblem = cmp.Or(out.RangeProblem, c.card.RangeProblem)
		out.RangesPartial = out.RangesPartial || c.card.RangesPartial
	}

	// A repository one advisory's check read and another's couldn't tell is unread: no
	// clone is taken for checked while any part of it couldn't be told.
	out.Checked = said.checked.without(said.unread).count()
	out.Uncloned, out.Archived, out.Unread = said.uncloned.of(said.names), said.archived.of(said.names),
		said.unread.of(said.names)

	return out
}

// withoutReposSetAside is radii without the rows of the repositories set aside whole, by
// p's triage: a repository the user dismissed or snoozed raises nothing its clones alone
// say, in Open or anywhere else, while its own alerts are where its triage puts them.
func (p placing) withoutReposSetAside(radii map[string]cardRadius) map[string]cardRadius {
	out := make(map[string]cardRadius, len(radii))

	for key, c := range radii {
		c.rows = slices.DeleteFunc(slices.Clone(c.rows), func(r radiusRow) bool {
			_, aside := p.repoTriage(r.repo.Key())

			return aside
		})
		out[key] = c
	}

	return out
}

// resolveRadiusFixes resolves, at now, the fixes launched for rows the clones alone raised
// (a Dependabot fix whose repository has no alert of its advisory stored, and a batch that
// claims such rows alone) once nothing is left of them to follow: no alert of their
// advisory is open on a repository the sweep reads (alerts), or read, the clones' Go
// requirements, finds their repository's clones, each read whole, requiring the package at
// no version the advisory covers. No banner tells it.
func (s *Service) resolveRadiusFixes(ctx context.Context, alerts []shownAlert, read *GoClones, now time.Time) error {
	fixes, err := unresolvedFixes(ctx, s.q)
	if err != nil {
		return err
	}

	keys, err := s.q.ListAlertKeys(ctx)
	if err != nil {
		return fmt.Errorf("read the alerts' keys: %w", err)
	}

	radii, err := s.radiusOf(ctx, read, alerts)
	if err != nil {
		return err
	}

	done := radiusFixesDone(fixes, keys, alerts, radii)
	if len(done) == 0 {
		return nil
	}

	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		for _, id := range done {
			if _, err := q.ResolveFix(ctx, queries.ResolveFixParams{ClosedAt: &now, ID: id}); err != nil {
				return fmt.Errorf("resolve a fix of a clone's requirement: %w", err)
			}
		}

		return nil
	})
}

// radiusFixesDone are the ids of the fixes among fixes, not resolved, launched for rows the
// clones alone raised, with nothing left to follow: their repository has no alert of their
// advisory stored (keys), and that advisory is done with there (radiusDone); and of the
// batches claiming such rows alone (cloneBatchDone). A fix whose advisory no alert stored
// names, as one only a read GitHub answered in part knows of, waits.
func radiusFixesDone(
	fixes []fixRow, keys []queries.ListAlertKeysRow, alerts []shownAlert, radii map[string]cardRadius,
) []int64 {
	stored, known, open := advisoriesStored(keys, alerts)
	done := func(ghsa, repoKey string) bool { return radiusDone(ghsa, repoKey, known, open, radii) }

	var out []int64

	for _, fix := range fixes {
		switch {
		case fix.batch:
			if cloneBatchDone(fix, done) {
				out = append(out, fix.id)
			}
		case fix.kind != KindDependabot || stored[fix.key()+"\x00"+fix.group]:
		case done(fix.group, fix.key()):
			out = append(out, fix.id)
		}
	}

	return out
}

// radiusDone reports that nothing is left to follow of the advisory ghsa's row the clones
// alone raise on the repository keyed repoKey: the advisory's alerts, stored on other
// repositories (known), are open on none the sweep reads (open), or the repository's clones,
// read whole, are clean of it (radii).
func radiusDone(ghsa, repoKey string, known, open map[string]bool, radii map[string]cardRadius) bool {
	c, followed := radii[ghsa]

	return known[ghsa] && !open[ghsa] || followed && c.clean[repoKey]
}

// cloneBatchDone reports that fix, a batch, claims rows the clones alone raise and no alert,
// unreleased, and that each of those rows is done with (done, by its advisory and the
// batch's repository): no read of GitHub's alerts resolves such a batch, its rows having no
// alert to close. A batch claiming an alert is the reads' to resolve (batchDone).
func cloneBatchDone(fix fixRow, done func(ghsa, repoKey string) bool) bool {
	rows := 0

	for _, claim := range fix.claims.list {
		switch {
		case claim.released:
		case claim.number > 0:
			return false
		case !done(claim.advisory, fix.key()):
			return false
		default:
			rows++
		}
	}

	return rows > 0
}
