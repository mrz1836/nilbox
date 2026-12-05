package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A fix pass tells its pull request's author on GitHub (see the fixes package): one comment
// as its review starts, and, once the agent starts fixing, the app's own section in the
// description, which it rewrites once the fixes are pushed. The fixes package makes those writes through the
// Actor's Tell, so they stand on the inbox's footing as every other write does: the item's
// lock, and a token of the account whose inbox is shown. The inbox records them as the
// user's own, so they never read as news to the user: the comment counts among the item's
// comments at once (CountOwnComment) and in the baseline of a running snooze, which doesn't
// wake for it, and an item the user had seen stays read past the writes (KeepSeen), unless
// GitHub had activity on it right before them that the user hadn't seen (Told.Before), as
// the author's comment since the inbox last read it, which leaves it to read unread.

// ErrNotOpen is returned for a telling of a pull request that is merged or closed.
var ErrNotOpen = errors.New("the pull request is no longer open")

// Told is what a telling of a pull request's author made happen on GitHub, for the inbox to
// record. A telling that failed partway reports what GitHub made all the same.
type Told struct {
	// Commented reports a comment GitHub posted, at CommentedAt (zero when it did not say).
	Commented   bool
	CommentedAt time.Time

	// Edited reports an edit GitHub made to the description, at EditedAt (zero when it did
	// not say).
	Edited   bool
	EditedAt time.Time

	// Before is the pull request's last activity as GitHub read it right before the
	// telling's first write, zero when it wasn't read: an item the user had seen stays read
	// past the writes only when Before is no later than what they saw (KeepSeen).
	Before time.Time
}

// with returns what t and u made happen together, as two tries of one telling do: the
// earlier read before them, the first try's, which saw GitHub before either wrote.
func (t Told) with(u Told) Told {
	return Told{
		Commented: t.Commented || u.Commented, CommentedAt: later(t.CommentedAt, u.CommentedAt),
		Edited: t.Edited || u.Edited, EditedAt: later(t.EditedAt, u.EditedAt),
		Before: earlierSet(t.Before, u.Before),
	}
}

// earlierSet returns the earlier of a and b, either one when the other is zero.
func earlierSet(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero() || a.Before(b):
		return a
	default:
		return b
	}
}

// Tell runs tell on the open pull request with id, with a token of the account whose inbox
// is shown, and records what it made happen (recordTold). The pull request needn't be in
// one of the inbox's lists any more, as one the user approved since isn't: only stored, the
// signed-in account's, and open as the inbox last read it. Tell holds the item's lock
// throughout, and checks the token's account before tell runs; a token GitHub refuses is
// borrowed again once, and tell runs again with it, so tell must not repeat a step it made.
// What tell reports is recorded even when it also returns an error, since a step GitHub
// made stands. Nothing reaches the outcome sink: a telling finishes nothing.
func (a *Actor) Tell(ctx context.Context, id int64, tell func(context.Context, github.Token, PullTarget) (Told, error)) error {
	s := a.s

	unlock, err := s.items.lock(ctx, id)
	if err != nil {
		return err
	}

	defer unlock()

	row, err := s.targetRow(ctx, id, item.KindPR, false)
	if err != nil {
		return err
	}

	if row.State == github.StateClosed || row.State == github.StateMerged {
		return uierr.New(fmt.Sprintf("%s is no longer open.", refOfRow(row)), fmt.Errorf("%w (id %d)", ErrNotOpen, id))
	}

	var done Told

	_, err = github.WithToken(ctx, s.tokens, func(tok github.Token) (struct{}, error) {
		if checkErr := s.checkViewer(ctx, tok, row.AccountLogin); checkErr != nil {
			return struct{}{}, checkErr
		}

		got, tellErr := tell(ctx, tok, pullTargetOfRow(row))
		done = done.with(got)

		return struct{}{}, tellErr
	})

	if !done.Commented && !done.Edited {
		return err
	}

	if recordErr := s.recordTold(ctx, row.ID, done); recordErr != nil {
		err = errors.Join(err, uierr.New(
			"GitHub made the change, but the inbox could not record it. The next refresh catches it up.", recordErr,
		))
	}

	// The card's comment count, or its read state, may have changed: the window reads it again.
	s.snapshots.empty()
	s.notify()

	return err
}

// recordTold records what a telling of the pull request with id made happen, in one
// transaction: a comment counts among the item's own and in the baseline of its running
// snooze (countOwnComment), and an item the user had seen is kept read as of the later of
// now and GitHub's stamps for the writes, which a local clock behind GitHub's would
// otherwise put before them, when GitHub's last activity right before them (told.Before) is
// no later than what the user saw (KeepSeen). A telling that read nothing before its writes
// leaves the item to the next read: whatever GitHub holds then may be news.
func (s *Service) recordTold(ctx context.Context, id int64, told Told) error {
	now := s.now()
	seen := later(now, later(told.CommentedAt.UTC(), told.EditedAt.UTC()))
	before := told.Before.UTC()

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if told.Commented {
			if err := countOwnComment(ctx, q, id, now); err != nil {
				return err
			}
		}

		if told.Before.IsZero() {
			return nil
		}

		if _, err := q.KeepSeen(ctx, queries.KeepSeenParams{Before: &before, SeenAt: &seen, ID: id}); err != nil {
			return fmt.Errorf("keep the item read: %w", err)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("save the telling: %w", err)
	}

	return nil
}

// countOwnComment counts the app's own comment on the item with id among its comments, and
// in the baseline of its snooze when one runs at now with a baseline it can read, so the
// comment is never activity that wakes it. A snooze with no baseline yet takes the next
// refresh's activity, the comment included.
func countOwnComment(ctx context.Context, q *queries.Queries, id int64, now time.Time) error {
	if err := q.CountOwnComment(ctx, id); err != nil {
		return fmt.Errorf("count the comment: %w", err)
	}

	st, err := q.GetLocalState(ctx, id)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("read the item's snooze: %w", err)
	case st.SnoozeBaseline == nil || st.DismissedAt != nil || st.SnoozedUntil == nil || !st.SnoozedUntil.After(now):
		return nil
	}

	baseline, ok := withOneMoreComment(*st.SnoozeBaseline)
	if !ok {
		return nil // a baseline that can't be read is recorded again by the next refresh (wake)
	}

	if err = q.SetSnoozeBaseline(ctx, queries.SetSnoozeBaselineParams{SnoozeBaseline: &baseline, ItemID: id}); err != nil {
		return fmt.Errorf("count the comment in the snooze: %w", err)
	}

	return nil
}

// withOneMoreComment returns a snooze's baseline with one more comment, every other field
// kept as it is, so a baseline an earlier build recorded still reads as one (see
// recordsDraft), and false for one it can't read.
func withOneMoreComment(baseline string) (string, bool) {
	fields, err := store.DecodeJSON[map[string]json.RawMessage](baseline)
	if err != nil {
		return "", false
	}

	var comments int
	if raw, ok := fields["comments"]; ok && json.Unmarshal(raw, &comments) != nil {
		return "", false
	}

	fields["comments"] = json.RawMessage(strconv.Itoa(comments + 1))

	out, err := store.EncodeJSON(fields)

	return out, err == nil
}
