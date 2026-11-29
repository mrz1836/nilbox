package secalerts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/semver"
	"github.com/mrz1836/nilbox/internal/store"
)

// The blast radius of a Go advisory: which of the user's clones without an alert of it
// require its module at a version it covers, from the clones alone, asking GitHub nothing.
// A sweep that finds a Go advisory open reads the clones' Go requirements (Manifests: the
// Deps page's own read of the clones, at origin's default branch, which runs local git
// alone and no git at all while that read is under five minutes old) and keeps the read in
// memory, never stored; each view works the rows out from it, running nothing:
//
//   - a clone in the repository set with no alert of the advisory whose go.mod requires
//     the package at a version its range covers gets a row "No alert, but the clone
//     requires 0.30.0" (alerts off there, or GitHub not raising it yet), to do and ticked
//     like any other, which a fix launches on by the row's own key (Blast.Key);
//   - one whose alert of it GitHub closed, its clone still requiring such a version, says
//     "Fixed on GitHub · your clone is behind" (RowBehind), and never asks;
//   - a repository with no clone, a clone that couldn't be read, and a requirement whose
//     version or range can't be read are left out, never guessed, and the card says so
//     (Card.Blast).
//
// Only Go's modules (GitHub's GO ecosystem) are read.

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
// origin/<default>), why it couldn't be read ("" when it could), and its go.mod files.
type GoClone struct {
	Repo    repo.Name
	Tip     string
	AtHead  bool
	Problem string
	Modules []GoModule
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

// Blast is what a row the clones alone raised says, on a Go advisory's card, of a
// repository with no open alert of it: its key, which a fix's launch names it by in place
// of an alert's (dependabot:owner/name@GHSA-...), what was read of its clone (as in
// "origin/main"), and each go.mod there that requires the package at a version the
// advisory covers, the shallowest first.
type Blast struct {
	Key      string             `json:"key"`
	Tip      string             `json:"tip"`
	Requires []BlastRequirement `json:"requires"`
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
// read; how many repositories without an alert of it were checked; the repositories with
// no clone, which are left out, and those whose clone couldn't be read or told (read at
// HEAD, a go.mod that couldn't be read, a requirement of the package whose version the
// go.mod alone can't tell, or a range that can't be read), each as owner/name; and the
// first of the advisory's ranges that can't be read, "" when each could, which no clone
// is checked against.
type CardBlast struct {
	ReadAt       string   `json:"readAt"`
	Checked      int      `json:"checked"`
	Uncloned     []string `json:"uncloned"`
	Unread       []string `json:"unread"`
	RangeProblem string   `json:"rangeProblem"`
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

// cardRadius is the blast radius of one Go advisory's card: its rows, what the card says,
// the repositories checked and found clean (clean, by key), the card's worst severity, and
// its newest open alert, whose advisory a row's synthetic alert carries.
type cardRadius struct {
	group    string
	rows     []radiusRow
	card     CardBlast
	clean    map[string]bool
	severity Severity
	newest   shownAlert
}

// radiusRow is one repository on a Go advisory's card the clones alone raised: its
// repository, whether GitHub closed its alert of the advisory (behind), what was read of
// its clone, and each go.mod that requires the package at a version the advisory covers.
type radiusRow struct {
	repo   repo.Name
	behind bool
	tip    string
	hits   []BlastRequirement
}

// alert is the row's stand-in alert, as the rows' context reads one: its repository, the
// advisory's group, and the advisory's fields with the package, range, manifest, and
// version of its first go.mod, numbered 0, since GitHub raised none.
func (r radiusRow) alert(c cardRadius) shownAlert {
	f := c.newest.row.fields
	first := r.hits[0]
	f.Package, f.VulnerableRange, f.PatchedVersion = first.Module, first.VulnerableRange, first.PatchedVersion
	f.ManifestPath, f.Requirements, f.Scope = first.ManifestPath, "= "+strings.TrimPrefix(first.Version, "v"), ScopeUnknown

	return shownAlert{
		repo: r.repo, kind: KindDependabot, firstSeenAt: c.newest.firstSeenAt, lastSeenAt: c.newest.lastSeenAt,
		row: alertRow{severity: c.severity, group: c.group, fields: f, url: f.AdvisoryURL},
	}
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

// keepRadius keeps read as the clones' Go requirements the rows read, nil for none.
func (s *Service) keepRadius(read *GoClones) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.radius = read
}

// keptRadius is the clones' Go requirements the last sweep read, nil for none.
func (s *Service) keptRadius() *GoClones {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.radius
}

// readRadius reads the clones' Go requirements once a Go advisory is open on a repository
// the sweep reads, keeping the read in memory for the rows, and resolves the fixes of rows
// the clones alone raised that it shows done; with none open, it reads nothing, and keeps
// none, resolving those fixes whose advisory is open nowhere. A read that fails is logged,
// and the last read stands.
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
// closed there and what the sweep knows of the repositories: none without a read, or with
// no Go advisory open. It asks GitHub nothing, and runs nothing.
func (s *Service) radiusOf(ctx context.Context, read *GoClones, open []shownAlert) (map[string]cardRadius, error) {
	if read == nil || !slices.ContainsFunc(open, isGoAdvisory) {
		return map[string]cardRadius{}, nil
	}

	caps, err := s.listCaps(ctx)
	if err != nil {
		return nil, err
	}

	closed, err := s.closedSince(ctx, time.Time{}, true)
	if err != nil {
		return nil, err
	}

	shut := make([]shownAlert, 0, len(closed))
	for _, a := range closed {
		shut = append(shut, a.shownAlert)
	}

	return radius(read, open, shut, caps), nil
}

// radius works out the blast radius of each Go advisory card among open from read, by card
// key: for each repository the sweep reads (caps' Dependabot rows) with no open alert of
// the advisory, its clones' go.mod files, checked against every package and range the
// advisory's alerts, open or closed, name.
func radius(read *GoClones, open, closed []shownAlert, caps map[capKey]capRow) map[string]cardRadius {
	clones := map[string][]GoClone{}
	for _, c := range read.Clones {
		clones[c.Repo.Key()] = append(clones[c.Repo.Key()], c)
	}

	set := setOf(caps)
	out := map[string]cardRadius{}

	for _, group := range goGroups(open) {
		c := cardRadius{
			group: group, clean: map[string]bool{},
			card: CardBlast{ReadAt: clock.Format(read.ReadAt), Uncloned: []string{}, Unread: []string{}},
		}
		vulns, alerted, shut := c.gather(open, closed)
		c.card.RangeProblem = rangeProblem(vulns)

		for _, m := range set {
			if alerted[m.name.Key()] {
				continue
			}

			c.check(m, clones[m.name.Key()], vulns, shut[m.name.Key()])
		}

		out[cardKey(KindDependabot, group, repo.Name{}, 0)] = c
	}

	return out
}

// goGroups are the advisories of the Go alerts among open, each once, in order.
func goGroups(open []shownAlert) []string {
	var out []string

	for _, a := range open {
		if isGoAdvisory(a) && !slices.Contains(out, a.row.group) {
			out = append(out, a.row.group)
		}
	}

	slices.Sort(out)

	return out
}

// setOf is the repositories the sweep reads, by caps' Dependabot rows, each with whether
// it is cloned, in order of their keys.
func setOf(caps map[capKey]capRow) []member {
	var out []member

	for k, c := range caps {
		if k.list == ListDependabot {
			out = append(out, member{name: c.repo, cloned: c.cloned})
		}
	}

	slices.SortFunc(out, func(a, b member) int { return strings.Compare(a.name.Key(), b.name.Key()) })

	return out
}

// gather reads c's advisory from open and closed: its newest open alert and worst severity,
// every Go package and range its alerts name, the repositories with an alert of it open,
// and those with one closed, by key.
func (c *cardRadius) gather(open, closed []shownAlert) (vulns []vulnerable, alerted, shut map[string]bool) {
	alerted, shut = map[string]bool{}, map[string]bool{}
	c.severity = SeverityLow

	for _, a := range c.of(open) {
		alerted[a.repo.Key()] = true
		c.weigh(a)
		vulns = addVulnerable(vulns, a.row.fields)
	}

	for _, a := range c.of(closed) {
		shut[a.repo.Key()] = true
		vulns = addVulnerable(vulns, a.row.fields)
	}

	return vulns, alerted, shut
}

// of are the Dependabot alerts of c's advisory among alerts.
func (c *cardRadius) of(alerts []shownAlert) []shownAlert {
	return slices.DeleteFunc(slices.Clone(alerts), func(a shownAlert) bool {
		return a.kind != KindDependabot || a.row.group != c.group
	})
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

// addVulnerable adds the Go package and range f names to vulns, once each.
func addVulnerable(vulns []vulnerable, f fields) []vulnerable {
	if !strings.EqualFold(f.Ecosystem, ecosystemGo) || f.Package == "" {
		return vulns
	}

	if slices.ContainsFunc(vulns, func(v vulnerable) bool { return v.pkg == f.Package && v.rng == f.VulnerableRange }) {
		return vulns
	}

	parsed, ok := semver.ParseRange(f.VulnerableRange)

	return append(vulns, vulnerable{pkg: f.Package, rng: f.VulnerableRange, parsed: parsed, ok: ok, patched: f.PatchedVersion})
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

// check checks m, a repository the sweep reads with no alert of c's advisory open, through
// its clones against vulns: a row when a go.mod of them requires a package at a version a
// range covers (behind when GitHub closed its alert of it, shut); clean when each was read
// whole and none does; unread when one couldn't be told; uncloned with none.
func (c *cardRadius) check(m member, clones []GoClone, vulns []vulnerable, shut bool) {
	name := m.name.String()

	if len(clones) == 0 {
		if m.cloned {
			c.card.Unread = append(c.card.Unread, name) // cloned since the read, or off it
		} else {
			c.card.Uncloned = append(c.card.Uncloned, name)
		}

		return
	}

	var (
		hits    []BlastRequirement
		unknown bool
		tip     string
	)

	for _, clone := range clones {
		found, untold := cloneHits(clone, vulns)
		unknown = unknown || untold

		if len(found) > 0 && tip == "" {
			tip = clone.Tip
		}

		hits = append(hits, found...)
	}

	switch {
	case len(hits) > 0:
		c.card.Checked++
		c.rows = append(c.rows, radiusRow{repo: m.name, behind: shut, tip: tip, hits: sortedHits(hits)})
	case unknown:
		c.card.Unread = append(c.card.Unread, name)
	default:
		c.card.Checked++
		c.clean[m.name.Key()] = true
	}
}

// cloneHits are clone's go.mod files that require a package of vulns at a version its
// range covers, and whether any part of it couldn't be told: the clone unread or read at
// HEAD, a go.mod unread, or a requirement of a package whose version, or whose range,
// can't be read.
func cloneHits(clone GoClone, vulns []vulnerable) ([]BlastRequirement, bool) {
	if clone.Problem != "" || clone.AtHead {
		return nil, true
	}

	var (
		hits    []BlastRequirement
		unknown bool
	)

	for _, mod := range clone.Modules {
		found, untold := moduleHits(mod, vulns)
		hits, unknown = append(hits, found...), unknown || untold
	}

	return hits, unknown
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

// radiusRowOf is the row of the card key's blast radius on r, from radii, and whether it
// has one.
func radiusRowOf(radii map[string]cardRadius, key string, r repo.Name) (cardRadius, radiusRow, bool) {
	c, ok := radii[key]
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
				out = append(out, row.alert(c))
			}
		}
	}

	return out
}

// buildRadiusRow builds the row r of the card key's blast radius c, in the place at: a
// repository behind says so and nothing else; any other's state is what is happening about
// the advisory there (a fix of it, a related pull request), and its card's own triage where
// that puts it, to do otherwise.
func buildRadiusRow(key string, c cardRadius, r radiusRow, at place, p placing) Row {
	row := Row{
		Owner: r.repo.Owner, Name: r.repo.Repo, Cloned: true, Pinned: p.rules.IsPinned(r.repo), Read: ReadUnread,
		Severity: c.severity, Alerts: []Alert{}, AdminOnly: p.adminOnlyOf(r.repo),
		Blast: &Blast{Key: blastKey(r.repo, c.group), Tip: r.tip, Requires: slices.Clone(r.hits)},
	}

	if cp, ok := p.caps[capKey{repo: r.repo.Key(), list: ListDependabot}]; ok {
		row.Read, row.Problem = cp.read, cp.problem
	}

	if r.behind {
		stateRow(&row, []Context{{State: RowBehind}}, p.now)

		return row
	}

	facts := p.facts
	if facts == nil {
		facts = noFacts(p.now)
	}

	alerts := []shownAlert{r.alert(c)}
	pulls := facts.relatedPulls(alerts)
	stateRow(&row, append(facts.workContexts(alerts, pulls), cardTriageContexts(key, at, p)...), p.now)

	for _, pull := range pulls {
		facts.relate(r.repo, pull, key)
	}

	return row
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

// radiusPlaces are the places the rows of each card's blast radius join it in, by card
// key, among the places byPlace, each place's alerts by card, holds it in (radiusPlace).
func radiusPlaces(byPlace [3]map[string][]shownAlert, p placing) map[string]place {
	out := map[string]place{}

	for key := range p.radii {
		in := [3]bool{}
		for i := range byPlace {
			_, in[i] = byPlace[i][key]
		}

		if at, ok := radiusPlace(key, in, p); ok {
			out[key] = at
		}
	}

	return out
}

// radiusPlace is the place the rows of the card key's blast radius join it in, among the
// places its alerts put it in (in): its own triage's, while that place holds it, else the
// open list, else the first place that holds it.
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
	out.Uncloned, out.Unread = nonNil(out.Uncloned), nonNil(out.Unread)

	return &out
}

// resolveRadiusFixes resolves, at now, the fixes launched for rows the clones alone raised
// (a Dependabot fix whose repository has no alert of its advisory stored) once nothing is
// left of them to follow: no alert of their advisory is open on a repository the sweep reads
// (alerts), or read, the clones' Go requirements, finds their repository's clones, each
// read whole, requiring the package at no version the advisory covers. No banner tells it.
func (s *Service) resolveRadiusFixes(ctx context.Context, alerts []shownAlert, read *GoClones, now time.Time) error {
	fixes, err := s.q.ListUnresolvedFixes(ctx)
	if err != nil {
		return fmt.Errorf("read the fixes launched: %w", err)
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
// advisory stored (keys), and either their advisory's alerts, stored on other repositories,
// are open on none the sweep reads (alerts), or their repository's clones are clean of it
// (radii). A fix whose advisory no alert stored names, as one only a read GitHub answered
// in part knows of, waits.
func radiusFixesDone(
	fixes []queries.SecurityFix, keys []queries.ListAlertKeysRow, alerts []shownAlert, radii map[string]cardRadius,
) []int64 {
	stored, known, open := advisoriesStored(keys, alerts)

	var out []int64

	for _, f := range fixes {
		fix := decodeFix(f)
		if fix.kind != KindDependabot || stored[fix.repo.Key()+"\x00"+fix.group] {
			continue
		}

		c, followed := radii[cardKey(KindDependabot, fix.group, repo.Name{}, 0)]
		if known[fix.group] && !open[fix.group] || followed && c.clean[fix.repo.Key()] {
			out = append(out, fix.id)
		}
	}

	return out
}
