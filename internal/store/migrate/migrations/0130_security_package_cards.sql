-- 0130_security_package_cards: a Dependabot card is a package, no longer an advisory.
--
-- The conventions are 0100_settings's. The secalerts package owns security_alerts,
-- security_triage, and security_merges.

-- == secalerts ===========================================================================

-- A Dependabot card was one advisory, keyed 'dependabot:<GHSA ID>'. It is now one package of
-- one ecosystem, every advisory of it on every repository, keyed
-- 'dependabot:<ecosystem>/<package>': the ecosystem in lower case ('' when GitHub named
-- none), and the package as its ecosystem compares names, pip's normalized as PEP 503 does
-- (lower case, each run of '-', '_', and '.' one '-'), NuGet's, Composer's, Actions', pub's,
-- and Hex's in lower case, crates.io's in lower case with '_' as '-', and every other's as
-- written (npm's '@scope/name' and Maven's 'group:artifact' among them); an alert that
-- names no package is keyed by its advisory in the package's place. That is the secalerts
-- package's packageGroup, here for ASCII names, which are all a registry takes. Code
-- scanning cards and secrets keep their keys, and an alert's or a repository's triage
-- (0129) is keyed by the alert or the repository, so neither changes.
--
-- What was keyed by an advisory's card moves to the card of each package its alerts, open
-- or closed, are of (an advisory of two packages, to both), so nothing set aside comes
-- back and nothing showing is hidden; a key no stored alert is of any more is dropped, as
-- the next sweep's clean-up would drop it. This runs as the database opens, before any
-- sweep, so the clean-up never sees the old keys.

-- Every stored Dependabot alert's key, its old card, and its package's card, on its
-- repository. A scratch table, made and dropped here.
CREATE TABLE security_package_moves (
    repo_owner TEXT NOT NULL COLLATE NOCASE,
    repo_name  TEXT NOT NULL COLLATE NOCASE,
    alert_key  TEXT NOT NULL,
    old_key    TEXT NOT NULL,
    new_key    TEXT NOT NULL
);

INSERT INTO security_package_moves (repo_owner, repo_name, alert_key, old_key, new_key)
SELECT repo_owner, repo_name, 'dependabot:' || lower(repo_owner) || '/' || lower(repo_name) || '#' || number,
    'dependabot:' || group_key,
    'dependabot:' || lower(eco) || '/' || CASE upper(eco)
        WHEN 'PIP' THEN
            replace(replace(replace(replace(replace(replace(
                replace(replace(lower(name), '_', '-'), '.', '-'),
                '--', '-'), '--', '-'), '--', '-'), '--', '-'), '--', '-'), '--', '-')
        WHEN 'NUGET' THEN lower(name)
        WHEN 'COMPOSER' THEN lower(name)
        WHEN 'ACTIONS' THEN lower(name)
        WHEN 'PUB' THEN lower(name)
        WHEN 'ERLANG' THEN lower(name)
        WHEN 'RUST' THEN replace(lower(name), '_', '-')
        ELSE name
    END
FROM (
    SELECT repo_owner, repo_name, number, group_key,
        COALESCE(json_extract(fields, '$.ecosystem'), '') AS eco,
        COALESCE(NULLIF(json_extract(fields, '$.package'), ''), group_key) AS name
    FROM security_alerts
    WHERE kind = 'dependabot'
);

-- The triage of each package card, from its advisories' cards' still in force (a scratch
-- table too): a dismissal, or a snooze that hasn't ended. An ended snooze sets nothing aside
-- any more, and an advisory's card with no triage never did, so neither adds anything nor
-- takes anything away. The package card holds every alert of the package any of them held,
-- so nothing set aside comes back, and an alert none of them held shows, as a card's new
-- alert does. Where any of them is snoozed, the package card is snoozed until the earliest
-- of those snoozes ends, a dismissal among them included, since a snooze brings back on its
-- own what a dismissal keeps; where every one is dismissed, it is dismissed, since the
-- earliest of them. julianday reads the stamps as the driver stores them
-- ('2006-01-02 15:04:05.999999999+00:00', at any precision) and 'now' as the time in UTC
-- this runs, the wall clock the app reads triage by.
CREATE TABLE security_package_triage (
    key           TEXT     NOT NULL PRIMARY KEY,
    snoozed_until DATETIME,
    dismissed_at  DATETIME,
    alerts        TEXT     NOT NULL,
    updated_at    DATETIME NOT NULL
);

INSERT INTO security_package_triage (key, snoozed_until, dismissed_at, alerts, updated_at)
SELECT source.new_key,
    MIN(t.snoozed_until),
    CASE WHEN COUNT(t.snoozed_until) = 0 THEN MIN(t.dismissed_at) END,
    (
        SELECT json_group_array(held.value) FROM (
            SELECT DISTINCT item.value AS value
            FROM security_triage AS t2, json_each(t2.alerts) AS item
            WHERE t2.target = 'card'
                AND (t2.dismissed_at IS NOT NULL OR julianday(t2.snoozed_until) > julianday('now'))
                AND t2.key IN (SELECT m2.old_key FROM security_package_moves AS m2 WHERE m2.new_key = source.new_key)
                AND item.value IN (
                    SELECT m3.alert_key FROM security_package_moves AS m3 WHERE m3.new_key = source.new_key
                )
            ORDER BY item.value
        ) AS held
    ),
    MAX(t.updated_at)
FROM (SELECT DISTINCT new_key, old_key FROM security_package_moves) AS source
JOIN security_triage AS t ON t.target = 'card' AND t.key = source.old_key
WHERE t.dismissed_at IS NOT NULL OR julianday(t.snoozed_until) > julianday('now')
GROUP BY source.new_key;

DELETE FROM security_triage WHERE target = 'card' AND key LIKE 'dependabot:%';

INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, alerts, updated_at)
SELECT 'card', key, snoozed_until, dismissed_at, alerts, updated_at
FROM security_package_triage;

-- A merge's cards: each advisory's card becomes its package's card on the merge's
-- repository, or, for an advisory with no alert stored there (a row the clones alone
-- raised), on any; each key once, A to Z. The other kinds' keys stay as they are, and a key
-- no stored alert is of any more is dropped.
UPDATE security_merges
SET cards = (
    SELECT json_group_array(moved.card) FROM (
        SELECT DISTINCT k AS card FROM (
            SELECT item.value AS k
            FROM json_each(security_merges.cards) AS item
            WHERE item.value NOT LIKE 'dependabot:%'
            UNION ALL
            SELECT m.new_key AS k
            FROM json_each(security_merges.cards) AS item
            JOIN security_package_moves AS m ON m.old_key = item.value
            WHERE m.repo_owner = security_merges.repo_owner AND m.repo_name = security_merges.repo_name
            UNION ALL
            SELECT m.new_key AS k
            FROM json_each(security_merges.cards) AS item
            JOIN security_package_moves AS m ON m.old_key = item.value
            WHERE NOT EXISTS (
                SELECT 1 FROM security_package_moves AS here
                WHERE here.old_key = item.value
                    AND here.repo_owner = security_merges.repo_owner AND here.repo_name = security_merges.repo_name
            )
        )
        ORDER BY card
    ) AS moved
)
WHERE EXISTS (SELECT 1 FROM json_each(security_merges.cards) AS item WHERE item.value LIKE 'dependabot:%');

DROP TABLE security_package_triage;

DROP TABLE security_package_moves;
