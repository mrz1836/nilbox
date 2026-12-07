package secalerts

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrz1836/nilbox/internal/uierr"
)

// The lens the Security tab shows its cards through, one choice for every list, which the
// user picks with the switch at the left of the tab's header and the app keeps across
// launches: a card per repository (LensRepo, the default), or a card per fix (LensFix). A
// view holds only its lens's cards, so its JSON never carries both.

// KeyLens is the preference the tab's lens is kept under. Secalerts alone writes it
// (SetLens); an unknown value reads as LensRepo.
const KeyLens = "security.view.lens"

// ErrUnknownLens is returned for a lens of the Security tab this build doesn't know.
var ErrUnknownLens = errors.New("unknown lens of the Security tab")

// lensOf is the tab's lens kept as value: LensRepo when none is kept, or one this build
// doesn't know.
func lensOf(value string) Lens {
	if lens := Lens(value); lens.Valid() {
		return lens
	}

	return LensRepo
}

// SetLens keeps lens as the Security tab's lens for every list, writing it and reading it
// back in one transaction, and returns the view in it. A lens this build doesn't know is
// refused, and nothing is stored.
func (s *Service) SetLens(ctx context.Context, lens Lens) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if !lens.Valid() {
		return View{}, uierr.New("Show the Security tab by repository or by fix.",
			fmt.Errorf("%w: %q", ErrUnknownLens, lens))
	}

	if err := s.keepChoice(ctx, KeyLens, string(lens), ErrUnknownLens); err != nil {
		return View{}, fmt.Errorf("keep the Security tab's lens: %w", err)
	}

	// The lens written is in the view's key, so this is a view built in it.
	b, err := s.built(ctx)

	return b.view, err
}

// OpenCards returns the Security tab's open cards by fix, in the Level order, whichever lens
// the window shows, and whether the switch is on: what the menu bar's Security group lists.
// It reads the view as last built while nothing it was built from changed, and asks GitHub
// nothing; the cards are shared with every read of the same build, so no caller changes one.
//
// It is a function, not a method, since the runtime binds every method of the Service to the
// window, which reads the view (Cards) instead.
func OpenCards(ctx context.Context, s *Service) (bool, []Card, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	b, err := s.built(ctx)

	return b.view.Enabled, b.byFix[placeOpen], err
}
