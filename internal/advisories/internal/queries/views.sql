-- name: GetView :one
-- GetView returns the advisory of the private fork named fork, lower-cased, or sql.ErrNoRows
-- when the app knows none.
SELECT fork, name, view, state, merged_at, fetched_at, used_at
FROM advisory_views
WHERE fork = ?;

-- name: UpsertView :exec
-- UpsertView stores what a read of an advisory found, replacing what was kept. A fix that
-- merged stays merged when the read doesn't say when.
INSERT INTO advisory_views (fork, name, view, state, merged_at, fetched_at, used_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (fork) DO UPDATE SET
    name = excluded.name,
    view = excluded.view,
    state = excluded.state,
    merged_at = COALESCE(excluded.merged_at, advisory_views.merged_at),
    fetched_at = excluded.fetched_at,
    used_at = excluded.used_at;

-- name: MarkMerged :exec
-- MarkMerged records that the fix on the private fork merged, and has the next read ask
-- GitHub. An earlier time stands.
INSERT INTO advisory_views (fork, name, merged_at, used_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (fork) DO UPDATE SET
    merged_at = COALESCE(advisory_views.merged_at, excluded.merged_at),
    fetched_at = NULL,
    used_at = excluded.used_at;

-- name: ListUnfinished :many
-- ListUnfinished returns the advisories whose fix merged and that aren't over, the latest
-- merge first.
SELECT fork, name, view, state, merged_at, fetched_at, used_at
FROM advisory_views
WHERE merged_at IS NOT NULL AND state NOT IN ('published', 'closed', 'withdrawn')
ORDER BY merged_at DESC, fork;

-- name: PruneViews :execrows
-- PruneViews drops the advisories nothing used since before that are over, or whose fix never
-- merged. One that still needs finishing is kept.
DELETE FROM advisory_views
WHERE used_at < ? AND (merged_at IS NULL OR state IN ('published', 'closed', 'withdrawn'));
