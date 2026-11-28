# internal/secalerts

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/secalerts`](../../internal/secalerts), [`internal/securityprefs`](../../internal/securityprefs) · See also: [The security reads](budget-and-github.md#security-alerts)

`internal/secalerts/` is the Security tab's core, behind a Labs switch that is off on every
install: it reads every open Dependabot, code scanning, and secret scanning alert on the
repositories the user clones and pins, keeps them in four tables it owns, groups them into cards
by what fixes them, and keeps the user's own triage of them, on this Mac alone. It writes nothing
to GitHub, and never stores a secret. The window's tab, the context of each row, the fixes, and
the blast radius are later work; this note says what the core does, and which of its tables
those read.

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
Each is in once, by its key, cloned when any clone is of it.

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
`CheckNow` waits for a sweep running, then runs a full sweep and returns the status.

A sweep reads, in order:

1. **The set** (above).
2. **Dependabot**, in one call of `GitHub.SecurityAlerts` for the repositories in the set (core's
   `secalertsGitHub`, over the client's batched GraphQL read: 50 repositories a query, about a
   point each), with the branches of the fixes not yet resolved (`security_fixes` rows whose
   `closed_at` is NULL), whose pull requests the answer carries and the sweep records on each fix
   (`SetFixPull`). Every repository is asked about every sweep, which keeps whether its alerts
   are on current for nothing, but one GitHub last refused for want of a scope, which only a full
   sweep asks about again; the query is never skipped for it.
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
4. **The clean-up** (`prune`): the alerts GitHub closed more than `ClosedKept` (30 days) ago, the
   snoozes that ended, and the triage of every card and alert no stored alert keys any more.

A read with no token to read with, or one GitHub refused even after the token was borrowed again
(`ErrSignedOut`, which core's adapter wraps around `github.ErrNotLoggedIn`, `ErrGHNotFound`, and
a 401, `github.IsBadCredentials`), stops the sweep, leaving every row as it was. The clones that couldn't be listed,
no token, or a whole Dependabot query that failed are the sweep's error, which the status words
(`Status.Error`) and the periodic runner logs; a read that failed on one repository is recorded
on its row instead, and the sweep logs how many did, with the first one's words. A sweep that
read emits `event.SecurityUpdated` (below), counting what each read changed once its
transaction committed.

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
  (`AlertsNeedScope`) leave it too, and set `read`.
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
is then `closed`, with `closed_at`. Never on a Dependabot answer that is `Partial`, `Truncated`,
or says the alerts are off (which lists none, saying nothing of what is open), nor on one that
isn't `AlertsListed`; never on a REST list GitHub cut (`Truncated`), a 304, a read that said the
list is off, was refused, or failed. A Dependabot answer whose setting GitHub wouldn't say
(`AlertsSettingUnknown`, as to an account without admin rights) is complete, so such a
repository's last alert still closes once fixed. A 304 records the open alerts of its list as
seen again (`TouchAlerts`). An alert listed open again is open again, its first-seen time kept,
and counts as new. Each sweep counts the alerts it found first and those GitHub closed, for the
event.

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

`0118_security_alerts.sql`; `tableOwners` names secalerts for all four, and the queries are in
`internal/secalerts/internal/queries/`.

- `security_alerts`: one row per repository, kind, and number: `state` (`open` or `closed`, with
  `closed_at`), `severity`, `group_key`, `fields` (a JSON object, `store.EncodeJSON` of the
  `fields` type: the advisory, package, versions, and manifest; the rule, location, and message;
  the secret's type, location, and validity; never a secret), `dependabot_pr` and
  `dependabot_error` (JSON objects, NULL for none), `html_url`, GitHub's `created_at` and
  `updated_at`, and `first_seen_at` and `last_seen_at`.
- `security_repo_caps`: one row per repository and list, as above, plus `cloned`.
- `security_fixes`: a fix launched for a card on a repository (its kind, group, and, for a
  secret's card, the alert's number), its task branch and worktree, when it launched, its pull
  request once the sweep found it (`pr_number`, `pr_state`, `merged_at`), and `closed_at`, when
  its alert closed, which resolves it. The sweep only reads the unresolved fixes' branches and
  records their pull requests; the launches write the rows, and what follows a fix sets
  `closed_at`.
- `security_triage`: a card or an alert snoozed until a time or dismissed (exactly one), and, for
  a card, the keys of the alerts it held then (`alerts`, a JSON array).

Every time is stamped from the injected clock, in UTC.

## Cards

`placeCards` groups the open alerts of the repositories in the set into cards, by `cardKey`:

- **Dependabot**, by advisory: `dependabot:<GHSA ID>`, severity GraphQL's (`MODERATE` is medium;
  a word this build doesn't know is medium, so no alert is ever hidden for it).
- **Code scanning**, by tool and rule: `code-scanning:<tool>/<rule ID>` (the rule's name when it
  has no ID, `#<number>` when it has neither), severity its `security_severity_level`, or, when
  it gives none, the rule's own (`error` high, `warning` medium, `note` and `none` low).
- **Secret scanning**, one card per alert, whatever its type: the card's key is the alert's own
  (`secret-scanning:<owner/name>#<number>`), while its `group_key` stays the secret's type, which
  the card names. GitHub gives a secret no severity; a leaked one is critical.

An alert's key is `<kind>:<owner/name>#<number>`, the name in lower case. A card has a row per
repository (its alerts, worst first, then by number), its severity the worst, its title the
advisory's summary, the rule's name, or the secret type's, and its kind's part (`Advisory`,
`Rule`, or `Secret`) from its newest alert. A Dependabot card each of whose alerts is on a
development dependency is `DevelopmentOnly`. The default order is Level: leaked secrets first,
then by severity, a development-only card after the others of its level, then those on more
repositories, then the newest; rows worst first, then the newest, then by name. A row says how
the last read of its list went (`Read`, `Problem`), so one that can't be read now shows the
alerts last listed and says so, never none; whether GitHub counts more open there than it listed
(`Truncated`); and whether the repository is pinned, by its own rule or its org's (`Pinned`),
read from the rules as the view is built. The sort orders the plan adds later (Recent, Repo,
Org) and the rows' states (`RowState`) aren't declared yet.

## Triage

`Snooze` (the inbox's lengths: `snooze.MinDays` to `MaxDays`, ending at the same time of day),
`Dismiss`, and `Restore`, the undo of either, each take a list of `Target`s, a card (`TargetCard`,
its key) or an alert (`TargetAlert`), in one transaction, and return the view; GitHub never hears.
A card set aside takes the alerts it holds then, whose keys `security_triage.alerts` records;
an alert that joins it later is open, and brings the card back with it, the alerts set aside
staying where they were. An alert set aside alone leaves the rest of its card; a card part of
whose alerts are set aside shows in each place, with the alerts set aside there, and its own
times (`SnoozedUntil`, `DismissedAt`) only where its own triage puts it. A snooze ends at its
time on its own, and the next sweep forgets it.

## The bound service and the event

Bound through `boundOptions`, each result's lists never nil (`internal/core/bound_test.go`):

- `Cards(ctx) (View, error)`: `Enabled`, and the cards in `Open`, `Snoozed`, and `Dismissed`.
- `Status(ctx) (Status, error)`: `Enabled`, `Sweeping`, `SweptAt`, `Error`, `Repos`, `Open`,
  `Summary` (as the switch turned on says it: *"Dependabot alerts on 94 of 99 repositories, code
  scanning on 79, secret scanning on 61. Nothing open."*), `Lists` (each list's `Enabled`,
  `Disabled`, `Unknown`, `Unreadable` counts, the generic secrets' only while their switch is on),
  `Unreadable` (the rows whose last read didn't list), `Scopes` (`ScopeProblem`: the kind, the
  scopes, the command, GitHub's words), and `HeldUntil`. After a restart, `SweptAt` is the newest
  read stored until a sweep ends.
- `CheckNow(ctx) (Status, error)`: a full sweep, then the status; nothing while the switch is off.
- `Snooze(ctx, targets, days)`, `Dismiss(ctx, targets)`, `Restore(ctx, targets) (View, error)`.

The closed sets are named string types, all their constants in `enums.go`: `Kind`, `Severity`,
`List`, `Capability`, `Read`, `Scope`, `Validity`, `PullState`, and `TargetOf`.

`event.SecurityUpdated` (`security:updated`, registered in `main_desktop.go`) tells the window
after each sweep that read, and each triage: the open alerts and the cards they make, set aside
or not, and the alerts the sweep found first and those GitHub closed (0 for a triage).

## What core adapts

secalerts declares its narrow interfaces, which `internal/core/adapters_secalerts.go` adapts:
`GitHub` (`secalertsGitHub`, the shared client with the borrowed token; a build from source can
stand fixtures in for it), `Repos` (`secalertsRepos`), `Settings` (`securitySettings`), and
`Budget` (`secalertsBudget`). It never imports the launcher, the inbox, settings, the sessions,
the worktrees, core, the desktop shell, the notifications, Autopilot, localrepos, or the budget
(`internal/repoguard/deps_test.go`); `internal/securityprefs` is a leaf that imports only prefval.

## Tests

The service's tests run on `testutil.DB` with a fake GitHub behind the real client (an
`httptest` server answering githubtest's fixtures, renamed to each query's aliases). The
`Sweeper` and the real Service's `every`, `timed`, and `changed` run in a `testing/synctest`
bubble, the database opened inside it and GitHub an in-process stand-in (`memGitHub`), which
also shows four REST reads in flight at most, Check now waiting for the sweep running, and the
switch's races. A sweep of the fixtures' secret and generic answers, both holding
`githubtest.LeakedSecret`, checks that no part of it is in any column of the four tables, the
view, the status, or the log.
