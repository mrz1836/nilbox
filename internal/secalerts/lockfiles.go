package secalerts

import (
	"path"
	"slices"
	"strings"
)

// Which lockfile belongs to which manifest, so a fix unit folds a lockfile into its
// manifest's unit (foldManifest).

// lockfileManifest is the manifest a lockfile of that name locks, in its own folder: npm's,
// Yarn's, pnpm's, and Bun's package.json; Poetry's, uv's, and PDM's pyproject.toml;
// Pipenv's Pipfile; go.sum's go.mod; Cargo.toml; composer.json; Bundler's Gemfile (or
// gems.rb); mix.exs; pubspec.yaml; Package.swift. A file that is no such lockfile is false.
// NuGet's packages.lock.json names no project, so foldManifest reads its folder for one.
func lockfileManifest(name string) (string, bool) {
	manifest, ok := lockfileManifests[name]

	return manifest, ok
}

// lockfileManifests are lockfileManifest's lockfiles and the manifest each locks. Every alert
// a view groups asks it, so the table is made once, never on each call.
//
//nolint:gochecknoglobals // a fixed table
var lockfileManifests = map[string]string{
	"package-lock.json": "package.json", "npm-shrinkwrap.json": "package.json", "yarn.lock": "package.json",
	"pnpm-lock.yaml": "package.json", "bun.lock": "package.json", "bun.lockb": "package.json",
	"poetry.lock": "pyproject.toml", "uv.lock": "pyproject.toml", "pdm.lock": "pyproject.toml",
	"Pipfile.lock": "Pipfile", "go.sum": "go.mod", "Cargo.lock": "Cargo.toml", "composer.lock": "composer.json",
	"Gemfile.lock": "Gemfile", "gems.locked": "gems.rb", "mix.lock": "mix.exs", "pubspec.lock": "pubspec.yaml",
	"Package.resolved": "Package.swift",
}

// nugetLockfile is NuGet's lockfile, whose project is the one project file in its folder.
const nugetLockfile = "packages.lock.json"

// dotnetProject reports a .NET project file, which NuGet's packages.lock.json locks.
func dotnetProject(name string) bool {
	return strings.HasSuffix(name, ".csproj") || strings.HasSuffix(name, ".fsproj") || strings.HasSuffix(name, ".vbproj")
}

// projectsByFolder are the .NET project files among manifests, by their folder, each once,
// A to Z.
func projectsByFolder(manifests []string) map[string][]string {
	out := map[string][]string{}

	for _, m := range manifests {
		if dotnetProject(path.Base(m)) {
			dir := manifestDir(m)
			if !slices.Contains(out[dir], m) {
				out[dir] = append(out[dir], m)
			}
		}
	}

	for dir := range out {
		slices.Sort(out[dir])
	}

	return out
}

// foldManifest is the manifest a unit keys an alert's manifest under: a lockfile's own
// manifest in its folder (lockfileManifest), whether or not that manifest has an alert, so
// a unit keeps its key while its alerts come and go; NuGet's packages.lock.json the one
// project file in its folder that projects names (projectsByFolder), and itself while its
// folder has none or several; and any other file itself. Two manifests of one folder
// (requirements.txt and requirements-dev.txt) stay two.
func foldManifest(manifest string, projects map[string][]string) string {
	base := path.Base(manifest)

	if own, ok := lockfileManifest(base); ok {
		return joinManifest(manifestDir(manifest), own)
	}

	if base == nugetLockfile {
		if in := projects[manifestDir(manifest)]; len(in) == 1 {
			return in[0]
		}
	}

	return manifest
}

// joinManifest is the manifest name in folder dir, as GitHub writes a path: from the root,
// with no leading slash.
func joinManifest(dir, name string) string {
	if dir == "" {
		return name
	}

	return dir + "/" + name
}
