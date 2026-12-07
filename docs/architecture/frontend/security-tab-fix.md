# The Security tab's Fix dialogs

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · Guide: [Fixing a repository](../../guide/security-by-repository.md#fixing-a-repository), [Fix the alert](../../guide/security-by-fix.md#fix-the-alert) · See also: [The Security tab](security-tab.md), [batches and their claims](../secalerts/claims.md), [fix units](../secalerts/units.md)

Each Fix… of [the Security tab](security-tab.md) opens a dialog of its own, each loaded on its
first opening (`React.lazy` in `SecurityView`, so neither the first paint nor the tab's own chunk
carries it): a card by fix's `FixDialog`, one session for each repository ticked, and a
repository's `RepoFixDialog`, one session for the fixes ticked there. Both run their launches
through one queue (`useLaunchQueue`, below), and both are the launch options' own frame
(`LaunchFrame`). Go decides every row's and unit's state, every repository's launch settings, and
what a batch may take; the dialogs only read them.

## The Fix dialog by fix

`FixDialog.tsx` opens on a card's ✦ Fix… on the card's first row to do, on the prompt its
offered list puts first, or on the prompt chosen from its ▾ (`promptId`); a row's own Fix… (on
a row to do, `asksFix`, on a card of more than one row) on its repository; and in the Repo and
Org orders on the whole card (`fixCard`: the card's repositories from every list, the open ones
first, each once), the repository clicked listed and ticked first. Its words and rules are
`lib/securityFix.ts`. It has two parts:

1. **The repositories**, in the merged-branches dialog's style (the queue's `useTicks`, a box per
   row ticked by a rule, a count of the ticked): each row's box, its repository, its state
   (`StateTag`) and what is happening there, and its version (`alertWhere`, or `blastWhere` for a
   row the clones alone raise, "go.mod requires 0.30.0"). Ticked to start: to do and Dependabot
   couldn't (`fixRows`), and the repository whose own Fix… opened the dialog. Held, never ticked,
   each with why: an agent or a routine on it now (a fix's session, one on the related pull
   request, a batch's claim), Dependabot's pull request open, a merge GitHub is still closing the
   alert after (for a row with no alert, a merge its clone hasn't fetched), a secret to resolve,
   and a clone behind an alert GitHub closed ("Fixed on GitHub: fetch your clone, and the row
   clears"). Unticked but tickable, each with why: snoozed, dismissed, a fix under way that may
   never close the alert, the fix's pull request open, a bump, or a merge GitHub hasn't closed it
   after in a day, and a row with no alert whose clone is behind GitHub, which may already be
   fixed (`fixable`). A repository Go says can't launch (`RepoTarget.problem`: archived, read
   access only, or what couldn't be read of it) or can't be cloned where Clone it would put it
   (`clone.taken`) is held with that sentence; one **Not cloned** is ticked and says it "clones
   into ~/projects first".
2. **The launch options**, as Upgrade's (`LaunchFields`, `LaunchPreviewSection`): the prompt, in
   the launch options' own Prompt (`LaunchMenu`'s `PromptChoice`, its name said whole under it),
   focus moving to it once it shows and kept as it moves from the view that waits for each
   repository's settings into the launch options (`promptFocus`), until the user moves on; the
   worktree row as an item's (a new one for each repository, checked and fixed); the agent,
   model, effort, plan mode, and Fast mode as the launch menu's layer. Each repository resolves
   its own launch defaults with the prompt and agent chosen (the launcher's `ResolveRepos`, one
   call for them all), so the profile is never chosen here: `LaunchFields`' `profile` stands a
   sentence in place of its choice, the profiles summed up (`profilesLine`: "2 on your default
   profile, 1 on acme-org's work profile"), and the agents when they differ (`agentsLine`). While
   the ticked repositories land on more than one agent and none is chosen, no agent shows chosen,
   the model and effort are off with a line saying why, Fast mode hides, and no launch is sent any
   of them. The settings shown and the preview are the first ticked repository's with a clone.
   The button names the count and the agent (`openLabel`): **Open 3 in Claude**, or **Open 3**
   across agents.

**The prompts and the batch path.** The prompts offered (`fixPrompts`, its own filter, since
`promptApplies(p, '')` offers prompts for repositories alone) cover the card's kind: first the
prompts that fix many alerts at once (`Prompt.batch`, as the Fix repository alerts starter), in
the library's order, then those for one alert, the kind's default first; the card's ✦ launch says
the first one's name (`fixName`). With a batch prompt chosen, each ticked repository's launch
takes the batch path: its request names the alerts of its row's fix units (`Row.units`) a batch
may take, or, for a unit the clones alone raise, the row's own key for it (`rowBatch`,
`RepoLaunchRequest.alerts`), which Go takes as the units holding them, each whole, so one session
clears the bump in that repository, in every manifest where a fix is released. A unit with no
fix released, which Go would refuse the whole batch for, or one already under way, is left out
and the row says why ("Left out: No fix released yet for lodash in tools/package.json."); a row
of none such is held with that reason. A row a batch can't take (`batchable`: anything but to
do, Dependabot couldn't, or a clone that may be fixed) is held while a batch prompt is chosen
(`batchHeld`), and a prompt for one alert fixes it again, its launch naming its row's one alert
(`FixRow.key`, `fixTarget`: the worst, or on a package's row the one whose advisory's fix is the
row's narrowed bump, compared as versions, or `row.raised.key` when its clone's need is the
furthest). A leaked secret's card is offered the prompts for one alert alone: a secret is never
batched.

**Open** launches the ticked repositories through the queue, each once the one before it ended,
with the choices and no profile. Go names each worktree for what fixes it
(`sec-<slug>-<YYYYMMDD>`) and records the fix as the session starts, a batch's claims with it, so
the row follows it whatever the dialog does.

A leaked secret is fixed one repository at a time: its card's dialog lists its one repository,
its box fixed, offers the secret kind's prompts, and says plainly what the agent's provider sees
(`readsSecret`, the agent registry's `provider`: "The agent reads the file that holds the secret,
so Anthropic will see it. Revoke it first."). Open stays off until the user ticks "I revoked this
GitHub Personal Access Token at GitHub" (`revokeLabel`; "at its provider" when the app can't tell)
while the provider says it is active or can't say; it starts ticked, saying why, once the
provider says it no longer works (`revokedFor`, `revokeWhy`). Asked for from a repository's card
(its **Fix alone…**), whose view holds no card by fix, the secret's card is the fix lens's read
for the moment (`CardsIn`, never kept, `secretCard`), and a toast says so once it is no longer
open.

## A repository's Fix dialog

`RepoFixDialog.tsx` opens on a repository's card's ✦ Fix N in one session… (Everything) and on its
▾: Critical & high on its own scope, Dependabot only and Code scanning only on Custom with that
kind's fixes ticked, and Choose… on Custom with nothing ticked and Fixes open (`openingOf`). Two
openings put a preset in Custom's place (`FixPreset`, `fixPreset` in `SecurityView`): once a
pass's pull request merged and the repository offers the next (`RepoCard.next`), the card's
button is **✦ Fix the next 10…**, which opens on **Next pass** with that pass's fixes ticked
(`FixPlan.next` once read); and while the list's filter narrows the card, its ✦ Fix… and each ▾
scope open on **In view** with exactly the fixes the card showed ticked, so the dialog sends
what the card counted (unfiltered, or with every fix in view, it opens as above). It reads the
repository's fix units with their alerts as it opens (`RepoFixPlan`, the bound method, worst
first), and its words and rules are `lib/securityRepoFix.ts`. One session, one worktree, and one
pull request take the fixes ticked.

**It never scrolls as a whole.** It holds `LaunchFrame`'s bounds, 34rem
wide and the window's height less 3rem, and its body is a column whose parts keep their height
(`shrink-0`): the title ("Fix acme-org/example-api", "One session · one worktree · one pull
request"), Scope, Size, and the footer. Between them, three one-line sections (`DisclosureSection`,
which `LaunchPreviewSection` becomes when handed `open` and `onToggle`), of which one opens at a
time: the open one may shrink to what the pinned parts leave it (`min-h-0`) and scrolls inside
itself, and no column takes `flex-1`, which the desktop's WebKit draws empty. Each says what it
holds while closed, its title in the prompt library's small capitals:

- **Fixes**: "7 fixes · 49 alerts · 7 left out (in a session or PR) · go-git/v5, x/crypto, +3"
  (`fixesLine`, the names `shortName`'s), or "Nothing ticked · open to choose". Open, the units in
  their groups as the repository's card groups them (`fixGroups`: Dependabot's by ecosystem and
  manifest, code scanning's by tool, the leaked secrets last), each group's heading pinned while
  it scrolls and counting what it ticks ("3 of 5 ticked"), each line a unit's words as the card
  says them (`unitWords` over `summaryOf`) with its alerts by severity as the severity bar's
  swatches. A unit something already handles is left out and says why (`leftOutWords`: "In batch
  sec-example-api-20261201, left out", "PR #88 open, left out"), a bump with no fix released can't
  be ticked, and a leaked secret's box stays off beside **Fix alone…**, which closes the dialog for
  the secret's own (`onFixSecret`).
- **Launch**: "Claude · default model · High effort · Fix repo alerts · sec-example-api-20261207",
  the worktree's name the preview's, or, once settled, why it can't launch in Go's words ("Can’t
  launch · …"), never a pending state. Open, `LaunchFields` with the batch prompts alone
  (`batchPrompts`: those covering every kind of fix first), the profile never chosen here, as the
  Fix dialog by fix launches each repository on its own launch defaults (`profilesLine`).
- **Preview**: "15 lines · one pull request for 49 alerts" (`previewLine`), "Planned once
  cloned", or why Go couldn't plan it ("Can’t plan it · …"). The prompt is planned whether the section is open or not (`usePlannedLaunch`, which
  `LaunchPreviewSection` shows as `planned`), with the real alerts of the fixes launched, so the
  checklist is the one the session gets.

**Scope** is four buttons, each counting its fixes as Go does (`FixScopes`, the alerts in the
tooltip): Critical & high, Runtime, Everything, and Custom, the user's own ticks, which opens
Fixes. A scope ticks its units the dialog ticks to start (`scopeKeys`, `Unit.ticked`); a box
ticked or unticked presses Custom. **Size** is a meter to 50 with a mark at 10, "7 of 50". Past
10 an amber line says "Large sessions stall: 23 fixes in one." with **Take the 10 worst** (the
units ticked, worst first, are Go's order) and **Split into 3 passes**; split, "Pass 1 of 3 now:
the 10 worst, 71 alerts. The card offers the next pass once this one's pull request merges."
with **One session** to undo it (`sizeGuard`). Past 50 the line is red and the launch off.
Warnings never sit inside a section: the size's, Not cloned ("Not cloned: Open clones it into
~/projects first."), a launch Go refuses (`targetProblem`), a prompt that doesn't cover a kind
ticked (`uncoveredKinds`), and a library with no batch prompt. The footer notes the leaked
secrets fixed alone (`secretsLine`), then Cancel and the launch, which always names what it
launches (`repoOpenLabel`): **Open in Claude · 7 fixes**, **Open pass 1 in Claude · 10 fixes**,
**Clone and open in Claude · 9 fixes**.

**Short windows** (the `short` variant, `index.css`: under 660px of height, as the smallest window,
800×520): the scope buttons drop to one line and keep their counts, the subtitle goes, the
sections' and footer's padding tightens, and with a warning showing the meter gives way to it.

**Open** sends one request through the queue: the repository cloned first when it has no clone,
then `LaunchRepo` with the batch prompt and every alert of the fixes launched, and the rows the
clones raise there (`alertKeysOf`), which Go takes whole as units, claims for the batch, and fills
the checklist with. Its line in the footer says how it goes; a hold's **Start beside it…** asks
first; a launch that starts with nothing to say closes the dialog. Once it starts, the fixes it
took are unticked and the plan read again (`QueuedLaunch.boxes`, `onStarted`), so they read as
the batch's and the same ticks never launch twice. On sample alerts it plans and launches
nothing, and says so.

## The launch queue

`useLaunchQueue.tsx` runs a dialog's launches, one after another, each once the one before it
ended, each keyed as its row or the dialog's one launch: one with no clone is cloned first
(`CloneRepo`), then its request starts (`LaunchRepo`), and its row says how it went
(`launchWords`): started (with what it said, as that the Security tab couldn't record it, which
unticks it), refused in Go's words (a busy clone's "A release is using acme-org/api right now.",
a clone that failed), or held for a session running where it would start, whose **Start beside
it…** asks first with the launch menu's `LaunchHoldDialog` (`hold`) and sends its request again
with `alongside`; the others start all the same. When every one started with nothing to say,
the dialog closes; otherwise it stays, **Done** closes it, and those that didn't start can be
ticked and opened again (`retryable`), the started ones locked. Closing it while they run
(Cancel, Escape, or its page hiding) stops them after the one in flight, the rest left to do,
and the tab's toast says what started and what didn't (`stoppedReport`, through `onReport`). The
queue holds the dialog's boxes too (`ticks`, `useTicks`), each showing its default until changed.
