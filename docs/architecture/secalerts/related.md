# Related pull requests, notices, and the menu bar

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`related.go`](../../../internal/secalerts/related.go), [`notices.go`](../../../internal/secalerts/notices.go) · See also: [`internal/menubar`](../menubar.md#the-security-group-securitygo), [the notifications](../notify.md)

What the Security tab tells beyond itself: the chip on the inbox's related pull requests, the
notifications a sweep raises, and the menu bar's Security group.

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
   its folder and version again from the title it keeps (`titleUpdate`, `rowFacts.relatesTo`):
   a card's row, which holds every manifest of its repository, waits on a bump merged in `/web`
   while any of its alerts is in a manifest there, and a [fix unit](units.md), one manifest's,
   only when its manifest is.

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
the alert, or a many-repository advisory's page), a leaked secret first, so two new advisories
of one package are one notice. Each notice names the card it is about (`Notice.Card`, the card's
key, which core records as the notification's `SecurityCard`, the `security_card` column
`0120_notification_cards` adds), so a click opens that card in the tab whatever page it names;
one that sums up alerts of many cards names none, and a click on it opens the tab itself. One
recorded before package cards names an advisory's (`dependabot:<GHSA ID>`), kept as it was: the
window opens the package card that holds that advisory now (`findCard`).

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

## The menu bar

The menu bar's Security group ([`internal/menubar`](../menubar.md#the-security-group-securitygo))
lists the cards that ask (the badge's mark), worst first, in the tab's own order: core's
`ShellSecurity` (the desktop shell's `Security`) reads them from `OpenCards`, the cards by fix
whichever lens the tab shows ([the lens](lenses.md#the-lens)) (`securityMenu`: each
named by what fixes it, the package, the tool and rule, or the secret's type, with the
repositories whose rows count, and whether the switch is on). It adds nothing to the icon's number, which stays the
inbox's, and shows nothing while the switch is off. The shell reads it again on every
`event.SecurityUpdated` and at its start, and, while the switch is on, on every
`event.InboxUpdated`, `event.SessionsUpdated`, and `event.AutopilotUpdated`, whose changes the
rows read. A click on a row opens its card in the Security tab: `SecurityOpen` brings the window
forward with `event.RevealItem`'s `Security`, the card's key. A banner of the tab's kinds opens
the card its notification names (`SecurityCard`, an advisory's from before package cards
opening its package's, above), or, for one recorded before cards were named, the card of the
alert's or an advisory's page (its notice's `URL`, `findCardByURL`), opening the page on GitHub
once the tab no longer holds it; one that names neither, summing up many cards, opens the tab.
