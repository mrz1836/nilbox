package fixlist

import (
	"regexp"
	"strings"

	"github.com/mrz1836/nilbox/internal/textutil"
)

// zeroWidth is the zero-width space Clean puts into a mention or a reference, so GitHub
// shows it as written but links nothing and notifies no one.
const zeroWidth = "\u200b"

var (
	// htmlTag is an HTML tag, which GitHub's markdown would render.
	htmlTag = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9-]*(?:\s[^<>]*)?/?>`)

	// mention is an @ that GitHub reads as a mention of a user or a team.
	mention = regexp.MustCompile(`(^|[^0-9A-Za-z_])@([0-9A-Za-z])`)

	// reference is a reference to an issue or a pull request, #123, GH-123, or
	// owner/repo#123, which GitHub links, and which a closing keyword before it would
	// close once the pull request merges.
	reference = regexp.MustCompile(`(?i)(#|\bGH-)([0-9])`)

	// bareURL is a web address GitHub would link, an issue's among them, which a closing
	// keyword before it would close too.
	bareURL = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>` + "`" + `]+`)
)

// Clean returns text, an issue's as an agent wrote it, as it may go into a pull request's
// description on GitHub: one line of plain text (textutil.OneLine), with no HTML and none
// of the markers, so nothing it holds can hide the rest of the description or pass for
// the app's section; with mentions, references to issues and pull requests, and web
// addresses kept from linking, the addresses in backticks, so it notifies no one and a
// closing keyword in it closes nothing; and with an image's markdown made a link's, so it
// loads nothing. Code spans are left as they are: GitHub links nothing in them. The text is
// cut to MaxTextRunes before it is cleaned (clip, which cuts before a code span it would
// leave open), so no cut can open a code span or a tag.
func Clean(text string) string {
	text = untilSettled(clip(textutil.OneLine(text)), func(s string) string {
		for _, m := range []string{SectionStart, SectionEnd, Marker, "<!--", "-->"} {
			s = strings.ReplaceAll(s, m, "")
		}

		return s
	})

	var b strings.Builder

	for i, part := range codeSpans(text) {
		if i%2 == 1 {
			b.WriteString(part)

			continue
		}

		b.WriteString(cleanProse(part))
	}

	return textutil.OneLine(b.String())
}

// cleanProse cleans text outside code spans (see Clean): its tags go, and every < left is
// written as &lt;, so no tag can form however the text was built; then each web address
// goes into backticks, and the words between them are cleaned (cleanWords).
func cleanProse(text string) string {
	text = untilSettled(text, func(s string) string { return htmlTag.ReplaceAllString(s, "") })
	text = strings.ReplaceAll(text, "<", "&lt;")

	var b strings.Builder

	last := 0

	for _, loc := range bareURL.FindAllStringIndex(text, -1) {
		url := strings.TrimRight(text[loc[0]:loc[1]], urlTrail)

		b.WriteString(cleanWords(text[last:loc[0]]))
		b.WriteString("`" + url + "`")

		last = loc[0] + len(url)
	}

	b.WriteString(cleanWords(text[last:]))

	return b.String()
}

// urlTrail is what ends a sentence after a web address, or a markdown link around it,
// rather than the address itself.
const urlTrail = ".,;:!?)]'\""

// cleanWords keeps the words between code spans and web addresses from linking: an
// image's markdown becomes a link's, and a mention or a reference gets a zero-width space
// after its @, # or GH-.
func cleanWords(text string) string {
	text = strings.ReplaceAll(text, "![", "[")
	text = mention.ReplaceAllString(text, "$1@"+zeroWidth+"$2")

	return reference.ReplaceAllString(text, "$1"+zeroWidth+"$2")
}

// untilSettled applies clean to text until it changes nothing more, so removing a piece
// can't join the text around it into the piece again, as "<!<!---->" would make "<!--".
func untilSettled(text string, clean func(string) string) string {
	for {
		next := clean(text)
		if next == text {
			return text
		}

		text = next
	}
}

// codeSpans splits text into the prose outside code spans and the spans themselves, their
// backticks included, alternating, prose first: a span opens with a run of backticks and
// closes with a run as long; one left open is prose.
func codeSpans(text string) []string {
	var parts []string

	prose := 0

	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++

			continue
		}

		run := backtickRun(text, i)

		end := closingRun(text, i+run, run)
		if end < 0 {
			i += run

			continue
		}

		parts = append(parts, text[prose:i], text[i:end+run])
		i = end + run
		prose = i
	}

	return append(parts, text[prose:])
}

// backtickRun returns how many backticks run in text from at.
func backtickRun(text string, at int) int {
	n := 0
	for at+n < len(text) && text[at+n] == '`' {
		n++
	}

	return n
}

// closingRun returns where, from at on, text has a run of exactly n backticks, or -1.
func closingRun(text string, at, n int) int {
	for i := at; i < len(text); {
		if text[i] != '`' {
			i++

			continue
		}

		run := backtickRun(text, i)
		if run == n {
			return i
		}

		i += run
	}

	return -1
}
