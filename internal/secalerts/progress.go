package secalerts

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/progress"
	"github.com/mrz1836/nilbox/internal/repo"
)

// sweepProgress is how far one sweep has got, told to the window as event.SecurityProgress
// through the progress Tracker the Release and Deps pages tell theirs with (at most four
// times a second, the latest counts always told), and read by Status while the sweep runs,
// for a window opened meanwhile. It counts repositories, never requests: a phase starts,
// and each repository's reads begin and end. A nil sweepProgress tells nothing. It is safe
// for concurrent use; the Tracker builds each event through snapshot, so nothing here calls
// the Tracker while holding mu.
type sweepProgress struct {
	tracker *progress.Tracker[event.SecurityPhase]

	mu       sync.Mutex
	reread   bool
	started  time.Time
	phase    event.SecurityPhase
	done     int
	total    int
	reading  map[string]time.Time
	failures []event.SecurityRead
	failed   int
}

// newSweepProgress returns the progress of a sweep started at started, a re-read of a few
// repositories when reread, telling events.
func newSweepProgress(events event.Sink, reread bool, started time.Time) *sweepProgress {
	p := &sweepProgress{reread: reread, started: started, reading: map[string]time.Time{}}
	p.tracker = progress.New(events, progress.Every, func(event.SecurityPhase, int, int) event.Event {
		return p.snapshot()
	})

	return p
}

// start begins phase, with total repositories to count off; 0 counts nothing.
func (p *sweepProgress) start(phase event.SecurityPhase, total int) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.phase, p.done, p.total = phase, 0, max(total, 0)
	clear(p.reading)
	p.mu.Unlock()

	p.tracker.Start(phase, total)
}

// begin records that r's reads began at now.
func (p *sweepProgress) begin(r repo.Name, now time.Time) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.reading[r.String()] = now
	p.mu.Unlock()

	p.tracker.Add(0)
}

// end records that r's reads ended, one more of the phase's done.
func (p *sweepProgress) end(r repo.Name) {
	p.add(1, r)
}

// add counts n more of the phase's repositories done, and r's reads ended, for one.
func (p *sweepProgress) add(n int, ended ...repo.Name) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.done = min(p.done+n, p.total)

	for _, r := range ended {
		delete(p.reading, r.String())
	}
	p.mu.Unlock()

	p.tracker.Add(n)
}

// fail records a read of r that failed, at now, in problem's words.
func (p *sweepProgress) fail(r repo.Name, problem string, now time.Time) {
	if p == nil {
		return
	}

	p.mu.Lock()
	p.failed++

	if len(p.failures) < event.MaxSecurityFailures {
		p.failures = append(p.failures, event.SecurityRead{Repo: r.String(), Since: clock.Format(now), Problem: problem})
	}
	p.mu.Unlock()

	p.tracker.Add(0)
}

// stop ends the telling: the sweep ended, or was stopped.
func (p *sweepProgress) stop() {
	if p != nil {
		p.tracker.End()
	}
}

// snapshot is how far the sweep has got, as the window reads it: the repositories being
// read the longest first.
func (p *sweepProgress) snapshot() event.SecurityProgress {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := event.SecurityProgress{
		Phase: p.phase, Done: p.done, Total: p.total, Reread: p.reread, StartedAt: clock.Format(p.started),
		Reading: make([]event.SecurityRead, 0, len(p.reading)), Failures: slices.Clone(p.failures), Failed: p.failed,
	}

	if out.Failures == nil {
		out.Failures = []event.SecurityRead{}
	}

	for _, name := range slices.Sorted(maps.Keys(p.reading)) {
		out.Reading = append(out.Reading, event.SecurityRead{Repo: name, Since: clock.Format(p.reading[name])})
	}

	slices.SortStableFunc(out.Reading, func(a, b event.SecurityRead) int { return cmp.Compare(a.Since, b.Since) })

	return out
}

// startProgress records the progress of the sweep starting now, a re-read when reread,
// which Status reads while it runs, and returns it.
func (s *Service) startProgress(reread bool) *sweepProgress {
	p := newSweepProgress(s.events, reread, s.now())

	s.mu.Lock()
	s.progress = p
	s.mu.Unlock()

	return p
}

// endProgress ends p's telling and forgets it, the sweep having ended.
func (s *Service) endProgress(p *sweepProgress) {
	p.stop()

	s.mu.Lock()
	if s.progress == p {
		s.progress = nil
	}
	s.mu.Unlock()
}

// progressNow is how far the sweep running has got, nil while none runs.
func (s *Service) progressNow() *event.SecurityProgress {
	s.mu.Lock()
	p := s.progress
	s.mu.Unlock()

	if p == nil {
		return nil
	}

	snap := p.snapshot()

	return &snap
}
