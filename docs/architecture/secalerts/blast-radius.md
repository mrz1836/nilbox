# The blast radius

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`radius.go`](../../../internal/secalerts/radius.go) · See also: [Go requirements](../manifests.md#go-requirements), [ranges](../semver.md)

An advisory lands on the repositories GitHub raises it on; the blast radius (`radius.go`) finds
the user's other clones that require its module at a version it covers, from the clones alone,
asking GitHub nothing. Go first: only a Dependabot card with an alert of GitHub's `GO` ecosystem
has one.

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
repositories (two queries), running nothing, so no path a view takes runs git.

**The rows.** For each Go advisory open (its card), every repository in the set (its
`security_repo_caps` Dependabot row) with no alert of it open is checked through its clones
(`check`): each of their `go.mod` files read whole is searched for the requirement that provides
each package the advisory's alerts, open or closed, name (`providing`: the module itself, or the
longest module whose path starts the package's at a path element, never another major version,
as the go command resolves one), and its version, as the build uses it, is matched against that
package's range with `internal/semver` (`InRange`, [internal/semver](../semver.md)). Then:

- one that requires a version a range covers, with no alert of the advisory stored there, gets a
  row **No alert, but the clone requires 0.30.0** (Dependabot's alerts off there, or GitHub not
  raising it yet): `Row.Blast` (its key, what was read, and each `go.mod` that does, the
  shallowest first, with its module, version, `// indirect`, range, and first patched
  version), `Alerts` empty, its severity the advisory's worst, its `Read` and `Problem` its
  Dependabot row's, and its state what is happening about the advisory there (a fix of it, a
  related pull request, the card's triage), `todo` otherwise: ticked, and counting toward the
  badge and the menu bar unless low, like any other;
- one whose alert of the advisory GitHub closed (kept `ClosedKept`), its clone still requiring
  such a version, is `behind`: **Fixed on GitHub · your clone is behind**, never ticked, never
  asking;
- a repository with no clone (`Card.Blast.Uncloned`), and one whose clone couldn't be read, was
  read at HEAD (it has no `origin/<default>`), or holds a `go.mod` that couldn't be read or a
  requirement of the package whose version the `go.mod` alone can't tell or whose range can't be
  read (`Unread`), is left out, never guessed, and the card says so (`Card.Blast`, with how many
  were checked, `Checked`, when they were read, and the first range that can't be read,
  `RangeProblem`).

The rows join their card in the place its own triage puts it while that place holds it, else
the open list, else the first that holds it (`radiusPlace`), so snoozing a card snoozes them too
and none brings a card back alone; in the Repo and Org orders each is a card of its own, with no
`Card.Blast`. They relate as an open alert does (`radiusAlerts`): a fix of one, by its branch,
and an inbox pull request that bumps the package past the range, both on the rows and in the
chips. No notice ever names one, since none is an alert a sweep found.

**A fix of one.** A row with no alert of its own is named by its own key, the advisory on the
repository (`Blast.Key`, `blastKey`: `dependabot:<owner/name>@<GHSA>`), which the Fix dialog sends
as `RepoLaunchRequest.Alert` in place of an alert's: `OpenAlert` reads it (`openBlast`) as the
row while it stands, a stand-in alert numbered 0 with the clone's `go.mod` for `ManifestPath`,
its requirement for `Requirements` (`= 0.30.0`), and the advisory's page for `URL`, the advisory
as the row's range has it, and `Sample` while a source stands in; `Found` is false for a row
behind, a repository with the alert open, one past the range or with no clone, and anything
while the switch is off, so the launcher's refusals (the tab off, another repository, a sample)
are the alert's. `RecordFix` reads the key too, and records the advisory's fix on the repository
(kind `dependabot`, the GHSA, alert 0), an alert of which must be stored on some repository
(`ErrUnknownAlert` otherwise), so the row finds it as an alert's row finds its own: its session
in the task worktree, its pull request from the task branch (which the sweep's query asks about
on every repository in the set, alerts on or off), its merge (**#41 merged · clears once your
clone has fetched it**, the window says), and then nothing once the clone, fetched, requires a
version past the range. Such a fix, with no alert of its advisory stored on its repository, is
resolved by the sweep that reads the clones (`resolveRadiusFixes`) once a read of its
repository's clones, each read whole, finds none requiring a version the advisory covers, or
once the advisory's alerts, stored elsewhere, are open on no repository the sweep reads; as any
fix, also once its pull request stayed closed unmerged a day. Should GitHub raise the alert there
meanwhile, the fix is that alert's, resolved as its own.
