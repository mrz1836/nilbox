package advisories

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// fixedIn is the first version with the tests' fix.
const fixedIn = "1.4.2"

func TestSuggestedVersionsComeFromTheRelease(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   Package
		tag  string
		want Package
	}{
		{name: "an older range", in: Package{Range: "<= 1.2.0"}, tag: "v1.4.2", want: Package{Range: "< 1.4.2", Patched: fixedIn}},
		{name: "no range", tag: "1.4.2", want: Package{Range: "< 1.4.2", Patched: fixedIn}},
		{
			name: "a lower bound stays", in: Package{Range: ">= 1.0.0, <= 1.2.0"}, tag: "v1.4.2",
			want: Package{Range: ">= 1.0.0, < 1.4.2", Patched: fixedIn},
		},
		{
			name: "one set already", in: Package{Range: "< 1.3.0", Patched: "1.3.0"}, tag: "v1.4.2",
			want: Package{Range: "< 1.3.0", Patched: "1.3.0"},
		},
		{
			name: "a fix named past the range", in: Package{Range: ">= 1.0.0, <= 1.3.4", Patched: "1.3.9"}, tag: "v1.4.2",
			want: Package{Range: ">= 1.0.0, < 1.3.9", Patched: "1.3.9"},
		},
		{name: "no release", in: Package{Range: "<= 1.2.0"}, want: Package{Range: "<= 1.2.0"}},
		{name: "a tag that is no version", in: Package{Range: "<= 1.2.0"}, tag: "nightly", want: Package{Range: "<= 1.2.0"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, []Package{tt.want}, suggested([]Package{tt.in}, tt.tag))
		})
	}
}

func TestVersionsThatCantBeRight(t *testing.T) {
	t.Parallel()

	tests := []struct {
		rng, patched, says string
	}{
		{rng: "< 1.4.2", patched: fixedIn},
		{rng: ">= 1.0.0, < 1.4.2", patched: fixedIn},
		{rng: "< 2024a", patched: "2024a"},
		{patched: fixedIn, says: "Say which versions are affected, as in < 1.4.2."},
		{rng: "< 1.4.2", says: "Say the first version with the fix, as in 1.4.2."},
		{rng: "< 1.4.2", patched: ">= 1.4.2", says: "The fixed version is one version, as in 1.4.2, not a range."},
		{rng: "< 1.4.2\n", patched: fixedIn, says: "A version can't be that long, or hold a line break."},
		{rng: "< 1.4.2", patched: strings.Repeat("1", 101), says: "A version can't be that long, or hold a line break."},
		{
			rng: "<= 1.4.2", patched: fixedIn,
			says: "1.4.2 is in the affected range <= 1.4.2, so everyone who updates to it would still be warned.",
		},
		{
			rng: ">= 1.0.0, <= 1.3.7", patched: fixedIn,
			says: "1.4.1 is in neither the affected range nor the fix, so nobody on it would be warned. " +
				"Make the affected range >= 1.0.0, < 1.4.2.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.rng+" fixed in "+tt.patched, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.says, versionProblem(tt.rng, tt.patched))
		})
	}
}

func TestUncovered(t *testing.T) {
	t.Parallel()

	tests := []struct {
		rng, patched, left string
	}{
		{rng: "<= 1.4.1", patched: "1.4.2"},
		{rng: "< 1.4.2", patched: "v1.4.2"},
		{rng: ">= 1.0.0, < 1.4.2", patched: "1.4.2"},
		{rng: "<= 1.3.7", patched: "1.4.2", left: "1.4.1"},
		{rng: "<= 1.4.0", patched: "v1.4.2", left: "1.4.1"},
		{rng: "<= 1.3.7", patched: "1.4.0"}, // nothing says which came right before
		{rng: "<= 1.3.7", patched: "1.4.2-rc.1"},
		{rng: "<= 1.3.7", patched: ""},
		{rng: "", patched: "1.4.2"},
		{rng: "~> 1.3", patched: "1.4.2"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.left, uncovered(tt.rng, tt.patched), "%q fixed in %q", tt.rng, tt.patched)
	}
}

func TestWithVersionsKeepsAllElseOfAPackage(t *testing.T) {
	t.Parallel()

	now := []github.AdvisoryPackage{
		{Ecosystem: "go", Name: "example.com/a", Range: "<= 1.2.0", Functions: []string{"Read"}},
		{Ecosystem: "go", Name: "example.com/b", Range: "< 2.0.0", Patched: "2.0.0"},
	}
	want := []Package{
		{Ecosystem: "go", Name: "example.com/a", Range: " < 1.2.1 ", Patched: "v1.2.1"},
		{Ecosystem: "go", Name: "example.com/b", Range: "< 2.0.0", Patched: "2.0.0"},
	}

	got, err := withVersions(now, want)
	require.NoError(t, err)
	assert.Equal(t, []github.AdvisoryPackage{
		{Ecosystem: "go", Name: "example.com/a", Range: "< 1.2.1", Patched: "1.2.1", Functions: []string{"Read"}}, now[1],
	}, got)

	for name, other := range map[string][]Package{
		"none": nil, "one missing": want[:1], "another order": {want[1], want[0]},
		"another ecosystem": {{Ecosystem: "npm", Name: "example.com/a", Range: "< 1", Patched: "1"}, want[1]},
	} {
		_, err = withVersions(now, other)
		require.ErrorIs(t, err, ErrChanged, name)
	}

	_, err = withVersions(now[:1], []Package{{Ecosystem: "go", Name: "example.com/a", Range: "<= 1.2.1", Patched: "1.2.1"}})
	require.ErrorIs(t, err, ErrVersions)
	assert.Contains(t, uierr.Message(err), "example.com/a: 1.2.1 is in the affected range")
}

func TestReleased(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tag, patched string
		out, ok      bool
	}{
		{tag: "v1.4.2", patched: fixedIn, out: true, ok: true},
		{tag: "v1.5.0", patched: fixedIn, out: true, ok: true},
		{tag: "v1.4.1", patched: fixedIn, ok: true},
		{tag: "v1.4.2-rc.1", patched: fixedIn, ok: true},
		{tag: "2024a", patched: "2024a", out: true, ok: true},
		{tag: "2024b", patched: "2024a"},
	}

	for _, tt := range tests {
		t.Run(tt.tag+" for "+tt.patched, func(t *testing.T) {
			t.Parallel()

			out, ok := released(tt.tag, tt.patched)
			assert.Equal(t, tt.out, out)
			assert.Equal(t, tt.ok, ok)
		})
	}
}
