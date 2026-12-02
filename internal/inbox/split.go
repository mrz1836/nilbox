package inbox

import (
	"context"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
)

// GitHub cuts off a request that runs past about 10 seconds (github.TimedOut), and the
// inbox query's four searches together take longer than any one of them alone, so while
// GitHub's search runs slow, the batched query can fail where each search sent alone
// would not: measured in December 2026, it took 6 to 8 seconds, and then 10.8 and a 502,
// while the four sent side by side took 5.2 in all. A whole refresh therefore reads the
// inbox in one request (FetchInbox, a point) while that answers in good time, and one
// request per search (FetchInboxSplit, four points, side by side) for a while after it
// didn't:
//
//   - The batched query timed out: the refresh reads the inbox again, split, at once, so
//     it still succeeds, and the hold starts.
//   - It answered, but took splitSlow or longer, near the cut: the refresh keeps what it
//     read, and the hold starts.
//
// A hold lasts splitFirst, twice as long for each one more in a row, up to splitMost. The
// first refresh after it ends reads batched again, and one that answers in good time ends
// the streak. A timed-out query costs GitHub's extra points for the hour after, and a split
// refresh three points more than a batched one, so the hold keeps the first from repeating
// through a slow spell, and the streak keeps a spell that outlives it, or an inbox too
// large to read in one request, from paying it every half hour. The hold lives while the
// app runs, never stored: a slow spell seldom outlasts it.
const (
	// splitSlow is how long a batched query may take before the next refreshes read split:
	// GitHub answered it in 1.4 to 3.9 seconds when the inbox was measured (November
	// 2026), and cuts it off at about 10.
	splitSlow = 6 * time.Second

	// splitFirst is how long the first hold in a row lasts, and splitMost the longest any
	// lasts.
	splitFirst = 30 * time.Minute
	splitMost  = 8 * time.Hour
)

// searchSplit keeps the hold: how many batched queries in a row timed out or ran slow,
// and when the hold they started ends (zero while none ran).
type searchSplit struct {
	mu      sync.Mutex
	strikes int
	until   time.Time
}

// held reports whether the inbox's searches are read one request each at now.
func (s *searchSplit) held(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return now.Before(s.until)
}

// slow records a batched query that timed out or ran slow, and starts a hold at now. It
// returns how long the hold lasts.
func (s *searchSplit) slow(now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.strikes++
	hold := splitHold(s.strikes)
	s.until = now.Add(hold)

	return hold
}

// quick records a batched query that answered in good time, which ends the streak. It
// reports whether one had begun.
func (s *searchSplit) quick() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	ended := s.strikes > 0
	s.strikes, s.until = 0, time.Time{}

	return ended
}

// splitHold is how long the hold lasts after strikes batched queries in a row timed out or
// ran slow: splitFirst after the first, twice as long after each one more, up to
// splitMost.
func splitHold(strikes int) time.Duration {
	hold := splitFirst

	for range max(strikes-1, 0) {
		if hold >= splitMost {
			break
		}

		hold *= 2
	}

	return min(hold, splitMost)
}

// fetchInbox reads the inbox's searches: in one request, or in one each while a hold lasts
// or once that one timed out (see splitSlow).
func (s *Service) fetchInbox(ctx context.Context, tok github.Token) (*github.Inbox, error) {
	start := s.clock.Now()
	if s.split.held(start) {
		return s.client.FetchInboxSplit(ctx, tok)
	}

	inbox, err := s.client.FetchInbox(ctx, tok)
	now := s.clock.Now()
	took := now.Sub(start)

	switch {
	case err == nil && took < splitSlow:
		if s.split.quick() {
			s.logger.InfoContext(ctx, "GitHub answers the inbox's searches in good time again, so they go in one request",
				"took", took.Round(time.Millisecond))
		}

		return inbox, nil
	case err == nil:
		hold := s.split.slow(now)
		s.logger.InfoContext(ctx, "GitHub was slow to answer the inbox's searches, so they go one request each for a while",
			"took", took.Round(time.Millisecond), "for", hold)

		return inbox, nil
	case github.TimedOut(err) && ctx.Err() == nil:
		hold := s.split.slow(now)
		s.logger.InfoContext(ctx, "GitHub cut off the inbox's searches in one request, so they go one request each for a while",
			"error", err, "took", took.Round(time.Millisecond), "for", hold)

		return s.client.FetchInboxSplit(ctx, tok)
	default:
		return nil, err
	}
}
