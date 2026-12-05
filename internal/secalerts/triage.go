package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/snooze"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The user's own triage of the Security tab, on this Mac alone: GitHub never hears of it,
// and an alert set aside here stays open there. A card set aside takes the alerts it holds
// then, which it records; an alert that joins it later brings the card back with it, and
// an alert set aside alone leaves the rest of its card where it was. A repository set aside
// takes every alert on it, those GitHub raises later too, on every card: one the user works
// in whose alerts aren't theirs to fix. The most specific triage wins: an alert's card's,
// while the card holds it, then its own, then its repository's. A snooze ends at its time
// on its own, and a restore, the undo of either, brings the card, the alert, or the
// repository back at once.

var (
	// ErrBadTarget is returned for a triage target that names no card, alert, or
	// repository.
	ErrBadTarget = errors.New("not a card, an alert, or a repository of the Security tab")

	// ErrNotSetAside is returned for a restore none of whose targets is set aside: it would
	// change nothing.
	ErrNotSetAside = errors.New("not set aside")
)

// Target is a card, an alert, or a repository to set aside or bring back, by its key as the
// view gives it (Card.Key, Alert.Key, Row.RepoKey, or Section.Repo).
type Target struct {
	Of  TargetOf `json:"of"`
	Key string   `json:"key"`
}

// setAside writes one target's triage through q at now: held is, for a card, the keys of
// the alerts it holds now, as JSON, and [] for an alert or a repository.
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
// a card, an alert, or a repository with an alert open now, so no triage is kept of one the
// tab never showed, as a sample alert a build from source showed before its own were put
// back (StandIn).
func (s *Service) triage(ctx context.Context, what string, targets []Target, stored bool, set setAside) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	targets, err := checkTargets(targets)
	if err != nil {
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

	// The triage written is in the view's key, so this is a view built after the write,
	// never one a read started before it was building.
	b, err := s.built(ctx)
	if err != nil {
		return View{}, err
	}

	s.events.Emit(event.SecurityUpdated{Open: b.counts.open, Cards: b.counts.cards, Badge: b.counts.badge})

	return b.view, nil
}

// writeTriage applies set to each of targets through q at now, each card with the alerts
// held says it holds.
func writeTriage(ctx context.Context, q *queries.Queries, targets []Target, held openNow, set setAside, now time.Time) error {
	for _, t := range targets {
		keys := []string{}
		if t.Of == TargetCard {
			keys = nonNil(held.cards[t.Key])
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

// openNow is what a triage can set aside now: the keys of the open alerts on each card, by
// the card's key, those alerts' keys, and the repositories with an alert open, by their
// keys.
type openNow struct {
	cards  map[string][]string
	alerts map[string]bool
	repos  map[string]bool
}

// holds reports whether t names a card, an alert, or a repository with an alert open now.
func (o openNow) holds(t Target) bool {
	switch t.Of {
	case TargetCard:
		_, ok := o.cards[t.Key]

		return ok
	case TargetAlert:
		return o.alerts[t.Key]
	case TargetRepo:
		return o.repos[t.Key]
	default:
		return false
	}
}

// heldAlerts returns what is open now, the generic secrets' alerts included whether their
// switch is on or not.
func (s *Service) heldAlerts(ctx context.Context) (openNow, error) {
	alerts, err := s.shownAlerts(ctx, securityprefs.Config{GenericSecrets: true})
	if err != nil {
		return openNow{}, err
	}

	out := openNow{cards: map[string][]string{}, alerts: map[string]bool{}, repos: map[string]bool{}}
	for _, a := range alerts {
		out.cards[a.cardKey()] = append(out.cards[a.cardKey()], a.key())
		out.alerts[a.key()], out.repos[a.repoKey()] = true, true
	}

	return out, nil
}

// checkTargets refuses no targets, more than MaxTargets, and one checkTarget refuses, and
// returns targets as checkTarget leaves each.
func checkTargets(targets []Target) ([]Target, error) {
	if len(targets) == 0 || len(targets) > MaxTargets {
		return nil, uierr.New(fmt.Sprintf("Choose 1 to %d cards or alerts.", MaxTargets),
			fmt.Errorf("%w: %d targets", ErrBadTarget, len(targets)))
	}

	out := make([]Target, 0, len(targets))

	for _, t := range targets {
		checked, err := checkTarget(t)
		if err != nil {
			return nil, err
		}

		out = append(out, checked)
	}

	return out, nil
}

// checkTarget refuses a target that names no card, alert, or repository, and a repository
// whose name can't be one, and returns t with a repository's key as repo.Name's Key writes
// it.
func checkTarget(t Target) (Target, error) {
	if !t.Of.Valid() || t.Key == "" {
		return Target{}, uierr.New("That card or alert isn't on the Security tab.",
			fmt.Errorf("%w: %q %q", ErrBadTarget, t.Of, t.Key))
	}

	if t.Of != TargetRepo {
		return t, nil
	}

	r, err := repo.Parse(t.Key)
	if err != nil {
		return Target{}, uierr.New("That repository isn't on the Security tab.", fmt.Errorf("%w: %w", ErrBadTarget, err))
	}

	return Target{Of: TargetRepo, Key: r.Key()}, nil
}

// checkHeld refuses a target that names no card, alert, or repository with an alert open
// now, by held.
func checkHeld(targets []Target, held openNow) error {
	for _, t := range targets {
		if !held.holds(t) {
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

// triageKey is a card, an alert, or a repository set aside.
type triageKey struct {
	of  TargetOf
	key string
}

// triageRow is how a card, an alert, or a repository is set aside: snoozed until a time, or
// dismissed at one, and, for a card, the alerts it held then, which alone it sets aside.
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

// listTriage reads every card, alert, and repository set aside.
func (s *Service) listTriage(ctx context.Context) (map[triageKey]triageRow, error) {
	rows, err := s.q.ListTriage(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the triage of the security alerts: %w", err)
	}

	return decodeTriage(rows)
}

// decodeTriage decodes rows, every card, alert, and repository set aside.
func decodeTriage(rows []queries.SecurityTriage) (map[triageKey]triageRow, error) {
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

// activeTriage returns how the card, alert, or repository key is set aside at now:
// dismissed, or snoozed until a time still to come.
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

// pruneTriage forgets the snoozes that have ended at now, the triage of every card and
// alert none of keys, every stored alert's, keys any more, and that of every repository
// that neither the sweep follows (followed, by key) nor has a stored alert, through q: a
// repository the sweep still reads keeps its triage while none is open, for the alerts
// GitHub raises there later.
func pruneTriage(
	ctx context.Context, q *queries.Queries, keys []queries.ListAlertKeysRow, followed map[string]bool, now time.Time,
) error {
	if _, err := q.PruneSnoozes(ctx, &now); err != nil {
		return fmt.Errorf("forget the snoozes that ended: %w", err)
	}

	live := map[triageKey]bool{}

	for key := range followed {
		live[triageKey{of: TargetRepo, key: key}] = true
	}

	for _, k := range keys {
		r := repoOf(k.RepoOwner, k.RepoName)
		live[triageKey{of: TargetAlert, key: alertKey(Kind(k.Kind), r, int(k.Number))}] = true
		live[triageKey{of: TargetCard, key: cardKey(Kind(k.Kind), k.GroupKey, r, int(k.Number))}] = true
		live[triageKey{of: TargetRepo, key: r.Key()}] = true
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
