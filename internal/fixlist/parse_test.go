package fixlist

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// message is an agent's message showing a fix list: the marker, then lines.
func message(lines ...string) string {
	return Marker + "\n" + strings.Join(lines, "\n") + "\n"
}

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message string
		want    List
	}{
		{name: "no marker", message: "- [ ] An issue\n", want: List{}},
		{name: "empty", message: "", want: List{}},
		{
			name:    "the issues found",
			message: message("- [ ] Nil map write in `cache.Put`", "- [ ] No test for the empty key"),
			want: List{Found: true, Items: []Item{
				{Text: "Nil map write in `cache.Put`"}, {Text: "No test for the empty key"},
			}},
		},
		{
			name: "fixed, with commits, and one left for the author",
			message: message(
				"- [x] Nil map write in cache.Put (1a2b3c4)",
				"- [X] Missing test `9f8e7d6c5b4a39281706f5e4d3c2b1a098765432`",
				"- [ ] Rename the public API — for the author: it breaks callers",
				"- [ ] Pick a cache size -- for the author: a product call",
				"- [x] Close the file [abcdef0]",
			),
			want: List{Found: true, Items: []Item{
				{Text: "Nil map write in cache.Put", Done: true, Commit: "1a2b3c4"},
				{Text: "Missing test", Done: true, Commit: "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"},
				{Text: "Rename the public API — for the author: it breaks callers", ForAuthor: true},
				{Text: "Pick a cache size — for the author: a product call", ForAuthor: true},
				{Text: "Close the file", Done: true, Commit: "abcdef0"},
			}},
		},
		{
			name: "nothing to fix", message: message("Nothing to fix."),
			want: List{Found: true, Items: []Item{}},
		},
		{
			name: "the last marker wins",
			message: message("- [ ] Old issue") + "\nThen I fixed it.\n\n" +
				message("- [x] Old issue (1a2b3c4)", "- [ ] New issue"),
			want: List{Found: true, Items: []Item{
				{Text: "Old issue", Done: true, Commit: "1a2b3c4"}, {Text: "New issue"},
			}},
		},
		{
			name:    "in a code fence, indented, with blank lines between, stopping at the summary",
			message: "```\n  " + Marker + "\n\n  * [ ] First\n\n  1. [x] Second (ABCDEF1)\n```\n\nFixed one, left one.\n- [ ] Not in the list\n",
			want: List{Found: true, Items: []Item{
				{Text: "First"}, {Text: "Second", Done: true, Commit: "abcdef1"},
			}},
		},
		{
			name:    "CRLF line ends",
			message: Marker + "\r\n- [ ] First\r\n- [x] Second (1a2b3c4)\r\n",
			want: List{Found: true, Items: []Item{
				{Text: "First"}, {Text: "Second", Done: true, Commit: "1a2b3c4"},
			}},
		},
		{
			name:    "a SHA that's too short, or not hex, stays in the text",
			message: message("- [x] Fix it (1a2b3c)", "- [x] Fix that (zzzzzzz)", "- [x] Fix 1a2b3c4d"),
			want: List{Found: true, Items: []Item{
				{Text: "Fix it (1a2b3c)", Done: true},
				{Text: "Fix that (zzzzzzz)", Done: true},
				{Text: "Fix 1a2b3c4d", Done: true},
			}},
		},
		{
			name:    "control characters and hidden marks become one plain line",
			message: message("- [ ] Fix\tthe \u202ewidget\x1b[31m"),
			want:    List{Found: true, Items: []Item{{Text: "Fix the widget [31m"}}},
		},
		{
			name:    "a box with no text is no issue",
			message: message("- [x] (1a2b3c4)", "- [ ] Real"),
			want:    List{Found: true, Items: []Item{{Text: "Real"}}},
		},
		{
			name:    "only a ticked issue names a commit, so an unticked one keeps a number at its end",
			message: message("- [ ] Upload limit is wrong (10485760)", "- [x] Raise the upload limit (10485760) (1a2b3c4)"),
			want: List{Found: true, Items: []Item{
				{Text: "Upload limit is wrong (10485760)"},
				{Text: "Raise the upload limit (10485760)", Done: true, Commit: "1a2b3c4"},
			}},
		},
		{
			name: "rated for the author, as the prompt asks and as agents vary it, the rating out of the text",
			message: message(
				"- [ ] Rename the public API — for the author, blocking: it breaks callers",
				"- [ ] Pick a cache size — for the author, minor: a product call",
				"- [ ] Drop the flag -- For the Author (Blocker): it ships on",
				"- [ ] Name it better – for the author (non-blocking): taste",
				"- [ ] Add a benchmark - for the author; nice to have: later",
				"- [ ] Split the file — for the author, not blocking",
			),
			want: List{Found: true, Items: []Item{
				{Text: "Rename the public API — for the author: it breaks callers", ForAuthor: true, Severity: SeverityBlocking},
				{Text: "Pick a cache size — for the author: a product call", ForAuthor: true, Severity: SeverityMinor},
				{Text: "Drop the flag — for the author: it ships on", ForAuthor: true, Severity: SeverityBlocking},
				{Text: "Name it better — for the author: taste", ForAuthor: true, Severity: SeverityMinor},
				{Text: "Add a benchmark — for the author: later", ForAuthor: true, Severity: SeverityMinor},
				{Text: "Split the file — for the author", ForAuthor: true, Severity: SeverityMinor},
			}},
		},
		{
			name: "a why that starts with a rating's word, or a word that is none, is no rating",
			message: message(
				"- [ ] Pin the version — for the author: blocking the release needs a call",
				"- [ ] Rename it — for the author, because: callers break",
			),
			want: List{Found: true, Items: []Item{
				{Text: "Pin the version — for the author: blocking the release needs a call", ForAuthor: true},
				{Text: "Rename it — for the author: because: callers break", ForAuthor: true},
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, Parse(tt.message))
		})
	}
}

func TestParseCapsTheList(t *testing.T) {
	t.Parallel()

	lines := make([]string, 0, MaxItems+5)
	for range MaxItems + 5 {
		lines = append(lines, "- [ ] "+strings.Repeat("é", MaxTextRunes+10))
	}

	list := Parse(message(lines...))
	assert.Len(t, list.Items, MaxItems)

	for _, it := range list.Items {
		assert.Equal(t, strings.Repeat("é", MaxTextRunes-1)+"…", it.Text)
	}
}

// TestParseClipsALongIssueAtAWordAndBeforeAnOpenCodeSpan checks an issue past the cap is
// cut at the end of a word near it, with an ellipsis, and before a code span the cut would
// leave open, so its backtick never spills into what follows it on GitHub.
func TestParseClipsALongIssueAtAWordAndBeforeAnOpenCodeSpan(t *testing.T) {
	t.Parallel()

	words := strings.TrimSpace(strings.Repeat("word ", MaxTextRunes/5+10))
	it := Parse(message("- [ ] " + words)).Items[0]
	assert.True(t, strings.HasSuffix(it.Text, "word…"), "cut at a word's end: %q", it.Text[len(it.Text)-20:])
	assert.LessOrEqual(t, utf8.RuneCountInString(it.Text), MaxTextRunes)

	path := "pkg/internal/storage/actionstore/aerospike/index.go"
	long := "The sweep silently leaves coins out" + strings.Repeat(" of the range", 34) + " (`" + path + "`) (421fe67c)"
	it = Parse(message("- [x] " + long)).Items[0]
	assert.NotContains(t, it.Text, "`", "the code span the cut would open is left out")
	assert.True(t, strings.HasSuffix(it.Text, "…"))
	assert.Equal(t, "421fe67c", it.Commit, "the commit is read before the cut")
}

func TestListCounts(t *testing.T) {
	t.Parallel()

	list := Parse(message(
		"- [x] One (1a2b3c4)", "- [ ] Two", "- [ ] Three — for the author: why", "- [x] Four",
	))

	fixed, total, forAuthor := list.Counts()
	assert.Equal(t, []int{2, 4, 1}, []int{fixed, total, forAuthor})
	assert.True(t, list.ToFix())
	assert.False(t, list.Nothing())

	onlyAuthor := Parse(message("- [ ] Decide — for the author: a product call"))
	assert.False(t, onlyAuthor.ToFix(), "a list left wholly to the author has nothing to fix")

	nothing := Parse(message("Nothing to fix."))
	assert.True(t, nothing.Nothing())
	assert.False(t, nothing.ToFix())
	assert.False(t, List{}.Nothing(), "no list says nothing")
}

func TestListVerdict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		lines []string
		want  Verdict
	}{
		{name: "nothing to fix", lines: []string{"Nothing to fix."}, want: VerdictApprove},
		{name: "all fixed", lines: []string{"- [x] One (1a2b3c4)", "- [x] Two"}, want: VerdictApprove},
		{
			name:  "only minor issues left",
			lines: []string{"- [x] One (1a2b3c4)", "- [ ] Two — for the author, minor: later"},
			want:  VerdictApproveWithNotes,
		},
		{
			name: "one blocks the merge, whatever else is left",
			lines: []string{
				"- [ ] One — for the author, minor: later", "- [ ] Two — for the author, blocking: it breaks callers",
				"- [ ] Three — for the author: unrated",
			},
			want: VerdictRequestChanges,
		},
		{
			name:  "an unrated issue left is the user's call",
			lines: []string{"- [x] One", "- [ ] Two — for the author, minor: later", "- [ ] Three — for the author: why"},
			want:  VerdictNone,
		},
		{
			name:  "an issue still to fix: the agent isn't done",
			lines: []string{"- [ ] One", "- [ ] Two — for the author, blocking: it breaks callers"},
			want:  VerdictNone,
		},
		{
			name:  "a rating on an issue fixed counts for nothing",
			lines: []string{"- [x] One — for the author, blocking: why (1a2b3c4)"},
			want:  VerdictApprove,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, Parse(message(tt.lines...)).Verdict())
		})
	}

	assert.Equal(t, VerdictNone, List{}.Verdict(), "no list recommends nothing")
}

func TestStartsList(t *testing.T) {
	t.Parallel()

	for message, want := range map[string]bool{
		Marker + "\n- [ ] One":           true,
		"\n\n  " + Marker + "\n":         true,
		"```\n" + Marker + "\n- [ ] One": true,
		Marker:                           true,
		"Here's the list:\n" + Marker:    false,
		"":                               false,
		SectionStart:                     false,
		"- [ ] One\n" + Marker:           false,
	} {
		assert.Equal(t, want, StartsList(message), "%q", message)
	}
}

func TestListText(t *testing.T) {
	t.Parallel()

	list := Parse(message("- [x] One (1a2b3c4)", "- [ ] Two — for the author: why", "- [x] Three"))
	assert.Equal(t, "- [x] One (1a2b3c4)\n- [ ] Two — for the author: why\n- [x] Three\n", list.Text())
	assert.NotContains(t, list.Text(), Marker)

	assert.Equal(t, "Nothing to fix.\n", Parse(message("Nothing to fix.")).Text())
	assert.Empty(t, List{}.Text())
}

func TestParseReadsWhatToAddToTheDescription(t *testing.T) {
	t.Parallel()

	list := Parse(message(
		"- [x] Nil map write (1a2b3c4)",
		"- [ ] Rename it — for the author, minor: later",
		"",
		AmendMarker,
		"",
		"- The bugs listed above are fixed by later commits: retry scheduling and the stale tier.",
		"* **Testing:** go test ./... and the Docker suite.",
		"",
		"Fixed one, left one.",
		"- Not an amendment: past the summary.",
	))

	assert.Len(t, list.Items, 2, "the list stops at the marker over the amendments")
	assert.Equal(t, []Amendment{
		{Text: "The bugs listed above are fixed by later commits: retry scheduling and the stale tier."},
		{Text: "**Testing:** go test ./... and the Docker suite."},
	}, list.Amendments)
	assert.True(t, list.Amended())
	assert.True(t, list.Writes())

	only := Parse(message("Nothing to fix.", "", AmendMarker, "```", "- The description is out of date.", "```"))
	assert.True(t, only.Nothing(), "nothing to fix in the code")
	assert.Equal(t, []Amendment{{Text: "The description is out of date."}}, only.Amendments, "read through a fence")
	assert.True(t, only.Writes(), "the description still has something to add")
	assert.False(t, only.ToFix())

	before := Parse(AmendMarker + "\n- Too early.\n" + message("- [ ] One"))
	assert.Nil(t, before.Amendments, "an amendment above the list is not the list's")
	assert.Nil(t, Parse(message("- [ ] One")).Amendments)
	assert.False(t, Parse(message("- [ ] One")).Amended())

	lines := make([]string, 0, MaxAmendments+3)
	for range MaxAmendments + 3 {
		lines = append(lines, "- "+strings.Repeat("é", MaxTextRunes+10))
	}

	capped := Parse(message(append([]string{"Nothing to fix.", AmendMarker}, lines...)...))
	assert.Len(t, capped.Amendments, MaxAmendments)
	assert.Equal(t, strings.Repeat("é", MaxTextRunes-1)+"…", capped.Amendments[0].Text, "clipped as an issue is")
}

func TestParseNestsALineUnderTheOneBeforeIt(t *testing.T) {
	t.Parallel()

	list := Parse(message(
		"Nothing to fix.",
		"",
		AmendMarker,
		"- The Change section is out of date.",
		"- Impact / Risk should say three things:",
		"  - The change is additive.",
		"  - With no caller gater, behavior is unchanged.",
		"      - Deeper still is one level in.",
		"\t- So is a tab.",
		"- Back out again.",
	))
	assert.Equal(t, []Amendment{
		{Text: "The Change section is out of date."},
		{Text: "Impact / Risk should say three things:"},
		{Text: "The change is additive.", Nested: true},
		{Text: "With no caller gater, behavior is unchanged.", Nested: true},
		{Text: "Deeper still is one level in.", Nested: true},
		{Text: "So is a tab.", Nested: true},
		{Text: "Back out again."},
	}, list.Amendments)

	indented := Parse(message("Nothing to fix.", AmendMarker, "  - Indented as a whole.", "  - Its own line.", "    - Under it."))
	assert.Equal(t, []Amendment{
		{Text: "Indented as a whole."}, {Text: "Its own line."}, {Text: "Under it.", Nested: true},
	}, indented.Amendments, "nested past the first line's indent, wherever the list starts")
}
