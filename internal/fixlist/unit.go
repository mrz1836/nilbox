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

// ParseBatch reads a batch's checklist from message: under the last line of it that is
// Marker alone, every line of a task list whose text starts with a unit's tag (Item.Unit),
// read as Parse reads an issue, through whatever else lies between them (a heading between
// groups, a note under a line, a blank line, a code fence) to the message's end, since a
// batch's lines are told apart by their tags rather than by where the list ends. A tag shown
// twice is read from its last line, in the place of its first; at most MaxItems are kept. A
// message with no marker shows no list. Parse, which a fix pass's list is read with, still
// ends its list at the first other line, so the description's amendments and the summary
// below it are never read as issues.
func ParseBatch(message string) List {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")

	start := lastMarker(lines, Marker)
	if start < 0 {
		return List{}
	}

	list := List{Found: true, Items: []Item{}}
	at := map[int]int{}

	for _, line := range lines[start+1:] {
		it, ok := unitLine(line)

		switch i, seen := at[it.Unit()]; {
		case !ok:
		case seen:
			list.Items[i] = it
		case len(list.Items) < MaxItems:
			at[it.Unit()] = len(list.Items)
			list.Items = append(list.Items, it)
		}
	}

	return list
}

// unitLine reads line as a batch's checklist's line: an issue of a task list (parseItem)
// whose text starts with a unit's tag, false for any other line.
func unitLine(line string) (Item, bool) {
	m := itemPattern.FindStringSubmatch(line)
	if m == nil {
		return Item{}, false
	}

	it, ok := parseItem(m[1] != " ", m[2])

	return it, ok && it.Unit() > 0
}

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
