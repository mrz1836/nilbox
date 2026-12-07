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
// row the clones alone raise there, so each of those rows follows the batch's session and
// pull request, and no other launch takes them on while it does.

// batchClaim is one claim a batch's record makes: an alert's kind and number on the
// batch's repository, or a row's the clones alone raise there, by its advisory (number 0);
// and the key of its unit.
type batchClaim struct {
	kind     Kind
	number   int
	advisory string
	unitKey  string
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
		return batchClaim{kind: KindDependabot, advisory: ghsa, unitKey: unit}, r, ghsa, nil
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
// launch recorded again, as when a record is tried again, keeps it as it was; a fix not
// resolved on the branch, and anything another batch claims in force, refuse it in words,
// checked in the record's own transaction, so of two launches that both planned the same
// units, one records them (addBatch).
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

// addBatch records, through q, inside the transaction of q (IMMEDIATE, so no other launch
// records between its reads and its writes), the batch b, launched as f, with its claims,
// claimed at. This very launch recorded already is kept as it is. A fix not resolved on the
// branch is never replaced (ErrBranchTaken), nor is anything claimed in force by another
// fix claimed again (ErrClaimed): each refused in words, recording nothing. A fix resolved on
// the branch is its past, which the batch replaces, claims and all.
func addBatch(ctx context.Context, q *queries.Queries, b batchRecord, f LaunchedFix, at time.Time) error {
	recorded, err := branchFree(ctx, q, b, f, at)
	if err != nil || recorded {
		return err
	}

	if err = claimsFree(ctx, q, b); err != nil {
		return err
	}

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
		err = q.AddFixClaim(ctx, queries.AddFixClaimParams{
			FixID: ids[0], RepoOwner: b.repo.Owner, RepoName: b.repo.Repo, Kind: string(c.kind),
			AlertNumber: int64(c.number), Advisory: c.advisory, UnitKey: c.unitKey, ClaimedAt: at,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// branchFree checks, through q, f's task branch for the batch b, launched at: true when it
// holds this very launch already (a record tried again), and ErrBranchTaken in words when it
// holds any other fix not resolved; free when it holds none, or a resolved one.
func branchFree(ctx context.Context, q *queries.Queries, b batchRecord, f LaunchedFix, at time.Time) (bool, error) {
	held, err := q.ListFixesOnBranch(ctx, queries.ListFixesOnBranchParams{
		RepoOwner: b.repo.Owner, RepoName: b.repo.Repo, TaskBranch: f.Branch,
	})
	if err != nil {
		return false, err
	}

	for _, h := range held {
		switch {
		case h.ClosedAt != nil:
		case h.Kind == fixKindBatch && h.Worktree == f.Worktree && h.LaunchedAt.Equal(at):
			return true, nil
		default:
			return false, uierr.New(fmt.Sprintf("Another fix still followed holds the branch %s, so this batch isn't "+
				"recorded.", f.Branch), fmt.Errorf("%w: %s on %s", ErrBranchTaken, f.Branch, b.repo))
		}
	}

	return false, nil
}

// claimsFree refuses, through q, in words naming the other batch (ErrClaimed), b when one of
// its claims is held already on b's repository (ListClaimsInForceOn): another batch, not
// resolved, took the same alert or the same row of the clones on and hasn't released it, in
// force or done in its session, as one whose session took it back since the plan.
func claimsFree(ctx context.Context, q *queries.Queries, b batchRecord) error {
	rows, err := q.ListClaimsInForceOn(ctx, queries.ListClaimsInForceOnParams{RepoOwner: b.repo.Owner, RepoName: b.repo.Repo})
	if err != nil {
		return err
	}

	for _, r := range rows {
		held := batchClaim{kind: Kind(r.Kind), number: int(r.AlertNumber), advisory: r.Advisory}
		if slices.ContainsFunc(b.claims, held.same) {
			return claimedError(r.TaskBranch, b.repo)
		}
	}

	return nil
}

// same reports whether c and other claim the same thing: one alert, or one advisory's row
// of the clones, whatever unit each names it in.
func (c batchClaim) same(other batchClaim) bool {
	return c.kind == other.kind && c.number == other.number && c.advisory == other.advisory
}

// claimedError is the error, in words naming the batch on branch, for a batch on r that
// would take on what that one claims in force.
func claimedError(branch string, r repo.Name) error {
	return uierr.New(fmt.Sprintf("The batch %s already took on some of these fixes, so this one isn't recorded.",
		taskOf(branch)), fmt.Errorf("%w: by %s on %s", ErrClaimed, branch, r))
}
