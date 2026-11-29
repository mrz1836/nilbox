-- 0123_checks_rollup: GitHub's own overall check result, beside the one a card shows.
--
-- The conventions are 0100_settings's. The inbox owns every column here.

-- == item_details ========================================================================

-- When a workflow sets `concurrency: cancel-in-progress`, a newer run of it on the same
-- commit cancels the older one, whose canceled check runs stay on the commit, and GitHub's
-- rollup fails over them (its state reads FAILURE). Such a run never ran to a verdict, so a
-- card counts those check runs as skipped, and checks_state takes the state the other
-- checks give: SUCCESS, PENDING, or EXPECTED where nothing else failed.
--
-- checks_rollup is GitHub's own state (statusCheckRollup's: 'SUCCESS', 'FAILURE', 'ERROR',
-- 'PENDING', or 'EXPECTED', '' with no checks), which is all a routine's watched search
-- reads of a pull request's checks: the watch pass compares it with this column, never with
-- checks_state, to tell whether the checks moved since, so a card whose two states differ
-- isn't read again on every pass. Every row stored before this held GitHub's state in
-- checks_state, which this copies.
ALTER TABLE item_details ADD COLUMN checks_rollup TEXT NOT NULL DEFAULT '';

UPDATE item_details SET checks_rollup = checks_state;
