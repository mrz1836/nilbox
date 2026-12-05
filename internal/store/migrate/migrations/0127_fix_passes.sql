-- 0127_fix_passes: the fix passes the app follows, each a launch of a fix prompt on a pull
-- request, whose agent fixes what it finds rather than asking the author to.
--
-- The conventions are 0100_settings's. The fixes package owns fix_passes.

-- == fixes ===============================================================================

-- One fix pass, under the ID the app minted for the session its launch started (the
-- launch's agent_sessions.id), one row per launch. follow_id is the session the pass is
-- followed through now: the launch's, then each session that resumes it. item_id is the
-- inbox's item, with no foreign key, as agent_sessions has none, so a pass outlives its
-- card; owner, name, and number name the pull request all the same.
--
-- tell is how the pass may tell the pull request's author on GitHub: 'auto' when the user
-- asked at launch, so the app posts its comment and writes its section once the agent
-- starts fixing; 'ask' when only a click of the user's may; and 'never' for a pass that
-- couldn't push (a launch that only plans), or on a bot's pull request or the user's own.
-- launch_head is the pull request's head commit the launch started at, and worktree the
-- folder its session runs in, where the app reads which commits the agent made.
--
-- list_items is the agent's list as it last showed it, a JSON array of {text, done, commit,
-- forAuthor} objects, in Go's own shape, and listed what it last showed: '' for no list
-- yet, 'items', or 'nothing' to fix, at listed_at. seen_message is the start of the
-- session's last message the app last read in full, at read_at, so a message is read once.
-- pushed reports that every commit the agent made is on the pull request's branch on
-- GitHub, as the app last worked it out.
--
-- comment_id and comment_url are the comment the app posted to tell the author, at
-- commented_at; 0, '', and NULL before one. section is what the app knows of its section in
-- the description: '' before it wrote one, 'written', 'removed' once the author took it out,
-- or 'damaged' once its markers no longer read as one section; the app writes no more once
-- it is removed or damaged. written is the section as the app last wrote it, at written_at.
-- problem is why the last write failed, '' once one succeeds, and retry_at when the app
-- tries it again on its own: NULL for a refusal trying again won't change, which only the
-- user's click tries again.
--
-- launched_at is when the launch started it, ended_at when its session last ended, NULL
-- while one runs, and closed_at when the app stopped following it: a later pass on the same
-- pull request, or a day after its session ended with no resume.
CREATE TABLE fix_passes (
    session_id   TEXT     NOT NULL PRIMARY KEY CHECK (session_id <> ''),
    follow_id    TEXT     NOT NULL CHECK (follow_id <> ''),
    item_id      INTEGER  NOT NULL CHECK (item_id > 0),
    owner        TEXT     NOT NULL COLLATE NOCASE CHECK (owner <> ''),
    name         TEXT     NOT NULL COLLATE NOCASE CHECK (name <> ''),
    number       INTEGER  NOT NULL CHECK (number > 0),
    tell         TEXT     NOT NULL CHECK (tell IN ('auto', 'ask', 'never')),
    launch_head  TEXT     NOT NULL DEFAULT '',
    worktree     TEXT     NOT NULL DEFAULT '',
    list_items   TEXT     NOT NULL DEFAULT '[]' CHECK (json_valid(list_items) AND json_type(list_items) = 'array'),
    listed       TEXT     NOT NULL DEFAULT '' CHECK (listed IN ('', 'items', 'nothing')),
    listed_at    DATETIME,
    seen_message TEXT     NOT NULL DEFAULT '',
    read_at      DATETIME,
    pushed       BOOLEAN  NOT NULL DEFAULT 0 CHECK (pushed IN (0, 1)),
    comment_id   INTEGER  NOT NULL DEFAULT 0 CHECK (comment_id >= 0),
    comment_url  TEXT     NOT NULL DEFAULT '',
    commented_at DATETIME,
    section      TEXT     NOT NULL DEFAULT '' CHECK (section IN ('', 'written', 'removed', 'damaged')),
    written      TEXT     NOT NULL DEFAULT '',
    written_at   DATETIME,
    problem      TEXT     NOT NULL DEFAULT '',
    retry_at     DATETIME,
    launched_at  DATETIME NOT NULL,
    ended_at     DATETIME,
    closed_at    DATETIME
);

CREATE INDEX fix_passes_item ON fix_passes (item_id, launched_at);

CREATE INDEX fix_passes_open ON fix_passes (launched_at) WHERE closed_at IS NULL;
