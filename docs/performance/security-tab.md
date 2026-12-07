# The Security tab

[Docs](../README.md) › [Reference](../README.md#reference) › [Performance](README.md) · See also: [Security alerts](../guide/security-alerts.md), [`internal/secalerts`](../architecture/secalerts/README.md), [The Security tab (frontend)](../architecture/frontend/security-tab.md)

How the Security tab's sweep and its rendering at scale were measured, and every recorded run.
The numbers and their targets are in [Results](README.md#results).

<br>

## The Security tab's sweep

**What is measured.** What the [Security tab](../guide/security-alerts.md) (Labs; off, it reads
nothing) spends of GitHub's budgets, and what it runs on the Mac. No `magex measure:*` target
takes these: each GraphQL cost is the `rateLimit { cost }` GitHub reported for the query, and
each REST cost what GitHub counts against the REST budget, measured in November 2026 on a fleet
of 99 repositories (about 43 public, with code scanning and secret scanning on; the rest
private, with Dependabot alone) with a token holding `repo` and no `security_events`. Every read
goes through the shared client, so the budget gauge counts the tab's as a share of their own.

| What it reads | Requests |
|---|---|
| Dependabot's open alerts, each with Dependabot's own pull request or why it couldn't open one, whether the alerts are on, your access, the repository's archived flag and default-branch commit, and each fix's pull request | 1 GraphQL query for every 50 repositories (at most 100 connections a query: a repository's alerts are one, each unresolved fix's branch one more), 1 point each: all 99 repositories in one aliased query cost 1 point, and the query as it is sent now, your access included, costs 1 too, so a sweep of 99 costs 2 |
| Code scanning and secret scanning | 1 REST request each per repository where the list is on, sent with the ETag of its last answer: GitHub answers a 304 while nothing changed, which costs nothing (measured), and a 200, 1 request |
| The generic secrets | The same conditional read, once a day and on **Check now**, where secret scanning is on and Generic secrets is; should GitHub refuse the joined `secret_type` list, one read per type follows, with no ETag, so up to 3 paid requests more a repository a day |
| A scanning list GitHub says is off | 1 REST request a week, or on **Check now** |
| A scanning list GitHub refused or hid | 1 REST request a day, or on **Check now**; any list refused for want of a scope, only on **Check now** |
| Every range of an open Go advisory (the blast radius) | 1 GraphQL query for up to 50 advisories, 1 point (measured), once for each advisory new to the app and for every open one on **Check now**; none while no Go advisory is open |
| The reads after a related merge | The repositories due, 2 minutes after the app learns of the merge, then every 5 minutes until an hour: 12 rounds, which merges minutes apart share, each 1 GraphQL point for their Dependabot alerts and the conditional reads of their code scanning lists, free while nothing changed; no secret list |
| The tab, its chips, the menu bar, triage, and **Fix…** | None: they read what the sweeps stored |

**The budget.** With nothing changed, a sweep of 99 repositories costs 2 GraphQL points and no
REST request, so at the default of one every 30 minutes, 4 points an hour, 0.08% of the
5,000-point hourly GraphQL budget; at the shortest interval, every 10 minutes, 12 points an
hour (0.24%); at every 2 hours, 1 point. An hour after a related merge adds 12 points at most,
however many merges it holds. The REST budget pays only for what changed, the daily and weekly
asks of the lists that are off or refused, and **Check now**, which reads every list: a 304
for each one on and unchanged, a paid request for each one off or refused. The first sweep has
no ETag to send, so it pays once for every list it reads, up to three a repository (code
scanning, secret scanning, and, where that is on, the generic secrets): about 300 REST requests
at most for 99, out of 5,000 an hour. At most four REST reads are in flight at once, and none is
sent while the REST budget is down to its last hundredth.

**On this Mac.** Each full or timed sweep lists the clones as Release and Deps do, one
read-only `git config` a clone (about 100 git processes a sweep for 100 clones); a read after a
merge lists none. While a Go advisory is open, the blast radius reads every clone's `go.mod`
requirements as the Deps page does, at origin's default branch: a read under five minutes old,
the Deps page's included, is used as it is, running no git; otherwise a clone whose commit
hasn't moved costs one `git rev-parse` or two, and one whose commit moved a tree, a blob, and a
log for each module, so about 200 to 300 git processes a sweep on about a hundred clones, every
30 minutes by default, and none while no Go advisory is open. The requirements are kept in
memory alone. The tab, the chips, and a fix's alert are worked out from what was read, so no
view runs git.

**The window.** The tab's code loads the first time it opens, as a script of its own (59.3 KB,
20.9 KB gzipped, as `vite build` wrote it on 2026-11-28), and the Fix dialog's on the first
**Fix…** (17.5 KB, 6.9 KB gzipped), so the inbox's first paint carries neither: 907,695 bytes of
script that day, under its 950 KB budget.

<br>

## Rendering at scale

**What is measured.** How the tab holds up with hundreds and thousands of alerts. All of it runs
on sample data that reaches no one: [sample mode](../architecture/devtools.md#sample-mode) runs a
build from source on a 300-item inbox and a fleet of sample alerts (`magex app:fresh inbox=300
alerts=500`, or `alerts=2000`). Three measurements, each kept in the repository:

- **What the app builds.** Benchmarks in `internal/devtools` (`bench_test.go`) over the sample
  fleet at 500, 2,000, and 10,000 alerts, in each view ([two views at
  scale](#two-views-at-scale)): a read of the cards (`BenchmarkSecurityCards`), of the status
  (`Status`), and of the inbox's chips (`Related`); the whole burst one `security:updated`
  causes (`Update`: the sweep's tally, the window's cards and status, the menu bar's cards, and
  the chips); and a change that builds the view afresh (`Rebuild`, the order flipped each
  round). Beside them, the 300-item sample inbox's refresh and snapshot.
- **What the window renders.** The tab's render profile, `frontend/src/App.security.renders.test.tsx`:
  the whole window over the platform fake, 500 open cards on 781 rows, counting the cards each
  common update renders and mounts, and React's time rendering it. `pnpm test:renders` runs it
  through the React Compiler, as the build ships, and prints the numbers below; the unit tests
  hold every step to a tight bound. It runs in jsdom, slower than WebKit, so its milliseconds
  compare with each other, not with the window's. A second test times the tab's own work on
  2,000 cards.
- **What you feel.** `magex measure:render data=<the sandbox's folder>` ([Timing the
  window](../development/build-targets.md#timing-the-window)) times the window itself through the
  inspector: each view's open, a list tab, a change of order, a filter typed and cleared, a
  scroll to the end with the gaps between its frames, a big card unfolded, and Check now or
  Refresh. It needs the screen unlocked and the window uncovered, as WebKit draws no frames
  otherwise.

**What the app builds.** Every read used to build the view from scratch: the stored alerts read
and decoded, and the blast radius copying every open alert for each Go advisory (72% of the
allocations), so one `security:updated` built it five times. The view is now built once per
change and shared by every read until something it was built from changes ([The view, built
once per change](../architecture/secalerts/cards.md#the-view-built-once-per-change)), and a
build costs less. Medians of 10 runs each (benchstat), on the M1 Max, 2026-12-05:

| Benchmark | 500 alerts | 2,000 alerts |
|---|---|---|
| A read of the cards | 19.3 ms → 2.6 ms | 176 ms → 9.9 ms |
| A read of the status | 21.1 ms → 4.0 ms | 182 ms → 15.0 ms |
| A read of the inbox's chips | 20.0 ms → 2.7 ms | 289 ms → 10.3 ms |
| One `security:updated`, every read | 99.4 ms → 15.1 ms | 1.00 s → 56.2 ms |
| Its allocations | 131 MiB → 7.2 MiB | 1.46 GiB → 31.5 MiB |
| A change that builds the view afresh | 9.8 ms (not run before) | 180 ms → 52.7 ms |
| The view as JSON | 2.04 MiB → 2.00 MiB | 12.3 MiB → 12.1 MiB |

The 300-item inbox's refresh over the sample GitHub takes 100 ms of the app's own work, and
its snapshot 16 µs, as before: no inbox code changed (98 ms in the run before, hours apart).

**What the window renders.** Every update used to render every card: the cards weren't memo's,
their actions were made again for each progress tick, toast, and sessions change, and each read
answered every card as a new object, then rendered it twice. Now a read asks Go for the view
only if it changed, keeps what didn't change of the view before, and the cards keep their
props; the list draws its first 40 cards, and more as its end comes near ([At
scale](../architecture/frontend/security-tab.md#at-scale)). Cards rendered (mounted, where they
are new) and React's time rendering, through the compiler, 2026-12-05:

| Update | Before | Now |
|---|---|---|
| Opening the tab | 500 mounted, 810 ms | 40 mounted, 105 ms |
| The next 40 cards, as the list's end comes near | | 40 mounted, 94 ms |
| A read after a sweep that changed one card | 1,000, 279 ms | 1, 14 ms |
| A read that changed nothing (the inbox's update) | 1,000, 189 ms | 0, 3 ms |
| A sessions update that changed one card's | 1,000, 222 ms | 1, 10 ms |
| A snooze from a card, with its toast | 499, 109 ms | 0, 9 ms |
| Closing the toast | 499, 76 ms | 0, 0 ms |
| A keystroke in the filter | 207, 13 ms | 0, 8 ms |
| Clearing the filter | 499 (292 mounted), 404 ms | 16 mounted, 47 ms |
| A change of order | 499, 143 ms | 20 mounted, 41 ms |
| A sweep's progress | 499, 82 ms | 0, 1 ms |

**What you feel.** `measure:render` on sandboxes of 500 alerts (192 cards) and of 2,000 (716),
against a build from before the window's changes, medians of 5 runs at 500 and of 3 at 2,000, in
milliseconds, on the M1 Max, 2026-12-05. The build before never reached the end of its scroll at
2,000 within the probe's 2 minutes, so its other numbers there come from the probe's steps run
one by one, without the scroll:

| Step | 500 before | 500 now | 2,000 before | 2,000 now |
|---|---|---|---|---|
| First open, its code loaded on the way | 739 | 389 | 2,638 | 396 |
| Open again, from the inbox | 499 | 148 | 2,191 | 154 |
| Back to the Open list, from Snoozed | 527 | 116 | 2,633 | 114 |
| A change of order, and back | 588, 584 | 85, 98 | 3,404, 3,363 | 265, 247 |
| A filter typed, and cleared | 194, 494 | 57, 67 | 1,004, 2,494 | 71, 66 |
| Check now | 379 | 269 | 1,988 | 917 |
| A scroll to the end | 6,874 | 5,535 | over 120,000 | 109,102 |
| Its longest frame | 59 | 139 | | 2,122 |
| Unfolding the biggest card | 348 | 343 | 2,446 | 2,443 |

Drawing a page at a time first made a scroll's longest frame 402 ms at 500 alerts. Show more is
remounted with each page, and for that moment the cards' `<div>` was last of its parent: the
app's WebKit restyles everything inside an element whose `:last-child` changes, so every page
restyled every card drawn, 250 ms at 200 cards (9 ms with the same swap inside a tail `<div>`).
The list now keeps that tail always, and a page costs its own 40 cards: React commits them in
about 20 ms, their style takes about 50 and their layout 12. What is left at 2,000 is the size of
a list scrolled to its end: once all 716 cards are drawn, 197,000 elements, each frame takes 72 ms
at the median, and unfolding the biggest card 2.4 s, as before. Leaving cards far off screen
undrawn, or drawing each card with fewer elements, is what would cut that.

**No web worker.** At 2,000 cards (10.9 MB of JSON), decoding a view takes 29 ms, sharing it
with the one before 28 ms, the filter 5 ms, and the suggestions for a key 2 ms (jsdom, through
the compiler). Decoding is the runtime's, before the answer reaches the tab; sharing needs the
view held and the new one, each a copy of the whole view to a worker and back; the filter and
the suggestions take less than a frame. Go already groups, sorts, and counts off the main
thread. A version for each card from Go would let the window share by version rather than by
comparing the data, if a larger account needs it.

**The inbox.** Its rows were already memo's and its snapshot shared (`lib/share.ts`), so an
update renders the rows that changed (`App.renders.test.tsx`). Its 300 sample items cost the
same in both builds: opening it takes 500 ms and turning its biggest list back from Snoozed
415 ms, each showing or mounting every row. Its filter's note came and went after the rows'
`<ul>` too; the same tail takes a filter from 189 to 128 ms and its clearing from 558 to 504.
Drawing its lists a page at a time would cut the rest, which this work leaves for later.

**Profiling.** Go: run a benchmark with `-cpuprofile cpu.out -memprofile mem.out` and read it
with `go tool pprof -top cpu.out` (`-sample_index=alloc_space` for the allocations); that is how
the blast radius's copies showed up. The window: a build from source has WebKit's Web Inspector
on (Wails turns it on under the `devtools` tag; a release has it off). With Safari's features
for web developers shown (Settings → Advanced), its Develop menu lists the window under this
Mac's name, and the inspector's Timelines record the JavaScript, layout, and painting of a
scroll or a filter.

```bash
magex app:build
magex app:fresh inbox=300 alerts=500
magex measure:render data=<the sandbox's folder>
go test ./internal/devtools/ -run '^$' -bench 'Benchmark(Security|SampleInbox)' -benchmem -count 10
pnpm -C frontend test:renders
```

## Two views at scale

The tab shows its alerts by repository, its own view to start with, or by fix, a Dependabot
card a package's bump ([Security alerts](../guide/security-alerts.md)). Go builds only the view
shown, and keeps the last one of each.

**What the app builds.** The benchmarks above run in each view now (`lens=repo`, `lens=fix`),
and at 10,000 alerts too, the most the samples hold. Against the build before the two views
(cards by fix alone, Dependabot's by advisory), each build's runs alternating with the other's,
medians of 6, on the M1 Max, 2026-12-07, beside other work, so a few percent either way is noise.
Both ran on the samples as they were before acme-org/example-api joined the curated set (16
curated alerts and the fleet the rest; with it the curated set holds 128, and the fleet as many
fewer). Each cell is before → by repository · by fix:

| Benchmark | 500 alerts | 2,000 alerts | 10,000 alerts |
|---|---|---|---|
| A read of the cards | 2.83 → 2.98 · 2.97 ms | 10.6 → 11.4 · 11.1 ms | 58.7 → 63.5 · 63.2 ms |
| The view as JSON | 2.07 → 0.60 · 2.09 MB | 12.3 → 2.45 · 8.33 MB | 163.6 → 13.0 · 44.7 MB |
| A change that builds the view afresh | 9.8 → 10.8 · 10.9 ms | 51.7 → 51.0 · 50.8 ms | 649 → 587 · 581 ms |
| Its allocations | 6.5 → 8.1 · 7.4 MB | 36.6 → 44.2 · 41.0 MB | 524 → 609 · 575 MB |
| One `security:updated`, every read | 15.7 → 16.4 · 16.2 ms | 58.9 → 62.8 · 61.4 ms | 407 → 433 · 422 ms |
| A read of the status | 4.2 → 4.4 · 6.2 ms | 15.5 → 18.2 · 16.2 ms | 84.7 → 96.9 · 87.4 ms |
| A read of the inbox's chips, in neither view | 2.9 → 3.1 ms | 11.0 → 12.9 ms | 80.3 → 92.8 ms |

A read and a whole update cost what they did, within the noise: a read takes the view built at
the last change. A change builds it no slower, and a tenth faster at 10,000, where a package's
card stands for what were many advisories' cards, though it now groups every repository's alerts
into fixes and sums up where they stand (the posture), which the allocations pay for. The view
the window decodes is smaller in both: by repository a card carries its fixes summed up, never
their alerts (a fifth of the bytes at 2,000, a twelfth at 10,000), and by fix a package's card
gathers its advisories (two thirds, and a quarter).

**What the window renders.** The render profile (`App.security.renders.test.tsx`, through the
compiler, in jsdom, 2026-12-07: 500 cards by fix on 781 rows, 80 repositories) holds the new
steps as tightly as the others. Turning the list to the repositories mounts their first 40
cards, a screenful of 16 first, and renders no card by fix as they leave (3 commits, 48 ms);
unfolding the biggest repository drawn renders that card alone (1 commit, 4 ms), as do a read
that changed one repository (5 ms) and a batch's session ticking a fix (5 ms); entering select
mode renders no card (0 ms), ticking a card's box that card (1 ms), and leaving select mode that
card again (0 ms); a keystroke in the filter by repository renders the first page of those that
match (34 repositories, 18 ms). The steps by fix render what they did:
opening the tab mounts its first 40 cards (125 ms), a read that changed one card renders it
alone (16 ms), and one that changed nothing renders none (3 ms). The tab's own work on 2,000
cards by fix (12.8 MB of JSON): parsing 38.5 ms, sharing with the view before 36.2, the filter
3.4 in either view, ticking every repository 1.2, and counting them 0.3.

**What you feel.** `measure:render` on a sandbox of 2,000 alerts (`magex app:fresh alerts=2000`,
then `magex measure:render data=<the sandbox's folder> view=security runs=3`, the window in
front), medians of 3, in milliseconds, on the M1 Max, 2026-12-07: before the two views (the tab
by fix alone), the two views as first built, and now, with the fixes below. The tab opens by
repository now, so each step times the repositories' cards but the change of view and the card by
fix unfolding. The machine was shared with a screen-sharing session, so a step's few milliseconds
either way are noise.

| Step | Before the two views | As first built | Now |
|---|---|---|---|
| First open, its code loaded on the way | 387 | 376 | 376 |
| Open again, from the inbox | 154 | 67 | 66 |
| The list to Snoozed, and back to Open | 44, 117 | 48, 84 | 31, 83 |
| A change of order, and back | 255, 246 | 214, 202 | 224, 205 |
| A filter typed (`severity:critical`), and cleared | 59, 66 | 93, 82 | 54, 66 |
| A scroll to the end | 102,415 | 3,532 | 3,767 |
| Its frames' 95th percentile, and its longest | 138, 1,980 | 47, 90 | 53, 104 |
| Unfolding the biggest card (by fix before, 42 rows; the biggest repository's after) | 2,235 | 115 | 104 |
| Its Show all, every fix | | 65 | 50 |
| Unfolding the card by fix with the most rows (one, a package's card now) | | 81 | 81 |
| The change of view to fixes, and back | | 300, 118 | 336, 104 |
| Select mode on, a box ticked, and off | | 49, 67, 83 | 49, 31, 49 |
| Check now | 1,065 | 702 | 826 |

As first built, the scroll to the end took a thirtieth of the time: a repository's card holds far
fewer elements than the cards by fix it stands for. Three steps had grown, each for want of a
frame the window couldn't paint on time, and each for a reason of the app's WebKit:

- **A filter typed** took 93 ms, 59 before the two views. The posture strip's tiles that the
  filter leaves out faded through Tailwind's bare `transition`, which eases opacity too, and
  WebKit runs an opacity transition as an animation of a layer of its own, whose start held back
  the frame that shows the filtered list by two or three frames; with the strip hidden the frame
  came on time. The tiles now ease their colors and ring alone, and fade at once
  ([the posture strip](../architecture/frontend/security-posture-strip.md#writing-the-filter)):
  54 ms typed, 66 cleared. Counting again under the filter, the cards' narrowing, and the
  toolbar's count take under a millisecond each at 2,000 alerts (node, through the compiler), so
  they are left as they are.
- **Ticking a box** took 67 to 83 ms and **leaving select mode** 83, against 49 for entering it.
  The bulk bar was mounted as the list frame's last child, so a tick turned the list's panel from
  last of its parent and leaving turned it back, and WebKit restyles everything inside an element
  whose `:last-child` changes, every card drawn: 40 ms at a page of repositories (25 to take it
  away), against 1 inside a child that is always there. Past that, the bar was sticky, and WebKit
  makes a layer of its own for a sticky element, whose making held back the frame after the tick
  by two; and the room the bar took at the list's end grew the list, which does likewise while
  the end is off screen (a card growing doesn't). The bar now shows in a foot that is always
  there ([select mode](../architecture/frontend/security-tab-select.md#at-scale)): 31 ms ticked,
  49 off, entering it 49 still, a style alone.
- **The change of view** to fixes took about 300 ms. On the way: Go building the view by fix
  when nothing it holds is current (about 55 ms after a Check now), keeping the lens, and
  encoding 8 MB (60 to 120 ms in all), the runtime reading and parsing them (25 and 14 ms), React
  rendering the 40 new cards (24 ms), and WebKit styling and laying them out (23 and 13 ms) before
  the frame that shows them. The view by fix carries every card twice, in its list (`View.Open`)
  and in the sections that show it (`View.Shown`), so its JSON is twice what it holds; sending it
  once would halve what Go encodes and the window parses, but changes the view's shape and code
  the first paint loads, and is left for later. What the window does now: a change of view draws
  a screenful of the list first (16 cards), the rest of its first page a frame later, so the
  cards by fix show about 25 ms sooner and the frame after them 20 ms sooner; and going back to
  the view the tab showed before, while nothing it was built from has changed as far as the tab
  knows, shows it at once rather than after Go's megabytes: 104 ms back, 118 before, and once the
  tab has shown both views, either way shows its cards 30 to 40 ms after the click (through the
  inspector, the frame after them 80 to 105 ms, when Go's answer lands). The change to fixes the
  first time still waits on Go's answer, its time following the disk's and the machine's load:
  297 and 336 ms in two runs of the same code.

The scroll to the end took 3,767 ms in the last run, 3,532 as first built: the select mode's foot
the list now always ends with costs it little, as the same scroll through the inspector, the foot
hidden and shown in turn, took 1 to 2% less without it (3,678 and 3,690 ms, three runs each), and
the rest followed the machine's load, 3,749 to 3,787 in the runs of the fixes.

## Check now

At 2,000 sample alerts the window timed Check now at 2,066 ms while the views were being built,
against 1,065 before. Where it goes, from the page through the inspector (`fetch` and the
runtime's events wrapped to time each call and each event, with the window hidden, as the
screen was locked), 2026-12-07:

- **Go's own work didn't grow.** `CheckNow` over the same samples, in a benchmark run apart from
  the suite, the two builds alternating: 535 ms before and 570 now with the clock held, 588 and
  588 with it moving a minute between checks.
- **In the app, the sweep takes the disk's time.** The sweep, from the click to its
  `security:updated`, took 2.8 s of a 3.4 s Check now: listing the repositories 0.3 s,
  Dependabot's answers 0.7, the scanning lists 1.3, and the rest 0.55. Five of six samples of the
  app's goroutines during one sweep waited in SQLite's commit, syncing its write-ahead log: a
  sweep writes each repository's Dependabot answer and each list it reads in a transaction of
  its own, about 1,600 at 2,000 alerts, each synced. So its time follows the disk's load:
  minutes apart, with another copy of the app on the same disk, the build before the two views
  took 0.64 s and then 8.0 s for the same sweep, and this one 0.64 to 0.85 s on a quiet disk and
  11 to 13 s on a busy one. The 2,066 was taken while other builds and test runs shared the
  machine.
- **The window's part was two reads it didn't need,** 350 to 400 ms from the call's answer to the
  button's idle: a status read queued behind the four the sweep's end sets off (the view's
  version, the status, the related pull requests, the menu bar's cards), about 200 ms; and a whole
  read of the view, though the sweep's own update had just found it unchanged: 2.45 MB by
  repository at 2,000 alerts (8.33 MB by fix; 13 and 45 MB at 10,000), parsed in 19 to 34 ms,
  then shared with the view held. Check now now shows the status its call answers at once, and
  reads the cards again only if their version changed (`useSecurity`'s `reload`), 42 bytes when
  nothing did: on a quiet disk every read after the answer was done 25 ms after it, with no view
  sent.

What would cut the rest is the sweep's writes: fewer transactions (one for each Dependabot query
of 50 repositories, say, rather than one for each repository), or SQLite syncing the log at its
checkpoints alone (`synchronous=NORMAL`, which keeps a write-ahead log consistent and can lose
only the last transactions to a power cut). Either changes how the app writes, beyond the tab,
and is left for later. With the screen unlocked, `measure:render` timed Check now at 692 to 848
ms across the runs of 2026-12-07 (826 in the last; [the table above](#two-views-at-scale)), its
frames' 95th percentile 18 to 22 ms and none over 50: the window's own part paints within a
frame, and the rest is the sweep's.

## Select mode

Select mode is a mark on the list's root (`data-selecting`), so entering it is a style alone,
and each repository's card takes its own ticks as a prop, so a tick renders that card alone.
Through the compiler, at 500 cards (80 repositories, the first 40 drawn), the render profile
(`App.security.renders.test.tsx`) has entering it render no card, one commit, 1 ms, ticking a
card's box render that card alone, with the bulk bar, one commit, 1 to 2 ms, and leaving it the
card ticked alone, one commit. Its own work at 2,000 cards (80 repositories) is small too:
ticking every repository's box takes 2.5 ms, and the bulk bar's count of them, which runs on each
render of the tab while anything is ticked, 0.4 ms (jsdom, through the compiler, 2026-12-07).

In the window, at 2,000 sample alerts (`measure:render`'s `security.select` step, medians of 3,
2026-12-07), entering select mode takes 49 ms, as it did, a box ticked 31 (67 to 83 as first
built), and leaving select mode 49 (83). What a tick cost was never React's: the bulk bar,
mounted and taken away as the list frame's last child, had WebKit restyle every card drawn, and,
sticky, made a layer of its own, which held back the frame after the tick by two; and the room it
took at the list's end grew the list. Its foot is now always there, the bar laid over a sticky
slot of no height, the room opening only while the list's end is near ([two views at
scale](#two-views-at-scale), [select mode](../architecture/frontend/security-tab-select.md#at-scale)).
Through the inspector, the frame after a tick came 41 to 54 ms after the one before as first
built, and 8 to 15 with the tick's own change alone. Entering and leaving select mode repaint
every card's mark, and the frame after a repaint that wide comes two frames late in this window
whatever caused it, so 49 ms is this probe's floor for them.
