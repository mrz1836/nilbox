// Package secalerts is the Security tab's core (Labs, off until the user turns it on): it
// reads every open Dependabot, code scanning, and secret scanning alert on the repositories
// the user clones and pins, keeps them in the tables it owns, groups them into cards by what
// fixes them, and keeps the user's own triage of them, on this Mac alone.
//
// A sweep reads them, never two at once: on its own as often as the settings say (every 30
// minutes by default, while the switch is on; Sweeper), at once when the switch is turned
// on, and on Check now. It reads the repository set first (the clones in the repository
// locations whose origin is on GitHub, plus the pinned repositories, less the muted ones, a
// repository's own rule over its org's), then Dependabot's alerts of every repository in it
// through one GraphQL query per 50 (about a point each), then each repository's code
// scanning and secret scanning alerts through one REST read each, sent with the last answer's
// ETag, so GitHub answers a free 304 while nothing changed, at most four at a time, and held
// while the REST budget is down to its last hundredth. Generic secrets, which GitHub's
// default secret list leaves out, are a read of their own, once a day and on Check now, only
// where secret scanning is on and while their switch is.
//
// What each read learned of its list is kept per repository (security_repo_caps): whether
// the list is on, the ETag, how the read went. A list GitHub says is off is asked again only
// a week later, one it refused or hid a day later, and one it refused for want of a scope
// only on Check now, which asks every list again; the window gets the `gh auth refresh -s
// <scope>` command for the last. A change of the pinned and muted repositories reaches the
// tab at once, asking GitHub nothing (Sweeper.RulesChanged).
//
// An alert leaves only when a complete read of its list says it is no longer open: never on
// a read GitHub answered in part, cut short past it, refused, said the list is off, or that
// failed, and a repository that leaves the set stops showing without its alerts recorded as
// closed. A secret is never stored: GitHub is asked to leave it out, and the client never
// decodes one.
//
// Each repository's row on a card says what is already happening about its alerts there
// (RowState, rows.go), from what the app already holds, asking GitHub nothing: a fix's
// agent session (security_fixes, which the launches write), a session or an Autopilot
// routine on a related pull request, the fix's or Dependabot's pull request, another that
// bumps the package, a merge waiting for GitHub, Dependabot saying it couldn't, the user's
// triage. The same exact rules relate the inbox's pull requests to the alerts for their
// chip (Related, related.go). A fix is resolved, in the sweep's own transaction, once its
// alerts close or its pull request closes unmerged. A related merge has its repository
// read again on its own for an hour (rereads.go), and what a sweep finds new or fixed is
// told through the notifications (Notices, notices.go), a first read summed up.
//
// A Go advisory's card also has a row for each clone with no alert of it whose go.mod, at
// origin's default branch, requires its module at a version it covers (its blast radius,
// radius.go): from the clones alone, through the Deps page's read of them (Manifests), kept
// in memory, asking GitHub nothing and telling no banner.
package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

const (
	// RestParallel is how many REST reads a sweep sends at once, at most.
	RestParallel = 4

	// DisabledFor is how long a list GitHub said is off goes before it is asked again,
	// unless Check now asks first.
	DisabledFor = 7 * 24 * time.Hour

	// GenericEvery is how often the generic secrets are read, Check now aside.
	GenericEvery = 24 * time.Hour

	// ClosedRead is how long after GitHub closed an alert the view and the blast radius still
	// read it, for what follows a fix (a clone behind GitHub), as long as the trend's window,
	// TrendDays. A Dependabot alert whose advisory is open on some repository is read however
	// long ago it closed.
	ClosedRead = 30 * 24 * time.Hour

	// ClosedKept is how long an alert GitHub closed is kept: ClosedRead, and five days more
	// that the trend alone reads, so a whole window of local days always has its closes.
	ClosedKept = ClosedRead + 5*24*time.Hour

	// MaxTargets is the most cards and alerts one triage sets aside or brings back.
	MaxTargets = 500
)

var (
	// ErrSignedOut wraps a read that found no GitHub token to read with, as when no one is
	// signed in to gh: the sweep stops there, reading nothing more.
	ErrSignedOut = errors.New("no GitHub token to read the alerts with")

	// ErrUnknownOrder is returned for an order of the Security tab this build doesn't know.
	ErrUnknownOrder = errors.New("unknown order of the Security tab")

	// ErrSampleRepository is returned for a clone asked for while sample alerts stand in for
	// the user's own (StandIn): their repositories are samples, never cloned.
	ErrSampleRepository = errors.New("a sample alert's repository, not one of the user's")
)

// GitHub is what a sweep asks GitHub, through the GitHub client's security reads, with a
// token core borrows (github.WithToken): Dependabot's alerts of many repositories, with the
// pull requests of the fix branches named, and one repository's code scanning or secret
// scanning alerts, conditional on etag, and, for secret scanning, of the types named, none
// for GitHub's default list; and every range of versions the Go advisories named cover in
// Go's ecosystem, by GHSA ID, many in one request. A read with no token to read with returns an error matching
// ErrSignedOut. Core adapts *github.Client; a build from source can stand fixtures in for it.
type GitHub interface {
	SecurityAlerts(
		ctx context.Context, repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
	) (map[string]github.RepoAlerts, error)
	CodeScanningAlerts(ctx context.Context, r repo.Name, etag string) (*github.AlertList[github.CodeScanningAlert], error)
	SecretScanningAlerts(
		ctx context.Context, r repo.Name, etag string, types ...string,
	) (*github.AlertList[github.SecretScanningAlert], error)
	AdvisoryRanges(ctx context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error)
}

// Clones are the user's clones in the repository locations whose origin is on GitHub, each
// once. Complete is false when a location other than the clone root couldn't be read, so a
// clone missing from Repos may still be there.
type Clones struct {
	Repos    []repo.Name
	Complete bool

	// Dirs are where each clone is, by its repository's key (repo.Name.Key): its folder,
	// and the folder as the window shows it, under ~ when it is in the home folder.
	Dirs map[string]CloneDir
}

// CloneDir is where a clone is: its folder, and the folder as the window shows it.
type CloneDir struct {
	Path    string
	Display string
}

// Repos is where a sweep learns which repositories it reads: the clones, and the pinned and
// muted repositories and orgs. Core adapts the settings, localrepos, and the prefs.
type Repos interface {
	Clones(ctx context.Context) (Clones, error)
	RepoRules(ctx context.Context) (reporules.Rules, error)
}

// Settings reads the Security tab's settings as stored now; core adapts the prefs settings
// writes.
type Settings interface {
	Security(ctx context.Context) (securityprefs.Config, error)
}

// InboxPull is one of the inbox's pull requests, as the inbox stored it: what relates it to
// an alert (its repository, number, head branch, and title, which may bump a package), and
// what the row shows of it (its checks, its review, and an auto-merge bot's approval).
type InboxPull struct {
	ItemID int64
	Repo   repo.Name
	Number int
	Title  string
	URL    string
	Branch string

	// Checks is GitHub's overall result of its checks (SUCCESS, FAILURE, ERROR, PENDING, or
	// EXPECTED), "" until its details were read or when it has none; Review is its review
	// decision (APPROVED, CHANGES_REQUESTED, or REVIEW_REQUIRED), "" for none required.
	Checks string
	Review string

	// MergeBot is the auto-merge bot whose approval merges it once its checks pass, "" for
	// none, and AutoMerge whether GitHub's own auto-merge is on.
	MergeBot  string
	AutoMerge bool

	// IsCrossRepository reports one from a fork, which is never a fix's: its branch,
	// whatever its name, isn't the task branch.
	IsCrossRepository bool
}

// Items reads the inbox's pull requests as stored, every list's, asking GitHub nothing.
// Core adapts the inbox's snapshot.
type Items interface {
	Pulls(ctx context.Context) ([]InboxPull, error)
}

// AgentSession is an agent session the sessions follow, as they list it: the item it works
// on (none, ItemID 0 and Number 0, for a repository's launch, as a fix is), the folder it
// runs in, and where it stands. The window shows a session from its own list of the
// sessions, by ID, as the inbox's cards do; the rows read where it stands to decide their
// state.
type AgentSession struct {
	ID     string
	Agent  agent.ID
	ItemID int64
	Repo   repo.Name
	Number int

	// Dir is the absolute folder it runs in: a fix's task worktree, for a fix's session.
	// Prompt is the nickname of the prompt it started with, "" for one resumed, and
	// LaunchedAt when it started: what the window's session panel says of it while the
	// window can't find it in its own list of the sessions, as while sample alerts stand in.
	Dir        string
	Prompt     string
	LaunchedAt time.Time

	// Active reports its agent at work or waiting for the user (starting, working, needing
	// an approval or an answer, or running where it can't be asked how it is), which keeps
	// a fix's row Fixing; one idle, failed, or ended isn't. NeedsYou reports it waiting for
	// the user's approval or answer, and Ended one whose agent quit.
	Active   bool
	NeedsYou bool
	Ended    bool

	// Since is when it came to the state it is in, and CanFocus whether Show in terminal can
	// bring its tab forward.
	Since    time.Time
	CanFocus bool
}

// Sessions reads the agent sessions the sessions follow, newest first, those that ended
// lately included, none while the app doesn't follow sessions, asking nothing; and the
// newest message the session with id wrote that shows a checklist (fixlist.Marker alone on
// a line), else its last message, whole, however long, from the agent's own files on this
// Mac, which a batch's follower reads its checklist from (batchfollow.go), so an agent that
// says more after its list is read all the same: partial reports only the start the
// sessions keep of its last message, as when the agent's files can't be read. Core adapts
// the sessions, the checklist through sessions.WholeWordsHolding.
type Sessions interface {
	List(ctx context.Context) ([]AgentSession, error)
	Checklist(ctx context.Context, id string) (text string, partial bool, err error)
}

// RoutineOn is an Autopilot routine on an item: running there, or due to run next, with
// what it does next, in words ("Fix the checks · when its checks fail").
type RoutineOn struct {
	RoutineID int64
	Routine   string
	Next      string
}

// Routines reads what Autopilot is doing, or will do next, on the items with ids, by item,
// from its own state alone; none while Autopilot is off. Core adapts Autopilot's service.
type Routines interface {
	OnItems(ctx context.Context, ids []int64) (map[int64]RoutineOn, error)
}

// Notice is something a sweep found that the user's banners may tell: what it is (Kind,
// whose switch in Settings → Notifications decides the banner), its sentence and what
// follows it, the page a click opens on GitHub ("" for none), the repository it is about,
// the zero name when it is about many, and the key of the one card it is about, which a
// click opens in the Security tab ("" when it sums up many).
type Notice struct {
	Kind  NoticeKind
	Title string
	Body  string
	URL   string
	Repo  repo.Name
	Card  string
}

// Notices records what a sweep found and shows its banners, a burst of them summed up in
// one, as the inbox's are. Core adapts the notifications.
type Notices interface {
	Notice(ctx context.Context, n Notice)
}

// Budget says whether the REST reads wait: GitHub's REST budget, as the app's responses
// last left it, is down to its last hundredth (budget.Reserve) until it refills at until.
// Core adapts the budget's gauge.
type Budget interface {
	RESTHeld(ctx context.Context) (until time.Time, held bool)
}

// Config holds a Service's dependencies. Pool, GitHub, Repos, and Settings are required.
type Config struct {
	// Pool is the database the alerts are kept in, and the preferences the tab's order is
	// kept under (KeySortOrder).
	Pool     *sql.DB
	GitHub   GitHub
	Repos    Repos
	Settings Settings

	// Budget holds the REST reads while the budget is low; nil never holds them.
	Budget Budget

	// Items, Sessions, and Routines are what the rows read of what is already happening
	// about their alerts (the inbox's pull requests, the agent sessions, and Autopilot);
	// nil reads none of it. Notices hears what a sweep found new or fixed; nil tells
	// nothing.
	Items    Items
	Sessions Sessions
	Routines Routines
	Notices  Notices

	// Manifests reads the clones' Go requirements, which a Go advisory's blast radius is
	// worked out from; nil reads none, and no card has one.
	Manifests Manifests

	// Inbox reads now the related pull requests a sweep found that the inbox doesn't hold,
	// each once; nil hands it none. It is the user's own inbox whatever source stands in, and
	// hears nothing while one does.
	Inbox Inbox

	// Home is the user's home folder, under which a folder written with ~, as a fix's task
	// worktree may be, is read.
	Home string

	// Clock stamps every row and decides what is due; nil is the system clock. The
	// Sweeper's waits run on the real clock.
	Clock clock.Clock

	// Location is where the user's days begin and end, which the trend counts by (Trend); nil
	// is the system's own, time.Local.
	Location *time.Location

	// Events hears event.SecurityUpdated; nil drops it.
	Events event.Sink

	// Logger receives the sweeps' failures; nil discards them.
	Logger *slog.Logger
}

// Service keeps the Security tab's alerts and serves the window what it shows. It is safe
// for concurrent use.
type Service struct {
	// swap guards the source the Service reads and keeps the alerts in (db, q, gh, repos,
	// budget, items, sessions, routines, notices, manifests, and sample): each of its calls holds it
	// to read for as long as it runs, and StandIn holds it to write as it changes them, so
	// no call ever reads one source and writes another. base is the Config's own, and
	// sample reports a source standing in for it.
	swap      sync.RWMutex
	base      source
	db        *sql.DB
	q         *queries.Queries
	gh        GitHub
	repos     Repos
	budget    Budget
	items     Items
	sessions  Sessions
	routines  Routines
	notices   Notices
	manifests Manifests
	sample    bool

	// prefsDB and prefs keep the tab's order, on the Config's own pool whatever the
	// source.
	prefsDB *sql.DB
	prefs   *prefs.Store

	settings Settings
	inbox    Inbox
	home     string
	clock    clock.Clock
	loc      *time.Location
	events   event.Sink
	logger   *slog.Logger

	// running holds the one sweep at a time: a sweep sends into it to start, and takes its
	// send back once it ends.
	running chan struct{}

	// mu guards what follows.
	mu sync.Mutex

	// on is the switch as the Sweeper last heard it, or read it until it heard (heard),
	// and pending a sweep asked for at once, by the switch turned on, which asks every list
	// again.
	on      bool
	heard   bool
	pending bool

	// stop ends the sweep running, nil while none runs.
	stop context.CancelFunc

	// swept is when the last sweep ended, zero before one in this run, sweepErr what
	// stopped it from reading everything it meant to, and heldUntil when the REST budget
	// it waited for refills, zero when it waited for none.
	swept     time.Time
	sweepErr  error
	heldUntil time.Time

	// related is what the rows last related to an alert, by repository and number, which
	// tells a merge of a pull request already gone from the inbox apart.
	related map[pullKey]relatedPull

	// dirs are where each clone is, by its repository's key, as the last listing of the
	// clones found them, which the rows name: held here alone, never stored.
	dirs map[string]CloneDir

	// radius is the clones' Go requirements the last sweep that found a Go advisory open
	// read (readRadius), which each view works the blast radius out from, nil for none: held
	// here alone, never stored.
	radius *GoClones

	// onMerged hears the related pull requests a sweep's reads found merged, for their
	// repositories to be read again, and onStandIn has the timed sweep read how often to
	// sweep again: both the Sweeper's.
	onMerged  func([]MergedPull)
	onStandIn func()

	// held are the merges the inbox reported while a source stood in, kept for the
	// Config's own until it is back (StandIn).
	held []MergedPull

	// progress is how far the sweep running has got, nil while none runs (Status).
	progress *sweepProgress

	// atWork is, by fix, whether a session of it was at work when the sessions were last
	// looked at (settledFixes), and asked the related pull requests handed to the inbox to
	// read (unheldPulls), each once; onPulls, the Sweeper's, hears those to hand it.
	atWork  map[int64]bool
	asked   map[pullKey]bool
	onPulls func([]PullRef)

	// looked is, by batch, when a session of it still open was last read, and whether one
	// was at work then (followHeld), which spares reading it again within ProgressEvery and
	// decides nothing else; looking holds one look at the batches at a time, the Sweeper's or
	// a sweep's.
	looked  map[int64]batchRead
	looking sync.Mutex

	// gen counts the changes of what a view reads from memory rather than the database (the
	// clones' folders, dirs; the clones' read, radius; and the source standing in, use),
	// which every view's key holds (cache.go).
	gen uint64

	// views is the view as last built and the builds in flight, chips the same of Related,
	// and decoded the alerts as last decoded: each guarded by its own lock (cache.go).
	views   viewCache
	chips   chipsCache
	decoded decodes
}

// NewService returns a Service.
func NewService(cfg Config) *Service {
	s := &Service{
		base: source{
			db: cfg.Pool, q: queries.New(cfg.Pool), gh: cfg.GitHub, repos: cfg.Repos, budget: cfg.Budget,
			items: cfg.Items, sessions: cfg.Sessions, routines: cfg.Routines, notices: cfg.Notices,
			manifests: cfg.Manifests,
		},
		prefsDB: cfg.Pool, prefs: prefs.New(cfg.Pool, cfg.Clock), settings: cfg.Settings, inbox: cfg.Inbox,
		home: cfg.Home, clock: clock.Or(cfg.Clock), loc: cfg.Location, events: event.Or(cfg.Events),
		logger: logging.Or(cfg.Logger), running: make(chan struct{}, 1), related: map[pullKey]relatedPull{},
		atWork: map[int64]bool{}, asked: map[pullKey]bool{}, looked: map[int64]batchRead{},
	}

	if s.loc == nil {
		s.loc = time.Local //nolint:gosmopolitan // the trend counts the user's own days
	}

	s.use(s.base)

	return s
}

// now is the clock's time, in UTC to the microsecond, as every row is stamped.
func (s *Service) now() time.Time {
	return s.clock.Now().UTC().Truncate(time.Microsecond)
}
