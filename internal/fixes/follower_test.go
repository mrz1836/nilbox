package fixes

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
)

// run runs the rig's Follower until the test ends or quits it (rig.quit), in the test's
// synctest bubble, and returns once its first round is done. A test writes nothing while
// the Follower may: SQLite waits out the other's lock on the bubble's clock, which synctest
// counts as durably blocked (see the sessions watcher's tests).
func (r *rig) run(t *testing.T) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		r.follower.Run(ctx)
	}()

	r.quit = func() {
		cancel()
		<-done
	}
	t.Cleanup(r.quit)

	synctest.Wait()
}

// restart runs a new Follower over the rig's passes, as the app starting again does, once
// the test quit the one it ran (rig.quit), as the app quitting does.
func (r *rig) restart(t *testing.T) {
	t.Helper()

	r.follower = NewFollower(r.svc)
	r.run(t)
}

// record records the test's pass, started now, and waits for the Follower's round.
func (r *rig) record(t *testing.T, s Started) {
	t.Helper()

	require.NoError(t, Record(t.Context(), r.svc, s))
	synctest.Wait()
}

func TestAPassFollowsTheListItsAgentShows(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, started(time.Now()))

		p := r.pass(t, testSession)
		assert.False(t, p.Listed, "nothing shown yet")
		assert.Equal(t, []fixlist.Item{}, p.Items, "the window gets [] rather than null")
		assert.True(t, p.Open)
		assert.Zero(t, r.sessions.readCount(), "a message that shows no list is never read")

		found := listMessage("- [ ] Nil map write", "- [ ] No test", "- [ ] Rename it — for the author: callers")
		r.sessions.set(testSession, Session{Working: true, LastMessage: found}, found)
		r.follower.Wake()
		synctest.Wait()

		p = r.pass(t, testSession)
		assert.True(t, p.Listed)
		assert.Equal(t, []int{0, 3, 1}, []int{p.Fixed, p.Total, p.ForAuthor})
		assert.Equal(t, 1, r.sessions.readCount())
		assert.Equal(t, "- [ ] Nil map write\n- [ ] No test\n- [ ] Rename it — for the author: callers\n", p.Text,
			"the list without its marker")
		assert.True(t, p.CanTell, "a teammate's pass with something to fix can tell the author")

		// A session that works shows the same start: read again once a minute, for a tick
		// past it, and only then.
		r.follower.Wake()
		synctest.Wait()
		assert.Equal(t, 1, r.sessions.readCount(), "the same start isn't read again at once")

		ticked := listMessage("- [x] Nil map write (1a2b3c4)", "- [ ] No test", "- [ ] Rename it — for the author: callers")
		r.sessions.set(testSession, Session{Working: true, LastMessage: found}, ticked)
		time.Sleep(ReadEvery)
		synctest.Wait()

		p = r.pass(t, testSession)
		assert.Equal(t, 2, r.sessions.readCount())
		assert.Equal(t, 1, p.Fixed, "the tick past the start is read")
		assert.Equal(t, "1a2b3c4", p.Items[0].Commit)

		// Stopped, it is read once more; idle, never again until it changes.
		done := listMessage("- [x] Nil map write (1a2b3c4)", "- [x] No test (5e6f7a8)",
			"- [ ] Rename it — for the author: callers") + "\nFixed two, left one."
		r.sessions.set(testSession, Session{LastMessage: found}, done)
		r.follower.Wake()
		synctest.Wait()

		assert.Equal(t, 2, r.pass(t, testSession).Fixed, "the session stopped working, so its list is read")

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, 3, r.sessions.readCount(), "an idle session isn't read again")

		events := r.events.Count()
		assert.GreaterOrEqual(t, events, 4, "each change told the window: the start, and each list")
	})
}

func TestAListUnderWordsIsReadOnceTheSessionStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		found := listMessage("- [ ] One", "- [ ] Two")
		r.sessions.set(testSession, Session{Working: true, LastMessage: found}, found)
		r.run(t)
		r.record(t, started(time.Now()))
		require.Equal(t, 2, r.pass(t, testSession).Total)

		final := "All done, and pushed.\n\n" + listMessage("- [x] One (1a2b3c4)", "- [x] Two (5e6f7a8)")
		r.sessions.set(testSession, Session{Working: true, LastMessage: final}, final)
		time.Sleep(ReadEvery)
		synctest.Wait()
		assert.Zero(t, r.pass(t, testSession).Fixed, "while the agent works, a message that doesn't start with a list isn't read")

		r.sessions.set(testSession, Session{LastMessage: final}, final)
		r.follower.Wake()
		synctest.Wait()
		assert.Equal(t, 2, r.pass(t, testSession).Fixed, "once it stops, its last message is read whatever it starts with")

		// The app closes, and the agent, resumed meanwhile, fixes one more and stops.
		r.quit()

		more := "Pushed one more.\n\n" + listMessage("- [x] One (1a2b3c4)", "- [x] Two (5e6f7a8)", "- [x] Three (9b0c1d2)")
		r.sessions.set(testSession, Session{LastMessage: more}, more)
		r.restart(t)
		assert.Equal(t, 3, r.pass(t, testSession).Fixed, "the first look after a restart reads it whatever it starts with")
	})
}

func TestAPassSkipsAMessageReadInPart(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)

		found := listMessage("- [ ] One")
		r.sessions.set(testSession, Session{Working: true, LastMessage: found}, found)
		r.sessions.partial = true
		r.run(t)
		r.record(t, started(time.Now()))

		assert.False(t, r.pass(t, testSession).Listed, "a message read in part is left for the next look")

		r.sessions.mu.Lock()
		r.sessions.partial = false
		r.sessions.mu.Unlock()

		time.Sleep(ReadEvery)
		synctest.Wait()

		assert.True(t, r.pass(t, testSession).Listed, "read once it can be read whole")
	})
}

func TestAPassFollowsTheSessionThatResumesIt(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		found := listMessage("- [ ] One", "- [ ] Two")
		r.sessions.set(testSession, Session{LastMessage: found}, found)
		r.run(t)
		r.record(t, started(time.Now()))

		r.sessions.set(testSession, Session{Ended: true, LastMessage: found}, found)
		r.follower.Wake()
		synctest.Wait()

		p := r.pass(t, testSession)
		assert.NotEmpty(t, p.EndedAt, "its session ended")
		assert.True(t, p.Open, "followed a while yet, for a resume")

		resumed := listMessage("- [x] One (1a2b3c4)", "- [ ] Two")
		r.sessions.set("s2", Session{Working: true, LastMessage: resumed}, resumed)
		r.sessions.resume(testSession, "s2")
		r.follower.Wake()
		synctest.Wait()

		p = r.pass(t, testSession)
		assert.Equal(t, "s2", p.FollowID, "followed through the session that resumed it")
		assert.Empty(t, p.EndedAt, "which runs")
		assert.Equal(t, 1, p.Fixed)
	})
}

func TestAPassClosesADayAfterItsSessionEnded(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.sessions.set(testSession, Session{Ended: true}, "")
		r.run(t)
		r.record(t, started(time.Now()))

		assert.True(t, r.pass(t, testSession).Open)

		time.Sleep(CloseAfter + time.Second)
		synctest.Wait()

		assert.False(t, r.pass(t, testSession).Open, "no session resumed it in a day")
	})
}

func TestAPassWhoseSessionIsForgottenCloses(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.record(t, started(time.Now()))

		assert.False(t, r.pass(t, testSession).Open, "the ledger doesn't hold its session")
	})
}

func TestAPassKnowsOnceItsFixesArePushed(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		found := listMessage("- [x] One (1a2b3c4)")
		r.sessions.set(testSession, Session{Working: true, LastMessage: found}, found)
		r.git.setHead(launchHead)
		r.pulls.set(launchHead)
		r.run(t)
		r.record(t, started(time.Now()))

		assert.False(t, r.pass(t, testSession).Pushed, "nothing committed")

		r.git.setHead(fixedHead)
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.False(t, r.pass(t, testSession).Pushed, "committed, but the pull request is still at the launch's head")

		r.pulls.set(fixedHead)
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.True(t, r.pass(t, testSession).Pushed, "the inbox read the head the agent pushed")

		r.git.mu.Lock()
		r.git.ancestors[[2]string{fixedHead, "3333333333333333333333333333333333333333"}] = true
		r.git.mu.Unlock()
		r.pulls.set("3333333333333333333333333333333333333333")
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.True(t, r.pass(t, testSession).Pushed, "someone pushed on top of it")

		r.git.mu.Lock()
		r.git.missing["4444444444444444444444444444444444444444"] = true
		r.git.mu.Unlock()
		r.pulls.set("4444444444444444444444444444444444444444")
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.True(t, r.pass(t, testSession).Pushed, "a head pushed since, which the clone hasn't fetched, leaves what was known")

		r.git.setHead("")
		r.pulls.set(launchHead)
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.True(t, r.pass(t, testSession).Pushed, "a worktree gone leaves what was known")
	})
}
