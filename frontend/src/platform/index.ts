// The platform module is the frontend's only door to the desktop shell: the Wails runtime
// and the generated bindings for the Go services. Everything else in src/ imports from
// here (an ESLint rule enforces it), so another shell or an OS port replaces this module's
// implementation and never its callers.

import { Browser, Clipboard, Dialogs, Events, Window, type CancellablePromise } from '@wailsio/runtime'

// The generated event bindings register the events' data with the runtime, and declare
// each event's name and payload type for Events.On.
import '../../bindings/events'
import type * as agent from '../../bindings/github.com/mrz1836/nilbox/internal/agent'
import * as appinfo from '../../bindings/github.com/mrz1836/nilbox/internal/appinfo'
import * as autopilot from '../../bindings/github.com/mrz1836/nilbox/internal/autopilot'
import type * as autopilotcatalog from '../../bindings/github.com/mrz1836/nilbox/internal/autopilot/catalog'
import type * as autopiloteval from '../../bindings/github.com/mrz1836/nilbox/internal/autopilot/eval'
import type * as autopilotkit from '../../bindings/github.com/mrz1836/nilbox/internal/autopilot/kit'
import type * as autopilotspec from '../../bindings/github.com/mrz1836/nilbox/internal/autopilot/spec'
import type * as autopilotwatch from '../../bindings/github.com/mrz1836/nilbox/internal/autopilot/watch'
import type * as assignees from '../../bindings/github.com/mrz1836/nilbox/internal/assignees'
import * as autopilotprefs from '../../bindings/github.com/mrz1836/nilbox/internal/autopilotprefs'
import * as avatars from '../../bindings/github.com/mrz1836/nilbox/internal/avatars'
import type * as runevent from '../../bindings/github.com/mrz1836/nilbox/internal/agentrun/runevent'
import * as backup from '../../bindings/github.com/mrz1836/nilbox/internal/backup'
import * as branchrules from '../../bindings/github.com/mrz1836/nilbox/internal/branchrules'
import * as budget from '../../bindings/github.com/mrz1836/nilbox/internal/budget'
import * as describeit from '../../bindings/github.com/mrz1836/nilbox/internal/describeit'
import type * as event from '../../bindings/github.com/mrz1836/nilbox/internal/event'
import * as advisories from '../../bindings/github.com/mrz1836/nilbox/internal/advisories'
import * as failedruns from '../../bindings/github.com/mrz1836/nilbox/internal/failedruns'
import * as fixes from '../../bindings/github.com/mrz1836/nilbox/internal/fixes'
import type * as fixlist from '../../bindings/github.com/mrz1836/nilbox/internal/fixlist'
import * as forkclones from '../../bindings/github.com/mrz1836/nilbox/internal/forkclones'
import * as ghthreads from '../../bindings/github.com/mrz1836/nilbox/internal/ghthreads'
import type * as gitread from '../../bindings/github.com/mrz1836/nilbox/internal/gitread'
import * as hooks from '../../bindings/github.com/mrz1836/nilbox/internal/hooks'
import * as inbox from '../../bindings/github.com/mrz1836/nilbox/internal/inbox'
import type * as integrationprefs from '../../bindings/github.com/mrz1836/nilbox/internal/integrationprefs'
import * as integrations from '../../bindings/github.com/mrz1836/nilbox/internal/integrations'
import * as issues from '../../bindings/github.com/mrz1836/nilbox/internal/issues'
import type * as item from '../../bindings/github.com/mrz1836/nilbox/internal/item'
import * as launchdefaults from '../../bindings/github.com/mrz1836/nilbox/internal/launchdefaults'
import * as launcher from '../../bindings/github.com/mrz1836/nilbox/internal/launcher'
import type * as terminal from '../../bindings/github.com/mrz1836/nilbox/internal/launcher/terminal'
import type * as localrepos from '../../bindings/github.com/mrz1836/nilbox/internal/localrepos'
import * as manifests from '../../bindings/github.com/mrz1836/nilbox/internal/manifests'
import * as milestones from '../../bindings/github.com/mrz1836/nilbox/internal/milestones'
import * as notify from '../../bindings/github.com/mrz1836/nilbox/internal/notify'
import type * as notifyprefs from '../../bindings/github.com/mrz1836/nilbox/internal/notifyprefs'
import type * as pane from '../../bindings/github.com/mrz1836/nilbox/internal/pane'
import * as people from '../../bindings/github.com/mrz1836/nilbox/internal/people'
import * as profiles from '../../bindings/github.com/mrz1836/nilbox/internal/profiles'
import type * as bump from '../../bindings/github.com/mrz1836/nilbox/internal/bump'
import * as prompts from '../../bindings/github.com/mrz1836/nilbox/internal/prompts'
import * as release from '../../bindings/github.com/mrz1836/nilbox/internal/release'
import type * as reporules from '../../bindings/github.com/mrz1836/nilbox/internal/reporules'
import * as review from '../../bindings/github.com/mrz1836/nilbox/internal/review'
import * as scriptrun from '../../bindings/github.com/mrz1836/nilbox/internal/scriptrun'
import * as secalerts from '../../bindings/github.com/mrz1836/nilbox/internal/secalerts'
import * as scripts from '../../bindings/github.com/mrz1836/nilbox/internal/scripts'
import type * as sensitive from '../../bindings/github.com/mrz1836/nilbox/internal/sensitive'
import * as sessions from '../../bindings/github.com/mrz1836/nilbox/internal/sessions'
import * as settings from '../../bindings/github.com/mrz1836/nilbox/internal/settings'
import * as setup from '../../bindings/github.com/mrz1836/nilbox/internal/setup'
import type * as snooze from '../../bindings/github.com/mrz1836/nilbox/internal/snooze'
import type * as statusprefs from '../../bindings/github.com/mrz1836/nilbox/internal/statusprefs'
import * as svcstatus from '../../bindings/github.com/mrz1836/nilbox/internal/svcstatus'
import type * as threadrules from '../../bindings/github.com/mrz1836/nilbox/internal/threadrules'
import type * as timeline from '../../bindings/github.com/mrz1836/nilbox/internal/timeline'
import * as update from '../../bindings/github.com/mrz1836/nilbox/internal/update'
import type * as updateprefs from '../../bindings/github.com/mrz1836/nilbox/internal/updateprefs'
import * as worktrees from '../../bindings/github.com/mrz1836/nilbox/internal/worktrees'
import { causeOf } from './cause'

export type { CancellablePromise }

// NonNullLists is T with every list and map in it, at any depth, typed as present. The
// generated bindings type a Go slice or map as `T[] | null`, but Go sends every one the
// window reads as [] or {}, never null (internal/core/bound_test.go holds every bound
// method to it), so the types are narrowed once, here, and callers need no fallback. A
// value that is null for a reason, such as an optional struct or a choice left unset,
// keeps its null.
type NonNullLists<T> = null extends T
  ? Exclude<T, null> extends readonly unknown[] | Record<string, unknown>
    ? Present<Exclude<T, null>>
    : Present<Exclude<T, null>> | null
  : Present<T>

// Present applies NonNullLists to a value's elements or fields.
type Present<T> = T extends readonly (infer E)[]
  ? NonNullLists<E>[]
  : T extends object
    ? { [K in keyof T]: NonNullLists<T[K]> }
    : T

// Narrowed is a generated service with NonNullLists applied to every call's result. A call
// still returns Wails' CancellablePromise, so a caller that loses interest cancels it.
type Narrowed<S> = {
  [K in keyof S]: S[K] extends (...args: infer A) => CancellablePromise<infer R>
    ? (...args: A) => CancellablePromise<NonNullLists<R>>
    : S[K]
}

// narrow returns a generated service as it is, typed as Narrowed. Nothing is checked at
// run time: the guarantee is Go's.
function narrow<S>(service: S): Narrowed<S> {
  return service as Narrowed<S>
}

// The bound services' data types, generated from the Go structs and narrowed, and the
// closed sets of values their fields take, generated from the Go constants as unions of
// string literals. Callers use these and never declare their own copies.

export type Agent = NonNullLists<agent.Agent>
export type AgentID = agent.ID
export type AgentInfo = NonNullLists<profiles.AgentInfo>
export type AgentVersion = NonNullLists<appinfo.AgentVersion>
export type ToolVersion = NonNullLists<appinfo.ToolVersion>
export type Choice = NonNullLists<agent.Choice>
// PerAgent is a setting each agent has its own value of, as launch defaults and prompts
// store their profiles, models, and extra flags: an agent with no entry inherits.
export type PerAgent<T> = Partial<Record<Exclude<AgentID, ''>, T>>

export type BudgetGauge = NonNullLists<budget.Gauge>
export type BudgetReading = NonNullLists<budget.Reading>
export type BudgetDrain = NonNullLists<budget.Drain>
export type BudgetRefresh = NonNullLists<budget.Refresh>
export type BudgetWrites = NonNullLists<budget.Writes>

// The user's GitHub notifications as the app mirrors them: the status of reading them, the
// threads about each pull request or issue, and the newest still in the inbox, read or
// unread. A thread about no item (a release, a check suite, ...) has '' for its kind, which
// the generated type, a union of the item kinds alone, leaves out. No URL GitHub gave is in
// any of them: the window builds an item's link from its repository, kind, and number.
export type GitHubThreadsSnapshot = Omit<NonNullLists<ghthreads.Snapshot>, 'newest'> & { newest: GitHubThread[] }
export type GitHubThreadsStatus = NonNullLists<ghthreads.Status>
export type GitHubThreadsAccess = ghthreads.Access
export type GitHubThread = Omit<NonNullLists<ghthreads.Thread>, 'kind' | 'failedRun'> & {
  kind: item.Kind | ''
  failedRun: FailedRun
}
// FailedRun is the workflow run a notification says failed, as its title names it, every
// field '' for a notification about anything else; and WorkflowRun that run as GitHub holds
// it, with what failed in it, which findFailedRun looks up for a WorkflowRunRequest.
export type FailedRun = Omit<ghthreads.FailedRun, 'kind'> & { kind: item.Kind | '' }
export type WorkflowRun = NonNullLists<failedruns.Run>
export type WorkflowRunRequest = failedruns.Request
// GitHubThreadList is every thread the mirror holds, read and unread, for the Notifications
// page. A thread's state is its item's as the last state check read it, '' until one did
// and for a thread about no item.
export type GitHubThreadList = Omit<NonNullLists<ghthreads.ThreadList>, 'threads'> & { threads: GitHubThread[] }
export type GitHubThreadState = threadrules.State
// Clearing them: the clears waiting to be sent (each of which Undo keeps), those that
// settled, and how each stands.
export type QueuedClear = NonNullLists<ghthreads.QueuedClear>
export type SettledClear = NonNullLists<ghthreads.SettledClear>
export type ClearState = ghthreads.ClearState
export type ClearSkipReason = ghthreads.SkipReason
// Marking them done in bulk (Mark all done): what the user asks for, the ages it offers,
// how the job stands, and why it waits.
export type GitHubBulkRequest = NonNullLists<ghthreads.BulkDoneRequest>
export type GitHubBulkAge = ghthreads.BulkAge
export type GitHubBulkDone = NonNullLists<ghthreads.BulkDoneStatus>
export type GitHubBulkPause = ghthreads.BulkPause
// GitHubBulkProgress is a "ghthreads:bulk" event's counts: how many the running job marked,
// gave up on, and has left.
export type GitHubBulkProgress = NonNullLists<event.GHThreadsBulk>
// The user's rules for their GitHub notifications, from the settings, and the names their
// setters take.
export type ThreadRules = NonNullLists<threadrules.Rules>
export type ThreadSwitch = threadrules.Switch
export type ThreadTrigger = threadrules.Trigger
export type ThreadAction = threadrules.Action

export type DataReset = NonNullLists<appinfo.DataReset>
export type Info = NonNullLists<appinfo.Info>
export type Restored = NonNullLists<appinfo.Restored>
export type ResetReason = appinfo.ResetReason

// The app's own updates: where the update stands (UpdateStatus, with the newer version
// found, the download's progress, the restart under way, and how the last restart went),
// what kind of build this is, where it runs from, and the setting that says what to do
// when a new version is out (Settings.updateMode).
export type UpdateStatus = NonNullLists<update.Status>
export type UpdateState = update.State
export type UpdateFlavor = update.Flavor
export type UpdateLocation = NonNullLists<update.Location>
export type UpdateLocationKind = update.LocationKind
// MoveResult is what moving the app into Applications, or opening the copy there, did:
// moved (the app quits and the copy opens), exists (a copy is there already, which Open it
// opens), or opening (the copy there opens once the app quits), and the copy's path.
export type MoveResult = NonNullLists<update.MoveResult>
export type MoveOutcome = update.MoveOutcome
export type InstallFailure = NonNullLists<update.InstallFailure>
export type UpdateMode = updateprefs.Mode

// The inbox's milestones: a time it reached nil as the window saw it (Reach), and what that
// was worth (NilMoment): the streak, the count, and the achievements it unlocked, each a
// kind and its tier.
export type Reach = milestones.Reach
export type NilMoment = NonNullLists<milestones.Moment>
export type Achievement = milestones.Achievement
export type AchievementKind = milestones.Kind

// The first-run setup: where it stands (whether it is done, and the step it opens on), the
// GitHub step's check of the GitHub CLI's sign-in, the terminals launches can open in,
// what the user's clones say about the tools the Tools step offers, and what a reset saved
// before it asked for the restart.
export type Setup = NonNullLists<setup.State>
export type SetupStep = setup.Step
export type GitHubSignIn = NonNullLists<setup.GitHub>
export type GitHubState = setup.GitHubState
export type GitHubProjects = setup.ProjectAccess
export type TerminalChoice = NonNullLists<setup.TerminalChoice>
export type SetupSignals = NonNullLists<setup.Signals>
export type ResetStarted = NonNullLists<setup.ResetStarted>

export type Account = NonNullLists<inbox.Account>
export type Checks = NonNullLists<inbox.Checks>
export type ClosingPull = NonNullLists<inbox.ClosingPull>
export type ItemDetails = NonNullLists<inbox.Details>
export type IssueInfo = NonNullLists<inbox.IssueInfo>
export type IssueField = NonNullLists<inbox.IssueField>
export type ItemMilestone = NonNullLists<inbox.Milestone>
export type IssueRef = NonNullLists<inbox.IssueRef>
export type InboxItem = NonNullLists<inbox.Item>
// FinishStep is what a security advisory whose fix merged waits on, which the card of its
// pull request says (InboxItem.finish).
export type FinishStep = inbox.FinishStep
export type Finish = NonNullLists<inbox.Finish>
export type Label = NonNullLists<inbox.Label>
export type InboxList = NonNullLists<inbox.List>
export type Project = NonNullLists<inbox.Project>
export type ProjectField = NonNullLists<inbox.ProjectField>
export type SubIssues = NonNullLists<inbox.SubIssues>
export type ProjectAccess = inbox.ProjectAccess
export type Rate = NonNullLists<inbox.Rate>
export type RateGauge = NonNullLists<inbox.RateGauge>
export type Reviews = NonNullLists<inbox.Reviews>
export type ReviewRequest = inbox.ReviewRequest
export type InboxSnapshot = NonNullLists<inbox.Snapshot>
// A nudge of a pull request's author: the comment to post, and what GitHub posting it left.
export type NudgeRequest = NonNullLists<inbox.NudgeRequest>
export type Nudged = NonNullLists<inbox.Nudged>
// NudgeVia is where a nudge of a pull request's author went (a comment on GitHub, a message
// on Slack, or an email), or '' for none, and SentNudge a nudge the user sent themselves
// outside GitHub: the pull requests it asked about and where it went.
export type NudgeVia = inbox.NudgeVia
export type SentNudge = NonNullLists<inbox.SentNudge>
// Contact is how the user reaches a person outside GitHub: what they call them, their
// Slack name, and their email, which the user enters and the Nudge dialog reads.
export type Contact = people.Contact
// InboxProgress is how far a whole refresh of the inbox has got, as the "inbox:progress"
// event says, whoever started the refresh.
export type InboxProgress = Events.CustomEvents['inbox:progress']
export type InboxPhase = InboxProgress['phase']

export type IntegrationID = integrationprefs.ID
export type IntegrationSwitch = integrationprefs.Switch
export type IntegrationsConfig = NonNullLists<integrationprefs.Config>
export type IntegrationTools = NonNullLists<integrations.Tools>
export type IntegrationTool = NonNullLists<integrations.Tool>
export type ToolCopy = NonNullLists<integrations.Copy>
export type ToolSource = integrations.Source
export type ToolState = integrations.State
export type InstallPlan = NonNullLists<integrations.InstallPlan>
export type InstallProgress = NonNullLists<integrations.InstallProgress>
export type InstallResult = NonNullLists<integrations.InstallResult>
export type ToolUpdateHidden = NonNullLists<integrationprefs.UpdateHidden>
export type RunsIn = integrationprefs.RunsIn
export type ScriptRun = NonNullLists<scriptrun.Run>
export type ScriptRunKind = scriptrun.Kind
export type ScriptRunStatus = scriptrun.Status
export type ScriptRunResult = NonNullLists<scriptrun.Result>
export type ScriptRunFilter = NonNullLists<scriptrun.Filter>
export type ScriptRunChunk = NonNullLists<scriptrun.Chunk>
export type ScriptRunProgress = NonNullLists<scriptrun.Progress>
export type ScriptSources = NonNullLists<integrationprefs.ScriptSources>
export type ScriptsPage = integrationprefs.ScriptsPage
export type ReleaseSort = integrationprefs.ReleaseSort
export type DepsSort = integrationprefs.DepsSort
export type ScriptsSection = integrationprefs.ScriptsSection

// UserScript is one of the user's own scripts, as saved: its scope, which clones it shows
// in, and its icon, each a closed set, and its place, where runs go, or '' for where the
// setting sends them ("As set in Settings"), which the generated type, a place, leaves
// out. The page's types carry it as they carry the user's scripts.
export type UserScript = Omit<NonNullLists<scripts.UserScript>, 'runsIn'> & { runsIn: RunsIn | '' }
export type UserScriptScope = scripts.Scope
export type UserScriptIcon = scripts.Icon
export type UserScriptMove = scripts.Direction
export type ScriptEntry = Omit<NonNullLists<scripts.Entry>, 'mine'> & { mine: UserScript | null }
export type ScriptSection = Omit<NonNullLists<scripts.Section>, 'entries'> & { entries: ScriptEntry[] }
export type RepoScripts = Omit<NonNullLists<scripts.Page>, 'sections'> & { sections: ScriptSection[] }
export type ScriptClone = NonNullLists<scripts.Clone>
export type BranchStatus = NonNullLists<scripts.BranchStatus>
export type BranchState = scripts.BranchState
export type ScriptInput = NonNullLists<scripts.Input>
export type ScriptOption = NonNullLists<scripts.Option>
export type ScriptSource = scripts.Source
export type ScriptTrust = scripts.Trust
// ScriptRunRequest's runsIn is '' for the setting, which the generated type, a place,
// leaves out.
export type ScriptRunRequest = Omit<NonNullLists<scripts.RunRequest>, 'runsIn'> & { runsIn: RunsIn | '' }

// ScriptQuestion is what the window asks before a command from a repository's own files
// runs (Go's scripts.Question): the script, the command as it will run, with the chosen
// inputs filled in, why it asks (ask, or changed, with the command trusted before), what
// the question adds, such as that a magex target runs the repository's own code, and the
// hash the user confirms. It comes as the detail of the error a run is refused with, not
// as a bound result, so nothing generates it: its fields are the Go JSON names.
export interface ScriptQuestion {
  ref: string
  name: string
  source: ScriptSource
  command: string
  trust: ScriptTrust
  trusted: string
  trustNote: string
  sha256: string
}

// ScriptStart is how asking to run a script ended: started, with its run's ID, or held
// back until the user answers its question, with the backend's words for why.
export type ScriptStart = { started: true; id: number } | { started: false; question: ScriptQuestion; message: string }

export type ReleaseCandidates = NonNullLists<release.Candidates>
export type ReleaseCandidate = NonNullLists<release.Candidate>
export type ReleaseCloneState = NonNullLists<release.CloneState>
export type ReleaseCommit = NonNullLists<release.Commit>
export type ReleaseGroup = release.Group
export type CommitChecks = release.Checks
export type ReleaseOffer = NonNullLists<release.Offer>
export type ReleaseCheck = NonNullLists<release.Check>
export type ReleaseCheckID = release.CheckID
export type ReleaseCheckState = release.CheckState
export type ReleaseFix = release.Fix
export type ReleaseBump = release.Bump
export type ReleaseBumpOffer = NonNullLists<release.BumpOffer>
export type ReleaseMajorOffer = NonNullLists<release.MajorOffer>
export type ReleaseBranchChoice = NonNullLists<release.BranchChoice>
export type ReleasePrepareRequest = NonNullLists<release.PrepareRequest>
export type ReleaseStartRequest = NonNullLists<release.StartRequest>
export type ReleaseResult = NonNullLists<release.Result>
export type ReleaseResultKind = release.ResultKind
export type ReleaseFollow = NonNullLists<release.Follow>
export type ReleaseFollowState = release.FollowState
export type ReleaseFailure = NonNullLists<release.Failure>
export type ReleaseFailureKind = release.FailureKind
export type AfterMerge = NonNullLists<release.AfterMerge>
// ReleasesProgress is how far a read of the Release page's list has got, as the
// "releases:progress" event says.
export type ReleasesProgress = Events.CustomEvents['releases:progress']
export type ReleasesPhase = ReleasesProgress['phase']
export type GitOperation = gitread.Operation

export type HooksList = Omit<NonNullLists<hooks.Page>, 'repos'> & { repos: HookRepo[] }
export type HooksTool = NonNullLists<hooks.ToolStatus>
export type HooksPathWarning = NonNullLists<hooks.PathWarning>
export type HooksToolNote = NonNullLists<hooks.ToolNote>
// HookRepo's action and HookInstallLine's are '' for none, which the generated type, an
// action, leaves out; so is a request's runsIn, for the setting.
export type HookRepo = Omit<NonNullLists<hooks.Repo>, 'action'> & { action: hooks.Action | '' }
export type HookClone = NonNullLists<hooks.Clone>
export type HookGroup = hooks.Group
export type HookState = hooks.State
export type HookAction = hooks.Action
export type HookActionOutcome = hooks.ActionOutcome
export type HookActionRequest = Omit<NonNullLists<hooks.ActionRequest>, 'runsIn'> & {
  runsIn: integrationprefs.RunsIn | ''
}
export type HookActionResult = NonNullLists<hooks.ActionResult>
export type HookCheck = hooks.Check
export type HookCheckSetting = NonNullLists<hooks.CheckSetting>
export type HookCheckState = hooks.CheckState
export type HookCheckResult = NonNullLists<hooks.CheckResult>
export type HookChangedFile = NonNullLists<hooks.ChangedFile>
export type HookLastRun = NonNullLists<hooks.LastRun>
export type HookChecksScope = hooks.Scope
// HookChecksRequest and HookChecksResult name a check only for a run of one check: Go
// sends '' for every other scope, which the generated type, a check, leaves out.
export type HookChecksRequest = Omit<NonNullLists<hooks.ChecksRequest>, 'check' | 'runsIn'> & {
  check: hooks.Check | ''
  runsIn: integrationprefs.RunsIn | ''
}
export type HookChecksResult = Omit<NonNullLists<hooks.ChecksResult>, 'check'> & { check: hooks.Check | '' }
export type HookInstallLine = Omit<NonNullLists<hooks.InstallLine>, 'action'> & { action: hooks.Action | '' }
export type HookInstallAllResult = Omit<NonNullLists<hooks.InstallAllResult>, 'lines'> & { lines: HookInstallLine[] }

// The Deps page: every clone whose origin is on GitHub, muted ones left out, with its
// go.mod and package.json files and when each one's dependencies last changed, read from
// the clone's own git at origin's default branch as last fetched (or HEAD, which the clone
// says); every time is RFC 3339, '' when unknown. ManifestsProgress is how far a read of
// the clones has got, as the "manifests:progress" event says while it runs.
export type ManifestsPage = NonNullLists<manifests.Page>
export type ManifestsClone = NonNullLists<manifests.Clone>
export type ManifestsModule = NonNullLists<manifests.Module>
export type ManifestKind = manifests.Kind
export type ManifestTool = manifests.Tool
export type ManifestUncounted = manifests.Uncounted
export type ManifestsProgress = Events.CustomEvents['manifests:progress']
export type ManifestsPhase = ManifestsProgress['phase']

export type ItemKind = item.Kind

export type LaunchDefaults = NonNullLists<launchdefaults.Defaults>
export type LaunchDefaultsInput = NonNullLists<launchdefaults.Input>
export type LaunchTarget = NonNullLists<launchdefaults.Target>
// AutopilotOutside is whether Autopilot may run agents, in plan mode, on outside
// contributors' items in an org or a repository: '' inherits (a repository's from its
// org's, an org's off, since there is no app-wide switch), else off or on.
export type AutopilotOutside = launchdefaults.Outside

export type CloneTarget = NonNullLists<launcher.CloneTarget>
export type LinkedClone = NonNullLists<launcher.LinkedClone>
export type LaunchHold = NonNullLists<launcher.Hold>
export type ItemResolution = NonNullLists<launcher.ItemResolution>
export type LaunchRequest = NonNullLists<launcher.LaunchRequest>
export type LaunchResult = NonNullLists<launcher.LaunchResult>
export type ResumeRequest = launcher.ResumeRequest
// ResumeOutcome is how one session of several resumed at once came out (platform/endedTogether).
export type ResumeOutcome = launcher.ResumeOutcome
export type ResumeState = launcher.ResumeState
export type LaunchPreview = NonNullLists<launcher.Preview>
export type Resolution = NonNullLists<launcher.Resolution>
// A repository's launch, as the Deps page's Upgrade starts one: no item, so its
// resolution's kind is '' (which the generated type, a union of the item kinds alone,
// leaves out), with what the sheet says of the repository first (its notice, '' for
// nothing).
export type RepoLaunchRequest = launcher.RepoLaunchRequest
export type RepoResolution = Omit<NonNullLists<launcher.RepoResolution>, 'kind'> & { kind: item.Kind | '' }
export type RepoLaunchPreview = Omit<LaunchPreview, 'resolution'> & {
  resolution: Omit<Resolution, 'kind'> & { kind: item.Kind | '' }
}
// RepoTarget is one repository's launch as the Security tab's Fix dialog sees it before any
// clone or launch: where its clone is, or where Clone it would make one, and what its own
// launch settings resolve to (its profile above all, never chosen in the dialog), or why it
// can't launch.
export type RepoTargetsRequest = NonNullLists<launcher.RepoTargetsRequest>
export type RepoTarget = Omit<NonNullLists<launcher.RepoTarget>, 'resolution'> & {
  resolution: (Omit<Resolution, 'kind'> & { kind: item.Kind | '' }) | null
}
export type LaunchSetting = NonNullLists<launcher.Setting>
export type LaunchSource = launcher.Source
// Situation is the situation of a pull request a launch is for, as an inbox card names it,
// which picks the launch defaults' prompt for it: '' for the item's own prompt.
export type Situation = launcher.Situation
export type SituationChoice = NonNullLists<launcher.SituationChoice>
export type WorktreeAction = launcher.WorktreeAction
export type WorktreePlan = NonNullLists<launcher.WorktreePlan>
export type TerminalID = terminal.ID
export type PaneStatus = NonNullLists<pane.Status>

// The user's repository locations: the clone root and the other locations, each a folder
// looked into one level deep or a single clone; how each reads now; and what adding a
// folder would add, with what the app suggests instead.
export type CloneLocation = NonNullLists<localrepos.Location>
export type LocationKind = localrepos.Kind
export type LocationState = NonNullLists<localrepos.LocationState>
export type LocationStatus = localrepos.State
export type LocationPreview = NonNullLists<localrepos.Preview>
export type LocationSuggestion = NonNullLists<localrepos.Suggestion>
// CloneCandidate is a folder the setup suggests as the clone root or another location:
// one in the home folder that holds clones, whatever its name, with ~ for home.
export type CloneCandidate = LocationSuggestion

// AppNotification is an entry in the notification history. Its item's kind is '' for an
// entry about no item, such as a release reaching GitHub, which the generated type, a
// union of the item kinds alone, leaves out; NotificationLog holds such entries.
export type AppNotification = Omit<NonNullLists<notify.Notification>, 'itemKind'> & { itemKind: item.Kind | '' }
export type NotificationLog = Omit<NonNullLists<notify.Log>, 'items'> & { items: AppNotification[] }
export type BannerStatus = notify.BannerStatus
export type NotificationKind = notifyprefs.Kind

// AutopilotTarget is what an Autopilot notification, or a row of the menu bar's Autopilot
// group, opens in the Autopilot tab; AutopilotGlance is Autopilot at a glance: the
// routines, what waits for the user, and the agents working, which the tab counts.
export type AutopilotTarget = NonNullLists<event.AutopilotTarget>
export type AutopilotGlance = NonNullLists<autopilot.Glance>

// Autopilot's routines and their history, as the Autopilot tab shows them: each routine
// (its mode, whether it is on, why it is broken), the question asked as one is turned on
// (how many items it matches now), what the routines did, a page of Activity at a time by
// day with its grouped lines of local steps, an item's own history, which its ⚡ chip
// opens, what an Undo did, and the engine as Settings → Autopilot shows it. The settings
// (Pause Autopilot, the default mode, the limits) are Settings' own (AutopilotConfig). A
// routine that loads has '' for why it is broken, an open match '' for why it closed, and
// a closed one '' for what it waits on, which the generated types, unions of the values
// alone, leave out.
export type AutopilotRoutine = Omit<NonNullLists<autopilot.Routine>, 'brokenReason'> & {
  brokenReason: autopilotspec.Reason | ''
}
export type AutopilotPastRules = autopilot.PastRules
export type AutopilotFigures = NonNullLists<autopilot.RoutineFigures>
export type AutopilotRoutineName = NonNullLists<autopilot.RoutineName>
export type AutopilotDraft = NonNullLists<autopilot.Draft>
export type AutopilotMode = autopilotprefs.Mode
export const AutopilotMode = autopilotprefs.Mode
export type AutopilotCurrent = autopilot.Current
export type AutopilotMatching = NonNullLists<autopilot.Matching>

// Describe it's data: the current conversation and its turns, each turn's cards (one
// proposal each, checked against the live setup as it is shown: kit's Checked), what the
// user did with each part, the agent a conversation runs with, and the plugin for the
// user's own Claude Code in each profile.
export type DescribeStatus = NonNullLists<describeit.Status>
export type DescribeAgentChoice = NonNullLists<describeit.AgentChoice>
export type DescribeConversation = NonNullLists<describeit.Conversation>
export type DescribeTurn = NonNullLists<describeit.Turn>
export type DescribeTurnState = describeit.TurnState
export type DescribeMessage = NonNullLists<describeit.Message>
export type DescribeAttachKind = describeit.AttachKind
export type DescribeAttachRef = NonNullLists<describeit.AttachRef>
export type DescribeAttachment = NonNullLists<describeit.Attachment>
export type DescribeCard = NonNullLists<describeit.Card>
export type DescribeCardRef = NonNullLists<describeit.CardRef>
export type DescribeSettleRequest = NonNullLists<describeit.SettleRequest>
export type DescribePluginState = NonNullLists<describeit.PluginState>
export type KitChecked = NonNullLists<autopilotkit.Checked>
export type KitCheckedRoutine = NonNullLists<autopilotkit.CheckedRoutine>
export type KitCheckedPrompt = NonNullLists<autopilotkit.CheckedPrompt>
export type KitCheckedSettings = NonNullLists<autopilotkit.CheckedSettings>
export type KitCheckedRules = NonNullLists<autopilotkit.CheckedRules>
export type KitSettingKey = autopilotkit.SettingKey
export type KitRuleKind = autopilotkit.RuleKind
export type KitRisk = NonNullLists<autopilotkit.Risk>
export type KitRiskLevel = autopilotkit.RiskLevel
export type KitOutcome = NonNullLists<autopilotkit.Outcome>
export type KitOutcomeKind = autopilotkit.OutcomeKind
export type KitPart = autopilotkit.Part
export type KitNewPrompt = NonNullLists<autopilotkit.NewPrompt>
export type KitProposal = NonNullLists<autopilotkit.Proposal>
export type KitRoutineChange = NonNullLists<autopilotkit.RoutineChange>
export type KitSettingsChange = NonNullLists<autopilotkit.SettingsChange>
export type KitRulesChange = NonNullLists<autopilotkit.RulesChange>
export type KitRoutine = NonNullLists<autopilotkit.Routine>
export type KitRules = NonNullLists<autopilotkit.Rules>
// A step, and a run, has '' for a verdict until a Wait for the checks reaches one, and
// for every step but that wait.
export type AutopilotVerdict = autopilot.Verdict
// AutopilotReviewVerdict is what a routine's read-only agent's review says of a pull
// request, which a Post the review step posts; the review sheet's own choices are
// ReviewAction.
export type AutopilotReviewVerdict = autopilot.ReviewVerdict
export type AutopilotMatchStep = Omit<NonNullLists<autopilot.MatchStep>, 'verdict' | 'reviewAs'> & {
  verdict: autopilot.Verdict | ''
  reviewAs: autopilotcatalog.ReviewAs | ''
}
export type AutopilotRun = Omit<NonNullLists<autopilot.Run>, 'verdict'> & { verdict: autopilot.Verdict | '' }
export type AutopilotMatch = Omit<NonNullLists<autopilot.Match>, 'blockedBy' | 'reason' | 'steps' | 'runs'> & {
  blockedBy: autopilot.Blocker | ''
  reason: autopilot.Reason | ''
  steps: AutopilotMatchStep[]
  runs: AutopilotRun[]
}
export type AutopilotEffect = NonNullLists<autopilot.Effect>
// AutopilotUpcoming is a routine that will run on an item by itself once its trigger, on its
// way, holds (checks still running, settling, a schedule due later today): what its ⚡ chip
// says before it runs there.
export type AutopilotUpcoming = Omit<NonNullLists<autopilot.Upcoming>, 'steps'> & { steps: AutopilotMatchStep[] }
// The agents' runs going, as Activity's Working lists them; a run's events, as the run view reads them; and today's runs, as a bug report
// counts them.
export type AutopilotWorkingList = NonNullLists<autopilot.WorkingList>
export type AutopilotWorking = NonNullLists<autopilot.Working>
export type AutopilotRunProgress = NonNullLists<runevent.Progress>
export type AutopilotRunEvents = NonNullLists<runevent.Page>
export type AutopilotRunEvent = NonNullLists<runevent.Event>
export type AutopilotRunEnding = NonNullLists<runevent.Ending>
export type AutopilotRunDiff = NonNullLists<runevent.Diff>
// AutopilotRunView is one agent's run as the run view shows it: the run and its match, with
// the routine's steps, whether it still goes, and whether Take over can resume it.
export type AutopilotRunView = Omit<NonNullLists<autopilot.RunView>, 'match' | 'run'> & {
  match: AutopilotMatch
  run: AutopilotRun
}
export type AutopilotRunsToday = NonNullLists<autopilot.RunsToday>
export type AutopilotStepKind = autopilotcatalog.StepKind
export type AutopilotState = autopilot.State
export type AutopilotReason = autopilot.Reason
export type AutopilotItemRef = NonNullLists<autopilot.ItemRef>
export type AutopilotActivityDay = Omit<NonNullLists<autopilot.ActivityDay>, 'matches'> & {
  matches: AutopilotMatch[]
}
export type AutopilotActivityPage = Omit<NonNullLists<autopilot.ActivityPage>, 'days'> & {
  days: AutopilotActivityDay[]
}
export type AutopilotGroup = NonNullLists<autopilot.ActivityGroup>
export type AutopilotLeftAlone = NonNullLists<autopilot.LeftAlone>
export type AutopilotHistory = Omit<NonNullLists<autopilot.ItemHistory>, 'matches'> & { matches: AutopilotMatch[] }
export type AutopilotUndone = NonNullLists<autopilot.Undone>
export type AutopilotCleared = NonNullLists<autopilot.Cleared>
export type AutopilotEngine = NonNullLists<autopilot.EngineStatus>
export type AutopilotCycle = NonNullLists<autopilot.Cycle>
export type AutopilotConfig = NonNullLists<autopilotprefs.Config>
export type AutopilotDailyCap = NonNullLists<autopilotprefs.DailyCap>
export type AutopilotUnit = autopilotprefs.Unit

// A routine as the builder edits it, part by part, in the spec's own words; the catalog
// it renders from (the triggers, fields, operators, steps, presets, and limits); what the
// stored items suggest for its pickers; a draft read as it is edited (its sentence, its
// problems, and its warnings, each where it is); and a draft tried on its items now, each
// with the trace of its decision.
export type AutopilotSpec = NonNullLists<autopilotspec.Spec>
export type AutopilotSource = NonNullLists<autopilotspec.Source>
export type AutopilotSearch = NonNullLists<autopilotwatch.Search>
export type AutopilotSearchState = autopilotwatch.State
export type AutopilotInvolving = autopilotwatch.Involving
export type AutopilotTrigger = NonNullLists<autopilotspec.Trigger>
export type AutopilotConditions = NonNullLists<autopilotspec.Conditions>
export type AutopilotClause = NonNullLists<autopilotspec.Clause>
export type AutopilotStep = NonNullLists<autopilotspec.Step>
export type AutopilotAgentStep = NonNullLists<autopilotspec.AgentStep>
export type AutopilotMergeStep = NonNullLists<autopilotspec.MergeStep>
export type AutopilotGitHubAction = NonNullLists<autopilotspec.GitHubAction>
export type AutopilotGitHubActionKind = autopilotcatalog.GitHubActionKind
export type AutopilotLabelsAction = NonNullLists<autopilotspec.LabelsAction>
export type AutopilotActionPreview = NonNullLists<autopilot.ActionPreview>
export type AutopilotFence = NonNullLists<autopilotspec.Fence>
export type AutopilotLaunchRow = NonNullLists<autopilotspec.LaunchRow>
export type AutopilotPromptRef = NonNullLists<autopilotspec.PromptRef>
export type AutopilotLimits = NonNullLists<autopilotspec.Limits>
export type AutopilotProblem = NonNullLists<autopilotspec.Problem>
export type AutopilotPart = autopilotspec.Part
export type AutopilotCatalog = NonNullLists<autopilotcatalog.Catalog>
export type AutopilotSetting = NonNullLists<autopilotcatalog.Setting>
export type AutopilotField = NonNullLists<autopilotcatalog.Field>
export type AutopilotOp = NonNullLists<autopilotcatalog.OpInfo>
export type AutopilotOpID = autopilotcatalog.Op
export type AutopilotFieldID = autopilotcatalog.FieldID
export type AutopilotEvent = autopilotcatalog.Event
export type AutopilotOutcome = autopilotcatalog.Outcome
export type AutopilotPreset = autopilotcatalog.Preset
export type AutopilotOncePer = autopilotcatalog.OncePer
export type AutopilotListSource = autopilotcatalog.ListSource
export type AutopilotSuggestions = NonNullLists<autopilot.Suggestions>
export type AutopilotDescribed = NonNullLists<autopilot.Described>
export type AutopilotTestResult = NonNullLists<autopilot.TestResult>
export type AutopilotTestItem = NonNullLists<autopilot.TestItem>
export type AutopilotTestSearch = NonNullLists<autopilot.TestSearch>
export type AutopilotEstimate = NonNullLists<autopilot.Estimate>
export type AutopilotTrace = NonNullLists<autopiloteval.Trace>
export type AutopilotResult = autopiloteval.Result
// Where an agent step can run, as the catalog offers it: in the background, or in the
// user's terminal, each with whether this build runs an agent there.
export type AutopilotPlace = NonNullLists<autopilotcatalog.PlaceInfo>
export type AutopilotWhere = autopilotcatalog.Where

// This Mac's readiness to run the routines: each need checked (the GitHub sign-in, each
// tool, agent, profile, and the terminal), how it came out, and how to fix it, and each
// routine's own needs, which hold its starts while one is a problem. A need that names no
// place has '' for it, which the generated type, a place, leaves out.
export type AutopilotNeed = Omit<NonNullLists<autopilot.Need>, 'place'> & { place: autopilotcatalog.Where | '' }
export type AutopilotNeedKind = autopilot.NeedKind
export type AutopilotReadyLevel = autopilot.ReadyLevel
export type AutopilotReadyCheck = Omit<NonNullLists<autopilot.ReadyCheck>, 'need'> & { need: AutopilotNeed }
export type AutopilotRoutineReady = Omit<NonNullLists<autopilot.RoutineReady>, 'problems' | 'warnings'> & {
  problems: AutopilotReadyCheck[]
  warnings: AutopilotReadyCheck[]
}
export type AutopilotReadiness = Omit<NonNullLists<autopilot.Readiness>, 'checks' | 'routines'> & {
  checks: AutopilotReadyCheck[]
  routines: AutopilotRoutineReady[]
}

// What an open match waits on, and the launcher's own hold a start waits on the user's OK
// for: a pull request's files at a head commit, or a worktree with uncommitted changes.
export type AutopilotBlocker = autopilot.Blocker
export type AutopilotHold = NonNullLists<autopilot.Hold>

// A routine's agent step planned on one item and not started, as the builder previews it.
export type AutopilotRunPreview = NonNullLists<autopilot.RunPreview>
export type AutopilotRunWorktree = NonNullLists<autopilot.RunWorktree>

// Why a routine did or didn't act on an item: its decision now, each condition with its
// value, and what the ledger knows, with the match for the occurrence now, if any.
export type AutopilotExplanation = Omit<NonNullLists<autopilot.Explanation>, 'record' | 'records'> & {
  record: AutopilotMatch | null
  records: AutopilotMatch[]
}

// Easy mode: the template gallery, each template as this Mac sees it (its blanks, what this
// build can't run of it yet, the starters it runs, and why it is suggested); a routine
// filled in from an item; what an unsaved draft needs on this Mac; and a bundle of routines
// on its way in, with what its routines name that this Mac lacks and the choices that map
// each.
export type AutopilotTemplate = NonNullLists<autopilot.Template>
export type AutopilotBlank = NonNullLists<autopilot.Blank>
export type AutopilotBlankKind = autopilot.BlankKind
export type AutopilotTemplatePrompt = NonNullLists<autopilot.TemplatePrompt>
export type AutopilotItemDraft = NonNullLists<autopilot.ItemDraft>
export type AutopilotExported = NonNullLists<autopilot.Exported>
export type AutopilotImportPreview = NonNullLists<autopilot.ImportPreview>
export type AutopilotImportRoutine = NonNullLists<autopilot.ImportRoutine>
export type AutopilotPromptArrival = NonNullLists<autopilot.PromptArrival>
export type AutopilotMissingRef = NonNullLists<autopilot.MissingRef>
export type AutopilotRefChoice = NonNullLists<autopilot.RefChoice>
export type AutopilotRefKind = autopilot.RefKind
export type AutopilotImportRequest = NonNullLists<autopilot.ImportRequest>
export type AutopilotImported = NonNullLists<autopilot.Imported>

export type Profile = NonNullLists<profiles.Profile>

export type PromptCheckRequest = NonNullLists<prompts.CheckRequest>
export type PromptCheckResult = NonNullLists<prompts.CheckResult>
export type DefaultPrompts = NonNullLists<prompts.DefaultPrompts>
export type Diagnostic = NonNullLists<prompts.Diagnostic>
export type PromptInput = NonNullLists<prompts.Input>
export type Prompt = NonNullLists<prompts.Prompt>
export type PromptUsage = NonNullLists<prompts.Usage>
export type SlotPlace = NonNullLists<prompts.SlotPlace>
export type PromptVariable = NonNullLists<prompts.Variable>
export type PromptAppliesTo = prompts.AppliesTo
export type PromptPurpose = prompts.Purpose
export type PromptReplyAction = prompts.ReplyAction
export type ReplySlot = prompts.ReplySlot
export type ReplyDefaults = NonNullLists<prompts.ReplyDefaults>
export type PromptBackup = NonNullLists<prompts.Backup>
export type PromptBackupKind = prompts.BackupKind
export type BundlePrompt = NonNullLists<prompts.BundlePrompt>
export type ImportEntry = NonNullLists<prompts.ImportEntry>
export type ImportOutcome = prompts.ImportOutcome
export type ImportPreview = NonNullLists<prompts.ImportPreview>
export type ImportResult = NonNullLists<prompts.ImportResult>
export type ImportSource = NonNullLists<prompts.ImportSource>
export type BundleDefaults = NonNullLists<prompts.BundleDefaults>
export type DefaultOffer = NonNullLists<prompts.DefaultOffer>
export type DefaultSlot = prompts.DefaultSlot
export type PromptAlertKind = prompts.AlertKind
export type AlertDefaults = NonNullLists<prompts.AlertDefaults>
// The Security tab (Labs): its cards in each list, in the Level order, and each list as the
// tab shows it in the order the user chose (shown, in sections, which Go orders); a card's
// rows, each repository's, with what is happening about its alerts there (its context and
// lines), and, on a Go advisory's card, the rows its clones alone raise (its blast radius:
// a row's Blast, and what the card says of the clones checked); the sweep's status; the
// inbox's pull requests that relate to an alert, each with a chip per card; and what a
// triage sets aside. The closed sets of values are Go's own.
export type SecurityView = NonNullLists<secalerts.View>
export type SecurityCard = NonNullLists<secalerts.Card>
export type SecurityBlast = NonNullLists<secalerts.Blast>
export type SecurityBlastRequirement = secalerts.BlastRequirement
export type SecurityCardBlast = NonNullLists<secalerts.CardBlast>
export type SecurityAlert = NonNullLists<secalerts.Alert>
export type SecurityAlertKind = secalerts.Kind
export type SecuritySection = NonNullLists<secalerts.Section>
export type SecurityRow = NonNullLists<secalerts.Row>
export type SecurityContext = NonNullLists<secalerts.Context>
export type SecurityPull = NonNullLists<secalerts.PullContext>
export type SecuritySession = secalerts.SessionContext
export type SecurityRowState = secalerts.RowState
export type SecuritySeverity = secalerts.Severity
export type SecuritySortOrder = secalerts.SortOrder
// The repository lens (Lens repo): a card per repository (RepoCard), whose edge says whose
// move it is, its alerts counted by severity and by kind, and its fix units summed up
// (UnitSummary: what each changes, what it clears, and what is happening about it); and
// where the open alerts stand under no filter, the same in either lens (Posture).
export type SecurityLens = secalerts.Lens
export type SecurityRepoCard = NonNullLists<secalerts.RepoCard>
export type SecurityRepoEdge = secalerts.RepoEdge
export type SecurityUnit = NonNullLists<secalerts.UnitSummary>
export type SecuritySeverityCounts = secalerts.SeverityCounts
export type SecurityKindCounts = secalerts.KindCounts
export type SecurityPosture = NonNullLists<secalerts.Posture>
// A batch as the repository lens follows it: how far it has got (BatchProgress: its stage,
// its ticks, what it gave back and why, its session, and its pull request), what it did on a
// card or a row (RowBatch), and the next pass a repository offers once its pull request
// merged (NextPass).
export type SecurityBatch = NonNullLists<secalerts.BatchProgress>
export type SecurityBatchStage = secalerts.BatchStage
export type SecurityRowBatch = NonNullLists<secalerts.RowBatch>
export type SecurityReleasedUnit = secalerts.ReleasedUnit
export type SecurityNextPass = NonNullLists<secalerts.NextPass>
// SecurityTrend is how many alerts opened and closed each of the last 30 of the user's days,
// on every repository the sweep reads, the oldest first.
export type SecurityTrend = NonNullLists<secalerts.Trend>
export type SecurityTrendDay = secalerts.TrendDay
// A repository's Fix dialog: its fix units, each with its alerts and what is already
// happening about it, worst first, and how many each scope ticks (FixPlan).
export type SecurityFixPlan = NonNullLists<secalerts.FixPlan>
export type SecurityFixUnit = NonNullLists<secalerts.Unit>
// SecurityUnitAlert is one alert a fix clears, with its page on GitHub, as the Fix dialog
// and the menu of a repository's card's line (UnitAlerts) list it.
export type SecurityUnitAlert = NonNullLists<secalerts.UnitAlert>
export type SecurityFixScopes = secalerts.FixScopes
export type SecurityValidity = secalerts.Validity
export type SecurityList = secalerts.List
export type SecurityRead = secalerts.Read
export type SecurityStatus = NonNullLists<secalerts.Status>
// SecurityProgress is how far a sweep running has got, as the "security:progress" event
// says while it runs, and the status's progress for a window opened meanwhile.
export type SecurityProgress = NonNullLists<Events.CustomEvents['security:progress']>
export type SecurityPhase = SecurityProgress['phase']
export type SecurityUnreadable = NonNullLists<secalerts.Unreadable>
export type SecurityTarget = secalerts.Target
export type SecurityRelated = NonNullLists<secalerts.Related>
export type SecurityRelatedItem = NonNullLists<secalerts.RelatedItem>
export type SecurityChipInfo = NonNullLists<secalerts.Chip>
export type PromptExport = NonNullLists<prompts.ExportResult>

// A backup of the user's whole setup, in Settings: what one export wrote, what importing
// one would do under each mode, and what it did. The mode's wire value is Go's, so the
// window names it by the generated constant's name (BackupMode.ModeMerge), never by its
// value.
export type BackupSection = backup.Section
export type BackupMode = backup.Mode
export const BackupMode = backup.Mode
export type BackupChange = backup.Change
export type BackupCount = NonNullLists<backup.Count>
export type BackupItem = NonNullLists<backup.Item>
export type BackupPlan = NonNullLists<backup.Plan>
export type BackupExported = NonNullLists<backup.Exported>
export type BackupPreview = NonNullLists<backup.Preview>
export type BackupSectionPreview = NonNullLists<backup.SectionPreview>
export type BackupRequest = NonNullLists<backup.Request>
export type BackupImported = NonNullLists<backup.Imported>
export type BackupSectionResult = NonNullLists<backup.SectionResult>

export type Review = NonNullLists<review.Review>
export type ReviewAction = review.Action
export type ReviewActRequest = NonNullLists<review.ActRequest>
export type ReviewChange = NonNullLists<review.Change>
export type ReviewClosing = NonNullLists<review.Closing>
export type ReviewCheck = NonNullLists<review.Check>
export type ReviewCheckCounts = review.CheckCounts
export type ReviewCommit = NonNullLists<review.Commit>
export type YourReview = NonNullLists<review.YourReview>
export type ReviewSince = review.Since
export type ReviewUnrun = NonNullLists<review.Unrun>
export type ReviewEntry = NonNullLists<review.ReviewEntry>
export type ReviewFile = NonNullLists<review.File>
export type ReviewFilePatch = NonNullLists<review.FilePatch>
export type ReviewLineComment = NonNullLists<review.LineComment>
export type ReviewOffer = NonNullLists<review.Offer>
export type ReviewOutcome = review.Outcome
export type ReviewReadiness = NonNullLists<review.Readiness>
export type ReviewReply = NonNullLists<review.Reply>
export type ReviewReplyList = NonNullLists<review.ReplyList>
export type ReviewResult = NonNullLists<review.Result>
// The reviewer picker's: who it offers to ask for a review of a pull request (GitHub's
// suggestions first, then those who work on the repository), why GitHub suggests someone,
// and a change of who a pull request asks, with what GitHub made of it.
export type Reviewers = NonNullLists<review.Reviewers>
export type ReviewerCandidate = NonNullLists<review.ReviewerCandidate>
export type ReviewerSuggestion = review.Suggestion
export type TeamCandidate = NonNullLists<review.TeamCandidate>
export type ReviewersRequest = NonNullLists<review.ReviewersRequest>
export type ReviewersResult = NonNullLists<review.ReviewersResult>
// The assignee pickers', both sheets': whom they offer to assign (Candidates, each with why:
// AssigneeSource), who a pull request is assigned to, and a change of it, with what GitHub
// made of it. An issue's assignees are IssuePerson, and its edit IssueEditRequest.
export type AssigneeCandidates = NonNullLists<assignees.Candidates>
export type AssigneeCandidate = NonNullLists<assignees.Candidate>
export type AssigneeSource = assignees.Source
export type ReviewAssignee = NonNullLists<review.Assignee>
export type AssigneesRequest = NonNullLists<review.AssigneesRequest>
export type AssigneesResult = NonNullLists<review.AssigneesResult>
// PeopleSummary is how much the People directory holds, which Settings shows beside Forget.
export type PeopleSummary = NonNullLists<review.PeopleSummary>
export type MergeMethod = review.MergeMethod
export type PatchState = review.PatchState
export type ReadyState = review.ReadyState
export type ReplyAction = review.ReplyAction
export type DiffSide = review.Side
export type ChangeKind = review.ChangeKind
export type DependencyUpdate = NonNullLists<bump.Update>
export type UpdateLevel = bump.Level

// A security advisory as its panel shows it, its steps, and what the panel can do.
export type Advisory = NonNullLists<advisories.Advisory>
export type AdvisoryAction = advisories.Action
export type AdvisoryActRequest = NonNullLists<advisories.ActRequest>
export type AdvisoryOffer = NonNullLists<advisories.Offer>
export type AdvisoryPackage = NonNullLists<advisories.Package>
export type AdvisoryResult = NonNullLists<advisories.Result>
export type AdvisoryState = advisories.State
export type AdvisoryStep = NonNullLists<advisories.Step>
// A clone of an advisory's private fork, one picked to remove, and what became of it.
export type ForkClone = NonNullLists<forkclones.Clone>
export type ForkClonePick = NonNullLists<forkclones.Pick>
export type ForkCloneResult = NonNullLists<forkclones.Result>

export type Issue = NonNullLists<issues.Issue>
export type IssueAction = issues.Action
export type IssueActRequest = NonNullLists<issues.ActRequest>
export type IssueFix = NonNullLists<issues.Fix>
export type IssueLabel = NonNullLists<timeline.Label>
export type IssueLinked = NonNullLists<timeline.Ref>
export type IssueMilestone = NonNullLists<issues.Milestone>
export type IssueOffer = NonNullLists<issues.Offer>
export type IssueOutcome = issues.Outcome
export type IssuePerson = NonNullLists<issues.Person>
export type IssueProject = NonNullLists<issues.Project>
// PictureBot is a bot whose picture a card asks for: its login without "[bot]", as the
// inbox names it, and the picture's URL the inbox stored with its item.
export type PictureBot = NonNullLists<avatars.Bot>
export type IssueEditRequest = NonNullLists<issues.EditRequest>
export type IssueRepoLabel = NonNullLists<issues.RepoLabel>
export type IssueRepoLabels = NonNullLists<issues.RepoLabels>
export type IssueReply = NonNullLists<issues.Reply>
export type IssueResult = NonNullLists<issues.Result>
export type IssueSeen = NonNullLists<issues.Seen>
export type IssueStanding = NonNullLists<issues.Standing>
export type IssueStandingState = issues.StandingState
export type IssueStateReason = timeline.StateReason
export type IssueSubIssue = NonNullLists<issues.SubIssue>
export type IssueType = NonNullLists<issues.IssueType>
export type ChecksWord = issues.ChecksWord
export type RefState = timeline.RefState
export type ReviewWord = issues.ReviewWord

// The conversation both sheets show, an issue's and a pull request's alike: its entries
// (comments, reviews, and events), a page of them, what each is, the items they name, and
// a review's comments on lines of the diff.
export type TimelineEntry = NonNullLists<timeline.Entry>
export type TimelinePage = NonNullLists<timeline.Page>
export type TimelineKind = timeline.Kind
export type TimelineRef = NonNullLists<timeline.Ref>
export type TimelineLineComment = NonNullLists<timeline.LineComment>
export type TimelineReviewState = timeline.ReviewState
export type TimelineReaction = NonNullLists<timeline.Reaction>
export type TimelineLabel = NonNullLists<timeline.Label>

export type SensitiveCategory = NonNullLists<sensitive.Category>
export type FileCheck = NonNullLists<sensitive.Check>
export type SensitiveFile = NonNullLists<sensitive.Finding>
export type SensitiveGroup = NonNullLists<sensitive.Group>
export type SensitivePathMatch = NonNullLists<sensitive.PathMatch>
export type SensitiveLevel = sensitive.Level
export type SensitiveScope = sensitive.Scope

// AgentSession is a session the app follows. One a repository's launch started, as Deps'
// Upgrade does, has no item: its kind is '' (which the generated type, a union of the item
// kinds alone, leaves out), its number and item ID 0.
export type AgentSession = Omit<NonNullLists<sessions.Session>, 'kind'> & { kind: item.Kind | '' }
// FixPass is a fix pass, a launch of a fix prompt on a pull request, with the list its
// agent last showed; FixItem is one issue of that list, FixAmendment one line it adds to the
// description, FixSeverity how its agent rated one it left for the author, and FixVerdict
// the review the list recommends.
export type FixPass = NonNullLists<fixes.Pass>
export type FixItem = fixlist.Item
export type FixAmendment = fixlist.Amendment
export type FixSeverity = fixlist.Severity
export type FixVerdict = fixlist.Verdict
export type FixNoticeState = fixes.NoticeState
export type FixTell = fixes.Tell
export type SessionWords = NonNullLists<sessions.Words>
export type SessionUsage = NonNullLists<sessions.Usage>
export type SessionsSnapshot = Omit<NonNullLists<sessions.Snapshot>, 'sessions'> & { sessions: AgentSession[] }
export type SessionState = sessions.State
export type SessionWorktreeAction = sessions.WorktreeAction

export type Settings = NonNullLists<settings.Settings>
export type InboxOrder = NonNullLists<settings.InboxOrder>
export type WindowSize = NonNullLists<settings.WindowSize>
export type ListKey = settings.ListKey
export type ListKind = settings.ListKind
export type ListSort = settings.ListSort
export type PinnedSort = settings.PinnedSort
export type PriorityBasis = settings.PriorityBasis
export type Theme = settings.Theme
export type TextSize = settings.TextSize
export type MergeMethodSetting = settings.MergeMethod
export type ReviewTab = settings.ReviewTab
export type NotificationsTab = settings.NotificationsTab
export type ConversationOrder = settings.ConversationOrder
export type CardDensity = settings.CardDensity
export type Celebrations = settings.Celebrations
export type RefreshKind = settings.RefreshKind

// The service status check: where the services the user watches stand (GitHub, Claude,
// OpenAI), each provider's parts affected and incidents that touch them; and, from the
// settings, the catalog of what can be watched and the user's choices.
export type ServiceStatus = NonNullLists<svcstatus.Status>
export type ServiceProvider = NonNullLists<svcstatus.Provider>
export type ServiceIncident = NonNullLists<svcstatus.Incident>
export type ServiceState = svcstatus.State
export type IncidentStage = svcstatus.Stage
export type StatusConfig = NonNullLists<statusprefs.Config>
export type StatusProvider = NonNullLists<statusprefs.Provider>
export type StatusPart = NonNullLists<statusprefs.Part>
export type StatusProviderID = statusprefs.ProviderID
export type StatusPartID = statusprefs.PartID

export type SnoozeRules = NonNullLists<snooze.Rules>
export type WakeReasons = NonNullLists<snooze.Reasons>
export type WakeReview = snooze.ReviewOutcome

export type WorktreeCleanup = NonNullLists<worktrees.Cleanup>
export type LinkedItem = NonNullLists<worktrees.LinkedItem>
export type RemoveResult = NonNullLists<worktrees.RemoveResult>
export type WorktreeRepo = NonNullLists<worktrees.Repo>
export type WorktreesSnapshot = NonNullLists<worktrees.Snapshot>
// WorktreesProgress is how far the window's listing of the worktrees has got, as the
// "worktrees:progress" event says.
export type WorktreesProgress = Events.CustomEvents['worktrees:progress']
export type WorktreesPhase = WorktreesProgress['phase']
export type SweepReport = NonNullLists<worktrees.SweepReport>
export type Worktree = NonNullLists<worktrees.Worktree>
// WorktreeFile is one changed or untracked file in a worktree: git's two status letters
// and its path.
export type WorktreeFile = NonNullLists<worktrees.FileEntry>
// WorktreeDetails is what a worktree's drawer shows beyond its row, read when it first
// opens, and WorktreeCommit one of the commits on it that aren't on GitHub.
export type WorktreeDetails = NonNullLists<worktrees.Details>
export type WorktreeCommit = NonNullLists<worktrees.UnpushedCommit>
export type WorktreeBranch = NonNullLists<worktrees.Branch>
export type BranchKind = worktrees.BranchKind
export type WorktreePick = NonNullLists<worktrees.Pick>
export type MergedBranch = NonNullLists<worktrees.MergedBranch>
export type MergedPullRequest = NonNullLists<worktrees.MergedPullRequest>
export type BranchPick = NonNullLists<worktrees.BranchPick>
export type BranchResult = NonNullLists<worktrees.BranchResult>
export type BranchRules = NonNullLists<branchrules.Rules>
// RepoRule is what the user set for a repository or an org, and RepoRules every one: the
// pinned and the muted, each "owner" for an org or "owner/name" for a repository.
export type RepoRule = reporules.Rule
export type RepoRules = NonNullLists<reporules.Rules>
export type WorktreeStage = worktrees.Stage
// WorktreeLinkKind is how a worktree was linked to its pull request or issue: by its name
// or record, or by the pushed branch it is on; '' with no item.
export type WorktreeLinkKind = worktrees.LinkKind
// WorktreeCopies says how a worktree's commits that aren't on GitHub compare with the pushed
// branches' commits, and WorktreeCopyMark how one of them does: an identical copy, an edited
// one, or none.
export type WorktreeCopies = NonNullLists<worktrees.Copies>
export type WorktreeCopyMark = worktrees.CopyMark
// WorktreeCopyComparison is how the drawer's own comparison of those commits went: whether
// it ran, against which branch, and what it found.
export type WorktreeCopyComparison = NonNullLists<worktrees.CopyComparison>
export type WorktreeSession = NonNullLists<worktrees.Session>

// The bound calls, under the names the app knows them by. What each one does is the Go
// method's doc comment, which the generated service carries.

export const {
  Info: getAppInfo,
  ReportFirstPaint: reportFirstPaint,
  AgentVersions: agentVersions,
  ToolVersions: toolVersions,
  BugReportURL: bugReportURL,
  FeedbackURL: feedbackURL,
} = narrow(appinfo.Service)

export const { Gauge: getBudget, Check: checkBudget } = narrow(budget.Service)

export const {
  Snapshot: getInboxSnapshot,
  Refresh: refreshInbox,
  RefreshItem: refreshItem,
  Dismiss: dismissItem,
  Snooze: snoozeItem,
  Restore: restoreItem,
  Pin: pinItem,
  Unpin: unpinItem,
  Unassign: unassignItem,
  RemoveReviewRequest: removeReviewRequest,
  Nudge: nudgeAuthor,
  // NoteNudges records a nudge the user sent themselves on Slack or by email, from the
  // text the Nudge dialog wrote, on each pull request it asked about. It makes no request.
  NoteNudges: noteNudges,
  // MarkSeen marks the items with ids read, and MarkUnseen the one with id unread, on this
  // Mac alone. Neither tells the window the inbox changed: it reads the inbox again itself.
  MarkSeen: markItemsSeen,
  MarkUnseen: markItemUnseen,
  // ItemsByID returns the stored items among ids, listed or not, each as a list shows it,
  // newest activity first: the rows of a routine's Watching list.
  ItemsByID: itemsByID,
} = narrow(inbox.Service)

export const { List: listProfiles, Agents: listAgents, Rediscover: rediscoverProfiles } = narrow(profiles.Service)

// The user's contacts: how they reach people outside GitHub. Save and Delete return every
// contact, read back in the same transaction; Lookup returns a person's, or an unsaved one
// with GitHub's name for them.
export const {
  List: listContacts,
  Lookup: lookupContact,
  Save: saveContact,
  Delete: deleteContact,
} = narrow(people.Contacts)

// The inbox's milestones. Reached records that the inbox reached nil, in the local log, and
// says what that was worth: the streak, the count, what it unlocked, and whether confetti
// flies for it, at most once a day.
export const { Reached: reachedNil } = narrow(milestones.Service)

// The first-run setup. State says whether it shows and the step it opens on; SetStep
// remembers the step, so a quit part way through opens there again; Finish marks it done
// (and the shell then asks to allow banners, if the setup held the question), and Restart
// opens it again from Welcome. GitHub checks the GitHub CLI's sign-in, one GraphQL point;
// Terminals says which terminals are installed; Signals counts the clones that hold each
// sign the Tools step looks for, with lstat alone. Reset asks for a fresh start once the
// user typed reset: it saves a backup first, and the app quits and opens again on the
// setup, its prompts, launch defaults, and scripts brought back.
export const {
  State: getSetup,
  SetStep: setSetupStep,
  Finish: finishSetup,
  Restart: restartSetup,
  GitHub: checkGitHub,
  Terminals: listTerminals,
  Signals: setupSignals,
  Reset: resetApp,
} = narrow(setup.Service)

export const {
  Launch: launch,
  Resolve: resolveLaunch,
  ResolveItems: resolveLaunches,
  Preview: previewLaunch,
  CloneTarget: cloneTarget,
  Clone: cloneRepo,
  // CloneRepo clones a repository by its owner/name, on the user's click alone: the
  // Security tab's Clone it, on a pinned repository the inbox may never have held.
  CloneRepo: cloneRepository,
  LinkClone: linkClone,
  Resume: resumeSession,
  TakeOver: takeOverRun,
  // RunsTerminal says the terminal followed runs open in now: the launch terminal, unless
  // that one hosts launches itself (Pane), then the runs terminal it resolves to.
  RunsTerminal: runsTerminal,
} = narrow(launcher.Service)

// A repository's launch, as the Deps page's Upgrade starts one: its settings and what the
// sheet says of the repository first, its preview, and the launch itself, which makes a
// new deps-YYYYMMDD worktree from the default branch. Each checks the repository, what the
// inbox last stored of it, its clone, and the prompt for repositories again.
const launcherService = narrow(launcher.Service)
export const resolveRepoLaunch: (req: RepoLaunchRequest) => CancellablePromise<RepoResolution> =
  launcherService.ResolveRepo
export const previewRepoLaunch: (req: RepoLaunchRequest) => CancellablePromise<RepoLaunchPreview> =
  launcherService.PreviewRepo
export const { LaunchRepo: launchRepo } = launcherService

// findFailedRun asks GitHub for the workflow run a notification says failed, and what failed
// in it: two requests, sent only as the dialog that fixes one opens. The launch that follows
// names it by its key.
export const { Find: findFailedRun } = narrow(failedruns.Service)

// resolveRepoLaunches resolves several repositories' launches at once, each on its own
// launch defaults with the request's prompt and agent, and says where each one's clone is,
// or would be cloned: the Security tab's Fix dialog, before it clones or launches anything.
export const resolveRepoLaunches: (req: RepoTargetsRequest) => CancellablePromise<RepoTarget[]> =
  launcherService.ResolveRepos

// TakeOverRequest asks to take an agent's background run over: stop it while it works, and
// resume its conversation in the terminal, under its fence unless profile widens it.
export type TakeOverRequest = launcher.TakeOverRequest

// listFixes reads the fix passes the app follows, and those launched in the last week,
// newest first: each one's list as its agent last showed it, read on this Mac. tellFixAuthor
// tells the author of a pass's pull request on GitHub now, at the user's click: its comment,
// then its checklist in the description; it is Retry too, after a write that failed.
export const { Recent: listFixes, TellAuthor: tellFixAuthor } = narrow(fixes.Service)

const sessionsService = narrow(sessions.Service)

// listSessions reads the sessions the app follows, a repository's own (kind '') among them.
export const listSessions: () => CancellablePromise<SessionsSnapshot> = sessionsService.List

export const {
  Focus: focusSession,
  LastWords: sessionLastWords,
  // Usage reads how many tokens a session used from the agent's own files on this Mac:
  // known false while they report none.
  Usage: sessionUsage,
  ShowFolder: showSessionFolder,
  Forget: forgetSession,
} = sessionsService

export const {
  Open: openReview,
  Refresh: refreshReview,
  ReadAgain: readReviewAgain,
  // Rebuild builds the sheet again from what it read before, asking GitHub nothing and
  // starting no visit: after a change to a setting it follows, as Ignored workflows.
  Rebuild: rebuildReview,
  Patches: reviewPatches,
  Earlier: reviewEarlier,
  Act: actOnReview,
  Replies: reviewReplies,
  FillReply: fillReply,
  // ReviewerCandidates reads who the reviewer picker offers from what the app learned,
  // asking GitHub nothing; LearnReviewers reads the repository's recent pull requests first,
  // when a read is due (Reviewers.stale); EditReviewers asks and takes off reviewers.
  ReviewerCandidates: reviewerCandidates,
  LearnReviewers: learnReviewers,
  EditReviewers: editReviewers,
  // AssigneeCandidates reads whom the assignee picker offers from what the app learned,
  // asking GitHub nothing; LearnAssignees reads who can be assigned in the repository first,
  // when a read is due (AssigneeCandidates.stale); SearchAssignees asks GitHub only when what
  // the app holds can't answer; EditAssignees assigns and unassigns.
  AssigneeCandidates: reviewAssigneeCandidates,
  LearnAssignees: learnReviewAssignees,
  SearchAssignees: searchReviewAssignees,
  EditAssignees: editAssignees,
  // PeopleSummary counts what the app learned of who works where, and ForgetPeople forgets
  // it all, answering with what is left.
  PeopleSummary: peopleSummary,
  ForgetPeople: forgetPeople,
} = narrow(review.Service)

export const {
  Open: openIssue,
  Refresh: refreshIssue,
  ReadAgain: readIssueAgain,
  Earlier: issueEarlier,
  Act: actOnIssue,
  Replies: issueReplies,
  FillReply: fillIssueReply,
  Labels: issueLabels,
  AssigneeCandidates: issueAssigneeCandidates,
  LearnAssignees: learnIssueAssignees,
  SearchAssignees: searchIssueAssignees,
  Edit: editIssue,
  Avatars: issueAvatars,
} = narrow(issues.Service)

// The security advisory a pull request on its private fork fixes, by the fork's name:
// openAdvisory serves what was last read, refreshAdvisory reads GitHub unless it just did,
// and readAdvisoryAgain always. One whose fix merged keeps a card in the inbox until it is
// published (InboxItem.finish).
export const {
  Open: openAdvisory,
  Refresh: refreshAdvisory,
  ReadAgain: readAdvisoryAgain,
  Act: actOnAdvisory,
} = narrow(advisories.Service)

// The clones of advisories' private forks: foundForkClones lists them at no request, and
// judgeForkClones reads each and its advisory, for the dialog that removes those picked
// (removeForkClones), to the Trash.
export const { Found: foundForkClones, List: judgeForkClones, Remove: removeForkClones } = narrow(forkclones.Service)

// The inbox cards' pictures: people's by login, and bots' by the URL GitHub gave for each,
// answered as data: URLs keyed by the login, and a bot's by its login with "[bot]" after it.
export const { PicturesFor: cardPictures } = narrow(avatars.Service)

export const {
  List: listPrompts,
  Create: createPrompt,
  Update: updatePrompt,
  Delete: deletePrompt,
  Duplicate: duplicatePrompt,
  Reset: resetPrompt,
  Check: checkPrompt,
  Variables: listPromptVariables,
  Defaults: getDefaultPrompts,
  SetDefault: setDefaultPrompt,
  SetReplyDefault: setReplyDefault,
  SetSlotDefault: setSlotDefault,
  SetAlertDefault: setAlertDefault,
  Export: exportPrompts,
  Backups: listPromptBackups,
  PreviewImport: previewPromptImport,
  Import: importPrompts,
} = narrow(prompts.Service)

// The Security tab's alerts as it shows them, read from what its sweeps stored and empty
// while it is off, which the prompt editor previews a prompt for security alerts with too,
// and read again only if they changed since a version the window holds (CardsIfChanged), or
// in a lens the tab doesn't keep, for a card asked for elsewhere and the prompt editor's
// alerts, never keeping it (CardsIn);
// the sweep's status, and Check now, which sweeps at once; Refresh, which reads one card's
// alerts again on its repositories alone, returning the view; the user's own triage, on this
// Mac alone, each returning the view; the order and the lens kept across launches, each
// returning the view in it; the page's warnings hidden on this Mac, returning the status;
// the inbox's pull requests that relate to an alert, for their chip; the trend, how many
// alerts opened and closed each of the last 30 days, a read of its own, never the view's;
// a repository's fix units, for its Fix dialog (RepoFixPlan); and one fix's alerts in a list,
// each with its page, for the menu a repository's card's line opens (UnitAlerts). None writes
// to GitHub.
export const {
  Cards: securityCards,
  CardsIfChanged: securityCardsIfChanged,
  CardsIn: securityCardsIn,
  Status: securityStatus,
  CheckNow: checkSecurityNow,
  Refresh: refreshSecurityCard,
  Snooze: snoozeSecurity,
  Dismiss: dismissSecurity,
  Restore: restoreSecurity,
  SetSortOrder: setSecuritySortOrder,
  SetLens: setSecurityLens,
  SetWarningsHidden: setSecurityWarningsHidden,
  Related: securityRelated,
  Trend: securityTrend,
  RepoFixPlan: repoFixPlan,
  UnitAlerts: securityUnitAlerts,
} = narrow(secalerts.Service)

export const { Export: exportBackup, Preview: previewBackup, Import: importBackup } = narrow(backup.Service)

export const {
  List: listLaunchDefaults,
  Check: checkLaunchDefaults,
  Save: saveLaunchDefaults,
  Remove: removeLaunchDefaults,
  Targets: listLaunchTargets,
} = narrow(launchdefaults.Service)

// The settings setters store one change and return every setting as stored after it.
export const {
  Get: getSettings,
  SetTerminal: setTerminal,
  SetRunsTerminal: setRunsTerminal,
  SetCloneRoot: setCloneRoot,
  AddCloneLocations: addCloneLocations,
  RemoveCloneLocation: removeCloneLocation,
  PreviewCloneLocation: previewCloneLocation,
  CheckCloneLocations: checkCloneLocations,
  SuggestCloneRoots: suggestCloneRoots,
  CreateCloneRoot: createCloneRoot,
  SetDefaultAgent: setDefaultAgent,
  SetDefaultProfile: setDefaultProfile,
  SetWorktreeDefault: setWorktreeDefault,
  SetWorktreeAutoCleanup: setWorktreeAutoCleanup,
  SetWorktreeReviewCleanup: setWorktreeReviewCleanup,
  SetPullAfterMerge: setPullAfterMerge,
  SetFollowSessions: setFollowSessions,
  SetPaneAddsClones: setPaneAddsClones,
  SetPaneShowsItem: setPaneShowsItem,
  SetCodexEffort: setCodexEffort,
  SetCodexFast: setCodexFast,
  SetClaudeAPIKey: setClaudeAPIKey,
  SetCodexAPIKey: setCodexAPIKey,
  SetMenuBar: setMenuBar,
  SetNotificationBanner: setNotificationBanner,
  SetSnoozeDays: setSnoozeDays,
  SetSnoozeWake: setSnoozeWake,
  SetTrustedBots: setTrustedBots,
  ResetTrustedBots: resetTrustedBots,
  SetSensitiveScope: setSensitiveScope,
  SetSensitiveCategory: setSensitiveCategory,
  SetSensitivePatterns: setSensitivePatterns,
  MatchSensitivePath: matchSensitivePath,
  Theme: getTheme,
  SetTheme: setTheme,
  SetTextSize: setTextSize,
  SetCelebrations: setCelebrations,
  SetToastSeconds: setToastSeconds,
  CollapsedSections: getCollapsedSections,
  SetSectionCollapsed: setSectionCollapsed,
  PinnedCollapsed: getPinnedCollapsed,
  SetPinnedCollapsed: setPinnedCollapsed,
  SetProjectsTipDismissed: setProjectsTipDismissed,
  SetReviewTab: setReviewTab,
  SetNotificationsTab: setNotificationsTab,
  SetConversationOrder: setConversationOrder,
  InboxOrder: getInboxOrder,
  SetListSort: setListSort,
  SetListKind: setListKind,
  SetStatusOrder: setStatusOrder,
  SetPinnedSort: setPinnedSort,
  SetPriorityBasis: setPriorityBasis,
  SetHiddenLabels: setHiddenLabels,
  SetCardAvatars: setCardAvatars,
  SetCardDensity: setCardDensity,
  SetCardUnread: setCardUnread,
  SetIgnoredWorkflows: setIgnoredWorkflows,
  SetMergeBotsOn: setMergeBotsOn,
  SetMergeBots: setMergeBots,
  SetBranchRules: setBranchRules,
  SetRepoRule: setRepoRule,
  SetMergeMethod: setMergeMethod,
  SetBypassOwn: setBypassOwn,
  SetNudgeAfterHours: setNudgeAfterHours,
  SetNudgeSnooze: setNudgeSnooze,
  SetFixTellAuthor: setFixTellAuthor,
  SetConfirmPosts: setConfirmPosts,
  SetIntegrationEnabled: setIntegrationEnabled,
  SetIntegrationPath: setIntegrationPath,
  SetRunsIn: setRunsIn,
  SetOfferAfterMerge: setOfferAfterMerge,
  SetScriptSources: setScriptSources,
  SetIntegrationsAnnounced: setIntegrationsAnnounced,
  HideToolUpdate: hideToolUpdate,
  SetScriptsLastPage: setScriptsLastPage,
  SetScriptsLastRepo: setScriptsLastRepo,
  SetScriptsSectionOpen: setScriptsSectionOpen,
  SetShowRuns: setShowRuns,
  SetReleaseSort: setReleaseSort,
  SetDepsSort: setDepsSort,
  SetRefreshInterval: setRefreshInterval,
  SetWatchPushes: setWatchPushes,
  SetStatusProvider: setStatusProvider,
  SetStatusPart: setStatusPart,
  SetGitHubNotificationSwitch: setGitHubNotificationSwitch,
  SetGitHubNotificationTrigger: setGitHubNotificationTrigger,
  SetGitHubNotificationAction: setGitHubNotificationAction,
  SetUpdateMode: setUpdateMode,
  SetSecurityEnabled: setSecurityEnabled,
  SetSecurityGenericSecrets: setSecurityGenericSecrets,
  SetSecuritySweepInterval: setSecuritySweepInterval,
  SetAutopilotEnabled: setAutopilotEnabled,
  SetAutopilotPaused: setAutopilotPaused,
  SetAutopilotDefaultMode: setAutopilotDefaultMode,
  SetAutopilotAgentsAtOnce: setAutopilotAgentsAtOnce,
  SetAutopilotRunsPerDay: setAutopilotRunsPerDay,
  SetAutopilotActionsPerDay: setAutopilotActionsPerDay,
  SetAutopilotActionsPerHour: setAutopilotActionsPerHour,
  SetAutopilotDailyCap: setAutopilotDailyCap,
  SetAutopilotKeepAwake: setAutopilotKeepAwake,
  SetAutopilotHoldOnOutage: setAutopilotHoldOnOutage,
  SetAutopilotCatchUpHours: setAutopilotCatchUpHours,
  SetAutopilotHistoryDays: setAutopilotHistoryDays,
  SetAutopilotLogDays: setAutopilotLogDays,
  SetAutopilotMergePastRules: setAutopilotMergePastRules,
} = narrow(settings.Service)

// The tools the app finds, installs, and runs for the user. List never waits for a
// detection, and a "tools:updated" event follows each one that ends, and each step of an
// install, so the window reads the list again. An install blocks until it is done; Trash
// and Reveal take only a copy the last detection found.
export const {
  List: listIntegrations,
  CheckAgain: checkIntegrationsAgain,
  Install: installIntegration,
  Update: updateIntegration,
  Reinstall: reinstallIntegration,
  Trash: trashToolCopy,
  Reveal: revealToolCopy,
} = narrow(integrations.Service)

// The runs: releases, hooks actions, checks, and scripts, in the app or in the user's
// terminal, newest first. A "scriptruns:updated" event follows each start, end, or change
// of status, never output: the window reads a live run's output by polling Output from
// where it left off. Stop works only on a run going in the app; Run again never on a
// release. ShowInTerminal brings forward the tab a run going in the terminal runs in, in the
// terminal it opened in (the run's terminal); OpenInTerminal opens a new one in its folder.
// QuitAnyway answers the "app:quitRequested" question: stop the runs and quit;
// LetThemFinish quits and lets the agents' runs that can outlive the quit go on
// (outlivesQuit), stopping every other run; KeepRunning its last answer, which also forgets
// the copy a move asked to open at the quit.
export const {
  Runs: listScriptRuns,
  Run: getScriptRun,
  Output: scriptRunOutput,
  Stop: stopScriptRun,
  RunAgain: runScriptAgain,
  OpenInTerminal: openScriptRunInTerminal,
  ShowInTerminal: showScriptRunInTerminal,
  ShowLog: showScriptRunLog,
  MarkSeen: markScriptRunSeen,
  ClearHistory: clearScriptRunHistory,
  QuitAnyway: quitAnyway,
  LetThemFinish: letThemFinish,
  KeepRunning: keepRunning,
} = narrow(scriptrun.Service)

// Releases: the repositories the Release page lists (kept however old unless refresh
// is set; "releases:progress" events say how far a read of GitHub has got, and a
// "releases:updated" event follows each new list; after a restart, the list kept from the
// last start comes at once, marked kept, while it is read again behind it), a release's sheet as Decide
// works it out, the release itself, which returns its run's ID, the result a release's
// run recorded once it was verified, and whether a merge in the review sheet offers one.
// Only Candidates, Prepare with refresh, and Prepare after its facts are two minutes old
// ask GitHub; OfferAfterMerge never does. OpenTerminal opens the terminal chosen for launches
// in a clone, for a check's fix, and runs nothing there.
export const {
  Candidates: listReleaseCandidates,
  Prepare: prepareRelease,
  Start: startRelease,
  ReleaseResult: getReleaseResult,
  OfferAfterMerge: offerReleaseAfterMerge,
  OfferFor: offerReleaseOf,
  OpenTerminal: openReleaseTerminal,
} = narrow(release.Service)

// Hooks: the clones the Hooks page lists (the last scan, kept five minutes unless refresh
// is set; a "hooks:updated" event follows each scan, and each action or checks run that
// lets go of its clone), go-pre-commit's actions and checks in one clone, each returning
// its run's ID, Install and update all, which returns once every clone's run has ended,
// and the result each run recorded. OpenTerminal opens the terminal chosen for launches in
// a clone and runs nothing there; ShowConfig shows a clone's config in Finder. Nothing
// here asks GitHub.
const hooksService = narrow(hooks.Service)

// ActionCall is a hooks action as the window asks for it: where it runs may be left to the
// setting (HookActionRequest).
type ActionCall = (req: HookActionRequest) => CancellablePromise<number>

export const {
  ActionResult: getHookActionResult,
  OpenTerminal: openHooksTerminal,
  ShowConfig: showHooksConfig,
} = hooksService

// The calls whose requests or results the hooks types above widen, typed with them.
export const listHooks: (refresh: boolean) => CancellablePromise<HooksList> = hooksService.Repos
export const installHook = hooksService.Install as ActionCall
export const updateHook = hooksService.Update as ActionCall
export const reinstallHook = hooksService.Reinstall as ActionCall
export const replaceHook = hooksService.Replace as ActionCall
export const uninstallHook = hooksService.Uninstall as ActionCall
export const runChecks = hooksService.RunChecks as (req: HookChecksRequest) => CancellablePromise<number>
export const installAllHooks: (dirs: string[] | null) => CancellablePromise<HookInstallAllResult> =
  hooksService.InstallAll
export const getChecksResult: (runID: number) => CancellablePromise<HookChecksResult> = hooksService.ChecksResult

// Deps: the clones the Deps page lists (the last read, kept five minutes while the
// locations and the pinned and muted repositories stay as they were and no clone moved,
// which "clones:updated" says; "manifests:progress" events say how far a read has got, and
// an unchanged clone costs two rev-parses). refresh reads them again now, and first asks
// GitHub, in one query, where every clone's branches are, and fetches those behind. OpenTerminal opens the terminal chosen for launches in a clone and runs
// nothing there; Reveal shows one of a clone's go.mod, package.json, or lockfile files in
// Finder. MarkChecked records that the user checked a repository's dependencies now, so its
// clones age from then, and ClearChecked forgets it; each takes "owner/name", reads no
// clone, and returns the page as last read with the checks on it. Nothing but refresh asks
// GitHub, and nothing asks a package registry.
export const {
  List: listManifests,
  OpenTerminal: openManifestsTerminal,
  Reveal: revealManifest,
  MarkChecked: markDepsChecked,
  ClearChecked: clearDepsChecked,
} = narrow(manifests.Service)

// Repo scripts: the clones the page's picker lists, the ones a script ran in most recently
// first; one clone's scripts, the user's own whose scope includes it, then its t3.json,
// its .vscode/tasks.json, and magex (refresh lists magex's built-ins again); and a run of
// one of them, which returns its run's ID. The user's own scripts are saved (a new one
// with ID 0, at the end), deleted, duplicated right after the original, and moved past the
// nearest script shown in the clone named (all of them for ''); RepoNames lists the
// clones' GitHub repositories, owner/name, which a script for chosen repositories picks
// from; cancelling it stops the reads still to start. BranchStatus says whether the
// clone's branch is behind the branch it follows on origin (origin's answer, one
// ls-remote, kept five minutes unless refresh is set; never a fetch), and Pull
// fast-forwards it, git's fast-forward-only pull, returning its run's ID; PullBranch does
// the same for a caller that knows the branch the clone is on, as a Deps row does; a
// "scriptruns:updated" event follows its end, and "clones:updated" one. Nothing here runs anything in a clone but the
// run the user asked for, and nothing asks GitHub's API.
const scriptsService = narrow(scripts.Service)

export const {
  Repos: listScriptRepos,
  RepoNames: listScriptRepoNames,
  Delete: deleteUserScript,
  Move: moveUserScript,
  BranchStatus: getBranchStatus,
  Pull: pullBranch,
  PullBranch: pullCloneBranch,
} = scriptsService

// The calls whose user scripts the types above widen with '' for the setting's place.
export const listRepoScripts: (dir: string, refresh: boolean) => CancellablePromise<RepoScripts> = scriptsService.List
export const saveUserScript = scriptsService.Save as (script: UserScript) => CancellablePromise<UserScript>
export const duplicateUserScript: (id: number) => CancellablePromise<UserScript> = scriptsService.Duplicate

// questionFields are the fields every ScriptQuestion holds, each a string.
const questionFields = ['ref', 'name', 'source', 'command', 'trust', 'trusted', 'trustNote', 'sha256'] as const

// refusal reads what a failed call's cause carries beside its message: the backend's words
// for the user, and the question to ask, or null when it holds none.
function refusal(err: unknown): { question: ScriptQuestion; message: string } | null {
  const cause = causeOf(err)
  const detail = cause?.detail

  if (cause === null || typeof detail !== 'object' || detail === null) {
    return null
  }

  const fields = detail as Record<string, unknown>

  if (!questionFields.every((f) => typeof fields[f] === 'string')) {
    return null
  }

  return { question: detail as ScriptQuestion, message: cause.message }
}

// runScript asks to run a script in its clone. It resolves with the run's ID once it
// started, or, for a command from the repository's files the user hasn't confirmed as it
// is now, with the question the refusal carries (the error's detail), for the window to
// ask; any other failure rejects.
export function runScript(req: ScriptRunRequest): CancellablePromise<ScriptStart> {
  const run = scriptsService.Run as (req: ScriptRunRequest) => CancellablePromise<number>

  return run(req).then(
    (id): ScriptStart => ({ started: true, id }),
    (err: unknown): ScriptStart => {
      const held = refusal(err)

      if (held === null) {
        throw err
      }

      return { started: false, ...held }
    },
  )
}

export const {
  List: listWorktrees,
  Details: worktreeDetails,
  OpenTerminal: openWorktreeTerminal,
  Reveal: revealWorktree,
  Remove: removeWorktree,
  ForceRemove: forceRemoveWorktree,
  RemoveAllClean: removeAllCleanWorktrees,
  Prune: pruneWorktrees,
  Unlock: unlockWorktree,
  StopDetached: stopDetached,
  CleanUp: cleanUpWorktree,
  CleanUpFinished: cleanUpFinishedWorktrees,
  MergedBranches: mergedBranches,
  DeleteBranches: deleteBranches,
  Sweep: sweepWorktrees,
  LastSweep: lastWorktreeSweep,
  RecentCleanups: recentCleanups,
  ClearCleanups: clearCleanups,
} = narrow(worktrees.Service)

// The user's GitHub notifications. Snapshot reads what the app mirrors from the database
// alone and never asks GitHub, and List every thread it mirrors, read and unread, for the
// Notifications page; CheckNow runs a pass now, once any pass under way has ended, and
// returns the Snapshot after it. A pass also sends the clears that are due, once the user
// turned clearing on. A "ghthreads:updated" event follows each pass that changed what
// Snapshot or List shows.
//
// Keep takes back queued clears, the toast's Undo, and MarkDone and MarkRead mark threads
// done or read on GitHub at the user's click in the panel, whatever their subject. Each
// returns the Snapshot.
//
// StartBulkDone marks a backlog done (Mark all done): every notification older than an
// age, in the repositories chosen or all of them, past the newest 1,000 the app mirrors
// too, one at a time in the background, which carries on after a restart. StopBulkDone
// stops it, and DismissBulkDone forgets how the last one ended. Each returns the Snapshot,
// whose bulkDone says how the job stands; a "ghthreads:bulk" event follows each
// notification it marks, with its counts.
const githubThreads = narrow(ghthreads.Service)

export const githubThreadsSnapshot: () => CancellablePromise<GitHubThreadsSnapshot> = githubThreads.Snapshot
export const githubThreadsList: () => CancellablePromise<GitHubThreadList> = githubThreads.List
export const checkGitHubThreadsNow: () => CancellablePromise<GitHubThreadsSnapshot> = githubThreads.CheckNow
export const keepGitHubThreads: (clearIDs: number[]) => CancellablePromise<GitHubThreadsSnapshot> = githubThreads.Keep
export const markGitHubThreadsDone: (threadIDs: number[]) => CancellablePromise<GitHubThreadsSnapshot> =
  githubThreads.MarkDone
export const markGitHubThreadsRead: (threadIDs: number[]) => CancellablePromise<GitHubThreadsSnapshot> =
  githubThreads.MarkRead
export const startGitHubBulkDone: (req: GitHubBulkRequest) => CancellablePromise<GitHubThreadsSnapshot> =
  githubThreads.StartBulkDone
export const stopGitHubBulkDone: () => CancellablePromise<GitHubThreadsSnapshot> = githubThreads.StopBulkDone
export const dismissGitHubBulkDone: () => CancellablePromise<GitHubThreadsSnapshot> = githubThreads.DismissBulkDone

// The status pages of the services the user watches. Status judges each provider's last
// reading against what the user watches now, reading nothing from the network itself, so
// a change of the ticked parts shows at once; a provider not watched, or every one while
// the check is off, is off. CheckNow reads again each page watched that it didn't read
// moments ago. A failed check keeps the last reading and says why in its provider's error.
// A "servicestatus:updated" event follows each pass, and each change of what is watched.
const serviceStatus = narrow(svcstatus.Service)

export const { Status: getServiceStatus, CheckNow: checkServiceStatus } = serviceStatus

// Autopilot, the Autopilot tab's. Glance is Autopilot at a glance, which the tab counts;
// List the routines, each marked when it belongs to another account or is broken, with
// its figures; RoutineNames every routine's name, a deleted one's too, for the marks; Engine
// what the engine last did, and whether this copy runs it. Activity is a page of what the
// routines did before a match (0 for the newest), by day, and ActivityFrom what they did
// from a match on and before another (0 for the newest), a stretch of the pages loaded read
// again; ItemHistory one item's, which its
// ⚡ chip opens; LatestMatches each item's newest match, which the chip says, and Upcoming
// the routines that will run on each item by themselves, from the engine's memory, which
// the chip says before they do. Watching lists
// the items a routine watches, which the inbox's ItemsByID turns into rows. Matching counts
// what a routine matches now that it has no record of, the question SetEnabled and SetMode
// take the answer to (current). Undo, TryAgain, LeaveAlone, LetActAgain, and ClearHistory are commands
// the engine applies. Every read is of the database alone, and an "autopilot:updated" event
// follows each change, at most four times a second.
//
// The builder's: Catalog is everything it renders; Suggest what the stored items offer its
// pickers; Describe a draft read as it is edited, asking GitHub nothing (its sentence, its
// problems, its warnings); Test a draft tried on its items now, which reads its searches
// unless a test read them within the minute; and Save stores a draft, taking the answer to
// the question about current matches as its current.
const autopilotService = narrow(autopilot.Service)

export const {
  Glance: getAutopilotGlance,
  RoutineNames: routineNames,
  PreviewRun: previewRoutineRun,
  Delete: deleteRoutine,
  Matching: routineMatching,
  MatchStored: routineMatchStored,
  Watching: routineWatching,
  Engine: getAutopilotEngine,
  Undo: undoAutopilot,
  LeaveAlone: leaveItemAlone,
  LetActAgain: letRoutineActAgain,
  ClearHistory: clearAutopilotHistory,
  Catalog: getAutopilotCatalog,
  Suggest: suggestForRoutines,
  Describe: describeRoutine,
  Test: testRoutine,
  RunsToday: autopilotRunsToday,
  StopRun: stopAutopilotRun,
  StopAll: stopAllAutopilotRuns,
  RunBySession: autopilotRunBySession,
  RunDiff: autopilotRunDiff,
  RunEvents: autopilotRunEvents,
  RunEventsBefore: autopilotRunEventsBefore,
} = autopilotService

// The run view's reads: RunView is a run and its match; RunEvents its timeline after an
// event, from memory while it works, else its log's last page, with how it came out; and
// RunEventsBefore the page of its log before an offset (a page's before), as a long
// timeline pages back. RunBySession is the run a session is, 0 for none, which its Watch
// opens; RunDiff its worktree's changes since it started, read-only.
export const autopilotRunView = autopilotService.RunView as (id: number) => CancellablePromise<AutopilotRunView>

// The agents' runs: Working lists those going, each with how far it has got (the starts
// queued are Needs you's); an "autopilot:run" event follows a run's new events, a few times
// a second at most, and "autopilot:updated" each change of the ledger. StopRun stops one at
// once, never queued behind the engine, and StopAll every agent's run, leaving the scripts'
// runs alone.
export const autopilotWorking = autopilotService.Working

export const saveRoutine = autopilotService.Save as (d: AutopilotDraft) => CancellablePromise<AutopilotRoutine>

// Describe it: the Autopilot tab's conversation with Claude Code. Status says whether a
// turn can run now (and why not, with the fix), with which agent; Agent and SetAgent are
// the agent new conversations start with (Settings → Autopilot); Conversation is the
// current one (ID '' for none) and NewConversation starts another; Send sends a message as
// the next turn and returns at once with it running, which "describeit:updated" follows,
// with Events the turn's events after a sequence number, as a run's are; Stop stops it.
// Proposals are the cards from the user's own Claude Code ("describeit:proposals" says when
// they change); Settle records what the user did with one part of a card, and
// DiscardProposal discards every part left. Plugins, InstallPlugin, and RemovePlugin are the
// plugin for the user's own Claude Code, per profile. A card applies through the bindings the
// builder, Prompts, and Settings already use: nothing here writes the setup.
const describeItService = narrow(describeit.Service)

export const {
  Status: describeItStatus,
  Agent: describeItAgent,
  SetAgent: setDescribeItAgent,
  Conversation: describeItConversation,
  NewConversation: newDescribeItConversation,
  Send: sendToDescribeIt,
  Stop: stopDescribeIt,
  Events: describeItEvents,
  Proposals: describeItProposals,
  Settle: settleDescribeItCard,
  DiscardProposal: discardDescribeItProposal,
  Plugins: describeItPlugins,
  InstallPlugin: installDescribeItPlugin,
  RemovePlugin: removeDescribeItPlugin,
} = describeItService

// The calls whose results hold routines or matches, typed with the values the generated
// unions leave out (AutopilotRoutine, AutopilotMatch).
export const listRoutines = autopilotService.List as () => CancellablePromise<AutopilotRoutine[]>
export const duplicateRoutine = autopilotService.Duplicate as (id: number) => CancellablePromise<AutopilotRoutine>
export const setRoutineEnabled = autopilotService.SetEnabled as (
  id: number,
  on: boolean,
  current: AutopilotCurrent,
) => CancellablePromise<AutopilotRoutine>
export const setRoutineMode = autopilotService.SetMode as (
  id: number,
  mode: AutopilotMode,
  current: AutopilotCurrent,
) => CancellablePromise<AutopilotRoutine>
export const autopilotActivity = autopilotService.Activity as (
  before: number,
  limit: number,
) => CancellablePromise<AutopilotActivityPage>
export const autopilotActivityFrom = autopilotService.ActivityFrom as (
  from: number,
  before: number,
  limit: number,
) => CancellablePromise<AutopilotActivityPage>
export const autopilotItemHistory = autopilotService.ItemHistory as (id: number) => CancellablePromise<AutopilotHistory>
export const latestAutopilotMatches = autopilotService.LatestMatches as (
  ids: number[] | null,
) => CancellablePromise<AutopilotMatch[]>
export const upcomingAutopilotRuns = autopilotService.Upcoming as (
  ids: number[] | null,
) => CancellablePromise<AutopilotUpcoming[]>
export const tryRoutineAgain = autopilotService.TryAgain as (
  id: number,
  itemID: number,
) => CancellablePromise<AutopilotMatch[]>

// What waits for the user, and what a routine needs on this Mac. NeedsYou lists the open
// matches that haven't started, real ones alone, newest first: those waiting for the
// user's OK (a hold's with the hold itself), those that can't start until something on
// this Mac is fixed, and those that start by themselves. Approve gives the OK, which for a
// hold confirms exactly the hold shown; Skip closes one as the user skipped it. Readiness
// is this Mac's readiness as the checks last found it, and CheckReadiness runs every check
// again now (asking GitHub, one point) and wakes the engine. runRoutineNow (below) runs a
// routine on an item now, from its menu. Explain says why a routine did or didn't act on
// an item. PreviewRun plans a draft's agent step on an item, as it would start, and starts
// nothing.
export const autopilotNeedsYou = autopilotService.NeedsYou as () => CancellablePromise<AutopilotMatch[]>
export const approveMatches = autopilotService.Approve as (ids: number[] | null) => CancellablePromise<AutopilotMatch[]>
// postReviewAsComment gives the OK to a match waiting at Post the agent's review, posting the
// review as a comment whatever its verdict.
export const postReviewAsComment = autopilotService.PostAsComment as (
  id: number,
) => CancellablePromise<AutopilotMatch[]>
export const skipMatch = autopilotService.Skip as (id: number) => CancellablePromise<AutopilotMatch>
export const getAutopilotReadiness = autopilotService.Readiness as () => CancellablePromise<AutopilotReadiness>
export const checkAutopilotReadiness = autopilotService.CheckReadiness as () => CancellablePromise<AutopilotReadiness>

// RunNowAnswer is how running a routine on an item now ended: it ran, with the match it
// recorded; or it was refused because the routine doesn't match the item, with the
// backend's words for why, for the window to offer Run anyway.
export type RunNowAnswer = { ran: true; match: AutopilotMatch } | { ran: false; notMatching: string }

// notMatchingOf reads the backend's words for a run refused because the routine doesn't
// match the item, whose detail Go sends as {"code": "noMatch"} (autopilot.RefusalDetail).
// It returns null for any other failure: words alone are never read as that refusal.
function notMatchingOf(err: unknown): string | null {
  const cause = causeOf(err)
  const detail = cause?.detail

  if (cause === null || typeof detail !== 'object' || detail === null || !('code' in detail)) {
    return null
  }

  return detail.code === 'noMatch' ? cause.message : null
}

// runRoutineNow runs a routine on an item now, from its menu: only on an item its
// conditions match, unless anyway, which the user chose knowing why it doesn't. On an item
// it doesn't match it resolves refused, with why, so the window offers Run anyway without
// asking anything more; any other failure rejects with the backend's words.
export function runRoutineNow(id: number, itemID: number, anyway: boolean): CancellablePromise<RunNowAnswer> {
  const run = autopilotService.RunNow as (
    id: number,
    itemID: number,
    anyway: boolean,
  ) => CancellablePromise<AutopilotMatch>

  return run(id, itemID, anyway).then(
    (match): RunNowAnswer => ({ ran: true, match }),
    (err: unknown): RunNowAnswer => {
      const why = notMatchingOf(err)

      if (why === null) {
        throw err
      }

      return { ran: false, notMatching: why }
    },
  )
}

export const explainRoutine = autopilotService.Explain as (
  id: number,
  itemID: number,
) => CancellablePromise<AutopilotExplanation>

// A GitHub step's own OKs. Approve, for a GitHub action offered with warnings, accepts
// exactly the warnings shown; ApproveBacklog is Run on them, for every match of a routine
// waiting as a backlog over its first pass's cap, and SkipBacklog is Skip them, for the
// matches the backlog's card showed, at once, leaving any recorded since. PreviewActions says
// what a draft's GitHub actions would send to an item, built and not sent: the exact
// comment, or the labels.
export const approveAutopilotBacklog = autopilotService.ApproveBacklog as (
  routineID: number,
) => CancellablePromise<AutopilotMatch[]>
export const skipAutopilotBacklog = autopilotService.SkipBacklog as (
  routineID: number,
  ids: number[],
) => CancellablePromise<AutopilotMatch[]>
export const previewAutopilotActions = autopilotService.PreviewActions as (
  d: AutopilotDraft,
  itemID: number,
) => CancellablePromise<AutopilotActionPreview[]>

// Easy mode. Templates lists the gallery, the suggested first, reading only what this Mac
// has; FromItem fills a new routine in from a stored item, saving nothing; DraftReadiness
// checks what an unsaved draft needs on this Mac, never asking GitHub; DeclineGraduate is
// Not now to putting a routine on Autopilot, which changes no mode. Export writes routines,
// and the prompts they run by nickname when asked, to a file the user chose; PreviewImport
// reads one and says what importing it would do, and Import brings it in, its routines off,
// after the prompts no prompt here has the nickname of, refusing a file that changed since
// its preview. AddStarter adds a starter prompt the user deleted to the library again, as a
// template that runs it offers.
export const {
  Templates: listTemplates,
  FromItem: routineFromItem,
  Export: exportRoutines,
  PreviewImport: previewRoutineImport,
  Import: importRoutines,
} = autopilotService
export const draftReadiness = autopilotService.DraftReadiness as (
  d: AutopilotDraft,
) => CancellablePromise<AutopilotRoutineReady>
export const declineGraduate = autopilotService.DeclineGraduate as (id: number) => CancellablePromise<AutopilotRoutine>
export const { AddStarter: addStarterPrompt } = narrow(prompts.Service)

// Schedules, the script step, and a routine's week. MyScripts lists the user's own Repo
// scripts, which Run one of my scripts picks from, each with whether it asks before each
// run. RunOnMatches runs a saved routine now on the items a Test offered it on (runsNow),
// once the user confirmed the list, each with the user's OK, and says what it did. Stats
// is what a routine's runs did over the last seven days, its This week: the dollars an
// estimate, which a subscription's sign-in reports as what the API would charge.
export type AutopilotMyScript = NonNullLists<autopilot.MyScript>
export type AutopilotRanOn = Omit<NonNullLists<autopilot.RanOn>, 'matches'> & { matches: AutopilotMatch[] }
export type AutopilotStats = NonNullLists<autopilot.RoutineStats>
export type AutopilotScheduleStyle = autopilotcatalog.ScheduleStyle
export const { MyScripts: autopilotMyScripts, Stats: routineStats } = autopilotService
export const runOnMatches = autopilotService.RunOnMatches as (
  id: number,
  items: number[] | null,
) => CancellablePromise<AutopilotRanOn>

// The notification history. MarkAllRead marks every entry read (Mark all done), and
// MarkRead and MarkUnread the entries with the ids given; opening the history marks
// nothing. Clear forgets them all. A "notifications:updated" event follows each change.
const notifications = narrow(notify.Service)

export const {
  MarkAllRead: markAllNotificationsRead,
  MarkRead: markNotificationsRead,
  MarkUnread: markNotificationsUnread,
  Clear: clearNotifications,
  BannerStatus: notificationBannerStatus,
  SendTest: sendTestNotification,
} = notifications

// The app's own updates. Status reads where the update stands, from memory and the stored
// state alone, never the network; CheckForUpdates checks now, in every mode, and returns the
// status, whose lastError tells a check that failed (the call itself succeeds); HideBanner
// is the banner's Later, for a day, and ShowBanner lifts it, as a click on the update's
// notification does; AckUpdated forgets the version this launch updated to, once the window
// has said so; ShowInstallLog shows the log of an update that didn't install in Finder. An
// "updates:updated" event follows every change, a download's progress included, and
// "updates:restart" asks the window to restart to update (restartToUpdate in
// lib/useUpdate.ts), as the menu bar's Restart to Update does. downloadUpdate and
// restartToUpdateNow, below, read what their refusals carry.
//
// Where the app can't update itself (status.location.movable), MoveToApplications copies it
// into Applications, checks the copy, and quits the normal way, which asks first while runs
// go, opening the copy once it has; with a copy there already it replaces nothing and says
// so (exists), and OpenInApplications opens that one the same way. ShowAppInFinder shows the
// copy the user opened, which a move leaves where it is. A failure rejects with the
// backend's words, and nothing has changed.
export const {
  Status: getUpdateStatus,
  CheckNow: checkForUpdates,
  HideBanner: hideUpdateBanner,
  ShowBanner: showUpdateBanner,
  AckUpdated: ackUpdated,
  ShowInstallLog: showInstallLog,
  MoveToApplications: moveToApplications,
  OpenInApplications: openInApplications,
  ShowAppInFinder: showAppInFinder,
} = narrow(update.Service)

// RunGoing is a run going in the app that restarting to update would stop, as Go's
// update.Run names it: its id, kind, and title, its repository ("owner/name", or '') and
// folder (with ~ for home), why it can't be stopped right now, or '', and whether it carries
// on through the restart, as an agent's that keeps to its own budget does.
export interface RunGoing {
  id: number
  kind: string
  title: string
  repo: string
  dir: string
  stopRefused: string
  outlives: boolean
}

// UpdateRefusal names a refusal of a download or a restart that the window answers on its
// own, as Go's update.RefusalCode does: settling, while the last update may still be
// finishing, or finishing, while a restart whose quit was held sees the app out, each of
// which a moment's wait answers; or uninstallable, an update that failed to install for
// good, which no retry fixes, so only its release page is offered.
export type UpdateRefusal = 'settling' | 'finishing' | 'uninstallable'

// Refused is a download or a restart refused for one of those reasons, with the backend's
// words for it.
export interface Refused {
  refusal: UpdateRefusal
  message: string
}

// RestartAnswer is how asking to restart to update ended: the update is installing, and
// the app quits (Restart rarely returns then); the restart was held back because runs go in
// the app, which it would stop: those runs, or an empty list when they couldn't be listed,
// for the window to ask about, with the backend's words for why; or it was refused for a
// reason the window answers on its own.
export type RestartAnswer =
  | { restarted: true; status: UpdateStatus }
  | { restarted: false; runsGoing: RunGoing[]; message: string }
  | ({ restarted: false } & Refused)

// DownloadAnswer is how asking to download the newer version ended: downloaded and
// checked, with the status, ready; or refused for a reason the window answers on its own.
export type DownloadAnswer = { downloaded: true; status: UpdateStatus } | ({ downloaded: false } & Refused)

// runFields are the fields of a RunGoing, with the type each holds.
const runFields = {
  id: 'number',
  kind: 'string',
  title: 'string',
  repo: 'string',
  dir: 'string',
  stopRefused: 'string',
  outlives: 'boolean',
}

// runGoingOf reads one run of a refusal's detail, or null when it isn't one.
function runGoingOf(value: unknown): RunGoing | null {
  if (typeof value !== 'object' || value === null) {
    return null
  }

  const fields = value as Record<string, unknown>

  return Object.entries(runFields).every(([name, type]) => typeof fields[name] === type) ? (value as RunGoing) : null
}

// runsGoingOf reads the runs a refused restart names from the failed call's cause, whose
// detail Go sends as {"runsGoing": [...]} (update.RunsGoingDetail), with the backend's
// words for the user. It returns null for any other failure, and leaves out an entry it
// can't read; a list it can't read at all, like one Go couldn't list, is empty, which
// means runs are going without saying which.
function runsGoingOf(err: unknown): { runsGoing: RunGoing[]; message: string } | null {
  const cause = causeOf(err)
  const detail = cause?.detail

  if (cause === null || typeof detail !== 'object' || detail === null || !('runsGoing' in detail)) {
    return null
  }

  const listed = Array.isArray(detail.runsGoing) ? (detail.runsGoing as unknown[]) : []

  return { runsGoing: listed.map(runGoingOf).filter((run) => run !== null), message: cause.message }
}

// refusals are the codes of the refusals the window knows.
const refusals: readonly UpdateRefusal[] = ['settling', 'finishing', 'uninstallable']

// isRefusal reports whether code is one of the refusals the window knows.
function isRefusal(code: unknown): code is UpdateRefusal {
  return refusals.some((r) => r === code)
}

// refusedOf reads a refusal the window answers on its own from the failed call's cause,
// whose detail Go sends as {"code": "..."} (update.RefusalDetail), with the backend's
// words for the user. It returns null for any other failure, a code this build doesn't
// know included.
function refusedOf(err: unknown): Refused | null {
  const cause = causeOf(err)
  const detail = cause?.detail

  if (cause === null || typeof detail !== 'object' || detail === null || !('code' in detail)) {
    return null
  }

  return isRefusal(detail.code) ? { refusal: detail.code, message: cause.message } : null
}

// downloadUpdate downloads the newer version found and checks it, as Just tell me's Update
// does before it restarts, and resolves with the status, ready. While the last update may
// still be finishing, it resolves refused, for the window to wait out; any other failure
// rejects with the backend's words.
export function downloadUpdate(): CancellablePromise<DownloadAnswer> {
  return narrow(update.Service)
    .Download()
    .then(
      (status): DownloadAnswer => ({ downloaded: true, status }),
      (err: unknown): DownloadAnswer => {
        const refused = refusedOf(err)

        if (refused === null) {
          throw err
        }

        return { downloaded: false, ...refused }
      },
    )
}

// restartToUpdateNow installs the update that is ready and restarts into it. Unless
// confirmed, it is held back while runs go in the app, which it would stop: it then
// resolves with those runs, for the window to ask about first. Confirmed, it stops them.
// While the last update may still be finishing, or after a quit was held in this run, it
// resolves refused, saying which. It backs up the data first. Any other failure, which
// leaves the update ready again, rejects with the backend's words. It may wait for a check
// or a download under way first, for up to the download's limit.
export function restartToUpdateNow(confirmed: boolean): CancellablePromise<RestartAnswer> {
  return narrow(update.Service)
    .Restart(confirmed)
    .then(
      (status): RestartAnswer => ({ restarted: true, status }),
      (err: unknown): RestartAnswer => {
        const held = runsGoingOf(err) ?? refusedOf(err)

        if (held === null) {
          throw err
        }

        return { restarted: false, ...held }
      },
    )
}

// listNotifications reads the notification history, typed so its entries can be about no
// item (AppNotification).
export const listNotifications: () => CancellablePromise<NotificationLog> = notifications.List

// checkItemFiles checks a pull request's changed files against GitHub now, stores the
// outcome (the inbox is updated with it), and returns it. It fails for an item whose files
// are not checked.
export function checkItemFiles(id: number): CancellablePromise<FileCheck> {
  return narrow(inbox.Service)
    .CheckFiles(id)
    .then((check) => {
      if (check === null) {
        throw new Error('This item’s files are not checked.')
      }

      return check
    })
}

// setWindowSize stores the size the window opens at, then resizes the open window to it.
// A size the store refuses leaves the window as it is.
export function setWindowSize(size: WindowSize): CancellablePromise<Settings> {
  return narrow(settings.Service)
    .SetWindowSize(size)
    .then(async (stored) => {
      await Window.SetSize(size.width, size.height)

      return stored
    })
}

// openExternal opens a URL, such as a pull request, in the default browser. Nothing waits
// on it, so a failure goes to the console, as every failure no one waits on does.
export function openExternal(url: string): void {
  Browser.OpenURL(url).catch((err: unknown) => {
    console.error(`could not open ${url} in the browser`, err)
  })
}

// copyText puts text on the system clipboard. It rejects when the clipboard refuses it.
export async function copyText(text: string): Promise<void> {
  await Clipboard.SetText(text)
}

// FileChoice is what a native file dialog asks for: its title, the button that confirms
// it, the file types it offers (each a name and a pattern such as "*.json"), and, to save,
// the file name it suggests.
export interface FileChoice {
  title: string
  button: string
  filters: readonly { name: string; pattern: string }[]
  filename?: string
}

// filters is a FileChoice's file types as the runtime takes them.
function filters(choice: FileChoice) {
  return choice.filters.map((f) => ({ DisplayName: f.name, Pattern: f.pattern }))
}

// chooseFileToOpen asks the user for a file in the system's open dialog, and resolves with
// its path, or '' when they cancel.
export async function chooseFileToOpen(choice: FileChoice): Promise<string> {
  return Dialogs.OpenFile({
    Title: choice.title,
    ButtonText: choice.button,
    Filters: filters(choice),
    CanChooseFiles: true,
    CanChooseDirectories: false,
    AllowsMultipleSelection: false,
  })
}

// FolderChoice is what a native folder dialog asks for: its title and the button that
// confirms it.
export interface FolderChoice {
  title: string
  button: string
}

// chooseFolder asks the user for a folder in the system's open dialog, and resolves with
// its path, or '' when they cancel.
export async function chooseFolder(choice: FolderChoice): Promise<string> {
  return Dialogs.OpenFile({
    Title: choice.title,
    ButtonText: choice.button,
    CanChooseFiles: false,
    CanChooseDirectories: true,
    CanCreateDirectories: false,
    AllowsMultipleSelection: false,
  })
}

// chooseFileToSave asks the user where to save a file in the system's save dialog, and
// resolves with the path, or '' when they cancel. The dialog itself asks before replacing a
// file that is there.
export async function chooseFileToSave(choice: FileChoice): Promise<string> {
  return Dialogs.SaveFile({
    Title: choice.title,
    ButtonText: choice.button,
    Filters: filters(choice),
    Filename: choice.filename ?? '',
    CanCreateDirectories: true,
  })
}

// The inspector a build from source carries (internal/devtools) runs an agent in the page,
// which talks to the app through the web view on its own, never through the bindings. Its
// part of Settings (About → Inspector) reads and drives it here. A release, or a rehearsal
// of one, runs no agent, so inspector() is null there, and the part never shows.

// InspectorState is the inspector as Settings shows it: whether the user lets pointing at
// an element start (⌥⌘P), whether it is on now, and how many notes the user left are open,
// and kept in all.
export interface InspectorState {
  enabled: boolean
  pointing: boolean
  open: number
  kept: number
}

// Inspector is the agent's part for Settings: its state, a way to hear it change, and the
// user's choices, which the app keeps.
export interface Inspector {
  state: () => InspectorState
  subscribe: (onChange: () => void) => () => void
  setEnabled: (on: boolean) => void
  clearNotes: () => void
}

// inspector returns the inspector's part for Settings, or null in a build without one.
export function inspector(): Inspector | null {
  return (window as { __appDevtools?: { inspector?: Inspector } }).__appDevtools?.inspector ?? null
}

// WindowEvent names an event the shell sends the window, and WindowEventData is what the
// event carries. Both come from the Go event types, through the generated bindings.
type WindowEvent = keyof Events.CustomEvents
type WindowEventData<E extends WindowEvent> = NonNullLists<Events.CustomEvents[E]>

// on calls listener with the data of every event named event that the shell sends, and
// returns a function that stops listening.
export function on<E extends WindowEvent>(event: E, listener: (data: WindowEventData<E>) => void): () => void {
  return Events.On(event, (received) => {
    listener(received.data as unknown as WindowEventData<E>)
  })
}
