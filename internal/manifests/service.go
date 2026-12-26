package manifests

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/flight"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
)

// Clones finds the clones in the repository locations: Roots is the clone root and the
// other locations as set now, Dirs lists the clones in them, reading no git
// (localrepos.Roots.Clones), and Origin reads which GitHub repository a clone's origin is,
// if any. Core adapts the settings and localrepos, as it does for Hooks.
type Clones interface {
	Roots(ctx context.Context) (localrepos.Roots, error)
	Dirs(ctx context.Context, roots localrepos.Roots) ([]string, error)
	Origin(ctx context.Context, dir string) (name repo.Name, onGitHub bool, err error)
}

// RuleSource reads the repositories and orgs the user pinned or muted: core reads them
// from the prefs, which settings writes.
type RuleSource interface {
	RepoRules(ctx context.Context) (reporules.Rules, error)
}

// DefaultBranches reads the default branch the app last stored for a repository, "" when
// it stored none. Core adapts the inbox's store.
type DefaultBranches interface {
	DefaultBranch(ctx context.Context, name repo.Name) (string, error)
}

// BaseBranches reads the base branch each repository's launch defaults set, where its new
// work starts and its pull requests open against, such as develop. Core adapts the launch
// defaults' store.
type BaseBranches interface {
	// BaseBranches returns each repository's base branch by its name folded
	// (repo.Name.Key), leaving out those that set none.
	BaseBranches(ctx context.Context) (map[string]string, error)
}

// Git is the read-only git Deps reads clones with, through gitread's allowlist: the
// default branch's tip as the clone last fetched it, HEAD, a commit's tree, the newest
// commit to change a manifest, a blob, whether the clone is shallow, where its FETCH_HEAD
// is, and how far the branch it is on is behind. *gitread.Git.
type Git interface {
	OriginHead(ctx context.Context, dir string) (string, error)
	TrackingCommit(ctx context.Context, dir, branch string) (string, error)
	Head(ctx context.Context, dir string) (string, error)
	Tree(ctx context.Context, dir, commit string, keep func(path string) bool) ([]gitread.TreeEntry, error)
	LastChange(ctx context.Context, dir, from, manifest, lockfile string) (gitread.Commit, error)
	Blob(ctx context.Context, dir, oid string) ([]byte, error)
	Shallow(ctx context.Context, dir string) (bool, error)
	FetchHead(ctx context.Context, dir string) (string, error)
	CurrentBranch(ctx context.Context, dir string) (string, error)
	IsAncestor(ctx context.Context, dir, oid, of string) (bool, error)
	CommitsBetween(ctx context.Context, dir, from, to string) (int, error)
}

// Config holds a Service's dependencies. Clones and Git are required.
type Config struct {
	Clones Clones
	Git    Git

	// Rules reads the pinned and muted repositories, Branches the default branches the
	// app stored. Without Rules nothing is pinned or muted, and without Branches the
	// default branch is the clone's own (gitread.DefaultBranch).
	Rules    RuleSource
	Branches DefaultBranches

	// Bases reads the base branch each repository's launch defaults set, which the page
	// reads a clone at when it has fetched it (see resolveTip). Without it, every clone is
	// read at its default branch.
	Bases BaseBranches

	// Upstream brings the clones up to date with GitHub before a read the user asks for.
	// Without it, every read is of what the clones last fetched.
	Upstream Upstream

	// Terminal opens the user's terminal in a clone, for a row's Open in terminal, and
	// Reveal shows a manifest in Finder, for its Reveal in Finder. Without them, each
	// says it can't.
	Terminal FolderOpener
	Reveal   Revealer

	// DB is the database the repositories the user marked up to date are kept in
	// (deps_checks, which the package owns). Without it, nothing is kept, and no clone is
	// ever marked.
	DB *sql.DB

	Home   string
	Clock  clock.Clock
	Events event.Sink
	Logger *slog.Logger
}

// Service reads every clone's manifests for the Deps page. The window binds it.
type Service struct {
	clones   Clones
	git      Git
	rules    RuleSource
	branches DefaultBranches
	bases    BaseBranches
	upstream Upstream
	terminal FolderOpener
	reveal   Revealer
	checks   checkStore
	home     string
	clock    clock.Clock
	events   event.Sink
	logger   *slog.Logger

	// scanning runs one read of the clones per set of locations at a time; a caller that
	// comes while one runs gets its answer.
	scanning flight.Group[struct{}]

	// turn is held by the read of the clones going now, so one asked for since they moved,
	// which shares no flight with it, starts from what it kept and is kept after it.
	turn chan struct{}

	// lifeMu guards what holds the page's calls and their reads to the app's lifetime
	// (Scans): quitting refuses one once the app quits, and cancels ends each under way, by
	// its number, the last of which was lastHeld. going counts those under way, which Scans
	// waits for.
	lifeMu   sync.Mutex
	quitting bool
	cancels  map[uint64]context.CancelFunc
	lastHeld uint64
	going    sync.WaitGroup

	// mu guards the last read of the clones: whether there is one, the locations, the
	// rules, and the base branches it read under, when it landed, why the read after it
	// failed, the page it made, and every clone it read (read: those the page leaves out
	// for holding no module too); what each clone's last reads found (kept), by its folder
	// resolved; and the pinned and muted repositories and the base branches as last read
	// (lastRules, lastBases), and the repositories marked up to date (lastChecks), which
	// stand while they can't be read. moves counts the times a clone was told to have moved
	// (Tell, Pulled), and scannedMoves is what it was as the last read began, so a read that
	// began before a move is out of date; notes are what the last tries to bring the clones
	// up to date left to say, by folder resolved; and upstreamAt and upstreamFailure are
	// when GitHub was last asked, and why it couldn't be since.
	mu         sync.Mutex
	has        bool
	roots      localrepos.Roots
	ruled      reporules.Rules
	based      map[string]string
	scanned    time.Time
	failure    string
	page       Page
	read       []Clone
	kept       map[keptKey]keptClone
	lastRules  reporules.Rules
	lastBases  map[string]string
	lastChecks map[string]time.Time

	moves           int
	scannedMoves    int
	notes           map[string]upstreamNote
	upstreamAt      time.Time
	upstreamFailure string
}

// NewService returns a Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{
		clones: cfg.Clones, git: cfg.Git, rules: cfg.Rules, branches: cfg.Branches, bases: cfg.Bases, upstream: cfg.Upstream,
		terminal: cfg.Terminal, reveal: cfg.Reveal, checks: newCheckStore(cfg.DB), home: cfg.Home,
		clock: clock.Or(cfg.Clock), events: event.Or(cfg.Events), logger: logging.Or(cfg.Logger),
		cancels: map[uint64]context.CancelFunc{}, kept: map[keptKey]keptClone{}, page: emptyPage(),
		based: map[string]string{}, lastBases: map[string]string{}, lastChecks: map[string]time.Time{},
		turn: make(chan struct{}, 1), notes: map[string]upstreamNote{},
	}
}

// List returns the Deps page. It serves the last read of the clones while it is under
// FreshFor old and was read from the repository locations, under the pinned and muted
// repositories, and under the repositories' base branches, as they are now, and no clone
// was told to have moved since; anything else reads every clone again, which costs two
// rev-parses for each clone whose commit to read is unchanged (three for one with a base
// branch), and tells the window how far it has got (event.ManifestsProgress). refresh, the
// user's click, reads them again whatever the last read's age, and first brings them up to
// date with GitHub (Config.Upstream): one query says where every clone's branches are, and
// only the clones that are behind are fetched. When GitHub can't be asked, the page says so
// and shows what the clones last fetched. A read that fails keeps the
// last page, with its error, until one succeeds. A read runs apart from the caller that
// started it, within ScanTimeout: a caller whose context ends stops waiting, and the read
// goes on for the next. The whole call runs within the app's lifetime (Scans): the app's
// quit ends it, and refuses one after it. Whichever page it serves carries the checks as
// they are now (MarkChecked), read each time, which a read of the clones never waits on.
func (s *Service) List(ctx context.Context, refresh bool) (Page, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	done, err := s.hold(cancel)
	if err != nil {
		return Page{}, err
	}

	defer done()

	return s.readPage(ctx, refresh)
}

// readPage is List, within the app's lifetime.
func (s *Service) readPage(ctx context.Context, refresh bool) (Page, error) {
	if err := s.readClones(ctx, refresh); err != nil {
		return Page{}, err
	}

	return s.servePage(ctx), nil
}

// readClones has the last read of the clones current, as List serves it: kept as it is
// while it is under FreshFor old and was read from the repository locations, under the
// pinned and muted repositories, and under the base branches, as they are now; read again
// otherwise, or when refresh is set, once the clones are brought up to date with GitHub: a
// read the callers share, apart from the one that started it, within ScanTimeout.
func (s *Service) readClones(ctx context.Context, refresh bool) error {
	roots, err := s.clones.Roots(ctx)
	if err != nil {
		return fmt.Errorf("read the repository locations: %w", err)
	}

	rules, bases := s.readRules(ctx), s.readBases(ctx)

	if !refresh && s.fresh(roots, rules, bases) {
		return nil
	}

	detached := func(ctx context.Context) (struct{}, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ScanTimeout)
		defer cancel()

		done, refused := s.hold(cancel) // the app's quit ends it too
		if refused != nil {
			return struct{}{}, refused
		}

		defer done()

		if refresh {
			s.catchUp(ctx, roots, rules, bases)
		}

		return struct{}{}, s.scanInTurn(ctx, roots, rules, bases, refresh)
	}

	_, err = s.scanning.Do(ctx, s.scanKey(roots, refresh), detached)

	return err
}

// scanInTurn reads the clones once the read going now has ended, unless that one left a
// read that may be served as it is and refresh isn't set.
func (s *Service) scanInTurn(ctx context.Context, roots localrepos.Roots, rules reporules.Rules,
	bases map[string]string, refresh bool,
) error {
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	defer func() { <-s.turn }()

	if !refresh && s.fresh(roots, rules, bases) {
		return nil
	}

	return s.scanAll(ctx, roots, rules, bases)
}

// scanKey is the key a read of the clones runs under, one at a time: whether it brings them
// up to date first, how many times a clone was told to have moved, so a caller that comes
// after one never gets the answer of a read begun before it, and the locations.
func (s *Service) scanKey(roots localrepos.Roots, refresh bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return fmt.Sprintf("%t\x00%d\x00%s", refresh, s.moves, roots.Key())
}

// fresh reports whether the last read may be served as it is: one landed under FreshFor
// ago, from roots, under rules and bases, with no clone told to have moved since it began.
func (s *Service) fresh(roots localrepos.Roots, rules reporules.Rules, bases map[string]string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	age := s.clock.Now().Sub(s.scanned)

	return s.has && s.roots.Equal(roots) && s.ruled.Equal(rules) && maps.Equal(s.based, bases) && age >= 0 &&
		age < FreshFor && s.scannedMoves == s.moves
}

// readRules reads the pinned and muted repositories as they are now. Rules that can't be
// read are logged, and the last ones read stand; with no RuleSource, nothing is pinned or
// muted.
func (s *Service) readRules(ctx context.Context) reporules.Rules {
	s.mu.Lock()
	last := s.lastRules
	s.mu.Unlock()

	if s.rules == nil {
		return last
	}

	rules, err := s.rules.RepoRules(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't read the pinned and muted repositories; using the last ones read",
				"error", err)
		}

		return last
	}

	s.mu.Lock()
	s.lastRules = rules
	s.mu.Unlock()

	return rules
}

// readBases reads the base branches the repositories' launch defaults set, as they are
// now. Ones that can't be read are logged, and the last ones read stand; with no
// BaseBranches, no repository sets one. Never nil.
func (s *Service) readBases(ctx context.Context) map[string]string {
	s.mu.Lock()
	last := s.lastBases
	s.mu.Unlock()

	if s.bases == nil {
		return last
	}

	bases, err := s.bases.BaseBranches(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't read the repositories' base branches; using the last ones read",
				"error", err)
		}

		return last
	}

	bases = maps.Clone(bases)
	if bases == nil {
		bases = map[string]string{}
	}

	s.mu.Lock()
	s.lastBases = bases
	s.mu.Unlock()

	return bases
}

// lastPage returns a copy of the last read's page, with when it landed and why the read
// after it failed.
func (s *Service) lastPage() Page {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := s.page
	out.Clones = make([]Clone, 0, len(s.page.Clones))

	for _, c := range s.page.Clones {
		out.Clones = append(out.Clones, c.copied())
	}

	out.CheckedAt, out.Error = stamp(s.scanned), s.failure
	out.UpstreamAt, out.UpstreamError = stamp(s.upstreamAt), s.upstreamFailure

	return out
}

// copied returns c with lists of its own, so a caller's changes never reach what is kept.
func (c Clone) copied() Clone {
	c.Tools, c.Workspaces = slices.Clone(c.Tools), slices.Clone(c.Workspaces)
	c.Modules = slices.Clone(c.Modules)

	for i := range c.Modules {
		c.Modules[i].Workspaces = slices.Clone(c.Modules[i].Workspaces)
	}

	return c
}

// emptyPage is the page before any read: no clones, as an empty list.
func emptyPage() Page {
	return Page{Clones: []Clone{}}
}

// stamp writes t as RFC 3339, or "" for the zero time.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return clock.Format(t)
}
