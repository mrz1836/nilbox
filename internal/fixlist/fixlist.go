// Package fixlist is the checklist of a fix pass: a coding agent asked to fix what it finds
// on a pull request, rather than only review it, shows what it found as a GitHub task list
// under Marker, ticking each issue once it is fixed and committed, and below it, under
// AmendMarker, what the description should add or correct. The app reads that list back from
// the agent's own files, never from GitHub, and writes its own copy of it into the pull
// request's description, between SectionStart and SectionEnd, so the author sees what was
// fixed.
//
// It is a leaf: it reads nothing and writes nothing, so the prompts, the launcher, the
// follower of fix passes, and the window's services share one spelling of each marker.
package fixlist

import (
	"strings"

	"github.com/mrz1836/nilbox/internal/brand"
)

// The markers, each an HTML comment, which GitHub's markdown and the agents' terminals show
// as nothing at all or as a line of their own.
const (
	// Marker is the line a fix prompt's agent writes, alone, as the first line of every
	// message that shows its list of issues, so the app can tell that message from the rest.
	Marker = "<!-- " + brand.Slug + ":fixes -->"

	// AmendMarker is the line a fix prompt's agent writes, alone, below its list, over what
	// the pull request's description gets wrong or misses: the app adds those lines to its
	// section, under the author's own text, which no one but the author changes.
	AmendMarker = "<!-- " + brand.Slug + ":amend -->"

	// SectionStart and SectionEnd bound the section the app writes at the end of a pull
	// request's description, and the only text there it ever rewrites.
	SectionStart = "<!-- " + brand.Slug + ":fixes:start -->"
	SectionEnd   = "<!-- " + brand.Slug + ":fixes:end -->"
)

// InPrompt reports whether text, a prompt's text or the prompt filled in, asks its agent for
// a fix list: one of its lines holds Marker alone, so a launch with it is a fix pass.
func InPrompt(text string) bool {
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) == Marker {
			return true
		}
	}

	return false
}
