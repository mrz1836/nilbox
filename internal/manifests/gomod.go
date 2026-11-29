package manifests

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/mrz1836/nilbox/internal/semver"
)

// The go.mod directives Deps reads.
const (
	moduleVerb    = "module"
	goVerb        = "go"
	toolchainVerb = "toolchain"
	requireVerb   = "require"
	replaceVerb   = "replace"
	excludeVerb   = "exclude"
)

// replaceArrow splits a replace directive's old module from its new one.
const replaceArrow = "=>"

// GoRequirement is one module a go.mod requires, as the build uses it: its module path,
// the version the build uses (the one required, or the one a replace of the same module
// path names), "" when the go.mod alone can't tell it (a replace by another module or by a
// folder, or an exclude of the version required), and whether every line that requires it
// says // indirect. It is held in memory alone, for the Security tab's blast radius, and
// never stored.
type GoRequirement struct {
	Module   string
	Version  string
	Indirect bool
}

// goMod is what Deps reads of a go.mod: its module path, go directive, and toolchain, how
// many modules it requires directly and indirectly, and each requirement line with the
// replace and exclude directives that change which version the build uses.
type goMod struct {
	module    string
	goVersion string
	toolchain string
	direct    int
	indirect  int

	requires []requireLine
	replaces []replaceLine
	excludes []moduleVersion
}

// moduleVersion is a module path and a version, as go.mod writes them.
type moduleVersion struct {
	path    string
	version string
}

// requireLine is one requirement as its line writes it.
type requireLine struct {
	moduleVersion

	indirect bool
}

// replaceLine is one replace directive: the old module (its version "" for every version
// of it) and the new, a module path and version, or a folder, whose version is "".
type replaceLine struct {
	old moduleVersion
	new moduleVersion
}

// parseGoMod reads a go.mod's module path, go directive, toolchain, requirements,
// replaces, and excludes, the single-line and block forms alike, line by line as go.mod's
// grammar has it, by hand: golang.org/x/mod is no dependency of the app's. A directive it
// doesn't read (retract, tool, godebug, ignore) is skipped, its block too, so a go.mod from
// a newer Go still reads. ok is false for one that names no module.
func parseGoMod(data []byte) (mod goMod, ok bool) {
	block := ""

	for line := range strings.Lines(string(data)) {
		code, comment := splitComment(line)
		fields := strings.Fields(code)

		if block == "" {
			block = mod.directive(fields, comment)
		} else {
			block = mod.inBlock(block, fields, comment)
		}
	}

	return mod, mod.module != ""
}

// directive reads a line outside any block, and returns the verb of the block it opens,
// or "".
func (m *goMod) directive(fields []string, comment string) string {
	if verb, opens := blockStart(fields); opens {
		return verb
	}

	if len(fields) < 2 {
		return ""
	}

	switch fields[0] {
	case moduleVerb:
		if m.module == "" {
			m.module = unquote(fields[1])
		}
	case goVerb:
		m.goVersion = fields[1]
	case toolchainVerb:
		m.toolchain = fields[1]
	case requireVerb, replaceVerb, excludeVerb:
		m.entry(fields[0], fields[1:], comment)
	}

	return ""
}

// inBlock reads a line inside a block of block's, and returns the block still open after
// it, or "" once a line closes it.
func (m *goMod) inBlock(block string, fields []string, comment string) string {
	if len(fields) > 0 && fields[0] == ")" {
		return ""
	}

	m.entry(block, fields, comment)

	return block
}

// entry reads one entry of a require, replace, or exclude directive, single-line or in its
// block; any other verb's is skipped.
func (m *goMod) entry(verb string, fields []string, comment string) {
	switch verb {
	case requireVerb:
		m.require(fields, comment)
	case replaceVerb:
		m.replace(fields)
	case excludeVerb:
		if len(fields) == 2 {
			m.excludes = append(m.excludes, moduleVersion{path: unquote(fields[0]), version: unquote(fields[1])})
		}
	}
}

// require counts a requirement, "<path> <version>", as indirect when its comment says so,
// and keeps it.
func (m *goMod) require(fields []string, comment string) {
	if len(fields) < 2 {
		return
	}

	indirect := comment == "indirect" || strings.HasPrefix(comment, "indirect;")
	if indirect {
		m.indirect++
	} else {
		m.direct++
	}

	if len(fields) == 2 {
		m.requires = append(m.requires, requireLine{path: unquote(fields[0]), version: unquote(fields[1]), indirect: indirect})
	}
}

// replace keeps a replace directive, "<old> [<version>] => <new> [<version>]": the new
// one with a version is a module, without one a folder. A line of another shape is one the
// go command refuses, so it changes nothing and is skipped.
func (m *goMod) replace(fields []string) {
	arrow := slices.Index(fields, replaceArrow)
	if arrow < 1 || arrow > 2 || len(fields)-arrow-1 < 1 || len(fields)-arrow-1 > 2 {
		return
	}

	r := replaceLine{old: moduleVersion{path: unquote(fields[0])}, new: moduleVersion{path: unquote(fields[arrow+1])}}

	if arrow == 2 {
		r.old.version = unquote(fields[1])
	}

	if len(fields)-arrow-1 == 2 {
		r.new.version = unquote(fields[arrow+2])
	}

	m.replaces = append(m.replaces, r)
}

// requirements are the modules the go.mod requires, one each by module path, in the order
// first required, as the build uses them (GoRequirement): a replace naming the version
// required wins over one naming none, as the go command has it; a replace by the same
// module path at another version is the version used, and a replace by another module or
// by a folder, or an exclude of the version required, leaves the version unknown, so it
// never matches a range. A module required on more than one line is used at the highest of
// their versions, as the go command selects it, and at an unknown one when a version of it
// can't be read. A requirement whose version isn't one plain word of at most maxVersion
// runes is kept at an unknown version, so its clone is never read as clean of it; one whose
// path isn't one of at most maxName runes is left out, since no advisory names it. The
// replaces and excludes are indexed once (directives), so each requirement looks its own up
// at once, however long the go.mod.
func (m *goMod) requirements() []GoRequirement {
	return m.resolve(m.index())
}

// resolve is requirements, each looked up in d.
func (m *goMod) resolve(d *directives) []GoRequirement {
	out := []GoRequirement{}
	at := map[string]int{}

	for _, line := range m.requires {
		if !plainGoWord(line.path, maxName) {
			continue
		}

		req := GoRequirement{Module: line.path, Indirect: line.indirect}
		if plainGoWord(line.version, maxVersion) {
			req.Version = d.used(line.moduleVersion)
		}

		i, seen := at[req.Module]
		if !seen {
			at[req.Module] = len(out)
			out = append(out, req)

			continue
		}

		out[i] = higher(out[i], req)
	}

	return out
}

// directives are a go.mod's replaces and excludes, indexed: the last replace naming each old
// module's version (exact), the last naming none, by the old module's path (every), and the
// versions excluded. probes counts the look-ups made in them, which a test holds to the
// requirements' number.
type directives struct {
	exact    map[moduleVersion]replaceLine
	every    map[string]replaceLine
	excluded map[moduleVersion]bool
	probes   int
}

// index indexes m's replaces and excludes, a later replace of the same old module winning,
// as the go command reads them.
func (m *goMod) index() *directives {
	d := &directives{
		exact: map[moduleVersion]replaceLine{}, every: map[string]replaceLine{}, excluded: map[moduleVersion]bool{},
	}

	for _, r := range m.replaces {
		if r.old.version == "" {
			d.every[r.old.path] = r
		} else {
			d.exact[r.old] = r
		}
	}

	for _, e := range m.excludes {
		d.excluded[e] = true
	}

	return d
}

// used is the version the build uses of mv, a requirement: mv's own, or a replace's, ""
// when the go.mod alone can't tell it.
func (d *directives) used(mv moduleVersion) string {
	d.probes++

	if d.excluded[mv] {
		return ""
	}

	r, replaced := d.replacement(mv)

	switch {
	case !replaced:
		return mv.version
	case r.new.version == "" || r.new.path != mv.path || !plainGoWord(r.new.version, maxVersion):
		return "" // a folder, or another module: what it holds isn't in the go.mod
	default:
		return r.new.version
	}
}

// replacement is the replace that applies to mv: the one naming its version, else the one
// naming none.
func (d *directives) replacement(mv moduleVersion) (replaceLine, bool) {
	if r, ok := d.exact[mv]; ok {
		return r, true
	}

	r, ok := d.every[mv.path]

	return r, ok
}

// higher is the one of a and b, the same module required on two lines, the build uses:
// the higher version, unknown when either is; indirect only when both say so.
func higher(a, b GoRequirement) GoRequirement {
	out := a
	out.Indirect = a.Indirect && b.Indirect

	c, ok := semver.Compare(a.Version, b.Version)

	switch {
	case !ok:
		out.Version = ""
	case c < 0:
		out.Version = b.Version
	}

	return out
}

// plainGoWord reports a module path or a version a requirement may hold: at most n runes
// of printable text, with no space.
func plainGoWord(word string, n int) bool {
	if word == "" || len([]rune(word)) > n {
		return false
	}

	return !strings.ContainsFunc(word, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) })
}

// blockStart reports a line that opens a block, "<verb> (" or "<verb>(", and its verb.
func blockStart(fields []string) (string, bool) {
	switch {
	case len(fields) == 2 && fields[1] == "(":
		return fields[0], true
	case len(fields) == 1 && len(fields[0]) > 1 && strings.HasSuffix(fields[0], "("):
		return strings.TrimSuffix(fields[0], "("), true
	default:
		return "", false
	}
}

// splitComment splits a go.mod line at its comment: the code before "//", and the
// comment's text after it, trimmed.
func splitComment(line string) (code, comment string) {
	code, comment, _ = strings.Cut(line, "//")

	return code, strings.TrimSpace(comment)
}

// unquote returns a go.mod word without its quotes, when it is a quoted string.
func unquote(word string) string {
	if s, err := strconv.Unquote(word); err == nil {
		return s
	}

	return word
}
