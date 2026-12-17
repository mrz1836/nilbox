# The blast radius

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`radius.go`](../../../internal/secalerts/radius.go), [`advisories.go`](../../../internal/secalerts/advisories.go) · Guide: [Security alerts](../../guide/security-alerts.md#other-clones-that-require-it) · See also: [Go requirements](../manifests.md#go-requirements), [ranges](../semver.md)

An advisory lands on the repositories GitHub raises it on; the blast radius (`radius.go`) finds
the user's other clones that require its module at a version it covers, from the clones alone,
asking GitHub only for the advisory's own ranges, once. Go first: only a Dependabot card with an
alert of GitHub's `GO` ecosystem has one.

**The advisory's ranges.** An alert names the one range its manifest is in, and an advisory
GitHub lists per line of releases covers more (golang.org/x/net below 0.31.0, and its v2 below
2.0.4, say), so before it reads the clones (`readRadius`), a sweep reads every open Go
advisory's vulnerable ranges (`readAdvisories`, `GitHub.AdvisoryRanges`, core's adapter over
`(*github.Client).AdvisoryRanges`): each advisory under an alias of its own, at most 50 a query,
so many cost one request (purpose `security-dependabot`, the query in
[budget-and-github](../budget-and-github/README.md)). It asks only of advisories not yet kept, and of
every one on a full sweep (Check now); a read that fails is logged, and what is kept stands.
`security_advisories` (migration `0121_security_reads.sql`) keeps each advisory's ranges in Go's
ecosystem (each a package, a range, and its first patched version), whether GitHub knows it, and
whether it covers more than the 25 ranges read; it is forgotten once no alert stored names it
(`PruneAdvisories`). A clone is matched against every range kept for the package and every one
its alerts, open or closed, name; while the advisory's list isn't known whole (never read,
unknown to GitHub, or cut short, `Card.Blast.RangesPartial`), a clone matching none is checked
but never taken for clean, so no fix resolves on it.

**The read.** A full or timed sweep that finds a Go advisory open on a repository it reads, once
its other reads are done (`readRadius`), asks its `Manifests` (core's `secalertsManifests` over
`manifests.GoRequirements`) for every clone's `go.mod` requirements: the Deps page's own read of
the clones, at origin's default branch as each clone last fetched it, through gitread's
allowlist ([internal/manifests](../manifests.md#go-requirements)). A read under `FreshFor` (five
minutes) old, from the same locations and rules, is served as it is, running no git; any other
is read again, the Deps page's read with it, at one rev-parse or two for a clone whose commit is
unchanged (plus `localrepos`' remote lookup, one `git config` a clone) and a tree, a blob, and a
log for each module of one whose commit moved; on about a hundred clones that is about 200 to
300 git processes a sweep (every 30 minutes by default) while a Go advisory is open, and none
while none is. The read is kept in memory alone (`Service.radius`), never stored; a read that
fails is logged and the last one stands; a sweep that finds no Go advisory open keeps none; a
re-read after a merge never reads the clones. Each view, the chips, and `OpenAlert` work the rows
out from the kept read (`radiusOf`), reading the closed alerts and what the sweep knows of the
repositories and the advisories kept (three queries), running nothing, so no path a view takes
runs git.

**The rows.** For each Go advisory open (its card), every repository in the set (its
`security_repo_caps` Dependabot row) with no alert of it open is checked through its clones
(`check`): each of their `go.mod` files read whole, but those in a folder the go command ignores
(`testdata`, `vendor`, or a name starting with `_` or `.`, at any depth; `examples` and
`fixtures` are built), is searched for the requirement that provides each package the advisory
covers (`providing`: the module itself, or the longest module whose path starts the package's at
a path element, never another major version, as the go command resolves one), and its version,
as the build uses it, is matched against each of that package's ranges with `internal/semver`
(`InRange`, [internal/semver](../semver.md)). A clone that requires a version a range covers is
**current** when its `origin/<default>` commit (`GoClone.Commit`) is the default branch's newest
commit GitHub's last listed Dependabot read saw (`security_repo_caps.default_oid`, on the
Dependabot row), and **behind** otherwise, either commit unknown included. Then:

| Alerts there, and the clone | Row (`Blast.Alerts`, `Blast.Current`) | State |
| --- | --- | --- |
| On, no alert, current | **No alert yet, but the clone requires 0.30.0** | `todo`: ticked, asks |
| On, no alert, behind | **Clone behind GitHub** · **GitHub shows no alert, so it may already be fixed** | `maybe-fixed`: unticked but tickable, never asks |
| Off | **Dependabot alerts are off here, but the clone requires 0.30.0**, and **· clone behind GitHub** when it is | `todo` |
| Not said (`unknown`) | **Dependabot alerts may be off here, but the clone requires 0.30.0**, the same way | `todo` |
| Closed on GitHub, behind | **Fixed on GitHub** · **Your clone is behind** | `behind`: never ticked, never asks |
| Closed on GitHub, current | none: GitHub's decision (a dismissal, say) stands | |

A row is `Row.Blast` (its key, what was read, whether it is current, whether alerts are on, and
each `go.mod` that requires such a version, the shallowest first, with its module, version,
`// indirect`, range, and first patched version), `Alerts` empty, its severity the advisory's
worst, its `Read`, `Problem`, and `Truncated` its Dependabot row's, and its state what is
happening about the advisory there first (a fix of it, a related pull request), then
`maybe-fixed` where it applies, then the card's triage, `todo` otherwise; `todo` counts toward
the badge's mark and the menu bar unless low, like any other row. A closed alert stays stored past
`ClosedKept`, and is read past `ClosedRead` (`ListClosedAlertsRead`), while its advisory is open on
some repository (`PruneClosedAlerts`), so a row never
flips from fixed on GitHub to no alert a month on. Left out, never guessed, with the card saying
so (`Card.Blast`, with how many were checked, `Checked`, when they were read, and the first range
that can't be read, `RangeProblem`):

- a repository with no clone (`Uncloned`), and an archived one (`Archived`, from
  `security_repo_caps.archived`, kept on the Dependabot row): nothing can be fixed there;
- one whose clone couldn't be read, was read at HEAD (it has no `origin/<default>`), has more
  `go.mod` files than the read takes (`GoClone.Truncated`), with none found requiring such a
  version, or holds a `go.mod` that couldn't be read or a requirement of the package whose
  version isn't plain text, the `go.mod` alone can't tell, or whose range can't be read
  (`Unread`); such a clone is never clean either;
- one whose clone requires such a version, with no alert of it, where the Dependabot read wasn't
  listed whole (refused, not found, cut short, or answered in part; one with the alerts off is
  whole), since no alert there says nothing (`Unread`).

The radius is worked out per advisory (`radius`, keyed by GHSA ID), and its rows join the card
of the package each clone requires below the fix (`byCard`; with one package, the card of the
advisory's newest open alert, `cardRadius.key`): one row per repository with no row of alerts
on that card, for every advisory its clone is raised by, keyed by the one whose fix is the
furthest and listing each (`Blast.Advisories`), each go.mod once with the furthest fix it needs,
and what the card says of the clones checked joined across its advisories, each repository
counted once (`mergedBlast`, [package cards](cards.md#cards)). A repository with an alert of
the package keeps its alerts' row, what its clone alone raises of the package's other
advisories named on it (`Row.Raised`) and in its [fix unit](units.md) (`Unit.Clones`). An
advisory's rows join their card in the place its own triage puts that advisory's alerts while
that place holds them, else the open list, else the first that holds them (`radiusPlace`, per
card and advisory), so snoozing a card snoozes them too and none brings a card back alone; in the
Repo and Org orders each is a card of its own, with no `Card.Blast`. They relate as an open
alert does (`radiusAlerts`): a fix of one, by its branch,
and an inbox pull request that bumps the package past the range, both on the rows and in the
chips. No notice ever names one, since none is an alert a sweep found.

**A fix of one.** A row with no alert of its own is named by its own key, the advisory on the
repository (`Blast.Key`, `blastKey`: `dependabot:<owner/name>@<GHSA>`), which the Fix dialog sends
as `RepoLaunchRequest.Alert` in place of an alert's (a batch names it among its `Alerts`, and
claims it by its advisory, [batches and their claims](claims.md#the-tables)): `OpenAlert` reads it (`openBlast`) as the
row while it stands, a stand-in alert numbered 0 with the clone's `go.mod` for `ManifestPath`,
its requirement for `Requirements` (`= 0.30.0`), and the advisory's page for `URL`, the advisory
as the row's range has it, `NoAlert`, and `Sample` while a source stands in; `Found` is false
for a row behind, a repository with the alert open, one past the range or with no clone, and
anything while the switch is off, so the launcher's refusals (the tab off, another repository,
a sample) are the alert's. A row that may already be fixed is found, so the user may tick it.
Core's `promptAlert` carries `NoAlert` to the prompt (`prompts.Alert.NoAlert`), and **Fix
security alert** then says GitHub shows no Dependabot alert of the advisory on the repository
(its alerts off, or not raised yet), that the clone's `go.mod` requires a version it covers,
links the advisory, has the agent check the default branch still requires such a version
before it changes anything, and never says an alert will close. `RecordFix` reads the key too, and records the advisory's fix on the repository
(kind `dependabot`, the GHSA, alert 0), an alert of which must be stored on some repository
(`ErrUnknownAlert` otherwise), so the row finds it as an alert's row finds its own: its session
in the task worktree, its pull request from the task branch (which the sweep's query asks about
on every repository in the set, alerts on or off), its merge (**#41 merged**, and **It clears once
your clone has fetched it**, the window says), and then nothing once the clone, fetched, requires a
version past the range. Such a fix, with no alert of its advisory stored on its repository, is
resolved by the sweep that reads the clones (`resolveRadiusFixes`) once a read of its
repository's clones, each read whole, finds none requiring a version the advisory covers, or
once the advisory's alerts, stored elsewhere, are open on no repository the sweep reads; as any
fix, also once its pull request stayed closed unmerged a day. Should GitHub raise the alert there
meanwhile, the fix is that alert's, resolved as its own.
