package manifests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The modules and the version the go.mod tests require.
const (
	modNet  = "golang.org/x/net"
	modText = "golang.org/x/text"
	v100    = "v1.0.0"
)

// textIndirect is the fake clones' indirect requirement of golang.org/x/text.
func textIndirect() GoRequirement {
	return GoRequirement{Module: modText, Version: "v0.20.0", Indirect: true}
}

// goModCounts is what the Deps page shows of a go.mod: its module path, go directive,
// toolchain, and how many modules it requires directly and indirectly.
type goModCounts struct {
	module, goVersion, toolchain string
	direct, indirect             int
}

// countsOf is what the Deps page shows of mod.
func countsOf(mod goMod) goModCounts {
	return goModCounts{
		module: mod.module, goVersion: mod.goVersion, toolchain: mod.toolchain, direct: mod.direct, indirect: mod.indirect,
	}
}

func TestParseGoMod(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		data     string
		want     goModCounts
		requires []GoRequirement
		ok       bool
	}{
		{
			name: "every directive, single-line and block",
			data: "// The example module.\nmodule github.com/acme-org/example-repo // the module\n\ngo 1.25.0\n\n" +
				"toolchain go1.25.3\n\nrequire github.com/acme-org/one v1.0.0\nrequire golang.org/x/sys v0.30.0 // indirect\n\n" +
				"require (\n\tgithub.com/acme-org/two v2.1.0\n\tgolang.org/x/text v0.20.0 // indirect\n" +
				"\t\"github.com/acme-org/quoted\" v0.1.0 // indirect; from a tool\n\t// a comment line\n\n)\n",
			want: goModCounts{
				module: "github.com/acme-org/example-repo", goVersion: "1.25.0", toolchain: "go1.25.3", direct: 2, indirect: 3,
			},
			requires: []GoRequirement{
				{Module: "github.com/acme-org/one", Version: v100},
				{Module: "golang.org/x/sys", Version: "v0.30.0", Indirect: true},
				{Module: "github.com/acme-org/two", Version: "v2.1.0"},
				textIndirect(),
				{Module: "github.com/acme-org/quoted", Version: "v0.1.0", Indirect: true},
			},
			ok: true,
		},
		{
			name:     "a quoted module path, a block without its space",
			data:     "module \"example.com/m\"\nrequire(\n\texample.com/a v1.0.0\n)\n",
			want:     goModCounts{module: "example.com/m", direct: 1},
			requires: []GoRequirement{{Module: "example.com/a", Version: v100}},
			ok:       true,
		},
		{
			name: "blocks it doesn't read are skipped, requirements in replace and tool blocks not counted",
			data: "module example.com/m\n\nreplace (\n\texample.com/a => ../a\n\texample.com/b v1.0.0 => example.com/c v1.1.0\n)\n\n" +
				"tool (\n\texample.com/tool\n)\n\nexclude example.com/d v1.0.0\nretract [v1.0.0, v1.0.5]\ngodebug default=go1.21\n" +
				"ignore ./node_modules\n\nrequire example.com/e v1.0.0\n",
			want:     goModCounts{module: "example.com/m", direct: 1},
			requires: []GoRequirement{{Module: "example.com/e", Version: v100}},
			ok:       true,
		},
		{
			name: "the first module directive counts, and a comment that only mentions indirect doesn't",
			data: "module example.com/first\nmodule example.com/second\nrequire example.com/a v1.0.0 // not indirect\n" +
				"require example.com/b v1.0.0 // indirectly needed\n",
			want: goModCounts{module: "example.com/first", direct: 2},
			requires: []GoRequirement{
				{Module: "example.com/a", Version: v100}, {Module: "example.com/b", Version: v100},
			},
			ok: true,
		},
		{
			name:     "CRLF line ends",
			data:     "module example.com/m\r\ngo 1.24\r\nrequire (\r\n\texample.com/a v1.0.0 // indirect\r\n)\r\n",
			want:     goModCounts{module: "example.com/m", goVersion: "1.24", indirect: 1},
			requires: []GoRequirement{{Module: "example.com/a", Version: v100, Indirect: true}},
			ok:       true,
		},
		{
			name:     "no module",
			data:     "go 1.22\nrequire example.com/a v1.0.0\n",
			want:     goModCounts{goVersion: "1.22", direct: 1},
			requires: []GoRequirement{{Module: "example.com/a", Version: v100}},
		},
		{
			name: "an unclosed block",
			data: "module example.com/m\nrequire (\n\texample.com/a v1.0.0\n\tgo 1.99\n",
			want: goModCounts{module: "example.com/m", direct: 2},
			requires: []GoRequirement{
				{Module: "example.com/a", Version: v100}, {Module: "go", Version: "1.99"},
			},
			ok: true,
		},
		{
			name: "pseudo-versions and +incompatible are kept as written",
			data: "module example.com/m\nrequire (\n\tgolang.org/x/crypto v0.0.0-20220314234659-1baeb6e5ef2f\n" +
				"\tgithub.com/acme-org/old v2.0.0+incompatible\n)\n",
			want: goModCounts{module: "example.com/m", direct: 2},
			requires: []GoRequirement{
				{Module: "golang.org/x/crypto", Version: "v0.0.0-20220314234659-1baeb6e5ef2f"},
				{Module: "github.com/acme-org/old", Version: "v2.0.0+incompatible"},
			},
			ok: true,
		},
		{name: "nothing", data: "", requires: []GoRequirement{}},
		{name: "not a go.mod", data: "\x00\x01\xff{\"module\": 1}", requires: []GoRequirement{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := parseGoMod([]byte(tt.data))
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, countsOf(got))
			assert.Equal(t, tt.requires, got.requirements())
		})
	}
}

func TestGoModRequirementsReplaceAndExclude(t *testing.T) {
	t.Parallel()

	const head = "module example.com/m\n\nrequire (\n\tgolang.org/x/net v0.30.0\n\tgolang.org/x/text v0.20.0 // indirect\n)\n\n"

	tests := []struct {
		name string
		tail string
		want []GoRequirement
	}{
		{
			name: "none",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.30.0"},
				textIndirect(),
			},
		},
		{
			name: "a replace by the same module at another version is the version used",
			tail: "replace golang.org/x/net => golang.org/x/net v0.33.0\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.33.0"},
				textIndirect(),
			},
		},
		{
			name: "a replace naming the version required wins over one naming none, whatever their order",
			tail: "replace golang.org/x/net v0.30.0 => golang.org/x/net v0.31.0\nreplace golang.org/x/net => golang.org/x/net v0.29.0\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.31.0"},
				textIndirect(),
			},
		},
		{
			name: "a replace naming another version doesn't apply",
			tail: "replace golang.org/x/net v0.29.0 => ../net\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.30.0"},
				textIndirect(),
			},
		},
		{
			name: "a replace by a folder, or by another module, leaves the version unknown",
			tail: "replace (\n\tgolang.org/x/net => ../net\n\tgolang.org/x/text v0.20.0 => github.com/acme-org/text v1.0.0\n)\n",
			want: []GoRequirement{
				{Module: modNet},
				{Module: modText, Indirect: true},
			},
		},
		{
			name: "the last of two replaces of every version applies",
			tail: "replace golang.org/x/net => ../net\nreplace golang.org/x/net => golang.org/x/net v0.35.0\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.35.0"},
				textIndirect(),
			},
		},
		{
			name: "an exclude of the version required leaves it unknown, one of another version changes nothing",
			tail: "exclude golang.org/x/net v0.30.0\nexclude (\n\tgolang.org/x/text v0.19.0\n)\n",
			want: []GoRequirement{
				{Module: modNet},
				textIndirect(),
			},
		},
		{
			name: "a replace of a shape the go command refuses changes nothing",
			tail: "replace golang.org/x/net\nreplace => golang.org/x/net v0.33.0\nreplace a b c => d\nreplace golang.org/x/net => a b c\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.30.0"},
				textIndirect(),
			},
		},
		{
			name: "a module required twice is used at the higher version, indirect only when both say so",
			tail: "require golang.org/x/net v0.32.0 // indirect\nrequire golang.org/x/text v0.19.0 // indirect\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.32.0"},
				textIndirect(),
			},
		},
		{
			name: "a module required twice, at a version that can't be read, is unknown",
			tail: "require golang.org/x/net master\n",
			want: []GoRequirement{
				{Module: modNet},
				textIndirect(),
			},
		},
		{
			name: "a requirement of another shape is left out, though counted, and one whose version isn't plain is unknown",
			tail: "require (\n\tgolang.org/x/sys v0.1.0 extra\n\t\"golang.org/x/s ys\" v0.1.0\n\tgolang.org/x/term \"v0.1.0\x01\"\n)\n",
			want: []GoRequirement{
				{Module: modNet, Version: "v0.30.0"},
				textIndirect(),
				{Module: "golang.org/x/term"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := parseGoMod([]byte(head + tt.tail))
			assert.True(t, ok)
			assert.Equal(t, tt.want, got.requirements())
		})
	}
}

func TestGoModRequirementsCapTheirWords(t *testing.T) {
	t.Parallel()

	long := "example.com/" + strings.Repeat("a", maxName)
	got, ok := parseGoMod([]byte("module m\nrequire " + long + " v1.0.0\nrequire example.com/b v1." + strings.Repeat("0", maxVersion) +
		"\nrequire example.com/c v1.0.0\n"))

	assert.True(t, ok)
	assert.Equal(t, 3, got.direct)
	assert.Equal(t, []GoRequirement{{Module: "example.com/b"}, {Module: "example.com/c", Version: v100}},
		got.requirements(), "a path too long is no module's; a version too long is unknown")
}

// TestALargeGoModResolvesEachRequirementOnce holds the work of resolving a go.mod's
// requirements to one look-up each in its replaces and excludes, however many it has,
// counting the look-ups rather than timing them.
func TestALargeGoModResolvesEachRequirementOnce(t *testing.T) {
	t.Parallel()

	const n = 20000

	var b strings.Builder

	b.WriteString("module example.com/m\n\nrequire (\n")

	for i := range n {
		fmt.Fprintf(&b, "\texample.com/m%d v1.0.%d\n", i, i)
	}

	b.WriteString(")\n\nreplace (\n")

	for i := range n {
		fmt.Fprintf(&b, "\texample.com/r%d => example.com/r%d v1.0.0\n\texample.com/m%d v9.9.9 => ../x\n", i, i, i)
	}

	b.WriteString(")\n\nexclude (\n")

	for i := range n {
		fmt.Fprintf(&b, "\texample.com/x%d v1.0.0\n", i)
	}

	b.WriteString(")\n")

	got, ok := parseGoMod([]byte(b.String()))
	require.True(t, ok)

	d := got.index()
	reqs := got.resolve(d)

	assert.Len(t, reqs, n)
	assert.Equal(t, n, d.probes, "one look-up per requirement")
	assert.Equal(t, GoRequirement{Module: "example.com/m7", Version: "v1.0.7"}, reqs[7])
}

// FuzzParseGoMod checks that any bytes parse without counting more requirements than they
// have lines, ok only with a module, every requirement kept one plain word each and at most
// one per module, and that a go.mod written the way go writes one, from any module path,
// version, and requirement, with a replace of it or an exclude of it, parses back to them.
func FuzzParseGoMod(f *testing.F) {
	for _, seed := range []struct {
		data, module, version, require, replaced string
		indirect                                 bool
		how                                      int
	}{
		{"", "example.com/m", "1.25.0", "example.com/a", "v1.2.0", false, 0},
		{"module x\nrequire (\n a v1\n b v2 // indirect\n)\n", "github.com/acme-org/example-repo", "1.21", "a.b/c", "v2.0.0", true, 1},
		{"require(\n)\nmodule \"q\"\ngo\n", "m", "1", "r", "v0.0.0-20261105041738-9a61f25f00aa", false, 2},
		{"module\nrequire\nrequire a\n)\n(\n// indirect\n", "x/y/z", "1.2.3", "g.co/v2", "v2.0.0+incompatible", true, 3},
		{"module m\nreplace a => b\nreplace a v1 => b v2\nexclude a v1\nrequire a v1\n", "m", "1.22", "a", "v3.0.0", false, 4},
	} {
		f.Add([]byte(seed.data), seed.module, seed.version, seed.require, seed.replaced, seed.indirect, seed.how)
	}

	f.Fuzz(func(t *testing.T, data []byte, module, version, require, replaced string, indirect bool, how int) {
		checkAnyGoMod(t, data)

		for _, word := range []string{module, version, require, replaced} {
			if !plainWord(word) || word == replaceArrow {
				return
			}
		}

		checkWrittenGoMod(t, writtenGoMod{
			module: module, version: version, require: require, replaced: replaced, indirect: indirect, how: how,
		})
	})
}

// checkAnyGoMod checks that data, any bytes, parse without counting more requirements than
// they have lines, ok only with a module, every requirement kept one plain word each and at
// most one per module.
func checkAnyGoMod(t *testing.T, data []byte) {
	t.Helper()

	got, ok := parseGoMod(data)
	assert.LessOrEqual(t, got.direct+got.indirect, strings.Count(string(data), "\n")+1)
	assert.Equal(t, got.module != "", ok)

	reqs := got.requirements()
	assert.LessOrEqual(t, len(reqs), got.direct+got.indirect)

	seen := map[string]bool{}

	for _, r := range reqs {
		assert.True(t, plainGoWord(r.Module, maxName), "%q is one plain word", r.Module)
		assert.True(t, r.Version == "" || plainGoWord(r.Version, maxVersion), "%q is one plain word", r.Version)
		assert.False(t, seen[r.Module], "%q is required once", r.Module)
		seen[r.Module] = true
	}
}

// writtenGoMod is a go.mod as go writes one: its module path and go directive, one
// requirement at v1.0.0, indirect or not, and how its build uses it (how, of tails: as
// required, replaced by the same module at replaced, by a folder, or excluded).
type writtenGoMod struct {
	module, version, require, replaced string
	indirect                           bool
	how                                int
}

// checkWrittenGoMod checks that w, written the way go writes a go.mod, parses back to its
// words, its requirement used at the version its replace or exclude says.
func checkWrittenGoMod(t *testing.T, w writtenGoMod) {
	t.Helper()

	comment := ""
	if w.indirect {
		comment = " // indirect"
	}

	tails := []struct{ tail, uses string }{
		{"", v100},
		{"\nreplace " + w.require + " => " + w.require + " " + w.replaced + "\n", w.replaced},
		{"\nreplace " + w.require + " v1.0.0 => ../" + w.require + "\n", ""},
		{"\nexclude " + w.require + " v1.0.0\n", ""},
	}
	tail := tails[((w.how%len(tails))+len(tails))%len(tails)]

	written := "module " + w.module + "\n\ngo " + w.version + "\n\nrequire (\n\t" + w.require + " v1.0.0" + comment + "\n)\n" +
		tail.tail
	want := goModCounts{module: w.module, goVersion: w.version, direct: 1}

	if w.indirect {
		want.direct, want.indirect = 0, 1
	}

	got, ok := parseGoMod([]byte(written))
	assert.True(t, ok)
	assert.Equal(t, want, countsOf(got))

	if plainGoWord(w.require, maxName) && plainGoWord(w.replaced, maxVersion) {
		assert.Equal(t, []GoRequirement{{Module: w.require, Version: tail.uses, Indirect: w.indirect}}, got.requirements())
	}
}

// plainWord reports a word go.mod writes as it is: something, with no space of any kind,
// quote, parenthesis, or comment in it.
func plainWord(word string) bool {
	fields := strings.Fields(word)

	return len(fields) == 1 && fields[0] == word && !strings.ContainsAny(word, "\"'`()") && !strings.Contains(word, "//")
}
