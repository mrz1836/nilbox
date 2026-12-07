package prompts

import (
	"cmp"
	"strconv"
	"strings"
	"text/template/parse"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// A batch is one session that fixes many fix units of one repository, each the change that
// clears some of its security alerts: a Dependabot bump of a package in a manifest, or a
// code scanning rule fixed wherever it points. A prompt for security alerts that uses
// {{.FixUnits}} is a batch prompt (Prompt.Batch): its launch fills that variable in with the
// units, worst first, which print as a checklist, one line each, so the agent shows it under
// fixlist.Marker and ticks each line as it goes. No other alert's value is set in a batch:
// it fixes many alerts at once.

// fixUnitsVar is the variable a batch prompt fills its checklist in with.
const fixUnitsVar = "FixUnits"

// Text limits for a fix unit's line.
const (
	// maxUnitTextRunes caps each text of a unit: a package, a manifest, a rule, a file.
	maxUnitTextRunes = 120

	// maxUnitLineRunes and maxUnitLineBytes cap a unit's whole line, so the agent's reason
	// for a line it leaves undone still fits the checklist's item (fixlist's 500 runes), and
	// 50 units (fixlist.MaxItems) fill a prompt well within its 64 KB.
	maxUnitLineRunes = 300
	maxUnitLineBytes = 600

	// maxUnitFiles is how many of a code scanning unit's files its line names.
	maxUnitFiles = 3

	// maxUnitVersions is how many of a bump's versions its line names when they don't
	// compare (FixUnit.AtLeast).
	maxUnitVersions = 4
)

// FixUnit is one fix unit of a batch, as its checklist's line names it: the kind of alert
// it clears, the worst severity of what it clears, how many alerts it clears and how many
// advisories the clones alone raise on it (never counted as alerts); for a Dependabot unit,
// the package, its ecosystem, the manifest its bump changes, and the version it moves to
// (To), or, when the versions don't compare, each version it must reach (AtLeast); for a
// code scanning unit, the rule, its tool, how many places it points at, and in which files.
// Every text is plain, one line once sanitized.
type FixUnit struct {
	Kind     AlertKind
	Severity string
	Alerts   int
	Clones   int

	Package   string
	Ecosystem string
	Manifest  string
	To        string
	AtLeast   []string

	Rule   string
	Tool   string
	Places int
	Files  []string
}

// FixUnits are the fix units of a batch, worst first, which {{.FixUnits}} prints as the
// checklist: one GitHub task list item per unit, tagged [U1], [U2], and on in their order,
// as in "- [ ] [U1] Bump lodash (npm) in web/package.json to 4.17.21 — 6 alerts, worst
// high".
type FixUnits []FixUnit

// String prints u as the checklist, one line per unit, with no newline after the last.
func (u FixUnits) String() string {
	lines := make([]string, 0, len(u))

	for i, unit := range u {
		lines = append(lines, "- [ ] [U"+strconv.Itoa(i+1)+"] "+unit.line())
	}

	return strings.Join(lines, "\n")
}

// WithFixUnits sets the units a batch's launch fills its prompt in with.
func (d Data) WithFixUnits(units FixUnits) Data {
	d.FixUnits = units

	return d
}

// line is u's line on the checklist, without its box and tag: what changes, then what it
// clears, within maxUnitLineRunes and maxUnitLineBytes.
func (u FixUnit) line() string {
	return clipBytes(textutil.Clip(u.change()+" — "+u.clears(), maxUnitLineRunes), maxUnitLineBytes)
}

// change says what u changes: the package's bump, or the rule's fix.
func (u FixUnit) change() string {
	if u.Kind == AlertCodeScanning {
		return u.ruleFix()
	}

	var b strings.Builder

	b.WriteString("Bump " + cmp.Or(u.Package, "the package"))

	if u.Ecosystem != "" {
		b.WriteString(" (" + u.Ecosystem + ")")
	}

	if u.Manifest != "" {
		b.WriteString(" in " + u.Manifest)
	}

	switch {
	case u.To != "":
		b.WriteString(" to " + u.To)
	case len(u.AtLeast) > 0:
		b.WriteString(" to at least each of " + firstOf(u.AtLeast, maxUnitVersions))
	default:
		b.WriteString(" past the versions its advisories cover")
	}

	return b.String()
}

// ruleFix says what u, a code scanning unit, changes: its rule, where it points.
func (u FixUnit) ruleFix() string {
	var b strings.Builder

	b.WriteString("Fix " + cmp.Or(u.Rule, "the code scanning rule"))

	if u.Tool != "" {
		b.WriteString(" (" + u.Tool + ")")
	}

	if u.Places > 0 {
		b.WriteString(" at " + count(u.Places, "place", "places"))
	}

	if len(u.Files) > 0 {
		b.WriteString(" in " + count(len(u.Files), "file", "files") + ": " + firstOf(u.Files, maxUnitFiles))
	}

	return b.String()
}

// clears says what u clears: its alerts and the advisories the clones alone raise, and the
// worst of them.
func (u FixUnit) clears() string {
	var parts []string

	if u.Alerts > 0 {
		parts = append(parts, count(u.Alerts, "alert", "alerts"))
	}

	if u.Clones > 0 {
		parts = append(parts, count(u.Clones, "advisory", "advisories")+" the clones raise")
	}

	out := textutil.Series(parts)

	switch {
	case out == "":
		out = "no alert"
	case u.Alerts == 0:
		out += ", no alert on GitHub"
	}

	if u.Severity != "" {
		out += ", worst " + u.Severity
	}

	return out
}

// sanitized returns u with each unit's texts one plain line within its limit (unitText),
// and its counts never below zero; nil for none.
func (u FixUnits) sanitized() FixUnits {
	if len(u) == 0 {
		return nil
	}

	out := make(FixUnits, len(u))

	for i, unit := range u {
		for _, field := range []*string{
			&unit.Severity, &unit.Package, &unit.Ecosystem, &unit.Manifest, &unit.To, &unit.Rule, &unit.Tool,
		} {
			*field = unitText(*field)
		}

		unit.Kind = AlertKind(unitText(string(unit.Kind)))
		unit.AtLeast, unit.Files = unitTexts(unit.AtLeast), unitTexts(unit.Files)
		unit.Alerts, unit.Clones, unit.Places = max(unit.Alerts, 0), max(unit.Clones, 0), max(unit.Places, 0)
		out[i] = unit
	}

	return out
}

// unitText is s, one of a unit's texts, a repository's own words (a package, a rule, a
// file), as one plain line (sanitizeLine) with nothing the checklist's reader takes as the
// list's own (fixlist.Inert: no marker, no "for the author" after a dash, no box nor unit
// tag), so no name can tick a line, leave it for the author, or end the list, cut to
// maxUnitTextRunes.
func unitText(s string) string {
	return textutil.Clip(fixlist.Inert(sanitizeLine(s)), maxUnitTextRunes)
}

// unitTexts are texts, each unitText, in order; nil for none.
func unitTexts(texts []string) []string {
	if len(texts) == 0 {
		return nil
	}

	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = unitText(s)
	}

	return out
}

// firstOf names the first most of items, in order, and how many more there are, as in
// "a.go, b.go, c.go, and 3 more".
func firstOf(items []string, most int) string {
	if len(items) <= most {
		return textutil.Series(items)
	}

	return strings.Join(items[:most], ", ") + ", and " + strconv.Itoa(len(items)-most) + " more"
}

// count is n with its noun, one or other.
func count(n int, one, other string) string {
	if n == 1 {
		return "1 " + one
	}

	return strconv.Itoa(n) + " " + other
}

// clipBytes is s cut, at a rune's boundary, to at most limit bytes, with an ellipsis when
// cut.
func clipBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}

	const ellipsis = "…"

	cut := limit - len(ellipsis)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return strings.TrimRight(s[:cut], " ") + ellipsis
}

// BatchTask is the task of a batch on the repository name on day (YYYYMMDD, the user's):
// sec-<slug>-<day>, the slug naming the repository (AlertSlug's rules, a repository's name
// for a package's), the base of the batch's worktree's name, as AlertTask is a fix's.
func BatchTask(name repo.Name, day string) string {
	return alertTaskPrefix + slugOf(name.Repo) + "-" + day
}

// UsesFixUnits reports whether body, a prompt's text, uses {{.FixUnits}} (or $.FixUnits)
// anywhere, as a batch prompt does; false for a text that doesn't parse.
func UsesFixUnits(body string) bool {
	tmpl, err := newTemplate().Parse(body)
	if err != nil {
		return false
	}

	return usesField(tmpl.Root, fixUnitsVar)
}

// usesField reports whether the node n, or any node under it, names the variable name.
func usesField(n parse.Node, name string) bool {
	switch n := n.(type) {
	case *parse.ListNode:
		return n != nil && anyUses(n.Nodes, name)
	case *parse.ActionNode:
		return usesField(n.Pipe, name)
	case *parse.IfNode:
		return usesBranch(&n.BranchNode, name)
	case *parse.WithNode:
		return usesBranch(&n.BranchNode, name)
	case *parse.RangeNode:
		return usesBranch(&n.BranchNode, name)
	default:
		return argUses(n, name)
	}
}

// argUses reports whether n, an argument of a command, or a pipeline of them, names the
// variable name.
func argUses(n parse.Node, name string) bool {
	switch n := n.(type) {
	case *parse.PipeNode:
		return n != nil && pipeUses(n, name)
	case *parse.FieldNode:
		return len(n.Ident) > 0 && n.Ident[0] == name
	case *parse.VariableNode:
		return len(n.Ident) > 1 && n.Ident[0] == "$" && n.Ident[1] == name
	case *parse.ChainNode:
		return usesField(n.Node, name)
	default:
		return false
	}
}

// usesBranch reports whether an {{if}}, {{with}}, or {{range}} names the variable name.
func usesBranch(b *parse.BranchNode, name string) bool {
	return usesField(b.Pipe, name) || usesField(b.List, name) || usesField(b.ElseList, name)
}

// pipeUses reports whether any argument of any command of p names the variable name.
func pipeUses(p *parse.PipeNode, name string) bool {
	for _, cmd := range p.Cmds {
		if anyUses(cmd.Args, name) {
			return true
		}
	}

	return false
}

// anyUses reports whether any of nodes names the variable name.
func anyUses(nodes []parse.Node, name string) bool {
	for _, n := range nodes {
		if usesField(n, name) {
			return true
		}
	}

	return false
}
