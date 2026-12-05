package fixlist

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleItems are a pass's issues: one fixed with its commit, one fixed without one, one
// still to fix, and one left for the author.
func sampleItems() []Item {
	return []Item{
		{Text: "Nil map write in `cache.Put`", Done: true, Commit: "1a2b3c4"},
		{Text: "No test for the empty key", Done: true},
		{Text: "Close the file on error"},
		{Text: "Rename the API — for the author: it breaks callers", ForAuthor: true},
	}
}

func TestRenderSection(t *testing.T) {
	t.Parallel()

	ticked := RenderSection(List{Found: true, Items: sampleItems()}, true)
	assert.Equal(t, SectionStart+"\n\n---\n\n**Fixes from review**\n\n"+
		"- [x] Nil map write in `cache.Put` (1a2b3c4)\n"+
		"- [x] No test for the empty key\n"+
		"- [ ] Close the file on error\n"+
		"- [ ] Rename the API — for the author: it breaks callers\n"+
		"\n"+SectionEnd, ticked)

	unticked := RenderSection(List{Found: true, Items: sampleItems()}, false)
	assert.NotContains(t, unticked, "[x]", "nothing is ticked before the fixes are pushed")
	assert.NotContains(t, unticked, "1a2b3c4", "nor named by its commit")
	assert.Equal(t, 4, strings.Count(unticked, "- [ ] "))

	assert.Equal(t, Present, Find(ticked))
	assert.Equal(t, Present, Find("The author's text.\n\n"+unticked))

	hostile := RenderSection(List{Found: true, Items: []Item{{Text: SectionEnd + " @octo fixes #12 <img src=x>"}, {Text: Marker}}}, true)
	assert.Equal(t, Present, Find(hostile), "an issue's text can't end the section early")
	assert.NotContains(t, hostile, "@octo")
	assert.NotContains(t, hostile, "#12")
	assert.NotContains(t, hostile, "<img")
	assert.Equal(t, 1, strings.Count(hostile, "- [ ] "), "an issue with nothing left is left out")
}

func TestRenderSectionAddsToTheDescription(t *testing.T) {
	t.Parallel()

	amended := RenderSection(List{
		Found: true, Items: sampleItems()[:1],
		Amendments: []Amendment{{Text: "The bugs it lists are fixed: see the commits."}, {Text: "<!-- x --> @octo closes #3"}},
	}, true)
	assert.Equal(t, SectionStart+"\n\n---\n\n**Fixes from review**\n\n"+
		"- [x] Nil map write in `cache.Put` (1a2b3c4)\n\n"+
		"**Amended in review**\n\n"+
		"- The bugs it lists are fixed: see the commits.\n"+
		"- "+Clean("<!-- x --> @octo closes #3")+"\n"+
		"\n"+SectionEnd, amended)
	assert.NotContains(t, amended, "@octo", "an amendment is cleaned as an issue is")
	assert.Equal(t, Present, Find(amended))

	only := RenderSection(List{Found: true, Items: []Item{}, Amendments: []Amendment{{Text: "The description is out of date."}}}, false)
	assert.Equal(t, SectionStart+"\n\n---\n\n**Amended in review**\n\n- The description is out of date.\n\n"+SectionEnd,
		only, "nothing fixed: no list's heading over nothing")

	empty := RenderSection(List{Found: true, Items: sampleItems()}, true)
	assert.Equal(t, empty, RenderSection(List{Found: true, Items: sampleItems(), Amendments: []Amendment{{Text: "<!-- -->"}}}, true),
		"a line cleaned to nothing adds nothing, and the section reads as it did")
}

func TestRenderSectionNestsALineUnderTheOneBeforeIt(t *testing.T) {
	t.Parallel()

	nested := RenderSection(List{Found: true, Items: []Item{}, Amendments: []Amendment{
		{Text: "Impact / Risk should say three things:"},
		{Text: "The change is additive.", Nested: true},
		{Text: "With no caller gater, behavior is unchanged.", Nested: true},
		{Text: "<!-- -->"},
		{Text: "Under a line cleaned to nothing.", Nested: true},
	}}, false)
	assert.Equal(t, SectionStart+"\n\n---\n\n**Amended in review**\n\n"+
		"- Impact / Risk should say three things:\n"+
		"  - The change is additive.\n"+
		"  - With no caller gater, behavior is unchanged.\n"+
		"- Under a line cleaned to nothing.\n"+
		"\n"+SectionEnd, nested, "a line under one left out goes on as its own")
}

func TestFind(t *testing.T) {
	t.Parallel()

	section := RenderSection(List{Found: true, Items: sampleItems()}, false)

	for body, want := range map[string]Presence{
		"":                                       Absent,
		"The author's text.":                     Absent,
		section:                                  Present,
		"Text.\n\n" + section + "\n\nMore.":      Present,
		SectionStart + "\n- [ ] One":             Damaged,
		"- [ ] One\n" + SectionEnd:               Damaged,
		SectionEnd + "\n" + SectionStart:         Damaged,
		section + "\n\n" + section:               Damaged,
		SectionStart + SectionStart + SectionEnd: Damaged,
	} {
		assert.Equal(t, want, Find(body), "%q", body)
	}
}

func TestReplaceSection(t *testing.T) {
	t.Parallel()

	first, second := RenderSection(List{Found: true, Items: sampleItems()[:1]}, false), RenderSection(List{Found: true, Items: sampleItems()}, true)

	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "an empty description", body: "", want: first},
		{name: "text with no newline at its end", body: "Adds a cache.", want: "Adds a cache.\n\n" + first},
		{name: "text with a newline at its end", body: "Adds a cache.\n", want: "Adds a cache.\n\n" + first},
		{name: "text ending in a blank line", body: "Adds a cache.\n\n", want: "Adds a cache.\n\n" + first},
		{
			name: "the author's CRLF line ends are kept", body: "Adds a cache.\r\n\r\nCloses #3.\r\n",
			want: "Adds a cache.\r\n\r\nCloses #3.\r\n\n" + first,
		},
		{
			name: "the section is replaced in place, the text around it kept",
			body: "Adds a cache.\r\n\r\n" + first + "\n\nA note the author added after.",
			want: "Adds a cache.\r\n\r\n" + second + "\n\nA note the author added after.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			section := first
			if Find(tt.body) == Present {
				section = second
			}

			got, err := ReplaceSection(tt.body, section)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, Present, Find(got))
		})
	}

	_, err := ReplaceSection("Text.\n"+SectionStart+"\n- [ ] One", second)
	require.ErrorIs(t, err, ErrDamaged)

	_, err = ReplaceSection(strings.Repeat("é", MaxBodyRunes-len(first)+1), first)
	require.ErrorIs(t, err, ErrTooLong)

	fits, err := ReplaceSection(strings.Repeat("é", MaxBodyRunes-len(first)-2), first)
	require.NoError(t, err)
	assert.Equal(t, Present, Find(fits))
}
