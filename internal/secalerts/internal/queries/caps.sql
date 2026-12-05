-- name: ListCaps :many
-- ListCaps returns what the sweep knows of every repository it reads, one row for each
-- list, by repository and list.
SELECT repo_owner, repo_name, list, capability, checked_at, etag, read, read_at, first_listed_at, problem, scopes,
    truncated, open_count, cloned, viewer_permission, default_oid, archived
FROM security_repo_caps
ORDER BY repo_owner, repo_name, list;

-- name: ListViewCaps :many
-- ListViewCaps returns what the Security tab's view reads of every repository's lists: how
-- each read went and what it learned of the list there, whether the repository is cloned,
-- and, on its Dependabot row, the viewer's access, its default branch's newest commit, and
-- whether it is archived; never when a list was read, which every sweep moves.
SELECT repo_owner, repo_name, list, capability, read, problem, truncated, cloned, viewer_permission, default_oid,
    archived
FROM security_repo_caps
ORDER BY repo_owner, repo_name, list;

-- name: EnsureCap :exec
-- EnsureCap gives a repository the sweep reads its row for a list, unread, or keeps the one
-- it has, and records whether it is cloned.
INSERT INTO security_repo_caps (repo_owner, repo_name, list, cloned)
VALUES (sqlc.arg(repo_owner), sqlc.arg(repo_name), sqlc.arg(list), sqlc.arg(cloned))
ON CONFLICT (repo_owner, repo_name, list) DO UPDATE SET
    cloned = excluded.cloned;

-- name: DeleteRepoCaps :exec
-- DeleteRepoCaps forgets what the sweep knows of a repository that left the set it reads.
DELETE FROM security_repo_caps
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name);

-- name: SetCapRead :exec
-- SetCapRead records how a read of one of a repository's lists went, and what it learned
-- of the list there, and, on its Dependabot row, of the repository itself: the viewer's
-- access, its default branch's newest commit, and whether it is archived.
UPDATE security_repo_caps
SET capability = sqlc.arg(capability),
    checked_at = sqlc.narg(checked_at),
    etag = sqlc.arg(etag),
    read = sqlc.arg(read),
    read_at = sqlc.arg(read_at),
    first_listed_at = sqlc.narg(first_listed_at),
    problem = sqlc.arg(problem),
    scopes = sqlc.arg(scopes),
    truncated = sqlc.arg(truncated),
    open_count = sqlc.arg(open_count),
    viewer_permission = sqlc.arg(viewer_permission),
    default_oid = sqlc.arg(default_oid),
    archived = sqlc.arg(archived)
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND list = sqlc.arg(list);

-- name: ForgetFirstListed :exec
-- ForgetFirstListed forgets that a list was ever listed, on every repository: the generic
-- secrets' while their switch is off, so the read that follows it turned on again is a first
-- read, whose finds are summed up.
UPDATE security_repo_caps
SET first_listed_at = NULL
WHERE list = sqlc.arg(list) AND first_listed_at IS NOT NULL;
