package secalerts

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// What the Fix dialog of one repository reads as it opens (RepoFixPlan): the repository's
// fix units, each with its alerts and what is already happening about it, and how many a
// batch may take in each scope the dialog offers; and what a launch of many units in one
// session checks first (PlanBatch). A repository's card lists its units summed up
// (UnitSummary), never their alerts one by one. Both read what the view is built from,
// and ask GitHub nothing.

// FixPlan is one repository's fix units, as the Fix dialog shows them.
type FixPlan struct {
	// Enabled is the switch: off, the plan holds no unit. Samples reports sample alerts
	// standing in for the user's own (View.Samples).
	Enabled bool `json:"enabled"`
	Samples bool `json:"samples"`

	// Owner and Name are its repository, as asked for, and RepoKey the repository's key.
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoKey string `json:"repoKey"`

	// Units are the repository's fix units, worst first (compareUnits): those of its open
	// alerts the user's triage leaves in the open list, and the rows the clones alone raise
	// there that join their card in it. Never nil.
	Units []Unit `json:"units"`

	// Scopes counts, for each scope the dialog offers, the units it ticks for it to start
	// (Unit.Ticked) and the alerts they clear.
	Scopes FixScopes `json:"scopes"`

	// Next is the next pass the repository offers, its last batch's pull request merged
	// with units still to do and no batch under way there (passes.go), which "Fix the next
	// 10…" opens the dialog on; null for none.
	Next *NextPass `json:"next"`
}

// FixScopes counts, in each scope the Fix dialog offers, the units it ticks for it to start
// (Unit.Ticked: a batch may take them, and they are to do or Dependabot couldn't, never a
// unit of clone rows that may already be fixed, which the user may tick), and the alerts
// they clear, so "Fix N in one session" is what is ticked: every one; those whose worst is
// critical or high; those not only on development dependencies (code scanning's included);
// Dependabot's (the clone rows' included); and code scanning's.
type FixScopes struct {
	All          ScopeCount `json:"all"`
	CriticalHigh ScopeCount `json:"criticalHigh"`
	Runtime      ScopeCount `json:"runtime"`
	Dependabot   ScopeCount `json:"dependabot"`
	CodeScanning ScopeCount `json:"codeScanning"`
}

// ScopeCount is how many units a scope holds, and how many alerts they clear.
type ScopeCount struct {
	Units  int `json:"units"`
	Alerts int `json:"alerts"`
}

// plus is c with u, a unit, more.
func (c ScopeCount) plus(u Unit) ScopeCount {
	return ScopeCount{Units: c.Units + 1, Alerts: c.Alerts + u.Counts.Total()}
}

// scopesOf counts units, a repository's, in each scope (FixScopes): those the Fix dialog
// ticks alone.
func scopesOf(units []Unit) FixScopes {
	var out FixScopes

	for _, u := range units {
		if !u.Ticked {
			continue
		}

		out.All = out.All.plus(u)

		if u.Severity == SeverityCritical || u.Severity == SeverityHigh {
			out.CriticalHigh = out.CriticalHigh.plus(u)
		}

		if u.Scope != ScopeDevelopment {
			out.Runtime = out.Runtime.plus(u)
		}

		switch u.Kind {
		case KindDependabot:
			out.Dependabot = out.Dependabot.plus(u)
		case KindCodeScanning:
			out.CodeScanning = out.CodeScanning.plus(u)
		case KindSecretScanning:
		}
	}

	return out
}

// RepoFixPlan returns the fix units of the repository name (owner/name), each with its
// alerts and what is already happening about it, worst first, and how many a batch may
// take in each scope: what the Fix dialog of a repository shows as it opens, which the
// window reads through the bindings. A repository the sweep doesn't read has none. It asks
// GitHub nothing. While the switch is off, the plan holds nothing.
func (s *Service) RepoFixPlan(ctx context.Context, name string) (FixPlan, error) {
	r, err := repo.Parse(name)
	if err != nil {
		return FixPlan{}, uierr.New("That repository isn't on the Security tab.", fmt.Errorf("%w: %w", ErrBadRepository, err))
	}

	s.swap.RLock()
	defer s.swap.RUnlock()

	plan := FixPlan{Samples: s.sample, Owner: r.Owner, Name: r.Repo, RepoKey: r.Key(), Units: []Unit{}}

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return plan, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return plan, nil
	}

	grouped, p, err := s.repoUnits(ctx, cfg, r)
	if err != nil {
		return plan, err
	}

	plan.Enabled, plan.Units = true, statedUnits(grouped, p)
	plan.Scopes, plan.Next = scopesOf(plan.Units), p.facts.nextPass(r.Key(), plan.Units)

	return plan, nil
}

// ErrBadRepository is returned for a fix plan of a name that is no repository's
// (owner/name).
var ErrBadRepository = errors.New("not a repository's name")

// PlanBatch checks a batch of the fix units keys (Unit.Key), asked for on the repository
// name (owner/name) on s, against its units as they are now (RepoFixPlan), and returns it
// worst first, or a worded error (planBatch): never a leaked secret, never a bump with no
// fix released, never a sample repository's (as RecordFix refuses one), and 1 to BatchMost
// still to do; a unit something already handles, or no longer open there, is left out, and
// the batch says why. It asks GitHub nothing.
//
// It is a function, not a bound method, so the window never reaches it, as RecordFix: a
// launch of many fixes in one session checks its batch with it, from Go.
func PlanBatch(ctx context.Context, s *Service, name string, keys []string) (Batch, error) {
	if _, err := batchKeys(keys); err != nil {
		return Batch{}, err
	}

	plan, err := batchPlan(ctx, s, name)
	if err != nil {
		return Batch{}, err
	}

	return planBatch(repo.Name{Owner: plan.Owner, Repo: plan.Name}, plan.Units, keys)
}

// BatchOfAlerts checks a batch of the fix units that clear the alerts keys (Alert.Key, or
// Blast.Key for a row the clones alone raise), asked for on the repository name
// (owner/name) on s, as PlanBatch checks one of units: each unit that holds one of them,
// whole, so a launch of the alerts of the units ticked takes the units as they are now. An
// alert no unit holds any more (closed, snoozed, or dismissed since, or another
// repository's) is left out and said so (LeftOut, keyed by the alert), and none at all is
// refused, in words. It asks GitHub nothing.
//
// It is a function, not a bound method, so the window never reaches it: a launch of many
// alerts of one repository in one session reads its units with it, from Go.
func BatchOfAlerts(ctx context.Context, s *Service, name string, keys []string) (Batch, error) {
	plan, err := batchPlan(ctx, s, name)
	if err != nil {
		return Batch{}, err
	}

	r := repo.Name{Owner: plan.Owner, Repo: plan.Name}

	units, gone := unitsHolding(plan.Units, keys)
	if len(units) == 0 && len(keys) == 0 {
		return Batch{}, uierr.New("Tick at least one fix.", fmt.Errorf("%w: no alert", ErrBadBatch))
	}

	if len(units) == 0 {
		return Batch{}, uierr.New(fmt.Sprintf("None of the alerts asked for is open on %s any more: look at it again.", r),
			fmt.Errorf("%w: no alert asked for is open on %s", ErrBadBatch, r))
	}

	b, err := planBatch(r, plan.Units, units)
	if err != nil {
		return Batch{}, err
	}

	b.LeftOut = append(b.LeftOut, gone...)

	return b, nil
}

// unitsHolding are the keys of the units among units that hold one of the alerts keys,
// each once, in the order the alerts were asked; and an alert no unit holds, left out, each
// once.
func unitsHolding(units []Unit, keys []string) ([]string, []LeftOut) {
	holder := map[string]string{}

	for _, u := range units {
		for _, a := range u.Alerts {
			holder[a.Key] = u.Key
		}

		for _, c := range u.Clones {
			holder[c.Blast.Key] = u.Key
		}
	}

	var (
		out  []string
		gone []LeftOut
	)

	for _, key := range keys {
		unit, ok := holder[key]

		switch {
		case !ok && !slices.ContainsFunc(gone, func(l LeftOut) bool { return l.Key == key }):
			gone = append(gone, LeftOut{
				Key: key, Gone: true, Reason: "It isn't open here any more: closed, snoozed, or dismissed since.",
			})
		case ok && !slices.Contains(out, unit):
			out = append(out, unit)
		}
	}

	return out, gone
}

// batchPlan is the fix plan of the repository name on s a batch is checked against, or a
// worded error while the switch is off or a source stands in, whose alerts are samples.
func batchPlan(ctx context.Context, s *Service, name string) (FixPlan, error) {
	plan, err := s.RepoFixPlan(ctx, name)
	if err != nil {
		return FixPlan{}, err
	}

	switch {
	case !plan.Enabled:
		return FixPlan{}, uierr.New("Security alerts are off, so there is nothing to fix.",
			fmt.Errorf("%w: the switch is off", ErrBadBatch))
	case plan.Samples:
		return FixPlan{}, uierr.New("Fix is off on sample alerts: their repositories are samples, not yours.",
			fmt.Errorf("%w: a batch on %s", ErrSampleRepository, plan.RepoKey))
	}

	return plan, nil
}

// repoUnits reads, with cfg the settings as read, what the view is built from, and groups
// r's open alerts that the user's triage leaves in the open list, and the rows the clones
// alone raise there that join their card in it, into units (groupUnits), with what places
// them (placing), Autopilot read for the pull requests they relate to alone. The caller
// holds s.swap to read.
func (s *Service) repoUnits(ctx context.Context, cfg securityprefs.Config, r repo.Name) ([]groupedUnit, placing, error) {
	read, err := s.repoAlertsIn(ctx, cfg, r, placeOpen)
	if err != nil {
		return nil, placing{}, err
	}

	p := read.p
	radii := openRadii(read.all, r.Key(), p)

	related := slices.Clone(read.alerts)
	for _, rr := range radii {
		related = append(related, rr.row.alert(rr.c))
	}

	p.facts.routines = s.readRoutines(ctx, read.src.routines, p.facts.relatedItems(related))

	return groupUnits(read.alerts, radii), p, nil
}

// repoAlerts are a repository's alerts in one list (alerts), as the view places them: every
// alert it decoded (all), what it was built from (src), and what placed them (p).
type repoAlerts struct {
	alerts, all []shownAlert
	src         *viewSource
	p           placing
}

// repoAlertsIn reads, with cfg the settings as read, what the view is built from, and the
// alerts of r that the user's triage puts in the place at, with what places them. The caller
// holds s.swap to read.
func (s *Service) repoAlertsIn(ctx context.Context, cfg securityprefs.Config, r repo.Name, at place) (repoAlerts, error) {
	src, err := s.readViewSource(ctx, cfg, "")
	if err != nil {
		return repoAlerts{}, err
	}

	now := s.now()

	parts, err := s.decodeView(src, s.readSessions(ctx), now)
	if err != nil {
		return repoAlerts{}, err
	}

	p := placing{
		caps: parts.caps, triage: parts.triage, rules: src.rules, now: now, facts: parts.facts,
		generic: src.cfg.GenericSecrets, dirs: src.dirs, repos: map[string]repoFacts{},
	}
	p.radii = p.withoutReposSetAside(parts.radii)

	key := r.Key()
	out := repoAlerts{all: parts.alerts, src: src, p: p}

	for _, a := range parts.alerts {
		if a.repoKey() == key && p.placeOf(a) == at {
			out.alerts = append(out.alerts, a)
		}
	}

	return out, nil
}

// UnitAlerts lists the alerts of the fix unit keyed key (Unit.Key) on the repository name
// (owner/name), as the list tab holds them, worst first, then by number, each with its page
// on GitHub: what a repository's card's line only counts (UnitSummary.AlertCount), for the
// menu of them its line opens. None for a unit no longer in the list, or while the tab is
// off. It reads what the sweep stored and asks GitHub nothing.
func (s *Service) UnitAlerts(ctx context.Context, name string, tab Tab, key string) ([]UnitAlert, error) {
	r, err := repo.Parse(name)
	if err != nil {
		return []UnitAlert{}, uierr.New("That repository isn't on the Security tab.", fmt.Errorf("%w: %w", ErrBadRepository, err))
	}

	at, ok := tab.place()
	if !ok {
		return []UnitAlert{}, uierr.New("That list isn't one of the Security tab's.", fmt.Errorf("%w: %q", ErrBadTab, tab))
	}

	s.swap.RLock()
	defer s.swap.RUnlock()

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return []UnitAlert{}, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return []UnitAlert{}, nil
	}

	read, err := s.repoAlertsIn(ctx, cfg, r, at)
	if err != nil {
		return []UnitAlert{}, err
	}

	// The clones' rows raise no alert, so a unit's alerts, and its key, are its alerts' alone.
	for _, g := range groupUnits(read.alerts, nil) {
		if g.unit.Key == key {
			return g.unit.Alerts, nil
		}
	}

	return []UnitAlert{}, nil
}

// ErrBadTab is returned for a list that is none of the Security tab's (Tab).
var ErrBadTab = errors.New("not one of the Security tab's lists")

// openRadii are the rows the clones alone raise on the repository keyed key, among p's
// blast radii, that join their card in the open list (radiusPlace), each card's in the order
// of its advisories, alerts being every open alert, which say where each advisory's alerts
// on each card are; but a row whose alert GitHub closed, its clone behind, which is no unit
// (groupUnits).
func openRadii(alerts []shownAlert, key string, p placing) []unitRadius {
	if len(p.radii) == 0 {
		return nil
	}

	in := radiusCardPlaces(alerts, p)
	byCard := radiiByCard(p.radii)

	var out []unitRadius

	for _, card := range slices.Sorted(maps.Keys(byCard)) {
		for _, c := range byCard[card] {
			at := radiusAt(card, c.group)
			if got, ok := radiusPlace(card, in[at], p); ok && got == placeOpen {
				out = append(out, radiusRowsOn(&c, key)...)
			}
		}
	}

	return out
}

// radiusRowsOn are the rows of c, an advisory's blast radius, on the repository keyed key,
// but one whose alert GitHub closed, its clone behind.
func radiusRowsOn(c *cardRadius, key string) []unitRadius {
	var out []unitRadius

	for _, row := range c.rows {
		if row.repo.Key() == key && !row.behind && len(row.hits) > 0 {
			out = append(out, unitRadius{card: c.key, c: c, row: row})
		}
	}

	return out
}

// radiusCardPlaces are the places the user's triage puts the alerts of each advisory with a
// blast radius in p on each card, by radiusAt, among alerts, every open alert.
func radiusCardPlaces(alerts []shownAlert, p placing) map[string][3]bool {
	out := map[string][3]bool{}

	for _, a := range alerts {
		if _, ok := p.radii[a.row.group]; !ok || a.kind != KindDependabot {
			continue
		}

		k := radiusAt(a.cardKey(), a.row.group)
		at := out[k]
		at[p.placeOf(a)] = true
		out[k] = at
	}

	return out
}

// UnitSummary is a fix unit as a repository's card lists it: what it changes, how many
// alerts it clears and how bad they are, and what is already happening about it, never its
// alerts one by one, which the Fix dialog reads as it opens (RepoFixPlan). Each field is the
// unit's (Unit), but for the counts that stand in for its lists.
type UnitSummary struct {
	Key   string `json:"key"`
	Kind  Kind   `json:"kind"`
	Label string `json:"label"`

	// Group names the group a repository's card lists it under (unitGroup): Dependabot's by
	// ecosystem and manifest, code scanning's by tool, and the leaked secrets together.
	Group string `json:"group"`

	// Card is the key of the card by fix its alerts are on (Card.Key), which Also in opens in
	// the fix lens, and AlsoIn on how many other repositories that card holds a unit in the
	// same list: where the same fix is needed too. Both are the view's, "" and 0 on a unit
	// the Fix dialog reads.
	Card   string `json:"card"`
	AlsoIn int    `json:"alsoIn"`

	Ecosystem string   `json:"ecosystem"`
	Package   string   `json:"package"`
	Manifest  string   `json:"manifest"`
	Manifests []string `json:"manifests"`
	Requires  string   `json:"requires"`
	Scope     Scope    `json:"scope"`
	To        string   `json:"to"`
	AtLeast   []string `json:"atLeast"`
	NoFix     bool     `json:"noFix"`
	Unpatched int      `json:"unpatched"`

	// Places is how many places a code scanning unit's alerts point at, and FileCount in
	// how many files (Unit.Files).
	Tool      string `json:"tool"`
	Rule      string `json:"rule"`
	RuleName  string `json:"ruleName"`
	Places    int    `json:"places"`
	FileCount int    `json:"fileCount"`

	// IDs are the GHSA IDs of the advisories it clears and those the clones alone raise on
	// it, and its alerts' CVE IDs, A to Z, each once, never nil: the IDs the window's filter
	// finds a fix by, as it finds a card by fix's rows by them (unitIDs).
	IDs []string `json:"ids"`

	SecretType     string    `json:"secretType"`
	SecretTypeName string    `json:"secretTypeName"`
	Where          *Location `json:"where"`

	// URL is its page on GitHub (Unit.URL), which its line's name opens: its worst alert's,
	// the one alert of most, so the line opens the alert itself.
	URL string `json:"url"`

	// AlertCount is how many alerts it clears (Unit.Alerts), Counts those by severity, and
	// CloneCount how many advisories the clones alone raise on it (Unit.Clones), which are
	// never counted as alerts. OldestAt and OldestCriticalAt are the Unit's.
	AlertCount       int            `json:"alertCount"`
	CloneCount       int            `json:"cloneCount"`
	Counts           SeverityCounts `json:"counts"`
	Severity         Severity       `json:"severity"`
	OldestAt         string         `json:"oldestAt"`
	OldestCriticalAt string         `json:"oldestCriticalAt"`

	State      RowState  `json:"state"`
	Context    Context   `json:"context"`
	Partly     []Context `json:"partly"`
	ClaimedBy  string    `json:"claimedBy"`
	DoneIn     string    `json:"doneIn"`
	ReleasedBy string    `json:"releasedBy"`
	Reason     string    `json:"reason"`

	// StillWaiting reports a unit waiting for GitHub WaitingFor (a day) after its related
	// pull request merged, as a row says it (Row.StillWaiting), and Pulls the numbers of the
	// pull requests open about it, each once, never nil, not only the one its state names:
	// both the view's, false and none on a unit the Fix dialog reads.
	StillWaiting bool  `json:"stillWaiting"`
	Pulls        []int `json:"pulls"`

	Batchable bool `json:"batchable"`
	Ticked    bool `json:"ticked"`
}

// Summary is u as a repository's card lists it, its lists of alerts, places, and clone
// rows counted.
func (u Unit) Summary() UnitSummary {
	sum := unitSummaryOf(&u, len(u.Alerts), len(u.Clones))
	sum.IDs = unitIDs(u)

	return sum
}

// unitSummaryOf is u summed up, alerts and clones being how many alerts it clears and how many rows
// the clones raise on it, which a unit built to be summed up lists none of (buildUnitOf), so
// its IDs are left to the caller, which knows its alerts.
func unitSummaryOf(u *Unit, alerts, clones int) UnitSummary {
	return UnitSummary{
		Key: u.Key, Kind: u.Kind, Label: u.Label, Group: unitGroup(u),
		Ecosystem: u.Ecosystem, Package: u.Package, Manifest: u.Manifest, Manifests: slices.Clone(nonNil(u.Manifests)),
		Requires: u.Requires, Scope: u.Scope,
		To: u.To, AtLeast: slices.Clone(nonNil(u.AtLeast)), NoFix: u.NoFix, Unpatched: u.Unpatched,
		Tool: u.Tool, Rule: u.Rule, RuleName: u.RuleName, Places: u.Places, FileCount: len(u.Files),
		IDs:        []string{},
		SecretType: u.SecretType, SecretTypeName: u.SecretTypeName, Where: u.Where, URL: u.URL,
		AlertCount: alerts, CloneCount: clones, Counts: u.Counts, Severity: u.Severity,
		OldestAt: u.OldestAt, OldestCriticalAt: u.OldestCriticalAt, State: u.State, Context: u.Context,
		Partly: append([]Context{}, u.Partly...),
		Pulls:  []int{}, ClaimedBy: u.ClaimedBy, DoneIn: u.DoneIn, ReleasedBy: u.ReleasedBy, Reason: u.Reason,
		Batchable: u.Batchable, Ticked: u.Ticked,
	}
}

// unitIDs are the advisory IDs of u, its alerts and clone rows listed (UnitSummary.IDs): its
// alerts' GHSA and CVE IDs and its clone rows' GHSA IDs, A to Z, each once, never nil.
func unitIDs(u Unit) []string {
	ids := make([]string, 0, len(u.Alerts)+len(u.Clones))

	for _, a := range u.Alerts {
		if a.GHSA != "" {
			ids = append(ids, a.GHSA)
		}

		ids = append(ids, a.CVEs...)
	}

	for _, c := range u.Clones {
		ids = append(ids, c.GHSA)
	}

	slices.Sort(ids)

	return slices.Compact(ids)
}

// memberIDs are the advisory IDs of a unit's alerts and the rows the clones raise on it, as
// unitIDs reads them from its lists: each Dependabot alert's GHSA and CVE IDs and each clone
// row's GHSA ID, A to Z, each once, never nil.
func memberIDs(alerts []shownAlert, radii []unitRadius) []string {
	ids := make([]string, 0, len(alerts)+len(radii))

	for i := range alerts {
		if a := &alerts[i]; a.kind == KindDependabot {
			if a.row.group != "" {
				ids = append(ids, a.row.group)
			}

			ids = append(ids, a.row.fields.CVEs...)
		}
	}

	for _, r := range radii {
		ids = append(ids, r.c.group)
	}

	slices.Sort(ids)

	return slices.Compact(ids)
}

// summaries are units as a repository's card lists them, in their order, never nil.
func summaries(units []Unit) []UnitSummary {
	out := make([]UnitSummary, 0, len(units))
	for _, u := range units {
		out = append(out, u.Summary())
	}

	return out
}
