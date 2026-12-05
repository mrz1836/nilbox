package fixlist

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/brand"
)

// TestMarkersAreHiddenComments checks each marker is one HTML comment that names the app,
// so GitHub shows none of them, and that they differ from one another.
func TestMarkersAreHiddenComments(t *testing.T) {
	t.Parallel()

	markers := []string{Marker, SectionStart, SectionEnd}

	for _, m := range markers {
		assert.True(t, strings.HasPrefix(m, "<!-- ") && strings.HasSuffix(m, " -->"), m)
		assert.Equal(t, 1, strings.Count(m, "<!--"), m)
		assert.Equal(t, 1, strings.Count(m, "-->"), m)
		assert.Contains(t, m, brand.Slug+":fixes")
	}

	assert.Len(t, map[string]bool{Marker: true, SectionStart: true, SectionEnd: true}, len(markers))
}

func TestInPrompt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want bool
	}{
		{name: "the marker alone on a line", text: "Fix it.\n" + Marker + "\n- [ ] An issue\n", want: true},
		{name: "indented, at the end, with no newline", text: "Fix it.\n  " + Marker, want: true},
		{name: "with CRLF line ends", text: "Fix it.\r\n" + Marker + "\r\n", want: true},
		{name: "no marker", text: "Review pull request #7.\n"},
		{name: "empty", text: ""},
		{name: "the marker inside a sentence", text: "Never write " + Marker + " here.\n"},
		{name: "a section marker", text: SectionStart + "\n" + SectionEnd + "\n"},
		{name: "a marker cut short", text: strings.TrimSuffix(Marker, " -->") + "\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, InPrompt(tt.text))
		})
	}
}
