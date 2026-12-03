package settings

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// freshInboxOrder is the inbox order of a fresh database: every list newest activity
// first, no status order, every kind shown, and the Pinned group in its own order, its
// Priority sort ranking by whose move it is.
func freshInboxOrder() InboxOrder {
	return InboxOrder{
		Sorts: map[ListKey]ListSort{}, StatusOrder: []string{}, Kinds: map[ListKey]ListKind{},
		PinnedSort: PinnedSortRecent, PriorityBasis: PriorityMove,
	}
}

func TestThePinnedGroupsSortAndBasisAreStoredApart(t *testing.T) {
	t.Parallel()

	svc, db, _ := newTestService(t)

	got, err := svc.SetPinnedSort(t.Context(), PinnedSortPriority)
	require.NoError(t, err)
	assert.Equal(t, PinnedSortPriority, got.InboxOrder.PinnedSort)
	assert.Equal(t, PriorityMove, got.InboxOrder.PriorityBasis, "the basis keeps its default")

	got, err = svc.SetPriorityBasis(t.Context(), PriorityField)
	require.NoError(t, err)
	assert.Equal(t, PinnedSortPriority, got.InboxOrder.PinnedSort, "the basis leaves the sort as it is")
	assert.Equal(t, PriorityField, got.InboxOrder.PriorityBasis)

	got, err = svc.SetPinnedSort(t.Context(), PinnedSortRepo)
	require.NoError(t, err)
	assert.Equal(t, PriorityField, got.InboxOrder.PriorityBasis,
		"the basis is kept while sorted another way, for the next time it is sorted by priority")

	stored, err := prefs.New(db, nil).GetMany(t.Context(), KeyPinnedSort, KeyPriorityBasis)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{KeyPinnedSort: "repo", KeyPriorityBasis: "field"}, stored)

	order, err := svc.InboxOrder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, InboxOrder{
		Sorts: map[ListKey]ListSort{}, StatusOrder: []string{}, Kinds: map[ListKey]ListKind{},
		PinnedSort: PinnedSortRepo, PriorityBasis: PriorityField,
	}, order, "the lists' order is untouched")
}

func TestTheListsOwnSortsLeaveThePinnedGroupsAlone(t *testing.T) {
	t.Parallel()

	svc, _, _ := newTestService(t)
	require.NoError(t, testutil.ErrOf(svc.SetPinnedSort(t.Context(), PinnedSortKind)))

	got, err := svc.SetListSort(t.Context(), ListYours, ListSortRepo)
	require.NoError(t, err)
	assert.Equal(t, PinnedSortKind, got.InboxOrder.PinnedSort)

	got, err = svc.SetStatusOrder(t.Context(), []string{"In review"})
	require.NoError(t, err)
	assert.Equal(t, PinnedSortKind, got.InboxOrder.PinnedSort)
}

func TestCollapsingThePinnedGroupLeavesTheListsOpen(t *testing.T) {
	t.Parallel()

	svc, _, _ := newTestService(t)

	got, err := svc.SetPinnedCollapsed(t.Context(), true)
	require.NoError(t, err)
	assert.True(t, got.PinnedCollapsed)
	assert.Empty(t, got.CollapsedSections, "the group is no list")

	got, err = svc.SetSectionCollapsed(t.Context(), ListYours, true)
	require.NoError(t, err)
	assert.True(t, got.PinnedCollapsed, "collapsing a list leaves the group as it was")
	assert.Equal(t, []ListKey{ListYours}, got.CollapsedSections)

	collapsed, err := svc.PinnedCollapsed(t.Context())
	require.NoError(t, err)
	assert.True(t, collapsed)
}

func TestCheckPinnedOrderWritesOnlyWhatTheOrderSets(t *testing.T) {
	t.Parallel()

	values, err := checkPinnedOrder(InboxOrder{})
	require.NoError(t, err)
	assert.Empty(t, values, "an order from before the group leaves the user's own as they are")

	values, err = checkPinnedOrder(InboxOrder{PinnedSort: PinnedSortKind})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{KeyPinnedSort: "kind"}, values)

	values, err = checkPinnedOrder(InboxOrder{PriorityBasis: PriorityLabels})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{KeyPriorityBasis: "labels"}, values)

	values, err = checkPinnedOrder(InboxOrder{PinnedSort: PinnedSortPriority, PriorityBasis: PriorityField})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{KeyPinnedSort: "priority", KeyPriorityBasis: "field"}, values)

	_, err = checkPinnedOrder(InboxOrder{PinnedSort: "status"})
	require.ErrorIs(t, err, ErrInvalidPinnedSort)

	_, err = checkPinnedOrder(InboxOrder{PinnedSort: PinnedSortRecent, PriorityBasis: "edge"})
	require.ErrorIs(t, err, ErrInvalidPriorityBasis)
}

func TestCheckInboxOrderWritesThePinnedGroupsWithTheLists(t *testing.T) {
	t.Parallel()

	values, err := checkInboxOrder(InboxOrder{PinnedSort: PinnedSortPriority, PriorityBasis: PriorityLabels})
	require.NoError(t, err)
	assert.Equal(t, "priority", values[KeyPinnedSort])
	assert.Equal(t, "labels", values[KeyPriorityBasis])
	assert.Equal(t, string(ListSortRecent), values[listSortKey(ListYours)], "the lists are written as ever")

	values, err = checkInboxOrder(InboxOrder{})
	require.NoError(t, err)
	assert.NotContains(t, values, KeyPinnedSort)
	assert.NotContains(t, values, KeyPriorityBasis)

	_, err = checkInboxOrder(InboxOrder{PinnedSort: "author"})
	require.ErrorIs(t, err, ErrInvalidPinnedSort, "a sort only the lists have is no Pinned sort")

	_, err = checkInboxOrder(InboxOrder{PriorityBasis: "size"})
	require.ErrorIs(t, err, ErrInvalidPriorityBasis)
}

func TestABackupCarriesThePinnedGroupsSort(t *testing.T) {
	t.Parallel()

	from, _, _ := newTestService(t)
	require.NoError(t, testutil.ErrOf(from.SetPinnedSort(t.Context(), PinnedSortPriority)))
	require.NoError(t, testutil.ErrOf(from.SetPriorityBasis(t.Context(), PriorityLabels)))
	require.NoError(t, testutil.ErrOf(from.SetPinnedCollapsed(t.Context(), true)))

	exported, err := NewBackupPart(from).Portable(t.Context())
	require.NoError(t, err)

	data, err := json.Marshal(exported)
	require.NoError(t, err)

	var file struct {
		InboxOrder map[string]json.RawMessage `json:"inboxOrder"`
	}
	require.NoError(t, json.Unmarshal(data, &file))
	assert.JSONEq(t, `"priority"`, string(file.InboxOrder["pinnedSort"]))
	assert.JSONEq(t, `"labels"`, string(file.InboxOrder["priorityBasis"]))
	assert.NotContains(t, string(data), "pinnedCollapsed", "whether it is collapsed is the window's memory")

	var p Portable
	require.NoError(t, json.Unmarshal(data, &p))

	to, db, _ := newTestService(t)
	part := NewBackupPart(to)

	plan, err := part.PlanPortable(t.Context(), p)
	require.NoError(t, err)
	assert.Contains(t, changed(plan.Plan), "Inbox sorting")
	applyPlan(t, part, db, plan)

	got, err := to.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, PinnedSortPriority, got.InboxOrder.PinnedSort)
	assert.Equal(t, PriorityLabels, got.InboxOrder.PriorityBasis)
	assert.False(t, got.PinnedCollapsed, "the window's memory is not imported")
}

func TestABackupFromBeforeThePinnedGroupLeavesItsSortAsItIs(t *testing.T) {
	t.Parallel()

	svc, db, _ := newTestService(t)
	require.NoError(t, testutil.ErrOf(svc.SetPinnedSort(t.Context(), PinnedSortKind)))
	require.NoError(t, testutil.ErrOf(svc.SetPriorityBasis(t.Context(), PriorityField)))

	part := NewBackupPart(svc)

	var p Portable
	require.NoError(t, json.Unmarshal([]byte(`{"inboxOrder": {
		"sorts": {"yours": "repo"}, "statusOrder": [], "kinds": {}
	}}`), &p))

	plan, err := part.PlanPortable(t.Context(), p)
	require.NoError(t, err)
	assert.Empty(t, plan.Notes)
	assert.Equal(t, []string{"Inbox sorting"}, changed(plan.Plan))

	applyPlan(t, part, db, plan)

	got, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[ListKey]ListSort{ListYours: ListSortRepo}, got.InboxOrder.Sorts)
	assert.Equal(t, PinnedSortKind, got.InboxOrder.PinnedSort, "a file that lacks it leaves it")
	assert.Equal(t, PriorityField, got.InboxOrder.PriorityBasis)
}

func TestABackupWithAnUnknownPinnedSortIsLeftOutWithANote(t *testing.T) {
	t.Parallel()

	svc, db, _ := newTestService(t)
	part := NewBackupPart(svc)

	var p Portable
	require.NoError(t, json.Unmarshal([]byte(`{"inboxOrder": {
		"sorts": {"yours": "repo"}, "statusOrder": [], "kinds": {}, "pinnedSort": "starred"
	}}`), &p))

	plan, err := part.PlanPortable(t.Context(), p)
	require.NoError(t, err)
	require.Len(t, plan.Notes, 1)
	assert.Contains(t, plan.Notes[0], "Inbox sorting was left as it is.")
	assert.Empty(t, changed(plan.Plan))

	applyPlan(t, part, db, plan)

	got, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, freshInboxOrder(), got.InboxOrder, "nothing of the order was stored")
}
