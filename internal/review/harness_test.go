package review

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/assignees"
	"github.com/mrz1836/nilbox/internal/assignees/assigneestest"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/sensitive"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Test values.
const (
	octoUser  = "octo-user"
	octoOther = "octo-other"
	nodePR    = "PR_fakeNodeId7"
	pullID    = int64(1)

	// cacheFile is #7's source file, whose diff the sheet shows.
	cacheFile = "cache.go"
)

var (
	errFakeRead  = errors.New("the fake read failed")
	errGateShut  = errors.New("the write gate is shut")
	headA        = strings.Repeat("a", 40)                       //nolint:gochecknoglobals // a fixed test value
	headB        = strings.Repeat("b", 40)                       //nolint:gochecknoglobals // a fixed test value
	testNow      = time.Date(2026, 11, 9, 17, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a fixed test value
	errNotCalled = errors.New("the fake was not set up for this call")

	// updatedAt is GitHub's time of #7's newest activity, as every read says it.
	updatedAt = testNow.Add(-time.Hour) //nolint:gochecknoglobals // a fixed test value

	// commentedAt is GitHub's time of a comment the fake posts, and draftAt its time of a
	// change of the draft: a little after the review the fake submits (testNow), so a test
	// tells which write an action's activity came from.
	commentedAt = testNow.Add(2 * time.Second) //nolint:gochecknoglobals // a fixed test value
	draftAt     = testNow.Add(5 * time.Second) //nolint:gochecknoglobals // a fixed test value
)

// storePulls stores, as a refresh of the inbox would, count pull requests of
// acme-org/example-repo numbered from first, which the cache rows reference by id, and
// returns their ids.
func storePulls(t *testing.T, db *sql.DB, first, count int) []int64 {
	t.Helper()

	stored := inbox.Fixture{Viewer: octoUser, At: testNow}

	for number := first; number < first+count; number++ {
		stored.Items = append(stored.Items, inbox.FixtureItem{
			IsPR: true, Number: number, CreatedAt: testNow, UpdatedAt: testNow, RepoOwner: "acme-org", RepoName: "example-repo",
		})
	}

	ids, err := inbox.StoreFixture(t.Context(), db, stored)
	require.NoError(t, err)

	return ids
}

// storedPull is pull request #7 as the inbox stores it: someone else's, asking the user's
// review, mergeable by squash, with the user's write access.
func storedPull() StoredPull {
	return StoredPull{
		ID: pullID, Kind: item.KindPR, Number: 7, NodeID: nodePR, Title: "Add the widget cache",
		URL: "https://github.com/acme-org/example-repo/pull/7", AuthorLogin: octoOther, AuthorType: "User",
		AuthorAssociation: "MEMBER", HeadRef: "widget-cache", ReviewRequested: true, Owner: "acme-org",
		Name: "example-repo", DefaultBranch: "main", ViewerPermission: "WRITE", ViewerMergeMethod: "SQUASH",
		SquashMergeAllowed: true, MergeCommitAllowed: true, AutoMergeAllowed: true, Viewer: octoUser,
		HasDetails: true, Labels: []string{"enhancement"}, Additions: 3, Deletions: 1, ChangedFiles: 2, Commits: 1,
		ReviewDecision: "REVIEW_REQUIRED", HeadOID: headA,
	}
}

// fakeInbox is the inbox as the sheet reaches it: one stored pull request, and reads and
// actions run at once, with a token. An action GitHub refuses the token of runs once more,
// as the inbox's Actor does, and what both tries did is recorded.
type fakeInbox struct {
	mu     sync.Mutex
	pull   StoredPull
	pulled error
	reads  int
	acts   int
	tries  int
	acted  []Acted
	read   []PullRead
	peeks  int

	// retryErr fails the account check of the retry with a fresh token, and recordErr the
	// record of what an action made happen, as the Actor joins it to the action's error.
	retryErr  error
	recordErr error
}

func (f *fakeInbox) Pull(context.Context, int64) (StoredPull, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.pull, f.pulled
}

func (f *fakeInbox) Read(
	ctx context.Context, _ int64, read func(context.Context, github.Token, Target) (PullRead, error),
) error {
	f.mu.Lock()
	f.reads++
	target := f.target()
	f.mu.Unlock()

	got, err := read(ctx, github.NewToken("fake-token-1"), target)
	if err != nil {
		return err
	}

	f.mu.Lock()
	f.read = append(f.read, got)
	f.mu.Unlock()

	return nil
}

func (f *fakeInbox) Act(
	ctx context.Context, _ int64, act func(context.Context, github.Token, Target) (Acted, error),
) error {
	f.mu.Lock()
	f.acts++
	target := f.target()
	f.mu.Unlock()

	acted, err := act(ctx, github.NewToken("fake-token-1"), target)
	tries := 1

	switch {
	case github.IsBadCredentials(err) && f.retryErr != nil:
		err = f.retryErr
	case github.IsBadCredentials(err):
		// The action keeps what it made happen across tries, so the second's Acted holds both.
		acted, err = act(ctx, github.NewToken("fake-token-2"), target)
		tries++
	}

	if f.recordErr != nil && (acted.Reviewed || acted.Merged || acted.Closed || acted.Rerequested || acted.RequestsEdited) {
		err = errors.Join(err, uierr.New(
			"GitHub made the change, but the inbox could not record it. The next refresh catches it up.", f.recordErr,
		))
	}

	f.mu.Lock()
	f.acted, f.tries = append(f.acted, acted), tries
	f.mu.Unlock()

	return err
}

func (f *fakeInbox) Peek(ctx context.Context, _ int64, peek func(context.Context, github.Token, Target) error) error {
	f.mu.Lock()
	f.peeks++
	target := f.target()
	f.mu.Unlock()

	return peek(ctx, github.NewToken("fake-token-1"), target)
}

func (f *fakeInbox) target() Target {
	p := f.pull

	return Target{
		ID: p.ID, Ref: item.Ref{Repo: repo.Name{Owner: p.Owner, Repo: p.Name}, Number: p.Number, Kind: item.KindPR},
		NodeID: p.NodeID, Login: p.Viewer, Head: p.HeadOID, ReviewRequested: p.ReviewRequested,
	}
}

// The fake's names for GitHub's requests, as called and requests give them.
const (
	callReview  = "review"
	callDiff    = "diff"
	callState   = "state"
	callOwn     = "own"
	callSubmit  = "submit"
	callMerge   = "merge"
	callAuto    = "auto"
	callUpdate  = "update"
	callComment = "comment"
	callClose   = "close"
	callReady   = "ready"
	callDraft   = "draft"
	callApprove = "approve"
	callEarlier = "earlier"
	callLabel   = "label"
	callUnlabel = "unlabel"
	callRequest = "request"
	callAsk     = "ask"
	callUnask   = "unask"
	callPeople  = "people"
	callTeams   = "teams"

	callAssignable = "assignable"
	callAssign     = "assign"
	callUnassign   = "unassign"
)

// fakeGitHub answers the sheet's requests and counts them.
type fakeGitHub struct {
	mu sync.Mutex

	review   *github.PullReview
	reviews  []*github.PullReview
	diff     *github.PullDiff
	states   []*github.MergeState
	stateErr error
	// stateOK is how many merge-state reads succeed before stateErr fails the rest.
	stateOK int

	// own is what each own merge-state read adds to the merge state it answers with, nil
	// for none (ownRead counts those reads).
	own *github.OwnMerge

	submitErr error
	// submitted runs once GitHub took a review, before the fake answers.
	submitted  func()
	mergeErr   error
	mergeOnce  error
	autoErr    error
	updateErr  error
	commentErr error
	// commentOnce fails the next comment once.
	commentOnce error
	closeErr    error
	closeOnce   error

	// draftErr fails each change of the draft, marking it ready or converting it back.
	draftErr error

	// approveErrs fails the approval of a run, by its ID, every time, and approveOnce the
	// next approval of a run once.
	approveErrs map[int64]error
	approveOnce map[int64]error

	// labelErr fails the next labels added once, and unlabelErrs the next removal of a
	// label, by its name, once; labeled names each label edit GitHub made, in order, as
	// "+a,b" for those added and "-c" for one taken off.
	labelErr    error
	unlabelErrs map[string]error
	labeled     []string

	// calls counts every request by name, in the order they came.
	calls    githubtest.Calls
	sent     []github.ReviewInput
	merges   []github.MergeInput
	autos    []string
	comments []string
	// approved names each run GitHub approved, as "owner/name:run ID", in order.
	approved []string

	// earlier is the page an earlier read answers, earlierErr its failure, and befores the
	// cursors asked for.
	earlier    *github.TimelinePage
	earlierErr error
	befores    []string

	// compared names the head each read of the pull request compared with its base.
	compared []string

	// asked names the login each review request asked, in order; asks is who GitHub answers
	// the pull request asks after one, the login asked added, and requestErr fails the next
	// request once.
	asked      []string
	asks       []string
	requestErr error

	// reviewers is who the pull request asks to review, which RequestReviewers adds to and
	// RemoveReviewRequests takes from, answering with it; askErr and unaskErr fail the next
	// of each once; askBadToken and unaskBadToken refuse the token of the next of each once,
	// as GitHub refuses one that expired.
	reviewers     github.ReviewRequests
	askErr        error
	unaskErr      error
	askBadToken   bool
	unaskBadToken bool

	// repoPeople is what the read of the repository's recent pull requests answers,
	// peopleErr its failure, and peopleWait, when set, holds it until closed; repoTeams and
	// teamsErr answer the read of its teams.
	repoPeople *github.RepoPeople
	peopleErr  error
	peopleWait chan struct{}
	repoTeams  []github.Team
	teamsErr   error

	// assignable is what a read of who can be assigned answers, assignableErr its failure,
	// and searched the words of each read, in order, with the kind of item each read through.
	assignable    *github.AssignableUsers
	assignableErr error
	searched      []string

	// assigned is who the pull request is assigned to, which AddAssignees adds to and
	// RemoveAssignees takes from, answering with it; assignErr and unassignErr fail the next
	// of each once, and assignBadToken refuses the token of the next assignment once.
	assigned       []string
	assignErr      error
	unassignErr    error
	assignBadToken bool
}

func (g *fakeGitHub) FetchAssignable(
	_ context.Context, _ github.Token, kind item.Kind, _, query string,
) (*github.AssignableUsers, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callAssignable)
	g.searched = append(g.searched, string(kind)+":"+query)

	switch {
	case g.assignableErr != nil:
		return nil, g.assignableErr
	case g.assignable == nil:
		return &github.AssignableUsers{People: []github.Person{}}, nil
	default:
		return g.assignable, nil
	}
}

func (g *fakeGitHub) AddAssignees(_ context.Context, _ github.Token, _ item.Ref, logins []string) (*github.Edited, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callAssign)

	switch {
	case g.assignBadToken:
		g.assignBadToken = false

		return nil, githubtest.BadCredentials()
	case g.assignErr != nil:
		err := g.assignErr
		g.assignErr = nil

		return nil, err
	}

	g.assigned = append(slices.Clone(g.assigned), logins...)

	return &github.Edited{UpdatedAt: testNow, Assignees: append([]string{}, g.assigned...)}, nil
}

func (g *fakeGitHub) RemoveAssignees(_ context.Context, _ github.Token, _ item.Ref, logins []string) (*github.Edited, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callUnassign)

	if g.unassignErr != nil {
		err := g.unassignErr
		g.unassignErr = nil

		return nil, err
	}

	g.assigned = slices.DeleteFunc(slices.Clone(g.assigned), func(a string) bool { return slices.Contains(logins, a) })

	return &github.Edited{UpdatedAt: testNow, Assignees: append([]string{}, g.assigned...)}, nil
}

func (g *fakeGitHub) FetchPullReview(_ context.Context, _ github.Token, _, compareHead string) (*github.PullReview, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callReview)
	g.compared = append(g.compared, compareHead)

	if len(g.reviews) > 0 {
		r := g.reviews[0]
		g.reviews = g.reviews[1:]

		return r, nil
	}

	if g.review == nil {
		return nil, errNotCalled
	}

	return g.review, nil
}

func (g *fakeGitHub) FetchPullDiff(context.Context, github.Token, item.Ref, string) (*github.PullDiff, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callDiff)

	if g.diff == nil {
		return nil, errNotCalled
	}

	return g.diff, nil
}

func (g *fakeGitHub) FetchMergeState(ctx context.Context, _ github.Token, _ string) (*github.MergeState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callState)

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if g.stateErr != nil && g.calls.Count(callState) > g.stateOK {
		return nil, g.stateErr
	}

	if len(g.states) == 0 {
		return open(github.MergeStateBlocked, headA), nil
	}

	s := g.states[0]
	if len(g.states) > 1 {
		g.states = g.states[1:]
	}

	return s, nil
}

// FetchOwnMergeState answers as FetchMergeState does, with own beside it, a copy.
func (g *fakeGitHub) FetchOwnMergeState(ctx context.Context, tok github.Token, id string) (*github.MergeState, error) {
	state, err := g.FetchMergeState(ctx, tok, id)
	if err != nil || !state.Found {
		return state, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callOwn)

	out := *state

	if g.own != nil {
		own := *g.own
		out.Own = &own
	}

	return &out, nil
}

func (g *fakeGitHub) SubmitReview(
	_ context.Context, _ github.Token, _ item.Ref, in github.ReviewInput,
) (*github.SubmittedReview, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callSubmit)

	if g.submitErr != nil {
		return nil, g.submitErr
	}

	g.sent = append(g.sent, in)

	if g.submitted != nil {
		g.submitted()
	}

	return &github.SubmittedReview{ID: 1, State: "APPROVED", CommitID: in.CommitID, SubmittedAt: testNow}, nil
}

func (g *fakeGitHub) MergePull(_ context.Context, _ github.Token, _ item.Ref, in github.MergeInput) (*github.Merged, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callMerge)

	if g.mergeOnce != nil {
		err := g.mergeOnce
		g.mergeOnce = nil

		return nil, err
	}

	if g.mergeErr != nil {
		return nil, g.mergeErr
	}

	g.merges = append(g.merges, in)

	return &github.Merged{SHA: headB}, nil
}

func (g *fakeGitHub) EnableAutoMerge(
	_ context.Context, _ github.Token, _ item.Ref, _, method, head string,
) (*github.AutoMerge, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callAuto)

	if g.autoErr != nil {
		err := g.autoErr
		g.autoErr = nil

		return nil, err
	}

	g.autos = append(g.autos, method+"@"+head)

	return &github.AutoMerge{Method: method, EnabledAt: testNow}, nil
}

func (g *fakeGitHub) UpdateBranch(context.Context, github.Token, item.Ref, string) (*github.BranchUpdate, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callUpdate)

	if g.updateErr != nil {
		return nil, g.updateErr
	}

	return &github.BranchUpdate{Message: "Updating pull request branch."}, nil
}

func (g *fakeGitHub) AddComment(_ context.Context, _ github.Token, _ item.Ref, body string) (*github.Comment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callComment)

	if g.commentOnce != nil {
		err := g.commentOnce
		g.commentOnce = nil

		return nil, err
	}

	if g.commentErr != nil {
		return nil, g.commentErr
	}

	g.comments = append(g.comments, body)

	return &github.Comment{ID: 1, CreatedAt: commentedAt}, nil
}

func (g *fakeGitHub) ClosePull(context.Context, github.Token, item.Ref) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callClose)

	if g.closeOnce != nil {
		err := g.closeOnce
		g.closeOnce = nil

		return err
	}

	return g.closeErr
}

func (g *fakeGitHub) MarkPullReady(context.Context, github.Token, item.Ref, string) (time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callReady)

	return draftAnswer(g.draftErr)
}

func (g *fakeGitHub) ConvertPullToDraft(context.Context, github.Token, item.Ref, string) (time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callDraft)

	return draftAnswer(g.draftErr)
}

// draftAnswer is the fake's answer to a change of the draft: GitHub's time of it, or err
// with none.
func draftAnswer(err error) (time.Time, error) {
	if err != nil {
		return time.Time{}, err
	}

	return draftAt, nil
}

func (g *fakeGitHub) ApproveWorkflowRun(_ context.Context, _ github.Token, name repo.Name, runID int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callApprove)

	if err := g.approveOnce[runID]; err != nil {
		delete(g.approveOnce, runID)

		return err
	}

	if err := g.approveErrs[runID]; err != nil {
		return err
	}

	g.approved = append(g.approved, name.String()+":"+strconv.FormatInt(runID, 10))

	return nil
}

func (g *fakeGitHub) AddLabels(_ context.Context, _ github.Token, _ item.Ref, names []string) ([]github.Label, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callLabel)

	if g.labelErr != nil {
		err := g.labelErr
		g.labelErr = nil

		return nil, err
	}

	g.labeled = append(g.labeled, "+"+strings.Join(names, ","))

	return []github.Label{}, nil
}

func (g *fakeGitHub) RemoveLabel(_ context.Context, _ github.Token, _ item.Ref, name string) ([]github.Label, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callUnlabel)

	if err := g.unlabelErrs[name]; err != nil {
		delete(g.unlabelErrs, name)

		return nil, err
	}

	g.labeled = append(g.labeled, "-"+name)

	return []github.Label{}, nil
}

func (g *fakeGitHub) RequestReview(_ context.Context, _ github.Token, _ item.Ref, login string) (*github.Edited, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callRequest)

	if g.requestErr != nil {
		err := g.requestErr
		g.requestErr = nil

		return nil, err
	}

	g.asked = append(g.asked, login)

	return &github.Edited{
		UpdatedAt: testNow, ReviewRequests: github.ReviewRequests{Users: append(slices.Clone(g.asks), login), Teams: []string{}},
	}, nil
}

func (g *fakeGitHub) FetchTimeline(
	_ context.Context, _ github.Token, kind item.Kind, _, before string,
) (*github.TimelinePage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callEarlier)
	g.befores = append(g.befores, before)

	switch {
	case kind != item.KindPR:
		return nil, github.ErrInvalidItemRef
	case g.earlierErr != nil:
		return nil, g.earlierErr
	case g.earlier == nil:
		return nil, errNotCalled
	default:
		return g.earlier, nil
	}
}

func (g *fakeGitHub) RequestReviewers(
	_ context.Context, _ github.Token, _ item.Ref, want github.ReviewRequests,
) (*github.Edited, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callAsk)

	switch {
	case g.askBadToken:
		g.askBadToken = false

		return nil, githubtest.BadCredentials()
	case g.askErr != nil:
		err := g.askErr
		g.askErr = nil

		return nil, err
	}

	g.reviewers.Users = append(slices.Clone(g.reviewers.Users), want.Users...)
	g.reviewers.Teams = append(slices.Clone(g.reviewers.Teams), want.Teams...)

	return &github.Edited{UpdatedAt: testNow, ReviewRequests: g.answered()}, nil
}

func (g *fakeGitHub) RemoveReviewRequests(
	_ context.Context, _ github.Token, _ item.Ref, drop github.ReviewRequests,
) (*github.Edited, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callUnask)

	switch {
	case g.unaskBadToken:
		g.unaskBadToken = false

		return nil, githubtest.BadCredentials()
	case g.unaskErr != nil:
		err := g.unaskErr
		g.unaskErr = nil

		return nil, err
	}

	g.reviewers.Users = slices.DeleteFunc(slices.Clone(g.reviewers.Users), func(u string) bool { return slices.Contains(drop.Users, u) })
	g.reviewers.Teams = slices.DeleteFunc(slices.Clone(g.reviewers.Teams), func(t string) bool { return slices.Contains(drop.Teams, t) })

	return &github.Edited{UpdatedAt: testNow, ReviewRequests: g.answered()}, nil
}

func (g *fakeGitHub) FetchRepoPeople(ctx context.Context, _ github.Token, _ string) (*github.RepoPeople, error) {
	g.mu.Lock()
	g.count(callPeople)
	wait, read, err := g.peopleWait, g.repoPeople, g.peopleErr
	g.mu.Unlock()

	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	switch {
	case err != nil:
		return nil, err
	case read == nil:
		return nil, errNotCalled
	default:
		return read, nil
	}
}

func (g *fakeGitHub) FetchRepoTeams(context.Context, github.Token, repo.Name) ([]github.Team, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.count(callTeams)

	return g.repoTeams, g.teamsErr
}

// answered is who the pull request asks to review, as GitHub answers an edit: both lists,
// never nil. The caller holds mu.
func (g *fakeGitHub) answered() github.ReviewRequests {
	return github.ReviewRequests{
		Users: append([]string{}, g.reviewers.Users...), Teams: append([]string{}, g.reviewers.Teams...),
	}
}

// count records a request named name.
func (g *fakeGitHub) count(name string) { g.calls.Add(name) }

// called returns how many requests named name were made.
func (g *fakeGitHub) called(name string) int { return g.calls.Count(name) }

// requests names the requests made since the sheet last read the pull request, in order.
func (g *fakeGitHub) requests() []string { return g.calls.Since(callReview, callDiff) }

// fakeSettings is the settings the sheet follows.
type fakeSettings struct {
	pref      MethodPref
	bypassOwn bool
	cfg       sensitive.Config
	ignored   *ignoredWorkflows
	err       error
}

// ignoredWorkflows is the workflows whose held runs never count, which a test changes while
// the sheet is open.
type ignoredWorkflows struct {
	mu    sync.Mutex
	names []string
}

// set replaces the names.
func (w *ignoredWorkflows) set(names ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.names = names
}

func (s fakeSettings) IgnoredWorkflows(context.Context) ([]string, error) {
	if s.ignored == nil {
		return nil, s.err
	}

	s.ignored.mu.Lock()
	defer s.ignored.mu.Unlock()

	return slices.Clone(s.ignored.names), s.err
}

func (s fakeSettings) MergePrefs(context.Context) (Prefs, error) {
	prefs := Prefs{Method: s.pref, BypassOwn: s.bypassOwn}
	if prefs.Method == "" {
		prefs.Method = PrefRepo
	}

	return prefs, s.err
}

func (s fakeSettings) Sensitive(context.Context) (sensitive.Config, error) {
	if s.cfg.Scope == "" {
		return sensitive.DefaultConfig(), s.err
	}

	return s.cfg, s.err
}

// fakeReplies is the prompt library's replies.
type fakeReplies struct {
	list ReplyList
	fill string
	err  error
}

func (r fakeReplies) Offered(context.Context, ReplyAction) (ReplyList, error) {
	return r.list, r.err
}

func (r fakeReplies) Fill(context.Context, int64, int64) (string, error) {
	return r.fill, r.err
}

// harness is a Service over a fresh database holding pull request #7, with fakes.
type harness struct {
	svc    *Service
	db     *sql.DB
	inbox  *fakeInbox
	github *fakeGitHub
	clock  *testutil.Clock
	events *testutil.Events
	logs   *testutil.Logs
	merges *fakeMerges
	people *fakePeople

	// assignable is the directory the assignee Finder learns into and offers from.
	assignable *assigneestest.Directory

	// ignored is the workflows whose held runs never count, as the settings say.
	ignored *ignoredWorkflows
}

// newHarness returns a harness whose GitHub answers with review and diff at headA.
func newHarness(t *testing.T) *harness {
	t.Helper()

	db := testutil.DB(t)
	require.Equal(t, []int64{pullID}, storePulls(t, db, 1, 1), "the pull request the sheet shows")

	h := &harness{
		db: db, inbox: &fakeInbox{pull: storedPull()}, clock: testutil.NewClock(testNow), events: &testutil.Events{},
		github: &fakeGitHub{review: pullReview(headA, github.MergeStateClean), diff: pullDiff(headA)},
		logs:   &testutil.Logs{},
		merges: &fakeMerges{}, ignored: &ignoredWorkflows{}, people: newFakePeople(), assignable: assigneestest.NewDirectory(),
	}

	h.svc = h.service(fakeSettings{ignored: h.ignored}, fakeReplies{})

	return h
}

// service builds the Service over the harness's fakes with settings and replies.
func (h *harness) service(settings Settings, replies Replies) *Service {
	return NewService(Config{
		Pool: h.db, Inbox: h.inbox, GitHub: h.github, Settings: settings, Replies: replies, Events: h.events,
		Merges: h.merges, People: h.people, Assignees: assignees.NewFinder(h.assignable, nil), Clock: h.clock,
		Logger: h.logs.Logger(),
	})
}

// refreshed refreshes the pull request, which must succeed.
func (h *harness) refreshed(t *testing.T) Review {
	t.Helper()

	r, err := h.svc.Refresh(t.Context(), pullID)
	require.NoError(t, err)

	return r
}

// pullReview is what GitHub says about #7 at head in merge state status, which the user may
// update while it is behind, and close.
func pullReview(head, status string) *github.PullReview {
	return &github.PullReview{
		Update: github.ItemUpdate{
			Found: true,
			Item: github.Item{
				IsPR: true, NodeID: nodePR, Number: 7, Title: "Add the widget cache", State: github.StateOpen,
				AuthorLogin: octoOther, RepoOwner: "acme-org", RepoName: "example-repo", UpdatedAt: updatedAt,
			},
			Details: github.ItemDetails{HeadOID: head},
		},
		Body: "Adds a cache.\n\n![chart](https://example.com/x.png)", BaseRef: "main", MergeState: status,
		ViewerCanEnableAutoMerge: true, ViewerCanUpdateBranch: status == github.MergeStateBehind, ViewerCanClose: true,
		Reviews: []github.Review{{Author: "octo-reviewer", State: "APPROVED", Commit: headB, SubmittedAt: testNow}},
		Checks: []github.Check{
			{Kind: github.CheckKindRun, Name: "test", State: "SUCCESS", Outcome: github.CheckPassed, Required: true},
		},
	}
}

// pullDiff is #7's files at head: a source file, and a workflow.
func pullDiff(head string) *github.PullDiff {
	return &github.PullDiff{Head: head, Total: 3, Complete: true, Files: []github.PullFile{
		{Path: cacheFile, Status: "modified", Patch: "@@ -1,2 +1,3 @@\n line\n-old\n+new\n+added", HasPatch: true, Additions: 2, Deletions: 1},
		{Path: ".github/workflows/ci.yml", Status: "modified", Patch: "@@ -1 +1 @@\n-a\n+b", HasPatch: true, Additions: 1, Deletions: 1},
		{Path: "logo.png", Status: "added"},
	}}
}

// fakeMerges records the repositories the sheet's merges went into, as the Release page's
// Refresher hears them.
type fakeMerges struct {
	mu    sync.Mutex
	names []repo.Name
}

func (f *fakeMerges) Merged(name repo.Name) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.names = append(f.names, name)
}

// heard returns the repositories heard so far.
func (f *fakeMerges) heard() []repo.Name {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.names)
}

// fakePeople is the People directory, in memory: what Ranked answers, and what the sheet
// handed it.
type fakePeople struct {
	mu sync.Mutex

	// dir is what Ranked answers; a read recorded makes it current, and a failure recorded
	// holds the next read off.
	dir Directory

	// learned is everything Learn kept, in order; listed and asked each team list SetTeams
	// kept, as its teams list and as asked to review; reads and failed count the reads it
	// recorded, each read as "pulls org".
	learned []PersonSeen
	listed  [][]TeamCandidate
	asked   [][]TeamCandidate
	reads   []string
	failed  int

	// err fails every call.
	err error
}

// newFakePeople is a directory that knows no one, with a read due.
func newFakePeople() *fakePeople {
	return &fakePeople{dir: Directory{People: []KnownPerson{}, Teams: []TeamCandidate{}, Stale: true}}
}

func (f *fakePeople) Learn(_ context.Context, _ repo.Name, seen []PersonSeen) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return f.err
	}

	f.learned = append(f.learned, seen...)

	return nil
}

func (f *fakePeople) SetTeams(_ context.Context, _ repo.Name, teams []TeamCandidate, listed bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return f.err
	}

	if listed {
		f.listed = append(f.listed, teams)
	} else {
		f.asked = append(f.asked, teams)
	}

	return nil
}

func (f *fakePeople) MarkRead(_ context.Context, _ repo.Name, pulls int, org bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return f.err
	}

	f.reads = append(f.reads, strconv.Itoa(pulls)+" "+strconv.FormatBool(org))
	f.dir.Stale, f.dir.ReadAt, f.dir.Pulls, f.dir.Org = false, testNow, pulls, org

	return nil
}

func (f *fakePeople) MarkFailed(context.Context, repo.Name) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.failed++
	f.dir.Stale = false

	return f.err
}

func (f *fakePeople) Ranked(context.Context, repo.Name) (Directory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return Directory{}, f.err
	}

	d := f.dir
	d.People, d.Teams = slices.Clone(d.People), slices.Clone(d.Teams)

	return d, nil
}

func (f *fakePeople) Summary(context.Context) (PeopleSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	people := map[string]bool{}
	for _, s := range f.learned {
		people[strings.ToLower(s.Login)] = true
	}

	return PeopleSummary{People: len(people), Repos: min(len(people), 1)}, f.err
}

func (f *fakePeople) Forget(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return f.err
	}

	f.learned, f.listed, f.asked, f.reads = nil, nil, nil, nil
	f.dir = Directory{People: []KnownPerson{}, Teams: []TeamCandidate{}, Stale: true}

	return nil
}

// seenAs lists what the directory learned in role, as "login #number" with "+" for access.
func (f *fakePeople) seenAs(role string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out []string

	for _, s := range f.learned {
		if s.Role != role {
			continue
		}

		entry := s.Login + " #" + strconv.Itoa(s.Number)
		if s.Access {
			entry += "+"
		}

		out = append(out, entry)
	}

	return out
}
