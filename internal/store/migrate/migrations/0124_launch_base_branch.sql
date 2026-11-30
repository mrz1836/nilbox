-- 0124_launch_base_branch: a repository's base branch, where its new work starts.
--
-- The conventions are 0100_settings's. The launchdefaults package owns every column here.

-- == launch_defaults =====================================================================

-- base_branch is the branch a repository's new worktrees start from, for an issue, an
-- upgrade of its dependencies, or a fix of a security alert, and that their pull requests
-- open against, such as 'develop' where work lands on an integration branch before it is
-- merged into the default one. '' uses GitHub's default branch, as every row stored before
-- this did. Only a repository's row sets it, never an org's (name ''), and the name is
-- checked in Go, as git would take it: the schema holds the text.
ALTER TABLE launch_defaults ADD COLUMN base_branch TEXT NOT NULL DEFAULT '';
