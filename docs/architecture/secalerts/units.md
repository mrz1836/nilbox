# Fix units

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`units.go`](../../../internal/secalerts/units.go), [`batch.go`](../../../internal/secalerts/batch.go), [`fixplan.go`](../../../internal/secalerts/fixplan.go) · See also: [cards](cards.md), [the blast radius](blast-radius.md), [semantic versions](../semver.md)

A card is the alerts one fix clears on every repository; a fix unit is the alerts one change
clears on one repository, each change once. A repository with 112 alerts may hold 79 cards but
only 24 changes: lodash's six advisories in `web/package.json` are one bump. Units are worked
out from the alerts the sweep stored, asking GitHub nothing.

## How alerts become units

`groupUnits` groups one repository's open alerts, and the rows the clones alone raise there:

| Alerts | One unit | Key |
|---|---|---|
| Dependabot | the same ecosystem, package, and manifest: one bump | `dependabot:<ecosystem>:<package>:<manifest>` |
| Code scanning | the same tool and rule, every place it points at | `code-scanning:<tool>:<rule>` |
| Secret scanning | each secret alone | `secret:<number>` |
| A row the clones alone raise | its own bump, which clears no alert of GitHub's | `clones:<GHSA ID>` |

So lodash in `web/package.json` and in `tools/package.json` are two units, whatever advisories
they share, and a code scanning rule at 14 places in 6 files is one. A key names what the unit
changes, never an alert's number (but a secret's, which is the secret), so it is the same from
one sweep to the next while the unit's alerts close and open; keys are scoped by repository.
The ecosystem is in lower case, the package and the manifest as GitHub writes them, the
manifest last, so Maven's `group:artifact` still keys one unit; the rule is the one its card's
group names (its ID, else its name). A row the clones raise where GitHub closed the advisory's
alert, its clone behind, is no unit: fetching the clone clears it, and no change does.

A `Unit` holds what it changes (`Label`: the package, the rule's ID, or the secret's type), its
alerts (`UnitAlert`: key, number, page, severity, when raised, and the advisory, its range and
patched version, or the place), their `Counts` by severity, the worst (`Severity`; a row the
clones raise has none, and takes its card's), the oldest (`OldestAt`, GitHub's time, else when
the app first saw it), and, per kind, the ecosystem, package, manifest, what it requires
(`RequirementWords`), and the scope (development when each alert is, runtime when any is); the
tool, rule, rule name, places, and files; or the secret's type and where it was found. A row the
clones raise carries its `Blast` (its key and each go.mod), and counts as a fix, never as an
alert.

Units come worst first (`compareUnits`): by their worst severity, then those that clear more
alerts, then by their counts, the worst severity's first, then by key, whatever order the alerts
are read in. "The 10 worst" are the first ten, and so is a batch's first pass.

## What the bump moves to

`patchTo` reads each advisory's first patched version through `internal/semver`, a leading `v`
aside:

- **Each reads:** `To` is the highest by precedence (pre-releases, build metadata, and Go's
  pseudo-versions as semver orders them), as written; of two spellings of one version, the
  first A to Z.
- **Any doesn't** (`1.0.post1`, `1.2`, `2024.01.15`): `AtLeast` lists each once, those that read
  first, lowest first, then the rest A to Z, and the line reads "at least each of".
- **None has one:** `NoFix`, no fix released yet, so no batch takes it.

An advisory with no patched version beside others is left out of the version and counted in
`Unpatched`: a bump to `To` leaves it open.

## What is already happening about a unit

`statedUnits` works a unit's `State` and `Context` out as a card's row is ([what each row
says](README.md#what-each-row-says)), from its own alerts alone (`buildRow`), or from the row the
clones raised (`buildRadiusRow`): Fixing while a fix's session works on one of its alerts' cards,
PR open, Dependabot's pull request open, bumped, waiting, and to do when nothing applies. A
related pull request relates to a unit only in its manifest's folder: a title that bumps a
package `in /web` is never `tools/package.json`'s, open (`bumpsIn`) or merged (a recorded
merge reads its folder from its title, `mergedPull.relatesTo`); a title that names no folder
can't tell, so it relates to every manifest.

A unit is to do (`toDo`) when the Fix dialog would tick its row (`RowState.Ticked`: to do, or
Dependabot couldn't) or it is a row the clones raise that may already be fixed
(`RowMaybeFixed`), which the dialog may tick. `Batchable` is to do, no secret, and a fix
released.

A fix is still recorded per card on a repository ([fixes launched](README.md#fixes-launched)),
so a fix of an advisory reads as Fixing on every unit of that repository that holds the
advisory, lodash's in both manifests included, until a fix records the units it took.

## A batch

`planBatch` checks the units a session is asked to take on one repository (`PlanBatch`, from
Go):

- each key once, 1 to `BatchMost` (50, the checklist's `fixlist.MaxItems`) of them;
- each open on that repository (one of another repository's is none of its);
- never a leaked secret, which is revoked and fixed alone, nor a bump with `NoFix`;
- a unit something already handles is left out, and the batch says which, each with its state
  and context (`LeftOut`); at least one must be left to do.

Each refusal is worded for the window (`uierr.New`, `ErrBadBatch`). The batch holds its units
worst first, the alerts they clear (`Alerts`; `AlertKeys` names each, and a row the clones
raise by its `Blast.Key`), and `Large` above `BatchWarnAbove` (10), which the dialog warns of.

## A repository's plan, and its units summed up

`RepoFixPlan` reads what the view is built from and returns one repository's units, each with
its alerts and state, worst first: those of its open alerts the user's triage leaves in the open
list, and the rows the clones raise there that join their card in it, Autopilot read for their
pull requests alone. `Scopes` counts the batchable units, and their alerts, in each scope the
Fix dialog offers: every one, critical and high, runtime (all but development-only), Dependabot,
and code scanning. While the switch is off the plan is empty; a repository the sweep doesn't
read has no unit.

`RepoFixPlan` and `PlanBatch` are functions taking the `Service`, as `RecordFix` is: the runtime
binds every method of the Service to the window, so a method would be bound at once.

`Unit.Summary` is a unit as a repository's card lists it (`UnitSummary`): what it changes, its
counts (`AlertCount`, `FileCount`, `Places`, `Counts`), whether the clones raised it, and its
state, never its alerts one by one.

## Tests

`units_test.go` groups each kind (two manifests, the scope, a rule across files and tools, a rule
with no ID, secrets, a row the clones raise and one behind), orders units, keeps keys while
alerts come and go, and reads every case of the version (the highest, `v`, build metadata,
pre-releases, pseudo-versions, `1.0.post1`, short versions, none). `batch_test.go` holds a batch
to each rule, the cap and the warning, "the 10 worst" as pass 1, the keys it names, and a unit's
state from its alerts' row alone. `fixplan_test.go` sweeps the redesign's example-api through an
in-process GitHub: 112 alerts (78 Dependabot, 33 code scanning, a leaked secret) make 79 cards and
24 units, 23 batchable, with each scope's counts; a unit keeps its key across two sweeps; the
plan leaves out what triage sets aside, and a batch a fix at work; and nothing while the switch
is off.
