# Fix units

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`units.go`](../../../internal/secalerts/units.go), [`unitstate.go`](../../../internal/secalerts/unitstate.go), [`ecosystems.go`](../../../internal/secalerts/ecosystems.go), [`lockfiles.go`](../../../internal/secalerts/lockfiles.go), [`batch.go`](../../../internal/secalerts/batch.go), [`fixplan.go`](../../../internal/secalerts/fixplan.go) · See also: [cards](cards.md), [the blast radius](blast-radius.md), [semantic versions](../semver.md)

A card is the alerts one fix clears on every repository; a fix unit is the alerts one change
clears on one repository, each change once. A repository with 112 alerts may hold 24 changes:
lodash's six advisories in `web/package.json` are one bump, and the same six in
`tools/package.json` another, though one card, lodash's, holds both. Units are worked out from
the alerts the sweep stored, asking GitHub nothing.

## How alerts become units

`groupUnits` groups one repository's open alerts, and the rows the clones alone raise there
(`groupUnitsWith`, given the .NET projects that fold NuGet's lockfile):

| Alerts | One unit | Key |
|---|---|---|
| Dependabot | the same ecosystem, package, and manifest (its lockfile folded in): one bump | `dependabot:<ecosystem>:<package>:<manifest>` |
| Code scanning | the same tool and rule, every place it points at | `code-scanning:<tool>:<rule>` |
| Secret scanning | each secret alone | `secret:<number>` |
| A row the clones alone raise | joins the Dependabot unit of its package in its go.mod, or makes one, keyed alike | `dependabot:go:<module>:<go.mod>` |

So lodash in `web/package.json` and in `tools/package.json` are two units, whatever advisories
they share, and a code scanning rule at 14 places in 6 files is one. A key names what the unit
changes, so it is the same from one sweep to the next while the unit's alerts close and open;
keys are scoped by repository. Two keys hold an alert's number: a secret's, which is the
secret, and a code scanning rule's with neither an ID nor a name, keyed `#<number>` as its card
is (`code-scanning:<tool>:#<number>`), so each such alert is a unit of its own.

**The parts of a Dependabot key.** The ecosystem is in lower case ("" when GitHub names none).
The package is compared as its ecosystem compares names (`packageKey`): pip's normalized as PEP
503 does (`PyYAML`, `pyyaml`, and `py_yaml` are one), NuGet's, Composer's, Actions', pub's, and
Hex's in lower case, crates.io's in lower case with `_` as `-`, and npm's, Maven's, Go's,
RubyGems', and Swift's as written, since theirs tell case apart; the unit shows the newest
advisory's spelling. The manifest comes last, so Maven's `group:artifact` still keys one unit.

**A lockfile and its manifest are one unit** (`foldManifest`), keyed by the manifest's path
whether or not the manifest itself has an alert, so the key doesn't change as alerts come and
go: `package-lock.json`, `npm-shrinkwrap.json`, `yarn.lock`, `pnpm-lock.yaml`, `bun.lock`, and
`bun.lockb` are `package.json`'s; `poetry.lock`, `uv.lock`, and `pdm.lock` `pyproject.toml`'s;
`Pipfile.lock` `Pipfile`'s; `go.sum` `go.mod`'s; `Cargo.lock` `Cargo.toml`'s; `composer.lock`
`composer.json`'s; `Gemfile.lock` `Gemfile`'s and `gems.locked` `gems.rb`'s; `mix.lock`
`mix.exs`'s; `pubspec.lock` `pubspec.yaml`'s; `Package.resolved` `Package.swift`'s, each in its
own folder. NuGet's `packages.lock.json` names no project, so it is its folder's project file
(`.csproj`, `.fsproj`, `.vbproj`) when the repository's alerts name exactly one there, and
stays apart otherwise. Two manifests of one folder (`requirements.txt` and
`requirements-dev.txt`) stay two units. A unit lists every file it covers (`Manifests`).

**A row the clones raise** ([the blast radius](blast-radius.md)) joins the unit of its module
in its shallowest go.mod, as an advisory of its own (`Clones`, each with its `Blast` and the key
a fix names it by), never counted as an alert, and raises the unit's version when its patched
one is higher. With no such unit there, its rows make one, keyed as GitHub's alert there would
be. A row where GitHub closed the advisory's alert, its clone behind, is no unit: fetching the
clone clears it, and no change does.

A `Unit` holds what it changes (`Label`: the package, the rule's ID, or the secret's type), its
alerts (`UnitAlert`: key, number, page, severity, when raised, and the advisory, its range,
patched version, and manifest, or the place) and clone rows, their `Counts` by severity (alerts
alone), the worst of both (`Severity`), the oldest alert (`OldestAt`, GitHub's time, else when
the app first saw it) and its oldest critical one (`OldestCriticalAt`, [the
posture](lenses.md#the-posture)), and, per kind, the ecosystem, package, manifest, what it requires
(`RequirementWords`), and the scope (development when each alert is, runtime when any is); the
tool, rule, rule name, places, and files; or the secret's type and where it was found.

Units come worst first (`compareUnits`): by their worst severity, then those that clear more
alerts, then by their counts, the worst severity's first, then by key, whatever order the alerts
are read in. "The 10 worst" are the first ten of those a batch may take (`Batchable`), and so
is a batch's first pass.

## What the bump moves to

`patchTo` reads each advisory's first patched version, the alerts' and the clone rows',
through `internal/semver`, a leading `v` aside:

- **Each reads:** `To` is the highest by precedence (pre-releases, build metadata, and Go's
  pseudo-versions as semver orders them), as written; of two spellings of one version
  (`1.2.3`, `v1.2.3`), the first A to Z.
- **Any doesn't** (`1.0.post1`, `1.2`, `2024.01.15`): `AtLeast` is the highest of those that
  read (it covers the rest of them), then each that doesn't once, a leading `v` aside, in
  natural order (`1.9` before `1.10`), and the line reads "at least each of".
- **None has one:** `NoFix`, no fix released yet, so no batch takes it.

An advisory with no patched version beside others is left out of the version and counted in
`Unpatched`: a bump to `To` leaves it open.

## The folder a bump names

A related pull request's title may name the folder its update is in (Dependabot's *in /web*;
`internal/bump` reads *in /* as the root, `/`, and a title that names none as `""`). A bump
relates to an alert (`bumpsIn`) when the alert's manifest is in that folder: *in /* is the
root's alone, so it never bumps `tools/go.mod`. For the ecosystems whose manifests sit below the
folder Dependabot is set to (`updatesBelow`), a manifest in a folder under it is the bump's too:
Maven's (Gradle's `gradle/libs.versions.toml` and subprojects, a Maven build's modules), NuGet's
(`src/App/App.csproj` under *in /src*), pip's (`backend/requirements/prod.txt` under *in
/backend*), Rust's (a Cargo workspace's members), and Actions' (`.github/workflows/` under the
root). npm's, Go's, RubyGems', Composer's, Hex's, pub's, and Swift's are the manifest in that
folder alone. A title that names no folder can't tell, so it relates to every manifest. The
inbox's chips read the same rule.

## What is already happening about a unit

`unitState` works out what a card's row would say of a unit's alerts and clone rows together
([what each row says](rows.md#what-each-row-says)), and each thing handles the unit only when
it covers every alert the change clears (`covers`): a related pull request related to each of
them, a fix's session at work on each one's fix, a pull request every alert's Dependabot update
names. A bump of lodash to 4.17.12 covers the advisory patched there but not the one patched in
4.17.21, so the unit stays to do, the bump beside it in `Partly`; one to 4.17.21 (the unit's
`To`) covers both, and the unit reads bumped. An advisory with no fix released isn't waited
for, as no bump clears it. A package card's row is weighed by the same rule (`weigh`, `lead`),
so a unit and its row agree. A fix launched for another advisory of the package whose first
patched version reaches an alert's counts for that alert too (`reaching`), its session and its
pull request, since the bump it makes clears it, as Fix… launches a row for its furthest fix;
a fix that reaches only some leaves the unit to do. Each related
pull request is recorded under the card of the alerts it covers (`relateByCard`), a unit's
alerts all on its package's card; a merge recorded there takes each advisory on its own, by its
version, Dependabot's own pull request, or a fix of that advisory (`rowFacts.took`, [the
merges](README.md#the-tables)), so a merge of a bump to 4.17.12 never covers the advisory
patched in 4.17.21.

A unit is to do (`toDo`) when the Fix dialog would tick its row (`RowState.Ticked`: to do, or
Dependabot couldn't) or it is a unit of clone rows that may already be fixed (`RowMaybeFixed`),
which the dialog may tick. `Batchable` is to do, claimed in force by no batch (`ClaimedBy`, [claims
in force](claims.md#claims-in-force)) nor done in a batch's session (`DoneIn`, [how far a batch
has got](claims.md#how-far-a-batch-has-got)), no secret, and a fix released; `Ticked` is batchable
and ticked by default, never a clone row's that may be fixed.

A fix of one alert is recorded per advisory on a repository ([fixes
launched](rows.md#fixes-launched)), so it covers its advisory's alerts in every manifest there:
a unit whose every advisory such a fix covers reads Fixing, even one launched for the same
advisory in another manifest's unit. A batch claims the alerts of the units it took alone
([batches and their claims](claims.md)), so only those read Fixing.

## A batch

`planBatch` checks the units a session is asked to take on one repository (`PlanBatch`, from
Go):

- each key once, at least one;
- never a leaked secret, which is revoked and fixed alone, nor a bump with `NoFix`, nor a
  sample repository's (as `RecordFix` refuses one);
- a unit something already handles, and one no longer open there (closed, snoozed, or dismissed
  since the dialog opened, `Gone`), is left out, and the batch says which and why (`LeftOut`,
  each with its `Reason` in words, and its state and context);
- of what is left, 1 to `BatchMost` (50, the checklist's `fixlist.MaxItems`).

Each refusal is worded for the window (`uierr.New`, `ErrBadBatch`; `ErrSampleRepository`). The
batch holds its units worst first, the alerts they clear (`Alerts`; `AlertKeys` names each, and
each clone row by its `Blast.Key`), and `Large` above `BatchWarnAbove` (10), which the dialog
warns of.

## A repository's plan, and its units summed up

`RepoFixPlan` reads what the view is built from and returns one repository's units, each with
its alerts and state, worst first: those of its open alerts the user's triage leaves in the open
list, and the clone rows there that join their card in it, Autopilot read for their pull
requests alone. `Scopes` counts the units the dialog ticks by default (`Ticked`), and their
alerts, in each scope it offers, so "Fix N in one session" is what is ticked: every one,
critical and high, runtime (all but development-only), Dependabot, and code scanning. `Next` is
the next pass the repository offers ([passes](claims.md#passes)), and `Samples` says a source
stands in ([a source standing in](source.md)). While the switch is off the plan is empty; a repository the sweep doesn't read has no unit; a name that is
no repository's is refused (`ErrBadRepository`).

`RepoFixPlan` is a bound method, which the Fix dialog of a repository reads as it opens.
`UnitAlerts` is another, which the menu of a repository's card's line reads as it opens: the
alerts of one unit, by its key, on a repository, in one of the tab's lists (`Tab`: open,
snoozed, or dismissed), worst first, then by number, each with its page (`UnitAlert`), as the
view places them (`repoAlertsIn`, which `repoUnits` reads the Open list's with); none for a unit
no longer in the list or while the switch is off, and a name or a list that isn't one refused
(`ErrBadRepository`, `ErrBadTab`). The clones' rows raise no alert, so it groups the list's
alerts alone, keyed as the view keys them. `PlanBatch`
and `BatchOfAlerts` (a batch of the units holding the alerts a launch names) are functions taking
the `Service`, as `RecordFix` is: the runtime binds every method of the Service to the window, so
they stay out of its reach.

`Unit.Summary` is a unit as a repository's card lists it (`UnitSummary`): what it changes, the
group the card lists it under (`Group`), its counts (`AlertCount`, `CloneCount`, `FileCount`,
`Places`, `Counts`), its advisories by GHSA and CVE ID (`IDs`, its alerts' and its clone rows',
which the window's filter finds it by), its page on GitHub (`URL`, the `Unit`'s, `unitURL`: its
worst alert's, the lowest number of the worst, else the worst advisory's its clone rows raise),
which its line's name opens, and its state, never its alerts one by one, their summaries,
messages, or places, nor any other alert's page; the view adds its card by fix (`Card`), on how many other
repositories that card holds a unit (`AlsoIn`), whether it has waited a day for GitHub
(`StillWaiting`), and every pull request open about it (`Pulls`)
([repository cards](lenses.md#repository-cards)). The view groups each card's row into units as
it builds it (`groupMembers`, with its repository's .NET projects), the same units as a
repository's plan; alerts and clone rows plainly of one unit (`oneUnitWith`) are that unit as
they come, by number, never copied, and a unit a repository's card sums up is built with no
alert listed one by one (`buildUnitOf`).

## Tests

`units_test.go` groups each kind (two manifests, the scope, a rule across files and tools, a rule
with no ID or neither, secrets, clone rows joining a unit, raising its version, or alone, and one
behind), folds lockfiles, keys names by ecosystem, orders units, keeps keys while alerts come and
go, and reads every case of the version. `unitstate_test.go` holds a unit to what covers every
alert (a bump, a fix, Dependabot's pull request, a merge), weighs clone rows, and relates a pull
request only to the advisories it covers. `rows_test.go` reads the folder a bump names, by
ecosystem. `batch_test.go` holds a batch to each rule, says why it leaves each unit out, caps
what is left, and takes "the 10 worst" as pass 1. `fixplan_test.go` sweeps `secalertstest`'s
example-api (`ExampleAPIAlerts`) through an in-process GitHub: 112 alerts (78 Dependabot, 33 code
scanning, a leaked secret) make 23 cards by fix (lodash's one in two manifests) and 24 units,
23 ticked, with each scope's counts; a unit keeps its key
across two sweeps; the plan leaves out what triage sets aside, a batch a fix at work, and a
sample repository's batch; it takes the clone rows of the blast radius; and nothing while the
switch is off.
