package pane

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	// ErrNotInstalled is returned when Pane.app is in none of the folders looked in, or
	// when the shim reports Pane gone (exit 127).
	ErrNotInstalled = errors.New("the Pane app is not installed; install it from runpane.com")

	// ErrTooOld is wrapped by TooOldError.
	ErrTooOld = errors.New("the Pane app is too old; update Pane")

	// ErrNeverStarted is returned when the shim is missing: Pane writes it on its first
	// start, so Pane has never been started.
	ErrNeverStarted = errors.New("the Pane app has never been opened; open Pane once, then try again")

	// ErrNotRunning is returned when Pane is installed but not running.
	ErrNotRunning = errors.New("the Pane app is not running; open Pane and try again")

	// ErrNotResponding is returned when Pane is running but did not answer in time, or
	// closed the connection. After a write it means unconfirmed: Pane may still finish.
	ErrNotResponding = errors.New("the Pane app did not answer; wait a moment, or quit and reopen Pane")

	// ErrUnreadable is returned for an answer that is not valid JSON, not the shape
	// the command's result has, or that Pane itself says it could not read.
	ErrUnreadable = errors.New("the Pane app gave an answer this version can't read; update Pane or this app")

	// ErrConfigUnreadable is wrapped, beside ErrUnreadable, by ReadSettings for a Pane config
	// file it can't read: a link, over 1 MiB, or not one JSON object.
	ErrConfigUnreadable = errors.New("Pane's config file can't be read") //nolint:staticcheck // a product name opens the sentence

	// ErrAppUnreadable is wrapped, beside ErrUnreadable, by Locate for a Pane.app whose
	// Info.plist or version it can't read.
	ErrAppUnreadable = errors.New("Pane's Info.plist can't be read") //nolint:staticcheck // a product name opens the sentence

	// ErrBadID is returned for a pane or panel ID that does not have the shape of a
	// pane:// link's.
	ErrBadID = errors.New("not a pane or panel ID")

	// ErrAgentBusy is what a RefusedError of code agent-busy is too: an archive Pane refused
	// while an agent in the pane is mid-turn, or still counted as working, as Pane counts one
	// for a minute or two after it exits.
	ErrAgentBusy = errors.New("an agent in the pane is still busy")
)

// codeAgentBusy is the code of Pane's refusal to archive a pane whose agent is busy.
const codeAgentBusy = "agent-busy"

// TooOldError is returned for an installed Pane older than MinVersion.
type TooOldError struct {
	// Have is the installed version, as Info.plist writes it.
	Have string
}

// Error names the installed version and the oldest that works.
func (e TooOldError) Error() string {
	return fmt.Sprintf("Pane %s is too old, %s or newer is needed; update Pane", e.Have, MinVersion)
}

// Unwrap returns ErrTooOld.
func (TooOldError) Unwrap() error { return ErrTooOld }

// RefusedError is Pane saying no: an {ok:false} at the top, in an adopt's item, or an
// archive's blocked answer.
type RefusedError struct {
	// Code is Pane's code for the refusal, or "" when it gave none.
	Code string

	// Message is Pane's words for it.
	Message string
}

// Error returns Pane's message, or when it gave none, the reason its code stands for.
func (e RefusedError) Error() string {
	if e.Message == "" {
		return "Pane refused: " + reason(e.Code)
	}

	return "Pane refused: " + e.Message
}

// Is reports a refusal of code agent-busy as ErrAgentBusy.
func (e RefusedError) Is(target error) bool {
	return target == ErrAgentBusy && e.Code == codeAgentBusy
}

// reason words a refusal's code, for a refusal that came with no message.
func reason(code string) string {
	switch code {
	case codeAgentBusy:
		return "the agent in that pane is still finishing"
	case "unsent-input":
		return "a tab in that pane has input that was not sent"
	case "":
		return "no reason given"
	}

	return code
}

// HeldError is an adopt refused because a pane, archived or not, already holds the folder.
type HeldError struct {
	// PaneID is the holder's ID when the message names it in the one form it is read
	// from and the ID has a link's shape, else "".
	PaneID string

	refused RefusedError
}

// Error returns the refusal's message.
func (e HeldError) Error() string { return e.refused.Error() }

// Unwrap returns the RefusedError the adopt came back with.
func (e HeldError) Unwrap() error { return e.refused }

// heldPattern is the only text an archived holder's ID is read from.
var heldPattern = regexp.MustCompile(`already registered by pane ".*" \(([^()]*)\)`)

// held reports whether a refusal says a pane holds the folder, and which, if it can be read.
func held(r RefusedError) (HeldError, bool) {
	if !strings.Contains(strings.ToLower(r.Message), "already registered") {
		return HeldError{}, false
	}

	h := HeldError{refused: r}

	if m := heldPattern.FindStringSubmatch(r.Message); m != nil && ValidID(m[1]) {
		h.PaneID = m[1]
	}

	return h, true
}
