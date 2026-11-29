-- 0122_security_fix_checks: where a fix's pull request stands, as the Security tab's
-- Dependabot read last read it from the fix's branch.
--
-- The conventions are 0100_settings's. The secalerts package owns security_fixes.

-- == secalerts ===========================================================================

-- pr_checks is GitHub's overall result of the checks on the pull request's head commit
-- (statusCheckRollup's state: 'SUCCESS', 'FAILURE', 'ERROR', 'PENDING', or 'EXPECTED'), and
-- pr_review its review decision ('APPROVED', 'CHANGES_REQUESTED', or 'REVIEW_REQUIRED'),
-- each '' for none or before the read found the pull request. A row shows them while the
-- inbox doesn't hold the pull request; the inbox's own read is newer once it does.
ALTER TABLE security_fixes ADD COLUMN pr_checks TEXT NOT NULL DEFAULT '';
ALTER TABLE security_fixes ADD COLUMN pr_review TEXT NOT NULL DEFAULT '';
