package secalerts

import (
	"cmp"
	"slices"
	"strings"
)

// A Dependabot card is a package bump: every Dependabot alert of one package of one
// ecosystem, on every repository, whichever advisory raised it, since one bump of the
// package clears them all. lodash's six advisories on four repositories are one card,
// "lodash → 4.17.21", with a row per repository holding every manifest there, and the
// advisories listed in its detail; the same name in npm and in pip are two cards. Code
// scanning keeps a card per rule, and a leaked secret a card of its own.

// Package is a Dependabot card's package: its ecosystem and its name, as its newest alert
// spells them; what the bump moves it to, to clear every advisory of it the card holds
// (patchTo: To, the highest patched version, when each reads as a semantic version, else
// AtLeast, the versions it must reach; NoFix when no advisory has a patched version yet);
// how many of its advisories have none (Unpatched), which a bump to To leaves open; and its
// advisories, worst first, then the newest, then by GHSA ID. AtLeast and Advisories are
// never nil.
type Package struct {
	Ecosystem  string            `json:"ecosystem"`
	Name       string            `json:"name"`
	To         string            `json:"to"`
	AtLeast    []string          `json:"atLeast"`
	NoFix      bool              `json:"noFix"`
	Unpatched  int               `json:"unpatched"`
	Advisories []PackageAdvisory `json:"advisories"`
}

// PackageAdvisory is one advisory of a package card, as its newest alert says it: its GHSA
// ID, CVE IDs, one line, page on GitHub, and first patched version ("" when none is); the
// worst severity of its alerts on the card; and how many alerts of it the card holds, 0
// for one the clones alone raise there (a row of its blast radius). CVEs is never nil.
type PackageAdvisory struct {
	GHSA           string   `json:"ghsa"`
	CVEs           []string `json:"cves"`
	Severity       Severity `json:"severity"`
	Summary        string   `json:"summary"`
	URL            string   `json:"url"`
	PatchedVersion string   `json:"patchedVersion"`
	Alerts         int      `json:"alerts"`
}

// packageGroup is the group of the Dependabot card of package pkg of ecosystem, which its
// key holds after the kind (dependabot:<ecosystem>/<package>): the ecosystem in lower case
// ("" when GitHub names none) and the package as its ecosystem compares names (packageKey:
// PyYAML and pyyaml alike), as a fix unit's key holds them. A slash parts the two, as it
// parts a code scanning card's tool and rule; no GHSA ID holds one, so a key from before
// package cards (dependabot:GHSA-...) is never a package card's.
func packageGroup(ecosystem, pkg string) string {
	return strings.ToLower(ecosystem) + "/" + packageKey(ecosystem, pkg)
}

// alertPackage is a Dependabot alert's package, as its card is keyed by: its own, or, for
// one that names none, its advisory in the package's place, so two such never share a card.
func alertPackage(group string, f fields) string {
	return cmp.Or(f.Package, group)
}

// advisoryOf is one advisory's part of a package card, as it is gathered: its newest alert
// (the first, of those raised at once), its worst severity, and how many alerts of it
// there are.
type advisoryOf struct {
	newest   *shownAlert
	severity Severity
	alerts   int
}

// packageOf is the package card's part of alerts, its Dependabot alerts in one place, and
// of newest, the newest of them: the package, every advisory of it, and the bump that
// clears them (patchTo, from each alert's patched version). A package has few advisories,
// so they are gathered in a list, never a map.
func packageOf(alerts []shownAlert, newest shownAlert) *Package {
	f := newest.row.fields
	out := &Package{Ecosystem: f.Ecosystem, Name: alertPackage(newest.row.group, f)}
	by := make([]advisoryOf, 0, 4)
	patched := make([]string, 0, len(alerts))

	for i := range alerts {
		a := &alerts[i]
		patched = append(patched, a.row.fields.PatchedVersion)

		j := slices.IndexFunc(by, func(got advisoryOf) bool { return got.newest.row.group == a.row.group })
		if j < 0 {
			by = append(by, advisoryOf{newest: a, severity: a.row.severity, alerts: 1})

			continue
		}

		got := &by[j]
		got.alerts++

		if a.newestAt().After(got.newest.newestAt()) {
			got.newest = a
		}

		if a.row.severity.rank() < got.severity.rank() {
			got.severity = a.row.severity
		}
	}

	slices.SortFunc(by, func(a, b advisoryOf) int {
		return cmp.Or(
			cmp.Compare(a.severity.rank(), b.severity.rank()),
			b.newest.newestAt().Compare(a.newest.newestAt()),
			strings.Compare(a.newest.row.group, b.newest.row.group),
		)
	})

	out.Advisories = make([]PackageAdvisory, 0, len(by))
	for _, got := range by {
		out.Advisories = append(out.Advisories,
			packageAdvisory(got.newest.row.group, got.newest.row.fields, got.severity, got.alerts))
	}

	out.To, out.AtLeast, out.NoFix = patchTo(patched)
	out.Unpatched = unpatched(out.Advisories)

	return out
}

// packageAdvisory is the advisory group as f, its newest alert's fields, says it, of
// severity, with alerts alerts on the card.
func packageAdvisory(group string, f fields, severity Severity, alerts int) PackageAdvisory {
	return PackageAdvisory{
		GHSA: group, CVEs: nonNil(f.CVEs), Severity: severity, Summary: f.Summary, URL: f.AdvisoryURL,
		PatchedVersion: f.PatchedVersion, Alerts: alerts,
	}
}

// unpatched is how many of advisories have no patched version yet.
func unpatched(advisories []PackageAdvisory) int {
	n := 0

	for _, a := range advisories {
		if strings.TrimSpace(a.PatchedVersion) == "" {
			n++
		}
	}

	return n
}

// withBump is pkg's bump moved to patched, with what it reached already: patchTo of its To,
// or of what it must reach at least, and patched together is patchTo of every one.
func (pkg *Package) withBump(patched []string) {
	all := make([]string, 0, 1+len(pkg.AtLeast)+len(patched))
	all = append(append(append(all, pkg.To), pkg.AtLeast...), patched...)
	pkg.To, pkg.AtLeast, pkg.NoFix = patchTo(all)
	pkg.Unpatched = unpatched(pkg.Advisories)
}

// cloneRows are, of rows, a package card's (pkg), what its clones alone raise on them (a
// row's Blast, or what its clone raises beside its alerts, Raised) need: each version their
// go.mod files need of a module that provides the package (patched; none of another module,
// which is another package's bump), and every advisory they are raised by (joined).
func cloneRows(pkg *Package, rows []Row) (patched []string, joined map[string]bool) {
	joined = map[string]bool{}

	for _, row := range rows {
		for _, b := range []*Blast{row.Blast, row.Raised} {
			if b != nil {
				patched = append(patched, needs(pkg, b)...)

				for _, ghsa := range b.Advisories {
					joined[ghsa] = true
				}
			}
		}
	}

	return patched, joined
}

// needs are the versions b's go.mod files need of a module that provides pkg's package,
// every one for nil.
func needs(pkg *Package, b *Blast) []string {
	var out []string

	for _, q := range b.Requires {
		if pkg == nil || provides(q.Module, pkg.Name) || samePackage(pkg.Ecosystem, q.Module, pkg.Name) {
			out = append(out, q.PatchedVersion)
		}
	}

	return out
}

// withRadiusAdvisories adds to pkg, a Go package card's, the advisories of radii, the blast
// radii whose rows joined the card (rows), that none of its alerts names (each with no alert
// on the card), after the alerts' of their severity, in radii's order, and has the bump
// reach the version each row's go.mod needs, as a fix unit's does.
func withRadiusAdvisories(pkg *Package, radii []cardRadius, rows []Row) {
	patched, joined := cloneRows(pkg, rows)
	if pkg == nil || len(joined) == 0 {
		return
	}

	known := make(map[string]bool, len(pkg.Advisories))
	for _, a := range pkg.Advisories {
		known[a.GHSA] = true
	}

	for _, c := range radii {
		if joined[c.group] && !known[c.group] {
			pkg.Advisories = append(pkg.Advisories, packageAdvisory(c.group, c.newest.row.fields, c.severity, 0))
		}
	}

	slices.SortStableFunc(pkg.Advisories, func(a, b PackageAdvisory) int {
		return cmp.Compare(a.Severity.rank(), b.Severity.rank())
	})
	pkg.withBump(patched)
}

// narrowPackage is pkg as rows alone show it (narrowCard: one repository's row; the window's
// filter, lib/securityPackage.ts, keeps the same rule for the rows it keeps): only the
// advisories of their alerts and of what their clones alone raise, each with its alerts on
// them, and the bump that clears those, from each advisory's first patched version and each
// version their go.mod files need; nil for nil.
func narrowPackage(pkg *Package, rows ...Row) *Package {
	if pkg == nil {
		return nil
	}

	on := make(map[string]int, len(pkg.Advisories))

	for _, row := range rows {
		for _, a := range row.Alerts {
			on[a.GHSA]++
		}
	}

	patched, joined := cloneRows(pkg, rows)
	for ghsa := range joined {
		on[ghsa] += 0 // theirs, with no alert of it there
	}

	out := *pkg
	out.To, out.AtLeast, out.Advisories = "", nil, make([]PackageAdvisory, 0, len(on))

	for _, a := range pkg.Advisories {
		if n, ok := on[a.GHSA]; ok {
			a.Alerts = n
			out.Advisories = append(out.Advisories, a)
			patched = append(patched, a.PatchedVersion)
		}
	}

	out.withBump(patched)

	return &out
}
