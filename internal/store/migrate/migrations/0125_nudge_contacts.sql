-- 0125_nudge_contacts: how the user reaches the people whose pull requests wait on them
-- outside GitHub, and where the user's last nudge of a pull request's author went.
--
-- The conventions are 0100_settings's. The people package owns people_contacts, and the
-- inbox owns items' new column.

-- == people_contacts =====================================================================

-- How the user reaches a person outside GitHub, which the user enters and the Nudge
-- dialog reads: one row per login, lower-cased as GitHub compares them (login_key), with
-- the login as the user last saved it. name is what the user calls them ('' when unset:
-- the window then greets them by GitHub's name for them, if the directory has one), slack
-- their name or handle on Slack, and email their address, each '' when unknown. Unlike the
-- rest of the people tables, which are a cache of what the app read on GitHub, this is the
-- user's own: nothing prunes it, a Forget of the directory keeps it, and a row goes only
-- when the user deletes it or clears every field. The checks on each field are Go's.
CREATE TABLE people_contacts (
    login_key  TEXT     PRIMARY KEY CHECK (login_key <> '' AND login_key = lower(login_key)),
    login      TEXT     NOT NULL CHECK (login <> ''),
    name       TEXT     NOT NULL DEFAULT '',
    slack      TEXT     NOT NULL DEFAULT '',
    email      TEXT     NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

-- == items ===============================================================================

-- nudged_via is where the user's last nudge of the pull request's author went, beside
-- nudged_at (0107_nudges): 'github', a comment the inbox posted, or 'slack' or 'email', a
-- message the user sent themselves from what the Nudge dialog wrote, which the inbox
-- stamps with the time they sent it. '' is a nudge from before this column, always a
-- comment on GitHub, or none.
ALTER TABLE items ADD COLUMN nudged_via TEXT NOT NULL DEFAULT ''
    CHECK (nudged_via IN ('', 'github', 'slack', 'email'));
