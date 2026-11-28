package secalerts

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/periodic"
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
}

// Sweeper runs the sweep on the periodic runner, a desktop worker that is never bound: once
// it starts, at once when the switch is on, then as often as the settings say, from the end
// of each sweep; nothing while the switch is off. Turning the switch on (SettingsChanged)
// runs a full sweep at once, and turning it off stops the sweep running.
type Sweeper struct {
	s   sweeps
	job *periodic.Job
}

// NewSweeper returns a Sweeper over s.
func NewSweeper(s *Service) *Sweeper {
	return newSweeper(s, s.logger)
}

// newSweeper returns a Sweeper over s, logging its failures to logger.
func newSweeper(s sweeps, logger *slog.Logger) *Sweeper {
	return &Sweeper{s: s, job: periodic.NewJob(s.every, sweepJob, s.timed, logging.Or(logger))}
}

// Run sweeps until ctx is canceled, and returns once the sweep running has returned.
func (w *Sweeper) Run(ctx context.Context) {
	w.job.Run(ctx)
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
}

// every is how long the Sweeper waits after a sweep before the next, as set now: zero while
// the switch is off, or while the settings can't be read, so nothing is read unless it is
// known to be on; asked while a sweep is asked for at once.
func (s *Service) every(ctx context.Context) time.Duration {
	cfg, err := s.settings.Security(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read whether to sweep the security alerts", "error", err)
		}

		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.on = cfg.Enabled

	switch {
	case !cfg.Enabled:
		return 0
	case s.pending:
		return asked
	default:
		return cfg.Every()
	}
}

// timed runs the timed sweep: a full one when the switch was just turned on.
func (s *Service) timed(ctx context.Context) error {
	s.mu.Lock()
	full := s.pending
	s.pending = false
	s.mu.Unlock()

	return s.sweep(ctx, full)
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

	s.on = enabled
}
