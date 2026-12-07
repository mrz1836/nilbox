# Batches and their claims

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`claims.go`](../../../internal/secalerts/claims.go), [`batchrecord.go`](../../../internal/secalerts/batchrecord.go), [`fixplan.go`](../../../internal/secalerts/fixplan.go), [`open.go`](../../../internal/secalerts/open.go) · See also: [fix units](units.md), [the launcher](../launcher.md#a-batch-of-security-alerts)

A batch is one agent session that fixes many [fix units](units.md) of one repository, in one
worktree, for one pull request. Where the fix of one alert is for every alert of its card on
its repository, a batch is for what it claims alone: each alert its units clear, by kind and
number, and each row the clones alone raise there, by its advisory. So a batch that bumps
lodash in `web/package.json` leaves the same advisories in `tools/package.json` to do, which a
fix of one advisory never could.

## The tables

`0131_security_fix_claims.sql` made `security_fixes` again, every row copied as it was, so its
`kind` may be `batch` too: one row on its task branch (the `UNIQUE (repo_owner, repo_name,
task_branch)` key and the closed pull request's check hold as before), `group_key`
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
Then, in one transaction, `AddBatchFix` writes the fix: a launch recorded again (an
unresolved batch on the branch, launched at the same moment in the same worktree, as when the
launcher tries a failed record once more) is kept as it was, claims and all; any other row on
the branch is its past, which the batch replaces, its pull request forgotten and its claims
replaced by the new ones (each alert and each advisory once). A fix of
one card recorded on a branch a batch held forgets the batch's claims
(`ForgetCardFixClaims`), since it claims nothing of its own.

## Reading the rows by claims

`fixRow.fixes` is claim-aware: a batch is for an alert when one of its claims in force (not
released) names it, by kind and number, or, for the stand-in alert of a row the clones alone
raise (numbered 0), by its advisory. Everything that asks which fixes
are for an alert asks it: a row's and a unit's Fixing (a session at work in the batch's
worktree), its pull request (`fixPull`, a merge's `took`), the row's sessions, the chips, and
which closed alerts a resolved fix told of (`closedFor`). So every claimed alert reads Fixing
in the cards and in the units while the batch's session works, its pull request after, and
meanwhile a second batch leaves its units out (`PlanBatch`, `BatchOfAlerts`: "Each fix ticked …
is already being handled"); a claim with neither a session at work nor a pull request handles
nothing, as a fix of one alert doesn't. A batch never reaches another advisory's alerts
(`reaching` takes a fix of one alone).

The view's key and the chips' key hold every column of the claims of the fixes they read
(`claimRows`; `TestEveryColumnReadIsInTheKey`), so a claim released builds the view again.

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
resolve, its rows of the clones caught up by the same change.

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

## Limits

A fix of one alert is still recorded for its card's group on the repository, so it covers
its advisory in every manifest there; only a batch claims what it took. Releasing a claim,
ticking it done, and reading the agent's reasons are the batch's follower's (a later change);
`done_at`, `released_at`, and `reason` wait for it.

## Tests

`batchrecord_test.go` records the example-api's 23 batchable units (one fix, 111 claims, every
claimed row Fixing in the cards and the units, a second batch refused), a batch of one manifest
leaving the other's unit to do, a batch done once what it still claims closes (some claims
released, and each kind's alerts in turn), a batch of clone rows, every refusal, a record tried
again and a branch taken again, `OpenAlerts`, `BatchOfAlerts`, and the cards a batch's pull
request relates to. `0131`'s own test keeps every fix through the rebuild.
