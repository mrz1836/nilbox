# The Security tab

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · See also: [`internal/secalerts`](../secalerts/README.md)

The Security tab (Labs) shows what [`internal/secalerts`](../secalerts/README.md) read and decided: Go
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
list, never as clean, and each scope GitHub refused, with its `gh auth refresh` command, each with
a Hide that keeps it hidden on this Mac until what it says changes, through `SetWarningsHidden`,
whose answer the status shows at once; a quiet "2 hidden · Show" that shows them all again; and,
quietly, under the box, where secret scanning isn't read because GitHub shows it to admins alone,
`adminOnlyLine`, never a warning: [what can't be read](../secalerts/warnings.md)); the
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
rows' repositories, files, and messages, and what a clone requires on a row the clones alone
raise. A section left with no card drops. Its suggestions are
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
someone else's otherwise; the title, a button (`aria-expanded`, Enter and Space, a focus ring,
the inbox title's hover) that unfolds every row's drawer and folds them again, with its chips
(`parts.tsx`: severity, kind, development only, and for a secret its validity and where it
leaked), which describe the card to a screen reader (`aria-describedby`), and its GHSA ID, or a
code scanning rule's ID, a button that opens the advisory's page, or the rule's alert's page, on
GitHub (`cardIdLink`); one line (`cardLine`) that says each fact once, never what a chip says:
what fixes it (an advisory's package and the version that fixes it, "golang.org/x/net · fixed in
0.31.0"; a rule's tool and short name, "CodeQL · clear-text-logging"; where a secret is), and,
only on a card of more than one row, each state counted ("10 repositories: 3 fixing, 1 PR open,
2 Dependabot PRs, 4 to do"), never naming a single row's repository; the track (`SecurityTrack`, the inbox's `StateTrack`'s look,
from `cardTrack`: someone on it, a pull request open, merged and waiting, each step done once
every row passed it, a cross while one's checks fail, held while a secret waits to be resolved);
the next move (`nextMove`: Fix… while a row is to do and the Fix dialog can open, Resolve on
GitHub for a secret whose fix merged, the related pull request, or Open on GitHub) with the
agent's session beside it (`SessionPill`, with Show in terminal while its tab can be brought
forward); and its menu: the inbox's snooze lengths, Dismiss on this Mac, Bring back once set
aside, and Open on GitHub. In the Level and Recent orders it sets the whole card aside, its
advisory or rule on every repository; a card of one repository, as the Repo and Org orders show
them (`perRepo`), sets that repository's alerts aside alone, and its toast says where
(`setAsideOf`), and one of a row the clones alone raise, which has no alert of its own, offers
no snooze or dismiss there (the whole card's stay in the Level and Recent orders). Its Bring back
brings back what put it there (`broughtBackOf`): the card, set aside whole, or each of its alerts
set aside alone; with neither, it offers none. Leaked secrets come first in every order, as Go
orders them.

**The blast radius.** A Go advisory's card also lists the rows the clones alone raise
([internal/secalerts](../secalerts/blast-radius.md)), each with `row.blast`: one with no
alert of it reads **No alert, but the clone requires 0.30.0** (`blastLine`, the version without
go.mod's `v`) beside a **No alert** tag, whose title says whether Dependabot's alerts are off
there (its `read`, `disabled`) or GitHub hasn't raised it, and is to do like any other row, its
Fix… included; one whose alert GitHub closed while its clone is behind reads **Fixed on GitHub ·
your clone is behind** (the `behind` state, **Clone behind**), offers no Fix…, and stays off the
card's track (`cardTrack` follows the fixes alone). Such a row has no alert's age. Its drawer
(`BlastItem`) says GitHub raised no alert there, or closed it, lists each `go.mod` that requires
the package (its module and version, `indirect`, the range it is in, the first version that
fixes it), says what was read (`origin/main` in the clone, asking GitHub nothing) and, for one
behind, that fetching clears it, and opens the advisory's page. Once its fix merged it reads
**#41 merged · clears once your clone has fetched it** (`contextLine`'s `clone`), not waiting for
GitHub. Under the rows, the card says what it learned of the clones without an alert
(`cardBlastLines`): how many were checked, from origin's default branch, with no request; the
repositories with no clone, which aren't checked; the clones that couldn't be told; and a range
it can't read. How to read's sample card holds such a row.

`SecurityRow.tsx`'s `SecurityRowLine` is a repository's row, as the Worktrees view's rows are: its
state, its repository (pinned marked, **Not cloned** with **Clone it** for a pinned repository
without a clone, which calls the launcher's `CloneRepo` and says where it went), what is
happening there in a few words that never repeat its state's name (`rowSaid`, `contextLine`:
"#27 is open · checks failing", "#45 to 0.31.0", "#123 merged · waiting for GitHub", "Fixed on
GitHub"; for one to do, where its alert is, but a leaked secret's, whose card's line says it),
**Can't be read** while its list's last read didn't list it, **Still waiting after a day**, its
newest alert's age, and the chevron, whose → and ← unfold and fold it and ↑ ↓ move between rows,
and whose Enter and Space do. A click anywhere on the row unfolds or folds it, as the Worktrees
view's rows do (the same rules: never a click on a control in it, a button, a link, the session's
pill or Fix checks, `data-row-controls`; nor one that ends a drag across its text, or closes a
menu), its drawer outside that hit target. Its drawer lists every context that applies (`contextLine`:
the session, the routine, the fix's pull request, Dependabot's with its checks and auto-merge,
the bump, the merge waiting, Dependabot couldn't, snoozed, dismissed), each with its pull
request's link (the review sheet while the inbox holds it, else GitHub: `openPullWith`), what
GitHub didn't list, that its secret scanning is shown to admins alone (`row.adminOnly`,
`rowAdminOnlyLine`), Resolve on GitHub, and each alert: its number, severity, where it is
(`alertWhere`), when it was raised, what the tool said, and for a secret its validity, where it
leaked, and the steps (`secretSteps`), never the secret; with its own Snooze and Dismiss while
open, Bring back while it is set aside by its own triage (`ownTriage`; one set aside with its
whole card comes back with its card), and Open on GitHub. A row whose Dependabot pull request's
checks fail, while the inbox holds it (`failingPull`: the `dependabot-open` context's
`checksFailing` with its item), offers **Fix checks on #12**: App's `fixChecksFor`, the inbox's own
launch control (`LaunchControls`, its row variant, with `situation="checks_failing"` and the verb
`verb` names), so it is an item's launch with its situation's prompt, exactly as an inbox card's
Fix checks, never a repository's. On sample alerts (`view.samples`, as the inspector puts them in)
no row offers Clone it, Fix…, or Fix checks, since their repositories are samples; Go refuses the
clone, and a fix of a sample alert, too.

Every triage goes through the view's `useTriage`: `Snooze`, `Dismiss`, or `Restore` with its
targets, a card or alerts, the view it answers shown at once, and a toast saying it, whose Undo
brings it back; a refusal says why in the toast, as Go's of a restore that would change nothing
does, so no toast says it brought back what it didn't. GitHub never hears. Clone it's toast says
where the clone went, or that the repository was already cloned (`CloneTarget.found`).

## The Fix dialog

`FixDialog.tsx` loads on the first Fix… (`React.lazy` in `SecurityView`, so neither the first paint
nor the tab's own chunk carries it). A card's Fix… opens it on the card's first row to do, a row's
(on every row the dialog may tick, `fixable`) on its repository, the card's menu's Fix… (while no
row is to do but one may be ticked) on the first such, and in the Repo and Org orders on the whole
card (`fixCard`: the card's
repositories from every list, the open ones first, each once), the repository clicked listed and
ticked first. Its words and rules are `lib/securityFix.ts`; Go decides every row's state and every
repository's launch settings. It is the launch options' own frame (`LaunchFrame`), in two parts:

1. **The repositories**, in the merged-branches dialog's style (`useTicks`, a box per row ticked by
   a rule, a count of the ticked): each row's box, its repository, its state (`StateTag`) and what
   is happening there, and its version (`alertWhere`, or `blastWhere` for a row the clones alone
   raise, "go.mod requires 0.30.0"). Each launch names its row's first alert (`FixRow.key`), or,
   for a row with none, the row's own key (`row.blast.key`), which Go reads as that advisory on
   that repository. Ticked to start: to do and Dependabot couldn't (`fixRows`), and the
   repository whose own Fix… opened the dialog. Held, never ticked, each with why: an agent or a
   routine on it now (a fix's session, one on the related pull request), Dependabot's pull
   request open, a merge GitHub is still closing the alert after (for a row with no alert, a
   merge its clone hasn't fetched), a secret to resolve, and a clone behind an alert GitHub
   closed ("Fixed on GitHub: fetch your clone, and the row clears"). Unticked but tickable, each with why: snoozed, dismissed, and a fix under
   way that may never close the alert, the fix's pull request open, a bump, or a merge GitHub
   hasn't closed it after in a day (`fixable`). A repository Go says can't launch
   (`RepoTarget.problem`: archived, read access only, or what couldn't be read of it) or can't be
   cloned where Clone it would put it (`clone.taken`) is held with that sentence; one **Not
   cloned** is ticked and says it "clones into ~/projects first".
2. **The launch options**, as Upgrade's (`LaunchFields`, `LaunchPreviewSection`): the prompt, from
   the prompts for security alerts that cover the card's kind (`fixPrompts`, its own filter, since
   `promptApplies(p, '')` offers prompts for repositories alone), the kind's default first; the
   agent, model, effort, plan mode, and Fast mode as the launch menu's layer. Each repository
   resolves its own launch defaults with the prompt and agent chosen (the launcher's
   `ResolveRepos`, one call for them all, listing the clones once), so the profile is never chosen
   here: `LaunchFields`' `profile` stands a sentence in place of its choice, the profiles summed up
   (`profilesLine`: "2 on your default profile, 1 on acme-org's work profile"), and the agents
   when they differ (`agentsLine`). `LaunchFields`' `inheritedAgents` are the agents the ticked
   repositories land on: while they land on more than one and none is chosen, no agent shows
   chosen, the model and effort are off with a line saying why, Fast mode hides, and no launch is
   sent any of them; a click on an agent not every one lands on sends it to them all. The settings shown and the preview are the first ticked
   repository's with a clone (`PreviewRepo`, its alert named). The button names the count and the
   agent (`openLabel`): **Open 3 in Claude**, or **Open 3** across agents.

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

`lib/security.test.ts` and `lib/securityFilter.test.ts` test the words (each fact said once),
the edge, the track, the lookups, every filter key, a row the clones alone raise, and the lines
of what can't be read, and `lib/securityFix.test.ts` the Fix
dialog's rules, such a row's key and its clone behind held;
`SecurityView.test.tsx` the lists, the order, triage with Undo, the empty state, what can't be
read, its warnings hidden and shown again (the scope's too), the admins-only line, the filter, a card asked for, Clone it, How to read, the Fix dialog opening (from the Repo
order too), Fix checks, a row as its fix moves from its session to gone, and Check now;
`FixDialog.test.tsx` the ticks and their reasons, the prompt filter, the profiles summed up, the
count on the button, the launches in turn with their alerts (the second waiting for the first), a
hold, a busy clone, and a failed clone on their rows, the batch stopped by closing and its toast,
the rows that didn't start opened again, a fix left unrecorded, mixed agents with and without one
chosen, a repository cloned first, the preview, the secret's revoke box in each validity, and a
row with no alert launched by its own key beside a clone behind held; `SecurityCard.test.tsx` the
card's anatomy, every row's context in its drawer, the rows the clones alone raise, their
drawer, the card's word on the clones, a card of one such row with no triage of its own, the
title unfolding every drawer (by keyboard too), the GHSA and rule IDs opening GitHub, a row
unfolding from a click on it but never from a control or a drag, and a row's admins-only line; `SecurityChip.test.tsx`, `card/CompactRow.test.tsx`, and `review/ReviewHeader.test.tsx` the chip; `LabsSection.test.tsx`
and `RefreshingSection.test.tsx` the settings; `useSecurity.test.tsx` the reads; and
`App.security.test.tsx` the tab, its badge, the menu bar's and a banner's card, the chip's, and Fix
checks found by its item.
