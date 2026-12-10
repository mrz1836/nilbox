package desktop_test

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/desktop"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/menubar"
	"github.com/mrz1836/nilbox/internal/sessions"
)

// endedAt is a Claude session on example-repo#number that ended at.
func endedAt(number int, at time.Time) sessions.Session {
	return sessions.Session{
		ID: "e" + strconv.Itoa(number), Agent: agent.Claude, ItemID: int64(number), Repo: "acme-org/example-repo",
		Kind: item.KindPR, Number: number, State: sessions.StateEnded, EndedAt: clock.Format(at), CanResume: true,
	}
}

func TestTheMenuOffersToResumeTheSessionsThatEndedTogether(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		time.Sleep(12 * time.Hour)

		r := newRig()
		now := time.Now()
		burst := []sessions.Session{endedAt(4, now.Add(-time.Minute)), endedAt(2, now.Add(-2*time.Minute))}
		fake := &fakeSessions{ended: burst}
		s := r.shell(func(c *desktop.Config) { c.Sessions = fake })

		s.Start(t.Context())
		s.Launched()
		synctest.Wait()

		draws := r.tray.drawn()
		require.Len(t, draws, 1)
		assert.Equal(t, menubar.EndedTogetherLine(burst, now), draws[0].EndedTogether)
		assert.Contains(t, draws[0].EndedTogether.Label, "2 sessions ended together at ")

		s.Emit(event.SessionsUpdated{})
		synctest.Wait()
		assert.Len(t, r.tray.drawn(), 1, "a sessions change that leaves the line as it was redraws nothing")

		fake.setEnded()
		s.Emit(event.SessionsUpdated{})
		synctest.Wait()

		draws = r.tray.drawn()
		require.Len(t, draws, 2, "resumed or dismissed, the line goes")
		assert.Zero(t, draws[1].EndedTogether)

		fake.setEnded(burst[0], burst[1], endedAt(3, now.Add(-3*time.Minute)))
		s.Emit(event.SessionsUpdated{})
		synctest.Wait()

		draws = r.tray.drawn()
		require.Len(t, draws, 3, "and comes back with a burst")
		assert.Contains(t, draws[2].EndedTogether.Label, "3 sessions ended together at ")

		require.NoError(t, s.Stop())
	})
}

func TestTheLineIsDrawnAgainOnceTheFirstSessionOfItIsADayOld(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		now := time.Now()
		fake := &fakeSessions{ended: []sessions.Session{endedAt(4, now), endedAt(2, now.Add(-time.Minute))}}
		s := r.shell(func(c *desktop.Config) { c.Sessions = fake })

		s.Start(t.Context())
		s.Launched()
		synctest.Wait()
		require.Len(t, r.tray.drawn(), 1)

		// The sessions service reads the ledger against the clock: the first is a day old then.
		fake.setEnded()

		time.Sleep(sessions.ReviveWindow - time.Minute)
		synctest.Wait()
		assert.Len(t, r.tray.drawn(), 1, "not before the first to end is a day old")

		time.Sleep(time.Second)
		synctest.Wait()

		draws := r.tray.drawn()
		require.Len(t, draws, 2, "a second after, the menu is drawn again")
		assert.Zero(t, draws[1].EndedTogether)

		require.NoError(t, s.Stop())
	})
}

func TestTheLinesClickOpensTheWindowOnTheDialogAndResumesNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		fake := &fakeSessions{ended: []sessions.Session{endedAt(4, time.Now()), endedAt(2, time.Now())}}
		s := r.shell(func(c *desktop.Config) { c.Sessions = fake })

		s.Start(t.Context())
		s.ResumeEndedTogether()
		synctest.Wait()

		assert.Equal(t, 1, r.window.shown(), "the window comes forward")
		assert.Equal(t, []event.WindowEvent{event.EndedTogetherRequested{}}, r.page.events(),
			"on the dialog, which alone resumes them on the user's click")
		assert.Empty(t, fake.asked(), "and no terminal is brought forward")

		require.NoError(t, s.Stop())

		s.ResumeEndedTogether()
		assert.Equal(t, 1, r.window.shown(), "nothing once the shell stops")
		assert.Len(t, r.page.events(), 1)
	})
}

func TestTheMenuShowsTheRestWhenTheSessionsThatEndedTogetherCannotBeRead(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		fake := &fakeSessions{waiting: []sessions.Session{approval()}, endedErr: assert.AnError}
		s := r.shell(func(c *desktop.Config) { c.Sessions = fake })

		s.Start(t.Context())
		s.Launched()
		synctest.Wait()

		draws := r.tray.drawn()
		require.Len(t, draws, 1)
		assert.Zero(t, draws[0].EndedTogether)
		assert.Len(t, draws[0].Waiting, 1)
		assert.Contains(t, r.logs.String(), "could not read the sessions that ended together for the menu bar")

		require.NoError(t, s.Stop())
	})
}
