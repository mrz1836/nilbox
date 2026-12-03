package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The app reads GitHub, and edits it only when the user asks, one item at a time: it takes
// the user off an item's assignees, or off a pull request's requested reviewers; from the
// review sheet, it reviews, merges, turns on auto-merge, updates a branch, asks Dependabot
// to rebase, asks for the user's own review again, or closes a pull request (see
// review.go); and from the issue sheet, it
// comments on an issue or closes it as completed or as not planned (issuewrites.go). Each
// edit is one request: a REST edit spends one point of the REST budget, a GraphQL mutation
// one point of the GraphQL budget. Every edit goes through the client's WriteGate first
// (edit for REST, mutate for GraphQL), so the app's edits stay within the user's budget and
// well clear of GitHub's own limits on writes, and an answer that asks the app to slow
// down holds the next ones.
//
// The one other kind of change is the chore lane's: marking a notification thread done or
// read (notifications.go), sent only by rules the user turns on, or by the user's click.
// Once the user turns on automatic clearing, or clicks Mark done, the app also marks their
// GitHub notifications done or read this way, by the rules in Settings, logging each one
// (the ghthreads package); it edits nothing else on its own. Each is one REST request too,
// through chore, which asks the client's ChoreGate first: a lane of its own, slower than
// the edits', so a burst of chores never holds up an edit the user asked for, though it
// keeps the same reserve, and a hold either lane hears stops both. A bulk mark the user
// starts (Mark all done) marks their notifications done the same way, one DELETE each
// (MarkThreadDoneInBulk), in the ChoreGate's bulk lane, slower still.

// secondaryLimitWait is how long GitHub asks a client it slowed down for writing too fast
// to wait, when the answer does not say: at least a minute.
const secondaryLimitWait = time.Minute

// mutationCost is what a GraphQL mutation spends of the GraphQL budget: one point. A
// mutation cannot select rateLimit to report its own cost.
const mutationCost = 1

// errorRateLimited is GitHub's GraphQL error type for a request refused for its rate
// limits.
const errorRateLimited = "RATE_LIMITED"

var (
	// ErrEditIgnored is returned when GitHub accepted an edit but left the item as it was,
	// as it does for a change the token's account may not make.
	ErrEditIgnored = errors.New("GitHub did not make the change")

	// ErrInvalidLogin is returned for an edit about a login GitHub could not have issued.
	ErrInvalidLogin = errors.New("invalid GitHub login")

	// ErrPushedSince is returned when a pull request was pushed to after the head commit an
	// edit was pinned to: GitHub refused the edit, and nothing changed.
	ErrPushedSince = errors.New("the pull request was pushed to since it was read")

	// ErrMergeableNow is returned when GitHub refuses to turn on auto-merge because the pull
	// request can be merged right now.
	ErrMergeableNow = errors.New("the pull request can be merged now")

	// ErrNotMergeable matches a *NotMergeableError with errors.Is.
	ErrNotMergeable = errors.New("GitHub won't merge the pull request yet")

	// ErrOwnPull is returned for an approval or a request for changes on the user's own pull
	// request, which GitHub refuses.
	ErrOwnPull = errors.New("GitHub refuses a review of your own pull request")

	// ErrPendingReview is returned when the user already has a pending review on the pull
	// request, started on GitHub and not submitted, which blocks another.
	ErrPendingReview = errors.New("you have a pending review on the pull request")

	// ErrLineNotInDiff is returned when GitHub refuses a line comment on a line its diff does
	// not show.
	ErrLineNotInDiff = errors.New("a line comment is not on a line of the diff")
)

// NotMergeableError is GitHub refusing a merge for what the pull request still needs: a
// required review or check, a conflict, or a merge queue. It matches ErrNotMergeable.
type NotMergeableError struct {
	// Reason is GitHub's own words, as in "At least 1 approving review is required by
	// reviewers with write access."
	Reason string

	// MergeQueue reports a branch that merges only through its merge queue.
	MergeQueue bool

	// cause is GitHub's refusal, or nil.
	cause error
}

// Error says why GitHub won't merge.
func (e *NotMergeableError) Error() string {
	if e.Reason == "" {
		return ErrNotMergeable.Error()
	}

	return ErrNotMergeable.Error() + ": " + e.Reason
}

// Is reports whether target is ErrNotMergeable.
func (e *NotMergeableError) Is(target error) bool {
	return target == ErrNotMergeable
}

// Unwrap returns GitHub's refusal, so its status stays readable.
func (e *NotMergeableError) Unwrap() error {
	return e.cause
}

// WriteGate paces the edits the client sends GitHub. *budget.Tracker implements it. It
// must return promptly; edits sent side by side call it concurrently.
type WriteGate interface {
	// AllowWrite asks to send one edit now, spending from the budget resource names
	// (ResourceCore for a REST edit). It counts the edit and returns nil when it may go,
	// or returns an error that says why not and when to try again.
	AllowWrite(resource string) error

	// HoldWrites hears that GitHub asked the app to send no more edits for wait.
	HoldWrites(wait time.Duration)
}

// ChoreGate paces the chore lane's notification writes (chore), apart from the edits the
// WriteGate paces. *budget.Tracker implements it. It must return promptly.
type ChoreGate interface {
	// AllowChore asks to send one chore now, spending from the budget resource names
	// (ResourceCore). It counts the chore and returns nil when it may go, or returns an
	// error that says why not and when to try again.
	AllowChore(resource string) error

	// AllowBulkChore asks to send one of a bulk mark's writes now (MarkThreadDoneInBulk),
	// in a lane of its own, slower than the chores', so a long job never holds up a click
	// or a clear. It counts the write and returns nil when it may go, or returns an error
	// as AllowChore does.
	AllowBulkChore(resource string) error

	// HoldWrites hears that GitHub asked the app to send no more writes for wait, which
	// holds the edits too.
	HoldWrites(wait time.Duration)
}

// choreLane is which of the ChoreGate's lanes a chore is paced in.
type choreLane int

const (
	// clearLane is the chore lane: a click, or a clear by the user's rules (AllowChore).
	clearLane choreLane = iota

	// bulkLane is a bulk mark's lane (AllowBulkChore).
	bulkLane
)

// ErrChoreRefused is returned for a chore the client never sends: a method but DELETE or
// PATCH, a thread ID that isn't positive, or a client with no ChoreGate.
var ErrChoreRefused = errors.New("the client sends no such chore")

// ReviewRequests is who a pull request asks to review.
type ReviewRequests struct {
	// Users are the logins of the people and bots asked, in GitHub's order.
	Users []string

	// Teams are the slugs of the teams asked, in GitHub's order.
	Teams []string
}

// Asks reports whether the pull request asks login to review by name, ignoring case. A
// team the login belongs to does not count.
func (r ReviewRequests) Asks(login string) bool {
	for _, user := range r.Users {
		if strings.EqualFold(user, login) {
			return true
		}
	}

	return false
}

// Edited is a pull request or issue as GitHub answered an edit to it.
type Edited struct {
	// UpdatedAt is the item's last update on GitHub, the edit included.
	UpdatedAt time.Time

	// ReviewRequests is who a pull request asks to review after RemoveReviewRequest,
	// RequestReview, RequestReviewers, or RemoveReviewRequests. It is zero after an assignee
	// edit.
	ReviewRequests ReviewRequests

	// Assignees is who the item is assigned to after AddAssignees, RemoveAssignee, or
	// RemoveAssignees, in GitHub's order, never nil after one; nil after a review request
	// edit.
	Assignees []string
}

// RemoveAssignee takes login, the signed-in user, off the assignees of a pull request or
// issue, with one REST request (DELETE /repos/{owner}/{repo}/issues/{number}/assignees):
// Unassign me. GitHub answers with the item as it stands after the edit; when login is still
// one of its assignees, GitHub ignored the change, and ErrEditIgnored is returned, worded
// for the user taking themselves off.
func (c *Client) RemoveAssignee(ctx context.Context, tok Token, ref item.Ref, login string) (*Edited, error) {
	edited, err := c.removeAssignee(ctx, tok, ref, login)

	return edited, Redact(err, tok)
}

// RemoveReviewRequest takes login off the reviewers a pull request asks, with one REST
// request (DELETE /repos/{owner}/{repo}/pulls/{number}/requested_reviewers). GitHub
// answers with who the pull request still asks: when that is still login by name, GitHub
// ignored the change, and ErrEditIgnored is returned. A team login is in is not changed:
// GitHub takes a team's request off for every member or for none.
func (c *Client) RemoveReviewRequest(ctx context.Context, tok Token, ref item.Ref, login string) (*Edited, error) {
	edited, err := c.removeReviewRequest(ctx, tok, ref, login)

	return edited, Redact(err, tok)
}

// RequestReview asks login to review a pull request, with one REST request (POST
// /repos/{owner}/{repo}/pulls/{number}/requested_reviewers): the review sheet's Re-request
// my review, which asks the user again once the author pushed since they requested
// changes. GitHub answers with who the pull request asks now: when that isn't login by
// name, GitHub ignored the request, and ErrEditIgnored is returned. Nothing is dismissed:
// the user's standing review stays until their next one replaces it.
func (c *Client) RequestReview(ctx context.Context, tok Token, ref item.Ref, login string) (*Edited, error) {
	edited, err := c.requestReview(ctx, tok, ref, login)

	return edited, Redact(err, tok)
}

// RequestReviewers asks the people and teams want names to review a pull request, with
// one REST request (POST /repos/{owner}/{repo}/pulls/{number}/requested_reviewers, with
// reviewers and team_reviewers): the review sheet's reviewer edit. GitHub answers with who
// the pull request asks now: a login or slug missing from it is one GitHub didn't ask, and
// ErrEditIgnored is returned naming them. GitHub refuses someone without access to the
// repository, or the pull request's author, as unprocessable, in its own words.
func (c *Client) RequestReviewers(ctx context.Context, tok Token, ref item.Ref, want ReviewRequests) (*Edited, error) {
	edited, err := c.requestReviewers(ctx, tok, ref, want)

	return edited, Redact(err, tok)
}

// RemoveReviewRequests takes the review requests of the people and teams drop names off a
// pull request, with one REST request (DELETE
// /repos/{owner}/{repo}/pulls/{number}/requested_reviewers, with reviewers and
// team_reviewers). GitHub answers with who the pull request still asks: anyone dropped
// still among them is a change GitHub ignored, and ErrEditIgnored is returned naming them.
// A review someone already left stays.
func (c *Client) RemoveReviewRequests(ctx context.Context, tok Token, ref item.Ref, drop ReviewRequests) (*Edited, error) {
	edited, err := c.removeReviewRequests(ctx, tok, ref, drop)

	return edited, Redact(err, tok)
}

// FetchViewer returns the login of the account tok belongs to, with a one-point GraphQL
// query, so an edit can be checked against the account whose inbox the user sees.
func (c *Client) FetchViewer(ctx context.Context, tok Token) (string, error) {
	in, err := c.fetchSignIn(ctx, tok)

	return in.Login, Redact(err, tok)
}

// SignIn is the account a token belongs to, as the setup shows it, and the scopes the
// token reports.
type SignIn struct {
	// Login, Name, and URL are the account's login, its display name ("" when it has
	// none), and its profile page.
	Login string
	Name  string
	URL   string

	// Scopes is the token's X-OAuth-Scopes header, which CheckScopes and ProjectsScope
	// read: "" for a token that reports none, such as a fine-grained one.
	Scopes string
}

// FetchSignIn returns the account tok belongs to and the scopes the token reports, with
// the same one-point GraphQL query FetchViewer sends, so the setup can tell the user
// whether the GitHub CLI's sign-in gives the inbox what it needs.
func (c *Client) FetchSignIn(ctx context.Context, tok Token) (SignIn, error) {
	in, err := c.fetchSignIn(ctx, tok)

	return in, Redact(err, tok)
}

// viewerQuery reads the token's account, and the query's cost, which the budget counts.
const viewerQuery = `query Viewer {
  viewer { login name url }
  rateLimit { cost remaining resetAt limit used }
}`

// viewerData is the viewer query's data object.
type viewerData struct {
	Viewer graphQLViewer `json:"viewer"`
}

// fetchSignIn sends the viewer query.
func (c *Client) fetchSignIn(ctx context.Context, tok Token) (SignIn, error) {
	resp, header, err := postGraphQL[viewerData](ctx, c, tok, "viewer", graphQLRequest{Query: viewerQuery}, anyError)
	if err != nil {
		return SignIn{}, err
	}

	v := resp.Data.Viewer
	if v.Login == "" {
		return SignIn{}, fmt.Errorf("%w: the viewer has no login", ErrMalformedResponse)
	}

	return SignIn{Login: v.Login, Name: v.Name, URL: v.URL, Scopes: header.Get(scopesHeader)}, nil
}

// restLogin is a user or bot in a REST answer.
type restLogin struct {
	Login string `json:"login"`
}

// removeAssignee sends the edit and checks GitHub's answer.
func (c *Client) removeAssignee(ctx context.Context, tok Token, ref item.Ref, login string) (*Edited, error) {
	answer, err := c.assigneesEdit(ctx, tok, ref, http.MethodDelete, []string{login})
	if err != nil {
		return nil, editError(ref, fmt.Errorf("unassign %s from %s: %w", login, ref, err))
	}

	if len(keptNames([]string{login}, answer.Assignees)) > 0 {
		return nil, uierr.New(
			fmt.Sprintf("GitHub kept you assigned to %s. Your account may not be allowed to change its assignees.", ref),
			fmt.Errorf("unassign %s from %s: %w", login, ref, ErrEditIgnored),
		)
	}

	return answer, nil
}

// removeReviewRequest sends the edit and checks GitHub's answer.
func (c *Client) removeReviewRequest(ctx context.Context, tok Token, ref item.Ref, login string) (*Edited, error) {
	if err := validateEdit(ref, login); err != nil {
		return nil, err
	}

	answer, err := c.reviewEdit(ctx, tok, ref, http.MethodDelete, ReviewRequests{Users: []string{login}})
	if err != nil {
		return nil, editError(ref, fmt.Errorf("remove %s from the reviewers of %s: %w", login, ref, err))
	}

	still := answer.requests()
	if still.Asks(login) {
		return nil, uierr.New(
			fmt.Sprintf("GitHub still asks you to review %s. Your account may not be allowed to change its reviewers.", ref),
			fmt.Errorf("remove %s from the reviewers of %s: %w", login, ref, ErrEditIgnored),
		)
	}

	return &Edited{UpdatedAt: answer.UpdatedAt.UTC(), ReviewRequests: still}, nil
}

// requestReview sends the request and checks GitHub's answer.
func (c *Client) requestReview(ctx context.Context, tok Token, ref item.Ref, login string) (*Edited, error) {
	if err := validateEdit(ref, login); err != nil {
		return nil, err
	}

	answer, err := c.reviewEdit(ctx, tok, ref, http.MethodPost, ReviewRequests{Users: []string{login}})
	if err != nil {
		return nil, requestError(ref, fmt.Errorf("ask %s to review %s: %w", login, ref, err))
	}

	asks := answer.requests()
	if !asks.Asks(login) {
		return nil, uierr.New(
			fmt.Sprintf("GitHub didn't ask you to review %s again. Your account may need write access to the repository.", ref),
			fmt.Errorf("ask %s to review %s: %w", login, ref, ErrEditIgnored),
		)
	}

	return &Edited{UpdatedAt: answer.UpdatedAt.UTC(), ReviewRequests: asks}, nil
}

// requestReviewers sends the request and checks GitHub's answer.
func (c *Client) requestReviewers(ctx context.Context, tok Token, ref item.Ref, want ReviewRequests) (*Edited, error) {
	if err := validateReviewers(ref, want); err != nil {
		return nil, err
	}

	answer, err := c.reviewEdit(ctx, tok, ref, http.MethodPost, want)
	if err != nil {
		return nil, reviewersError(ref, want, fmt.Errorf("ask for reviews of %s: %w", ref, err))
	}

	asks := answer.requests()

	missing := ReviewRequests{Users: missingNames(want.Users, asks.Users), Teams: missingNames(want.Teams, asks.Teams)}
	if len(missing.Users)+len(missing.Teams) > 0 {
		return nil, uierr.New(
			fmt.Sprintf("GitHub didn't ask %s to review %s. They may need access to the repository.",
				reviewerList(ref, missing), ref),
			fmt.Errorf("ask for reviews of %s: %w", ref, ErrEditIgnored),
		)
	}

	return &Edited{UpdatedAt: answer.UpdatedAt.UTC(), ReviewRequests: asks}, nil
}

// removeReviewRequests sends the edit and checks GitHub's answer.
func (c *Client) removeReviewRequests(ctx context.Context, tok Token, ref item.Ref, drop ReviewRequests) (*Edited, error) {
	if err := validateReviewers(ref, drop); err != nil {
		return nil, err
	}

	answer, err := c.reviewEdit(ctx, tok, ref, http.MethodDelete, drop)
	if err != nil {
		return nil, editError(ref, fmt.Errorf("remove review requests of %s: %w", ref, err))
	}

	still := answer.requests()

	kept := ReviewRequests{Users: keptNames(drop.Users, still.Users), Teams: keptNames(drop.Teams, still.Teams)}
	if len(kept.Users)+len(kept.Teams) > 0 {
		return nil, uierr.New(
			fmt.Sprintf("GitHub still asks %s to review %s. Your account may not be allowed to change its reviewers.",
				reviewerList(ref, kept), ref),
			fmt.Errorf("remove review requests of %s: %w", ref, ErrEditIgnored),
		)
	}

	return &Edited{UpdatedAt: answer.UpdatedAt.UTC(), ReviewRequests: still}, nil
}

// reviewEdit sends one edit of the review requests of ref, method POST to ask the people and
// teams r names or DELETE to take their requests off, and decodes GitHub's answer, the pull
// request as it stands after. The people are always sent, empty or not, as GitHub's DELETE
// requires reviewers, and the teams when there are any. An error is the edit's own, for the
// caller to word.
func (c *Client) reviewEdit(
	ctx context.Context, tok Token, ref item.Ref, method string, r ReviewRequests,
) (restReviewAnswer, error) {
	fields := map[string][]string{"reviewers": textutil.NonNil(r.Users)}
	if len(r.Teams) > 0 {
		fields["team_reviewers"] = r.Teams
	}

	body, err := json.Marshal(fields)
	if err != nil {
		return restReviewAnswer{}, fmt.Errorf("encode the edit: %w", err)
	}

	raw, err := c.edit(ctx, tok, method, pullPath(ref)+"/requested_reviewers", body)
	if err != nil {
		return restReviewAnswer{}, err
	}

	var answer restReviewAnswer
	if err = json.Unmarshal(raw, &answer); err != nil {
		return restReviewAnswer{}, fmt.Errorf("%w: decode %s: %w", ErrMalformedResponse, ref, err)
	}

	return answer, nil
}

// requestError gives a refused review request of ref a message the user can act on,
// keeping err's chain: GitHub refuses one it can't make as unprocessable (422), as for an
// account that isn't a collaborator on the repository, in its own words when it gives
// some. Any other refusal is worded by editError.
func requestError(ref item.Ref, err error) error {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || status.StatusCode != http.StatusUnprocessableEntity {
		return editError(ref, err)
	}

	if status.Message == "" {
		return uierr.New(fmt.Sprintf("GitHub didn't ask you to review %s again. "+
			"Your account may need write access to the repository.", ref), err)
	}

	return uierr.New(fmt.Sprintf("GitHub didn't ask you to review %s again: %s", ref, sentence(status.Message)), err)
}

// reviewersError is requestError for a request that asks others, the people and teams
// asked: GitHub's 422, as for someone who isn't a collaborator on the repository or the
// pull request's author, names them, in GitHub's own words when it gives some.
func reviewersError(ref item.Ref, asked ReviewRequests, err error) error {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || status.StatusCode != http.StatusUnprocessableEntity {
		return editError(ref, err)
	}

	who := reviewerList(ref, asked)
	if status.Message == "" {
		return uierr.New(fmt.Sprintf("GitHub didn't ask %s to review %s. They may need access to the repository.",
			who, ref), err)
	}

	return uierr.New(fmt.Sprintf("GitHub didn't ask %s to review %s: %s", who, ref, sentence(status.Message)), err)
}

// reviewerList names people and teams in a sentence, a team as "owner/slug" with the
// owner of ref's repository: "alice, acme-org/web".
func reviewerList(ref item.Ref, r ReviewRequests) string {
	names := slices.Clone(r.Users)
	for _, slug := range r.Teams {
		names = append(names, ref.Repo.Owner+"/"+slug)
	}

	return strings.Join(names, ", ")
}

// keptNames are the names dropped that, ignoring case, still has.
func keptNames(dropped, still []string) []string {
	var kept []string

	for _, name := range dropped {
		if textutil.ContainsFold(still, name) {
			kept = append(kept, name)
		}
	}

	return kept
}

// maxTeamSlug is the longest team slug the client sends.
const maxTeamSlug = 255

// ErrInvalidTeam is returned for an edit about a team slug GitHub could not have issued.
var ErrInvalidTeam = errors.New("invalid GitHub team slug")

// validateReviewers checks a reviewers edit's pull request, logins, and team slugs before
// anything is sent: at least one of either, each login one GitHub could have issued, and
// each slug letters, digits, dots, hyphens, and underscores.
func validateReviewers(ref item.Ref, r ReviewRequests) error {
	if err := validateRef(ref); err != nil {
		return err
	}

	if len(r.Users)+len(r.Teams) == 0 {
		return fmt.Errorf("%w: no one to ask", ErrInvalidLogin)
	}

	for _, login := range r.Users {
		if !repo.ValidOwner(login) {
			return fmt.Errorf("%w: %q", ErrInvalidLogin, login)
		}
	}

	for _, slug := range r.Teams {
		if !validTeamSlug(slug) {
			return fmt.Errorf("%w: %q", ErrInvalidTeam, slug)
		}
	}

	return nil
}

// validTeamSlug reports a slug GitHub could have given a team.
func validTeamSlug(slug string) bool {
	if slug == "" || len(slug) > maxTeamSlug {
		return false
	}

	for i := range len(slug) {
		if !slugByte(slug[i]) {
			return false
		}
	}

	return true
}

// slugByte reports a byte a team slug may hold: a letter, a digit, a dot, a hyphen, or an
// underscore.
func slugByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	default:
		return c == '-' || c == '_' || c == '.'
	}
}

// restReviewAnswer is GitHub's answer to an edit of a pull request's review requests: the
// pull request, as it stands after.
type restReviewAnswer struct {
	UpdatedAt          time.Time   `json:"updated_at"`
	RequestedReviewers []restLogin `json:"requested_reviewers"`
	RequestedTeams     []struct {
		Slug string `json:"slug"`
	} `json:"requested_teams"`
}

// requests lists who the pull request still asks to review, skipping empty entries.
func (a restReviewAnswer) requests() ReviewRequests {
	out := ReviewRequests{Users: []string{}, Teams: []string{}}

	for _, r := range a.RequestedReviewers {
		if r.Login != "" {
			out.Users = append(out.Users, r.Login)
		}
	}

	for _, t := range a.RequestedTeams {
		if t.Slug != "" {
			out.Teams = append(out.Teams, t.Slug)
		}
	}

	return out
}

// edit sends one edit through do, once the client's WriteGate, if any, allows it, and
// tells both gates when GitHub asks the app to slow down (holdWrites). An edit with no
// token is never sent, so it is not counted.
func (c *Client) edit(ctx context.Context, tok Token, method, path string, body []byte) ([]byte, error) {
	if c.Writes != nil && !tok.IsZero() {
		if err := c.Writes.AllowWrite(ResourceCore); err != nil {
			return nil, err
		}
	}

	raw, _, err := c.do(ctx, tok, method, path, body)
	c.holdWrites(err)

	return raw, err
}

// holdWrites tells the client's gates, the WriteGate and the ChoreGate, each when it has
// one, how long GitHub asked the app to wait when err is such an answer (writeHold): a
// slow-down heard in either lane holds both. Telling one Tracker, both gates at once,
// twice is harmless: the later hold stands.
func (c *Client) holdWrites(err error) {
	wait := writeHold(err)
	if wait <= 0 {
		return
	}

	if c.Writes != nil {
		c.Writes.HoldWrites(wait)
	}

	if c.Chores != nil {
		c.Chores.HoldWrites(wait)
	}
}

// mutate sends one GraphQL mutation, named name in errors, once the client's WriteGate,
// if any, allows it, and decodes its data into T. It is edit's twin for GraphQL: the gate
// counts it against the GraphQL budget, it spends one point, and an answer that asks the
// app to slow down holds the next edits and chores. Any GraphQL error fails it. A mutation
// with no token is never sent, so it is not counted.
func mutate[T any](ctx context.Context, c *Client, tok Token, name string, req graphQLRequest) (*T, error) {
	if !isMutation(req.Query) {
		return nil, fmt.Errorf("%w: the %s request is not a mutation", ErrMalformedResponse, name)
	}

	if c.Writes != nil && !tok.IsZero() {
		if err := c.Writes.AllowWrite(ResourceGraphQL); err != nil {
			return nil, err
		}
	}

	resp, _, err := sendGraphQL[T](ctx, c, tok, name, req, anyError, func([]byte) int { return mutationCost })
	c.holdWrites(err)

	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// chore sends one of the chore lane's writes, method (DELETE, which marks the thread done,
// or PATCH, which marks it read) on the notification thread threadID, through do, once the
// client's ChoreGate allows it in lane (AllowChore for the chore lane, AllowBulkChore for a
// bulk mark's), and tells both gates when GitHub asks the app to slow down (holdWrites), as
// edit does. It is edit's twin for the notification writes: any other method, a thread ID
// that isn't positive, or a client without a ChoreGate is refused before anything is sent.
// A chore with no token is never sent, so it is not counted.
func (c *Client) chore(ctx context.Context, tok Token, method string, threadID int64, lane choreLane) error {
	if method != http.MethodDelete && method != http.MethodPatch {
		return fmt.Errorf("%w: %q", ErrChoreRefused, method)
	}

	if threadID <= 0 {
		return fmt.Errorf("%w: thread %d", ErrChoreRefused, threadID)
	}

	if c.Chores == nil {
		return fmt.Errorf("%w: no chore gate", ErrChoreRefused)
	}

	if !tok.IsZero() {
		allow := c.Chores.AllowChore
		if lane == bulkLane {
			allow = c.Chores.AllowBulkChore
		}

		if err := allow(ResourceCore); err != nil {
			return err
		}
	}

	_, _, err := c.do(ctx, tok, method, threadPath(threadID), nil)
	c.holdWrites(err)

	return err
}

// writeHold is how long GitHub asked the app to send no more edits, from its answer to
// one: what its Retry-After said, or a minute for a rate limit that did not say; 0 for
// any other answer.
func writeHold(err error) time.Duration {
	if failed, ok := errors.AsType[*queryError](err); ok && failed.limited {
		return secondaryLimitWait
	}

	status, ok := errors.AsType[*StatusError](err)
	if !ok {
		return 0
	}

	if status.RetryAfter > 0 {
		return status.RetryAfter
	}

	if rateLimited(status) {
		return secondaryLimitWait
	}

	return 0
}

// RateLimited reports whether err is GitHub refusing a request for its rate limits (429,
// or 403 saying so), or asking the app to wait before the next (Retry-After), rather than
// refusing the request itself: a caller sending many reads stops at the first.
func RateLimited(err error) bool {
	status, ok := errors.AsType[*StatusError](err)

	return ok && (rateLimited(status) || status.RetryAfter > 0)
}

// IsRefused reports whether err refused a write for what the write is, which sending it
// again won't change: GitHub could not find the item (404, 410), or wouldn't make the
// write (403 that isn't a rate limit, 422), or the client refused it before sending
// (ErrInvalidWrite). A token GitHub refused, a rate limit, a server's failure, and a request
// that got no answer are none of these: a later try may go through.
func IsRefused(err error) bool {
	if errors.Is(err, ErrInvalidWrite) {
		return true
	}

	status, ok := errors.AsType[*StatusError](err)
	if !ok || IsBadCredentials(err) || rateLimited(status) || status.RetryAfter > 0 {
		return false
	}

	switch status.StatusCode {
	case http.StatusForbidden, http.StatusNotFound, http.StatusGone, http.StatusUnprocessableEntity:
		return true
	default:
		return false
	}
}

// rateLimited reports an answer that refused a request for GitHub's rate limits rather
// than for the request itself.
func rateLimited(status *StatusError) bool {
	return status.StatusCode == http.StatusTooManyRequests ||
		(status.StatusCode == http.StatusForbidden && strings.Contains(strings.ToLower(status.Message), "rate limit"))
}

// editError gives a refused edit to ref, the item or whatever else the edit was to, a
// message the user can act on, keeping err's chain. A refusal it has no better words for,
// a token GitHub refused, and a request that got no answer keep what they say.
func editError(ref fmt.Stringer, err error) error {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || IsBadCredentials(err) {
		return err
	}

	switch {
	case rateLimited(status):
		return uierr.New("GitHub is limiting how fast your account can make changes. Try again in a minute.", err)
	case status.StatusCode == http.StatusNotFound:
		return uierr.New(fmt.Sprintf("GitHub could not find %s, or your account cannot see it.", ref), err)
	case status.StatusCode == http.StatusForbidden && status.Message != "":
		return uierr.New(fmt.Sprintf("GitHub refused the change to %s: %s", ref, sentence(status.Message)), err)
	case status.StatusCode == http.StatusForbidden:
		return uierr.New(fmt.Sprintf("GitHub refused the change to %s. Your account may not be allowed to make it.", ref), err)
	default:
		return err
	}
}

// writeError gives a refused review, merge, auto-merge, or branch update of ref a message
// the user can act on, and the sentinel that says what went wrong, keeping err's chain: a
// push since the head the write was pinned to (409, or a 422 about the expected head), a
// merge GitHub won't make yet (405, or a merge queue), a review of the user's own pull
// request, a pending review that blocks another, and a line comment off the diff. Any
// other refusal is worded by editError. A close has its own wording (closeError).
func writeError(ref item.Ref, err error) error {
	status, ok := errors.AsType[*StatusError](err)
	if !ok || IsBadCredentials(err) {
		return err
	}

	switch status.StatusCode {
	case http.StatusConflict:
		return pushedSince(ref, err)
	case http.StatusMethodNotAllowed:
		return notMergeable(ref, status.Message, err)
	case http.StatusUnprocessableEntity:
		return unprocessable(ref, status.Message, strings.ToLower(status.Message), err)
	default:
		return editError(ref, err)
	}
}

// unprocessable words a write of ref GitHub refused as unprocessable (422), from its
// message, and msg, the message in lower case.
func unprocessable(ref item.Ref, message, msg string, err error) error {
	switch {
	case strings.Contains(msg, "expected head"):
		return pushedSince(ref, err)
	case strings.Contains(msg, "merge queue"):
		return notMergeable(ref, message, err)
	case strings.Contains(msg, "your own pull request"):
		return uierr.New(fmt.Sprintf("GitHub doesn't let you approve or request changes on your own pull request, %s.", ref),
			fmt.Errorf("%w: %w", ErrOwnPull, err))
	case strings.Contains(msg, "pending review"):
		return uierr.New(fmt.Sprintf("You have a review of %s started on GitHub and not submitted. "+
			"Submit or discard it there, then try again.", ref), fmt.Errorf("%w: %w", ErrPendingReview, err))
	case strings.Contains(msg, "part of the diff") || strings.Contains(msg, "could not be resolved"):
		return uierr.New(fmt.Sprintf("GitHub refused a line comment on %s: a line it names isn't part of the diff.", ref),
			fmt.Errorf("%w: %w", ErrLineNotInDiff, err))
	case message != "":
		return uierr.New(fmt.Sprintf("GitHub refused the change to %s: %s", ref, sentence(message)), err)
	default:
		return err
	}
}

// commentError gives a refused comment on ref a message the user can act on, keeping
// err's chain. A comment on an issue is pinned to nothing and merges nothing, so its
// refusal is never worded as a push or a merge (refusedAs): GitHub couldn't find the issue,
// or wouldn't take the comment, in its own words when it gives some, as a locked
// conversation's. A comment on a pull request, which only Dependabot's rebase comment is,
// keeps writeError's words.
func commentError(ref item.Ref, err error) error {
	if ref.Kind != item.KindIssue {
		return writeError(ref, err)
	}

	return refusedAs(ref, err, refusal{
		missed: "your comment wasn't posted", verb: "take your comment on",
		unsaid: "your account may not be allowed to comment on it",
	})
}

// pushedSince is a write GitHub refused because ref was pushed to after the head the write
// was pinned to.
func pushedSince(ref item.Ref, err error) error {
	return uierr.New(fmt.Sprintf("%s was pushed to since you opened it, so nothing was changed. "+
		"Reload it to see the new commits.", ref), fmt.Errorf("%w: %w", ErrPushedSince, err))
}

// notMergeable is a merge GitHub refused for what ref still needs, in GitHub's own words.
func notMergeable(ref item.Ref, reason string, err error) error {
	refused := &NotMergeableError{Reason: reason, MergeQueue: strings.Contains(strings.ToLower(reason), "merge queue"), cause: err}

	if reason == "" {
		return uierr.New(fmt.Sprintf("GitHub won't merge %s yet.", ref), refused)
	}

	return uierr.New(fmt.Sprintf("GitHub won't merge %s yet: %s", ref, sentence(reason)), refused)
}

// sentence ends GitHub's message with a full stop, unless it ends a sentence already.
func sentence(msg string) string {
	if strings.HasSuffix(msg, ".") || strings.HasSuffix(msg, "!") || strings.HasSuffix(msg, "?") {
		return msg
	}

	return msg + "."
}

// validateEdit checks an edit's item and login before anything is sent.
func validateEdit(ref item.Ref, login string) error {
	if err := validateRef(ref); err != nil {
		return err
	}

	if !repo.ValidOwner(login) {
		return fmt.Errorf("%w: %q", ErrInvalidLogin, login)
	}

	return nil
}

// issuePath is an issue's REST path, with its owner and name escaped. A pull request is
// an issue there too.
func issuePath(ref item.Ref) string {
	return "/repos/" + url.PathEscape(ref.Repo.Owner) + "/" + url.PathEscape(ref.Repo.Repo) + "/issues/" +
		strconv.Itoa(ref.Number)
}
