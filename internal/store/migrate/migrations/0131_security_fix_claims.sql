-- 0131_security_fix_claims: one fix, many alerts. A batch is one session that fixes many
-- fix units of one repository, in one worktree, for one pull request, and claims each alert
-- its units clear, so a row reads Fixing only for what a session took on.
--
-- The conventions are 0100_settings's. The secalerts package owns security_fixes and
-- security_fix_claims.

-- == secalerts ===========================================================================

-- kind may now be 'batch': a fix of many units of one repository, one row on its task
-- branch (the UNIQUE (repo_owner, repo_name, task_branch) key holds), group_key
-- 'batch:<task_branch>', and alert_number 0. What it fixes is its claims, below; every
-- other kind's fix is still its card's group's, or a secret's one alert's.
--
-- SQLite can't change a CHECK, so the table is made again with the wider one, its columns
-- in their order (pr_checks and pr_review last, as 0122 added them), every row copied as it
-- is, ids kept, and the old table dropped and the new one renamed, inside this migration's
-- transaction. No table names security_fixes yet, and it has no index of its own beside its
-- UNIQUE key, so nothing else is made again.

CREATE TABLE security_fixes_next (
    id           INTEGER  PRIMARY KEY,
    kind         TEXT     NOT NULL CHECK (kind IN ('dependabot', 'code-scanning', 'secret-scanning', 'batch')),
    group_key    TEXT     NOT NULL CHECK (group_key <> ''),
    repo_owner   TEXT     NOT NULL COLLATE NOCASE CHECK (repo_owner <> ''),
    repo_name    TEXT     NOT NULL COLLATE NOCASE CHECK (repo_name <> ''),
    alert_number INTEGER  NOT NULL DEFAULT 0 CHECK (alert_number >= 0),
    task_branch  TEXT     NOT NULL CHECK (task_branch <> ''),
    worktree     TEXT     NOT NULL DEFAULT '',
    launched_at  DATETIME NOT NULL,
    pr_number    INTEGER  NOT NULL DEFAULT 0 CHECK (pr_number >= 0),
    pr_state     TEXT     NOT NULL DEFAULT '' CHECK (pr_state IN ('', 'open', 'closed', 'merged')),
    merged_at    DATETIME,
    pr_closed_at DATETIME,
    closed_at    DATETIME,
    pr_checks    TEXT     NOT NULL DEFAULT '',
    pr_review    TEXT     NOT NULL DEFAULT '',
    UNIQUE (repo_owner, repo_name, task_branch),
    CHECK ((pr_state = 'closed') = (pr_closed_at IS NOT NULL))
);

INSERT INTO security_fixes_next (id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree,
    launched_at, pr_number, pr_state, merged_at, pr_closed_at, closed_at, pr_checks, pr_review)
SELECT id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, worktree, launched_at, pr_number,
    pr_state, merged_at, pr_closed_at, closed_at, pr_checks, pr_review
FROM security_fixes;

DROP TABLE security_fixes;

ALTER TABLE security_fixes_next RENAME TO security_fixes;

-- One thing a batch fix took on: the fix (fix_id, gone with it), the repository and kind
-- ('dependabot' or 'code-scanning': a leaked secret is never batched), and either an alert,
-- by its number in its repository (alert_number, advisory ''), or an advisory the clones
-- alone raise there (the blast radius), which has no alert of GitHub's, by its GHSA ID
-- (advisory, alert_number 0); and the key of the fix unit it is in on that repository
-- (unit_key, as the Security tab keys a unit). Its claimed_at is when the batch launched,
-- done_at when the session ticked its unit, and released_at when the session left its
-- unit undone, the agent's words for why in reason ('' for none). A claim neither released
-- nor done, of a fix not resolved, is in force: no other launch takes on what it claims. A
-- fix claims each thing once (the UNIQUE key, whose columns are never NULL, so it holds for
-- a row the clones raise too). The claims of one fix are kept in the order of its units,
-- worst first, so the checklist's [U1] is the first unit's.
--
-- With foreign keys on, as the app opens the database, a later migration that makes
-- security_fixes again must keep the claims: its DROP TABLE deletes every claim of every
-- fix (ON DELETE CASCADE). Copy them into a scratch table first, and back once the new
-- table holds every fix under its id (docs/architecture/store.md).
CREATE TABLE security_fix_claims (
    id           INTEGER  PRIMARY KEY,
    fix_id       INTEGER  NOT NULL REFERENCES security_fixes (id) ON DELETE CASCADE,
    repo_owner   TEXT     NOT NULL COLLATE NOCASE CHECK (repo_owner <> ''),
    repo_name    TEXT     NOT NULL COLLATE NOCASE CHECK (repo_name <> ''),
    kind         TEXT     NOT NULL CHECK (kind IN ('dependabot', 'code-scanning')),
    alert_number INTEGER  NOT NULL DEFAULT 0 CHECK (alert_number >= 0),
    advisory     TEXT     NOT NULL DEFAULT '',
    unit_key     TEXT     NOT NULL CHECK (unit_key <> ''),
    claimed_at   DATETIME NOT NULL,
    done_at      DATETIME,
    released_at  DATETIME,
    reason       TEXT     NOT NULL DEFAULT '',
    UNIQUE (fix_id, kind, alert_number, advisory),
    CHECK ((alert_number > 0) <> (advisory <> '')),
    CHECK (advisory = '' OR kind = 'dependabot')
);

-- The claims on a repository's alerts, by kind and number, which a launch reads to leave
-- out what a batch in force already took on (ListClaimsInForceOn).
CREATE INDEX security_fix_claims_on ON security_fix_claims (repo_owner, repo_name, kind, alert_number);
