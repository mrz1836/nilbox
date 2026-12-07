# Security alerts

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/secalerts`](../architecture/secalerts/README.md), [The blast radius](../architecture/secalerts/blast-radius.md), [What can't be read, and hiding it](../architecture/secalerts/warnings.md), [The Security tab (frontend)](../architecture/frontend/security-tab.md), [`internal/launcher`](../architecture/launcher.md) · See also: [Prompts](prompts.md), [Performance](../performance/security-tab.md#the-security-tabs-sweep)

The **Security** tab, marked **Beta**, reads every open Dependabot, code scanning, and secret
scanning alert on the repositories you clone and pin, groups them by what fixes them (a
package's six advisories across ten repositories are one card, one bump, not sixty), shows on
each repository what is
already happening about it (Dependabot's pull request, an agent session, your fix's pull
request, a merge waiting for GitHub), and launches Claude Code or Codex on the repositories you
tick, each in a fresh worktree of its own, each opening its own pull request. An alert leaves
the tab on its own once GitHub closes it. The tab only reads: it never writes to an alert on
GitHub, never merges, and never holds a secret.

## Turning it on

It is off on every install, until you turn on **Settings → Labs → Security alerts (beta)**, a
switch and its one line, *Open security alerts, grouped by what fixes them.
Still being built.*, as Autopilot (beta) is; while it is on, the line ends with a link to
**Settings → Security**. Off, nothing of it shows or runs: no tab, no
chip on a pull request, no request to GitHub, nothing in the menu bar, and none of its settings.
What it read before stays on your Mac, and shows again once you turn it back on.

Turning it on runs the first sweep at once, and gives it a section of its own, [**Settings →
Security**](#settings--security), after Autopilot's, where **Last sweep** shows how far that
sweep has got, then what it learned, such as *Dependabot alerts on 18 of 20 repositories, code
scanning on 12, secret scanning on 12. Nothing open.*, with its own **Check now**. It asks for no
new scope: on the repositories it was measured on, the `repo` scope your token already has read
every list. Should GitHub ever refuse a list for want of a scope, the tab says which, leaves that
list unread on the repositories it was refused on, and shows the command that grants a scope
GitHub takes it with (`gh auth refresh -s security_events`, say), as the inbox offers
`read:project`. Turning it on also adds the three [prompts for security
alerts](#prompts-for-security-alerts) to your library, and its rows to **Settings →
Notifications** and **Settings → Launching**.

**Generic secrets**, in Settings → Security, and on by default, reads the secret types
GitHub's default list leaves out: passwords, generic API keys, and high-entropy strings. They
are read once a day, and on **Check now**, wherever secret scanning is on. A generic secret's
card is a leaked secret's like any other, but its provider can rarely say whether it still
works. Turned off, the generic secrets stop showing, never closed, and none is read. Turned on
again, the ones stored show again at once, and the next read of them comes within a day of the
last one, or on **Check now**; what it finds already open is summed up in one banner, as a first
read is.

## What it reads, and how often

**The repositories:** every clone in your [repository locations](launching-a-session.md#repository-locations)
whose `origin` is on GitHub (the clones Release and Deps list), plus every repository you
[pin](snooze-dismiss-pin.md#pinned-and-muted-repositories-and-orgs), less every one you mute, a
repository's own rule over its org's. A pinned org is never read whole: only its repositories
you clone or pin by name. A pinned repository you haven't cloned still shows its alerts, which
GitHub's side needs no clone for, and its row says **Not cloned**, with **Clone it**. A pin or a
mute reaches the tab at once, asking GitHub nothing; a repository you pin is read by the next
sweep.

**The reads:**

- **Dependabot:** one GraphQL query for every 50 repositories, about a point each: the open
  alerts, a hundred to a page, with each one's advisory, package, vulnerable range, first patched
  version, manifest, the version it requires, and whether the dependency is for runtime or
  development; whether the alerts are on there; and Dependabot's own pull request for each, or
  why it couldn't open one, which GitHub gives in the same answer, for nothing more. A repository
  with more than a hundred open has the rest read in one more query per page, shared by up to 50
  such repositories, up to a thousand alerts. If one query fails, the others' repositories are
  still read, and the failed ones are read again on the next sweep.
- **Code scanning and secret scanning:** one REST request each per repository where the list is
  on, conditional on GitHub's last answer, so while nothing changed GitHub answers only that
  nothing did (a 304), which costs nothing. A list of more than a hundred open alerts is read a
  page at a time, up to a thousand, a request a page, every time, since its first page alone
  can't say nothing changed.
- **Never a secret:** every secret scanning read asks GitHub to leave the secret's value out of
  its answer, and the app has no place to keep one. A leaked secret's card says what kind of
  secret it is and where; never the secret itself.

**How often:** a sweep every 30 minutes, which **Settings → Security → Check every** sets (every
10 minutes, 15, 30, an hour, or 2 hours; it has no off, since the Labs switch is one), as
Service status sets its own check, and **Check now** in the tab's header or in Settings →
Security whenever you like. After a pull request that relates
to an alert merges, its repository is read again 2 minutes later, then every 5 minutes for an
hour, and merges minutes apart share those reads. Dependabot's alerts, and whether they are on,
come with every sweep's query. A code scanning or secret scanning list GitHub says is off is
asked about again after a week, and one it refused or hid after a day. Any list GitHub refused
for want of a scope is asked again only on **Check now**, which asks about every list at once.
No REST read goes out while the REST budget is down to its last hundredth: the header then says
**REST reads wait for the budget**, and until when.

**One card at a time:** a card's **Refresh** (the ↻ beside **Show details** while the pointer is
on it, or **Refresh from GitHub** under its ⋯ → **Alert actions**) reads that card's alerts again
now, on its repositories alone, without waiting for the next sweep or checking every repository:
one Dependabot query for a Dependabot card, a code scanning read per repository for a code
scanning card, and the secret's lists for a leaked secret. A list that hasn't changed costs
nothing, and, as **Check now** does, it asks again a list GitHub said is off or refused. A card
whose alerts all closed leaves, and the toast says **No longer open on GitHub**.

The [API budget gauge](window.md#api-budget-gauge)'s panel says what the tab spent once it spent
something, such as **Security alerts: 2 GraphQL points and 3 REST requests since each budget
last refilled**. What each read costs, measured, is in
[Performance](../performance/security-tab.md#the-security-tabs-sweep).

## What can't be read

The tab never shows a repository as clean when it couldn't read it. Under the header, an amber
banner, as the inbox's are, says so in one line: one list in GitHub's words (*Code scanning can't
be read on acme-org/example-repo: Resource not accessible by integration*), or, for more, how
many repositories and what needs a scope (*Code scanning and secret scanning can't be read on 3
repositories · Secret scanning needs another scope*), whose **Show** lists each, with the
command that grants a scope. That repository's row shows the alerts it last listed, tagged
**Can't be read**. The banner's **×** hides it on this Mac; it comes back, whole, once what it
says changes, such as another repository that can't be read.

GitHub shows a repository's secret scanning alerts only to its admins (and to whoever its org
lets see them), so where you aren't one, the tab expects the refusal: a quiet grey banner says
*Secret scanning isn't read on 2 repositories · shown only to admins · Show*, never a warning,
its **Show** listing them, and each such row's drawer says the same. What is open there isn't
known, so it isn't counted as clean either. Its **×** hides it until the set of repositories
changes. While sample alerts stand in, either **×** hides its banner until the window reloads.
Whatever you hid, [Settings → Security](#settings--security) always lists what the last sweep
couldn't read, each hidden one marked **hidden on the tab**.

## The tab

The top row is the inbox's: **Check now** where the inbox has **Refresh**, when the sweep last
read (**Read 4m ago**), and **?**, How to read the Security tab. While a sweep runs, **Check
now** reads **Checking…**, a bar runs under the row, and where the inbox says how far its refresh
has got, the tab says how far the sweep has, as the Scripts tab's Deps page says how far a read
of your clones has: the lists being read and how many repositories are done of how many, with a
thin bar (*Reading code scanning and secret scanning · 41 of 120 repositories*), how long it has
run, counted every second, then the repository read the longest, or, once a read takes more than
10 seconds, which one is slow (*acme-org/api is slow*), and how many reads failed so far (*2
reads failed*, each named with GitHub's words in its tooltip). A timed sweep shows the same, and
a window opened mid-sweep picks it up where it stands. **?** opens a sample card with its parts
numbered, as the inbox's How to read a card numbers its own, the legend of each, and the key to
its colors and marks. The list is framed as an inbox list: its tabs, **Open**, **Snoozed** (a
clock), and **Dismissed**, each counting its cards (*3 of 8* while the filter narrows them), and,
at the right, the order: **Level**, **Recent**, **Repo**, or **Org**.

The tab's **badge** counts its open cards, the number the **Open** list shows, so a tab with
cards in it always says so: *4 open cards*. A snoozed or dismissed card isn't counted. An amber
dot on the badge marks the cards that still ask something of you, its tooltip *4 open cards · 1
needs you*: a card whose every repository is being handled stops asking, and a low-severity
alert or one on a development dependency never asks. The badge adds nothing to the menu bar
icon's number, which stays the inbox's, and no alert keeps you from [inbox nil](inbox-nil.md):
alerts matter, but many aren't for today.

An empty list says so as an inbox list's empty tab does: **Nothing open.**, with what the sweeps
can read and what you set aside (*1 snoozed, 10 dismissed on this Mac.*), or, while some
repository can't be read or its secret scanning is its admins' alone, **Nothing open that the
sweep could read.** The toolbar's filter works as the inbox's (⌘F, or **/**): when it matches
nothing anywhere the inbox's **No items match** says so with **Clear filter**, and a list with
no match points to the ones that hold some (*1 in Snoozed*). A click on a row's repository
filters by it, as on an inbox card.

## The cards

Alerts are grouped by what fixes them:

- **Dependabot, one card per package:** every advisory of one package (of one ecosystem: lodash
  in npm and a pip package of the same name are two cards) on every repository, one bump. Its
  title is the package and the version that clears every advisory of it (*lodash → 4.17.21*, *→
  at least 1.2.0 and 1.0.post1* where versions don't compare, or *no fixed version yet*); its
  line its ecosystem and what it holds (*npm · 6 advisories · 1 with no fix yet · 24 alerts*);
  a filter that keeps some of its rows bumps to what those need. A pull request or a fix covers
  a repository's row only once it clears every alert there; one that clears some is listed in
  its drawer while the row stays to do. Its 🛡 chip its one
  advisory's GHSA ID, or how many it holds (*6 advisories · critical*), which opens the worst
  advisory on GitHub. Each repository's row holds every manifest there, and **Show details**
  lists each advisory: its GHSA ID (which opens it on GitHub), its severity, its summary and the
  version that fixes it, and how many alerts it raised. Each alert in a row's drawer names its
  advisory. Snoozes, dismissals, and links from before a card was a package moved to its
  package's card: nothing you set aside comes back, what was showing still shows, and a
  notification from then still opens it.
- **Code scanning, one card per tool and rule:** the rule's name, its tool and ID (on its 🛡
  chip, which opens its alert on GitHub, with the rule's help), and, on a card of one
  repository, the file and line the alert is at (*internal/auth/session.go:88*).
- **Secret scanning, one card per alert, always first:** the secret's type, and where GitHub
  first found it (*config/app.yml:12*, *and more places* when it found it elsewhere too). A
  leaked secret counts as critical.

A card is an inbox card, built of the same parts:

- **The edge,** for whose move it is: the accent while a repository is yours to do, blue while
  an agent is on it, grey while it waits on GitHub or a review. A shield in the severity's color
  stands where an inbox card shows its author.
- **The title:** a click unfolds every repository's row, and a second folds them again; ⌘-click,
  or the ↗ beside it while you point at the card, opens it on GitHub. A click on the card's empty
  space shows its details too, every repository's drawer, as on an inbox card.
- **The line under it,** as an inbox card's: where it stands first, in the edge's color (**To
  do**, or on a card of many repositories *2 to do*), then what fixes it, said once, with, on a
  card of more than one repository, the other states counted, and how long ago its newest alert
  was raised: *2 to do · golang.org/x/net · fixed in 0.31.0 · 10 repositories: 3 fixing, 1 PR
  open, 2 Dependabot PRs · 2h*. Then its chips: the 🛡 chip a related pull request carries in
  your inbox (*GHSA-xxxx · high*, *CodeQL go/xss · medium*, *Leaked secret · critical*), which
  opens it on GitHub; **Development only** when every alert of it is on a dependency needed only
  to develop; and for a secret whether its provider says it still works (**Active**,
  **Inactive**, or **Validity unknown**) and where it went (**Leaked publicly**, **In other
  repositories**, **Push protection bypassed**), two at most, then *+2*.
- **The track,** the inbox card's, where the fixes stand in three steps: the fix (an agent on
  it), its pull request, and the merge GitHub closes the alert after. Each step means what the
  inbox's key says: a tick is fine, a cross failing checks, a pulsing dot running (an agent at
  work, or checks running), a clock waiting for your approval, a dashed ring waiting (a pull
  request whose checks haven't said, a merge GitHub hasn't closed the alert after), and a dotted
  ring nothing yet. Its pull request's step is the one your move opens, the others counted:
  point at a step for what it says, *Its pull request: #77 · checks running, and 1 more: #12 ·
  checks failing*.
- **Your move,** in an inbox card's short words, in the edge's color while it is yours, filled as
  you point at the card: **Resolve** (on GitHub) for a secret whose fix merged; the pull request
  once one is open, your fix's first, as soon as it is known, even while its session still works:
  **Open #215** opens it in the review sheet while your inbox holds it, and **Open #2** opens it
  on GitHub otherwise (Dependabot's pull requests come to your inbox only when they ask for your
  review); or **Open** (on GitHub). Its tooltip says where it opens. In **Snoozed** and
  **Dismissed**, **Unsnooze** or **Restore**, as an inbox card's.
- **The agent's move,** beside it, as an inbox card's **✦ Work on it** is: **✦ Fix…**, named for
  the prompt the fix starts with (**✦ Fix security alert**, or the prompt you made the kind's
  default in Prompts) as an inbox card's is named for its prompt, and its ▾,
  which both open the Fix dialog ([below](#fix)), its launch options (the prompt, the agent, the
  model, and the rest) as an inbox card's ▾ opens its own. It opens on the first repository to
  do, else on one the dialog lets you tick, unticked, such as one still waiting after a day or a
  clone that may already be fixed. It is off, and says why, while every repository has an agent
  or a pull request on it, or waits on GitHub. Once a
  fix's session starts, the same place shows it as an inbox card does, in the same colors:
  **Claude working · 4m** (click it, or press Enter on it, for the session's panel, with **Show in
  terminal**, **Show in Finder**, and the rest), **needs approval**, **Claude's done** once its
  turn is done (which shows its terminal), and **Findings** once it ended (which opens the panel,
  with what it last said).
- **Snooze, Dismiss, and more,** as on an inbox card: point at the card (or move the keyboard's
  focus into it) and its track gives way to the inbox's quiet controls: **Show details** (every
  repository's drawer), the **Snooze** split button (**3d** in one click, its ▾ for the other
  lengths and Snooze settings), **Dismiss**, and **⋯**: **Open on GitHub**, **Copy link**, and
  **Alert actions**, as an inbox card's ⋯ gathers its Inbox actions: **Pin or mute repository**
  (its repository's, or its org's; on a card of many, each repository's), **Snooze**, and
  **Dismiss**, or **Unsnooze** or **Restore** once set aside. In the Level and Recent orders they
  set the whole card aside, on every repository.

Low-severity alerts and those on development dependencies show like the rest and count on the
badge, but never mark it, join the menu bar, or raise a banner. In the Level order, low is the
last level, and a card only on development dependencies comes after the rest of its level.

## The rows

Under each card, one row per repository, on the card's own columns, so its moves and session line
up with the card's: its state (on a card of more than one repository; a card of one says it on
its line), the repository (a pin when you pinned it; under a repository's heading in the Repo
order it isn't named again, and under an owner's in the Org order, only by its name), **Not
cloned** with **Clone it** for a pinned repository you haven't cloned, **No alert** on a row the
clones alone raise ([below](#other-clones-that-require-it)) while its state says something else
(a fix running there, say), what is happening there in a few words, **Can't be read** and **Still
waiting after a day** when they apply, its severity when it isn't the card's, its newest alert's
age (*3h*), **Fix checks on #12** where it applies, and, on a card of more than one repository,
its session's tag, unless it is the session the card's pill shows already, and, on a row to do
(**To do** or **Dependabot couldn't**) alone, its own **✦ Fix…** (this repository first): a row
with something already happening about it, a bump or a pull request among them, invites no second
fix. A card of one repository, as every card of the Repo and Org orders is, has its own **Fix…**
and tag alone. A click anywhere on the row (but on a button in it, or after a drag across its
text) unfolds its drawer; from the keyboard, the chevron does, with **→** and **←** to unfold and
fold and **↑** and **↓** to move between rows.

The first thing that applies sets the row's state; the drawer lists every one that applies:

| State | What it means | What the row says |
|---|---|---|
| **Fixing** | An agent session a Fix… started is at work in its own worktree, or waits for your approval or answer (once it is idle or ended, the row reads its pull request, the session's tag beside it) | Its pull request with its checks and review once it opened one, *#215 · checks running · review required*, its session's tag beside it |
| **Agent on its PR** | A session you started runs on a related pull request in your inbox | *#12* |
| **Autopilot** | An [Autopilot](autopilot/README.md) routine is on a related pull request | *⚡ Fix Dependabot security failures*, what it does next, and *on #12* |
| **PR open** | Your fix's pull request is open | *#123 · checks passing · approved* |
| **Dependabot PR** | Dependabot's own pull request is open | *#27 · checks passing*, *failing*, or *running*, and *auto-merge pending* when an auto-merge bot approved it; its drawer says it comes to your inbox only when it asks for your review |
| **Bumped** | Another pull request in your inbox bumps the package to the fixed version or past it | *#45 to 0.31.0* |
| **Waiting for GitHub** | A related pull request merged, Dependabot's included, and GitHub hasn't closed the alert yet | *#2 merged*, never **To do** with **Fix…**; its drawer says GitHub closes it on its own (code scanning: at its next analysis), and after a day, **Still waiting after a day** (a row the clones alone raise: **Waiting for your clone**, until it fetches the merge) |
| **Resolve on GitHub** | A secret's fix merged: a secret never closes on a merge | *#123 merged*, with **Resolve on GitHub** in its drawer |
| **Fixed on GitHub** | GitHub closed the alert here, but your clone still requires a version it covers | *Your clone is behind* ([below](#other-clones-that-require-it)) |
| **Clone behind GitHub** | No alert here, and your clone, behind GitHub, may already be fixed | *GitHub shows no alert, so it may already be fixed* ([below](#other-clones-that-require-it)) |
| **Dependabot couldn't** | Dependabot said why it couldn't open a pull request | Its own words, such as why the update isn't possible within the module's constraints |
| **Snoozed**, **Dismissed** | You set it aside on this Mac | *On this Mac, until* when, or that GitHub still has it open |
| **To do** | Nothing above | Where the alert is, *go.mod requires 0.30.0* (an exact version without GitHub's =, a range as GitHub writes it) or a file and line; nothing for a leaked secret, whose card's line says where; and for a row the clones alone raise, why GitHub shows no alert there, as **No alert yet, but the clone requires 0.30.0** |

**The drawer** is the Worktrees view's: on top, a band says the row's state in its words, amber
while it asks something of you; then, side by side, what else is happening there (a link to each
pull request, once: **Review** in the review sheet while your inbox holds it, else **Open on
GitHub**, never the one the card's own move opens), its **Alerts**, and **About** it (its clone's
**Path**, with **Copy**, as the Worktrees view shows a path, **Not cloned** and where **Clone
it** makes the clone: your clone root, `~/projects` to start with, with `gh repo clone`, on your
click alone, as a sweep never clones; that its secret scanning is shown to admins alone; that
GitHub counts more open than it listed); what GitHub didn't list on the last read; and its
actions in words: the state's pull request (**Review #12**, or **Open #12 on GitHub**) unless
something above links it already, **Resolve on GitHub** for a secret whose fix merged, and
**Clone it**. Each alert gives its number, severity, where it is, when GitHub raised it, what the
tool said, and for a secret its validity, where it leaked, and its steps (revoke it at its
provider, remove it from the code without rewriting history, resolve the alert on GitHub), with
the inbox's **Snooze** split button and **Dismiss**, or **Unsnooze** or **Restore**, for that
alert alone, and **↗** to open it on GitHub.

## Other clones that require it

An advisory lands on the repositories GitHub raises it on. A Go package's card also checks your
other clones for each of its advisories, from their own git alone, asking GitHub only for each
advisory's full list of affected versions, once (and again on **Check now**): a clone whose
`go.mod`, at origin's default branch as the clone last fetched it, requires the module at a
version an advisory covers gets a row of its own though GitHub shows no alert there, one row
for every advisory it is below, on the card of the module it requires, and **Fix…** bumps it to
the furthest fix it needs. A repository with an alert of the package keeps its alerts' row,
whose drawer says what the clone raises beside them (never counted as an alert), and whose bump
reaches that too. Whether a row of its own asks anything turns on whether the clone is at the
commit GitHub has for the default branch:

| The clone requires a covered version, and… | The row says | Asks |
|---|---|---|
| Alerts are on, no alert, and the clone matches GitHub | **No alert yet, but the clone requires 0.30.0** | To do, ticked for Fix… |
| Alerts are on, no alert, and the clone is behind GitHub | **Clone behind GitHub** · **GitHub shows no alert, so it may already be fixed** | No; no Fix… of its own, and the Fix dialog offers it unticked |
| Dependabot alerts are off there | **Dependabot alerts are off here, but the clone requires 0.30.0**, and **· clone behind GitHub** when it is | To do, ticked |
| GitHub didn't say whether they are on | **Dependabot alerts may be off here, but the clone requires 0.30.0**, and **· clone behind GitHub** when it is | To do, ticked |
| GitHub closed the alert, and the clone is behind | **Fixed on GitHub** · **Your clone is behind** | No: fetch the clone, and the row clears |
| GitHub closed the alert, and the clone matches GitHub | No row: GitHub's decision, a dismissal say, stands | |

Such a row's drawer says why GitHub shows no alert, lists each `go.mod` that requires the
package (its version, the range that covers it, and the version that fixes it), says it was
read from `origin/main` in your clone, asking GitHub nothing, and opens the advisory. Under the
rows, the card says how many clones without an alert it checked, and which it left out:
repositories with no clone, archived ones, and those whose clone or Dependabot alerts couldn't
be read whole, which are never taken for clean. A fix of such a row says plainly that GitHub
shows no alert there and links the advisory; once its pull request merged, the row reads
*#41 merged* and **It clears once your clone has fetched it**.

## Fix…

**✦ Fix…** (or a prompt from its ▾, or a row's own **Fix…**) opens one dialog, **Fix the alert**,
in two parts.

**The repositories**, a row each with its box, its state, what is happening there, and its
version (*go.mod requires 0.30.0*), and a count, as *3 of 5 ticked · 2 repositories already
being handled*. Ticked to start: the rows to do and those Dependabot couldn't fix, and the
repository whose own **Fix…** opened the dialog (from the card's **✦ Fix…**, its first to do,
else the first that can be fixed again; from its ▾, with the prompt chosen). Never ticked, each saying why: a row an agent or a routine is on now, one with
Dependabot's pull request open, one whose merge GitHub is still closing the alert after, a
secret to resolve on GitHub, and a clone behind an alert GitHub closed. Unticked, but yours to tick, each saying why: a row you snoozed or dismissed, one whose
fix's pull request is open, one another pull request bumps, one still waiting a day after its
merge, and one whose clone is behind GitHub and may already be fixed. A repository that can't
launch (archived, or where you can only read) says so. One **Not cloned** is ticked like any
other and *clones into ~/projects first*. Untick down to the ones you want now; the rest stay to
do. With a prompt for many alerts, as **Fix repo alerts**, offered first, each repository's
session takes every alert of its row, in every manifest, as one checklist, so one session clears
the whole bump there; a row already under way or set aside then waits, until you choose a prompt
for one alert. With one of those, each launch names one alert, which its prompt is filled in
from: on a package's card of several advisories, the alert whose advisory's fix is the highest
version, so the bump the prompt asks for clears every advisory of it a version fixes there.

**The launch options**, the Upgrade dialog's from [Deps](deps.md): the prompt, from your
[prompts for security alerts](#prompts-for-security-alerts) that cover the card's kind, those for
many alerts first, then its kind's default; and the agent, model, effort, plan mode, and Codex's Fast mode, which apply
to every ticked repository on top of its own [launch defaults](launch-defaults.md), as the
launch menu's choices do. **The profile is never chosen here:** each repository launches on its
own, its org's profile above all, so a work account's repositories never launch on another's,
and the dialog sums them up, as *2 on your default profile, 1 on acme-org's work profile*. When
the ticked repositories launch different agents (*2 in Claude, 1 in Codex*), no agent shows
chosen, and the model and effort stay off until you choose one, which then applies to them all.
Each repository runs in a new worktree of its own, `sec-<what fixes it>-<date>` (such as
`sec-net-20261128`), off its freshly fetched default branch, or its
[base branch](launch-defaults.md#a-repositorys-base-branch) when its launch defaults set one, and
opens its own pull request against that branch; your clones aren't touched. Whether a clone is
current, and the blast radius, still go by GitHub's default branch, where the alerts are. **Preview** shows exactly what the first ticked repository with a
clone would run. Settings for security fixes alone (a model, an effort, plan mode) go on the
prompt's own [launch settings](prompts.md#launch-settings).

**Open 3 in Claude** (or **Open 3**, across agents) launches the ticked repositories one after
another, each through its own clone's lock once the one before it is done: one not cloned is
cloned first, then each gets its own worktree, terminal tab, and session, and nothing is shared
between them, so no session reaches into another repository's folder. Each row says how its
launch went: **Waiting its turn…**, **Cloning acme-org/example-repo…**, **Starting…**, **Started
in** its worktree, a refusal in words (a clone busy with a release says so, and the others still
start), or **Held: a session is already running where it would start**, with **Start beside
it…**. Every fix is recorded as its session
starts, so its row follows it from then on, whatever the dialog does. When every one started
with nothing to say, the dialog closes; otherwise **Done** closes it, and the rows that didn't
start can be ticked and opened again.

Closing it while launches run (**Cancel**, Escape) stops them after the one under way, as the
dialog says; the rest stay to do, and a toast sums up what happened (*Fix stopped when its
dialog closed: 1 started, 2 not started.*).

From then on, the row follows the fix: **Fixing** while its session is at work or waits for you,
with its pull request beside it once it opened one (and the card's next move opens it); **PR open** once the session is idle or
ended (with the pull request's checks and review, the session's tag still beside it);
**Waiting for GitHub** from the merge; and gone once GitHub closes the alert. When a session stops with no
pull request known, the app reads that repository once at once (about a point) to find the one it
just opened. A session that ended without a pull request, or a pull request closed unmerged,
leaves the row to do again. The pull request comes back through your inbox's
**Yours**, where you review and merge it as any other, and where it carries its chip.

**Fix checks on #12** shows on a row whose Dependabot pull request's checks fail, while your
inbox holds it: it is the inbox's own **Fix checks** on that pull request, the item's launch
with its situation's prompt, never a repository's.

## A leaked secret

A leaked secret is fixed one repository at a time, never in a batch. Its card's **Fix…** opens
**Fix the leaked secret** on its one repository, with the **Remove leaked secret** prompt to
start, and asks first:

- **It says plainly** that *The agent reads the file that holds the secret, so Anthropic will
  see it. Revoke it first.* (OpenAI for Codex).
- **It waits for you:** while the provider says the secret still works (**Active**), or can't
  say (**Validity unknown**, as for most generic secrets), the button stays off until you tick
  *I revoked this GitHub Personal Access Token at GitHub* (*at its provider* when the app can't
  tell who issued it). Once the provider says it no longer works (**Inactive**), the box starts
  ticked, saying why.
- **The prompt** has the agent move the value out of the code, to an environment variable or the
  repository's own way of keeping secrets, never print it, put it anywhere new, or rewrite
  history, find its copies without typing it, and open a pull request that names what to rotate.
  The app never has the value to give it.

## When an alert clears

- **Dependabot:** GitHub closes the alert about a minute after the fix reaches the default
  branch, and the reads after the merge pick that up within minutes.
- **Code scanning:** at the next analysis of the default branch, which a merge's push usually
  starts; the row waits *at its next analysis*.
- **Secret scanning:** never on a merge. It closes only when someone resolves it on GitHub
  (revoked, a false positive, used in tests, or won't fix), so a secret's row ends on **Resolve
  on GitHub**, and leaves once GitHub says it is resolved.
- **A clone's own row** (one GitHub raised no alert on) clears once your clone has fetched the
  fix and no longer requires a covered version.

A row still waiting a day after its merge says **Still waiting after a day**. With **Fixes that
closed an alert** on, a banner tells you when an alert you launched a fix for closes.

An alert someone dismissed or closed on GitHub leaves the tab on the next sweep, or at once with
**Check now** or the card's **Refresh**, on a repository with hundreds of alerts too: the tab
reads every page of them, up to a thousand of a kind. It closes an alert only once it has read
the whole list, so one it couldn't read in full keeps its alerts until a read that can.

## Sorting

The toggle at the right of the header orders every list, Snoozed and Dismissed included, and
keeps your choice across launches (on this Mac: a [backup](backing-up.md) doesn't hold it).
Leaked secrets stay first in every order.

- **Level** (to start with): critical, high, medium, then low; within a level, the cards with
  more repositories to do first, then the newest, and the cards only on development
  dependencies after the rest.
- **Recent:** strictly the newest alert first, by when GitHub raised it.
- **Repo:** one card per repository instead of per package or rule, under a quiet heading for
  each repository (*acme-org/example-repo · pinned · 2 cards*), A to Z, by level within each,
  a package's naming that repository's advisories and bump alone.
  **Fix…** on one still opens the whole package's dialog, that repository first, and its menu
  sets aside that repository's alerts alone. Each heading also sets the whole repository aside
  ([below](#snooze-and-dismiss)).
- **Org:** as Repo, under a heading per owner, A to Z, its pinned repositories first.

## Filtering

Press **⌘F** (**Filter alerts**) to narrow the list shown, as the inbox's [filter](filtering.md)
does: it never reorders it, the tab counts its matches as **3 of 8**, the list ends by saying
how many cards it hides, with **Clear filter**, and the badge stays the same. Clicking a row's
repository filters by it too. Words match titles, packages, rules, GHSA and CVE IDs, repositories, and files. The keys:

| Key | Keeps |
|---|---|
| `kind:` | `dependabot`, `code-scanning`, or `secret-scanning` cards |
| `package:` | The package, the rule's ID, or the secret's type |
| `is:secret` | Leaked secrets |
| `repo:` | The rows of that repository, and the cards that have one |
| `state:` | The fixes in a state (`todo`, `fixing`, `dependabot-open`, `waiting`, …) |
| `scope:` | The fixes on `runtime` or `development` dependencies |
| `is:dev`, `is:todo` | The fixes only on development dependencies; those that ask something of you |
| `severity:` | The alerts of that severity: `critical`, `high`, `medium`, or `low` |

A key keeps a card while anything of it matches, and its line then counts only that: by fix, a
row of a repository keeps only its fixes that match (lodash's bump in `tools/package.json`
under `is:dev`, not the one in `web/package.json`), each with only its alerts of a severity
asked for. Every key, and every GHSA or CVE ID, keeps the same alerts by repository and by fix.
Other words differ: by fix they also match an advisory's summary, an alert's message, and a code
scanning file, while by repository they match only names and IDs.

## Snooze and dismiss

A card snoozes and dismisses as an inbox card does: the **Snooze** split button and **Dismiss**
that show while you point at it, or its **⋯** menu, with the inbox's lengths (1 day to 30 days,
your default marked) and **Snooze settings…**; each alert in a drawer has the same, for that
alert alone. Either goes to **Snoozed** (*Back Wed, 9:00 AM*) or **Dismissed**, where the card's
own button, **Unsnooze** or **Restore**, brings it back; the inbox's toast confirms each
(*Snoozed until Wed, 9:00 AM*, *Dismissed*), with **Undo**. A card set aside takes the alerts it holds then: a new alert of it on another
repository brings the card back with it, the alerts you set aside staying where they are. A
snooze ends at the same time of day, on its own. All of this stays on your Mac: GitHub never
hears, and a dismissal leaves the alert open there, so only GitHub closing it takes it out of
the tab.

**A whole repository.** For a repository you work in whose alerts aren't yours to fix, set the
whole repository aside: in the **Repo** order, its heading's **Snooze** and **Dismiss** (*Dismiss
every alert on acme-org/example-repo*), or, in any order, **Snooze all** and **Dismiss all on
acme-org/example-repo** in the footer of one of its rows' drawers. Every alert on it goes to
**Snoozed** or **Dismissed**, on every card, and so does every alert GitHub raises there later,
with no banner for them; the toast says how many (*Dismissed · 52 alerts on
acme-org/example-repo*), with **Undo**, and a card of it alone there says *Dismissed with
acme-org/example-repo*. Other repositories' rows on the same cards stay where they are, and an
alert or a card you set aside on its own keeps its own snooze or dismissal. To bring it back, use
**Restore** (or **Unsnooze**) on its heading in the Repo order, in a row's drawer, or on one of
its cards. Like the rest, it stays on this Mac, and GitHub never hears.

## The chip on pull requests

A pull request in your inbox that relates to an open alert, or one fixed in the last day,
carries a 🛡 chip in the risk chip's family: **GHSA-xxxx-xxxx-xxxx · high** for an advisory,
**CodeQL go/clear-text-logging** for a rule, **Leaked secret** for a secret, and **· fixed**
once its alerts closed. Hover it for each alert's summary; click it to open its card in the
Security tab (its alert on GitHub, once fixed). A compact card shows the shield alone, beside the
risk's, and the [review sheet](reviewing-a-pull-request.md) shows the chip in its header. A pull
request relates when, exactly, and for no request:

1. **It came from a Fix…:** its head branch is the branch a fix's launch made in that
   repository (never one from a fork, whatever its branch's name).
2. **It is Dependabot's own:** the alert names it as its update.
3. **It bumps the package:** its title says it moves the advisory's package to the first
   patched version or past it, in a repository with that advisory open, and, when the title
   names a folder (*in /web*, or *in /* for the root), on a manifest in it: for Maven, NuGet,
   pip, Rust, and GitHub Actions, whose manifests sit below that folder, in one under it too.

## Banners and the menu bar

**Settings → Notifications → Security alerts** holds four banner switches: **New leaked
secrets** and **New critical alerts**, on to start with, and **New high alerts** and **Fixes
that closed an alert**, off: everything else waits in the tab and the menu bar. A leaked secret
is told as a secret alone, never as a critical alert too. A *new* medium or low alert, or one on
a development dependency, never shows a banner, and a fix that closes a low alert, or one on a
development dependency, tells nothing either, and neither does a new alert on a repository you
set aside whole. Each card that new alerts joined is told once.
What a first read finds already open, as when you turn the tab on, pin a repository, or Generic
secrets come on, is summed up in one banner of each kind (*3 critical alerts already open*),
and more than three banners at once in one, as the inbox does. Clicking one opens its card in
the Security tab, or the tab itself for one that sums up many. Each is kept in the
[Notifications page](notifications-page.md)'s history, under **Security**.

**The menu bar** gets a **Security** group of its own while a card asks something of you: the
cards that ask, those the badge's dot marks, worst first, five at most and **N more…**, such as
**Critical · golang.org/x/net · 3 repositories** or **Leaked secret · GitHub Personal Access
Token · example-repo**. Click one to open its card in the tab. It adds nothing to the icon's number.

## Settings → Security

The tab's own section of Settings, shown while the Labs switch is on, marked **Beta**:

- **Check every**, how often the sweep reads (above), what a sweep costs, and that a change
  applies at once, and **Generic secrets** (above).
- **Last sweep**, with **Check now**: what the sweeps learned and when the last one read, and,
  while one runs, how far it has got as the tab's header says it, with each repository being
  read now and how long it has taken, marked **slow** past 10 seconds, and each read that failed,
  with GitHub's words; then what held or stopped it.
- **What it couldn't read**, always: each repository's list the last sweep couldn't read and
  why, each kind GitHub refused for want of a scope with the command that grants one, and where
  secret scanning is shown only to admins, including what you hid on the tab with a notice's
  **×**, marked **hidden on the tab**. This is where a hidden notice stays in view. Until a list
  is read again, the tab shows the alerts it last listed there.
- **Banners and prompts**: **Open Notifications** and **Open Launching** turn to the Security
  banners and the default prompt for each kind of alert, which stay with every other banner and
  default.

Settings → Refreshing has no row for the sweep, as it has none for the status check, which
Settings → Service status sets.

## Prompts for security alerts

A fix fills in a prompt for security alerts, the **Security alerts** kind on the
[Prompts](prompts.md) tab, which names the kinds of alert it covers. Three starters come with
it, added once you turn the tab on: **Fix security alert** for Dependabot, **Fix code scanning**,
and **Remove leaked secret**. **Settings → Launching** has a default for each kind (**Prompt
for Dependabot alerts**, **Prompt for code scanning alerts**, **Prompt for leaked secrets**),
which the Fix dialog starts on. Their variables, such as `{{.Advisory}}`, `{{.PatchedVersion}}`,
`{{.Rule}}`, and `{{.SecretType}}`, are in [Prompts](prompts.md), and the editor previews one
filled in from an open alert, or a sample one when none is open.

## What it never does

- **No write to an alert.** It never dismisses, reopens, or resolves an alert on GitHub, which
  would need the `security_events` scope: **Snooze** and **Dismiss** are this Mac's, and **Open on
  GitHub** is one click away.
- **No merge.** A fix's pull request is merged by you, in the review sheet or on GitHub, or by
  the routines you already run on your inbox.
- **No secret held.** The app never reads, stores, logs, or shows a secret's value, nor puts it
  in a prompt; the agent a fix starts does read the file that holds it, which is why the dialog
  asks you to revoke it first.
- **No batch for a leaked secret,** and no fix of one its provider says may still work until you
  tick that you revoked it.
- **No new scope, and no new host:** every read is a read of `api.github.com`, with the scopes
  your token has.
- **No clone, and no git that changes one, on its own.** A sweep reads your clones' remotes and
  their `go.mod` files at origin's default branch; only your **Clone it** or **Fix…** clones,
  and a fix's worktree is made as every launch makes one.
- **No scanner run on your Mac,** no read of a whole org, and none of a repository you neither
  clone nor pin.

Its settings (the switch, how often it sweeps, and Generic secrets) are in a
[backup](backing-up.md); the order you chose and the warnings you hid aren't, and a
[reset](starting-over.md) clears them, with its alerts, fixes, and triage.

In a build from source, `magex inspect:security samples=on` stands sample alerts of every kind and
state in for yours, so the tab can be seen whole with nothing open
([The inspector](../development/inspector.md)).
