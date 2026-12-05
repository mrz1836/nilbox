package settings

import (
	"context"

	"github.com/mrz1836/nilbox/internal/prefs/prefval"
)

// KeyConfirmPosts is whether the window asks before a button posts to GitHub in the user's
// name: a review (an approval, a request for changes, or a comment), a comment on an issue,
// or telling a fix pass's author. The question says what the button does, on which pull
// request or issue, and the text it posts. A merge and a close ask either way, and show the
// text they post first while this is on; a nudge's own dialog already shows its text.
const KeyConfirmPosts = "review.confirmPosts"

// DefaultConfirmPosts is whether a fresh database asks.
const DefaultConfirmPosts = true

// SetConfirmPosts stores whether the window asks before a button posts to GitHub, and
// returns the settings with it.
func (s *Service) SetConfirmPosts(ctx context.Context, on bool) (Settings, error) {
	return s.save(ctx, setting(KeyConfirmPosts, prefval.EncodeBool(on)))
}
