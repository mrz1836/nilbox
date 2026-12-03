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
	told := Told{Section: SectionWritten}
	if t.Comment {
		told.CommentID, told.CommentURL, told.CommentedAt = 9, commentURL, time.Now()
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
	return fixlist.RenderSection(fixlist.Parse(listMessage(lines...)).Items, ticks)
}

func TestAPassToldAtLaunchTellsOnceTheAgentStartsFixing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		assert.Empty(t, gh.all(), "nothing to tell before the agent shows its list")

		r.say(t, true, foundList())
		require.Len(t, gh.all(), 1, "told once the agent works on its list")
		assert.Equal(t, Telling{Comment: true, Section: section(foundList(), false), Append: true}, gh.all()[0],
			"the comment, then the section, nothing ticked")

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, InBody: true}, p.Notice)
		assert.False(t, p.CanTell, "told: there is nothing to click")

		// The agent fixes both, still working: the ticks stay on this Mac.
		r.git.setHead(fixedHead)
		r.say(t, true, fixedList())
		time.Sleep(ReadEvery)
		synctest.Wait()
		assert.Equal(t, 2, r.pass(t, testSession).Fixed)
		assert.Len(t, gh.all(), 1, "nothing is ticked on GitHub before the push")

		// It pushes, and the inbox reads the pull request again: still working, so nothing yet.
		r.pulls.set(fixedHead)
		r.follower.ItemsChanged([]int64{testItem})
		synctest.Wait()
		assert.True(t, r.pass(t, testSession).Pushed)
		assert.Len(t, gh.all(), 1, "not while the agent still works")

		// It stops: the section is written again, its fixes ticked.
		r.say(t, false, fixedList())
		require.Len(t, gh.all(), 2)
		assert.Equal(t, Telling{Section: section(fixedList(), true)}, gh.all()[1],
			"no second comment, and a description without the section now means the author removed it")

		// Nothing changed since: nothing more is written.
		r.follower.Wake()
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, gh.all(), 2)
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
		require.Len(t, gh.all(), 1)

		// A quick agent: fixed, pushed, and stopped within the minute.
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)
		r.say(t, false, fixedList())
		assert.Len(t, gh.all(), 1, "the section was written moments ago")

		time.Sleep(WriteEvery)
		synctest.Wait()
		require.Len(t, gh.all(), 2, "a minute after the last write, on its own")
		assert.Equal(t, section(fixedList(), true), gh.all()[1].Section)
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
		assert.Equal(t, Telling{Comment: true, Section: section(foundList(), false), Append: true}, gh.all()[0])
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

func TestAPassTellsNoOneItMayNot(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		start func(Started) Started
		list  []string
	}{
		{name: "a launch that only plans", start: func(s Started) Started { s.Writes = false; return s }, list: foundList()},
		{name: "a bot's pull request", start: func(s Started) Started { s.Bot = true; return s }, list: foundList()},
		{name: "the user's own", start: func(s Started) Started { s.Own = true; return s }, list: foundList()},
		{name: "nothing to fix", start: func(s Started) Started { return s }},
		{
			name: "only what the author decides", start: func(s Started) Started { return s },
			list: []string{"- [ ] Rename it — for the author: callers"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				r, gh := tellRig(t)
				r.sessions.set(testSession, Session{Working: true}, "")
				r.run(t)
				r.record(t, tt.start(toldAtLaunch()))
				r.say(t, true, tt.list)

				assert.Empty(t, gh.all())
				assert.False(t, r.pass(t, testSession).CanTell)

				_, err := r.svc.TellAuthor(t.Context(), testSession)
				require.ErrorIs(t, err, ErrNotTellable)
			})
		})
	}
}

func TestTellingStopsOnceTheAuthorRemovedTheSection(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 1)

		gh.answerWith(func(Telling) (Told, error) { return Told{Section: SectionRemoved}, nil })
		r.git.setHead(fixedHead)
		r.pulls.set(fixedHead)
		time.Sleep(WriteEvery)
		r.say(t, false, fixedList())
		require.Len(t, gh.all(), 2, "the rewrite found no section")

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{State: NoticeStopped, CommentURL: commentURL}, p.Notice)
		assert.False(t, p.CanTell, "the author's description is theirs again")

		r.sessions.set(testSession, Session{Working: true, LastMessage: "Working on more."}, "")
		r.follower.Wake()
		synctest.Wait()
		r.say(t, false, append([]string{"- [x] One more (9a8b7c6)"}, fixedList()...))
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, gh.all(), 2, "nothing more is written")
	})
}

func TestAFailedTellingIsTriedAgainAMinuteLater(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		gh.answerWith(func(t Telling) (Told, error) {
			// The comment goes through; the description's read doesn't.
			return Told{CommentID: 9, CommentURL: commentURL, CommentedAt: time.Now()},
				uierr.New("Could not reach GitHub.", errFake)
		})
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 1)

		p := r.pass(t, testSession)
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, Problem: "Could not reach GitHub."}, p.Notice)
		assert.True(t, p.CanTell, "a click may try again at once")

		gh.answerWith(nil)
		r.sessions.set(testSession, Session{LastMessage: listMessage(foundList()...)}, listMessage(foundList()...))
		time.Sleep(RetryAfter)
		synctest.Wait()
		require.Len(t, gh.all(), 2, "tried again on its own, the session working or not")
		assert.Equal(t, Telling{Section: section(foundList(), false), Append: true}, gh.all()[1],
			"the section alone: the comment is posted")

		p = r.pass(t, testSession)
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, InBody: true}, p.Notice, "the problem is gone")
	})
}

func TestARefusedTellingWaitsForAClick(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, gh := tellRig(t)
		gh.answerWith(func(Telling) (Told, error) {
			return Told{}, fmt.Errorf("%w: %w", ErrRefused, uierr.New("Your account can't edit the description.", errFake))
		})
		r.sessions.set(testSession, Session{Working: true}, "")
		r.run(t)
		r.record(t, toldAtLaunch())
		r.say(t, true, foundList())
		require.Len(t, gh.all(), 1)

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, gh.all(), 1, "trying again on its own wouldn't change GitHub's mind")

		p := r.pass(t, testSession)
		assert.Equal(t, "Your account can't edit the description.", p.Notice.Problem)
		assert.Equal(t, NoticeNone, p.Notice.State, "nothing told")
		assert.True(t, p.CanTell)

		gh.answerWith(nil)

		p, err := r.svc.TellAuthor(t.Context(), testSession)
		require.NoError(t, err, "the user fixed their access, say")
		synctest.Wait()
		require.Len(t, gh.all(), 2)
		assert.Equal(t, Notice{State: NoticeTold, CommentURL: commentURL, InBody: true}, p.Notice)
	})
}

func TestTellAuthorOfAPassNoLaunchRecorded(t *testing.T) {
	t.Parallel()

	r, _ := tellRig(t)

	_, err := r.svc.TellAuthor(t.Context(), "s404")
	require.ErrorIs(t, err, ErrNotFound)
}
