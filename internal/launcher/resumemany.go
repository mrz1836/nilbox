package launcher

import (
	"context"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/uierr"
)

// ResumeState is how one session of a ResumeMany came out.
type ResumeState string

// How a session of a ResumeMany came out.
const (
	// ResumeResumed is a session its terminal opened again, as Resume opens one.
	ResumeResumed ResumeState = "resumed"

	// ResumeNeedsYou is a session Resume held back for the user to confirm (a session
	// running in its folder, or the pull request's files), which ResumeMany never confirms:
	// the user resumes it from its card.
	ResumeNeedsYou ResumeState = "needsYou"

	// ResumeFailed is a session Resume refused or couldn't open, or one never tried because
	// the call was stopped first.
	ResumeFailed ResumeState = "failed"
)

// ResumeOutcome is how one session of a ResumeMany came out. Every field is a plain value.
type ResumeOutcome struct {
	// SessionID is the app's ID of the session asked for.
	SessionID string `json:"sessionId"`

	// State is how it came out.
	State ResumeState `json:"state"`

	// Message says why it needs the user or failed, in words, or, resumed, what its launch
	// worked around (LaunchResult.Notice), or "".
	Message string `json:"message"`

	// NewSessionID is the resumed session's own ID, or "" when it wasn't resumed.
	NewSessionID string `json:"newSessionId"`
}

// ResumeMany resumes the sessions ids, as the window's Resume of the sessions that ended
// together asks, through Resume, one at a time and in order: each with the access and
// placement the single Resume button gives it, its holds, the trust rule, and the outside
// contributor's limit checked again. One held back for a confirmation is NeedsYou with the
// hold in words and is never confirmed here; one refused or failing is Failed, in its own
// words, as is an ID the ledger doesn't hold, and neither is tried again; and the rest go on
// either way. One at a time keeps them from racing for the terminal, as two starts of a quit
// Pane would, and each takes no longer than its terminal's own open allows. Only the last
// brings a terminal that hosts launches forward. Each ID is resumed once, at its first
// place, and once ctx ends none more is tried. It returns one outcome per ID, never nil.
func (s *Service) ResumeMany(ctx context.Context, ids []string) ([]ResumeOutcome, error) {
	if s.ledger == nil {
		return nil, ErrNoLedger
	}

	ids = once(ids)
	out := make([]ResumeOutcome, 0, len(ids))

	for i, id := range ids {
		if ctx.Err() != nil {
			out = append(out, ResumeOutcome{SessionID: id, State: ResumeFailed, Message: "Stopped before it was resumed."})

			continue
		}

		res, err := s.resume(ctx, ResumeRequest{SessionID: id}, i < len(ids)-1)
		out = append(out, outcomeOf(id, res, err))
	}

	return out, nil
}

// once returns ids with each one kept at its first place alone.
func once(ids []string) []string {
	out := make([]string, 0, len(ids))

	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}

	return out
}

// outcomeOf is how Resume's answer for the session id came out.
func outcomeOf(id string, res LaunchResult, err error) ResumeOutcome {
	switch {
	case err != nil:
		return ResumeOutcome{SessionID: id, State: ResumeFailed, Message: uierr.Message(err)}
	case res.Hold != nil:
		return ResumeOutcome{SessionID: id, State: ResumeNeedsYou, Message: holdWords(res.Hold)}
	default:
		return ResumeOutcome{SessionID: id, State: ResumeResumed, Message: res.Notice, NewSessionID: res.SessionID}
	}
}

// holdWords says, for a resume held back, what holds it and where the user confirms it.
func holdWords(h *Hold) string {
	switch h.Reason {
	case HoldRunning:
		where := h.Worktree
		if where == "" {
			where = h.Dir
		}

		return "A session is already running in " + where + ". Resume this one from its card to start it beside " +
			"that one, or go to it."
	case HoldAgentFiles:
		files := make([]string, 0, len(h.Files))
		for _, f := range h.Files {
			files = append(files, f.Path)
		}

		return "This pull request changes agent configuration (" + strings.Join(files, ", ") + "). Resume it from " +
			"its card to look at the files first."
	case HoldDirty:
		return "Its worktree has uncommitted changes. Resume it from its card to go ahead."
	case HoldUnchecked:
	}

	return "Its files couldn't all be checked. Resume it from its card to look first."
}
