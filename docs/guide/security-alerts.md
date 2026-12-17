# Security alerts

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/secalerts`](../architecture/secalerts/README.md), [The blast radius](../architecture/secalerts/blast-radius.md), [What can't be read, and hiding it](../architecture/secalerts/warnings.md), [The Security tab (frontend)](../architecture/frontend/security-tab.md), [Its posture strip](../architecture/frontend/security-posture-strip.md), [`internal/launcher`](../architecture/launcher.md) · See also: [Security alerts by repository](security-by-repository.md), [Security alerts by fix](security-by-fix.md), [Prompts](prompts.md), [Performance](../performance/security-tab.md#the-security-tabs-sweep)

The **Security** tab, marked **Beta**, reads every open Dependabot, code scanning, and secret
scanning alert on the repositories you clone and pin, and turns them into the fixes that clear
them: one bump of a package in a manifest clears all six of its advisories there. It shows them
[by repository](security-by-repository.md), each repository's fixes under it, or [by
fix](security-by-fix.md), a package's six advisories across ten repositories one card, one bump,
not sixty. It shows what is already happening about each (Dependabot's pull request, an agent
session, your fix's pull request, a merge waiting for GitHub), and launches Claude Code or Codex:
one session for a repository's fixes, or one for each repository you tick, each in a fresh
worktree of its own, each opening its own pull request. An alert leaves the tab on its own once
GitHub closes it. The tab only reads: it never writes to an alert on GitHub, never merges, and
never holds a secret.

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
`read:project`. Turning it on also adds the four [prompts for security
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

**One card at a time:** a card by fix's **Refresh** (the ↻ beside **Show details** while the pointer is
on it, or **Refresh from GitHub** under its ⋯ → **Alert actions**) reads that card's alerts again
now, on its repositories alone, without waiting for the next sweep or checking every repository:
one Dependabot query for a Dependabot card, a code scanning read per repository for a code
scanning card, and the secret's lists for a leaked secret. A list that hasn't changed costs
nothing, and, as **Check now** does, it asks again a list GitHub said is off or refused. A card
whose alerts all closed leaves, and the toast says **No longer open on GitHub**. A repository's
card has the same **Refresh** (the ↻ while the pointer is on it, or under its ⋯ → **Alert
actions**), which reads every kind of alert on that repository alone; once none is left open
there, the card leaves and the toast says **No alerts left open on GitHub** ([by
repository](security-by-repository.md#a-repositorys-card)).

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
a window opened mid-sweep picks it up where it stands. **?** opens a few lines on the views,
fixes, the strip, the Fix dialog, following a fix, and select mode, then a sample card by fix
with its parts numbered, as the inbox's How to read a card numbers its own, the legend of each,
and the key to its colors and marks.

Under the header, [the strip](#where-you-stand) says where the open alerts stand. The list under it
is framed as an inbox list: at its left the view, **Repositories** or **Fixes**
([below](#repositories-and-fixes)); its tabs, **Open**, **Snoozed** (a clock), and **Dismissed**,
each counting its cards in the view shown (*3 of 8* while the filter narrows them), its tooltip
naming what it counts (*1 repository · 6 alerts*, or *3 cards by fix*); and, at the right,
**Select** while it shows Open by repository ([select mode](security-by-repository.md#select-mode)),
then the order: **Level**, **Recent**, **A–Z** (**Repo** by fix), or **Org** ([Sorting](#sorting)).

The tab's **badge** counts the repositories with open alerts, not the alerts: the cards the **Open**
list shows by repository, so a tab with cards in it always says so: *4 repositories with open
alerts*. A snoozed or dismissed card isn't counted. An amber dot on the badge marks the cards that
still ask something of you, its tooltip *4 repositories with open alerts · 1 needs you*: a card
stops asking once everything on it is being handled, and a low-severity alert or one on a
development dependency never asks. The badge adds nothing to the menu bar icon's number, which stays
the inbox's, and no alert keeps you from [inbox nil](inbox-nil.md): alerts matter, but many aren't
for today.

An empty list says so as an inbox list's empty tab does: **Nothing open.**, with what the sweeps
can read and what you set aside (*1 snoozed, 10 dismissed on this Mac.*), or, while some
repository can't be read or its secret scanning is its admins' alone, **Nothing open that the
sweep could read.** The toolbar's filter works as the inbox's (⌘F, or **/**): when it matches
nothing anywhere the inbox's **No items match** says so with **Clear filter**, and a list with
no match points to the ones that hold some (*1 in Snoozed*). By fix, a click on a row's
repository filters by it, as on an inbox card.

## Repositories and Fixes

The switch at the list's left shows the alerts one of two ways, and keeps your choice across
launches, on this Mac (a narrow window shows its icons alone):

- **Repositories**, to start with: a card per repository, the fixes that clear its alerts under
  it, worst first, so you can clean a repository up in one session ([Security alerts by
  repository](security-by-repository.md)).
- **Fixes**: a card per fix across repositories, a package's bump, a code scanning rule, or a
  leaked secret, with a row for each repository it is needed on ([Security alerts by
  fix](security-by-fix.md)).

Snoozed and Dismissed work in both, and the filter keeps the same alerts in both. A card asked
for from elsewhere (the menu bar, a banner, a pull request's chip, which each name a card by
fix) shows in its own view for that visit alone, never changing the one you chose; **Also in**
on a repository's fix switches to Fixes as your choice.

## What a fix is

Both views count fixes, the changes that clear alerts, not alerts alone:

- **A Dependabot bump:** one package in one manifest, to the highest version its advisories'
  fixes name: lodash in `web/package.json` → 4.17.21 clears its six advisories there, and lodash
  in `tools/package.json` is another fix. Where the versions don't compare, it bumps to *at least*
  each; where no advisory names a patched version, it says *No fix released yet*, and no session
  of many fixes takes it.
- **A code scanning rule:** one rule of one tool on one repository, wherever it points (*14
  places in 6 files*).
- **A leaked secret:** alone, always: revoked first, then fixed in a session of its own.
- **Raised by the clones:** a row your clones raise with no alert on GitHub
  ([below](#other-clones-that-require-it)) is a fix of its own, labelled so, counted as a fix but
  never as an alert.

A package bumped on four repositories is four fixes, and one card by fix.

## Where you stand

While something is open, a strip over the list says where your open alerts stand, the same in
either view. Its tiles and switches filter the list by writing the toolbar's filter, as typing
does, and show pressed while the filter has them ([Filtering](filtering.md#the-security-tabs-tiles-and-switches)):

- **Open alerts by severity:** a tile each for **Critical**, **High**, **Medium**, and **Low**,
  with its open alerts and how many fixes hold one (*in 3 fixes*). A leaked secret counts as
  critical, as the critical tile's * says, since GitHub gives a secret no severity. Pressing
  **Critical**, then **High**, writes `severity:critical,high`, pressing one again takes it out,
  and typing it presses them. A tile counts under every part of the filter but `severity:`, so it
  never reads 0 just for being off.
- **Runtime only** writes `-is:dev`, leaving out what only development dependencies hold (code
  scanning and secrets stay). The kind chips, **Dependabot**, **Code scanning**, and **Secrets**,
  each with its alerts, write `kind:`.
- **Where you stand:** *202 alerts · 53 fixes clear them*; what is being handled (*Being handled:
  7 fixing in a session · 1 pull request open*, their alerts still counted, since handled isn't
  closed); the oldest critical alert's age, its fix, and its repository (*Oldest critical: 58d
  (handlebars in example-web)*); and *In 7 repositories · 35 cards by fix*.
- **Last 30 days:** two running totals, opened and closed, with a day and the totals to then
  under the pointer. It reads every repository the sweep reads, whatever the filter shows, as
  its tooltip says. An alert counts as opened on the day GitHub raised it, and as closed on the
  day the app saw it close, and the line says *closed*, never *fixed*: the app reads only open
  alerts, so one fixed and one dismissed on GitHub look the same.

## Other clones that require it

An advisory lands on the repositories GitHub raises it on. A Go package's card by fix ([its
rows](security-by-fix.md#the-rows)) also checks your other clones for each of its advisories,
from their own git alone, asking GitHub only for each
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
*#41 merged* and **It clears once your clone has fetched it**. By repository, each such row is a
fix of its own on its repository's card, *raised by the clones*.

## Fix…

Each **✦ Fix…** opens a dialog of its own, and every fix launches as a repository's launch
does: Claude Code or Codex in a new worktree off the repository's freshly fetched default branch
(or its [base branch](launch-defaults.md#a-repositorys-base-branch)), opening its own pull
request, your clones untouched, a repository not cloned cloned first.

- **By repository,** a card's **✦ Fix 23 in one session…** opens **Fix acme-org/example-api**:
  the fixes you tick there in one session, one worktree, and one pull request, or, when there
  are many, in passes of 10, the card following the session's checklist ([Fixing a
  repository](security-by-repository.md#fixing-a-repository)). In select mode, **✦ Fix, one
  session each…** does the same for each repository ticked.
- **By fix,** a card's **✦ Fix…** opens **Fix the alert**: one session for each repository you
  tick, each taking its whole bump there with a prompt for many alerts ([Fix the
  alert](security-by-fix.md#fix-the-alert)).
- **A leaked secret** is fixed alone ([below](#a-leaked-secret)).

Every fix is recorded as its session starts, so the card follows it from then on, whatever the
dialog does. The pull request comes back through your inbox's **Yours**, where you review and
merge it as any other, and where it carries its chip.

## A leaked secret

A leaked secret is fixed one repository at a time, never with other fixes. Its card's **Fix…**
(by repository, its line's **Fix alone…**) opens **Fix the leaked secret** on its one
repository, with the **Remove leaked secret** prompt to start, and asks first:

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

The toggle at the right of the header orders every list, Snoozed and Dismissed included, in
either view, and keeps your choice across launches (on this Mac: a [backup](backing-up.md)
doesn't hold it). By fix, leaked secrets stay first in every order; by repository, a leaked
secret stays on its repository's card, which it makes critical.

- **Level** (to start with): critical, high, medium, then low. By fix, within a level, the cards
  with more repositories to do first, then the newest, and the cards only on development
  dependencies after the rest; by repository, the worst first, then those with more alerts,
  more fixes to do, and the newest alert.
- **Recent:** strictly the newest alert first, by when GitHub raised it.
- **A–Z** by repository: the repositories' cards by name, A to Z.
- **Repo** by fix: one card per repository instead of per package or rule, under a quiet
  heading for each repository (*acme-org/example-repo · pinned · 2 cards*), A to Z, by level
  within each, a package's naming that repository's advisories and bump alone.
  **Fix…** on one still opens the whole package's dialog, that repository first, and its menu
  sets aside that repository's alerts alone. Each heading also sets the whole repository aside
  ([below](#snooze-and-dismiss)).
- **Org:** under a heading per owner, A to Z, its pinned repositories first: the repositories'
  own cards, or, by fix, a card per repository as in Repo.

## Filtering

Press **⌘F** (**Filter alerts**) to narrow the list shown, as the inbox's [filter](filtering.md)
does: it never reorders it, the tab counts its matches as **3 of 8**, the list ends by saying
how many cards it hides, with **Clear filter**, and the badge stays the same. By fix, clicking a
row's repository filters by it too. By fix, words match titles, packages, rules, GHSA and CVE
IDs, repositories, and files; by repository, names and IDs alone (below). The keys:

| Key | Keeps |
|---|---|
| `kind:` | `dependabot`, `code-scanning`, or `secret-scanning` fixes and cards |
| `package:` | The package, the rule's ID, or the secret's type |
| `is:secret` | Leaked secrets |
| `repo:` | That repository's card, or its rows on the cards by fix |
| `state:` | The fixes in a state (`todo`, `fixing`, `dependabot-open`, `waiting`, …) |
| `scope:` | The fixes on `runtime` or `development` dependencies |
| `is:dev`, `is:todo` | The fixes only on development dependencies; those that ask something of you |
| `severity:` | The alerts of that severity: `critical`, `high`, `medium`, or `low` |

A key keeps a card while anything of it matches, and its line then counts only that: by fix, a
row of a repository keeps only its fixes that match (lodash's bump in `tools/package.json`
under `is:dev`, not the one in `web/package.json`), each with only its alerts of a severity
asked for; by repository, a card keeps its fixes that match, each with only its alerts the
filter keeps (*4 more not in view*). `severity:` matches each alert's own severity, never a card's worst: a card
of a critical and a low alert shows under `severity:low` with its low one alone. So every key,
and every GHSA or CVE ID, keeps the same alerts by repository and by fix, and the counts agree:
the strip's tiles, the cards by repository, and the cards by fix add up the same. Other words
differ: by fix they also match an advisory's summary, an alert's message, and a code scanning
file, while by repository they match only names and IDs. The strip's tiles and switches write
these same keys into the field ([Where you stand](#where-you-stand)).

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
whole repository aside: by repository, its card's **Snooze** and **Dismiss**, while you point at
it; by fix, in the **Repo** order, its heading's **Snooze** and **Dismiss** (*Dismiss
every alert on acme-org/example-repo*), or, in any order, **Snooze all** and **Dismiss all on
acme-org/example-repo** in the footer of one of its rows' drawers. Every alert on it goes to
**Snoozed** or **Dismissed**, on every card, and so does every alert GitHub raises there later,
with no banner for them; the toast says how many (*Dismissed · 52 alerts on
acme-org/example-repo*), with **Undo**, and a card of it alone there says *Dismissed with
acme-org/example-repo*. Other repositories' rows on the same cards stay where they are, and an
alert or a card you set aside on its own keeps its own snooze or dismissal. To bring it back, use
**Restore** (or **Unsnooze**) on its repository's card, on its heading in the Repo order, in a
row's drawer, or on one of its cards. Like the rest, it stays on this Mac, and GitHub never
hears. Select mode sets aside the fixes you tick, by repository ([select
mode](security-by-repository.md#select-mode)).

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
cards by fix that ask, worst first, five at most and **N more…**, such as
**Critical · golang.org/x/net · 3 repositories** or **Leaked secret · GitHub Personal Access
Token · example-repo**. Click one to open its card in the tab, by fix for that visit. It adds
nothing to the icon's number.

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
[Prompts](prompts.md) tab, which names the kinds of alert it covers. Four starters come with
it, added once you turn the tab on: **Fix security alert** for Dependabot, **Fix code scanning**,
and **Remove leaked secret**, each for one alert, and **Fix repo alerts** for many fixes of one
repository in one session (Dependabot and code scanning, never a leaked secret), whose
checklist, `{{.FixUnits}}`, has a line per fix, which the session ticks as it goes. A Fix… by
repository offers only prompts for many fixes, and a Fix… by fix offers them first. **Settings →
Launching** has a default for each kind (**Prompt for Dependabot alerts**, **Prompt for code
scanning alerts**, **Prompt for leaked secrets**), which a fix of one alert starts on; **Fix
repo alerts** isn't made one. Their variables, such as `{{.Advisory}}`, `{{.PatchedVersion}}`,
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
- **No leaked secret fixed with others,** and no fix of one its provider says may still work
  until you tick that you revoked it.
- **No new scope, and no new host:** every read is a read of `api.github.com`, with the scopes
  your token has.
- **No clone, and no git that changes one, on its own.** A sweep reads your clones' remotes and
  their `go.mod` files at origin's default branch; only your **Clone it** or **Fix…** clones,
  and a fix's worktree is made as every launch makes one.
- **No scanner run on your Mac,** no read of a whole org, and none of a repository you neither
  clone nor pin.

Its settings (the switch, how often it sweeps, and Generic secrets) are in a
[backup](backing-up.md); the view and the order you chose and the warnings you hid aren't, and a
[reset](starting-over.md) clears them, with its alerts, fixes, and triage.

In a build from source, `magex inspect:security samples=on` stands sample alerts of every kind and
state in for yours, so the tab can be seen whole with nothing open
([The inspector](../development/inspector.md)).

## What it doesn't do yet

- **Lead and follow:** fixing a bump that several repositories need in one of them first, then
  handing that change to the others. Each repository's fix is its own session.
- **Export:** the alerts in view as CSV, as Markdown, or as a report to print.
- **A severity floor,** such as hiding low alerts as a setting: the tiles write `severity:`
  into the filter instead.
- **Carrying on in the last pass's worktree:** each pass starts afresh from the default branch,
  once the pass before it merged.
