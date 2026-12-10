-- 0132_session_terminal_ref: where a session's tab is, in a terminal that hosts launches.
--
-- The conventions are 0100_settings's. The sessions package owns agent_sessions.

-- == agent_sessions ======================================================================

-- A terminal that hosts launches itself (Pane) says where it opened a session's tab, as
-- "<pane ID>/<tab ID>", and the ledger records it, so a launch on the same folder again can
-- find the pane even after the pane was archived, and Show in terminal can open the exact
-- tab. Only that terminal's driver reads or writes its form. It is '' for every other
-- terminal, for a tab the host never confirmed, for a session the user resumed outside the
-- app, and for every session recorded before this.
ALTER TABLE agent_sessions ADD COLUMN terminal_ref TEXT NOT NULL DEFAULT '';
