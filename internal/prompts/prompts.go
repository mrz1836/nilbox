// Package prompts is the prompt library: the prompts a launch can fill in for a pull
// request or issue, with the launch settings each one sets, and the defaults for each
// kind of item; the prompts for repositories, which a launch fills in for a clone rather
// than for an item (AppliesToRepo); the prompts for security alerts, which a fix of one of
// the Security tab's alerts fills in for its repository and the alert, with a default for
// each kind of alert (AppliesToAlert); and, beside them in the same table, the review
// replies the review sheet fills in as the text of a review (see Purpose).
//
// A prompt is a Go text/template over Data. Parse checks one the way a launch runs it,
// and explains each problem with its line and column. The app adds the starter prompts
// once each (see Seed), and from then on every prompt is the user's to change or delete,
// except while it is a default somewhere: Delete refuses a prompt that is in use, and
// Update refuses to stop it applying to a kind it is a default for, or to make one a
// routine runs a prompt for repositories. A starter the user never changed takes a later
// build's text (Starter.Earlier).
//
// A Store reads and writes the library; the launcher and the launch defaults read it
// through interfaces of their own. The Service the window binds to checks prompts before
// they are saved, fills them in for previews, and says where each one is a default, which
// the launch defaults report through a UsageSource.
package prompts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var (
	// ErrPromptNotFound is returned for a prompt ID that is not stored.
	ErrPromptNotFound = errors.New("prompt not found")

	// ErrInvalidPrompt is returned when a prompt cannot be saved (see
	// agent.ValidationError).
	ErrInvalidPrompt = errors.New("the prompt can't be saved")

	// ErrPromptInUse is returned when deleting a prompt that is a default (see InUseError).
	ErrPromptInUse = errors.New("the prompt is in use")

	// ErrNotStarter is returned when resetting a prompt that did not come from a starter
	// this build ships.
	ErrNotStarter = errors.New("the prompt has no original to reset to")

	// ErrWrongKind is returned when a prompt is made the default for a kind it does not
	// apply to.
	ErrWrongKind = errors.New("the prompt doesn't apply to that kind of item")

	// ErrNotAgentPrompt is returned when a review reply is used where an agent prompt is
	// needed: as a launch's prompt, or a default for a kind of item.
	ErrNotAgentPrompt = errors.New("a review reply can't be used to launch an agent")

	// ErrNotReply is returned when an agent prompt, or a reply for another review, is made
	// a default reply.
	ErrNotReply = errors.New("the prompt isn't a reply for that review")

	// ErrNotSituation is returned when a default that isn't a situation's is set as one.
	ErrNotSituation = errors.New("that isn't the default of a situation a pull request can be in")

	// ErrNotAlertPrompt is returned when a prompt that isn't one for security alerts, or
	// one that doesn't cover the kind, is made a kind of alert's default.
	ErrNotAlertPrompt = errors.New("the prompt isn't one for that kind of security alert")
)

// Purpose is what a prompt is for.
type Purpose string

// What a prompt is for.
const (
	// PurposeAgent is a prompt a launch fills in for a coding agent.
	PurposeAgent Purpose = "agent"

	// PurposeReply is a review reply: text the review sheet fills in as the body of an
	// approval, a request for changes, or a comment. It applies to pull requests, has no
	// launch settings, and is never a launch's prompt.
	PurposeReply Purpose = "reply"
)

// ReplyAction is the review a reply is written for.
type ReplyAction string

// The reviews a reply can be written for.
const (
	// ReplyNone is an agent prompt's: it writes no review.
	ReplyNone ReplyAction = ""

	ReplyApprove        ReplyAction = "approve"
	ReplyRequestChanges ReplyAction = "request_changes"
	ReplyComment        ReplyAction = "comment"
)

// ReplySlot is a default a reply can be: the reply for each review, a second one for
// approving a bot's pull request, such as a dependency update, and the replies a nudge and a
// fix pass start from.
type ReplySlot string

// The default replies.
const (
	SlotApprove        ReplySlot = "approve"
	SlotApproveBots    ReplySlot = "approve_bots"
	SlotRequestChanges ReplySlot = "request_changes"
	SlotComment        ReplySlot = "comment"

	// SlotNudge is the comment a nudge posts to the author of a pull request the user
	// requested changes on, who has been quiet since.
	SlotNudge ReplySlot = "nudge"

	// SlotFixStarted is the comment a fix pass posts to tell its pull request's author that
	// the user is fixing what the review found, rather than asking them to; none posts no
	// comment. SlotApproveFixed is the reply an approval starts from once a fix pass fixed
	// something and pushed it.
	SlotFixStarted   ReplySlot = "fix_started"
	SlotApproveFixed ReplySlot = "approve_fixed"
)

// ReplySlots returns every default reply, in the order the editor lists them.
func ReplySlots() []ReplySlot {
	return []ReplySlot{
		SlotApprove, SlotApproveBots, SlotRequestChanges, SlotComment, SlotNudge, SlotFixStarted, SlotApproveFixed,
	}
}

// Action is the review a slot's reply must be written for.
func (s ReplySlot) Action() ReplyAction {
	switch s {
	case SlotApprove, SlotApproveBots, SlotApproveFixed:
		return ReplyApprove
	case SlotRequestChanges:
		return ReplyRequestChanges
	case SlotComment, SlotNudge, SlotFixStarted:
		return ReplyComment
	default:
		return ""
	}
}

// fits reports whether p can be the slot's default reply (see takes).
func (s ReplySlot) fits(p Prompt) bool {
	return s.takes(p.Purpose, p.ReplyAction, p.AppliesTo)
}

// takes reports whether a prompt with purpose, written for action and applying to
// appliesTo, can be the slot's default reply: a reply for the slot's review that applies
// to pull requests, since only the review sheet starts from a default.
func (s ReplySlot) takes(purpose Purpose, action ReplyAction, appliesTo AppliesTo) bool {
	return purpose == PurposeReply && action == s.Action() && appliesTo.Covers(item.KindPR)
}

// replyAppliesTo is what a reply written for action applies to, given what it says: a
// comment reply applies to what it says, and every other reply, a review of a pull
// request, to pull requests.
func replyAppliesTo(action ReplyAction, says AppliesTo) AppliesTo {
	if action != ReplyComment {
		return AppliesToPR
	}

	return says
}

// describe names a slot in a sentence, as in "the default for approvals".
func (s ReplySlot) describe() string {
	switch s {
	case SlotApprove:
		return "the default for approvals"
	case SlotApproveBots:
		return "the default for approvals of bots' pull requests"
	case SlotRequestChanges:
		return "the default for requests for changes"
	case SlotComment:
		return "the default for comments"
	case SlotNudge:
		return "the default for nudges"
	case SlotFixStarted:
		return "the default comment when a fix starts"
	case SlotApproveFixed:
		return "the default for approvals of pull requests you fixed"
	default:
		return "the default for approvals"
	}
}

// valid reports a reply action this build knows.
func (a ReplyAction) valid() bool {
	return a == ReplyApprove || a == ReplyRequestChanges || a == ReplyComment
}

// Prompt is one prompt as the UI shows it. Every field is a plain value.
type Prompt struct {
	ID int64 `json:"id"`

	// UUID names the prompt for good: it never changes once given, whatever the prompt is
	// renamed, reset, or imported over, so what names a prompt, as a routine's step does,
	// finds it first by its UUID. It is canonical, 36 lowercase characters.
	UUID string `json:"uuid"`

	// Name is the prompt's full title.
	Name string `json:"name"`

	// Nickname is the short label the launch menu shows.
	Nickname string `json:"nickname"`

	// AppliesTo is AppliesToPR, AppliesToIssue, or AppliesToAny, AppliesToRepo for an
	// agent prompt a repository's launch fills in, or AppliesToAlert for one a fix of a
	// security alert fills in.
	AppliesTo AppliesTo `json:"appliesTo"`

	// AlertKinds names the kinds of security alert a prompt for alerts covers, in the
	// order AlertKinds lists them; empty for every other prompt, which covers none.
	AlertKinds []AlertKind `json:"alertKinds"`

	// Body is the Go text/template.
	Body string `json:"body"`

	// Purpose is PurposeAgent or PurposeReply.
	Purpose Purpose `json:"purpose"`

	// ReplyAction is the review a reply is written for, and "" for an agent prompt.
	ReplyAction ReplyAction `json:"replyAction"`

	// Models is each agent's model; an agent with no entry inherits.
	Models map[agent.ID]string `json:"models"`

	// Effort is the effort level of every agent; "" inherits. An agent that lacks the
	// level launches with its own default.
	Effort string `json:"effort"`

	// PlanMode and Worktree turn plan mode and the worktree on or off; nil inherits.
	PlanMode *bool `json:"planMode"`
	Worktree *bool `json:"worktree"`

	// ExtraArgs is each agent's extra arguments, added after its profile's and the launch
	// defaults' arguments.
	ExtraArgs map[agent.ID][]string `json:"extraArgs"`

	// ExtraFlags is ExtraArgs on one line per agent, quoted the way the editor shows them.
	ExtraFlags map[agent.ID]string `json:"extraFlags"`

	// StarterKey names the starter the prompt came from, or "".
	StarterKey string `json:"starterKey"`

	// FixPass reports an agent prompt for pull requests that asks its agent for a list of
	// the issues it fixes (fixlist.InPrompt), as the Fix starter does, so a launch with it is
	// a fix pass, which the app follows and can tell the pull request's author of.
	FixPass bool `json:"fixPass"`

	// Batch reports a prompt for security alerts whose text uses {{.FixUnits}}
	// (UsesFixUnits), as the Fix repository alerts starter does: a launch with it fixes many
	// alerts of one repository in one session, so the Fix dialog of a repository offers it,
	// and a fix of one alert offers the others. It is never the default for a kind of alert
	// unless the user makes it one.
	Batch bool `json:"batch"`

	// FailedRun reports a prompt for repositories whose text uses a failed workflow run's
	// variables (UsesRun), as the Fix failed run starter does: a launch with it fixes one
	// failed run, so the dialog that fixes one offers it, and the Deps page doesn't.
	FailedRun bool `json:"failedRun"`

	// Modified reports whether a starter's text or settings were changed since it was
	// added, so Reset would change it.
	Modified bool `json:"modified"`

	// Usage says where the prompt is a default.
	Usage Usage `json:"usage"`

	// CreatedAt is when the prompt was added to this library, and UpdatedAt when it was
	// last saved, both as RFC 3339.
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// Usage says where a prompt is a default. A prompt in use cannot be deleted.
type Usage struct {
	// Defaults lists the kinds the prompt is the app's default for.
	Defaults []item.Kind `json:"defaults"`

	// Slots lists the situations whose app default the prompt is, in DefaultSlots order.
	Slots []DefaultSlot `json:"slots"`

	// Orgs and Repos list the owners and "owner/name" repositories whose launch
	// defaults use it for a kind of item, sorted.
	Orgs  []string `json:"orgs"`
	Repos []string `json:"repos"`

	// SlotPlaces lists each org's and repository's situation whose launch default the
	// prompt is, sorted by the org or repository, an org before its repositories, then by
	// the situation, in DefaultSlots order.
	SlotPlaces []SlotPlace `json:"slotPlaces"`

	// Kinds lists every kind the prompt is a default for, anywhere: a situation's default
	// is a pull request's.
	Kinds []item.Kind `json:"kinds"`

	// Replies lists the default replies a reply is. Unlike the defaults above, being one
	// never keeps a reply from being deleted.
	Replies []ReplySlot `json:"replies"`

	// Alerts lists the kinds of security alert whose default prompt it is. As with a
	// reply, being one never keeps a prompt from being deleted: the kind falls back to
	// another prompt that covers it.
	Alerts []AlertKind `json:"alerts"`

	// Routines names the Autopilot routines whose steps run or comment it, sorted, each
	// once.
	Routines []string `json:"routines"`
}

// SlotPlace is an org's or a repository's launch default that names a prompt for a
// situation a pull request can be in.
type SlotPlace struct {
	// Org is the owner whose own launch defaults name the prompt, and "" for a
	// repository's.
	Org string `json:"org"`

	// Repo is the "owner/name" repository whose launch defaults name it, and "" for an
	// org's.
	Repo string `json:"repo"`

	// Slot is the situation's default.
	Slot DefaultSlot `json:"slot"`
}

// target is the org or the repository.
func (p SlotPlace) target() string {
	if p.Repo != "" {
		return p.Repo
	}

	return p.Org
}

// InUse reports whether the prompt is a default for a launch anywhere, or a routine runs
// it, which keeps it from being deleted.
func (u Usage) InUse() bool {
	return len(u.Defaults)+len(u.Slots)+len(u.Orgs)+len(u.Repos)+len(u.SlotPlaces)+len(u.Routines) > 0
}

// Input is a prompt as the editor saves it. A reply's AppliesTo and launch settings are
// ignored: it applies to pull requests and has none.
type Input struct {
	Name      string    `json:"name"`
	Nickname  string    `json:"nickname"`
	AppliesTo AppliesTo `json:"appliesTo"`

	// AlertKinds names the kinds of security alert a prompt for alerts covers; ignored
	// for every other prompt.
	AlertKinds []AlertKind `json:"alertKinds"`

	Body string `json:"body"`

	// Purpose is what a new prompt is for; "" is an agent prompt. A saved prompt keeps
	// the purpose it was created with.
	Purpose Purpose `json:"purpose"`

	// ReplyAction is the review a reply is written for; ignored for an agent prompt.
	ReplyAction ReplyAction `json:"replyAction"`

	Models   map[agent.ID]string `json:"models"`
	Effort   string              `json:"effort"`
	PlanMode *bool               `json:"planMode"`
	Worktree *bool               `json:"worktree"`

	// ExtraFlags is each agent's extra arguments typed on one line, quoted as in a shell.
	ExtraFlags map[agent.ID]string `json:"extraFlags"`
}

// InUseError is returned when deleting a prompt that is a default. It matches
// ErrPromptInUse.
type InUseError struct {
	Nickname string
	Usage    Usage
}

// Error says where the prompt is in use.
func (e *InUseError) Error() string {
	if len(e.Usage.Routines) > 0 {
		return fmt.Sprintf("%q can't be deleted while it's %s; choose other prompts there first",
			e.Nickname, describeUsage(e.Usage))
	}

	return fmt.Sprintf("%q can't be deleted while it's %s; choose other defaults there first",
		e.Nickname, describeUsage(e.Usage))
}

// Is makes an InUseError match ErrPromptInUse.
func (e *InUseError) Is(target error) bool {
	return target == ErrPromptInUse
}

// DefaultPrompts are the app's default prompt for each kind of item, 0 when no prompt
// applies to that kind, its default prompt for each situation a pull request can be in, and
// its default replies.
type DefaultPrompts struct {
	PR    int64 `json:"pr"`
	Issue int64 `json:"issue"`

	// ChecksFailing, Conflicts, ChangesRequested, ReviewRequested, and Rereview are the
	// default prompt for a pull request whose checks fail, that conflicts with its base, that
	// a reviewer asked to change, that the user is asked to review, and that the user is
	// asked to review again; 0 where none is chosen, which leaves such a pull request the
	// prompt it would have anyway.
	ChecksFailing    int64 `json:"checksFailing"`
	Conflicts        int64 `json:"conflicts"`
	ChangesRequested int64 `json:"changesRequested"`
	ReviewRequested  int64 `json:"reviewRequested"`
	Rereview         int64 `json:"rereview"`

	// Replies are the default replies.
	Replies ReplyDefaults `json:"replies"`

	// Alerts are the default prompt for each kind of security alert.
	Alerts AlertDefaults `json:"alerts"`
}

// AlertDefaults are the default prompt for each kind of security alert, by prompt ID: a
// prompt for alerts that covers the kind; 0 where no such prompt is stored. A stored default
// that is gone, or no longer covers the kind, falls back to the first prompt by nickname
// that does.
type AlertDefaults struct {
	Dependabot     int64 `json:"dependabot"`
	CodeScanning   int64 `json:"codeScanning"`
	SecretScanning int64 `json:"secretScanning"`
}

// For returns the default prompt for kind's alerts.
func (a AlertDefaults) For(kind AlertKind) int64 {
	switch kind {
	case AlertDependabot:
		return a.Dependabot
	case AlertCodeScanning:
		return a.CodeScanning
	case AlertSecretScanning:
		return a.SecretScanning
	default:
		return 0
	}
}

// Kinds lists the kinds of alert whose default prompt is id, in AlertKinds order.
func (a AlertDefaults) Kinds(id int64) []AlertKind {
	out := []AlertKind{}

	for _, kind := range AlertKinds() {
		if id != 0 && a.For(kind) == id {
			out = append(out, kind)
		}
	}

	return out
}

// ReplyDefaults are the default reply for each review, by prompt ID; 0 where none is
// chosen, which leaves the review's text empty.
type ReplyDefaults struct {
	Approve int64 `json:"approve"`

	// ApproveBots is the reply for approving a bot's pull request, such as a dependency
	// update.
	ApproveBots    int64 `json:"approveBots"`
	RequestChanges int64 `json:"requestChanges"`
	Comment        int64 `json:"comment"`

	// Nudge is the comment a nudge of a pull request's author starts with.
	Nudge int64 `json:"nudge"`

	// FixStarted is the comment a fix pass tells its pull request's author with, and
	// ApproveFixed the approval of a pull request a fix pass fixed and pushed.
	FixStarted   int64 `json:"fixStarted"`
	ApproveFixed int64 `json:"approveFixed"`
}

// For returns the default reply for slot.
func (r ReplyDefaults) For(slot ReplySlot) int64 {
	switch slot {
	case SlotApprove:
		return r.Approve
	case SlotApproveBots:
		return r.ApproveBots
	case SlotRequestChanges:
		return r.RequestChanges
	case SlotComment:
		return r.Comment
	case SlotNudge:
		return r.Nudge
	case SlotFixStarted:
		return r.FixStarted
	case SlotApproveFixed:
		return r.ApproveFixed
	default:
		return 0
	}
}

// Slots lists the slots whose default is id, in ReplySlots order.
func (r ReplyDefaults) Slots(id int64) []ReplySlot {
	out := []ReplySlot{}

	for _, slot := range ReplySlots() {
		if id != 0 && r.For(slot) == id {
			out = append(out, slot)
		}
	}

	return out
}

// For returns the default for kind.
func (d DefaultPrompts) For(kind item.Kind) int64 {
	if kind == item.KindPR {
		return d.PR
	}

	return d.Issue
}

// situations lists the situations' slots whose default is id, in DefaultSlots order.
func (d DefaultPrompts) situations(id int64) []DefaultSlot {
	out := []DefaultSlot{}

	for _, slot := range situationSlots() {
		if id != 0 && d.Slot(slot) == id {
			out = append(out, slot)
		}
	}

	return out
}

// IsReply reports a review reply.
func (p Prompt) IsReply() bool {
	return p.Purpose == PurposeReply
}

// IsRepo reports a prompt for repositories: an agent prompt that applies to repositories,
// which only a repository's launch fills in, never one on a pull request or an issue.
func (p Prompt) IsRepo() bool {
	return !p.IsReply() && p.AppliesTo == AppliesToRepo
}

// IsAlert reports a prompt for security alerts: an agent prompt that applies to alerts,
// which only a repository's launch for one of its alerts fills in, never one on a pull
// request or an issue.
func (p Prompt) IsAlert() bool {
	return !p.IsReply() && p.AppliesTo == AppliesToAlert
}

// CoversAlert reports a prompt for security alerts that covers kind's alerts.
func (p Prompt) CoversAlert(kind AlertKind) bool {
	return p.IsAlert() && slices.Contains(p.AlertKinds, kind)
}

// Template parses the prompt's text, as a reply's in reply mode, failing when it has
// errors.
func (p Prompt) Template() (*Template, error) {
	t, diags := parseFor(p.Purpose, p.Body, p.AppliesTo, p.AlertKinds)
	if t != nil {
		return t, nil
	}

	for _, d := range diags {
		if d.Severity == SeverityError {
			return nil, fmt.Errorf("%w: %q: %s", ErrInvalidTemplate, p.Nickname, d.Message)
		}
	}

	return nil, fmt.Errorf("%w: %q", ErrInvalidTemplate, p.Nickname)
}

// Library is every stored prompt, without its usage and sorted by nickname, with the
// app's default prompt for each kind of item.
type Library struct {
	Prompts  []Prompt
	Defaults DefaultPrompts
}

// PreviewSource fills in Data for an inbox item. The launcher implements it.
type PreviewSource interface {
	// PreviewData returns the data a launch on the item would fill a prompt with,
	// leaving the session facts for the caller to set.
	PreviewData(ctx context.Context, itemID int64) (Data, error)
}

// AlertPreviewSource fills in Data for an open security alert. The launcher implements it,
// over the Security tab's alerts.
type AlertPreviewSource interface {
	// AlertPreviewData returns the data a fix of the open alert with key would fill a prompt
	// for security alerts with, leaving the session facts for the caller to set, and the
	// alert's kind. It fails for an alert that isn't open.
	AlertPreviewData(ctx context.Context, key string) (Data, AlertKind, error)
}

// Config holds a Service's dependencies. Store is required. Usage is optional: without
// it, a prompt's usage names only the app's default prompts. Source is optional:
// without it, previews use sample data. File and Database are optional: without them,
// the library keeps no copy of itself, and Backups lists only what the other one finds.
type Config struct {
	// Store holds the prompts and the app's default prompts.
	Store *Store

	// Usage lists where launch defaults name prompts.
	Usage UsageSource

	// Source fills in previews with an inbox item's data.
	Source PreviewSource

	// Alerts fills in a prompt for security alerts' previews with an open alert's data.
	// Optional: without it, they use a sample alert.
	Alerts AlertPreviewSource

	// File is the copy of the library kept beside the database, written after every
	// change to the library.
	File *LibraryFile

	// Database is the database file, beside which Backups finds the databases the app
	// set aside and the backups it took before updates.
	Database string

	// App is the build's version, which every exported file records.
	App string

	// Clock stamps exported files. Nil is the system clock.
	Clock clock.Clock

	// Logger hears a library file that could not be written. Nil discards.
	Logger *slog.Logger

	// Changed is told after every change to the library, once the library file is
	// written, whatever made it: an edit, a reset, an import, a backup, a delete. What names
	// prompts by nickname outside the database, such as the launch defaults' copy, rewrites
	// itself there, and the routines, which name each prompt by its UUID, write each one's
	// nickname now beside it, so a renamed prompt is never lost. Optional.
	Changed func(context.Context)

	// Routines lists where Autopilot's routines name prompts, so a prompt's usage names
	// them and a prompt one runs can't be deleted. Optional.
	Routines RoutineSource

	// Renamed is told of a prompt Update renamed, from and to, once the change is stored and
	// before Changed: a routine that names the prompt by its old nickname alone, as one
	// stored before UUIDs, follows the new one, so the rename never breaks it. A routine
	// that names it by its UUID needs no telling. Optional.
	Renamed func(ctx context.Context, from, to string)
}

// RoutineUse is one place an Autopilot routine names a prompt: by its UUID (the prompt
// that has it, whatever it is called now), else by the key of the starter it came from (the
// user's copy of it, whatever they renamed it), else by its nickname.
type RoutineUse struct {
	Routine  string
	UUID     string
	Starter  string
	Nickname string
}

// RoutineSource lists every place an Autopilot routine not deleted names a prompt.
type RoutineSource interface {
	RoutineUses(ctx context.Context) ([]RoutineUse, error)
}

// Service manages the prompt library.
type Service struct {
	store    *Store
	usage    UsageSource
	routines RoutineSource
	source   PreviewSource
	alerts   AlertPreviewSource
	file     *LibraryFile
	database string
	app      string
	clock    clock.Clock
	logger   *slog.Logger
	changed  func(context.Context)
	renamed  func(ctx context.Context, from, to string)
}

// NewService returns a Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{
		store: cfg.Store, usage: cfg.Usage, routines: cfg.Routines, source: cfg.Source, alerts: cfg.Alerts, file: cfg.File,
		database: cfg.Database, app: cfg.App, clock: clock.Or(cfg.Clock), logger: logging.Or(cfg.Logger),
		changed: cfg.Changed, renamed: cfg.Renamed,
	}
}

// List returns every prompt with its usage, sorted by nickname.
func (s *Service) List(ctx context.Context) ([]Prompt, error) {
	all, err := s.store.All(ctx)
	if err != nil {
		return nil, err
	}

	usage, err := s.loadUsage(ctx)
	if err != nil {
		return nil, err
	}

	for i := range all {
		all[i].Usage = normalizeUsage(usage[all[i].ID])
	}

	return all, nil
}

// Create saves a new prompt.
func (s *Service) Create(ctx context.Context, in Input) (Prompt, error) {
	in = in.normalized()

	var id int64

	err := s.store.inTx(ctx, func(st *Store) error {
		checked, fields := validate(ctx, st, 0, in, Usage{})
		if len(fields) > 0 {
			return invalid(fields)
		}

		var err error
		if id, err = st.insert(ctx, fromInput(in, checked)); err != nil {
			return fmt.Errorf("save the prompt: %w", err)
		}

		return nil
	})
	if err != nil {
		return Prompt{}, err
	}

	s.saved(ctx)

	return s.get(ctx, id)
}

// Update saves changes to a prompt. A prompt that is a default for a kind must keep
// applying to that kind.
func (s *Service) Update(ctx context.Context, id int64, in Input) (Prompt, error) {
	stored, err := s.store.Lookup(ctx, id)
	if err != nil {
		return Prompt{}, err
	}

	// A prompt keeps the purpose it was created with.
	in.Purpose = stored.Purpose
	in = in.normalized()

	usage, err := s.usageOf(ctx, id)
	if err != nil {
		return Prompt{}, err
	}

	err = s.store.inTx(ctx, func(st *Store) error {
		checked, fields := validate(ctx, st, id, in, usage)
		if len(fields) > 0 {
			return invalid(fields)
		}

		if saveErr := st.update(ctx, id, fromInput(in, checked)); saveErr != nil {
			return fmt.Errorf("save the prompt: %w", saveErr)
		}

		return nil
	})
	if err != nil {
		return Prompt{}, err
	}

	if s.renamed != nil && in.Nickname != stored.Nickname {
		s.renamed(context.WithoutCancel(ctx), stored.Nickname, in.Nickname)
	}

	s.saved(ctx)

	return s.get(ctx, id)
}

// Delete removes a prompt. A prompt that is a default anywhere, or that a routine runs, is
// refused with an InUseError that says where.
func (s *Service) Delete(ctx context.Context, id int64) error {
	if err := s.refuseRoutineUse(ctx, id); err != nil {
		return err
	}

	err := s.store.remove(ctx, id)
	if err == nil {
		s.saved(ctx)

		return nil
	}

	inUse, ok := errors.AsType[*InUseError](err)
	if !ok {
		return err
	}

	// The store refused it, so the prompt is a default somewhere; say where.
	usage, err := s.usageOf(ctx, id)
	if err != nil {
		return err
	}

	inUse.Usage = normalizeUsage(usage)

	return inUse
}

// Duplicate saves a copy of a prompt: "<title> (copy)" with a free nickname such as
// "<nickname> copy", and a UUID of its own. The copy is the user's own, not a starter.
func (s *Service) Duplicate(ctx context.Context, id int64) (Prompt, error) {
	var newID int64

	err := s.store.inTx(ctx, func(st *Store) error {
		p, err := st.Lookup(ctx, id)
		if err != nil {
			return err
		}

		dup := p
		dup.StarterKey, dup.UUID = "", ""
		dup.Name = textutil.Clip(p.Name+" (copy)", maxNameRunes)

		if dup.Nickname, err = st.freeNickname(ctx, p.Nickname+" copy"); err != nil {
			return err
		}

		if newID, err = st.insert(ctx, dup); err != nil {
			return fmt.Errorf("save the copy: %w", err)
		}

		return nil
	})
	if err != nil {
		return Prompt{}, err
	}

	s.saved(ctx)

	return s.get(ctx, newID)
}

// Reset restores a starter prompt's title, text, and settings, and its nickname when
// no other prompt has taken it.
func (s *Service) Reset(ctx context.Context, id int64) (Prompt, error) {
	p, err := s.store.Lookup(ctx, id)
	if err != nil {
		return Prompt{}, err
	}

	starter, ok := starterFor(p.StarterKey)
	if !ok {
		return Prompt{}, fmt.Errorf("%w: %q", ErrNotStarter, p.Nickname)
	}

	usage, err := s.usageOf(ctx, id)
	if err != nil {
		return Prompt{}, err
	}

	err = s.store.inTx(ctx, func(st *Store) error {
		return resetPrompt(ctx, st, p, starter, usage)
	})
	if err != nil {
		return Prompt{}, err
	}

	s.saved(ctx)

	return s.get(ctx, id)
}

// Defaults returns the app's default prompt for each kind of item.
func (s *Service) Defaults(ctx context.Context) (DefaultPrompts, error) {
	return s.store.Defaults(ctx)
}

// SetDefault makes a prompt the app's default for kind. The prompt must apply to that
// kind.
func (s *Service) SetDefault(ctx context.Context, kind item.Kind, id int64) error {
	k, err := item.ParseKind(string(kind))
	if err != nil {
		return err
	}

	p, err := s.store.Lookup(ctx, id)
	if err != nil {
		return err
	}

	if p.IsReply() {
		return fmt.Errorf("%w: %q", ErrNotAgentPrompt, p.Nickname)
	}

	if !p.AppliesTo.Covers(k) {
		return fmt.Errorf("%w: %q doesn't apply to %s", ErrWrongKind, p.Nickname, k.Plural())
	}

	if err = s.store.setDefault(ctx, k, id); err != nil {
		return err
	}

	s.saved(ctx)

	return nil
}

// SetReplyDefault makes the reply with id the default for slot, or, with id 0, leaves the
// slot with no default, so that review starts with no text. The prompt must be a reply for
// the slot's review that applies to pull requests.
func (s *Service) SetReplyDefault(ctx context.Context, slot ReplySlot, id int64) error {
	if slot.Action() == "" {
		return fmt.Errorf("%w: unknown default reply %q", ErrNotReply, slot)
	}

	if id != 0 {
		p, err := s.store.Lookup(ctx, id)
		if err != nil {
			return err
		}

		if !p.IsReply() || p.ReplyAction != slot.Action() {
			return fmt.Errorf("%w: %q can't be %s", ErrNotReply, p.Nickname, slot.describe())
		}

		if !slot.fits(p) {
			return fmt.Errorf("%w: %q doesn't apply to pull requests, so it can't be %s", ErrWrongKind, p.Nickname,
				slot.describe())
		}
	}

	if err := s.store.setReplyDefault(ctx, slot, id); err != nil {
		return err
	}

	s.saved(ctx)

	return nil
}

// SetSlotDefault makes the prompt with id the app's default for the situation slot names,
// or, with id 0, leaves the situation with none, so a pull request in it launches with the
// prompt it would have anyway. The prompt must be an agent prompt that applies to pull
// requests.
func (s *Service) SetSlotDefault(ctx context.Context, slot DefaultSlot, id int64) error {
	if !slot.situation() {
		return fmt.Errorf("%w: %q", ErrNotSituation, slot)
	}

	if id != 0 {
		p, err := s.store.Lookup(ctx, id)
		if err != nil {
			return err
		}

		if p.IsReply() {
			return fmt.Errorf("%w: %q can't be %s", ErrNotAgentPrompt, p.Nickname, slot.describe())
		}

		if !slot.fits(p) {
			return fmt.Errorf("%w: %q doesn't apply to pull requests, so it can't be %s", ErrWrongKind, p.Nickname,
				slot.describe())
		}
	}

	if err := s.store.setSituationDefault(ctx, slot, id); err != nil {
		return err
	}

	s.saved(ctx)

	return nil
}

// SetAlertDefault makes the prompt with id the default prompt for kind's security alerts,
// which a fix of one starts with, and returns the library's defaults as they are then,
// read in the same transaction as the write. The prompt must be a prompt for security
// alerts that covers the kind.
func (s *Service) SetAlertDefault(ctx context.Context, kind AlertKind, id int64) (DefaultPrompts, error) {
	if !kind.Valid() {
		return DefaultPrompts{}, uierr.New("Choose a kind of security alert.",
			fmt.Errorf("%w: unknown kind of alert %q", ErrNotAlertPrompt, kind))
	}

	var out DefaultPrompts

	err := s.store.inTx(ctx, func(st *Store) error {
		p, err := st.Lookup(ctx, id)
		if err != nil {
			return err
		}

		if !p.CoversAlert(kind) {
			return uierr.New(fmt.Sprintf("“%s” isn't a prompt for %s. Pick one that covers them.", p.Nickname,
				kind.Plural()), fmt.Errorf("%w: %q isn't for %s", ErrNotAlertPrompt, p.Nickname, kind.Plural()))
		}

		if err = st.setAlertDefault(ctx, kind, id); err != nil {
			return err
		}

		out, err = st.Defaults(ctx)

		return err
	})
	if err != nil {
		return DefaultPrompts{}, err
	}

	s.saved(ctx)

	return out, nil
}

// Variables returns every variable a prompt can use, for the cheat sheet.
func (s *Service) Variables() []Variable {
	return Variables()
}

// get returns one prompt with its usage.
func (s *Service) get(ctx context.Context, id int64) (Prompt, error) {
	p, err := s.store.Lookup(ctx, id)
	if err != nil {
		return Prompt{}, err
	}

	usage, err := s.usageOf(ctx, id)
	if err != nil {
		return Prompt{}, err
	}

	p.Usage = normalizeUsage(usage)

	return p, nil
}

// saved writes the library file after a change to the library, then tells Changed. A
// failure is logged, not returned: the change is stored, and the file is written again
// after the next one. The change is made whether or not the caller still waits, so the
// file is too.
func (s *Service) saved(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)

	if s.file != nil {
		if err := s.file.Save(ctx, s.store); err != nil {
			s.logger.WarnContext(ctx, "could not save the copy of the prompt library", "path", s.file.Path(), "error", err)
		}
	}

	if s.changed != nil {
		s.changed(ctx)
	}
}

// resetPrompt restores the stored prompt p to its starter, keeping p's nickname when
// another prompt has taken the starter's. usage is where p is a default.
func resetPrompt(ctx context.Context, st *Store, p Prompt, starter Starter, usage Usage) error {
	in := starter.input()
	if taken, err := st.nicknameTaken(ctx, p.ID, in.Nickname); err != nil || taken {
		in.Nickname = p.Nickname
	}

	checked, fields := validate(ctx, st, p.ID, in, usage)
	if len(fields) > 0 {
		return invalid(fields)
	}

	if err := st.update(ctx, p.ID, fromInput(in, checked)); err != nil {
		return fmt.Errorf("reset the prompt: %w", err)
	}

	return nil
}

// input returns the starter as an Input.
func (st Starter) input() Input {
	return Input{
		Name: st.Name, Nickname: st.Nickname, AppliesTo: st.AppliesTo, AlertKinds: slices.Clone(st.AlertKinds),
		Body: st.Body, Purpose: st.purpose(), ReplyAction: st.ReplyAction,
		Models: agent.CloneModels(st.Models), Effort: st.Effort, PlanMode: st.PlanMode, Worktree: st.Worktree,
		ExtraFlags: agent.JoinArgs(st.ExtraArgs),
	}
}
