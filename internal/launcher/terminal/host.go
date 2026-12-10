package terminal

import (
	"context"
	"errors"
)

// ErrHostUnavailable is wrapped by a Host's OpenLaunch error that holds for every launch
// until something outside the app changes, not for this launch's folder alone: the host
// isn't installed, is too old, won't start or answer, or refuses every launch as it is set
// up. A caller opening several launches stops at it.
var ErrHostUnavailable = errors.New("the terminal can't take a launch now")

// Host is a terminal that opens a launch itself: it needs the launch's folder, clone, and
// names, not just its script. Followed runs never go to a host (HostsLaunches).
type Host interface {
	Driver

	// Unset names variables every script the host runs must unset.
	Unset() []string

	// Command is what the host types to run the script.
	Command(script string) string

	// OpenLaunch runs the launch's script in the host.
	OpenLaunch(ctx context.Context, l Launch) (Opened, error)
}

// Launch is what a host needs to open a launch.
type Launch struct {
	// Script is the launch script's absolute path.
	Script string

	// Dir is the folder the launch runs in: the worktree, or the clone.
	Dir string

	// Clone is the clone's folder.
	Clone string

	// Agent is the agent's ID, for the host's own agent flag.
	Agent string

	// Repo is the repository's name, for the host's words.
	Repo string

	// Pane is the pane's name: "<repo> #<n>", or "<repo> · <prompt name>" for a repository's
	// launch. It holds names and numbers only.
	Pane string

	// Tab is the tab's title: "<Agent> · <prompt nickname>".
	Tab string

	// Focus brings the host forward; false for a routine's launch, and for each resume of
	// several at once but the last.
	Focus bool

	// Known is the newest Ref recorded for Dir, or "".
	Known string

	// Page is the item's github.com URL when the user asked to see it beside the agent,
	// else "".
	Page string
}

// Opened is what a host reports back.
type Opened struct {
	// Ref is the host's own locator for the tab, recorded on the session and handed back as
	// a later launch's Known. Its form is the host's (Pane's is PaneRef's, which core builds
	// and parses with ParsePaneRef); the launcher and the ledger only carry it.
	Ref string

	// Notice is a sentence for the launch's notice, or "".
	Notice string

	// Unconfirmed is set when the host may have opened the tab but didn't confirm it: it may
	// still open.
	Unconfirmed bool
}
