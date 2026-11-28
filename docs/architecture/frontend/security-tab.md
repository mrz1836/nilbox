# The Security tab

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · See also: [`internal/secalerts`](../secalerts.md)

The Security tab (Labs) shows what [`internal/secalerts`](../secalerts.md) read and decided: Go
groups the alerts into cards, sets each repository's row's state and context, counts the badge,
and orders every list; the window words it, filters it, and decides nothing. Off, as on a fresh
install and until the settings load (`securityOn`, the settings' `security.enabled`), the window
shows none of it: no tab, no chip, no settings of its own (`hiddenOf`), and nothing is read.

## The shared state

`lib/useSecurity.ts`' `useSecurity`, which App holds, reads the view (`Cards`) and the sweep's
status (`Status`) while the tab is on, and again on every `security:updated`, after a sweep, a
re-read, a triage, or the switch; `setView` takes the view a triage or a change of order answered
with, so the tab shows it at once. Its `view.badge` is the tab's badge in `AppHeader` (the
Security tab, after Autopilot, marked Beta). `useSecurityChips` reads `Related` while on, and
again on `security:updated` and `inbox:updated`, as a map of the chips by item. App keeps the
tab's list (`securityTab`: Open, Snoozed, or Dismissed), so the toolbar's field counts what it
shows, and its query (`Nav.queries.security`, "Filter alerts").

## The page

`components/security/SecurityView.tsx`, loaded on its first visit (`lazy` in App), so the inbox's
first paint never pays for it: a header with the sweep's last read and Check now (`SweepLine`, and
what held or stopped it), How to read, and the order at its right, `Segmented` with Level, Recent,
Repo, and Org (`sortChoices`), whose change calls `SetSortOrder` and shows the view it answers;
then what the sweep couldn't read (`Readability`: each repository's list the last read didn't
list, never as clean, and each scope GitHub refused, with its `gh auth refresh` command); the
three lists as `Tabs`, each counting its cards (Go's lists, the same whatever the order), "3 of 8"
while the filter narrows the one shown, its matches counted in the same cards (a card the Repo and
Org orders show on several repositories once); and the list's sections (`view.shown`), each under
a quiet heading in the Repo and Org orders, which sticks as the list scrolls. An empty list says
so (`Empty`): on Open, "Nothing open" with what the sweeps can read (the status's `learned`,
never the alerts open, set aside or not) and what the user set aside ("1 snoozed, 10 dismissed on
this Mac.", `setAsideLine`), its shield clean, or "Nothing open that the sweep could read" under a
warning shield while some repository can't be read; with the filter on, that nothing matches,
with Clear the filter.

The toolbar's filter (`lib/securityFilter.ts`, `securitySpec`) narrows the sections as Go ordered
them and never reorders them: `kind:`, `severity:`, `package:` (the advisory's package, the rule,
or the secret's type), and `is:secret` and `is:dev` keep the cards they name; `repo:`, `state:`,
`scope:`, and `is:todo` keep only a card's rows that match, and the card while one does, its
counts recounted over them (`countStates`) so its line sums what it shows; words
match the card's title, its advisory's IDs and summary, its rule, its secret's type, and its
rows' repositories, files, and messages. A section left with no card drops. Its suggestions are
the query module's (`suggest`), over the list's cards.

A card asked for elsewhere (a row of the menu bar's Security group, by its key in
`event.RevealItem.Security`; a notification or banner of one of its kinds, `opensSecurity`, by the
card it names, `securityCard`, or, for one recorded before cards were named, the alert's or the
advisory's page, `findCardByURL`; a pull request's chip) opens through App's `openSecurity`,
which finds the list that holds it, clears the filter, and hands the tab a `SecurityRequest`; the
card scrolls into view once (`seq`: a refresh of the list never pulls it back), marked
(`data-highlighted`) for a few seconds. One that names neither, as a banner summing up many cards,
opens the tab. Asked before the settings or the cards have loaded, as a banner clicked as the app
opens is, it reads them first (`openSecurityIn`, `showSecurityCard`), so it finds the card's
list and never says the tab is off before it knows. One the tab no longer holds opens its page on
GitHub, or a toast says so; with the tab off, a toast says where to turn it on.

## Cards, rows, and drawers

`SecurityCard.tsx`'s `SecurityCardView` is the inbox card's anatomy: the edge (`cardEdge`, the
inbox's `edgeBar`) in the color of whose move it is, the user's while a row asks (to do,
Dependabot couldn't, a secret to resolve), an agent's, blue, while one is on it and none asks,
someone else's otherwise; the title with its chips (`parts.tsx`: severity, kind, development
only, and for a secret its validity and where it leaked); one line of why (`cardLine`: what fixes
it, its severity, the patched version, and each state counted, "10 repositories: 3 fixing, 1 PR
open, 2 Dependabot PRs, 4 to do."); the track (`SecurityTrack`, the inbox's `StateTrack`'s look,
from `cardTrack`: someone on it, a pull request open, merged and waiting, each step done once
every row passed it, a cross while one's checks fail, held while a secret waits to be resolved);
the next move (`nextMove`: Fix… while a row is to do and the Fix dialog can open, Resolve on
GitHub for a secret whose fix merged, the related pull request, or Open on GitHub) with the
agent's session beside it (`SessionPill`, with Show in terminal while its tab can be brought
forward); and its menu: the inbox's snooze lengths, Dismiss on this Mac, Bring back once set
aside, and Open on GitHub. In the Level and Recent orders it sets the whole card aside, its
advisory or rule on every repository; a card of one repository, as the Repo and Org orders show
them (`perRepo`), sets that repository's alerts aside alone, and its toast says where
(`setAsideOf`). Its Bring back brings back what put it there (`broughtBackOf`): the card, set
aside whole, or each of its alerts set aside alone; with neither, it offers none. Leaked secrets
come first in every order, as Go orders them.

`SecurityRow.tsx`'s `SecurityRowLine` is a repository's row, as the Worktrees view's rows are: its
state, its repository (pinned marked, **Not cloned** with **Clone it** for a pinned repository
without a clone, which calls the launcher's `CloneRepo` and says where it went), what is
happening there in a few words, **Can't be read** while its list's last read didn't list it,
**Still waiting after a day**, its newest alert's age, and the chevron, whose → and ← unfold and
fold it and ↑ ↓ move between rows. Its drawer lists every context that applies (`contextLine`:
the session, the routine, the fix's pull request, Dependabot's with its checks and auto-merge,
the bump, the merge waiting, Dependabot couldn't, snoozed, dismissed), each with its pull
request's link (the review sheet while the inbox holds it, else GitHub: `openPullWith`), what
GitHub didn't list, Resolve on GitHub, and each alert: its number, severity, where it is
(`alertWhere`), when it was raised, what the tool said, and for a secret its validity, where it
leaked, and the steps (`secretSteps`), never the secret; with its own Snooze and Dismiss while
open, Bring back while it is set aside by its own triage (`ownTriage`; one set aside with its
whole card comes back with its card), and Open on GitHub. On sample alerts (`view.samples`, as the
inspector puts them in) no row offers Clone it, and no Fix… shows, since their repositories are
samples; Go refuses the clone too.

Every triage goes through the view's `useTriage`: `Snooze`, `Dismiss`, or `Restore` with its
targets, a card or alerts, the view it answers shown at once, and a toast saying it, whose Undo
brings it back; a refusal says why in the toast, as Go's of a restore that would change nothing
does, so no toast says it brought back what it didn't. GitHub never hears. Clone it's toast says
where the clone went, or that the repository was already cloned (`CloneTarget.found`).

The Fix dialog is later work: `SecurityViewProps.onFix` is its hook, and while App passes none,
no Fix… shows, on a card or a row; given one, a card's Fix… calls it with the card and its first
row to do, and a row's with its repository.

`SecurityGuide.tsx` is How to read, the card guide's pattern: the real card, drawn from a fixed
sample (`guideCard`) in an inert wrapper with actions that do nothing, then a legend of its parts.

## The chip on related pull requests

`card/SecurityChip.tsx`'s `SecurityChip`, in the risk chip's family, on an inbox card (beside the
risk chip, outside the card's chip slots, so it takes none while it shows nothing), on a compact
card as its shield alone beside the risk's (`look="icon"`, in the risk's column, two shields
wide), and in the review sheet's header (`look="tag"`): the first card's words (`chipWords`, "GHSA-xxxx · high",
"CodeQL go/clear-text-logging", "Leaked secret", and "fixed" once its alerts closed) in its
severity's tone, how many more it relates to, each summary in its tooltip, and a click that opens
the card in the tab, or its alert on GitHub once fixed. It reads `SecurityChipsContext`, which App
provides only while the tab is on, so a chip that changes renders that chip alone, never the card.

## Settings

Settings → Labs (`LabsSection`) holds **Security alerts (beta)**: turning it on stores it, which
starts the first sweep in Go, one, and reads the prompt library again (the switch gave it the
starters for security alerts); `SecuritySweep` says "Reading…" while the status says it sweeps
(the sweep the switch asked for included), then, as `security:updated` ends it, 6.8's sentence,
with each scope refused and its command; **Generic secrets** shows beside it while it is on. Settings →
Refreshing (`RefreshingSection`) has the sweep's interval as a row of its own while the tab is
on, from `securitySweepChoices`, since it has no off. The API budget's menu (`RateGauge`) says the
tab's share of GraphQL and REST in one line once it spent something (`securityShareOf`).

## Tests

`lib/security.test.ts` and `lib/securityFilter.test.ts` test the words, the edge, the track, the
lookups, and every filter key; `SecurityView.test.tsx` the lists, the order, triage with Undo, the
empty state, what can't be read, the filter, a card asked for, Clone it, How to read, the Fix…
hook, and Check now; `SecurityCard.test.tsx` the card's anatomy and every row's context in its
drawer; `SecurityChip.test.tsx`, `card/CompactRow.test.tsx`, and `review/ReviewHeader.test.tsx` the chip; `LabsSection.test.tsx`
and `RefreshingSection.test.tsx` the settings; `useSecurity.test.tsx` the reads; and
`App.security.test.tsx` the tab, its badge, the menu bar's and a banner's card, and the chip's.
