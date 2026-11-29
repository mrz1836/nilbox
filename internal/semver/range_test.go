package semver_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/semver"
)

func TestInRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		rng     string
		version string
		in      bool
	}{
		{"< 0.31.0", "0.30.0", true},
		{"< 0.31.0", "v0.30.0", true},
		{"< 0.31.0", "0.31.0", false},
		{"< 0.31.0", "v0.31.1", false},
		{"< 0.31.0", "0.31.0-rc.1", true},
		{"<= 1.2.3", "1.2.3", true},
		{"<= 1.2.3", "1.2.4", false},
		{"> 1.2.3", "1.2.4", true},
		{"> 1.2.3", "1.2.3", false},
		{">= 1.0.0, < 1.2.3", "1.0.0", true},
		{">= 1.0.0, < 1.2.3", "1.2.2", true},
		{">= 1.0.0, < 1.2.3", "0.9.9", false},
		{">= 1.0.0, < 1.2.3", "1.2.3", false},
		{">=1.0.0,<1.2.3", "1.1.0", true},
		{"= 0.30.0", "0.30.0", true},
		{"= 0.30.0", "v0.30.0", true},
		{"= 0.30.0", "0.30.1", false},
		{"0.30.0", "0.30.0", true},
		{"0.30.0", "0.30.1", false},
		{"< v0.31.0", "0.30.0", true},
		{">= 0.0.1", "0.0.1", true},
		// A Go pseudo-version between two releases orders after the release it builds on,
		// and before the next.
		{"< 0.31.0", "v0.31.1-0.20261105041738-9a61f25f00aa", false},
		{"< 0.31.1", "v0.31.1-0.20261105041738-9a61f25f00aa", true},
		{"< 0.0.0-20220314234659-1baeb6e5ef2f", "v0.0.0-20211215153901-e495a2d5b3d3", true},
		{"< 0.0.0-20220314234659-1baeb6e5ef2f", "v0.0.0-20220315160706-3147a52a75dd", false},
		// A +incompatible version compares by its version alone.
		{"< 2.1.0", "v2.0.0+incompatible", true},
		{">= 2.1.0", "v2.0.0+incompatible", false},
		// A range nothing can meet reads, and holds nothing.
		{">= 2.0.0, < 1.0.0", "1.5.0", false},
		// A bare MAJOR or MAJOR.MINOR in a range is filled in with zeros.
		{">= 0", "0.0.1", true},
		{">= 0", "v0.0.0-20220314234659-1baeb6e5ef2f", false},
		{"< 1.2", "1.1.9", true},
		{"< 1.2", "1.2.0", false},
		{">= v2, < 2.3", "2.2.0", true},
		{"= 3", "3.0.0", true},
	}

	for _, tt := range tests {
		in, ok := semver.InRange(tt.version, tt.rng)
		assert.True(t, ok, "%q in %q reads", tt.version, tt.rng)
		assert.Equal(t, tt.in, in, "%q in %q", tt.version, tt.rng)
	}
}

func TestInRangeRefusesWhatItCantRead(t *testing.T) {
	t.Parallel()

	for _, rng := range []string{
		"", " ", ",", "< 0.31.0,", ", < 0.31.0", "<", "< ", ">=", "== 1.0.0", "==1.0.0", "!= 1.0.0", "~> 1.2",
		"~1.2.3", "^1.2.3", "1.2.x", "*", "1.0.0 - 2.0.0", "< 1.0.0 || >= 2.0.0", "=> 1.0.0", "<> 1.0.0",
		"< 1.2.x", "< 01.2.3", "< 01", "< 1.02", "< 1.2.3-rc.01", "latest", "< 1.0.0 extra", "<\t1 .0.0",
	} {
		_, ok := semver.ParseRange(rng)
		assert.False(t, ok, "%q isn't a range", rng)

		in, ok := semver.InRange("1.0.0", rng)
		assert.False(t, ok, "%q isn't a range", rng)
		assert.False(t, in, "%q never matches", rng)
	}

	for _, version := range []string{"", "dev", "1.2", "v1.2.x", "1.2.3.4", "(devel)"} {
		in, ok := semver.InRange(version, "< 9.0.0")
		assert.False(t, ok, "%q isn't a version", version)
		assert.False(t, in, "%q never matches", version)
	}

	var zero semver.Range

	v, _ := semver.Parse("1.0.0")
	assert.False(t, zero.Contains(v), "the zero range holds nothing")
}

// FuzzInRange checks that any range and version read without a panic, that a range that
// can't be read never holds a version, and that a range written as GitHub writes one, from
// any two versions, holds exactly what comparing with them says.
func FuzzInRange(f *testing.F) {
	for _, seed := range []struct {
		rng, a, b string
		op        int
	}{
		{"< 0.31.0", "0.30.0", "0.31.0", 0},
		{">= 1.0.0, < 1.2.3", "1.0.0", "1.2.3", 1},
		{"= 0.30.0", "v0.30.0", "0.30.0", 2},
		{"0.30.0", "0.0.0-20261105041738-9a61f25f00aa", "2.0.0+incompatible", 3},
		{"~> 1.2", "1.2.3-rc.1", "1.2.3", 4},
		{",", "", "x", 5},
	} {
		f.Add(seed.rng, seed.a, seed.b, seed.op)
	}

	f.Fuzz(func(t *testing.T, rng, a, b string, op int) {
		in, ok := semver.InRange(a, rng)
		if !ok {
			assert.False(t, in, "%q in %q can't be read, so never matches", a, rng)
		}

		if strings.ContainsAny(a+b, " \t\r\n\v\f,") {
			return
		}

		c, ok := semver.Compare(a, b)
		if !ok {
			return
		}

		words := []string{"<", "<=", ">", ">=", "=", ""}
		word := words[((op%len(words))+len(words))%len(words)]
		holds := map[string]bool{"<": c < 0, "<=": c <= 0, ">": c > 0, ">=": c >= 0, "=": c == 0, "": c == 0}

		written := strings.TrimSpace(word + " " + b)

		in, ok = semver.InRange(a, written)
		assert.True(t, ok, "%q reads", written)
		assert.Equal(t, holds[word], in, "%q in %q", a, written)

		both, ok := semver.InRange(a, ">= "+b+", "+written)
		assert.True(t, ok)
		assert.Equal(t, c >= 0 && holds[word], both, "%q in >= %s, %s", a, b, written)
	})
}
