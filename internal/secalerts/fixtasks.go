package secalerts

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
)

// A fix is followed by its task branch (worktree-<task>) from the moment it is recorded until
// it is resolved, and is kept on after; a new fix never takes a task one was recorded under,
// so two fixes never share a branch, whether or not the first's branch is still in the clone
// (pass 2 of a batch the same day as pass 1, after pass 1's branch was deleted on merge).

// FixTasks returns the tasks every fix recorded on the repository name was launched under,
// resolved or not, A to Z: the names a fix's new worktree may not take. It asks GitHub
// nothing.
//
// It is a function, not a bound method, so the window never reaches it: the launcher reads
// it, from Go, before it names a fix's worktree.
func FixTasks(ctx context.Context, s *Service, name repo.Name) ([]string, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	branches, err := s.q.ListRepoFixBranches(ctx, queries.ListRepoFixBranchesParams{RepoOwner: name.Owner, RepoName: name.Repo})
	if err != nil {
		return nil, fmt.Errorf("read the fixes of %s: %w", name, err)
	}

	out := make([]string, 0, len(branches))
	for _, b := range branches {
		out = append(out, taskOf(b))
	}

	return out, nil
}

// ClaimedAlerts returns, for each of keys (an alert's, Alert.Key, or a row's the clones alone
// raise, Blast.Key) that a batch not resolved holds (claims unreleased, in force or done in
// its session, whatever its session is doing), that batch's task, by key; none for the
// others, which no batch holds. A fix of one alert checks it before it launches. It asks
// GitHub nothing.
//
// It is a function, not a bound method, so the window never reaches it.
func ClaimedAlerts(ctx context.Context, s *Service, keys []string) (map[string]string, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	out := map[string]string{}
	inForce := claimsOn{q: s.q, read: map[string][]queries.ListClaimsInForceOnRow{}}

	for _, key := range keys {
		held, r, ok := claimOfKey(key)
		if !ok {
			continue
		}

		rows, err := inForce.of(ctx, r)
		if err != nil {
			return nil, err
		}

		i := slices.IndexFunc(rows, func(row queries.ListClaimsInForceOnRow) bool {
			return held.same(batchClaim{kind: Kind(row.Kind), number: int(row.AlertNumber), advisory: row.Advisory})
		})
		if i >= 0 {
			out[key] = taskOf(rows[i].TaskBranch)
		}
	}

	return out, nil
}

// claimsOn reads the claims in force on each repository through q, once each.
type claimsOn struct {
	q    *queries.Queries
	read map[string][]queries.ListClaimsInForceOnRow
}

// of returns the claims in force on r, read once.
func (c claimsOn) of(ctx context.Context, r repo.Name) ([]queries.ListClaimsInForceOnRow, error) {
	if rows, ok := c.read[r.Key()]; ok {
		return rows, nil
	}

	rows, err := c.q.ListClaimsInForceOn(ctx, queries.ListClaimsInForceOnParams{RepoOwner: r.Owner, RepoName: r.Repo})
	if err != nil {
		return nil, fmt.Errorf("read the claims on %s: %w", r, err)
	}

	c.read[r.Key()] = rows

	return rows, nil
}

// claimOfKey reads key, an alert's or a row's the clones alone raise, as the claim a batch
// would make of it and its repository, false for one that is neither.
func claimOfKey(key string) (batchClaim, repo.Name, bool) {
	if r, ghsa, ok := parseBlastKey(key); ok {
		return batchClaim{kind: KindDependabot, advisory: ghsa}, r, true
	}

	kind, r, number, ok := parseAlertKey(key)

	return batchClaim{kind: kind, number: number}, r, ok
}

// taskOf is the task a fix's branch was made for: the branch without its worktree- prefix.
func taskOf(branch string) string {
	return strings.TrimPrefix(branch, item.WorktreeBranchPrefix)
}
