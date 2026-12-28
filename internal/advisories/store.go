package advisories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/advisories/internal/queries"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/store"
)

// unusedFor is how long an advisory nobody looked at is kept, unless it still needs
// finishing.
const unusedFor = 90 * 24 * time.Hour

// view is what a read of an advisory found, as advisory_views keeps it. Times are RFC 3339.
type view struct {
	// Known, and Problem, are as Advisory's.
	Known   bool   `json:"known"`
	Problem string `json:"problem"`

	CVE         string    `json:"cve"`
	Summary     string    `json:"summary"`
	Description string    `json:"description"`
	Severity    string    `json:"severity"`
	State       State     `json:"state"`
	UpdatedAt   string    `json:"updatedAt"`
	Packages    []Package `json:"packages"`
	Comments    []Comment `json:"comments"`
	Pulls       []Pull    `json:"pulls"`
	Release     Release   `json:"release"`

	// The ETags of the last answers, for the next read to ask what changed.
	AdvisoryTag string `json:"advisoryTag"`
	CommentsTag string `json:"commentsTag"`
	PullsTag    string `json:"pullsTag"`
}

// kept is one advisory's row: what the last read found, when the fix merged, and when it was
// read, each zero for never.
type kept struct {
	fork      repo.Name
	view      view
	mergedAt  time.Time
	fetchedAt time.Time
}

// viewStore reads and writes advisory_views.
type viewStore struct {
	db *sql.DB
	q  *queries.Queries
}

func newViewStore(db *sql.DB) *viewStore {
	return &viewStore{db: db, q: queries.New(db)}
}

// load returns what is kept of the advisory of fork; one never read is the zero view.
func (s *viewStore) load(ctx context.Context, fork repo.Name) (kept, error) {
	row, err := s.q.GetView(ctx, fork.Key())
	if errors.Is(err, sql.ErrNoRows) {
		return kept{fork: fork}, nil
	}

	if err != nil {
		return kept{}, fmt.Errorf("read the kept advisory: %w", err)
	}

	return keptOf(row)
}

// keptOf converts a row.
func keptOf(row queries.AdvisoryView) (kept, error) {
	fork, err := repo.Parse(row.Name)
	if err != nil {
		return kept{}, fmt.Errorf("read the kept advisory: %w", err)
	}

	v, err := store.DecodeJSON[view](row.View)
	if err != nil {
		return kept{}, fmt.Errorf("read the kept advisory of %s: %w", fork, err)
	}

	return kept{
		fork: fork, view: v, mergedAt: store.Deref(row.MergedAt).UTC(), fetchedAt: store.Deref(row.FetchedAt).UTC(),
	}, nil
}

// save keeps k, used now, and drops what nobody looked at for unusedFor.
func (s *viewStore) save(ctx context.Context, k kept, now time.Time) error {
	encoded, err := store.EncodeJSON(k.view)
	if err != nil {
		return fmt.Errorf("encode the advisory: %w", err)
	}

	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if err := q.UpsertView(ctx, queries.UpsertViewParams{
			Fork: k.fork.Key(), Name: k.fork.String(), View: encoded, State: string(k.view.State),
			MergedAt: timeOrNil(k.mergedAt), FetchedAt: timeOrNil(k.fetchedAt), UsedAt: now,
		}); err != nil {
			return fmt.Errorf("keep the advisory: %w", err)
		}

		if _, err := q.PruneViews(ctx, now.Add(-unusedFor)); err != nil {
			return fmt.Errorf("prune the kept advisories: %w", err)
		}

		return nil
	})
}

// merged records that the fix on fork merged at at.
func (s *viewStore) merged(ctx context.Context, fork repo.Name, at, now time.Time) error {
	if err := s.q.MarkMerged(ctx, queries.MarkMergedParams{
		Fork: fork.Key(), Name: fork.String(), MergedAt: &at, UsedAt: now,
	}); err != nil {
		return fmt.Errorf("keep that the fix on %s merged: %w", fork, err)
	}

	return nil
}

// unfinished lists the advisories whose fix merged and that aren't over, the latest merge
// first.
func (s *viewStore) unfinished(ctx context.Context) ([]kept, error) {
	rows, err := s.q.ListUnfinished(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the unfinished advisories: %w", err)
	}

	return store.ConvertRows(rows, keptOf)
}

// timeOrNil is t for a column that holds NULL for no time.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return &t
}
