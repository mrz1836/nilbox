package notify

import (
	"context"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
)

// SettleDelay is how long the Settler waits after a change before it looks, so a burst of
// changes, as a refresh and the engine's cycle after it make, is looked at once.
const SettleDelay = 500 * time.Millisecond

// Unsettled is an unread notification the app may settle, as a Source reads it.
type Unsettled struct {
	Notification

	// At is when it was recorded, which tells what the user did since from what stood
	// already.
	At time.Time

	// Key and Subject are its Entry's, "" for none.
	Key     string
	Subject string
}

// Source says which notifications of some kinds are over: what each asked for is done, by
// the user, wherever they did it, or by anyone else, or it no longer holds.
type Source struct {
	// Kinds are the kinds it answers for.
	Kinds []notifyprefs.Kind

	// Settled returns the ids of those of open that are over. It is asked only while one of
	// its kinds is unread, reads this Mac alone, and leaves out any it can't tell of.
	Settled func(ctx context.Context, open []Unsettled) ([]int64, error)
}

// Settler marks notifications read once they are over, so the bell holds only what still
// waits for the user: a match they approved in the Autopilot tab, a pull request they
// reviewed on GitHub. It looks as it starts, for what ended while the app was closed, and
// after each change it hears of (Changed), and only at the entries still unread, never at
// one the user marked unread again. It is a desktop.Worker.
type Settler struct {
	base

	sources []Source
	changed chan struct{}
}

// NewSettler returns a Settler that asks sources.
func NewSettler(cfg Config, sources ...Source) *Settler {
	return &Settler{base: newBase(cfg), sources: sources, changed: make(chan struct{}, 1)}
}

// Changed tells the Settler that something a Source reads may have changed. It never
// blocks.
func (s *Settler) Changed() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// Run settles what is over now, and again after each change, until ctx ends.
func (s *Settler) Run(ctx context.Context) {
	for {
		s.settle(ctx)

		select {
		case <-ctx.Done():
			return
		case <-s.changed:
		}

		if clock.Sleep(ctx, SettleDelay) != nil {
			return
		}

		// What changed during the wait is in what is read next.
		select {
		case <-s.changed:
		default:
		}
	}
}

// settle asks each Source about the unread notifications of its kinds, marks read those
// that are over, and tells the window when it marked any. A Source that fails is logged,
// and settles none this time; the rest still do.
func (s *Settler) settle(ctx context.Context) {
	open, err := s.store.Unsettled(ctx)
	if err != nil {
		s.warn(ctx, err)

		return
	}

	var over []int64

	for _, src := range s.sources {
		asked := slices.DeleteFunc(slices.Clone(open), func(n Unsettled) bool { return !slices.Contains(src.Kinds, n.Kind) })
		if len(asked) == 0 {
			continue
		}

		ids, askErr := src.Settled(ctx, asked)
		if askErr != nil {
			s.warn(ctx, askErr)

			continue
		}

		over = append(over, ids...)
	}

	n, err := s.store.Settle(ctx, s.clock.Now(), over)
	if err != nil {
		s.warn(ctx, err)

		return
	}

	if n > 0 {
		s.notify()
	}
}

// warn logs why notifications couldn't be settled, but for a read the quit cut short.
func (s *Settler) warn(ctx context.Context, err error) {
	if ctx.Err() == nil {
		s.logger.WarnContext(ctx, "could not settle the notifications", "error", err)
	}
}
