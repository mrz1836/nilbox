-- 0129_security_repo_triage: the Security tab's triage of a whole repository.
--
-- The conventions are 0100_settings's. The secalerts package owns security_triage.

-- == secalerts ===========================================================================

-- target may now be 'repo': a repository the user set aside whole, every alert on it, those
-- open now and those GitHub raises later, by the repository's key (owner/name in lower
-- case, as repo.Name's Key writes it). Its alerts are [], as an alert's own row's are: it
-- names no alerts, since it covers every one. A card's or an alert's own triage still puts
-- what it covers where it says, before the repository's.
--
-- SQLite can't change a CHECK, so the table is made again with the wider one, its columns
-- in their order, every row copied as it is, and the old table dropped and the new one
-- renamed, inside this migration's transaction. No table names security_triage, and it has
-- no index of its own, so nothing else is made again.

CREATE TABLE security_triage_next (
    target        TEXT     NOT NULL CHECK (target IN ('card', 'alert', 'repo')),
    key           TEXT     NOT NULL CHECK (key <> ''),
    snoozed_until DATETIME,
    dismissed_at  DATETIME,
    alerts        TEXT     NOT NULL DEFAULT '[]' CHECK (json_valid(alerts) AND json_type(alerts) = 'array'),
    updated_at    DATETIME NOT NULL,
    PRIMARY KEY (target, key),
    CHECK ((snoozed_until IS NULL) <> (dismissed_at IS NULL))
);

INSERT INTO security_triage_next (target, key, snoozed_until, dismissed_at, alerts, updated_at)
SELECT target, key, snoozed_until, dismissed_at, alerts, updated_at
FROM security_triage;

DROP TABLE security_triage;

ALTER TABLE security_triage_next RENAME TO security_triage;
