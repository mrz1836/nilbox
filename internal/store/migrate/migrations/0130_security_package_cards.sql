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
-- written; an alert that names no package is keyed by its advisory in the package's place.
-- That is the secalerts package's packageGroup, here for ASCII names, which are all a
-- registry takes. Code scanning cards and secrets keep their keys, and a repository's
-- triage (0129) is keyed by the repository, so neither changes.
--
-- What was keyed by an advisory's card moves to the card of each package its alerts, open
-- or closed, are of (an advisory of two packages, to both), so nothing set aside comes
-- back and nothing showing is hidden; a key no stored alert is of any more is dropped, as
-- the next sweep's clean-up would drop it. This runs as the database opens, before any
-- sweep, so the clean-up never sees the old keys.

-- Every stored Dependabot alert's old card and its package's card, on its repository. A
-- scratch table, made and dropped here.
CREATE TABLE security_package_moves (
    repo_owner TEXT    NOT NULL COLLATE NOCASE,
    repo_name  TEXT    NOT NULL COLLATE NOCASE,
    old_key    TEXT    NOT NULL,
    new_key    TEXT    NOT NULL,
    is_open    INTEGER NOT NULL
);

INSERT INTO security_package_moves (repo_owner, repo_name, old_key, new_key, is_open)
SELECT repo_owner, repo_name, 'dependabot:' || group_key,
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
    END,
    state = 'open'
FROM (
    SELECT repo_owner, repo_name, group_key, state,
        COALESCE(json_extract(fields, '$.ecosystem'), '') AS eco,
        COALESCE(NULLIF(json_extract(fields, '$.package'), ''), group_key) AS name
    FROM security_alerts
    WHERE kind = 'dependabot'
);

-- The triage of each package card, from its advisories' cards' (a scratch table too). A
-- package card's sources are the advisories' cards its alerts move from. Where any of
-- them with an alert open has no triage, it was showing, so the package card has none and
-- shows in Open. Otherwise, where any was snoozed, the package card is snoozed until the
-- earliest of their snoozes ends, a dismissal among them included, since a snooze brings
-- back on its own what a dismissal keeps; where every one was dismissed, it is dismissed,
-- since the earliest of them. It sets aside every alert any of them held.
CREATE TABLE security_package_triage (
    key           TEXT     NOT NULL PRIMARY KEY,
    snoozed_until DATETIME,
    dismissed_at  DATETIME,
    alerts        TEXT     NOT NULL,
    updated_at    DATETIME NOT NULL
);

INSERT INTO security_package_triage (key, snoozed_until, dismissed_at, alerts, updated_at)
SELECT source.new_key,
    CASE WHEN COUNT(t.snoozed_until) > 0 THEN MIN(t.snoozed_until) END,
    CASE WHEN COUNT(t.snoozed_until) = 0 THEN MIN(t.dismissed_at) END,
    (
        SELECT json_group_array(held.value) FROM (
            SELECT DISTINCT item.value AS value
            FROM security_triage AS t2, json_each(t2.alerts) AS item
            WHERE t2.target = 'card' AND t2.key IN (
                SELECT m2.old_key FROM security_package_moves AS m2 WHERE m2.new_key = source.new_key
            )
            ORDER BY item.value
        ) AS held
    ),
    MAX(t.updated_at)
FROM (SELECT DISTINCT new_key, old_key FROM security_package_moves) AS source
JOIN security_triage AS t ON t.target = 'card' AND t.key = source.old_key
GROUP BY source.new_key
HAVING NOT EXISTS (
    SELECT 1 FROM security_package_moves AS showing
    WHERE showing.new_key = source.new_key AND showing.is_open = 1 AND NOT EXISTS (
        SELECT 1 FROM security_triage AS own WHERE own.target = 'card' AND own.key = showing.old_key
    )
);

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
