-- name: ListUnresolvedFixes :many
-- ListUnresolvedFixes returns the fixes whose alerts haven't closed, nor their pull request
-- closed unmerged: the sweep asks about their branches, and the rows read what each has come
-- to. By repository and branch.
SELECT id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at, pr_number,
    pr_state, merged_at, pr_closed_at, closed_at
FROM security_fixes
WHERE closed_at IS NULL
ORDER BY repo_owner, repo_name, task_branch;

-- name: ListFixesResolvedSince :many
-- ListFixesResolvedSince returns the fixes resolved at or after a time: a pull request from
-- one's branch still relates to the alert it fixed, just fixed.
SELECT id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at, pr_number,
    pr_state, merged_at, pr_closed_at, closed_at
FROM security_fixes
WHERE closed_at IS NOT NULL AND closed_at >= sqlc.arg(since)
ORDER BY repo_owner, repo_name, task_branch;

-- name: SetFixPull :exec
-- SetFixPull records the pull request a fix's branch has on GitHub, as the sweep read it,
-- and since when it has been closed unmerged.
UPDATE security_fixes
SET pr_number = sqlc.arg(pr_number), pr_state = sqlc.arg(pr_state), merged_at = sqlc.narg(merged_at),
    pr_closed_at = sqlc.narg(pr_closed_at)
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
-- A fix already recorded on the branch is kept as it is.
INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at)
VALUES (sqlc.arg(kind), sqlc.arg(group_key), sqlc.arg(repo_owner), sqlc.arg(repo_name), sqlc.arg(alert_number),
    sqlc.arg(task_branch), sqlc.arg(worktree), sqlc.arg(launched_at))
ON CONFLICT (repo_owner, repo_name, task_branch) DO NOTHING;
