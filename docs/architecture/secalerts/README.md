# internal/secalerts

[Docs](../../README.md) › [Architecture](../../README.md#architecture) · Code: [`internal/secalerts`](../../../internal/secalerts), [`internal/securityprefs`](../../../internal/securityprefs) · Guide: [Security alerts](../../guide/security-alerts.md) · See also: [The security reads](../budget-and-github.md#security-alerts)

**In this folder:**

- [Cards, their order, and triage](cards.md)
- [Fix units: what one change clears on one repository, and a batch of them](units.md)
- [The blast radius](blast-radius.md)
- [What can't be read, and hiding it](warnings.md)
- [What follows a sweep: progress, re-reads, a fix's session, and the inbox](follow-through.md)
- [A source standing in: the inspector's sample alerts](source.md)

`internal/secalerts/` is the Security tab's core, behind a Labs switch that is off on every
install: it reads every open Dependabot, code scanning, and secret scanning alert on the
repositories the user clones and pins, keeps them in four tables it owns, groups them into cards
by what fixes them, says on each repository's row what is already happening about its alerts
there, relates the inbox's pull requests to them, reads a repository again after a related
merge, tells the user what is new or fixed through the notifications, and keeps the user's own
triage, on this Mac alone. It writes nothing to GitHub, and never stores a secret. The window's
tab and its Fix dialog are [the Security tab](../frontend/security-tab.md), which launches each fix
through the launcher ([a fix of a security alert](../launcher.md)) and which records each one here
as it starts (below). A Go package's card also has a row for each clone with no alert of it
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
- `security.genericSecrets`, Generic secrets: on by default (below).

Each setter emits the Go-only `event.SecurityChanged` with the switch as stored, which core's
relay (`followSwitch`) hands the `Sweeper` (`SettingsChanged`). A backup carries all three
(`PortableSecurity`, the file's `security`), each checked as its setter checks it, and an import
that changes one announces `event.SecurityChanged` as the setter does.

## The repositories

A sweep reads the set `repoSet` works out from what its `Repos` gives (core's `secalertsRepos`):
every clone in the repository locations whose `origin` is on GitHub (the roots, `Roots.Clones`,
and the read-only remote lookup `localrepos.Scan`, as Release and Deps list them), plus every
pinned repository (`repos.pinned`'s `owner/name` targets; a pinned org is never a whole org's
worth), less every muted one, a repository's own rule over its org's (`reporules.Rules.IsMuted`).
Each is in once, by its key, cloned when any clone is of it. The listing says where each clone
is too (`Clones.Dirs`: its folder, and the folder under `~` as the window shows it, the first
clone of a repository when there are several), which the Service holds from the last listing
that worked, never stored, and a cloned row carries (`Row.Dir`, `Row.DisplayDir`), so its
drawer names it as a Worktrees drawer names a path.

Every repository in the set has a row in `security_repo_caps` for each of its four lists, which
the sweep gives it first (`syncSet`). One that leaves the set (unpinned, muted, its clone gone)
loses its rows, so its alerts stop showing (`ListShownAlerts` shows a repository's alerts only
while it has rows), kept with their times and never recorded as closed; one that comes back is
read afresh, its alerts' first-seen times as they were. When a location other than the clone
root couldn't be read (`Clones.Complete` false), a clone that may be there keeps its rows, unless
it is muted now. Clones that couldn't be listed at all leave the sweep the pinned repositories
alone, listed in part, so every clone followed before is kept, unread that sweep, and the
listing's failure is the sweep's error; rules that couldn't be read stop the sweep, since a
muted repository would be read without them.

A pin or a mute reaches the tab at once: core's relay hands `event.RepoRulesChanged` to the
`Sweeper` (`RulesChanged`), whose own goroutine resyncs the set from the rules and the clones
the sweeps found (`resync`), asking GitHub nothing, and tells the window. A repository muted or
unpinned stops showing; one pinned is followed, unread, and read by the next sweep; a clone
unmuted comes back with the next sweep, which lists the clones.

A clone the user makes reaches the tab at once too: the launcher's `Clone` and `CloneRepo` (the
tab's **Clone it**, on a pinned repository with no clone) tell `launcher.Config.Cloned`, which
core (`securityClones`) hands the `Sweeper` (`ClonesChanged`), whose loop lists the clones again
and syncs the set (`relist`), asking GitHub nothing, so the row shows as cloned and the window
hears it.

## The sweep

One sweep runs at a time (`running`): a timed one, a Check now, and the one the switch asks for
wait for each other. The `Sweeper`, a deferred desktop worker that is never bound, runs the
timed sweep on the periodic runner (`periodic.Job`): at once when it starts with the switch on,
then as often as `security.sweepInterval` says, from the end of each; nothing while the switch is
off. While the settings can't be read, `every` says the default interval, and the sweep, which
reads nothing unless it finds the switch on, tries them again then. Turning the switch on asks
for a full sweep at once (`every` says `asked`, a nanosecond, until it starts); turning it off
cancels the sweep running, which then stores nothing more and tells nothing. The sweep's stop is
in place before it reads the switch, so a switch turned off as it reads stops it too; and once
the Sweeper has heard a change of the switch, only `changed` keeps it (`heard`), so a read of the
settings that raced a quick off and on never loses the sweep the on asks for. The bound
`CheckNow` waits for a sweep running, then runs a full sweep and returns the status. The
Sweeper's own loop follows a change of the rules (below), tells the window and the menu bar of
each change of the switch, and runs the re-reads after a related merge ([what follows a sweep](follow-through.md)).

A sweep reads, in order:

1. **The set** (above).
2. **Dependabot**, in one call of `GitHub.SecurityAlerts` for the repositories in the set (core's
   `secalertsGitHub`, over the client's batched GraphQL read: 50 repositories a query, about a
   point each, a hundred alerts a page, and the rest of a repository with more read in page
   queries, up to ten pages, a thousand alerts; [the security
   reads](../budget-and-github.md#security-alerts)), with the branches of the fixes not yet
   resolved (`security_fixes` rows whose `closed_at` is NULL), whose pull requests the answer
   carries, with their checks and review, and the sweep records on each fix (`SetFixPull`); and
   with the Dependabot pull requests the open alerts last named that were open then
   (`dependabotPullNumbers`, `ListDependabotPulls`), read by their numbers in the same query (no
   connection, so no point more), so one an alert's update stops naming is still known (below).
   Every repository is asked about every sweep, which keeps whether its alerts are on current for
   nothing, but one GitHub last refused for want of a scope, which only a full sweep asks about
   again; the query is never skipped for it. One query of the call that fails for a reason not
   about one repository (GitHub erring on it, its rate limit, the network) while another goes
   through answers each of its repositories `github.AlertsFailed` (or `AlertsNeedScope`, refused
   for want of a scope), which their rows record (below) while every other answer is applied as
   ever, so one bad query never keeps the rest of the set from closing what GitHub closed. Only a
   call that fails as a whole, every query of it failed, leaves the rows as they were and is
   returned, or, refused for want of a scope, marks every row it asked about (`refusedDependabot`).
3. **Code scanning, secret scanning, and the generic secrets**, one REST read each
   (`CodeScanningAlerts`, `SecretScanningAlerts`), sent with the ETag the list's last answer
   carried, so GitHub answers a free 304 while nothing changed, at most `RestParallel` (4) at once,
   each repository's in turn, so the generic secrets follow what the default list just said.
   A list is read when it is due (`due`), by how its last read went: one GitHub said is off waits
   `DisabledFor` (a week) from when it said so, one it refused or hid `RefusedFor` (a day), since
   each read of it is a paid request, and one refused for want of a scope waits for a full sweep;
   one that failed, or was never read, is read at once; the generic secrets are read once every
   `GenericEvery` (a day) from their last listed read, only where secret scanning is on and while
   their switch is, and a read of them that didn't list is tried again at the next sweep. A full
   sweep reads every list. No REST read is sent while the REST budget is down to its last
   hundredth (the `Budget`, core's `secalertsBudget`: the gauge's REST window at or under
   `budget.Reserve`), which the sweep reads once, as these reads begin; the status then says until
   when (`HeldUntil`). A rate limit stops the reads left for that sweep.
4. **The clean-up** (`prune`): the alerts GitHub closed more than `ClosedKept` (30 days) ago (but
   a Dependabot alert whose advisory is open on some repository), the snoozes that ended, the
   triage of every card and alert no stored alert keys any more, and of every repository that the
   sweep no longer follows (no `security_repo_caps` row, `followedRepos`) and that has no alert
   stored, and the advisories' ranges no alert names.
5. **The open Go advisories' ranges and the clones' Go requirements**, while a Go advisory is
   open (`readRadius`, [the blast radius](blast-radius.md)): none read, and none kept, while none
   is.

A re-read after a related merge ([what follows a sweep](follow-through.md)) is a sweep too (`sweepWith` with `only`), of those
repositories alone, so it never syncs the set nor prunes.

A card's Refresh (the bound `Refresh`, `refresh.go`) is such a re-read too, of the card's
repositories alone, from every list that holds the card (`cardRepos`), and for its kind alone: a
Dependabot card's in one query, a code scanning card's code scanning lists, and a secret's
secret scanning list and, while their switch is on, the generic secrets' (`lists`, by the kinds
`only` names for each repository), each REST list with its ETag. It is full, as Check now is, so a
list GitHub said is off, refused, or refused for want of a scope is asked again, on those
repositories alone. It waits for a sweep running, leaves the status as the last whole sweep left
it, tells the window and the notices what it found, and returns the view, where a card whose
alerts all closed is gone; a card no longer shown, or the switch off, reads nothing.

Each sweep tells the window how far it has got, and the status says so while it runs ([what
follows a sweep](follow-through.md#how-far-a-sweep-has-got)).

### What each read learns

`security_repo_caps` keeps, per repository and list, what the reads learned (`capRow`): whether
the list is on (`capability`: `enabled`, `disabled`, or `unknown`, with `checked_at`), the ETag,
how the last read went (`read`: `unread`, `listed`, `disabled`, `refused`, `not-found`,
`needs-scope`, or `failed`, with `read_at` and GitHub's words in `problem`), the scopes a refusal
for want of one names, whether the list was cut (`truncated`), and how many GitHub counts open.

- **Dependabot:** a listed answer with alerts, or with GitHub saying they are on, is `enabled`;
  one saying they are off, with none listed, is `disabled`, and its read `disabled` too, so the
  row says Dependabot alerts are off there while the alerts it last listed keep showing, never
  closed; one whose setting GitHub refused, with none listed, leaves the capability as it was. Not found, refused, and refused for want of a scope
  (`AlertsNeedScope`) leave it too, and set `read`. A query that failed beside others that went
  through (`AlertsFailed`) is `failed`, in its words, and keeps everything else the row said (the
  capability, the count, whether the list was cut), as a REST read that failed does, so the
  next timed sweep reads it again and its row shows the alerts it last listed.
- **Code and secret scanning:** a 200 or a 304 is `enabled`; `ErrAlertsDisabled` is `disabled`
  (and forgets the ETag); a `*github.ScopeError` is `needs-scope`, its `Accepted` scopes kept;
  `ErrAlertsRefused` (a 404 included) is `refused`; anything else is `failed`, in words.

A read refused for want of a scope turns that list off on that repository alone: no timed sweep
reads it there until Check now asks again, and the same list elsewhere, and every other list
there, is read as ever. A whole Dependabot query GitHub refused so (`ErrScopeRefused`) marks the
row of every repository it asked about. The status names each kind with a list refused so, with
the scopes GitHub takes the read with (GraphQL's words parsed by `scopesIn`, `repo` when
they name none) and the command that grants one (`refreshCommand`: `gh auth refresh -s
security_events` when GitHub takes it, the narrowest, else the first named), written with
`textutil.ShellWord`.

### When an alert closes

An alert leaves only when a complete read of its list no longer lists it (`reconcile`): its row
is then `closed`, with `closed_at`, and the fixes it leaves with no alert open are resolved in
the same transaction (below). Never on a Dependabot answer that is `Partial`, `Truncated`,
or says the alerts are off (which lists none, saying nothing of what is open), nor on one that
isn't `AlertsListed`; never on a REST list GitHub cut (`Truncated`), a 304, a read that said the
list is off, was refused, or failed. A Dependabot answer whose setting GitHub wouldn't say
(`AlertsSettingUnknown`, as to an account without admin rights) is complete, so such a
repository's last alert still closes once fixed. A 304 records the open alerts of its list as
seen again (`TouchAlerts`). An alert listed open again is open again, its first-seen time kept,
and counts as new.

A list longer than a page is complete only once every page of it is read. A Dependabot answer
past ten pages stays `Truncated`, and one a page after the first failed for, or answered with
another count than the first page's, or left short of that count once the last page came, is
`Partial`, so an alert a cursor shifted past, as others closed or opened between pages, is never
taken for one closed. A REST list is read the same way, up to ten pages, and is `Truncated` only
past them, or on a next page the read won't follow; so a repository with more than a page of
alerts of a kind closes what GitHub closed on any sweep, Check now's, a timed one's, or a card's
Refresh.

An alert's Dependabot pull request is kept once its update stops naming it, as once it merged
([Dependabot's pull request, kept](follow-through.md#dependabots-pull-request-kept)).

Each sweep's `tally` holds the alerts it found first (each marked when found on
its list's first read), those GitHub closed (with what they said of themselves), the fixes it
resolved because their alerts closed, and the related pull requests it found newly merged: a
fix's, or an open alert's own Dependabot pull request. The event counts the first two; the
notices and the re-reads read the rest.

## Generic secrets

GitHub's default secret scanning list leaves out its generic types (`github.GenericSecretTypes`:
`password`, `generic_api_key`, `generic_high_entropy_secret`), so the sweep reads them apart, in
the list `generic-secrets`, with its own row, capability, and ETag, so its 304 and the default
list's never collide: the same REST read naming the types (`secret_type=password,...`), once a
day and on Check now, only where secret scanning is on and while `security.genericSecrets` is.
Its alerts are secret scanning alerts like any other, one card each, one row per number however
many reads list them. Which list holds a stored secret is told by its type (`listOwns`): a
complete generic read closes only generic secrets, and a complete default list only the others,
so neither ever closes the other's. With the switch off, none is read, and the stored ones stop
showing, never closed.

## The tables

`0118_security_alerts.sql`; `tableOwners` names secalerts for all five, and the queries are in
`internal/secalerts/internal/queries/`.

- `security_alerts`: one row per repository, kind, and number: `state` (`open` or `closed`, with
  `closed_at`), `severity`, `group_key`, `fields` (a JSON object, `store.EncodeJSON` of the
  `fields` type: the advisory, package, versions, and manifest; the rule, location, and message;
  the secret's type, location, and validity; never a secret), `dependabot_pr` and
  `dependabot_error` (JSON objects, NULL for none), `html_url`, GitHub's `created_at` and
  `updated_at`, and `first_seen_at` and `last_seen_at`.
- `security_repo_caps`: one row per repository and list, as above, plus `cloned`,
  `first_listed_at`, when a read first listed the list there, NULL while none has, which tells
  a first read (below), and, on the Dependabot row, `viewer_permission` ([what can't be
  read](warnings.md)), `default_oid`, and `archived` ([the blast radius](blast-radius.md))
  (`0121_security_reads.sql`).
- `security_advisories`: each open Go advisory's ranges, by GHSA ID ([the blast
  radius](blast-radius.md)).
- `security_fixes`: a fix launched for a card on a repository (its kind, group, and, for a
  secret's card, the alert's number), its task branch and worktree (the folder the launch made,
  which the rows find its session by), when it launched, its pull request once the sweep found
  it (`pr_number`, `pr_state`, `merged_at`, and `pr_closed_at`, when the sweep first found it
  closed unmerged, and its checks' overall state and review decision, `pr_checks` and
  `pr_review`, `0122_security_fix_checks.sql`), and `closed_at`, which resolves it. Each fix's launch writes its row as its
  session starts (`RecordFix`, below), `worktree` the worktree's absolute folder; the sweep reads
  the unresolved fixes' branches, records their pull requests, and resolves a fix (below). The
  rows compare `worktree` with each session's folder after expanding `~` on both sides
  (`Config.Home`), so a `~` form, as an older record may hold, still matches.
- `security_merges`: a related pull request the app saw merge, by repository and number, with
  GitHub's `merged_at`, when the app learned of it (`seen_at`), what a row says of it (`pull`, a
  JSON object), and the keys of the cards it relates to (`cards`, a JSON array, a Dependabot
  alert's its package's card): a row reads it merged until its alert closes, across a restart,
  and a bump that left the inbox with its merge is known only here. On a package's card a merge
  takes each advisory on its own (`rowFacts.took`): one whose version (its title's) reaches the
  advisory's first patched version, Dependabot's own pull request for the alert, or the pull
  request of a fix of that advisory not resolved, so a bump of lodash to 4.17.12 never waits for
  the advisory patched in 4.17.21. The full sweep's clean-up forgets one once no card it relates
  to has an alert open on its repository, and a read forgets a reopened alert's at once, unless
  an alert of its advisory there is stored open still.
- `security_triage`: a card, an alert, or a repository (`target`: `card`, `alert`, or `repo`, the
  last since `0129_security_repo_triage.sql`, which made the table again with the wider check,
  every row copied as it was) snoozed until a time or dismissed (exactly one), and, for a card,
  the keys of the alerts it held then (`alerts`, a JSON array, `[]` for an alert or a
  repository). A repository's `key` is its `repo.Name.Key`, owner/name in lower case.
  `0130_security_package_cards.sql` moved the cards' triage and the merges' cards from
  advisories' cards to packages' ([from advisory cards to package
  cards](cards.md#triage)).

Every time is stamped from the injected clock, in UTC.

## Cards, the order, and triage

`placeCards` groups the open alerts of the repositories in the set into cards by what fixes
them (a package, every advisory of it, a tool's rule, or one leaked secret), a row per repository, each in the
place the user's triage puts it; `order.go` shows each list in the order the user chose
(`SetSortOrder`), in sections; and `Snooze`, `Dismiss`, and `Restore` set a card, an alert, or a
whole repository aside, on this Mac alone: [cards, their order, and triage](cards.md).

## What each row says

Each repository's row says what is already happening about its alerts there, from what the app
already holds, asking GitHub nothing (`rows.go`). A view reads, once a change ([built once per
change](cards.md#the-view-built-once-per-change), `factsFrom`): the fixes not
resolved (`security_fixes`), the merges recorded (`security_merges`), the inbox's pull requests
(`Items`, core's `secalertsItems` over the inbox's snapshot: every list's, each with its head
branch, whether it comes from a fork, title, checks, review decision, and auto-merge bot), the
agent sessions (`Sessions`, core's `secalertsSessions` over the sessions' list: every one it
lists, newest first, those that ended lately included, each with whether its agent is at work,
`Active`, which core's `activeSession` says of starting, working, needing an approval or an
answer, and running where it can't be asked how it is, never of idle, failed, or ended; none
while the app doesn't follow sessions), and what Autopilot does on the related pull
requests (`Routines`, core's `secalertsRoutines`: a match open on the item, at its step, else
the routine due to run next there, with its first step and when; none while Autopilot is off,
as its own settings say). A source that can't be read is logged and says nothing, so the tab
still shows every alert; the chips read the first and the third alone.

A row's related pull requests are, each once by number, by the first rule that relates it (the
three of the chip, below): the fix's (the one the sweep found from its branch, else the inbox's
from that branch), the alert's own Dependabot pull request, and the inbox's that bump the
package to its first patched version or past it; a merge the app saw marks one merged before a
sweep reads it, and one that left the inbox with its merge still relates. Every context that
applies is listed, in the order of `RowState`; the first sets the row's `State` and is its
`Context`, and the rest are its `Lines`, for its drawer:

| State | What applies | Context |
|---|---|---|
| `fixing` | a session at work (`Active`) in a fix's task worktree (`paths.Same` with `security_fixes.worktree`), on its repository, its pull request not merged; once it is idle or ended the row falls through to its pull request | `Session` (ID, agent, `Active`, `NeedsYou`, `Ended`, `Since`, `CanFocus`), the fix's `Pull` once known, which the drawer lists too |
| `session` | a session at work on an open related pull request the inbox holds | `Session`, `Pull` ("on #12") |
| `routine` | an Autopilot routine on such a pull request | `Routine` (ID, name, what it does next), `Pull` |
| `fix-open` | the fix's pull request open | `Pull`: its repository, number, page, checks (`Checks`, and `ChecksState`: passing, failing, running, or none) and review, from the inbox's card while it holds it (with its item, which opens the review sheet, and title), else from the sweep's read of the fix's branch |
| `dependabot-open` | Dependabot's own pull request open | `Pull`, its checks from the inbox, else from the same Dependabot query (`statusCheckRollup`), with `ChecksFailing` (FAILURE or ERROR, for **Fix checks on #12**) and `AutoMergePending` (an auto-merge bot approved it, or GitHub's auto-merge is on) |
| `bumped` | another pull request bumps the package past the first patched version | `Pull` with `BumpsTo` ("#45 bumps it to 0.31.0") |
| `waiting` | a related pull request merged, the alert open: waiting for GitHub (code scanning: for the next analysis) | `Pull` with `MergedAt`; `StillWaiting` a day (`WaitingFor`) after the merge |
| `resolve` | a secret's related pull request merged: a secret never closes on a merge, so its last step is **Resolve on GitHub** | `Pull` |
| `behind` | a row the clones alone raise on a repository whose alert of the advisory GitHub closed, its clone behind and still requiring a version it covers ([the blast radius](blast-radius.md)) | none |
| `maybe-fixed` | such a row with no alert, Dependabot alerts on, and its clone behind GitHub: it may already be fixed | none |
| `dependabot-failed` | Dependabot said it couldn't open a pull request | `DependabotError`, its own words |
| `snoozed`, `dismissed` | the user's triage, where it puts the row | `SnoozedUntil` |
| `todo` | nothing above | none |

`RowState.Ticked` is `todo` and `dependabot-failed`, which the Fix dialog ticks; `Asks` adds
`resolve`, which the badge's mark and the menu bar count, since only the user can resolve a
secret on GitHub. `behind` and `maybe-fixed` are neither: fetching the clone tells. A fix's
session stops counting once its pull request merged, and a merge waiting comes before
Dependabot couldn't, so a fix that merged never reads as to do again.

Whatever its state, each row carries what is under way about it there, for the window's own
components: `Sessions`, the sessions of its fixes, each in its fix's task worktree, newest first,
ended ones included (`rowSessions`), which the window finds by ID in its own list of the sessions
(the one the inbox's cards follow) for its session tag and panel (a session that list lacks, as a
sample's, is drawn from its `Dir`, `Prompt`, and `LaunchedAt`), so the tag rides along once the
row falls through to its pull request, and `Pulls`, its related pull requests, each once with
where it stands. Each card sums its rows' (`sumWork`: `Card.Sessions`, `Card.Pulls`), for its
next move.

## Fixes launched

The Fix dialog launches each repository it ticks through the launcher's `LaunchRepo`, naming the
alert it fixes (`RepoLaunchRequest.Alert`); the launcher reads it through core's `launchAlerts`
over `OpenAlert`, and, the moment its session starts, hands core the fix (`launcher.FixRecorder`,
the same `launchAlerts`), which records it here with `RecordFix(ctx, s, LaunchedFix)`: the
alert's key, the task branch its worktree was made on (`worktree-sec-<slug>-<YYYYMMDD>`), that
worktree's absolute folder, and when it started. `RecordFix` is a function, not a bound method,
so the window never reaches it, and a fix is recorded from Go whatever the dialog does next, its
window closed included. It reads the alert's key (`parseAlertKey`, the inverse of `alertKey`),
finds the alert as stored, open or not, whatever the switch says, since the launch read it open
a moment before (`ErrUnknownAlert` for one never stored; `ErrBadFix` for a key that isn't one, no
branch, or a worktree that isn't absolute), and stores its card's fix on the repository
(`AddFix`): a Dependabot or code scanning alert's fix is its card's group's there, a secret's its
one alert's. A fix already recorded on the branch is kept as it was while it is unresolved and of
the same card; one resolved, or of another card, is the branch's past (a task's name taken again
the same day once the morning's fix merged and its branch was deleted), so the new fix replaces
it, its pull request forgotten. It then tells the window the tab changed, so the row shows the
fix's session at once. A record that fails is tried once more by the launcher, which then says
in the launch's notice that the fix started unrecorded.

While [a source stands in](source.md), every open alert reads as a sample (`OpenAlert.Sample`), which
the launcher refuses to fix ("Fix is off on sample alerts: their repositories are samples, not
yours.", `launcher.ErrSampleAlert`), and `RecordFix` refuses one all the same
(`ErrSampleRepository`), so no sample's fix ever reaches the user's tables.

From the record on, the row follows the fix through every state (`rows.go`, above): **Fixing**
while its session's agent works or waits for an approval or an answer in its task worktree (its
pull request beside it once the inbox or the sweep knows it from the branch); once the session is
idle or ended the row falls through to its pull request, **PR open**, the session's tag still
beside it; **Waiting for GitHub** from the merge (a day on, **Still waiting**); and gone once a
complete read no longer lists the alert, the fix resolved in that read's transaction. A secret's
merged fix reads **Resolve on GitHub** until someone resolves it there. A session that stopped
with no pull request known has the repository read once ([what follows a
sweep](follow-through.md#when-a-fixs-session-stops)); one that ended with none leaves the row to
do again, its tag beside it.

## The blast radius

A Go package's card also has a row for each clone in the set with no alert of it whose
`go.mod`, at origin's default branch, requires its module at a version any of its ranges
covers, from the clones alone, asking GitHub only for the advisory's ranges; what it says turns
on whether Dependabot alerts are on there and whether the clone is GitHub's commit, and a
repository whose alert of it GitHub closed while its clone is behind reads `behind`. A repository
set aside whole raises no such row ([triage](cards.md#triage)). How the clones are read and what
it costs, the rows, and a fix of one are in [the blast radius](blast-radius.md).

## Fixes, and when each kind clears

A fix is resolved (`closed_at`, `ResolveFix`) inside the transaction of the read that shows it
done, so a resolved fix's branch is asked about no more: once a complete read of the list that
holds its card (a generic secret's is the generic secrets' read) leaves an alert of the card
stored on its repository and none open (`resolveFixes`: a secret's card is its one alert), or
once its branch's newest pull request has stayed closed unmerged for `FixClosedFor` (a day,
from `pr_closed_at`; `recordFixPulls`), so one reopened, or a new one from the branch, within
it is followed as ever. The fixes whose alerts that read closed are told (below); one whose
alerts closed before is resolved with nothing to tell. A read in part, cut short, or that failed
resolves none, and a read of a repository with no fix of its kind unresolved as the sweep began
(`sweepRun.fixes`) asks nothing of the fixes.

- **Dependabot:** GitHub closes the alert about a minute after the fix reaches the default
  branch. The row reads `waiting` from the merge (the sweep's own query, or the inbox's merge
  before that, recorded in `security_merges`) until a complete read no longer lists it, and says
  so a day on (`StillWaiting`), a bump's merge included.
- **Code scanning:** closes after the next analysis of the default branch, which the merge's
  push starts; the row reads `waiting` meanwhile, the window wording it "for the next analysis".
- **Secret scanning:** never closes on a merge. The row reads `resolve` from the merge, and still
  asks, until someone resolves it on GitHub and a read no longer lists it.

## Re-reads, a fix's session, and the inbox

A related merge has its repository read again for an hour, a fix whose session stops with no
pull request known has its repository read once, and the inbox reads the related pull requests
it doesn't hold: [what follows a sweep](follow-through.md).

## Related pull requests

The bound `Related` gives the chip on the inbox's pull requests (`related.go`): each that relates
to an alert, open or just fixed (closed in the last `JustFixed`, a day), by one of three exact
rules, all free:

1. **From a fix** (`RelatedFix`): its head branch is the task branch a fix's launch recorded in
   that repository, or it is the pull request the sweep found from it; never one from a fork
   (`InboxPull.IsCrossRepository`), whatever its branch's name.
2. **Dependabot's own** (`RelatedDependabot`): the alert's `dependabotUpdate.pullRequest` names
   it.
3. **It bumps the package** (`RelatedBump`): `internal/bump` reads one package and a target
   version from its title, the advisory's package (ignoring case, or as its ecosystem compares
   names) at its first patched version or past it (`internal/semver`, a leading `v` aside; a
   version semver can't compare counts only when it is the patched one as written), in a
   repository with that advisory open, and, when the title names a folder, a manifest in it
   (`bumpsIn`, [by ecosystem](units.md#the-folder-a-bump-names)): *in /web* is
   `web/package.json`'s, never `tools/package.json`'s, and *in /* the root's alone; a title
   that names none relates to every manifest, as it can't tell. A merge the app recorded reads
   its folder and its version again from the title it keeps (`titleUpdate`,
   `rowFacts.relatesTo`): a card's row, which holds every manifest of its repository, waits on a
   bump merged in `/web` while any of its alerts is in a manifest there, and a [fix
   unit](units.md), one manifest's, only when its manifest is; on a package's card, each alert
   only for a merge that took its own advisory (the `security_merges` table, above).

`Related` holds `Enabled` and `Pulls`, one `RelatedItem` per item (`ItemID`, `Repo`, `Number`)
with a `Chip` per card, related by the strongest of the three rules any alert of the card there
meets, and worked out from every alert of the card on the repository: its `CardKey` (a
Dependabot alert's its package's card; `""` once every one of them closed, with `Fixed`), `Kind`,
`By`, `Severity`, the worst alert's advisory's `GHSA`, the rule's `Tool` and `RuleID`, or the
secret's `SecretType`, the alert's `Summary` for the hover, and its `URL`. Nothing while the switch
is off. What a view relates is remembered for `RereadFor` (`rememberRelated`) on every read of
it, a view as last built included, for the merges. The chips are built once per change too
([the view, built once per change](cards.md#the-view-built-once-per-change)).

## Notices

What a sweep finds is told through `Notices` (core's `secalertsNotices`, which records each as an
entry about no item and gathers its banner, so a burst of more than three sums up in one, as the
inbox's do), of four kinds (`NoticeKind`, each a `notifyprefs` kind with its own switch in
Settings → Notifications): a newly leaked secret (`security_secret`, on by default), a new
critical alert (`security_critical`, on), a new high one (`security_high`, off), and a fix's alert
closed (`security_fixed`, off). A secret is told as a leaked secret alone, never a critical alert
too, though it ranks critical; a low-severity alert, one on a development dependency, and a
medium one raise none. Each card that new alerts joined is told once (`newCardNotice`: its worst
alert's title, what fixes it, and where; its one repository, or the repositories named, opening
the alert, or a many-repository advisory's page), a leaked secret first: two new advisories of
one package are one notice. Each notice names the card it is about (`Notice.Card`, the card's
key, a Dependabot alert's its package's card, which core records as the notification's
`SecurityCard`, the `security_card` column `0120_notification_cards` adds), so a click opens
that card in the tab whatever page it names; one that sums up alerts of many cards names none,
and a click on it opens the tab itself. A notification recorded before package cards names an
advisory's card (`dependabot:<GHSA ID>`), which the notifications keep as they were: the window
opens the package card that holds that advisory now (`findCard`, [the Security
tab](../frontend/security-tab.md)), so a banner delivered then still lands.

**A first read sums up.** An alert found on its list's first read (`firstRead`: no read of that
list on that repository has ever listed it, `first_listed_at` NULL, as for a repository newly
pinned or cloned, a list GitHub just turned on, or one only ever refused; a list that listed,
was refused, and lists again isn't one) was there already: such alerts are summed up in one
notice of each kind (*"3 critical alerts already open"*, `firstReadNotice`), never one each,
naming their card when they are all on one (`oneCard`).
While the generic secrets are off, every sweep has their lists forget they ever listed, so the
read after they are turned on again is a first read. The first sweep after the switch turns on,
whichever takes the slot (the timed one `pending` asks for, or a Check now before it, which
then clears `pending`, so no second full sweep follows: `takePending`), takes every alert it
finds for one found on a first read, so turning the tab on, or on again, sums up what is open. A sweep
the switch stopped tells nothing, and none runs while it is off.

**A repository set aside whole tells nothing.** The alerts a sweep found open, new or on a first
read, on a repository the user snoozed or dismissed whole as the sweep ends (`notSetAside`, by
`security_triage`) raise no notice: they join it in Snoozed or Dismissed as they open. Its fixes
whose alerts closed are told as ever, and once it is brought back its new alerts are told again.

## The bound service and the event

Bound through `boundOptions`, each result's lists never nil (`internal/core/bound_test.go`):

- `Cards(ctx) (View, error)`: `Version`, `Enabled`, and the cards in `Open`, `Snoozed`, and
  `Dismissed`, and `Samples`, true while a source stands in (below).
- `CardsIfChanged(ctx, version) (CardsRead, error)`: the view's `Version` now, and its `View`
  only when that isn't `version`, null otherwise ([the view, built once per
  change](cards.md#the-view-built-once-per-change)).
- `Status(ctx) (Status, error)`: `Enabled`, `Sweeping` (a sweep whose `Progress` runs, or the one
  the switch or the user's own alerts coming back asked for, `pending`, about to; [what follows a
  sweep](follow-through.md#how-far-a-sweep-has-got)), `SweptAt`, `Error`,
  `Repos`, `Open`, `Summary` (as the switch turned on says it: *"Dependabot alerts on 18 of 20
  repositories, code scanning on 12, secret scanning on 12. Nothing open."*), `Learned` (its first
  sentence alone, without the alerts open, which the tab's empty list says), `Lists` (each list's `Enabled`,
  `Disabled`, `Unknown`, `Unreadable` counts, the generic secrets' only while their switch is on),
  `Unreadable` (the rows whose last read didn't list), `AdminOnly`, `Scopes` (`ScopeProblem`: the
  kind, the scopes, the command, GitHub's words), `Hidden`, and `HeldUntil` ([what can't be
  read](warnings.md)), and `Progress`, how far the sweep reading now has got (above), null while none
  reads. After a restart, `SweptAt` is the newest read stored until a sweep ends.
- `SetWarningsHidden(ctx, keys, hidden) (Status, error)`: hides the page's warnings on this Mac,
  or shows them again ([what can't be read](warnings.md)).
- `CheckNow(ctx) (Status, error)`: a full sweep, then the status; nothing while the switch is off.
- `Snooze(ctx, targets, days)`, `Dismiss(ctx, targets)`, `Restore(ctx, targets) (View, error)`:
  each `Target` a card's `Key`, an alert's `Key`, or a repository's (`of: 'repo'`, a row's
  `RepoKey` or a Repo-order section's `Repo`).
- `SetSortOrder(ctx, order) (View, error)`: keeps the tab's order ([the
  order](cards.md#the-order)), returning the view in it.
- `Related(ctx) (Related, error)`: the inbox's pull requests that relate to an alert (above).
- `OpenAlert(ctx, key) (OpenAlert, error)`: the open alert with that key, or the row with that key
  the clones alone raise ([the blast radius](blast-radius.md)) (`open.go`), whatever
  the user's triage set it aside as, with its own part (`Advisory`, its own advisory on its package's card, `Rule`, or `Secret`),
  its row's `Alert`, and `Sample` while a source stands in, or `Found` false for one not open, of a repository the sweep no longer
  reads, a generic secret while their switch is off, and any while the switch is off. It asks
  GitHub nothing. A fix of an alert is filled in from it: core's `launchAlerts` hands it to the
  launcher as a `prompts.Alert` (`promptAlert`), for a repository's launch with a prompt for
  security alerts and for the prompt editor's preview, so secalerts never imports the launcher.

The view's `Badge` and `Asking`, each card's `States` and `Asks`, and each row's `State`,
`Context`, `Lines`, and `StillWaiting` are the rows' context (above); a row's `Lines` and a
card's `States` are never nil, and a context's parts are null when they don't apply. A card's
`Blast` and a row's `Blast` are the blast radius's, null for the rest, their lists never nil; a
row's `AdminOnly` is never nil. A row's `RepoKey` names its repository for the repository's
triage, and its `SnoozedUntil` and `DismissedAt` are that repository's own triage where it puts
the row, `""` otherwise; a `Section`'s `Repo`, `SnoozedUntil`, and `DismissedAt` are the same on
a Repo-order heading, `""` on every other ([cards, their order, and triage](cards.md)).

The closed sets are named string types, all their constants in `enums.go`: `Kind`, `Severity`,
`List`, `Capability`, `Read`, `Permission`, `Scope`, `Validity`, `PullState`, `ChecksState`,
`TargetOf`, `RowState`, `RelatedBy`, `NoticeKind`, and `SortOrder`.

`event.SecurityProgress` (`security:progress`) tells how far a sweep has got while it runs (above).
`event.SecurityUpdated` (`security:updated`, registered in `main_desktop.go`) tells the window
and the menu bar after each sweep that read, each re-read, each triage, and each change of the
switch (the Sweeper's loop, `switched`): the open alerts and the cards they make, set aside or
not, the badge, and the alerts the sweep found first and those GitHub closed (0 for any other
change).

## The menu bar

The menu bar's Security group ([`internal/menubar`](../menubar.md#the-security-group-securitygo))
lists the cards that ask (the badge's mark), worst first, in the tab's own order: core's
`ShellSecurity` (the desktop shell's `Security`) reads them from `Cards` (`securityMenu`: each
named by what fixes it, the package, the tool and rule, or the secret's type, a package's
tooltip its one advisory's summary or how many it holds and its worst's, with the
repositories whose rows count, and whether the switch is on). It adds nothing to the icon's number, which stays the
inbox's, and shows nothing while the switch is off. The shell reads it again on every
`event.SecurityUpdated` and at its start, and, while the switch is on, on every
`event.InboxUpdated`, `event.SessionsUpdated`, and `event.AutopilotUpdated`, whose changes the
rows read. A click on a row opens its card in the Security tab: `SecurityOpen` brings the window
forward with `event.RevealItem`'s `Security`, the card's key. A banner of the tab's kinds opens
the card its notification names (`SecurityCard`; one recorded before package cards names an
advisory's, `dependabot:<GHSA ID>`, and opens the package card that holds that advisory now),
or, for one recorded before cards were named, the card of the alert's or one of its advisories'
page (its notice's `URL`, `findCardByURL`), opening the page on GitHub once the tab no longer
holds it; one that names neither, summing up many cards, opens the tab.

## A source standing in

A build from source can stand another source of alerts in for the Service's own, the
inspector's sample alerts: [A source standing in](source.md).

## What core adapts

secalerts declares its narrow interfaces, which `internal/core/adapters_secalerts.go` adapts:
`GitHub` (`secalertsGitHub`, the shared client with the borrowed token; a build from source can
stand fixtures in for it), `Repos` (`secalertsRepos`), `Settings` (`securitySettings`), `Budget`
(`secalertsBudget`), `Items` (`secalertsItems`), `Sessions` (`secalertsSessions`), `Routines`
(`secalertsRoutines`), `Manifests` (`secalertsManifests`, the Deps page's read of the clones,
`goClones` converting it), and `Notices` (`secalertsNotices`, its kinds mapped by
`securityNoticeKinds`, which `TestEverySecurityNoticeIsAKindOfNotification` holds to
`notifyprefs.SecurityKinds`); core also hands it the inbox's merges (`securityOutcomes`), the
clones the user makes (`securityClones`), the fixes the launcher starts (`launchAlerts`, through
`RecordFix`), the sessions' changes (`SessionsChanged`), the inbox's refresh for the related pull
requests it doesn't hold (`Inbox`, `secalertsInbox`), and the shell its cards (`ShellSecurity`). It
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
sends, its ETags, a list GitHub refused asked again, and nothing read for a card not shown or
while off (`refresh_test.go`). `checknow_test.go` closes an alert GitHub closed on a repository's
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
in, sweeps and triages it, and puts the user's own back, every row of the five tables as it was,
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
