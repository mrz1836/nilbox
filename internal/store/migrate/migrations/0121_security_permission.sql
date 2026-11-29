-- 0121_security_permission: the viewer's access to each repository the Security tab reads.
--
-- The conventions are 0100_settings's. The secalerts package owns security_repo_caps.

-- == secalerts ===========================================================================

-- GitHub shows a repository's secret scanning alerts to its admins (and to the people its
-- organization lets see them), so a refused read of them on a repository the viewer only
-- reads or writes is expected, not a problem to raise.
--
-- viewer_permission is the viewer's access to the repository, as the last Dependabot read
-- that resolved it said ('admin', 'maintain', 'write', 'triage', or 'read'), on the
-- repository's 'dependabot' row; '' while no read has said it, and on every other row.
ALTER TABLE security_repo_caps ADD COLUMN viewer_permission TEXT NOT NULL DEFAULT ''
    CHECK (viewer_permission IN ('', 'admin', 'maintain', 'write', 'triage', 'read'));
