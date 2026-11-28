package secalerts

import (
	"context"
	"fmt"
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
	scopes     []string
	truncated  bool
	open       int
	cloned     bool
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

	caps, err := store.ConvertRows(rows, func(r queries.SecurityRepoCap) (capRow, error) {
		scopes, decodeErr := store.DecodeJSON[[]string](r.Scopes)
		if decodeErr != nil {
			return capRow{}, fmt.Errorf("read the scopes of %s/%s: %w", r.RepoOwner, r.RepoName, decodeErr)
		}

		return capRow{
			repo: repoOf(r.RepoOwner, r.RepoName), list: List(r.List), capability: Capability(r.Capability),
			checkedAt: r.CheckedAt, etag: r.Etag, read: Read(r.Read), readAt: r.ReadAt, problem: r.Problem,
			scopes: nonNil(scopes), truncated: r.Truncated, open: int(r.OpenCount), cloned: r.Cloned,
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

// setCap stores c, through q: a capability or a read never set is unknown, or unread.
func setCap(ctx context.Context, q *queries.Queries, c capRow) error {
	if c.capability == "" {
		c.capability = CapabilityUnknown
	}

	if c.read == "" {
		c.read = ReadUnread
	}

	scopes, err := store.EncodeJSON(nonNil(c.scopes))
	if err != nil {
		return err
	}

	err = q.SetCapRead(ctx, queries.SetCapReadParams{
		Capability: string(c.capability), CheckedAt: c.checkedAt, Etag: c.etag, Read: string(c.read), ReadAt: c.readAt,
		Problem: c.problem, Scopes: scopes, Truncated: c.truncated, OpenCount: int64(max(c.open, 0)),
		RepoOwner: c.repo.Owner, RepoName: c.repo.Repo, List: string(c.list),
	})
	if err != nil {
		return fmt.Errorf("record the read of %s's %s alerts: %w", c.repo, c.list, err)
	}

	return nil
}

// tally is what one sweep's reads changed: the alerts it found first, and those GitHub
// closed.
type tally struct {
	opened, closed int
}

// add adds other to t.
func (t *tally) add(other tally) {
	t.opened += other.opened
	t.closed += other.closed
}

// reconcile stores rows, the alerts of kind a read of r listed open, at now, through q:
// each one new, or open again, counts as opened. When the read was complete, every stored
// alert of kind on r it no longer lists, among those owns says the read's list holds, is
// closed: GitHub closed it.
func reconcile(
	ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, rows []alertRow, complete bool,
	owns func(group string) bool, now time.Time,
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
		if a, ok := was[int64(row.number)]; !ok || a.State != stateOpen {
			out.opened++
		}

		if err = upsertAlert(ctx, q, r, kind, row, now); err != nil {
			return tally{}, err
		}

		delete(was, int64(row.number))
	}

	if complete {
		out.closed, err = closeUnlisted(ctx, q, r, kind, was, owns, now)
	}

	return out, err
}

// closeUnlisted closes, at now, through q, each open alert of kind on r among unlisted, the
// stored alerts a complete read no longer lists, that owns says its list holds, and returns
// how many it closed.
func closeUnlisted(
	ctx context.Context, q *queries.Queries, r repo.Name, kind Kind, unlisted map[int64]queries.ListRepoAlertsRow,
	owns func(group string) bool, now time.Time,
) (int, error) {
	closed := 0

	for number, a := range unlisted {
		if a.State != stateOpen || !owns(a.GroupKey) {
			continue
		}

		n, err := q.CloseAlert(ctx, queries.CloseAlertParams{
			ClosedAt: &now, RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind), Number: number,
		})
		if err != nil {
			return 0, fmt.Errorf("close alert %d of %s: %w", number, r, err)
		}

		closed += int(n)
	}

	return closed, nil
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
