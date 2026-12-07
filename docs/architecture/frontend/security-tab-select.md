# The Security tab's select mode

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · Guide: [Select mode](../../guide/security-by-repository.md#select-mode) · See also: [The Security tab](security-tab.md), [its Fix dialogs](security-tab-fix.md), [fix units](../secalerts/units.md)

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
  ticked once all of them are, partly ticked (the box's `indeterminate`, set from the ticks after
  every render and again on a click, which the browser clears) while some fix of the card is
  ticked but not all, and off when it has nothing to tick (`cardBox`). A click goes by the ticks,
  never by what the browser toggled (`clickTicks`): on a box with nothing ticked it ticks them
  all, and on one ticked or partly ticked it unticks every fix of the card, those ticked on
  their own lines too (`withCard`), so a partly ticked box goes to none, then to all.
- **A fix's line** ticks that fix alone (`withUnit`): any a batch may take, a clone that may
  already be fixed included, which no box ticks for the user. A line a batch can't take keeps its
  box off and says why in its tooltip (`untickableWhy`): a secret is revoked first and fixed
  alone, no fix is released yet, the batch that claims it, or something already under way.
- **Shift-click** on a card's box ticks, or unticks, every card drawn now from the last box
  clicked to this one, by their place in the list as drawn (`rangeOf` over the drawn cards'
  keys, `drawnRepos`, `rangeIn`), each card as the filter shows it; never a card not drawn. When
  the last box clicked isn't drawn any more, as after a change of order or filter drew the list
  from its first page again, the click ticks its own card alone. A fix's own box moves where the
  next range starts from too.

Nothing comes back ticked on its own. Each view the tab takes drops every tick whose fix the user
may no longer tick (`prunedSelection`: a launch claimed it, something is under way about it, or it
left Open), rather than only hiding it, so a fix released later comes back to do unticked; by fix,
the view holds no repository to tell by, and the ticks wait for the repository lens.

The cards' actions stay the tab's one set of functions made once (`act`, reading the tab as last
drawn through `latest`), so ticking never hands the cards new actions; `onSelectCard` and
`onSelectUnit` are optional in `SecurityActions`, and How to read's sample, which takes none,
draws no box.

## The bulk bar

`BulkBar.tsx` shows while anything ticked a batch may still take is (`pickedIn`, over the Open
list's repositories unfiltered, in Go's order, so a fix a launch claimed since, or one that left
Open, stops counting on the next read). It shows in the list frame's foot (`BulkFoot`), held at
the window's foot as the list scrolls, and says "**2 repositories · 26 fixes**
selected · 117 alerts" (`picksWords`), then:

- **✦ Fix, one session each…** opens [Fix, one session each](#fix-one-session-each).
- **Snooze** (the inbox's split button, its default length in one click and the others in its
  menu) and **Dismiss** set what is ticked aside, on this Mac as all the tab's triage does:
  GitHub never hears (`triageEntries`). A repository whose every fix the user may tick is ticked
  (`wholeTicked`) goes whole, one repository target, as its own triage sets it aside (`{ of:
  'repo' }`: every alert on it, those GitHub raises later too). Any other goes fix by fix, by its
  alerts (`{ of: 'alert' }`): a card counts its fixes' alerts but doesn't list them, so the click
  first reads those repositories' plans (`RepoFixPlan`, a local read for each, never GitHub),
  never a row the clones alone raise, which has no alert to set aside. Go takes at most 500
  targets a call (`maxTargets`, `secalerts.MaxTargets`), so the targets go in calls of at most
  500, a fix kept in one call whenever it fits (`triageBatches`), one after another, stopping at
  the first Go refuses (`inBatches`). Each fix every call carrying it did is unticked
  (`doneEntries`, `withoutUnits`); the rest stay ticked. The toast says it as the tab's triage
  does, named "26 fixes on 2 repositories" (`entriesName`), with Undo, which brings back every
  target sent in calls of at most 500 too (`bulkToast`); after a refusal it says what couldn't be
  set aside and why, and what was. A plan that can't be read says why and keeps every tick. The
  bar holds while it reads.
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
worst, pass 1 (`launchingOf`; the rest wait for the next pass, which each card offers once this
one's pull request merges), and **Take them all** to undo it. The launch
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
Each repository whose session starts (the queue's `onStarted`) unticks its fixes in select mode
(`onLaunched`), those left for the next pass too, so none comes back ticked once its batch is
released. On sample alerts it launches nothing, and says so.

## At scale

Entering select mode renders no card, ticking a card renders that card alone, and leaving it the
cards ticked alone: the render profile (`App.security.renders.test.tsx`, its `select`,
`selectTick`, and `selectOff` steps) holds the tab to it, and `magex measure:render` times all
three in the window (`security.select_ms`, `security.select_tick_ms`, and
`security.select_off_ms`, [measured](../../performance/security-tab.md#select-mode)). The bar
counts the ticks over the Open list's repositories, which returns at once while nothing is
ticked.

The bar's foot (`BulkBar.tsx`' `BulkFoot`) is the frame's last two children, both always there,
so the bar comes and goes without the app's WebKit doing work that would cost a tick or leaving
select mode two or three frames: the room the bar takes at the list's end (`data-bulk-room`),
and the slot that holds the bar at the window's foot (`data-bulk-slot`, `sticky`, of no height),
the bar laid over it. So the list's panel never turns last of the frame, which has WebKit
restyle every card drawn (40 ms at a page of repositories); a tick never makes the layer WebKit
holds a sticky element in; and the list grows under the bar only while its end is within a
screen of sight (an `IntersectionObserver` on the page's scroller, as `LoadMore`'s), since
growing it holds back the frame after it too, so the bar never covers the last card. The room
is as tall as the bar and the gap under it (a `ResizeObserver`), a line of it until measured.

## Tests

`lib/securitySelect.test.ts` the box's units and state, a click's ticks, a line's own tick beside
the box's, why a line can't be ticked, a range in the order drawn, the bar's counts and words, a
whole repository and a partly ticked one's alerts, the calls of at most 500 and what each did,
unticking, and the ticks dropped; `lib/securityBulkFix.test.ts` a repository's fixes as its plan
reads now, the 10 worst, the sizes, and the words; `RepoCard.test.tsx` the card's box (ticked,
partly, off, a click on a partly ticked box unticking, a shift-click) and each line's, none in a
set-aside list; `SecurityView.test.tsx` Select in Open by repository alone, the list marked, ticks
across cards and lines and a range, a range of the cards drawn alone after a change of order, a
partly ticked box going to none then all, the bar's counts and ✕, the frame's children the same
while the bar comes and goes, the bar laid over the sticky slot that was there before any tick,
Snooze and Dismiss of whole repositories with Undo, five repositories of 112 alerts each in calls
of at most 500 with one refused, a plan that can't be read, a tick a launch claimed dropped, the
ticks of a session started cleared, and Fix, one session each opened; `BulkBar.test.tsx` the foot:
its room and slot always there, the slot last, and the room opening only while the bar shows and
the list's end is near, as tall as the bar; `BulkFixDialog.test.tsx` one session per repository
with its fixes' alerts in turn, fixes left out, the 10 worst as pass 1 and the cap at 50, each
started repository's fixes handed back to untick, a clone first, an uncovered kind, and samples;
and the render profile the `select`, `selectTick`, and `selectOff` steps.
