# The Security tab's posture strip

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`PostureStrip.tsx`](../../../frontend/src/components/security/PostureStrip.tsx), [`lib/securityPosture.ts`](../../../frontend/src/lib/securityPosture.ts) · Guide: [Where you stand](../../guide/security-alerts.md#where-you-stand), [Filtering](../../guide/filtering.md#the-security-tabs-tiles-and-switches) · See also: [The Security tab](security-tab.md), [the posture and the trend](../secalerts/lenses.md#the-posture)

The strip over [the Security tab](security-tab.md)'s list says where its open alerts stand,
and its tiles and switches filter them by writing the toolbar's filter, as typing does. It
asks GitHub nothing: it counts the view Go sent, and reads the trend from what the sweeps
stored.

## Its parts

`components/security/PostureStrip.tsx` sits between the notices and the list's frame, while
the Open list holds something (`View.Posture.Units`) and the tab can write the filter
(`onSetFilter`, which App hands it). It is a surface in three parts, side by side in a wide
tab, the tiles over the other two in a narrower one, and one under another in a narrow one
(container queries on the strip's own width):

- **Open alerts by severity:** a tile per severity, its swatch, its open alerts, and the fixes
  that hold one ("in 3 fixes"); a leaked secret counts as critical, which the critical tile's
  `*` and tooltip say. Under them, **Runtime only** (the app's `Switch`) and the kind chips
  (Dependabot, Code scanning, Secrets), each with its alerts.
- **Where you stand:** "9 alerts · 6 fixes clear them"; being handled ("1 fixing in a session
  · 3 pull requests open", their alerts still counted above, since handled isn't closed); the
  oldest critical alert's age (`formatAge`) with its fix and repository ("lodash in
  example-api"); and how many repositories and cards by fix hold them.
- **Last 30 days:** `TrendLine.tsx`, below.

The strip is a chunk of its own, which `SecurityView` starts loading as its own code loads,
so the inbox's first paint never carries it. `StripSlot` draws it once its code is in and
nothing before, never through `React.lazy`, whose first render suspends even with the code in:
a render thrown away for it would draw the tab's cards again, as the render profile counts.

## What it counts

`lib/securityPosture.ts`' `postureIn` counts the Open list, whichever list shows, under the
toolbar's filter as the tab draws it: the tiles under every filter but severity, so a tile
never reads none for being off; the kind chips under every filter but kind; the rest under
the whole filter. A part no filter narrows is Go's own posture
([`View.Posture`](../secalerts/lenses.md#the-posture)); any other is counted again
(`countPosture`) from the fix units the filter keeps (`securityFilter`'s `filterViewBy`, which
narrows both lenses alike), each as Go counted it (`fixesIn`): by repository, each card's fixes
(`UnitSummary`); by fix, each row's units (`Row.units`, `unitsOf`), each narrowed to its alerts
of the severities asked for. A fix's counts, state, and the pull requests open about it give
the alerts, the fixes of each severity, what is to do and being fixed, and the pull requests,
each once on its repository. The oldest critical alert is Go's while its fix is in view, found
by the fix's key by repository (`OldestAlert.unit`) and by the alert's key by fix, as two fixes
can share a label on one repository (one package in two manifests, two secrets of one type);
else the oldest of the fixes' own (`oldestCriticalAt`), never a fix's oldest alert of another
severity.

Its test holds both lenses to the same numbers, every one, for every set of severities under
each other filter, on rows of one fix and of several, and the recount with no filter to Go's
posture.

## Writing the filter

A tile, Runtime only, and a chip each toggle one value of the toolbar's filter: `severity:`
and its severity, `-is:dev`, and `kind:` and its kind. They call App's `setFilter` action,
which edits the query as typed, never the page's deferred one, so a click right after a
keystroke loses neither: it reads the key's values (`lib/query`'s `filterValues`, an
excluding filter's apart) and adds the value to the first filter of the key
(`addFilterValue`, `severity:critical,high`; always one of its own for `is:`, whose values the
tab reads apart, a row's `todo` and a card's `dev`, so `-is:todo` and Runtime only make
`-is:todo -is:dev`) or takes it out of each (`removeFilterValue`, the filter gone with its last
value). Each reads whether it is on from the filter as typed (`stripFilters` over
`SecurityFilterText`, which App provides; the counts follow the deferred query), so a click
shows at once: a tile is pressed while a positive `severity:` names its severity whole, and
the others fade; a value being typed, such as `severity:crit`, presses none. So typing
`severity:critical,high` presses two tiles, and pressing them writes the same. A tile's colors
and ring ease as it turns, never its opacity: the app's WebKit runs an opacity transition as an
animation of a layer of its own, whose start held back the frame that shows the filtered list
by two or three frames (a filter typed at 2,000 alerts took 93 ms, 57 without).

## The trend

`TrendLine.tsx` reads the bound `Trend` (`securityTrend`) apart from the view, on every
repository the sweep reads whatever the filter shows, as its tooltip says, and again each time
the view's version changes or the user's day turns over while it shows (`useNowAs` on the
local date, within the window's clock's minute); a failed read keeps the days it had. It draws two running totals
in an SVG that stretches to the part's width, opened in the accent and closed in info, its
lines and the readout's guide in theme tokens, with a legend of the totals and, under the
pointer, the day and the totals to then. It says closed, never fixed: a fix and a dismissal
on GitHub look the same from what the app reads.

## The severity ramp

The tiles' swatches and a repository card's severity bar (`parts.tsx`' `severityFills`) take
the brand's severity ramp (`--color-severity-*`, [`internal/brand`](../brand.md)): one hue,
Danger's, the worst step the strongest in either theme. It only orders; the words say which.
