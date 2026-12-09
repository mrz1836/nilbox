package secalerts

import (
	"slices"
	"strings"
)

// The closed sets of the bound shapes, each a named string type whose constants are all
// declared here, in one file, as the bindings generator needs (magex app:bindings).

// Kind is a kind of alert GitHub raises.
type Kind string

// The kinds of alert, in the order the Security tab lists them.
const (
	// KindDependabot is a Dependabot alert: a dependency at a version an advisory covers.
	KindDependabot Kind = "dependabot"

	// KindCodeScanning is a code scanning alert: a finding of a tool, such as CodeQL, in the
	// repository's own code.
	KindCodeScanning Kind = "code-scanning"

	// KindSecretScanning is a secret scanning alert: a secret committed to the repository.
	KindSecretScanning Kind = "secret-scanning"
)

// Kinds returns every kind, in the order the Security tab lists them.
func Kinds() []Kind {
	return []Kind{KindDependabot, KindCodeScanning, KindSecretScanning}
}

// Valid reports whether k is one of the kinds.
func (k Kind) Valid() bool {
	return slices.Contains(Kinds(), k)
}

// Severity is how bad an alert is, on the app's one scale for every kind.
type Severity string

// The severities, worst first.
const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
)

// Severities returns every severity, worst first.
func Severities() []Severity {
	return []Severity{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow}
}

// rank is where s comes among the severities, worst first: 0 for critical.
func (s Severity) rank() int {
	if i := slices.Index(Severities(), s); i >= 0 {
		return i
	}

	return len(Severities())
}

// List is one of the reads the sweep makes of a repository's alerts: one for each kind, and
// the generic secrets' apart from the default secret scanning list.
type List string

// The lists, in the order a sweep reads them.
const (
	ListDependabot     List = "dependabot"
	ListCodeScanning   List = "code-scanning"
	ListSecretScanning List = "secret-scanning"

	// ListGenericSecrets is the secret scanning read of the generic types GitHub's default
	// list leaves out (github.GenericSecretTypes), once a day, while the Generic secrets
	// switch is on.
	ListGenericSecrets List = "generic-secrets"
)

// Lists returns every list, in the order a sweep reads them.
func Lists() []List {
	return []List{ListDependabot, ListCodeScanning, ListSecretScanning, ListGenericSecrets}
}

// Kind is the kind of alert the list holds.
func (l List) Kind() Kind {
	if l == ListGenericSecrets {
		return KindSecretScanning
	}

	return Kind(l)
}

// Capability is whether a list is on for a repository, as far as its reads have said.
type Capability string

// Whether a list is on.
const (
	CapabilityEnabled  Capability = "enabled"
	CapabilityDisabled Capability = "disabled"

	// CapabilityUnknown is a list no read has said of: never read, or read only by reads
	// that couldn't tell.
	CapabilityUnknown Capability = "unknown"
)

// Read is how the last read of a list on a repository went.
type Read string

// How a read went.
const (
	// ReadUnread is a list not read yet.
	ReadUnread Read = "unread"

	// ReadListed is a read GitHub answered with the open alerts, none among them when none
	// are open, or with a 304 that says they are as the last answer listed them.
	ReadListed Read = "listed"

	// ReadDisabled is a read GitHub answered in words that say the list is off there.
	ReadDisabled Read = "disabled"

	// ReadRefused is a read GitHub refused, or answered as if the alerts weren't there, as
	// it does to an account without the rights to see them: what is open there is
	// unknown, never none.
	ReadRefused Read = "refused"

	// ReadNotFound is a Dependabot read of a repository GitHub couldn't resolve.
	ReadNotFound Read = "not-found"

	// ReadNeedsScope is a read GitHub refused for want of a scope the token lacks, which
	// `gh auth refresh -s <scope>` grants.
	ReadNeedsScope Read = "needs-scope"

	// ReadFailed is a read that got no answer it could use: GitHub down, its rate limits,
	// or the network.
	ReadFailed Read = "failed"
)

// readable reports whether r leaves the list's alerts known: listed, or off.
func (r Read) readable() bool {
	return r == ReadUnread || r == ReadListed || r == ReadDisabled
}

// Permission is the viewer's access to a repository, as the Dependabot read last said it.
// GitHub shows a repository's secret scanning alerts to its admins (and to the people its
// organization lets see them), so a refused read of them where the viewer isn't an admin
// is expected (Status.AdminOnly), never a problem to raise.
type Permission string

// The viewer's access to a repository, most first.
const (
	PermissionAdmin    Permission = "admin"
	PermissionMaintain Permission = "maintain"
	PermissionWrite    Permission = "write"
	PermissionTriage   Permission = "triage"
	PermissionRead     Permission = "read"

	// PermissionUnknown is a repository no read has said the viewer's access to.
	PermissionUnknown Permission = ""
)

// Permissions returns every known access, most first.
func Permissions() []Permission {
	return []Permission{PermissionAdmin, PermissionMaintain, PermissionWrite, PermissionTriage, PermissionRead}
}

// permissionOf maps GitHub's word for the viewer's access (ADMIN, MAINTAIN, WRITE, TRIAGE,
// or READ, as viewerPermission names it): unknown for anything else, and for none.
func permissionOf(word string) Permission {
	if p := Permission(strings.ToLower(word)); slices.Contains(Permissions(), p) {
		return p
	}

	return PermissionUnknown
}

// Scope is whether a vulnerable dependency is needed to run the code or only to develop it,
// as GitHub says of a Dependabot alert.
type Scope string

// The scopes.
const (
	ScopeRuntime     Scope = "runtime"
	ScopeDevelopment Scope = "development"

	// ScopeUnknown is an alert GitHub says neither of.
	ScopeUnknown Scope = ""
)

// Validity is whether a leaked secret's provider says it still works.
type Validity string

// The validities GitHub reports.
const (
	ValidityActive   Validity = "active"
	ValidityInactive Validity = "inactive"
	ValidityUnknown  Validity = "unknown"
)

// PullState is where a pull request an alert names stands.
type PullState string

// The states of a pull request.
const (
	PullOpen   PullState = "open"
	PullClosed PullState = "closed"
	PullMerged PullState = "merged"
)

// ChecksState is where a related pull request's checks stand, in a word: from the inbox's
// read while it holds the pull request, else from the sweep's (Dependabot's pull request,
// or a fix's from its branch).
type ChecksState string

// Where a pull request's checks stand.
const (
	// ChecksPassing is every check passing (GitHub's SUCCESS).
	ChecksPassing ChecksState = "passing"

	// ChecksFailing is a check that failed or errored (FAILURE or ERROR), which offers Fix
	// checks on the pull request.
	ChecksFailing ChecksState = "failing"

	// ChecksRunning is checks still running or expected (PENDING or EXPECTED).
	ChecksRunning ChecksState = "running"

	// ChecksNone is a pull request with no checks, or whose checks no read has said yet.
	ChecksNone ChecksState = "none"
)

// checksState maps GitHub's overall result of a pull request's checks (statusCheckRollup's
// state, or the inbox's read of it): none for "" and for a word this build doesn't know.
func checksState(word string) ChecksState {
	switch strings.ToUpper(word) {
	case "SUCCESS":
		return ChecksPassing
	case "FAILURE", "ERROR":
		return ChecksFailing
	case "PENDING", "EXPECTED":
		return ChecksRunning
	default:
		return ChecksNone
	}
}

// TargetOf is what a triage target sets aside: a whole card, one alert, or a whole
// repository.
type TargetOf string

// What a triage target sets aside.
const (
	// TargetCard is a card: the alerts it held when it was set aside, which alone it sets
	// aside. An alert that joins it later brings it back with it.
	TargetCard TargetOf = "card"

	// TargetAlert is one alert on one repository.
	TargetAlert TargetOf = "alert"

	// TargetRepo is a repository, keyed by repo.Name's Key: every alert on it, those open
	// now and those GitHub raises later, on every card. A card's or an alert's own triage
	// comes first.
	TargetRepo TargetOf = "repo"
)

// Valid reports whether t is one of the targets.
func (t TargetOf) Valid() bool {
	return t == TargetCard || t == TargetAlert || t == TargetRepo
}

// RowState is where one repository's row on a card stands: what is already happening about
// its alerts there, from what the app already knows (Row.Context). The first of these that
// applies, in this order, sets it; the others that apply are the row's Lines.
type RowState string

// The states of a row, in the order they are tried.
const (
	// RowFixing is a fix's agent session running in the task worktree its launch made,
	// before its pull request merged.
	RowFixing RowState = "fixing"

	// RowSession is an agent session running on a related pull request in the inbox.
	RowSession RowState = "session"

	// RowRoutine is an Autopilot routine on a related pull request: running there, or due
	// to run next.
	RowRoutine RowState = "routine"

	// RowFixOpen is the pull request a fix opened, open.
	RowFixOpen RowState = "fix-open"

	// RowDependabotOpen is Dependabot's own pull request for the alert, open.
	RowDependabotOpen RowState = "dependabot-open"

	// RowBumped is another pull request in the inbox that bumps the package to the first
	// patched version or past it.
	RowBumped RowState = "bumped"

	// RowWaiting is a related pull request merged, the alert waiting for GitHub to close it:
	// for code scanning, for the next analysis. A row still waiting a day after the merge
	// says so (Row.StillWaiting).
	RowWaiting RowState = "waiting"

	// RowResolve is a secret's fix merged: a secret never closes on a merge, so its last
	// step is the user's, to resolve the alert on GitHub. It still asks.
	RowResolve RowState = "resolve"

	// RowBehind is a row the clones alone raise (Row.Blast) on a repository whose alert of
	// the advisory GitHub closed, while its clone, at origin's default branch as it last
	// fetched it, behind GitHub's, still requires a version the advisory covers: fixed on
	// GitHub, the clone behind. It never asks, and is never ticked: fetching the clone clears
	// it. A clone at GitHub's commit has no row: GitHub's decision stands.
	RowBehind RowState = "behind"

	// RowMaybeFixed is a row the clones alone raise (Row.Blast) on a repository with
	// Dependabot alerts on and no alert of the advisory, whose clone requires a version it
	// covers but is behind GitHub's default branch: GitHub's newer commits may already have
	// fixed it. It asks nothing, and the Fix dialog leaves it unticked, though it may be
	// ticked; fetching the clone tells.
	RowMaybeFixed RowState = "maybe-fixed"

	// RowDependabotFailed is Dependabot saying it couldn't open a pull request for the
	// alert: to do, and ticked for Fix.
	RowDependabotFailed RowState = "dependabot-failed"

	// RowSnoozed is a row the user snoozed, and RowDismissed one they dismissed, on this
	// Mac alone.
	RowSnoozed   RowState = "snoozed"
	RowDismissed RowState = "dismissed"

	// RowToDo is a row nothing above applies to: to do, ticked for Fix, a row the clones
	// alone raise (Row.Blast) with no alert of the advisory there included.
	RowToDo RowState = "todo"
)

// RowStates returns every state, in the order they are tried.
func RowStates() []RowState {
	return []RowState{
		RowFixing, RowSession, RowRoutine, RowFixOpen, RowDependabotOpen, RowBumped, RowWaiting, RowResolve, RowBehind,
		RowMaybeFixed, RowDependabotFailed, RowSnoozed, RowDismissed, RowToDo,
	}
}

// Ticked reports a row the Fix dialog ticks to start: to do, or Dependabot couldn't.
func (s RowState) Ticked() bool {
	return s == RowToDo || s == RowDependabotFailed
}

// Asks reports a row that still asks something of the user, which the badge's mark and
// the menu bar count: one ticked for Fix, or a secret whose fix merged, to resolve on
// GitHub.
func (s RowState) Asks() bool {
	return s.Ticked() || s == RowResolve
}

// RelatedBy is why a pull request relates to an alert, each rule exact and free.
type RelatedBy string

// The rules that relate a pull request to an alert.
const (
	// RelatedFix is a pull request from the task branch a fix's launch recorded, in the
	// alert's repository.
	RelatedFix RelatedBy = "fix"

	// RelatedDependabot is the pull request the alert's own Dependabot update names.
	RelatedDependabot RelatedBy = "dependabot"

	// RelatedBump is a pull request whose title bumps the advisory's package to its first
	// patched version or past it, in a repository with that advisory open.
	RelatedBump RelatedBy = "bump"
)

// NoticeKind is a kind of notification the Security tab raises, each with a banner switch
// of its own in Settings → Notifications.
type NoticeKind string

// The Security tab's kinds of notification.
const (
	// NoticeSecret is a newly leaked secret: never a critical alert too.
	NoticeSecret NoticeKind = "secret"

	// NoticeCritical is a new critical Dependabot or code scanning alert.
	NoticeCritical NoticeKind = "critical"

	// NoticeHigh is a new high one.
	NoticeHigh NoticeKind = "high"

	// NoticeFixed is an alert a fix was launched for, closed on GitHub.
	NoticeFixed NoticeKind = "fixed"
)

// NoticeKinds returns every kind of notification, in the order Settings lists them.
func NoticeKinds() []NoticeKind {
	return []NoticeKind{NoticeSecret, NoticeCritical, NoticeHigh, NoticeFixed}
}

// SortOrder is how the Security tab orders its cards, one choice for every list (Open,
// Snoozed, and Dismissed), kept across launches. Leaked secrets come first in every order.
type SortOrder string

// The orders, in the order the tab's toggle offers them.
const (
	// SortLevel is by severity, worst first: within one level, the cards with more
	// repositories to do first, then the newest. The default.
	SortLevel SortOrder = "level"

	// SortRecent is the newest alert first, by when GitHub raised it, else when the app
	// first saw it.
	SortRecent SortOrder = "recent"

	// SortRepo is one card per repository, each a card's row there, A to Z by the
	// repository's owner/name, by level within one, under a heading for each repository.
	SortRepo SortOrder = "repo"

	// SortOrg is as SortRepo, but under a heading for each owner, A to Z, its pinned
	// repositories first.
	SortOrg SortOrder = "org"
)

// SortOrders returns every order, in the order the tab's toggle offers them.
func SortOrders() []SortOrder {
	return []SortOrder{SortLevel, SortRecent, SortRepo, SortOrg}
}

// Valid reports whether o is one of the orders.
func (o SortOrder) Valid() bool {
	return slices.Contains(SortOrders(), o)
}

// Lens is what the Security tab's cards are of, one choice for every list (Open, Snoozed,
// and Dismissed), kept across launches: a repository, its fixes under it, or a fix, its
// repositories under it. Both read the same alerts, triage, and states.
type Lens string

// The lenses, in the order the tab's switch offers them.
const (
	// LensRepo is a card per repository (RepoCard), the fix units that clear its alerts
	// grouped under it, a leaked secret among them. The default.
	LensRepo Lens = "repo"

	// LensFix is a card per fix (Card), a row per repository: a package's bump, a code
	// scanning rule, or a leaked secret.
	LensFix Lens = "fix"
)

// Tab is one of the Security tab's lists, as the window names it, where a triage of the
// user's puts each alert: Open, Snoozed, or Dismissed.
type Tab string

// The lists, in the order the tab shows them.
const (
	TabOpen      Tab = "open"
	TabSnoozed   Tab = "snoozed"
	TabDismissed Tab = "dismissed"
)

// place is the place the list t holds, and whether t is one of the lists.
func (t Tab) place() (place, bool) {
	switch t {
	case TabOpen:
		return placeOpen, true
	case TabSnoozed:
		return placeSnoozed, true
	case TabDismissed:
		return placeDismissed, true
	default:
		return placeOpen, false
	}
}

// RepoEdge is whose move it is on a repository's card (RepoCard.Edge), the color down its
// left side, as an inbox card's edge says it.
type RepoEdge string

// Whose move it is on a repository's card.
const (
	// EdgeAgent is an agent at work on one of its fix units: a fix's session, a session on
	// its pull request, or an Autopilot routine.
	EdgeAgent RepoEdge = "agent"

	// EdgeYours is the user's move: a fix unit asks something of them (RowState.Asks), and
	// no agent works on any.
	EdgeYours RepoEdge = "yours"

	// EdgeWaiting is someone else's: every unit waits on a pull request or on GitHub.
	EdgeWaiting RepoEdge = "waiting"

	// EdgeNone is a card set aside, in the Snoozed or Dismissed list.
	EdgeNone RepoEdge = "none"
)

// Lenses returns every lens, in the order the tab's switch offers them.
func Lenses() []Lens {
	return []Lens{LensRepo, LensFix}
}

// Valid reports whether l is one of the lenses.
func (l Lens) Valid() bool {
	return slices.Contains(Lenses(), l)
}

// BatchStage is where a batch stands, as its repository follows it, read from what is stored
// alone: its claims, its session as the sessions list it, and its pull request.
type BatchStage string

// The stages of a batch, in the order it goes through them.
const (
	// BatchWorking is a session of it at work in its task worktree.
	BatchWorking BatchStage = "working"

	// BatchNeedsYou is that session waiting for the user's approval or answer.
	BatchNeedsYou BatchStage = "needs-you"

	// BatchStopped is no session of it at work (idle, failed, or ended) and no pull request
	// of it open or merged known: what it left undone is given back once every session of it
	// ended and its last words were read, or once its session is no longer found.
	BatchStopped BatchStage = "stopped"

	// BatchPullOpen is its pull request open, no session of it at work.
	BatchPullOpen BatchStage = "pull-open"

	// BatchMerged is its pull request merged: waiting for GitHub to close what it fixed.
	BatchMerged BatchStage = "merged"
)

// BatchStages returns every stage, in order.
func BatchStages() []BatchStage {
	return []BatchStage{BatchWorking, BatchNeedsYou, BatchStopped, BatchPullOpen, BatchMerged}
}
