# Security alerts by fix

[Docs](../README.md) › [User guide](../README.md#user-guide) › [Security alerts](security-alerts.md) · Design: [The Security tab (frontend)](../architecture/frontend/security-tab.md#cards-rows-and-drawers), [Its Fix dialogs](../architecture/frontend/security-tab-fix.md#the-fix-dialog-by-fix), [`internal/secalerts`](../architecture/secalerts/README.md), [The blast radius](../architecture/secalerts/blast-radius.md) · See also: [Security alerts by repository](security-by-repository.md), [Prompts](prompts.md)

The **Fixes** view of the [Security tab](security-alerts.md) shows a card per fix across
repositories: a package's bump, a code scanning rule, or a leaked secret, each with a row for
every repository it is needed on, so a package's six advisories across ten repositories are one
card, one bump, not sixty. Its **✦ Fix…** launches one session for each repository you tick.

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
  advisory. A link or a notification that names one advisory opens its package's card.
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
  the prompt the fix starts with, as an inbox card's is named for its prompt: a prompt for many
  alerts first (**✦ Fix repo alerts**), else the kind's default (**✦ Fix security alert**, or
  the prompt you made the kind's default in Prompts), and its ▾,
  which both open the Fix dialog ([below](#fix-the-alert)), its launch options (the prompt, the agent, the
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
clones alone raise ([other clones](security-alerts.md#other-clones-that-require-it)) while its state says something else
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
| **Fixed on GitHub** | GitHub closed the alert here, but your clone still requires a version it covers | *Your clone is behind* ([other clones](security-alerts.md#other-clones-that-require-it)) |
| **Clone behind GitHub** | No alert here, and your clone, behind GitHub, may already be fixed | *GitHub shows no alert, so it may already be fixed* ([other clones](security-alerts.md#other-clones-that-require-it)) |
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

## Fix the alert

**✦ Fix…** (or a prompt from its ▾, or a row's own **Fix…**) opens one dialog, **Fix the alert**,
in two parts. A leaked secret's opens its own ([A leaked
secret](security-alerts.md#a-leaked-secret)).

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
session takes every fix of its row, in every manifest, as one checklist, so one session clears
the whole bump there, but for a fix with no version released yet or one already under way, which
the row leaves out and says so (*Left out: No fix released yet for lodash in
tools/package.json.*); a row already under way or set aside then waits, until you choose a prompt
for one alert. With one of those, each launch names one alert, which its prompt is filled in
from: on a package's card of several advisories, the alert whose advisory's fix is the highest
version, so the bump the prompt asks for clears every advisory of it a version fixes there.

**The launch options**, the Upgrade dialog's from [Deps](deps.md): the prompt, from your
[prompts for security alerts](security-alerts.md#prompts-for-security-alerts) that cover the card's kind, those for
many alerts first, then its kind's default; and the agent, model, effort, plan mode, and Codex's Fast mode, which apply
to every ticked repository on top of its own [launch defaults](launch-defaults.md), as the
launch menu's choices do. **The profile is never chosen here:** each repository launches on its
own, its org's profile above all, so a work account's repositories never launch on another's,
and the dialog sums them up, as *2 on your default profile, 1 on acme-org's work profile*. When
the ticked repositories launch different agents (*2 in Claude, 1 in Codex*), no agent shows
chosen, and the model and effort stay off until you choose one, which then applies to them all.
Each repository runs in a new worktree of its own, `sec-<what fixes it>-<date>` (such as
`sec-net-20261128`), or `sec-<repository>-<date>` with a prompt for many alerts, off its freshly
fetched default branch, or its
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

A row a repository's own session holds, launched by repository with its other fixes, reads
**Fixing** *in example-api’s session* (*1 of 2 fixes in example-api’s session* beside a fix of
its own), **Done in session** once that session ticked every fix of it, then its pull request as
any fix's; a fix the session gave back reads **To do** again, with the agent's reason. This
dialog leaves a row such a session holds out ([following a
batch](security-by-repository.md#following-a-batch)).

**Fix checks on #12** shows on a row whose Dependabot pull request's checks fail, while your
inbox holds it: it is the inbox's own **Fix checks** on that pull request, the item's launch
with its situation's prompt, never a repository's.
