package secalerts

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/bump"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/semver"
)

// What each repository's row says is already happening about its alerts there, from what
// the app already knows, asking GitHub nothing: the fixes launched for it (security_fixes),
// the agent sessions running, the inbox's pull requests, what Autopilot does on them, and
// the merges the app saw. The first context that applies sets the row's state (RowState,
// in its order); the others are its Lines, which the row's drawer lists.

// WaitingFor is how long a row waits for GitHub after its related pull request merged
// before it says it is still waiting (Row.StillWaiting).
const WaitingFor = 24 * time.Hour

// Context is one thing happening about a row's alerts: what sets its state, or a line in
// its drawer. The parts its state doesn't use are nil, or "".
type Context struct {
	State RowState `json:"state"`

	// Pull is the related pull request it is about: the fix's, Dependabot's, or one that
	// bumps the package, open or merged.
	Pull *PullContext `json:"pull"`

	// Session is the agent session running: the fix's, or one on the related pull request.
	Session *SessionContext `json:"session"`

	// Routine is the Autopilot routine on the related pull request.
	Routine *RoutineContext `json:"routine"`

	// DependabotError is why Dependabot couldn't open a pull request, in its own words.
	DependabotError *DependabotError `json:"dependabotError"`

	// SnoozedUntil is when a snoozed row's snooze ends, as RFC 3339.
	SnoozedUntil string `json:"snoozedUntil"`
}

// PullContext is a pull request related to an alert, and where it stands: from the alert's
// read and the fix's record, and from the inbox's own card when the inbox holds it.
type PullContext struct {
	// Repo is its repository, as owner/name.
	Repo   string    `json:"repo"`
	Number int       `json:"number"`
	URL    string    `json:"url"`
	State  PullState `json:"state"`
	By     RelatedBy `json:"by"`

	// MergedAt is when it merged, as RFC 3339, "" unless it did.
	MergedAt string `json:"mergedAt"`

	// ItemID is the inbox's item, which a click opens in the review sheet, 0 when the inbox
	// doesn't hold it; Title is its title, "" then.
	ItemID int64  `json:"itemId"`
	Title  string `json:"title"`

	// Checks is GitHub's overall result of its checks (SUCCESS, FAILURE, ERROR, PENDING, or
	// EXPECTED), as the inbox read it while it holds the pull request, else as the sweep
	// did (Dependabot's pull request, and a fix's from its branch), "" when neither said;
	// ChecksState says it in a word (passing, failing, running, or none), and ChecksFailing
	// reports them failing, which offers Fix checks on it. Review is its review decision
	// (APPROVED, CHANGES_REQUESTED, or REVIEW_REQUIRED), from the inbox, else from the
	// sweep's read of a fix's pull request, "" when none is needed or it isn't known.
	Checks        string      `json:"checks"`
	ChecksState   ChecksState `json:"checksState"`
	ChecksFailing bool        `json:"checksFailing"`
	Review        string      `json:"review"`

	// AutoMergePending reports it merging by itself once its checks pass: an auto-merge bot
	// approved it (MergeBot), or GitHub's auto-merge is on.
	AutoMergePending bool   `json:"autoMergePending"`
	MergeBot         string `json:"mergeBot"`

	// BumpsTo is the version its title moves the package to, for one that bumps it.
	BumpsTo string `json:"bumpsTo"`
}

// SessionContext is an agent session about a row's alerts: its ID, by which the window
// finds the session in its own list of them (the one the inbox's cards follow) for its
// session tag and panel, and where it stands, for a window that can't, as while sample
// alerts stand in. Active reports its agent at work or waiting for the user, NeedsYou
// waiting for the user, and Ended one whose agent quit.
type SessionContext struct {
	ID       string   `json:"id"`
	Agent    agent.ID `json:"agent"`
	Active   bool     `json:"active"`
	NeedsYou bool     `json:"needsYou"`
	Ended    bool     `json:"ended"`

	// Since is when it came to the state it is in, as RFC 3339.
	Since    string `json:"since"`
	CanFocus bool   `json:"canFocus"`

	// Dir is the absolute folder it runs in, Prompt the nickname of the prompt it started
	// with ("" for one resumed), and LaunchedAt when it started, as RFC 3339 ("" when not
	// known): what the window's session panel shows of it while the window can't find it in
	// its own list of the sessions.
	Dir        string `json:"dir"`
	Prompt     string `json:"prompt"`
	LaunchedAt string `json:"launchedAt"`
}

// RoutineContext is an Autopilot routine on a related pull request: its name, and what it
// does next.
type RoutineContext struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Next string `json:"next"`
}

// StateCount is how many of a card's rows are in a state.
type StateCount struct {
	State RowState `json:"state"`
	Count int      `json:"count"`
}

// pullKey names a pull request: its repository's key, and its number.
type pullKey struct {
	repo   string
	number int
}

// keyOfPull is the key of pull request number on r.
func keyOfPull(r repo.Name, number int) pullKey {
	return pullKey{repo: r.Key(), number: number}
}

// mergedPull is a related pull request the app saw merge (security_merges): what it was,
// merged, at GitHub's time for the merge, the keys of the cards it related to, and the
// folder its title names as a dependency update's ("/web", "" for none) and the version it
// moves the package to ("" for none).
type mergedPull struct {
	pull  PullContext
	cards map[string]bool
	dir   string
	to    string
}

// relatesTo reports whether the merge m relates to any of alerts, one repository's: it
// related to the card of one of them, in the folder of that one's manifest when its title
// names one (bumpsIn), and, for a Dependabot alert, whose package's card holds every
// advisory of the package, it took that one's own advisory (took). So a fix unit, one
// manifest's, waits on a bump merged in /web only when its manifest is there, while a
// card's row, which holds every manifest of its repository, waits on it while any of its
// alerts' manifests is; and a bump of lodash to 4.17.12 waits for the advisory patched
// there, never for the one patched in 4.17.21.
func (f *rowFacts) relatesTo(m mergedPull, alerts []shownAlert) bool {
	return slices.ContainsFunc(alerts, func(a shownAlert) bool { return f.mergeTakes(m, a, alerts) })
}

// mergeTakes reports whether the merge m relates to alert a, all being the alerts weighed
// with it: it related to a's card, in the folder of a's manifest when its title names one
// (bumpsIn), and, for a Dependabot alert, it took a's own advisory (took).
func (f *rowFacts) mergeTakes(m mergedPull, a shownAlert, all []shownAlert) bool {
	fl := a.row.fields

	if !m.cards[a.cardKey()] {
		return false
	}

	return a.kind != KindDependabot || bumpsIn(m.dir, fl.ManifestPath, fl.Ecosystem) && f.took(m, a, all)
}

// took reports whether m, a merge related to the package card of a, a Dependabot alert,
// took a's own advisory, by what it is, all being the alerts weighed with a: one whose
// version (its title's) reaches a's first patched version (reaches); Dependabot's own for a,
// which a's update, or that of an alert of the same advisory in its folder (sameUpdate),
// names; the pull request of a fix of a's advisory, or of one whose fix reaches a's
// (reaching), not resolved (a fix whose alerts all closed is, so it takes none of those
// left); or any other whose version isn't known, which can't be told.
func (f *rowFacts) took(m mergedPull, a shownAlert, all []shownAlert) bool {
	to := cmp.Or(m.pull.BumpsTo, m.to)
	if to != "" && reaches(to, a.row.fields.PatchedVersion) {
		return true
	}

	switch m.pull.By {
	case RelatedDependabot:
		names := func(b shownAlert) bool { return b.row.pull != nil && b.row.pull.Number == m.pull.Number }

		return names(a) || slices.ContainsFunc(all, func(b shownAlert) bool { return sameUpdate(a, b) && names(b) })
	case RelatedFix:
		return f.fixTook(m, a, all)
	case RelatedBump:
		return to == ""
	default:
		return to == ""
	}
}

// fixTook reports whether m, the pull request of a fix, took a: it is that of a fix of a's
// advisory, or of one whose fix reaches a's (reaching), all being the alerts weighed with a.
func (f *rowFacts) fixTook(m mergedPull, a shownAlert, all []shownAlert) bool {
	opened := func(fix fixRow) bool { return f.opened(fix, m.pull.Number) }

	return slices.ContainsFunc(f.fixesOn(a.repoKey()), func(fix fixRow) bool { return fix.fixes(a) && opened(fix) }) ||
		slices.ContainsFunc(f.reaching(a, all), opened)
}

// sameUpdate reports whether a and b, Dependabot alerts, are of one advisory in one folder
// of one repository, which one of Dependabot's updates clears together.
func sameUpdate(a, b shownAlert) bool {
	return a.kind == KindDependabot && b.kind == KindDependabot && a.row.group == b.row.group &&
		a.repoKey() == b.repoKey() && manifestDir(a.row.fields.ManifestPath) == manifestDir(b.row.fields.ManifestPath)
}

// mergedIn are the merges the app saw on a's repository that took a (mergeTakes), all being
// the alerts weighed with it.
func (f *rowFacts) mergedIn(a shownAlert, all []shownAlert) []PullContext {
	var out []PullContext

	for k, m := range f.merged {
		if k.repo == a.repoKey() && f.mergeTakes(m, a, all) {
			out = append(out, m.pull)
		}
	}

	return out
}

// opened reports whether fix opened pull request number: the one the sweep found from its
// branch, or the inbox's from that branch.
func (f *rowFacts) opened(fix fixRow, number int) bool {
	if fix.prNumber > 0 {
		return fix.prNumber == number
	}

	return slices.ContainsFunc(f.pulls[fix.key()], func(p InboxPull) bool {
		return p.Number == number && p.Branch != "" && p.Branch == fix.branch && !p.IsCrossRepository
	})
}

// reaches reports whether version to, a bump's, reaches patched, an advisory's first patched
// version, a leading v aside: by precedence when both read as semantic versions, else only
// when they are the same as written; never for an advisory with no patched version, which
// no bump clears.
func reaches(to, patched string) bool {
	to, patched = strings.TrimPrefix(strings.TrimSpace(to), "v"), strings.TrimPrefix(strings.TrimSpace(patched), "v")
	if patched == "" {
		return false
	}

	if c, ok := semver.Compare(to, patched); ok {
		return c >= 0
	}

	return to == patched
}

// relatedPull is a pull request a view related to alerts: what it was, the keys of the
// cards it related to, and when, on the real clock, a view last related it.
type relatedPull struct {
	pull  PullContext
	cards map[string]bool
	seen  time.Time
}

// fixRow is a fix launched for a card on a repository, or a batch of fix units there, as
// security_fixes keeps it.
type fixRow struct {
	id          int64
	kind        Kind
	group       string
	repo        repo.Name
	alertNumber int
	branch      string
	worktree    string
	launchedAt  time.Time
	prNumber    int
	prState     PullState
	prChecks    string
	prReview    string
	mergedAt    *time.Time
	prClosedAt  *time.Time

	// batch reports a fix of many fix units in one session (kind fixKindBatch), which is
	// for what it claims alone (claims), never for a card.
	batch  bool
	claims fixClaims

	// repoKey is its repository's key as its decode worked it out, "" for a fix made up
	// otherwise, whose key is worked out when asked (key).
	repoKey string
}

// decodeFix converts one stored fix, a batch without its claims (withClaims).
func decodeFix(f queries.SecurityFix) fixRow {
	r := repoOf(f.RepoOwner, f.RepoName)

	return fixRow{
		id: f.ID, kind: Kind(f.Kind), group: f.GroupKey, repo: r, repoKey: r.Key(),
		alertNumber: int(f.AlertNumber), branch: f.TaskBranch, worktree: f.Worktree, launchedAt: f.LaunchedAt,
		prNumber: int(f.PRNumber),
		prState:  PullState(f.PRState), prChecks: f.PRChecks, prReview: f.PRReview, mergedAt: f.MergedAt,
		prClosedAt: f.PRClosedAt, batch: f.Kind == fixKindBatch,
	}
}

// decodeFixes converts stored fixes, in order, each batch with its claims among claims.
func decodeFixes(rows []queries.SecurityFix, claims []queries.SecurityFixClaim) []fixRow {
	out := make([]fixRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, decodeFix(row))
	}

	return withClaims(out, claims)
}

// key is the key of the fix's repository.
func (f fixRow) key() string {
	if f.repoKey != "" {
		return f.repoKey
	}

	return f.repo.Key()
}

// fixes reports whether the fix is for alert a on a's repository: a batch for each alert it
// claims in force (fixClaims.covers), a secret's fix for its one alert, and any other for its
// group, a's card's.
func (f fixRow) fixes(a shownAlert) bool {
	if f.key() != a.repoKey() {
		return false
	}

	if f.batch {
		return f.claims.covers(a)
	}

	if f.kind != a.kind {
		return false
	}

	if f.kind == KindSecretScanning {
		return f.alertNumber == a.row.number
	}

	return f.group == a.row.group
}

// rowFacts is what the rows read of what is already happening about their alerts, read
// once for a view, all of it local: the fixes not resolved, the inbox's pull requests, the
// agent sessions running, what Autopilot does on the related pull requests, and the merges
// the app saw.
//
// related collects, as the rows are built, every pull request they relate to, which the
// Service keeps (rememberRelated), so a merge of one the inbox no longer holds is still
// known for related.
type rowFacts struct {
	fixes    []fixRow
	pulls    map[string][]InboxPull
	byNumber map[pullKey]InboxPull
	updates  map[pullKey]bump.Update
	sessions []AgentSession
	routines map[int64]RoutineOn
	merged   map[pullKey]mergedPull
	now      time.Time
	related  map[pullKey]relatedPull

	// home is the user's home folder, which a folder written with ~ is read under.
	home string

	// last is the newest batch merged on each repository, resolved or not, by its key
	// (lastBatches): what the next pass may be offered after (passes.go); and gaveBack the
	// batches resolved within JustFixed that gave back something they took on, whose reasons
	// the rows and units still say (batchprogress.go), never among fixes.
	last     map[string]fixRow
	gaveBack []fixRow

	// listed is each session's place in sessions, by its ID, inWorktree the sessions in
	// each fix's task worktree (sessionsIn), by the fix's repository and folder, and byRepo
	// the fixes by their repository's key: each worked out once for a view, when first
	// asked, so fixes and sessions are never changed after.
	listed     map[string]int
	inWorktree map[string][]AgentSession
	byRepo     map[string][]fixRow
}

// noFacts are the facts of a view that reads none: every row to do, snoozed, or dismissed.
func noFacts(now time.Time) *rowFacts {
	return &rowFacts{
		pulls: map[string][]InboxPull{}, byNumber: map[pullKey]InboxPull{}, updates: map[pullKey]bump.Update{},
		routines: map[int64]RoutineOn{}, merged: map[pullKey]mergedPull{}, now: now, related: map[pullKey]relatedPull{},
	}
}

// relate records that pull request p on r relates to the card key.
func (f *rowFacts) relate(r repo.Name, p PullContext, key string) {
	k := keyOfPull(r, p.Number)

	got, ok := f.related[k]
	if !ok {
		got = relatedPull{pull: p, cards: map[string]bool{}}
	}

	got.cards[key] = true
	f.related[k] = got
}

// relateByCard records that each of pulls, the related pull requests of alerts (one
// repository's), relates to the card of each of alerts it relates to (relatedPulls of that
// alert alone): to the one card of alerts all on one card, as a card's row's and a fix
// unit's are, and, for alerts of several cards, to each card only for the alerts it relates
// to. Which advisories of a package's card a merge took is told again from the merge itself
// (rowFacts.took).
func (f *rowFacts) relateByCard(alerts []shownAlert, pulls []PullContext) {
	if len(alerts) == 0 {
		return
	}

	first := alerts[0]
	card := first.cardKey()

	if !slices.ContainsFunc(alerts, func(a shownAlert) bool { return a.cardKey() != card }) {
		for _, pull := range pulls {
			f.relate(first.repo, pull, card)
		}

		return
	}

	for _, a := range alerts {
		for _, own := range f.relatedPulls([]shownAlert{a}) {
			if i := slices.IndexFunc(pulls, func(p PullContext) bool { return p.Number == own.Number }); i >= 0 {
				f.relate(a.repo, pulls[i], a.cardKey())
			}
		}
	}
}

// factsFrom are, at now, what both the rows and the chips read, from what was read of it:
// the fixes not resolved, with the claims of the batches among them, the merges recorded
// (none for the chips, which read none), and the inbox's pull requests, a folder written
// with ~ read under home. The sessions and what Autopilot does on the related pull requests
// are the view's own (buildView). A source that couldn't be read was read as saying
// nothing, so the view still shows every alert; only what the app keeps itself, the fixes
// and the merges, fails it.
func factsFrom(
	now time.Time, home string, fixes []queries.SecurityFix, claims []queries.SecurityFixClaim,
	merges []queries.SecurityMerge, pulls []InboxPull,
) (*rowFacts, error) {
	f := noFacts(now)
	f.home = home
	f.fixes = decodeFixes(fixes, claims)

	merged, err := mergesOf(merges)
	if err != nil {
		return nil, err
	}

	f.merged = merged
	f.addPulls(pulls)

	return f, nil
}

// addPulls indexes the inbox's pull requests by repository, and by repository and number,
// and reads once the dependency update each one's title says, for one that names one
// package and the version it moves to.
func (f *rowFacts) addPulls(pulls []InboxPull) {
	for _, p := range pulls {
		if !p.Repo.Valid() || p.Number <= 0 {
			continue
		}

		k := keyOfPull(p.Repo, p.Number)
		f.pulls[p.Repo.Key()] = append(f.pulls[p.Repo.Key()], p)
		f.byNumber[k] = p

		if u, ok := bump.Parse(p.Title); ok && u.Name != "" && u.To != "" {
			f.updates[k] = u
		}
	}
}

// readPulls reads the inbox's pull requests, none without Items or when they can't be read.
func (s *Service) readPulls(ctx context.Context) []InboxPull {
	if s.items == nil {
		return nil
	}

	pulls, err := s.items.Pulls(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the inbox's pull requests for the Security tab", "error", err)
		}

		return nil
	}

	return pulls
}

// readSessions reads the agent sessions the sessions list, newest first, ended ones
// included, none without Sessions or when they can't be read.
func (s *Service) readSessions(ctx context.Context) []AgentSession {
	if s.sessions == nil {
		return nil
	}

	listed, err := s.sessions.List(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the agent sessions for the Security tab", "error", err)
		}

		return nil
	}

	return listed
}

// readRoutines reads, through routines, what Autopilot does on the items with ids, none
// without Routines, for no item, or when it can't be read. The caller passes the source's
// Routines it read under s.swap, so a build that outlives its caller reads no field the
// swap guards.
func (s *Service) readRoutines(ctx context.Context, routines Routines, ids []int64) map[int64]RoutineOn {
	if routines == nil || len(ids) == 0 {
		return map[int64]RoutineOn{}
	}

	on, err := routines.OnItems(ctx, ids)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read Autopilot for the Security tab", "error", err)
		}

		return map[int64]RoutineOn{}
	}

	if on == nil {
		return map[int64]RoutineOn{}
	}

	return on
}

// relatedItems returns the inbox's items related to any of alerts, each once, in order.
func (f *rowFacts) relatedItems(alerts []shownAlert) []int64 {
	seen := map[int64]bool{}
	out := []int64{}

	for _, a := range alerts {
		for _, p := range f.relatedPulls([]shownAlert{a}) {
			if p.ItemID > 0 && !seen[p.ItemID] {
				seen[p.ItemID] = true
				out = append(out, p.ItemID)
			}
		}
	}

	slices.Sort(out)

	return out
}

// relatedPulls returns the pull requests related to alerts, one repository's on one card,
// each once by number, by the first rule that relates it: the fix's, Dependabot's, then
// one that bumps the package. A merge the app saw marks one merged before a sweep reads it,
// and one that left the inbox with its merge still relates to the card it related to.
func (f *rowFacts) relatedPulls(alerts []shownAlert) []PullContext {
	if len(alerts) == 0 {
		return nil
	}

	var related pullList

	for _, fix := range f.fixesOf(alerts) {
		if p, ok := f.fixPull(fix); ok {
			related.add(p)
		}
	}

	related.add(f.dependabotPulls(alerts)...)
	related.add(f.bumps(alerts)...)
	related.add(f.mergedOf(alerts)...)

	return related
}

// dependabotPulls are Dependabot's own pull requests of alerts, one repository's.
func (f *rowFacts) dependabotPulls(alerts []shownAlert) []PullContext {
	var out []PullContext

	for _, a := range alerts {
		if p := a.row.pull; p != nil && p.Number > 0 {
			out = append(out, f.pullContext(a.repo, p.Number, RelatedDependabot,
				pullRead{state: p.State, mergedAt: p.MergedAt, checks: p.Checks}))
		}
	}

	return out
}

// mergedOf are the merges the app saw of pull requests related to alerts' cards on their
// repository, as a view last related them, each in the folder of one of alerts' manifests
// when its title names one, each its own advisory's (relatesTo).
func (f *rowFacts) mergedOf(alerts []shownAlert) []PullContext {
	r := alerts[0].repoKey()

	var out []PullContext

	for k, m := range f.merged {
		if k.repo == r && f.relatesTo(m, alerts) {
			out = append(out, m.pull)
		}
	}

	slices.SortFunc(out, func(a, b PullContext) int { return cmp.Compare(a.Number, b.Number) })

	return out
}

// pullList is a row's related pull requests, each once by number, in the order first
// related.
type pullList []PullContext

// add adds each of pulls, or adds what it says to the same pull request related before.
func (l *pullList) add(pulls ...PullContext) {
	for _, p := range pulls {
		if i := slices.IndexFunc(*l, func(q PullContext) bool { return q.Number == p.Number }); i >= 0 {
			(*l)[i] = mergeContexts((*l)[i], p)

			continue
		}

		*l = append(*l, p)
	}
}

// mergeContexts is a, a pull request related by an earlier rule, with what b, the same
// pull request related by a later one, adds: the version it bumps to, and a merge.
func mergeContexts(a, b PullContext) PullContext {
	a.BumpsTo = cmp.Or(a.BumpsTo, b.BumpsTo)

	if b.State == PullMerged && a.State != PullMerged {
		a.State, a.MergedAt = PullMerged, b.MergedAt
	}

	return a
}

// fixesOf returns the fixes for alerts' card on their repository, in the order of the
// fixes: only those on that repository are looked at, when alerts are all on one.
func (f *rowFacts) fixesOf(alerts []shownAlert) []fixRow {
	if len(alerts) == 0 {
		return nil
	}

	fixes := f.fixes
	if r := alerts[0].repoKey(); !slices.ContainsFunc(alerts, func(a shownAlert) bool { return a.repoKey() != r }) {
		fixes = f.fixesOn(r)
	}

	var out []fixRow

	for _, fix := range fixes {
		if slices.ContainsFunc(alerts, fix.fixes) {
			out = append(out, fix)
		}
	}

	return out
}

// fixesOn returns the fixes on the repository keyed key, in their order, gathered by
// repository once.
func (f *rowFacts) fixesOn(key string) []fixRow {
	if f.byRepo == nil {
		f.byRepo = map[string][]fixRow{}

		for _, fix := range f.fixes {
			f.byRepo[fix.key()] = append(f.byRepo[fix.key()], fix)
		}
	}

	return f.byRepo[key]
}

// fixPull is the pull request a fix opened: the one the sweep found from its branch, or
// else the inbox's pull request from that branch, open, never one from a fork.
func (f *rowFacts) fixPull(fix fixRow) (PullContext, bool) {
	if fix.prNumber > 0 {
		return f.pullContext(fix.repo, fix.prNumber, RelatedFix, pullRead{
			state: cmp.Or(fix.prState, PullOpen), mergedAt: formatTime(fix.mergedAt), checks: fix.prChecks, review: fix.prReview,
		}), true
	}

	for _, p := range f.pulls[fix.key()] {
		if p.Branch == fix.branch && !p.IsCrossRepository {
			return f.pullContext(fix.repo, p.Number, RelatedFix, pullRead{state: PullOpen}), true
		}
	}

	return PullContext{}, false
}

// pullRead is where a related pull request stands as the app's own records say: its state,
// when it merged ("" unless it did), and its checks and review as the sweep last read them,
// "" when it didn't say.
type pullRead struct {
	state    PullState
	mergedAt string
	checks   string
	review   string
}

// pullContext is pull request number on r, related by by, as read says it stands, with what
// the inbox holds of it, its own read newer: an open one the inbox lists is open.
func (f *rowFacts) pullContext(r repo.Name, number int, by RelatedBy, read pullRead) PullContext {
	out := PullContext{
		Repo: r.String(), Number: number, URL: github.PullURL(r, number), State: read.state, By: by,
		MergedAt: read.mergedAt, Checks: read.checks, Review: read.review,
	}

	if p, ok := f.byNumber[keyOfPull(r, number)]; ok {
		out.ItemID, out.Title, out.URL = p.ItemID, p.Title, cmp.Or(p.URL, out.URL)
		out.Checks, out.Review, out.MergeBot = cmp.Or(p.Checks, out.Checks), cmp.Or(p.Review, out.Review), p.MergeBot
		out.AutoMergePending = p.MergeBot != "" || p.AutoMerge

		if u, bumps := f.updates[keyOfPull(r, number)]; bumps {
			out.BumpsTo = u.To
		}
	}

	out.ChecksState = checksState(out.Checks)
	out.ChecksFailing = out.ChecksState == ChecksFailing

	return out
}

// bumps returns the inbox's pull requests on alerts' repository whose titles bump the
// package of one of alerts, open Dependabot alerts, to its first patched version or past it.
func (f *rowFacts) bumps(alerts []shownAlert) []PullContext {
	var out []PullContext

	r, key := alerts[0].repo, alerts[0].repoKey()

	for _, p := range f.pulls[key] {
		u, ok := f.updates[pullKey{repo: key, number: p.Number}]
		if !ok {
			continue
		}

		if slices.ContainsFunc(alerts, func(a shownAlert) bool { return bumpsPast(u, a) }) {
			out = append(out, f.pullContext(r, p.Number, RelatedBump, pullRead{state: PullOpen}))
		}
	}

	return out
}

// bumpsPast reports whether u moves alert a's package, a Dependabot alert's, to its first
// patched version or past it, in the folder of a's manifest when u's title names one (bumpsIn):
// a version semantic versioning can't compare counts only when it is the patched one, as
// written.
func bumpsPast(u bump.Update, a shownAlert) bool {
	f := a.row.fields
	if a.kind != KindDependabot || f.Package == "" || f.PatchedVersion == "" || !samePackage(f.Ecosystem, u.Name, f.Package) ||
		!bumpsIn(u.Dir, f.ManifestPath, f.Ecosystem) {
		return false
	}

	to, patched := strings.TrimPrefix(u.To, "v"), strings.TrimPrefix(f.PatchedVersion, "v")
	if c, ok := semver.Compare(to, patched); ok {
		return c >= 0
	}

	return to == patched
}

// workContexts are the contexts of alerts, one repository's on a card, whose related pull
// requests are pulls, but the user's triage: what is happening about them there, in the
// order of RowState.
func (f *rowFacts) workContexts(alerts []shownAlert, pulls []PullContext) []Context {
	out := f.fixSessions(alerts, pulls)
	out = append(out, f.pullSessions(pulls)...)
	out = append(out, f.pullRoutines(pulls)...)
	out = append(out, pullStates(pulls, alerts[0].kind)...)

	if i := slices.IndexFunc(alerts, func(a shownAlert) bool { return a.row.depError != nil }); i >= 0 {
		out = append(out, Context{State: RowDependabotFailed, DependabotError: alerts[i].row.depError})
	}

	return out
}

// pullStates are what the related pull requests pulls say of a row of kind: each one open,
// the fix's, then Dependabot's, then the bumps; then each one merged, waiting for GitHub,
// or, for a secret, which never closes on a merge, to resolve on GitHub.
func pullStates(pulls []PullContext, kind Kind) []Context {
	var out []Context

	for _, by := range []RelatedBy{RelatedFix, RelatedDependabot, RelatedBump} {
		out = append(out, inState(pulls, by, PullOpen, openState(by))...)
	}

	waiting := RowWaiting
	if kind == KindSecretScanning {
		waiting = RowResolve
	}

	return append(out, inState(pulls, "", PullMerged, waiting)...)
}

// inState are the contexts, of state, of the pull requests among pulls in pull, related
// by by, or by any rule for "".
func inState(pulls []PullContext, by RelatedBy, pull PullState, state RowState) []Context {
	var out []Context

	for _, p := range pulls {
		if p.State == pull && (by == "" || p.By == by) {
			out = append(out, Context{State: state, Pull: new(p)})
		}
	}

	return out
}

// openState is the state an open pull request related by by sets.
func openState(by RelatedBy) RowState {
	switch by {
	case RelatedFix:
		return RowFixOpen
	case RelatedDependabot:
		return RowDependabotOpen
	case RelatedBump:
		return RowBumped
	default:
		return RowBumped
	}
}

// fixSessions are the sessions at work (AgentSession.Active: working, or waiting for the
// user) in the task worktrees of alerts' fixes whose pull requests, among pulls, haven't
// merged: once one has, its session is done with the fix, and one idle or ended leaves the
// row to its pull request, or to do.
func (f *rowFacts) fixSessions(alerts []shownAlert, pulls []PullContext) []Context {
	return f.fixSessionsOf(f.fixesOf(alerts), pulls)
}

// reaching are the fixes on a's repository, a Dependabot alert's, of another advisory of
// its package, among all (the alerts weighed with it, on the same card), whose first patched
// version reaches a's (reaches): the bump such a fix makes clears a too, as a Fix… of a
// package's row launches for its furthest fix. None for an alert of another kind, or one
// with no patched version.
func (f *rowFacts) reaching(a shownAlert, all []shownAlert) []fixRow {
	patched := a.row.fields.PatchedVersion
	if a.kind != KindDependabot || strings.TrimSpace(patched) == "" {
		return nil
	}

	var out []fixRow

	for _, fix := range f.fixesOn(a.repoKey()) {
		if fix.kind != KindDependabot || fix.group == a.row.group {
			continue
		}

		if slices.ContainsFunc(all, func(b shownAlert) bool {
			return b.row.group == fix.group && b.repoKey() == a.repoKey() && b.cardKey() == a.cardKey() &&
				reaches(b.row.fields.PatchedVersion, patched)
		}) {
			out = append(out, fix)
		}
	}

	return out
}

// fixSessionsOf are the sessions at work in the task worktrees of fixes whose pull
// requests, among pulls, haven't merged (fixSessions).
func (f *rowFacts) fixSessionsOf(fixes []fixRow, pulls []PullContext) []Context {
	var out []Context

	for _, fix := range fixes {
		pull, hasPull := f.fixPullIn(fix, pulls)
		if fix.worktree == "" || hasPull && pull.State == PullMerged {
			continue
		}

		for _, s := range f.sessionsIn(fix) {
			if s.Active {
				out = append(out, fixingContext(s, pull, hasPull))
			}
		}
	}

	return out
}

// fixingContext is a fix's session s at work, with the fix's pull request beside it when it
// has one (hasPull).
func fixingContext(s AgentSession, pull PullContext, hasPull bool) Context {
	c := Context{State: RowFixing, Session: sessionContext(s)}
	if hasPull {
		c.Pull = new(pull)
	}

	return c
}

// sessionsIn are the sessions in fix's task worktree, on its repository, newest first, ended
// ones included, the two folders compared absolute, each written with ~ or not: worked out
// once for each fix's repository and folder, and shared, so no caller changes the list.
func (f *rowFacts) sessionsIn(fix fixRow) []AgentSession {
	key := fix.key() + "\x00" + fix.worktree
	if got, ok := f.inWorktree[key]; ok {
		return got
	}

	var out []AgentSession

	worktree := f.absolute(fix.worktree)

	for _, s := range f.sessions {
		if s.Repo.Key() == fix.key() && paths.Same(f.absolute(s.Dir), worktree) {
			out = append(out, s)
		}
	}

	if f.inWorktree == nil {
		f.inWorktree = map[string][]AgentSession{}
	}

	f.inWorktree[key] = out

	return out
}

// rowSessions are the sessions in the task worktrees of alerts' fixes, one repository's on
// a card, newest first, each once, whatever each is doing: what the row's session tag
// shows, beside whatever state the row is in.
func (f *rowFacts) rowSessions(alerts []shownAlert) []SessionContext {
	out := []SessionContext{}
	seen := map[string]bool{}

	for _, fix := range f.fixesOf(alerts) {
		if fix.worktree == "" {
			continue
		}

		for _, s := range f.sessionsIn(fix) {
			if !seen[s.ID] {
				seen[s.ID] = true
				out = append(out, *sessionContext(s))
			}
		}
	}

	// The fixes' sessions come in the list's order, newest first, whichever fix each is of.
	order := f.sessionOrder()

	slices.SortStableFunc(out, func(a, b SessionContext) int { return cmp.Compare(order[a.ID], order[b.ID]) })

	return out
}

// sessionOrder is each session's place in the list, by its ID, worked out once.
func (f *rowFacts) sessionOrder() map[string]int {
	if f.listed == nil {
		f.listed = make(map[string]int, len(f.sessions))

		for i, s := range f.sessions {
			f.listed[s.ID] = i
		}
	}

	return f.listed
}

// setWork sets on row what is under way about alerts there: the sessions of their fixes
// (rowSessions), pulls, their related pull requests, never nil, and what a batch that took
// any of them on did (rowBatch).
func (f *rowFacts) setWork(row *Row, alerts []shownAlert, pulls []PullContext) {
	row.Sessions, row.Pulls, row.Batch = f.rowSessions(alerts), slices.Clone(pulls), f.rowBatch(alerts)

	if row.Pulls == nil {
		row.Pulls = []PullContext{}
	}
}

// sumWork sets on card what is under way about it across its rows: their sessions and
// their related pull requests, in the order of its rows, each once.
func sumWork(card *Card) {
	card.Sessions, card.Pulls = []SessionContext{}, []PullContext{}

	for _, r := range card.Rows {
		card.Sessions = append(card.Sessions, r.Sessions...)
		card.Pulls = append(card.Pulls, r.Pulls...)
	}

	card.Sessions = uniqueBy(card.Sessions, func(s SessionContext) string { return s.ID })
	card.Pulls = uniqueBy(card.Pulls, func(p PullContext) string { return p.Repo + "#" + strconv.Itoa(p.Number) })
}

// uniqueBy is items, each key once, in order.
func uniqueBy[T any](items []T, key func(T) string) []T {
	seen := make(map[string]bool, len(items))

	return slices.DeleteFunc(items, func(item T) bool {
		k := key(item)
		if seen[k] {
			return true
		}

		seen[k] = true

		return false
	})
}

// absolute is dir with a leading ~ read under the home folder, or as it is when it can't
// be.
func (f *rowFacts) absolute(dir string) string {
	if abs, err := paths.ExpandHome(dir, f.home); err == nil {
		return abs
	}

	return dir
}

// fixPullIn is the pull request fix opened, as pulls, the row's related pull requests,
// hold it, merged when the app saw it merge.
func (f *rowFacts) fixPullIn(fix fixRow, pulls []PullContext) (PullContext, bool) {
	pull, ok := f.fixPull(fix)
	if !ok {
		return PullContext{}, false
	}

	if i := slices.IndexFunc(pulls, func(p PullContext) bool { return p.Number == pull.Number }); i >= 0 {
		return pulls[i], true
	}

	return pull, true
}

// pullSessions are the sessions at work (AgentSession.Active) on the open related pull
// requests the inbox holds: one idle or ended leaves the row to the pull request.
func (f *rowFacts) pullSessions(pulls []PullContext) []Context {
	var out []Context

	for _, pull := range pulls {
		if pull.State != PullOpen || pull.ItemID <= 0 {
			continue
		}

		for _, s := range f.sessions {
			if s.ItemID == pull.ItemID && s.Active {
				out = append(out, Context{State: RowSession, Session: sessionContext(s), Pull: new(pull)})
			}
		}
	}

	return out
}

// pullRoutines are the Autopilot routines on the open related pull requests the inbox holds.
func (f *rowFacts) pullRoutines(pulls []PullContext) []Context {
	var out []Context

	for _, pull := range pulls {
		if pull.State != PullOpen || pull.ItemID <= 0 {
			continue
		}

		if r, ok := f.routines[pull.ItemID]; ok {
			out = append(out, Context{
				State: RowRoutine, Routine: &RoutineContext{ID: r.RoutineID, Name: r.Routine, Next: r.Next}, Pull: new(pull),
			})
		}
	}

	return out
}

// triageContexts is the snooze or the dismissal of alerts, in the place at.
func triageContexts(alerts []shownAlert, at place, p placing) []Context {
	switch at {
	case placeSnoozed:
		until := ""

		for _, a := range alerts {
			if t, ok := p.triageOf(a); ok && t.snoozedUntil != nil {
				until = cmp.Or(until, formatTime(t.snoozedUntil))
			}
		}

		return []Context{{State: RowSnoozed, SnoozedUntil: until}}
	case placeDismissed:
		return []Context{{State: RowDismissed}}
	case placeOpen:
		return nil
	default:
		return nil
	}
}

// sessionContext is a running session, as a row shows it.
func sessionContext(s AgentSession) *SessionContext {
	return &SessionContext{
		ID: s.ID, Agent: s.Agent, Active: s.Active, NeedsYou: s.NeedsYou, Ended: s.Ended, Since: stamp(s.Since),
		CanFocus: s.CanFocus, Dir: s.Dir, Prompt: s.Prompt, LaunchedAt: stamp(s.LaunchedAt),
	}
}

// stamp is t as RFC 3339, "" for the zero time.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return clock.Format(t)
}

// stateRow sets row's state, context, and lines from contexts, and whether it is still
// waiting a day after its pull request merged, at now.
func stateRow(row *Row, contexts []Context, now time.Time) {
	row.Context, row.Lines = Context{State: RowToDo}, []Context{}

	if len(contexts) > 0 {
		row.Context, row.Lines = contexts[0], contexts[1:]
	}

	row.State = row.Context.State

	row.StillWaiting = stillWaiting(row.Context, now)
}

// waitingSince is when the pull request row waits for GitHub after merged, for a row that
// waits (RowWaiting) on one whose merge is known: WaitingFor after it, the row says it is
// still waiting.
func waitingSince(row Row) (time.Time, bool) {
	return contextWaiting(row.Context)
}

// contextWaiting is when the pull request c, a row's or a fix unit's context, waits for
// GitHub after merged, for one that waits (RowWaiting) on one whose merge is known.
func contextWaiting(c Context) (time.Time, bool) {
	if c.State != RowWaiting || c.Pull == nil {
		return time.Time{}, false
	}

	merged, err := time.Parse(time.RFC3339, c.Pull.MergedAt)

	return merged, err == nil
}

// stillWaiting reports c, a context waiting for GitHub, waiting WaitingFor by now, so it
// says it is still waiting.
func stillWaiting(c Context, now time.Time) bool {
	merged, ok := contextWaiting(c)

	return ok && now.Sub(merged) >= WaitingFor
}

// stateCounts counts rows by state, in the order of RowState, the states none is in left
// out, in one pass over rows.
func stateCounts(rows []Row) []StateCount {
	states := RowStates()
	n := make([]int, len(states))

	for _, r := range rows {
		if i := slices.Index(states, r.State); i >= 0 {
			n[i]++
		}
	}

	out := []StateCount{}

	for i, state := range states {
		if n[i] > 0 {
			out = append(out, StateCount{State: state, Count: n[i]})
		}
	}

	return out
}
