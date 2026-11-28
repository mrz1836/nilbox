-- 0120_notification_cards: the Security tab's card a notification of one of its kinds is
-- about.
--
-- The conventions are 0100_settings's. The notify package owns notifications.

-- == notify ==============================================================================

-- A notification of one of the Security tab's kinds (a newly leaked secret, a new critical
-- or high alert, alerts a first read found open, a fix whose alerts closed) opens its card in
-- the tab, and a card is found by its key, never by a page of GitHub's: a summed-up one names
-- no page at all.
--
-- security_card is the key of the one card it is about, as secalerts names cards
-- (kind:group, or a secret's alert key), checked in Go. It is '' for one that sums up the
-- alerts of many cards, which opens the tab itself, for every other kind of notification,
-- and for every notification recorded before this, which the window still finds by the
-- page it names.
ALTER TABLE notifications ADD COLUMN security_card TEXT NOT NULL DEFAULT '';
