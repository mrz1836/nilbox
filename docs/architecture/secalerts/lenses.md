# The lens, repository cards, the posture, and the trend

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`lens.go`](../../../internal/secalerts/lens.go), [`repocards.go`](../../../internal/secalerts/repocards.go), [`posture.go`](../../../internal/secalerts/posture.go), [`trend.go`](../../../internal/secalerts/trend.go) · See also: [cards](cards.md), [fix units](units.md), [the Security tab](../frontend/security-tab.md)

What the tab's cards are of (its lens), the repository lens's cards, where the open alerts
stand in either lens (the posture), and how many opened and closed each of the last 30 days
(the trend). Each reads what the sweeps stored, asking GitHub nothing.

## The lens

`Lens` is `repo` (a card per repository, the default) or `fix` (a card per fix: a package's
bump, a rule, or a leaked secret, [cards](cards.md#cards)), one choice for every list, kept
across launches under `security.view.lens` (`KeyLens`), which secalerts alone writes: the bound
`SetLens` writes it and reads it back in one transaction on the Config's own pool (`keepChoice`,
which `SetSortOrder` shares), refuses a lens this build doesn't know in words
(`ErrUnknownLens`: "Show the Security tab by repository or by fix."), and returns the view in
it; a value it doesn't know reads as `repo`. The order and the lens are read together
(`keptView`, `viewPrefs`) and are both part of the view's key ([the view, built once per
change](cards.md#the-view-built-once-per-change)), so a change of either builds the view
afresh, and a read after it never takes a view a read before it was building.

The bound `CardsIn` reads the view in the lens it is given without keeping it (`builtIn`; a lens
this build doesn't know is refused, as `SetLens` refuses one), sent only when its version isn't
the one the window holds, as `CardsIfChanged`: the window shows a card asked for from outside the tab in
that card's own lens for that visit alone, and the prompt editor reads the alerts by fix
whatever the lens. The view as last built is kept apart in each lens (`viewCache.byLens`), so a
read in one never drops the other's, which every other read (the status, the menu bar, a
triage) takes in the lens kept.

A view holds its lens's cards alone, so its JSON never carries both (`View.Lens`):

- **By fix:** `Open`, `Snoozed`, and `Dismissed` hold the cards, and `Shown` each list in the
  order, in sections of `Cards` ([the order](cards.md#the-order)).
- **By repository:** `Open`, `Snoozed`, and `Dismissed` are empty, and `Shown` holds each list
  in sections of `Repos`, the repositories' cards (below).

Every `Section` holds both lists, the other lens's empty, never nil. The view's `Badge` and
`Asking` count the Open list of its lens, so the tab's badge is always the count its Open list
shows. Whatever the lens, a build keeps the cards by fix of each list (`viewBuild.byFix`): the
menu bar lists them (`OpenCards`, a function, since the runtime binds every method of the
Service), a card's `Refresh` finds its repositories in them, and they say when the view next
changes on its own (`expiresAt`, with the fix units waiting for GitHub). In the repository lens
they are built lean (`placing.repoLens`), as those read them alone: their rows list no alert one
by one, no session, and no pull request.

## Repository cards

`RepoCard` is one repository's alerts in one list: its key (`repo:<owner>/<name>`, the name in
lower case), the repository as GitHub spells it and its `RepoKey` for its triage, whether it is
pinned and cloned, its `Edge`, its worst severity, how many alerts it holds and those by
severity (`Counts`, a leaked secret critical) and by kind (`Kinds`), its fix units summed up
(`Units`), how many of those still ask something of the user (`ToDo`) and how many a fix's
session works on (`Fixing`), the numbers of the pull requests open about them (`Pulls`, each
once, every one open about a unit), whether one counts toward the badge's mark (`Asks`: it
asks, and is neither low nor only on development dependencies, `marks`, the rule a row and the
menu bar keep), its oldest and newest alerts' times, its page on GitHub (`URL`, `repoCardURL`:
its one alert's while it holds one, its one fix's advisory while the clones alone raise it, the
list of its alerts' kind while they are all of one, `github.SecurityURL`, else the repository's
Security page), the sessions of
the fixes launched for its alerts (as a row's), `Batch`, what the batch it follows, the one
still under way of those that took any of its units on, did of them, as a row's (`RowBatch`:
done of total, and each unit given back with
why, [how far a batch has got](claims.md#how-far-a-batch-has-got)), `Next`, the next pass the
repository offers on its Open card (`View.Passes`' own, [passes](claims.md#passes)), and its
own triage's times where that puts it.

`RepoEdge` says whose move it is: `agent` while an agent works on a unit (a fix's session, one
on its pull request, or a routine), else `yours` while a unit asks, else `waiting`; `none` in
the Snoozed and Dismissed lists. The repository's own session comes first, as its pill does.

Its units come in groups (`unitGroup`): Dependabot's by ecosystem and manifest
(`dependabot:<ecosystem>:<manifest>`), code scanning's by tool (`code-scanning:<tool>`), then
the leaked secrets (`secret-scanning`), each kind's groups where their worst unit comes, worst
first (`compareUnits`), and each group's units worst first. A leaked secret stays on its
repository's card, never in a section of its own. Each is a `UnitSummary` ([fix
units](units.md#a-repositorys-plan-and-its-units-summed-up)) with its `Group`, its `Card` (the
key of its card by fix, which Also in opens in the fix lens), `AlsoIn` (on how many other
repositories that card holds a unit in the same list: where the same fix is needed too),
`StillWaiting`, and `Pulls`, every pull request open about it, not only the one its state
names; what a batch did of it, as the Fix dialog's plan says it (`placeUnit`): the batch that
claims it in force (`ClaimedBy`, [batches and their claims](claims.md#claims-in-force)), whose
session did it (`DoneIn`), or that gave it back (`ReleasedBy`, with its `Reason`), and it is no
more batchable here than there. A unit's state is a card's row's rule (`unitAt`): in the Open list, what covers
every alert it clears (`unitState`); set aside, what covers it all the same, else its triage
there. What a batch holds, in force or done in its session, reads the batch's Fixing in place
of what would leave the unit to do, in any list and whatever the batch's session is doing, a
pull request's state still saying more, until the batch resolves or gives it back; one given
back reads to do again. So the card's `ToDo` and `Fixing` and the posture's count what the Fix
dialog offers: a unit given back is to do, one done in a session Fixing.

The orders, the same `SortOrder` values: **Level**, the worst first, then more alerts, then
more units to do, then the newest, then by key; **Recent**, the newest alert first; **A to Z**
(`repo`), by owner/name; each one section under no heading. **Org** is a section per owner, A to
Z, its pinned repositories first, then A to Z (`repoSections`).

**Units, built with the rows.** A unit's alerts are always one card's on one repository, so
each card's row groups its own alerts and clone rows into units as it is built (`rowUnits`,
`groupMembers`, with the .NET projects its repository's alerts in that list name,
`projectsByRepo`), every list's, in either lens: the row is weighed once, and a row that is
plainly one unit (`oneUnitWith`: one alert, or one package of one ecosystem in one manifest
with the clone rows of that module there, or one tool's rule) is that unit without copying its
alerts or weighing them again. Each row lists its units (`Row.Units`, `RowUnit`: each one's
alerts by severity, its worst, its state, whether it is development-only, the pull requests
open about it, which of the row's alerts and clone advisories it holds, by number and by
GHSA ID, and `ClaimedBy`, `DoneIn`, `ReleasedBy`, and `Reason`, as on its `UnitSummary`), so the window
counts every posture number again under its filter in the fix lens too, narrows a row to the
units a filter keeps, as this lens keeps them, and both lenses say the same of what a batch
did. A unit is held light (`placedUnit`): the posture counts the Open list's as they come
(`postureTally`), and only the repository lens keeps them, works out their keys, and sums each
up (`buildUnitOf` with no alert listed one by one), worst first, the same as the Fix dialog's
([`RepoFixPlan`](units.md#a-repositorys-plan-and-its-units-summed-up)). A clone row whose alert
GitHub closed there, its clone behind, is a unit of its own that reads behind (`behindUnits`):
fetching the clone clears it, so it asks nothing and no batch takes it, but its repository has a
card in either lens, and the posture counts it.

## The posture

`View.Posture` is where the open alerts stand under no filter, the same in either lens, from
the Open list's units: how many alerts, by severity (a leaked secret critical) and by kind; how
many units clear them, each repository's apart, a unit the clones alone raise included
(`Units`), and how many of those hold an alert of each severity (`Fixes`, a severity's "in N
fixes"); those to do, those a fix's session works on (`Fixing`), and the pull requests open
about them, every one, not only what leads a unit's state, each once on its repository
(`Pulls`): being handled, their alerts still counted;
the oldest critical alert, by when GitHub raised it, as a time with its key, its unit's key and
label, and its repository (`OldestCritical`, null for none); and how many repositories and cards
by fix are open, a repository with only a unit behind its clone among them. Every number of it but
the oldest critical alert is the sum of each lens's Open cards: the repositories' cards' counts
and units, and the rows' units (`RowUnit`). Each unit, by repository and by fix, says when its
own oldest critical alert was raised (`OldestCriticalAt`, "" for none), so the window names the
oldest critical alert again under a filter: the posture's while its unit is in view, found by
the unit's key (by fix, by the alert's), else the oldest of the units' own.

## The trend

The bound `Trend` returns how many alerts opened and closed each of the last `TrendDays` (30)
days, the oldest first, today the last, in the user's own days (`Config.Location`, the
system's by default): opened by when GitHub raised each alert (`created_at`; when the app first
saw one spikes on a first read), closed by when the app saw each close (`closed_at`), on every
repository the sweep reads, whatever the window's filter shows, the generic secrets only while
their switch is on. The database counts them (`CountOpenedByDay`, `CountClosedByDay`), by day
and by a secret's type, in each stretch of the window whose offset from UTC holds
(`offsetSpans`, split where daylight saving time starts or ends), each read with that offset
(`date(..., '<offset> seconds')`). The days are calendar dates (`trendDays`, worked out at noon
in UTC), each alert's own local date deciding its day, and the read spans a day more on either
side, so a day whose midnight doesn't exist, as where daylight saving time starts at midnight,
is still one whole day. It is its own read, never the view's, which holds until
something it shows changes and would go stale at midnight. Only open alerts are read, so a fix
and a dismissal on GitHub look the same: the trend says closed, never fixed; and an alert open
again keeps no close, its last one forgotten. `ClosedKept` is 35 days, five past the window,
so a whole window always has its closes; those five days are the trend's alone: the view and the
blast radius read a closed alert for `ClosedRead`, 30 days (`readClosed`,
`ListClosedAlertsRead`), a Dependabot alert whose advisory is open somewhere however old, as
the clean-up keeps it. While the switch is off, it holds no day.

## Tests

`lens_test.go` keeps the lens across launches, writes and reads it back, refuses one this build
doesn't know, keeps it while a write fails or the tab is off, reads an unknown one as the
default, reads a lens without keeping it (`CardsIn`, sending nothing unchanged), and keeps each
lens's view apart, reads in turn building neither again; `cache_test.go` builds the view again
as the lens changes, versions it, and never
takes a view a read before a lens was kept was building, and its column check covers the
order and the lens. `repocards_test.go` makes `secalertstest`'s example-api one card of 24 fixes
(112 alerts by severity and kind, the groups in their order, each unit as the Fix dialog reads
it, and the menu bar's cards by fix still read), lists each row's units, keeps the badge's mark
one rule in either lens and the menu bar (a fix at work on a high unit, a low one to do), says
on how many other repositories a fix is needed, walks the edge from waiting to an agent's,
puts a repository set aside whole in Dismissed, orders the cards each way and breaks the Level and Recent orders' ties (more to do, the newest alert, the key), keeps a leaked
secret on its repository's card, versions the repository lens by its cards, and names a pinned
repository with no clone. `posture_test.go` holds every posture number to the sum of each lens's cards,
alerts snoozed alone and a card snoozed whole, a repository dismissed whole, the clones' rows (a
clone behind GitHub's closed alert among them), what is being handled, every pull request
open about a unit, and what a batch did and gave back (each unit's state and `DoneIn`,
`ReleasedBy`, and `Reason` the same in either lens). `batchprogress_test.go` follows a batch on its repository's card through
each moment (launched, working, needing approval, ended with its pull request open, merged with
the next pass on the card) and one that gave a unit back, its card, units, and posture the same
as the Fix dialog's and the fix lens's rows. `trend_test.go` counts the user's days across a day
boundary in UTC and across daylight saving time, forgets the close of an alert opened again,
counts the generic secrets by their switch, keeps alerts closed 31 to 35 days ago out of the
trend while the clean-up keeps them, holds the view's read of closed alerts to `ClosedRead` to
the second (a Dependabot alert of an advisory open elsewhere read whatever its age), counts a zone ahead of UTC, keeps a day whose midnight
doesn't exist (today, and as the window's first day), and leaves out a repository the sweep
doesn't read.
