-- name: InsertPass :exec
-- InsertPass records a fix pass its launch just started, followed through the launch's own
-- session (follow_id is session_id).
INSERT INTO fix_passes (
    session_id, follow_id, item_id, owner, name, number, tell, launch_head, worktree, launched_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: CloseOtherPasses :exec
-- CloseOtherPasses stops following every open pass on an item but the one a launch on it
-- just started: the newest pass on a pull request is the one its card shows.
UPDATE fix_passes
SET closed_at = sqlc.arg(closed_at)
WHERE item_id = sqlc.arg(item_id) AND session_id <> sqlc.arg(session_id) AND closed_at IS NULL;

-- name: ListOpenPasses :many
-- ListOpenPasses returns every pass the app still follows, oldest first.
SELECT session_id, follow_id, item_id, owner, name, number, tell, launch_head, worktree, list_items, listed, listed_at,
    seen_message, read_at, pushed, comment_id, comment_url, commented_at, section, written, written_at, problem,
    retry_at, launched_at, ended_at, closed_at, amendments
FROM fix_passes
WHERE closed_at IS NULL
ORDER BY launched_at, session_id;

-- name: ListRecentPasses :many
-- ListRecentPasses returns every pass the app still follows and every other launched at or
-- after a time, newest first.
SELECT session_id, follow_id, item_id, owner, name, number, tell, launch_head, worktree, list_items, listed, listed_at,
    seen_message, read_at, pushed, comment_id, comment_url, commented_at, section, written, written_at, problem,
    retry_at, launched_at, ended_at, closed_at, amendments
FROM fix_passes
WHERE closed_at IS NULL OR launched_at >= sqlc.arg(since)
ORDER BY launched_at DESC, session_id DESC;

-- name: GetPass :one
-- GetPass returns one pass, by its launch's session.
SELECT session_id, follow_id, item_id, owner, name, number, tell, launch_head, worktree, list_items, listed, listed_at,
    seen_message, read_at, pushed, comment_id, comment_url, commented_at, section, written, written_at, problem,
    retry_at, launched_at, ended_at, closed_at, amendments
FROM fix_passes
WHERE session_id = ?;

-- name: SetFollow :exec
-- SetFollow follows a pass through another session from now on, one that resumed the one
-- it was followed through, which runs.
UPDATE fix_passes
SET follow_id = sqlc.arg(follow_id), ended_at = NULL
WHERE session_id = sqlc.arg(session_id);

-- name: SetList :exec
-- SetList stores the list a pass's agent last showed, with what it wrote below it to add to
-- the description, read from the message whose start is seen_message, at read_at.
UPDATE fix_passes
SET list_items = sqlc.arg(list_items), amendments = sqlc.arg(amendments), listed = sqlc.arg(listed),
    listed_at = sqlc.narg(listed_at), seen_message = sqlc.arg(seen_message), read_at = sqlc.narg(read_at)
WHERE session_id = sqlc.arg(session_id);

-- name: SetRead :exec
-- SetRead records that a pass's session's last message, whose start is seen_message, was
-- read at read_at, though it changed nothing.
UPDATE fix_passes
SET seen_message = sqlc.arg(seen_message), read_at = sqlc.narg(read_at)
WHERE session_id = sqlc.arg(session_id);

-- name: SetPushed :exec
-- SetPushed records whether every commit a pass's agent made is on the pull request's
-- branch on GitHub.
UPDATE fix_passes
SET pushed = sqlc.arg(pushed)
WHERE session_id = sqlc.arg(session_id);

-- name: EndPass :exec
-- EndPass records that the session a pass is followed through ended, once.
UPDATE fix_passes
SET ended_at = sqlc.arg(ended_at)
WHERE session_id = sqlc.arg(session_id) AND ended_at IS NULL;

-- name: ClosePass :exec
-- ClosePass stops following a pass.
UPDATE fix_passes
SET closed_at = sqlc.arg(closed_at)
WHERE session_id = sqlc.arg(session_id) AND closed_at IS NULL;

-- name: SetCommented :exec
-- SetCommented records the comment the app posted to tell a pass's pull request's author, at
-- commented_at, or, with comment_id 0, that it found no reply to post it with at
-- commented_at: either way the comment is settled.
UPDATE fix_passes
SET comment_id = sqlc.arg(comment_id), comment_url = sqlc.arg(comment_url), commented_at = sqlc.narg(commented_at)
WHERE session_id = sqlc.arg(session_id);

-- name: SetSection :exec
-- SetSection records what the app knows of its section in a pull request's description: as
-- it wrote it, at written_at, or that the author removed it or its markers are damaged. A
-- write that went through clears the problem the one before left.
UPDATE fix_passes
SET section = sqlc.arg(section), written = sqlc.arg(written), written_at = sqlc.narg(written_at), problem = '',
    retry_at = NULL
WHERE session_id = sqlc.arg(session_id);

-- name: SetProblem :exec
-- SetProblem records why a pass's last write to GitHub failed, and when the app tries it
-- again on its own, retry_at, NULL for only on the user's click.
UPDATE fix_passes
SET problem = sqlc.arg(problem), retry_at = sqlc.narg(retry_at)
WHERE session_id = sqlc.arg(session_id);

-- name: PruneClosedBefore :execrows
-- PruneClosedBefore forgets the passes closed before a time.
DELETE FROM fix_passes WHERE closed_at IS NOT NULL AND closed_at < sqlc.arg(before);

-- name: PruneItemExcess :execrows
-- PruneItemExcess forgets each item's closed passes past its newest keep passes.
DELETE FROM fix_passes WHERE closed_at IS NOT NULL AND (
    SELECT count(*) FROM fix_passes AS newer
    WHERE newer.item_id = fix_passes.item_id
        AND (newer.launched_at > fix_passes.launched_at
            OR (newer.launched_at = fix_passes.launched_at AND newer.session_id > fix_passes.session_id))
) >= CAST(sqlc.arg(keep) AS INTEGER);
