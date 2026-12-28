package core

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/budget"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/menubar"
	"github.com/mrz1836/nilbox/internal/notify"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/sessions"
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
		{filepath.Join(root, "fork"), "https://github.com/acme-org/example-repo-ghsa-2c3f-4g5h-6j7m.git"},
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

	sdk := repo.Name{Owner: boundOwner, Repo: boundRepo}
	web := repo.Name{Owner: boundOwner, Repo: "web-repo"}
	sdkDir := secalerts.CloneDir{Path: filepath.Join(root, "sdk"), Display: "~/projects/sdk"}

	assert.Equal(t, secalerts.Clones{
		Repos:    []repo.Name{sdk, web},
		Complete: true,
		Dirs: map[string]secalerts.CloneDir{
			sdk.Key(): sdkDir,
			web.Key(): {Path: filepath.Join(away, "web"), Display: "~/away/web"},
		},
	}, got, "every location read, each clone on GitHub once, where it is, one with no origin and an advisory's "+
		"private fork left out")

	require.NoError(t, os.RemoveAll(away))

	got, err = repos.Clones(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secalerts.Clones{Repos: []repo.Name{sdk}, Dirs: map[string]secalerts.CloneDir{sdk.Key(): sdkDir}}, got,
		"a location that couldn't be read leaves the listing incomplete")

	rules, err := repos.RepoRules(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rules.Pinned)
}

// recordedSecurity is a Sweeper as core's relay tells it: the switch as each change stored
// it, and how many times the rules and the sessions changed.
type recordedSecurity struct {
	mu       sync.Mutex
	switches []bool
	rules    int
	sessions int
}

func (r *recordedSecurity) SessionsChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.sessions++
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

func TestTheRelayTellsTheSecurityTabsSweepOfItsSettingsTheRulesAndTheSessions(t *testing.T) {
	t.Parallel()

	sink := &testutil.Events{}
	security := &recordedSecurity{}
	f := &followSwitch{sink: sink, security: security}

	f.Emit(event.SecurityChanged{Enabled: true})
	f.Emit(event.SecurityChanged{Enabled: false})
	f.Emit(event.RepoRulesChanged{})
	f.Emit(event.SessionsUpdated{})

	assert.Equal(t, []bool{true, false}, security.switches, "turning the switch on starts the first sweep, off stops it")
	assert.Equal(t, 1, security.rules, "a pin or a mute reaches the tab")
	assert.Equal(t, 1, security.sessions, "a change of the sessions reaches its fixes' rows")
	assert.Equal(t, []event.Event{event.InboxUpdated{}, event.SessionsUpdated{}}, sink.All(),
		"the switch stays in Go; the sessions' change reaches the window too")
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

	told := securityTold{told: make(chan event.SecurityUpdated, 4)}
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

	// The window hears the switch turned on at once, and the sweep once it ended.
	var st secalerts.Status

	for st.SweptAt == "" {
		select {
		case <-told.told:
		case <-time.After(30 * time.Second):
			require.Fail(t, "turning the switch on ran no sweep")
		}

		st, err = c.Security.Status(t.Context())
		require.NoError(t, err)
	}

	// No one is signed in to gh here, so the sweep stopped at its first read, and says so.
	assert.True(t, st.Enabled)
	assert.NotEmpty(t, st.Error)
}

// securityRepo is the repository the Security tab's adapter tests are about, and
// securityRepoName its owner/name; securitySecretURL is the page of its leaked secret.
var securityRepo = repo.Name{Owner: boundOwner, Repo: boundRepo} //nolint:gochecknoglobals // a fixed test name

const (
	securityRepoName  = boundOwner + "/" + boundRepo
	securitySecretURL = "https://github.com/" + securityRepoName + "/security/secret-scanning/3"
)

func TestEverySecurityNoticeIsAKindOfNotification(t *testing.T) {
	t.Parallel()

	kinds := make([]notifyprefs.Kind, 0, len(secalerts.NoticeKinds()))

	for _, n := range secalerts.NoticeKinds() {
		kind, ok := securityNoticeKinds[n]
		require.True(t, ok, "%s has a kind of notification", n)

		kinds = append(kinds, kind)
	}

	assert.Equal(t, notifyprefs.SecurityKinds(), kinds, "each of the Security tab's kinds, once, in order")
	assert.Len(t, securityNoticeKinds, len(secalerts.NoticeKinds()))
}

func TestTheSecurityTabsNoticesAreRecordedAndTheirBannersGathered(t *testing.T) {
	t.Parallel()

	events := &testutil.Events{}
	opts := testOptions(t)
	opts.Events = events
	c := bootstrap(t, opts)

	d := notify.NewDispatcher(notify.Config{Pool: c.DB, Events: events})
	t.Cleanup(d.Close)

	sink := secalertsNotices{dispatcher: d}
	sink.Notice(t.Context(), secalerts.Notice{
		Kind: secalerts.NoticeSecret, Title: "GitHub Personal Access Token", Body: "In config.yml:1",
		URL: securitySecretURL, Repo: securityRepo, Card: "secret-scanning:" + securityRepoName + "#3",
	})
	sink.Notice(t.Context(), secalerts.Notice{Kind: "later", Title: "Not one"})

	log, err := c.Notifications.List(t.Context())
	require.NoError(t, err)
	require.Len(t, log.Items, 1, "a notice of a kind with none is left out")
	assert.Equal(t, notify.KindSecuritySecret, log.Items[0].Kind)
	assert.Equal(t, securityRepoName, log.Items[0].Repo)
	assert.Empty(t, log.Items[0].ItemKind, "about no item")
	assert.Equal(t, securitySecretURL, log.Items[0].URL)
	assert.Equal(t, "In config.yml:1", log.Items[0].Detail)
	assert.Equal(t, "secret-scanning:"+securityRepoName+"#3", log.Items[0].SecurityCard, "the card a click opens")
}

func TestTheInboxsMergesReachTheSecurityTab(t *testing.T) {
	t.Parallel()

	at := securityNow.Add(-time.Minute)
	ref := func(kind item.Kind, n int) item.Ref {
		return item.Ref{Repo: securityRepo, Number: n, Kind: kind}
	}

	got := mergedPulls([]inbox.Outcome{
		{Kind: inbox.OutcomeMerged, Ref: ref(item.KindPR, 12), GitHub: inbox.GitHubFact{State: github.StateMerged, At: at}},
		{Kind: inbox.OutcomeSeenClosed, Ref: ref(item.KindPR, 13), GitHub: inbox.GitHubFact{State: github.StateMerged, At: at}},
		{Kind: inbox.OutcomeSeenClosed, Ref: ref(item.KindPR, 14), GitHub: inbox.GitHubFact{State: github.StateClosed, At: at}},
		{Kind: inbox.OutcomeSeenClosed, Ref: ref(item.KindIssue, 15), GitHub: inbox.GitHubFact{State: github.StateClosed}},
		{Kind: inbox.OutcomeReviewed, Ref: ref(item.KindPR, 16)},
	})

	assert.Equal(t, []secalerts.MergedPull{
		{Repo: securityRepo, Number: 12, At: at},
		{Repo: securityRepo, Number: 13, At: at},
	}, got, "the inbox's merge, the review sheet's, and one a read found: merged alone")

	(&securityOutcomes{}).Settle(t.Context(), []inbox.Outcome{{Kind: inbox.OutcomeMerged}})
}

func TestTheSecurityTabReadsTheInboxsPullRequestsAndTheSessionsRunning(t *testing.T) {
	t.Parallel()

	snap := inbox.Snapshot{
		ReviewRequested: inbox.List{Items: []inbox.Item{{
			ID: 40, Kind: item.KindPR, Number: 12, Title: "Bump golang.org/x/net", Repo: securityRepoName,
			Branch: "dependabot/x", Details: &inbox.Details{
				Checks: inbox.Checks{State: "FAILURE"}, Reviews: inbox.Reviews{Decision: "APPROVED"}, MergeBot: "merge-bot",
			},
		}}},
		Yours: inbox.List{Items: []inbox.Item{
			{ID: 41, Kind: item.KindIssue, Number: 3, Repo: securityRepoName},
			{ID: 42, Kind: item.KindPR, Number: 20, Repo: securityRepoName, Branch: "worktree-sec"},
		}},
	}

	assert.Equal(t, []secalerts.InboxPull{
		{
			ItemID: 40, Repo: securityRepo, Number: 12, Title: "Bump golang.org/x/net",
			Branch: "dependabot/x", Checks: "FAILURE", Review: "APPROVED", MergeBot: "merge-bot",
		},
		{ItemID: 42, Repo: securityRepo, Number: 20, Branch: "worktree-sec"},
	}, inboxPulls(snap), "every list's pull requests, no issue")

	home := t.TempDir()
	listed := agentSessions(sessions.Snapshot{Following: true, Sessions: []sessions.Session{
		{
			ID: "s1", Agent: agent.Claude, Repo: securityRepoName, Dir: "~/projects/example-repo/.worktrees/sec",
			State: sessions.StateNeedsApproval, StateAt: "2026-11-28T08:56:00Z", CanFocus: true,
			Prompt: "Fix security alert", LaunchedAt: "2026-11-28T08:40:00Z",
		},
		{ID: "s2", Agent: agent.Claude, Repo: securityRepoName, Dir: "/work/elsewhere", State: sessions.StateEnded},
		{ID: "s3", Agent: agent.Codex, Repo: securityRepoName, Dir: "/work/idle", State: sessions.StateIdle},
	}}, home)

	assert.Equal(t, []secalerts.AgentSession{
		{
			ID: "s1", Agent: agent.Claude, Repo: securityRepo,
			Dir: filepath.Join(home, "projects", "example-repo", ".worktrees", "sec"), Prompt: "Fix security alert",
			LaunchedAt: time.Date(2026, 11, 28, 8, 40, 0, 0, time.UTC), Active: true, NeedsYou: true,
			Since: time.Date(2026, 11, 28, 8, 56, 0, 0, time.UTC), CanFocus: true,
		},
		{ID: "s2", Agent: agent.Claude, Repo: securityRepo, Dir: "/work/elsewhere", Ended: true},
		{ID: "s3", Agent: agent.Codex, Repo: securityRepo, Dir: "/work/idle"},
	}, listed, "every one, newest first, in its absolute folder, with its prompt and start, at work only while working or waiting for the user")
	assert.Empty(t, agentSessions(sessions.Snapshot{Sessions: []sessions.Session{{ID: "s1"}}}, ""),
		"none while the app doesn't follow sessions")

	for _, state := range sessions.States() {
		want := state != sessions.StateIdle && state != sessions.StateFailed && state != sessions.StateEnded
		assert.Equal(t, want, activeSession(state), "%s", state)
	}
}

// wordsReader is an agent's files a test gives the sessions: what each session said, oldest
// first, by the agent's session ID.
type wordsReader map[string][]string

func (w wordsReader) LastWords(_ context.Context, r sessions.Record) (string, error) {
	said := w[r.AgentSessionID]
	if len(said) == 0 {
		return "", sessions.ErrNoWords
	}

	return said[len(said)-1], nil
}

func (w wordsReader) WordsHolding(_ context.Context, r sessions.Record, line string) (string, error) {
	for _, text := range slices.Backward(w[r.AgentSessionID]) {
		if sessions.Holds(text, line) {
			return text, nil
		}
	}

	return "", sessions.ErrNoWords
}

func TestTheSecurityTabReadsABatchsChecklistWholeFromTheAgentsFiles(t *testing.T) {
	t.Parallel()

	store := sessions.NewStore(testutil.DB(t))
	ledger := sessions.NewLedger(sessions.Config{Store: store})
	long := fixlist.Marker + "\n" + strings.Repeat("- [x] [U1] Bump lodash (npm) in web/package.json (abc1234)\n", 500)

	for _, r := range []sessions.Record{
		{ID: "s1", AgentSessionID: "a1"}, {ID: "s2", AgentSessionID: "a2"}, {ID: "s3", AgentSessionID: "a3"},
	} {
		r.Agent, r.Owner, r.Name, r.Worktree, r.Dir, r.State, r.LaunchedAt = agent.Claude, boundOwner, "example-api", "sec",
			"/work/example-api/.worktrees/sec", sessions.StateWorking, securityNow
		require.NoError(t, ledger.Start(t.Context(), r))
	}

	_, err := store.Apply(t.Context(), securityNow.Add(time.Minute), []sessions.Observation{
		{ID: "s1", State: sessions.StateIdle, LastMessage: "the start"},
		{ID: "s2", State: sessions.StateIdle, LastMessage: "the start the sessions keep"},
	})
	require.NoError(t, err)

	live := secalertsSessions{sessions: sessions.NewService(sessions.Config{
		Store: store, Words: map[agent.ID]sessions.WordsReader{agent.Claude: wordsReader{
			"a1": {"Starting.", long, "Running the tests now."}, "a3": {"Starting.", "No list yet."},
		}},
	})}

	text, partial, err := live.Checklist(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, strings.TrimSpace(long), text, "the newest message showing the list, whole, though the agent said more")
	assert.Greater(t, len([]rune(text)), sessions.MaxWordsRunes)
	assert.False(t, partial)

	text, _, err = live.Checklist(t.Context(), "s3")
	require.NoError(t, err)
	assert.Equal(t, "No list yet.", text, "none shows a list: its last message")

	text, partial, err = live.Checklist(t.Context(), "s2")
	require.NoError(t, err)
	assert.Equal(t, "the start the sessions keep", text, "the agent's files unread: the sessions' start of it")
	assert.True(t, partial)

	_, _, err = live.Checklist(t.Context(), "gone")
	require.ErrorIs(t, err, sessions.ErrNotFound)

	assert.Equal(t, sessions.RecentWindow, secalerts.SessionsListedFor,
		"a batch none of whose sessions is listed after this long has none open")
}

func TestTheSecurityTabReadsWhatAutopilotDoesNext(t *testing.T) {
	t.Parallel()

	on := routinesOn(
		[]autopilot.Match{
			{
				RoutineID: 3, Routine: "Fix Dependabot", Item: autopilot.ItemRef{ID: 40}, State: autopilot.StateRunning, Step: 0,
				Steps: []autopilot.MatchStep{{Label: "Fix the checks"}}, Words: "Claude is working",
			},
			{RoutineID: 4, Routine: "Old", Item: autopilot.ItemRef{ID: 41}, State: autopilot.StateDone},
		},
		[]autopilot.Upcoming{
			{ItemID: 40, RoutineID: 5, Routine: "Later", When: "when its checks fail"},
			{
				ItemID: 42, RoutineID: 6, Routine: "Merge bumps", When: "once its checks pass",
				Steps: []autopilot.MatchStep{{Label: "Merge it"}},
			},
		},
	)

	assert.Equal(t, map[int64]secalerts.RoutineOn{
		40: {RoutineID: 3, Routine: "Fix Dependabot", Next: "Fix the checks · Claude is working"},
		42: {RoutineID: 6, Routine: "Merge bumps", Next: "Merge it once its checks pass"},
	}, on, "a match open on the item, at its step, over a routine due next; one closed says nothing")
}

// menuPackage is the package of the menu bar's card of two advisories, radiusCard's.
const menuPackage = "golang.org/x/net"

func TestTheMenuBarsSecurityGroupIsTheCardsThatAsk(t *testing.T) {
	t.Parallel()

	// unit is one fix unit of a row, in state, of severity, only on development dependencies when dev.
	unit := func(state secalerts.RowState, severity secalerts.Severity, dev bool) []secalerts.RowUnit {
		return []secalerts.RowUnit{{Severity: severity, State: state, Dev: dev, Pulls: []int{}}}
	}

	asks := secalerts.Row{
		Owner: boundOwner, Name: boundRepo, State: secalerts.RowToDo, Severity: secalerts.SeverityHigh,
		Units: unit(secalerts.RowToDo, secalerts.SeverityHigh, false),
	}
	handled := secalerts.Row{
		Owner: boundOwner, Name: "other-repo", State: secalerts.RowDependabotOpen,
		Units: unit(secalerts.RowDependabotOpen, secalerts.SeverityHigh, false),
	}
	devAsks := secalerts.Row{
		Owner: boundOwner, Name: "dev-repo", State: secalerts.RowToDo, Severity: secalerts.SeverityHigh, DevelopmentOnly: true,
		Units: unit(secalerts.RowToDo, secalerts.SeverityHigh, true),
	}

	got := securityMenu(true, []secalerts.Card{
		{
			Key: boundSecretAlert, Kind: secalerts.KindSecretScanning,
			Severity: secalerts.SeverityCritical, Title: "GitHub Personal Access Token", Asks: true,
			Rows: []secalerts.Row{asks},
		},
		{
			Key: radiusCard, Kind: secalerts.KindDependabot, Severity: secalerts.SeverityHigh,
			Title: menuPackage, Asks: true, Package: &secalerts.Package{
				Name: menuPackage, Advisories: []secalerts.PackageAdvisory{
					{GHSA: "GHSA-aaaa", Summary: "A flaw"}, {GHSA: "GHSA-bbbb", Summary: "Another"},
				},
			},
			Rows: []secalerts.Row{asks, devAsks, handled},
		},
		{
			Key: "dependabot:npm/lodash", Kind: secalerts.KindDependabot, Severity: secalerts.SeverityHigh,
			Title: "lodash", Asks: true, Package: &secalerts.Package{
				Name: "lodash", Advisories: []secalerts.PackageAdvisory{{GHSA: "GHSA-llll", Summary: "Prototype pollution"}},
			},
			Rows: []secalerts.Row{asks},
		},
		{Key: "dependabot:go/example-dev", Severity: secalerts.SeverityHigh, Rows: []secalerts.Row{devAsks, handled}},
		{Key: "dependabot:go/example-done", Severity: secalerts.SeverityHigh, Rows: []secalerts.Row{handled}},
	})

	assert.Equal(t, menubar.SecurityState{On: true, Cards: []menubar.SecurityCard{
		{
			Key: boundSecretAlert, Secret: true, Severity: "critical",
			Name: "GitHub Personal Access Token", Title: "GitHub Personal Access Token", Repos: []string{securityRepoName},
		},
		{
			Key: radiusCard, Severity: "high", Name: menuPackage,
			Title: "2 advisories, the worst: A flaw", Repos: []string{securityRepoName},
		},
		{
			Key: "dependabot:npm/lodash", Severity: "high", Name: "lodash", Title: "Prototype pollution",
			Repos: []string{securityRepoName},
		},
	}}, got, "the cards the badge counts, in the tab's order, each with the repositories whose rows count: "+
		"one asking only on a development dependency is left out; a package named by its package, its tooltip "+
		"its advisory or how many")

	off, err := ShellSecurity{}.State(t.Context())
	require.NoError(t, err)
	assert.Empty(t, off.Cards)
}

// clonesHeard counts the times the Security tab was asked to list the clones again.
type clonesHeard struct {
	mu    sync.Mutex
	times int
}

// ClonesChanged counts one.
func (c *clonesHeard) ClonesChanged() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.times++
}

// heard is how many times it was asked.
func (c *clonesHeard) heard() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.times
}

// errRefusedClone is the Security tab's refusal of a clone, in the tests.
var errRefusedClone = errors.New("a sample repository")

func TestAClonesWordToTheSecurityTabWaitsForItsSweeper(t *testing.T) {
	t.Parallel()

	var none *securityClones

	none.Cloned(securityRepo)
	(&securityClones{}).Cloned(securityRepo) // built before the Security tab, it tells nothing
	require.NoError(t, none.MayClone(t.Context(), securityRepo))
	require.NoError(t, (&securityClones{}).MayClone(t.Context(), securityRepo), "built before the tab, it refuses none")

	heard := &clonesHeard{}
	clones := &securityClones{sweeper: heard}

	clones.Cloned(securityRepo)
	clones.Cloned(securityRepo)
	assert.Equal(t, 2, heard.heard(), "each clone, made or found, has the clones listed again")

	c := bootstrap(t, testOptions(t))
	(&securityClones{sweeper: c.SecuritySweeper}).Cloned(securityRepo) // never blocks, its loop not running
}

func TestCloneItAsksTheSecurityTabFirst(t *testing.T) {
	t.Parallel()

	refused := &securityClones{refuse: func() error { return errRefusedClone }}
	require.ErrorIs(t, refused.MayClone(t.Context(), securityRepo), errRefusedClone)

	c := bootstrap(t, testOptions(t))
	require.NoError(t, (&securityClones{refuse: refusesClones(c.Security)}).MayClone(t.Context(), securityRepo),
		"the user's own alerts' repositories may be cloned")
}

// countedRefresher is an inbox whose refreshes are counted.
type countedRefresher struct {
	mu    sync.Mutex
	count int
}

func (c *countedRefresher) Refresh(context.Context) (inbox.Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.count++

	return inbox.Snapshot{}, nil
}

func TestTheSecurityTabsUnheldPullRequestsAreOneRefreshOfTheInbox(t *testing.T) {
	t.Parallel()

	refresher := &countedRefresher{}
	in := secalertsInbox{inbox: refresher}

	require.NoError(t, in.ReadPulls(t.Context(), nil))
	assert.Zero(t, refresher.count, "nothing handed, nothing read")

	require.NoError(t, in.ReadPulls(t.Context(), []secalerts.PullRef{
		{Repo: securityRepo, Number: 12}, {Repo: securityRepo, Number: 14},
	}))
	assert.Equal(t, 1, refresher.count, "one refresh however many are handed")
}
