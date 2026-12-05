# Launches and the Scripts tab

[Docs](../README.md) › [Reference](../README.md#reference) › [Performance](README.md) · See also: [Launching a session](../guide/launching-a-session.md), [The Scripts tab](../guide/scripts-tab.md)

How an agent launch and the Scripts tab's first open were measured, and every recorded run. The
numbers and their targets are in [Results](README.md#results).

<br>

## Launch to prompt loaded

**What is measured.** The time from the launch request to the agent running in the clone with
its prompt: a new process of the agent's program whose working directory is the clone, or one of
its worktrees (in the managed folder beside the clone, `.nilbox/worktrees/<clone>/`, or under the
clone's `.claude/worktrees/`, where Claude Code made them before).

**How.** `magex measure:launch` creates a throwaway clone whose `origin` is the placeholder
repository `acme-org/example-repo`, without fetching anything. It stores one pull request from an
outside contributor, so the session starts in plan mode (Codex: read-only), and launches it
without a worktree through the real launch service and iTerm2. It launches Claude Code by
default; `magex measure:launch agent=codex` launches Codex instead. A launch on an outside contributor's pull request
first checks its [sensitive files](../guide/sensitive-files.md) on GitHub; the placeholder's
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

<br>

## Scripts tab, first open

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
