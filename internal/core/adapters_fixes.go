package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/fixes"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// errNoComment is a comment GitHub answered for with nothing to record.
var errNoComment = errors.New("GitHub posted the comment but sent nothing back")

// fixSessions adapts the sessions' ledger and service to fixes.Sessions: a pass is
// followed through the sessions the app follows, and reads its list from the agent's own
// files through sessions.WholeWords.
type fixSessions struct {
	ledger  *sessions.Ledger
	service *sessions.Service
}

// Session returns the session with id as the ledger holds it, and false once it doesn't.
func (s fixSessions) Session(ctx context.Context, id string) (fixes.Session, bool, error) {
	r, err := s.ledger.Get(ctx, id)

	switch {
	case errors.Is(err, sessions.ErrNotFound):
		return fixes.Session{}, false, nil
	case err != nil:
		return fixes.Session{}, false, err
	}

	return fixes.Session{
		Working: r.State == sessions.StateWorking, Ended: !r.State.Live(), LastMessage: r.LastMessage,
	}, true, nil
}

// ResumedBy returns the newest session that resumed the one with id.
func (s fixSessions) ResumedBy(ctx context.Context, id string) (string, bool, error) {
	return s.ledger.ResumedBy(ctx, id)
}

// LastWords returns what the session with id last said, whole, however long, so a list at
// the start of a long message is read all the same; partial reports the ledger's start,
// when the agent's files can't be read.
func (s fixSessions) LastWords(ctx context.Context, id string) (string, bool, error) {
	words, err := sessions.WholeWords(ctx, s.service, id)

	return words.Text, words.Partial, err
}

// fixPulls adapts the inbox's store to fixes.Pulls: a pull request's head as the inbox last
// read it.
type fixPulls struct {
	store *inbox.Store
}

// Head returns the item's head commit as the inbox last read it, or "".
func (p fixPulls) Head(ctx context.Context, itemID int64) (string, error) {
	items, err := p.store.LaunchItems(ctx, []int64{itemID})
	if err != nil || len(items) == 0 {
		return "", err
	}

	return items[0].HeadOID, nil
}

// fixGit adapts gitread's allowlisted reads to fixes.Git.
type fixGit struct {
	git *gitread.Git
}

// Head returns the commit checked out in dir.
func (g fixGit) Head(ctx context.Context, dir string) (string, error) {
	return g.git.Head(ctx, dir)
}

// IsAncestor reports whether oid is of, or an ancestor of it, in dir.
func (g fixGit) IsAncestor(ctx context.Context, dir, oid, of string) (bool, error) {
	return g.git.IsAncestor(ctx, dir, oid, of)
}

// fixClient is what a fix pass's telling asks GitHub: its comment, and its read and edit of
// the description. The GitHub client is one.
type fixClient interface {
	AddComment(ctx context.Context, tok github.Token, ref item.Ref, body string) (*github.Comment, error)
	FetchPullBody(ctx context.Context, tok github.Token, id string) (*github.PullBody, error)
	EditPullBody(ctx context.Context, tok github.Token, ref item.Ref, body string) (time.Time, error)
}

// fixGitHub adapts the inbox's Actor, the GitHub client, and the user's fix-started reply
// to fixes.GitHub: a pass tells its pull request's author on the inbox's footing (the item's
// lock, and a token of the account whose inbox is shown), and its requests count as the fix
// passes' share of the API budget (github.PurposeFixes).
type fixGitHub struct {
	actor   *inbox.Actor
	client  fixClient
	replies replyFiller
}

// Tell posts the comment, when telling asks for one and the user chose a fix-started reply
// (fixes.Told.NoReply when they chose none), after one read of the pull request
// (readBefore), then writes the section, when telling holds one, into the description as
// GitHub holds it right before (writeSection), each under the inbox's Actor, which keeps
// the item read through them only when that first read found nothing the user hadn't seen.
// A telling with nothing to write asks GitHub nothing. A refusal that trying again won't
// change is fixes.ErrRefused (fixRefused).
func (g fixGitHub) Tell(ctx context.Context, itemID int64, telling fixes.Telling) (fixes.Told, error) {
	ctx = github.WithPurpose(ctx, github.PurposeFixes)

	t := &fixTelling{g: g, telling: telling}

	if telling.Comment {
		var err error
		if t.comment, err = g.replies.fixStarted(ctx, itemID); err != nil {
			return fixes.Told{}, err
		}

		t.told.NoReply = t.comment == ""
	}

	if t.comment == "" && telling.Section == "" {
		return t.told, nil // nothing to write: GitHub isn't asked
	}

	err := g.actor.Tell(ctx, itemID, t.run)

	return t.told, fixRefused(err)
}

// fixTelling is one telling under way, which keeps what GitHub made of it across the
// Actor's tries: a token GitHub refuses is borrowed again, and the try that follows repeats
// no step the first one made, so the comment is never posted twice.
type fixTelling struct {
	g       fixGitHub
	telling fixes.Telling

	// comment is the comment to post, "" for none.
	comment string

	// before is the pull request's last activity as GitHub read it before the comment,
	// zero until read: read once across the tries.
	before time.Time

	// told is what GitHub made of it so far.
	told fixes.Told
}

// run makes the steps of the telling no try made yet, with tok, on pr, and reports what
// GitHub made of them for the inbox to record, with the pull request's last activity right
// before the first of them (inbox.Told.Before): read before the comment (readBefore), else
// by the read right before the section's edit.
func (t *fixTelling) run(ctx context.Context, tok github.Token, pr inbox.PullTarget) (inbox.Told, error) {
	var did inbox.Told

	if t.comment != "" && t.told.CommentID == 0 {
		if err := t.readBefore(ctx, tok, pr); err != nil {
			return did, err
		}

		did.Before = t.before

		posted, err := t.post(ctx, tok, pr)
		if err != nil {
			return did, err
		}

		// One on an advisory's private fork went on the advisory (github.Client.AddComment), so
		// the pull request has no comment of the user's for the inbox to count.
		_, _, onAdvisory := pr.Ref.Repo.Advisory()
		did.Commented, did.CommentedAt = !onAdvisory, posted.CreatedAt
	}

	if t.telling.Section == "" || t.told.Section != fixes.SectionNone {
		return did, nil
	}

	written, err := t.g.writeSection(ctx, tok, pr, t.telling)
	t.told.Section, did.Edited, did.EditedAt = written.section, written.edited, written.at

	if did.Before.IsZero() {
		did.Before = written.before
	}

	return did, err
}

// readBefore reads pr before the comment, once across the telling's tries: its last
// activity, which tells the inbox whether anything the user hasn't seen happened since it
// last read the pull request, and whether it is still open, so no comment goes on one
// merged, closed, or gone since (fixes.ErrRefused). It costs one GraphQL point a pass.
func (t *fixTelling) readBefore(ctx context.Context, tok github.Token, pr inbox.PullTarget) error {
	if !t.before.IsZero() {
		return nil
	}

	body, err := t.g.client.FetchPullBody(ctx, tok, pr.NodeID)
	if err == nil {
		err = closedRefusal(pr.Ref, body)
	}

	if err != nil {
		return err
	}

	t.before = body.UpdatedAt

	return nil
}

// post posts the comment on pr, and keeps what GitHub answered.
func (t *fixTelling) post(ctx context.Context, tok github.Token, pr inbox.PullTarget) (*github.Comment, error) {
	posted, err := t.g.client.AddComment(ctx, tok, pr.Ref, t.comment)

	switch {
	case err != nil:
		return nil, err
	case posted == nil:
		return nil, fmt.Errorf("comment on %s: %w", pr.Ref, errNoComment)
	}

	t.told.CommentID, t.told.CommentURL, t.told.CommentedAt = posted.ID, posted.URL, posted.CreatedAt

	return posted, nil
}

// sectionWrite is what writeSection made of a section: what became of it, whether GitHub
// changed the description, at at (zero when it didn't say), and the pull request's last
// activity as the read before the edit found it, before.
type sectionWrite struct {
	section fixes.Section
	edited  bool
	at      time.Time
	before  time.Time
}

// writeSection writes telling's section into the description of pr as GitHub holds it
// right before (one point to read it), in place of the section there, or after the author's
// text on the pass's first write, with one edit, and none when the description already
// holds it as it would be. A description whose section the author removed, or whose markers
// are damaged, is left alone (sectionFound). GitHub takes no version to pin the edit to, so
// the read right before keeps the window in which an edit of the author's could be lost to
// milliseconds.
func (g fixGitHub) writeSection(
	ctx context.Context, tok github.Token, pr inbox.PullTarget, telling fixes.Telling,
) (sectionWrite, error) {
	body, err := g.client.FetchPullBody(ctx, tok, pr.NodeID)
	if err == nil {
		err = editRefusal(pr.Ref, body)
	}

	if err != nil {
		return sectionWrite{}, err
	}

	if left, ok := sectionLeft(body.Body, telling.Append); ok {
		return sectionWrite{section: left, before: body.UpdatedAt}, nil
	}

	updated, err := fixlist.ReplaceSection(body.Body, telling.Section)
	if err != nil {
		return sectionWrite{}, uierr.New(
			fmt.Sprintf("The description of %s would be longer than GitHub takes with the list in it.", pr.Ref),
			fmt.Errorf("%w: %w", fixes.ErrRefused, err),
		)
	}

	if updated == body.Body {
		return sectionWrite{section: fixes.SectionWritten, before: body.UpdatedAt}, nil
	}

	at, err := g.client.EditPullBody(ctx, tok, pr.Ref, updated)
	if err != nil {
		return sectionWrite{}, err
	}

	return sectionWrite{section: fixes.SectionWritten, edited: true, at: at, before: body.UpdatedAt}, nil
}

// errClosedSince is a telling refused because its pull request is merged, closed, or gone
// since the inbox last read it: trying again won't change it (fixes.ErrRefused), and the
// pass is over (fixes.ErrClosed).
var errClosedSince = fmt.Errorf("%w: %w", fixes.ErrRefused, fixes.ErrClosed)

// closedRefusal says why nothing goes to the pull request ref, as GitHub read it, body:
// merged, closed, or gone (errClosedSince); nil while it is open.
func closedRefusal(ref item.Ref, body *github.PullBody) error {
	switch {
	case body.Gone:
		return uierr.New(fmt.Sprintf("GitHub could not find %s, or your account cannot see it.", ref), errClosedSince)
	case !body.Open:
		return uierr.New(fmt.Sprintf("%s is no longer open.", ref), errClosedSince)
	default:
		return nil
	}
}

// editRefusal says why the description body of the pull request ref can't be edited, as
// GitHub read it right before (fixes.ErrRefused, closedRefusal), or nil when it can.
func editRefusal(ref item.Ref, body *github.PullBody) error {
	if err := closedRefusal(ref, body); err != nil {
		return err
	}

	if !body.CanUpdate {
		return uierr.New(fmt.Sprintf("Your account can't edit the description of %s.", ref), fixes.ErrRefused)
	}

	return nil
}

// sectionLeft reports a description, body, whose section the app leaves alone, and what
// became of it: damaged markers, or, for a write that isn't the pass's first (appending
// false), no section, which the author removed.
func sectionLeft(body string, appending bool) (fixes.Section, bool) {
	switch fixlist.Find(body) {
	case fixlist.Damaged:
		return fixes.SectionDamaged, true
	case fixlist.Absent:
		return fixes.SectionRemoved, !appending
	case fixlist.Present:
		return fixes.SectionNone, false
	default:
		return fixes.SectionNone, false
	}
}

// fixRefused marks err as a telling that trying again won't change (fixes.ErrRefused): a
// pull request the inbox no longer holds, or holds merged or closed, which ends the pass too
// (errClosedSince), one that isn't a pull request, or a write GitHub refused for what it is
// (github.IsRefused).
func fixRefused(err error) error {
	switch {
	case err == nil || errors.Is(err, fixes.ErrRefused):
		return err
	case errors.Is(err, inbox.ErrNotOpen), errors.Is(err, item.ErrNotFound):
		return fmt.Errorf("%w: %w", errClosedSince, err)
	case errors.Is(err, inbox.ErrNotPull), github.IsRefused(err):
		return fmt.Errorf("%w: %w", fixes.ErrRefused, err)
	default:
		return err
	}
}

// fixStarted returns the user's fix-started reply filled in for the pull request with
// itemID, "" when they chose none.
func (f replyFiller) fixStarted(ctx context.Context, itemID int64) (string, error) {
	defaults, err := f.store.Defaults(ctx)
	if err != nil || defaults.Replies.FixStarted == 0 {
		return "", err
	}

	return f.fill(ctx, defaults.Replies.FixStarted, itemID)
}

// launchPasses adapts the fix passes' service to the launcher's PassRecorder. The service
// is built after the launcher, and set once, before any launch.
type launchPasses struct {
	fixes *fixes.Service
}

// RecordPass records the fix pass a launch started, once there is a service to.
func (p *launchPasses) RecordPass(ctx context.Context, pass launcher.StartedPass) error {
	if p.fixes == nil {
		return nil
	}

	return fixes.Record(ctx, p.fixes, fixes.Started{
		SessionID: pass.SessionID, ItemID: pass.ItemID, Repo: pass.Repo, Number: pass.Number, Head: pass.Head,
		Dir: pass.Dir, Writes: pass.Writes, Tell: pass.Tell, Bot: pass.Bot, Own: pass.Own, At: pass.At,
	})
}

// fixWaker wakes the fix passes' follower once it is built: the inbox and the sessions are
// built before it, and tell it what changed through it. It is set once, before any work
// starts.
type fixWaker struct {
	follower *fixes.Follower
}

// Wake has the follower look at the passes again, once there is one.
func (w *fixWaker) Wake() {
	if w.follower != nil {
		w.follower.Wake()
	}
}

// ItemsChanged has the follower look again at the passes on the items with ids, which the
// inbox read again, once there is one.
func (w *fixWaker) ItemsChanged(ids []int64) {
	if w.follower != nil {
		w.follower.ItemsChanged(ids)
	}
}

// sessionsHeard passes the sessions' events on, and for an event.SessionsUpdated, which the
// watcher, the ledger, and the service emit as a session starts or changes, wakes the fix
// passes' follower and tells the Security tab's sweeper, which follows its fixes' sessions.
// Both are built after the sessions; the sweeper is the one followed holds, set once before
// any work starts. (The settings' own SessionsUpdated, the switch flipped, reaches both
// through followSwitch.)
type sessionsHeard struct {
	sink     event.Sink
	fixes    *fixWaker
	followed *followSwitch
}

// Emit passes e on, waking what follows the sessions for an event.SessionsUpdated.
func (h sessionsHeard) Emit(e event.Event) {
	event.Or(h.sink).Emit(e)

	if _, ok := e.(event.SessionsUpdated); !ok {
		return
	}

	h.fixes.Wake()

	if h.followed != nil && h.followed.security != nil {
		h.followed.security.SessionsChanged()
	}
}
