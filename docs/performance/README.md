# Performance

[Docs](../README.md) › [Reference](../README.md#reference) · See also: [`internal/budget` and `internal/github`](../architecture/budget-and-github/README.md)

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
| Release binary, per architecture | < 30 MB a slice | 23.9 MB arm64, 25.9 MB x86_64 | Met by v0.3.1's universal build; the download itself, 16.9 MB as the disk image and 20.8 MB as the update's zip, is reported, not held to a target (see [Release footprint](startup.md#release-footprint)) |
| API budget at 5-minute cadence | < 2% | 1.20% | Met: 5 points a refresh; 0.72% (3 points) with the 20-item inbox measured again in November 2026 |
| API budget with five routine searches | < 2% in all | 1.20–1.68% | Met: 4 to 7 points a refresh, by how many items the searches watch (see [Routine searches](inbox.md#routine-searches)) |
| API budget with the Security tab's sweep | < 2% in all | 1.28% | Met: the sweep adds 0.08% to the inbox's 1.20%, 2 GraphQL points a sweep of 99 repositories at its 30-minute default, its scanning reads free while nothing changed (see [The Security tab's sweep](security-tab.md#the-security-tabs-sweep)) |
| The searches' cost to the inbox's store | No regression beyond the noise | 2.90 s → 2.98 s, 2.82 s → 2.65 s | Met: the searches go out once the inbox is stored, so nothing shares GitHub's time with the inbox query; sent beside it, a busy org's five had added 0.3 s to the median (see below) |
| The watch pass, after the inbox's store | < 1 s of the app's own work, steady | 26 ms | Met: 26 ms of the app's own work for 300 watched items; GitHub's time for the searches and the changed items' details, 3.3–7.1 s after the store, is waited on by nothing |
| Autopilot's evaluation, 20 routines over 500 items | < 20 ms | 10 ms | Met: 10.2 ms against 15.9 ms before each routine was prepared once a cycle, run in turn on a machine running other branches' builds and tests (13.6–13.8 ms on a lighter load before, 12 ms when the routines core landed): every routine decided on every item, the regex and path patterns included (see [The engine's cycle](autopilot.md#the-engines-cycle)) |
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

What each number measures, how it was taken, and every recorded run, one topic at a time:

- [Cold start to first paint](startup.md#cold-start-to-first-paint)
- [App binary size](startup.md#app-binary-size)
- [Release footprint](startup.md#release-footprint)
- [Inbox refresh](inbox.md#inbox-refresh)
- [API budget at 5-minute cadence](inbox.md#api-budget-at-5-minute-cadence)
- [Routine searches](inbox.md#routine-searches)
- [Launch to prompt loaded](launches.md#launch-to-prompt-loaded)
- [Scripts tab, first open](launches.md#scripts-tab-first-open)
- [The Security tab's sweep](security-tab.md#the-security-tabs-sweep)
- [Rendering at scale](security-tab.md#rendering-at-scale)
- [The Security tab's two views at scale](security-tab.md#two-views-at-scale)
- [Check now](security-tab.md#check-now)
- [The engine's cycle](autopilot.md#the-engines-cycle)

<br>

## Reproducing

On a Mac signed in with the GitHub CLI (see [Prerequisites](../development/prerequisites.md) for the setup):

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
