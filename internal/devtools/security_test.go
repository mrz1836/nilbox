package devtools_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// samplesNow is when the samples go in, in the tests.
func samplesNow() time.Time {
	return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
}

// ownGitHub is the user's own GitHub: every repository listed with no alert open, counting
// each read, which the samples must never make.
type ownGitHub struct {
	calls atomic.Int32
}

func (g *ownGitHub) SecurityAlerts(
	_ context.Context, repos []repo.Name, _ map[string][]string, _ map[string][]int,
) (map[string]github.RepoAlerts, error) {
	g.calls.Add(1)

	out := map[string]github.RepoAlerts{}
	for _, r := range repos {
		out[r.Key()] = github.RepoAlerts{
			Repo: r, Read: github.AlertsListed, Enabled: github.AlertsTurnedOn, Alerts: []github.DependabotAlert{},
			FixPulls: map[string]github.AlertPull{},
		}
	}

	return out, nil
}

func (g *ownGitHub) AdvisoryRanges(context.Context, []string) (map[string]github.AdvisoryRanges, error) {
	g.calls.Add(1)

	return map[string]github.AdvisoryRanges{}, nil
}

func (g *ownGitHub) CodeScanningAlerts(context.Context, repo.Name, string) (*github.AlertList[github.CodeScanningAlert], error) {
	g.calls.Add(1)

	return &github.AlertList[github.CodeScanningAlert]{Alerts: []github.CodeScanningAlert{}, ETag: `W/"own"`}, nil
}

func (g *ownGitHub) SecretScanningAlerts(
	context.Context, repo.Name, string, ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	g.calls.Add(1)

	return &github.AlertList[github.SecretScanningAlert]{Alerts: []github.SecretScanningAlert{}, ETag: `W/"own"`}, nil
}

// ownRepos is the user's own repositories: one clone.
type ownRepos struct{}

func (ownRepos) Clones(context.Context) (secalerts.Clones, error) {
	return secalerts.Clones{Repos: []repo.Name{{Owner: "acme-org", Repo: "example-repo"}}, Complete: true}, nil
}

func (ownRepos) RepoRules(context.Context) (reporules.Rules, error) {
	return reporules.Rules{Pinned: []string{}, Muted: []string{}}, nil
}

// switchedOn is the Security tab's settings, Security alerts (beta) on.
type switchedOn struct{}

func (switchedOn) Security(context.Context) (securityprefs.Config, error) {
	cfg := securityprefs.Defaults()
	cfg.Enabled = true

	return cfg, nil
}

// told records every notice a sweep tells.
type told struct {
	mu      sync.Mutex
	notices []secalerts.Notice
}

func (t *told) Notice(_ context.Context, n secalerts.Notice) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.notices = append(t.notices, n)
}

func (t *told) all() []secalerts.Notice {
	t.mu.Lock()
	defer t.mu.Unlock()

	return append([]secalerts.Notice{}, t.notices...)
}

// samplesRig is a Security tab over the user's own database, GitHub, and repositories, and
// its sample alerts, kept in dir.
type samplesRig struct {
	db      *sql.DB
	gh      *ownGitHub
	notices *told
	events  *testutil.Events
	svc     *secalerts.Service
	samples *devtools.SecuritySamples
	logs    *testutil.Logs
	dir     string
}

func newSamplesRig(t *testing.T) *samplesRig {
	t.Helper()

	r := &samplesRig{
		db: testutil.DB(t), gh: &ownGitHub{}, notices: &told{}, events: &testutil.Events{}, logs: &testutil.Logs{}, dir: t.TempDir(),
	}
	r.svc = secalerts.NewService(secalerts.Config{
		Pool: r.db, GitHub: r.gh, Repos: ownRepos{}, Settings: switchedOn{}, Notices: r.notices,
		Clock: testutil.NewClock(samplesNow()), Events: r.events, Logger: r.logs.Logger(),
	})
	r.samples = devtools.NewSecuritySamples(r.svc, r.dir, samplesNow)

	// A sweep that didn't read everything only logs it, so a failing test shows why.
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the Security tab's log:\n%s", r.logs.String())
		}
	})

	// The cards by fix, which the tests read; the lens is the user's, kept apart from the
	// samples.
	_, err := r.svc.SetLens(t.Context(), secalerts.LensFix)
	require.NoError(t, err)

	return r
}

// rows counts the rows of each of the Security tab's tables in the user's own database.
func (r *samplesRig) rows(t *testing.T) map[string]int {
	t.Helper()

	out := map[string]int{}

	for _, table := range []string{
		"security_alerts", "security_repo_caps", "security_fixes", "security_fix_claims", "security_merges",
		"security_triage",
	} {
		out[table] = testutil.Column[int](t, r.db, "SELECT COUNT(*) FROM "+table)[0]
	}

	return out
}

// lastUpdate is the last event.SecurityUpdated the rig's Security tab emitted.
func (r *samplesRig) lastUpdate(t *testing.T) event.SecurityUpdated {
	t.Helper()

	var last *event.SecurityUpdated

	for _, e := range r.events.All() {
		if u, ok := e.(event.SecurityUpdated); ok {
			last = &u
		}
	}

	require.NotNil(t, last, "no event.SecurityUpdated")

	return *last
}

// rowsByState are the view's open rows, by state, each as card@owner/name.
func rowsByState(v secalerts.View) map[secalerts.RowState][]string {
	out := map[secalerts.RowState][]string{}

	for _, c := range v.Open {
		for _, row := range c.Rows {
			out[row.State] = append(out[row.State], c.Key+"@"+row.Owner+"/"+row.Name)
		}
	}

	return out
}

// seen is what a view's open cards hold: their kinds, severities, and secrets' validities,
// and whether a card is on development dependencies alone, a row is pinned without a
// clone, a pull request's checks fail, and a merge still waits after a day.
type seen struct {
	kinds                              map[secalerts.Kind]bool
	severities                         map[secalerts.Severity]bool
	validities                         map[secalerts.Validity]bool
	devOnly, notCloned, failing, still bool
}

// seenIn is what view's open cards hold.
func seenIn(view secalerts.View) seen {
	out := seen{kinds: map[secalerts.Kind]bool{}, severities: map[secalerts.Severity]bool{}, validities: map[secalerts.Validity]bool{}}

	for _, c := range view.Open {
		out.kinds[c.Kind], out.severities[c.Severity] = true, true
		out.devOnly = out.devOnly || c.DevelopmentOnly

		for _, row := range c.Rows {
			out.addRow(c.Kind, row)
		}
	}

	return out
}

// addRow adds what one row of a card of kind holds.
func (s *seen) addRow(kind secalerts.Kind, row secalerts.Row) {
	s.notCloned = s.notCloned || (!row.Cloned && row.Pinned)
	s.failing = s.failing || (row.Context.Pull != nil && row.Context.Pull.ChecksFailing)
	s.still = s.still || row.StillWaiting

	if kind != secalerts.KindSecretScanning {
		return
	}

	for _, a := range row.Alerts {
		s.validities[a.Validity] = true
	}
}

func TestTheSampleAlertsShowEveryKindAndStateAskingGitHubNothing(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	st, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)
	assert.Equal(t, devtools.SamplesState{On: true, Enabled: true, Repos: 8, Open: devtools.CuratedSampleAlerts}, st)
	assert.Equal(t, st, r.samples.State())
	assert.Zero(t, r.gh.calls.Load(), "no request to GitHub")
	assert.FileExists(t, filepath.Join(r.dir, "security-samples.db"), "kept in a database of their own")

	view, err := r.svc.Cards(t.Context())
	require.NoError(t, err)

	seen := seenIn(view)
	assert.Len(t, seen.kinds, 3, "all three kinds")
	assert.Len(t, seen.severities, 4, "critical to low")
	assert.Len(t, seen.validities, 3, "a secret active, one inactive, and a generic one unknown")
	assert.True(t, seen.devOnly, "a card on development dependencies alone")
	assert.True(t, seen.notCloned, "a pinned repository with no clone")
	assert.True(t, seen.failing, "Dependabot's pull request, its checks failing")
	assert.True(t, seen.still, "a merge still waiting after a day")

	states := rowsByState(view)
	for _, s := range []secalerts.RowState{
		secalerts.RowFixing, secalerts.RowFixOpen, secalerts.RowDependabotOpen, secalerts.RowBumped,
		secalerts.RowWaiting, secalerts.RowResolve, secalerts.RowBehind, secalerts.RowMaybeFixed,
		secalerts.RowDependabotFailed, secalerts.RowToDo,
	} {
		assert.NotEmpty(t, states[s], "a row %s", s)
	}

	assert.Equal(t, []string{"dependabot:go/gopkg.in/yaml.v3@octo-user/site"}, states[secalerts.RowBehind],
		"a clone behind on an alert GitHub closed")
	assert.Contains(t, states[secalerts.RowToDo], "dependabot:go/golang.org/x/net@acme-org/billing",
		"a clone with no alert that requires a version the advisory covers, its Dependabot alerts off")
	assert.Contains(t, states[secalerts.RowToDo], "dependabot:go/github.com/example/logfmt@acme-org/web",
		"and one with them on, current with GitHub, no alert raised yet")
	assert.Equal(t, []string{"dependabot:go/github.com/example/jwt@octo-user/notes"}, states[secalerts.RowMaybeFixed],
		"a clone behind GitHub with no alert, which may already be fixed")

	fixing := rowOn(t, view, "dependabot:go/golang.org/x/net", "api")
	assert.Equal(t, secalerts.RowFixing, fixing.State, "a fix's session at work")
	require.NotNil(t, fixing.Context.Pull)
	assert.Equal(t, 77, fixing.Context.Pull.Number, "its pull request known while the session is still open")
	assert.Equal(t, "~/projects/api", fixing.DisplayDir, "where its clone is, which its drawer names")

	idle := rowOn(t, view, "code-scanning:CodeQL/js/xss", "web")
	assert.Equal(t, secalerts.RowFixOpen, idle.State, "a fix whose session is idle, its pull request open")
	assert.Equal(t, secalerts.ChecksPassing, idle.Context.Pull.ChecksState)
	require.Len(t, idle.Sessions, 1, "the session riding along")
	assert.False(t, idle.Sessions[0].Active)

	checks := map[secalerts.ChecksState]bool{}

	for _, c := range view.Open {
		for _, row := range c.Rows {
			if row.State == secalerts.RowDependabotOpen {
				checks[row.Context.Pull.ChecksState] = true
			}
		}
	}

	assert.Equal(t, map[secalerts.ChecksState]bool{
		secalerts.ChecksPassing: true, secalerts.ChecksFailing: true, secalerts.ChecksRunning: true,
	}, checks, "Dependabot's pull requests with their checks passing, failing, and running")

	status, err := r.svc.Status(t.Context())
	require.NoError(t, err)
	assert.Len(t, status.Unreadable, 2, "a list refused, and one refused for want of a scope")
	require.Len(t, status.AdminOnly, 1, "and secret scanning only the repository's admins see")
	assert.Equal(t, "billing", status.AdminOnly[0].Name)
	require.Len(t, status.Scopes, 1)
	assert.Equal(t, "gh auth refresh -s security_events", status.Scopes[0].Command)
	assert.Empty(t, r.notices.all(), "the samples raise no banner and write no entry in the history")
}

func TestTheSampleAlertsHoldARepositoryOfMoreFixesThanOneSessionShouldTake(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)

	plan, err := r.svc.RepoFixPlan(t.Context(), "acme-org/example-api")
	require.NoError(t, err)
	assert.True(t, plan.Samples, "the samples' own")
	require.Len(t, plan.Units, 24, "112 alerts, 24 fixes clear them")

	kinds, alerts := map[secalerts.Kind]int{}, map[secalerts.Kind]int{}

	for _, u := range plan.Units {
		kinds[u.Kind]++
		alerts[u.Kind] += u.Counts.Total()
	}

	assert.Equal(t, map[secalerts.Kind]int{
		secalerts.KindDependabot: 17, secalerts.KindCodeScanning: 6, secalerts.KindSecretScanning: 1,
	}, kinds, "17 bumps, 6 rules, and the leaked secret")
	assert.Equal(t, map[secalerts.Kind]int{
		secalerts.KindDependabot: 78, secalerts.KindCodeScanning: 33, secalerts.KindSecretScanning: 1,
	}, alerts)
	assert.Greater(t, plan.Scopes.All.Units, 10, "more than a session should take, so the dialog warns and offers passes")
	assert.Equal(t, secalerts.ScopeCount{Units: 23, Alerts: 111}, plan.Scopes.All, "every fix but the secret's")
	assert.Equal(t, secalerts.ScopeCount{Units: 7, Alerts: 49}, plan.Scopes.CriticalHigh)
	assert.Equal(t, secalerts.ScopeCount{Units: 18, Alerts: 94}, plan.Scopes.Runtime)
}

func TestTakingTheSamplesOutLeavesNothingOfThemBehind(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)
	empty := r.rows(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)

	view, err := r.svc.Cards(t.Context())
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(view.Open), 3)

	_, err = r.svc.Snooze(t.Context(), []secalerts.Target{{Of: secalerts.TargetCard, Key: view.Open[1].Key}}, 3)
	require.NoError(t, err)

	_, err = r.svc.Dismiss(t.Context(), []secalerts.Target{{Of: secalerts.TargetCard, Key: view.Open[2].Key}})
	require.NoError(t, err)

	_, err = r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err, "put in again, afresh")
	assert.Equal(t, empty, r.rows(t), "the user's tables are never written while they are in")

	st, err := r.samples.Set(t.Context(), false, devtools.SampleSize{})
	require.NoError(t, err)
	assert.Equal(t, devtools.SamplesState{}, st)
	assert.Equal(t, empty, r.rows(t), "no sample alert, cap, fix, merge, or triage row")

	matches, err := filepath.Glob(filepath.Join(r.dir, "security-samples*"))
	require.NoError(t, err)
	assert.Empty(t, matches, "their database is gone")

	update := r.lastUpdate(t)
	assert.Zero(t, update.New+update.Closed, "nothing found or closed")

	own, err := r.svc.Cards(t.Context())
	require.NoError(t, err)
	assert.Empty(t, own.Open)
	assert.Empty(t, own.Snoozed)
	assert.Empty(t, own.Dismissed)

	// The user's own sweep, afterwards, finds nothing of the samples to close or tell.
	_, err = r.svc.CheckNow(t.Context())
	require.NoError(t, err)
	assert.Positive(t, r.gh.calls.Load(), "the user's own GitHub again")
	assert.Zero(t, r.lastUpdate(t).Closed, "no closure")
	assert.Empty(t, r.notices.all(), "no banner")
}

func TestTheSamplesSayTheyAreSamplesAndRefuseAClone(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)

	view, err := r.svc.Cards(t.Context())
	require.NoError(t, err)
	assert.True(t, view.Samples, "the window hides Clone it, and Fix…, on them")
	require.ErrorIs(t, secalerts.MayClone(r.svc), secalerts.ErrSampleRepository)

	_, err = r.samples.Set(t.Context(), false, devtools.SampleSize{})
	require.NoError(t, err)
	require.NoError(t, secalerts.MayClone(r.svc))
}

func TestClosingTheSamplesPutsTheUsersOwnBackFirst(t *testing.T) {
	t.Parallel()

	r := newSamplesRig(t)

	_, err := r.samples.Set(t.Context(), true, devtools.SampleSize{})
	require.NoError(t, err)

	told := len(r.events.All())

	require.NoError(t, r.samples.Close())
	assert.Equal(t, devtools.SamplesState{}, r.samples.State())
	assert.Len(t, r.events.All(), told, "nothing told as the app quits")

	matches, err := filepath.Glob(filepath.Join(r.dir, "security-samples*"))
	require.NoError(t, err)
	assert.Empty(t, matches, "their database is gone")

	view, err := r.svc.Cards(t.Context())
	require.NoError(t, err, "a read after the samples closed reads the user's own database, never the closed one")
	assert.False(t, view.Samples)
	assert.Empty(t, view.Open)
	require.NoError(t, r.samples.Close(), "closing again does nothing")
}

func TestASampleCommandInspects(t *testing.T) {
	t.Parallel()

	samples := &fakeSamples{}
	a := newApp()
	a.cfg.Samples = samples
	socket := serve(t, a.cfg)

	lines, err := ask(t, socket, "security", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"The Security tab shows your own alerts. magex inspect:security samples=on puts sample ones in.\n"},
		valuesOf[string](t, lines, devtools.LineText))
	assert.Empty(t, samples.asked())

	samples.answer = devtools.SamplesState{On: true}
	lines, err = ask(t, socket, "security", map[string]string{"samples": "on"})
	require.NoError(t, err)
	assert.Contains(t, valuesOf[string](t, lines, devtools.LineText)[0], "once Security alerts (beta) is on in Settings → Labs")

	samples.answer = devtools.SamplesState{On: true, Enabled: true, Repos: 5, Open: 1}
	lines, err = ask(t, socket, "security", map[string]string{"samples": "on"})
	require.NoError(t, err)
	assert.Equal(t, []string{"The Security tab shows sample alerts: 1 alert on 5 repositories, asking GitHub nothing. " +
		"magex inspect:security samples=off puts yours back.\n"}, valuesOf[string](t, lines, devtools.LineText))

	samples.answer = devtools.SamplesState{}
	_, err = ask(t, socket, "security", map[string]string{"samples": "off"})
	require.NoError(t, err)
	assert.Equal(t, []bool{true, true, false}, samples.asked())

	_, err = ask(t, socket, "security", map[string]string{"samples": "maybe"})
	require.ErrorContains(t, err, devtools.ErrBadSamples.Error())

	samples.err = errSamples
	_, err = ask(t, socket, "security", map[string]string{"samples": "on"})
	require.ErrorContains(t, err, errSamples.Error())

	_, err = ask(t, serve(t, newApp().cfg), "security", nil)
	require.ErrorContains(t, err, devtools.ErrNoSamples.Error(), "an app with no samples says so")
}

func TestASampleCommandSizesTheSamples(t *testing.T) {
	t.Parallel()

	samples := &fakeSamples{}
	a := newApp()
	a.cfg.Samples = samples
	socket := serve(t, a.cfg)

	_, err := ask(t, socket, "security", securityArgs("on", "alerts=2000", "repos=300"))
	require.NoError(t, err)
	assert.Equal(t, []devtools.SampleSize{{Alerts: 2000, Repos: 300}}, samples.askedSizes(), "at the size asked")

	for _, bad := range []map[string]string{
		securityArgs("on", "alerts=lots"), securityArgs("on", "alerts=-1"), securityArgs("on", "repos=2.5"),
		securityArgs("on", "alerts=10001"), securityArgs("on", "repos=2001"),
	} {
		_, err = ask(t, socket, "security", bad)
		require.ErrorContains(t, err, devtools.ErrBadSampleSize.Error(), "%v", bad)
	}

	for _, unused := range []map[string]string{securityArgs("", "alerts=500"), securityArgs("off", "repos=5")} {
		_, err = ask(t, socket, "security", unused)
		require.ErrorContains(t, err, devtools.ErrSizeWithoutSamples.Error(), "%v", unused)
	}

	assert.Len(t, samples.asked(), 1, "a size out of range, or unused, puts nothing in")
}

// securityArgs are the security command's arguments: samples= as given, none for "", and
// each of kv, key=value.
func securityArgs(samples string, kv ...string) map[string]string {
	args := map[string]string{}
	if samples != "" {
		args["samples"] = samples
	}

	for _, pair := range kv {
		key, value, _ := strings.Cut(pair, "=")
		args[key] = value
	}

	return args
}

func TestSamplesLeftByARunThatStoppedShortAreRemoved(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	left := filepath.Join(dir, "security-samples.db-wal")
	require.NoError(t, os.WriteFile(left, []byte("left"), 0o600))

	samples := devtools.NewSecuritySamples(nil, dir, nil)

	assert.NoFileExists(t, left)

	_, err := samples.Set(t.Context(), true, devtools.SampleSize{})
	require.ErrorIs(t, err, devtools.ErrNoSamples)
	require.NoError(t, samples.Close())
}

// errSamples is the fake samples' failure.
var errSamples = errors.New("the samples broke")

// fakeSamples answers the security command as a test sets it, recording each Set and the
// size it asked for.
type fakeSamples struct {
	mu     sync.Mutex
	answer devtools.SamplesState
	err    error
	sets   []bool
	sizes  []devtools.SampleSize
}

func (f *fakeSamples) Set(_ context.Context, on bool, size devtools.SampleSize) (devtools.SamplesState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sets = append(f.sets, on)
	f.sizes = append(f.sizes, size)

	return f.answer, f.err
}

func (f *fakeSamples) State() devtools.SamplesState {
	f.mu.Lock()
	defer f.mu.Unlock()

	return devtools.SamplesState{}
}

func (f *fakeSamples) asked() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]bool{}, f.sets...)
}

// askedSizes are the sizes each Set asked for, in order.
func (f *fakeSamples) askedSizes() []devtools.SampleSize {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]devtools.SampleSize{}, f.sizes...)
}

// rowOn returns the row of the repository named repoName on the open card key.
func rowOn(t *testing.T, v secalerts.View, key, repoName string) secalerts.Row {
	t.Helper()

	for _, c := range v.Open {
		for _, row := range c.Rows {
			if c.Key == key && row.Name == repoName {
				return row
			}
		}
	}

	require.Failf(t, "no row", "%s has no open row on %s", repoName, key)

	return secalerts.Row{}
}
