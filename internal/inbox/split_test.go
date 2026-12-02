package inbox

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
)

func TestSplitHold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		strikes int
		want    time.Duration
	}{
		{0, 30 * time.Minute},
		{1, 30 * time.Minute},
		{2, time.Hour},
		{3, 2 * time.Hour},
		{4, 4 * time.Hour},
		{5, 8 * time.Hour},
		{6, 8 * time.Hour},
		{100, 8 * time.Hour},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, splitHold(tt.strikes), "strikes %d", tt.strikes)
	}
}

func TestSearchSplitHoldsAndEnds(t *testing.T) {
	t.Parallel()

	var s searchSplit

	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

	assert.False(t, s.held(now), "the searches go together until GitHub was slow")
	assert.False(t, s.quick(), "no streak to end")

	assert.Equal(t, splitFirst, s.slow(now))
	assert.True(t, s.held(now))
	assert.True(t, s.held(now.Add(splitFirst-time.Second)))
	assert.False(t, s.held(now.Add(splitFirst)), "the hold ends")

	later := now.Add(splitFirst)
	assert.Equal(t, 2*splitFirst, s.slow(later), "one more in a row holds twice as long")
	assert.True(t, s.held(later.Add(2*splitFirst-time.Second)))

	assert.True(t, s.quick(), "a quick answer ends the streak")
	assert.False(t, s.held(later), "and the hold")
	assert.Equal(t, splitFirst, s.slow(later), "the next streak starts over")
}

func TestRefreshReadsSplitOnceTheBatchedQueryTimesOut(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.client.inbox = fetched([]github.Item{pr(1, "MEMBER", false)}, nil, nil)
	h.client.inboxErr = &github.StatusError{StatusCode: http.StatusBadGateway}

	snap := h.refresh(t)
	assert.Len(t, snap.ReviewRequested.Items, 1, "the refresh read the inbox split, and stored it")
	assert.Equal(t, RefreshRetry{}, snap.Retry, "no try is planned: the refresh succeeded")
	assert.Empty(t, snap.LastError)

	batched, split := h.client.reads()
	assert.Equal(t, 1, batched)
	assert.Equal(t, 1, split, "read again split at once")
	assert.Contains(t, h.logs.String(), "GitHub cut off the inbox's searches in one request")

	h.clock.Advance(splitFirst - time.Minute)
	h.refresh(t)

	batched, split = h.client.reads()
	assert.Equal(t, 1, batched, "the hold sends no batched query that would time out again")
	assert.Equal(t, 2, split)

	h.client.inboxErr = nil
	h.clock.Advance(time.Minute)
	h.refresh(t)

	batched, split = h.client.reads()
	assert.Equal(t, 2, batched, "once the hold ends, the searches go together again")
	assert.Equal(t, 2, split)
	assert.Contains(t, h.logs.String(), "GitHub answers the inbox's searches in good time again")
}

func TestRefreshReadsSplitAfterASlowBatchedQuery(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.client.inbox = fetched([]github.Item{pr(1, "MEMBER", false)}, nil, nil)
	h.client.whileBatched = func() { h.clock.Advance(splitSlow) }

	snap := h.refresh(t)
	assert.Len(t, snap.ReviewRequested.Items, 1, "a slow answer is still an answer")

	batched, split := h.client.reads()
	assert.Equal(t, 1, batched)
	assert.Zero(t, split, "not read twice")
	assert.Contains(t, h.logs.String(), "GitHub was slow to answer the inbox's searches")

	h.clock.Advance(time.Minute)
	h.refresh(t)

	batched, split = h.client.reads()
	assert.Equal(t, 1, batched)
	assert.Equal(t, 1, split, "the next refresh reads split")

	h.clock.Advance(splitFirst)
	h.refresh(t)

	slowAgain := h.clock.Now() // the hold starts once the slow answer is in

	batched, split = h.client.reads()
	assert.Equal(t, 2, batched, "the hold ended, so the searches go together again")
	assert.Equal(t, 1, split)

	h.clock.Set(slowAgain.Add(2*splitFirst - time.Second))
	h.refresh(t)

	batched, split = h.client.reads()
	assert.Equal(t, 2, batched, "slow twice in a row holds twice as long")
	assert.Equal(t, 2, split)

	h.client.whileBatched = nil
	h.clock.Set(slowAgain.Add(2 * splitFirst))
	h.refresh(t)

	batched, split = h.client.reads()
	assert.Equal(t, 3, batched)
	assert.Equal(t, 2, split)

	h.clock.Advance(time.Minute)
	h.refresh(t)

	batched, split = h.client.reads()
	assert.Equal(t, 4, batched, "a quick answer ends the streak")
	assert.Equal(t, 2, split)
}

func TestRefreshFailsWhenTheSplitReadFailsToo(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.client.inboxErr = &github.StatusError{StatusCode: http.StatusGatewayTimeout}
	h.client.splitErr = &github.StatusError{StatusCode: http.StatusBadGateway}

	snap, err := h.svc.Refresh(t.Context())
	require.Error(t, err)
	assert.True(t, github.TimedOut(err), "the split read's error")
	assert.Equal(t, 1, snap.Retry.Failures, "tried again soon, as any failure a later try may clear")

	batched, split := h.client.reads()
	assert.Equal(t, 1, batched)
	assert.Equal(t, 1, split)

	h.clock.Advance(retryFirst)

	_, err = h.svc.Refresh(t.Context())
	require.Error(t, err)

	batched, split = h.client.reads()
	assert.Equal(t, 1, batched, "the try reads split")
	assert.Equal(t, 2, split)
}

func TestRefreshReadsSplitOnlyForATimeout(t *testing.T) {
	t.Parallel()

	for name, err := range map[string]error{
		"a server error":  &github.StatusError{StatusCode: http.StatusInternalServerError},
		"unavailable":     &github.StatusError{StatusCode: http.StatusServiceUnavailable},
		"a rate limit":    &github.StatusError{StatusCode: http.StatusTooManyRequests},
		"a refused token": &github.StatusError{StatusCode: http.StatusUnauthorized, Message: "Bad credentials"},
		"not GitHub's":    errFakeBroken,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			h.client.inboxErr = err

			_, got := h.svc.Refresh(t.Context())
			require.Error(t, got)

			_, split := h.client.reads()
			assert.Zero(t, split, "a smaller request would meet the same failure")
		})
	}
}

func TestRefreshKeepsTheSearchesTogetherWhileGitHubIsQuick(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.client.inbox = fetched(nil, nil, nil)
	h.client.whileBatched = func() { h.clock.Advance(splitSlow - time.Millisecond) }

	h.refresh(t)
	h.clock.Advance(time.Minute)
	h.refresh(t)

	batched, split := h.client.reads()
	assert.Equal(t, 2, batched)
	assert.Zero(t, split)
	assert.NotContains(t, h.logs.String(), "inbox's searches", "nothing to tell")
}
