package settings

import (
	"context"

	"github.com/mrz1836/nilbox/internal/prefs/prefval"
)

// KeyFixTellAuthor is whether a fix pass on a teammate's pull request tells its author on
// GitHub, unless its launch says otherwise: the comment the app posts as the review starts,
// saying the user is reviewing, and the checklist it keeps in the pull request's
// description once the agent starts fixing. The launch options'
// "Tell the author on GitHub" box starts from it, and a launch that names no choice, as the
// card's button's, follows it (launcher.LaunchRequest.TellAuthor). An outside contributor's
// pull request is told only when its launch's box is ticked, whatever it says.
const KeyFixTellAuthor = "review.fixTellAuthor"

// DefaultFixTellAuthor is whether a fresh database tells the author.
const DefaultFixTellAuthor = true

// SetFixTellAuthor stores whether a fix pass tells its pull request's author on GitHub
// unless its launch says otherwise, and returns the settings with it.
func (s *Service) SetFixTellAuthor(ctx context.Context, on bool) (Settings, error) {
	return s.save(ctx, setting(KeyFixTellAuthor, prefval.EncodeBool(on)))
}
