package advisories

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/semver"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// maxVersionLen is the longest version or range the panel sends.
const maxVersionLen = 100

// suggested are packages with the versions the panel fills in: each with no fixed version
// yet fixed in the release tag, and affected below it, since what the report says of the range
// was written before the fix, and often misses the releases since. The lower bounds of a
// range stay. One already fixed is affected up to its fix, when its range stops short of it
// (uncovered), and otherwise stays as it is, as does every one with no release to go by.
func suggested(packages []Package, tag string) []Package {
	out := make([]Package, 0, len(packages))
	version := strings.TrimPrefix(tag, "v")
	_, readable := semver.Parse(version)

	for _, p := range packages {
		switch {
		case readable && p.Patched == "":
			p.Patched, p.Range = version, below(p.Range, version)
		case uncovered(p.Range, p.Patched) != "":
			p.Range = below(p.Range, strings.TrimPrefix(p.Patched, "v"))
		}

		out = append(out, p)
	}

	return out
}

// below is the range rng cut off at version: its lower bounds, then "< version".
func below(rng, version string) string {
	kept := []string{}

	for part := range strings.SplitSeq(rng, ",") {
		if part = strings.TrimSpace(part); strings.HasPrefix(part, ">") {
			kept = append(kept, part)
		}
	}

	return strings.Join(append(kept, "< "+version), ", ")
}

// uncovered is the version right before patched when the affected range rng leaves it out, or
// "": it is neither affected nor fixed then, so nobody on it is warned, though the fix came
// after it. A report's range stops at the newest release when it was written, and naming the
// fix alone leaves every release since out. Only a fix that raises the patch number says what
// came right before it, and a range or a version that can't be read says nothing.
func uncovered(rng, patched string) string {
	parts := strings.Split(strings.TrimPrefix(patched, "v"), ".")
	if len(parts) != 3 {
		return ""
	}

	patch, err := strconv.Atoi(parts[2])
	if err != nil || patch < 1 {
		return ""
	}

	before := parts[0] + "." + parts[1] + "." + strconv.Itoa(patch-1)

	if in, ok := semver.InRange(before, rng); !ok || in {
		return ""
	}

	return before
}

// uncoveredWords says what a version left out (uncovered) comes to.
func uncoveredWords(version string) string {
	return version + " is in neither the affected range nor the fix, so nobody on it would be warned."
}

// withVersions are packages, as GitHub just answered them, with the versions want names, each
// package of theirs in order. It refuses a list of any other packages, and versions that
// can't be right.
func withVersions(packages []github.AdvisoryPackage, want []Package) ([]github.AdvisoryPackage, error) {
	if len(want) != len(packages) || len(want) == 0 {
		return nil, uierr.New("The advisory's packages changed. Look again, then set their versions.",
			fmt.Errorf("%w: %d packages, not %d", ErrChanged, len(packages), len(want)))
	}

	out := make([]github.AdvisoryPackage, 0, len(packages))

	for i, p := range packages {
		w := want[i]
		if w.Name != p.Name || w.Ecosystem != p.Ecosystem {
			return nil, uierr.New("The advisory's packages changed. Look again, then set their versions.",
				fmt.Errorf("%w: %s, not %s", ErrChanged, p.Name, w.Name))
		}

		p.Range, p.Patched = strings.TrimSpace(w.Range), strings.TrimPrefix(strings.TrimSpace(w.Patched), "v")

		if problem := versionProblem(p.Range, p.Patched); problem != "" {
			return nil, uierr.New(p.Name+": "+problem, fmt.Errorf("%w: %s", ErrVersions, problem))
		}

		out = append(out, p)
	}

	return out, nil
}

// versionProblem is what is wrong with an affected range and the first fixed version, or "".
// A range or a version it can't read is taken as written, as an ecosystem's own may be, but
// a fixed version that is in the range it is meant to fix never is, nor is a range that stops
// short of it (uncovered): one that reaches it says the same of a version never released.
func versionProblem(rng, patched string) string {
	switch {
	case rng == "":
		return "Say which versions are affected, as in < 1.4.2."
	case patched == "":
		return "Say the first version with the fix, as in 1.4.2."
	case unusable(rng) || unusable(patched):
		return "A version can't be that long, or hold a line break."
	case strings.ContainsAny(patched, "<>=, "):
		return "The fixed version is one version, as in 1.4.2, not a range."
	}

	if in, ok := semver.InRange(patched, rng); ok && in {
		return fmt.Sprintf("%s is in the affected range %s, so everyone who updates to it would still be warned.", patched, rng)
	}

	if left := uncovered(rng, patched); left != "" {
		return uncoveredWords(left) + " Make the affected range " + below(rng, strings.TrimPrefix(patched, "v")) + "."
	}

	return ""
}

// unusable reports a text that is no version: too long, or with a control character.
func unusable(s string) bool {
	return len(s) > maxVersionLen || strings.ContainsFunc(s, unicode.IsControl)
}

// released reports that the release tag is patched, or a later version, so the fixed version
// an advisory names is out. ok is false when either can't be read as a version.
func released(tag, patched string) (out, ok bool) {
	if strings.TrimPrefix(tag, "v") == strings.TrimPrefix(patched, "v") {
		return true, true
	}

	order, ok := semver.Compare(tag, patched)

	return ok && order >= 0, ok
}
