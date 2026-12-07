package secalerts

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A batch's launch records it, as a fix of one alert is recorded: one row of
// security_fixes on its task branch, and a claim for each alert its units clear and each
// unit of rows the clones alone raise, so each of those rows follows the batch's session
// and pull request, and no other batch takes them on while it does.

// batchClaim is one claim a batch's record makes: the alert's kind and number on the
// batch's repository (0 for a unit of rows the clones alone raise, claimed once), and the
// key of its unit.
type batchClaim struct {
	kind    Kind
	number  int
	unitKey string
}

// batchRecord is a batch's record read (batchOf): its repository, the claims it makes, in
// the order of its units and their alerts, each once, and the advisories of the rows the
// clones alone raise it names, each once.
type batchRecord struct {
	repo       repo.Name
	claims     []batchClaim
	advisories []string
}

// batchOf reads f, a batch's record, or returns ErrBadFix in words for one that names no
// unit, or an alert beside its units, and for what a unit can't name (batchRecord.add).
func batchOf(f LaunchedFix) (batchRecord, error) {
	if len(f.Units) == 0 || f.Alert != "" {
		return batchRecord{}, fmt.Errorf("%w: a batch names its units, and no alert apart", ErrBadFix)
	}

	var b batchRecord

	for _, u := range f.Units {
		if err := b.add(u); err != nil {
			return batchRecord{}, err
		}
	}

	return b, nil
}

// add adds u, one unit of the batch, refusing (ErrBadFix) a unit with no key or nothing to
// clear, and each of its keys addAlert refuses.
func (b *batchRecord) add(u LaunchedUnit) error {
	if u.Key == "" || len(u.Alerts) == 0 {
		return fmt.Errorf("%w: a unit with no key or nothing to clear", ErrBadFix)
	}

	for _, key := range u.Alerts {
		if err := b.addAlert(key, u.Key); err != nil {
			return err
		}
	}

	return nil
}

// addAlert adds the claim of key, in the unit keyed unit, refusing (ErrBadFix) a key that
// is no alert's nor row's, a leaked secret, which is never batched, and an alert of another
// repository than the batch's.
func (b *batchRecord) addAlert(key, unit string) error {
	claim, on, ghsa, err := claimOf(key, unit)

	switch {
	case err != nil:
		return err
	case b.repo.Owner == "":
		b.repo = on
	case on.Key() != b.repo.Key():
		return fmt.Errorf("%w: a batch is one repository's, not %s's and %s's", ErrBadFix, b.repo, on)
	}

	if ghsa != "" && !slices.Contains(b.advisories, ghsa) {
		b.advisories = append(b.advisories, ghsa)
	}

	if !slices.Contains(b.claims, claim) {
		b.claims = append(b.claims, claim)
	}

	return nil
}

// claimOf reads key, an alert's (Alert.Key) or a row's the clones alone raise (Blast.Key)
// in the unit keyed unit, as the claim a batch makes of it, its repository, and the row's
// advisory, "" for an alert's.
func claimOf(key, unit string) (batchClaim, repo.Name, string, error) {
	if r, ghsa, ok := parseBlastKey(key); ok {
		return batchClaim{kind: KindDependabot, unitKey: unit}, r, ghsa, nil
	}

	kind, r, number, ok := parseAlertKey(key)

	switch {
	case !ok:
		return batchClaim{}, repo.Name{}, "", fmt.Errorf("%w: the alert %q", ErrBadFix, key)
	case kind == KindSecretScanning:
		return batchClaim{}, repo.Name{}, "", fmt.Errorf("%w: a leaked secret, %s, is never batched", ErrBadFix, key)
	default:
		return batchClaim{kind: kind, number: number, unitKey: unit}, r, "", nil
	}
}

// recordBatch records f, a batch launched on one repository (batchOf): its fix, kind
// 'batch', on its task branch, and its claims, in one transaction, then tells the window
// the tab changed. Each alert it claims must be stored on the repository, open or not, and
// each advisory of the rows the clones alone raise stored on some repository, as RecordFix
// reads a fix's alert; a batch while a source stands in is refused, as a fix is. The same
// launch recorded again, as when a record is tried again, keeps it as it was; any other
// batch on the branch is its past, which the new one replaces, claims and all.
func recordBatch(ctx context.Context, s *Service, f LaunchedFix) error {
	b, err := batchOf(f)

	switch {
	case err != nil:
		return err
	case f.Branch == "":
		return fmt.Errorf("%w: no task branch", ErrBadFix)
	case !filepath.IsAbs(f.Worktree):
		return fmt.Errorf("%w: the worktree %q isn't an absolute folder", ErrBadFix, f.Worktree)
	}

	s.swap.RLock()
	defer s.swap.RUnlock()

	if s.sample {
		return uierr.New("Fix is off on sample alerts: their repositories are samples, not yours.", ErrSampleRepository)
	}

	if err = s.claimsStored(ctx, b); err != nil {
		return err
	}

	if err = s.advisoriesStored(ctx, b); err != nil {
		return err
	}

	at := f.At.UTC().Truncate(time.Microsecond)

	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return addBatch(ctx, s.q.WithTx(tx), b, f, at)
	})
	if err != nil {
		return fmt.Errorf("record the batch on %s: %w", b.repo, err)
	}

	s.tell(ctx, tally{})

	return nil
}

// claimsStored checks that each alert b claims is stored on its repository, open or not:
// ErrUnknownAlert otherwise. The caller holds s.swap to read.
func (s *Service) claimsStored(ctx context.Context, b batchRecord) error {
	kinds := &storedKinds{q: s.q, r: b.repo, read: map[Kind][]queries.ListRepoAlertsRow{}}

	for _, c := range b.claims {
		if c.number == 0 {
			continue
		}

		stored, err := kinds.of(ctx, c.kind)
		if err != nil {
			return err
		}

		if !slices.ContainsFunc(stored, func(a queries.ListRepoAlertsRow) bool { return int(a.Number) == c.number }) {
			return fmt.Errorf("%w: %s", ErrUnknownAlert, alertKey(c.kind, b.repo, c.number))
		}
	}

	return nil
}

// advisoriesStored checks that each advisory of the rows the clones alone raise b names is
// an alert's stored on some repository, as RecordFix reads such a row's fix:
// ErrUnknownAlert otherwise. The caller holds s.swap to read.
func (s *Service) advisoriesStored(ctx context.Context, b batchRecord) error {
	if len(b.advisories) == 0 {
		return nil
	}

	keys, err := s.q.ListAlertKeys(ctx)
	if err != nil {
		return fmt.Errorf("read the alerts' keys: %w", err)
	}

	stored := func(ghsa string) bool {
		return slices.ContainsFunc(keys, func(k queries.ListAlertKeysRow) bool {
			return Kind(k.Kind) == KindDependabot && k.GroupKey == ghsa
		})
	}

	for _, ghsa := range b.advisories {
		if !stored(ghsa) {
			return fmt.Errorf("%w: %s", ErrUnknownAlert, blastKey(b.repo, ghsa))
		}
	}

	return nil
}

// addBatch records, through q, the batch b, launched as f, with its claims, claimed at: its
// fix, then, unless the branch holds this very launch already, its claims in place of any
// its branch held.
func addBatch(ctx context.Context, q *queries.Queries, b batchRecord, f LaunchedFix, at time.Time) error {
	ids, err := q.AddBatchFix(ctx, queries.AddBatchFixParams{
		GroupKey: batchGroupPrefix + f.Branch, RepoOwner: b.repo.Owner, RepoName: b.repo.Repo, TaskBranch: f.Branch,
		Worktree: f.Worktree, LaunchedAt: at,
	})
	if err != nil || len(ids) == 0 {
		return err
	}

	if err = q.DeleteFixClaims(ctx, ids[0]); err != nil {
		return err
	}

	for _, c := range b.claims {
		var number *int64
		if c.number > 0 {
			number = new(int64(c.number))
		}

		err = q.AddFixClaim(ctx, queries.AddFixClaimParams{
			FixID: ids[0], RepoOwner: b.repo.Owner, RepoName: b.repo.Repo, Kind: string(c.kind), AlertNumber: number,
			UnitKey: c.unitKey, ClaimedAt: at,
		})
		if err != nil {
			return err
		}
	}

	return nil
}
