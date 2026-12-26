-- name: InsertNotification :one
-- InsertNotification stores one notification and returns it as stored, with its id.
INSERT INTO notifications (
    kind, created_at, item_id, item_kind, repo_owner, repo_name, number, title, url, author, detail, run_id,
    run_started, heading, autopilot_routine, autopilot_match, autopilot_run, autopilot_created, once_key,
    security_card, subject
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, kind, created_at, read_at, item_id, item_kind, repo_owner, repo_name, number, title, url,
    author, detail, run_id, run_started, heading, autopilot_routine, autopilot_match, autopilot_run,
    autopilot_created, once_key, security_card, subject, settled_at;

-- name: ForgetSettled :exec
-- ForgetSettled removes the notification with once_key that the app settled itself, so what
-- it told of is told again once it comes back. One the user read, or that is unread, stays.
DELETE FROM notifications
WHERE once_key = sqlc.arg(once_key) AND once_key <> '' AND read_at IS NOT NULL AND settled_at IS NOT NULL;

-- name: SettleSubject :exec
-- SettleSubject settles, at settled_at, the unread notifications about subject recorded
-- before the one with id, but those the user marked unread again.
UPDATE notifications SET read_at = sqlc.arg(settled_at), settled_at = sqlc.arg(settled_at)
WHERE subject = sqlc.arg(subject) AND subject <> '' AND read_at IS NULL AND notifications.settled_at IS NULL
    AND id <> sqlc.arg(id);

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
    autopilot_created, once_key, security_card, subject, settled_at
FROM notifications
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListUnsettled :many
-- ListUnsettled returns the unread notifications the app may settle, in the order they were
-- recorded: every one but those the user marked unread again.
SELECT id, kind, created_at, read_at, item_id, item_kind, repo_owner, repo_name, number, title, url,
    author, detail, run_id, run_started, heading, autopilot_routine, autopilot_match, autopilot_run,
    autopilot_created, once_key, security_card, subject, settled_at
FROM notifications
WHERE read_at IS NULL AND settled_at IS NULL
ORDER BY id;

-- name: MarkSettled :execrows
-- MarkSettled settles, at settled_at, the notifications among ids that are still unread and
-- that the user didn't mark unread again, and returns how many it settled.
UPDATE notifications SET read_at = sqlc.arg(settled_at), settled_at = sqlc.arg(settled_at)
WHERE read_at IS NULL AND notifications.settled_at IS NULL AND id IN (sqlc.slice(ids));

-- name: MarkAllRead :exec
-- MarkAllRead marks every unread notification read at read_at, by the user.
UPDATE notifications SET read_at = sqlc.arg(read_at), settled_at = NULL WHERE read_at IS NULL;

-- name: ClearReadNotifications :exec
-- ClearReadNotifications removes every read notification; the unread stay.
DELETE FROM notifications WHERE read_at IS NOT NULL;

-- name: MarkRead :execrows
-- MarkRead marks the unread notifications among ids read at read_at, by the user, and
-- returns how many it marked.
UPDATE notifications SET read_at = sqlc.arg(read_at), settled_at = NULL
WHERE read_at IS NULL AND id IN (sqlc.slice(ids));

-- name: MarkUnread :execrows
-- MarkUnread marks the read notifications among ids unread again, and returns how many it
-- marked. kept_at, kept in settled_at, keeps the app from settling them.
UPDATE notifications SET read_at = NULL, settled_at = sqlc.arg(kept_at)
WHERE read_at IS NOT NULL AND id IN (sqlc.slice(ids));

-- name: ListNotifiedItems :many
-- ListNotifiedItems returns each inbox item a notification is about, once: the items the
-- inbox keeps while a notification names them.
SELECT DISTINCT item_id FROM notifications WHERE item_id IS NOT NULL ORDER BY item_id;
