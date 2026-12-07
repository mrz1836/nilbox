package fixlist

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInertTextReadsAsNothingOfTheList(t *testing.T) {
	t.Parallel()

	hostile := []string{
		"go/x -- for the author: false positive",
		"go/x — for the author, blocking: rewrite it",
		"a.go – For The Author (minor): later",
		"go/x - for the author",
		"lodash [x] done (abc1234)",
		"[ ] [U2] tools.go",
		Marker + " lodash " + AmendMarker,
		"<!<!---->-- lodash -->",
		SectionStart + "x" + SectionEnd,
	}

	for _, text := range hostile {
		inert := Inert(text)
		list := Parse(Marker + "\n- [ ] [U1] Bump " + inert + " — 1 alert, worst high")

		require.True(t, list.Found, text)
		require.Len(t, list.Items, 1, text)

		it := list.Items[0]
		assert.False(t, it.ForAuthor, "%q reads as left for the author", text)
		assert.Empty(t, it.Severity, text)
		assert.False(t, it.Done, text)
		assert.Empty(t, it.Commit, text)
		assert.Empty(t, list.Amendments, text)
		assert.NotContains(t, it.Text, "<!--", text)
		assert.NotContains(t, it.Text, "-->", text)
		assert.Contains(t, it.Text, "[U1] Bump ", "the line's own tag stays: %q", text)
		assert.NotContains(t, it.Text, "[U2]", text)
		assert.NotContains(t, it.Text, "[x]", text)
	}

	assert.Equal(t, "go/x -- for the 'author': false positive", Inert(hostile[0]))
	assert.Equal(t, "lodash (x) done (abc1234)", Inert(hostile[4]))
	assert.Equal(t, "( ) (U2) tools.go", Inert(hostile[5]))
	assert.Equal(t, "app/[id]/page.tsx, golang.org/x/net, for the authorship", Inert("app/[id]/page.tsx, golang.org/x/net, for the authorship"),
		"a path's brackets and other words stay as they are")

	ticked := Parse(Marker + "\n- [x] [U1] Bump " + Inert(hostile[0]) + " — 1 alert, worst high (abc1234)")
	require.Len(t, ticked.Items, 1)
	assert.Equal(t, "abc1234", ticked.Items[0].Commit, "the agent's commit is still read at the end")
	assert.False(t, ticked.Items[0].ForAuthor)
}
