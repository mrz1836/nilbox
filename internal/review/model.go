package review

import (
	"slices"

	"github.com/mrz1836/nilbox/internal/bump"
	"github.com/mrz1836/nilbox/internal/sensitive"
	"github.com/mrz1836/nilbox/internal/timeline"
)

// Action is something the review sheet can do with a pull request.
type Action string

// The sheet's actions.
const (
	// ActionNone is no action: the primary of a sheet that can do nothing now.
	ActionNone Action = ""

	// ActionApprove approves the pull request.
	ActionApprove Action = "approve"

	// ActionApproveMerge approves it, then merges it once GitHub says it can.
	ActionApproveMerge Action = "approve_merge"

	// ActionApproveAutoMerge approves it and turns on auto-merge, so GitHub merges it once
	// its requirements are met.
	ActionApproveAutoMerge Action = "approve_auto_merge"

	// ActionMerge merges it now.
	ActionMerge Action = "merge_now"

	// ActionAutoMerge turns on auto-merge without a review.
	ActionAutoMerge Action = "auto_merge"

	// ActionMergeBypass merges it now past the branch's rules, for a user GitHub lets do so,
	// such as a repository admin. It is only ever the user's explicit, confirmed choice.
	ActionMergeBypass Action = "merge_bypass"

	// ActionApproveMergeBypass approves it, then merges it now past the branch's rules, for a
	// user GitHub lets do so. Like ActionMergeBypass it is only ever the user's explicit,
	// confirmed choice, and never the sheet's button.
	ActionApproveMergeBypass Action = "approve_merge_bypass"

	// ActionRequestChanges requests changes.
	ActionRequestChanges Action = "request_changes"

	// ActionComment leaves a review that only comments.
	ActionComment Action = "comment"

	// ActionUpdateBranch merges the base branch into the pull request's branch.
	ActionUpdateBranch Action = "update_branch"

	// ActionRebaseBot asks Dependabot to rebase its pull request, with a comment.
	ActionRebaseBot Action = "rebase_bot"

	// ActionClose closes the pull request without merging it. It is never the sheet's
	// button, and always asks first.
	ActionClose Action = "close"

	// ActionApproveRuns approves the head commit's workflow runs GitHub holds for a
	// maintainer's approval, as it does a fork's. It sends no text, and is never the sheet's
	// button.
	ActionApproveRuns Action = "approve_runs"

	// ActionRerequestReview asks GitHub to request the user's own review again, once the
	// author pushed since the user requested changes. It dismisses nothing (the user's next
	// review replaces the standing one), sends no text, and is never the sheet's button.
	ActionRerequestReview Action = "rerequest_review"

	// ActionMarkReady marks a draft ready for review, so it can merge once its checks and
	// reviews allow, and GitHub asks the reviewers its rules name. It is the button of the
	// user's own draft.
	ActionMarkReady Action = "mark_ready"

	// ActionConvertToDraft turns a pull request back into a draft, which can't merge until
	// it is marked ready again. It is never the sheet's button.
	ActionConvertToDraft Action = "convert_to_draft"
)

// changesDraft reports an action that marks the pull request ready for review or turns it
// back into a draft.
func (a Action) changesDraft() bool {
	return a == ActionMarkReady || a == ActionConvertToDraft
}

// changesState reports an action that changes the pull request's state with no review of
// its own: a close, or a change of the draft, each going as changeState says.
func (a Action) changesState() bool {
	return a == ActionClose || a.changesDraft()
}

// merges reports an action that merges the pull request, now or once it can: every one
// of them asks the user to confirm first.
func (a Action) merges() bool {
	return slices.Contains([]Action{
		ActionApproveMerge, ActionApproveAutoMerge, ActionMerge, ActionAutoMerge, ActionMergeBypass,
		ActionApproveMergeBypass,
	}, a)
}

// reviews reports an action that submits a review.
func (a Action) reviews() bool {
	return slices.Contains([]Action{
		ActionApprove, ActionApproveMerge, ActionApproveAutoMerge, ActionApproveMergeBypass, ActionRequestChanges,
		ActionComment,
	}, a)
}

// commentsFirst reports an action with no review of its own that posts the user's text and
// line comments, when there are any, as a comment first: a merge with no review, after
// which the user's own pull request, where GitHub refuses an approval, shows it was
// reviewed, a close, which says why, and a change of the draft, which tells the reviewers
// what to look at, or why it went back. Decide marks each offer with it
// (Offer.CommentsFirst), which is what Act and the window go by.
func (a Action) commentsFirst() bool {
	return slices.Contains([]Action{ActionMerge, ActionMergeBypass, ActionAutoMerge, ActionClose}, a) || a.changesDraft()
}

// MergeMethod is how GitHub merges a pull request, as its GraphQL API names it.
type MergeMethod string

// The merge methods.
const (
	// MethodNone is no method: auto-merge off, or an action that merges nothing.
	MethodNone MergeMethod = ""

	MethodMerge  MergeMethod = "MERGE"
	MethodSquash MergeMethod = "SQUASH"
	MethodRebase MergeMethod = "REBASE"
)

// MethodPref is how the user chose to merge (the review.mergeMethod setting): as each
// repository offers first, or with one method wherever it is allowed.
type MethodPref string

// The merge method choices, as the settings store them.
const (
	PrefRepo   MethodPref = "repo"
	PrefSquash MethodPref = "squash"
	PrefMerge  MethodPref = "merge_commit"
	PrefRebase MethodPref = "rebase_merge"
)

// Prefs are the user's settings that Decide follows: how to merge, and whether the sheet's
// button merges past the rules the user's own pull request when an approval from someone
// else is all it lacks, and a bot's the rules still hold back once the user approved it
// (the review.bypassOwn setting, bypassFirst).
type Prefs struct {
	Method    MethodPref
	BypassOwn bool
}

// method is the merge method a choice names, or "" for PrefRepo.
func (p MethodPref) method() MergeMethod {
	switch p {
	case PrefSquash:
		return MethodSquash
	case PrefMerge:
		return MethodMerge
	case PrefRebase:
		return MethodRebase
	case PrefRepo:
		return ""
	default:
		return ""
	}
}

// Outcome is what an action came to.
type Outcome string

// Outcomes.
const (
	// OutcomeReviewed is a review submitted.
	OutcomeReviewed Outcome = "reviewed"

	// OutcomeMerged is a pull request merged, approved first or not.
	OutcomeMerged Outcome = "merged"

	// OutcomeAutoMerge is auto-merge turned on, approved first or not.
	OutcomeAutoMerge Outcome = "auto_merge"

	// OutcomeApprovedNotMerged is an approval GitHub took, and a merge it would not make
	// yet; Reason says why.
	OutcomeApprovedNotMerged Outcome = "approved_not_merged"

	// OutcomeCommentedNotMerged is the comment a merge posted first, which GitHub took, and
	// a merge, or auto-merge, it would not make; Reason says why.
	OutcomeCommentedNotMerged Outcome = "commented_not_merged"

	// OutcomeClosed is a pull request closed without merging, with the user's comment
	// posted first or not.
	OutcomeClosed Outcome = "closed"

	// OutcomeCommentedNotClosed is the comment a close posted first, which GitHub took, and
	// a close that failed; Reason says why.
	OutcomeCommentedNotClosed Outcome = "commented_not_closed"

	// OutcomeBranchUpdating is a branch update GitHub started.
	OutcomeBranchUpdating Outcome = "branch_updating"

	// OutcomeAskedBot is Dependabot asked to rebase.
	OutcomeAskedBot Outcome = "asked_bot"

	// OutcomeRunsApproved is the held workflow runs approved, all of them or, when GitHub
	// refused one after approving others, some; Reason then says why.
	OutcomeRunsApproved Outcome = "runs_approved"

	// OutcomeRunsOnGitHub is an approval of the held workflow runs that GitHub made none
	// of, refusing each for what the run is (github.ErrRunNotApprovable): it approves them
	// only on its site, and the sheet shows them as waiting there from then on. Nothing
	// changed on GitHub, and it is no error.
	OutcomeRunsOnGitHub Outcome = "runs_on_github"

	// OutcomePushedSince is an action refused, or never sent, because the pull request was
	// pushed to since the sheet read it.
	OutcomePushedSince Outcome = "pushed_since"

	// OutcomeReviewRerequested is the user's review requested again: the pull request asks
	// them by name, and is back in the Review requested list.
	OutcomeReviewRerequested Outcome = "review_rerequested"

	// OutcomeMarkedReady is a draft marked ready for review, and OutcomeConvertedToDraft a
	// pull request turned back into a draft, each with the user's comment posted first or
	// not.
	OutcomeMarkedReady      Outcome = "marked_ready"
	OutcomeConvertedToDraft Outcome = "converted_to_draft"

	// OutcomeCommentedNotChanged is the comment a change of the draft posted first, which
	// GitHub took, and the change, which failed; Reason says why.
	OutcomeCommentedNotChanged Outcome = "commented_not_changed"
)

// PatchState says whether a file's diff came with it, and why not.
type PatchState string

// Patch states.
const (
	// PatchShown is a file whose Patch holds its diff.
	PatchShown PatchState = ""

	// PatchOmitted is a file whose diff the cache holds but Open left out, past the size it
	// returns at once; Patches reads it.
	PatchOmitted PatchState = "omitted"

	// PatchNone is a file GitHub shows no diff for: a binary file, or one too large.
	PatchNone PatchState = "no_content"

	// PatchCapped is a file whose diff the cache did not keep, past its size per pull
	// request; GitHub shows it.
	PatchCapped PatchState = "cache_cap"
)

// ChangeKind is what kind of change a pull request makes, judged from its files.
type ChangeKind string

// Kinds of change.
const (
	ChangeDependencies ChangeKind = "dependencies"
	ChangeDocs         ChangeKind = "docs"
	ChangeTests        ChangeKind = "tests"
	ChangeCI           ChangeKind = "ci"
	ChangeCode         ChangeKind = "code"
)

// ReadyState is how close a pull request is to merging.
type ReadyState string

// Readiness states.
const (
	ReadyMerge     ReadyState = "ready"
	ReadyUnstable  ReadyState = "unstable"
	ReadyBlocked   ReadyState = "blocked"
	ReadyBehind    ReadyState = "behind"
	ReadyConflicts ReadyState = "conflicts"
	ReadyDraft     ReadyState = "draft"
	ReadyQueue     ReadyState = "queue"
	ReadyAutoMerge ReadyState = "auto_merge"
	ReadyUnknown   ReadyState = "unknown"
	ReadyClosed    ReadyState = "closed"
)

// ReplyAction is the review a reply is written for.
type ReplyAction string

// The reviews a reply can be for.
const (
	ReplyApprove        ReplyAction = "approve"
	ReplyRequestChanges ReplyAction = "request_changes"
	ReplyComment        ReplyAction = "comment"
)

// Review is everything the review sheet shows about one pull request.
type Review struct {
	// ID is the inbox item.
	ID int64 `json:"id"`

	// Repo is "owner/name", and Number, Title, and URL the pull request's.
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`

	// Advisory is the security advisory whose temporary private fork Repo is, or nil for a
	// pull request of any other repository.
	Advisory *AdvisoryFork `json:"advisory"`

	// State is OPEN, MERGED, or CLOSED, as GitHub last said.
	State string `json:"state"`

	// Author is who opened it, and IsBot whether that is a bot.
	Author string `json:"author"`
	IsBot  bool   `json:"isBot"`

	// Mine reports the signed-in user's own pull request.
	Mine bool `json:"mine"`

	Draft bool `json:"draft"`

	// HeadRef is the branch it merges from, and BaseRef the one it merges into.
	HeadRef string `json:"headRef"`
	BaseRef string `json:"baseRef"`

	// ReviewRequested reports that it is in the Review requested list.
	ReviewRequested bool `json:"reviewRequested"`

	Labels    []string `json:"labels"`
	Additions int      `json:"additions"`
	Deletions int      `json:"deletions"`
	Commits   int      `json:"commits"`
	Comments  int      `json:"comments"`

	// OpenedAt is when it was opened, as RFC 3339, or "".
	OpenedAt string `json:"openedAt"`

	// Body is the description, as markdown, BodyTrimmed whether the cache cut it short (its
	// page has all of it), EditedAt when it was last edited, or "", and Reactions its
	// reactions.
	Body        string              `json:"body"`
	BodyTrimmed bool                `json:"bodyTrimmed"`
	EditedAt    string              `json:"editedAt"`
	Reactions   []timeline.Reaction `json:"reactions"`

	// Bump is what a dependency update's title says about it, or nil for any other pull
	// request.
	Bump *bump.Update `json:"bump"`

	// Change is what kind of change it makes, and where.
	Change Change `json:"change"`

	// Files are the files it changes, in GitHub's order; TotalFiles counts them all, and
	// FilesComplete reports that Files holds every one.
	Files         []File `json:"files"`
	TotalFiles    int    `json:"totalFiles"`
	FilesComplete bool   `json:"filesComplete"`

	Checks []Check `json:"checks"`

	// Counts counts the head commit's checks by where they count, as the newest read of
	// them says: the sheet's own, or the inbox's when it read the pull request since, or the
	// sheet never did (Counts.Newer). MoreChecks is how many checks the sheet's read counted
	// past the ones Checks lists, the first hundred, which GitHub lists; 0 while the counts
	// are the inbox's.
	Counts     CheckCounts `json:"counts"`
	MoreChecks int         `json:"moreChecks"`

	// Moved reports that the inbox read the pull request since the sheet did, and found its
	// head, its checks, or its held runs moved: what the sheet read of them (Checks, Unrun,
	// and the conversation) is behind, and a read brings it up to date.
	Moved bool `json:"moved"`

	// Reviews are the summary's list of reviewers: each reviewer's latest review, whose text
	// is in Timeline, then who the pull request still asks to review and hasn't (Requested).
	Reviews []ReviewEntry `json:"reviews"`

	// CanEditReviewers reports that the user may change who it asks to review
	// (EditReviewers): it is open, the sheet has read it, and their account has triage
	// access or more.
	CanEditReviewers bool `json:"canEditReviewers"`

	// Assignees are who it is assigned to, as the sheet last read it or an edit since left
	// it, in GitHub's order, the user's marked; none before the sheet read them, and in a
	// read an older build cached. MoreAssignees is how many others GitHub has, which the read
	// didn't name. CanEditAssignees reports that the user may change them (EditAssignees):
	// it is open, the sheet has read who it is assigned to, and their account has triage
	// access or more.
	Assignees        []Assignee `json:"assignees"`
	MoreAssignees    int        `json:"moreAssignees"`
	CanEditAssignees bool       `json:"canEditAssignees"`

	// Timeline is the newest page of the conversation, oldest first: its comments, its
	// reviews with their line comments, and its events.
	Timeline timeline.Page `json:"timeline"`

	// LastSeenAt is GitHub's time of the newest activity in the read the sheet showed when
	// the user last opened the pull request, "" before then: what is newer is new to them.
	LastSeenAt string `json:"lastSeenAt"`

	// CommitList is its newest commits, oldest first, at most github.PullCommitsMax, and
	// EarlierCommits how many came before them, which GitHub lists; none before the sheet
	// read them. Commits counts them all.
	CommitList     []Commit `json:"commitList"`
	EarlierCommits int      `json:"earlierCommits"`

	// YourReview is the signed-in user's own standing review, the latest that approved it or
	// requested changes, and what happened to the branch since; nil with none, or before the
	// sheet read it.
	YourReview *YourReview `json:"yourReview"`

	// Unrun are the head commit's workflow runs that ended without a check and without
	// passing (Unrun), which the checks list names beneath it.
	Unrun []Unrun `json:"unrun"`

	// Behind reports an open pull request whose branch is behind its base, as the sheet last
	// read it: GitHub lets the user update the branch (which it does only for one behind),
	// the rules hold it back for being behind, or the compare counted commits it lacks; and
	// BehindBy is how many commits, 0 when the read couldn't tell.
	Behind   bool `json:"behind"`
	BehindBy int  `json:"behindBy"`

	// Closes are the issues it closes once it merges, the first ten, and MoreCloses how many
	// others.
	Closes     []Closing `json:"closes"`
	MoreCloses int       `json:"moreCloses"`

	// Readiness says how close it is to merging.
	Readiness Readiness `json:"readiness"`

	// Offers are the actions the sheet offers, and Primary the one its button runs, or
	// ActionNone, when the button runs nothing: it only opens the menu while any offer is
	// enabled, such as a write to the branch that is never the button on its own.
	Offers  []Offer `json:"offers"`
	Primary Action  `json:"primary"`

	// OwnAwaitsApproval reports the user's own pull request that the rules hold back only
	// for an approval from someone else, which GitHub offers to merge past the rules now: the
	// one a routine the user allowed may merge past them.
	OwnAwaitsApproval bool `json:"ownAwaitsApproval"`

	// MergeMethods are the methods the repository allows, and DefaultMethod the one a
	// merge uses unless the user picks another.
	MergeMethods  []MergeMethod `json:"mergeMethods"`
	DefaultMethod MergeMethod   `json:"defaultMethod"`

	// AutoMerge is the method auto-merge merges with, "" while it is off.
	AutoMerge MergeMethod `json:"autoMerge"`

	// Head is the head commit everything above was read at, which an action names.
	Head string `json:"head"`

	// FetchedAt is when the sheet last read the pull request from GitHub, as RFC 3339, or
	// "" before it has.
	FetchedAt string `json:"fetchedAt"`

	// Stale reports that what the sheet shows is not current: it was never read from
	// GitHub, or the inbox has seen a push since.
	Stale bool `json:"stale"`
}

// Change is what kind of change a pull request makes.
type Change struct {
	Kind ChangeKind `json:"kind"`

	// Label names the kind, as in "Dependency update".
	Label string `json:"label"`

	// Areas are the folders it changes most, at most three, most changed first ("." for
	// the root).
	Areas []string `json:"areas"`
}

// File is one file a pull request changes.
type File struct {
	Path         string `json:"path"`
	PreviousPath string `json:"previousPath"`

	// Status is GitHub's word for the change: added, removed, modified, renamed, ...
	Status string `json:"status"`

	Additions int `json:"additions"`
	Deletions int `json:"deletions"`

	// Patch is the file's diff, when PatchState is PatchShown.
	Patch      string     `json:"patch"`
	PatchState PatchState `json:"patchState"`

	// Category is the short name of the sensitive category the file is in, and Level that
	// category's level; "" for a file in none.
	Category string          `json:"category"`
	Level    sensitive.Level `json:"level"`
}

// FilePatch is one file's diff, as Patches reads it.
type FilePatch struct {
	Path       string     `json:"path"`
	Patch      string     `json:"patch"`
	PatchState PatchState `json:"patchState"`
}

// Check is one check run or commit status on the head commit.
type Check struct {
	Name     string `json:"name"`
	Workflow string `json:"workflow"`

	// State is GitHub's word, and Outcome where the check counts: passed, failed, pending,
	// or skipped.
	State   string `json:"state"`
	Outcome string `json:"outcome"`

	URL      string `json:"url"`
	Required bool   `json:"required"`
}

// CheckCounts counts a pull request's checks on its head commit by where they count, as
// GitHub's rollup counts them, over every check.
type CheckCounts struct {
	// State is GitHub's overall result: SUCCESS, FAILURE, ERROR, PENDING, or EXPECTED; ""
	// with no checks.
	State   string `json:"state"`
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Pending int    `json:"pending"`
	Skipped int    `json:"skipped"`

	// At is when they were read, as RFC 3339, or "" when no read counted them, as in a cache
	// an older build kept, whose list alone counts its checks.
	At string `json:"at"`

	// Newer reports counts the inbox read after the sheet last read the pull request
	// (Review.FetchedAt), or before it ever did: the checks list, the held runs, and the
	// conversation the sheet shows are older than they are.
	Newer bool `json:"newer"`
}

// Unrun is a workflow run on the head commit that ended without any check and without
// passing, which GitHub counts in the merge state though no check shows it: its workflow
// (or app), and whether it waits for a maintainer's approval, as a fork's runs do, rather
// than having failed to start.
type Unrun struct {
	Name     string `json:"name"`
	Approval bool   `json:"approval"`

	// OnGitHub reports a run waiting for approval that GitHub approves only on its site,
	// never through the sheet: one it holds for another reason than a fork pull request's
	// own run or the Actions bot's (github.UnrunSuite.OnGitHub), or one it refused to
	// approve from the sheet for what it is while the app runs (Service remembers it).
	OnGitHub bool `json:"onGitHub"`

	// RunID is the GitHub Actions run's ID, which an approval names, and URL its page; 0
	// and "" for another app's suite, and in a context an older build cached, until the
	// sheet reads it again.
	RunID int64  `json:"runId"`
	URL   string `json:"url"`

	// Ignored reports a run waiting for approval that doesn't count toward where the pull
	// request stands (heldruns.Ignored): one of a workflow the user ignores, or one GitHub
	// approves only on its site while GitHub doesn't report the merge blocked. The sheet
	// names it quietly beneath its checks, never offers to approve it, and leaves it out of
	// the readiness. It is worked out as the sheet is built, from the settings then; the
	// cache never holds it set.
	Ignored bool `json:"ignored"`
}

// Closing is an issue a pull request closes once it merges: its repository as "owner/name",
// its number, title, and page, and its state, with the reason it was closed, as GitHub
// says them.
type Closing struct {
	Repo        string      `json:"repo"`
	Number      int         `json:"number"`
	Title       string      `json:"title"`
	URL         string      `json:"url"`
	State       IssueState  `json:"state"`
	StateReason IssueReason `json:"stateReason"`
}

// IssueState is an issue's state, as GitHub's GraphQL API names it.
type IssueState string

// The issue states.
const (
	IssueOpen   IssueState = "OPEN"
	IssueClosed IssueState = "CLOSED"
)

// IssueReason is why an issue was closed, or reopened, as GitHub's GraphQL API names it.
type IssueReason string

// The reasons.
const (
	// ReasonNone is an issue never closed, or one closed before GitHub kept a reason.
	ReasonNone       IssueReason = ""
	ReasonCompleted  IssueReason = "COMPLETED"
	ReasonNotPlanned IssueReason = "NOT_PLANNED"
	ReasonDuplicate  IssueReason = "DUPLICATE"
	ReasonReopened   IssueReason = "REOPENED"
)

// ReviewEntry is one reviewer's latest review: who, its state, and its page, whose URL the
// conversation's entry of it has too. A reviewer the pull request asks to review and who
// hasn't has no state, no page, and no time; Requested marks a request, of one who has
// reviewed too when they were asked again, and Team a team's, whose Author is "org/team".
type ReviewEntry struct {
	Author    string `json:"author"`
	State     string `json:"state"`
	URL       string `json:"url"`
	Requested bool   `json:"requested"`
	Team      bool   `json:"team"`

	// Mine reports the signed-in user's own entry, and Bot a review a bot left, as the sheet
	// read it; false in a context an older build cached, until the sheet reads it again.
	Mine bool `json:"mine"`
	Bot  bool `json:"bot"`

	// SubmittedAt is when it was submitted, as RFC 3339, or "".
	SubmittedAt string `json:"submittedAt"`

	// Outdated reports a review left on an earlier head.
	Outdated bool `json:"outdated"`
}

// Assignee is someone a pull request is assigned to: Mine says it is the user.
type Assignee struct {
	Login string `json:"login"`
	Mine  bool   `json:"mine"`
}

// Readiness says how close a pull request is to merging.
type Readiness struct {
	State ReadyState `json:"state"`

	// Sentence says it in a line, as in "Needs 1 approval · checks running".
	Sentence string `json:"sentence"`

	// Needs lists what it still needs, each a short phrase.
	Needs []string `json:"needs"`
}

// AdvisoryFork is the security advisory a pull request fixes in its temporary private fork
// (repo.Name.Advisory), as the fork's name says it.
type AdvisoryFork struct {
	// GHSA is the advisory's ID, and Repo the public repository it is for, "owner/name",
	// which the pull request merges into.
	GHSA string `json:"ghsa"`
	Repo string `json:"repo"`

	// URL is the advisory's page on GitHub, where the fork's pull requests merge.
	URL string `json:"url"`
}

// Offer is one action the sheet offers.
type Offer struct {
	Action Action `json:"action"`

	// Label says exactly what the action does, as in "Approve & squash-merge".
	Label string `json:"label"`

	// Enabled reports that the action can run now, and Reason, for one that can't, why.
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason"`

	// Confirm reports an action that asks the user to confirm first: every merge, and every
	// action with warnings, such as an update of Dependabot's branch.
	Confirm bool `json:"confirm"`

	// Warnings are what the user must accept before the action runs: Act refuses it unless
	// the request accepts them.
	Warnings []string `json:"warnings"`

	// Reviews reports an action that submits a review of its own, which the text and line
	// comments go with.
	Reviews bool `json:"reviews"`

	// CommentsFirst reports an action with no review of its own, a merge or a close, which
	// posts the text and line comments, when there are any, as a comment first, and
	// CommentBlocked why it can't post one now, with how to go ahead without it, or "" when
	// it can.
	CommentsFirst  bool   `json:"commentsFirst"`
	CommentBlocked string `json:"commentBlocked"`
}

// ActRequest is an action the user asked for.
type ActRequest struct {
	ItemID int64  `json:"itemId"`
	Action Action `json:"action"`

	// Head is the head commit the user saw. A pull request pushed to since is refused.
	Head string `json:"head"`

	// Body is the review's or comment's text. A merge with no review of its own (merge now,
	// past the rules, or when ready) and a close post it, with Comments, as a comment
	// first, when either holds anything.
	Body string `json:"body"`

	// Comments are the review's line comments.
	Comments []LineComment `json:"comments"`

	// Method is the merge method the user picked, or "" for the default.
	Method MergeMethod `json:"method"`

	// Accept reports that the user accepted the action's warnings.
	Accept bool `json:"accept"`

	// Routine is a routine's merge past the rules (pastrules.go), nil for anyone else's
	// action. Only Autopilot's Merge it sets it, through core: it is never in the JSON, so
	// the window can't.
	Routine *RoutineMerge `json:"-"`
}

// Result is what an action came to. A partial success, such as an approval GitHub took
// and a merge it would not make yet, is a result, never an error.
type Result struct {
	Outcome Outcome `json:"outcome"`

	// Message says what happened, for the toast.
	Message string `json:"message"`

	// Reason says why GitHub would not merge, for OutcomeApprovedNotMerged and
	// OutcomeCommentedNotMerged, why the close failed, for OutcomeCommentedNotClosed, or why
	// GitHub refused the rest of the runs, for OutcomeRunsApproved after some.
	Reason string `json:"reason"`

	// Steps are what happened, in order.
	Steps []string `json:"steps"`

	// Commented reports that a merge or a close posted the user's text and line comments as
	// a comment first, which GitHub took whatever the merge or the close came to, so the
	// draft no longer holds anything to send.
	Commented bool `json:"commented"`

	// LeftReview reports that the pull request left the Review requested list, and
	// LeftInbox that it left every list, merged or closed.
	LeftReview bool `json:"leftReview"`
	LeftInbox  bool `json:"leftInbox"`

	// Method is the method a merge or auto-merge uses, or "".
	Method MergeMethod `json:"method"`
}

// Reply is a review reply from the prompt library.
type Reply struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Nickname string      `json:"nickname"`
	Action   ReplyAction `json:"action"`
}

// ReplyList is the replies for one review, with the defaults.
type ReplyList struct {
	Replies []Reply `json:"replies"`

	// Default is the reply a review of a person's pull request starts with, and
	// DefaultBots one of a bot's; 0 for none, which starts with no text.
	Default     int64 `json:"default"`
	DefaultBots int64 `json:"defaultBots"`

	// Nudge is the comment reply a nudge of a pull request's author starts with, among the
	// comment replies; 0 for none, and for every other review.
	Nudge int64 `json:"nudge"`

	// DefaultFixed is the reply an approval of a pull request starts with once a fix pass
	// fixed something on it and pushed it, among the approval replies (a bot's pull request
	// keeps DefaultBots); 0 for every other review. It falls back to Default when none is
	// chosen.
	DefaultFixed int64 `json:"defaultFixed"`

	// FixStarted is the comment reply a fix pass tells its pull request's author with, among
	// the comment replies, so the window can show it before it is posted; 0 for none, which
	// posts no comment, and for every other review.
	FixStarted int64 `json:"fixStarted"`
}
