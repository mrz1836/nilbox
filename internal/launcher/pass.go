package launcher

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
)

// PassRecorder records each fix pass a launch starts, a launch on a pull request whose
// prompt asks its agent for a fix list (fixlist.InPrompt), so the app follows the pass from
// then on. The app adapts the fix passes' service to it, so the launcher never imports it.
// The name keeps it apart from FixRecorder, a security alert's fix.
type PassRecorder interface {
	RecordPass(ctx context.Context, pass StartedPass) error
}

// StartedPass is a fix pass whose session started. Every field is a plain value.
type StartedPass struct {
	// SessionID is the ID the launch minted for its session.
	SessionID string

	// ItemID is the pull request, Repo its repository, and Number its number.
	ItemID int64
	Repo   repo.Name
	Number int

	// Head is the pull request's head commit the launch started at: the one whose files it
	// checked, else the one the last refresh read, or "".
	Head string

	// Dir is the folder the session runs in: the item's worktree, or the clone.
	Dir string

	// Writes reports a session that may change files: its access doesn't only plan.
	Writes bool

	// Tell reports that the launch asked to tell the author on GitHub (LaunchRequest.TellAuthor).
	Tell bool

	// Bot and Own report a pull request a bot opened, and one the user opened.
	Bot bool
	Own bool

	// At is when it started.
	At time.Time
}

// recordPass records the fix pass the planned launch p started as the session ref names,
// at at, through the PassRecorder: a launch on a pull request whose prompt asks for a fix
// list. It runs on a context the call's own cancel never reaches, and tries twice; a pass it
// couldn't record only goes unfollowed, so a failure is logged rather than returned.
func (s *Service) recordPass(ctx context.Context, p planned, ref sessionRef, at time.Time) {
	if s.passes == nil || p.row.Kind != item.KindPR || !fixlist.InPrompt(p.prompt) {
		return
	}

	viewer, err := s.items.ViewerLogin(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "could not read the signed-in account for a fix pass", "error", err)
	}

	pass := StartedPass{
		SessionID: ref.id, ItemID: p.row.ID, Repo: p.row.repo(), Number: p.row.Number,
		Head: cmp.Or(p.checkedHead(), strings.ToLower(p.row.HeadOID)), Dir: p.plan.Dir,
		Writes: !p.plan.access.Plans(), Tell: p.tell, Bot: p.row.author().IsBot(),
		Own: viewer != "" && strings.EqualFold(viewer, p.row.AuthorLogin), At: at,
	}

	record := context.WithoutCancel(ctx)

	err = s.passes.RecordPass(record, pass)
	if err != nil {
		err = s.passes.RecordPass(record, pass)
	}

	if err != nil {
		s.logger.WarnContext(ctx, "could not record the fix pass", "item", p.row.ID, "error", err)
	}
}
