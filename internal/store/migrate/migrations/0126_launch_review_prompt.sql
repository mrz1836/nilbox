-- 0126_launch_review_prompt: the launch defaults' prompt for a pull request the user is
-- asked to review.
--
-- The conventions are 0100_settings's. The launchdefaults package owns every column here.

-- == launch_defaults =====================================================================

-- review_prompt_id is an org's or a repository's prompt for a pull request one of its
-- members asks the user to review, set and inherited like the other situations' prompts
-- (0100_settings): the repository's, else its org's. NULL inherits, as every row stored
-- before this does. With neither set, the org's or the repository's own prompt for pull
-- requests still beats the app's for this situation, so a review prompt chosen there before
-- keeps running; that order is the launcher's, in Go.
--
-- A prompt it names cannot be deleted: the foreign key restricts it, as the other prompt
-- columns' do. launch_defaults now names prompts in seven columns, so a migration that makes
-- the prompts table again sets all seven aside first and puts them back after, as
-- 0119_alert_prompts did with six.
ALTER TABLE launch_defaults ADD COLUMN review_prompt_id INTEGER REFERENCES prompts (id) ON DELETE RESTRICT;

CREATE INDEX launch_defaults_review_prompt_id ON launch_defaults (review_prompt_id);
