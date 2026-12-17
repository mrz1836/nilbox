# Security alerts by repository

[Docs](../README.md) › [User guide](../README.md#user-guide) › [Security alerts](security-alerts.md) · Design: [The Security tab (frontend)](../architecture/frontend/security-tab.md#by-repository), [Its Fix dialogs](../architecture/frontend/security-tab-fix.md#a-repositorys-fix-dialog), [Following a batch](../architecture/frontend/security-following.md), [Select mode](../architecture/frontend/security-tab-select.md), [Fix units](../architecture/secalerts/units.md), [Batches and their claims](../architecture/secalerts/claims.md) · See also: [Security alerts by fix](security-by-fix.md), [Prompts](prompts.md)

The **Repositories** view, the [Security tab](security-alerts.md)'s own to start with, shows a
card per repository, the fixes that clear its alerts under it ([what a fix
is](security-alerts.md#what-a-fix-is)). A repository of 112 alerts is one card of 24 fixes, and
you can clean it up in one session, one worktree, and one pull request.

## A repository's card

Each card is built as an inbox card is:

- **The edge,** for whose move it is: the accent while a fix is yours to do, blue while an agent
  is on one, grey while it waits on a pull request or on GitHub. The repository's initials stand
  where an inbox card shows its author, and a pin marks one you pinned.
- **Its name** (the name alone under its owner's heading in the Org order): a click on it, or on
  the card's empty space, unfolds its fixes.
- **The line under it:** where it stands, in the edge's color (*24 fixes to do*, *3 fixing*,
  *PR #88 open*, *Waiting for GitHub*), then its alerts and the worst of them (*112 alerts ·
  worst critical*), while an agent is on it how many fixes are still to do, while it waits on a
  pull request how many fixes and that *they close when it merges*, and how old its oldest alert
  is (*oldest 32d*). Then its alerts by kind, two quiet counts: Dependabot's beside a package,
  code scanning's beside a bug.
- **Chips only when something is unusual:** **1 leaked secret**, in red (revoke it, then fix it
  alone), and **Not cloned** (a fix clones it into your clone root first).
- **The severity bar:** its alerts by severity, worst first, each part as long as its count, in
  one color, strongest for critical, with the counts under it. Point at the card, or move the
  keyboard's focus into it, and the bar gives way to **↻ Refresh**, which reads the repository's
  alerts from GitHub again now, every kind on it alone, without checking every repository ([one
  card at a time](security-alerts.md#what-it-reads-and-how-often)), and to **Snooze** and **Dismiss** for
  the whole repository: every alert on it, on every card, and those GitHub raises there later too
  ([a whole repository](security-alerts.md#snooze-and-dismiss)). **Refresh from GitHub** is under
  its ⋯ → **Alert actions** too, in every list.
- **Your move:** **Show** (**Hide** once unfolded), in the edge's color while a fix is yours to
  do; or **Open #88** once a pull request about its fixes is open and the card waits on it, in
  the review sheet while your inbox holds it, else on GitHub. In **Snoozed** and **Dismissed**,
  **Unsnooze** or **Restore** where you set the whole repository aside.
- **The agent's move:** **✦ Fix 23 in one session…**, every fix its Fix dialog ticks to start,
  and its ▾: **Critical & high**, **Dependabot only**, and **Code scanning only**, each with how
  many fixes it takes, and **Choose…**. Each opens [the repository's Fix
  dialog](#fixing-a-repository). Once a pass's pull request merged with more still to do, it is
  **✦ Fix the next 10 in one session…** ([passes](#passes)). While a session works on its
  fixes, the slot is that session's live pill ([following a batch](#following-a-batch)).

## Its fixes

**Show**, or the name, unfolds the card's fixes in groups, each under a heading like the prompt
library's that counts its fixes and alerts: Dependabot's by ecosystem and manifest (*Dependabot ·
npm · web/package.json · 9 fixes · 35 alerts*), code scanning's by tool (*Code scanning ·
CodeQL*), and the leaked secrets last. Each group shows its three worst, then *and 6 more fixes
here*, and **Show all 24** shows every one. One line a fix:

- **A bump:** *lodash → 4.17.21 · clears 6 alerts (2 high, 4 medium)*, counted as the strip counts
  them, one an advisory in each manifest (3 advisories in two lockfiles are 6 alerts), *→ at
  least 1.2.0 and 1.0.post1* where the versions don't compare, *2 raised by the clones* when your
  clones add to it, a **dev** tag when only development needs it, or *No fix released yet*.
- **A rule:** *go/sql-injection · 14 places in 6 files*, then the rule's name.
- **A leaked secret:** its type, *deploy/staging.env:4 · revoke, then fix alone*, and **Fix
  alone…**, which opens its own Fix dialog ([A leaked secret](security-alerts.md#a-leaked-secret)).

After its words, **6 alerts ▸**, always shown, unfolds the fix's alerts under its line, worst first:
each one's severity, its advisory's summary or the tool's words, and, quieter, its number, its GHSA
ID or place, and its manifest (*#3 · GHSA-… · web/package-lock.json*), each opening its page on
GitHub. They're read from Nilbox's own copy as the list first unfolds, asking GitHub nothing; the
fixes' lists add up to the strip's count.

Then its state: **To do**, **Fixing** (with whose session or batch), **Done in session**, **PR
#88 open**, **Dependabot #12**, **Still waiting** a day after its merge, or another of the
[rows' states](security-by-fix.md#the-rows); **Also in 3 repositories ↗** where the same fix is
needed elsewhere; and its oldest alert's age. **Also in** switches the tab to **Fixes**, which it
keeps as your choice, and shows that package's or rule's card there, marked.

Under a filter, a card keeps the fixes that match, each counting only the alerts the filter keeps
(*clears 2 alerts (2 high) · 4 more not in view*), and its counts, edge, and pull requests
follow, so the strip's tiles add up to the cards in either view. Words match names and IDs here
alone: a repository, a package, a rule, a secret's type, a manifest, or a GHSA or CVE ID
([Filtering](security-alerts.md#filtering)).

## Fixing a repository

**✦ Fix 23 in one session…** opens **Fix acme-org/example-api**: *One session · one worktree · one
pull request* for the fixes you tick there. It fits the window whatever its size and never
scrolls as a whole: its title, Scope, Size, and the buttons always show, and between them are
three one-line sections, of which one opens at a time and scrolls inside itself.

- **Scope:** four buttons, each with how many fixes it ticks (the alerts in its tooltip):
  **Critical & high**, **Runtime** (all but those only development needs), **Everything**, and
  **Custom**, your own ticks, which opens Fixes; a box you tick or untick presses Custom. The
  card's ▾ opens on Critical & high, on Custom with Dependabot's or code scanning's fixes ticked,
  or, for **Choose…**, on Custom with nothing ticked and Fixes open. While the filter narrows the
  card, it opens on **In view** instead, with exactly the fixes the card showed, and for the next
  pass on **Next pass**.
- **Size:** a meter to 50 with a mark at 10 (*7 of 50*). Past 10, an amber line says **Large
  sessions stall:** *23 fixes in one.*, with **Take the 10 worst** and **Split into 3 passes**
  ([passes](#passes)). Past 50 it turns red (**Over 50 fixes.** *One checklist holds 50 at
  most.*) and the launch is off until you take fewer.
- **Fixes:** closed, *7 fixes · 49 alerts · 7 left out (in a session or PR) · go-git/v5,
  x/crypto, +3*. Open, every fix in its group, worst first, each group's heading held at the top
  as it scrolls (*3 of 5 ticked*), each line with its alerts by severity. A fix something already
  handles is left out and says so (*In batch sec-example-api-20261201, left out*, *PR #88 open,
  left out*), a bump with no fix released can't be ticked, and a leaked secret's box stays off
  beside **Fix alone…**.
- **Launch:** closed, *Claude · default model · High effort · Fix repo alerts ·
  sec-example-api-20261207*. Open, the launch options: the prompt, from your prompts for many
  alerts (the **Fix repo alerts** starter to begin with), the agent, model, effort, and plan
  mode. The profile is never chosen here: the repository launches on its own [launch
  defaults](launch-defaults.md), its org's profile above all.
- **Preview:** closed, *15 lines · one pull request for 49 alerts*; open, exactly what the
  session gets, its checklist a line per fix.

The warnings sit with the parts that always show, never inside a section: the size's, a
repository not cloned (*Not cloned: Open clones it into ~/projects first.*), a launch that can't
go ahead, and a prompt that doesn't cover a kind ticked. In a short window, under about 660
pixels high, as the smallest the app opens to, the scope buttons keep one line with their
counts, the subtitle goes, and with a warning showing, the meter gives way to it.

The button always says what it launches: **Open in Claude · 7 fixes**, **Open pass 1 in Claude ·
10 fixes**, or **Clone and open in Claude · 9 fixes**. The session starts in a new worktree,
`sec-example-api-20261207`, off the repository's freshly fetched default branch (or its [base
branch](launch-defaults.md#a-repositorys-base-branch)), shows its checklist, ticks each line as
it commits that fix, and opens one pull request. The fixes it takes are claimed for it: no other
fix takes them while it holds them, and both views read them **Fixing**. Once it starts, the
dialog unticks them, so the same ticks never launch twice.

## Passes

**Split into 3 passes** takes the 10 worst now (**Pass 1 of 3 now:** *the 10 worst, 71 alerts.
The card offers the next pass once this one’s pull request merges.*), with **One session** to
undo it; **Take the 10 worst** leaves only those ticked. The rest stay to do. Once that pass's
pull request merges, the card's line says *next pass: the 10 worst of 17 to do*, and its button
is **✦ Fix the next 10 in one session…**, which opens the dialog on **Next pass**. A pass is
offered only after the one before it merged, never while a session still works there, and it
starts from the default branch, so two open pull requests never fight over one lockfile.

## Following a batch

From its launch until GitHub closes what it fixed, the repository's card in the Open list
follows its session, whatever the filter shows:

| Moment | The card |
|---|---|
| Working | A blue edge, *Claude working · 3 of 7*, and the live pill, a tick a fix filling as the session ticks its checklist; a fix done reads **Done in session** |
| Needs approval | An amber edge, *Claude needs your approval* (or *answer*) and what for, and **Show terminal**, breathing |
| Pull request open | A grey edge, *PR #215 open · checks running*, its title, *7 of 7 ticked*, and **Open #215** |
| Some couldn't be done | The accent's edge, *5 fixed · 2 couldn’t*, *PR #215 open · 2 back to do*, and the two back to **To do**, each with the agent's reason, listed under the card even while it is folded |
| Merged | A grey edge, *Merged #215 · waiting for GitHub*, and when each kind closes (*Dependabot closes 25 alerts within a minute or so · code scanning closes 24 alerts at its next analysis*) |
| Cleared | The next check takes the alerts out of Open: the tiles stop counting them, the trend counts them closed, and the card reads as any other |

A fix the session leaves unticked goes back to **To do** once the session ends, never silently,
saying why: the agent's own reason, or *Left unticked, with no reason given.*, *Not in the
session's checklist.*, *The session ended without its checklist.*, or *Done in the session, but
no pull request was opened.* While the session is idle and hasn't said its last words, the card
reads *3 of 7 done · Claude’s session holds the rest until it ends*. A pull request closed
without merging reads *PR #9 closed without merging*, on your edge. By fix, the batch's rows say
the same ([Fix the alert](security-by-fix.md#fix-the-alert)).

## Select mode

**Select**, in the list's header while it shows Open by repository, puts a box in each card's
mark and on each fix's line once unfolded:

- **A card's box** ticks every fix its **✦ Fix…** would, never a leaked secret, a fix already
  under way, or a bump with no fix released, and shows partly ticked while only some of them
  are. A click on a ticked or partly ticked box unticks the whole card.
- **A fix's box** ticks that fix alone. One that can't be ticked says why while you point at it.
- **Shift-click** a card's box to tick, or untick, every card shown from the last box you
  clicked.

**Select** again leaves select mode and unticks everything. A tick never comes back on its own:
one whose fix a launch claimed, or that left Open, drops. While anything is ticked, a bar held at
the foot of the list says what, *2 repositories · 26 fixes selected · 117 alerts*, with:

- **✦ Fix, one session each…**, which opens **Fix 2 repositories**: one session, one worktree,
  and one pull request for each repository, of the fixes ticked there, each on its own launch
  defaults. A repository past 10 fixes says that large sessions stall, and **Take the 10 worst
  of each** cuts every session to its first pass (**Take them all** undoes it); one past 50, or
  with nothing ticked still to do, is held, saying why. **Open 2 sessions in Claude · 26 fixes**
  launches them one after another, cloning a repository first where it isn't.
- **Snooze** and **Dismiss**, which set the ticked fixes' alerts aside on this Mac, a repository
  whose every fix is ticked as a whole (those GitHub raises there later too), with the toast's
  **Undo**. GitHub never hears.
- **✕**, which unticks everything.
