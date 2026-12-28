// Package event defines what happens in the app that another part of it reacts to: one
// Go type per event, the name each is known by, and the Sink that receives them.
//
// Services emit events into the Sink they are given; the desktop shell is the one Sink
// of the running app. A WindowEvent is passed on to the frontend under its Name, with
// the event itself as the data, and the desktop bootstrap registers each one's type
// under that name, so the generated bindings type the frontend's listeners. The other
// events stay in Go: the shell acts on them itself.
package event

import (
	"sync/atomic"
	"time"

	"github.com/mrz1836/nilbox/internal/timing"
)

// The events' names. A window event's name is part of the frontend's contract: the
// generated bindings key its type by it, and the frontend listens for it.
const (
	// NameInboxUpdated is InboxUpdated's name.
	NameInboxUpdated = "inbox:updated"

	// NameRevealItem is RevealItem's name.
	NameRevealItem = "inbox:reveal"

	// NameInboxProgress is InboxProgress's name.
	NameInboxProgress = "inbox:progress"

	// NameWorktreesUpdated is WorktreesUpdated's name.
	NameWorktreesUpdated = "worktrees:updated"

	// NameNotificationsUpdated is NotificationsUpdated's name.
	NameNotificationsUpdated = "notifications:updated"

	// NameBudgetUpdated is BudgetUpdated's name.
	NameBudgetUpdated = "budget:updated"

	// NameSessionsUpdated is SessionsUpdated's name.
	NameSessionsUpdated = "sessions:updated"

	// NameEndedTogetherRequested is EndedTogetherRequested's name.
	NameEndedTogetherRequested = "sessions:endedTogether"

	// NameReviewProgress is ReviewProgress's name.
	NameReviewProgress = "review:progress"

	// NameIssueProgress is IssueProgress's name.
	NameIssueProgress = "issue:progress"

	// NameThemeChanged is ThemeChanged's name.
	NameThemeChanged = "settings:theme"

	// NameTextSizeChanged is TextSizeChanged's name.
	NameTextSizeChanged = "settings:textSize"

	// NameMenuBarChanged is MenuBarChanged's name.
	NameMenuBarChanged = "settings:menuBar"

	// NameFirstPaint is FirstPaint's name.
	NameFirstPaint = "app:firstPaint"

	// NameToolsUpdated is ToolsUpdated's name.
	NameToolsUpdated = "tools:updated"

	// NameIntegrationsChanged is IntegrationsChanged's name.
	NameIntegrationsChanged = "integrations:changed"

	// NameScriptRunsUpdated is ScriptRunsUpdated's name.
	NameScriptRunsUpdated = "scriptruns:updated"

	// NameScriptRunProgress is ScriptRunProgress's name.
	NameScriptRunProgress = "scriptruns:progress"

	// NameQuitRequested is QuitRequested's name.
	NameQuitRequested = "app:quitRequested"

	// NameQuitConfirmed is QuitConfirmed's name.
	NameQuitConfirmed = "app:quitConfirmed"

	// NameQuitKept is QuitKept's name.
	NameQuitKept = "app:quitKept"

	// NameReleasesUpdated is ReleasesUpdated's name.
	NameReleasesUpdated = "releases:updated"

	// NameReleasesProgress is ReleasesProgress's name.
	NameReleasesProgress = "releases:progress"

	// NameHooksUpdated is HooksUpdated's name.
	NameHooksUpdated = "hooks:updated"

	// NameWorktreesProgress is WorktreesProgress's name.
	NameWorktreesProgress = "worktrees:progress"

	// NameManifestsProgress is ManifestsProgress's name.
	NameManifestsProgress = "manifests:progress"

	// NameClonesUpdated is ClonesUpdated's name.
	NameClonesUpdated = "clones:updated"

	// NameIntervalsChanged is IntervalsChanged's name.
	NameIntervalsChanged = "settings:intervalsChanged"

	// NameRepoRulesChanged is RepoRulesChanged's name.
	NameRepoRulesChanged = "settings:repoRulesChanged"

	// NameThreadRulesChanged is ThreadRulesChanged's name.
	NameThreadRulesChanged = "settings:threadRulesChanged"

	// NameStatusRulesChanged is StatusRulesChanged's name.
	NameStatusRulesChanged = "settings:statusRulesChanged"

	// NameGHThreadsUpdated is GHThreadsUpdated's name.
	NameGHThreadsUpdated = "ghthreads:updated"

	// NameGHThreadsBulk is GHThreadsBulk's name.
	NameGHThreadsBulk = "ghthreads:bulk"

	// NameServiceStatusUpdated is ServiceStatusUpdated's name.
	NameServiceStatusUpdated = "servicestatus:updated"

	// NameSetupFinished is SetupFinished's name.
	NameSetupFinished = "setup:finished"

	// NameResetRequested is ResetRequested's name.
	NameResetRequested = "app:resetRequested"

	// NameUpdatesChanged is UpdatesChanged's name.
	NameUpdatesChanged = "settings:updatesChanged"

	// NameAutopilotChanged is AutopilotChanged's name.
	NameAutopilotChanged = "settings:autopilotChanged"

	// NameInboxItemsChanged is InboxItemsChanged's name.
	NameInboxItemsChanged = "inbox:itemsChanged"

	// NameAutopilotUpdated is AutopilotUpdated's name.
	NameAutopilotUpdated = "autopilot:updated"

	// NameAutopilotRun is AutopilotRun's name.
	NameAutopilotRun = "autopilot:run"

	// NameDescribeItUpdated is DescribeItUpdated's name.
	NameDescribeItUpdated = "describeit:updated"

	// NameDescribeItProposals is DescribeItProposals's name.
	NameDescribeItProposals = "describeit:proposals"

	// NameUpdatesUpdated is UpdatesUpdated's name.
	NameUpdatesUpdated = "updates:updated"

	// NameUpdateRestartRequested is UpdateRestartRequested's name.
	NameUpdateRestartRequested = "updates:restart"

	// NameUpdateRestartFailed is UpdateRestartFailed's name.
	NameUpdateRestartFailed = "updates:restartFailed"

	// NameUpdateQuitHeld is UpdateQuitHeld's name.
	NameUpdateQuitHeld = "updates:quitHeld"

	// NameSecurityChanged is SecurityChanged's name.
	NameSecurityChanged = "settings:securityChanged"

	// NameSecurityUpdated is SecurityUpdated's name.
	NameSecurityUpdated = "security:updated"

	// NameSecurityProgress is SecurityProgress's name.
	NameSecurityProgress = "security:progress"

	// NameFixesUpdated is FixesUpdated's name.
	NameFixesUpdated = "fixes:updated"

	// NameAdvisoriesUpdated is AdvisoriesUpdated's name.
	NameAdvisoriesUpdated = "advisories:updated"
)

// Event is something that happened, or was asked for, that another part of the app
// reacts to.
type Event interface {
	// Name is the name the event is known by.
	Name() string
}

// WindowEvent is an event the frontend hears too. Only this package's types are window
// events, so the set the desktop bootstrap registers is the set WindowEvents returns.
type WindowEvent interface {
	Event

	// window marks a window event.
	window()
}

// Sink receives events. Emit must return promptly and must not call back into the
// service that emitted: services emit while they hold their own locks.
type Sink interface {
	Emit(e Event)
}

// Or returns s, or Discard when s is nil, so a service given no Sink can still emit.
func Or(s Sink) Sink {
	if s == nil {
		return Discard{}
	}

	return s
}

// WindowEvents returns one of each window event. The repository's checks compare it with
// the events the desktop bootstrap registers.
func WindowEvents() []WindowEvent {
	return []WindowEvent{
		InboxUpdated{},
		InboxProgress{},
		RevealItem{},
		WorktreesUpdated{},
		NotificationsUpdated{},
		BudgetUpdated{},
		SessionsUpdated{},
		EndedTogetherRequested{},
		ReviewProgress{},
		IssueProgress{},
		ToolsUpdated{},
		ScriptRunsUpdated{},
		ScriptRunProgress{},
		QuitRequested{},
		ReleasesUpdated{},
		ReleasesProgress{},
		HooksUpdated{},
		WorktreesProgress{},
		ManifestsProgress{},
		ClonesUpdated{},
		GHThreadsUpdated{},
		GHThreadsBulk{},
		ServiceStatusUpdated{},
		UpdatesUpdated{},
		UpdateRestartRequested{},
		AutopilotUpdated{},
		AutopilotRun{},
		DescribeItUpdated{},
		DescribeItProposals{},
		SecurityUpdated{},
		SecurityProgress{},
		FixesUpdated{},
		AdvisoriesUpdated{},
	}
}

// InboxUpdated says the stored inbox, or the status of its last refresh, changed: the
// window reads the inbox again, and the menu bar redraws.
type InboxUpdated struct{}

// Name returns NameInboxUpdated.
func (InboxUpdated) Name() string { return NameInboxUpdated }

func (InboxUpdated) window() {}

// InboxPhase is how far a refresh of the inbox has got.
type InboxPhase string

// The phases of a refresh of the inbox, in order.
const (
	// InboxSearching is GitHub being asked for the inbox's searches, and for the details
	// of the items already listed beside them. It counts nothing.
	InboxSearching InboxPhase = "search"

	// InboxReadingDetails is the details of the items new since the last refresh being
	// read, counted.
	InboxReadingDetails InboxPhase = "details"

	// InboxCheckingFiles is the changed files of the pull requests whose files are checked
	// being read, counted.
	InboxCheckingFiles InboxPhase = "files"
)

// InboxProgress says how far a whole refresh of the inbox has got, while it runs: its
// phase, and how many of the phase's items are done. It comes a few times a second at most,
// whoever started the refresh; the InboxUpdated that ends it follows, with the snapshot no
// longer refreshing. It is never told as an InboxUpdated, so what wakes on that, as
// Autopilot's engine does, doesn't wake when a refresh starts.
type InboxProgress struct {
	Phase InboxPhase `json:"phase"`
	Done  int        `json:"done"`
	Total int        `json:"total"`
}

// Name returns NameInboxProgress.
func (InboxProgress) Name() string { return NameInboxProgress }

func (InboxProgress) window() {}

// RevealItem asks for the window to come forward with an item in view, for a click on
// the item in the menu bar or on its notification, or with the run a notification is about
// open in Scripts → Runs, or with what an Autopilot notification is about, or with a card
// of the Security tab open, for a click on a row of the menu bar's Security group. A click on a
// banner also names the notification it stands for, which the window marks read. A
// request that names no item, URL, run, Autopilot target, or notification, such as a click
// on a banner that stands for many items, only brings the window forward; the frontend is
// not told.
type RevealItem struct {
	// ItemID is the stored item to show, or 0 for none.
	ItemID int64 `json:"itemId"`

	// URL is the item on GitHub, which the window opens when the item is no longer in
	// the inbox, or the page of a notification about no item.
	URL string `json:"url"`

	// RunID is the run to open, which a failed run's notification names, or 0 for none, and
	// RunStarted when it started, as RFC 3339: the window opens the run only while the run
	// with that ID started then.
	RunID      int64  `json:"runId"`
	RunStarted string `json:"runStarted"`

	// NotificationID is the notification a clicked banner stands for, which the window
	// marks read, or 0 for none: a summary's, a session's, the menu bar's, or a session's
	// focus. The window marks it only while the log's entry with that ID is about this
	// item, URL, run, or Autopilot target, since the log hands an ID out again once it is
	// cleared.
	NotificationID int64 `json:"notificationId"`

	// Autopilot is what an Autopilot notification opens in the Autopilot tab, or the zero
	// target for none.
	Autopilot AutopilotTarget `json:"autopilot"`

	// Security is the key of the Security tab's card to open, as a row of the menu bar's
	// Security group names it, or "" for none.
	Security string `json:"security"`
}

// Name returns NameRevealItem.
func (RevealItem) Name() string { return NameRevealItem }

// Named reports whether the request names anything for the window to show or mark: an
// item, a URL, a run, a notification, an Autopilot target, or a Security tab's card.
func (r RevealItem) Named() bool {
	return r.ItemID != 0 || r.URL != "" || r.RunID != 0 || r.NotificationID != 0 || !r.Autopilot.IsZero() ||
		r.Security != ""
}

func (RevealItem) window() {}

// AutopilotTarget is what an Autopilot notification opens in the Autopilot tab: its
// routine, and the match (its card in Activity) or the agent run (the run view) when it
// names one. CreatedAt is when the most specific of them was created, as RFC 3339 (the
// run's, else the match's, else the routine's), which tells it from a later one given its
// ID, since Clear history hands IDs out again. Activity asks for the tab's Activity, at
// the matches waiting for the user, as the menu bar's row of them does; no notification
// names it. The zero target names nothing.
type AutopilotTarget struct {
	RoutineID int64  `json:"routineId"`
	MatchID   int64  `json:"matchId"`
	RunID     int64  `json:"runId"`
	CreatedAt string `json:"createdAt"`
	Activity  bool   `json:"activity"`
}

// IsZero reports a target that names nothing.
func (t AutopilotTarget) IsZero() bool {
	return t.RoutineID == 0 && t.MatchID == 0 && t.RunID == 0 && !t.Activity
}

// WorktreesUpdated says an automatic worktree sweep removed a worktree or changed how many
// need attention: the window reads the latest sweep.
type WorktreesUpdated struct{}

// Name returns NameWorktreesUpdated.
func (WorktreesUpdated) Name() string { return NameWorktreesUpdated }

func (WorktreesUpdated) window() {}

// NotificationsUpdated says the notification log changed: the window reads it again.
type NotificationsUpdated struct{}

// Name returns NameNotificationsUpdated.
func (NotificationsUpdated) Name() string { return NameNotificationsUpdated }

func (NotificationsUpdated) window() {}

// BudgetUpdated says a GitHub API budget changed, as a response reported it, or what the
// app spent from one: the window reads the budgets again.
type BudgetUpdated struct{}

// Name returns NameBudgetUpdated.
func (BudgetUpdated) Name() string { return NameBudgetUpdated }

func (BudgetUpdated) window() {}

// SessionsUpdated says an agent session was launched, or changed what it is doing: the
// window reads the sessions again, and the menu bar redraws.
type SessionsUpdated struct{}

// Name returns NameSessionsUpdated.
func (SessionsUpdated) Name() string { return NameSessionsUpdated }

func (SessionsUpdated) window() {}

// EndedTogetherRequested asks the window to open the dialog that resumes the agent sessions
// that ended together, for a click on the menu bar's line of them. Nothing is resumed until
// the user clicks in the dialog.
type EndedTogetherRequested struct{}

// Name returns NameEndedTogetherRequested.
func (EndedTogetherRequested) Name() string { return NameEndedTogetherRequested }

func (EndedTogetherRequested) window() {}

// ReviewProgress says what the review sheet's action on a pull request is doing now, as
// in "Approving" or "Checking that GitHub can merge it", so the sheet can show each step
// while the user waits for GitHub.
type ReviewProgress struct {
	// ItemID is the stored pull request the action is on.
	ItemID int64 `json:"itemId"`

	// Step says what the action is doing now.
	Step string `json:"step"`
}

// Name returns NameReviewProgress.
func (ReviewProgress) Name() string { return NameReviewProgress }

func (ReviewProgress) window() {}

// IssueProgress says what the issue sheet's action on an issue is doing now, as in
// "Checking for new comments since you opened it" or "Closing as completed", so the sheet
// can show each step while the user waits for GitHub.
type IssueProgress struct {
	// ItemID is the stored issue the action is on.
	ItemID int64 `json:"itemId"`

	// Step says what the action is doing now.
	Step string `json:"step"`
}

// Name returns NameIssueProgress.
func (IssueProgress) Name() string { return NameIssueProgress }

func (IssueProgress) window() {}

// ThemeChanged says the user chose a theme and it was stored. The shell brings the
// window's native appearance along with it; the page has already switched itself.
type ThemeChanged struct {
	// Theme is the stored theme: one of the settings package's theme choices.
	Theme string
}

// Name returns NameThemeChanged.
func (ThemeChanged) Name() string { return NameThemeChanged }

// TextSizeChanged says the user chose a text size and it was stored. The shell sets the
// window's smallest size to suit it; the page shows the size itself.
type TextSizeChanged struct {
	// Size is the stored text size: one of the settings package's text size choices.
	Size string
}

// Name returns NameTextSizeChanged.
func (TextSizeChanged) Name() string { return NameTextSizeChanged }

// MenuBarChanged says the user turned the menu bar icon on or off and it was stored.
type MenuBarChanged struct {
	// On is whether the icon shows.
	On bool
}

// Name returns NameMenuBarChanged.
func (MenuBarChanged) Name() string { return NameMenuBarChanged }

// FirstPaint says the window painted its first frame. It comes once per run, and ends a
// startup measurement.
type FirstPaint struct {
	// Measurement is the time from process start to the first paint.
	Measurement timing.Measurement
}

// Name returns NameFirstPaint.
func (FirstPaint) Name() string { return NameFirstPaint }

// ToolsUpdated says what the integrations service lists changed: a detection or an update
// check finished, or a run started or ended, which can block or free a tool's update.
// The window reads the list again.
type ToolsUpdated struct{}

// Name returns NameToolsUpdated.
func (ToolsUpdated) Name() string { return NameToolsUpdated }

func (ToolsUpdated) window() {}

// IntegrationsChanged says the user flipped an integration's switch or chose a copy of a
// tool, and it was stored. Core has the integrations look for the tools again when a copy
// was chosen, and otherwise tells the window that what they list changed.
type IntegrationsChanged struct {
	// CopyChosen reports a chosen copy of a tool, rather than a switch.
	CopyChosen bool
}

// Name returns NameIntegrationsChanged.
func (IntegrationsChanged) Name() string { return NameIntegrationsChanged }

// IntervalsChanged says the user changed how often the app reads something again on its
// own (the inbox, the running checks, the Release page's running checks, the worktrees,
// the GitHub notifications, the status pages), or turned the watch for pushes on or off,
// and it was stored. It stays in Go: core wakes what reads them again, which works its
// next wait out from the new interval, and the push watch, which reads its switch again.
type IntervalsChanged struct{}

// Name returns NameIntervalsChanged.
func (IntervalsChanged) Name() string { return NameIntervalsChanged }

// RepoRulesChanged says the user pinned or muted a repository or an org, or took the rule
// off, and it was stored. It stays in Go: core tells the window the inbox changed, which
// the menu bar shows too, and has the Release page regroup its list.
type RepoRulesChanged struct{}

// Name returns NameRepoRulesChanged.
func (RepoRulesChanged) Name() string { return NameRepoRulesChanged }

// ThreadRulesChanged says the user changed a rule for their GitHub notifications (whether
// they are read, whether, how, and when they are cleared), and it was stored. It stays in
// Go: core has the mirror of the notifications decide every thread again at once, so
// clearing turned off stops at once, and turned on clears what is finished.
type ThreadRulesChanged struct{}

// Name returns NameThreadRulesChanged.
func (ThreadRulesChanged) Name() string { return NameThreadRulesChanged }

// StatusRulesChanged says the user turned a status page on or off, or ticked or unticked
// a part of one to watch, and it was stored. It stays in Go: core has the service status
// check follow it, forgetting a provider turned off and checking one turned on at once;
// the window has the settings from the setter already, and hears the status changed.
type StatusRulesChanged struct{}

// Name returns NameStatusRulesChanged.
func (StatusRulesChanged) Name() string { return NameStatusRulesChanged }

// UpdatesChanged says the user chose what the app does when a new version is out, and it
// was stored. It stays in Go: core wakes the update check, which follows the new choice at
// once (a version found while the app only told is downloaded once the user asks for
// downloads); the window has the settings from the setter, and hears the update's status
// changed.
type UpdatesChanged struct{}

// Name returns NameUpdatesChanged.
func (UpdatesChanged) Name() string { return NameUpdatesChanged }

// AutopilotChanged says the user changed one of Autopilot's settings (Pause Autopilot,
// the mode new routines start in, a limit, the daily cap, or how long the history is
// kept), and it was stored. It stays in Go, for what follows the settings to read them
// again; the window has the settings from the setter.
type AutopilotChanged struct{}

// Name returns NameAutopilotChanged.
func (AutopilotChanged) Name() string { return NameAutopilotChanged }

// InboxItemsChanged says the inbox stored items outside a whole refresh: what the
// routines' searches watch, a round of the checks follower, or an item's own read or an
// action on it. It stays in Go, for what acts on the items to read them again; the window
// hears the inbox's own changes as InboxUpdated.
type InboxItemsChanged struct {
	// IDs are the items stored, each once, in order.
	IDs []int64
}

// Name returns NameInboxItemsChanged.
func (InboxItemsChanged) Name() string { return NameInboxItemsChanged }

// SecurityChanged says the user changed one of the Security tab's settings (Security
// alerts (beta), how often its sweep runs, or whether it reads generic secrets), and it
// was stored. It stays in Go: core tells the sweep, which runs at once when the switch
// was turned on, stops the sweep running when it was turned off, and otherwise follows the
// new settings from its next wait; the window has the settings from the setter.
type SecurityChanged struct {
	// Enabled is the switch as stored.
	Enabled bool
}

// Name returns NameSecurityChanged.
func (SecurityChanged) Name() string { return NameSecurityChanged }

// SecurityUpdated says what the Security tab shows changed: a sweep ended, whether its
// reads worked or not, the user set a card or an alert aside or brought one back, or the
// switch turned on or off. The window and the menu bar read the cards and the status
// again. Open and Cards count, as the sweep left them, the open alerts of the repositories
// it reads and the cards by fix they make, set aside or not, and Badge the tab's badge as
// its view counts it in the lens shown (View.Badge): the cards by fix not set aside in the
// fix lens, the repositories' cards its Open list holds in the repository lens, whether
// they ask something of the user or not. New and Closed are the alerts the sweep found
// first, and those GitHub closed, in the sweep that sent it, 0 for any other change.
type SecurityUpdated struct {
	Open   int `json:"open"`
	Cards  int `json:"cards"`
	Badge  int `json:"badge"`
	New    int `json:"new"`
	Closed int `json:"closed"`
}

// Name returns NameSecurityUpdated.
func (SecurityUpdated) Name() string { return NameSecurityUpdated }

func (SecurityUpdated) window() {}

// SecurityPhase is how far a sweep of the Security tab's alerts has got.
type SecurityPhase string

// The phases of a sweep of the Security tab's alerts, in order.
const (
	// SecurityFindingRepos is the repositories to read being worked out: the clones in the
	// repository locations listed, and the pinned and muted repositories read. It counts
	// nothing.
	SecurityFindingRepos SecurityPhase = "repos"

	// SecurityDependabot is Dependabot's alerts being read, one GraphQL query per 50
	// repositories, counted by repository once their query answered.
	SecurityDependabot SecurityPhase = "dependabot"

	// SecurityScanning is the code scanning and secret scanning lists due being read, a
	// REST read each, at most four repositories at once, counted by repository.
	SecurityScanning SecurityPhase = "scanning"

	// SecurityClones is the clones' go.mod files being read, for an open Go advisory's
	// blast radius. It counts nothing.
	SecurityClones SecurityPhase = "clones"
)

// SecurityProgress says how far a sweep of the Security tab's alerts has got, while it
// runs: its phase, how many of the phase's repositories are done, the repositories being
// read now and since when, so the window can name one that is slow, and the reads that
// failed so far. It comes a few times a second at most, as the phase changes or a
// repository's reads begin or end, never per request; the SecurityUpdated that follows the
// sweep ends it, and the Security tab's status carries the same while a sweep runs, for a
// window opened meanwhile.
type SecurityProgress struct {
	Phase SecurityPhase `json:"phase"`
	Done  int           `json:"done"`
	Total int           `json:"total"`

	// Reread reports a read of a few repositories again, after a related merge or a fix's
	// session stopped, rather than a whole sweep; StartedAt is when it started, as RFC 3339.
	Reread    bool   `json:"reread"`
	StartedAt string `json:"startedAt"`

	// Reading are the repositories being read now, at most four, the longest first, and
	// Failures the first reads that failed (at most MaxSecurityFailures), each with GitHub's
	// words, of Failed in all. Neither is ever nil.
	Reading  []SecurityRead `json:"reading"`
	Failures []SecurityRead `json:"failures"`
	Failed   int            `json:"failed"`
}

// MaxSecurityFailures is the most failed reads a SecurityProgress names.
const MaxSecurityFailures = 5

// SecurityRead is one repository's read in a sweep of the Security tab's alerts: the
// repository, as owner/name, since when it has been read, as RFC 3339, and, for one that
// failed, why, in words ("" otherwise).
type SecurityRead struct {
	Repo    string `json:"repo"`
	Since   string `json:"since"`
	Problem string `json:"problem"`
}

// Name returns NameSecurityProgress.
func (SecurityProgress) Name() string { return NameSecurityProgress }

func (SecurityProgress) window() {}

// FixesUpdated says a fix pass started, or what the app knows of one changed: the list its
// agent last showed, whether the fixes are pushed, or what the pull request's author was
// told. The window reads the passes again.
type FixesUpdated struct{}

// Name returns NameFixesUpdated.
func (FixesUpdated) Name() string { return NameFixesUpdated }

func (FixesUpdated) window() {}

// AdvisoriesUpdated says what the app knows of a security advisory whose fix the user reviews
// changed: its fix merged, an action went through, or it waits on another step.
type AdvisoriesUpdated struct{}

// Name returns NameAdvisoriesUpdated.
func (AdvisoriesUpdated) Name() string { return NameAdvisoriesUpdated }

func (AdvisoriesUpdated) window() {}

// AutopilotUpdated says Autopilot changed: its routines, what they matched and ran, or
// its engine (a cycle ended, or this copy took or lost the engine). It comes at most four
// times a second; the window reads what it shows again.
type AutopilotUpdated struct{}

// Name returns NameAutopilotUpdated.
func (AutopilotUpdated) Name() string { return NameAutopilotUpdated }

func (AutopilotUpdated) window() {}

// AutopilotRun says an agent's background run has new events, as its stream grows: the
// window asks for its events after the last it has (autopilot.Service.RunEvents), so the
// event never carries a log. It comes at most four times a second for a run.
type AutopilotRun struct {
	// RunID is the ledger's run.
	RunID int64 `json:"runId"`
}

// Name returns NameAutopilotRun.
func (AutopilotRun) Name() string { return NameAutopilotRun }

func (AutopilotRun) window() {}

// DescribeItUpdated says Describe it's current conversation changed: a turn started, its
// agent said or did more, it ended, or one of its cards was dealt with. The window reads the
// conversation again, and the turn's events after the last it has, so the event never
// carries a stream. It comes at most four times a second.
type DescribeItUpdated struct {
	// ConversationID is the conversation, and Turn the turn that changed, 0 for the
	// conversation as a whole.
	ConversationID string `json:"conversationId"`
	Turn           int    `json:"turn"`
}

// Name returns NameDescribeItUpdated.
func (DescribeItUpdated) Name() string { return NameDescribeItUpdated }

func (DescribeItUpdated) window() {}

// DescribeItProposals says the cards from the user's own Claude Code changed: one came, or
// one was dealt with. The window reads them again, and the left nav's count.
type DescribeItProposals struct{}

// Name returns NameDescribeItProposals.
func (DescribeItProposals) Name() string { return NameDescribeItProposals }

func (DescribeItProposals) window() {}

// UpdatesUpdated says the app's update changed: a check started or ended, a download got
// further (a few times a second at most), a version is ready, a restart began or failed,
// or Later was chosen or lifted. The window reads the update's status again, and the menu
// bar redraws.
type UpdatesUpdated struct{}

// Name returns NameUpdatesUpdated.
func (UpdatesUpdated) Name() string { return NameUpdatesUpdated }

func (UpdatesUpdated) window() {}

// UpdateRestartRequested asks the window to restart to update, as the menu bar's Restart
// to Update does: every restart starts in the window, which asks first when restarting
// would lose something.
type UpdateRestartRequested struct{}

// Name returns NameUpdateRestartRequested.
func (UpdateRestartRequested) Name() string { return NameUpdateRestartRequested }

func (UpdateRestartRequested) window() {}

// UpdateRestartFailed says a restart to update failed after its QuitConfirmed let the
// quit through, and the app runs on. It stays in Go: the shell holds a quit while runs go
// again.
type UpdateRestartFailed struct{}

// Name returns NameUpdateRestartFailed.
func (UpdateRestartFailed) Name() string { return NameUpdateRestartFailed }

// UpdateQuitHeld says a restart to update staged the update and started the runtime's
// helper, but the quit that should have ended the app was held (a modal panel, say), so the
// app runs on while the helper waits for it to exit. It stays in Go: the shell asks to quit
// again a few times and, failing that, shuts down in order and exits, so the helper
// installs the update instead of giving up and opening this copy again beside it.
type UpdateQuitHeld struct {
	// HelperStarted is when the restart began starting the helper, just before the
	// runtime's restart was called: the helper's wait for the app to exit starts soon
	// after, so the shell times its exit from here, never from when this arrived, which a
	// quit slow to return delays.
	HelperStarted time.Time
}

// Name returns NameUpdateQuitHeld.
func (UpdateQuitHeld) Name() string { return NameUpdateQuitHeld }

// ScriptRunsUpdated says a run started, ended, or changed status, or the history changed:
// the window lists the runs again and pulls what it shows. It never carries output.
type ScriptRunsUpdated struct{}

// Name returns NameScriptRunsUpdated.
func (ScriptRunsUpdated) Name() string { return NameScriptRunsUpdated }

func (ScriptRunsUpdated) window() {}

// ScriptRunProgress says one run going now changed its progress (scriptrun.Progress): it
// reached a step, or Stop turned on or off. The window reads that run again, and only that
// one; the history is as it was. It never carries output.
type ScriptRunProgress struct {
	// ID is the run's ID.
	ID int64 `json:"id"`
}

// Name returns NameScriptRunProgress.
func (ScriptRunProgress) Name() string { return NameScriptRunProgress }

func (ScriptRunProgress) window() {}

// QuitRequested says the user asked to quit while runs are going in the app: the window
// asks whether to stop them and quit, or keep running.
type QuitRequested struct{}

// Name returns NameQuitRequested.
func (QuitRequested) Name() string { return NameQuitRequested }

func (QuitRequested) window() {}

// QuitConfirmed says the user chose to stop the runs and quit. The desktop shell hears it,
// lets the next quit through, and quits; shutdown stops the runs.
//
// A restart to update sends it with Restarting set, just before the update's installer
// quits the app itself: the shell then lets every quit through, whatever runs go, but
// quits nothing, since a quit of its own could come before the installer's helper stands
// by. A held quit would leave that helper to open this copy again beside the new one.
type QuitConfirmed struct {
	// Restarting marks the restart to update's confirmation, which quits nothing itself.
	Restarting bool
}

// Name returns NameQuitConfirmed.
func (QuitConfirmed) Name() string { return NameQuitConfirmed }

// QuitKept says the user chose to keep the app running when its quit asked first (Keep
// running). It stays in Go: the desktop shell forgets the copy a move to Applications asked
// to open once the app quits, so a later quit opens nothing.
type QuitKept struct{}

// Name returns NameQuitKept.
func (QuitKept) Name() string { return NameQuitKept }

// ReleasesUpdated says the Release page's list changed: it was read again from GitHub, in
// full or, after a release ended, for the repository released alone; a release ended, and
// its repository is being read again, so the list reads as refreshing until that lands; or
// the list went out of date. The window reads it, and a list out of date is read again from
// GitHub then.
type ReleasesUpdated struct{}

// Name returns NameReleasesUpdated.
func (ReleasesUpdated) Name() string { return NameReleasesUpdated }

func (ReleasesUpdated) window() {}

// ReleasesPhase is how far a read of the Release page's list has got.
type ReleasesPhase string

// The phases of a read of the Release page's list, in order.
const (
	// ReleasesFindingClones is the clone root being searched for clones.
	ReleasesFindingClones ReleasesPhase = "clones"

	// ReleasesAskingGitHub is GitHub being asked about each clone's repository.
	ReleasesAskingGitHub ReleasesPhase = "github"

	// ReleasesComparing is GitHub being asked how far each default branch is ahead of its
	// newest version.
	ReleasesComparing ReleasesPhase = "compare"

	// ReleasesCheckingClones is the unreleased clones being read.
	ReleasesCheckingClones ReleasesPhase = "checking"
)

// ReleasesProgress says how far a read of the Release page's list has got, while it runs:
// its phase, and how many of the phase's repositories or clones are done. Finding the
// clones counts nothing, and the read of a released repository alone finds none. It comes
// a few times a second at most, and ReleasesUpdated follows once the read lands.
type ReleasesProgress struct {
	Phase ReleasesPhase `json:"phase"`
	Done  int           `json:"done"`
	Total int           `json:"total"`
}

// Name returns NameReleasesProgress.
func (ReleasesProgress) Name() string { return NameReleasesProgress }

func (ReleasesProgress) window() {}

// HooksUpdated says the Hooks page's list changed: a clone was scanned again, or a hooks
// action or a checks run ended. The window reads the list again, which serves what is kept
// and scans again only the clones that changed.
type HooksUpdated struct{}

// Name returns NameHooksUpdated.
func (HooksUpdated) Name() string { return NameHooksUpdated }

func (HooksUpdated) window() {}

// WorktreesPhase is how far a listing of the worktrees has got.
type WorktreesPhase string

// The phases of a listing of the worktrees, in order.
const (
	// WorktreesFindingClones is the clone root being searched for clones.
	WorktreesFindingClones WorktreesPhase = "clones"

	// WorktreesListing is each clone's worktrees being listed.
	WorktreesListing WorktreesPhase = "listing"

	// WorktreesChecking is each worktree being read: its changes, its branch, and its
	// commits.
	WorktreesChecking WorktreesPhase = "checking"

	// WorktreesAskingGitHub is GitHub being asked about the pull requests and issues the
	// worktrees belong to.
	WorktreesAskingGitHub WorktreesPhase = "github"
)

// WorktreesProgress says how far the window's listing of the worktrees has got, while it
// runs: its phase, and how many of the phase's clones, worktrees, or pull requests and
// issues are done. Finding the clones counts nothing. It comes a few times a second at
// most, and the listing's own answer follows it; a listing another job runs, such as the
// sweep, tells nothing.
type WorktreesProgress struct {
	Phase WorktreesPhase `json:"phase"`
	Done  int            `json:"done"`
	Total int            `json:"total"`
}

// Name returns NameWorktreesProgress.
func (WorktreesProgress) Name() string { return NameWorktreesProgress }

func (WorktreesProgress) window() {}

// ManifestsPhase is how far a read of the Deps page's clones has got.
type ManifestsPhase string

// The phases of a read of the Deps page's clones, in order.
const (
	// ManifestsFindingClones is the repository locations being searched for clones. It
	// counts nothing.
	ManifestsFindingClones ManifestsPhase = "clones"

	// ManifestsAskingGitHub is GitHub being asked where the clones' branches are, for a read
	// that brings them up to date first. It counts nothing.
	ManifestsAskingGitHub ManifestsPhase = "asking"

	// ManifestsFetchingClones is each clone that is behind GitHub being fetched, counted.
	ManifestsFetchingClones ManifestsPhase = "fetching"

	// ManifestsReadingClones is each clone's go.mod and package.json files being read, at
	// the commit its row shows, counted.
	ManifestsReadingClones ManifestsPhase = "reading"
)

// ManifestsProgress says how far a read of the Deps page's clones has got, while it runs:
// its phase, and how many of the phase's clones are done. Finding the clones, and asking
// GitHub, count nothing. It comes a few times a second at most, and the page's own answer follows it.
type ManifestsProgress struct {
	Phase ManifestsPhase `json:"phase"`
	Done  int            `json:"done"`
	Total int            `json:"total"`
}

// Name returns NameManifestsProgress.
func (ManifestsProgress) Name() string { return NameManifestsProgress }

func (ManifestsProgress) window() {}

// ClonesUpdated says a clone moved without the window having read it since: one of origin's
// branches was fetched into it after a merge, or its branch was pulled. The window reads
// again what it shows of the clones: the Deps page, and Repo scripts' branch.
type ClonesUpdated struct{}

// Name returns NameClonesUpdated.
func (ClonesUpdated) Name() string { return NameClonesUpdated }

func (ClonesUpdated) window() {}

// GHThreadsUpdated says what the window shows of the user's GitHub notifications changed:
// a pass read them, or checked their items' states, and found something new; reading them
// was turned off; or whether GitHub lets the token read them, or the last pass's error,
// changed. The window reads them again. A pass that changed nothing tells nothing.
type GHThreadsUpdated struct{}

// Name returns NameGHThreadsUpdated.
func (GHThreadsUpdated) Name() string { return NameGHThreadsUpdated }

func (GHThreadsUpdated) window() {}

// GHThreadsBulk says how far the bulk mark of the user's GitHub notifications (Mark all
// done) has got, after each notification it marked done or gave up on: how many it
// marked, how many it couldn't, and how many in its scope the mirror still lists, with
// More when GitHub holds more than the mirror. It comes once a notification, every second
// and a half at most. A pause, the end, or a stop comes as GHThreadsUpdated, and the
// window reads everything again; the mirror's rows the marks took out come that way too,
// every few seconds.
type GHThreadsBulk struct {
	Done   int  `json:"done"`
	Failed int  `json:"failed"`
	Left   int  `json:"left"`
	More   bool `json:"more"`
}

// Name returns NameGHThreadsBulk.
func (GHThreadsBulk) Name() string { return NameGHThreadsBulk }

func (GHThreadsBulk) window() {}

// ServiceStatusUpdated says a pass of the service status check ended, whether its checks
// worked or not, or what the user watches changed: the window reads the status again.
type ServiceStatusUpdated struct{}

// Name returns NameServiceStatusUpdated.
func (ServiceStatusUpdated) Name() string { return NameServiceStatusUpdated }

func (ServiceStatusUpdated) window() {}

// SetupFinished says the user finished the first-run setup, or skipped it. The desktop
// shell hears it and asks once to allow notification banners, which it held while the setup
// showed, so the question comes when the user lands in the inbox, not before they know what
// the app does.
type SetupFinished struct{}

// Name returns NameSetupFinished.
func (SetupFinished) Name() string { return NameSetupFinished }

// ResetRequested says the user asked to start over, and the request is written: the
// desktop shell lets the quit through, quits, and opens the app again, whose start carries
// the reset out.
type ResetRequested struct{}

// Name returns NameResetRequested.
func (ResetRequested) Name() string { return NameResetRequested }

// Discard is a Sink that drops every event.
type Discard struct{}

// Emit drops e.
func (Discard) Emit(Event) {}

// Relay is a Sink that passes each event on to the Sink it is connected to, and drops
// events until it is. It lets the services that emit be built before the Sink that hears
// them, as the desktop shell is, which needs those services. It is safe for concurrent
// use; the zero value is ready.
type Relay struct {
	to atomic.Pointer[connection]
}

// connection holds the Sink a Relay passes events on to.
type connection struct {
	sink Sink
}

// Connect passes every later event on to s.
func (r *Relay) Connect(s Sink) {
	r.to.Store(&connection{sink: s})
}

// Emit passes e on, or drops it when nothing is connected yet.
func (r *Relay) Emit(e Event) {
	if c := r.to.Load(); c != nil {
		c.sink.Emit(e)
	}
}
