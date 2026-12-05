package fixes

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// commentURL is the address the fake GitHub gives the comment a telling posts.
const commentURL = "https://github.com/acme-org/example-repo/pull/7#issuecomment-9"

// fakeGitHub records each telling, and answers it as GitHub making all of it would, unless
// answer says otherwise.
type fakeGitHub struct {
	mu       sync.Mutex
	tellings []Telling
	answer   func(Telling) (Told, error)
}

// Tell records t and answers it.
func (f *fakeGitHub) Tell(_ context.Context, item int64, t Telling) (Told, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if item != testItem {
		return Told{}, fmt.Errorf("%w: item %d", errFake, item)
	}

	f.tellings = append(f.tellings, t)

	if f.answer != nil {
		return f.answer(t)
	}

	return made(t), nil
}

// made is what GitHub making all of t reports.
func made(t Telling) Told {
	var told Told

	if t.Comment {
		told.CommentID, told.CommentURL, told.CommentedAt = 9, commentURL, time.Now()
	}

	if t.Section != "" {
		told.Section = SectionWritten
	}

	return told
}

// all returns the tellings so far.
func (f *fakeGitHub) all() []Telling {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]Telling(nil), f.tellings...)
}

// answerWith has the fake answer each telling with answer.
func (f *fakeGitHub) answerWith(answer func(Telling) (Told, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.answer = answer
}

// tellRig is a rig whose passes tell through a fake GitHub, with the test's pull request
// read at launchHead and its folder checked out there.
func tellRig(t *testing.T) (*rig, *fakeGitHub) {
	t.Helper()

	r := newRig(t)
	gh := &fakeGitHub{}
	r.svc.github = gh

	r.pulls.set(launchHead)
	r.git.setHead(launchHead)

	return r, gh
}

// toldAtLaunch is the test's pass, whose user asked at launch to tell the author.
func toldAtLaunch() Started {
	s := started(time.Now())
	s.Tell = true

	return s
}

// foundList is the list the tests' agent shows first, and fixedList the same with both
// fixes committed.
func foundList() []string {
	return []string{"- [ ] Nil map write", "- [ ] No test", "- [ ] Rename it — for the author: callers"}
}

func fixedList() []string {
	return []string{"- [x] Nil map write (1a2b3c4)", "- [x] No test (5e6f7a8)", "- [ ] Rename it — for the author: callers"}
}

// say has the test's session say lines as a list, working or not, and wakes the Follower.
func (r *rig) say(t *testing.T, working bool, lines []string) {
	t.Helper()

	msg := listMessage(lines...)
	r.sessions.set(testSession, Session{Working: working, LastMessage: msg}, msg)
	r.follower.Wake()
	synctest.Wait()
}

// section is the section the app writes for lines, ticked or not.
func section(lines []string, ticks bool) string {
	return fixlist.RenderSection(fixlist.Parse(listMessage(lines...)), ticks)
}

func TestAPassToldAtLaunchSaysSoThenKeepsItsChecklist(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1, "the author hears as the review starts, before anything is found")
		assert.Equal(t, Telling{Comment: true}, gh.all()[0], "the comment alone: the description waits for a list")

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL}, p.Notice)
		assert.False(t, p.CanTell, "told: there is nothing to click")

		r.say(t, true, foundList())
		require.Len(t, gh.all(), 2, "the checklist once the agent works on its list")
		assert.Equal(t, Telling{Section: section(foundList(), false), Append: true}, gh.all()[1],
			"no second comment, and nothing ticked")
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, InBody: true}, r.pass(t, testSession).Notice)

		// The agent fixes both, still working: the ticks stay on this Mac.
		r.git.setHead(fixedHead)
		r.say(t, true, fixedList())
		time.Sleep(ReadEvery)
		synctest.Wait()
		assert.Equal(t, 2, r.pass(t, testSession).Fixed)
		assert.Len(t, gh.all(), 2, "nothing is ticked on GitHub before the push")

		// It pushes, and the inbox reads the pull request again: still working, so nothing yet.
		r.pulls.set(fixedHead)
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.True(t, r.pass(t, testSession).Pushed)
		assert.Len(t, gh.all(), 2, "not while the agent still works")

		// It stops: the section is written again, its fixes ticked.
		r.say(t, false, fixedList())
		require.Len(t, gh.all(), 3)
		assert.Equal(t, Telling{Section: section(fixedList(), true)}, gh.all()[2],
			"a description without the section now means the author removed it")

		// Nothing changed since: nothing more is written.
		r.follower.Wake()
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, gh.all(), 3)
	})
}

func TestAChecklistTheAppSawOnlyOnceTheFixesWerePushedIsWrittenTicked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true, LastMessage: "Reading the diff."}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Equal(t, []Telling{{Comment: true}}, gh.all())

		// The agent lists, fixes, pushes, and stops between two of the app's looks: the app
		// first sees its list, the final one, once it stopped.
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)
		r.say(t, false, fixedList())
		require.Len(t, gh.all(), 2, "the checklist all the same, since the fixes are on GitHub")
		assert.Equal(t, Telling{Section: section(fixedList(), true), Append: true}, gh.all()[1], "ticked at once")
	})
}

func TestAListIsReadInFullOnceTheAppStartsAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 2, "the comment, then the checklist")

		// The app quits. While it is closed, the agent ticks both fixes past the start of its
		// message, the part the sessions' watcher keeps, pushes, and stops.
		r.quit()
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)

		found := listMessage(foundList()...)
		r.sessions.set(testSession, Session{LastMessage: found}, listMessage(fixedList()...))
		time.Sleep(time.Hour)

		// The app starts again: its first look reads the list in full, and the description
		// catches up.
		reads := r.sessions.readCount()
		r.restart(t)

		p := r.pass(t, testSession)
		assert.Equal(t, 2, p.Fixed, "the ticks past the start are read")
		assert.True(t, p.Pushed)
		assert.Equal(t, reads+1, r.sessions.readCount())
		require.Len(t, gh.all(), 3)
		assert.Equal(t, Telling{Section: section(fixedList(), true)}, gh.all()[2],
			"ticked, since the fixes are on GitHub")

		// Idle, it isn't read again until it changes.
		r.follower.Wake()
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, reads+1, r.sessions.readCount())
		assert.Len(t, gh.all(), 3)
	})
}

func TestAListTheAgentStoppedAtWithoutPushingWaitsForAClick(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true, LastMessage: "Reading the diff."}, "")
		r.run(t)
		r.record(t, toldAtLaunch())

		r.say(t, false, foundList()) // listed, then stopped to ask something, nothing pushed
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, []Telling{{Comment: true}}, gh.all(), "no checklist of fixes nobody made")
		assert.True(t, r.pass(t, testSession).CanTell, "a click may write it")
	})
}

func TestNothingToFixWritesNoChecklist(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		list []string
	}{
		{name: "nothing to fix"},
		{name: "only what the author decides", list: []string{"- [ ] Rename it — for the author: callers"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				r, gh := tellRig(t)
				r.sessions.set(testSession, Session{Working: true}, "")
				r.run(t)
				r.record(t, toldAtLaunch())
				r.say(t, true, tt.list)
				r.say(t, false, tt.list)
				time.Sleep(time.Hour)
				synctest.Wait()

				assert.Equal(t, []Telling{{Comment: true}}, gh.all(),
					"the comment, which says only that the review is under way, and no checklist: the user's own "+
						"review says the rest")
				assert.False(t, r.pass(t, testSession).CanTell)
			})
		})
	}
}

func TestAPassWithNoFixStartedReplyStillKeepsItsChecklist(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		gh.answerWith(func(t Telling) (Told, error) {
			told := made(t)
			if t.Comment {
				told = Told{NoReply: true, Section: told.Section}
			}

			return told, nil
		})
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1)

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{}, p.Notice, "no comment was posted")
		assert.False(t, p.CanTell, "the comment is settled: there is none to post")

		r.follower.Wake()
		synctest.Wait()
		assert.Len(t, gh.all(), 1, "a comment with no reply isn't asked for again")

		r.say(t, true, foundList())
		require.Len(t, gh.all(), 2)
		assert.Equal(t, Telling{Section: section(foundList(), false), Append: true}, gh.all()[1], "the checklist alone")
		assert.Equal(t, Notice{State: NoticeTold, InBody: true}, r.pass(t, testSession).Notice)
	})
}

func TestASectionIsWrittenAtMostOnceAMinute(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 2, "the comment, then the checklist")

		// A quick agent: fixed, pushed, and stopped within the minute.
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)
		r.say(t, false, fixedList())
		assert.Len(t, gh.all(), 2, "the section was written moments ago")

		time.Sleep(WriteEvery)
		synctest.Wait()
		require.Len(t, gh.all(), 3, "a minute after the last write, on its own")
		assert.Equal(t, section(fixedList(), true), gh.all()[2].Section)
	})
}

func TestAPassThatMayOnlyAskWaitsForAClick(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, started(time.Now()))
		r.say(t, true, foundList())
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Empty(t, gh.all(), "the user didn't ask at launch")

		p := r.pass(t, testSession)
		assert.Equal(t, TellAsk, p.Tell)
		assert.True(t, p.CanTell)

		p, err := r.svc.TellAuthor(t.Context(), testSession)
		require.NoError(t, err)
		synctest.Wait()
		require.Len(t, gh.all(), 1)
		assert.Equal(t, Telling{Comment: true, Section: section(foundList(), false), Append: true}, gh.all()[0],
			"the comment and the checklist at once")
		assert.Equal(t, NoticeTold, p.Notice.State)
		assert.False(t, p.CanTell)

		_, err = r.svc.TellAuthor(t.Context(), testSession)
		require.ErrorIs(t, err, ErrNotTellable, "told already")
		assert.Equal(t, "This fix pass can't tell the author now.", uierr.Message(err))

		// Once told, the section follows the fixes on its own.
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)
		time.Sleep(WriteEvery)
		r.say(t, false, fixedList())
		require.Len(t, gh.all(), 2)
		assert.Equal(t, section(fixedList(), true), gh.all()[1].Section)
	})
}

func TestAClickBeforeTheListSaysTheReviewIsUnderWay(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true, LastMessage: "Reading the diff."}, "")
		r.run(t)
		r.record(t, started(time.Now()))
		assert.True(t, r.pass(t, testSession).CanTell, "a click may say the review is under way before anything is found")

		_, err := r.svc.TellAuthor(t.Context(), testSession)
		require.NoError(t, err)
		synctest.Wait()
		assert.Equal(t, []Telling{{Comment: true}}, gh.all(), "the comment alone")
		assert.False(t, r.pass(t, testSession).CanTell)

		r.say(t, true, foundList())
		require.Len(t, gh.all(), 2, "asked once, the checklist follows on its own")
		assert.Equal(t, Telling{Section: section(foundList(), false), Append: true}, gh.all()[1])
	})
}

func TestAPassTellsNoOneItMayNot(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		start func(Started) Started
	}{
		{name: "a launch that only plans", start: func(s Started) Started { s.Writes = false; return s }},
		{name: "a bot's pull request", start: func(s Started) Started { s.Bot = true; return s }},
		{name: "the user's own", start: func(s Started) Started { s.Own = true; return s }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				r, gh := tellRig(t)
				r.sessions.set(testSession, Session{Working: true}, "")
				r.run(t)
				r.record(t, tt.start(toldAtLaunch()))
				r.say(t, true, foundList())

				assert.Empty(t, gh.all())
				assert.False(t, r.pass(t, testSession).CanTell)

				_, err := r.svc.TellAuthor(t.Context(), testSession)
				require.ErrorIs(t, err, ErrNotTellable)
			})
		})
	}
}

func TestTheCommentWaitsNotForAnEndedSession(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Ended: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())

		assert.Empty(t, gh.all(), "a review that is over is no news")
		assert.True(t, r.pass(t, testSession).CanTell, "a click may still tell")
	})
}

func TestTellingStopsOnceTheAuthorRemovedTheSection(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 2)

		gh.answerWith(func(Telling) (Told, error) { return Told{Section: SectionRemoved}, nil })
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)
		time.Sleep(WriteEvery)
		r.say(t, false, fixedList())
		require.Len(t, gh.all(), 3, "the rewrite found no section")

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{State: NoticeStopped, CommentURL: commentURL}, p.Notice)
		assert.False(t, p.CanTell, "the author's description is theirs again")

		r.sessions.set(testSession, Session{Working: true, LastMessage: "Working on more."}, "")
		r.follower.Wake()
		synctest.Wait()
		r.say(t, false, append([]string{"- [x] One more (9a8b7c6)"}, fixedList()...))
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, gh.all(), 3, "nothing more is written")
	})
}

func TestAFailedTellingIsTriedAgainAMinuteLater(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		unreachable := func(Telling) (Told, error) { return Told{}, uierr.New("Could not reach GitHub.", errFake) }
		gh.answerWith(unreachable)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1)

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{Problem: "Could not reach GitHub."}, p.Notice)
		assert.True(t, p.CanTell, "a click may try again at once")

		gh.answerWith(nil)
		time.Sleep(RetryAfter)
		synctest.Wait()
		require.Len(t, gh.all(), 2, "the comment, tried again on its own")
		assert.Equal(t, Telling{Comment: true}, gh.all()[1])
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL}, r.pass(t, testSession).Notice,
			"the problem is gone")

		// The checklist's first write fails too, then the session stops: tried again all the same.
		gh.answerWith(unreachable)
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 3)

		gh.answerWith(nil)
		r.sessions.set(testSession, Session{LastMessage: listMessage(foundList()...)}, listMessage(foundList()...))
		time.Sleep(RetryAfter)
		synctest.Wait()
		require.Len(t, gh.all(), 4, "tried again on its own, the session working or not")
		assert.Equal(t, Telling{Section: section(foundList(), false), Append: true}, gh.all()[3],
			"the section alone: the comment is posted")
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, InBody: true}, r.pass(t, testSession).Notice)
	})
}

func TestATellingThatKeepsFailingBacksOff(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		down := func(Telling) (Told, error) { return Told{}, uierr.New("GitHub is down.", errFake) }
		gh.answerWith(down)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1, "the comment, as the pass starts")

		// Each failure in a row doubles the wait, up to RetryAtMost.
		tries := 1

		for _, wait := range []time.Duration{
			RetryAfter, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, RetryAtMost, RetryAtMost,
		} {
			time.Sleep(wait - time.Second)
			synctest.Wait()
			require.Len(t, gh.all(), tries, "not tried again before %s", wait)

			time.Sleep(time.Second)
			synctest.Wait()

			tries++
			require.Len(t, gh.all(), tries, "tried again %s on", wait)
		}

		// A try that succeeds clears the count, so the next failure waits RetryAfter again.
		gh.answerWith(nil)
		time.Sleep(RetryAtMost)
		synctest.Wait()

		tries++
		require.Len(t, gh.all(), tries, "the comment is posted")

		gh.answerWith(down)
		r.say(t, true, foundList())

		tries++
		require.Len(t, gh.all(), tries, "the checklist's first write fails")

		gh.answerWith(nil)
		time.Sleep(RetryAfter)
		synctest.Wait()
		require.Len(t, gh.all(), tries+1, "tried again a minute on, as a first failure")
		assert.True(t, r.pass(t, testSession).Notice.InBody)
	})
}

func TestATellingThatFindsThePullRequestClosedEndsThePass(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		gh.answerWith(func(Telling) (Told, error) {
			return Told{}, uierr.New("acme-org/example-repo#7 is no longer open.", fmt.Errorf("%w: %w", ErrRefused, ErrClosed))
		})
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1, "the comment, as the pass starts")

		p := r.pass(t, testSession)
		assert.False(t, p.Open, "merged or closed since: no one is left to tell, so the pass is over")
		assert.Empty(t, p.Notice.Problem, "with no problem to show")
		assert.False(t, p.CanTell, "nor a Try again that can't succeed")

		time.Sleep(RetryAtMost)
		synctest.Wait()
		assert.Len(t, gh.all(), 1, "never tried again")
	})
}

func TestARefusedTellingWaitsForAClick(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		gh.answerWith(func(Telling) (Told, error) {
			return Told{}, fmt.Errorf("%w: %w", ErrRefused, uierr.New("Your account can't comment here.", errFake))
		})
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1)

		r.say(t, true, foundList())
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, gh.all(), 1, "trying again on its own wouldn't change GitHub's mind, nor would the checklist")

		p := r.pass(t, testSession)
		assert.Equal(t, "Your account can't comment here.", p.Notice.Problem)
		assert.Equal(t, NoticeNone, p.Notice.State, "nothing told")
		assert.True(t, p.CanTell)

		gh.answerWith(nil)

		p, err := r.svc.TellAuthor(t.Context(), testSession)
		require.NoError(t, err, "the user fixed their access, say")
		synctest.Wait()
		require.Len(t, gh.all(), 2)
		assert.Equal(t, Telling{Comment: true, Section: section(foundList(), false), Append: true}, gh.all()[1])
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, InBody: true}, p.Notice)
	})
}

func TestTellAuthorOfAPassNoLaunchRecorded(t *testing.T) {
	t.Parallel()

	r, _ := tellRig(t)

	_, err := r.svc.TellAuthor(t.Context(), "s404")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestAPassThatOnlyAmendsTheDescriptionWritesWhatItAdds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		require.Len(t, gh.all(), 1, "the comment as the review starts")

		amends := []string{"Nothing to fix.", "", fixlist.AmendMarker, "- The description lists bugs later commits fixed."}
		r.say(t, true, amends)

		p := r.pass(t, testSession)
		assert.True(t, p.Nothing, "nothing to fix in the code")
		assert.Equal(t, []fixlist.Amendment{{Text: "The description lists bugs later commits fixed."}}, p.Amendments)
		require.Len(t, gh.all(), 2, "what it adds needs no push to be written")
		assert.Equal(t, Telling{Section: section(amends, false), Append: true}, gh.all()[1])
		assert.Contains(t, gh.all()[1].Section, "**Amended in review**")

		// The agent stops with the same words: nothing more to write. It rewords them: written
		// again once a minute has passed, with no push to wait for.
		r.say(t, false, amends)
		assert.Len(t, gh.all(), 2)

		reworded := []string{"Nothing to fix.", "", fixlist.AmendMarker, "- The bugs it lists are fixed by later commits."}
		r.say(t, false, reworded)
		time.Sleep(WriteEvery)
		synctest.Wait()
		require.Len(t, gh.all(), 3)
		assert.Equal(t, Telling{Section: section(reworded, false)}, gh.all()[2])
	})
}
