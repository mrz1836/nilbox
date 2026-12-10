package launcher

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/launcher/terminal"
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

	// ResumeRunning is a session whose conversation already runs again, or is opening, in
	// another session, so it isn't resumed twice.
	ResumeRunning ResumeState = "running"

	// ResumeFailed is a session Resume refused or couldn't open, or one never tried because
	// the call was stopped first or its terminal couldn't take a launch.
	ResumeFailed ResumeState = "failed"
)

// ResumeOutcome is how one session of a ResumeMany came out. Every field is a plain value.
type ResumeOutcome struct {
	// SessionID is the app's ID of the session asked for.
	SessionID string `json:"sessionId"`

	// State is how it came out.
	State ResumeState `json:"state"`

	// Message says why it needs the user, runs already, or failed, in words, or, resumed,
	// what its launch worked around (LaunchResult.Notice), or "".
	Message string `json:"message"`

	// NewSessionID is the resumed session's own ID, or "" when it wasn't resumed.
	NewSessionID string `json:"newSessionId"`
}

// stoppedWords is the outcome of a session never tried because the call was stopped first.
const stoppedWords = "Stopped before it was resumed."

// runningWords is the outcome of a session whose conversation already runs, or is opening,
// in another session.
const runningWords = "Its conversation is already running in another session, so it wasn't resumed again."

// opened is the session of a ResumeMany its terminal opened last, as far as the host told:
// its place among the IDs, its terminal, and the host's ref of its tab, "" for none.
type opened struct {
	at       int
	terminal terminal.ID
	ref      string
}

// ResumeMany resumes the sessions ids with s, as the window's Resume of the sessions that
// ended together asks, through Resume, one at a time and in order: each with the access and
// placement the single Resume button gives it, its holds, the trust rule, and the outside
// contributor's limit checked again. One held back for a confirmation is NeedsYou with the
// hold in words and is never confirmed here; one whose conversation already runs or opens in
// another session is Running; one refused or failing is Failed, in its own words, as is an ID
// the ledger doesn't hold; none is tried again, and the rest go on. A terminal that can't take
// a launch at all (terminal.ErrHostUnavailable: Pane not installed, too old, not starting or
// answering, or refusing every launch) stops it: that one and the rest are Failed in its
// words. One at a time keeps them from racing for the terminal, as two starts of a quit Pane
// would, and each takes no longer than its terminal's own open allows (Pane's PaneBudget).
// Each resume runs on a context ctx's end doesn't reach, so a session its terminal is opening
// is never cut off unrecorded; once ctx ends, the rest are Failed as stopped, untried. Only
// the last is opened bringing a host forward; when it didn't open, the last that did is
// brought forward after, unless the call was stopped. Each ID is resumed once, at its first
// place. It returns one outcome per ID, never nil.
func ResumeMany(ctx context.Context, s *Service, ids []string) ([]ResumeOutcome, error) {
	if s.ledger == nil {
		return nil, ErrNoLedger
	}

	ids = once(ids)
	out := make([]ResumeOutcome, 0, len(ids))
	last := opened{at: -1}
	unavailable := ""

	for i, id := range ids {
		switch {
		case unavailable != "":
			out = append(out, ResumeOutcome{SessionID: id, State: ResumeFailed, Message: unavailable})

			continue
		case ctx.Err() != nil:
			out = append(out, ResumeOutcome{SessionID: id, State: ResumeFailed, Message: stoppedWords})

			continue
		}

		res, tab, err := s.resume(context.WithoutCancel(ctx), ResumeRequest{SessionID: id}, i < len(ids)-1)
		if errors.Is(err, terminal.ErrHostUnavailable) {
			unavailable = uierr.Message(err)
		}

		if err == nil && res.Hold == nil {
			last = opened{at: i, terminal: res.Terminal, ref: tab.Ref}
		}

		out = append(out, outcomeOf(id, res, err))
	}

	s.showLast(ctx, last, len(ids))

	return out, nil
}

// showLast brings forward the tab of the session a ResumeMany opened last, when that one was
// opened without bringing its host forward (it wasn't the last ID, which didn't open) and its
// host reported where its tab is. Nothing is shown once the call was stopped, and a failure
// is only logged: every session is resumed by then.
func (s *Service) showLast(ctx context.Context, last opened, count int) {
	if last.at < 0 || last.at == count-1 || last.ref == "" || ctx.Err() != nil {
		return
	}

	if err := s.registry.Focus(ctx, last.terminal, terminal.Tab{Ref: last.ref}); err != nil {
		s.logger.WarnContext(ctx, "could not bring the last resumed session's tab forward", "error", err)
	}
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
	case errors.Is(err, ErrSessionRunning):
		return ResumeOutcome{SessionID: id, State: ResumeRunning, Message: runningWords}
	case err != nil:
		return ResumeOutcome{SessionID: id, State: ResumeFailed, Message: uierr.Message(err)}
	case res.Hold != nil:
		return ResumeOutcome{SessionID: id, State: ResumeNeedsYou, Message: holdWords(res.Hold)}
	default:
		return ResumeOutcome{SessionID: id, State: ResumeResumed, Message: res.Notice, NewSessionID: res.SessionID}
	}
}

// holdWords says, for a resume held back, what holds it and that its card resumes it.
func holdWords(h *Hold) string {
	switch h.Reason {
	case HoldRunning:
		where := h.Dir
		if h.Worktree != "" {
			where = "worktree " + h.Worktree
		}

		return "A session is already running in " + where + ". Open its card to resume this one beside it, or to " +
			"show that one."
	case HoldAgentFiles:
		files := make([]string, 0, len(h.Files))
		for _, f := range h.Files {
			files = append(files, f.Path)
		}

		return "This pull request changes agent configuration (" + strings.Join(files, ", ") + "). Open its card to " +
			"look at the files, then resume it."
	case HoldDirty:
		return "Its worktree has uncommitted changes. Open its card to resume it anyway."
	case HoldUnchecked:
	}

	return "Its files couldn't all be checked. Open its card to look first, then resume it."
}
