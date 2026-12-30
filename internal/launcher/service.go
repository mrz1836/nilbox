package launcher

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/sensitive"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// ItemStore reads the stored inbox items a launch is for, with their repositories and
// details, names the signed-in account, and remembers the clone each repository resolved
// to. The app adapts the inbox's store to it.
type ItemStore interface {
	// LaunchItems returns the stored items among ids, by id, leaving out any id with no
	// stored item.
	LaunchItems(ctx context.Context, ids []int64) ([]StoredItem, error)

	// ViewerLogin returns the signed-in account's login, or "" before the first refresh.
	ViewerLogin(ctx context.Context) (string, error)

	// RememberClone records path as the local clone of the repository with repoID.
	RememberClone(ctx context.Context, repoID int64, path string) error
}

// LaunchSettings is the part of the user's preferences a launch reads. Every field is a
// plain value.
type LaunchSettings struct {
	// DefaultAgent is the agent a launch starts when nothing more specific names one.
	DefaultAgent agent.ID

	// DefaultProfiles is each agent's profile a launch runs with when nothing more
	// specific names one.
	DefaultProfiles map[agent.ID]string

	// WorktreeDefault starts a launch in a worktree when nothing more specific decides.
	WorktreeDefault bool

	// Terminal is the ID of the terminal a launch opens in, such as terminal.ITerm2.
	Terminal terminal.ID

	// RunsTerminal is the terminal followed runs open in when Terminal hosts launches
	// itself, or nil for automatic, the first other terminal installed (see RunsTerminal).
	RunsTerminal *terminal.ID

	// CloneRoot is the directory whose children are the user's local clones, as entered,
	// e.g. "~/projects". New clones go in it.
	CloneRoot string

	// CloneLocations are the user's other repository locations, as stored.
	CloneLocations []localrepos.Location

	// TrustedBots lists the bots whose items are trusted like a collaborator's (see the
	// trust package).
	TrustedBots []string

	// EffortOverrides passes the effort level to an agent that takes it only as a config
	// override (see agent.Agent.ConfigOverrides); off, such an agent uses its own.
	EffortOverrides bool

	// FastMode starts each session in Fast mode, where the agent has one, unless the
	// launch says otherwise.
	FastMode bool

	// APIKeys says, per agent, whether an API key in the environment may sign it in; an
	// agent with no entry, or false, runs on the profile's own sign-in (see AgentEnv).
	APIKeys map[agent.ID]bool

	// FixTellAuthor has a fix pass tell its pull request's author on GitHub when its launch
	// names no choice (LaunchRequest.TellAuthor).
	FixTellAuthor bool

	// PaneShowsItem has a launch in a terminal that hosts launches show the item's
	// github.com page beside the agent, once, when the host makes its pane.
	PaneShowsItem bool
}

// SettingsReader reads the launch settings as they are now, so every launch sees the
// user's latest choices. The app adapts the settings service to it.
type SettingsReader interface {
	Get(ctx context.Context) (LaunchSettings, error)
}

// ProfileReader reads the stored agent profiles, the default first and the rest by name.
// *profiles.Store implements it.
type ProfileReader interface {
	All(ctx context.Context) ([]profiles.Profile, error)
}

// PromptReader reads the prompt library: every stored prompt, and the app's default
// prompt for each kind of item. *prompts.Store implements it.
type PromptReader interface {
	Library(ctx context.Context) (prompts.Library, error)
}

// DefaultsReader reads every org's and repository's launch defaults.
// *launchdefaults.Store implements it.
type DefaultsReader interface {
	All(ctx context.Context) ([]launchdefaults.Defaults, error)
}

// Config holds a Service's dependencies. Clock and Launches are optional.
type Config struct {
	// Items reads the items launched on and the signed-in account, and remembers each
	// repository's clone.
	Items ItemStore

	// Settings reads the default profile, worktree default, terminal, clone root, and
	// trusted bots.
	Settings SettingsReader

	// Profiles reads the profiles a launch runs with.
	Profiles ProfileReader

	// Prompts reads the prompts a launch fills in, and the default prompts.
	Prompts PromptReader

	// Defaults reads the launch defaults of the item's owner and repository.
	Defaults DefaultsReader

	// Git runs the read-only `git config --get-regexp` remote lookup that finds and
	// validates clones. The launcher runs no other git command; the Worktrees maker runs
	// its own.
	Git execpath.Runner

	// GH runs `gh repo clone owner/name <dir>` when the user confirms cloning a
	// repository that has no local clone. It runs nothing else; without it, Clone and
	// CloneRepo fail.
	GH execpath.Runner

	// Cloned hears each repository Clone or CloneRepo made a clone of, once it is made, or
	// CloneRepo found one of already, made outside the app, so what follows the clones
	// notices it at once: the Security tab's rows. Optional.
	Cloned func(r repo.Name)

	// MayClone is asked before CloneRepo clones or looks for anything, and an error it
	// returns, in words for the window, refuses the clone: the Security tab refuses one of a
	// sample alert's repository. Optional; nil refuses none.
	MayClone func(ctx context.Context, r repo.Name) error

	// Finder finds the agent's binary.
	Finder execpath.Finder

	// Registry holds the terminal drivers for this OS.
	Registry terminal.Registry

	// AppDirs are the folders apps are installed in (terminal.AppDirs), which say which
	// terminals are installed, and so where followed runs open (RunsTerminal).
	AppDirs []string

	// Paths is where launch scripts and prompt files are written.
	Paths appdata.Paths

	// Home is the user's home directory; it expands a ~ clone root.
	Home string

	// Clock stamps launch files. It defaults to the system clock.
	Clock clock.Clock

	// Worktrees finds or makes the item's worktree a session starts in. Without it, a
	// launch in a worktree fails with ErrNoWorktrees.
	Worktrees WorktreeMaker

	// Sessions records each session started in a worktree, with its agent. Optional.
	Sessions SessionRecorder

	// Ledger records every session a launch starts, so the app follows it from its item,
	// and finds the session Resume reopens. Without it, nothing is followed and Resume
	// fails with ErrNoLedger.
	Ledger SessionLedger

	// Refs finds where the newest tab of a folder is in a terminal that hosts launches, so a
	// launch there finds the folder's pane again. Optional: without it, none is found.
	Refs TabRefs

	// NewID mints each session's own ID. It defaults to a random UUID.
	NewID func() string

	// Trust holds each agent's Truster. An agent without one is started without its
	// workspace trusted first.
	Trust map[agent.ID]Truster

	// Files checks the changed files of pull requests from outside the repository, so a
	// launch on one that changes agent files waits for the user to confirm, and its
	// prompt names its sensitive files. Without it, no launch is held back.
	Files FileChecker

	// Reader bounds how long a read of one of the other repository locations may take, so
	// one that hangs is skipped rather than holding a launch. Optional: without it they are
	// read directly.
	Reader *localrepos.Reader

	// RunFolders names the app's own runs working in a folder, which hold a launch there
	// back whether or not sessions are followed. Optional.
	RunFolders RunFolders

	// TakeOvers stops a background run the user takes over, and tells Autopilot so, before
	// its conversation resumes in the terminal. Without it, TakeOver refuses a run still
	// working.
	TakeOvers TakeOvers

	// RepoFacts reads what the inbox last stored about a repository, which a repository's
	// launch checks: whether GitHub takes a push there from the user. Optional: without
	// it, as for a repository the inbox never saw, the launch goes ahead, saying the app
	// can't tell.
	RepoFacts RepoFacts

	// Alerts reads the open security alert a repository's launch with a prompt for alerts
	// fixes. Optional: without it, every such launch is refused, as for an alert not open.
	Alerts AlertReader

	// Batches reads the open alerts a repository's launch with a batch prompt fixes, and the
	// fix units they make there (batch.go). Optional: without it, every such launch is
	// refused, as for an alert not open.
	Batches BatchReader

	// Fixes records each fix of a security alert that starts, for the Security tab's rows.
	// Optional: without it, none is recorded.
	Fixes FixRecorder

	// FixTasks reads the tasks a repository's fixes were recorded under, which a fix's
	// worktree never takes again. Optional: without it, only the clone says which are taken.
	FixTasks FixTasks

	// FailedRuns reads the failed workflow run a repository's launch with a prompt for failed
	// runs fixes. Optional: without it, every such launch is refused, as for a run the app
	// doesn't remember.
	FailedRuns RunReader

	// Passes records each fix pass that starts, a launch on a pull request whose prompt asks
	// for a fix list, so the app follows it. Optional: without it, none is recorded.
	Passes PassRecorder

	// Location is where the user is, whose date names a repository's launch's worktree,
	// deps-<YYYYMMDD>. It defaults to the machine's time zone.
	Location *time.Location

	// Logger receives what a launch cannot report as its error: a session record or a
	// clone path that could not be stored, and old launch files that could not be
	// pruned. Without it they are not logged.
	Logger *slog.Logger
}

// LaunchRequest asks to start a session on one inbox item. Every choice is optional:
// a zero or nil one keeps what the item's launch settings resolve to.
type LaunchRequest struct {
	// ItemID is the item's local ID from the inbox snapshot.
	ItemID int64 `json:"itemId"`

	// Agent is the coding agent to start; agent.Inherit keeps the resolved agent.
	Agent agent.ID `json:"agent"`

	// Profile names the agent's profile to launch with; "" keeps the resolved profile.
	Profile string `json:"profile"`

	// PromptID is the prompt to fill in; 0 keeps the resolved prompt.
	PromptID int64 `json:"promptId"`

	// Situation is the situation of a pull request the launch is for, which picks the
	// prompt resolved when PromptID is 0, and so the settings it brings: the launch
	// defaults' prompt for the situation, and with none set, the pull request's own.
	// SituationNone is the item's own prompt; an issue's situation is ignored, and one this
	// build doesn't know is refused.
	Situation Situation `json:"situation"`

	// Model and Effort replace the resolved model and effort level; "" asks for the
	// agent's own default. nil keeps the resolved value.
	Model  *string `json:"model"`
	Effort *string `json:"effort"`

	// PlanMode starts the session in plan mode, or not; nil keeps the resolved setting.
	PlanMode *bool `json:"planMode"`

	// Fast starts the session in the agent's Fast mode, or not; nil keeps the resolved
	// setting. An agent without Fast mode ignores it.
	Fast *bool `json:"fast"`

	// Worktree starts the session in the item's worktree, or in the clone; nil keeps the
	// resolved setting.
	Worktree *bool `json:"worktree"`

	// FullAccessOverride lifts the outside-contributor restriction for this launch only.
	// The profile's own plan and permission settings still apply.
	FullAccessOverride bool `json:"fullAccessOverride"`

	// TellAuthor has a fix pass tell its pull request's author on GitHub, or not: the
	// comment as its review starts, and the checklist in the description once the agent
	// starts fixing. nil
	// follows the settings (LaunchSettings.FixTellAuthor) on a teammate's pull request, and
	// tells an outside contributor nothing. A launch of any other prompt ignores it.
	TellAuthor *bool `json:"tellAuthor"`

	// Confirmed is the Key of a Hold the user confirmed: the launch goes ahead if it
	// would be held back for exactly that reason again, and is held back otherwise.
	Confirmed string `json:"confirmed"`

	// Alongside is the Key of a HoldRunning hold the user confirmed: the launch starts
	// beside exactly those sessions, and is held back again for any other. It is kept
	// apart from Confirmed, so a launch held back for both reasons is confirmed for each.
	Alongside string `json:"alongside"`

	// Routine is the Autopilot routine a launch is made for, nil for the user's own
	// click. Only Go sets it: the window's requests never carry it.
	Routine *RoutineLaunch `json:"-"`
}

// RoutineLaunch is what an Autopilot routine's launch adds to a click's: the same plan,
// files, terminal, and session record, with these differences, which only ever hold it
// back more:
//
//   - its pull request's files are checked under the unattended scope (every pull request
//     the user didn't open, FileChecker.CheckFilesUnattended), and a file hold waits for
//     the user's confirmation of exactly it, carried in Confirmed, never in the request's
//     own Confirmed;
//   - a session running where it would start always holds it: nothing confirms that, so
//     it never starts beside one;
//   - a worktree with uncommitted changes holds it (HoldDirty) until the user confirms;
//   - FullAccessOverride is never set: an outside contributor's item runs planning only;
//   - its prompt names the routine (.Routine, .Trigger, .Attempt).
type RoutineLaunch struct {
	// Name is the routine's name, and Trigger what made it run, in the builder's words.
	Name    string
	Trigger string

	// Attempt is which of the routine's tries on the item this is, 1 for the first.
	Attempt int

	// Confirmed are the Keys of the holds the user confirmed for this launch: a file
	// hold's, naming the head commit they saw, and a dirty worktree's.
	Confirmed []string
}

// confirms reports whether the routine's user confirmed the hold with key.
func (r *RoutineLaunch) confirms(key string) bool {
	return r != nil && slices.Contains(r.Confirmed, key)
}

// LaunchResult describes a started launch, or one held back. Every field is a plain
// value.
type LaunchResult struct {
	// Hold is set when the launch was held back for the user to confirm, and nothing was
	// started; the other fields are empty then.
	Hold *Hold `json:"hold"`

	// ScriptPath is the launch script the terminal was asked to run.
	ScriptPath string `json:"scriptPath"`

	// ClonePath is the clone the session starts in, or whose worktree it starts in,
	// shown relative to home with ~.
	ClonePath string `json:"clonePath"`

	// Dir is the directory the session starts in, shown relative to home with ~.
	Dir string `json:"dir"`

	// Worktree is the name of the item's worktree the session starts in, or "" when it
	// starts in the clone, and WorktreeAction what the launch did to it.
	Worktree       string         `json:"worktree"`
	WorktreeAction WorktreeAction `json:"worktreeAction"`

	// Notice says what the launch worked around, such as a worktree started from the
	// last fetched default branch, or "".
	Notice string `json:"notice"`

	// Agent is the agent the session runs.
	Agent agent.ID `json:"agent"`

	// Prompt is the nickname of the prompt the session was started with.
	Prompt string `json:"prompt"`

	// Profile is the profile the session was launched with.
	Profile string `json:"profile"`

	// Permission summarizes the session's permissions, e.g. "plan mode (outside contributor)".
	Permission string `json:"permission"`

	// Terminal is the terminal the launch opened in.
	Terminal terminal.ID `json:"terminal"`

	// SessionID is the session's own ID, which the app follows it by.
	SessionID string `json:"sessionId"`
}

// Preview is a launch planned but not started: what it resolved to, where it runs, the
// command it runs, and the prompt it passes. Launch runs exactly this plan.
type Preview struct {
	Resolution Resolution `json:"resolution"`

	// Dir is the directory the session starts in, with ~ for home.
	Dir string `json:"dir"`

	// Worktree is the item's worktree the session starts in, and what the launch would do
	// to it, or nil when it starts in the clone.
	Worktree *WorktreePlan `json:"worktree"`

	// Command is the agent's command line, quoted as a shell would read it, with the
	// prompt shown as <prompt> and home as ~.
	Command string `json:"command"`

	// Env lists the environment changes, such as "CODEX_HOME=~/.codex_work" or
	// "unset CLAUDE_CONFIG_DIR", apart from Inherited's.
	Env []string `json:"env"`

	// Inherited names the variables another agent session would hand down
	// (agent.SessionEnv), which every launch unsets. They are listed apart from Env so the
	// window can say them in one entry; the launch script unsets each.
	Inherited []string `json:"inherited"`

	// Permission summarizes the session's permissions.
	Permission string `json:"permission"`

	// Prompt is the filled-in prompt, exactly as the session receives it.
	Prompt string `json:"prompt"`

	// Terminal is the terminal the launch opens in.
	Terminal terminal.ID `json:"terminal"`
}

// Service launches coding-agent sessions on inbox items, and on repositories themselves
// (LaunchRepo).
type Service struct {
	items     ItemStore
	settings  SettingsReader
	profiles  ProfileReader
	prompts   PromptReader
	defaults  DefaultsReader
	git       execpath.Runner
	gh        execpath.Runner
	finder    execpath.Finder
	registry  terminal.Registry
	appDirs   []string
	paths     appdata.Paths
	home      string
	clock     clock.Clock
	worktrees WorktreeMaker
	sessions  SessionRecorder
	ledger    SessionLedger
	refs      TabRefs
	newID     func() string
	trust     map[agent.ID]Truster
	files     FileChecker
	reader    *localrepos.Reader
	runs      RunFolders
	takeOvers TakeOvers
	repoFacts RepoFacts
	alerts    AlertReader
	batches   BatchReader
	fixes     FixRecorder
	fixTasks  FixTasks
	runReader RunReader
	passes    PassRecorder
	cloned    func(r repo.Name)
	mayClone  func(ctx context.Context, r repo.Name) error
	zone      *time.Location
	logger    *slog.Logger

	// cloneMu runs one Clone or CloneRepo at a time.
	cloneMu sync.Mutex

	// opening holds the launches whose sessions aren't recorded yet, by folder.
	opening opening
}

// NewService returns a launch Service over cfg.
func NewService(cfg Config) *Service {
	if cfg.NewID == nil {
		cfg.NewID = newSessionID
	}

	if cfg.Location == nil {
		cfg.Location = time.Local //nolint:gosmopolitan // a task's date is the user's own day
	}

	return &Service{
		items:     cfg.Items,
		settings:  cfg.Settings,
		profiles:  cfg.Profiles,
		prompts:   cfg.Prompts,
		defaults:  cfg.Defaults,
		git:       cfg.Git,
		gh:        cfg.GH,
		finder:    cfg.Finder,
		registry:  cfg.Registry,
		appDirs:   cfg.AppDirs,
		paths:     cfg.Paths,
		home:      cfg.Home,
		clock:     clock.Or(cfg.Clock),
		worktrees: cfg.Worktrees,
		sessions:  cfg.Sessions,
		ledger:    cfg.Ledger,
		refs:      cfg.Refs,
		newID:     cfg.NewID,
		trust:     cfg.Trust,
		files:     cfg.Files,
		reader:    cfg.Reader,
		runs:      cfg.RunFolders,
		takeOvers: cfg.TakeOvers,
		repoFacts: cfg.RepoFacts,
		alerts:    cfg.Alerts,
		batches:   cfg.Batches,
		fixes:     cfg.Fixes,
		fixTasks:  cfg.FixTasks,
		runReader: cfg.FailedRuns,
		passes:    cfg.Passes,
		cloned:    cfg.Cloned,
		mayClone:  cfg.MayClone,
		zone:      cfg.Location,
		logger:    logging.Or(cfg.Logger),
	}
}

// Resolve returns the launch settings for one item with the request's choices applied,
// each with where it came from. It reads only the database: it looks for no clone and
// writes nothing.
func (s *Service) Resolve(ctx context.Context, req LaunchRequest) (Resolution, error) {
	w, err := s.loadWorld(ctx)
	if err != nil {
		return Resolution{}, err
	}

	row, err := s.loadItem(ctx, req.ItemID)
	if err != nil {
		return Resolution{}, err
	}

	res, _, _, err := resolve(w, row.subject(w.policy), req)

	return res, err
}

// ResolveItems returns each item's default launch settings, as Resolve with no choices
// would, for the inbox's launch buttons. An item whose settings cannot resolve, such as
// one no prompt applies to, carries the reason in Problem; items no longer stored are
// left out.
func (s *Service) ResolveItems(ctx context.Context, ids []int64) ([]ItemResolution, error) {
	out := []ItemResolution{}
	if len(ids) == 0 {
		return out, nil
	}

	w, err := s.loadWorld(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := s.loadItems(ctx, ids)
	if err != nil {
		return nil, err
	}

	for _, row := range rows {
		res, _, _, resolveErr := resolve(w, row.subject(w.policy), LaunchRequest{ItemID: row.ID})
		if resolveErr != nil {
			out = append(out, ItemResolution{
				Resolution: row.unresolved(inheritedAgent(w, row.subject(w.policy))), Problem: uierr.Message(resolveErr),
			})

			continue
		}

		out = append(out, ItemResolution{Resolution: res})
	}

	return out, nil
}

// ItemResolution is one item's default launch settings, or why they cannot resolve.
type ItemResolution struct {
	Resolution

	// Problem says why the item cannot be launched as it stands, or "".
	Problem string `json:"problem"`
}

// Preview plans a launch without writing files or opening a terminal: the resolved
// settings, the clone, the command, and the filled-in prompt. Launch runs the same plan,
// so the prompt shown is the prompt sent, except that Launch checks a pull request's
// files against GitHub again where Preview uses the last check.
func (s *Service) Preview(ctx context.Context, req LaunchRequest) (Preview, error) {
	p, err := s.plan(ctx, req, planPreview, sessionRef{})
	if err != nil {
		return Preview{}, err
	}

	return p.preview(s.home), nil
}

// Launch starts a session on an inbox item:
//
//  1. load the item (computing its trust) and resolve its launch settings: the agent
//     first, then the request's choices, the prompt's, the repository's and its owner's
//     launch defaults, the profile's, and the app's settings;
//  2. find the item's local clone: the cached path when it still is a clone of the
//     repository, otherwise a scan of the clone root, whose result is cached;
//  3. find the agent and, for a worktree launch, what its worktree would be, and build
//     the plan, and hold the launch back, starting nothing and asking GitHub nothing,
//     while a session the app follows runs in the folder it would start in, unless the
//     request confirms that hold;
//  4. for a pull request whose files are checked, check them against GitHub as of now,
//     and fill in the prompt, which names its sensitive files;
//  5. hold the launch back, starting nothing, when the pull request changes agent files
//     or its files could not all be checked, unless the request confirms that hold;
//  6. find or make the item's worktree, which fetches the pull request's head, or the
//     default branch for an issue, only when there is none yet (see WorktreeMaker);
//  7. mark the directory trusted in the agent config the session runs with, since the
//     agent would otherwise stop at its workspace trust question;
//  8. write the prompt file and launch script;
//  9. open the script in the terminal chosen in settings;
//  10. record the session in the worktree, with its agent, and in the ledger, under the
//     ID minted for it, so the item's card follows it, and, for a fix pass, the pass, so the
//     app follows its list (recordPass).
//
// The launcher itself runs only the read-only `git -C <clone> config --get-regexp` remote
// lookup. The script only changes into the directory and runs the agent; it never checks
// out, stashes, fetches, switches branches, or creates worktrees.
func (s *Service) Launch(ctx context.Context, req LaunchRequest) (LaunchResult, error) {
	ref := sessionRef{id: s.newID(), quiet: req.Routine != nil}

	p, err := s.plan(ctx, req, planLaunch, ref)
	if err != nil {
		return LaunchResult{}, err
	}

	if hold := s.heldBack(p, req.Confirmed, req.Routine); hold != nil {
		return LaunchResult{Hold: hold}, nil
	}

	if err = s.ensureWorktree(ctx, &p); err != nil {
		return LaunchResult{}, err
	}

	res, err := s.start(ctx, p, ref, "")
	if err == nil && res.Hold == nil {
		// Recorded as start records the session, whatever becomes of the caller's context.
		s.recordPass(context.WithoutCancel(ctx), p, ref, s.clock.Now())
	}

	return res, err
}

// heldBack returns what holds a planned launch or resume back: the sessions running where
// it would start, then the pull request's files unless confirmed names that hold, or nil.
// A routine's launch (routine) takes only its user's confirmations, and is held for a
// dirty worktree too.
func (s *Service) heldBack(p planned, confirmed string, routine *RoutineLaunch) *Hold {
	if p.running != nil {
		return p.running
	}

	dir := paths.Tilde(p.plan.Dir, s.home)

	if hold := holdFor(p.check, p.atHead(), dir, p.worktreeName()); hold != nil && !confirmedHold(hold, confirmed, routine) {
		return hold
	}

	if routine == nil {
		return nil
	}

	if dirty := holdDirty(p.worktree, dir, p.worktreeName()); dirty != nil && !routine.confirms(dirty.Key) {
		return dirty
	}

	return nil
}

// confirmedHold reports whether the user confirmed hold: for a click, its request's
// Confirmed; for a routine's launch, only one of its user's confirmations.
func confirmedHold(hold *Hold, confirmed string, routine *RoutineLaunch) bool {
	if routine != nil {
		return routine.confirms(hold.Key)
	}

	return hold.Key == confirmed
}

// planned is a launch worked out but not started.
type planned struct {
	row    launchItemRow
	res    Resolution
	plan   Plan
	prompt string
	clone  Clone
	driver terminal.Driver

	// worktree is the item's worktree the session starts in, or would, or nil when it
	// starts in the clone.
	worktree *Worktree

	// check is the pull request's file check, or nil when its files are not checked.
	check *sensitive.Check

	// running holds a launch back for the sessions running where it would start, or is
	// nil. A plan held back for them is not finished: it has no file check or prompt.
	running *Hold

	// alongside is the running-session hold the user confirmed launching beside, as its key,
	// or "": start checks the folder again against it (claimFolder).
	alongside string

	// showItem is set for a launch whose item's page is shown beside the agent in a terminal
	// that hosts launches (LaunchSettings.PaneShowsItem).
	showItem bool

	// task is a repository's launch's task, the base of its worktree's name, as
	// deps-20261121 or, for a fix of a security alert, sec-net-20261121, and "" for an
	// item's launch. row then holds the repository alone: no
	// item, a kind, or a number, its URL the repository's, and its title the prompt's name.
	task string

	// tmpl is a repository's launch's prompt, which is filled in again for the worktree
	// made, whose name may not be the one planned; nil for an item's launch.
	tmpl *prompts.Template

	// alert is the security alert a repository's launch with a prompt for alerts fixes,
	// whose values fill the prompt in, and alertKey its key, as the Security tab names it,
	// which the fix is recorded under; nil and "" for any other launch.
	alert    *prompts.Alert
	alertKey string

	// batch is the batch a repository's launch with a batch prompt takes on, the fix units
	// whose checklist fills the prompt in, which the fix is recorded with; nil for any other
	// launch.
	batch *PlannedBatch

	// run is the failed workflow run a repository's launch with a prompt for failed runs
	// fixes, whose values fill the prompt in, and from the branch it starts from in place of
	// the repository's own; nil and "" for any other launch.
	run  *FailedRun
	from string

	// taken are the tasks a fix's worktree may not take, the repository's fixes' recorded
	// tasks (FixTasks); none for any other launch.
	taken []string

	// tell reports a launch that asks a fix pass to tell the pull request's author on
	// GitHub (tellAuthor).
	tell bool
}

// worktreeName is the item's worktree name, or a repository's launch's, as planned or as
// made, or "" when the session starts in the clone.
func (p planned) worktreeName() string {
	switch {
	case p.worktree == nil:
		return ""
	case p.task != "":
		return p.worktree.Task
	default:
		return item.WorktreeName(p.row.Kind, p.row.Number)
	}
}

// atHead reports a session that starts in a pull request's worktree, which holds its
// files from the moment it starts.
func (p planned) atHead() bool {
	return p.worktree != nil && p.row.Kind == item.KindPR
}

// checkedHead is the pull request's head commit whose files the launch checked, or "".
func (p planned) checkedHead() string {
	if p.check == nil || p.row.Kind != item.KindPR {
		return ""
	}

	return strings.ToLower(p.check.Head)
}

// onPRHead reports a session that starts in a pull request's worktree at its head: one
// made now, from the head fetched for it, or one whose commit is the head the launch
// checked or the last refresh read. A worktree resumed after the pull request moved on,
// or taken over from an older session, is not, so its prompt asks the agent to check
// the pull request out.
func (p planned) onPRHead() bool {
	if !p.atHead() {
		return false
	}

	if p.worktree.Action == WorktreeCreate {
		return true
	}

	head := cmp.Or(p.checkedHead(), strings.ToLower(p.row.HeadOID))

	return head != "" && strings.EqualFold(p.worktree.Head, head)
}

// worktreeRequest asks for the item's worktree in the launch's clone, made at the head
// the launch checked when it checked one, or, for a repository's launch, for its task's new
// worktree, which has no item, base, or head. An issue's worktree and a task's start from
// the launch's start branch (startBranch); a pull request's starts from its own head, so
// it is handed GitHub's default branch as ever.
func (p planned) worktreeRequest() WorktreeRequest {
	from := p.startBranch()
	if p.task == "" && p.row.Kind == item.KindPR {
		from = p.row.DefaultBranch
	}

	return WorktreeRequest{
		Clone: p.clone.Dir, Remote: p.clone.Remote, Owner: p.row.Owner, Name: p.row.Name, Kind: p.row.Kind,
		Number: p.row.Number, DefaultBranch: from, Base: p.row.BaseRef, Head: p.checkedHead(), Task: p.task,
		Taken: p.taken,
	}
}

// startBranch is the branch the launch's new work starts from and its pull request opens
// against: the repository's base branch when its launch defaults set one, else GitHub's
// default branch as the inbox last stored it, "" when neither is known. A fix of a failed
// run on a branch of its own starts from that one instead.
func (p planned) startBranch() string {
	return cmp.Or(p.from, p.res.BaseBranch, p.row.DefaultBranch)
}

// fromSettings reports a worktree the launch makes from the base branch the repository's
// launch defaults set, rather than from GitHub's default branch: an issue's or a task's
// new one.
func (p planned) fromSettings() bool {
	return p.from == "" && p.res.BaseBranch != "" && p.worktree != nil && p.worktree.Action == WorktreeCreate &&
		(p.task != "" || p.row.Kind != item.KindPR)
}

// planMode is what a plan is for.
type planMode int

// The plans: a preview, which is never held back and asks GitHub nothing; a launch, held
// back for a session running where it starts and for the pull request's files as GitHub
// has them now; and a resume, held back for both too, with the files as last checked, so
// it asks GitHub nothing either.
const (
	planPreview planMode = iota
	planLaunch
	planResume
)

// plan works out a launch of the session ref names. The terminal driver is chosen before
// the clone is resolved, so an OS without terminal support fails before anything runs or
// is written. A pull request's files are checked last, against GitHub for a launch, so a
// launch that cannot be planned asks GitHub nothing. A resume has no prompt to fill in.
func (s *Service) plan(ctx context.Context, req LaunchRequest, mode planMode, ref sessionRef) (planned, error) {
	w, err := s.loadWorld(ctx)
	if err != nil {
		return planned{}, err
	}

	row, err := s.loadItem(ctx, req.ItemID)
	if err != nil {
		return planned{}, err
	}

	res, profile, prompt, err := resolve(w, row.subject(w.policy), req)
	if err != nil {
		return planned{}, err
	}

	tmpl, err := prompt.Template()
	if err != nil {
		return planned{}, err
	}

	override, alongside := personsChoices(req)

	p, err := s.place(ctx, w, row, res, Request{
		Item: row.item(w.policy), Agent: res.Agent.ID, Profile: effectiveProfile(profile, res),
		FullAccessOverride: override, SessionName: sessionName(prompt.Nickname, row),
		SessionID: ref.id, ResumeID: ref.resume, TakeOver: ref.takeOver, Fast: res.Fast.Value,
		UseAPIKey: w.settings.APIKeys[res.Agent.ID], Fence: ref.fence,
	})
	if err != nil {
		return planned{}, err
	}

	// A launch held back for a running session asks GitHub nothing: confirmed, it plans
	// again and checks the files then. A preview is never held.
	p.alongside = alongside

	if p.running = s.runningHold(ctx, p, alongside, mode != planPreview); p.running != nil {
		return p, nil
	}

	if p.check, err = s.fileCheck(ctx, row.ID, checkFor(mode, req)); err != nil && !errors.Is(err, sensitive.ErrNotChecked) {
		return planned{}, err
	}

	if p.plan.NoPrompt {
		return p, nil
	}

	data := withRoutine(row.promptData(w.policy, p.startBranch(), profile.Name, "", p.check), req.Routine)
	p.prompt, err = s.fillIn(ctx, withOverride(data, override), prompt.Nickname, tmpl, p)
	p.tell = tellAuthor(req, w.settings.FixTellAuthor, data.OutsideContributor)

	return p, err
}

// tellAuthor reports whether the launch req asks a fix pass to tell the pull request's
// author on GitHub: the user's own choice, else setting on a teammate's pull request. An
// outside contributor's is told only when the user ticked the box, and a routine's launch
// never tells: nobody asked.
func tellAuthor(req LaunchRequest, setting, outside bool) bool {
	switch {
	case req.Routine != nil:
		return false
	case req.TellAuthor != nil:
		return *req.TellAuthor
	default:
		return setting && !outside
	}
}

// place works out where and how a launch runs: the terminal driver, the clone, the
// item's worktree when the launch uses one, the agent binary, and the plan for req, which
// needs only its directory and binary filled in. The worktree is only planned here; Launch
// makes it once the launch is not held back.
func (s *Service) place(ctx context.Context, w world, row launchItemRow, res Resolution, req Request) (planned, error) {
	p := planned{row: row, res: res, showItem: w.settings.PaneShowsItem}

	var err error

	if p.driver, err = s.registry.Get(w.settings.Terminal); err != nil {
		return planned{}, err
	}

	roots, err := w.settings.roots(s.home, s.reader)
	if err != nil {
		return planned{}, err
	}

	if p.clone, err = s.resolveClone(ctx, row.repoRef(), roots); err != nil {
		return planned{}, err
	}

	return s.placeIn(ctx, p, req)
}

// placeIn finishes placing p, whose terminal driver and clone are worked out: the agent
// binary, the worktree when the launch uses one, which is only planned here, and the plan
// for req, which needs only its directory and binary filled in.
func (s *Service) placeIn(ctx context.Context, p planned, req Request) (planned, error) {
	var err error

	if req.BinaryPath, err = s.finder.Find(p.res.Agent.Command); err != nil {
		return planned{}, uierr.New(fmt.Sprintf("%s isn't installed (%s wasn't found).", p.res.Agent.Name,
			p.res.Agent.Command), fmt.Errorf("find %s: %w", p.res.Agent.Command, err))
	}

	req.Dir = p.clone.Dir

	if p.res.Worktree.Value {
		if s.worktrees == nil {
			return planned{}, ErrNoWorktrees
		}

		wt, planErr := s.worktrees.PlanWorktree(ctx, p.worktreeRequest())
		if planErr != nil {
			return planned{}, planErr
		}

		p.worktree, req.Dir = &wt, wt.Path
	}

	if p.plan, err = BuildPlan(req); err != nil {
		return planned{}, fmt.Errorf("plan the launch: %w", err)
	}

	return p.forHost(), nil
}

// ensureWorktree finds or makes the item's worktree the planned launch starts in, and
// starts the plan there. A launch in the clone has nothing to make.
func (s *Service) ensureWorktree(ctx context.Context, p *planned) error {
	if p.worktree == nil {
		return nil
	}

	wt, err := s.worktrees.EnsureWorktree(ctx, p.worktreeRequest())
	if err != nil {
		return p.unfetchedBase(err)
	}

	p.worktree, p.plan.Dir = &wt, wt.Path

	return nil
}

// unfetchedBase adds to err, a worktree that couldn't be made, where its branch was set,
// when it was to start from the repository's base branch and that branch couldn't be
// fetched with no copy fetched before (ErrStartUnfetched): the name may be wrong, or the
// branch gone from the remote, and only the settings say where it came from.
func (p planned) unfetchedBase(err error) error {
	if !p.fromSettings() || !errors.Is(err, ErrStartUnfetched) {
		return err
	}

	return uierr.New(textutil.EndSentence(uierr.Message(err))+" "+baseBranchNote(p.res.BaseBranch), err)
}

// baseBranchNote says where a repository's base branch is set.
func baseBranchNote(branch string) string {
	return fmt.Sprintf("This repository's base branch is set to %s in Settings → Repositories → Launch defaults.",
		branch)
}

// fileCheckKind is which file check a plan reads.
type fileCheckKind int

// The file checks: the last one stored, one as of now, and one as of now under the
// unattended scope, for a routine's launch.
const (
	checkStored fileCheckKind = iota
	checkNow
	checkUnattended
)

// personsChoices are what only a person may choose for a launch: lifting the outside
// contributor restriction, and starting beside a session. A routine's launch takes
// neither, whatever its request says.
func personsChoices(req LaunchRequest) (override bool, alongside string) {
	if req.Routine != nil {
		return false, ""
	}

	return req.FullAccessOverride, req.Alongside
}

// checkFor is the file check a plan for mode reads: as of now for a launch, under the
// unattended scope for a routine's, and the last one stored for a preview or a resume.
func checkFor(mode planMode, req LaunchRequest) fileCheckKind {
	switch {
	case mode != planLaunch:
		return checkStored
	case req.Routine != nil:
		return checkUnattended
	default:
		return checkNow
	}
}

// fileCheck returns an item's file check, as kind says. It returns sensitive.ErrNotChecked
// for an item whose files are not checked, and for every item when the service has no
// FileChecker.
func (s *Service) fileCheck(ctx context.Context, itemID int64, kind fileCheckKind) (*sensitive.Check, error) {
	if s.files == nil {
		return nil, sensitive.ErrNotChecked
	}

	var (
		check *sensitive.Check
		err   error
	)

	switch kind {
	case checkNow:
		check, err = s.files.CheckFiles(ctx, itemID)
	case checkUnattended:
		check, err = s.files.CheckFilesUnattended(ctx, itemID)
	case checkStored:
		check, err = s.files.StoredFiles(ctx, itemID)
	}

	switch {
	case errors.Is(err, sensitive.ErrNotChecked):
		return nil, err
	case err != nil:
		return nil, fmt.Errorf("check the pull request's files: %w", err)
	default:
		return check, nil
	}
}

// recordSession records the session started in the item's worktree, with its agent. The
// launch has started by then, and a missing record only means the Worktrees view shows
// an older session, so a failure is logged rather than returned. A repository's launch's
// worktree has no record to touch, as the maker keeps none of it.
func (s *Service) recordSession(ctx context.Context, p planned) {
	if s.sessions == nil || p.worktree == nil || p.task != "" {
		return
	}

	err := s.sessions.Touch(ctx, p.clone.Dir, p.worktreeName(), p.res.Agent.ID, s.clock.Now())
	if err != nil {
		s.logger.WarnContext(ctx, "could not record the session", "error", err)
	}
}

// trustDir marks the directory the session starts in trusted in the agent config the
// session reads (the profile's config directory, or the agent's default), with the clone
// too when that is a worktree, since an agent may judge a worktree by its repository. The
// agent would otherwise stop at its workspace trust question, or start with less access
// than the launch chose.
func (s *Service) trustDir(ctx context.Context, p planned) error {
	truster, ok := s.trust[p.res.Agent.ID]
	if !ok || truster == nil {
		return nil
	}

	dirs := []string{p.plan.Dir}
	if p.plan.Dir != p.clone.Dir {
		dirs = append(dirs, p.clone.Dir)
	}

	if err := truster.Trust(ctx, p.plan.Env[p.res.Agent.ConfigEnv], dirs); err != nil {
		return fmt.Errorf("trust %s for %s: %w", paths.Tilde(p.plan.Dir, s.home), p.res.Agent.Name, err)
	}

	return nil
}

// fillIn fills in a launch's prompt from the item's data, adding the signed-in account,
// the clone's remote, a pull request's head as the launch checked it, and the planned
// session.
func (s *Service) fillIn(ctx context.Context, data prompts.Data, nickname string, tmpl *prompts.Template,
	p planned,
) (string, error) {
	viewer, err := s.items.ViewerLogin(ctx)
	if err != nil {
		return "", err
	}

	data.Me, data.Remote = viewer, p.clone.Remote

	if data.IsPR {
		data.HeadCommit = cmp.Or(p.checkedHead(), data.HeadCommit)
	}

	data = data.WithSession(p.worktree != nil, p.onPRHead())

	text, err := tmpl.Render(data)
	if err != nil {
		return "", fmt.Errorf("fill in the %q prompt: %w", nickname, err)
	}

	return text, nil
}

// preview describes a planned launch for the UI, with home shown as ~.
func (p planned) preview(home string) Preview {
	args := make([]string, 0, len(p.plan.Args))
	for _, arg := range p.plan.Args {
		args = append(args, tildeIn(arg, home))
	}

	markers := agent.SessionEnv()
	env := make([]string, 0, len(p.plan.Unset)+len(p.plan.Env))
	inherited := []string{}

	for _, name := range p.plan.Unset {
		if slices.Contains(markers, name) {
			inherited = append(inherited, name)

			continue
		}

		env = append(env, "unset "+name)
	}

	for _, name := range slices.Sorted(maps.Keys(p.plan.Env)) {
		env = append(env, name+"="+tildeIn(p.plan.Env[name], home))
	}

	command := p.res.Agent.Command + " <prompt> " + agent.Join(args)
	if p.plan.PromptLast {
		command = p.res.Agent.Command + " " + agent.Join(args) + " <prompt>"
	}

	preview := Preview{
		Resolution: p.res,
		Dir:        paths.Tilde(p.plan.Dir, home),
		Command:    strings.Join(strings.Fields(command), " "),
		Env:        env,
		Inherited:  inherited,
		Permission: p.plan.Permission,
		Prompt:     p.prompt,
	}

	if p.driver != nil {
		preview.Terminal = p.driver.ID()
	}

	if wt := p.worktree; wt != nil {
		preview.Worktree = &WorktreePlan{
			Name: p.worktreeName(), Path: paths.Tilde(wt.Path, home), Branch: wt.Branch, Action: wt.Action,
			Base: wt.Base, Dirty: wt.Dirty, BaseFromSettings: p.fromSettings(),
		}
	}

	return preview
}

// tildeIn writes home as ~ wherever it appears in s, for display.
func tildeIn(s, home string) string {
	if home == "" || home == "/" {
		return s
	}

	return strings.ReplaceAll(s, home, "~")
}

// sessionName names a session in the agent's prompt box, its resume list, and the
// terminal's title: the prompt's nickname, then the repository and the item's number.
func sessionName(nickname string, row launchItemRow) string {
	return fmt.Sprintf("%s · %s#%d", nickname, row.Name, row.Number)
}

// roots builds the repository locations the settings name, the other locations read
// through reader.
func (l LaunchSettings) roots(home string, reader *localrepos.Reader) (localrepos.Roots, error) {
	return localrepos.NewRoots(l.CloneRoot, l.CloneLocations, home, localrepos.WithReader(reader))
}

// resolveClone finds the clone a launch starts in. A cached path is used while the
// repository locations hold it and it is still a clone of the repository; otherwise the
// locations are scanned and the match is cached for next time. A launch so never starts in
// a clone, nor makes a worktree beside one, that no listing or sweep sees.
func (s *Service) resolveClone(ctx context.Context, ref repoRef, roots localrepos.Roots) (Clone, error) {
	if clone, ok := s.cachedClone(ctx, ref, roots); ok {
		return clone, nil
	}

	if err := ctx.Err(); err != nil {
		return Clone{}, err
	}

	match, err := localrepos.Resolver{Roots: roots, Home: s.home, Git: s.git}.Resolve(ctx, ref.name)
	if err != nil {
		return Clone{}, err
	}

	if match.Repo.Path != ref.localPath {
		s.cacheClonePath(ctx, ref.id, match.Repo.Path)
	}

	return Clone{Dir: match.Repo.Path, Remote: match.MatchedRemote}, nil
}

// cachedClone validates the cached clone path: the repository locations must hold it,
// which costs no git, and it must still be a git working tree with a remote that points at
// the repository.
func (s *Service) cachedClone(ctx context.Context, ref repoRef, roots localrepos.Roots) (Clone, bool) {
	if ref.localPath == "" || !roots.Holds(ref.localPath) {
		return Clone{}, false
	}

	return s.cloneAt(ctx, ref)
}

// cloneAt reads the cached clone path as a clone of the repository, wherever it is.
func (s *Service) cloneAt(ctx context.Context, ref repoRef) (Clone, bool) {
	if ref.localPath == "" {
		return Clone{}, false
	}

	local, err := localrepos.Inspect(ctx, ref.localPath, s.git)
	if err != nil {
		return Clone{}, false
	}

	remote, ok := local.RemoteFor(ref.name)
	if !ok {
		return Clone{}, false
	}

	return Clone{Dir: local.Path, Remote: remote}, true
}

// cacheClonePath remembers a repository's clone. A failure only costs a rescan next
// time, so it is logged rather than failing the launch.
func (s *Service) cacheClonePath(ctx context.Context, repoID int64, path string) {
	if err := s.items.RememberClone(ctx, repoID, path); err != nil {
		s.logger.WarnContext(ctx, "could not remember a repository's local clone", "error", err)
	}
}
