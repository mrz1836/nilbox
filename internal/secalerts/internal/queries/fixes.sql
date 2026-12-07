-- name: ListUnresolvedFixes :many
-- ListUnresolvedFixes returns the fixes whose alerts haven't closed, nor their pull request
-- closed unmerged: the sweep asks about their branches, and the rows read what each has come
-- to. By repository and branch.
SELECT id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at, pr_number,
    pr_state, merged_at, pr_closed_at, closed_at, pr_checks, pr_review
FROM security_fixes
WHERE closed_at IS NULL
ORDER BY repo_owner, repo_name, task_branch;

-- name: ListFixesResolvedSince :many
-- ListFixesResolvedSince returns the fixes resolved at or after a time: a pull request from
-- one's branch still relates to the alert it fixed, just fixed.
SELECT id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at, pr_number,
    pr_state, merged_at, pr_closed_at, closed_at, pr_checks, pr_review
FROM security_fixes
WHERE closed_at IS NOT NULL AND closed_at >= sqlc.arg(since)
ORDER BY repo_owner, repo_name, task_branch;

-- name: SetFixPull :exec
-- SetFixPull records the pull request a fix's branch has on GitHub, as the sweep read it,
-- with its checks and its review, and since when it has been closed unmerged.
UPDATE security_fixes
SET pr_number = sqlc.arg(pr_number), pr_state = sqlc.arg(pr_state), merged_at = sqlc.narg(merged_at),
    pr_closed_at = sqlc.narg(pr_closed_at), pr_checks = sqlc.arg(pr_checks), pr_review = sqlc.arg(pr_review)
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND task_branch = sqlc.arg(task_branch);

-- name: ResolveFix :execrows
-- ResolveFix records that a fix is done with: its alerts closed, or its branch's newest pull
-- request stayed closed unmerged for a day. The sweep asks about its branch no more.
UPDATE security_fixes
SET closed_at = sqlc.arg(closed_at)
WHERE id = sqlc.arg(id) AND closed_at IS NULL;

-- name: AddFix :exec
-- AddFix records a fix launched for a card on a repository: its kind and group, a secret's
-- alert number (0 for any other kind), its task branch and worktree, and when it launched.
-- A fix already recorded on the branch is kept as it is while it is unresolved and of the
-- same card; one resolved, or of another card, is the branch's past, a task's name taken
-- again once its branch was gone, so the new fix replaces it, its pull request unknown.
INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at)
VALUES (sqlc.arg(kind), sqlc.arg(group_key), sqlc.arg(repo_owner), sqlc.arg(repo_name), sqlc.arg(alert_number),
    sqlc.arg(task_branch), sqlc.arg(worktree), sqlc.arg(launched_at))
ON CONFLICT (repo_owner, repo_name, task_branch) DO UPDATE SET
    kind = excluded.kind,
    group_key = excluded.group_key,
    alert_number = excluded.alert_number,
    worktree = excluded.worktree,
    launched_at = excluded.launched_at,
    pr_number = 0,
    pr_state = '',
    merged_at = NULL,
    pr_closed_at = NULL,
    pr_checks = '',
    pr_review = '',
    closed_at = NULL
WHERE security_fixes.closed_at IS NOT NULL OR security_fixes.kind <> excluded.kind
    OR security_fixes.group_key <> excluded.group_key OR security_fixes.alert_number <> excluded.alert_number;

-- name: ForgetCardFixClaims :exec
-- ForgetCardFixClaims forgets the claims of the fix of one card recorded on a branch: a
-- batch's past on it, which AddFix replaced. Such a fix claims nothing of its own: its card
-- says what it fixes.
DELETE FROM security_fix_claims
WHERE fix_id IN (
    SELECT f.id FROM security_fixes AS f
    WHERE f.repo_owner = sqlc.arg(repo_owner) AND f.repo_name = sqlc.arg(repo_name)
        AND f.task_branch = sqlc.arg(task_branch) AND f.kind <> 'batch'
);

-- name: AddBatchFix :many
-- AddBatchFix records a batch launched on a repository: a fix of many units in one session,
-- on its task branch, group_key batch:<task_branch>, with its worktree and when it launched.
-- It returns the fix's id when it recorded it now, new or replacing the branch's past, a fix
-- resolved, its pull request unknown; and none when the branch holds a fix not resolved,
-- which it never replaces (the batch's record checks that first: ListFixesOnBranch).
INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at)
VALUES ('batch', sqlc.arg(group_key), sqlc.arg(repo_owner), sqlc.arg(repo_name), 0, sqlc.arg(task_branch),
    sqlc.arg(worktree), sqlc.arg(launched_at))
ON CONFLICT (repo_owner, repo_name, task_branch) DO UPDATE SET
    kind = excluded.kind,
    group_key = excluded.group_key,
    alert_number = 0,
    worktree = excluded.worktree,
    launched_at = excluded.launched_at,
    pr_number = 0,
    pr_state = '',
    merged_at = NULL,
    pr_closed_at = NULL,
    pr_checks = '',
    pr_review = '',
    closed_at = NULL
WHERE security_fixes.closed_at IS NOT NULL
RETURNING id;

-- name: DeleteFixClaims :exec
-- DeleteFixClaims forgets every claim of the fix with fix_id: a batch recorded again on its
-- branch claims what its own launch took.
DELETE FROM security_fix_claims WHERE fix_id = sqlc.arg(fix_id);

-- name: AddFixClaim :exec
-- AddFixClaim records that the batch fix_id took on an alert, by its repository, kind, and
-- number (advisory ''), or an advisory the clones alone raise there, by its GHSA ID
-- (alert_number 0); the key of its fix unit there, and when it was claimed.
INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number, advisory, unit_key, claimed_at)
VALUES (sqlc.arg(fix_id), sqlc.arg(repo_owner), sqlc.arg(repo_name), sqlc.arg(kind), sqlc.arg(alert_number),
    sqlc.arg(advisory), sqlc.arg(unit_key), sqlc.arg(claimed_at));

-- name: ListUnresolvedClaims :many
-- ListUnresolvedClaims returns the claims of the fixes not resolved, released ones
-- included, by fix and in the order each fix's were recorded: its units', worst first.
SELECT id, fix_id, repo_owner, repo_name, kind, alert_number, advisory, unit_key, claimed_at, done_at, released_at,
    reason
FROM security_fix_claims
WHERE fix_id IN (SELECT id FROM security_fixes WHERE closed_at IS NULL)
ORDER BY fix_id, id;

-- name: ListClaimsResolvedSince :many
-- ListClaimsResolvedSince returns the claims of the fixes resolved at or after a time, as
-- ListFixesResolvedSince returns those fixes, by fix and in the order recorded.
SELECT id, fix_id, repo_owner, repo_name, kind, alert_number, advisory, unit_key, claimed_at, done_at, released_at,
    reason
FROM security_fix_claims
WHERE fix_id IN (SELECT id FROM security_fixes WHERE closed_at IS NOT NULL AND closed_at >= sqlc.arg(since))
ORDER BY fix_id, id;

-- name: ListClaimsInForceOn :many
-- ListClaimsInForceOn returns the claims a launch may not take on, on a repository: those
-- not released of the fixes not resolved, in force or done (a unit done in a batch's
-- session is that batch's until it is resolved or gives it back), each with its fix's task
-- branch, which names the batch that took it on. By kind and alert, in the order recorded.
SELECT c.fix_id, c.kind, c.alert_number, c.advisory, c.unit_key, f.task_branch
FROM security_fix_claims AS c
JOIN security_fixes AS f ON f.id = c.fix_id
WHERE c.repo_owner = sqlc.arg(repo_owner) AND c.repo_name = sqlc.arg(repo_name)
    AND c.released_at IS NULL AND f.closed_at IS NULL
ORDER BY c.id;

-- name: ListRepoFixBranches :many
-- ListRepoFixBranches returns the task branches of every fix recorded on a repository,
-- resolved or not, A to Z: names no new fix's worktree takes again.
SELECT task_branch
FROM security_fixes
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name)
ORDER BY task_branch;

-- name: ListFixesOnBranch :many
-- ListFixesOnBranch returns the fix recorded on a repository's task branch, if any: what a
-- batch's record checks before it writes its own there.
SELECT id, kind, worktree, launched_at, closed_at
FROM security_fixes
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND task_branch = sqlc.arg(task_branch);

-- name: TickFixUnit :execrows
-- TickFixUnit records that the session of the batch fix_id ticked its unit unit_key done:
-- each of its claims not done yet is done at done_at. One the batch gave back (released),
-- done or not, is taken on again, done, its release and reason forgotten, while no other fix
-- not resolved claims the same alert or advisory unreleased: the session went on after the
-- release and did it after all. A fix resolved since ticks nothing.
UPDATE security_fix_claims
SET done_at = sqlc.arg(done_at), released_at = NULL, reason = ''
WHERE security_fix_claims.fix_id = sqlc.arg(fix_id) AND security_fix_claims.unit_key = sqlc.arg(unit_key)
    AND (security_fix_claims.done_at IS NULL OR security_fix_claims.released_at IS NOT NULL)
    AND security_fix_claims.fix_id IN (SELECT f.id FROM security_fixes AS f WHERE f.closed_at IS NULL)
    AND (security_fix_claims.released_at IS NULL OR NOT EXISTS (
        SELECT 1 FROM security_fix_claims AS o
        JOIN security_fixes AS g ON g.id = o.fix_id
        WHERE o.fix_id <> security_fix_claims.fix_id AND g.closed_at IS NULL AND o.released_at IS NULL
            AND o.repo_owner = security_fix_claims.repo_owner AND o.repo_name = security_fix_claims.repo_name
            AND o.kind = security_fix_claims.kind AND o.alert_number = security_fix_claims.alert_number
            AND o.advisory = security_fix_claims.advisory
    ));

-- name: UntickFixUnit :execrows
-- UntickFixUnit records that the session of the batch fix_id shows its unit unit_key
-- unticked after all, as its latest list does: each of its claims done and not released is
-- in force again. A fix resolved since unticks nothing.
UPDATE security_fix_claims
SET done_at = NULL
WHERE fix_id = sqlc.arg(fix_id) AND unit_key = sqlc.arg(unit_key) AND done_at IS NOT NULL AND released_at IS NULL
    AND fix_id IN (SELECT id FROM security_fixes WHERE closed_at IS NULL);

-- name: NoteFixUnitReason :execrows
-- NoteFixUnitReason records why the session of the batch fix_id leaves its unit unit_key
-- undone, as the agent wrote it on the unit's line, on each of its claims neither done nor
-- released: the reason its release keeps (ReleaseFixClaims). One the same already holds is
-- left as it is.
UPDATE security_fix_claims
SET reason = sqlc.arg(reason)
WHERE fix_id = sqlc.arg(fix_id) AND unit_key = sqlc.arg(unit_key) AND done_at IS NULL AND released_at IS NULL
    AND reason <> sqlc.arg(reason);

-- name: ReleaseFixClaims :execrows
-- ReleaseFixClaims gives back, at released_at, every claim of the batch fix_id neither done
-- nor released, its reason as last noted, else fallback: once every session of the batch
-- ended and its last words showed no checklist, or once its session is no longer found.
-- What it left undone is to do again, and no longer claimed. A fix resolved since releases
-- nothing.
UPDATE security_fix_claims
SET released_at = sqlc.arg(released_at),
    reason = CASE WHEN reason <> '' THEN reason ELSE sqlc.arg(fallback) END
WHERE fix_id = sqlc.arg(fix_id) AND done_at IS NULL AND released_at IS NULL
    AND fix_id IN (SELECT id FROM security_fixes WHERE closed_at IS NULL);

-- name: ReleaseFixUnitClaims :execrows
-- ReleaseFixUnitClaims gives back, at released_at, each claim of the unit unit_key of the
-- batch fix_id neither done nor released, its reason as last noted, else fallback: once the
-- last list of the batch's ended sessions was read, which leaves the unit unticked or has no
-- line of it. A fix resolved since releases nothing.
UPDATE security_fix_claims
SET released_at = sqlc.arg(released_at),
    reason = CASE WHEN reason <> '' THEN reason ELSE sqlc.arg(fallback) END
WHERE fix_id = sqlc.arg(fix_id) AND unit_key = sqlc.arg(unit_key) AND done_at IS NULL AND released_at IS NULL
    AND fix_id IN (SELECT id FROM security_fixes WHERE closed_at IS NULL);

-- name: ReleaseDoneFixClaims :execrows
-- ReleaseDoneFixClaims gives back, at released_at, every claim of the batch fix_id done and
-- not released, its reason as last noted, else fallback: once no session of the batch is
-- open and it never opened a pull request, what it did is nowhere to merge, so its units are
-- to do again. A fix resolved since releases nothing.
UPDATE security_fix_claims
SET released_at = sqlc.arg(released_at),
    reason = CASE WHEN reason <> '' THEN reason ELSE sqlc.arg(fallback) END
WHERE fix_id = sqlc.arg(fix_id) AND done_at IS NOT NULL AND released_at IS NULL
    AND fix_id IN (SELECT id FROM security_fixes WHERE closed_at IS NULL);

-- name: ListLastMergedBatches :many
-- ListLastMergedBatches returns, on each repository, the newest batch recorded whose pull
-- request merged, as the sweep read it, resolved or not, by when it launched: the pass the
-- repository's next pass follows, once no batch there is still under way. By repository.
SELECT id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at, pr_number,
    pr_state, merged_at, pr_closed_at, closed_at, pr_checks, pr_review
FROM security_fixes
WHERE kind = 'batch' AND pr_state = 'merged' AND NOT EXISTS (
    SELECT 1 FROM security_fixes AS newer
    WHERE newer.kind = 'batch' AND newer.pr_state = 'merged' AND newer.repo_owner = security_fixes.repo_owner
        AND newer.repo_name = security_fixes.repo_name
        AND (newer.launched_at > security_fixes.launched_at
            OR (newer.launched_at = security_fixes.launched_at AND newer.id > security_fixes.id))
)
ORDER BY repo_owner, repo_name;
