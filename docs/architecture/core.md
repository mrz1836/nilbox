# internal/core

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/core`](../../internal/core)

`internal/core/` assembles the app and builds every service the window binds: settings,
profiles, prompts, launch defaults, inbox, review, issues, the profile pictures, launcher,
worktrees, notifications, app info, the API budget, sessions, integrations, script runs,
release, hooks, repository scripts, the Deps page ([internal/manifests](manifests.md)),
the mirror of the user's GitHub notifications, the
backup of the user's setup, the service status check, the first-run setup, the app's updates,
Autopilot's routines, [Describe it](describeit.md), and the Security tab's alerts
([internal/secalerts](secalerts/README.md), whose GitHub, repositories, settings, budget, the inbox's
pull requests, the sessions running, Autopilot, and notices `adapters_secalerts.go` adapts, which
also hands it the inbox's merges as a sink of `outcomesFanOut` and the shell its cards
for the menu bar's Security group, `ShellSecurity`). The last sink hands those merges to
[internal/catchup](catchup.md), which brings the repository's clones up to date.
Some building blocks are built once and handed to every service that needs them, so what they
hold is shared: the clone locks (`clonelock.Set`), the profile pictures (`avatars.Service`), and
the assignee Finder both sheets offer people to assign through (`assignees.Finder`, over the
People directory, adapted by `assigneesDirectory` in `adapters_assignees.go`), so a
repository's assignable users are read at most once at a time, whichever sheet asks.
Every `internal/*` package is plain Go, built and tested on Linux without CGO.

`paneAccess` (`adapters_pane.go`) is the registry's Pane host's launcher (`terminal.PaneLauncher`): it
reaches Pane through a `pane.Launcher` (its narrow `paneLauncher`), built by `newPane` over the
app's environment less the agent sessions' variables, the folders apps are installed in
(`Options.AppDirs`, which a test names, else `terminal.AppDirs`), and `Options.Runner` when one is
injected, which then runs every program of Pane's. `newPane` builds that one
`pane.Launcher`, with its `Starting` lock, for both it and Settings → Pane's bound `pane.Service`
(`Core.Pane`), so a turn-off never writes Pane's config while a launch starts Pane
([internal/pane](pane.md)). It reads `Add clones to
Pane` for each launch, runs `pane.Launcher.Open` under a lock per folder
(`withFolder`, keyed by the resolved folder, innermost: it takes no other lock and waits on nothing but
Pane, so a launch and the tidy-up after a removal of one folder never interleave). The lock is never waited for: what
finds it held fails at once with `folderBusyError`, worded "Pane is still opening the launch of
example-repo #7 (Claude · Review) in this folder…" (or "Pane is still archiving this worktree's old pane…"
for the tidy-up), and the tidy-up skips a busy folder. It is let go once
Pane answers, before the session is recorded, so a second launch is kept from opening beside the first by
the launcher's claim on the folder, which lasts until then ([internal/launcher](launcher.md)). It builds the tab's ref and the
notices (the clone added; a tab Pane didn't confirm), and words every Pane error (`paneWords`). It also
answers Autopilot's terminal readiness for Pane (`problem`, which words `pane.Launcher.Check`: too old,
an unreadable `Info.plist` or config, a login shell outside the list, Pane's `AGENTS.md` switch).

Its `ShowTab` is Show in terminal's way to Pane (`pane.Launcher.Show`), worded by `paneShowWords`
("That tab is gone from Pane: its pane was archived or the tab was closed.", and the rest about that tab,
ending "then try again", never pointing to another terminal). Its `OpenShell` is Open in terminal's
(`adapters_pane_shell.go`), while Pane is the launch terminal. The folder whose pane it opens in
(`paneFolders.place`) is the nearest one up with a `.git` (`gitTop`), whose clone, read through
`localrepos.CommonDir`, the repository locations hold: an app's worktree (`appWorktree`: one `worklog`
records, or under `worktrees.ManagedRoot`) is its own pane's, and any other folder of the clone, a
worktree a tool made included, opens in the clone's pane, so nothing is adopted that the tidy-up after a
removal never reaches. It opens as a launch opens (`pane.Launcher.Open` under that folder's lock and one `PaneBudget`,
the same refusals, Pane started, the clone added under Add clones to Pane, the pane listed, else the
folder's newest launch's ref restored, else adopted) with no agent, the tab "Shell" typing
`terminal.PaneShellCommand(dir)`, brought forward. A pane it adopts is named as a launch named it: an
item's worktree `<repo> #<n>` from its record, else from the newest session launched there
(`sessions.Ledger.NewestIn`), a repository launch's `<repo> · <prompt name>` from that session, the
clone `<repo>`, and its folders' names when nothing names it. A folder whose path holds a backslash
(which fish reads inside single quotes), and anything that refuses it, returns false with the reason; a
tab Pane didn't confirm, true with words. A clone it saves in Pane is logged and owed: the clone's next
launch says "Added {repo} to Pane…" (`owe`, `settle`). `paneFolders` (the repository locations' reader,
`worklog`, the sessions ledger) is set once the sessions are followed.

`PaneTidy` (`adapters_worktrees.go`, `Core.PaneTidy`) is the worktree service's `Removed`: it only
queues each removed folder, and its worker, which the desktop shell runs with its other workers, archives
the folders' adopted panes a batch at a time (`pane.Launcher.ListRunning` once a batch, then `ArchiveAt`),
each batch within 10 seconds, under each folder's lock, never starting Pane. It leaves a folder that is there
again or whose lock is held, tries a pane kept for a busy agent again later, and logs what Pane refused or
failed ([internal/pane](pane.md#after-a-removal)).

The terminal reaches the services through two adapters over the launcher's one registry.
`terminalRuns` (`adapters_runs.go`) writes a followed run's script into the launch folder and
opens it through `launcher.CommandOpener`, whose launcher holds the folders apps are installed in
(`terminal.AppDirs`, which core computes once for the terminals, Pane, the setup, and readiness), which
say whether the runs terminal is installed (the runs terminal, not the launch terminal, when the
latter hosts launches), and its `OpenFolder`, which every page's Open in
terminal goes through (the runs', Hooks', and Release's directly, the Worktrees view's and Deps'
through `worktreeTerminal`), first offers the folder to its `host` (`shellHost`, `paneAccess.OpenShell`),
which takes it while Pane is the launch terminal and can; one it can't take goes to the runs terminal
silently, its reason logged. There it tries `CommandOpener.OpenFolder` first, so a terminal that opens a
folder itself (Warp) gets no script, and writes and opens the script that changes into the
folder and starts the login shell only when it can't. Its `OpenRun` reports the terminal a run
opened in, which the run records, and its `FocusRun`, the runs' `TabFocuser`, brings a run's tab
forward through `CommandOpener.Focus` in that terminal and words what it says: no such tab, no
Warp focus link, and a terminal that can't show a tab. `terminalFocuser` (`adapters_sessions.go`)
builds the `terminal.Tab` for the sessions' `Focuser`, with the session's ref, focuses in Pane when
the agent's process carries `PANE_PANEL_ID`, else in the terminal its `TERM_PROGRAM` names (each read
with its `env`, `procs.EnvOf`, at the click, and nothing read with no PID), the session's recorded
one when neither names one, and words its errors: no such tab, no Warp focus link (naming Warp
v0.2026.05.27), no Pane tab known ("Couldn't tell which Pane tab runs this session."), and a terminal
that can't show a tab. See [internal/launcher](launcher.md).

`Options.Samples` (`samples.go`) has the app run on sample data, offline, as a build from
source's inspector sets it for a sandbox made with sample sizes ([internal/devtools](devtools.md#sample-mode)),
and no release can (`internal/repoguard`): `githubSources` hands the inbox the samples' made-up
GitHub and token, and the profile pictures the samples' own, and gives the one GitHub client every
other service shares an HTTP client that refuses every request before it leaves the machine
(`github.Offline`, whose `ErrOffline` the window words as a run on sample data, not as GitHub
down), so the sheets, the notifications, the status pages, and the budget fail on this Mac rather
than ask GitHub about made-up items, or send it the user's token.
