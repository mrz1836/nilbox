package fixes

import (
	"context"
	"sync"
	"time"
)

// Follower follows the fix passes, a desktop worker that is never bound: a round over the
// passes the app follows once it starts, then whenever it is woken, by a session that
// changed (Wake), a pass that started (Service.Record), or a pull request the inbox read
// again (ItemsChanged), and whenever a pass is due again on its own (a session that works
// while its list shows, ReadEvery; a pass to close, CloseAfter after its session ended).
type Follower struct {
	s    *Service
	wake chan struct{}

	// mu guards items, the pull requests the inbox read again since the last round.
	mu    sync.Mutex
	items map[int64]bool
}

// NewFollower returns the Follower of s's passes, which s wakes for a pass that starts.
func NewFollower(s *Service) *Follower {
	f := &Follower{s: s, wake: make(chan struct{}, 1), items: map[int64]bool{}}

	s.mu.Lock()
	s.wake = f.Wake
	s.mu.Unlock()

	return f
}

// Run forgets the passes long closed, then follows the passes until ctx is canceled.
func (f *Follower) Run(ctx context.Context) {
	f.s.prune(ctx)

	working := map[string]bool{}

	for {
		next := f.s.round(ctx, f.changed(), working)

		if !f.wait(ctx, next) {
			return
		}
	}
}

// Wake has the Follower look at the passes again. It never blocks.
func (f *Follower) Wake() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// ItemsChanged has the Follower look again at the passes on the items with ids, which the
// inbox read again: a push their agent made may be on GitHub now. It never blocks.
func (f *Follower) ItemsChanged(ids []int64) {
	if len(ids) == 0 {
		return
	}

	f.mu.Lock()
	for _, id := range ids {
		f.items[id] = true
	}
	f.mu.Unlock()

	f.Wake()
}

// changed returns the items the inbox read again since the last round, and forgets them.
func (f *Follower) changed() map[int64]bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := f.items
	f.items = map[int64]bool{}

	return out
}

// wait waits next, or to be woken, and reports false once ctx ends. A next of zero waits to
// be woken alone.
func (f *Follower) wait(ctx context.Context, next time.Duration) bool {
	var due <-chan time.Time

	if next > 0 {
		timer := time.NewTimer(next)
		defer timer.Stop()

		due = timer.C
	}

	select {
	case <-ctx.Done():
		return false
	case <-f.wake:
		return true
	case <-due:
		return true
	}
}
