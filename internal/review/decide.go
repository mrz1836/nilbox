package review

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// The decision model is pure: Decide turns what is known about a pull request into the
// actions the sheet offers, which one its button runs, and how close the pull request is to
// merging. Act decides again, on the same facts, before it sends anything, and refuses an
// action that is not enabled, so the sheet can never ask for what the model would not
// offer. The rules that keep a merge safe:
//
//   - Nothing merges unless GitHub says it can now (CLEAN or HAS_HOOKS), or UNSTABLE after
//     the user accepts the failing checks: a merge never goes around branch protection on
//     its own. Only "merge past the rules" does, offered when GitHub lets the user (as it
//     does a repository admin), with every rule it skips to accept first, and never as the
//     sheet's button unless the user turned that on (Prefs.BypassOwn) and it is their own
//     pull request, waiting only on an approval from someone else, or a bot's they approved
//     that the rules still hold back.
//   - Nothing merges a draft, a pull request on a merge queue, or without write access. A
//     draft offers no merge at all: it offers to be marked ready for review in their place,
//     the button of the user's own draft, and a pull request that isn't one offers to be
//     turned back into a draft, never the button; each only to its author or a user with
//     write access, as GitHub lets no one else.
//   - Nothing merges a pull request on a security advisory's private fork, nor updates its
//     branch: GitHub merges every open one there at once, from the advisory's page.
//   - Nobody approves or requests changes on their own pull request.
//   - A pending review on GitHub blocks every review.
//   - Nothing closes a pull request but the user's confirmed choice: a close is never the
//     sheet's button.
//   - Nothing asks for the user's review again but their click, and only after they
//     requested changes and the author pushed since: it is never the sheet's button.

// Facts are what Decide knows about a pull request.
type Facts struct {
	// Mine reports the user's own pull request.
	Mine bool

	Draft bool

	// Advisory reports a pull request on a security advisory's temporary private fork,
	// which GitHub merges only from the advisory's page.
	Advisory bool

	// PendingReview reports a review of the user's started on GitHub and not submitted.
	PendingReview bool

	// MergeState is GitHub's mergeStateStatus: CLEAN, HAS_HOOKS, UNSTABLE, BLOCKED,
	// BEHIND, DIRTY, or UNKNOWN; "" before the sheet read it.
	MergeState string

	// MergeQueue reports a base branch that merges through its merge queue.
	MergeQueue bool

	// CanWrite reports write access to the repository, or more.
	CanWrite bool

	// CanClose reports that GitHub lets the user close the pull request (its own
	// viewerCanClose), as the sheet last read it; false before it read it.
	CanClose bool

	// CanUpdateBranch and CanAutoMerge say whether GitHub lets the user update the branch
	// and turn on auto-merge, and CanBypass whether it lets them merge past the branch's
	// rules, as a repository admin can.
	CanUpdateBranch bool
	CanAutoMerge    bool
	CanBypass       bool

	// AutoMerge is the merge method auto-merge is on with, or "" while it is off.
	AutoMerge MergeMethod

	// BehindBy is how many commits the base branch has that the head doesn't, as the sheet
	// last read it; 0 when it couldn't tell, or before it read it.
	BehindBy int

	// Bot reports a pull request a bot opened, and Dependabot one Dependabot opened, which
	// it keeps up to date itself when asked.
	Bot        bool
	Dependabot bool

	// ApprovedAtHead reports the user's own approval of the head commit.
	ApprovedAtHead bool

	// ReviewRequired reports that the repository still needs an approving review, and
	// ChangesRequested a request for changes standing.
	ReviewRequired   bool
	ChangesRequested bool

	// ChangesRequestedSince reports that the user's own standing review requested changes
	// and the branch moved since (Since: commits pushed on top of the reviewed one, or the
	// branch rewritten), as the inbox's Pushed since your review does; and AskedAgain that
	// the pull request asks the user by name to review it now.
	ChangesRequestedSince bool
	AskedAgain            bool

	// Checks count the head commit's checks: those required and failing or pending, and
	// any failing or pending.
	RequiredFailing int
	RequiredPending int
	Failing         int
	Pending         int

	// AwaitingApproval and NotStarted count the head commit's workflow runs that ended
	// without a check and without passing (Unrun): those waiting for a maintainer's
	// approval, as a fork's runs do, and those that failed to start. GitHub counts them in
	// the merge state (UNSTABLE) though no check shows them.
	AwaitingApproval int
	NotStarted       int

	// OnGitHub counts the runs awaiting approval that GitHub approves only on its site
	// (Unrun.OnGitHub), which the sheet never offers to approve, and Approvable the others
	// whose run ID the sheet read and that count, which an approval names; fewer than
	// approvalAsked in a cache an older build kept.
	OnGitHub   int
	Approvable int

	// Ignored counts the runs awaiting approval that don't count toward where the pull
	// request stands (Unrun.Ignored), which the readiness leaves out, and IgnoredApprovable
	// those of them that aren't OnGitHub, which the sheet doesn't offer to approve either.
	Ignored           int
	IgnoredApprovable int

	// Sensitive names the sensitive categories of danger level the pull request changes,
	// as in "Workflows", and ChangesWorkflows reports that the workflows category is among
	// them: runs approved would use the pull request's own versions of those files.
	Sensitive        []string
	ChangesWorkflows bool

	// Base is the branch it merges into.
	Base string

	// Methods are the merge methods the repository allows, and ViewerMethod the one
	// GitHub offers the user first.
	Methods      []MergeMethod
	ViewerMethod MergeMethod

	// Closed reports a pull request merged or closed since.
	Closed bool
}

// Plan is what Decide made of the facts.
type Plan struct {
	Offers    []Offer
	Primary   Action
	Readiness Readiness

	// Method is the merge method a merge uses unless the user picks another, and Methods
	// the ones the repository allows.
	Method  MergeMethod
	Methods []MergeMethod
}

// offer returns the plan's offer of action, and whether it has one.
func (p Plan) offer(action Action) (Offer, bool) {
	i := slices.IndexFunc(p.Offers, func(o Offer) bool { return o.Action == action })
	if i < 0 {
		return Offer{}, false
	}

	return p.Offers[i], true
}

// Decide works out the plan for a pull request from its facts and the user's settings.
func Decide(f Facts, prefs Prefs) Plan {
	method := chooseMethod(f.Methods, prefs.Method, f.AutoMerge, f.ViewerMethod)
	d := decider{f: f, method: method}

	p := Plan{Method: method, Methods: textutil.NonNil(slices.Clone(f.Methods)), Readiness: readiness(f)}

	if f.Closed {
		return p
	}

	p.Offers = d.offers()
	p.Primary = primary(f, p.Offers, prefs.BypassOwn)

	return p
}

// decider builds the offers.
type decider struct {
	f      Facts
	method MergeMethod
}

// offers lists every action that applies, enabled or with the reason it isn't, in the
// order the sheet's menu lists them: a draft's first, marking it ready for review, where a
// pull request that isn't one lists its merges, none of which a draft can make.
func (d decider) offers() []Offer {
	f := d.f
	out := []Offer{d.draftChange()}

	if !f.Draft {
		out = []Offer{d.approveMerge(), d.approveAutoMerge(), d.merge(), d.autoMerge(), d.approveBypass(), d.bypass()}
	}

	out = append(out, d.review(ActionApprove), d.review(ActionRequestChanges), d.review(ActionComment))

	if f.Dependabot {
		out = append(out, d.rebaseBot())
	}

	out = append(out, d.updateBranch())

	// GitHub holds a fork's workflow runs until a maintainer approves them, and an
	// approval is what starts its checks, whatever else the pull request waits on. Runs it
	// approves only on its site, and those of a workflow the user ignores, are never
	// offered.
	if approvalAsked(f) > 0 {
		out = append(out, d.approveRuns())
	}

	out = append(out, d.rerequest())

	if !f.Draft {
		out = append(out, d.draftChange())
	}

	out = append(out, d.closePull())
	out = slices.DeleteFunc(out, func(o Offer) bool { return o.Action == ActionNone })

	for i := range out {
		// An action with warnings to accept always asks first: Act refuses it otherwise.
		out[i].Confirm = out[i].Confirm || len(out[i].Warnings) > 0
		d.markText(&out[i])
	}

	return out
}

// rebaseBot offers to ask Dependabot to rebase its pull request, which picks up what
// landed on the base since, such as the fix for a check failing, whatever the merge state:
// once the sheet read the pull request, for a user Dependabot takes commands from, and
// while the branch is behind its base or has conflicts with it.
func (d decider) rebaseBot() Offer {
	f := d.f
	o := Offer{Action: ActionRebaseBot, Label: "Ask Dependabot to rebase", Warnings: []string{}}

	switch {
	case f.MergeState == "":
		o.Reason = "Wait for it to load from GitHub."
	case !f.CanWrite:
		o.Reason = "Dependabot only takes commands from people with push access to the repository."
	case f.MergeState != github.MergeStateBehind && f.MergeState != github.MergeStateDirty && !f.CanUpdateBranch &&
		f.BehindBy == 0:
		o.Reason = fmt.Sprintf("It's up to date with %s, so there's nothing to rebase.", base(f))
	default:
		o.Enabled = true
	}

	return o
}

// rerequest offers to ask GitHub to request the user's own review again, as GitHub's own
// re-request does: on someone else's pull request whose author pushed since the user
// requested changes, for a user with write access (GitHub asks only collaborators to
// review), while GitHub doesn't ask them already. It dismisses nothing, sends no text, runs
// on click, and is never the sheet's button.
func (d decider) rerequest() Offer {
	if d.f.Mine || !d.f.ChangesRequestedSince {
		return Offer{}
	}

	o := Offer{Action: ActionRerequestReview, Label: "Re-request my review", Warnings: []string{}}

	switch {
	case d.f.AskedAgain:
		o.Reason = "GitHub already asks you to review it again."
	case !d.f.CanWrite:
		o.Reason = "Only people with write access to the repository can be asked to review it."
	default:
		o.Enabled = true
	}

	return o
}

// workflowsWarning is what approving runs asks the user to accept when the pull request
// changes workflow files.
const workflowsWarning = "It changes workflow files, and these runs would use its versions of them."

// approvalAsked counts the runs awaiting an approval the sheet can give: all of them but
// those GitHub approves only on its site and those that don't count.
func approvalAsked(f Facts) int {
	return f.AwaitingApproval - f.OnGitHub - f.IgnoredApprovable
}

// approveRuns offers to approve the workflow runs GitHub holds for a maintainer's
// approval, but those it approves only on its site and those that don't count: once the
// sheet read every one's run ID, for a user with write access. It runs on click, but asks
// first when the pull request changes workflow files, which the runs would use. It is never
// the sheet's button, and sends no text.
func (d decider) approveRuns() Offer {
	f := d.f
	o := Offer{Action: ActionApproveRuns, Label: "Approve workflows to run", Warnings: []string{}}

	if f.ChangesWorkflows {
		o.Warnings = []string{workflowsWarning}
	}

	switch {
	case f.MergeState == "" || f.Approvable < approvalAsked(f):
		o.Reason = "Wait for it to load from GitHub."
	case !f.CanWrite:
		o.Reason = "Only people with write access to the repository can approve its workflow runs."
	default:
		o.Enabled = true
	}

	return o
}

// markText says on an offer what its text and line comments go with: the review it
// submits, or the comment a merge with no review of its own, or a close, posts first, and
// why that comment can't be posted now. Act and the window both go by what it says.
func (d decider) markText(o *Offer) {
	o.Reviews, o.CommentsFirst = o.Action.reviews(), o.Action.commentsFirst()

	if reason := d.reviewBlock(ActionComment); o.CommentsFirst && reason != "" {
		o.CommentBlocked = reason + " Or clear your text and line comments to " + withoutComment(o.Action)
	}
}

// withoutComment says how an action that posts a comment first goes ahead without it.
func withoutComment(action Action) string {
	if action == ActionClose {
		return "close it without a comment."
	}

	if action == ActionMarkReady {
		return "mark it ready without a comment."
	}

	if action == ActionConvertToDraft {
		return "convert it to a draft without a comment."
	}

	return "merge without a comment."
}

// draftChange offers to mark a draft ready for review, or to turn a pull request that isn't
// one back into a draft, to its author or a user with write access, as GitHub lets no one
// else: held back until the sheet read it from GitHub. Marking the user's own draft ready
// is its button (primaryOrder); turning one back into a draft never is.
func (d decider) draftChange() Offer {
	f := d.f

	if !f.Mine && !f.CanWrite {
		return Offer{}
	}

	o := Offer{Action: ActionConvertToDraft, Label: "Convert to draft", Warnings: []string{}}
	if f.Draft {
		o.Action, o.Label = ActionMarkReady, "Ready for review"
	}

	if f.MergeState == "" {
		o.Reason = "Wait for it to load from GitHub."
	} else {
		o.Enabled = true
	}

	return o
}

// closePull offers to close the pull request without merging it: held back until the
// sheet read it from GitHub, then only to a user GitHub says may close it. A draft, a merge
// queue, and a pending review hold back no close, though a pending review holds back the
// comment it posts first (markText). It is never the sheet's button, and always asks first.
func (d decider) closePull() Offer {
	o := Offer{Action: ActionClose, Label: "Close pull request", Confirm: true, Warnings: []string{}}

	switch {
	case d.f.MergeState == "":
		o.Reason = "Wait for it to load from GitHub."
	case !d.f.CanClose:
		return Offer{}
	default:
		o.Enabled = true
	}

	return o
}

// reviewBlock is why the user can't review now, or "".
func (d decider) reviewBlock(action Action) string {
	f := d.f

	switch {
	case f.PendingReview:
		return "You have a review of this pull request started on GitHub. Submit or discard it there first."
	case f.Mine && action != ActionComment:
		return "GitHub doesn't let you approve or request changes on your own pull request."
	default:
		return ""
	}
}

// review offers one of the three reviews.
func (d decider) review(action Action) Offer {
	o := Offer{Action: action, Label: reviewLabel(action), Enabled: true, Warnings: []string{}}

	if reason := d.reviewBlock(action); reason != "" {
		o.Enabled, o.Reason = false, reason
	} else if action == ActionApprove && d.f.ApprovedAtHead {
		o.Enabled, o.Reason = false, "You already approved this commit."
	}

	return o
}

// reviewLabel names a review.
func reviewLabel(action Action) string {
	if action == ActionRequestChanges {
		return "Request changes"
	}

	if action == ActionComment {
		return "Comment"
	}

	return "Approve"
}

// mergeBlock is why nothing can merge the pull request at all, or "": a draft, a security
// advisory's private fork, a merge queue, or no write access.
func (d decider) mergeBlock() string {
	f := d.f

	switch {
	case f.Draft:
		return "It's a draft."
	case f.Advisory:
		return github.AdvisoryForkMerge
	case f.MergeQueue:
		return fmt.Sprintf("%s merges through its merge queue; add it to the queue on GitHub.", base(f))
	case !f.CanWrite:
		return "Your account can't merge in this repository."
	case len(f.Methods) == 0:
		return "The repository allows no merge method."
	default:
		return ""
	}
}

// mergeableNow reports a merge state GitHub would merge now, UNSTABLE included.
func (d decider) mergeableNow() bool {
	return github.Mergeable(d.f.MergeState) || d.f.MergeState == github.MergeStateUnstable
}

// warnings are what the user must accept before a merge: failing checks that are not
// required, and sensitive files.
func (d decider) warnings(now bool) []string {
	out := []string{}

	if now && d.f.MergeState == github.MergeStateUnstable {
		out = append(out, unstableWarning(d.f))
	}

	if len(d.f.Sensitive) > 0 {
		out = append(out, SensitiveWarning(d.f.Sensitive))
	}

	return out
}

// approvalWarnings are the warnings of an approval that merges, or turns on auto-merge,
// after it. While the rules hold a pull request back only for that approval
// (waitsOnReview), GitHub calls it BLOCKED, which hides what else isn't passing: once
// approved, it reads UNSTABLE, GitHub turns on no auto-merge for it, and a merge goes ahead
// only if the user accepted that. So what the sheet read of it is said before the approval,
// as it would be after.
func (d decider) approvalWarnings(now bool) []string {
	if waitsOnReview(d.f) && notPassing(d.f) {
		d.f.MergeState, now = github.MergeStateUnstable, true
	}

	return d.warnings(now)
}

// notPassing reports that the sheet read something GitHub counts as not passing and no rule
// requires: an optional check failing or running, or a workflow run that ended without a
// check, held runs that don't count (Facts.Ignored) included, since GitHub counts them.
func notPassing(f Facts) bool {
	return optionalFailing(f)+optionalPending(f)+f.AwaitingApproval+f.NotStarted > 0
}

// merge offers a merge now.
func (d decider) merge() Offer {
	o := Offer{Action: ActionMerge, Label: mergeLabel(d.method), Confirm: true, Warnings: d.warnings(true)}

	switch reason := d.mergeBlock(); {
	case reason != "":
		o.Reason = reason
	case !d.mergeableNow():
		o.Reason = notNowReason(d.f)
	default:
		o.Enabled = true
	}

	return o
}

// approveMerge offers to approve and merge: when the pull request merges now, or only
// waits on the approval.
func (d decider) approveMerge() Offer {
	f := d.f
	o := Offer{
		Action: ActionApproveMerge, Label: "Approve & " + strings.ToLower(mergeLabel(d.method)), Confirm: true,
		Warnings: d.approvalWarnings(true),
	}

	switch reason := d.firstOf(d.reviewBlock(ActionApprove), d.mergeBlock()); {
	case f.ApprovedAtHead:
		return Offer{}
	case reason != "":
		o.Reason = reason
	case d.mergeableNow() || waitsOnReview(f):
		o.Enabled = true
	default:
		o.Reason = notNowReason(f)
	}

	return o
}

// waitsOnReview reports a pull request that the rules hold back only for an approving
// review: BLOCKED, needing an approval, with no required check failing or pending and no
// request for changes standing.
func waitsOnReview(f Facts) bool {
	return f.MergeState == github.MergeStateBlocked && f.ReviewRequired && f.RequiredFailing == 0 &&
		f.RequiredPending == 0 && !f.ChangesRequested
}

// bypassFirst reports a pull request whose merge past the rules is the sheet's button once
// the user turned that on (Prefs.BypassOwn): their own that waits only on an approval
// (waitsOnReview), which nobody else may give it, or a bot's that the rules still hold back
// after the user approved it (heldAfterApproval), with nobody else to wait on.
func bypassFirst(f Facts) bool {
	return (f.Mine && waitsOnReview(f)) || (f.Bot && heldAfterApproval(f))
}

// heldAfterApproval reports a pull request the user approved at its head that the rules
// still hold back (BLOCKED) with no required check failing or pending, no workflow run that
// counts waiting for an approval, and no request for changes standing: what is left is a
// rule only a merge past them gets by, such as a required check that nothing posts.
func heldAfterApproval(f Facts) bool {
	return f.ApprovedAtHead && f.MergeState == github.MergeStateBlocked && f.RequiredFailing == 0 &&
		f.RequiredPending == 0 && f.AwaitingApproval == f.Ignored && !f.ChangesRequested
}

// approveAutoMerge offers to approve and turn on auto-merge: when the pull request waits
// on requirements, such as required checks still running.
func (d decider) approveAutoMerge() Offer {
	f := d.f
	o := Offer{Action: ActionApproveAutoMerge, Label: "Approve & auto-merge", Confirm: true, Warnings: d.approvalWarnings(false)}

	switch reason := d.firstOf(d.reviewBlock(ActionApprove), d.mergeBlock(), d.autoMergeBlock()); {
	case f.ApprovedAtHead:
		return Offer{}
	case reason != "":
		o.Reason = reason
	default:
		o.Enabled = true
	}

	return o
}

// autoMerge offers to turn on auto-merge without a review: for the user's own pull
// request, one they approved, or one that needs no review.
func (d decider) autoMerge() Offer {
	f := d.f
	if !f.Mine && !f.ApprovedAtHead && f.ReviewRequired {
		return Offer{}
	}

	o := Offer{Action: ActionAutoMerge, Label: "Merge when ready", Confirm: true, Warnings: d.warnings(false)}

	// GitHub never lets the author approve, so on their own pull request auto-merge may wait
	// for good: the confirmation says so.
	if f.Mine && f.ReviewRequired {
		o.Warnings = append([]string{
			"It waits for an approval from someone else: GitHub doesn't let you approve your own pull request.",
		}, o.Warnings...)
	}

	if reason := d.firstOf(d.mergeBlock(), d.autoMergeBlock()); reason != "" {
		o.Reason = reason
	} else {
		o.Enabled = true
	}

	return o
}

// bypass offers to merge past the branch's rules, for a user GitHub lets do so, while the
// rules are what hold the merge back. Its warnings, to accept first, name each rule it
// skips. It is never the sheet's button unless the user turned on Prefs.BypassOwn and it is
// their own pull request, waiting only on an approval from someone else, or a bot's they
// approved that the rules still hold back (bypassFirst).
func (d decider) bypass() Offer {
	f := d.f
	if !f.CanBypass || (f.MergeState != github.MergeStateBlocked && f.MergeState != github.MergeStateBehind) {
		return Offer{}
	}

	o := Offer{
		Action: ActionMergeBypass, Label: mergeLabel(d.method) + " past the rules", Confirm: true,
		Warnings: append(skipped(f), d.warnings(false)...),
	}

	if reason := d.mergeBlock(); reason != "" {
		o.Reason = reason
	} else {
		o.Enabled = true
	}

	return o
}

// approveBypass offers to approve, then merge past the branch's rules, for a user GitHub
// lets do so, while the rules are what hold the merge back: the two steps of an approval
// and a merge past the rules in one. It lists each rule the merge skips but the approval,
// which it gives, and is never the sheet's button. Once the user approved this commit there
// is nothing to approve, and the merge past the rules stands alone.
func (d decider) approveBypass() Offer {
	f := d.f
	if f.ApprovedAtHead || !f.CanBypass || (f.MergeState != github.MergeStateBlocked && f.MergeState != github.MergeStateBehind) {
		return Offer{}
	}

	rules := slices.DeleteFunc(skipped(f), func(s string) bool { return s == needsApproval })
	if len(rules) == 0 {
		rules = []string{"Branch protection blocks it."}
	}

	o := Offer{
		Action: ActionApproveMergeBypass, Label: "Approve & " + strings.ToLower(mergeLabel(d.method)) + " past the rules",
		Confirm: true, Warnings: append(rules, d.warnings(false)...),
	}

	if reason := d.firstOf(d.reviewBlock(ActionApprove), d.mergeBlock()); reason != "" {
		o.Reason = reason
	} else {
		o.Enabled = true
	}

	return o
}

// needsApproval is the sentence of a merge past the rules that its approval, given first,
// answers.
const needsApproval = "It needs an approval."

// skipped says what a merge past the rules goes around, one sentence each.
func skipped(f Facts) []string {
	out := []string{}

	switch {
	case f.ChangesRequested:
		out = append(out, "Changes were requested, and the request stands.")
	case f.ReviewRequired && f.Mine:
		out = append(out, OwnApprovalSkipped)
	case f.ReviewRequired:
		out = append(out, needsApproval)
	}

	if f.RequiredFailing > 0 {
		out = append(out, textutil.Counted(f.RequiredFailing, "required check is failing.", "required checks are failing."))
	}

	if f.RequiredPending > 0 {
		out = append(out, "Required checks are still running.")
	}

	if f.MergeState == github.MergeStateBehind {
		out = append(out, "It's behind "+base(f)+", and the rules want it up to date.")
	}

	if len(out) == 0 {
		out = append(out, "Branch protection blocks it.")
	}

	return out
}

// autoMergeBlock is why auto-merge can't be turned on, or "".
func (d decider) autoMergeBlock() string {
	f := d.f

	switch {
	case f.AutoMerge != "":
		return "Auto-merge is already on."
	case !f.CanAutoMerge:
		return "Auto-merge isn't available for this pull request."
	case f.MergeState != github.MergeStateBlocked:
		return "Auto-merge waits on requirements, and this pull request has none left to wait on."
	default:
		return ""
	}
}

// dependabotUpdateWarning is what an update of Dependabot's branch asks the user to accept.
const dependabotUpdateWarning = "Dependabot stops rebasing a pull request once someone else changes its branch. " +
	"Ask Dependabot to rebase instead to keep it managed."

// updateBranch offers to merge the base branch in whenever GitHub says the user can bring
// the branch up to date, however the merge state reads (a branch behind its base reads
// BLOCKED or CLEAN when the rules don't want it up to date). A branch behind, whether the
// rules hold it back for it or the compare counted commits it lacks, is offered anyway,
// with why the user can't, unless it is Dependabot's, which the rebase keeps up to date. On
// Dependabot's pull request it warns first, so it asks first: Dependabot stops rebasing a
// branch someone else changed. On a security advisory's private fork it is never offered.
func (d decider) updateBranch() Offer {
	if d.f.Advisory {
		return Offer{}
	}

	behind := d.f.MergeState == github.MergeStateBehind || d.f.BehindBy > 0
	if !d.f.CanUpdateBranch && (!behind || d.f.Dependabot) {
		return Offer{}
	}

	o := Offer{Action: ActionUpdateBranch, Label: "Update branch", Warnings: []string{}}

	if d.f.Dependabot {
		o.Warnings = []string{dependabotUpdateWarning}
	}

	if d.f.CanUpdateBranch {
		o.Enabled = true
	} else {
		o.Reason = "Your account can't update this branch."
	}

	return o
}

// firstOf returns the first of reasons that is not "".
func (d decider) firstOf(reasons ...string) string {
	for _, r := range reasons {
		if r != "" {
			return r
		}
	}

	return ""
}

// mergeLabel names a merge with method, as in "Squash-merge": a merge commit is a
// "Merge-commit", so a label never leaves the method to guess where the repository allows
// several.
func mergeLabel(method MergeMethod) string {
	switch method {
	case MethodSquash:
		return "Squash-merge"
	case MethodRebase:
		return "Rebase-merge"
	case MethodMerge:
		return "Merge-commit"
	case MethodNone:
		return "Merge"
	default:
		return "Merge"
	}
}

// mergingLabel names a merge with method while it runs, as in "Squash-merging".
func mergingLabel(method MergeMethod) string {
	switch method {
	case MethodSquash:
		return "Squash-merging"
	case MethodRebase:
		return "Rebase-merging"
	case MethodMerge, MethodNone:
		return "Merging"
	default:
		return "Merging"
	}
}

// notNowReason says why GitHub would not merge now.
func notNowReason(f Facts) string {
	switch f.MergeState {
	case github.MergeStateBehind:
		return fmt.Sprintf("It's behind %s.", base(f))
	case github.MergeStateDirty:
		return fmt.Sprintf("It has conflicts with %s.", base(f))
	case github.MergeStateBlocked:
		if needs := needsOf(f); len(needs) > 0 {
			return "It still needs " + strings.Join(needs, ", ") + "."
		}

		return "Branch protection blocks it."
	default:
		return "GitHub is still working out whether it can merge."
	}
}

// primary picks the offer the sheet's button runs: one enabled offer, or none. Asking
// Dependabot to rebase comes first while its pull request is behind or has conflicts, and
// Update branch while the rules hold a pull request back for being behind; otherwise both
// wait in the menu, and are never the button, since each writes to the branch. A close and
// Re-request my review wait in the menu always. A merge past the rules waits there too,
// unless bypassOwn (the user's Prefs.BypassOwn) is on and bypassFirst holds: then it comes
// first, while it is enabled, and still asks the user to accept each rule it skips. With no
// primary and offers enabled, the sheet's button only opens the menu.
func primary(f Facts, offers []Offer, bypassOwn bool) Action {
	order := primaryOrder(f)

	if bypassOwn && bypassFirst(f) {
		order = append([]Action{ActionMergeBypass}, order...)
	}

	for _, a := range order {
		if slices.ContainsFunc(offers, func(o Offer) bool { return o.Action == a && o.Enabled }) {
			return a
		}
	}

	return ActionNone
}

// primaryOrder lists the actions the sheet's button may run, the first one enabled
// winning, before a merge past the rules is put first (primary).
func primaryOrder(f Facts) []Action {
	behind := f.MergeState == github.MergeStateBehind
	order := []Action{}

	// The user's own draft is theirs to mark ready for review, its next step.
	if f.Draft && f.Mine {
		order = append(order, ActionMarkReady)
	}

	if behind || f.MergeState == github.MergeStateDirty {
		order = append(order, ActionRebaseBot)
	}

	// A required check failing holds the merge back, so the button says something about it
	// instead. An optional one failing doesn't: GitHub merges, once the user accepts it.
	if f.RequiredFailing > 0 {
		order = append(order, ActionComment)
	}

	if f.ApprovedAtHead {
		order = append(order, ActionMerge, ActionAutoMerge)
	}

	order = append(order, ActionApproveMerge, ActionApproveAutoMerge)

	if behind {
		order = append(order, ActionUpdateBranch)
	}

	return append(order, ActionMerge, ActionAutoMerge, ActionApprove, ActionComment, ActionRequestChanges)
}

// chooseMethod picks the merge method: the one auto-merge is on with (auto), chosen for
// this pull request, so a merge now, past the rules or not, merges as it would; else the
// user's choice; else the one GitHub offers the user first; else squash, merge, then
// rebase; each only where the repository allows it. It is "" when the repository allows
// none.
func chooseMethod(allowed []MergeMethod, pref MethodPref, auto, viewer MergeMethod) MergeMethod {
	for _, m := range []MergeMethod{auto, pref.method(), viewer, MethodSquash, MethodMerge, MethodRebase} {
		if m != "" && slices.Contains(allowed, m) {
			return m
		}
	}

	return ""
}

// readiness says how close the pull request is to merging.
func readiness(f Facts) Readiness {
	r := Readiness{Needs: needsOf(f)}

	switch {
	case f.Closed:
		r.State, r.Sentence = ReadyClosed, "No longer open"
	case f.Draft:
		r.State, r.Sentence = ReadyDraft, "Draft"
	case f.Advisory:
		r.State, r.Sentence = advisoryReadiness(f, r.Needs)
	default:
		r.State, r.Sentence = mergeReadiness(f, r.Needs)
	}

	return r
}

// checkingMerge is the readiness of a pull request GitHub hasn't said the merge state of.
const checkingMerge = "Checking whether it can merge"

// mergeReadiness says where an open pull request that isn't a draft stands, by its merge
// state and what it still needs.
func mergeReadiness(f Facts, needs []string) (ReadyState, string) {
	switch {
	case f.MergeQueue:
		return ReadyQueue, "Merges through the merge queue"
	case f.MergeState == github.MergeStateDirty:
		return ReadyConflicts, "Conflicts with " + base(f)
	case f.MergeState == github.MergeStateBehind:
		return ReadyBehind, "Behind " + base(f)
	case f.AutoMerge != "":
		return ReadyAutoMerge, "Auto-merge is on" + waitingOn(needs)
	case mergesClean(f):
		return ReadyMerge, "Ready to merge"
	case f.MergeState == github.MergeStateUnstable:
		return ReadyUnstable, "Ready to merge · " + unstableNote(f)
	case f.MergeState == github.MergeStateBlocked:
		return ReadyBlocked, blockedSentence(f, needs)
	default:
		return ReadyUnknown, checkingMerge
	}
}

// advisoryReadiness says where a pull request on a security advisory's private fork stands,
// by what it still needs. The branch rules GitHub counts in its merge state are the public
// repository's, which the advisory's own merge doesn't wait on, and no required check of
// theirs ever runs on the fork: only its conflicts and its reviews say whether it is ready.
func advisoryReadiness(f Facts, needs []string) (ReadyState, string) {
	switch {
	case f.MergeState == "" || f.MergeState == github.MergeStateUnknown:
		return ReadyUnknown, checkingMerge
	case f.MergeState == github.MergeStateDirty:
		return ReadyConflicts, "Conflicts with " + base(f)
	case len(needs) == 0:
		return ReadyMerge, "Ready to merge from its security advisory"
	default:
		return ReadyBlocked, upperFirst(strings.Join(needs, " · ")) + " · then it merges from its security advisory"
	}
}

// optionalFailing counts the failing checks that aren't required, and optionalPending
// those still running.
func optionalFailing(f Facts) int {
	return max(f.Failing-f.RequiredFailing, 0)
}

func optionalPending(f Facts) int {
	return max(f.Pending-f.RequiredPending, 0)
}

// mergesClean reports a pull request GitHub would merge with nothing to say: one it calls
// mergeable now, or UNSTABLE only for held runs that don't count (Facts.Ignored).
func mergesClean(f Facts) bool {
	if github.Mergeable(f.MergeState) {
		return true
	}

	return f.MergeState == github.MergeStateUnstable && f.Ignored > 0 && len(unstableParts(f)) == 0
}

// unstableNote says what keeps a pull request GitHub would merge from passing, as in "1
// optional check failing · 3 workflow runs awaiting approval", or, when nothing the sheet
// read says, that a status isn't passing. Held runs that don't count go unsaid.
func unstableNote(f Facts) string {
	parts := unstableParts(f)
	if len(parts) == 0 {
		return "a status isn't passing"
	}

	return strings.Join(parts, " · ")
}

// unstableParts are what unstableNote says, each a part.
func unstableParts(f Facts) []string {
	var parts []string

	if n := optionalFailing(f); n > 0 {
		parts = append(parts, textutil.Counted(n, "optional check failing", "optional checks failing"))
	}

	if n := optionalPending(f); n > 0 {
		parts = append(parts, textutil.Counted(n, "optional check running", "optional checks running"))
	}

	if n := f.AwaitingApproval - f.Ignored; n > 0 {
		parts = append(parts, textutil.Counted(n, "workflow run awaiting approval", "workflow runs awaiting approval"))
	}

	if f.NotStarted > 0 {
		parts = append(parts, textutil.Counted(f.NotStarted, "workflow run that didn't start",
			"workflow runs that didn't start"))
	}

	return parts
}

// unstableWarning is unstableNote as the warning a merge asks the user to accept, a sentence
// for each thing GitHub counts as not passing. When those are only workflow runs that never
// ran a check, it says so: every check that ran passed, and GitHub merges it as it is.
func unstableWarning(f Facts) string {
	var says []string

	if n := optionalFailing(f); n > 0 {
		says = append(says, textutil.Counted(n, "optional check is failing.", "optional checks are failing."))
	}

	if n := optionalPending(f); n > 0 {
		says = append(says, textutil.Counted(n, "optional check is still running.", "optional checks are still running."))
	}

	checksPass := len(says) == 0

	if n := f.AwaitingApproval - f.OnGitHub; n > 0 {
		says = append(says, textutil.Counted(n, "workflow run is", "workflow runs are")+
			" waiting for a maintainer's approval to run, as a fork's runs do.")
	}

	if n := f.OnGitHub; n > 0 {
		says = append(says, textutil.Counted(n, "workflow run is", "workflow runs are")+
			" waiting for approval on GitHub.")
	}

	if n := f.NotStarted; n > 0 {
		says = append(says, textutil.Counted(n, "workflow run", "workflow runs")+" failed to start.")
	}

	switch {
	case checksPass && f.AwaitingApproval+f.NotStarted > 0:
		says = append(says, "No check shows them, and every check that ran passed: GitHub merges it as it is.")
	case checksPass:
		says = append(says, "GitHub counts a status of the head commit as not passing, though no check the sheet "+
			"read is failing.")
	}

	return strings.Join(says, " ")
}

// blockedSentence says what a blocked pull request waits on.
func blockedSentence(f Facts, needs []string) string {
	if len(needs) == 0 {
		return "Blocked by branch protection"
	}

	s := upperFirst(strings.Join(needs, " · "))
	if f.CanAutoMerge && f.AutoMerge == "" && f.RequiredFailing == 0 {
		s += " · auto-merge available"
	}

	return s
}

// waitingOn says what auto-merge waits on, as " · waiting for …", or "".
func waitingOn(needs []string) string {
	if len(needs) == 0 {
		return ""
	}

	return " · waiting for " + strings.Join(needs, ", ")
}

// needsOf lists what the pull request still needs to merge.
func needsOf(f Facts) []string {
	needs := []string{}

	switch {
	case f.ChangesRequested:
		needs = append(needs, "changes requested")
	case f.ReviewRequired && f.Mine:
		needs = append(needs, "an approval from someone else")
	case f.ReviewRequired:
		needs = append(needs, "an approval")
	}

	if f.RequiredFailing > 0 {
		needs = append(needs, textutil.Counted(f.RequiredFailing, "required check failing", "required checks failing"))
	}

	if f.RequiredPending > 0 {
		needs = append(needs, "checks running")
	}

	return needs
}

// base names the branch the pull request merges into.
func base(f Facts) string {
	if f.Base == "" {
		return "its base branch"
	}

	return f.Base
}

// upperFirst capitalizes the first letter of s.
func upperFirst(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}
