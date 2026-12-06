package secalerts

import (
	"path"
	"strings"
)

// What the fix units and the related pull requests know of each ecosystem GitHub's
// advisories name (SecurityAdvisoryEcosystem: GO, NPM, PIP, MAVEN, NUGET, RUBYGEMS,
// COMPOSER, RUST, ERLANG, ACTIONS, PUB, SWIFT): how a package's name is compared, and where
// a Dependabot update in a folder reaches. Which lockfile belongs to which manifest is
// lockfiles.go's.

// GitHub's words for the ecosystems whose packages and folders read differently. Go's is
// ecosystemGo (radius.go).
const (
	ecosystemPip      = "PIP"
	ecosystemNuGet    = "NUGET"
	ecosystemMaven    = "MAVEN"
	ecosystemComposer = "COMPOSER"
	ecosystemActions  = "ACTIONS"
	ecosystemPub      = "PUB"
	ecosystemErlang   = "ERLANG"
	ecosystemRust     = "RUST"
)

// packageKey is a package's name as a unit's key holds it, so two spellings of one package
// are one unit: pip's normalized as PEP 503 does (lower case, each run of -, _, and .
// one -, "PyYAML" and "pyyaml" alike); NuGet's, Composer's, Actions', pub's, and Hex's in
// lower case, as their registries compare them; crates.io's in lower case with _ as -; and
// every other ecosystem's (npm, Maven, Go, RubyGems, Swift) as written, since theirs tell
// case apart.
func packageKey(ecosystem, name string) string {
	switch strings.ToUpper(ecosystem) {
	case ecosystemPip:
		return pep503(name)
	case ecosystemNuGet, ecosystemComposer, ecosystemActions, ecosystemPub, ecosystemErlang:
		return strings.ToLower(name)
	case ecosystemRust:
		return strings.ReplaceAll(strings.ToLower(name), "_", "-")
	default:
		return name
	}
}

// pep503 is a Python package's name normalized as PEP 503 says: in lower case, each run of
// -, _, and . one -.
func pep503(name string) string {
	var b strings.Builder

	run := false

	for _, r := range strings.ToLower(name) {
		if r == '-' || r == '_' || r == '.' {
			if !run {
				b.WriteByte('-')
			}

			run = true

			continue
		}

		run = false

		b.WriteRune(r)
	}

	return b.String()
}

// samePackage reports whether a and b name one package of ecosystem: alike in case, or alike
// as its key (packageKey).
func samePackage(ecosystem, a, b string) bool {
	return strings.EqualFold(a, b) || packageKey(ecosystem, a) == packageKey(ecosystem, b)
}

// updatesBelow reports an ecosystem whose manifests sit below the folder a Dependabot update
// names, so a bump " in /android" reaches android/gradle/libs.versions.toml: Maven's
// (Gradle's version catalog and subprojects, a Maven build's modules), NuGet's (the projects
// under a solution's folder), pip's (requirements/prod.txt), Rust's (a Cargo workspace's
// members), and Actions' (the workflows under .github/workflows, for the root). Every other
// ecosystem's update (npm, Go, RubyGems, Composer, Hex, pub, Swift) is the manifest in that
// folder alone.
func updatesBelow(ecosystem string) bool {
	switch strings.ToUpper(ecosystem) {
	case ecosystemMaven, ecosystemNuGet, ecosystemPip, ecosystemRust, ecosystemActions:
		return true
	default:
		return false
	}
}

// bumpsIn reports whether an update in dir, the folder its title names ("/web", as Dependabot
// writes " in /web"; "/" for the root), changes the manifest at path manifest, of ecosystem:
// the manifest in that folder, or, for an ecosystem whose manifests sit below it
// (updatesBelow), one in a folder under it. A title that names no folder ("", as a tool
// that never names one writes it), and an alert that names no manifest, can't tell, so they
// relate to every manifest.
func bumpsIn(dir, manifest, ecosystem string) bool {
	if dir == "" || manifest == "" {
		return true
	}

	folder, at := strings.Trim(dir, "/"), manifestDir(manifest)
	if at == folder {
		return true
	}

	return updatesBelow(ecosystem) && (folder == "" || strings.HasPrefix(at, folder+"/"))
}

// manifestDir is the folder of a manifest's path, as GitHub writes it from the repository's
// root ("web/package.json" is in "web"), "" for one at the root.
func manifestDir(manifest string) string {
	dir := path.Dir(strings.TrimPrefix(manifest, "/"))
	if dir == "." {
		return ""
	}

	return dir
}
