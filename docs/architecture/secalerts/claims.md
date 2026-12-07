# Batches and their claims

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`claims.go`](../../../internal/secalerts/claims.go), [`batchrecord.go`](../../../internal/secalerts/batchrecord.go), [`batchfollow.go`](../../../internal/secalerts/batchfollow.go), [`batchprogress.go`](../../../internal/secalerts/batchprogress.go), [`passes.go`](../../../internal/secalerts/passes.go), [`fixtasks.go`](../../../internal/secalerts/fixtasks.go), [`fixplan.go`](../../../internal/secalerts/fixplan.go), [`open.go`](../../../internal/secalerts/open.go) · See also: [fix units](units.md), [the launcher](../launcher.md#a-batch-of-security-alerts)

A batch is one agent session that fixes many [fix units](units.md) of one repository, in one
worktree, for one pull request. Where the fix of one alert is for every alert of its card on
its repository, a batch is for what it claims alone: each alert its units clear, by kind and
number, and each row the clones alone raise there, by its advisory. So a batch that bumps
lodash in `web/package.json` leaves the same advisories in `tools/package.json` to do, which a
fix of one advisory never could.

## The tables

`0131_security_fix_claims.sql` made `security_fixes` again, every row copied as it was, so its
`kind` may be `batch` too: one row on its task branch (the `UNIQUE (repo_owner, repo_name,
task_branch)` key and the closed pull request's check hold for it as for any fix), `group_key`
`batch:<task_branch>`, and `alert_number` 0. Beside it, `security_fix_claims` holds each claim:
its fix (`fix_id`, gone with it, `ON DELETE CASCADE`), the repository, `kind` (`dependabot` or
`code-scanning`: a leaked secret is never batched), and either an alert's `alert_number` or, for
a row the clones raise, which has no alert of GitHub's, its `advisory` (the GHSA ID, the number
0; exactly one of the two, never NULL); `unit_key`, `claimed_at` (the launch's time), and
`done_at`, `released_at`, and `reason`, the agent's words for a unit it left undone. A fix
claims each alert and each advisory once (`UNIQUE (fix_id, kind, alert_number, advisory)`,
whose columns are never NULL, so it holds for a row the clones raise as for an alert), and the
claims on a repository are indexed by repository, kind, and number
(`security_fix_claims_on`), which a launch reads the claims in force by. A fix's claims are
kept in the order of its units, worst first, so the checklist's `[U1]` is its first unit's.

A later migration that makes `security_fixes` again must keep the claims: with foreign keys on,
its `DROP TABLE` deletes every claim of every fix. It copies them into a scratch table first,
and back once the new table holds every fix under its own id
([rebuilding a table](../store.md#rebuilding-a-table)).

## Recording a batch

The launcher records a batch the moment its session starts, through core's `launchAlerts`,
with `RecordFix` given the batch's units (`LaunchedFix.Units`, each its key and the keys of
what it clears, as `Batch.AlertKeys` names them). `recordBatch` reads it (`batchOf`): at least
one unit, each with a key and something to clear, every key an alert's or a row's the clones
raise, no leaked secret, and one repository's alone (`ErrBadFix` otherwise, no branch or a
worktree that isn't absolute too). A batch while [a source stands in](source.md) is refused
(`ErrSampleRepository`), and each alert it claims must be stored on the repository, open or
not, each row's advisory on some repository (`ErrUnknownAlert`), as a fix of one is read.
Then, in one IMMEDIATE transaction (`addBatch`), so no other launch records between its reads
and its writes: this very launch recorded already (as when the launcher tries a failed record
once more: a batch on the branch launched at the same moment in the same worktree) is kept as
it was; a fix not resolved on the branch is never replaced (`ErrBranchTaken`); and what any
other fix not resolved claims in force (`ListClaimsInForceOn`) is never claimed again
(`ErrClaimed`, naming that batch), each refused in words and recording nothing. So of two
launches that both planned the same units, one records them; the other's session has started,
and its launch's notice says why its rows won't follow it (the launcher doesn't try a record
refused in words again). Only then does `AddBatchFix` write the fix, replacing a resolved one
on the branch, its pull request forgotten and its claims replaced by the new ones (each alert
and each advisory once). A fix of one card recorded on a branch a batch held forgets the
batch's claims (`ForgetCardFixClaims`), since it claims nothing of its own.

No two fixes share a branch to begin with: a fix's launch reads the tasks the repository's
fixes were recorded under, resolved or not (`FixTasks`), and its worktree takes none of them
(`WorktreeRequest.Taken`, which the worktree maker passes over as it does a name the clone has),
so pass 2 of a batch the same day takes `<task>-2` though pass 1's branch was deleted on merge.

## Claims in force

A claim is in force while it is neither released nor done and its fix isn't resolved, whatever
its session is doing: idle between turns, ended, or not followed at all. While it is, no other
launch takes on what it claims. A unit any of whose alerts or clone rows a batch claims in force
names that batch (`Unit.ClaimedBy`, its task, and `UnitSummary.ClaimedBy`), is no longer
batchable or ticked, and is left out of another batch (`PlanBatch`, `BatchOfAlerts`: "The batch
… already took it on."); a fix of one alert a batch claims is refused before it starts (core's
`OpenAlert` adapter asks `ClaimedAlerts`, and the launcher refuses with `ErrAlertClaimed`).
A claim done in the batch's session holds its alert as well until the batch is resolved or
gives it back: `ClaimedAlerts` and a batch's record (`ListClaimsInForceOn`, which reads every
claim not released) refuse it too, a session that took a unit back between a plan and its
record included, and its unit (`DoneIn`) is left out of another batch ("The batch … already
did it.").

So such a unit, claimed in force or done in the session, reads **Fixing**, the batch's,
whatever its session is doing, until the batch resolves or gives it back, unless a pull
request's state says more: open (`fix-open`, `dependabot-open`, `bumped`), merged and waiting,
or to resolve, each before the claim as it is before to do; and a session at work before them
all, as for any fix. `heldClaim.over` puts the batch's Fixing (`claimOn`, over every claim not
released, `done` once none on the unit is in force, so it names `ClaimedBy` or `DoneIn`: its
context carries the batch's newest session, idle or ended, none while no session is followed there) in place of
what would leave the unit to do (`toDo`: to do, Dependabot couldn't, or maybe fixed), in the Fix
dialog's plan (`statedUnits`) and in the view's units (`unitAt`, in any list, before its
triage; `placeUnit` names the batch on a repository's card and a row's `RowUnit` the same way,
else what a batch did, `batchDid`). A card's row reads it (`claimedLead`) when what leads it would leave it for the user
and none of its units still is, one of them the claim's Fixing. So **To do** only ever means a
unit a launch may take on, and the To do and Fixing counts agree with what the Fix dialog
offers, in either lens. A claim released claims nothing, and its unit reads to do again.

## Reading the rows by claims

`fixRow.fixes` is claim-aware: a batch is for an alert when one of its claims not released
names it, by kind and number, or, for the stand-in alert of a row the clones alone raise
(numbered 0), by its advisory. Everything that asks which fixes are for an alert asks it: a
row's and a unit's Fixing (a session at work in the batch's worktree), its pull request
(`fixPull`, a merge's `took`), the row's sessions, the chips, and which closed alerts a resolved
fix told of (`closedFor`). So every claimed alert reads Fixing while the claim is in force
(above), and follows its pull request once one is open, the same in either lens: in the fix
lens's rows and their units (`Row.State`, `RowUnit.State`), and in the repository lens's units
(`UnitSummary.State`, its `ClaimedBy` named as the Fix dialog's plan names it,
`placedUnit.claimedBy`), its card's `Fixing` and `ToDo`, and the posture's. A batch never
reaches another advisory's alerts (`reaching` takes a fix of one alone). The window words a
Fixing with no session at work as the batch's ("In its batch's session").

The view's key and the chips' key hold every column of the claims of the fixes they read
(`claimRows`; `TestEveryColumnReadIsInTheKey`), whatever the lens, so a claim released builds
the view again in either.

## When a batch is done

A complete read of a list resolves, beside the fixes of its kind's cards, each batch on the
repository claiming an alert of that kind once `batchDone` holds: each alert it still claims
is stored and none is open, the stored alerts of its other kinds as their own reads left them
(`storedKinds`, read once per kind in the read's transaction), at least one stored; or nothing
is claimed at all, every claim released. A row the clones alone raise has no alert to close,
so a batch that claims such rows and no alert is resolved as a fix of one such row is, after
the clones' read (`cloneBatchDone`, `radiusDone`): once, for each advisory it claims, the
advisory's alerts are open on no repository the sweep reads, or the batch's repository's
clones, read whole, are clean of it. A batch claiming an alert as well is the reads' to
resolve, its rows of the clones caught up by the same change. A batch a read resolves as it closes some of
its alerts is told in one notice (`batchFixedNotice`), which names its repository, counts the
alerts it claimed (those earlier reads closed included) and its fixes, and opens on its pull
request, never one alert's card; one whose clone rows alone the clones' read resolves is told
nothing, as a fix of one such row isn't.

The sweep reads a batch's kinds from its claims (`loadFixes`), asks about its branch once
(`fixBranches` keeps each branch once), and relates its pull request to the cards of what it
claims (`cardsByGroup.ofBatch`: an open alert's card, a clone row's package card,
`unitCard`).

## What a launch reads

`OpenAlerts` reads each alert a batch names in one read, as `OpenAlert` does one, and
`BatchOfAlerts` plans the batch of the units holding them, each whole, as `PlanBatch` checks
one (an alert no unit holds any more is left out, `Gone`, keyed by the alert). Both are
functions, never bound; `RepoFixPlan` is a bound method, which the Fix dialog of a repository
reads as it opens.

## Following a batch

A batch's session shows its checklist, one line per unit tagged `[U1]`, `[U2]`, and on in
the order of its claims (`fixlist.UnitTag`), and ticks each line as it goes, leaving one it
can't do unticked with "— for the author:" and why, and ends with the list as it stands, then
its pull request's URL. `batchfollow.go` reads the list from the agent's own files, never
GitHub: the newest message that shows it (`Sessions.Checklist`, core's `secalertsSessions` over
`sessions.WholeWordsHolding`), so narration after it is passed over, its lines told apart by
their tags (`fixlist.ParseBatch`, through headings and notes between them, a tag's last line
winning). The latest list wins: each line ticked sets its unit's claims done (`TickFixUnit`),
one unticked again sets them back in force (`UntickFixUnit`), and a reason on a line left is
noted on them (`NoteFixUnitReason`). A batch's sessions are those in its task worktree, newest
first, a resumed one included. While one is open, the newest at work, else the newest open, is
read at most once every `ProgressEvery` (a minute), and at once as it stops working (`due`;
`looked`, in memory, spares reads and decides nothing): the Sweeper's loop reads as it starts,
on every change of the sessions, and every minute while one works (`lookAgain`), and every
sweep before it reads GitHub (`followHeld`). A change tells the window. Nothing is read while
the switch is off, while a source stands in, or while the sessions can't be listed.

A session still open holds the batch's claims, whatever it does: at work, idle between turns,
or waiting for the user's approval or answer. Once every session of a batch ended (its agent
quit), the newest one's list is read once more, and is authoritative: a unit it leaves
unticked, done earlier or not, is released (`released_at`, `ReleaseFixUnitClaims`), with the
reason on its line, else `Unticked` ("Left unticked, with no reason given."), and a unit the
list has no line of with `NotListed` ("Not in the session's checklist."); with no list at all,
every unit not ticked earlier is, with `NoChecklist` ("The session ended without its
checklist."). Never silently: every unit given back has a reason, its alerts read to do again,
and the batch says what it gave back. A last message read only in part (the sessions' start of
it, as when the agent's files can't be read) ticks what it shows while the session is open and
releases nothing; once the agent quit, it is all there will be. A read that fails releases
nothing, and is tried again. A session resumed in the worktree carries the batch on: it is the
newest, open, so nothing is released until it ends. One resumed after the release takes back
each unit it then ticks, done, unless another fix not resolved holds it since. Since
everything is read from what is stored, a session that ended while the app was closed is
released by the first look once it starts again: the Sweeper's, or the first sweep's, which
looks before it reads GitHub.

What a batch did is given back too (`ReleaseDoneFixClaims`, with `NoPullRequest`: "Done in the
session, but no pull request was opened.") once its sessions ended and it never opened a pull
request: none known from its branch, and a listed Dependabot read of its repository, which asks
GitHub for its branch's pull request, came after its newest session ended (`unpulled`). And a
batch none of whose sessions is listed any more is released (`gone`), with `SessionGone` ("Its
session is no longer found.") where the agent gave no reason, and what it did with
`NoPullRequest` when it never opened one: once it launched `SessionsListedFor` ago or more (a
week, the sessions' `RecentWindow`, which a core test holds it to: an ended session is listed
that long, an open one always), and only with no pull request open or merged, which it follows
instead. Within the week, a session not listed may still be open while the app doesn't follow
sessions, so the batch is kept. A batch that gave back all it held is resolved by the next
complete read, and still says why for `JustFixed` (a day): the view reads the batches resolved
within it that gave back something, with their claims (`gaveBack`, in the view's key).

## How far a batch has got

`batchprogress.go` says where each batch stands from what is stored and what the sessions say
alone, so each moment of it reads the same after a restart. The view's `Batches` (never nil)
holds a `BatchProgress` for each batch not resolved on a repository the sweep reads, and each
resolved within a day that gave back something, by repository, then as they started: its
repository, `Task`, `LaunchedAt`, `Units` (its units,
each once), `Done` (those every claim of which is done), `Released` (each unit given back,
`ReleasedUnit`: its `Key`, its checklist `Tag`, and the agent's `Reason`, in the checklist's
order, never nil), its `Session` (its newest at work, else its newest, null for none), its
`Pull` (null until the sweep or the inbox knows it, merged once the app saw it merge), and its
`Stage` (`BatchStage`): `working` and `needs-you` while a session works, merged or not, else
`merged` once its pull request merged, `pull-open` while it is open, and `stopped` with neither.
So launched is
`working` with 0 done, working ticks `Done` up, needing approval is `needs-you`, ended with its
pull request open is `pull-open` with every unit done, and ended with some unticked has them in
`Released`.

A card's row, and a repository's card, carry what the batch they follow did of the units among
their alerts (`Row.Batch`, `RepoCard.Batch`, `RowBatch`: `Task`, `Units`, `Done`, `Released`;
null for none): of the batches that took any of them on, the one still under way there, by its
stage (needing the user, then working, then its pull request open or stopped, then merged), the
newest within each; one that gave back all it took on there, or resolved, after
(`followRank`). So a batch at work is followed though a newer one took what it gave back. A
unit carries the batch that claims it in force (`ClaimedBy`), else what the newest batch that
took it on did of it (`DoneIn`, the batch whose session ticked it, which no other batch takes
on while that one is followed: "The batch … already did it."; or `ReleasedBy` and `Reason`, the
batch that gave it back and why, the unit to do again); `UnitSummary` and `RowUnit` carry the
same four, so a row of units two batches hold says which holds which.

## Passes

A batch of more than `BatchWarnAbove` (10) units may be split into passes of ten, worst first,
each started on a click (`passes.go`). No pass plan is stored: what a pass leaves is simply to
do. Once a batch on a repository has its pull request merged, as the sweep read it
(`ListLastMergedBatches`, the newest such, resolved or not, so the offer outlives GitHub
closing what it fixed) or the app saw it merge (a batch not resolved, through the inbox or
`security_merges`), and no batch there is still under way (a session of it at work, or
something it holds whose pull request hasn't merged; one that gave back all it held is not),
the repository offers the next pass (`NextPass`): the newest such batch it follows (`After`,
its task, and `Pull`, its pull request's number, as `batchPull` knows it), the keys of the
next ten units the Fix dialog ticks (`Units`, worst first,
the order `PlanBatch` takes them, never nil), and how many are still to do (`Left`). It is in
the view's `Passes` (by repository, never nil), worked out from the dialog's own units for
those repositories alone, and in the dialog's `FixPlan.Next` (null for none). Never while a
pass's pull request is open or its session works, so two pull requests never fight over one
lockfile; never after a pull request closed unmerged; and each pass's worktree is made from the
default branch, as every batch's is ([the launcher](../launcher.md#a-batch-of-security-alerts)).
The newest merged batches are in the view's key.

## Limits

A fix of one alert is recorded for its card's group on the repository, so it covers its
advisory in every manifest there; only a batch claims what it took. A leaked secret is never
batched: it is revoked and fixed alone. A pass starts from the default branch once the pass
before it merged, never in the previous pass's worktree: the app's Resume refuses a
repository's session (`ErrNoItem`, [the launcher](../launcher.md)). A bump several
repositories need is a batch on each, each session on its own; nothing fixes it on one and
hands that change to the others.

## Tests

`batchrecord_test.go` records the example-api's 23 batchable units (one fix, 111 claims, every
claimed row Fixing in the cards and the units, a second batch refused) and reads it the same
in either lens (every claimed unit Fixing on the repository's card, in each row and its units,
and in the plan, 23 in the card's and the posture's `Fixing`, its session at work, ended, or not
followed; a claim released to do again in both; the batch's pull request open read open in
both), a batch of one manifest
leaving the other's unit to do, claims in force whatever the session does (released, done, or
resolved, none), the race of two batches that planned the same units, a batch done once what it
still claims closes (some claims released, each kind's alerts in turn, and its notice), a batch
of clone rows resolved as its clones come clean or its advisory goes, every refusal, a record
tried again and a branch still followed never taken, `OpenAlerts`, `BatchOfAlerts`, the names
of what a batch leaves out, and the cards a batch's pull request relates to. `0131`'s own test
keeps every fix through the rebuild, with its keys and checks, and refuses each claim the checks
refuse. Core's tests launch batches through its wiring (a second launch, as a batch or alone,
refused; the race; pass 2 the same day) and fill the starter from `secalertstest`'s example-api
and 50 bumps at their longest within 64 KB.

`batchfollow_test.go` follows a batch of three units: a list with a line ticked, one left, and
one left with a reason sets `done_at` and notes the reason, read at most once a minute while
the session works; idle or waiting for approval, it releases nothing, and once its agent quits
what it left goes back with its reason, its alerts to do again and batchable, and every unit
given back says why (the agent's words, `Unticked`, `NotListed`, or `NoChecklist`); one that ended
while the app was closed is released by the first sweep of a Service started again over the
same database; a session resumed before the release carries it on; one resumed after it takes
back what it ticks, but not what another batch took since; a read in part ticks what it shows
and releases nothing until the agent quits, and a read that fails changes nothing; a batch with
no session listed keeps its claims within a week, or while the sessions can't be listed, and,
on a Service started again a week on, is given back with `SessionGone` unless its pull request
is open or merged; and a batch whose pull request merged with a unit given back is resolved
once what it kept closes, the unit given back to do and never waiting on the merge. In a
`testing/synctest` bubble, the real Sweeper reads a session at work every minute with no change
of the sessions, holds what is left while it goes idle, and releases at once as its agent
quits; and the Sweeper's loop looks as it starts, on each change, and every minute only while a
session works.
`batchprogress_test.go` reads each moment of a batch (launched, working, needing approval, ended
with its pull request open, every unit ticked or some given back with why, merged) from a
Service started again over the same database, with its rows' and units' parts, the same on its
repository's card in the repository lens (its `Batch`, its units, the posture, and the next pass
as `Next`), and leaves a unit done in a session with no pull request yet, Fixing, out of
another batch. `passes_test.go` splits
the example-api's 23 batchable units into passes: none offered while pass 1 works or its pull
request is open, the next ten (the unit it gave back first among them) once it merged, in
`PlanBatch`'s order, still once GitHub closed what it did and resolved it, and none while pass 2
is under way, nor after a pull request closed unmerged; none while a merged batch's session
works; a merge seen only through the inbox named by its number; and the offer back once a pass
that never opened a pull request gave back what it held. `batchrules_test.go` unticks a line in
a later list and gives back a unit done earlier that the last list leaves, reads a list through
headings and notes, gives back what a batch with no pull request did once its repository was
read since (said for a day), refuses a unit done in a session to another launch, takes the
batch launched last as the newest whatever its branch's name, and has a repository's card and
its rows follow the batch still under way though a newer one took what it gave back, each unit
naming the batch that claims it.
