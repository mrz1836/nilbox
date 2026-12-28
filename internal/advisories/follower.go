package advisories

import (
	"context"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
)

const (
	// followEvery is the least time between two looks at the advisories left to finish as the
	// inbox refreshes: a little under its shortest whole refresh, so each one brings a look.
	followEvery = 4 * time.Minute

	// followRelease is the least time between two looks as releases change.
	followRelease = 30 * time.Second
)

// Follower keeps what the inbox's cards say of the advisories left to finish up to date, a
// desktop worker that is never bound. It has no timer: it looks as the inbox refreshes
// (Refreshed) and as a release is made (Released), and at once at an advisory whose fix may
// just have merged (Look). While no card waits, it asks GitHub nothing.
//
// A look costs little: one conditional GET of the advisory, free while it hasn't changed,
// and, only while a release is what it waits on, the repository's newest one (one point).
type Follower struct {
	s *Service

	// waiting names the private forks whose advisories have a card that waits on the user.
	waiting func(ctx context.Context) ([]repo.Name, error)

	wake chan struct{}

	// mu guards what the next round looks at: the forks to read whole, and the least time
	// since the last look at the waiting ones that has one due, zero for none asked.
	mu    sync.Mutex
	forks map[string]repo.Name
	after time.Duration

	// looked is when the waiting ones were last looked at. Only Run touches it.
	looked time.Time
}

// NewFollower returns the Follower of s's advisories, of which waiting names the ones with a
// card that waits on the user.
func NewFollower(s *Service, waiting func(ctx context.Context) ([]repo.Name, error)) *Follower {
	return &Follower{s: s, waiting: waiting, wake: make(chan struct{}, 1), forks: map[string]repo.Name{}}
}

// Refreshed says the inbox was read again. It never blocks.
func (f *Follower) Refreshed() { f.due(followEvery) }

// Released says a repository's releases changed. It never blocks.
func (f *Follower) Released() { f.due(followRelease) }

// Look has the advisories of the private forks among names read whole at once, whatever is
// known of them: a pull request there merged, or left the inbox with no sign of why. Any
// other repository is left alone. It never blocks.
func (f *Follower) Look(names ...repo.Name) {
	f.mu.Lock()

	for _, name := range names {
		if _, _, ok := name.Advisory(); ok {
			f.forks[name.Key()] = name
		}
	}

	asked := len(f.forks) > 0
	f.mu.Unlock()

	if asked {
		f.woken()
	}
}

// Run looks whenever it is woken, until ctx is canceled.
func (f *Follower) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.wake:
			f.round(ctx)
		}
	}
}

// due has the waiting advisories looked at once after has passed since the last look, the
// soonest asked for winning.
func (f *Follower) due(after time.Duration) {
	f.mu.Lock()

	if f.after == 0 || after < f.after {
		f.after = after
	}

	f.mu.Unlock()

	f.woken()
}

// woken wakes Run.
func (f *Follower) woken() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// round reads the forks asked for whole, then, when a look is due, the rest of the waiting
// ones. One that can't be read is logged, and read again at the next look.
func (f *Follower) round(ctx context.Context) {
	f.mu.Lock()
	forks, after := f.forks, f.after
	f.forks, f.after = map[string]repo.Name{}, 0
	f.mu.Unlock()

	for _, fork := range forks {
		_, err := f.s.ReadAgain(ctx, fork.String())
		f.failed(ctx, fork, err)
	}

	for _, fork := range f.dueNow(ctx, after) {
		if _, whole := forks[fork.Key()]; !whole {
			f.failed(ctx, fork, f.s.look(ctx, fork))
		}
	}
}

// dueNow are the waiting forks, when after has passed since they were last looked at, and
// none otherwise: zero is no look asked for.
func (f *Follower) dueNow(ctx context.Context, after time.Duration) []repo.Name {
	now := f.s.now()
	if after == 0 || now.Sub(f.looked) < after {
		return nil
	}

	waiting, err := f.waiting(ctx)
	if err != nil {
		f.s.logger.WarnContext(ctx, "could not read which advisories are left to finish", "error", err)

		return nil
	}

	f.looked = now

	return waiting
}

// failed logs that the advisory of fork couldn't be read, for err, if any, but not as the app
// quits.
func (f *Follower) failed(ctx context.Context, fork repo.Name, err error) {
	if err != nil && ctx.Err() == nil {
		f.s.logger.InfoContext(ctx, "could not read an advisory left to finish", "fork", fork.String(), "error", err)
	}
}

// look reads what can still change of the advisory of fork once its fix merged (fetchStep),
// or the whole of it before a read knew that.
func (s *Service) look(ctx context.Context, fork repo.Name) error {
	t, err := targetOf(fork.String())
	if err != nil {
		return err
	}

	// A flight of its own: whoever reads the whole advisory meanwhile gets the whole.
	_, err = s.reads.Do(ctx, t.fork.Key()+" step", func(ctx context.Context) (Advisory, error) {
		return s.readWith(github.WithPurpose(ctx, github.PurposeAdvisories), t, s.fetchStep)
	})

	return err
}
