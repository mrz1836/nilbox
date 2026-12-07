# The Security tab

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · Guide: [Security alerts](../../guide/security-alerts.md) · See also: [`internal/secalerts`](../secalerts/README.md)

The Security tab (Labs) shows what [`internal/secalerts`](../secalerts/README.md) read and decided: Go
groups the alerts into cards, sets each repository's row's state and context, counts the badge,
and orders every list; the window words it, filters it, and decides nothing. Off, as on a fresh
install and until the settings load (`securityOn`, the settings' `security.enabled`), the window
shows none of it: no tab, no chip, no settings of its own (`hiddenOf`), no Security type among
the Notifications page's (`AppNotificationsTab`'s `security`, a choice of it read as every type,
as App reads it too), and nothing is read.

## The shared state

`lib/useSecurity.ts`' `useSecurity`, which App holds, reads the view (`Cards`) and the sweep's
status (`Status`) while the tab is on, and again on every `security:updated`, after a sweep, a
re-read, a triage, or the switch; it reads the view again, never the status, on `inbox:updated`,
`sessions:updated`, and `autopilot:updated`, which decide what is happening about each alert, as
the menu bar's Security group does (a local read, no request); `setView` takes the view a triage
or a change of order answered with, so the tab shows it at once. Its `view.badge` is the tab's
badge in `AppHeader` (the Security tab, after Autopilot, marked Beta), the open cards as the
Open list counts them, and its `view.asking` marks the badge with the amber dot the Worktrees
tab's uses while some of them ask something of the user (`badgeTitle`: *4 open cards · 1 needs
you*), so a tab of development-only or low cards still counts them, unmarked. `useSecurityChips` reads `Related` while on, and
again on `security:updated` and `inbox:updated`, as a map of the chips by item. App keeps the
tab's list (`securityTab`: Open, Snoozed, or Dismissed), so the toolbar's field counts what it
shows, and its query (`Nav.queries.security`, "Filter alerts").

While a sweep runs, `useSecurity` follows how far it has got, as the Deps page follows a read of
the clones (`useManifests`): `progress` is the newer of the last `security:progress` heard and
the status's own `progress` (each progress heard is numbered, and each status answer marks the
last one heard by then, so one heard later is newer), the status's alone for a window opened
mid-sweep; `sweeping` is the status's, or a progress heard since it was read, since a timed
sweep starts with no update. A `security:updated` during a sweep (a triage, a change of the
pinned repositories, a fix recorded) reads the status again but never sends the progress back to
the sweep's start; the one that follows the sweep comes after its progress ended, so the status
it reads says none reads, and the progress goes. While the sweep the switch asked for hasn't
begun, the status says it sweeps with no progress, and the header only says it reads.

## The sweep's progress

`components/security/SweepProgress.tsx` shows how far a sweep has got as the Scripts tab's pages
show a read of the clones and a run (10a, item 17): the shared `ProgressStatus` (a spinner, the
lists being read in words, how many repositories are done of how many, and a thin bar for a phase
that counts them; `sweepStep` in `lib/securityProgress.ts`, as `readStep` in `lib/manifests.ts`
words the Deps page's), then how long the sweep has run, counted every second as `RunPanel`
counts a run's (`useSeconds`, `formatDuration`), then, in one line, the repository read the
longest, or, once any is slow, which ("acme-org/api is slow", past `slowAfterMs`, 10 seconds:
the Scripts pages have no threshold of their own, a list answers in about a second, and the
GitHub client gives up at 30), and how many reads failed so far, each named with GitHub's words
in the count's tooltip. In `detail`, as Settings → Security shows it, the repositories being
read now are listed under the line, each with its time once it is a second or more and marked
once slow, and the reads that failed with why. A read Go counts as failed includes a refusal,
an admins-only secret scanning list's too (`noted` in `internal/secalerts`), which the tab's
notices word quietly. Only the
step is a status a screen reader reads; the time and the lists aren't, so nothing is heard every
second. The words live apart from `lib/security`, which the first paint loads, since only the
tab and the settings page, each loaded on its first visit, show them.

## The page

`components/security/SecurityView.tsx`, loaded on its first visit (`lazy` in App), so the inbox's
first paint never pays for it, is drawn as the inbox is, with the inbox's own components (10a,
item 12): the inbox's refresh row (`RefreshBar`, which `InboxView` draws too), **Check now** where
the inbox has Refresh, its mark turning and a bar running under the row while a sweep runs
(`useSecurity`'s `sweeping`, or the click's own call), then when the sweep last read
(`SweepStatus`: "Read 4m ago", and what held or stopped it), or, while a sweep runs, how far it
has got (`SweepProgress`, below), where the inbox shows its `ProgressStatus`, and the guide's
**?**, How to read the Security tab, at the row's right end, where it stays however the status
grows, with no page heading; then what the sweep couldn't read, as the inbox's banners (`Notices`, below); then one list
framed as an inbox list (`ListSection`'s `listFrameClass` and `ListHeader`): its tabs, Open (its
count strong, written as an inbox list's own count, "1000", or "3 of 8" while the filter narrows
it), then Snoozed and Dismissed as an inbox list's set-aside tabs (`setAsideTab`: the clock and
the archive, their counts while they hold something, written the same way,
their words hidden where the header is narrow), and at the header's right the order, the inbox's
sort (`ListSortControl`'s `SortControl`, "Sort alerts by", `sortChoices`: Level, Recent, Repo, and
Org), whose change calls `SetSortOrder` and shows the view it answers; then the list's sections
(`view.shown`), each under a quiet heading in the Repo and Org orders, which sticks as the page
scrolls (`SectionHeading`: the repository or the owner, pinned, and how many cards). A Repo-order
heading (`section.repo`) also sets its whole repository aside, every alert on it, those GitHub
raises there later too (`SecurityRow`'s `RepoTriage`, below): in Open the inbox's Snooze split
button and Dismiss ("Snooze every alert on acme-org/example-repo for 3 days", "Dismiss every
alert on acme-org/example-repo"), and in Snoozed and Dismissed **Unsnooze** or **Restore** where
the repository's own triage put the section there (`section.snoozedUntil`, `section.dismissedAt`),
nothing where it didn't; an owner's heading in the Org order offers none. **Check now** reads the
cards again once its sweep is done (`security.reload()`), whether it answered or failed, besides
the `security:updated` the sweep sends. Every list is counted as the filter leaves it, as an inbox list's tabs are while it
filters. An empty list says so as an inbox list's tab does (`ListNote`, `emptyWords`): on Open,
"Nothing open." with what the sweeps can read (the status's `learned`, never the alerts open)
and what the user set aside ("1 snoozed, 10 dismissed on this Mac.", `setAsideLine`), or
"Nothing open that the sweep could read." while some repository can't be read or its secret
scanning is its admins' alone (`status.adminOnly`), never clean; on Snoozed and Dismissed, what
comes there. With the filter on, a list with no match points to the lists that hold some
(`NoMatchesHere`, "1 in Snoozed"), a list with some ends by saying how many cards it hides, with
Clear filter (`FilterHides`, as an inbox list's tab ends), and when no list holds one, the inbox's
`NoMatches` says so at the top, with what the filter looks at and Clear filter.

**Notices.** What the sweep couldn't read is the inbox's banner (`ErrorBanner`, in its `warning`
and `muted` tones, which read out politely as a status), each one short line, its list in a
disclosure, each its own ("· Show", "· Hide", as the app's other disclosures say), once it holds
more than one thing: the warning
(`warningsLine`: "Code scanning and secret scanning can’t be read on 3 repositories · Secret
scanning needs another scope"; one repository's one list says itself whole, `unreadableLine`),
listing each list GitHub didn't list on the last read, never as clean, and each scope GitHub
refused with its `gh auth refresh` command; and, quietly, where secret scanning isn't read because
GitHub shows it to admins alone ("Secret scanning isn’t read on 2 repositories · shown only to
admins · Show", `adminOnlyRepos`), never a warning ([what can't be read](../secalerts/warnings.md)).
Each banner's close hides it as the app's banners close, through `SetWarningsHidden` with every
key it says, on this Mac, and shows the status it answers; a banner shows while any of its keys
isn't hidden, so one that changes, as a repository newly unread, shows whole again. While sample
alerts stand in, Go keeps no key (it refuses them), so a close hides the banner in the page alone
until the window reloads.

The toolbar's filter (`lib/securityFilter.ts`, `securitySpec`) narrows the sections as Go ordered
them and never reorders them: `kind:`, `severity:`, `package:` (the package, the rule, or the
secret's type), and `is:secret` and `is:dev` keep the cards they name; `repo:`, `state:`,
`scope:`, and `is:todo` keep only a card's rows that match, and the card while one does, its
counts recounted over them (`countStates`) so its line sums what it shows; words
match the card's title, its package and each of its advisories' GHSA and CVE IDs and summary,
its rule, its secret's type, and its
rows' repositories, files, and messages, and what a clone requires on a row the clones alone
raise. A section left with no card drops. Its suggestions are
the query module's (`suggest`), over the list's cards. A row's repository filters by it, as an
inbox card's does (`card/CardParts`' `FilterText`, through App's `filterBy` for the Security tab's
query, `securitySpec`).

A card asked for elsewhere (a row of the menu bar's Security group, by its key in
`event.RevealItem.Security`; a notification or banner of one of its kinds, `opensSecurity`, by the
card it names, `securityCard`, or, for one recorded before cards were named, the alert's or one
of its package's advisories' page, `findCardByURL`; a pull request's chip) opens through App's
`openSecurity`. `findCard` reads a key from before a card was a package, an advisory's
(`dependabot:GHSA-...`, as a banner delivered then names it), as the package card that holds
that advisory now; `openSecurity`
which finds the list that holds it, clears the filter, and hands the tab a `SecurityRequest`; the
card scrolls into view once (`seq`: a refresh of the list never pulls it back), marked
(`data-highlighted`) for a few seconds. One that names neither, as a banner summing up many cards,
opens the tab. Asked before the settings or the cards have loaded, as a banner clicked as the app
opens is, it reads them first (`openSecurityIn`, `showSecurityCard`), so it finds the card's
list and never says the tab is off before it knows. One the tab no longer holds opens its page on
GitHub, or a toast says so; with the tab off, a toast says where to turn it on.

## Cards, rows, and drawers

`SecurityCard.tsx`'s `SecurityCardView` is an inbox card, built of the inbox card's own parts on
its own box (`card/CardParts`' `cardRowClass`, which `ItemRow` draws too: its grid, the
`group` its lit controls follow, and the `item-row` the busy fade follows), in a list drawn as
the inbox's lists are
(an `@container` bordered surface, cards divided by a hairline): the edge (`cardEdge`, the inbox's
`edgeBar`, spanning the card and its rows) in the color of whose move it is, the user's while a
row asks (to do, Dependabot couldn't, a secret to resolve), an agent's, blue, while one is on it
and none asks, someone else's otherwise; a shield in its severity's tint where an inbox card
shows its author; the title, a button (`aria-expanded`, Enter and Space, a focus ring, the inbox
title's look) that unfolds every row's drawer and folds them again, and opens the card on GitHub
with ⌘ held, a package's followed by its bump, muted (`bumpWords`: "→ 4.17.21", "→ at least
1.2.0 and 1.0.post1", or "no fixed version yet"), the inbox's ↗ after it on hover, and, as on an
inbox card, the stretched toggle under them all, so a click on the card's empty space shows its
details (every row's drawer, and under the rows a package's advisories, `PackageAdvisories`:
each GHSA ID, which opens its page, its severity, its one line and the version that fixes it,
and how many alerts it raised, `advisoryLine`); each alert in a drawer names its advisory
(`alert.ghsa`, its summary its tooltip); then the inbox's second line:
`card/CardStory` with the story `cardStory` makes, where the card stands by the state its rows
lead with (`cardLead`: what asks first, then an agent's, then the rest; "To do", or on a card of
many rows "2 to do"; in the Snoozed and Dismissed lists, the inbox's triage story, its
`TriageTag`, "Back Wed, 9:00 AM" or "Dismissed 2d ago", from `setAsideOf` (the card's own times,
else its alerts', its rows' contexts', or its rows' repository's), "Dismissed with
acme-org/example-repo · 2d ago" or "With acme-org/example-repo · back Wed, 9:00 AM" for a card of one
row its repository's own triage alone put there (`setAsideOf`'s `repo`, the tag's `withName`),
or "Snoozed" or "Dismissed" while no time is known, then where it stands, muted), the byline (`cardLine`, said once:
what fixes it, a package's ecosystem and how many advisories and alerts it holds, "npm · 6
advisories · 24 alerts", for a rule on a card of one repository the file and line it is at (its
chip says the tool and the rule), or where a secret is, then, only on a card of more than one
row, the other states counted, never the story's again, and the newest alert's age), and the
chips: the 🛡 chip a related pull request carries (`card/SecurityChip`'s `ShieldChip`,
`shieldWords`: "GHSA-xxxx · high" for a package of one advisory, "6 advisories · critical" for
one of more, each listed in its tooltip, "CodeQL go/xss · medium", "Leaked secret · critical",
which opens the advisory's page, the worst's, or the alert's on GitHub), then the inbox's
`CardChips` (a secret's validity and where it leaked, development only:
two, then "+N", each drawn with `card/CardParts`' `ToneChip`, as the merge bot's chip is), all
said to a screen reader as the card's description. The state column is the inbox's track
(`card/StateTrack`'s `Track`, titled) from `cardTrack`: the fix (an agent on it, running, or
waiting for the user's approval, held), its pull request (by its checks, from Go's `checksState`:
waiting, running, failing, fine), and the merge GitHub closes the alert after
(waiting; for a secret, the user's resolve), the pull request's step the one the card's next move
opens (`cardPull`), the others counted in its sentence ("Its pull request: #77 · checks running,
and 1 more: #12 · checks failing"), every other step the worst of its rows' (`lookOrder`), each
look exactly what the inbox's key says, and each step titled and named by its sentence, which no
hover control covers. The action column is the inbox's
(`card/CardActions`' `ActionColumn`): the human's next move (`nextMove`, in the inbox's primary,
`cardVerbClass`, in the inbox's short words, which fit its slot, `--card-primary`, so the agent's
pill beside it reads whole, "on GitHub" in the name and tooltip of one that opens GitHub, as no
mark says it on an inbox card's either, and loud in the edge's color whenever the edge says the
move is the user's, as an inbox card's always is beside an orange edge: **Resolve** (on GitHub)
for a secret whose fix merged; the related pull request once one is open, `cardPull`, the fix's
first even while its session still works, then Dependabot's, then a bump: **Open #215** into the
review sheet while the inbox holds it, else **Open #2** on GitHub, Dependabot's saying why the
inbox doesn't hold it; else **Open** (on GitHub); in the Snoozed and Dismissed lists,
**Unsnooze** or **Restore**, quiet, as an inbox card's there, bringing back what
`broughtBackOf` names), then the
agent's slot, the inbox card's own (`card/AgentSlot`, which `LaunchControls`' card variant draws
too, `FixSlot`): with no session, **✦ Fix…**, the agent's move, named for the prompt the dialog
opens on (`fixName` in `lib/securityFix.ts`, `fixPrompts`' first, from App's prompt library and
its alert defaults, "✦ Fix security alert") as an inbox card's launch is named for its prompt,
and saying Fix… while none is known, and its ▾ (Launch options), which
both open the Fix dialog, as an inbox card's launch and its ▾ both open its launch options: the
dialog is the inbox's launch options for a fix of many repositories (`LaunchFrame`,
`LaunchFields` with its prompt, agent, model, and effort, and the Preview), its focus on the
prompt; the inbox's own panel resolves one item's launch and saves one repository's defaults,
where a fix resolves each repository's own (`ResolveRepos`) and launches each. Both open on the
card's first row to do, else the first the dialog may tick (`fixable`: a fix that may never
close its alert, a merge GitHub hasn't closed it after in a day, a clone that may already be
fixed), which the dialog leaves unticked; both off, saying why, while no row may be ticked (an
agent or a pull request on each, or GitHub closing it); a leaked secret's opens its one
repository's dialog with its revoke gate. With a
session, the card's (`cardSession` of `cardSessions`, `lib/securitySessions.ts`: each
`SessionContext` Go names found by its ID in the window's own list of the sessions, App's
`useSessions`, or, for one that list lacks, as a sample's, `contextSession`, made from what Go said
of it), the slot is the inbox's pill for its state, in its colors: working, which opens its
panel, with Show in terminal; done, which shows its terminal; Findings once it ended, which opens
its panel; and, since the card's primary is its own move (`waits`), one waiting on the user or
failed as a pill too. Its triage is the inbox card's (`CardTriage`, as `ItemRow`'s
`data-triage`): over the state column's place, which fades for it, while the card is lit (the
`card-lit` variant: the pointer on it, keyboard focus in it, or its menu open), **Show details**
(every row's drawer, as the title does), **Refresh** (the inbox card's: `actions.onRefresh`,
`refreshSecurityCard`, the card's alerts read again on its repositories alone, the icon spinning
and the triage kept in sight while it reads, `useRowWork`, which its menu item shares; the view Go
answers with is shown, with **No longer open on GitHub** when the card closed, and none is offered
without `onRefresh`, as How to read's sample), the inbox's Snooze split button and Dismiss
(`TriageControls`' `SnoozeSplit` and `DismissButton`, the lengths and Snooze settings… from
`snoozeMenu`, App's `openSnoozeSettings`), and the card's ⋯ (`cardMenu`, the inbox card's menu
button): Open on GitHub, Copy link, then Alert actions, gathered as the inbox's Inbox actions
are (`alertActions`): Refresh from GitHub (`refreshItems`, first in Open, last in the Snoozed and
Dismissed lists, as the inbox's), Pin or mute repository (the inbox's `repoRuleItems`, its repository's pin
and mute and its org's, or each repository's on a card of many; App's repository rules, changed
through `useItemActions`' `ruleChange`, the inbox's toast and Undo), then Snooze (the same
`snoozeMenu`) and Dismiss, or, in the Snoozed and Dismissed lists, Unsnooze or Restore. In the
Level and Recent orders they set the
whole card aside, its package or rule on every repository; a card of one repository, as the
Repo and Org orders show them (`perRepo`), sets that repository's alerts aside alone, and its
toast says where (`setAsideOf`), and one of a row the clones alone raise, which has no alert of
its own, offers no snooze or dismiss there (the whole card's stay in the Level and Recent
orders). Its Unsnooze or Restore brings back what put it there (`broughtBackOf`): the card, set
aside whole, or each of its alerts set aside alone and each repository whose own triage put its
row there (`row.snoozedUntil`, `row.dismissedAt`, by its `row.repoKey`), which brings back every
alert on that repository ("every alert on acme-org/example-repo" in its toast); with none, it
offers none, its primary Open. Leaked secrets come first in every order, as Go orders them.

**The blast radius.** A Go package's card also lists the rows the clones alone raise, one per
repository for every advisory its clone is raised by (`row.blast.advisories`, the drawer's
advisory link the first's)
([internal/secalerts](../secalerts/blast-radius.md)), each with `row.blast`, which says whether
Dependabot alerts are on there (`alerts`) and whether the clone is GitHub's commit (`current`).
One to do reads why GitHub shows no alert and what the clone requires (`blastLine`, the version
without go.mod's `v`): **No alert yet, but the clone requires 0.30.0** with alerts on,
**Dependabot alerts are off here, but the clone requires 0.30.0** with them off (**may be off**
when GitHub didn't say), and **· clone behind GitHub** after either when it is; it is to do like
any other row, its Fix… included. One with alerts on whose clone is behind is `maybe-fixed`:
**Clone behind GitHub** · **GitHub shows no alert, so it may already be fixed**, asking nothing,
no Fix… of its own (it isn't to do), unticked in the Fix dialog. One whose alert GitHub closed while its clone is
behind is `behind`: **Fixed on GitHub** · **Your clone is behind**, with no Fix…. Neither is on
the card's track (`cardTrack` follows the fixes alone). A **No alert** tag (`noAlertTitle`) marks
such a row only while its state says something else, as a fix running. Such a row has no alert's
age. Its drawer (`BlastItem`, `blastSentence`) says why GitHub shows no alert there, or that it
closed it, and when the clone is behind; lists each `go.mod` that requires the package (its
module and version, `indirect`, the range it is in, the first version that fixes it); says what
was read (`origin/main` in the clone, asking GitHub nothing); and opens the advisory's page. Once
its fix merged it reads **#41 merged**, and **It clears once your clone has fetched it**
(`contextLine`'s `clone`), not waiting for GitHub. Under the rows, the card says what it learned
of the clones without an alert (`cardBlastLines`): "Checked 2 other clones at origin’s default
branch, where GitHub shows no alert."; the repositories with no clone, which aren't checked; the archived ones, left out; those
whose clone or Dependabot alerts couldn't be read whole; a range it can't read; and when GitHub's
list of the advisory's versions couldn't be read whole. How to read's sample card holds such a
row.

`SecurityRow.tsx`'s `SecurityRowLine` is a repository's row, as the Worktrees view's rows are, on
the card's own columns (a subgrid), so its moves and session line up with the card's: its state
(on a card of more than one row; a card of one says it in its story), its repository (none under
its own heading in the Repo order, its name alone under its owner's in the Org order, `heading`;
pinned marked, **Not cloned** with **Clone it** for a pinned repository
without a clone, which calls the launcher's `CloneRepo` and says where it went), what is
happening there in a few words that never repeat its state's tag (`rowSaid`, `contextLine`:
**Dependabot PR** "#27 · checks failing" (from Go's `checksState`), **PR open** "#123 · checks
passing · approved", **Agent on its PR** "#12", **Bumped** "#45 to 0.31.0", **Waiting for GitHub**
"#2 merged" (a row the clones alone raise, **Waiting for your clone**, `stateLabelOf`; what it waits
for in its drawer), **Fixed on GitHub** "Your clone is behind"; for one to do, where its alert is,
but a leaked secret's, or a code scanning card's of one row, whose card's line says it),
**Can't be read** while its list's last read didn't list it, **Still waiting after a day**; on a
card of more than one row its newest alert's age in the state column, in the inbox's short form
(`formatAge`, "3h"); and in the action column
its own moves (`RowMoves`: Fix checks and Clone it), then its own Fix… (`RowFix`), which a row
offers only while it is to do (`asksFix`) and only on a card of more than one row, where it
means that repository first, as a row's
verb, `LaunchControls`' `rowVerbClass`, under its card's ✦ Fix…, so a card of one, as every card
of the Repo and Org orders is, has its own Fix… alone, its sessions' `SessionTag` (`rowSessions`, on a card of more
than one row, saying which repository's session it is, never the session the card's pill shows,
`pillSession`, so one session shows once), and the chevron, whose → and ← unfold and fold it and ↑ ↓ move between
rows, and whose Enter and Space do. A fix at work names its pull request with its checks and
review once known ("#215 · checks running · review required", `pullLine`), its session's tag
beside it. Its repository filters by it (`FilterText`). A click anywhere on the row unfolds or
folds it, and its chevron's keys move and unfold, by the Worktrees view's own hook
(`lib/rowToggle.ts`' `useRowToggle`, which `WorktreeLine` uses too: never a click on a control in
it, a button, a link, the session's tag or Fix checks, `data-row-controls`; nor one that ends a
drag across its text, or closes a menu), its drawer outside that hit target, and focus in it
lights it as a Worktrees row is lit. Its drawer is the Worktrees view's (`worktrees/layout`'s
`drawerBoxClass`, its columns, headings, and footer): on top, its band (`worktrees/SafetyBand`
with `rowBand`: its state and its context's words, then what follows them, amber while it asks
something of the user or its checks fail, green once a merge or GitHub fixed it, blue
otherwise); then three columns, Also happening, each other context that applies, each pull
request linked once a drawer and never the one its card's next move opens, which every row of
the card is handed (`CardMove`), nor one its band names again (`contextLine`:
the session (whose tag is the row's or its card's, never again here), the routine, the fix's pull
request, Dependabot's with its checks and auto-merge and, while the inbox doesn't hold it, that
Dependabot's pull requests come to the inbox only when they ask for the user's review,
the bump, the merge waiting, Dependabot couldn't, snoozed, dismissed), each with its pull
request's link (the review sheet while the inbox holds it, else GitHub: `openPullWith`; never a
second Resolve on GitHub where its card's next move resolves, `CardMove`), or "Nothing else"; its
alerts, headed as a Worktrees column is ("Alerts 1"), or for a row the clones alone raise what
its clone requires; and About it (its clone's Path, `row.displayDir`, with Copy, as a Worktrees
drawer shows a worktree's: Go's `Row.Dir` from the last listing of the clones; Not cloned, that its secret scanning is shown to
admins alone, `row.adminOnly`, `rowAdminOnlyLine`, and that GitHub counts more open than it
listed); then what GitHub didn't list; and its footer of actions in words: its state's pull
request (Review #12, or Open #12 on GitHub, unless its card's next move opens it), Resolve on
GitHub, the advisory's page for a row with no alert, its whole repository (`RepoTriage`,
`labelled`, so it is a click away in the Level and Recent orders too: in Open, **Snooze all**,
the snooze lengths, and **Dismiss all on acme-org/example-repo**, while the row has an alert of its
own, never on a row the clones alone raise; in Snoozed and Dismissed, **Unsnooze
acme-org/example-repo** or **Restore acme-org/example-repo** where the repository's own triage
put the row there), and Clone it. Each alert: its number, severity, where it is
(`alertWhere`, what its manifest requires worded by `requirementWords`: an exact version without
GitHub's `=`, a range as GitHub writes it), when it was raised, what the tool said, and for a
secret its validity, where it
leaked, and the steps (`secretSteps`), never the secret; with the inbox's Snooze split button
and Dismiss while open, named for that alert ("Snooze #7 on acme-org/api for 3 days"), the same
picker as the card's, Unsnooze or Restore (`BringBackButton`) while it is set aside by its own
triage (`ownTriage`; one set aside with its whole card comes back with its card), and its ↗. A row whose Dependabot pull request's
checks fail, while the inbox holds it (`failingPull`: the `dependabot-open` context's
`checksFailing` with its item), offers **Fix checks on #12**: App's `fixChecksFor`, the inbox's own
launch control (`LaunchControls`, its row variant, with `situation="checks_failing"` and the verb
`verb` names), so it is an item's launch with its situation's prompt, exactly as an inbox card's
Fix checks, never a repository's. On sample alerts (`view.samples`, as the inspector puts them in)
no row offers Clone it or Fix checks, since their repositories are samples, and the Fix dialog
opens as on any card but launches nothing (`samples`), saying so; Go refuses the clone, and a fix
of a sample alert, too.

Every triage goes through the view's `useTriage`, as the inbox's cards' go through
`useItemActions`: `Snooze`, `Dismiss`, or `Restore` with its targets, a card, alerts, or a
repository (`{ of: 'repo', key }`), the view it answers shown at once, and the inbox's toast
saying it, its words the inbox's ("Snoozed until Wed, 9:00 AM", from the time Go answered,
`snoozedUntil`, a repository's from its rows'; "Dismissed"; "Unsnoozed" or "Restored"), what it
set aside as its detail (for a whole repository how many alerts the Open list holds on it,
`actions.repoAlerts` over `alertsOnRepo`, each counted once: "Dismissed · 52 alerts on
acme-org/example-repo", `repoTriageName`), with Undo after a snooze or a dismissal; a refusal says why ("Could
not dismiss “…”"), as Go's of a restore that would change nothing does, so no toast says it
brought back what it didn't. GitHub never hears. Copy link's toast says it copied, and Clone
it's where the clone went, or that the repository was already cloned (`CloneTarget.found`).

## The Fix dialog

`FixDialog.tsx` loads on the first Fix… (`React.lazy` in `SecurityView`, so neither the first paint
nor the tab's own chunk carries it). A card's ✦ Fix… opens it on the card's first row to do, on
the kind's default prompt, or on the prompt chosen from its ▾
(`promptId`); a row's own Fix… (on a row to do, `asksFix`, on a card of more than one row) on
its repository; and in the Repo and Org orders on the whole card (`fixCard`: the
card's
repositories from every list, the open ones first, each once), the repository clicked listed and
ticked first. Its words and rules are `lib/securityFix.ts`; Go decides every row's state and every
repository's launch settings. It is the launch options' own frame (`LaunchFrame`), in two parts:

1. **The repositories**, in the merged-branches dialog's style (`useTicks`, a box per row ticked by
   a rule, a count of the ticked): each row's box, its repository, its state (`StateTag`) and what
   is happening there, and its version (`alertWhere`, or `blastWhere` for a row the clones alone
   raise, "go.mod requires 0.30.0"). Each launch names its row's alert (`FixRow.key`,
   `fixAlert`): its first, the worst, or, on a package's row of several advisories, the one whose
   advisory's fix is the highest version, so the bump its prompt asks for clears every advisory
   a version fixes there (a session that takes every alert of a row is to come); or, for a row
   with none, the row's own key (`row.blast.key`), which Go reads as that advisory on that
   repository. Ticked to start: to do and Dependabot couldn't (`fixRows`), and the
   repository whose own Fix… opened the dialog. Held, never ticked, each with why: an agent or a
   routine on it now (a fix's session, one on the related pull request), Dependabot's pull
   request open, a merge GitHub is still closing the alert after (for a row with no alert, a
   merge its clone hasn't fetched), a secret to resolve, and a clone behind an alert GitHub
   closed ("Fixed on GitHub: fetch your clone, and the row clears"). Unticked but tickable, each
   with why: snoozed, dismissed, a fix under way that may never close the alert, the fix's pull
   request open, a bump, or a merge GitHub hasn't closed it after in a day, and a row with no
   alert whose clone is behind GitHub, which may already be fixed (`fixable`). A repository Go says can't launch
   (`RepoTarget.problem`: archived, read access only, or what couldn't be read of it) or can't be
   cloned where Clone it would put it (`clone.taken`) is held with that sentence; one **Not
   cloned** is ticked and says it "clones into ~/projects first".
2. **The launch options**, as Upgrade's (`LaunchFields`, `LaunchPreviewSection`): the prompt, in
   the launch options' own Prompt (`LaunchMenu`'s `PromptChoice`, which an item's draw too, its
   name said whole under it), focus moving to it once it shows and kept as it moves from the view
   that waits for each repository's settings into the launch options (`promptFocus`), until the
   user moves on, from the prompts for security alerts that cover the card's kind (`fixPrompts`,
   its own filter, since `promptApplies(p, '')` offers prompts for repositories alone), the kind's
   default first; the worktree row as an item's (a new one for each repository, checked and
   fixed); the agent, model, effort, plan mode, and Fast mode as the launch menu's layer. Each
   repository resolves its own launch defaults with the prompt and agent chosen (the launcher's
   `ResolveRepos`, one call for them all, listing the clones once), so the profile is never chosen
   here: `LaunchFields`' `profile` stands a sentence in place of its choice, the profiles summed
   up (`profilesLine`: "2 on your default profile, 1 on acme-org's work profile"), and the agents
   when they differ (`agentsLine`). `LaunchFields`' `inheritedAgents` are the agents the ticked
   repositories land on: while they land on more than one and none is chosen, no agent shows
   chosen, the model and effort are off with a line saying why, Fast mode hides, and no launch is
   sent any of them; a click on an agent not every one lands on sends it to them all. The settings
   shown and the preview are the first ticked repository's with a clone (`PreviewRepo`, its alert
   named). The button names the count and the agent (`openLabel`): **Open 3 in Claude**, or **Open
   3** across agents.

**Open** launches the ticked repositories one after another, each once the one before it ended:
one not cloned is cloned first (`CloneRepo`), then `LaunchRepo` with its first alert
(`RepoLaunchRequest.alert`), the choices, and no profile. Go names its worktree for what fixes it
(`sec-<slug>-<YYYYMMDD>`) and records the fix as the session starts, so the row follows it
whatever the dialog does. Each row says how its launch went: started (with what it said, as that
the Security tab couldn't record it), refused in Go's words (a busy clone's "A release is using
acme-org/api right now.", a clone that failed), or held for a session running where it would
start, whose **Start beside it…** asks first with the launch menu's `LaunchHoldDialog` and sends
its request again with `alongside`; the others start all the same. When every one started with
nothing to say, the dialog closes; otherwise it stays, **Done** closes it, and the rows that
didn't start (and one that started unrecorded, unticked) can be ticked and opened again, the
started ones locked. Closing it while they run (Cancel, Escape, or its page hiding) stops them
after the one in flight, the rest left to do, and the tab's toast says what started and what
didn't (`stoppedReport`, through `onReport`).

A leaked secret is fixed one repository at a time: its card's dialog lists its one repository,
its box fixed, offers the secret kind's prompts, and says plainly what the agent's provider sees
(`readsSecret`, the agent registry's `provider`: "The agent reads the file that holds the secret,
so Anthropic will see it. Revoke it first."). Open stays off until the user ticks "I revoked this
GitHub Personal Access Token at GitHub" (`revokeLabel`; "at its provider" when the app can't tell)
while the provider says it is active or can't say; it starts ticked, saying why, once the
provider says it no longer works (`revokedFor`, `revokeWhy`).

`SecurityGuide.tsx` is How to read the Security tab, the inbox's card guide for a Security
card, in the guide's own dialog (`card/CardGuideDialog`'s `GuideDialog`, which How to read a card
is shown in too): the real card, drawn from a fixed sample (`guideCard`) in an inert frame with
actions that do nothing, its parts numbered by the guide's markers (`card/CardGuide`'s
`GuideSample`, placed as `CardGuide` places its own, measured from each part's `data-guide`:
`edge`, `avatar`, `title`, `story`, `byline`, `chips`, `track`, `actions`, and, marked on the sample
alone, `guided`, `rows` on its first row and `blast` on its first row the clones alone raise,
whose markers sit `left` of them in the empty column under the shield), the card's rows set
lower there so the markers under its line have room. Its sample (an agent fixing one
repository, its pull request open, one repository to do, a clone with no alert) and the dialog,
as wide as the window allows up to 88rem, so the sample card has a page's widths, show every
part its paragraphs describe whole, the pill's words and the line's counts and age included;
then `GuideLegend`, one paragraph a marker
(`securityParts`); then the key, as the inbox's: `EdgeKey` with the edges a Security card takes,
`TrackKey` with the track's looks it draws, in the inbox's words, How bad (each severity's
shield, `avatarTints`), and Everything else.

## The chip on related pull requests

`card/SecurityChip.tsx`'s `SecurityChip`, in the risk chip's family (`ShieldChip`, which a
Security card's own 🛡 chip is too), on an inbox card (beside the
risk chip, outside the card's chip slots, so it takes none while it shows nothing), on a compact
card as its shield alone beside the risk's (`look="icon"`, in the risk's column, two shields
wide), and in the review sheet's header (`look="tag"`): the first card's words (`chipWords`, "GHSA-xxxx · high",
"CodeQL go/clear-text-logging", "Leaked secret", and "fixed" once its alerts closed) in its
severity's tone, how many more it relates to, each summary in its tooltip, and a click that opens
the card in the tab, or its alert on GitHub once fixed. It reads `SecurityChipsContext`, which App
provides only while the tab is on, so a chip that changes renders that chip alone, never the card.

## Settings

Settings → Labs (`LabsSection`) holds **Security alerts (beta)** alone, its switch and its one
line ("Open security alerts, grouped by what fixes them. Still being built."),
as it holds Autopilot (beta) (10a, item 2), each line ending, while its switch is on, with a link
to the switch's own section (**Settings → Security**, **Settings → Autopilot**, `Line`, through
`SettingsView`'s `openSetting`): turning it on stores it, which starts the first sweep in Go,
one, and reads the prompt library again (the switch gave it the starters for security alerts). Its settings are a section of their own, **Security** (`SecuritySection`,
marked Beta), in a sidebar group of its own after Autopilot's, shown only while the switch is on
(`hiddenOf`, `shownSection`; asked for while off, the page opens Labs, as for Autopilot). It
reads App's `useSecurity` state, which `SettingsView` hands it, and holds, in order:

- **Check every**, the sweep's interval, from `securitySweepChoices`, at the section's top as
  Service status holds its check's (Autopilot has no interval to follow), with what a sweep costs
  and that a change applies at once, and **Generic secrets**, each saved as soon as it is set. Settings → Refreshing keeps no row for it, as it
  keeps none for the status check's.
- **Last sweep**, with **Check now** (as Autopilot's This Mac has Check again): what the sweeps
  learned (`capabilityLine`, the status's `summary`) and when the last one read, or, while one
  runs, `SweepProgress` in `detail`; then what held or stopped it.
- **What it couldn't read**, always: each repository's list and why (`unreadableLine`), by
  repository, each kind refused for want of a scope with its command, and where secret scanning
  is its admins' alone, each one the user hid on the tab with a notice's × marked *hidden on the
  tab*, so this section is where a hidden notice stays visible (the owner chose it over a "show
  hidden" control).
- **Banners and prompts**: a row each, what it holds and a button that turns to it (**Open
  Notifications**, **Open Launching**), each fact said once: the banners and the per-kind default
  prompts stay where every other banner and default lives. `SettingsView`'s `openSetting` turns
  to the section and scrolls the setting's row (its `data-setting`) to the top, once: the setting
  asked for is forgotten as the page turns anywhere else (`setSection`), so the sidebar, or
  Settings opened again, opens that section at its top.

The API budget's menu (`RateGauge`) says the tab's share of GraphQL and REST in one line once it
spent something (`securityShareOf`).

## At scale

A tab of hundreds of cards renders only what changed, and draws only what is near
([measured](../../performance/security-tab.md#rendering-at-scale)):

- **Each read keeps what didn't change.** An event's read asks Go for the view only if it
  changed since the one the tab holds (`CardsIfChanged`, by the view's `version`), so an
  unchanged tab is neither sent nor drawn again; a changed one is shared with the view before
  (`lib/securityShare.ts`, as `lib/share.ts` shares the inbox's snapshot): every card, row, list,
  and section that holds the same data keeps its object.
- **Cards and rows are `memo`'s**, as an inbox row is (`ItemRow`): the compiler keeps a component's
  own output, not the element a list hands each card. Their props stay the same while their data
  does. `SecurityView` makes its actions' functions once (`act`, which reads the tab as last drawn,
  `latest`, when it runs), so `SecurityActions` changes only with what rarely does (the agents,
  the snooze length, the clone root, samples, the pinned and muted repositories, and each kind's
  Fix… name, `fixNames`); what changes often reaches the cards apart: each card's sessions, those
  its rows name, as its own prop, kept while they hold the same data (`cardSessionsById`), and Fix
  checks through `FixChecksContext`, which only a row whose checks fail reads. A row takes its
  card's toggle and its repository rather than a closure of its own, and a whole repository's
  alerts are counted at the click (`repoAlerts`). App makes `openSecurityChip` once, and works out
  the toolbar's count and suggestions apart from `searchFor`, so neither runs on every render.
- **The list draws its first 40 cards** (`pageSize`), and 40 more each time its end comes within a
  screen of sight (`LoadMore`, an `IntersectionObserver` on the page's scroller, keyed by the cards
  drawn, so a list whose end stays near keeps growing; its "Show 40 more of 460" button serves a
  screen reader). A section's heading counts and sets aside the whole section, drawn or not. The
  card asked for is drawn first, however far down it is, and then scrolled to. Another list, order,
  or filter draws from the first page again; a read or a hidden tab keeps what is drawn. ↑ and ↓
  reach the rows drawn, the list growing ahead of them. `content-visibility` stays off the cards
  (`index.css`). Show more, remounted with each page, and the filter's note sit in a tail `<div>`
  that is always there, so the cards' `<div>` never turns last of its parent: the app's WebKit
  restyles all inside an element whose `:last-child` changes, 250 ms at 200 cards (the inbox's
  lists keep such a tail too, `ListSection`).

No web worker: the tab's own work at 2,000 cards (sharing, the filter, the suggestions) takes a few
milliseconds each, against a copy of the whole view to and from a worker, and decoding the
answer is the runtime's own.

## Tests

`lib/security.test.ts` and `lib/securityFilter.test.ts` test the words (each fact said once),
the edge, the track, the lookups, every filter key, a row the clones alone raise, the triage
story in the set-aside lists (a repository's included), a whole repository's alerts counted and
named, and the lines of what can't be read, and `lib/securityFix.test.ts` the Fix
dialog's rules, such a row's key, its clone behind held, and one that may already be fixed left
unticked;
`SecurityView.test.tsx` the inbox's header, tabs, and sort, triage from the card's quiet controls
and its menu with the inbox's toast and Undo (the snooze settings too), Unsnooze from a card's
primary, the empty lists, the notices' one line, their disclosure, and their close (until they
change, and while samples stand in), the admins-only note, the filter (its No items match, a list
pointing to the others, and a row's repository), a card asked for, Clone it, How to read with a
marker on each part its paragraph says, the Fix dialog opening (from the Repo order too), Fix
checks, a row as its fix moves from its session to gone, Check now and the cards it reads again,
and a whole repository set aside from its Repo-order heading with Undo, restored from its heading
in Dismissed, and none from an owner's heading;
`FixDialog.test.tsx` the ticks and their reasons, the prompt filter, the profiles summed up, the
count on the button, the launches in turn with their alerts (the second waiting for the first), a
hold, a busy clone, and a failed clone on their rows, the batch stopped by closing and its toast,
the rows that didn't start opened again, a fix left unrecorded, mixed agents with and without one
chosen, a repository cloned first, the preview, the secret's revoke box in each validity, and a
row with no alert launched by its own key beside a clone behind held; `SecurityCard.test.tsx` the
card's anatomy (the inbox's story, chips, track with its titled steps, and action column), the
inbox's session tag and panel from the window's own list and from what Go said, a fix's pull
request as the next move while its session works, Dependabot's opening on GitHub with its checks
and why, its merge waiting, a row's own Fix… only on a row to do on a card of many rows, a
card's ✦ Fix… off while no row is to do, each alert's Snooze, Dismiss, and Unsnooze, a row's
whole repository from its drawer (none from a row the clones alone raise) and its Restore from
the tag, drawer, menu, and primary of a card its repository's triage put there, the card's
menu, its accessible name and
description (its severity and kind), every row's
context in its drawer, the rows the clones alone raise in each of their wordings, their drawer,
the card's word on the clones, the title's focus ring unclipped, a card of one such row with no triage of its own, the
title unfolding every drawer (by keyboard too), the GHSA and rule IDs opening GitHub, a row
unfolding from a click on it but never from a control or a drag, and a row's admins-only line; `SecurityChip.test.tsx`, `card/CompactRow.test.tsx`, and `review/ReviewHeader.test.tsx` the chip; `LabsSection.test.tsx`
and `SecuritySection.test.tsx` the settings (with `SettingsView.test.tsx` for the section shown
only while on and its links, and `RefreshingSection.test.tsx` for the row it no longer has);
`lib/securityProgress.test.ts` the progress's words, the slow threshold, and the failures, and
`SecurityView.test.tsx` and `SecuritySection.test.tsx` the progress drawn mid-sweep;
`useSecurity.test.tsx` the reads, the cards' again on the inbox's, the sessions', and
Autopilot's updates, and the progress followed from the status, from its events, and never past
the sweep's end; `securitySessions.test.ts` the sessions found by ID or made from Go's words, and
a card's own kept while they hold the same data; `securityShare.test.ts` a view shared with the one
before; `LoadMore.test.tsx` the end watched ahead of its scroller; `SecurityView.test.tsx` the list
drawn a page at a time, from its first page again, with whole sections under the headings and the
card asked for drawn past them; `App.security.test.tsx` the tab, its badge, the menu bar's and a
banner's card, the chip's, and Fix checks found by its item; and `App.security.renders.test.tsx`,
the tab's render profile (run through the React Compiler by `pnpm test:renders`): 500 cards, the
first page alone mounted on opening, and each read, sessions update, toast, filter keystroke,
change of order, and sweep's progress rendering only the cards it changes or brings, with the
tab's own work timed at 2,000 cards.
