package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The inbox edits GitHub only when the user asks, one item at a time: to take the user off
// something, off an item's assignees (Unassign) or off a pull request's requested
// reviewers (RemoveReviewRequest), or to nudge the author of a pull request the user asked
// for changes on with a comment (Nudge). Each edit is one REST request, which the GitHub
// client's WriteGate paces and the API budget counts, made with the token of the account
// whose inbox the user sees (see checkViewer). Once GitHub has made one that takes the user
// off something, the item loses that reason at once, with no refresh, and stays without it
// while GitHub's search index catches up (see UpsertItem's left stamps): it moves to Yours,
// or leaves the inbox when nothing else keeps it there. A nudge the item keeps, stamped
// with when GitHub posted it (nudged_at), so its card stops offering another until the
// author has been quiet as long again.

var (
	// ErrNotAssigned is returned for an edit that takes the user off the assignees of an
	// item not assigned to them.
	ErrNotAssigned = errors.New("the item isn't assigned to you")

	// ErrNotRequested is returned for an edit that takes the user off the reviewers of an
	// item not in the Review requested list.
	ErrNotRequested = errors.New("the item is not in the review-requested list")

	// ErrOtherAccount is returned for an edit while the GitHub CLI is signed in to another
	// account than the one whose inbox is shown.
	ErrOtherAccount = errors.New("the GitHub CLI is signed in to another account")

	// ErrNotNudgeable is returned for a nudge of a pull request the user opened, or one no
	// longer open.
	ErrNotNudgeable = errors.New("the pull request has no author to nudge")

	// ErrEmptyNudge is returned for a nudge with no text.
	ErrEmptyNudge = errors.New("the nudge has no text")

	// ErrNudgeVia is returned for a nudge the user sent themselves that names no place
	// outside GitHub it went: Slack or email.
	ErrNudgeVia = errors.New("a nudge sent outside GitHub went to Slack or email")

	// ErrNoNudged is returned for a nudge the user sent themselves about no pull request.
	ErrNoNudged = errors.New("the nudge names no pull request")
)

// Unassign takes the signed-in user off the assignees of an item assigned to them, on
// GitHub, and returns the new snapshot, in which the item is no longer assigned to them:
// it stays in its list while the user opened it or it asks for their review, and leaves
// the inbox otherwise. It is one REST request, paced and counted against the API budget,
// and it waits for nothing but other work on the same item.
func (s *Service) Unassign(ctx context.Context, id int64) (Snapshot, error) {
	return s.edit(ctx, id, editUnassign)
}

// RemoveReviewRequest takes the signed-in user off the reviewers a pull request in the
// Review requested list asks, on GitHub, and returns the new snapshot. The pull request
// leaves that list (for Yours, when the user opened it or is assigned to it), unless it
// still asks a team for a review: GitHub's search counts a team the user is in, which
// only the next refresh can tell. A request made only through a team is left as it is,
// since GitHub takes a team's request off for every member or none. It is one REST
// request, paced and counted against the API budget, and it waits for nothing but other
// work on the same item.
func (s *Service) RemoveReviewRequest(ctx context.Context, id int64) (Snapshot, error) {
	return s.edit(ctx, id, editReview)
}

// NudgeRequest is a nudge to post: the pull request it is for, by its id in the inbox, and
// the comment's text, as the user left it.
type NudgeRequest struct {
	ItemID int64  `json:"itemId"`
	Body   string `json:"body"`
}

// Nudged is what a nudge GitHub posted leaves: the new snapshot, in which the item says
// when it was nudged, and the comment's address on GitHub.
type Nudged struct {
	Snapshot Snapshot `json:"snapshot"`
	URL      string   `json:"url"`
}

// Nudge posts req's text as a comment on the conversation of a pull request someone else
// opened, on GitHub, to ask its author about the changes the user requested, and returns
// the new snapshot with the comment's address. The item keeps when GitHub posted it, as
// its NudgedAt, and counts the comment among its own, so its card says so at once with no
// read. It is one REST request, paced and counted against the API budget, and it waits for
// nothing but other work on the same item. GitHub having posted it, a failure to store it
// is returned, and the next refresh catches the comment count up.
func (s *Service) Nudge(ctx context.Context, req NudgeRequest) (Nudged, error) {
	if strings.TrimSpace(req.Body) == "" {
		return Nudged{}, uierr.New("Write the comment first.", fmt.Errorf("nudge: %w", ErrEmptyNudge))
	}

	unlock, err := s.items.lock(ctx, req.ItemID)
	if err != nil {
		return Nudged{}, fmt.Errorf("nudge: %w", err)
	}

	defer unlock()

	row, err := s.nudgeTarget(ctx, req.ItemID)
	if err != nil {
		return Nudged{}, fmt.Errorf("nudge: %w", err)
	}

	ref := refOfRow(row)

	comment, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (*github.Comment, error) {
		if checkErr := s.checkViewer(ctx, tok, row.AccountLogin); checkErr != nil {
			return nil, checkErr
		}

		return s.client.AddComment(ctx, tok, ref, req.Body)
	})
	if err != nil {
		return Nudged{}, fmt.Errorf("nudge: %w", err)
	}

	if comment == nil {
		return Nudged{}, fmt.Errorf("nudge: %w", ErrIncompleteFetch)
	}

	if err = s.storeNudge(ctx, row.ID, comment.CreatedAt); err != nil {
		return Nudged{}, uierr.New(
			"GitHub posted the comment, but the inbox could not record it. The next refresh catches it up.",
			fmt.Errorf("nudge: %w", err),
		)
	}

	snap, err := s.changed(ctx)
	if err != nil {
		return Nudged{}, err
	}

	return Nudged{Snapshot: snap, URL: comment.URL}, nil
}

// SentNudge is a nudge the user sent themselves, outside GitHub: the pull requests it asked
// about, by their ids in the inbox, all one author's, and where it went, Slack or email.
type SentNudge struct {
	ItemIDs []int64  `json:"itemIds"`
	Via     NudgeVia `json:"via"`
}

// NoteNudges records a nudge the user sent the author of one or more pull requests
// themselves, on Slack or by email, from the text the Nudge dialog wrote: each pull request
// keeps the time as its NudgedAt and where it went, as GitHub's Nudge keeps a comment's, so
// its card stops offering another until the author has been quiet as long again, and says
// where the last one went. It makes no request and changes nothing on GitHub, and it stores
// nothing unless every pull request is one a nudge can ask about, all in one transaction.
func (s *Service) NoteNudges(ctx context.Context, sent SentNudge) (Snapshot, error) {
	if err := s.checkSent(ctx, sent); err != nil {
		return Snapshot{}, fmt.Errorf("note a nudge: %w", err)
	}

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)
		stamp := s.now()

		for _, id := range sent.ItemIDs {
			note := queries.NoteNudgeParams{NudgedAt: &stamp, NudgedVia: string(sent.Via), ID: id}
			if err := q.NoteNudge(ctx, note); err != nil {
				return fmt.Errorf("save when item %d was nudged: %w", id, err)
			}
		}

		return nil
	})
	if err != nil {
		return Snapshot{}, fmt.Errorf("note a nudge: %w", err)
	}

	return s.changed(ctx)
}

// checkSent checks a nudge the user sent themselves: it went to Slack or email, and asks
// about at least one pull request, each one a nudge can ask about (nudgeTarget).
func (s *Service) checkSent(ctx context.Context, sent SentNudge) error {
	if sent.Via != NudgeViaSlack && sent.Via != NudgeViaEmail {
		return fmt.Errorf("%w: %q", ErrNudgeVia, sent.Via)
	}

	if len(sent.ItemIDs) == 0 {
		return ErrNoNudged
	}

	for _, id := range sent.ItemIDs {
		if _, err := s.nudgeTarget(ctx, id); err != nil {
			return err
		}
	}

	return nil
}

// nudgeTarget reads the item with id, and checks that it is an open pull request someone
// else opened, whose author a nudge can ask.
func (s *Service) nudgeTarget(ctx context.Context, id int64) (queries.GetEditItemRow, error) {
	row, err := s.shownItem(ctx, id)
	if err != nil {
		return queries.GetEditItemRow{}, err
	}

	ref := refOfRow(row)

	switch {
	case item.Kind(row.Kind) != item.KindPR:
		return queries.GetEditItemRow{}, fmt.Errorf("%w (id %d)", ErrNotPull, id)
	case strings.EqualFold(row.AuthorLogin, row.AccountLogin):
		return queries.GetEditItemRow{}, uierr.New(fmt.Sprintf("%s is your own pull request.", ref), ErrNotNudgeable)
	case row.State == github.StateClosed || row.State == github.StateMerged:
		return queries.GetEditItemRow{}, uierr.New(fmt.Sprintf("%s is no longer open.", ref), ErrNotNudgeable)
	default:
		return row, nil
	}
}

// storeNudge stores a nudge GitHub posted on the pull request with id at posted, in one
// transaction: when it was posted, the later of then and now standing in for a time GitHub
// left out, that it went to GitHub, and one more comment on its conversation.
func (s *Service) storeNudge(ctx context.Context, id int64, posted time.Time) error {
	stamp := posted.UTC()
	if stamp.IsZero() {
		stamp = s.now()
	}

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		note := queries.NoteNudgeParams{NudgedAt: &stamp, NudgedVia: string(NudgeViaGitHub), ID: id}
		if err := q.NoteNudge(ctx, note); err != nil {
			return fmt.Errorf("save when it was nudged: %w", err)
		}

		if err := q.CountOwnComment(ctx, id); err != nil {
			return fmt.Errorf("count the comment: %w", err)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("save the nudge: %w", err)
	}

	return nil
}

// editKind is which of the item's reasons an edit takes the user off.
type editKind int

const (
	editUnassign editKind = iota
	editReview
)

// verb names an edit in an error.
func (k editKind) verb() string {
	if k == editReview {
		return "remove the review request"
	}

	return "unassign"
}

// outcome is what an edit GitHub made tells.
func (k editKind) outcome() OutcomeKind {
	if k == editReview {
		return OutcomeUnrequested
	}

	return OutcomeUnassigned
}

// edit makes one edit to the item with id on GitHub, then stores what GitHub answered and
// returns the new snapshot. GitHub having made the edit, a failure to store it is
// returned, and the next refresh catches the inbox up. Once it has let go of the item, it
// tells the outcome sink of the edit GitHub made, stored or not.
func (s *Service) edit(ctx context.Context, id int64, kind editKind) (Snapshot, error) {
	snap, told, err := s.editLocked(ctx, id, kind)
	s.settle(ctx, told)

	return snap, err
}

// editLocked is edit under the item's lock. It returns what to tell once the lock is let
// go.
func (s *Service) editLocked(ctx context.Context, id int64, kind editKind) (Snapshot, []Outcome, error) {
	unlock, err := s.items.lock(ctx, id)
	if err != nil {
		return Snapshot{}, nil, fmt.Errorf("%s: %w", kind.verb(), err)
	}

	defer unlock()

	target, err := s.editTarget(ctx, id, kind)
	if err != nil {
		return Snapshot{}, nil, fmt.Errorf("%s: %w", kind.verb(), err)
	}

	edited, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (*github.Edited, error) {
		if checkErr := s.checkViewer(ctx, tok, target.login); checkErr != nil {
			return nil, checkErr
		}

		if kind == editReview {
			return s.client.RemoveReviewRequest(ctx, tok, target.ref, target.login)
		}

		return s.client.RemoveAssignee(ctx, tok, target.ref, target.login)
	})
	if err != nil {
		return Snapshot{}, nil, fmt.Errorf("%s: %w", kind.verb(), err)
	}

	if edited == nil {
		return Snapshot{}, nil, fmt.Errorf("%s: %w", kind.verb(), ErrIncompleteFetch)
	}

	told := []Outcome{{Kind: kind.outcome(), Login: target.login, Ref: target.ref, ItemID: target.id, At: s.now()}}

	if err = s.storeEdit(ctx, target, kind, edited); err != nil {
		return Snapshot{}, told, uierr.New(
			"GitHub made the change, but the inbox could not record it. The next refresh catches it up.",
			fmt.Errorf("%s: %w", kind.verb(), err),
		)
	}

	snap, err := s.changed(ctx)

	return snap, told, err
}

// editTarget is the item an edit is for, and the login it takes off.
type editTarget struct {
	id    int64
	ref   item.Ref
	login string

	// updatedAt is the item's last activity as the inbox stored it.
	updatedAt time.Time
}

// editTarget reads the item with id, and checks that the item still has the reason the
// edit takes the signed-in user off.
func (s *Service) editTarget(ctx context.Context, id int64, kind editKind) (editTarget, error) {
	row, err := s.shownItem(ctx, id)
	if err != nil {
		return editTarget{}, err
	}

	ref := refOfRow(row)

	if err = kind.check(ref, row); err != nil {
		return editTarget{}, err
	}

	return editTarget{id: id, ref: ref, login: row.AccountLogin, updatedAt: row.ItemUpdatedAt}, nil
}

// check makes sure the item ref, stored as row, still has the reason the edit takes the
// user off.
func (k editKind) check(ref item.Ref, row queries.GetEditItemRow) error {
	switch {
	case k == editUnassign && !row.ReasonAssigned:
		return uierr.New(fmt.Sprintf("You are no longer assigned to %s.", ref), ErrNotAssigned)
	case k == editReview && (ref.Kind != item.KindPR || !row.ReasonReviewRequested):
		return uierr.New(fmt.Sprintf("%s no longer asks for your review.", ref), ErrNotRequested)
	default:
		return nil
	}
}

// storeEdit stores what GitHub answered an edit, in one transaction. Unassigned, the item
// is no longer assigned to the user. Off its reviewers, a pull request keeps who it still
// asks to review, and leaves the Review requested list unless it still asks a team.
func (s *Service) storeEdit(ctx context.Context, target editTarget, kind editKind, edited *github.Edited) error {
	// The stamp is GitHub's time for the item after the edit; without one, the later of
	// the item's last activity and now.
	stamp := edited.UpdatedAt.UTC()
	if stamp.IsZero() {
		stamp = later(target.updatedAt.UTC(), s.now())
	}

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if kind == editUnassign {
			return q.LeaveAssigned(ctx, queries.LeaveAssignedParams{AssignLeftAt: &stamp, ID: target.id})
		}

		if err := setReviewRequests(ctx, q, target.id, edited.ReviewRequests); err != nil {
			return err
		}

		if len(edited.ReviewRequests.Teams) > 0 {
			return nil
		}

		return q.LeaveReview(ctx, queries.LeaveReviewParams{ReviewLeftAt: &stamp, ID: target.id})
	})
	if err != nil {
		return fmt.Errorf("save the change: %w", err)
	}

	return nil
}

// setReviewRequests rewrites who the pull request with id asks to review.
func setReviewRequests(ctx context.Context, q *queries.Queries, id int64, r github.ReviewRequests) error {
	users, teams, err := encodeReviewRequests(r)
	if err != nil {
		return err
	}

	err = q.SetReviewRequests(ctx, queries.SetReviewRequestsParams{ReviewUsers: users, ReviewTeams: teams, ItemID: id})
	if err != nil {
		return fmt.Errorf("save the review requests: %w", err)
	}

	return nil
}

// encodeReviewRequests encodes who a pull request asks to review for its two columns,
// each always an array.
func encodeReviewRequests(r github.ReviewRequests) (users, teams string, err error) {
	if users, err = store.EncodeJSON(r.Users); err != nil {
		return "", "", err
	}

	if teams, err = store.EncodeJSON(r.Teams); err != nil {
		return "", "", err
	}

	return users, teams, nil
}

// later returns the later of a and b.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

// checkViewer makes sure tok belongs to the account login, whose inbox the user sees, so
// an edit never takes another account off anything after gh auth switch. The account
// each token belongs to is remembered from the refreshes and checks made with it, so a
// check costs a request only for a token the inbox has not used yet.
func (s *Service) checkViewer(ctx context.Context, tok github.Token, login string) error {
	viewer, ok := s.viewers.Get(tok)
	if !ok {
		var err error

		if viewer, err = s.client.FetchViewer(ctx, tok); err != nil {
			return fmt.Errorf("check the signed-in account: %w", err)
		}

		s.viewers.Remember(tok, viewer)
	}

	if !strings.EqualFold(viewer, login) {
		return uierr.New(
			fmt.Sprintf("The GitHub CLI is signed in as %s, but the inbox shows %s's items. Refresh the inbox, then try again.",
				viewer, login),
			fmt.Errorf("%w: %s, not %s", ErrOtherAccount, viewer, login),
		)
	}

	return nil
}
