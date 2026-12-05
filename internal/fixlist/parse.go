package fixlist

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/textutil"
)

// Caps on a list, so a message nobody checked can't make the app hold or write much.
const (
	// MaxItems caps the issues a list holds; Parse keeps the first.
	MaxItems = 50

	// MaxTextRunes caps an issue's text: room for a line that names its code, as agents
	// write them (see clip). A line to add to the description is capped the same.
	MaxTextRunes = 500

	// MaxAmendments caps the lines a list adds to the description, the nested ones among
	// them; Parse keeps the first.
	MaxAmendments = 20
)

// Amendment is one line a list adds to the pull request's description: what it gets wrong
// or misses, and what is true now.
type Amendment struct {
	// Text is the line, one line of plain text.
	Text string `json:"text"`

	// Nested reports a line under the one before it, one level in, as an agent lists the
	// points of a line that introduces them.
	Nested bool `json:"nested"`
}

// Item is one issue of a fix list, as its agent last showed it.
type Item struct {
	// Text is what the issue is, one line, with what the agent wrote for the author after
	// it, and without its commit or its rating.
	Text string `json:"text"`

	// Done reports an issue the agent ticked: fixed and committed.
	Done bool `json:"done"`

	// Commit is the commit that fixed it, as the agent named it after its text: 7 to 40
	// lower-case hex digits, or "" when it named none.
	Commit string `json:"commit"`

	// ForAuthor reports an issue the agent left for the pull request's author to decide,
	// its line ending "— for the author: " and why, and Severity how it rated the issue
	// there ("— for the author, blocking: "), or none.
	ForAuthor bool     `json:"forAuthor"`
	Severity  Severity `json:"severity"`
}

// List is the fix list one message shows.
type List struct {
	// Found reports a message that shows a list: one of its lines is Marker alone.
	Found bool

	// Items are the issues under the last marker, at most MaxItems.
	Items []Item

	// Amendments are the lines the agent wrote under AmendMarker, below the list, to add to
	// the pull request's description: what it gets wrong or misses, at most MaxAmendments,
	// each one line, some under the one before; nil for none.
	Amendments []Amendment
}

// Nothing reports a list the agent found nothing to fix for: the marker with no issue
// under it. It may still add to the description (Amended).
func (l List) Nothing() bool {
	return l.Found && len(l.Items) == 0
}

// Amended reports a list with lines to add to the pull request's description.
func (l List) Amended() bool {
	return len(l.Amendments) > 0
}

// Counts returns how many of the list's issues are fixed, how many there are, and how many
// the agent left for the author.
func (l List) Counts() (fixed, total, forAuthor int) {
	for _, it := range l.Items {
		switch {
		case it.Done:
			fixed++
		case it.ForAuthor:
			forAuthor++
		}
	}

	return fixed, len(l.Items), forAuthor
}

// Writes reports a list the app writes a section of the description for: one with an issue
// the agent means to fix, or lines to add to the description.
func (l List) Writes() bool {
	return l.ToFix() || l.Amended()
}

// ToFix reports a list with at least one issue the agent means to fix: one not left for
// the author.
func (l List) ToFix() bool {
	for _, it := range l.Items {
		if !it.ForAuthor {
			return true
		}
	}

	return false
}

var (
	// itemPattern is one line of a task list: a bullet or a number, the box, and the text.
	itemPattern = regexp.MustCompile(`^\s*(?:[-*+]|\d{1,3}[.)])\s+\[([ xX])\]\s+(.+?)\s*$`)

	// linePattern is one line of a plain list: a bullet or a number, and the text.
	linePattern = regexp.MustCompile(`^\s*(?:[-*+]|\d{1,3}[.)])\s+(.+?)\s*$`)

	// commitPattern is a commit named at the end of an issue's text: in parentheses or
	// brackets, or in backticks, or both.
	commitPattern = regexp.MustCompile("\\s*(?:[(\\[]\\s*`?([0-9a-fA-F]{7,40})`?\\s*[)\\]]|`([0-9a-fA-F]{7,40})`)\\s*$")

	// authorPattern is what an agent writes before why it left an issue for the author: an
	// em or en dash, or one or two hyphens, then "for the author", as the prompt asks, and
	// how it rated the issue (severityWords), after a comma or in parentheses.
	authorPattern = regexp.MustCompile(`(?i)\s+(?:—|–|--?)\s*for the author\b(?:\s*[,;(]?\s*(` + severityWords +
		`)\b\s*\)?)?\s*:?\s*`)
)

// severityWords are the ratings an agent may give an issue it left for the author: the
// prompt's two, and the words agents use for them (severityOf).
const severityWords = `blocking|blocker|non-blocking|nonblocking|not blocking|minor|nice[- ]to[- ]have|optional|nit`

// authorSep is how the app writes what an agent wrote before why it left an issue for the
// author.
const authorSep = " — for the author: "

// Parse reads the fix list message shows: the issues under the last line of it that is
// Marker alone, each a line of a GitHub task list ("- [ ] issue", "- [x] issue (abc1234)",
// "- [ ] issue — for the author, minor: why"), with blank lines between them allowed,
// until the first line that is neither. A code fence around the list is read through, and
// a marker with no issue under it is a list with nothing to fix. A message with no marker
// shows no list. Each issue's text is one line of plain text, at most MaxTextRunes, and the
// list keeps the first MaxItems. Below the list, the lines of a plain list under the last
// AmendMarker after it are what to add to the description, read as the issues are, each
// capped as an issue's text is, the first MaxAmendments kept.
func Parse(message string) List {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")

	start := lastMarker(lines, Marker)
	if start < 0 {
		return List{}
	}

	below := lines[start+1:]
	list := List{Found: true, Items: readItems(below)}

	if amend := lastMarker(below, AmendMarker); amend >= 0 {
		list.Amendments = readAmendments(below[amend+1:])
	}

	return list
}

// lastMarker returns the index of the last of lines that is marker alone, or -1 for none.
func lastMarker(lines []string, marker string) int {
	for i, line := range slices.Backward(lines) {
		if strings.TrimSpace(line) == marker {
			return i
		}
	}

	return -1
}

// readAmendments reads the lines of the plain list lines open with, through blank lines and
// a code fence before the first, until the first line that is neither, each one line of
// plain text, clipped as an issue's is, keeping the first MaxAmendments; nil for none. A
// line indented at least two columns past the first is Nested under the line before it,
// one level in however deep it goes.
func readAmendments(lines []string) []Amendment {
	var (
		out     []Amendment
		indents []int
	)

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || (len(out) == 0 && fence(trimmed)) {
			continue
		}

		m := linePattern.FindStringSubmatch(line)
		if m == nil {
			break
		}

		if text := clip(textutil.OneLine(m[1])); text != "" && len(out) < MaxAmendments {
			out = append(out, Amendment{Text: text})
			indents = append(indents, indentOf(line))
		}
	}

	nest(out, indents)

	return out
}

// nest marks Nested each of amendments after the first whose line starts, at indents, two
// columns or more past the first's.
func nest(amendments []Amendment, indents []int) {
	for i := 1; i < len(amendments); i++ {
		amendments[i].Nested = indents[i] >= indents[0]+2
	}
}

// indentOf returns the column line's text starts at, a tab taking it on to the next
// multiple of four.
func indentOf(line string) int {
	col := 0

	for _, r := range line {
		switch r {
		case ' ':
			col++
		case '\t':
			col += 4 - col%4
		default:
			return col
		}
	}

	return col
}

// readItems reads the issues of the task list lines open with, through blank lines and a
// code fence before the first, until the first line that is neither an issue nor blank,
// keeping the first MaxItems; never nil.
func readItems(lines []string) []Item {
	items := []Item{}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || (len(items) == 0 && fence(trimmed)) {
			continue
		}

		m := itemPattern.FindStringSubmatch(line)
		if m == nil {
			break
		}

		if it, ok := parseItem(m[1] != " ", m[2]); ok && len(items) < MaxItems {
			items = append(items, it)
		}
	}

	return items
}

// parseItem reads one issue from its box's state and its text: the commit named at the end
// of a ticked one, as the prompt has the agent write it, and what the agent left for the
// author, rated or not, the rating taken out of the text. An unticked issue names no
// commit, so a number in brackets at its end, as "(10485760)", stays its text. It reports
// false for an issue with no text.
func parseItem(done bool, raw string) (Item, bool) {
	text := textutil.OneLine(raw)
	it := Item{Done: done}

	if m := commitPattern.FindStringSubmatchIndex(text); done && m != nil {
		at := 2 // the commit in parentheses or brackets, else the one in backticks alone
		if m[at] < 0 {
			at = 4
		}

		it.Commit, text = strings.ToLower(text[m[at]:m[at+1]]), strings.TrimSpace(text[:m[0]])
	}

	if loc := authorPattern.FindStringSubmatchIndex(text); loc != nil {
		if loc[2] >= 0 {
			it.Severity = severityOf(text[loc[2]:loc[3]])
		}

		why := strings.TrimSpace(strings.TrimLeft(text[loc[1]:], ",; "))
		text = strings.TrimSpace(text[:loc[0]])
		it.ForAuthor = true

		if why != "" {
			text += authorSep + why
		} else {
			text += strings.TrimRight(authorSep, " :")
		}
	}

	it.Text = clip(text)

	return it, it.Text != ""
}

// fence reports a line that opens or closes a code fence.
func fence(line string) bool {
	return strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~")
}

// StartsList reports whether message, as the start of a session's last message, starts
// with a fix list: its first line that isn't blank or a code fence is Marker alone. It
// reads only the start, so a follower can tell from the few hundred characters a session
// keeps whether the whole message is worth reading.
func StartsList(message string) bool {
	for line := range strings.Lines(message) {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || fence(trimmed) {
			continue
		}

		return trimmed == Marker
	}

	return false
}

// Text returns the list as markdown without its marker: each issue as a line of a GitHub
// task list, ticked when it is done, its commit after it. It is what a person may paste
// into a review: the marker never leaves the app.
func (l List) Text() string {
	var b strings.Builder

	for _, it := range l.Items {
		b.WriteString(taskLine(it, true))
		b.WriteByte('\n')
	}

	if l.Nothing() {
		b.WriteString("Nothing to fix.\n")
	}

	return b.String()
}

// taskLine writes it as one line of a GitHub task list, ticked with its commit after it
// when it is done and ticks says to.
func taskLine(it Item, ticks bool) string {
	box := "- [ ] "
	if ticks && it.Done {
		box = "- [x] "
	}

	line := box + it.Text
	if ticks && it.Done && it.Commit != "" {
		line += " (" + it.Commit + ")"
	}

	return line
}

// clipSlack is how far back from the cap clip looks for the end of a word to cut at.
const clipSlack = 40

// clip cuts text, one line, to at most MaxTextRunes: at the end of a word near the cap, and
// before a code span the cut would leave open, with an ellipsis after it, so a clipped
// issue reads as cut and never spills a backtick into what follows it.
func clip(text string) string {
	runes := []rune(text)
	if len(runes) <= MaxTextRunes {
		return text
	}

	cut := runes[:MaxTextRunes-1] // room for the ellipsis
	if space := lastSpace(cut); space >= len(cut)-clipSlack {
		cut = cut[:space]
	}

	out := string(cut)
	if strings.Count(out, "`")%2 == 1 {
		out = out[:strings.LastIndex(out, "`")]
	}

	return strings.TrimSpace(out) + "…"
}

// lastSpace returns the index of the last space in runes, or -1 for none.
func lastSpace(runes []rune) int {
	for i, r := range slices.Backward(runes) {
		if r == ' ' {
			return i
		}
	}

	return -1
}
