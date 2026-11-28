-- name: ListUnresolvedFixes :many
-- ListUnresolvedFixes returns the fixes whose alert hasn't closed, whose branches the sweep
-- asks about, by repository and branch.
SELECT repo_owner, repo_name, task_branch
FROM security_fixes
WHERE closed_at IS NULL
ORDER BY repo_owner, repo_name, task_branch;

-- name: SetFixPull :exec
-- SetFixPull records the pull request a fix's branch has on GitHub, as the sweep read it.
UPDATE security_fixes
SET pr_number = sqlc.arg(pr_number), pr_state = sqlc.arg(pr_state), merged_at = sqlc.narg(merged_at)
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND task_branch = sqlc.arg(task_branch);
