-- 0119_alert_prompts: prompts for security alerts, which a fix of one of the Security tab's
-- alerts fills in for its repository and the alert, and the kinds of alert each covers.
--
-- The conventions are 0100_settings's. The prompts package owns the prompts table; the
-- launchdefaults package owns launch_defaults, whose prompt columns this migration only
-- puts back as they were, as 0111_repo_prompts did.

-- == prompts =============================================================================

-- applies_to may now be 'alert': a prompt a repository's launch fills in for one security
-- alert there, such as a fix of a Dependabot alert, which applies to no kind of item. Only
-- an agent prompt applies to alerts, as only one applies to repositories: a review reply is
-- the text of a review or a comment on an item.
--
-- alert_kinds names the kinds of alert a prompt for alerts covers, a JSON array of
-- 'dependabot', 'code-scanning', and 'secret-scanning', in that order, each once; '[]' for
-- every other prompt, which covers none. Which kinds it holds is checked in Go, as a
-- prompt's models are: a prompt imported from a file that named none it knew covers none,
-- and a launch refuses it on every alert until it is given some.
--
-- SQLite can't change a CHECK, so the table is made again with the wider one and the new
-- column, its columns in their order, every row copied as it is under its own id with no
-- alert kinds, and the old table dropped and the new one renamed, inside this migration's
-- transaction. Foreign keys stay on, and launch_defaults names prompts in six columns, each
-- ON DELETE RESTRICT, which refuses the old table's drop at once, deferred or not. So the
-- launch defaults that name a prompt set their six columns aside in a scratch table and
-- clear them; once the new table holds every prompt under its own id, they take them back,
-- and the scratch table goes. A foreign key names its table by name, so the six name the
-- new table once it is called prompts. The unique index on uuid (0116_record_uuids) goes
-- with the old table, so it is made again on the new one.

CREATE TABLE launch_defaults_prompt_ids (
    id                  INTEGER  NOT NULL PRIMARY KEY,
    pr_prompt_id        INTEGER,
    issue_prompt_id     INTEGER,
    checks_prompt_id    INTEGER,
    conflicts_prompt_id INTEGER,
    changes_prompt_id   INTEGER,
    rereview_prompt_id  INTEGER
);

INSERT INTO launch_defaults_prompt_ids (
    id, pr_prompt_id, issue_prompt_id, checks_prompt_id, conflicts_prompt_id, changes_prompt_id, rereview_prompt_id
)
SELECT id, pr_prompt_id, issue_prompt_id, checks_prompt_id, conflicts_prompt_id, changes_prompt_id, rereview_prompt_id
FROM launch_defaults
WHERE pr_prompt_id IS NOT NULL OR issue_prompt_id IS NOT NULL OR checks_prompt_id IS NOT NULL
    OR conflicts_prompt_id IS NOT NULL OR changes_prompt_id IS NOT NULL OR rereview_prompt_id IS NOT NULL;

UPDATE launch_defaults
SET pr_prompt_id = NULL, issue_prompt_id = NULL, checks_prompt_id = NULL, conflicts_prompt_id = NULL,
    changes_prompt_id = NULL, rereview_prompt_id = NULL
WHERE id IN (SELECT id FROM launch_defaults_prompt_ids);

CREATE TABLE prompts_next (
    id           INTEGER  PRIMARY KEY,
    name         TEXT     NOT NULL,
    nickname     TEXT     NOT NULL COLLATE NOCASE UNIQUE,
    applies_to   TEXT     NOT NULL CHECK (applies_to IN ('pr', 'issue', 'any', 'repo', 'alert')),
    body         TEXT     NOT NULL,
    effort       TEXT     NOT NULL DEFAULT '',
    plan_mode    BOOLEAN  CHECK (plan_mode IN (0, 1)),
    worktree     BOOLEAN  CHECK (worktree IN (0, 1)),
    starter_key  TEXT     NOT NULL DEFAULT '',
    created_at   DATETIME NOT NULL,
    updated_at   DATETIME NOT NULL,
    models       TEXT     NOT NULL DEFAULT '{}' CHECK (json_valid(models) AND json_type(models) = 'object'),
    agent_args   TEXT     NOT NULL DEFAULT '{}' CHECK (json_valid(agent_args) AND json_type(agent_args) = 'object'),
    purpose      TEXT     NOT NULL DEFAULT 'agent' CHECK (purpose IN ('agent', 'reply')),
    reply_action TEXT     NOT NULL DEFAULT ''
        CHECK (reply_action IN ('', 'approve', 'request_changes', 'comment')
            AND (reply_action = '') = (purpose = 'agent')),
    uuid         TEXT     NOT NULL DEFAULT '',
    alert_kinds  TEXT     NOT NULL DEFAULT '[]'
        CHECK (json_valid(alert_kinds) AND json_type(alert_kinds) = 'array'),
    CHECK (applies_to NOT IN ('repo', 'alert') OR purpose = 'agent'),
    CHECK (applies_to = 'alert' OR alert_kinds = '[]')
);

INSERT INTO prompts_next (
    id, name, nickname, applies_to, body, effort, plan_mode, worktree, starter_key, created_at, updated_at, models,
    agent_args, purpose, reply_action, uuid
)
SELECT
    id, name, nickname, applies_to, body, effort, plan_mode, worktree, starter_key, created_at, updated_at, models,
    agent_args, purpose, reply_action, uuid
FROM prompts;

DROP TABLE prompts;

ALTER TABLE prompts_next RENAME TO prompts;

CREATE UNIQUE INDEX prompts_uuid ON prompts (uuid) WHERE uuid <> '';

UPDATE launch_defaults
SET pr_prompt_id = (SELECT kept.pr_prompt_id FROM launch_defaults_prompt_ids AS kept WHERE kept.id = launch_defaults.id),
    issue_prompt_id = (
        SELECT kept.issue_prompt_id FROM launch_defaults_prompt_ids AS kept WHERE kept.id = launch_defaults.id
    ),
    checks_prompt_id = (
        SELECT kept.checks_prompt_id FROM launch_defaults_prompt_ids AS kept WHERE kept.id = launch_defaults.id
    ),
    conflicts_prompt_id = (
        SELECT kept.conflicts_prompt_id FROM launch_defaults_prompt_ids AS kept WHERE kept.id = launch_defaults.id
    ),
    changes_prompt_id = (
        SELECT kept.changes_prompt_id FROM launch_defaults_prompt_ids AS kept WHERE kept.id = launch_defaults.id
    ),
    rereview_prompt_id = (
        SELECT kept.rereview_prompt_id FROM launch_defaults_prompt_ids AS kept WHERE kept.id = launch_defaults.id
    )
WHERE id IN (SELECT id FROM launch_defaults_prompt_ids);

DROP TABLE launch_defaults_prompt_ids;
