package fixlist

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClean(t *testing.T) {
	t.Parallel()

	const zw = zeroWidth

	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "plain text stays", text: "Close the file on error", want: "Close the file on error"},
		{name: "one line", text: "Close\nthe\tfile\r\n", want: "Close the file"},
		{name: "a mention", text: "ask @octo-user or @acme-org/team", want: "ask @" + zw + "octo-user or @" + zw + "acme-org/team"},
		{name: "an email address is no mention", text: "mail dev@example.com", want: "mail dev@example.com"},
		{name: "a reference", text: "fixes #12 and acme/x#3", want: "fixes #" + zw + "12 and acme/x#" + zw + "3"},
		{name: "a GH reference", text: "closes GH-7, gh-8", want: "closes GH-" + zw + "7, gh-" + zw + "8"},
		{name: "a heading's hash isn't a reference", text: "the #define", want: "the #define"},
		{
			name: "a web address goes into backticks, with nothing put into it",
			text: "see https://github.com/acme/x/issues/12#issuecomment-1, or www.example.com/@me.",
			want: "see `https://github.com/acme/x/issues/12#issuecomment-1`, or `www.example.com/@me`.",
		},
		{
			name: "a link's address too", text: "[the docs](https://example.com/docs)",
			want: "[the docs](`https://example.com/docs`)",
		},
		{name: "an image loads nothing", text: "![x](https://evil.example/p.png)", want: "[x](`https://evil.example/p.png`)"},
		{name: "HTML goes", text: `<img src="x" onerror="y">Bad <b>bold</b> <a href="z">link</a>`, want: "Bad bold link"},
		{name: "a comparison isn't a tag, and shows as it is", text: "when a < b and b > c", want: "when a &lt; b and b > c"},
		{name: "no tag forms from what's left", text: "x <<b>img src=y> z", want: "x z"},
		{
			name: "a code span is left as it is", text: "use `@octo #12 <b> https://x.example` here #3",
			want: "use `@octo #12 <b> https://x.example` here #" + zw + "3",
		},
		{
			name: "a double-backtick span", text: "the ``a ` b #1`` span #2",
			want: "the ``a ` b #1`` span #" + zw + "2",
		},
		{name: "an open backtick is prose", text: "a ` b #1", want: "a ` b #" + zw + "1"},
		{
			name: "no marker survives, nor a comment",
			text: "a " + SectionEnd + " b " + Marker + " c <!-- hidden --> d " + SectionStart + " e <!-- f <!<!---->",
			want: "a b c hidden d e f &lt;!",
		},
		{name: "a marker inside a code span goes too", text: "`" + SectionEnd + "`", want: "``"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, Clean(tt.text))
		})
	}

	assert.Equal(t, strings.Repeat("a", MaxTextRunes), Clean(strings.Repeat("a", MaxTextRunes+5)), "it is capped")
	cut := Clean("`" + strings.Repeat("<", MaxTextRunes+5) + "`")
	assert.Equal(t, "`"+strings.Repeat("&lt;", MaxTextRunes-1), cut, "cut first, so a code span cut open is prose, cleaned")
}
