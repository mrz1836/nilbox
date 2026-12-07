-- name: ListRepoAlerts :many
-- ListRepoAlerts returns the stored alerts of one kind on one repository, open and closed,
-- by number: what a read of them is reconciled with, and what an alert it closes or finds
-- open again said of itself.
SELECT number, state, severity, group_key, fields, dependabot_pr, html_url
FROM security_alerts
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND kind = sqlc.arg(kind)
ORDER BY number;

-- name: UpsertAlert :exec
-- UpsertAlert stores an alert a read listed open: a new one first seen now, and one already
-- stored with what the read says of it now, open again if it was closed, keeping when it was
-- first seen.
INSERT INTO security_alerts (
    repo_owner, repo_name, kind, number, state, severity, group_key, fields, dependabot_pr, dependabot_error,
    html_url, created_at, updated_at, first_seen_at, last_seen_at, closed_at
) VALUES (
    sqlc.arg(repo_owner), sqlc.arg(repo_name), sqlc.arg(kind), sqlc.arg(number), 'open', sqlc.arg(severity),
    sqlc.arg(group_key), sqlc.arg(fields), sqlc.narg(dependabot_pr), sqlc.narg(dependabot_error), sqlc.arg(html_url),
    sqlc.narg(created_at), sqlc.narg(updated_at), sqlc.arg(seen_at), sqlc.arg(seen_at), NULL
)
ON CONFLICT (repo_owner, repo_name, kind, number) DO UPDATE SET
    state = 'open',
    severity = excluded.severity,
    group_key = excluded.group_key,
    fields = excluded.fields,
    dependabot_pr = excluded.dependabot_pr,
    dependabot_error = excluded.dependabot_error,
    html_url = excluded.html_url,
    created_at = excluded.created_at,
    updated_at = excluded.updated_at,
    last_seen_at = excluded.last_seen_at,
    closed_at = NULL;

-- name: CloseAlert :execrows
-- CloseAlert records that a complete read no longer lists an open alert: GitHub closed it.
UPDATE security_alerts
SET state = 'closed', closed_at = sqlc.arg(closed_at)
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND kind = sqlc.arg(kind)
    AND number = sqlc.arg(number) AND state = 'open';

-- name: ListShownAlerts :many
-- ListShownAlerts returns every open alert of the repositories the sweep reads, those with
-- rows in security_repo_caps, but when each was last seen, which every sweep moves and the
-- tab never shows.
SELECT a.repo_owner, a.repo_name, a.kind, a.number, a.severity, a.group_key, a.fields, a.dependabot_pr,
    a.dependabot_error, a.html_url, a.created_at, a.updated_at, a.first_seen_at
FROM security_alerts a
WHERE a.state = 'open' AND EXISTS (
    SELECT 1 FROM security_repo_caps c WHERE c.repo_owner = a.repo_owner AND c.repo_name = a.repo_name
)
ORDER BY a.kind, a.group_key, a.repo_owner, a.repo_name, a.number;

-- name: ListClosedAlertsSince :many
-- ListClosedAlertsSince returns the alerts GitHub closed at or after a time on the
-- repositories the sweep reads, as ListShownAlerts returns the open ones: a pull request
-- still relates to an alert just fixed.
SELECT a.repo_owner, a.repo_name, a.kind, a.number, a.severity, a.group_key, a.fields, a.dependabot_pr,
    a.dependabot_error, a.html_url, a.created_at, a.updated_at, a.first_seen_at
FROM security_alerts a
WHERE a.state = 'closed' AND a.closed_at >= sqlc.arg(since) AND EXISTS (
    SELECT 1 FROM security_repo_caps c WHERE c.repo_owner = a.repo_owner AND c.repo_name = a.repo_name
)
ORDER BY a.kind, a.group_key, a.repo_owner, a.repo_name, a.number;

-- name: ListClosedAlertsRead :many
-- ListClosedAlertsRead returns the closed alerts of the repositories the sweep reads that a
-- clean-up at cutoff would keep, as ListShownAlerts returns the open ones: those closed at or
-- after cutoff, and a Dependabot alert whose advisory is open on some repository, whenever it
-- closed. The view, the blast radius, and the rows behind GitHub read these; the trend alone
-- reads the days the clean-up keeps beyond them.
SELECT a.repo_owner, a.repo_name, a.kind, a.number, a.severity, a.group_key, a.fields, a.dependabot_pr,
    a.dependabot_error, a.html_url, a.created_at, a.updated_at, a.first_seen_at
FROM security_alerts a
WHERE a.state = 'closed'
    AND (a.closed_at >= sqlc.arg(cutoff) OR (a.kind = 'dependabot' AND a.group_key IN (
        SELECT open_alert.group_key FROM security_alerts AS open_alert
        WHERE open_alert.kind = 'dependabot' AND open_alert.state = 'open'
    )))
    AND EXISTS (
        SELECT 1 FROM security_repo_caps c WHERE c.repo_owner = a.repo_owner AND c.repo_name = a.repo_name
    )
ORDER BY a.kind, a.group_key, a.repo_owner, a.repo_name, a.number;

-- name: ListAlertKeys :many
-- ListAlertKeys returns what keys every stored alert and its card, open or closed, and its
-- state: what the triage of one that is gone, and a merge whose alerts closed, are pruned by.
-- A Dependabot alert's card is its package's, so its ecosystem and package come too, empty
-- for none and for the other kinds.
SELECT repo_owner, repo_name, kind, number, group_key, state,
    CAST(COALESCE(json_extract(fields, '$.ecosystem'), '') AS TEXT) AS ecosystem,
    CAST(COALESCE(json_extract(fields, '$.package'), '') AS TEXT) AS package_name
FROM security_alerts;

-- name: PruneClosedAlerts :execrows
-- PruneClosedAlerts forgets the alerts GitHub closed before a cutoff, but a Dependabot alert
-- whose advisory is still open on some repository: the blast radius tells by it that GitHub
-- closed the advisory there.
DELETE FROM security_alerts
WHERE security_alerts.state = 'closed' AND security_alerts.closed_at < sqlc.arg(cutoff)
    AND NOT (security_alerts.kind = 'dependabot' AND security_alerts.group_key IN (
        SELECT open_alert.group_key FROM security_alerts AS open_alert
        WHERE open_alert.kind = 'dependabot' AND open_alert.state = 'open'
    ));

-- name: TouchAlerts :exec
-- TouchAlerts records that a read found the open alerts numbered as the last answer listed
-- them, as a 304 says: each still open, seen now.
UPDATE security_alerts
SET last_seen_at = sqlc.arg(seen_at)
WHERE repo_owner = sqlc.arg(repo_owner) AND repo_name = sqlc.arg(repo_name) AND kind = sqlc.arg(kind)
    AND state = 'open' AND number IN (sqlc.slice(numbers));

-- name: ListDependabotPulls :many
-- ListDependabotPulls returns the Dependabot pull request each open Dependabot alert last
-- named, by repository: the read asks each one still open by its number, so one the alert's
-- update stops naming, as once it merged before GitHub closed the alert, is still known.
SELECT repo_owner, repo_name, number, dependabot_pr
FROM security_alerts
WHERE kind = 'dependabot' AND state = 'open' AND dependabot_pr IS NOT NULL
ORDER BY repo_owner, repo_name, number;

-- name: CountOpenedByDay :many
-- CountOpenedByDay counts the alerts GitHub raised at or after since and before until, open
-- or closed since, on the repositories the sweep reads, by the day each was raised, read in
-- the local time shift says (an SQLite modifier: the offset of the local time from UTC then,
-- in seconds), and by a secret's type (an empty one for every other kind), which tells the
-- generic secrets apart: what the Security tab's trend draws as opened.
SELECT CAST(date(a.created_at, CAST(sqlc.arg(shift) AS TEXT)) AS TEXT) AS day,
    CAST(CASE WHEN a.kind = 'secret-scanning' THEN COALESCE(json_extract(a.fields, '$.secretType'), '') ELSE '' END AS TEXT)
        AS secret_type,
    COUNT(*) AS alerts
FROM security_alerts a
WHERE a.created_at >= sqlc.arg(since) AND a.created_at < sqlc.arg(until)
    AND EXISTS (
        SELECT 1 FROM security_repo_caps c WHERE c.repo_owner = a.repo_owner AND c.repo_name = a.repo_name
    )
GROUP BY day, secret_type
ORDER BY day, secret_type;

-- name: CountClosedByDay :many
-- CountClosedByDay counts the alerts closed, as the app saw them close, at or after since and
-- before until, on the repositories the sweep reads, by the day each closed, read in the
-- local time shift says, and by a secret's type, as CountOpenedByDay counts them: what the
-- Security tab's trend draws as closed. An alert open again has no close to count, its last
-- one forgotten.
SELECT CAST(date(a.closed_at, CAST(sqlc.arg(shift) AS TEXT)) AS TEXT) AS day,
    CAST(CASE WHEN a.kind = 'secret-scanning' THEN COALESCE(json_extract(a.fields, '$.secretType'), '') ELSE '' END AS TEXT)
        AS secret_type,
    COUNT(*) AS alerts
FROM security_alerts a
WHERE a.state = 'closed' AND a.closed_at >= sqlc.arg(since) AND a.closed_at < sqlc.arg(until)
    AND EXISTS (
        SELECT 1 FROM security_repo_caps c WHERE c.repo_owner = a.repo_owner AND c.repo_name = a.repo_name
    )
GROUP BY day, secret_type
ORDER BY day, secret_type;
