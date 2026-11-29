-- name: ListAdvisories :many
-- ListAdvisories returns every advisory's ranges read, by GHSA ID.
SELECT ghsa, found, ranges, truncated, read_at
FROM security_advisories
ORDER BY ghsa;

-- name: SetAdvisory :exec
-- SetAdvisory keeps what a read of one advisory found: whether GitHub knows it, its ranges
-- (a JSON array), whether there are more, and when it was read.
INSERT INTO security_advisories (ghsa, found, ranges, truncated, read_at)
VALUES (sqlc.arg(ghsa), sqlc.arg(found), sqlc.arg(ranges), sqlc.arg(truncated), sqlc.arg(read_at))
ON CONFLICT (ghsa) DO UPDATE SET
    found = excluded.found,
    ranges = excluded.ranges,
    truncated = excluded.truncated,
    read_at = excluded.read_at;

-- name: PruneAdvisories :execrows
-- PruneAdvisories forgets the advisories no stored Dependabot alert names.
DELETE FROM security_advisories
WHERE NOT EXISTS (
    SELECT 1 FROM security_alerts
    WHERE security_alerts.kind = 'dependabot' AND security_alerts.group_key = security_advisories.ghsa
);
