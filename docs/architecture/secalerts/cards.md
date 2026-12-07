# Cards, their order, and triage

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`cards.go`](../../../internal/secalerts/cards.go), [`order.go`](../../../internal/secalerts/order.go), [`triage.go`](../../../internal/secalerts/triage.go) · Guide: [Security alerts](../../guide/security-alerts.md#snooze-and-dismiss) · See also: [the Security tab](../frontend/security-tab.md)

How the open alerts become cards, how the tab orders them, and how the user sets a card, an
alert, or a whole repository aside, on this Mac alone.

## Cards

`placeCards` groups the open alerts of the repositories in the set into cards, by `cardKey`:

- **Dependabot**, by package: every alert of one package of one ecosystem, whichever advisory
  raised it, `dependabot:<ecosystem>/<package>` (`packageGroup`: the ecosystem in lower case,
  `""` when GitHub names none, and the package as its ecosystem compares names, as a [fix
  unit's](units.md) key holds it: pip's as PEP 503 normalizes it, NuGet's, Composer's, Actions',
  pub's, and Hex's in lower case, crates.io's in lower case with `_` as `-`, every other's as
  written; an alert that names no package is keyed by its advisory in the package's place). So
  lodash's six advisories on four repositories are one card, `dependabot:npm/lodash`, and the
  same name in npm and in pip are two. A slash parts the two, as it parts a rule's tool and ID; no
  GHSA ID holds one, so an advisory's key (`dependabot:<GHSA ID>`), which an older notification
  may still name, is never a package card's: the window opens the package card that holds that
  advisory for it (`findCard`, [notices](related.md#notices)). Each alert's severity is GraphQL's (`MODERATE` is medium; a word this build
  doesn't know is medium, so no alert is ever hidden for it).
- **Code scanning**, by tool and rule: `code-scanning:<tool>/<rule ID>` (the rule's name when it
  has no ID, `#<number>` when it has neither), severity its `security_severity_level`, or, when
  it gives none, the rule's own (`error` high, `warning` medium, `note` and `none` low).
- **Secret scanning**, one card per alert, whatever its type: the card's key is the alert's own
  (`secret-scanning:<owner/name>#<number>`), while its `group_key` stays the secret's type, which
  the card names. GitHub gives a secret no severity; a leaked one is critical.

An alert's `group_key` stays what fixes it alone (a Dependabot alert's advisory, a rule, a
secret's type), and its card's key is worked out from it and its fields as it is decoded, once.

**A package card.** Its row on a repository holds every alert of the package there, in every
manifest, each naming its advisory (`Alert.GHSA`). Its part is `Package` (`packages.go`,
`packageOf`): the ecosystem and the name as its newest alert spells them, its title; what the
bump moves it to, to clear every advisory it holds (`patchTo`, the fix units' own: `To` the
highest first patched version when each reads as a semantic version, else `AtLeast`, `NoFix`
when no advisory has one), and `Unpatched`, how many of its advisories have none; and its
`Advisories` (`PackageAdvisory`: GHSA ID, CVE IDs, one line, page, first patched version, from
its newest alert's fields, the worst severity of its alerts, and how many alerts it raised),
worst first, then the newest, then by GHSA ID. Its severity is its worst advisory's. A fix of
one alert is recorded per advisory on a repository ([fixes launched](rows.md#fixes-launched)), and
`OpenAlert` gives each alert its own advisory, so a fix's prompt names the alert's own. A merge
recorded on a package's card (`security_merges.cards`) takes each advisory on its own
(`rowFacts.took`): one whose version (its title's) reaches the advisory's first patched
version, Dependabot's own pull request for the alert or another of its advisory in its folder
(`sameUpdate`), or a fix's of that advisory, or of one whose fix reaches it, not resolved, so a
bump of lodash to 4.17.12 never waits for the advisory patched in 4.17.21; a reopened
alert forgets its card's merges unless an alert of its advisory there is stored open still. The
menu bar names a package's card by its package, its tooltip its one advisory's summary, or how
many it holds and its worst's. A related pull request's chip names the alerts it covers, never
the card's worst (`chipOf`), and a new card's banner says the card's bump (`bumpOf`).

**A package's row** is weighed as a fix unit is ([units](units.md#what-is-already-happening-about-a-unit)),
each alert and each advisory its clone raises a part (`weigh`): a pull request, a merge, or a
fix's session sets the row's state only when it covers every part a version clears (`covers`,
a fix of another advisory whose fix reaches a part's counting for it, since Fix… bumps a row
to its furthest fix); one that covers some is among its lines (`lead`), the row to do and
counted.

**A Go package's clone rows** ([the blast radius](blast-radius.md)) are worked out per advisory,
each split by the module its go.mod requires below the fix (`byCard`, `cardOf`), so each joins
the card of the package it requires, in the place that advisory's alerts on that card are in
(`radiusPlaces`, by card and advisory): a held advisory's rows stay held while another's show.
A repository with a row of alerts on the card keeps them there, what its clone alone raises of
the others named apart (`Row.Raised`, never an alert); any other gets one row
(`buildRadiusRow`) for every advisory its clone is raised by. Either (`blastOf`) is keyed by the
advisory whose fix is the furthest (`Blast.Key`, which Fix… bumps to), lists each
(`Blast.Advisories`, the worst first) and each go.mod once with the furthest fix it needs, a row
whose alert GitHub closed, its clone behind, left out while another stands. What the card says
of the clones checked joins its advisories' (`mergedBlast`): a repository counts as checked only
when no advisory's check left it unread, each left out named once, in the order of their keys.
Those rows' advisories join the card's list (with no alert), and its bump reaches what each
row's go.mod needs of the card's module.

A card has a row per repository (its alerts, worst first, then by number), its severity the
worst, its title the package's name, the rule's name, or the secret type's, and its kind's part
(`Package`, `Rule`, or `Secret`), a rule's and a secret's from its newest alert. A secret's part names who issued it, where it is
revoked, when its type says so (`Secret.Provider`, `secretProvider`: GitHub for
`github_personal_access_token`, by the longest provider whose key starts the type; none for a
generic type or one this build doesn't know). A Dependabot card each of whose alerts is on a
development dependency is `DevelopmentOnly`. The default order is Level: leaked secrets first,
then by severity, a development-only card after the others of its level, then those on more
repositories, then the newest; rows worst first, then the newest, then by name. A row says how the
last read of its list went (`Read`, `Problem`), so one that can't be read now shows the alerts
last listed and says so, never none; whether GitHub counts more open there than it listed
(`Truncated`); and whether the repository is pinned, by its own rule or its org's (`Pinned`), read
from the rules as the view is built. Each row has its state ([what each row
says](rows.md#what-each-row-says)), and is `DevelopmentOnly` when each of its alerts is on a
development dependency, and lists the fix units its alerts and clone rows make there (`Units`,
`RowUnit`: each one's alerts by severity, its worst, its state, whether it is development-only,
the pull requests open about it, and its alerts by number and clone advisories by GHSA ID,
[repository cards](lenses.md#repository-cards)); each card
counts its rows by state (`States`, in the order of `RowState`,
for its one line: *"3 fixing, 1 PR open, 4 to do"*), how many still ask something of the user
(`ToDo`), and whether one of those counts toward the badge's mark (`Asks`: `Row.Counts`, a row
with a unit that asks and is neither low nor development-only, `marks`, the rule a repository's
card and the menu bar keep too: a unit being fixed never marks a row for another that is low). The view's `Badge` is the tab's badge: every
card not set aside, the count the Open list shows, so a tab that holds a card always says so (a
badge of the cards that ask alone read 0 beside an Open list of development-only cards). Its
`Asking` is how many of those ask, which marks the badge with a dot, so a card whose every
repository is being handled, or whose only row asking is low or on a development dependency, stops
asking; both count the same whatever the order shown. Within one level, the Level order puts the
cards with more repositories to do (`ToDo`) first, then the newest. The view's lists keep that
order whatever the user chose; the tab shows them in the order below.

## The order

Every order the tab shows lives in `order.go` (the Level order's `sortCards` included), and the
window only shows and filters what it gets, never reorders it. `SortOrder` is `level` (the
default), `recent`, `repo`, or `org`, one choice for every list, kept across launches under
`security.view.sort` (`KeySortOrder`), which secalerts alone writes: the bound
`SetSortOrder` writes it and reads it back in one transaction on the Config's own pool, refuses
an order this build doesn't know in words (`ErrUnknownOrder`), and returns the view in it; a
value it doesn't know reads as Level. The view carries the order (`Order`) and each list in it
(`Shown`), in `Section`s, each a `Heading` and its `Cards`, leaked secrets first in every order
under no heading, as the fix lens shows them below; the repository lens orders its
repositories' cards by the same choice ([repository cards](lenses.md#repository-cards)):

- **Level**: one section, the lists as they are.
- **Recent**: one section, the newest alert first (`NewestAt`: GitHub's time, else the first
  seen), then by key.
- **Repo**: a section per repository, A to Z by owner/name ignoring case (`Pinned` on its
  heading), each card one row of it (`narrowCard`: the card's key, title, and part, its counts,
  severity, and times that row's, a package's advisories and bump only the row's,
  `narrowPackage`), in the Level order within. Each names its repository for the
  repository's triage (`Repo`, its key) and, where the repository's own triage puts the section,
  its times (`SnoozedUntil`, `DismissedAt`, from its rows'), which the heading brings back.
- **Org**: as Repo, a section per owner, A to Z, its pinned repositories first, then A to Z; an
  owner's heading names no repository and no triage.

The badge, its mark, and the lists' own cards stay the same whatever the order, and the menu
bar reads the lists by fix, never `Shown`, whatever the lens (`OpenCards`).

## Triage

`Snooze` (the inbox's lengths: `snooze.MinDays` to `MaxDays`, ending at the same time of day),
`Dismiss`, and `Restore`, the undo of either, each take a list of `Target`s, a card (`TargetCard`,
its key), an alert (`TargetAlert`), or a whole repository (`TargetRepo`, below), in one
transaction, and return the view; GitHub never hears.
A card set aside takes the alerts it holds then, whose keys `security_triage.alerts` records;
an alert that joins it later is open, and brings the card back with it, the alerts set aside
staying where they were. An alert set aside alone leaves the rest of its card; a card part of
whose alerts are set aside shows in each place, with the alerts set aside there, and its own
times (`SnoozedUntil`, `DismissedAt`) only where its own triage puts it. A snooze ends at its
time on its own, and the next sweep forgets it. `Snooze` and `Dismiss` take only a card or an
alert open now (`checkHeld`, in words: "That card or alert isn't open on the Security tab any
more."), so no triage is kept of one the tab no longer shows. `Restore` brings back what is set
aside by its own triage: a card set aside whole comes back with its card, never by one of its
alerts, which has no triage of its own. A restore none of whose targets is set aside now is
refused (`checkSetAside`, `ErrNotSetAside`, in words: "That isn't set aside any more, so there is
nothing to bring back."), so the window never says it brought back what it didn't.

**From advisory cards to package cards.** `0130_security_package_cards` moved what was keyed by
an advisory's card (`dependabot:<GHSA ID>`) to the card of each package its alerts, open or
closed, are of, an advisory of two packages to both, keyed in SQL as `packageGroup` keys them.
Only a source still in force counts: a dismissal, or a snooze that hasn't ended (`julianday`
reads the stored stamps, at any precision, against `julianday('now')`, the wall clock the app
reads triage by). An ended snooze, or an advisory card with no triage, adds nothing and wipes
nothing. A package card with a source in force holds every alert of the package any of them
held; where any is snoozed, it is snoozed until the earliest of those snoozes ends, a dismissal
among them included; where each is dismissed, it is dismissed, since the earliest. So nothing
set aside comes back, and nothing showing is hidden: an alert none held shows, as a card's new
alert does, and the clone rows of its advisory show with it (`radiusPlaces`) while a held
advisory's stay held. A key no stored alert is of any more is dropped, as the clean-up would
drop it. A merge's cards moved the same way, each its package's
on the merge's repository (on any, for a row the clones alone raised), each once. An alert's own
and a repository's triage are keyed as they were.

**A whole repository.** A repository the user works in but whose alerts aren't theirs to fix is
set aside whole: a `TargetRepo` keyed by its `repo.Name.Key` (`checkTarget` parses the key with
`repo.Parse` and keys it so, refusing one that can't be a repository's: "That repository isn't on
the Security tab."), which takes every alert on it, on every card, those open now and those GitHub
raises there later; it records no alerts of its own (`[]`). `Snooze` and `Dismiss` take it only
while an alert is open on it (`openNow.repos`). The most specific triage wins (`triageOf`): an
alert's card's, while the card held it when set aside, then the alert's own, then its
repository's (`repoTriage`), so an alert snoozed alone on a repository dismissed whole stays
snoozed, and comes back to Dismissed once restored. A row carries its repository's key
(`RepoKey`) and, where the repository's own triage put it, that triage's times (`SnoozedUntil`,
`DismissedAt`, set only when some alert of the row is there by its repository's triage, `byRepo`),
as a card carries its own; a Repo-order section carries them too (above). A Go advisory's rows the
clones alone raise on a repository set aside whole are left out of every list
(`withoutReposSetAside`), so a repository dismissed raises nothing in Open. A repository's triage
is kept while the sweep follows the repository, though none of its alerts is open, for those
GitHub raises later, and forgotten once the sweep no longer follows it and no alert of it is
stored (`pruneTriage`). No banner tells of an alert opened on it
([notices](related.md#notices)).


## The view, built once per change

The view is built once per change, and every read shares it until something it was built from
changes (`cache.go`): the window's `Cards`, `CardsIfChanged`, and `Status`, the menu bar's
cards, the sweep's tally (`tell`), a triage's or an order's answer, and a card's `Refresh` take
the view as last built while it holds, so the reads one `security:updated` sets off build it
once.

**The key.** A read first reads what the view is built from, as stored and held now, decoding
none of it (`readViewSource`): the settings, the open alerts (`ListShownAlerts`, never when each
was last seen), what the view reads of each list (`ListViewCaps`, never when a list was read:
every sweep moves both, and nothing shown reads either), the triage, the pinned and muted
repositories, the order and the lens, the fixes not resolved and their claims, the batches
resolved within a day that gave something back, the newest merged batch on each repository
([passes](claims.md#passes)), the merges, the inbox's pull requests on a
repository the sweep reads or a fix is on, and, while the blast radius has a read of the clones,
the closed alerts and the advisories' ranges; and, for what the Service holds in memory rather
than stores (where each clone is, the clones' Go requirements, the source standing in), how
often it changed (`gen`). The key is a SHA-256 of all of it, each row written column by column
(`hash.go`, where a test fails on any column it leaves out), and a build decodes the very rows
it hashed, so a key always names the view built from them. The alerts' decode is kept by the
key of their rows (`decodes`), so a triage, a merge's cards, the sweep's blast radius, and the
chips take the view's decode of the same rows.

**What a read checks again.** The agent sessions and Autopilot change far more often than the
alerts, and few of their changes touch a row, so a build keeps what it watches (`viewWatch`):
the sessions on a repository a fix is on, where its task worktree is, and on the items its rows
relate to, and what Autopilot does on those items, with their key as it read them. A read takes
the view as last built when the key is the same, what it watches reads the same, and its moment
holds, so a session at work anywhere else changes nothing.

**When it ends on its own.** A view shows the same from the moment it was built until a snooze
ends (`activeTriage`) or a row waiting for GitHub has waited a day (`WaitingFor`); the build works
out the first of those (`expiresAt`), and a read past it builds the view again, though nothing
it was built from changed.

**Builds shared, never stale.** A read that builds shares its build with every read with the
same key while it runs (`internal/flight`), keyed by the source's key, every session as read,
and what the last build watched, never by a constant: a triage and an order are written before
the read that answers them, and are in the key, so a read after them never takes the view a
read before them was building. Of the builds that end, the one begun last is kept, whichever
ends last, and a source swapped in (`StandIn`) keeps none begun before it. Each read keeps what
the view's rows related again (`rememberRelated`), so a merge of one is known for an hour.
Every read of one build returns the same lists, cards, and rows, so no caller ever changes a
`View`: one that would makes its own copy.

**The version.** `View.Version` is the first eight bytes, in hex, of a SHA-256 of the view's JSON,
written a card at a time, `Shown` aside in the fix lens (the lists in the order, which those
decide), and in the repository lens with each section of `Shown` and its repositories' cards,
which are the view there ([the lens](lenses.md#the-lens)), worked out
once a build: two builds that hold the same have the same version, and any change shows in it.
`CardsIfChanged(version)` returns the version now and the view only when it isn't the window's
(`CardsRead.View` null otherwise; `""` always gets the view), so a window that reads the cards
on every change it hears decodes them only when they changed.

**The chips.** `Related` is kept the same way (`chipsCache`), by a key of what it is built from:
the alerts, what the view reads of each list, the fixes, the inbox's pull requests, the blast
radius's read, and the alerts closed and the fixes resolved in the last `JustFixed`, read as of
the moment. An alert or a fix past its day leaves that read, and so changes the key, so the
chips need no moment of their own.
