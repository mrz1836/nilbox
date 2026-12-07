package fixlist

import (
	"regexp"
	"strconv"
	"strings"
)

// A batch's checklist tags each of its lines with the fix unit it is, [U1], [U2], and on,
// in the order the app wrote them, so the app tells which unit each line the agent shows
// back is, whatever else the agent did to the line: ticked it, named its commit, or left it
// for the author and said why.

// unitTag is a unit's tag at the start of an item's text, as UnitTag writes it, the agent
// having set it in bold or in backticks or not: [U3], **[U3]**, `[U3]`.
var unitTag = regexp.MustCompile("^(?:\\*\\*|`)?\\[[Uu]([1-9][0-9]{0,2})\\](?:\\*\\*|`)?(?:\\s|$)")

// UnitTag is the tag of a batch's checklist's line n, counted from 1: [U3] for 3.
func UnitTag(n int) string {
	return "[U" + strconv.Itoa(n) + "]"
}

// Unit returns the number of the unit whose tag the item's text starts with (UnitTag: 3 for
// [U3]), as a batch's checklist tags each line, and 0 for an item with none.
func (it Item) Unit() int {
	m := unitTag.FindStringSubmatch(it.Text)
	if m == nil {
		return 0
	}

	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}

	return n
}

// Why returns why the agent left the item undone, as it wrote it after "— for the author:"
// at the line's end, one line of plain text; "" for an item it ticked, one it left without
// saying why, and one it didn't leave for the author.
func (it Item) Why() string {
	if it.Done || !it.ForAuthor {
		return ""
	}

	_, why, ok := strings.Cut(it.Text, authorSep)
	if !ok {
		return ""
	}

	return strings.TrimSpace(why)
}
