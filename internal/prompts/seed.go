package prompts

import (
	"context"
	"fmt"
	"slices"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// Seed adds each starter prompt this build ships that was never added before, and makes
// the review and work-on-issue starters the default prompts, each starter reply the
// default reply for its slot, and each starter for security alerts the default for the
// kinds of alert it covers, where no default is set yet.
// A starter that was added once is never added again, so one the user deleted stays
// deleted. A starter whose nickname is taken gets a free one. The starters for security
// alerts wait for the Security tab (securityprefs.KeyEnabled): while it is off they are left
// out and unrecorded, so the library of someone who never turns it on holds none, and a
// file it writes stays one an older build reads (see Bundle.Version); SeedSecurity adds them
// once it is on. It then gives each copy of a starter whose text is still one of the
// starter's earlier texts the text this build ships (Starter.Earlier), keeping the copy's
// title, nickname, and settings, and fills each situation's slot never filled before (see
// seedSlots). First it gives a UUID to every prompt without one, as a build from before
// UUIDs inserts them. It does all of it or, when a write fails, none.
func Seed(ctx context.Context, s *Store) error {
	_, err := seed(ctx, s)

	return err
}

// SeedSecurity runs Seed once the user turns the Security tab on, so the starters for
// security alerts it left out are added then, and, when it added any, writes the copy of
// the library beside the database and tells Config.Changed, as any change to the library
// does. Core runs it on the switch's change.
func SeedSecurity(ctx context.Context, s *Service) error {
	added, err := seed(ctx, s.store)
	if err != nil {
		return err
	}

	if added > 0 {
		s.saved(ctx)
	}

	return nil
}

// seed is Seed, returning how many starters it added.
func seed(ctx context.Context, s *Store) (int, error) {
	added := 0

	err := s.inTx(ctx, func(st *Store) error {
		if _, err := st.giveUUIDs(ctx); err != nil {
			return err
		}

		seeded, err := st.seeded(ctx)
		if err != nil {
			return err
		}

		before := len(seeded)

		if seeded, err = seedMissing(ctx, st, seeded); err != nil {
			return err
		}

		if err = st.setSeeded(ctx, seeded); err != nil {
			return err
		}

		added = len(seeded) - before

		if err = refreshStarters(ctx, st); err != nil {
			return err
		}

		return seedSlots(ctx, st)
	})

	return added, err
}

// seedSlots fills each situation's slot that was never filled before, once, in a new
// library and in one that had its starters before the slot existed alike: a slot with no
// default gets the library's copy of the slot's starter (DefaultSlot.starter), when it
// holds one that fits, and the slot is recorded as filled either way. So a slot the user
// cleared, or whose starter they deleted, is left as they left it, and a pull request in
// that situation launches with the prompt it would have anyway.
func seedSlots(ctx context.Context, st *Store) error {
	filled, err := st.seededSlots(ctx)
	if err != nil {
		return err
	}

	var fill []DefaultSlot

	for _, slot := range situationSlots() {
		if !slices.Contains(filled, string(slot)) {
			fill = append(fill, slot)
		}
	}

	if len(fill) == 0 {
		return nil
	}

	lib, err := st.Library(ctx)
	if err != nil {
		return err
	}

	for _, slot := range fill {
		if err = fillSlot(ctx, st, lib, slot); err != nil {
			return err
		}

		filled = append(filled, string(slot))
	}

	return st.setSeededSlots(ctx, filled)
}

// fillSlot makes the library's copy of slot's starter the slot's default, when lib holds
// one that fits and the slot has none.
func fillSlot(ctx context.Context, st *Store, lib Library, slot DefaultSlot) error {
	p, ok := slotStarterCopy(lib.Prompts, slot)
	if !ok || lib.Defaults.Slot(slot) != 0 {
		return nil
	}

	if err := st.setSituationDefault(ctx, slot, p.ID); err != nil {
		return fmt.Errorf("make %q %s: %w", p.Nickname, slot.describe(), err)
	}

	return nil
}

// slotStarterCopy returns the first of all, by nickname, that came from slot's starter and fits
// slot, and whether there is one.
func slotStarterCopy(all []Prompt, slot DefaultSlot) (Prompt, bool) {
	for _, p := range all {
		if p.StarterKey != "" && p.StarterKey == slot.starter() && slot.fits(p) {
			return p, true
		}
	}

	return Prompt{}, false
}

// refreshStarters gives every stored copy of a starter whose text is still one of the
// starter's earlier texts the text this build ships, and every one whose title and
// nickname are still a pair the starter shipped its names now (upToDate), unless another
// prompt has the nickname, which leaves the copy's names as they are. The copy's settings,
// and a title or nickname the user changed, stay.
func refreshStarters(ctx context.Context, st *Store) error {
	all, err := st.All(ctx)
	if err != nil {
		return err
	}

	for _, p := range all {
		current, changed, refreshErr := refreshed(ctx, st, p)
		if refreshErr != nil {
			return refreshErr
		}

		if !changed {
			continue
		}

		if err = st.update(ctx, p.ID, current); err != nil {
			return fmt.Errorf("bring the %q starter prompt up to date: %w", p.Nickname, err)
		}
	}

	return nil
}

// refreshed returns the stored copy p brought up to date (upToDate), keeping its own title
// and nickname when another prompt has the nickname it would take, and reports whether
// anything changed.
func refreshed(ctx context.Context, st *Store, p Prompt) (Prompt, bool, error) {
	current, ok := upToDate(p)
	if !ok {
		return p, false, nil
	}

	if current.Nickname != p.Nickname {
		taken, err := st.nicknameTaken(ctx, p.ID, current.Nickname)
		if err != nil {
			return p, false, err
		}

		if taken {
			current.Name, current.Nickname = p.Name, p.Nickname
		}
	}

	return current, current.Body != p.Body || current.Name != p.Name || current.Nickname != p.Nickname, nil
}

// seedMissing adds every starter not in seeded and returns seeded with their keys: the
// starters for security alerts only while the Security tab is on.
func seedMissing(ctx context.Context, st *Store, seeded []string) ([]string, error) {
	defaults, err := st.storedDefaults(ctx)
	if err != nil {
		return nil, err
	}

	security, err := st.securityOn(ctx)
	if err != nil {
		return nil, err
	}

	for _, starter := range Starters() {
		if slices.Contains(seeded, starter.Key) || (starter.AppliesTo == AppliesToAlert && !security) {
			continue
		}

		if err = seedStarter(ctx, st, starter, defaults); err != nil {
			return nil, err
		}

		seeded = append(seeded, starter.Key)
	}

	return seeded, nil
}

// seedStarter adds one starter, and makes it the default for its kind when it is the
// review or work-on-issue starter and no default is set, the default reply for its slot
// when that slot has none, or, for a starter for security alerts, the default for each kind
// of alert it covers that has none, but a batch's (UsesFixUnits), which fixes many alerts at
// once and is never a fix of one alert's default.
func seedStarter(ctx context.Context, st *Store, starter Starter, defaults DefaultPrompts) error {
	nickname, err := st.freeNickname(ctx, starter.Nickname)
	if err != nil {
		return err
	}

	in := starter.input()
	in.Nickname = nickname

	p := fromInput(in, agent.Checked{Models: starter.Models, Args: starter.ExtraArgs})
	p.StarterKey = starter.Key

	id, err := st.insert(ctx, p)
	if err != nil {
		return fmt.Errorf("add the %q starter prompt: %w", starter.Name, err)
	}

	switch {
	case starter.Key == StarterReviewPR && defaults.PR == 0:
		return st.setDefault(ctx, item.KindPR, id)
	case starter.Key == StarterWorkOnIssue && defaults.Issue == 0:
		return st.setDefault(ctx, item.KindIssue, id)
	case starter.Slot != "" && defaults.Replies.For(starter.Slot) == 0:
		return st.setReplyDefault(ctx, starter.Slot, id)
	case starter.AppliesTo == AppliesToAlert:
		return seedAlertDefaults(ctx, st, starter, defaults.Alerts, id)
	default:
		return nil
	}
}

// seedAlertDefaults makes the prompt with id, a copy of starter, the default for each kind
// of alert starter covers whose stored default in stored is none, unless it is a batch's
// (UsesFixUnits), which no kind takes as its default unasked.
func seedAlertDefaults(ctx context.Context, st *Store, starter Starter, stored AlertDefaults, id int64) error {
	if UsesFixUnits(starter.Body) {
		return nil
	}

	for _, kind := range starter.AlertKinds {
		if stored.For(kind) != 0 {
			continue
		}

		if err := st.setAlertDefault(ctx, kind, id); err != nil {
			return err
		}
	}

	return nil
}

// securityOn reports whether the Security tab is on (securityprefs.KeyEnabled), which the
// starters for security alerts wait for. A value its setter would refuse counts as off, as
// securityprefs reads it.
func (s *Store) securityOn(ctx context.Context) (bool, error) {
	values, err := s.prefs.GetMany(ctx, securityprefs.KeyEnabled)
	if err != nil {
		return false, fmt.Errorf("read whether the Security tab is on: %w", err)
	}

	return securityprefs.Decode(values).Enabled, nil
}
