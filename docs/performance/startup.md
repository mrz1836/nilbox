# Cold start and size

[Docs](../README.md) › [Reference](../README.md#reference) › [Performance](README.md) · See also: [Build targets](../development/build-targets.md), [Packaging a release](../development/packaging-a-release.md)

How the app's cold start, its size, and a release's footprint were measured, and every recorded
run. The numbers and their targets are in [Results](README.md#results).

<br>

## Cold start to first paint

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

<br>

## App binary size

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
script or its CSS outgrows its budget (`magefiles/firstpaint.go`: 970 KB, 325 KB gzipped, for
the script, raised from 950 KB for the inbox's Pinned group and the fix passes the cards count;
140 KB, 25 KB gzipped, for the CSS), as the build itself fails on any one script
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

<br>

## Release footprint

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
