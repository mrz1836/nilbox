-- 0118_security_alerts: the Security tab's alerts, what each repository's reads found, the
-- fixes launched for them, and the user's own triage of them.
--
-- The conventions are 0100_settings's. The secalerts package owns security_alerts,
-- security_repo_caps, security_fixes, security_merges, and security_triage.

-- == secalerts ===========================================================================

-- One alert GitHub raised on a repository the sweep reads: a Dependabot alert, a code
-- scanning alert, or a secret scanning alert, by its number in its repository.
--
-- kind is 'dependabot', 'code-scanning', or 'secret-scanning'. state is 'open' while the
-- last read that lists it says so, and 'closed' once a complete read of the list it is on
-- no longer lists it (closed_at is then when): a secret of one of the generic types is on
-- the generic secrets' read, every other on its kind's (see security_repo_caps). A read that
-- is partial, cut short, refused, or failed never closes one, and an alert listed open again
-- is open again. severity is the app's one scale ('critical', 'high', 'medium', or 'low'),
-- mapped in Go from what GitHub gives each kind.
--
-- group_key is what fixes it, which its card groups by: the advisory's GHSA ID for
-- Dependabot, the tool and the rule (tool/rule) for code scanning, and the secret's type for
-- secret scanning, whose card is the alert itself, never a group. fields is the rest of what
-- the card and its row show, a JSON object in Go's own shape: the advisory, the package and
-- its versions, and the manifest for Dependabot; the rule, the location, and the message for
-- code scanning; the secret's type, where it was found, and its validity for secret
-- scanning. The secret itself is never read, so never stored: GitHub is asked to leave it
-- out, and the client has no field for it.
--
-- dependabot_pr is Dependabot's own pull request for the alert, a JSON object (number,
-- state, mergedAt, headRef), and dependabot_error why Dependabot couldn't open one (type,
-- title); each NULL when GitHub said none, and always for the other kinds. html_url is the
-- alert's page on GitHub. created_at and updated_at are GitHub's times, NULL when GitHub gave
-- none; first_seen_at and last_seen_at are when a read first and last listed it open.
CREATE TABLE security_alerts (
    repo_owner       TEXT     NOT NULL COLLATE NOCASE CHECK (repo_owner <> ''),
    repo_name        TEXT     NOT NULL COLLATE NOCASE CHECK (repo_name <> ''),
    kind             TEXT     NOT NULL CHECK (kind IN ('dependabot', 'code-scanning', 'secret-scanning')),
    number           INTEGER  NOT NULL CHECK (number > 0),
    state            TEXT     NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'closed')),
    severity         TEXT     NOT NULL CHECK (severity IN ('critical', 'high', 'medium', 'low')),
    group_key        TEXT     NOT NULL CHECK (group_key <> ''),
    fields           TEXT     NOT NULL DEFAULT '{}' CHECK (json_valid(fields) AND json_type(fields) = 'object'),
    dependabot_pr    TEXT     CHECK (dependabot_pr IS NULL OR (json_valid(dependabot_pr) AND json_type(dependabot_pr) = 'object')),
    dependabot_error TEXT     CHECK (dependabot_error IS NULL OR (json_valid(dependabot_error) AND json_type(dependabot_error) = 'object')),
    html_url         TEXT     NOT NULL DEFAULT '',
    created_at       DATETIME,
    updated_at       DATETIME,
    first_seen_at    DATETIME NOT NULL,
    last_seen_at     DATETIME NOT NULL,
    closed_at        DATETIME,
    PRIMARY KEY (repo_owner, repo_name, kind, number),
    CHECK ((state = 'closed') = (closed_at IS NOT NULL))
);

CREATE INDEX security_alerts_groups ON security_alerts (kind, group_key) WHERE state = 'open';

-- What the sweep knows of one repository's alerts, one row for each list it reads there,
-- for every repository it reads: the clones in the repository locations whose origin is on
-- GitHub, and the pinned repositories, less the muted ones. A repository that leaves that
-- set loses its rows, so its alerts, kept with their times, stop showing, never recorded as
-- closed; a repository that comes back is read afresh.
--
-- list is the read: 'dependabot', 'code-scanning', and 'secret-scanning', one for each kind
-- of alert, and 'generic-secrets', the secret scanning read of the generic types GitHub's
-- default list leaves out (passwords, generic API keys, high-entropy strings), whose alerts
-- are secret scanning alerts too, read apart, with an ETag of its own.
--
-- capability is whether the list is on there: 'enabled', 'disabled', or 'unknown' while no
-- read has said, and checked_at when a read last said. A disabled list is read again only a
-- week after checked_at, or on Check now. etag is the ETag of the last answer GitHub gave a
-- code or secret scanning read, sent back with the next, so GitHub answers a free 304 while
-- nothing changed; '' for none and always for Dependabot, whose read is one GraphQL query.
--
-- read is how the last read went ('unread' before one, 'listed', 'disabled', 'refused',
-- 'not-found', 'needs-scope', or 'failed'), read_at when, and problem GitHub's words, or the
-- app's, for a read that didn't list ('' for one that did). first_listed_at is when a read
-- first listed the list there, NULL while none has: what a later read finds open was there
-- already only when none has, which is how a repository newly followed, or a list GitHub
-- just turned on, is told apart. It is forgotten for the generic secrets while their switch
-- is off. scopes are, for a read GitHub
-- refused for want of a scope, those it takes the read with, a JSON array of strings, any
-- one of which `gh auth refresh -s <scope>` grants. truncated reports more open than the
-- read lists, and open_count is how many GitHub counts open. cloned reports a repository
-- the sweep found among the clones, rather than pinned alone: the same on all of its rows.
CREATE TABLE security_repo_caps (
    repo_owner TEXT     NOT NULL COLLATE NOCASE CHECK (repo_owner <> ''),
    repo_name  TEXT     NOT NULL COLLATE NOCASE CHECK (repo_name <> ''),
    list       TEXT     NOT NULL CHECK (list IN ('dependabot', 'code-scanning', 'secret-scanning', 'generic-secrets')),
    capability TEXT     NOT NULL DEFAULT 'unknown' CHECK (capability IN ('enabled', 'disabled', 'unknown')),
    checked_at DATETIME,
    etag       TEXT     NOT NULL DEFAULT '',
    read       TEXT     NOT NULL DEFAULT 'unread'
        CHECK (read IN ('unread', 'listed', 'disabled', 'refused', 'not-found', 'needs-scope', 'failed')),
    read_at    DATETIME,
    first_listed_at DATETIME,
    problem    TEXT     NOT NULL DEFAULT '',
    scopes     TEXT     NOT NULL DEFAULT '[]' CHECK (json_valid(scopes) AND json_type(scopes) = 'array'),
    truncated  BOOLEAN  NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
    open_count INTEGER  NOT NULL DEFAULT 0 CHECK (open_count >= 0),
    cloned     BOOLEAN  NOT NULL DEFAULT 0 CHECK (cloned IN (0, 1)),
    PRIMARY KEY (repo_owner, repo_name, list)
);

-- A fix launched for an alert: a coding agent's session on a repository in a fresh task
-- worktree, on task_branch, whose pull request the sweep reads with the repository's
-- Dependabot alerts (the newest from that branch). kind and group_key are its card's, as
-- security_alerts holds them, and alert_number the alert of a secret's card, whose card is
-- the alert itself, 0 for the others. worktree is the task worktree's folder, '' when it
-- isn't known, and launched_at when the launch started.
--
-- pr_number is the fix's pull request once the sweep found it (0 before), pr_state its
-- state ('open', 'closed', or 'merged'; '' before), merged_at when it merged, and
-- pr_closed_at when the sweep first found it closed unmerged, NULL unless it is. closed_at
-- is when the fix was resolved: its alerts closed, or its branch's newest pull request stayed
-- closed unmerged for a day. The sweep then stops asking about its branch.
CREATE TABLE security_fixes (
    id           INTEGER  PRIMARY KEY,
    kind         TEXT     NOT NULL CHECK (kind IN ('dependabot', 'code-scanning', 'secret-scanning')),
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
    UNIQUE (repo_owner, repo_name, task_branch),
    CHECK ((pr_state = 'closed') = (pr_closed_at IS NOT NULL))
);

-- A pull request related to an alert that the app saw merge: through the inbox (its merge,
-- the review sheet's, or a read that found it merged) or a sweep's own read. Its row shows
-- the alert waiting for GitHub from the merge until the alert closes, and says so a day on;
-- a pull request that bumped the package and left the inbox with its merge is known only
-- here. number is its number in the repository, merged_at GitHub's time for the merge (NULL
-- when not known), and seen_at when the app learned of it. pull is what the row says of it
-- (how it relates, its title and page, the version it bumps to), a JSON object, and cards
-- the keys of the cards it relates to, a JSON array of strings. A merge is forgotten once no
-- card it relates to has an alert open on its repository.
CREATE TABLE security_merges (
    repo_owner TEXT     NOT NULL COLLATE NOCASE CHECK (repo_owner <> ''),
    repo_name  TEXT     NOT NULL COLLATE NOCASE CHECK (repo_name <> ''),
    number     INTEGER  NOT NULL CHECK (number > 0),
    merged_at  DATETIME,
    seen_at    DATETIME NOT NULL,
    pull       TEXT     NOT NULL DEFAULT '{}' CHECK (json_valid(pull) AND json_type(pull) = 'object'),
    cards      TEXT     NOT NULL DEFAULT '[]' CHECK (json_valid(cards) AND json_type(cards) = 'array'),
    PRIMARY KEY (repo_owner, repo_name, number)
);

-- The user's own triage of the Security tab, on this Mac alone (GitHub never hears): a card
-- or a single alert snoozed until a time, or dismissed until the user restores it. target
-- is 'card' or 'alert'; key is the card's key (its kind and group, or a secret's alert) or
-- the alert's (its kind, repository, and number), as the secalerts package writes them.
-- Exactly one of snoozed_until and dismissed_at is set: a snooze replaces a dismissal, and
-- a dismissal a snooze. Restoring one deletes its row, and a snooze that has ended is
-- deleted by the next sweep.
--
-- alerts are, for a card, the keys of the alerts it held when it was set aside, a JSON
-- array of strings, which alone it sets aside: an alert that joins the card later brings it
-- back with it. It is [] for an alert's own row.
CREATE TABLE security_triage (
    target        TEXT     NOT NULL CHECK (target IN ('card', 'alert')),
    key           TEXT     NOT NULL CHECK (key <> ''),
    snoozed_until DATETIME,
    dismissed_at  DATETIME,
    alerts        TEXT     NOT NULL DEFAULT '[]' CHECK (json_valid(alerts) AND json_type(alerts) = 'array'),
    updated_at    DATETIME NOT NULL,
    PRIMARY KEY (target, key),
    CHECK ((snoozed_until IS NULL) <> (dismissed_at IS NULL))
);
