-- name: ListTriage :many
-- ListTriage returns the user's triage of the Security tab, every card and alert set aside.
SELECT target, key, snoozed_until, dismissed_at, updated_at
FROM security_triage
ORDER BY target, key;

-- name: SetSnooze :exec
-- SetSnooze sets a card or an alert aside until a time, in place of a dismissal or an
-- earlier snooze.
INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, updated_at)
VALUES (sqlc.arg(target), sqlc.arg(key), sqlc.arg(snoozed_until), NULL, sqlc.arg(updated_at))
ON CONFLICT (target, key) DO UPDATE SET
    snoozed_until = excluded.snoozed_until,
    dismissed_at = NULL,
    updated_at = excluded.updated_at;

-- name: SetDismiss :exec
-- SetDismiss sets a card or an alert aside until the user restores it, in place of a
-- snooze.
INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, updated_at)
VALUES (sqlc.arg(target), sqlc.arg(key), NULL, sqlc.arg(dismissed_at), sqlc.arg(updated_at))
ON CONFLICT (target, key) DO UPDATE SET
    snoozed_until = NULL,
    dismissed_at = excluded.dismissed_at,
    updated_at = excluded.updated_at;

-- name: DeleteTriage :exec
-- DeleteTriage brings a card or an alert back: its snooze or dismissal is forgotten.
DELETE FROM security_triage
WHERE target = sqlc.arg(target) AND key = sqlc.arg(key);

-- name: PruneSnoozes :execrows
-- PruneSnoozes forgets the snoozes that have ended.
DELETE FROM security_triage
WHERE snoozed_until IS NOT NULL AND snoozed_until <= sqlc.arg(now);
