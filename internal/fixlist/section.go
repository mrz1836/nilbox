package fixlist

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxBodyRunes is the longest description GitHub takes for a pull request: ReplaceSection
// refuses a description that would be longer.
const MaxBodyRunes = 65536

var (
	// ErrDamaged is returned by ReplaceSection for a description whose markers aren't one
	// start and one end after it: someone edited the section by hand, and the app no longer
	// knows which text is its own.
	ErrDamaged = errors.New("the fixes section's markers in the description are damaged")

	// ErrTooLong is returned by ReplaceSection for a description that would be longer than
	// GitHub takes.
	ErrTooLong = errors.New("the description would be longer than GitHub allows")
)

// Presence is what a pull request's description holds of the app's section.
type Presence string

// What a description can hold of the section.
const (
	// Absent is a description with neither of the section's markers.
	Absent Presence = "absent"

	// Present is a description with exactly one start and one end after it.
	Present Presence = "present"

	// Damaged is any other: one marker without the other, more than one of either, or the
	// end before the start.
	Damaged Presence = "damaged"
)

// sectionHeading heads the section's list in the description, and amendHeading what the
// agent added to the description below it.
const (
	sectionHeading = "**Fixes from review**"
	amendHeading   = "**Amended in review**"
)

// RenderSection returns the section the app keeps at the end of a pull request's
// description for list: its start marker, a divider that sets it apart from the author's
// text, a heading, each issue as a line of a GitHub task list, which GitHub counts as tasks,
// then, under a heading of their own, the lines the agent added to the description, each
// cleaned for GitHub (Clean), a nested one indented under the line before it, and its end
// marker. A list with nothing but lines to add leaves the issues' heading out; one without
// them writes the section as it always has. ticks says whether a fixed issue shows ticked
// with its commit: only once the fixes are pushed, so the description never says an issue
// is fixed before the fix is on GitHub.
func RenderSection(list List, ticks bool) string {
	var b strings.Builder

	b.WriteString(SectionStart + "\n\n---\n\n")

	amendments := cleanAmendments(list.Amendments)

	if len(list.Items) > 0 || len(amendments) == 0 {
		b.WriteString(sectionHeading + "\n\n")

		for _, it := range list.Items {
			it.Text = Clean(it.Text)
			if it.Text == "" {
				continue
			}

			b.WriteString(taskLine(it, ticks))
			b.WriteByte('\n')
		}

		b.WriteByte('\n')
	}

	if len(amendments) > 0 {
		writeAmendments(&b, amendments)
	}

	b.WriteString(SectionEnd)

	return b.String()
}

// writeAmendments writes to b the section's lines to add to the description, cleaned, under
// their heading, a nested one indented under the line before it.
func writeAmendments(b *strings.Builder, amendments []Amendment) {
	b.WriteString(amendHeading + "\n\n")

	for _, a := range amendments {
		if a.Nested {
			b.WriteString("  ")
		}

		b.WriteString("- " + a.Text + "\n")
	}

	b.WriteByte('\n')
}

// cleanAmendments returns amendments each cleaned for GitHub (Clean), without those it
// leaves empty. A nested line stays nested only under a line kept: one under a line left
// out, or with none above it, goes on as a line of its own.
func cleanAmendments(amendments []Amendment) []Amendment {
	out := make([]Amendment, 0, len(amendments))
	parent := false // the last line that isn't nested was kept

	for _, a := range amendments {
		text := Clean(a.Text)

		if !a.Nested {
			parent = text != ""
		}

		if text != "" {
			out = append(out, Amendment{Text: text, Nested: a.Nested && parent})
		}
	}

	return out
}

// Find reports what body, a pull request's description, holds of the app's section.
func Find(body string) Presence {
	_, _, presence := sectionBounds(body)

	return presence
}

// sectionBounds returns where the section in body starts and ends, its end marker
// included, and what body holds of it; the bounds are -1 unless it is Present.
func sectionBounds(body string) (start, end int, presence Presence) {
	starts, ends := strings.Count(body, SectionStart), strings.Count(body, SectionEnd)

	switch {
	case starts == 0 && ends == 0:
		return -1, -1, Absent
	case starts != 1 || ends != 1:
		return -1, -1, Damaged
	}

	start, end = strings.Index(body, SectionStart), strings.Index(body, SectionEnd)
	if end < start+len(SectionStart) {
		return -1, -1, Damaged
	}

	return start, end + len(SectionEnd), Present
}

// ReplaceSection returns body, a pull request's description, with section, as
// RenderSection makes it, in place of the section it holds, or after its text, past a blank
// line, when it holds none. Every byte of the author's text is kept as it is, their line
// endings included. A description whose markers are damaged is ErrDamaged, and one that
// would be longer than GitHub takes (MaxBodyRunes) is ErrTooLong.
func ReplaceSection(body, section string) (string, error) {
	start, end, presence := sectionBounds(body)

	var out string

	switch presence {
	case Damaged:
		return "", ErrDamaged
	case Present:
		out = body[:start] + section + body[end:]
	case Absent:
		out = body + separator(body) + section
	}

	if utf8.RuneCountInString(out) > MaxBodyRunes {
		return "", ErrTooLong
	}

	return out, nil
}

// separator is what goes between body and a section appended after it: nothing for an
// empty body, else what makes the section start after a blank line.
func separator(body string) string {
	switch {
	case strings.TrimSpace(body) == "":
		return ""
	case strings.HasSuffix(body, "\n\n"), strings.HasSuffix(body, "\r\n\r\n"):
		return ""
	case strings.HasSuffix(body, "\n"):
		return "\n"
	default:
		return "\n\n"
	}
}
