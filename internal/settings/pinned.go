package settings

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrz1836/nilbox/internal/prefs/prefval"
)

// The keys of the inbox's Pinned group, the one container at the top of the inbox that
// holds every pinned item of both lists. Its sort and its priority basis are part of the
// inbox order, which a backup holds; whether it is collapsed is the window's memory, which
// a backup never holds, like the lists'.
const (
	// KeyPinnedSort is how the Pinned group is sorted, one of the PinnedSort choices.
	KeyPinnedSort = "ui.pinned.sort"

	// KeyPriorityBasis is what the Pinned group's Priority sort ranks by, one of the
	// PriorityBasis choices.
	KeyPriorityBasis = "ui.pinned.priority"

	// KeyPinnedCollapsed is whether the user collapsed the Pinned group, "true" or "false".
	KeyPinnedCollapsed = "ui.pinned.collapsed"
)

// PinnedSort is how the inbox's Pinned group is sorted: its own order (items pinned
// themselves, the most recently pinned first, then those pinned with their repository or
// org, newest activity first), or by priority, repository, or kind, each stable over its
// own order.
type PinnedSort string

// The sorts the Pinned group can have.
const (
	PinnedSortRecent   PinnedSort = "recent"
	PinnedSortPriority PinnedSort = "priority"
	PinnedSortRepo     PinnedSort = "repo"
	PinnedSortKind     PinnedSort = "kind"
)

// PriorityBasis is what the Pinned group's Priority sort ranks by: whose move it is (the
// card's edge, from urgent to waiting), the item's priority labels (P0, "priority: high"),
// or the Priority field of its GitHub projects. Labels and the field fall back to whose
// move for ties, and put the items with neither last.
type PriorityBasis string

// The bases the Priority sort can rank by.
const (
	PriorityMove   PriorityBasis = "move"
	PriorityLabels PriorityBasis = "labels"
	PriorityField  PriorityBasis = "field"
)

// ErrInvalidPinnedSort is returned for a sort that is not one the Pinned group can have.
var ErrInvalidPinnedSort = errors.New("unknown Pinned sort")

// ErrInvalidPriorityBasis is returned for a basis that is not one the Priority sort can
// rank by.
var ErrInvalidPriorityBasis = errors.New("unknown priority basis")

// pinnedSorts is the Pinned group's sorts as a choice: a stored one that can't be read is
// the group's own order.
func pinnedSorts() choice[PinnedSort] {
	return choice[PinnedSort]{
		values:   []PinnedSort{PinnedSortRecent, PinnedSortPriority, PinnedSortRepo, PinnedSortKind},
		fallback: PinnedSortRecent, invalid: ErrInvalidPinnedSort,
	}
}

// priorityBases is the Priority sort's bases as a choice: a stored one that can't be read
// ranks by whose move it is.
func priorityBases() choice[PriorityBasis] {
	return choice[PriorityBasis]{
		values:   []PriorityBasis{PriorityMove, PriorityLabels, PriorityField},
		fallback: PriorityMove, invalid: ErrInvalidPriorityBasis,
	}
}

// pinnedOrderKeys returns the preferences the Pinned group's part of the inbox order
// reads.
func pinnedOrderKeys() []string {
	return []string{KeyPinnedSort, KeyPriorityBasis}
}

// SetPinnedSort stores how the inbox's Pinned group is sorted, and returns the settings
// with it.
func (s *Service) SetPinnedSort(ctx context.Context, sort PinnedSort) (Settings, error) {
	if err := pinnedSorts().check(sort); err != nil {
		return Settings{}, err
	}

	return s.save(ctx, setting(KeyPinnedSort, string(sort)))
}

// SetPriorityBasis stores what the Pinned group's Priority sort ranks by, and returns the
// settings with it.
func (s *Service) SetPriorityBasis(ctx context.Context, basis PriorityBasis) (Settings, error) {
	if err := priorityBases().check(basis); err != nil {
		return Settings{}, err
	}

	return s.save(ctx, setting(KeyPriorityBasis, string(basis)))
}

// PinnedCollapsed reports whether the user collapsed the inbox's Pinned group. It is open
// on a fresh database, and a stored value that is not a boolean counts as open.
func (s *Service) PinnedCollapsed(ctx context.Context) (bool, error) {
	raw, _, err := s.prefs.Get(ctx, KeyPinnedCollapsed)
	if err != nil {
		return false, fmt.Errorf("read whether the Pinned group is collapsed: %w", err)
	}

	return prefval.Bool(raw, false), nil
}

// SetPinnedCollapsed stores whether the inbox's Pinned group is collapsed, so the inbox
// opens the same way at the next launch, and returns the settings with it.
func (s *Service) SetPinnedCollapsed(ctx context.Context, collapsed bool) (Settings, error) {
	return s.save(ctx, setting(KeyPinnedCollapsed, prefval.EncodeBool(collapsed)))
}

// checkPinnedOrder refuses a Pinned sort or priority basis that isn't a choice, and
// returns the writes of the ones the order sets: an order from a backup made before the
// Pinned group leaves both out, and the user's own stay as they are.
func checkPinnedOrder(order InboxOrder) (map[string]string, error) {
	values := map[string]string{}

	if order.PinnedSort != "" {
		if err := pinnedSorts().check(order.PinnedSort); err != nil {
			return nil, err
		}

		values[KeyPinnedSort] = string(order.PinnedSort)
	}

	if order.PriorityBasis != "" {
		if err := priorityBases().check(order.PriorityBasis); err != nil {
			return nil, err
		}

		values[KeyPriorityBasis] = string(order.PriorityBasis)
	}

	return values, nil
}
