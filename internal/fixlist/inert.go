package fixlist

import (
	"regexp"
	"strings"
)

// Text the app writes into a list it hands an agent, as a batch's checklist names a
// package, a rule, or a file, comes from a repository, so it must never read as part of the
// list when the agent shows the list back: Inert takes out of it everything Parse reads as
// the list's own.

var (
	// inertAuthor is "for the author", which, after a dash, marks an issue left for the
	// author (authorPattern): its last word is quoted, so no dash before it reads as that.
	inertAuthor = regexp.MustCompile(`(?i)(for\s+the\s+)(author)\b`)

	// inertBox is a task list's box, "[ ]", "[x]", or "[X]", and inertTag a batch's unit tag,
	// "[U3]" or "[u3]", as Item.Unit reads either: each is written in parentheses.
	inertBox = regexp.MustCompile(`\[([ xX])\]`)
	inertTag = regexp.MustCompile(`\[([Uu][0-9]+)\]`)
)

// Inert is text with nothing Parse reads as a list's own: no marker, nor any HTML comment's
// delimiter, removed until none is left, so no removal joins the text around it into one;
// "for the author" quoted as "for the 'author'", so no dash before it marks an issue left
// for the author; a task list's box and a unit's tag, "[x]" and "[U3]", written "(x)" and
// "(U3)"; and the rest as it is. The caller makes it one line first.
func Inert(text string) string {
	for {
		cleaned := strings.ReplaceAll(strings.ReplaceAll(text, "<!--", ""), "-->", "")
		if cleaned == text {
			break
		}

		text = cleaned
	}

	text = inertAuthor.ReplaceAllString(text, "${1}'${2}'")
	text = inertBox.ReplaceAllString(text, "(${1})")

	return inertTag.ReplaceAllString(text, "(${1})")
}
