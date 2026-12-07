package secalerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mrz1836/nilbox/internal/flight"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/store"
)

// The Security tab's view is built once per change and shared by every read until one of
// what it was built from changes: the window's Cards, CardsIfChanged, and Status, the menu
// bar's cards, the sweep's tally, a triage's answer, and a card's Refresh all take the view
// as last built while it holds.
//
// A read reads what the view is built from as it is stored and held now, before decoding
// any of it (readViewSource): the settings, the open alerts, what the view reads of each
// list (never when an alert was last seen nor when a list was read, which every sweep moves
// and nothing shown reads), the triage, the pinned and muted repositories, the order, the
// fixes, the merges, the inbox's
// pull requests on the repositories the sweep reads or a fix is on, and, while the blast
// radius has a read of the clones, the closed alerts and the advisories' ranges; and what
// the Service holds in memory (the clones' folders, the clones' read, the source standing
// in), by how often it changed (gen). Its key is a hash of all of it (hash.go), and a
// build decodes the very rows it hashed, so a key always names the view built from it. The
// view as last built is taken when it has the same key, the agent sessions and the
// Autopilot routines it watches (viewWatch) read the same, and its moment holds: a view
// built at one moment shows the same until a snooze ends or a merge waits a day for GitHub
// (expiresAt), after which it is built again. Otherwise the read builds it, and every read
// with the same key while it builds shares that build (flight), so a read after a triage or
// an order written, whose key differs, never takes a view a read before it was building.
// Either way, what the view's rows relate is kept again (rememberRelated), for the merges.
//
// Related, the chips, is kept the same way (chipsCache), by a key of what it is built from,
// which holds its day of just fixed alerts and fixes as read at the moment: an alert or a
// fix past its day leaves the read, and so the key.

// latest is the newest of the builds of one thing by the order they started, which a
// source swapped in since (reset) keeps none of: a build that started before another
// never replaces it. from is the start of the build held, or of the last reset, and seq
// the starts taken.
type latest[T any] struct {
	mu   sync.Mutex
	held T
	from uint64
	seq  uint64
}

// start takes the next start, which a build keeps its result with (keep).
func (l *latest[T]) start() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.seq++

	return l.seq
}

// keep holds v, what the build that took start at built, unless a build started since
// holds its own, or a source was swapped in since it started.
func (l *latest[T]) keep(at uint64, v T) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if at > l.from {
		l.held, l.from = v, at
	}
}

// get returns what l holds, the zero T for none.
func (l *latest[T]) get() T {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.held
}

// reset forgets what l holds, and has every build started before it keep nothing.
func (l *latest[T]) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()

	var zero T

	l.held, l.from = zero, l.seq
}

// viewCache is the view as last built in each lens, and the builds in flight, by key;
// builds counts the builds, and finished, when set before any read, hears each one that
// built its view, before the view is kept: both for tests. Each lens keeps its own view
// (byLens), so a read in the lens the tab doesn't keep (CardsIn: the window showing a card
// asked for elsewhere, the prompt editor's alerts) never drops the view every other read
// takes, nor the other way round.
type viewCache struct {
	byLens [2]latest[*viewBuild]

	flight   flight.Group[*viewBuild]
	builds   atomic.Int64
	finished func()
}

// of is the view as last built in lens, the repository lens's for one this build doesn't
// know, as such a lens reads.
func (c *viewCache) of(lens Lens) *latest[*viewBuild] {
	if lens == LensFix {
		return &c.byLens[1]
	}

	return &c.byLens[0]
}

// reset forgets the view of every lens, and has every build started before it keep nothing.
func (c *viewCache) reset() {
	for i := range c.byLens {
		c.byLens[i].reset()
	}
}

// viewBuild is one build of the view: the view and its counts, the cards by fix of each
// list (Open, Snoozed, and Dismissed) whichever lens the view shows (byFix), what its rows
// related, the key of its source (viewSource.key), what it watches beyond it and their key
// as it read them (watched), and the moment it was built at and the one it holds until.
type viewBuild struct {
	view    View
	byFix   [3][]Card
	counts  counts
	related map[pullKey]relatedPull

	key     string
	watch   viewWatch
	watched string

	// builtAt is the moment it was built at, and expires the next at which what it shows
	// changes on its own, zero for none: it holds from the first until the second.
	builtAt time.Time
	expires time.Time
}

// holds reports whether b is the view at now: built at or before it, and before what it
// shows changes on its own.
func (b *viewBuild) holds(now time.Time) bool {
	return !now.Before(b.builtAt) && b.current(now)
}

// current reports whether nothing b shows has changed on its own by now.
func (b *viewBuild) current(now time.Time) bool {
	return b.expires.IsZero() || now.Before(b.expires)
}

// viewWatch is what a build read beyond its source, which a read checks again before it
// takes the build: the agent sessions on the repositories of the fixes (those in a fix's
// task worktree among them) and on the items its rows relate to, and what Autopilot does on
// those items, so a change of a session on anything else still takes it.
type viewWatch struct {
	repos map[string]bool
	items []int64
	on    map[int64]bool
}

// watchOf is the watch of a build whose fixes are fixes and whose rows relate to items.
func watchOf(fixes []fixRow, items []int64) viewWatch {
	w := viewWatch{repos: map[string]bool{}, items: items, on: make(map[int64]bool, len(items))}

	for _, f := range fixes {
		if f.worktree != "" {
			w.repos[f.key()] = true
		}
	}

	for _, id := range items {
		w.on[id] = true
	}

	return w
}

// sessions are the sessions among list that w watches, in the list's order.
func (w viewWatch) sessions(list []AgentSession) []AgentSession {
	var out []AgentSession

	for _, s := range list {
		if s.ItemID > 0 && w.on[s.ItemID] || w.repos[s.Repo.Key()] {
			out = append(out, s)
		}
	}

	return out
}

// key is the key of what w watches, the sessions among list and on, what Autopilot does on
// its items.
func (w viewWatch) key(list []AgentSession, on map[int64]RoutineOn) string {
	k := newKeyHash()
	k.sessions(w.sessions(list))
	k.routines(on)

	return k.sum()
}

// baseSource is what both the view and the chips are built from, as read: the settings,
// the open alerts and the key of their rows, what the view reads of each list, the fixes
// not resolved and the claims of the batches among them, the inbox's pull requests on the
// repositories the sweep reads or a fix is on, and, while the blast radius has a read of
// the clones, that read, the closed alerts and the key of their rows, and the advisories'
// ranges; where each clone is (dirs) and how often what the Service holds in memory changed
// (gen), read together, and whether a source stands in (sample).
type baseSource struct {
	cfg        securityprefs.Config
	alerts     []queries.ListShownAlertsRow
	alertsKey  string
	caps       []queries.ListViewCapsRow
	fixes      []queries.SecurityFix
	claims     []queries.SecurityFixClaim
	pulls      []InboxPull
	radius     *GoClones
	closed     []queries.ListClosedAlertsSinceRow
	closedKey  string
	advisories []queries.SecurityAdvisory
	dirs       map[string]CloneDir
	gen        uint64
	sample     bool
}

// viewSource is what one view is built from, as read, before any of it is decoded:
// baseSource, the triage, the pinned and muted repositories, the order and the lens as kept,
// and the merges; the Routines the build reads Autopilot through, read under s.swap; and the key of
// all of it, but the Routines.
type viewSource struct {
	baseSource

	triage   []queries.SecurityTriage
	rules    reporules.Rules
	prefs    viewPrefs
	merges   []queries.SecurityMerge
	last     []queries.SecurityFix
	routines Routines
	key      string

	// gaveBack are the batches resolved within JustFixed of the read that gave back
	// something they took on, with their claims, whose reasons the rows and units still say.
	gaveBack       []queries.SecurityFix
	gaveBackClaims []queries.SecurityFixClaim
}

// hash is the key of v.
func (v *viewSource) hash() string {
	k := newKeyHash()
	v.write(k)
	k.triageRows(v.triage)
	k.rules(v.rules)
	k.viewPrefs(v.prefs)
	k.mergeRows(v.merges)
	k.fixRows("last batches", v.last)
	k.fixRows("batches resolved", v.gaveBack)
	k.claimRows("their claims", v.gaveBackClaims)

	return k.sum()
}

// write writes b into k.
func (b *baseSource) write(k *keyHash) {
	k.settings(b.cfg)
	k.str(b.alertsKey)
	k.capRows(b.caps)
	k.fixRows("fixes", b.fixes)
	k.claimRows("claims", b.claims)
	k.pulls(b.pulls)
	k.count(b.gen)
	k.flag(b.sample)
	k.flag(b.radius != nil)

	if b.radius != nil {
		k.str(b.closedKey)
		k.advisoryRows(b.advisories)
	}
}

// readBase reads, with cfg the settings as read, what both the view and the chips are
// built from. The caller holds s.swap to read.
func (s *Service) readBase(ctx context.Context, cfg securityprefs.Config) (baseSource, error) {
	b := baseSource{cfg: cfg, sample: s.sample}

	s.mu.Lock()
	b.radius, b.dirs, b.gen = s.radius, s.dirs, s.gen
	s.mu.Unlock()

	var err error

	if b.alerts, err = s.q.ListShownAlerts(ctx); err != nil {
		return baseSource{}, fmt.Errorf("read the security alerts: %w", err)
	}

	b.alertsKey = rowsKey(b.alerts)

	if b.caps, err = s.q.ListViewCaps(ctx); err != nil {
		return baseSource{}, fmt.Errorf("read what the sweep knows of the repositories: %w", err)
	}

	if err = b.readRadius(ctx, s.q, s.now()); err != nil {
		return baseSource{}, err
	}

	if b.fixes, err = s.q.ListUnresolvedFixes(ctx); err != nil {
		return baseSource{}, fmt.Errorf("read the fixes launched: %w", err)
	}

	if anyBatch(b.fixes) {
		if b.claims, err = s.q.ListUnresolvedClaims(ctx); err != nil {
			return baseSource{}, fmt.Errorf("read the alerts the fixes launched claim: %w", err)
		}
	}

	b.pulls = followedPulls(s.readPulls(ctx), b.caps, b.fixes)

	return b, nil
}

// readRadius reads, through q, while the blast radius has a read of the clones, the closed
// alerts it reads at now (readClosed) and the advisories' ranges kept.
func (b *baseSource) readRadius(ctx context.Context, q *queries.Queries, now time.Time) error {
	if b.radius == nil {
		return nil
	}

	var err error

	if b.closed, err = readClosed(ctx, q, now); err != nil {
		return err
	}

	b.closedKey = closedRowsKey(b.closed)

	if b.advisories, err = q.ListAdvisories(ctx); err != nil {
		return fmt.Errorf("read the advisories' ranges: %w", err)
	}

	return nil
}

// readClosed reads, through q, at now, the closed alerts the view and the blast radius read:
// those GitHub closed within ClosedRead, and a Dependabot alert whose advisory is open on
// some repository, however long ago it closed (ListClosedAlertsRead). The trend alone reads
// the days ClosedKept keeps past them.
func readClosed(ctx context.Context, q *queries.Queries, now time.Time) ([]queries.ListClosedAlertsSinceRow, error) {
	cutoff := now.Add(-ClosedRead)

	rows, err := q.ListClosedAlertsRead(ctx, &cutoff)
	if err != nil {
		return nil, fmt.Errorf("read the security alerts just closed: %w", err)
	}

	out := make([]queries.ListClosedAlertsSinceRow, len(rows))
	for i, r := range rows {
		out[i] = queries.ListClosedAlertsSinceRow(r)
	}

	return out, nil
}

// followedPulls are the inbox's pull requests among pulls on a repository the sweep reads
// (caps) or a fix is on (fixes), in the inbox's order: no other relates to an alert, so
// one elsewhere changing never changes the view or the chips.
func followedPulls(pulls []InboxPull, caps []queries.ListViewCapsRow, fixes []queries.SecurityFix) []InboxPull {
	on := make(map[string]bool, len(caps)+len(fixes))

	for _, c := range caps {
		on[repoOf(c.RepoOwner, c.RepoName).Key()] = true
	}

	for _, f := range fixes {
		on[repoOf(f.RepoOwner, f.RepoName).Key()] = true
	}

	out := make([]InboxPull, 0, len(pulls))

	for _, p := range pulls {
		if on[p.Repo.Key()] {
			out = append(out, p)
		}
	}

	return out
}

// readGaveBack reads, through q, the batches resolved within JustFixed of now that gave back
// something they took on, and their claims, which the view's rows and units still say why
// of for that day.
func (v *viewSource) readGaveBack(ctx context.Context, q *queries.Queries, now time.Time) error {
	since := now.Add(-JustFixed)

	resolved, err := q.ListFixesResolvedSince(ctx, &since)
	if err != nil || !anyBatch(resolved) {
		return err
	}

	claims, err := q.ListClaimsResolvedSince(ctx, &since)
	if err != nil {
		return fmt.Errorf("read what the batches resolved took on: %w", err)
	}

	released := map[int64]bool{}

	for _, c := range claims {
		released[c.FixID] = released[c.FixID] || c.ReleasedAt != nil
	}

	v.gaveBack = slices.DeleteFunc(resolved, func(f queries.SecurityFix) bool {
		return f.Kind != fixKindBatch || !released[f.ID]
	})
	v.gaveBackClaims = slices.DeleteFunc(claims, func(c queries.SecurityFixClaim) bool { return !released[c.FixID] })

	return nil
}

// readViewSource reads, with cfg the settings as read, what the view is built from, and
// its key, in lens, or in the lens kept when lens is "". The caller holds s.swap to read.
func (s *Service) readViewSource(ctx context.Context, cfg securityprefs.Config, lens Lens) (*viewSource, error) {
	base, err := s.readBase(ctx, cfg)
	if err != nil {
		return nil, err
	}

	v := &viewSource{baseSource: base, routines: s.routines}

	if v.triage, err = s.q.ListTriage(ctx); err != nil {
		return nil, fmt.Errorf("read the triage of the security alerts: %w", err)
	}

	if v.rules, err = s.repos.RepoRules(ctx); err != nil {
		return nil, fmt.Errorf("read the pinned and muted repositories: %w", err)
	}

	if v.merges, err = s.q.ListMerges(ctx); err != nil {
		return nil, fmt.Errorf("read the merges seen: %w", err)
	}

	if v.last, err = s.q.ListLastMergedBatches(ctx); err != nil {
		return nil, fmt.Errorf("read the last batch merged on each repository: %w", err)
	}

	if err = v.readGaveBack(ctx, s.q, s.now()); err != nil {
		return nil, err
	}

	if v.prefs, err = s.keptView(ctx); err != nil {
		return nil, err
	}

	// The lens a read asks for in place of the kept one, and either as it reads, so a read
	// of the kept lens and one asking for it share their view.
	if lens == "" {
		lens = lensOf(v.prefs.Lens)
	}

	v.prefs.Lens = string(lens)
	v.key = v.hash()

	return v, nil
}

// built returns the Security tab's view as stored and held now, with its counts: the view
// as last built, while it has the same key as what a read reads now, the sessions and the
// routines it watches read the same, and it holds at now; else a build of its own, which
// every read with the same key shares while it runs. It keeps what the view's rows related
// (rememberRelated) either way, and is never nil: an empty view while the switch is off,
// and with an error. It is the view in the lens kept (builtIn). The caller holds s.swap.
func (s *Service) built(ctx context.Context) (*viewBuild, error) {
	return s.builtIn(ctx, "")
}

// builtIn is built, in lens, or in the lens kept when lens is "", never keeping it.
func (s *Service) builtIn(ctx context.Context, lens Lens) (*viewBuild, error) {
	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return s.emptyBuild(false, viewPrefs{}), fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return s.emptyBuild(false, s.keptViewOrNone(ctx)), nil
	}

	src, err := s.readViewSource(ctx, cfg, lens)
	if err != nil {
		return s.emptyBuild(true, viewPrefs{}), err
	}

	b, err := s.viewOf(ctx, src, s.readSessions(ctx), s.now())
	if err != nil {
		return s.emptyBuild(true, src.prefs), err
	}

	s.rememberRelated(b.related)

	return b, nil
}

// viewOf is the view of src, with sessions the agent sessions as read, at now: the view as
// last built in its lens while it holds, else a build shared by every read with the same
// key. One that joined a build begun before what it showed changed on its own builds again.
func (s *Service) viewOf(ctx context.Context, src *viewSource, sessions []AgentSession, now time.Time) (*viewBuild, error) {
	last := s.views.of(lensOf(src.prefs.Lens)).get()

	var watched string

	if last != nil && last.key == src.key {
		watched = last.watch.key(sessions, s.readRoutines(ctx, src.routines, last.watch.items))

		if watched == last.watched && last.holds(now) {
			return last, nil
		}
	}

	// The key every read that shares a build has: the source's, every session as read, and
	// the watched sessions and routines of the view as last built, when it was of the same
	// source.
	key := src.key + "\x00" + sessionsKey(sessions) + "\x00" + watched

	b, err := s.shareBuild(ctx, key, src, sessions, now)
	if err != nil || b.current(now) {
		return b, err
	}

	return s.shareBuild(ctx, key+"\x00"+now.String(), src, sessions, now)
}

// shareBuild builds the view of src with sessions at now, under key, or waits for the
// build under key already running, and keeps the view built as its lens's latest unless a
// build started since keeps its own.
func (s *Service) shareBuild(
	ctx context.Context, key string, src *viewSource, sessions []AgentSession, now time.Time,
) (*viewBuild, error) {
	held := s.views.of(lensOf(src.prefs.Lens))
	at := held.start()

	b, err := s.views.flight.Do(ctx, key, func(ctx context.Context) (*viewBuild, error) {
		b, err := s.buildView(ctx, src, sessions, now)
		if err == nil {
			held.keep(at, b)
		}

		return b, err
	})
	if err != nil {
		return nil, err
	}

	return b, nil
}

// sessionsKey is the key of every session of list, in its order.
func sessionsKey(list []AgentSession) string {
	k := newKeyHash()
	k.sessions(list)

	return k.sum()
}

// viewParts are a view's source decoded: the open alerts it shows, the caps, the triage,
// the blast radius of each Go advisory's card, and the facts its rows read.
type viewParts struct {
	alerts []shownAlert
	caps   map[capKey]capRow
	triage map[triageKey]triageRow
	radii  map[string]cardRadius
	facts  *rowFacts
}

// decodeView decodes src, with sessions the agent sessions as read, at now. It reads
// nothing the swap guards.
func (s *Service) decodeView(src *viewSource, sessions []AgentSession, now time.Time) (viewParts, error) {
	var (
		p   viewParts
		err error
	)

	if p.alerts, err = s.decodeOpen(src.alerts, src.alertsKey); err != nil {
		return viewParts{}, err
	}

	p.alerts = withoutGeneric(p.alerts, src.cfg.GenericSecrets)

	p.caps = viewCapsOf(src.caps)

	if p.triage, err = decodeTriage(src.triage); err != nil {
		return viewParts{}, err
	}

	if p.radii, err = s.radiusFrom(&src.baseSource, p.alerts, p.caps); err != nil {
		return viewParts{}, err
	}

	if p.facts, err = factsFrom(now, s.home, src.fixes, src.claims, src.merges, src.pulls); err != nil {
		return viewParts{}, err
	}

	p.facts.sessions = sessions
	p.facts.lastBatches(src.last)
	p.facts.gaveBack = decodeFixes(src.gaveBack, src.gaveBackClaims)

	return p, nil
}

// radiusFrom works out, from src's read of the clones, the blast radius of each Go
// advisory card among open, by card key (radius): none without a read, or with no Go
// advisory open.
func (s *Service) radiusFrom(src *baseSource, open []shownAlert, caps map[capKey]capRow) (map[string]cardRadius, error) {
	if src.radius == nil || !slices.ContainsFunc(open, isGoAdvisory) {
		return map[string]cardRadius{}, nil
	}

	shut, err := s.decodeClosed(src.closed, src.closedKey)
	if err != nil {
		return nil, err
	}

	kept, err := advisoriesOf(src.advisories)
	if err != nil {
		return nil, err
	}

	return radius(src.radius, open, shut, caps, kept, false), nil
}

// buildView builds the view of src, with sessions the agent sessions as read, at now
// (newView), counting each build and telling a test's finished of each that built its view.
func (s *Service) buildView(ctx context.Context, src *viewSource, sessions []AgentSession, now time.Time) (*viewBuild, error) {
	s.views.builds.Add(1)

	b, err := s.newView(ctx, src, sessions, now)
	if err == nil && s.views.finished != nil {
		s.views.finished()
	}

	return b, err
}

// newView is the view of src, with sessions the agent sessions as read, at now: each row's
// state read from what the app holds, what Autopilot does on the pull requests its rows
// relate to read through src's Routines, and the view's version, what it watches, and until
// when it holds worked out once. It holds the cards of its lens alone: the cards by fix in
// the fix lens, and the repositories' cards, in Shown, in the repository lens, whose lists
// by fix stay in the build (viewBuild.byFix) for the menu bar and a card's Refresh. It stops
// with ctx's error once ctx ends.
func (s *Service) newView(ctx context.Context, src *viewSource, sessions []AgentSession, now time.Time) (*viewBuild, error) {
	p, err := s.decodeView(src, sessions, now)
	if err != nil {
		return nil, err
	}

	items := p.facts.relatedItems(append(slices.Clone(p.alerts), radiusAlerts(p.radii)...))
	p.facts.routines = s.readRoutines(ctx, src.routines, items)
	order, lens := orderOf(src.prefs.Order), lensOf(src.prefs.Lens)

	placed := placing{
		caps: p.caps, triage: p.triage, rules: src.rules, now: now, facts: p.facts, radii: p.radii,
		generic: src.cfg.GenericSecrets, dirs: src.dirs, repoLens: lens == LensRepo,
	}

	pl, err := placeAll(ctx, p.alerts, placed)
	if err != nil {
		return nil, err
	}

	view, n := pl.view, pl.n
	byFix := [3][]Card{view.Open, view.Snoozed, view.Dismissed}
	view.Enabled, view.Lens, view.Order, view.Samples = true, lens, order, src.sample
	view.Posture = pl.posture
	view.Batches, view.Passes = p.facts.batchesFollowed(followedOf(p.caps)), placed.passes(p.alerts)

	if lens == LensRepo {
		repos := pl.repoLists()
		withPasses(repos[placeOpen], view.Passes)
		view.Open, view.Snoozed, view.Dismissed = []Card{}, []Card{}, []Card{}
		view.Shown = showRepos(repos, order)
		view.Badge, view.Asking = repoBadge(repos[placeOpen])
		n.badge = view.Badge
	} else {
		view.Shown = showView(view, order)
	}

	if view.Version, err = versionOf(view); err != nil {
		return nil, err
	}

	watch := watchOf(p.facts.fixes, items)

	return &viewBuild{
		view: view, byFix: byFix, counts: n, related: p.facts.related, key: src.key, watch: watch,
		watched: watch.key(sessions, p.facts.routines), builtAt: now, expires: expiresAt(byFix, pl.units, p.triage, now),
	}, nil
}

// emptyBuild is the build of an empty view, enabled or not, in the order and the lens prefs
// keeps, as a read while the switch is off, or one that couldn't read, returns it. The caller
// holds s.swap.
func (s *Service) emptyBuild(enabled bool, prefs viewPrefs) *viewBuild {
	view := View{
		Enabled: enabled, Open: []Card{}, Snoozed: []Card{}, Dismissed: []Card{}, Lens: lensOf(prefs.Lens),
		Order: orderOf(prefs.Order), Shown: emptyShown(), Samples: s.sample, Batches: []BatchProgress{},
		Passes: []NextPass{},
	}
	view.Version, _ = versionOf(view) // an empty view always encodes

	return &viewBuild{view: view, byFix: [3][]Card{{}, {}, {}}, related: map[pullKey]relatedPull{}}
}

// versionOf is v's version (View.Version): the first eight bytes, in hex, of a SHA-256 of
// its JSON, written a part at a time so no part's JSON is held longer than it is hashed:
// the view without its lists, how many cards each list holds, then each card's; and, in the
// repository lens, each section of Shown without its cards, then each repository's card in
// it. Version is left out, and so is Shown in the fix lens, its lists in the view's order
// (showView), which changes only with them.
func versionOf(v View) (string, error) {
	head := v
	head.Version, head.Shown, head.Open, head.Snoozed, head.Dismissed = "", Shown{}, nil, nil, nil

	h := sha256.New()
	enc := json.NewEncoder(h)

	err := enc.Encode(&head)
	if err == nil {
		err = versionCards(enc, [][]Card{v.Open, v.Snoozed, v.Dismissed})
	}

	if err == nil && v.Lens == LensRepo {
		err = versionRepos(enc, v.Shown)
	}

	if err != nil {
		return "", fmt.Errorf("version the Security tab's view: %w", err)
	}

	return hex.EncodeToString(h.Sum(nil)[:8]), nil
}

// versionCards writes into enc how many cards each of lists holds, then each card.
func versionCards(enc *json.Encoder, lists [][]Card) error {
	sizes := make([]int, 0, len(lists))
	for _, cards := range lists {
		sizes = append(sizes, len(cards))
	}

	if err := enc.Encode(sizes); err != nil {
		return err
	}

	for _, cards := range lists {
		for i := range cards {
			if err := enc.Encode(&cards[i]); err != nil {
				return err
			}
		}
	}

	return nil
}

// versionRepos writes into enc each list of shown, the repository lens's, a section at a
// time (versionSections).
func versionRepos(enc *json.Encoder, shown Shown) error {
	for _, sections := range [][]Section{shown.Open, shown.Snoozed, shown.Dismissed} {
		if err := versionSections(enc, sections); err != nil {
			return err
		}
	}

	return nil
}

// versionSections writes into enc how many sections there are, then each without its cards
// and how many repositories' cards it holds, then each of those.
func versionSections(enc *json.Encoder, sections []Section) error {
	if err := enc.Encode(len(sections)); err != nil {
		return err
	}

	for _, s := range sections {
		repos := s.Repos
		s.Cards, s.Repos = nil, nil

		if err := enc.Encode([]any{&s, len(repos)}); err != nil {
			return err
		}

		for i := range repos {
			if err := enc.Encode(&repos[i]); err != nil {
				return err
			}
		}
	}

	return nil
}

// expiresAt is the next moment after now at which a view built at now from triage would show
// something else on its own: the first snooze to end, and the first row of the cards by fix
// (byFix) or fix unit (units) waiting for GitHub to say it is still waiting (WaitingFor
// after its merge); zero when neither comes.
func expiresAt(byFix [3][]Card, units [3]map[string][]*placedUnit, triage map[triageKey]triageRow, now time.Time) time.Time {
	out := time.Time{}

	for _, t := range triage {
		if t.dismissedAt == nil && t.snoozedUntil != nil {
			out = sooner(out, *t.snoozedUntil, now)
		}
	}

	for _, cards := range byFix {
		for _, c := range cards {
			out = sooner(out, stillWaitingAt(c.Rows, now), now)
		}
	}

	for _, byRepo := range units {
		out = sooner(out, unitsWaitingAt(byRepo, now), now)
	}

	return out
}

// unitsWaitingAt is the first moment after now at which one of units, one place's by
// repository, waiting for GitHub, says it is still waiting (WaitingFor after its merge),
// zero for none.
func unitsWaitingAt(units map[string][]*placedUnit, now time.Time) time.Time {
	out := time.Time{}

	for _, list := range units {
		for _, u := range list {
			if merged, ok := contextWaiting(u.context); ok {
				out = sooner(out, merged.Add(WaitingFor), now)
			}
		}
	}

	return out
}

// stillWaitingAt is the first moment after now at which one of rows, waiting for GitHub,
// says it is still waiting (WaitingFor after its merge), zero for none.
func stillWaitingAt(rows []Row, now time.Time) time.Time {
	out := time.Time{}

	for _, r := range rows {
		if merged, ok := waitingSince(r); ok {
			out = sooner(out, merged.Add(WaitingFor), now)
		}
	}

	return out
}

// sooner is the earlier of a and b after now, the zero time standing for none.
func sooner(a, b, now time.Time) time.Time {
	if !b.After(now) || !a.IsZero() && !b.Before(a) {
		return a
	}

	return b
}

// decodes are the open alerts, and the closed ones the blast radius reads, as last decoded,
// by the key of the rows they were decoded from: the rows read the same between changes,
// so the view, the chips, the triage, a merge's cards, and the sweep's blast radius decode
// them once. Each list is shared by every read of the same rows, so no caller changes one.
type decodes struct {
	mu     sync.Mutex
	open   decodedRows
	closed decodedRows
}

// decodedRows are alerts decoded from the rows keyed key.
type decodedRows struct {
	key    string
	alerts []shownAlert
}

// of is the alerts held decoded from the rows keyed key, else decode's, held from now on.
func (d *decodes) of(held *decodedRows, key string, decode func() ([]shownAlert, error)) ([]shownAlert, error) {
	d.mu.Lock()
	if held.key == key {
		alerts := held.alerts
		d.mu.Unlock()

		return alerts, nil
	}
	d.mu.Unlock()

	alerts, err := decode()
	if err != nil {
		return nil, err
	}

	d.mu.Lock()
	*held = decodedRows{key: key, alerts: alerts}
	d.mu.Unlock()

	return alerts, nil
}

// decodeOpen decodes rows, the open alerts as ListShownAlerts lists them, whose key is key
// (rowsKey), or returns them as decoded last.
func (s *Service) decodeOpen(rows []queries.ListShownAlertsRow, key string) ([]shownAlert, error) {
	return s.decoded.of(&s.decoded.open, key, func() ([]shownAlert, error) {
		return store.ConvertRows(rows, decodeShown)
	})
}

// decodeClosed decodes rows, the closed alerts as ListClosedAlertsSince lists them, whose
// key is key (closedRowsKey), or returns them as decoded last.
func (s *Service) decodeClosed(rows []queries.ListClosedAlertsSinceRow, key string) ([]shownAlert, error) {
	return s.decoded.of(&s.decoded.closed, key, func() ([]shownAlert, error) {
		return store.ConvertRows(rows, func(r queries.ListClosedAlertsSinceRow) (shownAlert, error) {
			return decodeShown(queries.ListShownAlertsRow(r))
		})
	})
}

// rowsKey is the key of rows, the open alerts as ListShownAlerts lists them.
func rowsKey(rows []queries.ListShownAlertsRow) string {
	k := newKeyHash()
	k.shownRows(rows)

	return k.sum()
}

// closedRowsKey is the key of rows, the closed alerts as ListClosedAlertsSince lists them.
func closedRowsKey(rows []queries.ListClosedAlertsSinceRow) string {
	k := newKeyHash()
	k.closedRows(rows)

	return k.sum()
}

// chipsCache is the chips (Related) as last built, and the builds in flight, by key;
// builds counts the builds, for tests.
type chipsCache struct {
	latest[*chipsBuild]

	flight flight.Group[*chipsBuild]
	builds atomic.Int64
}

// chipsBuild is one build of the chips: what Related returns, what its pull requests
// related, and the key of what it was built from (relatedSource.key).
type chipsBuild struct {
	related Related
	pulls   map[pullKey]relatedPull
	key     string
}

// relatedSource is what the chips are built from, as read, before any of it is decoded:
// baseSource, the alerts closed and the fixes resolved within JustFixed of now, with the
// claims of the batches among them, the moment they were read at, and the key of all of it
// but the moment, which the two reads of it hold.
type relatedSource struct {
	baseSource

	justClosed     []queries.ListClosedAlertsSinceRow
	resolved       []queries.SecurityFix
	resolvedClaims []queries.SecurityFixClaim
	now            time.Time
	key            string
}

// readRelatedSource reads, with cfg the settings as read, at now, what the chips are
// built from, and its key. The caller holds s.swap to read.
func (s *Service) readRelatedSource(ctx context.Context, cfg securityprefs.Config, now time.Time) (*relatedSource, error) {
	base, err := s.readBase(ctx, cfg)
	if err != nil {
		return nil, err
	}

	r := &relatedSource{baseSource: base, now: now}
	since := now.Add(-JustFixed)

	if r.justClosed, err = s.q.ListClosedAlertsSince(ctx, &since); err != nil {
		return nil, fmt.Errorf("read the security alerts just closed: %w", err)
	}

	if r.resolved, err = s.q.ListFixesResolvedSince(ctx, &since); err != nil {
		return nil, fmt.Errorf("read the fixes resolved: %w", err)
	}

	if anyBatch(r.resolved) {
		if r.resolvedClaims, err = s.q.ListClaimsResolvedSince(ctx, &since); err != nil {
			return nil, fmt.Errorf("read the alerts the fixes resolved claimed: %w", err)
		}
	}

	k := newKeyHash()
	r.write(k)
	k.closedRows(r.justClosed)
	k.fixRows("resolved", r.resolved)
	k.claimRows("resolved claims", r.resolvedClaims)
	r.key = k.sum()

	return r, nil
}
