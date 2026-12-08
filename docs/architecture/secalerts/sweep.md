# The sweep and its reads

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`sweep.go`](../../../internal/secalerts/sweep.go), [`repos.go`](../../../internal/secalerts/repos.go), [`reads.go`](../../../internal/secalerts/reads.go), [`refresh.go`](../../../internal/secalerts/refresh.go) · See also: [The security reads](../budget-and-github.md#security-alerts), [what follows a sweep](follow-through.md)

Which repositories a sweep reads, what it reads of each and in what order, what each read
learns, when an alert closes, and the generic secrets, read apart. The tables it writes are in
[the package's note](README.md#the-tables).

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
Sweeper's own loop follows a change of the rules (above), tells the window and the menu bar of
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
   The reads store what they found one at a time (`sweepRun.stores`): SQLite takes one writer at
   a time anyway, and a read waiting there waits as long as it takes, where waiting on the write
   lock itself ran out of SQLite's busy timeout on a slow disk and stopped every read still under
   way.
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
4. **The clean-up** (`prune`): the alerts GitHub closed more than `ClosedKept` (35 days, so [the trend](lenses.md#the-trend) always has its closes; the view reads them for `ClosedRead`, 30) ago (but
   a Dependabot alert whose advisory is open on some repository), the snoozes that ended, the
   triage of every card and alert no stored alert keys any more, and of every repository that the
   sweep no longer follows (no `security_repo_caps` row, `followedRepos`) and that has no alert
   stored, the merges none of whose cards has an alert open on their repository
   (`pruneMerges`), and the advisories' ranges no alert names.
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
alerts all closed is gone; a card no longer shown, or the switch off, reads nothing. A
repository's card (`repo:<owner>/<name>`, [the repository lens](lenses.md)) is re-read the same
way, on its repository alone and for every kind (`repoCardRepo`): its Dependabot query and its
code scanning, secret scanning, and generic secrets' lists, the same reads a card of each kind
sends, no other.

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
