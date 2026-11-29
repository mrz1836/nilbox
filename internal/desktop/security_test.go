package desktop_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/desktop"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/menubar"
)

var errFakeSecurity = errors.New("fake: the Security tab cannot be read")

// fakeSecurity serves the Security tab's cards as the test sets them.
type fakeSecurity struct {
	mu    sync.Mutex
	st    menubar.SecurityState
	err   error
	reads int
}

func (f *fakeSecurity) State(context.Context) (menubar.SecurityState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reads++

	return f.st, f.err
}

func (f *fakeSecurity) set(st menubar.SecurityState, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.st, f.err = st, err
}

func (f *fakeSecurity) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.reads
}

// oneCard is the Security tab, on, with one critical card asking on example-repo.
func oneCard() menubar.SecurityState {
	return menubar.SecurityState{On: true, Cards: []menubar.SecurityCard{{
		Key: "dependabot:GHSA-aaaa-aaaa-aaaa", Severity: "critical", Name: "golang.org/x/net",
		Title: "A flaw in golang.org/x/net", Repos: []string{"acme-org/example-repo"},
	}}}
}

// lastSecurity returns the Security group of the latest drawing.
func lastSecurity(t *testing.T, r *rig) menubar.Security {
	t.Helper()

	draws := r.tray.drawn()
	require.NotEmpty(t, draws)

	return draws[len(draws)-1].Security
}

func TestTheMenuBarDrawsTheSecurityGroup(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		r.inbox.set(snoozedFor(time.Hour), nil)

		sec := &fakeSecurity{st: oneCard()}
		s := r.shell(func(c *desktop.Config) { c.Security = sec })

		s.Start(t.Context())
		synctest.Wait()
		s.Launched()
		synctest.Wait()

		group := lastSecurity(t, r)
		require.True(t, group.Shown)
		require.Len(t, group.Rows, 1)
		assert.Equal(t, "Critical · golang.org/x/net · example-repo", group.Rows[0].Label)
		assert.Equal(t, []string{"1"}, labels(r), "the count stays the inbox's: nothing of the tab is added")

		draws := len(r.tray.drawn())

		s.Emit(event.SecurityUpdated{Open: 1, Cards: 1, Badge: 1})
		synctest.Wait()
		assert.Len(t, r.tray.drawn(), draws, "a change the group doesn't show redraws nothing")
		assert.Contains(t, r.page.events(), event.WindowEvent(event.SecurityUpdated{Open: 1, Cards: 1, Badge: 1}),
			"the window hears it too")

		sec.set(menubar.SecurityState{}, nil)
		s.Emit(event.SecurityUpdated{})
		synctest.Wait()

		assert.False(t, lastSecurity(t, r).Shown, "the switch turned off, or every card handled: the group goes")
		assert.Equal(t, []string{"1"}, labels(r)[len(labels(r))-1:])

		require.NoError(t, s.Stop())
	})
}

func TestTheSecurityGroupKeepsItsLastCardsWhenTheyCantBeRead(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		sec := &fakeSecurity{st: oneCard()}
		s := r.shell(func(c *desktop.Config) { c.Security = sec })

		s.Start(t.Context())
		synctest.Wait()
		s.Launched()
		synctest.Wait()

		assert.Equal(t, 1, sec.readCount(), "read once at the start")
		require.True(t, lastSecurity(t, r).Shown)

		sec.set(menubar.SecurityState{}, errFakeSecurity)
		s.Emit(event.SecurityUpdated{})
		synctest.Wait()

		assert.Equal(t, 2, sec.readCount())
		assert.True(t, lastSecurity(t, r).Shown, "cards that can't be read keep the last read")
		assert.Contains(t, r.logs.String(), "could not read the Security tab for the menu bar")

		windows, sent := r.window.shown(), len(r.page.events())
		row := lastSecurity(t, r).Rows[0]
		s.SecurityOpen(row)
		assert.Equal(t, windows+1, r.window.shown(), "a row brings the window forward")
		assert.Equal(t, []event.WindowEvent{event.RevealItem{Security: row.Key}}, r.page.events()[sent:],
			"with the Security tab open at its card")

		s.SecurityOpen(menubar.SecurityRow{})
		assert.Equal(t, windows+2, r.window.shown())
		assert.Len(t, r.page.events(), sent+1, "a row that names no card only brings the window forward")

		require.NoError(t, s.Stop())
	})
}

func TestTheSecurityGroupFollowsTheInboxTheSessionsAndAutopilotWhileOn(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		sec := &fakeSecurity{st: oneCard()}
		s := r.shell(func(c *desktop.Config) { c.Security = sec })

		s.Start(t.Context())
		synctest.Wait()
		s.Launched()
		synctest.Wait()
		require.Equal(t, 1, sec.readCount())

		sec.set(menubar.SecurityState{On: true}, nil)

		for _, e := range []event.Event{event.InboxUpdated{}, event.SessionsUpdated{}, event.AutopilotUpdated{}} {
			reads := sec.readCount()

			s.Emit(e)
			synctest.Wait()
			assert.Equal(t, reads+1, sec.readCount(), "%s: the rows read what changed, so the cards are read again", e.Name())
		}

		assert.False(t, lastSecurity(t, r).Shown, "every card handled now: the group goes")

		sec.set(menubar.SecurityState{}, nil)
		s.Emit(event.SecurityUpdated{})
		synctest.Wait()

		reads := sec.readCount()

		s.Emit(event.InboxUpdated{})
		s.Emit(event.SessionsUpdated{})
		synctest.Wait()
		assert.Equal(t, reads, sec.readCount(), "off: the inbox and the sessions read nothing of the tab")

		require.NoError(t, s.Stop())
	})
}
