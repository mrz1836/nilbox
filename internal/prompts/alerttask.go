package prompts

import (
	"regexp"
	"strings"

	"github.com/mrz1836/nilbox/internal/item"
)

// A fix of a security alert starts in a new worktree of its own, as an upgrade of a
// repository's dependencies does, named for what fixes it and the day: its task.

const (
	// alertTaskPrefix starts a fix's task, sec-<slug>-<YYYYMMDD>.
	alertTaskPrefix = "sec-"

	// MaxAlertSlug caps a fix's slug, in bytes, so its task (sec-<slug>-<YYYYMMDD>, with
	// the worktree maker's -2 to -99 after it when the name is taken) and its branch
	// (worktree-<task>) stay short names, well within what git and every file system take
	// for one path's part: item.MaxTaskSlug, which the launcher and the worktree maker
	// check a task against.
	MaxAlertSlug = item.MaxTaskSlug

	// minSlugCut is the shortest a long slug is cut to at a hyphen: one whose first hyphen
	// before the cap comes sooner is cut at the cap itself.
	minSlugCut = 8

	// fallbackSlug names an alert nothing else names.
	fallbackSlug = "alert"

	// sampleTaskDay is the day the samples' worktrees are named for.
	sampleTaskDay = "20260115"
)

// slugRun is a run of what a slug holds: lower-case letters and digits.
var slugRun = regexp.MustCompile(`[a-z0-9]+`)

// majorVersion is a Go module path's last part that names a major version, as v2 in
// github.com/acme-org/sdk/v2, which says nothing on its own.
var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// AlertTask is the task of a fix of alert on day (YYYYMMDD, the user's): sec-<slug>-<day>,
// the base of the fix's worktree's name, which the worktree maker takes, or the first free
// name past it, <base>-2 up to <base>-99. The slug (AlertSlug) names what fixes the alert.
func AlertTask(a Alert, day string) string {
	return alertTaskPrefix + AlertSlug(a.Kind, a.Package, a.Rule, a.SecretType) + "-" + day
}

// AlertSlug names, for a fix's task, what fixes an alert of kind: a Dependabot alert's
// package by its last part (golang.org/x/net is net; a Go module's major version keeps the
// part before it, github.com/acme-org/sdk/v2 is sdk-v2; a Maven package is its artifact,
// org.apache.logging.log4j:log4j-core is log4j-core; @babel/core is core), a code scanning
// alert's rule by its last part (go/clear-text-logging is clear-text-logging, a dotted ID's
// last part alike), and a leaked secret by its type (GitHub Personal Access Token is
// github-personal-access-token). It is lower case, letters and digits in runs joined by
// single hyphens, at most MaxAlertSlug bytes, cut at a hyphen where one comes late enough,
// and "alert" when nothing is left.
func AlertSlug(kind AlertKind, pkg, rule, secretType string) string {
	switch kind {
	case AlertDependabot:
		return slugOf(packagePart(pkg))
	case AlertCodeScanning:
		return slugOf(lastPart(rule, "/."))
	case AlertSecretScanning:
		return slugOf(secretType)
	default:
		return fallbackSlug
	}
}

// packagePart is a package's last part, as its path or its Maven coordinates name it,
// with a Go module's major version kept beside the part before it.
func packagePart(pkg string) string {
	parts := nonEmptyParts(pkg, "/:")
	if len(parts) == 0 {
		return ""
	}

	last := parts[len(parts)-1]
	if len(parts) > 1 && majorVersion.MatchString(strings.ToLower(last)) {
		return parts[len(parts)-2] + "-" + last
	}

	return last
}

// lastPart is s's last part between any of seps that isn't empty, "" for none.
func lastPart(s, seps string) string {
	parts := nonEmptyParts(s, seps)
	if len(parts) == 0 {
		return ""
	}

	return parts[len(parts)-1]
}

// nonEmptyParts splits s at each of seps, leaving out the empty parts and those of spaces
// alone.
func nonEmptyParts(s, seps string) []string {
	var out []string

	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(seps, r) }) {
		if strings.TrimSpace(part) != "" {
			out = append(out, part)
		}
	}

	return out
}

// slugOf is s as a slug: lower case, its runs of letters and digits joined by single
// hyphens, cut to MaxAlertSlug, "alert" when it holds none.
func slugOf(s string) string {
	slug := strings.Join(slugRun.FindAllString(strings.ToLower(s), -1), "-")

	if len(slug) > MaxAlertSlug {
		// A cut that ends a run keeps it whole; one inside a run goes back to its hyphen.
		cut := slug[:MaxAlertSlug]
		if i := strings.LastIndexByte(cut, '-'); slug[MaxAlertSlug] != '-' && i >= minSlugCut {
			cut = cut[:i]
		}

		slug = strings.TrimRight(cut, "-")
	}

	if slug == "" {
		return fallbackSlug
	}

	return slug
}

// sampleAlertWorktree is the worktree a fix of the sample alert of kind starts in, named as
// a fix names its own.
func sampleAlertWorktree(kind AlertKind) string {
	return AlertTask(sampleAlert(kind), sampleTaskDay)
}

// alertWorktree is the worktree a fix of the alert data holds, of kind, starts in, named as
// a fix names its own, on the samples' day.
func alertWorktree(kind AlertKind, d Data) string {
	return alertTaskPrefix + AlertSlug(kind, d.Package, d.Rule, d.SecretType) + "-" + sampleTaskDay
}
