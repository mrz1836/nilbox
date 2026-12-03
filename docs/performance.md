# Performance

[Docs](README.md) › [Reference](README.md#reference) · See also: [`internal/budget` and `internal/github`](architecture/budget-and-github.md)

The first milestone set five targets before any further feature work: a fast cold start, a
fast inbox refresh, a fast agent launch, a small app, and a small share of the GitHub API
budget. This page records what was measured, on what, and how, so anyone can reproduce the
numbers with the `magex measure:*` targets.

<br>

## Results

| Metric | Target | Measured | Result |
|---|---|---|---|
| Cold start to first paint | < 1 s | 583 ms | Met on the M1 Max with the integrations (544 ms before them); the M4 Pro build host measured 1013 ms with an earlier build, at the target rather than under it |
| Inbox refresh | < 3 s | 2.44 s | Met once the inbox's items are known; the first refresh into an empty database takes 5–10 s |
| Launch to prompt loaded | < 3 s | 1.15 s | Met, one run, for a launch whose files check out; 3.13 s with the placeholder repository's held-back first request, which a real hold spends waiting for your click anyway (see below) |
| App binary size | < 30 MB | 22.9 MB | Met (21.7 MB before the issue sheet, the GitHub notifications, and the features that came with them; 17.0 MB before the integrations: Release, Hooks, Repo scripts, and the tool installer) |
| Release binary, per architecture | < 30 MB a slice | 23.9 MB arm64, 25.9 MB x86_64 | Met by v0.3.1's universal build; the download itself, 16.9 MB as the disk image and 20.8 MB as the update's zip, is reported, not held to a target (see [Release footprint](#release-footprint)) |
| API budget at 5-minute cadence | < 2% | 1.20% | Met: 5 points a refresh; 0.72% (3 points) with the 20-item inbox measured again in November 2026 |
| API budget with five routine searches | < 2% in all | 1.20–1.68% | Met: 4 to 7 points a refresh, by how many items the searches watch (see [Routine searches](#routine-searches)) |
| API budget with the Security tab's sweep | < 2% in all | 1.28% | Met: the sweep adds 0.08% to the inbox's 1.20%, 2 GraphQL points a sweep of 99 repositories at its 30-minute default, its scanning reads free while nothing changed (see [The Security tab's sweep](#the-security-tabs-sweep)) |
| The searches' cost to the inbox's store | No regression beyond the noise | 2.90 s → 2.98 s, 2.82 s → 2.65 s | Met: the searches go out once the inbox is stored, so nothing shares GitHub's time with the inbox query; sent beside it, a busy org's five had added 0.3 s to the median (see below) |
| The watch pass, after the inbox's store | < 1 s of the app's own work, steady | 26 ms | Met: 26 ms of the app's own work for 300 watched items; GitHub's time for the searches and the changed items' details, 3.3–7.1 s after the store, is waited on by nothing |
| Autopilot's evaluation, 20 routines over 500 items | < 20 ms | 10 ms | Met: 10.2 ms against 15.9 ms before each routine was prepared once a cycle, run in turn on a machine running other branches' builds and tests (13.6–13.8 ms on a lighter load before, 12 ms when the routines core landed): every routine decided on every item, the regex and path patterns included (see [The engine's cycle](#the-engines-cycle)) |
| Autopilot's steady cycle, 20 routines over 500 items | < 20 ms | 18 ms | Met: 17.5–18.3 ms on that loaded machine, 40.1–41.8 ms before the engine kept the ledger's keys (3,500 matches, 10,000 baselines) in memory; nearly all of what is left is the evaluation |

Measured on an Apple Silicon Mac (M1 Max, 32 GB memory) running macOS 15.8, over its regular
network connection. The first numbers were taken on the build host, a second Mac (M4 Pro,
24 GB memory, macOS 15, with one 1920×1080 display at 60 Hz), which starts the app more slowly;
its runs are kept below for comparison. The refresh and API budget numbers are set by GitHub's
response times and by how many items the inbox holds, not by the machine. Each number comes
from the production bundle that `magex app:build` produces, apart from the release binary's
sizes, which are v0.3.1's as it was published. The cold start and the refresh come from the build of
2026-11-11, once the integrations were done; the launch and the size were measured again on
2026-11-14, after the issue sheet and the GitHub notifications.

<br>

## Method

### Cold start to first paint

**What is measured.** The time from the moment macOS started the app's process (the start time
the kernel records for it) to the first frame of the app on screen. After React's first
render, the frontend waits for two animation frames (the second fires only once the first frame
has been painted) and reports to the backend, which logs `startup.first_paint_ms=<n>
source=os`. On macOS the window is shown only once its page has loaded, and animation frames
run only while it is visible, so the report marks content on screen, not a paint into a hidden
window.

**How.** `magex measure:startup` launches the bundle's binary with `--measure-startup` six times,
one after another; in that mode the app quits right after its report. The first launch of a
newly built binary includes macOS's one-time check of the new code signature, so it is reported
on its own. The table shows the median of launches 2–6, each a cold start: a new process, with
the app not running. The target also times each launch from outside the process, spawn to
timing line, which agrees with the app's own reading to within a few milliseconds. Each launch
uses the real data directory and starts the usual background refresh, as a normal launch does.
Run it with the screen unlocked: a window that is not on screen runs no animation frames, so on
a locked Mac the report never comes and the target gives up after a minute.

**Recorded run.** On the M1 Max (2026-11-11, macOS 15.8.2), with the integrations (Release,
Hooks, Repo scripts, the tool installer, and following a release to published) built in: first
launch 941 ms; launches 2–6 576, 577, 588, 583, and 590 ms, for a median of 583 ms, the
table's number, 39 ms over the median below. Tool detection and the login-shell read are
deferred work, started only after the first paint.

Before the integrations, on the M1 Max (2026-11-08), two runs one after the other. The first started
from a data directory whose database an older schema had written: its first launch, 934 ms,
also set that database aside and created a fresh one; launches 2–6 took 628, 544, 538, 541, and
524 ms, for a median of 541 ms. The second run was the table's number then: first launch 497 ms;
launches 2–6 532, 548, 533, 545, and 544 ms, for a median of 544 ms. Those launches opened a
current database that held no items yet, since a measuring launch quits before its background
refresh lands. A run of an earlier build the day before, against a database of 90 items,
measured a median of 541 ms: the database's contents barely move the number, because the app's
own start-up work takes about 10 ms (see below).

On the M4 Pro build host: first launch 1453 ms; launches 2–6 930, 951, 1031, 1013, and
1057 ms, for a median of 1013 ms. An earlier run there measured 1491 ms for the first launch,
then 922, 1063, 922, 853, and 833 ms, for a median of 922 ms. Cold start on that host is
therefore at the 1 s target, not comfortably under it: runs vary by about ±100 ms, and 4 of
those 10 cold starts went over 1 s.

**Where the time goes.** A traced build (not committed) of a warm launch, in milliseconds from
process start:

| Step | Time |
|---|---|
| Process start to the Go `main` | 50–80 |
| macOS app launch, until the app reports it has started | about 250 |
| Creating the window and its web view | about 265 |
| Web view start-up, until it requests the page | about 130 |
| Loading the script and React's first render | about 130 |
| Showing the window and putting the first frame on screen | 90–110 |

The app's own start-up work (opening and migrating the database, discovering profiles) takes
about 10 ms. The rest is macOS's app launch and WebKit. Showing the window before its page
loads, and delaying the first background refresh until after the first paint, were both tried:
neither moved the median beyond the run-to-run noise.

**The theme setting.** Opening in the chosen theme added one step before the window opens:
reading the stored theme and setting the app's native appearance. Cold start was measured again with and
without it on the second Mac (M1 Max, 32 GB memory, macOS 15), three `magex measure:startup`
runs of each build, alternating, for 15 cold starts each. The medians were 552 ms without it
and 551 ms with it; single runs ranged from 519 to 584 ms either way, so the step costs nothing
measurable. These runs compare with each other and with the M1 Max run above, not with the
build host's.

**Deferred work.** Work that isn't needed for the first frame waits for it: the shell starts the
deferred work (`desktop.Config.Deferred`) once the window reports its first paint, or 10 s
after launch when it never does, and never in a startup measurement, so `magex
measure:startup` times the same cold start as before. The first deferred step reads the login
shell's environment (`internal/shellenv`): measured on the M1 Max under exactly the
environment launchd gives a GUI app, the interactive login shell (`zsh -i -l`) took 326 ms
cold and 57–58 ms warm, and a login shell without `-i` took 20 ms but missed the folders the
shell's `.zshrc` adds to `PATH`. The read runs off the main thread and nothing waits for it.

**Tool detection** (`internal/integrations`) is deferred work too: once the shell's
environment is read, a second deferred worker looks for magex and go-pre-commit on the shell's
`PATH` and in the well-known tool folders, and runs `--version` on every copy it finds, four at a
time. Measured on the M1 Max with both tools and one other copy of magex installed
(`TestIntegrationDetectsTheInstalledTools`, `-tags integration`): 143 ms for the first
detection after the shell read, and 8 ms for each one after. Settings → Integrations never waits
for it: until it ends, the section shows what the last run found, marked as checking.

### Inbox refresh

**What is measured.** One refresh as the app runs it: the token, which the first refresh
borrows with `gh auth token` (about 50 ms on the M1 Max, 250 ms on the build host) and later
ones reuse from memory for up to ten minutes; then, concurrently, the REST `/rate_limit`
request, the batched GraphQL inbox query, and the details query for the items the last refresh
listed; then a details query for any item new to the lists; then writing the account,
repositories, items, details, and rate readings in one database transaction.

**How.** `magex measure:refresh` runs the bundle's binary with `--measure-refresh`. In that mode
the binary opens no window: it starts the app's core over a scratch data directory, deleted
afterwards, and times five refreshes one after another, using the GitHub CLI login of whoever
runs it. Every request is a read. Running through the app binary measures the production build,
and it is also the binary a per-app firewall has to allow.

**Recorded run.** On the M1 Max (2026-11-11), with the integrations built in: 4993, 2869, 2043,
2259, and 2435 ms, for a median of 2.44 s, the table's number; each refresh cost 5 GraphQL
points. Before them (2026-11-08), with 43 items in the inbox: 4807, 2316, 2165, 2149, and
2296 ms, for a median of 2.30 s. Earlier runs on the same Mac, with at most 20 items,
measured 6935, 1782, 1363, 1490, and 1673 ms (a median of 1.67 s); 6414, 2565, 2418, 2543, and
2342 ms (2.54 s); and 10039, 3863, 2282, 2202, and 2391 ms (2.39 s). The spread is GitHub's:
two builds timed alternately in the same hour gave medians of 2.36 and 2.58 s, while the app's
own work in a refresh of a 100-item inbox, against a fake GitHub that answers at once (reading
what the last refresh listed, the database write, and the inbox the window and the menu bar
read back), takes about 16 ms (`BenchmarkRefreshCycle` in `internal/inbox`).

Each run starts from an empty scratch database, so its first refresh has no listed items to
read alongside the inbox query: the details of all its items wait for the inbox query to
answer, which added 2.5 to 7.5 s, once. Every later refresh read the listed items' details
alongside the inbox query. An existing database already lists its items, so its first refresh
is no slower: refreshing a copy of a real database through the same code took 2.57, 2.33, and
2.51 s.

Before the inbox cards read details, the build host recorded 2822, 3419, 2693, 2328, and
2943 ms, a median of 2.82 s, and three earlier runs of five had medians of 2.99, 2.73, and
2.81 s.

**Where the time goes.** Timed separately with `curl` on the build host, GitHub took 2.6–3.0 s
to start answering the batched query, and each of its three searches 1.2–1.7 s on its own;
GitHub runs them partly in parallel, and its latency moves from hour to hour, so later
refreshes on the M1 Max took anywhere from 1.4 to 3.9 s. The REST request takes about 0.3 s
and overlaps the query, and the database write takes a few milliseconds. The margin under 3 s
is set by GitHub's search latency, not by the app, and it may differ for accounts with more
matching items.

GitHub answers the details query at roughly 150 ms per item, one item after another within a
request: 20 items in one request took 3.2–4.0 s, while two concurrent requests of 10 took
1.9–2.2 s. The app therefore sends batches of at least 10 items, up to 4 at a time, and reads
the listed items' details alongside the inbox query, where they finish first.

### Launch to prompt loaded

**What is measured.** The time from the launch request to the agent running in the clone with
its prompt: a new process of the agent's program whose working directory is the clone, or one of
its worktrees (in the managed folder beside the clone, `.nilbox/worktrees/<clone>/`, or under the
clone's `.claude/worktrees/`, where Claude Code made them before).

**How.** `magex measure:launch` creates a throwaway clone whose `origin` is the placeholder
repository `acme-org/example-repo`, without fetching anything. It stores one pull request from an
outside contributor, so the session starts in plan mode (Codex: read-only), and launches it
without a worktree through the real launch service and iTerm2. It launches Claude Code by
default; `magex measure:launch agent=codex` launches Codex instead. A launch on an outside contributor's pull request
first checks its [sensitive files](guide/sensitive-files.md) on GitHub; the placeholder's
cannot be checked, so the launch is held back for confirmation, and the target confirms it at
once and launches again, as a user would. The time includes both requests, so it is an upper
bound for a pull request whose files check out. It then checks the process list (`ps`) and each new
agent process's working directory (`lsof`) every 100 ms, and stops the agent as soon as it is
found. The clone and the scratch data directory are deleted afterwards.

**The steps.** The target notes when each step ends and prints how the time splits, on one
line (`launch.steps`):

- `held_ms`: the first request, held back by the file check that can't succeed. A freshly
  started app also borrows the GitHub CLI's token on its first request to GitHub, which
  `token_ms` times within it; an app that has been running holds the token already.
- `confirmed_ms`: the confirmed request, up to the terminal's program starting. This is the
  app's own work, the file check on GitHub included.
- `terminal_ms`: `osascript` and iTerm2 opening the tab.
- `agent_ms`: from iTerm2 accepting the launch to the agent running in the clone. This covers
  the tab's shell starting with your startup files, the script, and the agent's own start.

`launch.unheld_ms` is the time without the held-back first request: what a launch whose files
check out costs in an app that has been running. Your shell's startup files are part of
`agent_ms`; to see their share, run `time zsh -i -c exit` (or your shell's equivalent) in an
iTerm2 tab, where they run as they do for a launch.

**Result.** On the M1 Max (2026-11-14), with Claude Code: 3,132 ms (3.13 s), one run. It
splits as `held_ms=1980` (`token_ms=43` within it), `confirmed_ms=135`, `terminal_ms=428`, and
`agent_ms=588`, so `unheld_ms` is 1,152 ms (1.15 s): a launch whose files check out meets the
3 s target with room to spare. Nearly two thirds of the total is the held-back first request.
It does the same work as the confirmed one, which took 135 ms with its own check on GitHub, so
the difference is most likely what a freshly started process pays on its first request (the
first connection to GitHub among it), which an app that has been running has paid already; a
second run would show whether it repeats. A real hold waits for your click on **Open
anyway** besides. The tab's shell, the script, and the agent's start take 588 ms in all, so
your startup files are a small part of it.

The first run (2026-11-11), before the target split its time, measured 6,859 ms (6.86 s). It
can't be split now. The likeliest difference is iTerm2 itself: an iTerm2 that isn't running
has to start, and the AppleScript then waits up to 2 s for its window, while this run's 428 ms
terminal step suggests iTerm2 was already running.

Not measured on the build host: its build session cannot answer macOS's one-time prompt to let
a process control iTerm2 (asking macOS without prompting,
`AEDeterminePermissionToAutomateTarget`, returned "would require user consent", -1744). When
the permission is missing, the target prints `NEEDS AUTOMATION PERMISSION` and exits without a
number.

### App binary size

`magex measure:size` reads the size of the production executable,
`bin/Nilbox Dev.app/Contents/MacOS/nilbox`: 22,949,712 bytes, or 22.9 MB in decimal megabytes.
The whole bundle, the executable with its icon set, `Info.plist`, and code signature, is 24.2 MB
(24,226,109 bytes).
The binary was built with `-tags desktop,production -trimpath -ldflags "-s -w"` and embeds the
built frontend. Measured once the GitHub notifications' clearing landed, before a build from source
carried the inspector: it now adds the `devtools` tag, which a release leaves out.

The built frontend, as `vite build` wrote it on 2026-11-21, is about 2.31 MB without source
maps (2,311,405 bytes). Before its first paint the window loads 844,221 bytes of script
(282,501 gzipped) and 118,238 bytes of CSS (20,185 gzipped), 962,459 bytes in all (302,686
gzipped), as the frontend gate prints them, in three scripts: the 467 KB entry, which holds
the inbox; the 377 KB shared script it preloads, most of the modules the first paint loads
that a page or a sheet imports too (`codeSplitting` in `vite.config.ts`; Rolldown keeps the
rest in the entry); and Rolldown's runtime. Each page is a script of its own, loaded the first
time it opens: Autopilot (311 KB), Settings (210 KB), the Scripts tab (148 KB), Worktrees
(126 KB), Prompts (72 KB), the setup (62 KB), and Notifications (23 KB). The review and
issue sheets (82 KB and 25 KB), the inbox-nil party (15 KB, with the confetti, 4 KB, and the
terminal, 2 KB, as scripts of their own), and the settings' search index (19 KB) load once the
inbox has painted.
`magex frontend:gate` measures the first paint after its build, prints it, and fails when its
script or its CSS outgrows its budget (`magefiles/firstpaint.go`: 960 KB, 325 KB gzipped, for
the script, raised from 950 KB by the inbox's Pinned group, which shows on the inbox's first
screen: 956,682 bytes, 319,670 gzipped, as the gate measured it on 2026-12-03; 140 KB, 25 KB gzipped, for the CSS), as the build itself fails on any one script
over 750 KB (`vite.config.ts`). Its gzipped sizes come from Go's compressor and run about 2%
above those in Vite's report. Before the shared script, Rolldown put those modules in common
scripts by which scripts import them and merged into the entry each it could without a cycle,
so one new import moved 37 KB into the entry at once (696 KB to 733 KB, 17 KB under the
limit) while the first paint stayed the same size. Once the GitHub notifications' clearing
landed, the frontend was about 1.31 MB, its entry script 670 KB (219 KB gzipped), with 80 KB
of CSS.

The build of 2026-11-11, with the integrations but before the issue sheet, the GitHub
notifications, and the features that came with them (other repository locations, pinned or
muted repositories, and profile pictures, among others), measured 21,709,552 bytes (21.7 MB),
with a 23.0 MB bundle and a frontend of about 1.15 MB, its first-paint script 562 KB.

The build before the integrations (Release, Hooks, Repo scripts, the tool installer, and the
run history) measured 17,013,376 bytes (17.0 MB), with an 18.3 MB bundle and a frontend of
about 620 KB. An earlier build of the same features, with an ORM over its database, measured 17,791,344
bytes (17.8 MB), with a 19.1 MB bundle and a frontend of about 510 KB in one script. The first
desktop build, before the card details, the prompt library, snoozing, the app icon, worktree
cleanup, the sensitive-file check, and the menu bar, measured 16,446,784 bytes (16.4 MB), with
a 16.4 MB bundle and a frontend of about 280 KB.

### Release footprint

A release is one universal bundle, for Apple silicon and Intel, so its binary holds two slices,
one per architecture. The 30 MB target applies to each slice. The universal download is about
twice the size of a single-architecture build; its size is reported here, not held to the target.

v0.3.1, as `desktop-release.yml` built, signed, and published it, measured from its zip (each
slice with `lipo -detailed_info`, the bundle as the sum of its files, as `measure:size` counts it)
and from the release's assets:

| v0.3.1 | Bytes | Note |
|---|---|---|
| Binary, universal | 49,903,760 | |
| arm64 slice | 23,935,120 | 6.1 MB under the target |
| x86_64 slice | 25,938,144 | 4.1 MB under the target |
| Bundle | 51,180,157 | |
| `Nilbox_0.3.1_darwin_universal.zip` | 20,806,441 | What an update downloads |
| `Nilbox.dmg` | 16,874,348 | What a first install downloads, compressed as ULMO (LZMA) |

The spike that settled the universal build (2026-11-15, from `master` at `1904d39`, with
`buildDesktopBinary`'s flags for each architecture, then `lipo -create`) measured, signed:

| Bytes | arm64 only | Universal |
|---|---|---|
| Binary | 23,892,128 | 49,713,312 |
| arm64 slice | 23,892,128 | 23,892,128 |
| x86_64 slice | — | 25,792,656 |
| Bundle | 25,168,525 | 50,989,709 |
| Zip (`ditto -c -k --norsrc --keepParent`) | 10,750,438 | 21,012,777 |
| Disk image, UDZO | 11,881,412 | 24,131,337 |
| Disk image, ULMO (LZMA) | 8,294,545 | 16,910,661 |

ULMO makes the universal disk image 30% smaller than UDZO, so a release's disk image uses it; it
needs macOS 10.15, which the app's minimum, macOS 13.3, covers. The spike also ran the Intel slice
under Rosetta (`--measure-startup`): its first paint took 1,646 ms on the first launch, while
Rosetta translated it, and 726 ms after, against 580 ms and then 506 ms for the arm64 slice.

### Scripts tab, first open

The Scripts tab's code loads the first time it opens, as a script of its own: 142.9 KB (43.7 KB
gzipped), from `vite build` (the `ScriptsView` chunk, with Release, its sheet, Hooks, Repo
scripts, and Runs; the run panel and the log view are a shared 44.5 KB chunk, 15.8 KB
gzipped). It was 137.3 KB (41.7 KB gzipped) once the integrations were done, and 80.6 KB
(25.9 KB gzipped) before Hooks and Repo scripts. The window already
holds the tools and the run history it badges the tab with, so opening it lists nothing again. Release reads its list as it opens from the
service's copy, however old; it reads GitHub for the whole list only on **Read GitHub again**,
the first time, or behind the list kept from the last start (about 4 points of GraphQL budget
per 50 repositories per round), and for one repository after a release of it or a merge into
it in the review sheet. Runs lists the history the window holds: listing
a full history, the 200 runs the app keeps, each with its result, takes about 1.0 ms on the M1
Max (`go test -run '^$' -bench BenchmarkRunsFullHistory ./internal/scriptrun`, three runs of 2 s:
1.00–1.01 ms, 696 KB and 10,676 allocations per list). The end-to-end time from the click to the
painted page is to be measured on the owner's Mac.

### API budget at 5-minute cadence

Every refresh recorded the GraphQL point cost GitHub charged for its queries
(`rateLimit.cost`, summed): 5 points, 1 for the batched inbox query and 1 for each of the four
details requests that read the inbox's 43 items. At the scheduler's cadence of one refresh
every five minutes, that is 12 refreshes, and 60 points, per hour, out of the 5,000-point
hourly GraphQL budget GitHub reported: 1.20%. With 20 items, a refresh cost 3 points, 36 an
hour (0.72%). The REST `/rate_limit` request does not count against GitHub's rate limits.

While GitHub's search runs slow, the four searches go one request each for a while
([why](architecture/inbox/README.md#a-refresh-whose-searches-run-slow)): 3 points more a refresh (0.72%).

The details cost grows with the inbox: one request per 10 items up to 40 items, then four
larger requests up to 100 items, then requests of 25 items; each costs a point. Since the
details read each pull request's merge state too (`mergeStateStatus`, which GitHub works out
per pull request, about 90 ms each, measured in November 2026), a request stops at 25 items,
where it took 4.6 s; at 50 it came near GitHub's 10-second limit. Asking for
the same details inside the inbox query's searches, three when this was measured, would cost 12
points a refresh
(2.9% of the budget), because GitHub prices nested lists by the result slots asked for, not
the items returned; that dry-run cost is why the details are a separate query. Before the
cards read details, a refresh cost 1 point (0.24%).

The details read each item's assignees too, live, so a refresh can tell an item you left on
GitHub from one GitHub's search index still returns:
`assignees(first: 10) { totalCount nodes { login } }`. GitHub's dry run
(`rateLimit(dryRun: true)`, which costs nothing and agreed with GitHub's documented 4 points for
a batch of 50 issues with their projects) priced them in November 2026:

| Where the assignees are read | Without | With |
| --- | --- | --- |
| The inbox query's assigned search | 1 point | 2 points |
| A details request of 25 items | 1 point | 1 point |
| A read of 100 items | 5 points | 5 points |

So they go in the details, at no point more a refresh, rather than in the search.

A single item's read (a card's refresh, the read after an agent session stops working, and
Autopilot's fresh read) is 1 point, its verdicts included: asked beside one node, your own
latest approval or request for changes adds no point, with or without an issue's projects
(`rateLimit.cost` 1 each, measured in November 2026). The followers' batches of 25 never ask
for it, since there it would cost a point more per batch.

The [sensitive-file check](guide/sensitive-files.md) costs no GraphQL points: it reads a
pull request's changed files from the REST API, whose separate budget is 5,000 requests an hour.
It runs only for pull requests from outside the repository (and collaborators', by default),
and only when one's head commit has moved since its last check: two requests for a pull request
of up to 100 files, plus one per further 100. A refresh that finds nothing pushed checks
nothing, and one refresh checks at most 20 pull requests. A launch on such a pull request asks
for its head once more, one request, and lists its files again only if it was pushed since.

The [review sheet](guide/reviewing-a-pull-request.md) spends nothing on the scheduler's
budget: it reads only when you open a pull request, and nothing ahead of time.

| What you do | Requests |
|---|---|
| Open the sheet | None: it shows what it read last time |
| Its refresh, nothing pushed since | 1 GraphQL point, its assignees included (none within 20 seconds of the last, unless GitHub was still working out whether it can merge, when it asks up to twice more, or the header's refresh button asked) |
| Its first refresh of a pull request of up to 100 files | 1 GraphQL point and 1 REST request |
| Its refresh after a push | 1 GraphQL point, 1 REST request per 100 files, and 1 more to confirm the head when the file list doesn't name it |
| Approve | 1 GraphQL point to check nothing was pushed since, then 1 REST request |
| Request changes, Comment, Update branch, Ask Dependabot to rebase | 1 REST request each |
| Merge, or merge past the rules | 1 GraphQL point per merge-state read (one, or up to three a second apart while GitHub works it out), then 1 REST request, plus 1 REST request when your text is posted as a comment first |
| Turn on auto-merge | 1 GraphQL point, plus 1 GraphQL point and 1 REST request when your text is posted as a comment first |
| Close pull request | 1 GraphQL point to check nothing was pushed since, then 1 REST request, plus 1 more for your comment |
| Assignees | 1 REST request for everyone you unassign, then 1 for everyone you assign; no read after, since GitHub's answer says who it is assigned to |
| A merged pull request leaving the inbox | None |

GitHub's file list names the commit it listed each file at, so a read whose files all name the
head the sheet asked for needs no separate request to confirm it, and the same list serves as
the pull request's sensitive-file check when one is due.

The [issue sheet](guide/reading-an-issue.md) spends nothing on the scheduler's budget either:
it reads only when you open an issue. Its one read brings the description, the newest hundred
entries of the conversation, the details beside them, and the first 25 sub-issues, each with its
first three assignees, its own sub-issues' progress, and when it closed, and costs 1 GraphQL point
with the projects or without them (measured on a public issue of over a hundred entries).

| What you do | Requests |
|---|---|
| Open the sheet | None: it shows what it read last time, or the card |
| Its refresh | 1 GraphQL point; none within 20 seconds of the last, unless the card shows newer activity or the header's refresh button asked |
| Show earlier entries | 1 GraphQL point per 100 entries, only when you click it |
| Comment | 1 REST request |
| Close as completed, or as not planned | 1 GraphQL point to check for new comments, then 1 REST request, plus 1 more for your comment |
| Unassign me | 1 REST request |
| Labels | 1 GraphQL point to list the repository's labels, kept 10 minutes; 1 REST request for all you add, 1 for each you remove; then the sheet's read, once GitHub made any of it |
| Assignees | 1 REST request for everyone you unassign, then 1 for everyone you assign; then the sheet's read, once GitHub made any of it |
| A closed issue leaving the inbox | None |

Both sheets' assignee pickers suggest from what Nilbox learned, with no request: who opened the
item and took part in it, who was assigned in the repository before (every read of either sheet
notes who is assigned, for nothing), who works on it, and who works on the owner's other
repositories. What a picker reads it shares with the other sheet and keeps for long, since
people change rarely:

| What you do | Requests |
|---|---|
| Open the picker | None, or 1 GraphQL point for the repository's first 100 people who can be assigned (measured with GitHub's dry run), at most weekly per repository, whichever sheet asks |
| Type in it | None while Nilbox holds everyone who can be assigned (a repository of up to 100), or when a search that named everyone it matched covers the words (for a week, every longer search that starts with them) or the same words were searched in the last 10 minutes; otherwise 1 GraphQL point, 300 ms after you stop typing |
| Forget what was learned (Settings) | None |

[Following a release](guide/release.md) to published costs at most 20 GraphQL points and 20
REST requests per release: a check a minute after the release ends, then one every three
minutes, each one GraphQL query of 1 point (measured) for the tag's release and, until it is
published, one REST request for the tag's own workflow runs. It stops once the release is
published, the tag's runs have all ended with one failed, they end with no release, no
workflow ran for the tag by the third check, or 45 minutes pass, which the schedule reaches
after 16 checks. A follow
resumed after a restart keeps the count and the 45 minutes it started with. Every request goes
through the shared client, so the API budget gauge counts it.

### Routine searches

**What is measured.** A refresh with five [routine searches](guide/autopilot/routine-searches.md)
after the inbox's own: the time to the inbox's store (the inbox query and the listed items'
details, side by side, as without searches), then the watch pass after the store, which sends
the searches' requests, reads the details of the watched items that are new or changed, and
writes what the searches watch. Two sets of five were measured: five searches over
the signed-in account alone (Dependabot's pull requests, those ready for review, the issues,
those whose checks fail, and those whose checks run), which watch 3 items beyond the inbox's
20; and five over the account and its busiest org (Dependabot's pull requests in each, the
issues of both, the account's pull requests, and the org's pull requests ready for review),
which match 1,233 items and watch 297, each search its 100 most recently updated at most.

**How.** `magex measure:refresh searches=5` is the way: it adds a routine for each of the
account's five searches to the scratch database, then times each refresh to the inbox's store
and waits for its watch pass. On the M1 Max (2026-11-16) the app binary could not reach
`api.github.com` (each run timed out connecting, as a per-app firewall holding a new binary
does), so the numbers below were taken by hand, sending the app's own query texts
(`inboxQuery`, `detailsQuery`, `watchesQuery` over `packWatches`, and `detailsRepoQuery`)
through `gh api graphql` as the app sends them: the inbox query and the listed items' details
side by side, then, once they answered, the searches' requests four at a time, then the
details of up to five changed watched items (all of them on the first pass), alternating
rounds without and with the searches. Each `gh` call adds its own startup, about 0.3–0.4 s, to
every time below, alike with and without the searches. The app's own work in a steady pass
comes from `BenchmarkWatchPass` in `internal/inbox`.

**The inbox's store.** With the searches sent after it, five rounds over the account: without
them a median of 2.90 s (2.77 to 3.30 s), with the account's five 2.98 s (2.53 to 3.34 s), 3
points each. Six rounds over the busy org: without, 2.82 s (2.52 to 2.96 s); with, 2.65 s (2.55
to 3.16 s). Neither set moves the store beyond GitHub's run-to-run spread. Before, when the
searches went out beside the inbox query, the account's five changed nothing (2.93 s without,
2.81 s with), but the org's added about 0.3 s to the median across eleven rounds (2.79 s
without, 3.11 s with, the searches running 3.8 to 5.3 s beside it): GitHub serving the heavier
searches beside the inbox query, which is why they now wait for the store. The app's own work
in a whole refresh is 23.3 ms (`BenchmarkRefreshCycle`, 20.4 ms before the searches, the
arrival stamps, and the prune).

**The searches.** A new search is packed as a full page, so the first refresh after the org's
five were added sent them in 5 requests (5 points, 4.7–4.9 s); from the second, packed by what
each matched, they took 3 requests (3 points). The account's five, which return a handful of
items, took one request (1 point, 2.4–2.5 s) once their counts were known.

**The watch pass.** Its first pass over the org's 297 new items read every one's details with
its repository: in batches of 25, four side by side, five of the twelve requests ran past
GitHub's 10-second limit and failed, which is why the pass reads watched items 15 to a request
(`watchDetailsBatch`): 20 requests, 20 points, 22 s, none failed, once; with its 5 search
requests, the whole first pass took 33.5 s after the store. A steady pass with nothing changed
reads no details and takes the app 26 ms for 300 watched items (`BenchmarkWatchPass`); with up
to five changed items it read them in one more request, the org's pass taking 4.5 to 7.1 s
after the store (median 5.4 s, 4 points) and the account's 3.3 to 4.0 s (2 points), which
nothing waits on: the inbox is already shown. Details that are only old fill the room the
changed ones leave, or one request when none changed, so they never add more; at 15 a pass,
300 watched items each come round about every 100 minutes at the five-minute refresh.

**The budget.** At a refresh every five minutes, with 12 refreshes an hour and 5,000 points:

| Searches | Points a refresh | An hour | Share of the hourly budget |
|---|---|---|---|
| None (20 listed items) | 3 | 36 | 0.72% |
| The account's five (3 watched items) | 4, or 5 with a details read | 48–60 | 0.96–1.20% |
| The org's five (297 watched items) | 7: 3 for the searches, 1 for the details | 84 | 1.68% |
| The first refresh after adding the org's five | 3 + 5 + 20, once | | |

Both stay under the 2% target for all of the app's GraphQL spend.

### The Security tab's sweep

**What is measured.** What the [Security tab](guide/security-alerts.md) (Labs; off, it reads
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

### The engine's cycle

**What is measured.** One cycle of Autopilot's engine (`internal/autopilot`, `cycle.go`), the
work each 1-minute tick and each wake does: the routines and what the ledger keeps of each read
from SQLite, every routine decided on every item it watches, what changed written, and the
cycle recorded. 20 routines over 500 pull requests, the shape the plan sets the target for:
the template gallery's routines, repeated to 20, in Dry run, every one watching every item, a
Dependabot update whose checks failed. The first cycle records what each would do on each
(3,500 matches) and what each first saw of each (10,000 baselines); a steady cycle, which every
tick after it runs, finds every occurrence recorded and writes nothing. The inbox's own read of
the items' facts is measured apart (`BenchmarkRefreshCycle`), so the benchmark hands them over
ready.

**How.** `go test ./internal/autopilot -run '^$' -bench BenchmarkEngine -benchtime 30x`, over a real
database (`testutil.DB`): `BenchmarkEngineCycle` times the steady cycle, `BenchmarkEngineFirstCycle`
the first. `-bench BenchmarkLedgerKeys` times building the ledger's keys in memory from the database
(`BenchmarkLedgerKeysBuild`) and the one read a steady cycle makes of them
(`BenchmarkLedgerKeysCheck`). The evaluation alone, with two routines whose regex and path patterns
run on every item beside the gallery's, is `BenchmarkEvaluateACycle` in `internal/autopilot/eval`,
which prepares each routine once and decides it on every item, as a cycle does. Measured on the M1
Max (2026-11-17) while other branches built and tested on it (a load average of about 30), the
steady cycle before and after the change run one after the other, so the numbers are high rather
than low. The routines prepared once a cycle were measured on 2026-11-21 under a heavier load still
(a load average of 30 to 160): the commits before and after built as test binaries and run in turn,
ten runs each with `-benchmem`, once on every core and once with `-cpu 1`, and compared with
`benchstat`.

**Results.** The evaluation takes 10 ms (10.2 ms, the median of ten runs, against 15.9 ms just
before each routine was prepared once a cycle, run in turn with it: 36% less; 39% less with
`-cpu 1`, 46.1 against 75.6 ms on one core of that loaded machine), and allocates half as much,
82,300 allocations and 4.5 MiB a cycle instead of 165,500 and 8.9 MiB. Before that change it took
14 ms (13.6 to 13.8 ms over three runs; 22 ms under the heavier load of the first measurement,
12 ms when the routines core landed, on a quiet machine). A steady cycle takes 18 ms (17.5 to
18.3 ms over three runs), under the 20 ms target; it took 40 ms (40.1 to 41.8 ms on the same
machine just before) while it read every match and baseline each routine had recorded, which a
profile showed spending their time in SQLite's page reads. Then a profile found the evaluation
nearly all of a steady cycle. With each routine prepared once a cycle, a steady cycle allocates
46% less, 81,100 allocations and 10.6 MiB instead of 151,300 and 14.2 MiB; how long it takes
varied too widely under that load to compare (25 against 32 ms, p = 0.06 on every core, 0.19
with `-cpu 1`), so its 18 ms stands until a quiet machine measures it again. The first cycle
takes 1.2 s (1.16 to 1.18 s, unchanged), writing its 13,500 rows one at a time; it runs once,
after the routines are switched on.

**The ledger's keys in memory.** The engine is the ledger's only writer, so it keeps what a
cycle needs of it between cycles (`internal/autopilot/ledgerindex.go`): each routine's matches
by occurrence (their state, why they closed, and whether they started a step) and what it
first saw of each item. Every write of the engine's notes what it wrote where it writes it (the
ledger's `insert`, `update`, and `saveBaseline`, a transaction's notes applied only once it
commits, and the prune's deletions), and a guard test holds those writes to those functions.
The keys are built from the database when the engine takes the lock, as another copy of the
app may have written the ledger while it held it, in 18 ms (17.7 to 18.3 ms) over the first
cycle's 13,500 rows. A steady cycle reads one count of the rows instead (0.08 ms): what deletes
them besides the engine (the inbox's prune of an old item, which takes its baselines with it
and leaves its matches without it) only deletes, so counts that differ from the keys' have them
built again before the cycle uses them. The items each routine leaves alone, which another copy
records too, and its resets of the tries, a few rows each, are still read every cycle. The
simulator compares the keys with the database after every cycle, command, tick, and worker's
result of every scenario, and fails on any difference.

**Each routine prepared once a cycle.** Every decision used to work out again what depends on
the routine alone: the cost order of each list of conditions and the keys that sort it, each
condition's path in the spec, its phrase for the trace (`spec.Phrase`, about a fifth of the
evaluation in a profile), and the trigger's catalog entry and words. `eval.Prepare` now works
them out once into a plan, which decides every item (`eval.Evaluate` prepares one for a single
decision). The engine prepares a routine's plan the first time it decides it in a cycle and
keeps it on the routine's run, which each cycle builds afresh from the stored routine, so no
plan outlives a change to it and none is shared between cycles. Phrasing a trace only when it
is kept or shown, the next step this page named before, was set aside: every trace still holds
its words, phrased once per routine now, and the decisions' golden files
(`internal/autopilot/eval/testdata`), decided through one plan per routine, are unchanged byte
for byte.

<br>

## Reproducing

On a Mac signed in with the GitHub CLI (see [Prerequisites](development/prerequisites.md) for the setup):

```bash
cd ~/projects/nilbox
magex app:build
magex measure:all
```

`magex measure:all` runs `measure:size`, `measure:startup`, `measure:refresh`, and
`measure:launch` in that order, and each prints `key=value` lines. `measure:launch` takes an
optional `agent=` (`claude`, the default, or `codex`), and `measure:refresh` an optional
`searches=` (1 to 5), which adds that many routine searches over your account to each refresh
and a `watch.*` line for each pass, the steady passes' median time after the inbox's store,
and the refresh's total cost and budget share. A firewall that asks about each new binary has
to allow the bundle's to reach `api.github.com` first. Run `measure:launch` from
iTerm2, or allow the terminal you run it from to control iTerm2 under System Settings → Privacy
& Security → Automation. Until macOS allows it, the target reports `NEEDS AUTOMATION
PERMISSION`.
