-- 0121_security_reads: what the Security tab's Dependabot read learns of each repository
-- beyond its alerts, and every range of versions an open Go advisory covers.
--
-- The conventions are 0100_settings's. The secalerts package owns security_repo_caps and
-- security_advisories.

-- == secalerts ===========================================================================

-- What the Dependabot read, which asks every repository in the set every sweep, says of the
-- repository itself, on its 'dependabot' row (every other row keeps the defaults):
--
-- viewer_permission is the viewer's access to the repository ('admin', 'maintain', 'write',
-- 'triage', or 'read'; '' while no read has said it). GitHub shows a repository's secret
-- scanning alerts to its admins (and to the people its organization lets see them), so a
-- refused read of them where the viewer is no admin is expected, never a problem to raise.
--
-- default_oid is the default branch's newest commit on GitHub as the last listed read saw
-- it, '' for none: a clone whose origin/<default> is at it is current, any other is behind,
-- which decides what the blast radius says of a clone with no alert.
--
-- archived reports an archived repository, which the blast radius leaves out: nothing can
-- be fixed there.
ALTER TABLE security_repo_caps ADD COLUMN viewer_permission TEXT NOT NULL DEFAULT ''
    CHECK (viewer_permission IN ('', 'admin', 'maintain', 'write', 'triage', 'read'));
ALTER TABLE security_repo_caps ADD COLUMN default_oid TEXT NOT NULL DEFAULT '';
ALTER TABLE security_repo_caps ADD COLUMN archived BOOLEAN NOT NULL DEFAULT 0 CHECK (archived IN (0, 1));

-- Every range of versions an open Go advisory covers, as GitHub lists its vulnerabilities in
-- Go's ecosystem, by its GHSA ID: more than the alerts held may name (one range per line of
-- releases, say), which the blast radius matches each clone against. ranges is a JSON array
-- of objects (package, vulnerableRange, patchedVersion); found reports an advisory GitHub
-- knows, and truncated one with more ranges than were read. read_at is when it was read: an
-- advisory is read when it first appears, and again on Check now, and forgotten once no
-- alert stored names it.
CREATE TABLE security_advisories (
    ghsa      TEXT     PRIMARY KEY CHECK (ghsa <> ''),
    found     BOOLEAN  NOT NULL DEFAULT 0 CHECK (found IN (0, 1)),
    ranges    TEXT     NOT NULL DEFAULT '[]' CHECK (json_valid(ranges) AND json_type(ranges) = 'array'),
    truncated BOOLEAN  NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
    read_at   DATETIME NOT NULL
);
