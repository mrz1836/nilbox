package fixlist

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestABatchsLinesReadAsTheirUnitsAndTheAgentsReasons(t *testing.T) {
	t.Parallel()

	list := Parse(message(
		"- [x] "+UnitTag(1)+" Bump lodash (npm) in web/package.json to 4.17.21 — 6 alerts, worst high (abc1234)",
		"- [ ] [U2] Bump minimist (npm) in web/package.json to 1.2.8 — 2 alerts, worst critical",
		"- [ ] [U3] Fix go/sql-injection (CodeQL) at 14 places — 14 alerts, worst high — for the author: "+
			"a false positive, the query is built from constants",
		"- [ ] **[U4]** Bump axios (npm) in tools/package.json to 1.6.0 — 1 alert, worst medium -- for the author",
		"- [x] `[u12]` Fix js/xss (CodeQL) at 2 places — 2 alerts, worst medium `def5678`",
		"- [ ] Bump yaml (npm) in package.json to 2.2.2 — 1 alert, worst low — for the author: no tag",
		"- [ ] [U0] Not a unit — for the author: none is 0",
		"- [ ] [U5]Bump without a space",
		"- [ ] Bump [U6] in the middle",
	))
	require.Len(t, list.Items, 9)

	type read struct {
		unit int
		done bool
		why  string
	}

	got := make([]read, 0, len(list.Items))
	for _, it := range list.Items {
		got = append(got, read{unit: it.Unit(), done: it.Done, why: it.Why()})
	}

	assert.Equal(t, []read{
		{unit: 1, done: true},
		{unit: 2},
		{unit: 3, why: "a false positive, the query is built from constants"},
		{unit: 4},
		{unit: 12, done: true},
		{why: "no tag"},
		{why: "none is 0"},
		{},
		{},
	}, got, "the tag at the start alone, bold or in backticks, numbered from 1; the reason after the author's dash")

	assert.Equal(t, "[U3]", UnitTag(3))
	assert.Empty(t, Item{Text: "[U1] x — for the author: why", Done: true, ForAuthor: true}.Why(),
		"a ticked line has no reason to be undone")
	assert.Empty(t, Item{Text: "[U1] x — for the author: why"}.Why(), "nor one not left for the author")
}

func TestABatchsChecklistIsReadThroughHeadingsAndNotesByItsTags(t *testing.T) {
	t.Parallel()

	text := "Old list:\n" + Marker + "\n- [ ] [U9] stale\n\nProgress so far.\n" + Marker + "\n" +
		"### Dependencies\n" +
		"- [x] [U1] Bump lodash (npm) in web/package.json to 4.17.21 (abc1234)\n" +
		"  - note: the lockfile moved too\n" +
		"- [ ] [U2] Bump axios (npm) in web/package.json to 1.7.4 — for the author: breaks the adapter\n" +
		"\n### Code scanning\n" +
		"```\n- [x] [U3] Fix go/sql-injection (CodeQL) (def5678)\n```\n" +
		"- [ ] An item with no tag\n" +
		"Now running the checks.\n" +
		"- [x] [U2] Bump axios (npm) in web/package.json to 1.7.4 (0a1b2c3)\n"

	list := ParseBatch(text)
	require.True(t, list.Found)

	type read struct {
		unit int
		done bool
		why  string
	}

	got := make([]read, 0, len(list.Items))
	for _, it := range list.Items {
		got = append(got, read{unit: it.Unit(), done: it.Done, why: it.Why()})
	}

	assert.Equal(t, []read{{unit: 1, done: true}, {unit: 2, done: true}, {unit: 3, done: true}}, got,
		"under the last marker, through headings, notes, and fences, a tag's last line in its first place")

	parsed := Parse(text)
	assert.Empty(t, parsed.Items, "Parse ends at the first other line, as a fix pass's list needs")
	assert.False(t, ParseBatch("- [x] [U1] no marker").Found)
}

func TestTheChecklistsTagsAreNeverTakenFromTheUnitsOwnText(t *testing.T) {
	t.Parallel()

	for _, hostile := range []string{"[U7] evil", "[u7] evil", "**[U7]** evil", "`[u7]` evil"} {
		bare := ParseBatch(message("- [x] " + hostile + " — 1 alert"))
		require.Len(t, bare.Items, 1, hostile)
		require.Equal(t, 7, bare.Items[0].Unit(), "%q would read as a tag where the line's own goes", hostile)

		list := ParseBatch(message("- [x] " + Inert(hostile) + " — 1 alert"))
		assert.Empty(t, list.Items, "%q, made inert, is no unit's line", hostile)
	}

	assert.Equal(t, "(u7) evil", Inert("[u7] evil"), "either case, as Item.Unit reads either")
}
