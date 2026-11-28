package settings

import (
	"context"
	"fmt"
	"slices"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prefs/prefval"
)

// KeyMenuBar is whether the app shows its icon, with how many items need the user, in the
// menu bar; closing the window then keeps the app running there.
const KeyMenuBar = "ui.menuBar"

// DefaultMenuBar is the menu bar setting of a fresh database.
const DefaultMenuBar = true

// MenuBar returns whether the app shows its menu bar icon: the stored setting, or
// DefaultMenuBar when none is stored or the stored value cannot be read.
func (s *Service) MenuBar(ctx context.Context) (bool, error) {
	stored, _, err := s.prefs.Get(ctx, KeyMenuBar)
	if err != nil {
		return DefaultMenuBar, fmt.Errorf("read the menu bar setting: %w", err)
	}

	return prefval.Bool(stored, DefaultMenuBar), nil
}

// SetMenuBar stores whether the app shows its menu bar icon, and returns the settings
// with it. Once it is stored, an event.MenuBarChanged is emitted, so the desktop shell
// adds or removes the icon.
func (s *Service) SetMenuBar(ctx context.Context, on bool) (Settings, error) {
	out, err := s.save(ctx, setting(KeyMenuBar, prefval.EncodeBool(on)))
	if err != nil {
		return Settings{}, err
	}

	s.events.Emit(event.MenuBarChanged{On: on})

	return out, nil
}

// startOffBeforeBannersOn are the kinds whose banners start off that a backup knew before
// backups held bannersOn: the agent sessions' two. A file without bannersOn says nothing of
// any other kind that starts off, which an import leaves as it is.
func startOffBeforeBannersOn() []notifyprefs.Kind {
	return []notifyprefs.Kind{notifyprefs.KindSessionNeedsYou, notifyprefs.KindSessionFinished}
}

// startOffOn are the kinds whose banners start off that off, the kinds whose banners are
// off, leaves on: a backup's bannersOn.
func startOffOn(off []notifyprefs.Kind) []notifyprefs.Kind {
	out := []notifyprefs.Kind{}

	for _, kind := range notifyprefs.Kinds() {
		if !kind.DefaultOn() && !slices.Contains(off, kind) {
			out = append(out, kind)
		}
	}

	return out
}

// bannersField is the notification banners in a backup: bannersOff, the kinds whose
// banners are off, and bannersOn, the kinds whose banners start off and are on.
func (s *Service) bannersField() portableField {
	return portableField{
		label: "Notification banners", tells: tellsNothing,
		has: func(p Portable) bool { return p.BannersOff != nil || p.BannersOn != nil },
		check: func(ctx context.Context, p Portable) (map[string]string, error) {
			stored, err := s.prefs.GetMany(ctx, notifyprefs.KeyBannersOff, notifyprefs.KeyBannersOn)
			if err != nil {
				return nil, fmt.Errorf("read the notification settings: %w", err)
			}

			return checkBanners(p.BannersOff, p.BannersOn,
				notifyprefs.DecodeBannersOff(stored[notifyprefs.KeyBannersOff], stored[notifyprefs.KeyBannersOn]))
		},
	}
}

// checkBanners refuses a backup's banners that name a kind this build doesn't know, and
// returns the writes of both banner keys, which together say of every kind whether its
// banners are off, from off (bannersOff, nil when the file lacks it), on (bannersOn, nil
// when it lacks it), and current, the kinds off now. A kind that starts on is off when off
// lists it, and one that starts off is on when on lists it. A file without bannersOn, as an
// older build wrote, lists in off every kind it knew to be off: of the kinds that start off
// it knew the sessions' alone, and every other keeps its state; one without bannersOff
// leaves each kind that starts on as it is.
func checkBanners(off, on *[]notifyprefs.Kind, current []notifyprefs.Kind) (map[string]string, error) {
	for _, list := range []*[]notifyprefs.Kind{off, on} {
		if err := knownKinds(list); err != nil {
			return nil, err
		}
	}

	out := []notifyprefs.Kind{}

	for _, kind := range notifyprefs.Kinds() {
		if bannerOff(kind, off, on, current) {
			out = append(out, kind)
		}
	}

	storedOff, storedOn := notifyprefs.EncodeBanners(out)

	return map[string]string{notifyprefs.KeyBannersOff: storedOff, notifyprefs.KeyBannersOn: storedOn}, nil
}

// knownKinds refuses list, when there is one, should it name a kind this build doesn't know.
func knownKinds(list *[]notifyprefs.Kind) error {
	if list == nil {
		return nil
	}

	for _, kind := range *list {
		if !kind.Valid() {
			return fmt.Errorf("%w %q", notifyprefs.ErrUnknownKind, kind)
		}
	}

	return nil
}

// bannerOff reports whether kind's banners are off once a backup's off and on are
// imported over current, as checkBanners says.
func bannerOff(kind notifyprefs.Kind, off, on *[]notifyprefs.Kind, current []notifyprefs.Kind) bool {
	switch {
	case kind.DefaultOn() && off != nil:
		return slices.Contains(*off, kind)
	case kind.DefaultOn():
		return slices.Contains(current, kind)
	case on != nil:
		return !slices.Contains(*on, kind)
	case off != nil && slices.Contains(startOffBeforeBannersOn(), kind):
		return slices.Contains(*off, kind)
	default:
		return slices.Contains(current, kind)
	}
}

// SetNotificationBanner turns the banners of one kind of notification on or off (see the
// notify package for the kinds), and returns the settings with it. The notification
// history keeps every kind either way.
//
// A kind that starts on is stored in notifyprefs.KeyBannersOff once turned off, and one
// that starts off, such as the agent sessions' kinds, in notifyprefs.KeyBannersOn once
// turned on; both keys are written together.
func (s *Service) SetNotificationBanner(ctx context.Context, kind notifyprefs.Kind, on bool) (Settings, error) {
	return s.save(ctx, func(ctx context.Context, p *prefs.Store) error {
		stored, err := p.GetMany(ctx, notifyprefs.KeyBannersOff, notifyprefs.KeyBannersOn)
		if err != nil {
			return fmt.Errorf("read the notification settings: %w", err)
		}

		off, err := notifyprefs.SetBanner(
			notifyprefs.DecodeBannersOff(stored[notifyprefs.KeyBannersOff], stored[notifyprefs.KeyBannersOn]), kind, on,
		)
		if err != nil {
			return err
		}

		storedOff, storedOn := notifyprefs.EncodeBanners(off)

		err = p.SetMany(ctx, map[string]string{notifyprefs.KeyBannersOff: storedOff, notifyprefs.KeyBannersOn: storedOn})
		if err != nil {
			return fmt.Errorf("save the notification settings: %w", err)
		}

		return nil
	})
}
