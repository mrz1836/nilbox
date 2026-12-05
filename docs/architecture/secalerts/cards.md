# Cards, their order, and triage

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`cards.go`](../../../internal/secalerts/cards.go), [`order.go`](../../../internal/secalerts/order.go), [`triage.go`](../../../internal/secalerts/triage.go) · Guide: [Security alerts](../../guide/security-alerts.md#snooze-and-dismiss) · See also: [the Security tab](../frontend/security-tab.md)

How the open alerts become cards, how the tab orders them, and how the user sets a card, an
alert, or a whole repository aside, on this Mac alone.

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
`Rule`, or `Secret`) from its newest alert. A secret's part names who issued it, where it is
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
says](README.md#what-each-row-says)), and is `DevelopmentOnly` when each of its alerts is on a
development dependency; each card counts its rows by state (`States`, in the order of `RowState`,
for its one line: *"3 fixing, 1 PR open, 4 to do"*), how many still ask something of the user
(`ToDo`), and whether one of those counts toward the badge's mark (`Asks`: `Row.Counts`, a row
that asks and is neither low nor development-only). The view's `Badge` is the tab's badge: every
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
under no heading:

- **Level**: one section, the lists as they are.
- **Recent**: one section, the newest alert first (`NewestAt`: GitHub's time, else the first
  seen), then by key.
- **Repo**: a section per repository, A to Z by owner/name ignoring case (`Pinned` on its
  heading), each card one row of it (`narrowCard`: the card's key, title, and part, its counts,
  severity, and times that row's), in the Level order within. Each names its repository for the
  repository's triage (`Repo`, its key) and, where the repository's own triage puts the section,
  its times (`SnoozedUntil`, `DismissedAt`, from its rows'), which the heading brings back.
- **Org**: as Repo, a section per owner, A to Z, its pinned repositories first, then A to Z; an
  owner's heading names no repository and no triage.

The badge, its mark, and the lists' own cards stay the same whatever the order, and the menu
bar reads the lists, never `Shown`.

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
([notices](README.md#notices)).

