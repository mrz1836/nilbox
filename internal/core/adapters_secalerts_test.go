package core

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/budget"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/github"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// securityNow is the moment the Security tab's adapter tests read the budget at.
var securityNow = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a fixed test time

// heldOver returns the Security tab's budget adapter over a tracker that read GitHub's REST
// budget at remaining of limit, refilling at resetAt; or that read none, when limit is 0.
func heldOver(limit, remaining int, resetAt time.Time) secalertsBudget {
	clock := testutil.NewClock(securityNow)
	tracker := budget.NewTracker(clock, nil)

	if limit > 0 {
		tracker.ObserveRate(github.RateReading{
			Resource: github.ResourceCore, Limit: limit, Remaining: remaining, Used: limit - remaining, ResetAt: resetAt,
		}, 0)
	}

	return secalertsBudget{budget: budget.NewService(budget.Config{Tracker: tracker, Clock: clock}), clock: clock}
}

func TestTheSecurityTabsRESTReadsWaitOnlyWhileTheBudgetIsDownToItsReserve(t *testing.T) {
	t.Parallel()

	refill := securityNow.Add(40 * time.Minute)

	for _, tc := range []struct {
		name             string
		limit, remaining int
		resetAt          time.Time
		held             bool
	}{
		{name: "down to its last hundredth", limit: 5000, remaining: 50, resetAt: refill, held: true},
		{name: "under it", limit: 5000, remaining: 12, resetAt: refill, held: true},
		{name: "just above it", limit: 5000, remaining: 51, resetAt: refill},
		{name: "a small budget keeps ten", limit: 60, remaining: 10, resetAt: refill, held: true},
		{name: "refilled since it was read", limit: 5000, remaining: 3, resetAt: securityNow.Add(-time.Minute)},
		{name: "never read", resetAt: refill},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			until, held := heldOver(tc.limit, tc.remaining, tc.resetAt).RESTHeld(t.Context())
			assert.Equal(t, tc.held, held)

			if tc.held {
				assert.Equal(t, refill, until.UTC(), "until it refills")
			} else {
				assert.True(t, until.IsZero())
			}
		})
	}
}

func TestTheSecurityTabTakesNoTokenOrARefusedOneForSignedOut(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		github.ErrNotLoggedIn, github.ErrGHNotFound,
		&github.StatusError{StatusCode: http.StatusUnauthorized, Message: "Bad credentials"},
	} {
		got := securitySignedOut(err)
		require.ErrorIs(t, got, secalerts.ErrSignedOut, err.Error())
		require.ErrorIs(t, got, err, "GitHub's own error is kept")
	}

	for _, err := range []error{
		nil, github.ErrNotModified, github.ErrAlertsRefused,
		&github.StatusError{StatusCode: http.StatusForbidden, Message: "Resource not accessible by personal access token"},
	} {
		require.NotErrorIs(t, securitySignedOut(err), secalerts.ErrSignedOut)
		assert.Equal(t, err, securitySignedOut(err), "left as it is")
	}
}

func TestTheSecurityTabsClonesAreTheOnesOnGitHubAndSayWhenALocationWasntRead(t *testing.T) {
	t.Parallel()

	home := testutil.ClaudeHome(t)
	root, away := filepath.Join(home, "projects"), filepath.Join(home, "away")
	env := testutil.Git(t)

	for _, c := range []struct{ dir, origin string }{
		{filepath.Join(root, "sdk"), "https://github.com/acme-org/example-repo.git"},
		{filepath.Join(root, "notes"), ""},
		{filepath.Join(away, "web"), "git@github.com:acme-org/web-repo.git"},
	} {
		testutil.InitRepo(t, c.dir)

		if c.origin != "" {
			testutil.RunGit(t, c.dir, "remote", "add", "origin", c.origin)
		}
	}

	opts := testOptions(t)
	opts.Home = home
	c := bootstrap(t, opts)
	require.NoError(t, testutil.ErrOf(c.Settings.SetCloneRoot(t.Context(), root)))
	require.NoError(t, testutil.ErrOf(c.Settings.AddCloneLocations(t.Context(), []string{"~/away"})))

	repos := secalertsRepos{settings: c.Settings, home: home, git: execpath.Exec{Env: env}, prefs: prefsstore.New(c.DB, nil)}

	got, err := repos.Clones(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secalerts.Clones{
		Repos:    []repo.Name{{Owner: boundOwner, Repo: boundRepo}, {Owner: boundOwner, Repo: "web-repo"}},
		Complete: true,
	}, got, "every location read, each clone on GitHub once, one with no origin left out")

	require.NoError(t, os.RemoveAll(away))

	got, err = repos.Clones(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secalerts.Clones{Repos: []repo.Name{{Owner: boundOwner, Repo: boundRepo}}}, got,
		"a location that couldn't be read leaves the listing incomplete")

	rules, err := repos.RepoRules(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rules.Pinned)
}

// recordedSecurity is a Sweeper as core's relay tells it: the switch as each change stored
// it, and how many times the rules changed.
type recordedSecurity struct {
	mu       sync.Mutex
	switches []bool
	rules    int
}

func (r *recordedSecurity) SettingsChanged(enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.switches = append(r.switches, enabled)
}

func (r *recordedSecurity) RulesChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.rules++
}

func TestTheRelayTellsTheSecurityTabsSweepOfItsSettingsAndTheRules(t *testing.T) {
	t.Parallel()

	sink := &testutil.Events{}
	security := &recordedSecurity{}
	f := &followSwitch{sink: sink, security: security}

	f.Emit(event.SecurityChanged{Enabled: true})
	f.Emit(event.SecurityChanged{Enabled: false})
	f.Emit(event.RepoRulesChanged{})

	assert.Equal(t, []bool{true, false}, security.switches, "turning the switch on starts the first sweep, off stops it")
	assert.Equal(t, 1, security.rules, "a pin or a mute reaches the tab")
	assert.Equal(t, []event.Event{event.InboxUpdated{}}, sink.All(), "the switch stays in Go")
}

// securityTold is an event sink that hears when the Security tab tells the window
// something.
type securityTold struct {
	told chan event.SecurityUpdated
}

func (s securityTold) Emit(e event.Event) {
	if u, ok := e.(event.SecurityUpdated); ok {
		select {
		case s.told <- u:
		default:
		}
	}
}

func TestTurningTheSecurityTabOnRunsItsFirstSweepAtOnce(t *testing.T) {
	t.Parallel()

	told := securityTold{told: make(chan event.SecurityUpdated, 1)}
	opts := testOptions(t)
	opts.Events = told
	c := bootstrap(t, opts)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		c.SecuritySweeper.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	_, err := c.Settings.SetSecurityEnabled(t.Context(), true)
	require.NoError(t, err)

	select {
	case <-told.told:
	case <-time.After(30 * time.Second):
		require.Fail(t, "turning the switch on ran no sweep")
	}

	// No one is signed in to gh here, so the sweep stopped at its first read, and says so.
	st, err := c.Security.Status(t.Context())
	require.NoError(t, err)
	assert.True(t, st.Enabled)
	assert.NotEmpty(t, st.SweptAt)
	assert.NotEmpty(t, st.Error)
}
