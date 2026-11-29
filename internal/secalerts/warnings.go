package secalerts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prefs/prefval"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The Security tab's page-level notices, each a list the last read couldn't list
// (Status.Unreadable), a kind refused for want of a scope (Status.Scopes), or a secret
// scanning list GitHub shows only to the repository's admins (Status.AdminOnly), can be
// hidden on this Mac (SetWarningsHidden). A hidden warning is kept by a key made of everything it says
// (its repository, list, how the read went, and GitHub's words; or its kind, scopes,
// command, and words), so one whose state changes says something else under another key and
// shows again; and the keys of warnings no longer raised are forgotten by each full or timed
// sweep (forgetHidden), so a list that read again and then failed the same way shows again
// too. The generic secrets' lists, read no more while their switch is off, keep their last
// read's warnings meanwhile, so turning the switch off forgets none of their keys. The keys
// are kept under KeyHiddenWarnings, which secalerts alone writes, as it writes the tab's
// order. While sample alerts stand in (StandIn), hiding is refused: the keys are the
// user's, and the warnings the samples'.

// KeyHiddenWarnings is the preference the hidden warnings' keys are kept under, a list of
// strings (prefval).
const KeyHiddenWarnings = "security.view.hiddenWarnings"

// maxWarningKey is the longest key a warning has: its kind's prefix and a hash's hex.
const maxWarningKey = 64

// MaxWarningKeys is the most warnings' keys one SetWarningsHidden hides or shows: well past
// every list of every repository in the largest set, so Show brings every warning hidden
// back at once.
const MaxWarningKeys = 20000

// Errors SetWarningsHidden returns.
var (
	// ErrBadWarning is returned for a warning's key that isn't one, or more keys than
	// MaxWarningKeys.
	ErrBadWarning = errors.New("not a warning's key")

	// ErrSampleWarning is returned for a warning hidden or shown while sample alerts stand
	// in for the user's own (StandIn): its warnings are the samples'.
	ErrSampleWarning = errors.New("a sample alert's warning, not one of the user's")
)

// warningKey is the key of a warning of kind made of parts: kind's prefix, then the first
// half of the SHA-256 of parts joined, in hex.
func warningKey(kind string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))

	return kind + ":" + hex.EncodeToString(sum[:16])
}

// unreadableKey is the key of u's warning: its repository, list, read, and words.
func unreadableKey(u Unreadable) string {
	return warningKey("unreadable", strings.ToLower(u.Owner+"/"+u.Name), string(u.List), string(u.Read), u.Problem)
}

// scopeKey is the key of p's warning: its kind, scopes, command, and words.
func scopeKey(p ScopeProblem) string {
	return warningKey("scope", string(p.Kind), strings.Join(p.Scopes, ","), p.Command, p.Problem)
}

// validWarningKey reports a key warningKey writes.
func validWarningKey(key string) bool {
	kind, sum, ok := strings.Cut(key, ":")
	if !ok || (kind != "unreadable" && kind != "scope") || len(key) > maxWarningKey || len(sum) != 32 {
		return false
	}

	_, err := hex.DecodeString(sum)

	return err == nil
}

// markHidden marks each of out's warnings whose key is in hidden, and counts them, and
// marks each list only admins see whose key is in hidden, which it leaves out of the count:
// that line is a note, never a warning.
func markHidden(out *Status, hidden map[string]bool) {
	for i := range out.AdminOnly {
		out.AdminOnly[i].Hidden = hidden[out.AdminOnly[i].Key]
	}

	for i := range out.Unreadable {
		if hidden[out.Unreadable[i].Key] {
			out.Unreadable[i].Hidden = true
			out.Hidden++
		}
	}

	for i := range out.Scopes {
		if hidden[out.Scopes[i].Key] {
			out.Scopes[i].Hidden = true
			out.Hidden++
		}
	}
}

// hiddenWarnings reads the keys of the warnings the user hid, by key; none when they can't
// be read, which is logged, so every warning shows.
func (s *Service) hiddenWarnings(ctx context.Context) map[string]bool {
	value, _, err := s.prefs.Get(ctx, KeyHiddenWarnings)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't read the Security tab's hidden warnings; showing every one", "error", err)
		}

		return map[string]bool{}
	}

	keys, _ := prefval.List[string](value)
	out := make(map[string]bool, len(keys))

	for _, k := range keys {
		out[k] = true
	}

	return out
}

// currentWarnings are the keys of the warnings the tab raises now, and of the lists only
// admins see, from the caps, by key, the generic secrets' lists' among them whether their
// switch is on or not: while it is off, they keep their last read's.
func (s *Service) currentWarnings(ctx context.Context) (map[string]bool, error) {
	caps, err := s.listCaps(ctx)
	if err != nil {
		return nil, err
	}

	st := emptyStatus()
	describeCaps(&st, caps, true)

	out := map[string]bool{}
	for _, u := range st.Unreadable {
		out[u.Key] = true
	}

	for _, u := range st.AdminOnly {
		out[u.Key] = true
	}

	for _, p := range st.Scopes {
		out[p.Key] = true
	}

	return out, nil
}

// SetWarningsHidden hides, or with hidden false shows again, the page-level notices with
// keys (Unreadable.Key, of a warning or of a list only admins see, and ScopeProblem.Key), on
// this Mac, writing the keys kept and reading them back in one transaction, and returns the
// status. A key no notice raised now has is left out, and the keys of notices no longer
// raised are forgotten with it. A key that isn't a notice's, more than MaxWarningKeys, and
// any while sample alerts stand in are refused, and nothing is stored. GitHub never hears.
func (s *Service) SetWarningsHidden(ctx context.Context, keys []string, hidden bool) (Status, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if len(keys) > MaxWarningKeys || slices.ContainsFunc(keys, func(k string) bool { return !validWarningKey(k) }) {
		return Status{}, uierr.New("That isn't a warning of the Security tab.", ErrBadWarning)
	}

	if s.sample {
		return Status{}, uierr.New("Hiding a warning is off on sample alerts: their warnings are samples, not yours.",
			ErrSampleWarning)
	}

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return s.status(ctx)
	}

	current, err := s.currentWarnings(ctx)
	if err != nil {
		return Status{}, err
	}

	if err = s.keepHidden(ctx, current, hiding(keys, hidden, current)); err != nil {
		return Status{}, err
	}

	return s.status(ctx)
}

// hiding is the change to the keys kept that hides keys, of current alone, or, with hidden
// false, shows them again.
func hiding(keys []string, hidden bool, current map[string]bool) func(kept map[string]bool) {
	return func(kept map[string]bool) {
		for _, k := range keys {
			if hidden && current[k] {
				kept[k] = true
			} else {
				delete(kept, k)
			}
		}
	}
}

// keepHidden rewrites the hidden warnings' keys in one transaction: those kept, of current
// alone, as change leaves them, read back. It writes nothing when they stay as they were.
func (s *Service) keepHidden(ctx context.Context, current map[string]bool, change func(kept map[string]bool)) error {
	err := store.InTx(ctx, s.prefsDB, func(tx *sql.Tx) error {
		p := s.prefs.WithTx(tx)

		value, _, err := p.Get(ctx, KeyHiddenWarnings)
		if err != nil {
			return err
		}

		was, _ := prefval.List[string](value)
		next := keptKeys(was, current, change)

		if slices.Equal(next, slices.Sorted(slices.Values(was))) {
			return nil
		}

		return setReadBack(ctx, p, KeyHiddenWarnings, prefval.EncodeList(next))
	})
	if err != nil {
		return fmt.Errorf("keep the Security tab's hidden warnings: %w", err)
	}

	return nil
}

// keptKeys are the keys of was that current holds, as change leaves them, in order.
func keptKeys(was []string, current map[string]bool, change func(kept map[string]bool)) []string {
	kept := map[string]bool{}

	for _, k := range was {
		if current[k] {
			kept[k] = true
		}
	}

	change(kept)

	return slices.Sorted(maps.Keys(kept))
}

// setReadBack writes value under key through p and reads it back, failing when it reads
// back otherwise.
func setReadBack(ctx context.Context, p *prefs.Store, key, value string) error {
	if err := p.Set(ctx, key, value); err != nil {
		return err
	}

	stored, _, err := p.Get(ctx, key)
	if err == nil && stored != value {
		err = fmt.Errorf("%w: kept %q", ErrBadWarning, stored)
	}

	return err
}

// forgetHidden forgets the keys of the hidden warnings the tab no longer raises, so one
// raised again, once its list read in between, shows again. A source standing in for the
// Config's own forgets none: the keys are the user's.
func (s *Service) forgetHidden(ctx context.Context) {
	if s.sample {
		return
	}

	current, err := s.currentWarnings(ctx)
	if err == nil {
		err = s.keepHidden(ctx, current, func(map[string]bool) {})
	}

	if err != nil && ctx.Err() == nil {
		s.logger.WarnContext(ctx, "couldn't forget the Security tab's hidden warnings no longer raised", "error", err)
	}
}
