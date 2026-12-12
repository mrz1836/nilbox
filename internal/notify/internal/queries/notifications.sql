-- name: InsertNotification :one
-- InsertNotification stores one notification and returns it as stored, with its id.
INSERT INTO notifications (
    kind, created_at, item_id, item_kind, repo_owner, repo_name, number, title, url, author, detail, run_id,
    run_started, heading, autopilot_routine, autopilot_match, autopilot_run, autopilot_created, once_key,
    security_card
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, kind, created_at, read_at, item_id, item_kind, repo_owner, repo_name, number, title, url,
    author, detail, run_id, run_started, heading, autopilot_routine, autopilot_match, autopilot_run,
    autopilot_created, once_key, security_card;

-- name: TrimNotifications :exec
-- TrimNotifications drops every notification but the newest keep. Notifications at the
-- same time keep the ones recorded last.
DELETE FROM notifications WHERE id NOT IN (
    SELECT id FROM notifications ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(keep)
);

-- name: ListNotifications :many
-- ListNotifications returns up to row_limit notifications, newest first; notifications at the
-- same time come last recorded first.
SELECT id, kind, created_at, read_at, item_id, item_kind, repo_owner, repo_name, number, title, url,
    author, detail, run_id, run_started, heading, autopilot_routine, autopilot_match, autopilot_run,
    autopilot_created, once_key, security_card
FROM notifications
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: MarkAllRead :exec
-- MarkAllRead marks every unread notification read at read_at.
UPDATE notifications SET read_at = sqlc.arg(read_at) WHERE read_at IS NULL;

-- name: ClearReadNotifications :exec
-- ClearReadNotifications removes every read notification; the unread stay.
DELETE FROM notifications WHERE read_at IS NOT NULL;

-- name: MarkRead :execrows
-- MarkRead marks the unread notifications among ids read at read_at, and returns how many it
-- marked.
UPDATE notifications SET read_at = sqlc.arg(read_at) WHERE read_at IS NULL AND id IN (sqlc.slice(ids));

-- name: MarkUnread :execrows
-- MarkUnread marks the read notifications among ids unread again, and returns how many it
-- marked.
UPDATE notifications SET read_at = NULL WHERE read_at IS NOT NULL AND id IN (sqlc.slice(ids));

-- name: ListNotifiedItems :many
-- ListNotifiedItems returns each inbox item a notification is about, once: the items the
-- inbox keeps while a notification names them.
SELECT DISTINCT item_id FROM notifications WHERE item_id IS NOT NULL ORDER BY item_id;
