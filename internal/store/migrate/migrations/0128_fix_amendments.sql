-- 0128_fix_amendments: what a fix pass's agent adds to the pull request's description.
--
-- The conventions are 0100_settings's. The fixes package owns fix_passes.

-- == fixes ===============================================================================

-- amendments is what the agent last wrote under fixlist.AmendMarker, below its list: lines
-- that correct or complete the pull request's description, a JSON array of strings, which
-- the app adds to its own section at the end of the description, under the author's text and
-- never in place of it. '[]', as every row stored before this holds, for none.
--
-- list_items' objects carry each issue's severity too, since the build before this one:
-- '' unrated, 'blocking', or 'minor', which an issue left for the author is rated. It needs
-- no column of its own; a row stored before reads as unrated.
ALTER TABLE fix_passes
    ADD COLUMN amendments TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(amendments) AND json_type(amendments) = 'array');
