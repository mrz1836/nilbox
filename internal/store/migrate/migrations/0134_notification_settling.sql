-- 0134_notification_settling: an entry the app settles itself, once what it told of is over.
--
-- The conventions are 0100_settings's. The notify package owns notifications.

-- == notify ==============================================================================

-- A notification asks something of the user (a routine's match to OK, a review, an alert to
-- fix), or tells of something that newer news overtakes (a release on GitHub, then
-- published). Once the user did it, wherever they did it, or it is over, the app marks the
-- entry read itself, which moves it from the bell to the history.
--
-- subject names what the entry is about, as its source spells it ('release:owner/name',
-- 'status:github'), checked in Go: an entry recorded about the same subject settles the
-- unread ones before it. It is '' for one that no newer entry overtakes, for one that tells
-- the end of its subject, and for every entry recorded before this.
--
-- settled_at is when the app marked a read entry read itself, NULL for one the user read.
-- On an unread entry it is when the user marked it unread again, which keeps the app from
-- ever settling it: it stays until they are done with it.
ALTER TABLE notifications ADD COLUMN subject TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN settled_at DATETIME;
