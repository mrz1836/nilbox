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
package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/logging"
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

	// ClosedKept is how long an alert GitHub closed is kept, for what follows a fix to read.
	ClosedKept = 30 * 24 * time.Hour

	// MaxTargets is the most cards and alerts one triage sets aside or brings back.
	MaxTargets = 500
)

// ErrSignedOut wraps a read that found no GitHub token to read with, as when no one is
// signed in to gh: the sweep stops there, reading nothing more.
var ErrSignedOut = errors.New("no GitHub token to read the alerts with")

// GitHub is what a sweep asks GitHub, through the GitHub client's security reads, with a
// token core borrows (github.WithToken): Dependabot's alerts of many repositories, with the
// pull requests of the fix branches named, and one repository's code scanning or secret
// scanning alerts, conditional on etag, and, for secret scanning, of the types named, none
// for GitHub's default list. A read with no token to read with returns an error matching
// ErrSignedOut. Core adapts *github.Client; a build from source can stand fixtures in for it.
type GitHub interface {
	SecurityAlerts(ctx context.Context, repos []repo.Name, fixBranches map[string][]string) (map[string]github.RepoAlerts, error)
	CodeScanningAlerts(ctx context.Context, r repo.Name, etag string) (*github.AlertList[github.CodeScanningAlert], error)
	SecretScanningAlerts(
		ctx context.Context, r repo.Name, etag string, types ...string,
	) (*github.AlertList[github.SecretScanningAlert], error)
}

// Clones are the user's clones in the repository locations whose origin is on GitHub, each
// once. Complete is false when a location other than the clone root couldn't be read, so a
// clone missing from Repos may still be there.
type Clones struct {
	Repos    []repo.Name
	Complete bool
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

// Budget says whether the REST reads wait: GitHub's REST budget, as the app's responses
// last left it, is down to its last hundredth (budget.Reserve) until it refills at until.
// Core adapts the budget's gauge.
type Budget interface {
	RESTHeld(ctx context.Context) (until time.Time, held bool)
}

// Config holds a Service's dependencies. Pool, GitHub, Repos, and Settings are required.
type Config struct {
	Pool     *sql.DB
	GitHub   GitHub
	Repos    Repos
	Settings Settings

	// Budget holds the REST reads while the budget is low; nil never holds them.
	Budget Budget

	// Clock stamps every row and decides what is due; nil is the system clock. The
	// Sweeper's waits run on the real clock.
	Clock clock.Clock

	// Events hears event.SecurityUpdated; nil drops it.
	Events event.Sink

	// Logger receives the sweeps' failures; nil discards them.
	Logger *slog.Logger
}

// Service keeps the Security tab's alerts and serves the window what it shows. It is safe
// for concurrent use.
type Service struct {
	db       *sql.DB
	q        *queries.Queries
	gh       GitHub
	repos    Repos
	settings Settings
	budget   Budget
	clock    clock.Clock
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
}

// NewService returns a Service.
func NewService(cfg Config) *Service {
	return &Service{
		db: cfg.Pool, q: queries.New(cfg.Pool), gh: cfg.GitHub, repos: cfg.Repos, settings: cfg.Settings,
		budget: cfg.Budget, clock: clock.Or(cfg.Clock), events: event.Or(cfg.Events), logger: logging.Or(cfg.Logger),
		running: make(chan struct{}, 1),
	}
}

// now is the clock's time, in UTC to the microsecond, as every row is stamped.
func (s *Service) now() time.Time {
	return s.clock.Now().UTC().Truncate(time.Microsecond)
}
