package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/snooze"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The user's own triage of the Security tab, on this Mac alone: GitHub never hears of it,
// and an alert set aside here stays open there. A card set aside takes the alerts it holds
// then, which it records; an alert that joins it later brings the card back with it, and
// an alert set aside alone leaves the rest of its card where it was. A snooze ends at its
// time on its own, and a restore, the undo of either, brings the card or the alert back at
// once.

var (
	// ErrBadTarget is returned for a triage target that names no card or alert.
	ErrBadTarget = errors.New("not a card or an alert of the Security tab")

	// ErrNotSetAside is returned for a restore none of whose targets is set aside: it would
	// change nothing.
	ErrNotSetAside = errors.New("not set aside")
)

// Target is a card or an alert to set aside or bring back, by its key as the view gives it.
type Target struct {
	Of  TargetOf `json:"of"`
	Key string   `json:"key"`
}

// setAside writes one target's triage through q at now: held is, for a card, the keys of
// the alerts it holds now, as JSON, and [] for an alert.
type setAside func(ctx context.Context, q *queries.Queries, t Target, held string, now time.Time) error

// Snooze sets each of targets aside for days (snooze.MinDays to snooze.MaxDays), after
// which it is back on its own, in place of a dismissal or an earlier snooze, and returns
// the view with them. The snooze ends at the same wall-clock time of day, as the inbox's
// does.
func (s *Service) Snooze(ctx context.Context, targets []Target, days int) (View, error) {
	if !snooze.ValidDays(days) {
		return View{}, uierr.New(fmt.Sprintf("Snooze for %d to %d days.", snooze.MinDays, snooze.MaxDays),
			fmt.Errorf("%w: %d days", snooze.ErrInvalidDays, days))
	}

	return s.triage(ctx, "snooze", targets, true, func(ctx context.Context, q *queries.Queries, t Target, held string, now time.Time) error {
		until := s.clock.Now().AddDate(0, 0, days).UTC().Truncate(time.Second)

		return q.SetSnooze(ctx, queries.SetSnoozeParams{
			Target: string(t.Of), Key: t.Key, SnoozedUntil: &until, Alerts: held, UpdatedAt: now,
		})
	})
}

// Dismiss sets each of targets aside until the user restores it, in place of a snooze, and
// returns the view with them.
func (s *Service) Dismiss(ctx context.Context, targets []Target) (View, error) {
	return s.triage(ctx, "dismiss", targets, true, func(ctx context.Context, q *queries.Queries, t Target, held string, now time.Time) error {
		return q.SetDismiss(ctx, queries.SetDismissParams{
			Target: string(t.Of), Key: t.Key, DismissedAt: &now, Alerts: held, UpdatedAt: now,
		})
	})
}

// Restore brings each of targets back, its snooze or dismissal forgotten, and returns the
// view: the undo of Snooze and Dismiss. Restoring one not set aside does nothing, and a
// restore none of whose targets is set aside, by its own triage, is refused, so the window
// never says it brought back what it didn't: an alert of a card set aside whole comes back
// with its card alone.
func (s *Service) Restore(ctx context.Context, targets []Target) (View, error) {
	return s.triage(ctx, "bring back", targets, false, func(ctx context.Context, q *queries.Queries, t Target, _ string, _ time.Time) error {
		return q.DeleteTriage(ctx, queries.DeleteTriageParams{Target: string(t.Of), Key: t.Key})
	})
}

// triage checks targets, applies set to each in one transaction, each card with the alerts
// it holds now, tells the window, and returns the view. Setting aside (stored) takes only
// a card or an alert open now, so no triage is kept of one the tab never showed, as a
// sample alert a build from source showed before its own were put back (StandIn).
func (s *Service) triage(ctx context.Context, what string, targets []Target, stored bool, set setAside) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if err := checkTargets(targets); err != nil {
		return View{}, err
	}

	held, err := s.heldAlerts(ctx)
	if err != nil {
		return View{}, err
	}

	if stored {
		err = checkHeld(targets, held)
	} else {
		err = s.checkSetAside(ctx, targets)
	}

	if err != nil {
		return View{}, err
	}

	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		now := s.now() // once the transaction holds the write lock

		return writeTriage(ctx, s.q.WithTx(tx), targets, held, set, now)
	})
	if err != nil {
		return View{}, fmt.Errorf("%s the security alerts: %w", what, err)
	}

	view, n, err := s.view(ctx)
	if err != nil {
		return View{}, err
	}

	s.events.Emit(event.SecurityUpdated{Open: n.open, Cards: n.cards, Badge: n.badge})

	return view, nil
}

// writeTriage applies set to each of targets through q at now, each card with the alerts
// held says it holds.
func writeTriage(
	ctx context.Context, q *queries.Queries, targets []Target, held map[string][]string, set setAside, now time.Time,
) error {
	for _, t := range targets {
		keys := []string{}
		if t.Of == TargetCard {
			keys = nonNil(held[t.Key])
		}

		encoded, err := store.EncodeJSON(keys)
		if err != nil {
			return err
		}

		if err = set(ctx, q, t, encoded, now); err != nil {
			return err
		}
	}

	return nil
}

// heldAlerts returns the keys of the open alerts on each card, by the card's key, the
// generic secrets' included whether their switch is on or not.
func (s *Service) heldAlerts(ctx context.Context) (map[string][]string, error) {
	alerts, err := s.shownAlerts(ctx, securityprefs.Config{GenericSecrets: true})
	if err != nil {
		return nil, err
	}

	out := map[string][]string{}
	for _, a := range alerts {
		out[a.cardKey()] = append(out[a.cardKey()], a.key())
	}

	return out, nil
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

// checkHeld refuses a target that names no card or alert open now, by held, the keys of
// the open alerts on each card.
func checkHeld(targets []Target, held map[string][]string) error {
	alerts := map[string]bool{}

	for _, keys := range held {
		for _, k := range keys {
			alerts[k] = true
		}
	}

	for _, t := range targets {
		_, card := held[t.Key]
		if (t.Of == TargetCard && !card) || (t.Of == TargetAlert && !alerts[t.Key]) {
			return uierr.New("That card or alert isn't open on the Security tab any more.",
				fmt.Errorf("%w: %s %q is not open", ErrBadTarget, t.Of, t.Key))
		}
	}

	return nil
}

// checkSetAside refuses targets none of which is set aside now, by its own triage.
func (s *Service) checkSetAside(ctx context.Context, targets []Target) error {
	triage, err := s.listTriage(ctx)
	if err != nil {
		return err
	}

	now := s.now()

	for _, t := range targets {
		if _, ok := activeTriage(triage, t.Of, t.Key, now); ok {
			return nil
		}
	}

	return uierr.New("That isn't set aside any more, so there is nothing to bring back.",
		fmt.Errorf("%w: none of %d targets", ErrNotSetAside, len(targets)))
}

// triageKey is a card or an alert set aside.
type triageKey struct {
	of  TargetOf
	key string
}

// triageRow is how a card or an alert is set aside: snoozed until a time, or dismissed at
// one, and, for a card, the alerts it held then, which alone it sets aside.
type triageRow struct {
	snoozedUntil *time.Time
	dismissedAt  *time.Time
	held         map[string]bool
}

// covers reports whether the card's triage sets aside the alert key: one it held when it
// was set aside.
func (t triageRow) covers(key string) bool {
	return t.held[key]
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
		keys, decodeErr := store.DecodeJSON[[]string](r.Alerts)
		if decodeErr != nil {
			return nil, fmt.Errorf("read the alerts of %s %s set aside: %w", r.Target, r.Key, decodeErr)
		}

		held := make(map[string]bool, len(keys))
		for _, k := range keys {
			held[k] = true
		}

		out[triageKey{of: TargetOf(r.Target), key: r.Key}] = triageRow{
			snoozedUntil: r.SnoozedUntil, dismissedAt: r.DismissedAt, held: held,
		}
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
// alert none of keys, every stored alert's, keys any more, through q.
func pruneTriage(ctx context.Context, q *queries.Queries, keys []queries.ListAlertKeysRow, now time.Time) error {
	if _, err := q.PruneSnoozes(ctx, &now); err != nil {
		return fmt.Errorf("forget the snoozes that ended: %w", err)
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
