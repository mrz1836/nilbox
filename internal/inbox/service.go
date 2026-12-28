// Package inbox keeps the local inbox in step with GitHub and serves it to the UI.
//
// A refresh borrows the token and fetches, concurrently, the batched inbox query, the REST
// rate limits, and the details of the items listed after the last refresh (labels,
// comments and, for pull requests, size, checks, and reviews) by node ID. It checks the
// token's scopes, reads the details of any item new to the lists, and writes everything
// in one transaction: the account, the repositories, the items with their reason flags,
// trust fields, and details, and rate-limit snapshots. A snapshot reads it back as three
// plain lists, the signed-in account, and a rate gauge. The details are read on every
// refresh, because check results change without the item's own update time moving, and
// they are read live where the searches trail GitHub's index: an item closed, unassigned,
// or no longer asking the user's review since GitHub indexed it leaves those lists (see
// dropClosed and dropLeft).
//
// One refresh runs at a time: a refresh asked for while one runs, such as Refresh Now
// during a scheduled refresh, joins it and gets its result. A refresh fetches without
// holding any lock, so an item's own refresh (RefreshItem) and a check of its files
// (CheckFiles) never wait for it; the stores are ordered by when each fetch started (see
// order.go), so a slower fetch never overwrites what a later one stored. A refresh that
// fails for a reason a later try may well not meet, as GitHub answering a 500, is tried
// again soon, sooner the first times, by the Scheduler (see retry.go).
//
// The snapshot is built once per change and kept until the next write, so the window,
// the menu bar, and the scheduler read the same one; it is built again when the trusted
// bots or the sensitive-file settings change.
//
// After a successful refresh, the account's avatar is downloaded once and cached as a
// data URL, so the UI shows it offline and never loads anything from the network itself.
// It is downloaded again only when GitHub reports a different avatar URL, which happens
// when the picture or the signed-in account changes.
//
// Triage is local: Dismiss hides an item until Restore, and Snooze hides it for a number
// of days, after which it is back on its own. Both record the state in item_local_state
// and nothing else, so GitHub never hears of them. A snooze also records the item's
// activity, and each refresh, in the same transaction that stores the new details, ends
// early any snooze whose new activity passes the user's wake rules (see the snooze
// package), keeping the reasons. A snapshot keeps triaged items in their lists, each with
// its state, and the UI sets them apart; a snooze that runs its course ends without
// anything having to be written. Pin keeps an item at the top of its lists, the most
// recently pinned first, until Unpin; it is stored in the same row, apart from a snooze or
// a dismissal, so it outlasts both and Restore leaves it as it is. An Autopilot routine's
// local steps run the same triage, marked with the routine, through Routines, never this
// Service (see triage_routine.go).
//
// The inbox edits GitHub only when the user asks, one item at a time, and only to take the
// user off it: Unassign and RemoveReviewRequest (see edits.go). Each is one REST request the
// API budget paces and counts, made only with the token of the account whose inbox is shown,
// and the item leaves that list once GitHub's answer confirms the edit. What the user
// finishes here is told to the OutcomeSink (outcomes.go): once the user turns on automatic
// clearing, or clicks Mark done, the mirror of their GitHub notifications that core wires
// to it marks them done or read through the client's chore lane, by the rules in Settings,
// logging each; the app edits nothing else on its own.
//
// The review sheet reads and acts on a pull request through an Actor (see actor.go), which
// runs the sheet's own requests under the item's lock and, for an action, only with a token
// of the account whose inbox is shown, then records what GitHub did: a review takes the pull
// request out of the Review requested list, a merge out of every list, and the user's own
// assignment puts it in the assigned list, at once and with no request of its own. A read
// rewrites the card, and the files it listed serve as the pull request's sensitive-file
// check, so one read serves both.
//
// An issue's details include the GitHub projects it is in, with its status in each, when
// the token has the optional read:project scope. Without it the details are read without
// them and the snapshot says so (ProjectAccess), so a missing scope never fails a refresh.
// The details of the items already listed are asked for before the token's scopes are
// known, the way the last refresh read them; when this refresh reads projects otherwise,
// every item's details are read again once the scopes are known, so they all agree.
//
// Inbox status that has no column of its own (each list's total match count, the
// account's profile, the time of the last successful refresh, the last error, a scope
// warning, whether projects can be read, and the cached avatar) is kept in the prefs
// table, so it survives a restart, under internal inbox.* keys that only this package
// writes.
package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/flight"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/progress"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// snapshotRetention is how long rate-limit snapshots are kept.
const snapshotRetention = 7 * 24 * time.Hour

// avatarTimeout bounds the avatar download, so a slow avatar host never holds up the
// refresh that triggered it.
const avatarTimeout = 10 * time.Second

// refreshKey names the one whole refresh that runs at a time.
const refreshKey = "refresh"

// Rate-limit resources stored in rate_snapshots.resource.
const (
	resourceGraphQL = "graphql"
	resourceCore    = "core"
	resourceSearch  = "search"
)

// Internal prefs keys for inbox status. The inbox writes them, and no other package.
const (
	prefViewer                = "inbox.viewer"
	prefViewerName            = "inbox.viewer_name"
	prefViewerURL             = "inbox.viewer_url"
	prefViewerAvatarURL       = "inbox.viewer_avatar_url"
	prefAvatar                = "inbox.avatar"
	prefAvatarSource          = "inbox.avatar_source"
	prefBeyondReviewRequested = "inbox.beyond.review_requested"
	prefBeyondAuthored        = "inbox.beyond.authored"
	prefBeyondAssigned        = "inbox.beyond.assigned"
	prefLastRefreshAt         = "inbox.last_refresh_at"
	prefLastError             = "inbox.last_error"
	prefSignedOut             = "inbox.signed_out"
	prefScopeWarning          = "inbox.scope_warning"
	prefProjects              = "inbox.projects"
)

// ErrIncompleteFetch is returned when GitHub's answer lacks the signed-in account.
var ErrIncompleteFetch = errors.New("GitHub did not report the signed-in account")

// TokenSource lends a GitHub token, and takes back one GitHub refused so the next is
// borrowed fresh. *github.TokenSource implements it.
type TokenSource interface {
	Token(ctx context.Context) (github.Token, error)
	Forget(tok github.Token)
}

// Client fetches the inbox, its items' details, a single item, a pull request's head and
// changed files, the rate limits, and the viewer's avatar from GitHub, and makes the few
// edits the user asks for. *github.Client
// implements it. No error it returns holds the token's text, so the inbox stores and
// shows them as they are.
type Client interface {
	// FetchInbox reads the inbox's searches in one request, and FetchInboxSplit in one
	// request each, while GitHub's search runs too slow for the one (split.go).
	FetchInbox(ctx context.Context, tok github.Token) (*github.Inbox, error)
	FetchInboxSplit(ctx context.Context, tok github.Token) (*github.Inbox, error)

	FetchDetails(ctx context.Context, tok github.Token, ids []string, opts github.DetailOptions) (*github.Details, error)
	FetchItem(ctx context.Context, tok github.Token, id string, opts github.DetailOptions) (*github.ItemUpdate, error)
	FetchItems(ctx context.Context, tok github.Token, ids []string, opts github.DetailOptions) (*github.ItemUpdates, error)
	FetchPullHead(ctx context.Context, tok github.Token, ref item.Ref) (*github.PullHead, error)
	FetchChangedFiles(ctx context.Context, tok github.Token, ref item.Ref, head string) (*github.ChangedFiles, error)
	FetchRateLimits(ctx context.Context, tok github.Token) (*github.RateLimits, error)
	FetchAvatar(ctx context.Context, url string) (*github.Avatar, error)

	// FetchCommitAuthors tells the user's own pushes to a pull request they requested
	// changes on from the author's (ownpushes.go).
	FetchCommitAuthors(ctx context.Context, tok github.Token, ids []string) (map[string][]github.CommitAuthor, error)

	// FetchWatches and FetchChecks serve the routines: their searches (watches.go) and the
	// check names of the pull requests they act on (checks.go).
	FetchWatches(ctx context.Context, tok github.Token, searches []github.WatchSearch) (*github.Watches, error)
	FetchChecks(ctx context.Context, tok github.Token, ids []string) (*github.ChecksRead, error)

	// FetchViewer, RemoveAssignee, RemoveReviewRequest, and AddComment serve the edits
	// (edits.go): AddComment posts a nudge.
	FetchViewer(ctx context.Context, tok github.Token) (string, error)
	RemoveAssignee(ctx context.Context, tok github.Token, ref item.Ref, login string) (*github.Edited, error)
	RemoveReviewRequest(ctx context.Context, tok github.Token, ref item.Ref, login string) (*github.Edited, error)
	AddComment(ctx context.Context, tok github.Token, ref item.Ref, body string) (*github.Comment, error)
}

// RefreshUsage hears what each whole refresh spent of the GraphQL budget, in points, and
// how many pull requests and issues it tracked, for the API budget the window shows.
// *budget.Tracker implements it.
type RefreshUsage interface {
	Refreshed(points, items int)
}

// Config holds a Service's dependencies. Clock, Events, Arrivals, Outcomes, Usage, and
// Logger are optional.
type Config struct {
	// Pool is the database's connection pool. It holds the inbox's tables, and the prefs
	// that keep the inbox status and the settings the inbox reads.
	Pool *sql.DB

	Tokens TokenSource
	Client Client
	Clock  clock.Clock

	// Events hears an event.InboxUpdated whenever the stored inbox or its status changed.
	Events event.Sink

	// Arrivals is told about the items that newly need the user after each refresh.
	Arrivals ArrivalSink

	// Outcomes is told what the user finished from the inbox, and which items the inbox
	// saw close or leave its lists (see Outcome).
	Outcomes OutcomeSink

	// Usage is told what each refresh it stores cost, and how many items it tracked.
	Usage RefreshUsage

	// Watches gives the routines' searches, which each whole refresh reads after the
	// inbox's own lists (see watches.go), while its WatchPasses run. Nil reads none.
	Watches WatchSource

	// Changed is told which items the inbox stored outside a whole refresh: the watch pass,
	// a round of the checks follower, and an item's own read, its file check, or an action
	// on it. It is told outside every lock and must return promptly. Nil tells no one.
	Changed func(ids []int64)

	// Seen is told that the user marked items read or unread, which InboxUpdated says nothing
	// of (see seen.go). It must return promptly. Nil tells no one.
	Seen func()

	// Keep names the stored items something outside the inbox refers to, which the prune
	// of old items keeps (see pruneOld); Keepers joins several. Nil keeps none beyond the
	// inbox's own.
	Keep ItemKeeper

	// Finishing says what is left of the security advisories whose fixes merged, whose cards
	// stay in Yours until they are finished (see finishing.go). Nil lists none.
	Finishing FinishSource

	// Marks names the items whose routine's Restore mark is still read, which the prune of
	// old marks keeps (see pruneRestoreMarks). Nil keeps none.
	Marks MarkKeeper

	// Store, when set, is the Store whose NoteStates stores through this Service's write
	// order (see order.go), so a state another service read and the inbox's own reads are
	// stored in the order they went out. Nil gives the Service an order of its own.
	Store *Store

	// Logger receives what a call cannot report as its error, at Debug: an avatar that
	// could not be downloaded, and a snapshot that could not be read after a write.
	// Without it they are not logged.
	Logger *slog.Logger
}

// Service refreshes the inbox from GitHub and serves snapshots of it. It is safe for
// concurrent use.
type Service struct {
	db       *sql.DB
	q        *queries.Queries
	prefs    *prefs.Store
	tokens   TokenSource
	client   Client
	clock    clock.Clock
	events   event.Sink
	arrivals ArrivalSink
	outcomes OutcomeSink
	usage    RefreshUsage
	logger   *slog.Logger

	// watchSource gives the routines' searches, changedSink hears the items stored outside
	// a whole refresh, seenSink the user's marks, and keep names the items something else
	// refers to.
	watchSource WatchSource
	changedSink func(ids []int64)
	seenSink    func()
	keep        ItemKeeper
	marks       MarkKeeper
	finishing   FinishSource

	// passes holds the watch pass worker's state (see watches.go).
	passes watchPasses

	// own remembers which pull requests only the user pushed to since their request for
	// changes (see ownpushes.go).
	own ownPushes

	// merges holds the follows the merges the inbox learned of are owed (see merges.go),
	// and closes those the issues they close are owed (see closes.go).
	merges *mergeQueue
	closes *closeQueue

	// approved holds the pull requests whose held workflow runs the user just approved,
	// which the follower reads and the cards show running until their checks come (see
	// approvals.go).
	approved approvedRuns

	// refreshes runs one whole refresh at a time; a refresh asked for while one runs
	// joins it.
	refreshes flight.Group[Snapshot]

	// refreshing is set while a whole refresh runs, which every snapshot read says
	// (Snapshot.Refreshing), and progressEvery is how often, at most, the refresh tells the
	// window how far it has got (event.InboxProgress).
	refreshing    atomic.Bool
	progressEvery time.Duration

	// retries plans the next try of the refreshes that failed for a reason a later try
	// may well not meet (see retry.go), which every snapshot read says (Snapshot.Retry).
	retries retries

	// split holds the inbox's searches to one request each for a while after GitHub was
	// slow to answer them in one (see split.go).
	split searchSplit

	// pending holds what whole refreshes found until a caller of Refresh tells it,
	// outside the refresh's flight.
	pending heldOutcomes

	// items runs the work on one item one piece at a time.
	items itemLocks

	// order keeps the stores of what GitHub said in the order their fetches started; it is
	// Config.Store's when one is given, so its NoteStates is ordered with them.
	order *writeOrder

	snapshots snapshotCache
	scopes    scopeCache

	// viewers remembers the account the last token used belongs to, for the edits.
	viewers github.ViewerCache
}

// NewService returns a Service. A nil Clock uses the system clock.
func NewService(cfg Config) *Service {
	c := clock.Or(cfg.Clock)
	merges := newMergeQueue()

	return &Service{
		db: cfg.Pool, q: queries.New(cfg.Pool), prefs: prefs.New(cfg.Pool, c), tokens: cfg.Tokens,
		client: cfg.Client, clock: c, events: event.Or(cfg.Events), arrivals: cfg.Arrivals, outcomes: cfg.Outcomes,
		usage: cfg.Usage, logger: logging.Or(cfg.Logger), watchSource: cfg.Watches, changedSink: cfg.Changed,
		seenSink: cfg.Seen, keep: cfg.Keep, marks: cfg.Marks, finishing: cfg.Finishing, passes: watchPasses{jobs: make(chan *watchJob, 1), ended: make(chan struct{})},
		merges: merges, closes: newCloseQueue(merges.wake),
		order: orderOf(cfg.Store), progressEvery: progress.Every,
	}
}

// Refresh fetches the inbox from GitHub, stores it, and returns the new snapshot. On
// failure what the user is told about the error (see uierr.Message) is recorded as the
// snapshot's last error, unless ctx was canceled, and the stored inbox is left as it
// was; the returned snapshot then shows it.
//
// A call made while a refresh runs joins it and returns its result, so a manual refresh
// and a scheduled one never run side by side. A caller whose ctx ends stops waiting; the
// refresh goes on for the others.
//
// A refresh that stored what GitHub said tells the arrival sink, once, about the items
// that newly need the user. What it found for the outcome sink (the items of the lists
// it found merged or closed, and those that left them) is told once the refresh's flight
// has returned, by the first caller back from it, so a sink that refreshes the inbox
// again starts a refresh of its own; what no caller was there to tell, the next caller
// tells.
func (s *Service) Refresh(ctx context.Context) (Snapshot, error) {
	snap, err := s.refreshes.Do(ctx, refreshKey, s.runRefresh)
	s.settle(ctx, s.pending.take())

	return snap, err
}

// runRefresh is one whole refresh, run once for every caller that asked meanwhile. The
// routines' searches go out once it has stored the inbox and told the window, on the watch
// pass's own goroutine, which stores what they watch (see watches.go).
//
// While it runs, every snapshot says it is refreshing, and it tells the window how far it
// has got (event.InboxProgress), whoever started it. It tells no InboxUpdated as it starts,
// so what wakes on one, as Autopilot's engine does, doesn't wake for it. It stops telling,
// and stops saying it is refreshing, before the InboxUpdated that ends it, on success and
// on failure alike, so the snapshot that update brings says it ended and no progress comes
// after it. Before that update, it records how it ended in the plan of tries (see
// retry.go), so the update says too when a failed refresh is tried again. A refresh cut
// short by its ctx records no failure and leaves the plan as it was, but still tells the
// window it ended, which its progress told that it started.
func (s *Service) runRefresh(ctx context.Context) (Snapshot, error) {
	ctx = github.WithPurpose(ctx, github.PurposeInbox)

	tracker := s.newRefreshProgress()

	s.refreshing.Store(true)

	// It ends once the refresh has, and again, doing nothing more, should the refresh panic.
	ended := func() {
		tracker.End()
		s.refreshing.Store(false)
	}
	defer ended()

	pass := s.startWatchPass(ctx)
	defer pass.release()

	told, err := s.refresh(ctx, tracker)

	ended()

	if err != nil {
		err = fmt.Errorf("refresh the inbox: %w", err)

		if ctx.Err() != nil {
			s.notify()

			return Snapshot{}, err
		}

		// The plan is set before the snapshot is read again, so the update says it.
		s.retries.ended(s.now(), err)

		recordErr := s.recordFailure(ctx, err)

		// The refresh error is what the caller needs; the snapshot read is best effort.
		snap, readErr := s.changed(ctx)
		if readErr != nil {
			s.logger.DebugContext(ctx, "could not read the inbox after a failed refresh", "error", readErr)
		}

		return snap, errors.Join(err, recordErr)
	}

	s.retries.ended(s.now(), nil)

	snap, err := s.changed(ctx)
	if err == nil {
		s.announce(ctx, told.arrivals)
	}

	// What GitHub said is stored, whether or not the snapshot could be read again. Refresh
	// tells it, outside this flight.
	s.pending.hold(told.outcomes)

	return snap, err
}

// refreshTold is what a stored refresh tells: the items that newly need the user, and the
// outcomes it found.
type refreshTold struct {
	arrivals []Arrival
	outcomes []Outcome
}

// changed empties the snapshot cache after a write, reads the snapshot again so it is
// kept, says the inbox changed, and returns the snapshot. Reading before saying so lets
// everyone told read the kept snapshot instead of building their own.
func (s *Service) changed(ctx context.Context) (Snapshot, error) {
	s.snapshots.empty()

	snap, err := s.Snapshot(ctx)

	s.notify()

	return snap, err
}

// refreshProgress tells the window how far one whole refresh has got, as
// event.InboxProgress: the phase under way and its counts (see progress.Tracker).
type refreshProgress = progress.Tracker[event.InboxPhase]

// newRefreshProgress returns the progress of a whole refresh, told at most once per
// progressEvery.
func (s *Service) newRefreshProgress() *refreshProgress {
	return progress.New(s.events, s.progressEvery, func(phase event.InboxPhase, done, total int) event.Event {
		return event.InboxProgress{Phase: phase, Done: done, Total: total}
	})
}

// refresh does one fetch-and-store cycle, telling tracker how far it has got. It fetches
// without holding a lock, and holds the store lock only to write (see order.go).
func (s *Service) refresh(ctx context.Context, tracker *refreshProgress) (refreshTold, error) {
	listed, err := s.listedNodeIDs(ctx)
	if err != nil {
		return refreshTold{}, err
	}

	last, err := s.projectAccess(ctx)
	if err != nil {
		return refreshTold{}, err
	}

	var seq uint64

	defer func() { s.endRefresh(seq) }()

	got, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (refreshed, error) {
		// Each try numbers its own fetch, so a retry with a fresh token is ordered by when
		// it started, not by when the refused try did.
		seq = s.startRefresh()

		return s.fetchAll(ctx, tok, listed, last, tracker)
	})
	if err != nil {
		return refreshTold{}, err
	}

	// What else refers to an item is read before the store's transaction, which a read of
	// the pool would wait on; a read that fails only skips the prune.
	got.kept, got.keptRead = s.keptItems(ctx)
	got.marked, got.markedRead = s.keptMarks(ctx)

	told, err := s.save(ctx, seq, got)
	if err == nil && s.usage != nil {
		s.usage.Refreshed(graphQLReading(got.inbox.RateLimit, got.details).Cost, len(nodeIDs(got.inbox)))
	}

	return told, err
}

// fetchAll reads everything one refresh stores, with tok. The details of the items
// already listed are read alongside the inbox query, which takes as long, with the
// projects the last refresh could read (last); only items new since the last refresh wait
// for a second details request after it (see readMoreDetails). With every listed item's
// details in hand, the items the user left since GitHub indexed them leave those lists
// (see dropLeft). The file checks and the avatar download then run side by side. It tells
// tracker each phase: the search, which a retry with a fresh token starts again, the new
// items' details, and the file checks.
func (s *Service) fetchAll(
	ctx context.Context, tok github.Token, listed []string, last ProjectAccess, tracker *refreshProgress,
) (refreshed, error) {
	asked := readOptions(last)

	tracker.Start(event.InboxSearching, 0)

	got, err := s.fetch(ctx, tok, listed, asked)
	if err != nil {
		return refreshed{}, err
	}

	if got.warning, err = github.CheckScopes(got.inbox.OAuthScopes); err != nil {
		return refreshed{}, err
	}

	s.coverOwnPushes(ctx, tok, got.inbox)

	if err = s.readMoreDetails(ctx, tok, &got, listed, asked, last, tracker); err != nil {
		return refreshed{}, err
	}

	dropLeft(got.inbox, got.details)

	var (
		g      errgroup.Group
		files  map[string]fileCheck
		avatar *downloadedAvatar
	)

	g.Go(func() error {
		var checkErr error

		files, checkErr = s.checkFiles(ctx, tok, got, tracker)

		return checkErr
	})

	g.Go(func() error {
		avatar = s.downloadAvatar(ctx, got.inbox.Viewer.AvatarURL)

		return nil
	})

	if err = g.Wait(); err != nil {
		return refreshed{}, err
	}

	got.files, got.avatar = files, avatar

	return got, nil
}

// readMoreDetails reads, once the token's scopes are known, the details the first
// request left out: those of the items new to the lists. When this refresh reads projects
// and the listed items' details were read without them, or the other way round, as when
// the read:project scope was just granted, it reads every item's details again, so all of
// them agree. It records in got whether the projects were read, and counts the items read
// off on tracker, as a phase of its own.
func (s *Service) readMoreDetails(
	ctx context.Context, tok github.Token, got *refreshed, listed []string, asked github.DetailOptions, last ProjectAccess,
	tracker *refreshProgress,
) error {
	listedRead := asked.Projects && !got.details.ProjectsRefused
	read := github.DetailOptions{
		Projects: readsProjects(github.ProjectsScope(got.inbox.OAuthScopes), last) && !got.details.ProjectsRefused,
	}

	ids := nodeIDs(got.inbox)

	pending := newIDs(ids, listed)
	if read.Projects != listedRead {
		pending = ids
	}

	if len(pending) > 0 {
		tracker.Start(event.InboxReadingDetails, len(pending))

		read.Progress = tracker.Add

		more, err := s.client.FetchDetails(ctx, tok, pending, read)
		if err != nil {
			return fmt.Errorf("read the item details: %w", err)
		}

		got.details.Add(more)
	}

	got.projects = accessOf(read, got.details.ProjectsRefused)

	return nil
}

// refreshed is what one refresh read from GitHub.
type refreshed struct {
	inbox   *github.Inbox
	limits  *github.RateLimits
	details *github.Details

	// warning is set when the token's scopes could not be verified.
	warning github.ScopeWarning

	// projects is whether the details include the projects each issue is in.
	projects ProjectAccess

	// archived holds the items left out because their repository is archived, and closed
	// those left out because they were merged or closed.
	archived []github.Item
	closed   []github.Item

	// files holds the outcome of each file check the refresh ran, by node ID.
	files map[string]fileCheck

	// avatar is the viewer's avatar when it was downloaded, or nil when the one cached is
	// current or the download failed.
	avatar *downloadedAvatar

	// kept are the items something outside the inbox refers to, which the prune keeps, and
	// keptRead is false when they couldn't be read, so the refresh prunes nothing.
	kept     []int64
	keptRead bool

	// marked are the items whose Restore marks the prune of old marks keeps, and
	// markedRead is false when they couldn't be read, so the refresh drops no mark.
	marked     []int64
	markedRead bool
}

// baseOf is the branch the pull request it merges into, as the refresh's details read it,
// or "" when they didn't.
func (r refreshed) baseOf(it github.Item) string {
	if r.details == nil {
		return ""
	}

	return r.details.Items[it.NodeID].BaseRef
}

// downloadedAvatar is the viewer's avatar as a data URL, and where it came from.
type downloadedAvatar struct {
	dataURL string
	source  string
}

// fetch gets the inbox, the rate limits, and the details of the listed items, with what
// opts adds, concurrently. details is never nil.
func (s *Service) fetch(ctx context.Context, tok github.Token, listed []string, opts github.DetailOptions) (refreshed, error) {
	got := refreshed{details: &github.Details{}}

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		var err error

		got.limits, err = s.client.FetchRateLimits(gctx, tok)

		return err
	})

	g.Go(func() error {
		var err error

		got.inbox, err = s.fetchInbox(gctx, tok)

		return err
	})

	if len(listed) > 0 {
		g.Go(func() error {
			details, err := s.client.FetchDetails(gctx, tok, listed, opts)
			if err != nil {
				return fmt.Errorf("read the item details: %w", err)
			}

			got.details.Add(details)

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return refreshed{}, err
	}

	if got.inbox == nil || got.limits == nil || got.inbox.Viewer.Login == "" {
		return refreshed{}, ErrIncompleteFetch
	}

	s.viewers.Remember(tok, got.inbox.Viewer.Login)

	got.archived = dropArchived(got.inbox)
	got.closed = dropClosed(got.inbox)

	return got, nil
}

// dropArchived takes the items of archived repositories out of the inbox's lists and
// returns them. The searches already leave archived repositories out (archived:false);
// this covers a repository archived after GitHub indexed its items, so nothing about an
// archived repository is listed, asked about, or launched. Each list's total counts them
// out too (countOut), so a list never reads as matching items it leaves out.
func dropArchived(inbox *github.Inbox) []github.Item {
	var dropped []github.Item

	for _, list := range []*github.SearchResult{&inbox.ReviewRequested, &inbox.Authored, &inbox.Assigned, &inbox.Reviewed} {
		listed := len(list.Items)
		kept := list.Items[:0]

		for _, it := range list.Items {
			if it.Repo.IsArchived {
				dropped = append(dropped, it)

				continue
			}

			kept = append(kept, it)
		}

		list.Items = kept
		countOut(list, listed)
	}

	return dropped
}

// dropClosed takes the items closed or merged since GitHub indexed them out of the
// inbox's lists. The searches ask for open items only, but the index can trail a merge
// or a close for a while; the state the query reads with each item does not. Like an
// archived repository's items, they leave every list, so a refresh never brings back an
// item that RefreshItem saw merged, and each list's total counts them out too (countOut):
// GitHub's count still has them, and a list of one would read "1 of 2". It returns the
// items it took out, in the lists' order, an item in two lists twice.
func dropClosed(inbox *github.Inbox) []github.Item {
	var dropped []github.Item

	for _, list := range []*github.SearchResult{&inbox.ReviewRequested, &inbox.Authored, &inbox.Assigned, &inbox.Reviewed} {
		listed := len(list.Items)

		for _, it := range list.Items {
			if it.Closed() {
				dropped = append(dropped, it)
			}
		}

		list.Items = slices.DeleteFunc(list.Items, github.Item.Closed)
		countOut(list, listed)
	}

	return dropped
}

// dropLeft takes out of the assigned list the items details says are no longer assigned to
// the viewer (see unassigned), and out of Review requested the pull requests it says no
// longer ask the viewer to review (see answeredReview), as once the user took themselves
// off, or reviewed, on GitHub. The searches match through GitHub's index, which trails such
// an edit for a while, and return the item all the same, with its new activity, while the
// details read it live, as dropClosed reads the state. Each list's total counts them out
// too (countOut).
//
// An item without details keeps the searches' word, as does one whose details can't tell
// (a pull request that still asks a team, say), and the other lists and the pushed flag are
// left as they are. An item left in no list drops out of the inbox as it would once the
// index caught up, with no arrival; nothing is stamped, so an assignment or a request
// GitHub makes again between the details read and the search is believed at the next
// refresh.
func dropLeft(inbox *github.Inbox, details *github.Details) {
	if details == nil || len(details.Items) == 0 {
		return
	}

	login := inbox.Viewer.Login

	left := func(list *github.SearchResult, gone func(github.Item, github.ItemDetails) bool) {
		listed := len(list.Items)
		list.Items = slices.DeleteFunc(list.Items, func(it github.Item) bool {
			d, ok := details.Items[it.NodeID]

			return ok && gone(it, d)
		})
		countOut(list, listed)
	}

	left(&inbox.Assigned, func(_ github.Item, d github.ItemDetails) bool { return unassigned(d, login) })
	left(&inbox.ReviewRequested, func(it github.Item, d github.ItemDetails) bool { return answeredReview(it, d, login) })
}

// countOut takes the items list returned but no longer holds, of the listed it did, out
// of GitHub's match count, never below none.
func countOut(list *github.SearchResult, listed int) {
	list.IssueCount = max(list.IssueCount-(listed-len(list.Items)), 0)
}

// save stores what the refresh with seq read, in one transaction under the store lock:
// the inbox and its items' details, the repositories of items left out, the rate
// readings, and the avatar, then the item writes stored while it was fetching that came
// from later fetches (see order.go). An item whose own refresh is among those keeps the
// details and file check it stored, so the snoozes woken and the arrivals told are judged
// on its newer details. It returns the items that newly need the user (see Arrival),
// leaving out any such a later write took out of the lists, and the outcomes it found (see
// refreshOutcomes).
func (s *Service) save(ctx context.Context, seq uint64, got refreshed) (refreshTold, error) {
	var items map[string]github.ItemDetails
	if got.details != nil {
		items = got.details.Items
	}

	s.order.mu.Lock()
	defer s.order.mu.Unlock()

	replays := s.takeReplays(seq)

	var (
		told refreshTold
		w    *writer
	)

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		w = s.newWriter(tx)
		w.details, w.files, w.keep = items, got.files, rewritten(replays)
		w.tellOutcomes = s.outcomes != nil

		var err error

		if told, err = w.saveRefresh(ctx, got); err != nil {
			return err
		}

		unlisted, err := s.replay(ctx, tx, replays)
		told.arrivals = slices.DeleteFunc(told.arrivals, func(a Arrival) bool { return unlisted[a.ItemID] })

		return err
	})
	if err != nil {
		return refreshTold{}, fmt.Errorf("save the inbox: %w", err)
	}

	s.storedBy(seq, w)
	s.noteMergedClosed(w.accountID, got)

	return told, nil
}

// saveRefresh stores what a refresh read, in the writer's transaction, and returns the
// items that newly need the user and the outcomes it found. The lists as they were are
// read first, before saveItems clears them.
func (w *writer) saveRefresh(ctx context.Context, got refreshed) (refreshTold, error) {
	inbox := got.inbox

	if err := w.saveAccount(ctx, inbox.Viewer.Login); err != nil {
		return refreshTold{}, err
	}

	stored, err := readStatus(ctx, w.prefs)
	if err != nil {
		return refreshTold{}, err
	}

	before, err := w.readListed(ctx, stored, inbox)
	if err != nil {
		return refreshTold{}, err
	}

	if err = w.saveLists(ctx, got); err != nil {
		return refreshTold{}, err
	}

	arrivals, err := w.arrivals(ctx, watchArrivals(stored, inbox, before))
	if err != nil {
		return refreshTold{}, err
	}

	if err = w.saveRates(ctx, graphQLReading(inbox.RateLimit, got.details), got.limits); err != nil {
		return refreshTold{}, err
	}

	status := map[string]string{
		prefViewer:                inbox.Viewer.Login,
		prefViewerName:            inbox.Viewer.Name,
		prefViewerURL:             inbox.Viewer.URL,
		prefViewerAvatarURL:       inbox.Viewer.AvatarURL,
		prefBeyondReviewRequested: strconv.Itoa(beyond(inbox.ReviewRequested)),
		prefBeyondAuthored:        strconv.Itoa(beyond(inbox.Authored)),
		prefBeyondAssigned:        strconv.Itoa(beyond(inbox.Assigned)),
		prefLastRefreshAt:         clock.Format(w.now),
		prefLastError:             "",
		prefSignedOut:             "",
		prefScopeWarning:          string(got.warning),
		prefProjects:              string(got.projects),
	}

	// The source is written with the picture, so it never names a picture not stored.
	if a := got.avatar; a != nil {
		status[prefAvatar], status[prefAvatarSource] = a.dataURL, a.source
	}

	if err = w.prefs.SetMany(ctx, status); err != nil {
		return refreshTold{}, err
	}

	told := refreshTold{arrivals: arrivals, outcomes: w.refreshOutcomes(got, before)}

	return told, w.forgetRawTotals(ctx)
}

// beyond is how many items list's search matched past the ones it returned: GitHub
// returns one page of a long list, and counts the rest. A list's total is the items it
// shows and these (applyTotals), so an item that leaves a list between whole refreshes
// (a merge, a review, a card's refresh) leaves its total too, and a list that fits a page
// never reads as matching more than it shows.
func beyond(list github.SearchResult) int {
	return max(list.IssueCount-len(list.Items), 0)
}

// rawTotals are the keys a build before beyond kept GitHub's whole match counts under,
// removed by the next whole refresh.
func rawTotals() []string {
	return []string{"inbox.total.review_requested", "inbox.total.authored", "inbox.total.assigned"}
}

// forgetRawTotals removes the keys rawTotals names.
func (w *writer) forgetRawTotals(ctx context.Context) error {
	for _, key := range rawTotals() {
		if err := w.prefs.Delete(ctx, key); err != nil {
			return fmt.Errorf("forget the old list total: %w", err)
		}
	}

	return nil
}

// downloadAvatar downloads the viewer's avatar from avatarURL, unless the one cached
// already came from there. It is best effort: the picture is cosmetic, so a failed
// download is logged at Debug and returns nil, the cache stays as it was, the UI shows
// the account's initial instead, and the next refresh tries again.
func (s *Service) downloadAvatar(ctx context.Context, avatarURL string) *downloadedAvatar {
	if avatarURL == "" {
		return nil
	}

	source, _, err := s.prefs.Get(ctx, prefAvatarSource)
	if err != nil {
		s.logger.DebugContext(ctx, "could not read where the cached avatar came from", "error", err)

		return nil
	}

	if source == avatarURL {
		return nil
	}

	fetchCtx, cancel := context.WithTimeout(ctx, avatarTimeout)
	defer cancel()

	avatar, err := s.client.FetchAvatar(fetchCtx, avatarURL)
	if err != nil {
		s.logger.DebugContext(ctx, "could not download the avatar", "error", err)

		return nil
	}

	return &downloadedAvatar{dataURL: avatar.DataURL(), source: avatarURL}
}

// recordFailure stores what the user is told about a failed refresh as the last error.
func (s *Service) recordFailure(ctx context.Context, err error) error {
	if recErr := s.prefs.SetMany(ctx, map[string]string{
		prefLastError: uierr.Message(err), prefSignedOut: signedOutText(err),
	}); recErr != nil {
		return fmt.Errorf("record the refresh error: %w", recErr)
	}

	return nil
}

// newWriter returns a writer for one change stored in tx: its queries and its prefs run
// in tx, so everything it writes commits or rolls back together.
func (s *Service) newWriter(tx *sql.Tx) *writer {
	return newWriter(s.q.WithTx(tx), s.prefs.WithTx(tx), s.now())
}

// notify tells the events sink that the inbox changed.
func (s *Service) notify() {
	s.events.Emit(event.InboxUpdated{})
}

// now returns the current time in UTC, which keeps stored timestamps sortable.
func (s *Service) now() time.Time {
	return s.clock.Now().UTC()
}

// entry is one fetched item with the lists that returned it.
type entry struct {
	item            github.Item
	reviewRequested bool
	authored        bool
	assigned        bool

	// reviewed reports a pull request the fourth search returned, which the user reviewed
	// and didn't open, and pushed one of them pushed to since the user's verdict requested
	// changes (github.Item.PushedSinceChanges), which lists it in Review requested. verdict
	// is the user's own, nil with none.
	reviewed bool
	pushed   bool
	verdict  *github.Verdict
}

// listed reports an entry the lists hold: one the first three searches returned, or one
// pushed to since the user requested changes. A pull request the fourth search returned
// alone, and not pushed to, is stored but in no list.
func (e *entry) listed() bool {
	return e.reviewRequested || e.authored || e.assigned || e.pushed
}

// mergeLists combines the four searches, one entry per item, in first-seen order.
func mergeLists(inbox *github.Inbox) []*entry {
	var order []*entry

	byKey := make(map[string]*entry)

	add := func(items []github.Item, mark func(*entry, github.Item)) {
		for _, it := range items {
			key := it.Ref().Key()

			e, ok := byKey[key]
			if !ok {
				e = &entry{item: it}
				byKey[key] = e
				order = append(order, e)
			}

			mark(e, it)
		}
	}

	add(inbox.ReviewRequested.Items, func(e *entry, _ github.Item) { e.reviewRequested = true })
	add(inbox.Authored.Items, func(e *entry, _ github.Item) { e.authored = true })
	add(inbox.Assigned.Items, func(e *entry, _ github.Item) { e.assigned = true })

	// The other searches read no head or verdict, so the fourth's own item decides.
	add(inbox.Reviewed.Items, func(e *entry, it github.Item) {
		e.reviewed, e.verdict, e.pushed = true, it.Verdict, it.PushedSinceChanges()
	})

	return order
}

// newIDs returns the IDs in ids that are not in known, in order.
func newIDs(ids, known []string) []string {
	seen := make(map[string]bool, len(known))
	for _, id := range known {
		seen[id] = true
	}

	var out []string

	for _, id := range ids {
		if !seen[id] {
			out = append(out, id)
		}
	}

	return out
}

// nodeIDs lists the node IDs of the inbox's listed items, each once, in first-seen order:
// a pull request the fourth search returned alone, and not pushed to, is in no list, and
// its details are never read.
func nodeIDs(inbox *github.Inbox) []string {
	entries := mergeLists(inbox)
	ids := make([]string, 0, len(entries))
	seen := make(map[string]bool, len(entries))

	for _, e := range entries {
		if id := e.item.NodeID; id != "" && e.listed() && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	return ids
}

// graphQLReading is the GraphQL budget a refresh leaves, with the cost of every query it
// sent: the latest reading of the inbox query's and the details requests' (see
// QueryRate.Later), since the inbox query runs alongside the first details requests and
// can answer after them; or the inbox query's alone when no details were asked for or
// GitHub sent no budget with them.
func graphQLReading(inbox github.QueryRate, details *github.Details) github.QueryRate {
	if details == nil || details.Requests == 0 || details.RateLimit.Limit == 0 {
		return inbox
	}

	reading := details.RateLimit
	if inbox.Later(reading) {
		reading = inbox
	}

	reading.Cost = inbox.Cost + details.RateLimit.Cost

	return reading
}
