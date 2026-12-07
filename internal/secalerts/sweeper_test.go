package secalerts

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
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
	relists  int
	switches int

	// relate is what relatedMerges answers for a merge into each repository, by its key;
	// rereads are the re-reads it ran, and done the repositories with nothing left to wait
	// for, which reread leaves out of what is still open.
	relate  map[string][]Kind
	merges  []MergedPull
	rereads []reread
	done    map[string]bool

	// settled is what settledFixes answers each time, and settles how many times it was
	// asked; inboxReads are the pull requests readInbox was handed, each call's.
	settled    []rereadRepo
	settles    int
	inboxReads [][]PullRef

	// working is how long followBatches says to wait while a batch's session works, zero
	// for none; looks are when, on the bubble's clock, it was asked.
	working time.Duration
	looks   []time.Time
}

// reread is one re-read the fake ran: when, on the bubble's clock, and of which
// repositories, by key, each with its kinds.
type reread struct {
	at    time.Time
	repos map[string][]Kind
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

func (f *fakeSweeps) relist(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.relists++

	return nil
}

func (f *fakeSweeps) switched(context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.switches++
}

func (f *fakeSweeps) outside(pulls []MergedPull) []MergedPull {
	return pulls
}

func (f *fakeSweeps) relatedMerges(_ context.Context, pulls []MergedPull) ([]rereadRepo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.merges = append(f.merges, pulls...)

	var out []rereadRepo

	for _, p := range pulls {
		if kinds, ok := f.relate[p.Repo.Key()]; ok {
			out = append(out, rereadRepo{repo: p.Repo, kinds: kinds})
		}
	}

	return out, nil
}

func (f *fakeSweeps) reread(_ context.Context, due []rereadRepo) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	read := reread{at: time.Now(), repos: map[string][]Kind{}}
	still := map[string]bool{}

	for _, r := range due {
		read.repos[r.repo.Key()] = r.kinds
		still[r.repo.Key()] = !f.done[r.repo.Key()]
	}

	f.rereads = append(f.rereads, read)

	return still, nil
}

// readAgain returns the re-reads run, in order.
func (f *fakeSweeps) readAgain() []reread {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.rereads)
}

// finish has r's alerts all closed: reread finds nothing left to wait for there.
func (f *fakeSweeps) finish(r repo.Name) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.done[r.Key()] = true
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

func TestTheSweeperListsTheClonesAgainOnANewClone(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{interval: 30 * time.Minute}
		w := newSweeper(f, nil)
		stop := runSweeper(w)

		defer stop()

		w.ClonesChanged()
		w.ClonesChanged()
		synctest.Wait()

		f.mu.Lock()
		relists, resyncs := f.relists, f.resyncs
		f.mu.Unlock()

		assert.Equal(t, 1, relists, "two asks while the loop was busy are one listing")
		assert.Zero(t, resyncs)

		ran, _ := f.count()
		assert.Zero(t, ran, "a new clone sweeps nothing")
	})
}

func TestANewCloneShowsAsClonedAtOnce(t *testing.T) {
	t.Parallel()

	pinned := name(acmeOrg, "pinned-repo")
	r := newRig(t)
	r.repos.set(nil, reporules.Rules{Pinned: []string{pinned.String()}, Muted: []string{}})
	r.gh.setGQL(pinned, listedWith(true, 1, false, depAlert(1, "GHSA-aaaa-aaaa-aaaa", "HIGH", "example-lib")))
	r.checkNow(t)
	calls := r.gh.calls.Len()

	assert.False(t, rowOf(t, r.cards(t), "dependabot:go/example-lib", pinned).Cloned, "pinned, not cloned")

	r.repos.set([]repo.Name{pinned}, reporules.Rules{Pinned: []string{pinned.String()}, Muted: []string{}})
	require.NoError(t, r.svc.relist(t.Context()))

	assert.True(t, rowOf(t, r.cards(t), "dependabot:go/example-lib", pinned).Cloned)
	assert.Equal(t, calls, r.gh.calls.Len(), "nothing asked of GitHub")
	assert.Equal(t, event.SecurityUpdated{Open: 1, Cards: 1, Badge: 1}, lastSecurityEvent(t, r))

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	require.NoError(t, r.svc.relist(t.Context()), "off, nothing is listed")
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
		event.SecurityUpdated{Open: 1, Cards: 1, Badge: 1, New: 1},
		event.SecurityUpdated{Open: 1, Cards: 1, Badge: 1, New: 1, Closed: 1}, // a low card, counted, though it asks nothing
	}, r.events.All())
}

func TestARelatedMergeIsReadAgainAtTwoMinutesThenEveryFiveForAnHour(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		other := name(acmeOrg, "other-repo")
		f := &fakeSweeps{
			relate: map[string][]Kind{exampleRepo().Key(): {KindDependabot}, other.Key(): {KindCodeScanning}},
			done:   map[string]bool{},
		}
		w := newSweeper(f, nil)
		stop := runSweeper(w)

		defer stop()

		merged := time.Now()
		w.Merged([]MergedPull{
			{Repo: exampleRepo(), Number: 12, At: merged},
			{Repo: other, Number: 3, At: merged},
			{Repo: name(acmeOrg, "unrelated"), Number: 4, At: merged},
		})
		synctest.Wait()
		assert.Empty(t, f.readAgain(), "nothing is read at once")

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		reads := f.readAgain()
		require.Len(t, reads, 12, "at 2 minutes, then every 5 until an hour after the merge")

		for i, r := range reads {
			assert.Equal(t, RereadFirst+time.Duration(i)*RereadEvery, r.at.Sub(merged), "re-read %d", i)
			assert.Equal(t, map[string][]Kind{exampleRepo().Key(): {KindDependabot}, other.Key(): {KindCodeScanning}},
				r.repos, "every repository due at one moment is read together, for the kinds its merge relates to")
		}
	})
}

func TestAReadAgainStopsOnceNothingIsLeftToWaitForAndAMergeStartsItOver(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{relate: map[string][]Kind{exampleRepo().Key(): {KindDependabot}}, done: map[string]bool{}}
		w := newSweeper(f, nil)
		stop := runSweeper(w)

		defer stop()

		start := time.Now()
		w.Merged([]MergedPull{{Repo: exampleRepo(), Number: 12, At: start}})
		time.Sleep(RereadFirst + RereadEvery)
		synctest.Wait()
		require.Len(t, f.readAgain(), 2)

		time.Sleep(RereadEvery / 2)
		w.Merged([]MergedPull{{Repo: exampleRepo(), Number: 13, At: time.Now()}})

		again := time.Now()

		synctest.Wait()

		time.Sleep(RereadFirst)
		synctest.Wait()

		reads := f.readAgain()
		require.Len(t, reads, 3, "another merge starts the re-reads over")
		assert.Equal(t, RereadFirst, reads[2].at.Sub(again))

		f.finish(exampleRepo())
		time.Sleep(RereadEvery)
		synctest.Wait()
		require.Len(t, f.readAgain(), 4, "the re-read that finds every alert closed")

		time.Sleep(2 * RereadFor)
		synctest.Wait()
		assert.Len(t, f.readAgain(), 4, "and none after it")
		assert.Len(t, f.merges, 2, "each merge was asked about")
	})
}

func TestTheSweeperTellsTheWindowOfTheSwitch(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{interval: 30 * time.Minute}
		w := newSweeper(f, nil)
		stop := runSweeper(w)

		defer stop()

		w.SettingsChanged(true)
		synctest.Wait()
		w.SettingsChanged(false)
		synctest.Wait()

		f.mu.Lock()
		defer f.mu.Unlock()

		assert.Equal(t, 2, f.switches, "the window and the menu bar hear the switch turned on, and off")
	})
}

func TestMergesHeardMomentsApartShareTheirReadsAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		other, third := name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")
		f := &fakeSweeps{
			relate: map[string][]Kind{
				exampleRepo().Key(): {KindDependabot}, other.Key(): {KindDependabot}, third.Key(): {KindCodeScanning},
			},
			done: map[string]bool{},
		}
		w := newSweeper(f, nil)
		stop := runSweeper(w)

		defer stop()

		merged := time.Now()
		w.Merged([]MergedPull{{Repo: exampleRepo(), Number: 12, At: merged}})
		time.Sleep(30 * time.Second)
		w.Merged([]MergedPull{{Repo: other, Number: 3, At: time.Now()}})
		time.Sleep(6 * time.Minute)
		w.Merged([]MergedPull{{Repo: third, Number: 4, At: time.Now()}})

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		reads := f.readAgain()
		require.Len(t, reads, 13, "one round every 5 minutes, not one for each merge: 12 for the first hour, "+
			"then one for the last merge's few minutes past it")

		for i, r := range reads {
			assert.Equal(t, RereadFirst+time.Duration(i)*RereadEvery, r.at.Sub(merged), "re-read %d", i)
		}

		assert.Len(t, reads[0].repos, 2, "the merge 30 s later joins the first round")
		assert.Len(t, reads[1].repos, 3, "and the one 6 minutes later the next")
		assert.Equal(t, map[string][]Kind{third.Key(): {KindCodeScanning}}, reads[12].repos,
			"each until its own hour is up")
	})
}

func (f *fakeSweeps) settledFixes(context.Context) ([]rereadRepo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.settles++
	out := f.settled
	f.settled = nil

	return out, nil
}

func (f *fakeSweeps) followBatches(context.Context) (time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.looks = append(f.looks, time.Now())

	return f.working, nil
}

// looked returns when followBatches was asked, on the bubble's clock.
func (f *fakeSweeps) looked() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.looks)
}

func (f *fakeSweeps) readInbox(_ context.Context, pulls []PullRef) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.inboxReads = append(f.inboxReads, slices.Clone(pulls))
}

func TestASettledFixAndUnheldPullsAreReadOnTheSweepersLoop(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{on: true, interval: time.Hour, done: map[string]bool{}}
		w := newSweeper(f, nil)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go w.Run(ctx)

		synctest.Wait()

		// A session settles: the fix's repository is read once, at once.
		f.mu.Lock()
		f.settled = []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}}
		f.mu.Unlock()

		w.SessionsChanged()
		synctest.Wait()

		reads := f.readAgain()
		require.Len(t, reads, 1, "read once")
		assert.Equal(t, map[string][]Kind{exampleRepo().Key(): {KindDependabot}}, reads[0].repos)

		// Another change with nothing settled reads nothing.
		w.SessionsChanged()
		synctest.Wait()

		assert.Len(t, f.readAgain(), 1)

		// Pull requests the inbox doesn't hold are handed to it on the loop, in one call.
		w.queuePulls([]PullRef{{Repo: exampleRepo(), Number: 12}})
		w.queuePulls([]PullRef{{Repo: exampleRepo(), Number: 13}})
		synctest.Wait()

		f.mu.Lock()
		defer f.mu.Unlock()

		assert.Equal(t, 2, f.settles)
		assert.Equal(t, [][]PullRef{{{Repo: exampleRepo(), Number: 12}, {Repo: exampleRepo(), Number: 13}}}, f.inboxReads)
	})
}
