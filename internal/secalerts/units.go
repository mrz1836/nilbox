package secalerts

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/semver"
)

// Fix units are the changes that clear a repository's alerts, each change once: every
// Dependabot alert of one package in one manifest (its lockfile folded in) is cleared by
// one bump, which also takes the advisories the clones alone raise there; every code
// scanning alert of one rule by one change to the code; and a leaked secret is revoked and
// fixed alone. A unit is keyed within its repository by what it changes, so it keeps its
// key from one sweep to the next while its alerts come and go.

// Unit is one change that clears alerts on one repository: a Dependabot bump of a package
// in a manifest, a code scanning rule at every place it points, or one leaked secret. The
// fields of the other kinds are empty.
type Unit struct {
	// Key names the unit within its repository, the same from one sweep to the next:
	// dependabot:<ecosystem>:<package>:<manifest>, code-scanning:<tool>:<rule>, or
	// secret:<number> (unitKeyOf).
	Key  string `json:"key"`
	Kind Kind   `json:"kind"`

	// Owner and Name are its repository, and RepoKey the repository's key (repo.Name.Key).
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	// Label is what it changes, as its line names it: the package, the rule's ID (its name
	// when it has none), or the secret's type as GitHub names it.
	Label string `json:"label"`

	// A Dependabot unit's: the package's ecosystem and name as its newest advisory writes
	// them (GO, golang.org/x/net); the manifest its bump changes (web/package.json, a
	// lockfile's own manifest, foldManifest); every file its alerts name, and the go.mod each
	// row the clones raise joins by, A to Z, never nil (Manifests); what the manifest
	// requires, as people read it (RequirementWords); and whether the package is needed only
	// to develop (ScopeDevelopment, each of its alerts on a development dependency), to run
	// (ScopeRuntime, any of them), or neither is known.
	Ecosystem string   `json:"ecosystem"`
	Package   string   `json:"package"`
	Manifest  string   `json:"manifest"`
	Manifests []string `json:"manifests"`
	Requires  string   `json:"requires"`
	Scope     Scope    `json:"scope"`

	// What the bump moves the package to (patchTo), from each advisory's first patched
	// version, its alerts' and its clone rows': To, the highest of them, when each reads as
	// a semantic version (internal/semver, a leading v aside); else AtLeast, the highest that
	// reads and each that doesn't, which the bump must reach, To then ""; NoFix when none
	// has a patched version, so no bump clears it yet. Unpatched is how many of its alerts'
	// advisories have no patched version yet: a bump to To leaves those open. AtLeast is
	// never nil.
	To        string   `json:"to"`
	AtLeast   []string `json:"atLeast"`
	NoFix     bool     `json:"noFix"`
	Unpatched int      `json:"unpatched"`

	// A code scanning unit's tool and rule (its ID, else its name, else its alert's number,
	// #7), the rule's own name, how many places its alerts point at (each alert's newest
	// instance), and the files those are in, A to Z, never nil.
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

	// Alerts are the alerts it clears, worst first, then by number, never nil. Clones are
	// the advisories the clones alone raise on its package there (the blast radius), worst
	// first, then by advisory, never nil: raised by the clones, never counted as alerts. A
	// unit of clone rows alone has no alert.
	Alerts []UnitAlert `json:"alerts"`
	Clones []UnitClone `json:"clones"`

	// URL is its page on GitHub, which its line opens (unitURL): its worst alert's, the
	// lowest number of the worst, else, for a unit of clone rows alone, the worst advisory's
	// they raise; "" for neither.
	URL string `json:"url"`

	// Counts are its alerts by severity, and Severity the worst of its alerts' and its
	// clone rows', which order it.
	Counts   SeverityCounts `json:"counts"`
	Severity Severity       `json:"severity"`

	// OldestAt is when its oldest alert was raised (GitHub's time, else when the app first
	// saw it), as RFC 3339, "" for a unit of clone rows alone, and OldestCriticalAt when its
	// oldest critical one was, "" for none: the posture's oldest critical alert, as the window
	// names it again under a filter.
	OldestAt         string `json:"oldestAt"`
	OldestCriticalAt string `json:"oldestCriticalAt"`

	// State is what is already happening about it, and Context what sets it (unitState):
	// what a card's row would say, but only what covers every alert the change clears, so a
	// bump of one of lodash's two advisories leaves the unit to do. Partly are the contexts
	// that cover some of them, which a line shows beside it; never nil. A unit nothing
	// covers is RowToDo, its Context of that state alone.
	State   RowState  `json:"state"`
	Context Context   `json:"context"`
	Partly  []Context `json:"partly"`

	// ClaimedBy is the task of the batch, not resolved, that claims some of what the unit
	// clears in force (claimed, neither released nor done), whatever its session is doing:
	// no other launch takes the unit on meanwhile. "" for none.
	ClaimedBy string `json:"claimedBy"`

	// DoneIn is the task of the batch, not resolved, whose session ticked the unit done
	// (every claim of it done): "Done in session", and no other launch takes it on while the
	// batch is followed. ReleasedBy is the task of the newest such batch that gave it back
	// instead, its session having left it undone, and Reason the agent's words for why, ""
	// for none: the unit is to do again. Each "" otherwise, and both "" while a batch
	// claims it in force.
	DoneIn     string `json:"doneIn"`
	ReleasedBy string `json:"releasedBy"`
	Reason     string `json:"reason"`

	// Batchable reports a unit a batch may take (batchable): to do, claimed by no batch, no
	// secret, and with a fix released. Ticked reports one the Fix dialog ticks to start:
	// batchable, and to do or Dependabot couldn't (RowState.Ticked), never a clone row's
	// that may be fixed.
	Batchable bool `json:"batchable"`
	Ticked    bool `json:"ticked"`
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

	// A Dependabot alert's advisory and its CVE IDs (never nil), its one line, the versions
	// it covers, the first that is fixed ("" when none is), what the manifest requires, as
	// GitHub writes it, and the manifest (a lockfile, when GitHub names one).
	GHSA            string   `json:"ghsa"`
	CVEs            []string `json:"cves"`
	Summary         string   `json:"summary"`
	VulnerableRange string   `json:"vulnerableRange"`
	PatchedVersion  string   `json:"patchedVersion"`
	Requirements    string   `json:"requirements"`
	ManifestPath    string   `json:"manifestPath"`

	// A code scanning alert's message, and where its newest instance is; where GitHub first
	// found a secret. Location is nil for nowhere in a file.
	Message  string    `json:"message"`
	Location *Location `json:"location"`
}

// UnitClone is an advisory the clones alone raise on a unit's package (a row of its card's
// blast radius): its GHSA ID, one line, severity, the range its go.mod is in and the first
// version that fixes it, and its Blast, whose key a fix names it by. It is never an alert.
type UnitClone struct {
	GHSA            string   `json:"ghsa"`
	Summary         string   `json:"summary"`
	Severity        Severity `json:"severity"`
	VulnerableRange string   `json:"vulnerableRange"`
	PatchedVersion  string   `json:"patchedVersion"`
	Blast           Blast    `json:"blast"`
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

// secretUnitPrefix is the first word of a secret's unit key, which its number alone names
// on its repository. Dependabot's and code scanning's start with their kind.
const secretUnitPrefix = "secret"

// dependabotUnitKey is the key of the unit that bumps pkg of ecosystem in manifest:
// dependabot:<ecosystem>:<package>:<manifest>, the ecosystem in lower case ("" when GitHub
// named none), the package as its ecosystem compares names (packageKey: PyYAML and pyyaml
// alike), and the manifest as GitHub writes it, a lockfile's folded into its manifest
// (foldManifest), the manifest last, so Maven's group:artifact still keys one unit.
func dependabotUnitKey(ecosystem, pkg, manifest string) string {
	return string(KindDependabot) + ":" + strings.ToLower(ecosystem) + ":" + packageKey(ecosystem, pkg) + ":" + manifest
}

// codeScanningUnitKey is the key of the unit of tool's rule: code-scanning:<tool>:<rule>.
func codeScanningUnitKey(tool, rule string) string {
	return string(KindCodeScanning) + ":" + tool + ":" + rule
}

// secretUnitKey is the key of the unit of the secret alert number: secret:<number>.
func secretUnitKey(number int) string {
	return secretUnitPrefix + ":" + strconv.Itoa(number)
}

// unitKeyOf is the key of a's unit on its repository, and, for a Dependabot alert, the
// manifest the key names (foldManifest, by projects, the .NET projects of the repository's
// alerts by folder): its package and manifest, its tool and rule, or its number for a
// secret. A Dependabot alert that names no package is keyed by its advisory in the
// package's place, so two such never share a unit.
func unitKeyOf(a shownAlert, projects map[string][]string) (key, manifest string) {
	f := a.row.fields

	switch a.kind {
	case KindDependabot:
		manifest = foldManifest(f.ManifestPath, projects)

		return dependabotUnitKey(f.Ecosystem, cmp.Or(f.Package, a.row.group), manifest), manifest
	case KindCodeScanning:
		return codeScanningUnitKey(f.Tool, ruleOf(a)), ""
	case KindSecretScanning:
		return secretUnitKey(a.row.number), ""
	default:
		return string(a.kind) + ":" + a.row.group, ""
	}
}

// ruleOf is a code scanning alert's rule as its group names it (tool/rule: its ID, else
// its name, else #<number>, so a rule with neither is a unit per alert, as its card is),
// the tool left out.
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
	c    *cardRadius
	row  radiusRow
}

// radiusKeyOf is the key of the Dependabot unit r, a row the clones raise, joins (its
// ecosystem's, Go's, its module, and its shallowest go.mod), and that go.mod.
func radiusKeyOf(r unitRadius, projects map[string][]string) (key, manifest string) {
	first := r.row.hits[0]
	manifest = foldManifest(first.ManifestPath, projects)

	return dependabotUnitKey(radiusEcosystem(r), first.Module, manifest), manifest
}

// groupedUnit is a unit with what it was made of: its alerts, by number, and the rows the
// clones raised that join it, by advisory.
type groupedUnit struct {
	unit   Unit
	alerts []shownAlert
	radii  []unitRadius
}

// groupUnits groups the open alerts of one repository, alerts, and the rows the clones
// alone raise there, radii, into units, worst first (compareUnits). A row the clones raise
// joins the Dependabot unit of its package in its go.mod, or, with none there, makes one of
// its own, keyed alike. A row whose alert GitHub closed, its clone behind (radiusRow.behind),
// is no unit: fetching the clone clears it, and no change does.
func groupUnits(alerts []shownAlert, radii []unitRadius) []groupedUnit {
	return groupUnitsWith(alerts, radii, projectsByFolder(alertManifests(alerts)))
}

// groupUnitsWith is groupUnits with projects, the .NET project files of the repository's
// alerts by folder (projectsByFolder), which fold NuGet's lockfile.
func groupUnitsWith(alerts []shownAlert, radii []unitRadius, projects map[string][]string) []groupedUnit {
	members := groupMembers(alerts, radii, projects)
	out := make([]groupedUnit, 0, len(members))

	for _, m := range members {
		out = append(out, groupedUnit{unit: buildUnit(m.key, m.manifest, m.alerts, m.radii), alerts: m.alerts, radii: m.radii})
	}

	slices.SortFunc(out, func(a, b groupedUnit) int { return compareUnits(&a.unit, &b.unit) })

	return out
}

// unitMembers are what one fix unit is made of: its key, the manifest its key names (a
// Dependabot unit's), its alerts, by number, and the rows the clones raise that join it, by
// advisory.
type unitMembers struct {
	key, manifest string
	alerts        []shownAlert
	radii         []unitRadius
}

// groupMembers groups alerts and radii, one repository's, into the members of each fix unit,
// by key, as groupUnits groups them, projects folding NuGet's lockfile: a card's row groups
// its own so, each a unit's or several, its repository's alerts naming the projects. Alerts
// plainly of one unit (oneUnit), as most rows' are, are that unit as they come, by number,
// and not copied.
func groupMembers(alerts []shownAlert, radii []unitRadius, projects map[string][]string) []unitMembers {
	if len(radii) == 0 && oneUnit(alerts, projects) {
		key, manifest := unitKeyOf(alerts[0], projects)
		slices.SortFunc(alerts, func(a, b shownAlert) int { return cmp.Compare(a.row.number, b.row.number) })

		return []unitMembers{{key: key, manifest: manifest, alerts: alerts}}
	}

	alertsBy, radiiBy, manifests := map[string][]shownAlert{}, map[string][]unitRadius{}, map[string]string{}

	for _, a := range alerts {
		key, manifest := unitKeyOf(a, projects)
		alertsBy[key], manifests[key] = append(alertsBy[key], a), manifest
	}

	for _, r := range radii {
		if r.row.behind || len(r.row.hits) == 0 {
			continue
		}

		key, manifest := radiusKeyOf(r, projects)
		radiiBy[key], manifests[key] = append(radiiBy[key], r), manifest
	}

	out := make([]unitMembers, 0, len(manifests))

	for _, key := range slices.Sorted(maps.Keys(manifests)) {
		in, joined := alertsBy[key], radiiBy[key]
		slices.SortFunc(in, func(a, b shownAlert) int { return cmp.Compare(a.row.number, b.row.number) })
		slices.SortFunc(joined, func(a, b unitRadius) int { return strings.Compare(a.c.group, b.c.group) })

		out = append(out, unitMembers{key: key, manifest: manifests[key], alerts: in, radii: joined})
	}

	return out
}

// oneUnit reports alerts plainly of one fix unit, by what keys it as written, without
// working a key out for each: one alert; or alerts of one kind, of one package of one
// ecosystem in one manifest (its lockfile folded in), Dependabot's, or of one tool's rule,
// code scanning's. Any other may still be one unit (names its ecosystem compares alike), which
// groupUnitsWith works out.
func oneUnit(alerts []shownAlert, projects map[string][]string) bool {
	if len(alerts) <= 1 {
		return len(alerts) == 1
	}

	first := alerts[0]

	var manifest string
	if first.kind == KindDependabot {
		manifest = foldManifest(first.row.fields.ManifestPath, projects)
	}

	return !slices.ContainsFunc(alerts[1:], func(a shownAlert) bool { return !plainlyWith(first, a, manifest, projects) })
}

// plainlyWith reports a plainly of first's fix unit, by what keys it as written: of first's
// kind, and of its package, ecosystem, and manifest (its lockfile folded in, as manifest is
// first's), Dependabot's; or of its tool's rule, code scanning's.
func plainlyWith(first, a shownAlert, manifest string, projects map[string][]string) bool {
	f, g := first.row.fields, a.row.fields

	switch {
	case a.kind != first.kind:
		return false
	case a.kind == KindDependabot:
		return f.Package != "" && g.Package == f.Package && g.Ecosystem == f.Ecosystem &&
			foldManifest(g.ManifestPath, projects) == manifest
	case a.kind == KindCodeScanning:
		return g.Tool == f.Tool && a.row.group == first.row.group
	default:
		return false
	}
}

// oneUnitWith reports alerts and radii, the rows the clones raise beside them, plainly of one
// fix unit (oneUnit): each clone row of the alerts' package, ecosystem, and manifest, or, with
// no alert, of the first clone row's; any other may still be one, which groupMembers works
// out.
func oneUnitWith(alerts []shownAlert, radii []unitRadius, projects map[string][]string) bool {
	if len(radii) == 0 {
		return oneUnit(alerts, projects)
	}

	var eco, module, manifest string

	if len(alerts) > 0 {
		f := alerts[0].row.fields
		if alerts[0].kind != KindDependabot || f.Package == "" || !oneUnit(alerts, projects) {
			return false
		}

		eco, module, manifest = f.Ecosystem, f.Package, foldManifest(f.ManifestPath, projects)
	} else {
		hit := radii[0].row.hits[0]
		eco, module, manifest = radiusEcosystem(radii[0]), hit.Module, foldManifest(hit.ManifestPath, projects)
	}

	return !slices.ContainsFunc(radii, func(r unitRadius) bool {
		hit := r.row.hits[0]

		return !strings.EqualFold(radiusEcosystem(r), eco) || hit.Module != module ||
			foldManifest(hit.ManifestPath, projects) != manifest
	})
}

// radiusEcosystem is the ecosystem r, a row the clones raise, keys its unit by (radiusKeyOf).
func radiusEcosystem(r unitRadius) string {
	return cmp.Or(r.c.newest.row.fields.Ecosystem, ecosystemGo)
}

// alertManifests are the manifests the Dependabot alerts among alerts name.
func alertManifests(alerts []shownAlert) []string {
	var out []string

	for _, a := range alerts {
		if a.kind == KindDependabot && a.row.fields.ManifestPath != "" {
			out = append(out, a.row.fields.ManifestPath)
		}
	}

	return out
}

// unitsOf is the units of one repository's open alerts and the rows the clones alone raise
// there, worst first, as groupUnits groups them, each to do: what is happening about each
// is statedUnits'.
func unitsOf(alerts []shownAlert, radii []unitRadius) []Unit {
	grouped := groupUnits(alerts, radii)
	out := make([]Unit, 0, len(grouped))

	for _, g := range grouped {
		out = append(out, withState(g.unit, Context{State: RowToDo}, []Context{}))
	}

	return out
}

// withState is u in the state context sets, with partly, what covers some of what it
// clears, and whether a batch may take it and the Fix dialog ticks it.
func withState(u Unit, context Context, partly []Context) Unit {
	u.State, u.Context, u.Partly = context.State, context, partly
	u.Batchable = batchable(u)
	u.Ticked = u.Batchable && u.State.Ticked()

	return u
}

// batchable reports whether a batch may take u: it is to do (toDo), no batch claims it
// (ClaimedBy) nor did it (DoneIn), it is no leaked secret, which is revoked and fixed alone,
// and a fix is released for it.
func batchable(u Unit) bool {
	return u.Kind != KindSecretScanning && !u.NoFix && u.ClaimedBy == "" && u.DoneIn == "" && toDo(u.State)
}

// toDo reports a unit nothing is happening about yet, which a batch may take: one the Fix
// dialog ticks (RowState.Ticked: to do, or Dependabot couldn't), or a unit of clone rows
// that GitHub's newer commits may already have fixed, which it may tick. Every other state
// is something already under way (a fix's session, a related pull request open or merged,
// a routine), so a batch leaves the unit out.
func toDo(s RowState) bool {
	return s.Ticked() || s == RowMaybeFixed
}

// buildUnit is the unit key, whose manifest is manifest for a Dependabot unit, of alerts
// (one repository's, by number) and radii (the rows the clones raise that join it): what it
// changes, from its newest alert's fields (its first clone row's, with none), its alerts and
// clone rows, their counts, and the oldest alert.
func buildUnit(key, manifest string, alerts []shownAlert, radii []unitRadius) Unit {
	return buildUnitOf(key, manifest, alerts, radii, true)
}

// buildUnitOf is buildUnit's unit, its alerts and clone rows listed one by one only when
// detail says so: a repository's card sums them up (UnitSummary), its lists left empty.
func buildUnitOf(key, manifest string, alerts []shownAlert, radii []unitRadius, detail bool) Unit {
	u := Unit{
		Key: key, Manifests: []string{}, AtLeast: []string{}, Files: []string{}, Alerts: []UnitAlert{},
		Clones: []UnitClone{}, URL: unitURL(alerts, radii), Severity: radiiSeverity(radii, SeverityLow),
	}

	if detail {
		listUnit(&u, alerts, radii)
	}

	for i := range alerts {
		a := &alerts[i]
		u.Counts = u.Counts.plus(a.row.severity)

		if a.row.severity.rank() < u.Severity.rank() {
			u.Severity = a.row.severity
		}
	}

	oldest, critical := oldestRaised(alerts)
	u.OldestAt, u.OldestCriticalAt = stamp(oldest), stamp(critical)

	if len(alerts) == 0 {
		describeRadiusUnit(&u, manifest, radii)

		return u
	}

	describeUnit(&u, manifest, alerts, radii)

	return u
}

// oldestRaised is when the oldest of alerts was raised (newestAt: GitHub's time, else when the
// app first saw it), and the oldest critical one, each zero for none.
func oldestRaised(alerts []shownAlert) (oldest, critical time.Time) {
	for i := range alerts {
		at := alerts[i].newestAt()

		if oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}

		if alerts[i].row.severity == SeverityCritical && (critical.IsZero() || at.Before(critical)) {
			critical = at
		}
	}

	return oldest, critical
}

// listUnit lists on u its alerts and the rows the clones raise on it, one by one, worst first.
func listUnit(u *Unit, alerts []shownAlert, radii []unitRadius) {
	u.Alerts, u.Clones = make([]UnitAlert, 0, len(alerts)), make([]UnitClone, 0, len(radii))

	for i := range alerts {
		u.Alerts = append(u.Alerts, unitAlert(alerts[i]))
	}

	for _, r := range radii {
		u.Clones = append(u.Clones, unitClone(r))
	}

	slices.SortStableFunc(u.Alerts, func(a, b UnitAlert) int { return cmp.Compare(a.Severity.rank(), b.Severity.rank()) })
	slices.SortStableFunc(u.Clones, func(a, b UnitClone) int { return cmp.Compare(a.Severity.rank(), b.Severity.rank()) })
}

// newestOf is the newest of alerts, by when each was raised, the lowest number of those
// raised at once.
func newestOf(alerts []shownAlert) shownAlert {
	newest := alerts[0]

	for _, a := range alerts {
		if a.newestAt().After(newest.newestAt()) {
			newest = a
		}
	}

	return newest
}

// unitURL is the page on GitHub of the unit of alerts and radii (Unit.URL): its worst
// alert's, the lowest number of the worst, as its list leads with it; else, for clone rows
// alone, the worst advisory's they raise, the first A to Z of the worst; "" for neither.
func unitURL(alerts []shownAlert, radii []unitRadius) string {
	return cmp.Or(worstAlertURL(alerts), worstAdvisoryURL(radii))
}

// worstAlertURL is the page of the worst of alerts with one, the lowest number of the worst;
// "" for none.
func worstAlertURL(alerts []shownAlert) string {
	var best *shownAlert

	for i := range alerts {
		a := &alerts[i]
		if a.row.url == "" {
			continue
		}

		if best == nil || cmp.Or(cmp.Compare(a.row.severity.rank(), best.row.severity.rank()),
			cmp.Compare(a.row.number, best.row.number)) < 0 {
			best = a
		}
	}

	if best == nil {
		return ""
	}

	return best.row.url
}

// worstAdvisoryURL is the page of the worst advisory radii raise with one, the first A to Z
// of the worst; "" for none.
func worstAdvisoryURL(radii []unitRadius) string {
	var worst *cardRadius

	for _, r := range radii {
		if r.c.newest.row.fields.AdvisoryURL == "" {
			continue
		}

		if worst == nil || cmp.Or(cmp.Compare(r.c.severity.rank(), worst.severity.rank()), cmp.Compare(r.c.group, worst.group)) < 0 {
			worst = r.c
		}
	}

	if worst == nil {
		return ""
	}

	return worst.newest.row.fields.AdvisoryURL
}

// describeUnit sets on u, of alerts (and radii, the clone rows that join a Dependabot
// unit), its kind, repository, and what it changes, by its kind, from its newest alert.
func describeUnit(u *Unit, manifest string, alerts []shownAlert, radii []unitRadius) {
	newest := newestOf(alerts)
	f := newest.row.fields
	u.Kind, u.Owner, u.Name, u.RepoKey = newest.kind, newest.repo.Owner, newest.repo.Repo, newest.repoKey()

	switch u.Kind {
	case KindDependabot:
		u.Ecosystem, u.Package, u.Manifest = f.Ecosystem, cmp.Or(f.Package, newest.row.group), manifest
		u.Label, u.Requires, u.Scope = u.Package, RequirementWords(f.Requirements), unitScope(alerts)
		u.Manifests = unitManifests(alerts, radii)

		patched := make([]string, 0, len(alerts)+len(radii))
		for _, a := range alerts {
			if v := strings.TrimSpace(a.row.fields.PatchedVersion); v != "" {
				patched = append(patched, v)
			} else {
				u.Unpatched++
			}
		}

		for _, r := range radii {
			patched = append(patched, r.row.hits[0].PatchedVersion)
		}

		u.To, u.AtLeast, u.NoFix = patchTo(patched)
	case KindCodeScanning:
		u.Tool, u.Rule, u.RuleName = f.Tool, ruleOf(newest), cmp.Or(f.RuleName, f.RuleDescription)
		u.Label = u.Rule
		u.Places, u.Files = placesOf(alerts)
	case KindSecretScanning:
		u.SecretType, u.SecretTypeName, u.Where = f.SecretType, f.SecretTypeName, f.Location
		u.Label = cmp.Or(f.SecretTypeName, f.SecretType, "Secret")
	}
}

// describeRadiusUnit sets on u, a unit of radii alone (clone rows, no alert of GitHub's), a
// bump of its package in manifest, its first clone row's go.mod.
func describeRadiusUnit(u *Unit, manifest string, radii []unitRadius) {
	first := radii[0]
	hit := first.row.hits[0]
	u.Kind, u.Owner, u.Name, u.RepoKey = KindDependabot, first.row.repo.Owner, first.row.repo.Repo, first.row.repo.Key()
	u.Ecosystem, u.Package, u.Manifest = cmp.Or(first.c.newest.row.fields.Ecosystem, ecosystemGo), hit.Module, manifest
	u.Label, u.Requires, u.Scope = hit.Module, strings.TrimPrefix(hit.Version, "v"), ScopeUnknown
	u.Manifests = unitManifests(nil, radii)

	patched := make([]string, 0, len(radii))
	for _, r := range radii {
		patched = append(patched, r.row.hits[0].PatchedVersion)
	}

	u.To, u.AtLeast, u.NoFix = patchTo(patched)
}

// unitManifests are the files alerts name and the go.mod each of radii joins by, each
// once, A to Z, never nil.
func unitManifests(alerts []shownAlert, radii []unitRadius) []string {
	out := []string{}

	for _, a := range alerts {
		if m := a.row.fields.ManifestPath; m != "" {
			out = append(out, m)
		}
	}

	for _, r := range radii {
		out = append(out, r.row.hits[0].ManifestPath)
	}

	slices.Sort(out)

	return slices.Compact(out)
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
		CreatedAt: clock.Format(a.newestAt()), Message: f.Message, Location: f.Location, CVEs: []string{},
	}

	if a.kind == KindDependabot {
		out.GHSA, out.CVEs, out.Summary, out.VulnerableRange = a.row.group, nonNil(f.CVEs), f.Summary, f.VulnerableRange
		out.PatchedVersion, out.Requirements, out.ManifestPath = f.PatchedVersion, f.Requirements, f.ManifestPath
	}

	return out
}

// unitClone is r, a row the clones raise, as the unit it joins lists it: its advisory, the
// range and patched version of its go.mod, and its Blast.
func unitClone(r unitRadius) UnitClone {
	hit := r.row.hits[0]

	return UnitClone{
		GHSA: r.c.group, Summary: r.c.newest.row.fields.Summary, Severity: r.c.severity,
		VulnerableRange: hit.VulnerableRange, PatchedVersion: hit.PatchedVersion,
		Blast: Blast{
			Key: blastKey(r.row.repo, r.c.group), Advisories: []string{r.c.group}, Tip: r.row.tip,
			Current: r.row.current, Alerts: r.row.alerts, Requires: slices.Clone(r.row.hits),
		},
	}
}

// patchTo is what a bump moves a package to, to clear every advisory of a unit whose
// first patched versions are patched ("" for one with none): to, the highest of them, when
// each reads as a semantic version (semver.Parse, a leading v aside), as written, the first
// A to Z of two spellings of it (1.2.3 before v1.2.3); else atLeast, the highest of those
// that read, then each that doesn't once, in natural order (1.9 before 1.10), a leading v
// aside; and noFix when none has one. The advisories with none are left out, since no
// bump clears them. atLeast is never nil.
func patchTo(patched []string) (to string, atLeast []string, noFix bool) {
	var parsed, others []string

	for _, v := range patched {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}

		if _, ok := semver.Parse(v); ok {
			parsed = append(parsed, v)
		} else {
			others = append(others, v)
		}
	}

	switch {
	case len(parsed) == 0 && len(others) == 0:
		return "", []string{}, true
	case len(others) == 0:
		return highest(parsed), []string{}, false
	}

	atLeast = []string{}
	if len(parsed) > 0 {
		atLeast = append(atLeast, highest(parsed))
	}

	slices.SortFunc(others, func(a, b string) int {
		return cmp.Or(naturalCompare(strings.TrimPrefix(a, "v"), strings.TrimPrefix(b, "v")), strings.Compare(a, b))
	})

	others = slices.CompactFunc(others, func(a, b string) bool { return strings.TrimPrefix(a, "v") == strings.TrimPrefix(b, "v") })

	return "", append(atLeast, others...), false
}

// highest is the highest of versions, each a semantic version, by precedence: the first
// A to Z of those that spell it.
func highest(versions []string) string {
	top := versions[0]

	for _, v := range versions[1:] {
		c, _ := semver.Compare(v, top)
		if c > 0 || c == 0 && v < top {
			top = v
		}
	}

	return top
}

// naturalCompare orders a and b as people read versions: each run of digits by its number
// (1.9 before 1.10), the rest by its text.
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		ra, rest := cutRun(a)
		rb, restB := cutRun(b)

		if c := compareRun(ra, rb); c != 0 {
			return c
		}

		a, b = rest, restB
	}

	return cmp.Compare(len(a), len(b))
}

// cutRun cuts s's first run, of digits or of anything else, from the rest.
func cutRun(s string) (run, rest string) {
	digits := unicode.IsDigit(rune(s[0]))
	end := strings.IndexFunc(s, func(r rune) bool { return unicode.IsDigit(r) != digits })

	if end < 0 {
		return s, ""
	}

	return s[:end], s[end:]
}

// compareRun compares two runs: two of digits by their number, else by their text.
func compareRun(a, b string) int {
	if allDigitsRun(a) && allDigitsRun(b) {
		a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")

		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	}

	return strings.Compare(a, b)
}

// allDigitsRun reports a run of digits alone.
func allDigitsRun(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsDigit(r) })
}

// compareUnits orders units worst first: by their worst severity, then those that clear
// more alerts, then by their counts, the worst severity's first, then by key. "The 10
// worst" of a repository's units are the first ten of those a batch may take
// (Unit.Batchable) in this order, and so is a batch's first pass.
func compareUnits(a, b *Unit) int {
	return compareWorst(a.Severity, a.Counts, a.Key, b.Severity, b.Counts, b.Key)
}

// compareWorst is compareUnits' order of two units by their worst severities, their counts,
// and their keys, which a unit summed up (UnitSummary) is ordered by too.
func compareWorst(as Severity, ac SeverityCounts, ak string, bs Severity, bc SeverityCounts, bk string) int {
	return cmp.Or(
		cmp.Compare(as.rank(), bs.rank()),
		cmp.Compare(bc.Total(), ac.Total()),
		cmp.Compare(bc.Critical, ac.Critical), cmp.Compare(bc.High, ac.High), cmp.Compare(bc.Medium, ac.Medium),
		cmp.Compare(bc.Low, ac.Low),
		strings.Compare(ak, bk),
	)
}
