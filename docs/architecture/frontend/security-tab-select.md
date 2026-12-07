# The Security tab's select mode

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · See also: [The Security tab](security-tab.md), [its Fix dialogs](security-tab-fix.md), [fix units](../secalerts/units.md)

Select mode lets the user tick repositories and their fixes in [the Security tab](security-tab.md)'s
Open list, by repository, then act on them together from a bar at the list's foot: fix them, one
session each, snooze them, or dismiss them. Go decides every fix unit, its state, and what a batch
may take (`UnitSummary.ticked` and `batchable`); the window only reads them, in Go's order, and
its words and rules are `lib/securitySelect.ts`, which only the tab loads.

## Entering it

**Select** sits in the list's header, before the order, while the list shows Open by repository
(`SecurityView`'s `selectable`); a narrow header shows its icon alone. Pressing it marks the
list's root (`section[data-selecting]`), and pressing it again leaves select mode and unticks
everything. In another list or lens the root carries no mark and the bar hides; coming back to
Open by repository finds the ticks as they were.

Entering it draws no card again. Every repository's card in Open always holds its box, hidden,
and each fix's line its own once unfolded; the `selecting` variant (`index.css`, `[data-selecting]
*`) shows them, so the switch is a style alone: the box takes the card's mark's place (the mark
`selecting:hidden`, the box `selecting:grid`), and a fix's line gains a first column for its box
(`selecting:grid-cols-[1rem_…]`). A Snoozed or Dismissed card draws neither, nor does a card the
tab hands no `onSelectCard`.

## What a box ticks

The selection is `SecurityView`'s state, a map from a card's key to the keys of its fixes ticked
(`Selection`). Each card takes its own set as a prop (`RepoCardView`'s `selected`), one shared
empty set (`noUnits`) while none of its fixes is ticked, so a card keeps its props while others
are ticked, and ticking one card's box renders that card alone.

- **A card's box** ticks every fix its ✦ Fix… would, those Go ticks for it (`boxUnits`: a batch
  may take them, and they are to do or Dependabot couldn't): never a leaked secret, a fix a batch
  claims, one something is already under way about, or a bump with no fix released. It reads
  ticked once all of them are, partly ticked (the box's `indeterminate`) while some fix of the
  card is ticked but not all, and off when it has nothing to tick (`cardBox`). Unticking it
  unticks every fix of the card, those ticked on their own lines too (`withCard`).
- **A fix's line** ticks that fix alone (`withUnit`): any a batch may take, a clone that may
  already be fixed included, which no box ticks for the user. A line a batch can't take keeps its
  box off and says why in its tooltip (`untickableWhy`): a secret is revoked first and fixed
  alone, no fix is released yet, the batch that claims it, or something already under way.
- **Shift-click** on a card's box ticks, or unticks, every card from the last box clicked to this
  one, in the order the list draws them (`rangeOf` over the filter's sections, `rangeIn`), each
  card as the filter shows it. A fix's own box moves where the next range starts from too.

The cards' actions stay the tab's one set of functions made once (`act`, reading the tab as last
drawn through `latest`), so ticking never hands the cards new actions; `onSelectCard` and
`onSelectUnit` are optional in `SecurityActions`, and How to read's sample, which takes none,
draws no box.

## The bulk bar

`BulkBar.tsx` shows while anything ticked a batch may still take is (`pickedIn`, over the Open
list's repositories unfiltered, in Go's order, so a fix a launch claimed since, or one that left
Open, stops counting on the next read). It is the last thing of the list's frame, held at the
window's foot as the list scrolls (`sticky bottom-3`), and says "**2 repositories · 26 fixes**
selected · 117 alerts" (`picksWords`), then:

- **✦ Fix, one session each…** opens [Fix, one session each](#fix-one-session-each).
- **Snooze** (the inbox's split button, its default length in one click and the others in its
  menu) and **Dismiss** set every alert of the fixes ticked aside, on this Mac as all the tab's
  triage does: GitHub never hears. A repository's card counts its fixes' alerts but doesn't list
  them, so the click first reads each repository's plan (`RepoFixPlan`, a local read for each,
  never GitHub) and takes every alert of each fix ticked (`alertTargetsOf`, never a row the
  clones alone raise, which has no alert to set aside); then the tab's `useTriage` snoozes or
  dismisses them as alerts (`{ of: 'alert' }`), shows the view Go answers, and says it in its
  toast, named "26 fixes on 2 repositories" (`picksName`), with Undo. The ticks clear once it
  goes; a plan that can't be read says why and keeps them. The bar holds while it reads.
- **✕** unticks everything, select mode staying on.

## Fix, one session each

`BulkFixDialog.tsx`, loaded on its first opening as the other Fix dialogs are, launches one
session, one worktree, and one pull request for each repository ticked, of the fixes ticked
there. It is the launch options' frame (`LaunchFrame`), laid out as the [Fix dialog by
fix](security-tab-fix.md#the-fix-dialog-by-fix) is, and its rules are `lib/securityBulkFix.ts`.

It reads each repository's plan as it opens (`RepoFixPlan`, the one a repository's own dialog
reads), and lists the repositories, each ticked to start, with the fixes its session takes and
the alerts they clear, and their names (`namesLine`): the fixes ticked that a batch may still
take, worst first in Go's order (`bulkRepoOf`); those ticked that a launch claimed since, or that
left Open, are left out and counted ("1 ticked fix left out: in a session or PR now, or gone",
`leftOutLine`). A repository is held, saying why, while nothing ticked there is still to do, while
it would take more than one checklist holds (past 50), or while Go says it can't launch
(`targetProblem`); one not cloned clones into the clone root first. Past 10 fixes in a session a
repository says that large sessions stall (`sizeLine`), and the dialog warns above the list
(`largeLine`) with **Take the 10 worst of each**, which cuts every session to its repository's 10
worst (`launchingOf`; the rest stay ticked, to do), and **Take them all** to undo it. The launch
options are a repository's dialog's: the batch prompts alone (`batchPrompts`), a warning when the
prompt chosen doesn't cover a kind ticked (`uncoveredKinds`), and each repository on its own launch
defaults (`ResolveRepos`), the profile never chosen here, with the agents summed up when they
differ; the preview is the first ticked repository's with a clone. The button names what it
launches (`bulkOpenLabel`): **Open 2 sessions in Claude · 26 fixes**.

**Open** runs one request per repository through [the launch
queue](security-tab-fix.md#the-launch-queue), one after another: a repository with no clone is
cloned first, then `LaunchRepo` names every alert of the fixes its session takes, and the rows the
clones raise there (`alertKeysOf`), which Go takes whole as units, claims for the batch, and fills
the checklist with, as a repository's own dialog does. Each row says how its launch went, a hold's
**Start beside it…** asks first, and the dialog closes once every one started with nothing to say.
On sample alerts it launches nothing, and says so.

## At scale

Entering select mode renders no card, and ticking a card renders that card alone: the render
profile (`App.security.renders.test.tsx`, its `select` and `tick` steps) holds the tab to it,
and `magex measure:render` times both in the window (`security.select_ms`,
`security.select_tick_ms`, and `security.select_off_ms`, [measured](../../performance/security-tab.md#select-mode)).
The bar counts the ticks over the Open list's repositories, which returns at once while nothing is
ticked.

## Tests

`lib/securitySelect.test.ts` the box's units and state, a line's own tick beside the box's, why
a line can't be ticked, a range in the order drawn, the bar's counts and words, and the alerts a
snooze sets aside; `lib/securityBulkFix.test.ts` a repository's fixes as its plan reads now, the 10
worst, the sizes, and the words; `RepoCard.test.tsx` the card's box (ticked, partly, off, a
shift-click) and each line's, none in a set-aside list; `SecurityView.test.tsx` Select in Open by
repository alone, the list marked, ticks across cards and lines and a range, the bar's counts and
✕, Snooze and Dismiss on each repository's plan with Undo and a refusal, and Fix, one session each
opened; `BulkFixDialog.test.tsx` one session per repository with its fixes' alerts in turn, fixes
left out, the 10 worst and the cap at 50, a clone first, an uncovered kind, and samples; and the
render profile the `select` and `tick` steps.
