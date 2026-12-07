package secalerts

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/periodic"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// asked is how long the Sweeper's Every says to wait while a sweep is asked for at once:
// so short that RunEvery finds one due as soon as it asks.
const asked = time.Nanosecond

// sweeps is what the Sweeper runs: *Service.
type sweeps interface {
	// every is how long to wait after a sweep before the next, as set now: zero while the
	// switch is off.
	every(ctx context.Context) time.Duration

	// timed runs the timed sweep, a full one when one was asked for.
	timed(ctx context.Context) error

	// changed hears the switch as stored.
	changed(enabled bool)

	// resync follows a change of the pinned and muted repositories, asking GitHub nothing.
	resync(ctx context.Context) error

	// relist follows a clone the user just made, listing the clones again, asking GitHub
	// nothing.
	relist(ctx context.Context) error

	// outside returns the merges among pulls, which the inbox reported, to follow now, and
	// keeps the others for the user's own source while sample alerts stand in for it.
	outside(pulls []MergedPull) []MergedPull

	// relatedMerges keeps the merges among pulls that relate to an alert, and returns their
	// repositories, with the kinds of alert to read them again for.
	relatedMerges(ctx context.Context, pulls []MergedPull) ([]rereadRepo, error)

	// reread reads the repositories of due again, and returns the keys of those that still
	// have an alert open to wait for.
	reread(ctx context.Context, due []rereadRepo) (map[string]bool, error)

	// switched tells the window, and the menu bar, that the switch turned on or off.
	switched(ctx context.Context)

	// settledFixes returns the repositories of the fixes whose session stopped working with
	// no pull request known, to read once.
	settledFixes(ctx context.Context) ([]rereadRepo, error)

	// followBatches reads the checklists of the batches' sessions, ticking what they tick
	// and releasing what a session that stopped left undone, and returns when to look
	// again: zero while no session of a batch works.
	followBatches(ctx context.Context) (time.Duration, error)

	// readInbox hands the inbox the related pull requests it doesn't hold, to read now.
	readInbox(ctx context.Context, pulls []PullRef)
}

// Sweeper runs the sweep on the periodic runner, a desktop worker that is never bound: once
// it starts, at once when the switch is on, then as often as the settings say, from the end
// of each sweep; nothing while the switch is off. Turning the switch on (SettingsChanged)
// runs a full sweep at once, and turning it off stops the sweep running. A change of the
// pinned and muted repositories (RulesChanged) reaches the tab at once, with no request. A
// related pull request merging (Merged, or a sweep's own read) has its repository read
// again RereadFirst later, then every RereadEvery for RereadFor (rereads.go).
type Sweeper struct {
	s      sweeps
	job    *periodic.Job
	rules  chan struct{}
	clones chan struct{}
	toggle chan struct{}
	logger *slog.Logger

	// merges wakes the Sweeper's loop for the merges pending holds, reads for the pull
	// requests pulls holds for the inbox to read, and sessions for a change of the sessions.
	merges   chan struct{}
	reads    chan struct{}
	sessions chan struct{}
	mu       sync.Mutex
	pending  []MergedPull
	pulls    []PullRef
}

// NewSweeper returns a Sweeper over s, which hears the related pull requests s's sweeps
// find merged, and runs the sweep s asks for as the user's own alerts come back from
// sample ones standing in (StandIn).
func NewSweeper(s *Service) *Sweeper {
	w := newSweeper(s, s.logger)

	s.mu.Lock()
	s.onMerged, s.onStandIn, s.onPulls = w.queue, w.job.Wake, w.queuePulls
	s.mu.Unlock()

	return w
}

// newSweeper returns a Sweeper over s, logging its failures to logger.
func newSweeper(s sweeps, logger *slog.Logger) *Sweeper {
	logger = logging.Or(logger)

	return &Sweeper{
		s: s, job: periodic.NewJob(s.every, sweepJob, s.timed, logger), rules: make(chan struct{}, 1),
		clones: make(chan struct{}, 1), toggle: make(chan struct{}, 1), merges: make(chan struct{}, 1),
		reads: make(chan struct{}, 1), sessions: make(chan struct{}, 1), logger: logger,
	}
}

// Run sweeps, follows the changes of the pinned and muted repositories and of the switch,
// reads again the repositories related merges went into, and follows the fixes' sessions
// and the pull requests the inbox doesn't hold, until ctx is canceled, and returns once the
// sweep running has returned.
func (w *Sweeper) Run(ctx context.Context) {
	var wg sync.WaitGroup

	wg.Go(func() { w.follow(ctx) })
	wg.Go(func() { w.followWork(ctx) })

	w.job.Run(ctx)
	wg.Wait()
}

// Merged has the Sweeper read again the repositories pulls, pull requests the app saw
// merge, went into, those that relate to an alert alone. While sample alerts stand in for
// the user's own, the user's own source keeps them until it is back. It never blocks.
func (w *Sweeper) Merged(pulls []MergedPull) {
	w.queue(w.s.outside(pulls))
}

// Wake has the Sweeper read how often to sweep again, as when the user changed it.
func (w *Sweeper) Wake() {
	w.job.Wake()
}

// SettingsChanged has the Sweeper follow the Security tab's settings as stored now: enabled
// is the switch. Turned on, a full sweep runs at once; turned off, the sweep running stops,
// and none runs until it is on again; otherwise the next sweep follows the new interval.
func (w *Sweeper) SettingsChanged(enabled bool) {
	w.s.changed(enabled)
	w.job.Wake()
	wake(w.toggle)
}

// RulesChanged has the Sweeper follow the pinned and muted repositories as stored now:
// those muted or unpinned stop showing, and one pinned is read by the next sweep. It never
// blocks.
func (w *Sweeper) RulesChanged() {
	wake(w.rules)
}

// ClonesChanged has the Sweeper list the clones again, asking GitHub nothing, as the user
// just cloned a repository: a pinned one shows as cloned at once, and one not followed is
// followed, read by the next sweep. It never blocks.
func (w *Sweeper) ClonesChanged() {
	wake(w.clones)
}

// SessionsChanged has the Sweeper look at the fixes' sessions again, as the sessions
// changed: each batch's checklist is read, what its session ticked recorded and what one
// that stopped left undone released (followBatches); and a fix whose session stopped
// working while neither the inbox nor the last read holds its pull request has its
// repository read once, at once (settledFixes). It never blocks.
func (w *Sweeper) SessionsChanged() {
	wake(w.sessions)
}

// queue has the Sweeper read again the repositories pulls went into, as the source in now
// relates them: the related merges its own sweeps found, or those the inbox reported. It
// never blocks.
func (w *Sweeper) queue(pulls []MergedPull) {
	if len(pulls) == 0 {
		return
	}

	w.mu.Lock()
	w.pending = append(w.pending, pulls...)
	w.mu.Unlock()

	wake(w.merges)
}

// queuePulls has the Sweeper hand pulls, related pull requests a sweep found that the inbox
// doesn't hold, to the inbox to read, on its own loop, so no sweep, Check now included,
// waits for the inbox's read. It never blocks.
func (w *Sweeper) queuePulls(pulls []PullRef) {
	if len(pulls) == 0 {
		return
	}

	w.mu.Lock()
	w.pulls = append(w.pulls, pulls...)
	w.mu.Unlock()

	wake(w.reads)
}

// takePulls returns the pull requests pending for the inbox, and forgets them.
func (w *Sweeper) takePulls() []PullRef {
	w.mu.Lock()
	defer w.mu.Unlock()

	out := w.pulls
	w.pulls = nil

	return out
}

// settle reads once the repositories of the fixes whose session just stopped working with
// no pull request known, logging a failure.
func (w *Sweeper) settle(ctx context.Context) {
	due, err := w.s.settledFixes(ctx)
	if err == nil && len(due) > 0 {
		_, err = w.s.reread(ctx, due)
	}

	if err != nil && ctx.Err() == nil {
		w.logger.WarnContext(ctx, "could not read a fix's repository again once its session stopped", "error", err)
	}
}

// takeMerged returns the merges pending, and forgets them.
func (w *Sweeper) takeMerged() []MergedPull {
	w.mu.Lock()
	defer w.mu.Unlock()

	out := w.pending
	w.pending = nil

	return out
}

// follow resyncs the set the sweeps read on each RulesChanged, tells the window of each
// change of the switch, and reads again the repositories related merges went into as they
// come due, until ctx is canceled. The re-reads wait on the real clock.
func (w *Sweeper) follow(ctx context.Context) {
	plans := rereadPlans{}
	timer := time.NewTimer(time.Hour)
	timer.Stop()

	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.rules:
			w.resync(ctx)
		case <-w.clones:
			w.relist(ctx)
		case <-w.toggle:
			w.s.switched(ctx)
		case <-w.merges:
			w.planMerges(ctx, plans)
		case <-timer.C:
			w.rereadDue(ctx, plans)
		}

		if next := plans.soonest(); !next.IsZero() {
			timer.Reset(max(time.Until(next), 0))
		}
	}
}

// followWork follows what the sweeps leave to do on their own: the fixes' sessions changing,
// each batch's checklist read (lookAgain) as the loop starts, as the sessions change, and
// every ProgressEvery while a session of a batch works, a fix whose session stopped with no
// pull request known read once (settle), and the related pull requests the inbox doesn't
// hold handed to it to read, until ctx is canceled. It runs beside follow, so the inbox's
// read never holds up a re-read after a merge. The waits run on the real clock.
func (w *Sweeper) followWork(ctx context.Context) {
	look := time.NewTimer(0)
	defer look.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.reads:
			if pulls := w.takePulls(); len(pulls) > 0 {
				w.s.readInbox(ctx, pulls)
			}
		case <-w.sessions:
			w.lookAgain(ctx, look)
			w.settle(ctx)
		case <-look.C:
			w.lookAgain(ctx, look)
		}
	}
}

// lookAgain reads the batches' checklists (followBatches), logging a failure, and has look
// fire when the next read is due, or not at all while no session of a batch works.
func (w *Sweeper) lookAgain(ctx context.Context, look *time.Timer) {
	next, err := w.s.followBatches(ctx)
	if err != nil && ctx.Err() == nil {
		w.logger.WarnContext(ctx, "could not follow the batches' sessions", "error", err)
	}

	look.Stop()

	if next > 0 {
		look.Reset(next)
	}
}

// resync follows a change of the pinned and muted repositories, logging a failure.
func (w *Sweeper) resync(ctx context.Context) {
	if err := w.s.resync(ctx); err != nil && ctx.Err() == nil {
		w.logger.WarnContext(ctx, "could not follow the pinned and muted repositories on the Security tab", "error", err)
	}
}

// relist follows a clone the user just made, logging a failure.
func (w *Sweeper) relist(ctx context.Context) {
	if err := w.s.relist(ctx); err != nil && ctx.Err() == nil {
		w.logger.WarnContext(ctx, "could not follow a new clone on the Security tab", "error", err)
	}
}

// planMerges plans the re-reads of the repositories the merges pending went into, those
// that relate to an alert alone.
func (w *Sweeper) planMerges(ctx context.Context, plans rereadPlans) {
	repos, err := w.s.relatedMerges(ctx, w.takeMerged())
	if err != nil && ctx.Err() == nil {
		w.logger.WarnContext(ctx, "could not tell which merges relate to a security alert", "error", err)
	}

	plans.plan(repos, time.Now())
}

// rereadDue reads again the repositories of plans due now, and moves each to its next
// re-read, or drops it.
func (w *Sweeper) rereadDue(ctx context.Context, plans rereadPlans) {
	now := time.Now()
	due := plans.due(now)

	still, err := w.s.reread(ctx, due)
	if err != nil && ctx.Err() == nil {
		w.logger.WarnContext(ctx, "could not read the security alerts again after a merge", "error", err)
	}

	plans.advance(due, still, now)
}

// wake signals ch, unless a signal is pending already.
func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// every is how long the Sweeper waits after a sweep before the next, as set now: zero while
// the switch is off; asked while a sweep is asked for at once; and, while the settings
// can't be read, the default interval, after which the sweep, which reads nothing unless
// it finds the switch on, tries them again.
func (s *Service) every(ctx context.Context) time.Duration {
	cfg, err := s.settings.Security(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read whether to sweep the security alerts; trying again later",
				"error", err)
		}

		return securityprefs.Defaults().Every()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Until the first change is heard, the switch is as read; from then on only changed
	// keeps it, so a read that raced a change never stands for it.
	if !s.heard {
		s.on = cfg.Enabled
	}

	switch {
	case !cfg.Enabled:
		return 0
	case s.pending:
		return asked
	default:
		return cfg.Every()
	}
}

// timed runs the timed sweep: a full one, all it finds open summed up, when the switch was
// just turned on, unless another sweep, as a Check now, took the slot first and ran that.
func (s *Service) timed(ctx context.Context) error {
	s.swap.RLock()
	defer s.swap.RUnlock()

	s.mu.Lock()
	asked := s.pending
	s.mu.Unlock()

	return s.sweepWith(ctx, sweepOpts{switchOn: asked})
}

// switched tells the window, and the menu bar, the tab as the switch now leaves it: empty
// while off.
func (s *Service) switched(ctx context.Context) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	s.tell(ctx, tally{})
}

// changed hears the switch as stored: turned on, a full sweep is asked for at once; turned
// off, the sweep running stops.
func (s *Service) changed(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if enabled && !s.on {
		s.pending = true
	}

	if !enabled {
		s.pending = false

		if s.stop != nil {
			s.stop()
		}
	}

	s.on, s.heard = enabled, true
}
