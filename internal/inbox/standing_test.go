package inbox

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
)

func TestStandingsSayWhatBecameOfEachItem(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	snap := h.seed(t, []github.Item{pr(1, "MEMBER", false), pr(2, "MEMBER", false)}, nil,
		[]github.Item{pr(3, "MEMBER", false)})
	one, two, three := anyItem(t, snap, 1).ID, anyItem(t, snap, 2).ID, anyItem(t, snap, 3).ID

	got, err := h.store().Standings(t.Context(), []int64{one, two, three, 999})
	require.NoError(t, err)
	require.Len(t, got, 3, "one no longer stored is left out")

	assert.True(t, got[one].ReviewRequested)
	assert.False(t, got[one].Assigned)
	assert.True(t, got[three].Assigned)
	assert.False(t, got[three].ReviewRequested)
	assert.False(t, got[one].Closed)
	assert.False(t, got[one].SetAside(h.clock.Now()))
	assert.Zero(t, got[one].TriagedAt)

	h.clock.Advance(time.Minute)
	now := h.clock.Now().UTC()

	require.NoError(t, h.svc.MarkSeen(t.Context(), []int64{one}))
	_, err = h.svc.Dismiss(t.Context(), one)
	require.NoError(t, err)
	_, err = h.svc.Snooze(t.Context(), two, 1)
	require.NoError(t, err)
	h.exec(t, `UPDATE items SET state = 'MERGED', closed_at = ?, viewer_review_at = ?, reason_assigned = 0 WHERE id = ?`,
		now, now, three)

	got, err = h.store().Standings(t.Context(), []int64{one, two, three})
	require.NoError(t, err)

	assert.True(t, got[one].Dismissed)
	assert.True(t, got[one].SetAside(now))
	assert.True(t, got[one].TriagedAt.Equal(now))
	assert.True(t, got[one].SeenAt.Equal(now))
	assert.False(t, got[one].ByRoutine, "the user did it")
	assert.True(t, got[two].SetAside(now))
	assert.False(t, got[two].SetAside(now.AddDate(0, 0, 2)), "a snooze that ended sets nothing aside")
	assert.True(t, got[three].Closed)
	assert.True(t, got[three].ClosedAt.Equal(now))
	assert.True(t, got[three].ReviewedAt.Equal(now))
	assert.False(t, got[three].Assigned)
}

func TestStandingsKeepAnItemInAListGitHubCutShort(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	snap := h.seed(t, []github.Item{pr(1, "MEMBER", false)}, nil, nil)
	id := anyItem(t, snap, 1).ID

	h.exec(t, `UPDATE items SET reason_review_requested = 0 WHERE id = ?`, id)

	standing := func() Standing {
		t.Helper()

		got, err := h.store().Standings(t.Context(), []int64{id})
		require.NoError(t, err)

		return got[id]
	}

	assert.False(t, standing().ReviewRequested)

	require.NoError(t, h.svc.prefs.Set(t.Context(), prefBeyondReviewRequested, "3"))
	assert.True(t, standing().ReviewRequested, "it may still be there, past the page")
	assert.False(t, standing().Assigned, "the other list was read whole")

	got, err := h.store().Standings(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}
