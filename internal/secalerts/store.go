package secalerts

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
)

// capKey names one list of one repository: the repository's key, and the list.
type capKey struct {
	repo string
	list List
}

// capRow is what the sweep knows of one list of one repository (security_repo_caps).
type capRow struct {
	repo       repo.Name
	list       List
	capability Capability
	checkedAt  *time.Time
	etag       string
	read       Read
	readAt     *time.Time
	problem    string

	// firstListedAt is when a read first listed the list, nil while none has.
	firstListedAt *time.Time
	scopes        []string
	truncated     bool
	open          int
	cloned        bool

	// permission is the viewer's access to the repository, defaultOID its default branch's
	// newest commit on GitHub, and archived whether GitHub archived it: on its Dependabot
	// row alone.
	permission Permission
	defaultOID string
	archived   bool
}

// listCaps reads what the sweep knows of every repository it reads, by repository and
// list.
func (s *Service) listCaps(ctx context.Context) (map[capKey]capRow, error) {
	return listCaps(ctx, s.q)
}

// listCaps reads every row of security_repo_caps through q.
func listCaps(ctx context.Context, q *queries.Queries) (map[capKey]capRow, error) {
	rows, err := q.ListCaps(ctx)
	if err != nil {
		return nil, fmt.Errorf("read what the sweep knows of the repositories: %w", err)
	}

	return capsOf(rows)
}

// capsOf decodes rows, every row of security_repo_caps, by repository and list.
func capsOf(rows []queries.SecurityRepoCap) (map[capKey]capRow, error) {
	caps, err := store.ConvertRows(rows, func(r queries.SecurityRepoCap) (capRow, error) {
		scopes, decodeErr := store.DecodeJSON[[]string](r.Scopes)
		if decodeErr != nil {
			return capRow{}, fmt.Errorf("read the scopes of %s/%s: %w", r.RepoOwner, r.RepoName, decodeErr)
		}

		return capRow{
			repo: repoOf(r.RepoOwner, r.RepoName), list: List(r.List), capability: Capability(r.Capability),
			checkedAt: r.CheckedAt, etag: r.Etag, read: Read(r.Read), readAt: r.ReadAt, problem: r.Problem,
			scopes: nonNil(scopes), truncated: r.Truncated, open: int(r.OpenCount), cloned: r.Cloned,
			firstListedAt: r.FirstListedAt, permission: Permission(r.ViewerPermission), defaultOID: r.DefaultOID,
			archived: r.Archived,
		}, nil
	})
	if err != nil {
		return nil, err
	}

	out := make(map[capKey]capRow, len(caps))
	for _, c := range caps {
		out[capKey{repo: c.repo.Key(), list: c.list}] = c
	}

	return out, nil
}

// viewCapsOf is rows, what the view reads of every repository's lists, by repository and
// list: the rest of each capRow, which no view reads, left empty.
func viewCapsOf(rows []queries.ListViewCapsRow) map[capKey]capRow {
	out := make(map[capKey]capRow, len(rows))

	for _, r := range rows {
		c := capRow{
			repo: repoOf(r.RepoOwner, r.RepoName), list: List(r.List), capability: Capability(r.Capability),
			read: Read(r.Read), problem: r.Problem, scopes: []string{}, truncated: r.Truncated, cloned: r.Cloned,
			permission: Permission(r.ViewerPermission), defaultOID: r.DefaultOID, archived: r.Archived,
		}
		out[capKey{repo: c.repo.Key(), list: c.list}] = c
	}

	return out
}

// setCap stores c, through q: a capability or a read never set is unknown, or unread, and
// a read that listed is the list's first listed read when none was before.
func setCap(ctx context.Context, q *queries.Queries, c capRow) error {
	if c.capability == "" {
		c.capability = CapabilityUnknown
	}

	if c.read == "" {
		c.read = ReadUnread
	}

	if c.read == ReadListed && c.firstListedAt == nil {
		c.firstListedAt = c.readAt
	}

	scopes, err := store.EncodeJSON(nonNil(c.scopes))
	if err != nil {
		return err
	}

	err = q.SetCapRead(ctx, queries.SetCapReadParams{
		Capability: string(c.capability), CheckedAt: c.checkedAt, Etag: c.etag, Read: string(c.read), ReadAt: c.readAt,
		FirstListedAt: c.firstListedAt, Problem: c.problem, Scopes: scopes, Truncated: c.truncated, OpenCount: int64(max(c.open, 0)),
		ViewerPermission: string(c.permission), DefaultOID: c.defaultOID, Archived: c.archived,
		RepoOwner: c.repo.Owner, RepoName: c.repo.Repo, List: string(c.list),
	})
	if err != nil {
		return fmt.Errorf("record the read of %s's %s alerts: %w", c.repo, c.list, err)
	}

	return nil
}

// tally is what one sweep's reads changed: the alerts it found first, or open again, and
// whether each was found on its list's first read (changedAlert.first); those GitHub
// closed; the fixes resolved because their alerts closed; the related pull requests it
// found merged, for their repositories to be read again; and those it stored open newly, or
// open again (opened), for the inbox to read once.
type tally struct {
	opened []changedAlert
	closed []changedAlert
	fixed  []fixedAlerts
	merged []MergedPull
	pulls  []PullRef
}

// changedAlert is an alert a read found open first, or open again, or closed.
type changedAlert struct {
	repo repo.Name
	kind Kind
	row  alertRow

	// first reports one found on its list's first read (firstRead), which no banner names
	// on its own.
	first bool
}

// cardKey is the key of the alert's card.
func (a changedAlert) cardKey() string {
	return a.row.cardKey(a.kind, a.repo)
}

// fixedAlerts is a fix resolved because its alerts closed, and those of them the read
// closed.
type fixedAlerts struct {
	fix    fixRow
	alerts []changedAlert
}

// add adds other to t.
func (t *tally) add(other tally) {
	t.opened = append(t.opened, other.opened...)
	t.closed = append(t.closed, other.closed...)
	t.fixed = append(t.fixed, other.fixed...)
	t.merged = append(t.merged, other.merged...)
	t.pulls = append(t.pulls, other.pulls...)
}

// firstRead reports whether a read of the list whose row was c, before the read, is its
// first: no read of it there has ever listed its alerts (security_repo_caps.first_listed_at),
// as for a repository newly followed, a list GitHub just turned on, one only ever refused,
// or the generic secrets just turned on again. What such a read finds open was there
// already, and is summed up, never announced one by one. A list that listed before, and was
// refused or failed since, lists no first read.
func firstRead(c capRow) bool {
	return c.firstListedAt == nil
}

// storedAlert decodes a stored alert of r, as a read is reconciled with it.
func storedAlert(r queries.ListRepoAlertsRow) (alertRow, error) {
	f, err := store.DecodeJSON[fields](r.Fields)
	if err != nil {
		return alertRow{}, fmt.Errorf("read alert %d: %w", r.Number, err)
	}

	out := alertRow{number: int(r.Number), severity: Severity(r.Severity), group: r.GroupKey, fields: f, url: r.HtmlURL}

	if r.DependabotPR != nil {
		pull, decodeErr := store.DecodeJSON[Pull](*r.DependabotPR)
		if decodeErr != nil {
			return alertRow{}, fmt.Errorf("read alert %d: %w", r.Number, decodeErr)
		}

		out.pull = &pull
	}

	return out, nil
}

// reconcile stores rows, the alerts of kind a read of r listed open, at now, through q:
// each one new, or open again, counts as opened, found on a first read when first. When
// the read was complete, every stored alert of kind on r it no longer lists, among those
// owns says the read's list holds, is closed: GitHub closed it. Dependabot's own pull
// request for an alert, newly merged while the alert is open, counts as merged, so its
// repository is read again.
func reconcile(
	ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, rows []alertRow, complete bool,
	owns func(group string) bool, now time.Time, first bool,
) (tally, error) {
	stored, err := q.ListRepoAlerts(ctx, queries.ListRepoAlertsParams{RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind)})
	if err != nil {
		return tally{}, fmt.Errorf("read the stored %s alerts of %s: %w", kind, r, err)
	}

	was := make(map[int64]queries.ListRepoAlertsRow, len(stored))
	for _, a := range stored {
		was[a.Number] = a
	}

	var out tally

	for _, row := range rows {
		a, ok := was[int64(row.number)]
		out.add(listedAgain(r, kind, row, a, ok, first))

		if err = upsertAlert(ctx, q, r, kind, row, now); err != nil {
			return tally{}, err
		}

		delete(was, int64(row.number))
	}

	if err = forgetReopenedMerges(ctx, q, r, kind, rows, stored); err != nil {
		return tally{}, err
	}

	if complete {
		out.closed, err = closeUnlisted(ctx, q, r, kind, was, owns, now)
	}

	return out, err
}

// forgetReopenedMerges forgets, through q, the merges recorded for the cards on r of the
// alerts of kind rows, a read, lists open that were stored closed: GitHub opened them again
// after the merge (a revert brought the vulnerable version back, say), so the merge waits
// for nothing any more and the row is to do at once, never waiting until the clean-up. A
// card with an alert there stored open of the same advisory (or, for the other kinds, the
// same card) keeps its merges, which still wait for that one; a package card whose other
// advisory waits on the merge forgets it too, so that one reads to do, never waiting on a
// merge GitHub undid.
func forgetReopenedMerges(
	ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, rows []alertRow, stored []queries.ListRepoAlertsRow,
) error {
	before := make(map[int64]queries.ListRepoAlertsRow, len(stored))
	waiting := map[string]bool{}

	for _, a := range stored {
		before[a.Number] = a

		if a.State == stateOpen {
			waiting[waitKey(kind, a.GroupKey, r, int(a.Number))] = true
		}
	}

	reopened := map[string]bool{}

	for _, row := range rows {
		was, ok := before[int64(row.number)]
		if ok && was.State != stateOpen && !waiting[waitKey(kind, row.group, r, row.number)] {
			reopened[row.cardKey(kind, r)] = true
		}
	}

	if len(reopened) == 0 {
		return nil
	}

	return dropMergeCards(ctx, q, r, reopened)
}

// waitKey is what a merge waits for an alert of kind in group, number on r, by: a
// Dependabot alert's advisory, since a merge takes each advisory of its package's card on
// its own (rowFacts.took), and any other's card.
func waitKey(kind Kind, group string, r repo.Name, number int) string {
	if kind == KindDependabot {
		return string(kind) + "\x00" + group
	}

	return cardKey(kind, group, "", "", r, number)
}

// storedKeyCard is the key of the card of k, a stored alert's keys, on r: a Dependabot
// alert's package's, as the query reads it from its fields.
func storedKeyCard(k queries.ListAlertKeysRow, r repo.Name) string {
	return cardKey(Kind(k.Kind), k.GroupKey, k.Ecosystem, k.PackageName, r, int(k.Number))
}

// dropMergeCards has every merge recorded on r, through q, relate to none of the cards
// keyed in drop, forgetting one left relating to none.
func dropMergeCards(ctx context.Context, q *queries.Queries, r repo.Name, drop map[string]bool) error {
	merges, err := q.ListMerges(ctx)
	if err != nil {
		return fmt.Errorf("read the merges seen: %w", err)
	}

	for _, m := range merges {
		if repoOf(m.RepoOwner, m.RepoName).Key() != r.Key() {
			continue
		}

		keys, decodeErr := store.DecodeJSON[[]string](m.Cards)
		if decodeErr != nil {
			return fmt.Errorf("read the merge of %s#%d: %w", r, m.Number, decodeErr)
		}

		kept := slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return drop[k] })
		if err = keepMergeCards(ctx, q, m, len(keys), kept); err != nil {
			return err
		}
	}

	return nil
}

// keepMergeCards records, through q, that merge m, which related to had cards, relates to
// kept alone: unchanged when it lost none, forgotten when it relates to none.
func keepMergeCards(ctx context.Context, q *queries.Queries, m queries.SecurityMerge, had int, kept []string) error {
	switch {
	case len(kept) == had:
		return nil
	case len(kept) == 0:
		err := q.DeleteMerge(ctx, queries.DeleteMergeParams{RepoOwner: m.RepoOwner, RepoName: m.RepoName, Number: m.Number})
		if err != nil {
			return fmt.Errorf("forget the merge of %s/%s#%d: %w", m.RepoOwner, m.RepoName, m.Number, err)
		}

		return nil
	default:
		cards, err := store.EncodeJSON(kept)
		if err != nil {
			return err
		}

		err = q.SetMergeCards(ctx, queries.SetMergeCardsParams{
			Cards: cards, RepoOwner: m.RepoOwner, RepoName: m.RepoName, Number: m.Number,
		})
		if err != nil {
			return fmt.Errorf("record the merge of %s/%s#%d: %w", m.RepoOwner, m.RepoName, m.Number, err)
		}

		return nil
	}
}

// listedAgain is what row, an alert of kind on r a read listed open, changed, stored as was
// (when stored): opened, when it is new or was closed, found on a first read when first;
// its Dependabot pull request merged, when it newly merged; and that pull request opened,
// when the read stores it open newly or open again.
func listedAgain(r repo.Name, kind Kind, row alertRow, was queries.ListRepoAlertsRow, stored, first bool) tally {
	var out tally

	if !stored || was.State != stateOpen {
		out.opened = append(out.opened, changedAlert{repo: r, kind: kind, row: row, first: first})
	}

	if newlyOpen(row, was, stored) {
		out.pulls = append(out.pulls, PullRef{Repo: r, Number: row.pull.Number})
	}

	if merged, newly := newlyMerged(row, was, stored); newly {
		out.merged = append(out.merged, MergedPull{Repo: r, Number: row.pull.Number, At: merged})
	}

	return out
}

// newlyOpen reports whether row's Dependabot pull request is open, and wasn't stored open
// as the alert's when it was stored as was (stored): another pull request, or one open again.
// One stored open before, whatever run of the app stored it, is never newly open.
func newlyOpen(row alertRow, was queries.ListRepoAlertsRow, stored bool) bool {
	if row.pull == nil || row.pull.State != PullOpen || row.pull.Number <= 0 {
		return false
	}

	if !stored || was.DependabotPR == nil {
		return true
	}

	before, ok, err := storedPull(was.DependabotPR)

	return err != nil || !ok || before.Number != row.pull.Number || before.State != PullOpen
}

// newlyMerged reports when row's Dependabot pull request merged, when it merged since the
// alert was stored as was (stored), and none was merged then.
func newlyMerged(row alertRow, was queries.ListRepoAlertsRow, stored bool) (time.Time, bool) {
	if row.pull == nil || row.pull.State != PullMerged || row.pull.Number <= 0 {
		return time.Time{}, false
	}

	if stored && was.DependabotPR != nil {
		if before, err := store.DecodeJSON[Pull](*was.DependabotPR); err == nil && before.State == PullMerged &&
			before.Number == row.pull.Number {
			return time.Time{}, false
		}
	}

	at, _ := time.Parse(time.RFC3339, row.pull.MergedAt)

	return at, true
}

// closeUnlisted closes, at now, through q, each open alert of kind on r among unlisted, the
// stored alerts a complete read no longer lists, that owns says its list holds, and returns
// those it closed.
func closeUnlisted(
	ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, unlisted map[int64]queries.ListRepoAlertsRow,
	owns func(group string) bool, now time.Time,
) ([]changedAlert, error) {
	var closed []changedAlert

	for _, number := range slices.Sorted(maps.Keys(unlisted)) {
		a := unlisted[number]
		if a.State != stateOpen || !owns(a.GroupKey) {
			continue
		}

		n, err := q.CloseAlert(ctx, queries.CloseAlertParams{
			ClosedAt: &now, RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind), Number: number,
		})
		if err != nil {
			return nil, fmt.Errorf("close alert %d of %s: %w", number, r, err)
		}

		if n == 0 {
			continue
		}

		row, err := storedAlert(a)
		if err != nil {
			return nil, err
		}

		closed = append(closed, changedAlert{repo: r, kind: kind, row: row})
	}

	return closed, nil
}

// resolveFixes resolves, through q at now, each fix of kind on r not yet resolved whose
// card, one owns says the read's list holds, has an alert stored there and none left open,
// as a complete read of that list leaves it, and returns those whose alerts closed, among
// closed, the alerts that read closed. A fix whose alerts closed before is resolved too,
// with nothing to tell; one whose alert no read has stored yet, as a generic secret's
// before the generic secrets' read, waits for one.
func resolveFixes(
	ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, owns func(group string) bool,
	closed []changedAlert, now time.Time,
) ([]fixedAlerts, error) {
	fixes, err := q.ListUnresolvedFixes(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fixes launched: %w", err)
	}

	stored, err := q.ListRepoAlerts(ctx, queries.ListRepoAlertsParams{RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind)})
	if err != nil {
		return nil, fmt.Errorf("read the stored %s alerts of %s: %w", kind, r, err)
	}

	var out []fixedAlerts

	for _, f := range fixes {
		fix := decodeFix(f)
		if fix.kind != kind || fix.repo.Key() != r.Key() || !owns(fix.group) || !fixDone(fix, stored) {
			continue
		}

		if _, err = q.ResolveFix(ctx, queries.ResolveFixParams{ClosedAt: &now, ID: fix.id}); err != nil {
			return nil, fmt.Errorf("resolve the fix of %s on %s: %w", fix.group, r, err)
		}

		if its := closedFor(fix, closed); len(its) > 0 {
			out = append(out, fixedAlerts{fix: fix, alerts: its})
		}
	}

	return out, nil
}

// closedFor returns the alerts among closed that fix was for.
func closedFor(fix fixRow, closed []changedAlert) []changedAlert {
	var out []changedAlert

	for _, a := range closed {
		if fix.fixes(shownAlert{repo: a.repo, kind: a.kind, row: a.row}) {
			out = append(out, a)
		}
	}

	return out
}

// fixDone reports whether stored, its repository's alerts of its kind, hold an alert of
// fix's card, and none of them open.
func fixDone(fix fixRow, stored []queries.ListRepoAlertsRow) bool {
	var found bool

	for _, a := range stored {
		of := a.GroupKey == fix.group
		if fix.kind == KindSecretScanning {
			of = int(a.Number) == fix.alertNumber
		}

		if !of {
			continue
		}

		if a.State == stateOpen {
			return false
		}

		found = true
	}

	return found
}

// stateOpen is an open alert's state, as security_alerts stores it.
const stateOpen = "open"

// upsertAlert stores row, an alert of kind on r a read listed open at now, through q.
func upsertAlert(ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, row alertRow, now time.Time) error {
	f, err := store.EncodeJSON(row.fields)
	if err != nil {
		return err
	}

	var pull, depErr *string

	if row.pull != nil {
		encoded, encodeErr := store.EncodeJSON(row.pull)
		if encodeErr != nil {
			return encodeErr
		}

		pull = &encoded
	}

	if row.depError != nil {
		encoded, encodeErr := store.EncodeJSON(row.depError)
		if encodeErr != nil {
			return encodeErr
		}

		depErr = &encoded
	}

	err = q.UpsertAlert(ctx, queries.UpsertAlertParams{
		RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind), Number: int64(row.number), Severity: string(row.severity),
		GroupKey: row.group, Fields: f, DependabotPR: pull, DependabotError: depErr, HtmlURL: row.url,
		CreatedAt: row.createdAt, UpdatedAt: row.updatedAt, SeenAt: now,
	})
	if err != nil {
		return fmt.Errorf("store alert %d of %s: %w", row.number, r, err)
	}

	return nil
}

// repoOf is the repository owner/name, as stored.
func repoOf(owner, name string) repo.Name {
	return repo.Name{Owner: owner, Repo: name}
}

// touch records, through q, that a read GitHub answered 304 Not Modified found the open
// alerts of kind on r that owns says its list holds as its last answer listed them: each
// is seen again at now.
func touch(ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, owns func(group string) bool, now time.Time) error {
	stored, err := q.ListRepoAlerts(ctx, queries.ListRepoAlertsParams{RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind)})
	if err != nil {
		return fmt.Errorf("read the stored %s alerts of %s: %w", kind, r, err)
	}

	numbers := make([]int64, 0, len(stored))

	for _, a := range stored {
		if a.State == stateOpen && owns(a.GroupKey) {
			numbers = append(numbers, a.Number)
		}
	}

	if len(numbers) == 0 {
		return nil
	}

	err = q.TouchAlerts(ctx, queries.TouchAlertsParams{
		SeenAt: now, RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind), Numbers: numbers,
	})
	if err != nil {
		return fmt.Errorf("record the %s alerts of %s as seen: %w", kind, r, err)
	}

	return nil
}
