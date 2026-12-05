-- name: ListTriage :many
-- ListTriage returns the user's triage of the Security tab, every card, alert, and repository
-- set aside.
SELECT target, key, snoozed_until, dismissed_at, alerts, updated_at
FROM security_triage
ORDER BY target, key;

-- name: SetSnooze :exec
-- SetSnooze sets a card, an alert, or a repository aside until a time, in place of a
-- dismissal or an earlier snooze, a card with the alerts it holds now.
INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, alerts, updated_at)
VALUES (sqlc.arg(target), sqlc.arg(key), sqlc.arg(snoozed_until), NULL, sqlc.arg(alerts), sqlc.arg(updated_at))
ON CONFLICT (target, key) DO UPDATE SET
    snoozed_until = excluded.snoozed_until,
    dismissed_at = NULL,
    alerts = excluded.alerts,
    updated_at = excluded.updated_at;

-- name: SetDismiss :exec
-- SetDismiss sets a card, an alert, or a repository aside until the user restores it, in
-- place of a snooze, a card with the alerts it holds now.
INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, alerts, updated_at)
VALUES (sqlc.arg(target), sqlc.arg(key), NULL, sqlc.arg(dismissed_at), sqlc.arg(alerts), sqlc.arg(updated_at))
ON CONFLICT (target, key) DO UPDATE SET
    snoozed_until = NULL,
    dismissed_at = excluded.dismissed_at,
    alerts = excluded.alerts,
    updated_at = excluded.updated_at;

-- name: DeleteTriage :exec
-- DeleteTriage brings a card, an alert, or a repository back: its snooze or dismissal is
-- forgotten.
DELETE FROM security_triage
WHERE target = sqlc.arg(target) AND key = sqlc.arg(key);

-- name: PruneSnoozes :execrows
-- PruneSnoozes forgets the snoozes that have ended.
DELETE FROM security_triage
WHERE snoozed_until IS NOT NULL AND snoozed_until <= sqlc.arg(now);
