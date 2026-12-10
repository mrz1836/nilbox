-- 0133_session_start_by: until when a session a host's script starts may still show up.
--
-- The conventions are 0100_settings's. The sessions package owns agent_sessions.

-- == agent_sessions ======================================================================

-- A terminal that hosts launches itself (Pane) types a launch's command only once it has
-- opened the tab, which may be well after the launch, and the script then starts its agent
-- up to its own deadline. The ledger records that deadline, so following the session keeps
-- waiting for an agent that can still start rather than ending it once the agent's usual
-- grace after the launch has passed. It is NULL for every other launch, and for every
-- session recorded before this.
ALTER TABLE agent_sessions ADD COLUMN start_by DATETIME;
