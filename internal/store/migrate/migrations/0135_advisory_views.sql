-- 0135_advisory_views: what the app read of each security advisory whose fix it reviews.
--
-- The conventions are 0100_settings's. The advisories package owns advisory_views.

-- == advisories ==========================================================================

-- One row per security advisory whose temporary private fork a pull request of the inbox is
-- on, so its panel opens at once, offline, and so the app remembers one whose fix merged,
-- which leaves the inbox while the advisory still needs a release, its versions, and
-- publishing.
--
-- fork is the private fork, lower-cased, as GitHub compares names, and name as GitHub writes
-- it; the repository and the advisory it is for are worked out from it. view is what the last
-- read found, as JSON, with the ETags that make the next one free while nothing changed.
-- state is the advisory's state as GitHub names it, '' before a read; merged_at is when the
-- fix merged, NULL until it did. fetched_at is when it was read, NULL to read it again, and
-- used_at when it was last shown or changed. The advisories package prunes the rows itself.
CREATE TABLE advisory_views (
    fork       TEXT     PRIMARY KEY CHECK (fork <> '' AND fork = lower(fork)),
    name       TEXT     NOT NULL CHECK (name <> ''),
    view       TEXT     NOT NULL DEFAULT '{}' CHECK (json_valid(view) AND json_type(view) = 'object'),
    state      TEXT     NOT NULL DEFAULT '',
    merged_at  DATETIME,
    fetched_at DATETIME,
    used_at    DATETIME NOT NULL
);
