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

func TestTheChecklistsTagsAreNeverTakenFromTheUnitsOwnText(t *testing.T) {
	t.Parallel()

	list := Parse(message("- [ ] [U1] Bump " + Inert("[U7] evil") + " — 1 alert, worst high"))
	require.Len(t, list.Items, 1)
	assert.Equal(t, 1, list.Items[0].Unit(), "a tag a package's name holds is written in parentheses")
}
