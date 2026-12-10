-- name: InsertSession :exec
-- InsertSession records a session the app just launched.
INSERT INTO agent_sessions (
    id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, terminal_ref, start_by
) VALUES (
    sqlc.arg(id), sqlc.arg(agent_session_id), sqlc.arg(resumed_from), sqlc.arg(agent), sqlc.arg(profile),
    sqlc.arg(config_dir), sqlc.arg(prompt), sqlc.arg(prompt_head), sqlc.arg(terminal),
    sqlc.arg(item_id), sqlc.arg(owner), sqlc.arg(name), sqlc.arg(kind), sqlc.arg(number), sqlc.arg(title),
    sqlc.arg(url), sqlc.arg(dir), sqlc.arg(clone_path), sqlc.arg(worktree), 0,
    sqlc.arg(state), '', '', sqlc.arg(launched_at), sqlc.narg(linked_at), sqlc.arg(launched_at), NULL,
    sqlc.arg(permission), sqlc.arg(worktree_action), sqlc.arg(launch_notice), sqlc.arg(run_id), sqlc.arg(terminal_ref),
    sqlc.narg(start_by)
);

-- name: GetSession :one
-- GetSession returns one session by the app's id.
SELECT id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, github_event, github_event_commit, github_event_at, terminal_ref, start_by
FROM agent_sessions
WHERE id = sqlc.arg(id);

-- name: LiveSessions :many
-- LiveSessions returns every session that has not ended, oldest first.
SELECT id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, github_event, github_event_commit, github_event_at, terminal_ref, start_by
FROM agent_sessions
WHERE state <> 'ended'
ORDER BY launched_at, id;

-- name: RecentSessions :many
-- RecentSessions returns every session that has not ended, and those launched since a
-- time, newest first, up to row_limit.
SELECT id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, github_event, github_event_commit, github_event_at, terminal_ref, start_by
FROM agent_sessions
WHERE state <> 'ended' OR launched_at >= sqlc.arg(since)
ORDER BY launched_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: UpdateSession :execrows
-- UpdateSession stores what the app last observed of a session.
UPDATE agent_sessions SET
    agent_session_id = sqlc.arg(agent_session_id),
    pid = sqlc.arg(pid),
    state = sqlc.arg(state),
    state_detail = sqlc.arg(state_detail),
    last_message = sqlc.arg(last_message),
    linked_at = sqlc.narg(linked_at),
    state_at = sqlc.arg(state_at),
    ended_at = sqlc.narg(ended_at)
WHERE id = sqlc.arg(id);

-- name: NoteGitHubEvent :execrows
-- NoteGitHubEvent records what came of an item on GitHub, at a time, on each of its
-- sessions that ran then: launched no later than upto, and not ended before since. A
-- session that holds a later event keeps it.
UPDATE agent_sessions SET
    github_event = sqlc.arg(github_event),
    github_event_commit = sqlc.arg(github_event_commit),
    github_event_at = sqlc.arg(github_event_at)
WHERE owner = sqlc.arg(owner) COLLATE NOCASE AND name = sqlc.arg(name) COLLATE NOCASE
    AND kind = sqlc.arg(kind) AND number = sqlc.arg(number)
    AND launched_at <= sqlc.arg(upto)
    AND (ended_at IS NULL OR ended_at >= sqlc.arg(since))
    AND (github_event_at IS NULL OR github_event_at <= sqlc.arg(github_event_at));

-- name: PruneEndedBefore :execrows
-- PruneEndedBefore forgets the sessions that ended before a time.
DELETE FROM agent_sessions WHERE state = 'ended' AND ended_at < sqlc.arg(before);

-- name: ForgetEndedSession :execrows
-- ForgetEndedSession forgets one session, only once it has ended.
DELETE FROM agent_sessions WHERE id = sqlc.arg(id) AND state = 'ended';

-- name: PruneItemExcess :execrows
-- PruneItemExcess forgets each item's ended sessions past its newest keep sessions.
DELETE FROM agent_sessions WHERE state = 'ended' AND (
    SELECT count(*) FROM agent_sessions AS newer
    WHERE newer.owner = agent_sessions.owner AND newer.name = agent_sessions.name
        AND newer.number = agent_sessions.number
        AND (newer.launched_at > agent_sessions.launched_at
            OR (newer.launched_at = agent_sessions.launched_at AND newer.id > agent_sessions.id))
) >= CAST(sqlc.arg(keep) AS INTEGER);

-- name: EndedSince :many
-- EndedSince returns the sessions the agent named that ended since a time, the last to
-- end first, up to row_limit.
SELECT id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, github_event, github_event_commit, github_event_at, terminal_ref, start_by
FROM agent_sessions
WHERE state = 'ended' AND agent_session_id <> '' AND ended_at >= sqlc.arg(since)
ORDER BY ended_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: EndedItemSessions :many
-- EndedItemSessions returns the sessions on an item in the user's terminal (no repository's
-- launch's, no background run's) that ended since a time, the last to end first, up to
-- row_limit: those that can have ended together.
SELECT id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, github_event, github_event_commit, github_event_at, terminal_ref, start_by
FROM agent_sessions
WHERE state = 'ended' AND run_id = 0 AND kind <> '' AND ended_at >= sqlc.arg(since)
ORDER BY ended_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ResumableEnded :many
-- ResumableEnded returns the sessions that ended since a time and could be resumed now, the
-- last to end first, up to row_limit: each on an item (not a repository's launch's) in the
-- user's terminal (not a background run's), its conversation named by the agent, and the
-- newest session of its folder, with no session that has not ended there or carrying its
-- conversation on.
SELECT s.id, s.agent_session_id, s.resumed_from, s.agent, s.profile, s.config_dir, s.prompt, s.prompt_head,
    s.terminal, s.item_id, s.owner, s.name, s.kind, s.number, s.title, s.url, s.dir, s.clone_path, s.worktree, s.pid,
    s.state, s.state_detail, s.last_message, s.launched_at, s.linked_at, s.state_at, s.ended_at, s.permission,
    s.worktree_action, s.launch_notice, s.run_id, s.github_event, s.github_event_commit, s.github_event_at,
    s.terminal_ref, s.start_by
FROM agent_sessions AS s
WHERE s.state = 'ended' AND s.agent_session_id <> '' AND s.run_id = 0 AND s.kind <> ''
    AND s.ended_at >= sqlc.arg(since)
    AND NOT EXISTS (
        SELECT 1 FROM agent_sessions AS o
        WHERE o.id <> s.id AND (
            (o.dir = s.dir AND (o.state <> 'ended' OR o.launched_at > s.launched_at
                OR (o.launched_at = s.launched_at AND o.id > s.id)))
            OR (o.state <> 'ended' AND o.agent_session_id = s.agent_session_id)))
ORDER BY s.ended_at DESC, s.id DESC
LIMIT sqlc.arg(row_limit);

-- name: CountLiveConversation :one
-- CountLiveConversation counts the sessions not ended that the agent names
-- agent_session_id: the ones carrying on that conversation.
SELECT count(*) FROM agent_sessions
WHERE state <> 'ended' AND agent_session_id = sqlc.arg(agent_session_id) AND agent_session_id <> '';

-- name: ListSessionItems :many
-- ListSessionItems returns each inbox item a session was launched for, once: the items the
-- inbox keeps while a session names them.
SELECT DISTINCT item_id FROM agent_sessions WHERE item_id > 0 ORDER BY item_id;

-- name: GetRunSession :one
-- GetRunSession returns the session of a background run, by the run's script_runs ID.
SELECT id, agent_session_id, resumed_from, agent, profile, config_dir, prompt, prompt_head, terminal,
    item_id, owner, name, kind, number, title, url, dir, clone_path, worktree, pid,
    state, state_detail, last_message, launched_at, linked_at, state_at, ended_at, permission, worktree_action,
    launch_notice, run_id, github_event, github_event_commit, github_event_at, terminal_ref, start_by
FROM agent_sessions
WHERE run_id = sqlc.arg(run_id) AND run_id <> 0
ORDER BY launched_at DESC, id DESC
LIMIT 1;

-- name: GetResumedBy :one
-- GetResumedBy returns the ID of the newest session that resumed the session with id.
SELECT id FROM agent_sessions
WHERE resumed_from = sqlc.arg(id) AND resumed_from <> ''
ORDER BY launched_at DESC, id DESC
LIMIT 1;

-- name: NewestTerminalRef :one
-- NewestTerminalRef returns the newest terminal_ref a session launched in the terminal in the
-- folder dir recorded, which the launcher hands the host to find the folder's pane again; no
-- row when none recorded one.
SELECT terminal_ref FROM agent_sessions
WHERE dir = sqlc.arg(dir) AND terminal = sqlc.arg(terminal) AND terminal_ref <> ''
ORDER BY launched_at DESC, id DESC
LIMIT 1;

-- name: NewestSessionIn :one
-- NewestSessionIn returns the newest session launched in the folder dir, in any terminal,
-- which names a pane Open in terminal makes of that folder as that launch named its own; no
-- row when none was.
SELECT * FROM agent_sessions
WHERE dir = sqlc.arg(dir)
ORDER BY launched_at DESC, id DESC
LIMIT 1;
