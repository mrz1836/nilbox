package secalerts

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// errSweepBroke is a sweep that failed.
var errSweepBroke = errors.New("the fake sweep broke")

// fakeSweeps is what a Sweeper runs, as a test sets it: how often, and the sweeps it ran,
// with when each ran on the bubble's clock and whether it was full.
type fakeSweeps struct {
	mu       sync.Mutex
	on       bool
	interval time.Duration
	pending  bool
	fail     bool
	ran      []time.Time
	full     []bool
	resyncs  int
}

func (f *fakeSweeps) every(context.Context) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()

	switch {
	case !f.on:
		return 0
	case f.pending:
		return asked
	default:
		return f.interval
	}
}

func (f *fakeSweeps) timed(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.ran = append(f.ran, time.Now())
	f.full = append(f.full, f.pending)
	f.pending = false

	if f.fail {
		return errSweepBroke
	}

	return nil
}

func (f *fakeSweeps) changed(enabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pending = enabled && !f.on
	f.on = enabled
}

func (f *fakeSweeps) resync(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.resyncs++

	return nil
}

// count is how many sweeps ran, and how many of them were full.
func (f *fakeSweeps) count() (ran, full int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, ok := range f.full {
		if ok {
			full++
		}
	}

	return len(f.ran), full
}

// runSweeper runs w until the returned stop is called, which waits for it to return.
func runSweeper(w *Sweeper) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)

		w.Run(ctx)
	}()

	return func() {
		cancel()
		<-done
	}
}

func TestTheSweeperSweepsAtOnceThenEveryIntervalWhileOn(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{on: true, interval: 30 * time.Minute, fail: true}
		logs := &testutil.Logs{}
		stop := runSweeper(newSweeper(f, logs.Logger()))

		synctest.Wait()

		ran, _ := f.count()
		assert.Equal(t, 1, ran, "a sweep at once")

		time.Sleep(time.Hour + time.Second)
		synctest.Wait()

		ran, full := f.count()
		assert.Equal(t, 3, ran, "then one every interval, after a failure too")
		assert.Zero(t, full)

		stop()
		assert.Contains(t, logs.String(), "security alerts sweep failed")
	})
}

func TestTheSweeperFollowsTheSwitch(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{interval: 30 * time.Minute}
		w := newSweeper(f, nil)
		stop := runSweeper(w)

		defer stop()

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		ran, _ := f.count()
		assert.Zero(t, ran, "off, nothing is swept")

		w.SettingsChanged(true)
		synctest.Wait()

		ran, full := f.count()
		assert.Equal(t, 1, ran, "turned on, it sweeps at once")
		assert.Equal(t, 1, full, "a full sweep")

		time.Sleep(10 * time.Minute)
		w.SettingsChanged(false)
		w.SettingsChanged(true)
		synctest.Wait()

		ran, full = f.count()
		assert.Equal(t, 2, ran, "turned off and on, at once again, though the interval isn't up")
		assert.Equal(t, 2, full)

		w.SettingsChanged(false)
		time.Sleep(2 * time.Hour)
		synctest.Wait()

		ran, _ = f.count()
		assert.Equal(t, 2, ran, "turned off, none")
	})
}

func TestTurningTheSwitchOnAsksEveryListAgain(t *testing.T) {
	t.Parallel()

	off := name(acmeOrg, "off-repo")
	r := newRig(t, off)
	r.gh.setREST(callCode, off, restAnswer{status: http.StatusForbidden, body: githubtest.CodeScanningNotEnabled})

	require.Equal(t, 30*time.Minute, r.svc.every(t.Context()), "on, every interval")
	require.NoError(t, r.svc.timed(t.Context()))
	require.Equal(t, 1, r.gh.calls.Count(callCode))

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.svc.changed(false)
	assert.Zero(t, r.svc.every(t.Context()), "off, never")

	r.clock.Advance(time.Hour)
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
	r.svc.changed(true)
	assert.Equal(t, asked, r.svc.every(t.Context()), "turned on, a sweep at once")

	require.NoError(t, r.svc.timed(t.Context()))
	assert.Equal(t, 2, r.gh.calls.Count(callCode), "a full one, which asks the list GitHub said is off again")
	assert.Equal(t, 30*time.Minute, r.svc.every(t.Context()), "then every interval")

	require.NoError(t, r.svc.timed(t.Context()))
	assert.Equal(t, 2, r.gh.calls.Count(callCode), "a timed sweep leaves it for a week")
}

func TestTurningTheSwitchOffStopsTheSweepRunning(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.mu.Lock()
	r.gh.arrived, r.gh.gate = make(chan struct{}, 16), make(chan struct{})
	r.gh.mu.Unlock()

	done := make(chan error, 1)

	go func() { done <- r.svc.timed(t.Context()) }()

	<-r.gh.arrived

	told := r.events.Count()
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.svc.changed(false)
	close(r.gh.gate)

	require.NoError(t, <-done, "stopped by the switch, the sweep didn't fail")
	assert.Equal(t, 1, r.gh.calls.Count(callCode)+r.gh.calls.Count(callSecret), "nothing more is read")
	assert.Equal(t, told, r.events.Count(), "and nothing told")
	assert.False(t, r.status(t).Enabled)
}

func TestASweepTellsTheWindowWhatItFound(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(1, "go/a", "high")))
	r.sweep(t)

	r.gh.setREST(callCode, exampleRepo(), list(`W/"2"`, codeAlert(2, "go/b", "low")))
	r.sweep(t)

	assert.Equal(t, []event.Event{
		event.SecurityUpdated{Open: 1, Cards: 1, New: 1},
		event.SecurityUpdated{Open: 1, Cards: 1, New: 1, Closed: 1},
	}, r.events.All())
}
