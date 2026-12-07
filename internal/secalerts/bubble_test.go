package secalerts

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The tests here run the real Service in a testing/synctest bubble: its database is opened
// inside it, and GitHub is memGitHub, in the same process, so every wait is the bubble's.

// errSettingsGone is a settings read that failed.
var errSettingsGone = errors.New("the settings can't be read")

// memGitHub is a GitHub in the process: every repository listed with no alert open and its
// alerts on, every scanning list empty, counting each read, the REST reads in flight at
// once at most, and holding each REST read while gate is shut.
type memGitHub struct {
	queries, advisories, code, secret, generic atomic.Int32

	inFlight, most atomic.Int32
	gate           chan struct{}

	// alerts are the Dependabot alerts every repository lists, none until a test sets them.
	mu     sync.Mutex
	alerts []github.DependabotAlert
}

func (g *memGitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, _ map[string][]string, _ map[string][]int,
) (map[string]github.RepoAlerts, error) {
	g.queries.Add(1)

	g.mu.Lock()
	alerts := append([]github.DependabotAlert{}, g.alerts...)
	g.mu.Unlock()

	out := map[string]github.RepoAlerts{}
	for _, r := range repos {
		out[r.Key()] = github.RepoAlerts{
			Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOn, Alerts: alerts, Open: len(alerts),
			FixPulls: map[string]github.AlertPull{},
		}
	}

	return out, nil
}

func (g *memGitHub) CodeScanningAlerts(
	ctx context.Context, _ repo.Name, _ string,
) (*github.AlertList[github.CodeScanningAlert], error) {
	g.code.Add(1)

	if err := g.hold(ctx); err != nil {
		return nil, err
	}

	return &github.AlertList[github.CodeScanningAlert]{Alerts: []github.CodeScanningAlert{}, ETag: `W/"code"`}, nil
}

func (g *memGitHub) SecretScanningAlerts(
	ctx context.Context, _ repo.Name, _ string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	if len(types) > 0 {
		g.generic.Add(1)
	} else {
		g.secret.Add(1)
	}

	if err := g.hold(ctx); err != nil {
		return nil, err
	}

	return &github.AlertList[github.SecretScanningAlert]{Alerts: []github.SecretScanningAlert{}, ETag: `W/"secret"`}, nil
}

// AdvisoryRanges answers every advisory as known, with each range its alerts name of it.
func (g *memGitHub) AdvisoryRanges(_ context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error) {
	g.advisories.Add(1)

	g.mu.Lock()
	defer g.mu.Unlock()

	out := map[string]github.AdvisoryRanges{}

	for _, ghsa := range ghsas {
		a := github.AdvisoryRanges{GHSA: ghsa, Found: true, Ranges: []github.AdvisoryRange{}}

		for _, alert := range g.alerts {
			if alert.GHSA == ghsa {
				a.Ranges = append(a.Ranges, github.AdvisoryRange{
					Package: alert.Package, VulnerableRange: alert.VulnerableRange, PatchedVersion: alert.PatchedVersion,
				})
			}
		}

		out[ghsa] = a
	}

	return out, nil
}

// setAlerts has every repository list alerts.
func (g *memGitHub) setAlerts(alerts ...github.DependabotAlert) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.alerts = alerts
}

// hold counts a REST read in flight, and holds it while the gate is shut.
func (g *memGitHub) hold(ctx context.Context) error {
	n := g.inFlight.Add(1)
	defer g.inFlight.Add(-1)

	for most := g.most.Load(); n > most && !g.most.CompareAndSwap(most, n); most = g.most.Load() {
	}

	if g.gate == nil {
		return nil
	}

	select {
	case <-g.gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// reads is how many REST reads of each list were sent: code scanning, secret scanning,
// and the generic secrets.
func (g *memGitHub) reads() [3]int32 {
	return [3]int32{g.code.Load(), g.secret.Load(), g.generic.Load()}
}

// gatedSettings is the Security tab's settings, a read of which can be held: while hold is
// set, each read takes the settings as they are, says so on reading, and waits for release
// before it returns them, so a change can land in between.
type gatedSettings struct {
	fakeSettings

	gate    sync.Mutex
	reading chan struct{}
	release chan struct{}
}

func (g *gatedSettings) Security(ctx context.Context) (securityprefs.Config, error) {
	cfg, err := g.fakeSettings.Security(ctx)

	g.gate.Lock()
	reading, release := g.reading, g.release
	g.gate.Unlock()

	if reading != nil {
		reading <- struct{}{}

		<-release
	}

	return cfg, err
}

// holdReads holds every settings read from now on until release is closed, telling of
// each on reading.
func (g *gatedSettings) holdReads() (reading, release chan struct{}) {
	g.gate.Lock()
	defer g.gate.Unlock()

	g.reading, g.release = make(chan struct{}, 4), make(chan struct{})

	return g.reading, g.release
}

// letReadsGo lets every settings read return at once from now on.
func (g *gatedSettings) letReadsGo() {
	g.gate.Lock()
	defer g.gate.Unlock()

	g.reading, g.release = nil, nil
}

// bubbleRig is a Service in the bubble over a fresh database, memGitHub, and clones, the
// switch on, sweeping every 30 minutes.
type bubbleRig struct {
	svc      *Service
	gh       *memGitHub
	settings *gatedSettings
	repos    *fakeRepos
	live     *fakeSessions
	events   *testutil.Events
	logs     *testutil.Logs
}

// newBubbleRig returns a bubbleRig reading clones; call it inside the bubble.
func newBubbleRig(t *testing.T, clones ...repo.Name) *bubbleRig {
	t.Helper()

	r := &bubbleRig{
		gh: &memGitHub{}, settings: &gatedSettings{cfg: securityprefs.Defaults()},
		repos: &fakeRepos{}, live: &fakeSessions{}, events: &testutil.Events{}, logs: &testutil.Logs{},
	}
	r.settings.cfg.Enabled = true
	r.repos.set(clones, reporules.Rules{Pinned: []string{}, Muted: []string{}})

	r.svc = NewService(Config{
		Pool: testutil.DB(t), GitHub: r.gh, Repos: r.repos, Settings: r.settings, Sessions: r.live,
		Events: progressApart{rest: r.events, progress: &testutil.Events{}}, Logger: r.logs.Logger(),
	})
	byFix(t, r.svc)

	return r
}

// run runs a Sweeper over the rig's Service until the returned stop is called.
func (r *bubbleRig) run() (*Sweeper, func()) {
	w := NewSweeper(r.svc)

	return w, runSweeper(w)
}

func TestTheSweeperRunsTheServicesSweepsAndTriesAFailedSettingsReadAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		_, stop := r.run()

		defer stop()

		synctest.Wait()
		assert.Equal(t, int32(1), r.gh.queries.Load(), "a sweep at once")
		assert.Equal(t, [3]int32{1, 1, 1}, r.gh.reads())

		time.Sleep(30*time.Minute + time.Second)
		synctest.Wait()
		assert.Equal(t, int32(2), r.gh.queries.Load(), "then one every interval")

		r.settings.fail(errSettingsGone)

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(2), r.gh.queries.Load(), "nothing is read while the switch can't be read")

		r.settings.fail(nil)

		time.Sleep(securityprefs.Defaults().Every() + time.Second)
		synctest.Wait()
		assert.Equal(t, int32(3), r.gh.queries.Load(), "and the sweeps go on once it can")
		assert.Contains(t, r.logs.String(), "could not read whether to sweep the security alerts")
	})
}

func TestTheSweeperFollowsTheServicesSwitch(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		w, stop := r.run()

		defer stop()

		synctest.Wait()
		require.Equal(t, int32(1), r.gh.queries.Load())

		r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
		w.SettingsChanged(false)
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(1), r.gh.queries.Load(), "off, nothing is read")

		time.Sleep(10 * time.Minute)
		r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
		w.SettingsChanged(true)
		synctest.Wait()
		assert.Equal(t, int32(2), r.gh.queries.Load(), "turned on, a sweep at once")
	})
}

func TestTurningTheSwitchOffWhileASweepReadsItStopsThatSweep(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		reading, release := r.settings.holdReads()
		done := make(chan error, 1)

		go func() { done <- r.svc.sweep(t.Context(), false) }()

		<-reading // the sweep read the switch on, and hasn't gone on yet
		r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
		r.svc.changed(false)
		close(release)

		require.NoError(t, <-done, "stopped by the switch, the sweep didn't fail")
		assert.Zero(t, r.gh.queries.Load(), "nothing is read")
		assert.Equal(t, [3]int32{}, r.gh.reads())
		assert.Zero(t, r.events.Count(), "and nothing told")
	})
}

func TestAQuickOffAndOnStillSweepsAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		require.Equal(t, 30*time.Minute, r.svc.every(t.Context()), "on, read as on")

		reading, release := r.settings.holdReads()
		got := make(chan time.Duration, 1)

		go func() { got <- r.svc.every(t.Context()) }()

		<-reading // every read the switch on, before it was turned off
		r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
		r.svc.changed(false)
		close(release)
		<-got

		r.settings.letReadsGo()
		r.settings.change(func(c *securityprefs.Config) { c.Enabled = true })
		r.svc.changed(true)
		assert.Equal(t, asked, r.svc.every(t.Context()), "the read that raced the switch never stands for it")
	})
}

func TestCheckNowWaitsForTheSweepRunningThenAsksEveryListAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		r.gh.gate = make(chan struct{})

		timed := make(chan error, 1)

		go func() { timed <- r.svc.sweep(t.Context(), false) }()

		synctest.Wait()
		require.Equal(t, int32(1), r.gh.inFlight.Load(), "the timed sweep's first REST read is held")

		checked := make(chan Status, 1)

		go func() {
			st, err := r.svc.CheckNow(t.Context())
			assert.NoError(t, err)

			checked <- st
		}()

		synctest.Wait()
		assert.Equal(t, int32(1), r.gh.queries.Load(), "Check now waits for the sweep running")

		close(r.gh.gate)
		require.NoError(t, <-timed)

		st := <-checked

		assert.Equal(t, int32(2), r.gh.queries.Load(), "then sweeps itself")
		assert.Equal(t, [3]int32{2, 2, 2}, r.gh.reads(), "every list again, the generic secrets a day early")
		assert.False(t, st.Sweeping)
		assert.NotEmpty(t, st.SweptAt)
	})
}

func TestAtMostFourRESTReadsGoAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		letters := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
		repos := make([]repo.Name, 0, len(letters))

		for _, n := range letters {
			repos = append(repos, name(acmeOrg, "repo-"+n))
		}

		r := newBubbleRig(t, repos...)
		r.gh.gate = make(chan struct{})
		done := make(chan error, 1)

		go func() { done <- r.svc.sweep(t.Context(), true) }()

		synctest.Wait()
		assert.Equal(t, int32(RestParallel), r.gh.inFlight.Load(), "four reads go, and the rest wait for them")

		close(r.gh.gate)
		require.NoError(t, <-done)
		assert.Equal(t, int32(RestParallel), r.gh.most.Load(), "never more")
		assert.Equal(t, [3]int32{8, 8, 8}, r.gh.reads())
	})
}

func TestTheSweeperFollowsTheRulesAtOnceAndAsksGitHubNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		quiet, pinned := name(acmeOrg, "quiet-repo"), name(acmeOrg, "pinned-repo")
		r := newBubbleRig(t, exampleRepo(), quiet)
		w, stop := r.run()

		defer stop()

		r.toldAtLeast(t, 1) // the first sweep ended
		require.Equal(t, 2, r.statusOf(t).Repos)

		told := r.events.Count()
		r.repos.mu.Lock()
		r.repos.rules = reporules.Rules{Pinned: []string{"acme-org/pinned-repo"}, Muted: []string{"acme-org/quiet-repo"}}
		r.repos.mu.Unlock()
		w.RulesChanged()
		synctest.Wait()

		assert.Equal(t, int32(1), r.gh.queries.Load(), "nothing is asked of GitHub")
		assert.Equal(t, [3]int32{2, 2, 2}, r.gh.reads())
		assert.Equal(t, told+1, r.events.Count(), "the window is told")
		assert.Equal(t, event.SecurityUpdated{}, r.events.All()[told])

		caps, err := r.svc.listCaps(t.Context())
		require.NoError(t, err)
		assert.Contains(t, caps, capKey{repo: pinned.Key(), list: ListCodeScanning}, "a pinned repository is followed")
		assert.NotContains(t, caps, capKey{repo: quiet.Key(), list: ListCodeScanning}, "a muted one is not")
		assert.Equal(t, ReadUnread, caps[capKey{repo: pinned.Key(), list: ListCodeScanning}].read,
			"the pinned one is read by the next sweep")
	})
}

// toldAtLeast waits, on the bubble's clock, until the window was told n times: a sweep's
// REST reads write in parallel, and while each waits for the database in its busy handler,
// a sleep, synctest.Wait can find them all asleep and return before the sweep has ended.
func (r *bubbleRig) toldAtLeast(t *testing.T, n int) {
	t.Helper()

	for range 10_000 {
		synctest.Wait()

		if r.events.Count() >= n {
			return
		}

		time.Sleep(time.Millisecond)
	}

	require.Failf(t, "not told", "the window was told %d times, not %d", r.events.Count(), n)
}

// statusOf returns the rig's status, which must read.
func (r *bubbleRig) statusOf(t *testing.T) Status {
	t.Helper()

	st, err := r.svc.Status(t.Context())
	require.NoError(t, err)

	return st
}
