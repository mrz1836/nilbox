package repoguard_test

import (
	"go/ast"
	"go/build/constraint"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The inspector (internal/devtools) is for builds from source alone: a release must never
// carry it, nor a rehearsal of one. magex passes the devtools tag only to a build from
// source (buildTags in magefiles/bundle.go, which the magefiles' tests pin), so a file
// that imports the inspector must drop out of a build without that tag: its build
// constraint must be false for a release's tags.

// inspectorPackage is the inspector's import path under the module.
const inspectorPackage = "internal/devtools"

// releaseTags are the build tags a release's desktop binary is built with, with the
// system's: everything but devtools.
func releaseTags() []string {
	return []string{"desktop", "production", "darwin", "unix", "cgo", "arm64", "amd64"}
}

// inspectorScope reports whether the Go file rel is production code that must keep the
// inspector out of a release: the app's own, but not the inspector itself.
func inspectorScope(rel string) bool {
	return loggingScope(rel) && !strings.HasPrefix(rel, inspectorPackage+"/")
}

// importsInspector reports whether a file with these import paths imports the inspector.
func importsInspector(module string, imports []string) bool {
	return slices.Contains(imports, module+"/"+inspectorPackage)
}

// inRelease reports whether a Go file whose source is src builds into a release: it has no
// build constraint, or one a release's tags satisfy.
func inRelease(src string) (bool, error) {
	for line := range strings.SplitSeq(src, "\n") {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "package ") {
			break
		}

		if !constraint.IsGoBuild(line) {
			continue
		}

		expr, err := constraint.Parse(line)
		if err != nil {
			return false, err
		}

		return expr.Eval(func(tag string) bool { return slices.Contains(releaseTags(), tag) }), nil
	}

	return true, nil
}

func TestOnlyBuildsFromSourceCarryTheInspector(t *testing.T) {
	t.Parallel()

	module := modulePath(t, moduleRoot(t))

	var found []string

	for _, rel := range goFiles(t) {
		if !inspectorScope(rel) || !importsInspector(module, fileImports(t, rel)) {
			continue
		}

		src, _ := readText(t, rel)

		release, err := inRelease(src)
		require.NoError(t, err, rel)

		if release {
			found = append(found, rel)
		}
	}

	assert.Empty(t, found, "only a file built with the devtools tag may import "+inspectorPackage+
		", so no release carries the inspector")
}

func TestInRelease(t *testing.T) {
	t.Parallel()

	cases := []struct {
		src  string
		want bool
	}{
		{src: "package main\n", want: true},
		{src: "//go:build desktop\n\npackage main\n", want: true},
		{src: "//go:build desktop && devtools\n\npackage main\n", want: false},
		{src: "//go:build desktop && devtools && darwin\n\npackage main\n", want: false},
		{src: "//go:build desktop && !devtools\n\npackage main\n", want: true},
		{src: "//go:build devtools || desktop\n\npackage main\n", want: true},
		{src: "// A comment.\n\npackage main\n\n//go:build devtools\n", want: true},
	}

	for _, c := range cases {
		got, err := inRelease(c.src)
		require.NoError(t, err)
		assert.Equal(t, c.want, got, c.src)
	}

	_, err := inRelease("//go:build desktop &&\n\npackage main\n")
	require.Error(t, err)
}

func TestImportsInspector(t *testing.T) {
	t.Parallel()

	assert.True(t, importsInspector("example.com/m", []string{"fmt", "example.com/m/internal/devtools"}))
	assert.False(t, importsInspector("example.com/m", []string{"example.com/m/internal/devtools/sub", "fmt"}))
	assert.True(t, inspectorScope("cmd/app/main.go"))
	assert.False(t, inspectorScope("internal/devtools/server.go"))
	assert.False(t, inspectorScope("cmd/app/main_test.go"))
	assert.False(t, inspectorScope("magefiles/inspect.go"))
}

// The Security tab's sample alerts are the inspector's alone: secalerts.StandIn is exported
// in a package every release compiles, so only the inspector, which no release carries,
// may call it, and a release can never stand another source in for the user's own alerts.

// standInFunc is the secalerts function that stands another source of alerts in.
const standInFunc = "StandIn"

// callsStandIn returns "file:line" for each reference to secalerts.StandIn in the Go file
// rel, as file names the import.
func callsStandIn(t *testing.T, module, rel string) []string {
	t.Helper()

	fset, file, ok := goSyntax(t, rel)
	if !ok {
		return nil
	}

	imports := importNames(file)

	var found []string

	ast.Inspect(file, func(n ast.Node) bool {
		if name, ok := refIn(asExpr(n), imports, module+"/internal/secalerts"); ok && name == standInFunc {
			found = append(found, fset.Position(n.Pos()).String())
		}

		return true
	})

	return found
}

// asExpr is n as an expression, nil for any other node.
func asExpr(n ast.Node) ast.Expr {
	expr, _ := n.(ast.Expr)

	return expr
}

func TestOnlyTheInspectorStandsSampleAlertsIn(t *testing.T) {
	t.Parallel()

	module := modulePath(t, moduleRoot(t))

	var found []string

	for _, rel := range goFiles(t) {
		if !loggingScope(rel) || strings.HasPrefix(rel, inspectorPackage+"/") ||
			!slices.Contains(fileImports(t, rel), module+"/internal/secalerts") {
			continue
		}

		found = append(found, callsStandIn(t, module, rel)...)
	}

	assert.Empty(t, found, "only "+inspectorPackage+", which no release carries, may call secalerts."+standInFunc)
}

func TestCallsStandInFindsAReference(t *testing.T) {
	t.Parallel()

	module := modulePath(t, moduleRoot(t))

	assert.NotEmpty(t, callsStandIn(t, module, inspectorPackage+"/security.go"), "the inspector's own calls are found")
	assert.Empty(t, callsStandIn(t, module, "internal/core/adapters_secalerts.go"))
}

// Sample mode is the inspector's too: core.Options.Samples has the app run on made-up data
// with its GitHub client refusing every request, which only a build from source on a
// sandbox may do. So only a file no release builds may name core.Samples or set a Samples
// field where it names core: the devtools bootstrap in cmd/nilbox.

// samplesName is core's type, and core.Options' field, that run the app on sample data.
const samplesName = "Samples"

// setsSamples returns "file:line" for each place the Go file rel, as it names core's
// import, names core.Samples, gives a core.Options literal a Samples field, or assigns a
// Samples field.
func setsSamples(t *testing.T, module, rel string) []string {
	t.Helper()

	fset, file, ok := goSyntax(t, rel)
	if !ok {
		return nil
	}

	imports := importNames(file)
	core := module + "/internal/core"

	var found []string

	ast.Inspect(file, func(n ast.Node) bool {
		if namesSamples(n, imports, core) {
			found = append(found, fset.Position(n.Pos()).String())
		}

		return true
	})

	return found
}

// namesSamples reports whether n names core.Samples, gives a core.Options literal a Samples
// field, or assigns a Samples field, core imported at the path core.
func namesSamples(n ast.Node, imports map[string]string, core string) bool {
	switch n := n.(type) {
	case *ast.SelectorExpr:
		name, ok := refIn(n, imports, core)

		return ok && name == samplesName
	case *ast.CompositeLit:
		if name, ok := refIn(n.Type, imports, core); !ok || name != "Options" {
			return false
		}

		return slices.ContainsFunc(n.Elts, keyedSamples)
	case *ast.AssignStmt:
		return slices.ContainsFunc(n.Lhs, func(lhs ast.Expr) bool {
			sel, ok := lhs.(*ast.SelectorExpr)

			return ok && sel.Sel.Name == samplesName
		})
	default:
		return false
	}
}

// keyedSamples reports whether elt, an element of a composite literal, is its Samples
// field.
func keyedSamples(elt ast.Expr) bool {
	kv, ok := elt.(*ast.KeyValueExpr)
	if !ok {
		return false
	}

	key, ok := kv.Key.(*ast.Ident)

	return ok && key.Name == samplesName
}

func TestOnlyTheInspectorRunsTheAppOnSamples(t *testing.T) {
	t.Parallel()

	module := modulePath(t, moduleRoot(t))

	var found []string

	for _, rel := range goFiles(t) {
		if !inspectorScope(rel) || strings.HasPrefix(rel, "internal/core/") ||
			!slices.Contains(fileImports(t, rel), module+"/internal/core") {
			continue
		}

		src, _ := readText(t, rel)

		release, err := inRelease(src)
		require.NoError(t, err, rel)

		if release {
			found = append(found, setsSamples(t, module, rel)...)
		}
	}

	assert.Empty(t, found, "only a file no release builds may run the app on samples (core.Options.Samples)")
}

func TestSetsSamplesFindsTheInspectorsBootstrap(t *testing.T) {
	t.Parallel()

	module := modulePath(t, moduleRoot(t))

	assert.NotEmpty(t, setsSamples(t, module, "cmd/nilbox/devtools_desktop.go"), "the inspector's own is found")
	assert.Empty(t, setsSamples(t, module, "cmd/nilbox/main_desktop.go"))
	assert.Empty(t, setsSamples(t, module, "cmd/nilbox/nodevtools_desktop.go"))
}
