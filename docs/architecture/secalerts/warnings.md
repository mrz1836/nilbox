# What can't be read, and hiding it

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`status.go`](../../../internal/secalerts/status.go), [`warnings.go`](../../../internal/secalerts/warnings.go) · Guide: [Security alerts](../../guide/security-alerts.md#what-cant-be-read) · See also: [The security reads](../budget-and-github.md#security-alerts), [the Security tab](../frontend/security-tab.md)

The status says what the sweeps couldn't read, never as clean (`Status.Unreadable`, `Scopes`).
Two things keep that from becoming noise the user can do nothing about.

## Where only admins see secret scanning

GitHub shows a repository's secret scanning alerts to its admins (and to the people its
organization lets see them, such as security managers), and answers anyone else's read with a
404 or a 403, which the client reads as refused. So the Dependabot read, which asks every
repository in the set every sweep, also asks the viewer's access to it (`viewerPermission` on the
repository's fragment: [The security reads](../budget-and-github.md#security-alerts)), and
`dependabotCap` keeps it on the repository's Dependabot row (`security_repo_caps.viewer_permission`,
migration `0121_security_reads.sql`, `Permission`: `admin`, `maintain`, `write`, `triage`,
`read`, or unknown, `permissionOf` mapping GitHub's word, anything else unknown) whenever a read
says it: a listed read, and one whose alerts alone GitHub refused, which still names the access.
A read of a repository GitHub couldn't resolve, or refused whole, says nothing of it, and keeps
the last access read.

A secret scanning list, the default one or the generic secrets', whose last read was refused on
a repository whose access is known and isn't `admin` (`adminOnly`) is then expected: the status
lists it apart (`Status.AdminOnly`), never among `Unreadable`, so the page raises no warning for
it, and every row of that repository says so (`Row.AdminOnly`, the generic secrets' only while
their switch is on), while `ListStatus.Unreadable` still counts it: what is open there isn't
known, and is never read as none. Its read keeps the one-day backoff of any refused read
(`RefusedFor`) rather than being skipped, since someone who isn't an admin may be let see the
alerts. A repository whose access no read said, an admin's refusal, a refusal for want of a
scope, and code scanning (whose alerts GitHub shows to anyone with write access, so another rule
than secret scanning's) all stay warnings.

## Hiding a warning

The lists only admins see hide the same way: their keys (`Unreadable.Key`) are among the
current ones (`currentWarnings`), so the window's one line of them hides by its every key, each
`AdminOnly` marked `Hidden`, and shows again once a repository joins the set; they never count in
`Status.Hidden`, that line being a note, not a warning.

Each warning has a key made of everything it says (`Unreadable.Key`: its repository, list, how
the read went, and GitHub's words; `ScopeProblem.Key`: its kind, scopes, command, and words;
`warningKey`, a kind's prefix and half a SHA-256 in hex), so a warning whose state or words
change has another key. The bound `SetWarningsHidden(ctx, keys, hidden)` hides those keys on this
Mac, or shows them again, and returns the status, each warning marked `Hidden` and counted in
`Status.Hidden`: it writes the keys kept under `security.view.hiddenWarnings` (`KeyHiddenWarnings`,
a list of strings, which secalerts alone writes, as it writes the tab's order) and reads them back
in one transaction (`keepHidden`), keeping only the keys of warnings raised now; a key that isn't
a warning's, or more than `MaxWarningKeys` (20,000) at once, is refused (`ErrBadWarning`), and so
is any while sample alerts stand in (`ErrSampleWarning`: the warnings are the samples', the keys
the user's, so the window's × hides a sample's notice in the window alone, until it reloads);
nothing is stored. The window offers no Show: a hidden notice comes back on its own once what it
says changes, and Settings → Security always lists everything the last sweep couldn't read,
hidden or not, each one the user hid marked so (`hidden: false`, which shows keys again, is left
for a caller that asks). Each full or timed sweep forgets the keys of the
warnings no longer raised (`forgetHidden`), so a list that read and then failed the same way
shows its warning again; the generic secrets' lists, read no more while their switch is off,
keep their last read's warnings meanwhile (`currentWarnings` counts them either way), so turning
the switch off forgets none of their keys; a source standing in forgets none, the keys being the
user's. Hidden keys that can't be read are logged, and every warning shows. GitHub never hears.

## Tests

`warnings_test.go` maps every access, keeps it on the Dependabot row across a repository GitHub
couldn't resolve and a read it refused whole (and reads it from one whose alerts alone it
refused), tells an admin's, a writer's, a reader's, and an unknown access's secret
scanning refusal apart (and code scanning's), shows a row's `AdminOnly`, hides a warning across a
restart and shows it again once its list read and failed again or GitHub's words changed, hides
the scope warning and shows them all again, shows more than a triage's 500 at once, keeps the
generic secrets' keys while their switch is off, refuses hiding while samples stand in, hides
the lists only admins see until a repository joins them, and refuses what isn't a key;
`internal/github`'s
`TestSecurityAlertsReadTheViewersAccessWhateverTheAlertsSay` reads the access from each kind of
answer.
