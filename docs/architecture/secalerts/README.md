# internal/secalerts

[Docs](../../README.md) › [Architecture](../../README.md#architecture) · Code: [`internal/secalerts`](../../../internal/secalerts), [`internal/securityprefs`](../../../internal/securityprefs) · Guide: [Security alerts](../../guide/security-alerts.md) · See also: [The security reads](../budget-and-github.md#security-alerts)

**In this folder:**

- [The sweep: the repositories, the reads, and when an alert closes](sweep.md)
- [Cards, their order, and triage](cards.md)
- [What each row says, and the fixes](rows.md)
- [Fix units: what one change clears on one repository, and a batch of them](units.md)
- [The lens, repository cards, the posture, and the trend](lenses.md)
- [Batches and their claims](claims.md)
- [The blast radius](blast-radius.md)
- [What can't be read, and hiding it](warnings.md)
- [What follows a sweep: progress, re-reads, a fix's session, and the inbox](follow-through.md)
- [Related pull requests, notices, and the menu bar](related.md)
- [A source standing in: the inspector's sample alerts](source.md)

`internal/secalerts/` is the Security tab's core, behind a Labs switch that is off on every
install: it reads every open Dependabot, code scanning, and secret scanning alert on the
repositories the user clones and pins, keeps them in tables it owns, groups them into cards by
what fixes them or by repository (the lens), and into fix units, the changes that clear them on
one repository, which one session may take on together (a batch), says on each repository's row
what is already happening about its alerts there, sums up where the open alerts stand (the
posture) and how many opened and closed each day (the trend), relates the inbox's pull requests
to them, reads a repository again after a related merge, follows a batch's session by its
checklist, tells the user what is new or fixed through the notifications, and keeps the user's
own triage, on this Mac alone. It writes nothing to GitHub, and never stores a secret. The window's
tab and its Fix dialogs are [the Security tab](../frontend/security-tab.md), which launches each fix
through the launcher ([a fix of a security alert](../launcher.md)) and which records each one here
as it starts ([fixes launched](rows.md#fixes-launched), [recording a
batch](claims.md#recording-a-batch)). A Go package's card also has a row for each clone with no alert of it
whose `go.mod` requires a version it covers, from the clones alone ([the blast
radius](blast-radius.md)). This note says what the core does, and which of its tables those
read and write.

## The settings

`internal/securityprefs/` declares the tab's three settings, which settings alone writes, each
setter writing and reading the settings back in one transaction (`SetSecurityEnabled`,
`SetSecuritySweepInterval`, `SetSecurityGenericSecrets`, in `internal/settings/security.go`), and
secalerts reads through its `Settings` (core's `securitySettings`, over the prefs):

- `security.enabled`, Security alerts (beta): off by default. Off, no sweep runs, so nothing is
  read from GitHub, the bound `Cards` and `Status` hold nothing, and the sweep running stops.
  Turning it on runs a full sweep at once. What the sweeps stored stays, and shows again once it
  is on.
- `security.sweepInterval`, in seconds: 600, 900, 1800 (the default), 3600, or 7200. There is no
  off; the switch is. `Settings.SecuritySweepChoices` lists them for the window.
- `security.genericSecrets`, Generic secrets: on by default ([generic secrets](sweep.md#generic-secrets)).

Each setter emits the Go-only `event.SecurityChanged` with the switch as stored, which core's
relay (`followSwitch`) hands the `Sweeper` (`SettingsChanged`). A backup carries all three
(`PortableSecurity`, the file's `security`), each checked as its setter checks it, and an import
that changes one announces `event.SecurityChanged` as the setter does.

## The sweep

A sweep reads the repository set (the clones and the pinned repositories, less the muted
ones), then Dependabot's alerts in batched GraphQL queries, then each repository's code
scanning and secret scanning lists over REST with their ETags, and the generic secrets apart;
an alert leaves only when a complete read of its list no longer lists it. Which repositories,
in what order, what each read learns, when an alert closes, and Refresh: [the sweep](sweep.md).

## The tables

`0118_security_alerts.sql` and the migrations after it; `tableOwners` names secalerts for all
seven, and the queries are in `internal/secalerts/internal/queries/`.

- `security_alerts`: one row per repository, kind, and number: `state` (`open` or `closed`, with
  `closed_at`), `severity`, `group_key`, `fields` (a JSON object, `store.EncodeJSON` of the
  `fields` type: the advisory, package, versions, and manifest; the rule, location, and message;
  the secret's type, location, and validity; never a secret), `dependabot_pr` and
  `dependabot_error` (JSON objects, NULL for none), `html_url`, GitHub's `created_at` and
  `updated_at`, and `first_seen_at` and `last_seen_at`.
- `security_repo_caps`: one row per repository and list, as [what each read learns](sweep.md#what-each-read-learns) says, plus `cloned`,
  `first_listed_at`, when a read first listed the list there, NULL while none has, which tells
  a first read ([notices](related.md#notices)), and, on the Dependabot row, `viewer_permission` ([what can't be
  read](warnings.md)), `default_oid`, and `archived` ([the blast radius](blast-radius.md))
  (`0121_security_reads.sql`).
- `security_advisories`: each open Go advisory's ranges, by GHSA ID ([the blast
  radius](blast-radius.md)).
- `security_fixes`: a fix launched for a card on a repository (its kind, group, and, for a
  secret's card, the alert's number), or a batch (kind `batch`, `0131_security_fix_claims.sql`,
  [batches and their claims](claims.md#the-tables)), its task branch and worktree (the folder the launch made,
  which the rows find its session by), when it launched, its pull request once the sweep found
  it (`pr_number`, `pr_state`, `merged_at`, and `pr_closed_at`, when the sweep first found it
  closed unmerged, and its checks' overall state and review decision, `pr_checks` and
  `pr_review`, `0122_security_fix_checks.sql`), and `closed_at`, which resolves it. Each fix's launch writes its row as its
  session starts ([`RecordFix`](rows.md#fixes-launched)), `worktree` the worktree's absolute folder; the sweep reads
  the unresolved fixes' branches, records their pull requests, and resolves a fix ([when each kind clears](rows.md#fixes-and-when-each-kind-clears)). The
  rows compare `worktree` with each session's folder after expanding `~` on both sides
  (`Config.Home`), so a `~` form, as an older record may hold, still matches.
- `security_fix_claims`: each alert a batch took on, or each row the clones alone raise, by its
  advisory, with its fix unit's key, and whether the batch's session did it (`done_at`) or gave
  it back and why (`released_at`, `reason`) (`0131_security_fix_claims.sql`, [batches and their
  claims](claims.md#the-tables)).
- `security_merges`: a related pull request the app saw merge, by repository and number, with
  GitHub's `merged_at`, when the app learned of it (`seen_at`), what a row says of it (`pull`, a
  JSON object), and the keys of the cards it relates to (`cards`, a JSON array; a package's card
  takes each advisory on its own, [package cards](cards.md#cards)): a row reads it merged until
  its alert closes, across a restart, and a bump that left the inbox with its merge is known
  only here. The full sweep's clean-up forgets one once no card it relates to has an alert open
  on its repository, and a read forgets a reopened alert's at once.
- `security_triage`: a card, an alert, or a repository (`target`: `card`, `alert`, or `repo`, the
  last since `0129_security_repo_triage.sql`, which made the table again with the wider check,
  every row copied as it was) snoozed until a time or dismissed (exactly one), and, for a card,
  the keys of the alerts it held then (`alerts`, a JSON array, `[]` for an alert or a
  repository). A repository's `key` is its `repo.Name.Key`, owner/name in lower case.
  `0130_security_package_cards.sql` moved it, and the merges' cards, to package cards
  ([triage](cards.md#triage)).

Every time is stamped from the injected clock, in UTC.

## Cards, the order, and triage

`placeCards` groups the open alerts of the repositories in the set into cards by what fixes
them (a package, every advisory of it, a tool's rule, or one leaked secret), a row per repository, each in the
place the user's triage puts it; `order.go` shows each list in the order the user chose
(`SetSortOrder`), in sections; and `Snooze`, `Dismiss`, and `Restore` set a card, an alert, or a
whole repository aside, on this Mac alone: [cards, their order, and triage](cards.md).

## What each row says, and the fixes

Each repository's row says what is already happening about its alerts there (`rows.go`,
`RowState`: a fix's session, a related pull request, a routine, a merge waiting for GitHub,
Dependabot's error, the user's triage, else to do), from what the app already holds; each fix
the Fix dialog launches is recorded as its session starts (`RecordFix`), and resolved once its
alerts close: [what each row says, and the fixes](rows.md).

## Fix units

A fix unit is the alerts one change clears on one repository: a Dependabot bump of a package in
a manifest, a code scanning rule at every place it points, or one leaked secret, keyed so the
key holds from one sweep to the next (`units.go`). A repository's Fix dialog reads its units
(`RepoFixPlan`), and `PlanBatch` checks the units one session may take: [fix units](units.md).

## The lens, repository cards, the posture, and the trend

The tab shows its cards by repository (`RepoCard`, its fix units grouped under it, the default)
or by fix (`Card`), kept under `security.view.lens`; the view sums up where the open alerts
stand in either lens (`Posture`), and the bound `Trend` counts the alerts opened and closed each
of the last 30 days: [the lens, repository cards, the posture, and the trend](lenses.md).

## Batches

A batch is one session that fixes many units of one repository in one worktree and one pull
request: it claims what its units clear (`security_fix_claims`), so no other launch takes them
on while it holds them; its session's checklist says what it did, and what it left goes back
to do with why once its sessions ended; and once its pull request merged, with units still to
do and no batch under way there, the repository offers the next pass: [batches and their
claims](claims.md).

## The blast radius

A Go package's card also has a row for each clone in the set with no alert of it whose
`go.mod`, at origin's default branch, requires its module at a version any of its ranges
covers, from the clones alone, asking GitHub only for the advisory's ranges; what it says turns
on whether Dependabot alerts are on there and whether the clone is GitHub's commit, and a
repository whose alert of it GitHub closed while its clone is behind reads `behind`. A repository
set aside whole raises no such row ([triage](cards.md#triage)). How the clones are read and what
it costs, the rows, and a fix of one are in [the blast radius](blast-radius.md).

## Re-reads, a fix's session, and the inbox

A related merge has its repository read again for an hour, a fix whose session stops with no
pull request known has its repository read once, each batch's checklist is read as its sessions
change, and the inbox reads the related pull requests it doesn't hold: [what follows a
sweep](follow-through.md).

## Related pull requests, notices, and the menu bar

The bound `Related` gives the chip on the inbox's pull requests that relate to an alert, by
three exact rules; a sweep tells what it found through `Notices`, a first read summed up; and
the menu bar's Security group lists the cards that ask: [related pull requests, notices, and
the menu bar](related.md).

## The bound service and the event

Bound through `boundOptions`, each result's lists never nil (`internal/core/bound_test.go`):

- `Cards(ctx) (View, error)`: `Version`, `Enabled`, its `Lens`, the cards by fix in `Open`,
  `Snoozed`, and `Dismissed` (empty in the repository lens), its `Order` and each list in it
  (`Shown`, the repositories' cards in the repository lens), `Badge` and `Asking`, its
  `Posture`, `Samples`, true while a source stands in (below) ([the lens, repository cards,
  the posture, and the trend](lenses.md)), `Batches`, and `Passes` ([claims](claims.md)).
- `CardsIfChanged(ctx, version) (CardsRead, error)`: the view's `Version` now, and its `View`
  only when that isn't `version`, null otherwise ([the view, built once per
  change](cards.md#the-view-built-once-per-change)).
- `CardsIn(ctx, lens, version) (CardsRead, error)`: the same, in the lens given, never kept
  ([the lens](lenses.md#the-lens)).
- `Refresh(ctx, key) (View, error)`: reads a card's repositories again at once, or a repository
  card's repository ([the sweep](sweep.md#the-sweep)).
- `Status(ctx) (Status, error)`: `Enabled`, `Sweeping` (a sweep whose `Progress` runs, or the one
  the switch or the user's own alerts coming back asked for, `pending`, about to; [what follows a
  sweep](follow-through.md#how-far-a-sweep-has-got)), `SweptAt`, `Error`,
  `Repos`, `Open`, `Summary` (as the switch turned on says it: *"Dependabot alerts on 18 of 20
  repositories, code scanning on 12, secret scanning on 12. Nothing open."*), `Learned` (its first
  sentence alone, without the alerts open, which the tab's empty list says), `Lists` (each list's `Enabled`,
  `Disabled`, `Unknown`, `Unreadable` counts, the generic secrets' only while their switch is on),
  `Unreadable` (the rows whose last read didn't list), `AdminOnly`, `Scopes` (`ScopeProblem`: the
  kind, the scopes, the command, GitHub's words), `Hidden`, and `HeldUntil` ([what can't be
  read](warnings.md)), and `Progress`, how far the sweep reading now has got, null while none
  reads. After a restart, `SweptAt` is the newest read stored until a sweep ends.
- `SetWarningsHidden(ctx, keys, hidden) (Status, error)`: hides the page's warnings on this Mac,
  or shows them again ([what can't be read](warnings.md)).
- `CheckNow(ctx) (Status, error)`: a full sweep, then the status; nothing while the switch is off.
- `Snooze(ctx, targets, days)`, `Dismiss(ctx, targets)`, `Restore(ctx, targets) (View, error)`:
  each `Target` a card's `Key`, an alert's `Key`, or a repository's (`of: 'repo'`, a row's or a
  repository card's `RepoKey`, or a Repo-order section's `Repo`).
- `SetSortOrder(ctx, order) (View, error)`: keeps the tab's order ([the
  order](cards.md#the-order)), returning the view in it.
- `SetLens(ctx, lens) (View, error)`: keeps the tab's lens ([the lens](lenses.md#the-lens)),
  returning the view in it.
- `Trend(ctx) (Trend, error)`: the alerts opened and closed each of the last 30 of the user's
  days ([the trend](lenses.md#the-trend)).
- `Related(ctx) (Related, error)`: the inbox's pull requests that relate to an alert ([related pull requests](related.md#related-pull-requests)).
- `OpenAlert(ctx, key) (OpenAlert, error)`: the open alert with that key, or the row with that key
  the clones alone raise ([the blast radius](blast-radius.md)) (`open.go`), whatever
  the user's triage set it aside as, with its own part (`Advisory`, its own advisory on its package's card, `Rule`, or `Secret`),
  its row's `Alert`, and `Sample` while a source stands in, or `Found` false for one not open, of a repository the sweep no longer
  reads, a generic secret while their switch is off, and any while the switch is off. It asks
  GitHub nothing. A fix of an alert is filled in from it: core's `launchAlerts` hands it to the
  launcher as a `prompts.Alert` (`promptAlert`), for a repository's launch with a prompt for
  security alerts and for the prompt editor's preview, so secalerts never imports the launcher.
- `RepoFixPlan(ctx, name) (FixPlan, error)`: a repository's Fix dialog's units and the counts
  of each scope it offers ([units](units.md#a-repositorys-plan-and-its-units-summed-up)), what
  a batch did of each (`ClaimedBy`, `DoneIn`, `ReleasedBy`, `Reason`, as on `UnitSummary`), and
  its `Next` pass ([passes](claims.md#passes)).

The view's `Badge` and `Asking`, each card's `States` and `Asks`, and each row's `State`,
`Context`, `Lines`, and `StillWaiting` are the rows' context ([what each row says](rows.md#what-each-row-says)); a row's `Lines` and a
card's `States` are never nil, and a context's parts are null when they don't apply. A card's
`Blast` and a row's `Blast` are the blast radius's, null for the rest, their lists never nil; a
row's `AdminOnly` is never nil. A row's `RepoKey` names its repository for the repository's
triage, and its `SnoozedUntil` and `DismissedAt` are that repository's own triage where it puts
the row, `""` otherwise; a `Section`'s `Repo`, `SnoozedUntil`, and `DismissedAt` are the same on
a Repo-order heading, `""` on every other ([cards, their order, and triage](cards.md)).

The closed sets are named string types, all their constants in `enums.go`: `Kind`, `Severity`,
`List`, `Capability`, `Read`, `Permission`, `Scope`, `Validity`, `PullState`, `ChecksState`,
`TargetOf`, `RowState`, `RelatedBy`, `NoticeKind`, `SortOrder`, `Lens`, `RepoEdge`, and
`BatchStage`.

`event.SecurityProgress` (`security:progress`) tells how far a sweep has got while it runs ([what follows a
sweep](follow-through.md#how-far-a-sweep-has-got)).
`event.SecurityUpdated` (`security:updated`, registered in `main_desktop.go`) tells the window
and the menu bar after each sweep that read, each re-read, each triage, each change of the
switch (the Sweeper's loop, `switched`), of the set (a pin, a mute, a clone), and of a batch's
checklist, each fix or batch recorded, and a source standing in or put back: the open alerts and the cards they make, set aside or
not, the badge, and the alerts the sweep found first and those GitHub closed (0 for any other
change).

## A source standing in

A build from source can stand another source of alerts in for the Service's own, the
inspector's sample alerts: [A source standing in](source.md).

## What core adapts

secalerts declares its narrow interfaces, which `internal/core/adapters_secalerts.go` adapts:
`GitHub` (`secalertsGitHub`, the shared client with the borrowed token; a build from source can
stand fixtures in for it), `Repos` (`secalertsRepos`), `Settings` (`securitySettings`), `Budget`
(`secalertsBudget`), `Items` (`secalertsItems`), `Sessions` (`secalertsSessions`, its `List` and
a batch's `Checklist`), `Routines`
(`secalertsRoutines`), `Manifests` (`secalertsManifests`, the Deps page's read of the clones,
`goClones` converting it), and `Notices` (`secalertsNotices`, its kinds mapped by
`securityNoticeKinds`, which `TestEverySecurityNoticeIsAKindOfNotification` holds to
`notifyprefs.SecurityKinds`); core also hands it the inbox's merges (`securityOutcomes`), the
clones the user makes (`securityClones`), the alerts, batches, and fixes the launcher reads and
starts (`launchAlerts`, through `OpenAlert`, `OpenAlerts`, `ClaimedAlerts`, `BatchOfAlerts`,
`FixTasks`, and `RecordFix`), the sessions' changes (`SessionsChanged`), the inbox's refresh for the related pull
requests it doesn't hold (`Inbox`, `secalertsInbox`), and the shell its cards by fix (`ShellSecurity`, through `OpenCards`, whichever lens the
tab shows). It
never imports the launcher, the inbox, settings, the
sessions, the worktrees, core, the desktop shell, the notifications or their kinds, Autopilot,
localrepos, the budget, the Deps page (manifests), or the menu bar
(`internal/repoguard/deps_test.go`);
`internal/securityprefs` is a leaf that imports only prefval.

## Tests

The service's tests run on `testutil.DB` with a fake GitHub behind the real client (an
`httptest` server answering githubtest's fixtures, renamed to each query's aliases), and fakes of
the inbox's pull requests, the sessions, Autopilot, and the notices; the fixes are seeded into
`security_fixes` as the launches write them, or recorded through `RecordFix` itself
(`record_test.go`, which walks one Dependabot row and one secret's through every state from the
record, and refuses what is no fix and a sample's). A table test walks every row state
(`rows_test.go`), and sweeps walk each kind's clearing and each fix's resolution
(`fixes_test.go`), the notices (`notices_test.go`), the three rules of the chip
(`related_test.go`), the re-reads (`rereads_test.go`), and a card's Refresh, counting each read it
sends, its ETags, a list GitHub refused asked again, a repository's card read on its repository
alone for every kind, and nothing read for a card not shown or while off (`refresh_test.go`). `checknow_test.go` closes an alert GitHub closed on a repository's
second page, keeps one a page that couldn't be read left out, and applies the query that went
through while another failed, the failed rows `failed` and shown, then read again;
`repotriage_test.go` sets a whole repository aside and back, a later alert joining it untold, the
most specific triage winning, the refusals, and its triage kept while the repository is followed.
The
`Sweeper` (its re-read schedule included) and the real Service's `every`, `timed`, and `changed`
run in a `testing/synctest` bubble, the database opened inside it and GitHub an in-process
stand-in (`memGitHub`), which also shows four REST reads in flight at most, Check now waiting for
the sweep running, the switch's races, and a merge a sweep found read again 2 minutes on. A sweep of the fixtures' secret and generic answers, both holding
`githubtest.LeakedSecret`, checks that no part of it is in any column of the four tables, the
view, the status, or the log. `order_test.go` walks each order on fixed cards, and the kept
order across a restart, a refused one, and a write that failed; `source_test.go` stands a source
in, sweeps and triages it, and puts the user's own back, every row of its tables but the
advisories' ranges as it was,
no request to the user's GitHub, and no notice. `radius_test.go` walks the blast radius over a
fake `Manifests`: the two kinds of row and their ticks, the badge, a clone with no clone, one at
HEAD, one replaced, a range and a version that can't be read, only Go's advisories, a read only
while one is open, no banner, the triage and the orders, the key, a row's fix from `RecordFix`
through every state to resolved, and, with a GitHub that fails the test on any call, the read,
the view, `OpenAlert`, `Related`, and `RecordFix` asking nothing; `radius_cases_test.go` each
row of the commit and alerts table, the reads that aren't whole, archived repositories, every
range of a three-range advisory and its cost, a closed alert kept, and the folders Go ignores; core's
`adapters_radius_test.go` launches a row's fix through core's wiring to its `security_fixes` row
and checks its bound shapes. `cache_test.go` takes the view as last built until each thing it is
built from changes, builds it again as a snooze ends and as a merge has waited a day, holds a build
in a `testing/synctest` bubble to show a triage, an order, and a source standing in never take a
view begun before them, and fails on any column a key leaves out.
