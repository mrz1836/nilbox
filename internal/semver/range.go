package semver

import (
	"slices"
	"strings"
)

// Range is a set of versions as GitHub's security advisories write one (an advisory's
// vulnerable version range): comparisons joined by commas, each of which a version in the
// range meets, as in "< 0.31.0", "<= 1.2.3", ">= 1.0.0, < 1.2.3", or "= 0.30.0", and a
// bare version for that version alone. Each comparison is =, <, <=, >, or >=, then a
// version Parse reads, with or without a leading v, a space between them or not (a bare
// MAJOR or MAJOR.MINOR filled in with zeros, as ">= 0" and "< 1.2" are); so a Go
// pseudo-version (v0.0.0-20261105041738-9a61f25f00aa) and a +incompatible version compare
// by precedence, as the go command orders them. The zero Range holds nothing.
type Range struct {
	terms []term
}

// op is one of a range's comparisons.
type op int

// The comparisons a range takes.
const (
	opEqual op = iota
	opLess
	opLessOrEqual
	opGreater
	opGreaterOrEqual
)

// term is one comparison of a range: a version, and how a version in the range compares
// with it.
type term struct {
	op op
	v  Version
}

// ops are the comparisons a term may start with, the longer before the shorter that
// starts it.
func ops() []struct {
	word string
	op   op
} {
	return []struct {
		word string
		op   op
	}{
		{">=", opGreaterOrEqual}, {"<=", opLessOrEqual}, {">", opGreater}, {"<", opLess}, {"=", opEqual},
	}
}

// ParseRange reads a range as GitHub's security advisories write one; ok is false when it
// isn't one. It refuses anything it can't read whole, never guessing: an empty range or an
// empty comparison between commas, another operator (==, !=, ~>, ^, ~), an alternative
// (||), a wildcard (1.2.x, *), a hyphen range (1.0.0 - 2.0.0), and any version Parse
// doesn't read once a bare MAJOR or MAJOR.MINOR is filled in with zeros, so a range that
// can't be read never matches.
func ParseRange(raw string) (Range, bool) {
	if strings.TrimSpace(raw) == "" {
		return Range{}, false
	}

	var out Range

	for part := range strings.SplitSeq(raw, ",") {
		t, ok := parseTerm(strings.TrimSpace(part))
		if !ok {
			return Range{}, false
		}

		out.terms = append(out.terms, t)
	}

	return out, true
}

// parseTerm reads one comparison: an operator, then a version, or a bare version for =.
func parseTerm(part string) (term, bool) {
	t := term{op: opEqual}
	rest := part

	for _, o := range ops() {
		if after, found := strings.CutPrefix(part, o.word); found {
			t.op, rest = o.op, strings.TrimSpace(after)

			break
		}
	}

	if rest == "" || strings.ContainsFunc(rest, isSpace) {
		return term{}, false
	}

	v, ok := Parse(padded(rest))
	if !ok {
		return term{}, false
	}

	t.v = v

	return t, true
}

// padded is a range's version with the parts an advisory may leave off filled in with
// zeros, as in ">= 0" or "< 1.2", which mean 0.0.0 and 1.2.0: a bare MAJOR or MAJOR.MINOR,
// numbers alone, with or without a leading v. Anything else is as it is.
func padded(version string) string {
	core := strings.TrimPrefix(version, "v")
	parts := strings.Split(core, ".")

	if len(parts) > 2 || slices.ContainsFunc(parts, func(p string) bool { return !numeric(p) }) {
		return version
	}

	for len(parts) < 3 {
		parts = append(parts, "0")
	}

	return strings.Join(parts, ".")
}

// isSpace reports a rune a version never holds between its parts.
func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f'
}

// Contains reports whether v is in the range: every comparison of it holds.
func (r Range) Contains(v Version) bool {
	if len(r.terms) == 0 {
		return false
	}

	for _, t := range r.terms {
		if !t.holds(compare(v, t.v)) {
			return false
		}
	}

	return true
}

// holds reports whether a version that compares with t's version as c (-1, 0, or 1) meets
// t.
func (t term) holds(c int) bool {
	switch t.op {
	case opEqual:
		return c == 0
	case opLess:
		return c < 0
	case opLessOrEqual:
		return c <= 0
	case opGreater:
		return c > 0
	case opGreaterOrEqual:
		return c >= 0
	default:
		return false
	}
}

// InRange reports whether version is in rng, as GitHub's security advisories write a
// range (ParseRange); ok is false when either can't be read, and then in is false too, so
// a version or a range that can't be read never matches.
func InRange(version, rng string) (in, ok bool) {
	v, okV := Parse(version)
	r, okR := ParseRange(rng)

	if !okV || !okR {
		return false, false
	}

	return r.Contains(v), true
}
