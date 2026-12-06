package secalerts

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/semver"
)

// Fix units are the changes that clear a repository's alerts, each change once: every
// Dependabot alert of one package in one manifest is cleared by one bump, every code
// scanning alert of one rule by one change to the code, a leaked secret is revoked and
// fixed alone, and a row the clones alone raise (the blast radius) is a bump of its own.
// A unit is keyed within its repository by what it changes, never by an alert's number,
// so it keeps its key from one sweep to the next while its alerts come and go.

// Unit is one change that clears alerts on one repository: a Dependabot bump of a package
// in a manifest, a code scanning rule at every place it points, one leaked secret, or a
// bump the clones alone raise. The fields of the other kinds are empty.
type Unit struct {
	// Key names the unit within its repository, the same from one sweep to the next:
	// dependabot:<ecosystem>:<package>:<manifest>, code-scanning:<tool>:<rule>,
	// secret:<number>, or, for a row the clones alone raise, clones:<GHSA ID>.
	Key  string `json:"key"`
	Kind Kind   `json:"kind"`

	// Owner and Name are its repository, and RepoKey the repository's key (repo.Name.Key).
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	// Label is what it changes, as its line names it: the package, the rule's ID (its name
	// when it has none), or the secret's type as GitHub names it.
	Label string `json:"label"`

	// A Dependabot unit's, and a row's the clones alone raise: the package's ecosystem and
	// name as GitHub writes them (GO, golang.org/x/net), the manifest that requires it
	// (web/package.json), what that manifest requires, as people read it
	// (RequirementWords), and whether the package is needed only to develop
	// (ScopeDevelopment, each of its alerts on a development dependency), to run
	// (ScopeRuntime, any of them), or neither is known.
	Ecosystem string `json:"ecosystem"`
	Package   string `json:"package"`
	Manifest  string `json:"manifest"`
	Requires  string `json:"requires"`
	Scope     Scope  `json:"scope"`

	// What the bump moves the package to (patchTo), from each advisory's first patched
	// version: To, the highest of them, when each reads as a semantic version
	// (internal/semver, a leading v aside); else AtLeast, each of them once, as written,
	// those that read first, lowest first, which the bump must reach, To then ""; NoFix
	// when none of its advisories has a patched version, so no bump clears it yet. Unpatched
	// is how many of its alerts' advisories have no patched version yet: a bump to To
	// leaves those open. AtLeast is never nil.
	To        string   `json:"to"`
	AtLeast   []string `json:"atLeast"`
	NoFix     bool     `json:"noFix"`
	Unpatched int      `json:"unpatched"`

	// A code scanning unit's tool and rule (its ID, else its name), the rule's own name,
	// how many places its alerts point at (each alert's newest instance), and the files
	// those are in, A to Z, never nil.
	Tool     string   `json:"tool"`
	Rule     string   `json:"rule"`
	RuleName string   `json:"ruleName"`
	Places   int      `json:"places"`
	Files    []string `json:"files"`

	// A secret's type, as GitHub names it, and where GitHub first found it, nil for
	// nowhere in a file.
	SecretType     string    `json:"secretType"`
	SecretTypeName string    `json:"secretTypeName"`
	Where          *Location `json:"where"`

	// Blast is a row the clones alone raise, on a Go advisory's card: its key, which a fix
	// names it by, and each go.mod that requires the package; nil for a unit of GitHub's
	// alerts. Such a unit clears no alert of GitHub's, so it counts as a fix, never as an
	// alert.
	Blast *Blast `json:"blast"`

	// Alerts are the alerts it clears, worst first, then by number, never nil: none for a
	// row the clones alone raise.
	Alerts []UnitAlert `json:"alerts"`

	// Counts are its alerts by severity, and Severity the worst of them: for a row the
	// clones alone raise, which has none, its card's.
	Counts   SeverityCounts `json:"counts"`
	Severity Severity       `json:"severity"`

	// OldestAt is when its oldest alert was raised (GitHub's time, else when the app first
	// saw it), as RFC 3339, "" for a row the clones alone raise.
	OldestAt string `json:"oldestAt"`

	// State is what is already happening about it, worked out as a card's row is (rows.go)
	// from its alerts alone, or from the row the clones raised, and Context what sets it:
	// RowToDo when nothing is (a Context of that state alone). Batchable reports a unit a
	// batch may take (batchable): to do, no secret, and with a fix released.
	State     RowState `json:"state"`
	Context   Context  `json:"context"`
	Batchable bool     `json:"batchable"`
}

// UnitAlert is one alert a unit clears, as its line and its fix name it. The fields of the
// other kinds are empty.
type UnitAlert struct {
	// Key names the alert (Alert.Key), Number is GitHub's, and URL its page on GitHub.
	Key      string   `json:"key"`
	Number   int      `json:"number"`
	URL      string   `json:"url"`
	Severity Severity `json:"severity"`

	// CreatedAt is when GitHub raised it, else when the app first saw it, as RFC 3339.
	CreatedAt string `json:"createdAt"`

	// A Dependabot alert's advisory, its one line, the versions it covers, the first that
	// is fixed ("" when none is), and what the manifest requires, as GitHub writes it.
	GHSA            string `json:"ghsa"`
	Summary         string `json:"summary"`
	VulnerableRange string `json:"vulnerableRange"`
	PatchedVersion  string `json:"patchedVersion"`
	Requirements    string `json:"requirements"`

	// A code scanning alert's message, and where its newest instance is; where GitHub first
	// found a secret. Location is nil for nowhere in a file.
	Message  string    `json:"message"`
	Location *Location `json:"location"`
}

// SeverityCounts counts alerts by severity.
type SeverityCounts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
}

// Total is how many alerts c counts.
func (c SeverityCounts) Total() int {
	return c.Critical + c.High + c.Medium + c.Low
}

// plus is c with one alert of severity s more: one this build doesn't know counts as
// medium, as Dependabot's own unknown words do.
func (c SeverityCounts) plus(s Severity) SeverityCounts {
	switch s {
	case SeverityCritical:
		c.Critical++
	case SeverityHigh:
		c.High++
	case SeverityLow:
		c.Low++
	case SeverityMedium:
		c.Medium++
	default:
		c.Medium++
	}

	return c
}

// worstFirst are c's counts, the worst severity's first.
func (c SeverityCounts) worstFirst() []int {
	return []int{c.Critical, c.High, c.Medium, c.Low}
}

// The first words of the unit keys that aren't a kind's: a secret's, which its number alone
// names on its repository, and a row's the clones alone raise, which names where it comes
// from. Dependabot's and code scanning's start with their kind.
const (
	secretUnitPrefix = "secret"
	clonesUnitPrefix = "clones"
)

// dependabotUnitKey is the key of the unit that bumps pkg of ecosystem in manifest:
// dependabot:<ecosystem>:<package>:<manifest>, the ecosystem in lower case, the package and
// the manifest as GitHub writes them, the manifest last, so a package whose name holds a
// colon (Maven's group:artifact) still keys one unit.
func dependabotUnitKey(ecosystem, pkg, manifest string) string {
	return string(KindDependabot) + ":" + strings.ToLower(ecosystem) + ":" + pkg + ":" + manifest
}

// codeScanningUnitKey is the key of the unit of tool's rule: code-scanning:<tool>:<rule>.
func codeScanningUnitKey(tool, rule string) string {
	return string(KindCodeScanning) + ":" + tool + ":" + rule
}

// secretUnitKey is the key of the unit of the secret alert number: secret:<number>.
func secretUnitKey(number int) string {
	return secretUnitPrefix + ":" + strconv.Itoa(number)
}

// clonesUnitKey is the key of the unit of the row the clones alone raise of the advisory
// ghsa: clones:<GHSA ID>.
func clonesUnitKey(ghsa string) string {
	return clonesUnitPrefix + ":" + ghsa
}

// unitKeyOf is the key of a's unit on its repository: its package and manifest, its tool
// and rule, or its number for a secret. A Dependabot alert that names no package is keyed
// by its advisory in the package's place, so two such never share a unit.
func unitKeyOf(a shownAlert) string {
	f := a.row.fields

	switch a.kind {
	case KindDependabot:
		return dependabotUnitKey(f.Ecosystem, cmp.Or(f.Package, a.row.group), f.ManifestPath)
	case KindCodeScanning:
		return codeScanningUnitKey(f.Tool, ruleOf(a))
	case KindSecretScanning:
		return secretUnitKey(a.row.number)
	default:
		return string(a.kind) + ":" + a.row.group
	}
}

// ruleOf is a code scanning alert's rule as its group names it (tool/rule: its ID, else
// its name, else its number), the tool left out.
func ruleOf(a shownAlert) string {
	if rule, ok := strings.CutPrefix(a.row.group, a.row.fields.Tool+"/"); ok {
		return rule
	}

	return a.row.group
}

// unitRadius is a row the clones alone raise, as a unit reads it: the key of its card, the
// card's blast radius, and the row.
type unitRadius struct {
	card string
	c    cardRadius
	row  radiusRow
}

// groupedUnit is a unit with what it was made of: its alerts, by number, or the row the
// clones alone raised.
type groupedUnit struct {
	unit   Unit
	alerts []shownAlert
	radius *unitRadius
}

// groupUnits groups the open alerts of one repository, alerts, and the rows the clones
// alone raise there, radii, into units, worst first (compareUnits). A row the clones raise
// where GitHub closed the advisory's alert, its clone behind (radiusRow.behind), is no
// unit: fetching the clone clears it, and no change does.
func groupUnits(alerts []shownAlert, radii []unitRadius) []groupedUnit {
	byKey := map[string][]shownAlert{}

	for _, a := range alerts {
		key := unitKeyOf(a)
		byKey[key] = append(byKey[key], a)
	}

	out := make([]groupedUnit, 0, len(byKey)+len(radii))

	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		in := byKey[key]
		slices.SortFunc(in, func(a, b shownAlert) int { return cmp.Compare(a.row.number, b.row.number) })

		out = append(out, groupedUnit{unit: alertsUnit(key, in), alerts: in})
	}

	for i := range radii {
		if r := radii[i]; !r.row.behind && len(r.row.hits) > 0 {
			out = append(out, groupedUnit{unit: radiusUnit(r), radius: &r})
		}
	}

	slices.SortFunc(out, func(a, b groupedUnit) int { return compareUnits(a.unit, b.unit) })

	return out
}

// unitsOf is the units of one repository's open alerts and the rows the clones alone raise
// there, worst first, as groupUnits groups them, each to do: what is happening about each
// is statedUnits'.
func unitsOf(alerts []shownAlert, radii []unitRadius) []Unit {
	grouped := groupUnits(alerts, radii)
	out := make([]Unit, 0, len(grouped))

	for _, g := range grouped {
		u := g.unit
		u.State, u.Context = RowToDo, Context{State: RowToDo}
		u.Batchable = batchable(u)
		out = append(out, u)
	}

	return out
}

// statedUnits is the units of grouped, in their order, each with what is already happening
// about it, by p, in the open list: its alerts' row as a card would have it if they were
// its only alerts there (buildRow), or the row the clones raised (buildRadiusRow). So a
// unit reads Fixing while a fix's session works on one of its alerts' cards, PR open while
// a related pull request is open, waiting once one merged, and to do otherwise, a bump in
// another manifest's folder never its (bumpsIn).
func statedUnits(grouped []groupedUnit, p placing) []Unit {
	out := make([]Unit, 0, len(grouped))

	for _, g := range grouped {
		var row Row

		if r := g.radius; r != nil {
			row = buildRadiusRow(r.card, r.c, r.row, placeOpen, p)
		} else {
			row = buildRow(slices.Clone(g.alerts), placeOpen, p)
		}

		u := g.unit
		u.State, u.Context = row.State, row.Context
		u.Batchable = batchable(u)
		out = append(out, u)
	}

	return out
}

// batchable reports whether a batch may take u: it is to do (toDo), it is no leaked
// secret, which is revoked and fixed alone, and a fix is released for it.
func batchable(u Unit) bool {
	return u.Kind != KindSecretScanning && !u.NoFix && toDo(u.State)
}

// toDo reports a unit nothing is happening about yet, which a batch may take: one the Fix
// dialog ticks (RowState.Ticked: to do, or Dependabot couldn't), or a row the clones raise
// that GitHub's newer commits may already have fixed, which it may tick. Every other state
// is something already under way (a fix's session, a related pull request open or merged,
// a routine), so a batch leaves the unit out.
func toDo(s RowState) bool {
	return s.Ticked() || s == RowMaybeFixed
}

// alertsUnit is the unit key of alerts, one repository's, sorted by number: what it changes
// from its newest alert's fields, and its alerts, their counts, and the oldest.
func alertsUnit(key string, alerts []shownAlert) Unit {
	first := alerts[0]
	u := Unit{
		Key: key, Kind: first.kind, Owner: first.repo.Owner, Name: first.repo.Repo, RepoKey: first.repoKey(),
		AtLeast: []string{}, Files: []string{}, Alerts: make([]UnitAlert, 0, len(alerts)),
	}

	newest, oldest := first, first.newestAt()

	for _, a := range alerts {
		if a.newestAt().After(newest.newestAt()) {
			newest = a
		}

		oldest = earlier(oldest, a.newestAt())
		u.Counts = u.Counts.plus(a.row.severity)
		u.Alerts = append(u.Alerts, unitAlert(a))
	}

	slices.SortStableFunc(u.Alerts, func(a, b UnitAlert) int { return cmp.Compare(a.Severity.rank(), b.Severity.rank()) })

	u.Severity, u.OldestAt = u.Alerts[0].Severity, clock.Format(oldest)
	describeUnit(&u, newest, alerts)

	return u
}

// describeUnit sets what u changes, by its kind, from newest, its newest alert, and
// alerts, all of them.
func describeUnit(u *Unit, newest shownAlert, alerts []shownAlert) {
	f := newest.row.fields

	switch u.Kind {
	case KindDependabot:
		u.Ecosystem, u.Package, u.Manifest = f.Ecosystem, cmp.Or(f.Package, newest.row.group), f.ManifestPath
		u.Label, u.Requires, u.Scope = u.Package, RequirementWords(f.Requirements), unitScope(alerts)

		patched := make([]string, 0, len(alerts))
		for _, a := range alerts {
			patched = append(patched, a.row.fields.PatchedVersion)
		}

		u.To, u.AtLeast, u.NoFix = patchTo(patched)
		u.Unpatched = len(alerts) - len(slices.DeleteFunc(patched, func(v string) bool { return strings.TrimSpace(v) == "" }))
	case KindCodeScanning:
		u.Tool, u.Rule, u.RuleName = f.Tool, ruleOf(newest), cmp.Or(f.RuleName, f.RuleDescription)
		u.Label = u.Rule
		u.Places, u.Files = placesOf(alerts)
	case KindSecretScanning:
		u.SecretType, u.SecretTypeName, u.Where = f.SecretType, f.SecretTypeName, f.Location
		u.Label = cmp.Or(f.SecretTypeName, f.SecretType, "Secret")
	}
}

// unitScope is the scope of a Dependabot unit's alerts: development when each of them is
// on a development dependency, runtime when any is on a runtime one, else unknown.
func unitScope(alerts []shownAlert) Scope {
	if slices.ContainsFunc(alerts, func(a shownAlert) bool { return a.row.fields.Scope == ScopeRuntime }) {
		return ScopeRuntime
	}

	if !slices.ContainsFunc(alerts, func(a shownAlert) bool { return a.row.fields.Scope != ScopeDevelopment }) {
		return ScopeDevelopment
	}

	return ScopeUnknown
}

// placesOf is how many of alerts, a code scanning unit's, point at a place in a file, and
// those files, each once, A to Z, never nil.
func placesOf(alerts []shownAlert) (int, []string) {
	files := []string{}

	for _, a := range alerts {
		if l := a.row.fields.Location; l != nil && l.Path != "" {
			files = append(files, l.Path)
		}
	}

	places := len(files)

	slices.Sort(files)

	return places, slices.Compact(files)
}

// unitAlert is a as its unit names it.
func unitAlert(a shownAlert) UnitAlert {
	f := a.row.fields
	out := UnitAlert{
		Key: a.key(), Number: a.row.number, URL: a.row.url, Severity: a.row.severity,
		CreatedAt: clock.Format(a.newestAt()), Message: f.Message, Location: f.Location,
	}

	if a.kind == KindDependabot {
		out.GHSA, out.Summary, out.VulnerableRange = a.row.group, f.Summary, f.VulnerableRange
		out.PatchedVersion, out.Requirements = f.PatchedVersion, f.Requirements
	}

	return out
}

// radiusUnit is the unit of r, a row the clones alone raise: a bump of its package in its
// first go.mod (the shallowest), its card's severity, and no alert.
func radiusUnit(r unitRadius) Unit {
	first := r.row.hits[0]
	u := Unit{
		Key: clonesUnitKey(r.c.group), Kind: KindDependabot, Owner: r.row.repo.Owner, Name: r.row.repo.Repo,
		RepoKey: r.row.repo.Key(), Label: first.Module, Ecosystem: r.c.newest.row.fields.Ecosystem,
		Package: first.Module, Manifest: first.ManifestPath, Requires: strings.TrimPrefix(first.Version, "v"),
		Scope: ScopeUnknown, Files: []string{}, Alerts: []UnitAlert{}, Severity: r.c.severity,
		Blast: &Blast{
			Key: blastKey(r.row.repo, r.c.group), Tip: r.row.tip, Current: r.row.current, Alerts: r.row.alerts,
			Requires: slices.Clone(r.row.hits),
		},
	}

	patched := make([]string, 0, len(r.row.hits))
	for _, hit := range r.row.hits {
		patched = append(patched, hit.PatchedVersion)
	}

	u.To, u.AtLeast, u.NoFix = patchTo(patched)

	return u
}

// patchTo is what a bump moves a package to, to clear every advisory of a unit whose
// first patched versions are patched ("" for one with none): to, the highest of them, when
// each reads as a semantic version (semver.Parse, a leading v aside), as written, the
// first as written when two spell one version; else atLeast, each once, as written, those
// that read first, lowest first, then the rest A to Z; and noFix when none has one. The
// advisories with none are left out, since no bump clears them. atLeast is never nil.
func patchTo(patched []string) (to string, atLeast []string, noFix bool) {
	versions := make([]string, 0, len(patched))

	for _, v := range patched {
		if v = strings.TrimSpace(v); v != "" {
			versions = append(versions, v)
		}
	}

	if len(versions) == 0 {
		return "", []string{}, true
	}

	slices.SortFunc(versions, compareVersions)
	versions = slices.Compact(versions)

	if slices.ContainsFunc(versions, func(v string) bool { _, ok := semver.Parse(v); return !ok }) {
		return "", versions, false
	}

	return highest(versions), []string{}, false
}

// highest is the highest of versions, each a semantic version, in compareVersions' order:
// the first of those that spell the highest version.
func highest(versions []string) string {
	top := versions[len(versions)-1]

	for _, v := range versions {
		if c, _ := semver.Compare(v, top); c == 0 {
			return v
		}
	}

	return top
}

// compareVersions orders versions: those semantic versioning reads first, by precedence,
// two that spell one version A to Z; then the rest, A to Z.
func compareVersions(a, b string) int {
	_, okA := semver.Parse(a)
	_, okB := semver.Parse(b)

	if okA != okB {
		return compareTrue(okA, okB)
	}

	if c, _ := semver.Compare(a, b); okA && c != 0 {
		return c
	}

	return strings.Compare(a, b)
}

// compareUnits orders units worst first: by their worst severity, then those that clear
// more alerts, then by their counts, the worst severity's first, then by key. "The 10
// worst" of a repository's units are the first ten in this order, and so is a batch's
// first pass.
func compareUnits(a, b Unit) int {
	return cmp.Or(
		cmp.Compare(a.Severity.rank(), b.Severity.rank()),
		cmp.Compare(b.Counts.Total(), a.Counts.Total()),
		slices.Compare(b.Counts.worstFirst(), a.Counts.worstFirst()),
		strings.Compare(a.Key, b.Key),
	)
}

// earlier is the earlier of a and b.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}

	return a
}
