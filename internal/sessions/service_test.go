package sessions_test

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// fakeFocuser records the terminals it was asked to bring forward, as "<terminal> <tty>
// <pid>", with " <ref>" after when it was handed one.
type fakeFocuser struct {
	mu    sync.Mutex
	asked []string
	err   error
}

func (f *fakeFocuser) Focus(_ context.Context, terminal, tty string, pid int, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	asked := terminal + " " + tty + " " + strconv.Itoa(pid)
	if ref != "" {
		asked += " " + ref
	}

	f.asked = append(f.asked, asked)

	return f.err
}

// newService returns a Service over a fresh ledger holding a running session, s1, whose
// process is 4100, and an ended one, s2.
func newService(t *testing.T, ps *testutil.Runner, focus *fakeFocuser) *sessions.Service {
	t.Helper()

	return sessions.NewService(sessions.Config{
		Store: seeded(t), Focuser: focus, PS: ps, Home: "/srv", Switch: &toggle{on: true},
		Clock: testutil.NewClock(launched().Add(time.Hour)),
	})
}

// seeded returns a fresh ledger holding a running session, s1, whose process is 4100, an
// ended one, s2, and one just launched, s3.
func seeded(t *testing.T) *sessions.Store {
	t.Helper()

	store := sessions.NewStore(testutil.DB(t))

	for _, r := range []sessions.Record{record("s1", 12), record("s2", 12), record("s3", 13)} {
		require.NoError(t, store.Insert(t.Context(), r))
	}

	_, err := store.Apply(t.Context(), launched().Add(time.Minute), []sessions.Observation{
		{ID: "s1", State: sessions.StateNeedsApproval, PID: 4100}, {ID: "s2", State: sessions.StateEnded},
	})
	require.NoError(t, err)

	return store
}

func TestList(t *testing.T) {
	t.Parallel()

	svc := newService(t, &testutil.Runner{}, &fakeFocuser{})

	got, err := svc.List(t.Context())
	require.NoError(t, err)
	assert.True(t, got.Following)
	require.Len(t, got.Sessions, 3)

	byID := map[string]sessions.Session{}
	for _, s := range got.Sessions {
		byID[s.ID] = s
	}

	assert.Equal(t, sessions.StateNeedsApproval, byID["s1"].State)
	assert.True(t, byID["s1"].CanFocus)
	assert.True(t, byID["s2"].CanResume)
	assert.False(t, byID["s3"].CanFocus, "its process is not known yet")

	empty := sessions.NewService(sessions.Config{Store: sessions.NewStore(testutil.DB(t)), Switch: &toggle{}})

	got, err = empty.List(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, got.Sessions, "never nil, so the window gets []")
	assert.False(t, got.Following)
}

func TestFocus(t *testing.T) {
	t.Parallel()

	ps := &testutil.Runner{Stdout: "ttys004 \n"}
	focus := &fakeFocuser{}
	svc := newService(t, ps, focus)

	require.NoError(t, svc.Focus(t.Context(), "s1"))
	assert.Equal(t, []string{"iterm2 /dev/ttys004 4100"}, focus.asked,
		"its tty, and its process, whose environment Warp's driver reads")
	assert.Equal(t, [][]string{{"/bin/ps", "-o", "tty=", "-p", "4100"}}, ps.Calls())

	err := svc.Focus(t.Context(), "s2")
	require.ErrorIs(t, err, sessions.ErrEnded)

	err = svc.Focus(t.Context(), "s3")
	require.ErrorIs(t, err, sessions.ErrNoTerminal)
	assert.Contains(t, uierr.Message(err), "isn't known yet")

	err = svc.Focus(t.Context(), "missing")
	require.ErrorIs(t, err, sessions.ErrNotFound)
}

// paneTab is where the Pane sessions' launches said their tabs are.
const paneTab = "6d74cb82-0fcc-4963-ad1a-8a7442564ed5/2da09cb1-5ae2-4e5e-8c26-d1baaa94c5c2"

// inPane returns a fresh ledger holding sessions launched in Pane, with the ref their launch
// recorded: a running one whose process is 4100, one just launched whose process isn't known
// yet, and one that ended; and, without a ref, one launched in Pane whose tab Pane never
// confirmed, and one the user resumed themselves, whose record says Pane.
func inPane(t *testing.T) *sessions.Store {
	t.Helper()

	store := sessions.NewStore(testutil.DB(t))

	for _, c := range []struct {
		id, ref string
	}{
		{"running", paneTab}, {"launched", paneTab}, {"ended", paneTab}, {"unconfirmed", ""}, {"revived", ""},
	} {
		r := record(c.id, 12)
		r.Terminal, r.TerminalRef = "pane", c.ref
		require.NoError(t, store.Insert(t.Context(), r))
	}

	_, err := store.Apply(t.Context(), launched().Add(time.Minute), []sessions.Observation{
		{ID: "running", State: sessions.StateWorking, PID: 4100},
		{ID: "ended", State: sessions.StateWorking, PID: 4300},
		{ID: "revived", State: sessions.StateWorking, PID: 4200},
	})
	require.NoError(t, err)

	_, err = store.Apply(t.Context(), launched().Add(2*time.Minute), []sessions.Observation{
		{ID: "ended", State: sessions.StateEnded},
	})
	require.NoError(t, err)

	return store
}

func TestAPaneSessionsKeptTabCanBeShownBeforeItsProcessIsKnownAndAfterItEnds(t *testing.T) {
	t.Parallel()

	store := inPane(t)
	svc := sessions.NewService(sessions.Config{
		Store: store, Switch: &toggle{on: true}, Clock: testutil.NewClock(launched().Add(time.Hour)),
	})

	got, err := svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, got.Sessions, 5)

	byID := map[string]sessions.Session{}
	for _, s := range got.Sessions {
		byID[s.ID] = s
	}

	assert.True(t, byID["running"].CanFocus)
	assert.True(t, byID["launched"].CanFocus, "its PID isn't known yet, but its launch said where its tab is")
	assert.True(t, byID["ended"].CanFocus, "Pane keeps its tab, with the agent's last screen")
	assert.True(t, byID["revived"].CanFocus, "running, its process known")
	assert.False(t, byID["unconfirmed"].CanFocus, "no ref, and no process known yet")

	ended, err := store.Get(t.Context(), "ended")
	require.NoError(t, err)

	ended.TerminalRef = ""
	assert.False(t, ended.Session("").CanFocus, "an ended session of any other terminal")

	ended.TerminalRef, ended.RunID = paneTab, 7
	assert.False(t, ended.Session("").CanFocus, "an agent's run in the background has no tab to show")

	ended.State, ended.PID = sessions.StateWorking, 4100
	assert.False(t, ended.Session("").CanFocus, "even while it runs")
}

func TestFocusShowsAPaneSessionByItsRefWhenItsProcessCantTell(t *testing.T) {
	t.Parallel()

	ps := &testutil.Runner{Stdout: "ttys004 \n"}
	focus := &fakeFocuser{}
	svc := sessions.NewService(sessions.Config{Store: inPane(t), Focuser: focus, PS: ps})

	require.NoError(t, svc.Focus(t.Context(), "launched"))
	require.NoError(t, svc.Focus(t.Context(), "ended"))
	assert.Equal(t, []string{"pane  0 " + paneTab, "pane  0 " + paneTab}, focus.asked,
		"by the ref alone, rather than refused for its PID or its end")
	assert.Empty(t, ps.Calls(), "no tty is looked for")

	focus.asked = nil

	require.NoError(t, svc.Focus(t.Context(), "running"))
	assert.Equal(t, []string{"pane /dev/ttys004 4100 " + paneTab}, focus.asked,
		"a running one's tty and process, which tell where it runs now, and its ref")

	err := svc.Focus(t.Context(), "unconfirmed")
	require.ErrorIs(t, err, sessions.ErrNoTerminal, "no ref, and no process known yet")
}

func TestFocusShowsAPaneSessionByItsRefWhenItsTTYCantBeRead(t *testing.T) {
	t.Parallel()

	ps := &testutil.Runner{Stdout: "??\n"}
	focus := &fakeFocuser{}
	svc := sessions.NewService(sessions.Config{Store: inPane(t), Focuser: focus, PS: ps})

	require.NoError(t, svc.Focus(t.Context(), "running"))
	assert.Equal(t, []string{"pane  0 " + paneTab}, focus.asked)

	err := svc.Focus(t.Context(), "revived")
	require.ErrorIs(t, err, sessions.ErrNoTerminal, "one the user resumed themselves has no ref to fall back on")
	assert.Contains(t, uierr.Message(err), "Couldn't find the session's terminal")
}

func TestFocusWithoutATerminal(t *testing.T) {
	t.Parallel()

	for name, ps := range map[string]*testutil.Runner{
		"no tty":       {Stdout: "??\n"},
		"no output":    {Stdout: ""},
		"ps failed":    {Err: assert.AnError},
		"odd output":   {Stdout: "two words\n"},
		"just a query": {Stdout: "?\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc := newService(t, ps, &fakeFocuser{})

			err := svc.Focus(t.Context(), "s1")
			require.ErrorIs(t, err, sessions.ErrNoTerminal)
			assert.Contains(t, uierr.Message(err), "Couldn't find the session's terminal")
		})
	}
}

func TestForget(t *testing.T) {
	t.Parallel()

	events := &testutil.Events{}
	svc := sessions.NewService(sessions.Config{
		Store: seeded(t), Home: "/srv", Switch: &toggle{on: true}, Events: events,
		Clock: testutil.NewClock(launched().Add(time.Hour)),
	})

	listed := func() []string {
		got, err := svc.List(t.Context())
		require.NoError(t, err)

		ids := make([]string, 0, len(got.Sessions))
		for _, s := range got.Sessions {
			ids = append(ids, s.ID)
		}

		return ids
	}

	require.NoError(t, svc.Forget(t.Context(), "s2"))
	assert.NotContains(t, listed(), "s2", "the ended session is forgotten")
	assert.Equal(t, []event.Event{event.SessionsUpdated{}}, events.All(), "the window is told")

	err := svc.Forget(t.Context(), "s1")
	require.ErrorIs(t, err, sessions.ErrLive)
	assert.Equal(t, "This session is still running. Remove it once it has ended.", uierr.Message(err))
	assert.Contains(t, listed(), "s1", "a running session is kept")
	assert.Equal(t, 1, events.Count(), "nothing changed, so the window isn't told")

	require.NoError(t, svc.Forget(t.Context(), "gone"), "a session already forgotten counts as done")
	assert.Equal(t, 2, events.Count(), "and the window is told, so a stale list reads again")

	quiet := &testutil.Events{}
	closed := sessions.NewService(sessions.Config{Store: sessions.NewStore(testutil.ClosedDB(t)), Events: quiet})

	err = closed.Forget(t.Context(), "s2")
	require.Error(t, err)
	require.NotErrorIs(t, err, sessions.ErrNotFound)
	assert.Contains(t, err.Error(), "forget the session")
	assert.Zero(t, quiet.Count(), "a forget that failed tells nothing")
}

func TestTTY(t *testing.T) {
	t.Parallel()

	got, err := sessions.TTY(t.Context(), &testutil.Runner{Stdout: "pts/3\n"}, 7)
	require.NoError(t, err)
	assert.Equal(t, "/dev/pts/3", got, "Linux names its terminals pts/<n>")

	got, err = sessions.TTY(t.Context(), &testutil.Runner{Stdout: "/dev/ttys001\n"}, 7)
	require.NoError(t, err)
	assert.Equal(t, "/dev/ttys001", got)
}

func TestListOffersNoResumeForAConversationStillRunning(t *testing.T) {
	t.Parallel()

	store := sessions.NewStore(testutil.DB(t))
	ended, carried := record("ended", 12), record("carried", 12)
	carried.AgentSessionID, carried.ResumedFrom = "ended", "ended"

	require.NoError(t, store.Insert(t.Context(), ended))
	_, err := store.Apply(t.Context(), launched(), []sessions.Observation{{ID: "ended", State: sessions.StateEnded}})
	require.NoError(t, err)
	require.NoError(t, store.Insert(t.Context(), carried))

	svc := sessions.NewService(sessions.Config{Store: store, Clock: testutil.NewClock(launched().Add(time.Hour))})

	got, err := svc.List(t.Context())
	require.NoError(t, err)

	for _, s := range got.Sessions {
		assert.False(t, s.CanResume, "%s: its conversation runs on in the session resumed from it", s.ID)
	}
}

func TestListNamesTheSessionThatCarriesAConversationOn(t *testing.T) {
	t.Parallel()

	store := sessions.NewStore(testutil.DB(t))
	at := launched()

	// A background run, taken over: its session ended, and its conversation carries on in
	// the terminal, resumed from it, then again in a newer session once that one ended.
	run := record("run", 12)
	run.RunID, run.Terminal = 7, ""
	first, newest, alone := record("first", 12), record("newest", 12), record("alone", 13)
	first.AgentSessionID, first.ResumedFrom, first.LaunchedAt = "run", "run", at.Add(time.Minute)
	newest.AgentSessionID, newest.ResumedFrom, newest.LaunchedAt = "run", "first", at.Add(2*time.Minute)
	unlinked := record("unlinked", 13)
	unlinked.AgentSessionID = ""

	for _, r := range []sessions.Record{run, first, newest, alone, unlinked} {
		require.NoError(t, store.Insert(t.Context(), r))
	}

	_, _, err := store.SetRunState(t.Context(), "run", sessions.RunUpdate{State: sessions.StateEnded}, at)
	require.NoError(t, err)
	_, err = store.Apply(t.Context(), at.Add(3*time.Minute), []sessions.Observation{
		{ID: "first", State: sessions.StateEnded},
		{ID: "newest", State: sessions.StateWorking, PID: 4100},
		{ID: "alone", State: sessions.StateEnded},
	})
	require.NoError(t, err)

	svc := sessions.NewService(sessions.Config{Store: store, Clock: testutil.NewClock(at.Add(time.Hour))})

	got, err := svc.List(t.Context())
	require.NoError(t, err)

	byID := map[string]sessions.Session{}
	for _, s := range got.Sessions {
		byID[s.ID] = s
	}

	assert.Equal(t, "newest", byID["run"].CarriedBy, "the run taken over names the session that carries it on")
	assert.Equal(t, "newest", byID["first"].CarriedBy)
	assert.False(t, byID["first"].CanResume)
	assert.Empty(t, byID["newest"].CarriedBy, "the session carrying it on names none")
	assert.True(t, byID["newest"].CanFocus, "and its terminal can be shown")
	assert.Empty(t, byID["alone"].CarriedBy, "a conversation nothing carries on names none")
	assert.True(t, byID["alone"].CanResume)
	assert.Empty(t, byID["unlinked"].CarriedBy, "nor one the agent never named")

	_, err = store.Apply(t.Context(), at.Add(4*time.Minute), []sessions.Observation{
		{ID: "newest", State: sessions.StateEnded},
	})
	require.NoError(t, err)

	got, err = svc.List(t.Context())
	require.NoError(t, err)

	for _, s := range got.Sessions {
		assert.Empty(t, s.CarriedBy, "%s: once the conversation ended everywhere, nothing carries it on", s.ID)
	}
}

// fakeRevealer records the paths it was asked to show.
type fakeRevealer struct {
	mu    sync.Mutex
	shown []string
	err   error
}

func (f *fakeRevealer) Reveal(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.shown = append(f.shown, path)

	return f.err
}

func TestShowFolder(t *testing.T) {
	t.Parallel()

	store := sessions.NewStore(testutil.DB(t))
	home := t.TempDir()

	here := record("s1", 12)
	here.Dir = t.TempDir()
	gone := record("s2", 12)
	gone.Dir = home + "/projects/.wt/pr-12"

	for _, r := range []sessions.Record{here, gone} {
		require.NoError(t, store.Insert(t.Context(), r))
	}

	reveal := &fakeRevealer{}
	svc := sessions.NewService(sessions.Config{Store: store, Reveal: reveal, Home: home})

	require.NoError(t, svc.ShowFolder(t.Context(), "s1"))
	assert.Equal(t, []string{here.Dir}, reveal.shown)

	err := svc.ShowFolder(t.Context(), "s2")
	require.ErrorIs(t, err, sessions.ErrNoFolder)
	assert.Equal(t, "~/projects/.wt/pr-12 isn't there anymore.", uierr.Message(err))

	require.ErrorIs(t, svc.ShowFolder(t.Context(), "missing"), sessions.ErrNotFound)

	reveal.err = assert.AnError
	require.ErrorIs(t, svc.ShowFolder(t.Context(), "s1"), assert.AnError)

	noFinder := sessions.NewService(sessions.Config{Store: store, Home: home})
	err = noFinder.ShowFolder(t.Context(), "s1")
	require.ErrorIs(t, err, sessions.ErrNoFinder)
	assert.Contains(t, uierr.Message(err), "can't open Finder here")
}

func TestFocusWhereNoTerminalCanBeShown(t *testing.T) {
	t.Parallel()

	ps := &testutil.Runner{Stdout: "ttys004 \n"}
	svc := sessions.NewService(sessions.Config{Store: seeded(t), PS: ps, Home: "/srv"})

	err := svc.Focus(t.Context(), "s1")
	require.ErrorIs(t, err, sessions.ErrNoTerminal)
	assert.Contains(t, uierr.Message(err), "isn't supported here")
	assert.Empty(t, ps.Calls(), "its terminal isn't even looked for")
}

func TestListSaysWhenItCantBeRead(t *testing.T) {
	t.Parallel()

	switchFails := sessions.NewService(sessions.Config{Store: seeded(t), Switch: &toggle{err: assert.AnError}})
	_, err := switchFails.List(t.Context())
	require.ErrorIs(t, err, assert.AnError, "whether sessions are followed can't be read")

	storeFails := sessions.NewService(sessions.Config{Store: sessions.NewStore(testutil.ClosedDB(t)), Switch: &toggle{on: true}})
	_, err = storeFails.List(t.Context())
	require.ErrorContains(t, err, "read the recent sessions")
}

func TestTheLedgerAsksNothingWhileSessionsAreNotFollowed(t *testing.T) {
	t.Parallel()

	follow := &toggle{}
	ledger := sessions.NewLedger(sessions.Config{Store: seeded(t), Switch: follow})

	live, err := ledger.ConversationLive(t.Context(), "s1")
	require.NoError(t, err)
	assert.False(t, live, "what the ledger knows may be stale")

	follow.set(true)

	live, err = ledger.ConversationLive(t.Context(), "s1")
	require.NoError(t, err)
	assert.True(t, live, "s1 carries on its conversation")

	live, err = ledger.ConversationLive(t.Context(), "s2")
	require.NoError(t, err)
	assert.False(t, live, "s2 ended")
}

func TestALedgerOnADatabaseItCannotUseSaysSo(t *testing.T) {
	t.Parallel()

	events := &testutil.Events{}
	ledger := sessions.NewLedger(sessions.Config{
		Store: sessions.NewStore(testutil.ClosedDB(t)), Switch: &toggle{on: true}, Events: events,
	})

	require.ErrorContains(t, ledger.Start(t.Context(), record("s1", 12)), "record the session")
	assert.Empty(t, events.All(), "a session not recorded is not told")

	_, err := ledger.AgentProcesses(t.Context())
	require.ErrorContains(t, err, "read the running sessions")

	_, err = ledger.Running(t.Context(), "/srv/wt/example-repo/pr-12")
	require.ErrorContains(t, err, "read the running sessions")

	_, err = ledger.Waiting(t.Context())
	require.ErrorContains(t, err, "read the running sessions")

	_, err = ledger.ConversationLive(t.Context(), "s1")
	require.ErrorContains(t, err, "read the running sessions")
}
