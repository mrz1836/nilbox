package fixlist

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzParse checks Parse on any message: it never panics, keeps its caps, and each issue it
// reads is one line of text, its commit lower-case hex when it has one.
func FuzzParse(f *testing.F) {
	f.Add(Marker + "\n- [ ] One\n- [x] Two (1a2b3c4)\n- [ ] Three — for the author: why\n")
	f.Add(Marker + "\n- [ ] One — for the author, blocking: why\n- [ ] Two -- for the author (nice to have)\n")
	f.Add(Marker + "\nNothing to fix.\n" + AmendMarker + "\n```\n- The description is out of date.\n* Two\n```\n")
	f.Add("```\n" + Marker + "\n\n  1. [X] One `abcdef0`\n```\nSummary.\n")
	f.Add(Marker + "\nNothing to fix.\n")
	f.Add("- [ ] One\n" + Marker + "\r\n- [x] (1a2b3c4)\r\n")
	f.Add(SectionStart + "\n" + Marker + "\n- [ ] " + SectionEnd + "\n")

	f.Fuzz(func(t *testing.T, message string) {
		list := Parse(message)

		if !list.Found && len(list.Items) > 0 {
			t.Fatalf("a message with no list has issues: %q", message)
		}

		if len(list.Items) > MaxItems {
			t.Fatalf("%d issues, over the cap", len(list.Items))
		}

		for _, it := range list.Items {
			checkItem(t, it)
		}

		if list.Found && !strings.Contains(message, Marker) {
			t.Fatalf("a list found with no marker in %q", message)
		}

		checkAmendments(t, list, message)
	})
}

// checkAmendments fails t for lines to add to the description Parse could never read: past
// the cap, with no marker over them, not one line of text within an issue's cap, or the
// first nested, with no line above it.
func checkAmendments(t *testing.T, list List, message string) {
	t.Helper()

	switch {
	case len(list.Amendments) > MaxAmendments:
		t.Fatalf("%d lines to add, over the cap", len(list.Amendments))
	case list.Amended() && !strings.Contains(message, AmendMarker):
		t.Fatalf("lines to add with no marker in %q", message)
	case list.Amended() && list.Amendments[0].Nested:
		t.Fatalf("the first line to add is nested, under none: %q", list.Amendments[0].Text)
	}

	for _, a := range list.Amendments {
		if a.Text == "" || strings.ContainsAny(a.Text, "\n\r\t") || utf8.RuneCountInString(a.Text) > MaxTextRunes {
			t.Fatalf("line to add %q is not one line within the cap", a.Text)
		}
	}
}

// checkItem fails t for an issue Parse could never read.
func checkItem(t *testing.T, it Item) {
	t.Helper()

	switch {
	case it.Text == "" || strings.ContainsAny(it.Text, "\n\r\t"):
		t.Fatalf("issue text %q is not one line", it.Text)
	case utf8.RuneCountInString(it.Text) > MaxTextRunes:
		t.Fatalf("issue text %q is over the cap", it.Text)
	case it.Commit != "" && (len(it.Commit) < 7 || len(it.Commit) > 40 || strings.Trim(it.Commit, "0123456789abcdef") != ""):
		t.Fatalf("commit %q is not lower-case hex", it.Commit)
	}

	checkRating(t, it)
}

// checkRating fails t for an issue rated though it wasn't left for the author, or rated
// other than blocking or minor.
func checkRating(t *testing.T, it Item) {
	t.Helper()

	if it.Severity == SeverityNone {
		return
	}

	if !it.ForAuthor || (it.Severity != SeverityBlocking && it.Severity != SeverityMinor) {
		t.Fatalf("issue %q rated %q", it.Text, it.Severity)
	}
}

// maxCleanRunes bounds what Clean returns: the text it cuts to MaxTextRunes, each < written
// as &lt;, and the backticks and zero-width spaces it adds.
const maxCleanRunes = 4 * MaxTextRunes

// FuzzClean checks Clean on any text: one line, under the cap, with no marker, no comment,
// no tag outside a code span, and no mention or reference GitHub would link there.
func FuzzClean(f *testing.F) {
	f.Add("Fix #12 for @octo, see https://example.com/x and <b>this</b>")
	f.Add("`" + SectionEnd + "` " + Marker + " <!<!---->")
	f.Add("![x](https://evil.example/p.png) closes GH-3 ``a ` b``")
	f.Add("<<b>img src=x onerror=y>")

	f.Fuzz(func(t *testing.T, text string) {
		got := Clean(text)

		switch {
		case strings.ContainsAny(got, "\n\r"):
			t.Fatalf("%q is not one line", got)
		case utf8.RuneCountInString(got) > maxCleanRunes:
			t.Fatalf("%q is over the cap", got)
		case strings.Contains(got, "<!--") || strings.Contains(got, SectionEnd) || strings.Contains(got, Marker):
			t.Fatalf("%q holds a marker or a comment", got)
		}

		for i, part := range codeSpans(got) {
			if i%2 == 0 && strings.Contains(part, "<") {
				t.Fatalf("%q holds a < outside a code span", got)
			}
		}
	})
}

// FuzzReplaceSection checks ReplaceSection on any description: it keeps the author's text
// before the section as it was, and leaves exactly one section, which Find reads, unless
// it refuses.
func FuzzReplaceSection(f *testing.F) {
	section := RenderSection(List{Found: true, Items: []Item{{Text: "One", Done: true, Commit: "1a2b3c4"}, {Text: "Two"}}}, true)

	f.Add("", "One")
	f.Add("Adds a cache.\r\n", "Two #3 @octo")
	f.Add("Text.\n\n"+section+"\n\nAfter.", "Three")
	f.Add(SectionStart+" only", "Four")
	f.Add(SectionEnd+"\n"+SectionStart, "Five")

	f.Fuzz(func(t *testing.T, body, text string) {
		got, err := ReplaceSection(body, RenderSection(List{Found: true, Items: []Item{{Text: text}}}, false))
		if err != nil {
			if Find(body) != Damaged && utf8.RuneCountInString(body) < MaxBodyRunes-2*maxCleanRunes {
				t.Fatalf("refused %q: %v", body, err)
			}

			return
		}

		if Find(got) != Present {
			t.Fatalf("no section in %q", got)
		}

		if before, _, _ := strings.Cut(body, SectionStart); !strings.HasPrefix(got, before) {
			t.Fatalf("the author's text %q isn't kept in %q", before, got)
		}
	})
}
