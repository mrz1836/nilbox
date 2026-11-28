-- name: ListMerges :many
-- ListMerges returns every related pull request the app saw merge, by repository and number.
SELECT repo_owner, repo_name, number, merged_at, seen_at, pull, cards
FROM security_merges
ORDER BY repo_owner, repo_name, number;

-- name: AddMerge :execrows
-- AddMerge records a related pull request the app saw merge, or keeps the one recorded
-- already: it changes no row then, which tells the caller the merge isn't new.
INSERT INTO security_merges (repo_owner, repo_name, number, merged_at, seen_at, pull, cards)
VALUES (sqlc.arg(repo_owner), sqlc.arg(repo_name), sqlc.arg(number), sqlc.narg(merged_at), sqlc.arg(seen_at),
    sqlc.arg(pull), sqlc.arg(cards))
ON CONFLICT (repo_owner, repo_name, number) DO NOTHING;

-- name: DeleteMerge :exec
-- DeleteMerge forgets a merge no card it relates to has an alert open for any more.
DELETE FROM security_merges
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND number = sqlc.arg(number);
