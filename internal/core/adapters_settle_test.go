package core

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/notify"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/release"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/statusprefs"
	"github.com/mrz1836/nilbox/internal/svcstatus"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/update"
)

// settleNow is the fixed time the settling tests tell their notifications at.
func settleNow() time.Time {
	return time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
}

// readUnread are the titles of the unread notifications, newest first.
func readUnread(t *testing.T, c *Core) []string {
	t.Helper()

	log, err := c.Notifications.List(t.Context())
	require.NoError(t, err)

	out := []string{}

	for _, n := range log.Items {
		if !n.Read {
			out = append(out, n.Title)
		}
	}

	return out
}

// settledBy asks deps' source of kind which of the unread notifications of it are over, by
// title.
func settledBy(t *testing.T, c *Core, deps settleDeps, kind notifyprefs.Kind) []string {
	t.Helper()

	store := notify.NewStore(c.DB)
	open, err := store.Unsettled(t.Context())
	require.NoError(t, err)

	open = slices.DeleteFunc(open, func(n notify.Unsettled) bool { return n.Kind != kind })
	require.NotEmpty(t, open)

	sources := settleSources(deps)
	i := slices.IndexFunc(sources, func(s notify.Source) bool { return slices.Contains(s.Kinds, kind) })
	require.GreaterOrEqual(t, i, 0, "%s has a source", kind)

	ids, err := sources[i].Settled(t.Context(), open)
	require.NoError(t, err)

	out := []string{}

	for _, n := range open {
		if slices.Contains(ids, n.ID) {
			out = append(out, n.Title)
		}
	}

	return out
}

func TestEveryKindIsSettledByOneSourceOrWaitsForTheUser(t *testing.T) {
	t.Parallel()

	// The history never keeps the sessions' kinds, only newer news overtakes a release's, and
	// a fix's alert closed asks nothing: it waits to be read.
	want := []notifyprefs.Kind{
		notify.KindSessionNeedsYou, notify.KindSessionFinished, notify.KindReleaseDone, notify.KindReleasePublished,
		notify.KindReleaseFailed, notify.KindSecurityFixed,
	}

	asked := map[notifyprefs.Kind]int{}

	for _, src := range settleSources(settleDeps{}) {
		for _, kind := range src.Kinds {
			asked[kind]++
		}
	}

	none := []notifyprefs.Kind{}

	for _, kind := range notifyprefs.Kinds() {
		assert.LessOrEqual(t, asked[kind], 1, "%s has one source", kind)

		if asked[kind] == 0 {
			none = append(none, kind)
		}
	}

	assert.ElementsMatch(t, want, none, "decide what ends a new kind of notification, in settleSources")
}

func TestAnArrivalIsDoneOnceItsItemNoLongerNeedsTheUser(t *testing.T) {
	t.Parallel()

	told := settleNow()
	now, before, after := told.Add(time.Hour), told.Add(-time.Minute), told.Add(time.Minute)
	listed := inbox.Standing{ReviewRequested: true, Assigned: true}

	tests := []struct {
		name string
		kind notifyprefs.Kind
		edit func(*inbox.Standing)
		want bool
	}{
		{"still waiting", notify.KindReviewRequested, func(*inbox.Standing) {}, false},
		{"merged or closed", notify.KindReviewRequested, func(s *inbox.Standing) { s.Closed = true }, true},
		{"reviewed since", notify.KindReviewRequested, func(s *inbox.Standing) { s.ReviewedAt = after }, true},
		{"reviewed before it asked again", notify.KindReviewRequested, func(s *inbox.Standing) { s.ReviewedAt = before }, false},
		{"no longer asked", notify.KindReviewRequested, func(s *inbox.Standing) { s.ReviewRequested = false }, true},
		{"no longer assigned", notify.KindAssigned, func(s *inbox.Standing) { s.Assigned = false }, true},
		{"assigned, and asked for no review", notify.KindAssigned, func(s *inbox.Standing) { s.ReviewRequested = false }, false},
		{"woke, in neither list", notify.KindWoke, func(s *inbox.Standing) { *s = inbox.Standing{} }, false},
		{"dismissed", notify.KindWoke, func(s *inbox.Standing) { s.Dismissed = true }, true},
		{"dismissed by a routine", notify.KindWoke, func(s *inbox.Standing) { s.Dismissed, s.ByRoutine = true, true }, true},
		{"snoozed again", notify.KindWoke, func(s *inbox.Standing) { s.SnoozedUntil = now.Add(time.Hour) }, true},
		{"a snooze that ended", notify.KindWoke, func(s *inbox.Standing) { s.SnoozedUntil = before }, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			it := listed
			tt.edit(&it)

			n := notify.Unsettled{Kind: tt.kind, At: told}
			assert.Equal(t, tt.want, arrivalDone(n, it, now))
		})
	}
}

func TestARoutinesNoticeIsDoneByTheUserNeverByTheRoutine(t *testing.T) {
	t.Parallel()

	told := settleNow()
	now, before, after, later := told.Add(time.Hour), told.Add(-time.Minute), told.Add(time.Minute), told.Add(2*time.Minute)
	made := told.Add(-time.Hour)
	done := &autopilot.MatchStanding{State: autopilot.StateDone, CreatedAt: made, ClosedAt: after}

	tests := []struct {
		name  string
		it    inbox.Standing
		match *autopilot.MatchStanding
		want  bool
	}{
		{"nothing done", inbox.Standing{}, done, false},
		{"told of one closed already", inbox.Standing{Closed: true, ClosedAt: before}, nil, false},
		{"closed since", inbox.Standing{Closed: true, ClosedAt: after}, nil, true},
		{"merged by the routine's next step", inbox.Standing{Closed: true, ClosedAt: after}, done, false},
		{"closed once the routine was done", inbox.Standing{Closed: true, ClosedAt: later}, done, true},
		{"approved by the routine's next step", inbox.Standing{ReviewedAt: after}, done, false},
		{"reviewed once the routine was done", inbox.Standing{ReviewedAt: later}, done, true},
		{
			"closed while the routine still works",
			inbox.Standing{Closed: true, ClosedAt: after},
			&autopilot.MatchStanding{State: autopilot.StateRunning, CreatedAt: made}, false,
		},
		{
			"closed under the routine, which then closed its match",
			inbox.Standing{Closed: true, ClosedAt: after},
			&autopilot.MatchStanding{State: autopilot.StateClosed, CreatedAt: made, ClosedAt: later}, true,
		},
		{
			"a later match given its ID says nothing",
			inbox.Standing{Closed: true, ClosedAt: later},
			&autopilot.MatchStanding{State: autopilot.StateRunning, CreatedAt: after}, true,
		},
		{"dismissed by the user", inbox.Standing{Dismissed: true, TriagedAt: after}, done, true},
		{"dismissed by the routine's next step", inbox.Standing{Dismissed: true, TriagedAt: after, ByRoutine: true}, done, false},
		{"told of one dismissed already", inbox.Standing{Dismissed: true, TriagedAt: before}, done, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			n := notify.Unsettled{Kind: notify.KindAutopilotAlert, At: told}
			matches := map[int64]autopilot.MatchStanding{}

			if tt.match != nil {
				n.Autopilot.MatchID = 12
				matches[12] = *tt.match
			}

			assert.Equal(t, tt.want, noticeDone(n, tt.it, matches, now))
		})
	}
}

func TestAnAlertIsHandledOnceItsCardIsGoneOrBeingFixed(t *testing.T) {
	t.Parallel()

	card := func(key string, todo int, states ...secalerts.RowState) secalerts.Card {
		c := secalerts.Card{Key: key, Kind: secalerts.KindDependabot, Severity: secalerts.SeverityHigh, ToDo: todo}
		for _, s := range states {
			c.Rows = append(c.Rows, secalerts.Row{State: s})
		}

		return c
	}
	pkg := card("dependabot:npm/lodash", 1, secalerts.RowToDo)
	pkg.Package = &secalerts.Package{Advisories: []secalerts.PackageAdvisory{{GHSA: "GHSA-aaaa-bbbb-cccc"}}}

	open := []secalerts.Card{
		pkg, card("mine", 0, secalerts.RowFixOpen), card("half", 1, secalerts.RowFixing, secalerts.RowToDo),
		card("bots", 0, secalerts.RowDependabotOpen),
	}

	for key, want := range map[string]bool{
		"dependabot:npm/lodash":          false,
		"dependabot:GHSA-aaaa-bbbb-cccc": false, // told before package cards, whose card holds it now
		"dependabot:GHSA-dddd-eeee-ffff": true,
		"gone":                           true,
		"mine":                           true,
		"half":                           false,
		"bots":                           false,
	} {
		n := notify.Unsettled{Kind: notify.KindSecurityHigh, SecurityCard: key}
		assert.Equal(t, want, alertHandled(n, open), key)
	}

	// One that sums up many cards is over once no card of its kind asks anything.
	summed := func(kind notifyprefs.Kind, url string) notify.Unsettled {
		return notify.Unsettled{Kind: kind, URL: url}
	}

	assert.False(t, alertHandled(summed(notify.KindSecurityHigh, ""), open))
	assert.True(t, alertHandled(summed(notify.KindSecurityCritical, ""), open), "no critical card asks")
	assert.True(t, alertHandled(summed(notify.KindSecuritySecret, ""), open), "nor a secret's")
	assert.False(t, alertHandled(summed(notify.KindSecurityCritical, "https://github.com/advisories/GHSA-x"), nil),
		"one told before cards were named says nothing of which it is")

	secret := card("secret", 1)
	secret.Kind, secret.Severity = secalerts.KindSecretScanning, secalerts.SeverityCritical
	critical := card("critical", 1)
	critical.Severity = secalerts.SeverityCritical
	low := card("low", 1)
	low.Severity = secalerts.SeverityLow

	assert.Equal(t, notify.KindSecuritySecret, alertKind(secret), "a secret is a secret alone")
	assert.Equal(t, notify.KindSecurityCritical, alertKind(critical))
	assert.Empty(t, alertKind(low))
}

func TestEachSourceSettlesWhatIsOver(t *testing.T) {
	t.Parallel()

	now := settleNow()
	opts := testOptions(t)
	clk := testutil.NewClock(now)
	opts.Clock = clk
	c := bootstrap(t, opts)
	d := notify.NewDispatcher(notify.Config{Pool: c.DB, Clock: clk})
	t.Cleanup(d.Close)

	deps := settleDeps{
		items: inbox.NewStore(c.DB, clk), routines: c.Autopilot, runs: scriptrun.NewService(c.Runs), status: c.ServiceStatus,
		security: c.Security, flavor: update.FlavorRelease, release: "0.3.0", clock: clk,
	}

	t.Run("a budget that refilled", func(t *testing.T) {
		t.Parallel()

		d.Notify(t.Context(), notify.Entry{Kind: notify.KindBudgetDraining, Title: "Refilled", Key: "budget-draining-core-1000"})
		d.Notify(t.Context(), notify.Entry{Kind: notify.KindBudgetDraining, Title: "Draining", Key: "budget-draining-core-9999999999"})

		assert.Equal(t, []string{"Refilled"}, settledBy(t, c, deps, notify.KindBudgetDraining))
	})

	t.Run("a version installed", func(t *testing.T) {
		t.Parallel()

		d.Notify(t.Context(), notify.Entry{Kind: notify.KindUpdateReady, Title: "By an older build"})
		d.Notify(t.Context(), notify.Entry{Kind: notify.KindUpdateReady, Title: "0.3.0", Key: "update:0.3.0"})
		d.Notify(t.Context(), notify.Entry{Kind: notify.KindUpdateReady, Title: "0.4.0", Key: "update:0.4.0"})
		d.Notify(t.Context(), notify.Entry{Kind: notify.KindUpdateReady, Title: "Odd", Key: "update:odd"})

		assert.Equal(t, []string{"By an older build", "0.3.0"}, settledBy(t, c, deps, notify.KindUpdateReady))

		source := deps
		source.flavor = update.FlavorSource
		assert.Empty(t, settledBy(t, c, source, notify.KindUpdateReady), "a build from source is no release")
	})

	t.Run("a problem that ended", func(t *testing.T) {
		t.Parallel()

		d.Notify(t.Context(), notify.Entry{Kind: notify.KindAutopilotProblem, Title: "Ended", Key: "autopilot:problem:3:x"})

		assert.Equal(t, []string{"Ended"}, settledBy(t, c, deps, notify.KindAutopilotProblem))
	})

	t.Run("a failed run seen", func(t *testing.T) {
		t.Parallel()

		at := now.Add(-time.Minute)
		testutil.Exec(t, c.DB, `INSERT INTO script_runs (id, kind, title, dir, status, seen_at, started_at, finished_at)
			VALUES (1, 'checks', 'Checks', '/work/api', 'failed', ?, ?, ?), (2, 'checks', 'Checks', '/work/sdk', 'failed',
			NULL, ?, ?)`, at, at, at, at, at)
		d.Notify(t.Context(), notify.Entry{Kind: notify.KindRunFailed, Title: "Seen", RunID: 1})
		d.Notify(t.Context(), notify.Entry{Kind: notify.KindRunFailed, Title: "Not yet", RunID: 2})

		assert.Equal(t, []string{"Seen"}, settledBy(t, c, deps, notify.KindRunFailed))
	})

	t.Run("a service with no reading says nothing", func(t *testing.T) {
		t.Parallel()

		statusAlerts{dispatcher: d}.Alert(t.Context(), svcstatus.Alert{
			Provider: statusprefs.ProviderGitHub, State: svcstatus.StateMajor, Title: "GitHub: Partial outage",
		})

		assert.Empty(t, settledBy(t, c, deps, notify.KindServiceStatus))
	})

	t.Run("with the Security tab off, an alert waits", func(t *testing.T) {
		t.Parallel()

		d.Notify(t.Context(), notify.Entry{Kind: notify.KindSecuritySecret, Title: "Leaked", SecurityCard: "gone"})

		assert.Empty(t, settledBy(t, c, deps, notify.KindSecuritySecret))
	})
}

func TestNeedsYourOKIsOverOnceTheUserAnswersIt(t *testing.T) {
	t.Parallel()

	now := settleNow()
	opts := testOptions(t)
	clk := testutil.NewClock(now)
	opts.Clock = clk
	c := bootstrap(t, opts)
	d := notify.NewDispatcher(notify.Config{Pool: c.DB, Clock: clk})
	t.Cleanup(d.Close)

	deps := settleDeps{items: inbox.NewStore(c.DB, clk), routines: c.Autopilot, clock: clk}
	routine := boundRoutine(t.Context(), t, c, "Sync pull requests")

	match := func(id int64, state autopilot.State, made time.Time) {
		t.Helper()

		testutil.Exec(t, c.DB, `INSERT INTO autopilot_matches (id, routine_id, repo_owner, repo_name, kind, number,
			fire_key, state, created_at, updated_at, decided_at) VALUES (?, ?, 'acme-org', 'example-repo', 'pr', ?, ?, ?, ?, ?, ?)`,
			id, routine.ID, id, "appears:item:"+clock.Format(made), string(state), made, made, made)
	}
	tell := func(title string, id int64, made time.Time) {
		t.Helper()

		require.NoError(t, autopilotNotices{dispatcher: d}.Notice(t.Context(), autopilot.Notice{
			Kind: autopilot.NoticeNeedsYou, RoutineID: routine.ID, MatchID: id, CreatedAt: made, Title: title, Key: title,
		}))
	}

	made := now.Add(-time.Hour)
	match(1, autopilot.StateWaiting, made)
	match(2, autopilot.StateQueued, made.Add(time.Second))
	match(3, autopilot.StateDismissed, made.Add(2*time.Second))
	match(4, autopilot.StateWaiting, now.Add(time.Hour))

	tell("Still waits", 1, made)
	tell("Approved", 2, made.Add(time.Second))
	tell("Skipped", 3, made.Add(2*time.Second))
	tell("Its ID is another's now", 4, made)
	tell("Cleared", 99, made)

	assert.Equal(t, []string{"Approved", "Skipped", "Its ID is another's now", "Cleared"},
		settledBy(t, c, deps, notify.KindAutopilotNeedsYou))

	// The match waits on something else now: the newest says what.
	tell("Waits on a hold", 1, made)
	assert.NotContains(t, readUnread(t, c), "Still waits")
	assert.Contains(t, readUnread(t, c), "Waits on a hold")
}

func TestNewerNewsOvertakesTheOlder(t *testing.T) {
	t.Parallel()

	c := bootstrap(t, testOptions(t))
	d := notify.NewDispatcher(notify.Config{Pool: c.DB})
	t.Cleanup(d.Close)

	sdk, api := repo.Name{Owner: boundOwner, Repo: "sdk"}, repo.Name{Owner: boundOwner, Repo: "api"}
	releases := releaseNotices{dispatcher: d}
	releases.Released(t.Context(), release.Notice{Repo: sdk, Title: "v1.4.3 is on GitHub"})
	releases.Released(t.Context(), release.Notice{Repo: api, Title: "v2.0.0 is on GitHub"})
	releases.Published(t.Context(), release.Notice{Repo: sdk, Title: "acme-org/sdk v1.4.3 is published"})

	runs := runFailures{dispatcher: d}
	runs.Failed(t.Context(), scriptrun.Failure{ID: 1, Repo: sdk, Title: "Checks failed: Checks", Body: "First."})
	runs.Failed(t.Context(), scriptrun.Failure{ID: 2, Repo: sdk, Title: "Checks failed: Checks", Body: "Again."})

	status := statusAlerts{dispatcher: d}
	status.Alert(t.Context(), svcstatus.Alert{Provider: statusprefs.ProviderClaude, State: svcstatus.StateMinor, Title: "Claude: Degraded"})
	status.Alert(t.Context(), svcstatus.Alert{Provider: statusprefs.ProviderClaude, State: svcstatus.StateMajor, Title: "Claude: Partial outage"})
	status.Alert(t.Context(), svcstatus.Alert{Provider: statusprefs.ProviderGitHub, State: svcstatus.StateMinor, Title: "GitHub: Degraded"})
	status.Alert(t.Context(), svcstatus.Alert{Provider: statusprefs.ProviderClaude, State: svcstatus.StateOperational, Title: "Claude: Operational again"})

	updates := updateNotices{dispatcher: d}
	updates.UpdateFound(t.Context(), update.Notice{Version: "0.3.0"})
	updates.UpdateFound(t.Context(), update.Notice{Version: "0.4.0", Ready: true})

	got := readUnread(t, c)
	assert.Len(t, got, 6)
	assert.Contains(t, got[0], "0.4.0 is ready")
	assert.Equal(t, []string{
		"Claude: Operational again", "GitHub: Degraded", "Checks failed: Checks", "acme-org/sdk v1.4.3 is published",
		"v2.0.0 is on GitHub",
	}, got[1:])
}

func TestAMatchsNoticesShareASubjectOfTheirKind(t *testing.T) {
	t.Parallel()

	made := settleNow()
	of := func(kind autopilot.NoticeKind, match int64, at time.Time) string {
		return matchSubject(autopilot.Notice{Kind: kind, MatchID: match, CreatedAt: at})
	}

	needs := of(autopilot.NoticeNeedsYou, 12, made)
	assert.NotEmpty(t, needs)
	assert.NotEqual(t, needs, of(autopilot.NoticeChecks, 12, made))
	assert.NotEqual(t, needs, of(autopilot.NoticeNeedsYou, 13, made))
	assert.NotEqual(t, needs, of(autopilot.NoticeNeedsYou, 12, made.Add(time.Hour)), "a later match given its ID")

	for _, kind := range []autopilot.NoticeKind{autopilot.NoticeAlert, autopilot.NoticeFinished, autopilot.NoticeProblem, "later"} {
		assert.Empty(t, of(kind, 12, made), "each %s is news of its own", kind)
	}
}

// updatedEvents passes each event.NotificationsUpdated on, for a test to wait for.
type updatedEvents chan struct{}

func (u updatedEvents) Emit(e event.Event) {
	if _, ok := e.(event.NotificationsUpdated); ok {
		u <- struct{}{}
	}
}

func TestTheSettlerHearsWhatTheUserDoes(t *testing.T) {
	t.Parallel()

	updated := make(updatedEvents, 8)
	opts := testOptions(t)
	opts.Events = updated
	c := bootstrap(t, opts)

	ids, err := inbox.StoreFixture(t.Context(), c.DB, inbox.Fixture{Viewer: "octo-user", Items: []inbox.FixtureItem{
		{Item: settlePull(1), ReviewRequested: true},
		{Item: settlePull(2), ReviewRequested: true},
		{Item: settlePull(3)},
	}})
	require.NoError(t, err)
	require.NoError(t, prefsstore.New(c.DB, nil).Set(t.Context(), "inbox.viewer", "octo-user"))

	arrivals := make([]inbox.Arrival, 0, len(ids))
	for i, id := range ids {
		arrivals = append(arrivals, inbox.Arrival{
			Kind: inbox.ArrivalReviewRequested, ItemID: id, ItemKind: "pr", RepoOwner: boundOwner, RepoName: boundRepo,
			Number: i + 1, Title: settlePull(i + 1).Title,
		})
	}

	_, err = notify.NewStore(c.DB).Record(t.Context(), time.Now(), arrivals)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		c.NotificationSettler.Run(ctx)
	}()

	<-updated
	assert.Equal(t, []string{"Pull 2", "Pull 1"}, readUnread(t, c), "one no longer asked for went as it started")

	// Marking the item read says nothing of the inbox changing, and is heard all the same.
	require.NoError(t, c.Inbox.MarkSeen(t.Context(), ids[:1]))
	<-updated
	assert.Equal(t, []string{"Pull 2"}, readUnread(t, c))

	_, err = c.Inbox.Dismiss(t.Context(), ids[1])
	require.NoError(t, err)
	<-updated
	assert.Empty(t, readUnread(t, c), "a dismissal is heard through the app's events")

	cancel()
	<-done
}

// settlePull is an open pull request numbered number.
func settlePull(number int) github.Item {
	at := settleNow()

	return github.Item{
		IsPR: true, Number: number, Title: "Pull " + strconv.Itoa(number), CreatedAt: at, UpdatedAt: at,
		RepoOwner: boundOwner, RepoName: boundRepo, State: github.StateOpen,
	}
}
