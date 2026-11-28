package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/snooze"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The user's own triage of the Security tab, on this Mac alone: GitHub never hears of it,
// and an alert set aside here stays open there. A card set aside takes every alert on it,
// those that join it later included; an alert set aside alone leaves the rest of its card
// where it was. A snooze ends at its time on its own, and a restore, the undo of either,
// brings the card or the alert back at once.

// ErrBadTarget is returned for a triage target that names no card or alert.
var ErrBadTarget = errors.New("not a card or an alert of the Security tab")

// Target is a card or an alert to set aside or bring back, by its key as the view gives it.
type Target struct {
	Of  TargetOf `json:"of"`
	Key string   `json:"key"`
}

// Snooze sets each of targets aside for days (snooze.MinDays to snooze.MaxDays), after
// which it is back on its own, in place of a dismissal or an earlier snooze, and returns
// the view with them. The snooze ends at the same wall-clock time of day, as the inbox's
// does.
func (s *Service) Snooze(ctx context.Context, targets []Target, days int) (View, error) {
	if !snooze.ValidDays(days) {
		return View{}, uierr.New(fmt.Sprintf("Snooze for %d to %d days.", snooze.MinDays, snooze.MaxDays),
			fmt.Errorf("%w: %d days", snooze.ErrInvalidDays, days))
	}

	return s.triage(ctx, "snooze", targets, func(ctx context.Context, q *queries.Queries, t Target, now time.Time) error {
		until := s.clock.Now().AddDate(0, 0, days).UTC().Truncate(time.Second)

		return q.SetSnooze(ctx, queries.SetSnoozeParams{
			Target: string(t.Of), Key: t.Key, SnoozedUntil: &until, UpdatedAt: now,
		})
	})
}

// Dismiss sets each of targets aside until the user restores it, in place of a snooze, and
// returns the view with them.
func (s *Service) Dismiss(ctx context.Context, targets []Target) (View, error) {
	return s.triage(ctx, "dismiss", targets, func(ctx context.Context, q *queries.Queries, t Target, now time.Time) error {
		return q.SetDismiss(ctx, queries.SetDismissParams{Target: string(t.Of), Key: t.Key, DismissedAt: &now, UpdatedAt: now})
	})
}

// Restore brings each of targets back, its snooze or dismissal forgotten, and returns the
// view: the undo of Snooze and Dismiss. Restoring one not set aside does nothing.
func (s *Service) Restore(ctx context.Context, targets []Target) (View, error) {
	return s.triage(ctx, "bring back", targets, func(ctx context.Context, q *queries.Queries, t Target, _ time.Time) error {
		return q.DeleteTriage(ctx, queries.DeleteTriageParams{Target: string(t.Of), Key: t.Key})
	})
}

// triage checks targets, applies set to each in one transaction, tells the window, and
// returns the view.
func (s *Service) triage(
	ctx context.Context, what string, targets []Target,
	set func(context.Context, *queries.Queries, Target, time.Time) error,
) (View, error) {
	if err := checkTargets(targets); err != nil {
		return View{}, err
	}

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)
		now := s.now() // once the transaction holds the write lock

		for _, t := range targets {
			if err := set(ctx, q, t, now); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return View{}, fmt.Errorf("%s the security alerts: %w", what, err)
	}

	view, n, err := s.view(ctx)
	if err != nil {
		return View{}, err
	}

	s.events.Emit(event.SecurityUpdated{Open: n.open, Cards: n.cards})

	return view, nil
}

// checkTargets refuses no targets, more than MaxTargets, and one that names no card or
// alert.
func checkTargets(targets []Target) error {
	if len(targets) == 0 || len(targets) > MaxTargets {
		return uierr.New(fmt.Sprintf("Choose 1 to %d cards or alerts.", MaxTargets),
			fmt.Errorf("%w: %d targets", ErrBadTarget, len(targets)))
	}

	for _, t := range targets {
		if !t.Of.Valid() || t.Key == "" {
			return uierr.New("That card or alert isn't on the Security tab.", fmt.Errorf("%w: %q %q", ErrBadTarget, t.Of, t.Key))
		}
	}

	return nil
}

// triageKey is a card or an alert set aside.
type triageKey struct {
	of  TargetOf
	key string
}

// triageRow is how a card or an alert is set aside: snoozed until a time, or dismissed at
// one.
type triageRow struct {
	snoozedUntil *time.Time
	dismissedAt  *time.Time
}

// place is where the triage puts what it sets aside.
func (t triageRow) place() place {
	if t.dismissedAt != nil {
		return placeDismissed
	}

	return placeSnoozed
}

// times returns when the snooze ends and when the dismissal was, as RFC 3339, "" for
// neither.
func (t triageRow) times() (snoozedUntil, dismissedAt string) {
	return formatTime(t.snoozedUntil), formatTime(t.dismissedAt)
}

// listTriage reads every card and alert set aside.
func (s *Service) listTriage(ctx context.Context) (map[triageKey]triageRow, error) {
	rows, err := s.q.ListTriage(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the triage of the security alerts: %w", err)
	}

	out := make(map[triageKey]triageRow, len(rows))
	for _, r := range rows {
		out[triageKey{of: TargetOf(r.Target), key: r.Key}] = triageRow{snoozedUntil: r.SnoozedUntil, dismissedAt: r.DismissedAt}
	}

	return out, nil
}

// activeTriage returns how the card or alert key is set aside at now: dismissed, or
// snoozed until a time still to come.
func activeTriage(triage map[triageKey]triageRow, of TargetOf, key string, now time.Time) (triageRow, bool) {
	t, ok := triage[triageKey{of: of, key: key}]
	if !ok {
		return triageRow{}, false
	}

	if t.dismissedAt == nil && (t.snoozedUntil == nil || !t.snoozedUntil.After(now)) {
		return triageRow{}, false
	}

	return t, true
}

// pruneTriage forgets the snoozes that have ended at now, and the triage of every card and
// alert no stored alert keys any more, through q.
func pruneTriage(ctx context.Context, q *queries.Queries, now time.Time) error {
	if _, err := q.PruneSnoozes(ctx, &now); err != nil {
		return fmt.Errorf("forget the snoozes that ended: %w", err)
	}

	keys, err := q.ListAlertKeys(ctx)
	if err != nil {
		return fmt.Errorf("read the alerts' keys: %w", err)
	}

	live := map[triageKey]bool{}

	for _, k := range keys {
		r := repoOf(k.RepoOwner, k.RepoName)
		live[triageKey{of: TargetAlert, key: alertKey(Kind(k.Kind), r, int(k.Number))}] = true
		live[triageKey{of: TargetCard, key: cardKey(Kind(k.Kind), k.GroupKey, r, int(k.Number))}] = true
	}

	rows, err := q.ListTriage(ctx)
	if err != nil {
		return fmt.Errorf("read the triage of the security alerts: %w", err)
	}

	for _, r := range rows {
		if live[triageKey{of: TargetOf(r.Target), key: r.Key}] {
			continue
		}

		if err = q.DeleteTriage(ctx, queries.DeleteTriageParams{Target: r.Target, Key: r.Key}); err != nil {
			return fmt.Errorf("forget the triage of an alert that is gone: %w", err)
		}
	}

	return nil
}
