package inbox

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/snooze"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var errDescriptionRefused = errors.New("GitHub refused the edit of the description")

// telling is a telling that reports told, then fails with err (nil to succeed), counting
// its runs.
func telling(told Told, err error, runs *int) func(context.Context, github.Token, PullTarget) (Told, error) {
	return func(context.Context, github.Token, PullTarget) (Told, error) {
		*runs++

		return told, err
	}
}

// firstsComments returns the comments the inbox counts on pull request #1.
func (h *harness) firstsComments(t *testing.T) int {
	t.Helper()

	snap := h.snapshot(t)

	for _, l := range snap.Lists() {
		for _, it := range l.Items {
			if it.Number == 1 {
				require.NotNil(t, it.Details)

				return it.Details.Comments
			}
		}
	}

	require.Fail(t, "missing item #1")

	return 0
}

func TestTellRecordsTheAppsOwnWritesAsTheUsers(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	require.NoError(t, h.svc.MarkSeen(t.Context(), []int64{ids[1]}))

	comments, events := h.firstsComments(t), h.events.Count()
	posted := h.clock.Now().Add(time.Minute) // GitHub's clock is ahead of this Mac's
	runs := 0

	var got PullTarget

	err := NewActor(h.svc).Tell(t.Context(), ids[1], func(_ context.Context, tok github.Token, pr PullTarget) (Told, error) {
		runs++
		got = pr

		assert.False(t, tok.IsZero())

		// GitHub held nothing past what the inbox last read before the writes.
		return Told{
			Commented: true, CommentedAt: posted, Edited: true, EditedAt: posted.Add(time.Second), Before: pr.UpdatedAt,
		}, nil
	})
	require.NoError(t, err)

	assert.Equal(t, 1, runs)
	assert.Equal(t, "acme-org/example-repo#1", got.Ref.String())
	assert.Equal(t, nodeID(1), got.NodeID)
	assert.Equal(t, comments+1, h.firstsComments(t), "the comment counts at once")
	assert.Greater(t, h.events.Count(), events, "the window hears of it")
	h.requireSeenAt(t, 1, posted.Add(time.Second).UTC())

	// GitHub's next answer stamps the pull request with the edit: it stays read.
	h.client.inbox.ReviewRequested.Items[0].UpdatedAt = posted.Add(time.Second)
	assert.Empty(t, unreadNumbers(h.refresh(t)), "the app's own writes are no news to the user")
}

func TestTellLeavesWhatTheUserHasntSeenUnread(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	require.NoError(t, h.svc.MarkSeen(t.Context(), []int64{ids[1]}))

	seen := h.storedSeen(t, 1)
	require.NotNil(t, seen)

	authored := seen.Add(time.Minute) // the author's comment, after the user saw the item, before the app's
	runs := 0

	told := Told{Commented: true, CommentedAt: authored.Add(time.Minute), Before: authored}
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), ids[1], telling(told, nil, &runs)))
	h.requireSeenAt(t, 1, *seen)

	// GitHub's next answer stamps the pull request with the app's comment, after the author's.
	h.client.inbox.ReviewRequested.Items[0].UpdatedAt = authored.Add(time.Minute)
	assert.Equal(t, []int{1}, unreadNumbers(h.refresh(t)), "the author's comment is news, the app's own or not")

	// A telling that read nothing before it writes keeps nothing read either.
	require.NoError(t, h.svc.MarkSeen(t.Context(), []int64{ids[1]}))
	seen = h.storedSeen(t, 1)
	require.NotNil(t, seen)
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), ids[1], telling(Told{Edited: true, EditedAt: seen.Add(time.Hour)}, nil, &runs)))
	h.requireSeenAt(t, 1, *seen)
	assert.Equal(t, 2, runs)
}

func TestTellKeepsAnUnreadItemUnread(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	h.exec(t, "UPDATE items SET seen_activity_at = NULL WHERE id = ?", ids[1])

	runs := 0
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), ids[1], telling(Told{Edited: true}, nil, &runs)))
	assert.Nil(t, h.storedSeen(t, 1), "what the user hasn't seen stays new")

	h.exec(t, "UPDATE items SET seen_activity_at = ? WHERE id = ?", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ids[1])
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), ids[1], telling(Told{Edited: true}, nil, &runs)))
	h.requireSeenAt(t, 1, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	assert.Equal(t, 2, runs)
}

func TestTheAppsOwnCommentNeverWakesASnooze(t *testing.T) {
	t.Parallel()

	h, id, details := wakeHarness(t)
	h.setPrefs(t, map[string]string{snooze.PrefWakeComments: "1"})

	_, err := h.svc.Snooze(t.Context(), id, 3)
	require.NoError(t, err)

	runs := 0
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), id, telling(Told{Commented: true}, nil, &runs)))

	baseline := h.baseline(t, id)
	require.NotNil(t, baseline)
	assert.JSONEq(t, `{"head":"1111111111111111111111111111111111111111","commits":3,"comments":5,
		"decision":"REVIEW_REQUIRED","reviewed":0,"approvals":0,"changesRequested":0,"draft":false}`, *baseline,
		"the comment counts in the snooze's baseline, and nothing else changes")

	details.Comments = 5 // GitHub counts the app's comment
	it := h.later(t, details)
	assert.Nil(t, it.WokeBy, "the app's own comment wakes nothing")

	details.Comments = 6
	it = h.later(t, details)
	require.NotNil(t, it.WokeBy, "the author's answer does")
	assert.Equal(t, snooze.Reasons{Comments: 1}, *it.WokeBy)
}

func TestTheAppsOwnCommentKeepsAnEarlierBuildsBaseline(t *testing.T) {
	t.Parallel()

	h, id, _ := wakeHarness(t)

	_, err := h.svc.Snooze(t.Context(), id, 3)
	require.NoError(t, err)

	h.exec(t, `UPDATE item_local_state SET snooze_baseline = '{"head":"1111111111111111111111111111111111111111",
		"commits":3,"comments":4}' WHERE item_id = ?`, id)

	runs := 0
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), id, telling(Told{Commented: true}, nil, &runs)))
	assert.JSONEq(t, `{"head":"1111111111111111111111111111111111111111","commits":3,"comments":5}`, *h.baseline(t, id),
		"a baseline with no draft flag still has none")

	h.exec(t, `UPDATE item_local_state SET snooze_baseline = '{"comments":"many"}' WHERE item_id = ?`, id)
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), id, telling(Told{Commented: true}, nil, &runs)))
	assert.JSONEq(t, `{"comments":"many"}`, *h.baseline(t, id), "one it can't read is the next refresh's to record")

	h.exec(t, `UPDATE item_local_state SET snoozed_until = ?, snooze_baseline = '{"comments":4}' WHERE item_id = ?`,
		h.clock.Now().Add(-time.Minute).UTC(), id)
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), id, telling(Told{Commented: true}, nil, &runs)))
	assert.JSONEq(t, `{"comments":4}`, *h.baseline(t, id), "a snooze that ended is left alone")
}

func TestTellReachesAPullRequestNoLongerListed(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	h.exec(t, "UPDATE items SET reason_review_requested = 0, reason_assigned = 0, reason_authored = 0 WHERE id = ?", ids[2])

	runs := 0
	require.NoError(t, NewActor(h.svc).Tell(t.Context(), ids[2], telling(Told{Edited: true}, nil, &runs)),
		"the user approved it since, say")
	assert.Equal(t, 1, runs)
}

func TestTellRefusesWhatItMayNotTell(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	runs := 0
	actor := NewActor(h.svc)

	require.ErrorIs(t, actor.Tell(t.Context(), ids[3], telling(Told{}, nil, &runs)), ErrNotPull, "an issue")
	require.ErrorIs(t, actor.Tell(t.Context(), 9999, telling(Told{}, nil, &runs)), item.ErrNotFound)

	for _, state := range []string{github.StateClosed, github.StateMerged} {
		h.exec(t, "UPDATE items SET state = ? WHERE id = ?", state, ids[2])

		err := actor.Tell(t.Context(), ids[2], telling(Told{}, nil, &runs))
		require.ErrorIs(t, err, ErrNotOpen, state)
		assert.Equal(t, "acme-org/example-repo#2 is no longer open.", uierr.Message(err))
	}

	h.exec(t, "UPDATE accounts SET login = 'someone-else'")
	require.ErrorIs(t, actor.Tell(t.Context(), ids[1], telling(Told{}, nil, &runs)), item.ErrNotFound,
		"another account's item")
	assert.Zero(t, runs, "nothing was sent")
}

func TestTellRefusesAnotherAccountsToken(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	h.svc = h.service() // a token this Service has not used yet
	h.client.viewer = "someone-else"
	runs := 0

	err := NewActor(h.svc).Tell(t.Context(), ids[1], telling(Told{Commented: true}, nil, &runs))
	require.ErrorIs(t, err, ErrOtherAccount)
	assert.Zero(t, runs, "nothing is posted as another account")
}

func TestTellKeepsWhatGitHubDidWhenAStepFails(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	comments := h.firstsComments(t)
	runs := 0

	err := NewActor(h.svc).Tell(t.Context(), ids[1], telling(Told{Commented: true}, errDescriptionRefused, &runs))
	require.ErrorIs(t, err, errDescriptionRefused)
	assert.Equal(t, comments+1, h.firstsComments(t), "the comment GitHub posted stands")

	events := h.events.Count()
	err = NewActor(h.svc).Tell(t.Context(), ids[1], telling(Told{}, errDescriptionRefused, &runs))
	require.ErrorIs(t, err, errDescriptionRefused)
	assert.Equal(t, events, h.events.Count(), "a telling that made nothing records nothing")
}

func TestTellRetriesARefusedTokenWithoutRepeatingAStep(t *testing.T) {
	t.Parallel()

	h, ids := editHarness(t)
	comments := h.firstsComments(t)
	commented, tries := false, 0

	err := NewActor(h.svc).Tell(t.Context(), ids[1], func(context.Context, github.Token, PullTarget) (Told, error) {
		tries++

		if !commented {
			commented = true

			return Told{Commented: true}, &github.StatusError{StatusCode: http.StatusUnauthorized, Message: "Bad credentials"}
		}

		return Told{Edited: true}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 2, tries, "tried once more with a fresh token")
	assert.Equal(t, comments+1, h.firstsComments(t), "the first try's comment is recorded once")
}
