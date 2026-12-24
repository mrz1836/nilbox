# internal/pane

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/pane`](../../internal/pane) · Guide: [Pane](../guide/pane.md)

`internal/pane/` drives Pane (runpane.com), a desktop app that hosts coding agents in terminal tabs, one
pane per git worktree. It speaks only to Pane's command-line tool, `runpane`, whose `--json` output is
the one stable surface: never HTTP, never Pane's socket, never its database. It is a building block that
knows no store or service (`TestPackageBoundaries`), and every process it starts goes through an
`execpath.Runner`.

The product's vendor is never named anywhere in the repository, so the app finds `Pane.app` by path and
starts it with `open -a <that path>`, never by its bundle ID.

## Finding Pane

- **`Locate(dirs...)`** looks for a `Pane.app` folder (a file of that name is ignored) in each folder in
  turn (core passes `terminal.AppDirs(home)`: `/Applications`, then `~/Applications`) and reads
  `CFBundleShortVersionString` from its `Contents/Info.plist` through `paths.ReadHead` (capped at 256 KiB)
  and a small walk of the XML, which reads only the top-level dictionary's key. A binary plist, a missing
  key, or a value that isn't a version fails with `ErrUnreadable`. With none found it fails with
  `ErrNotInstalled`. `App.Raw` is the version as written, for the window.
- **The version gate.** `MinVersion` is `2.4.221`. An older Pane returns the `App` with a `TooOldError{Have}`
  (wrapping `ErrTooOld`) so the caller can word it.
- **`Shim(home)`** is `~/.pane/bin/runpane`, which Pane writes on every start and which must be a regular,
  executable file. Missing means `ErrNeverStarted`; anything else not runnable, `ErrNotInstalled`. The CLI
  bundle beside it is copied there at each start of Pane, so it is the version last started, not
  necessarily the one installed: `Info.plist` is the installed version.

## The environment

The client applies the shim's environment itself, whatever runner it is given (the app's own, or one a
test or a measurement injects): it runs `/usr/bin/env -u <each PANE_* variable of Env>
RUNPANE_TELEMETRY_DISABLED=1 DO_NOT_TRACK=1 <shim> <words...> --json` (`shimArgs`), so a leaked
`PANE_PANEL_ID`, from the app started inside a Pane tab, never joins new panes to another's session, and
Pane's tracking is off. Only the variables' names reach the arguments, never a value. `NewRunner(env)` is
the default runner: `env` as the whole environment and output capped at `OutputLimit` (4 MiB). The client
holds the same cap itself, so any runner is held to it. An exit of 127 or 126 (env, or the shim, found
nothing to run, or nothing it could) is `ErrNotInstalled`.

## The client

`Client{Run, Shim, ReadTimeout, WriteTimeout}` runs `<shim> <words...> --json` (through env, above), with `--yes` before it on
every call that changes anything (the CLI checks `--yes` on the client alone). Reads time out at 15
seconds and writes at 60 (`DefaultReadTimeout`, `DefaultWriteTimeout`).

| Method | Command |
|---|---|
| `Repos` | `repos list` |
| `AddRepo(path)` | `repos add --path`; the bool is `created` |
| `Panes(repoID)` | `panes list [--repo]`; 0 is every repository. Archived panes are never listed |
| `Adopt` | `panes adopt ... --no-pinned --launch --source user`, with `--focus` or `--no-focus` |
| `AddTab` | `panels create ... --source user`, with `--focus` or `--no-focus` |
| `Restore` | `panes restore` |
| `OpenPage` | `panels open --url ... --tab --no-focus --source user` |
| `Archive` | `panes archive --source user`, never `--remove-worktree` or `--force` |
| `FocusTab` | `panes focus --source user`, with `--panel` when given |

Each command's own result is decoded (they differ: `repos add` is `{ok, created, repo}`, `panes adopt`
`{ok, repo, items[]}`, `panels create` `{ok, paneId, panelId}`, `panes restore` just `{"ok":true}`), leniently:
unknown fields are ignored and only the fields read are required (a repository needs an ID above 0 and a
folder, else `ErrUnreadable`). `--agent` is passed only for
`agent.Claude` and `agent.Codex`, as `string(id)`.

**IDs.** `ValidID` holds a pane or panel ID to the shape of a `pane://` link's (`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`).
Every ID the client reads from Pane is checked (a wrong one is `ErrUnreadable`), and every ID a method is
handed is too, before anything runs (`ErrBadID`).

**Paths.** Pane reports resolved paths (`/private/tmp/...` for `/tmp/...`), so a caller compares resolved
ones.

## Errors

The answer, not the exit status, is the contract: an `{ok:true}` after a non-zero exit is believed.

| Error | When |
|---|---|
| `ErrNotRunning` | code `ERR_RUNPANE_DAEMON_CONNECT_FAILED`, or code `ENOENT` with a message naming the Pane daemon (a quit Pane answers `ENOENT`, in one of two texts) |
| `ErrNotResponding` | `ERR_RUNPANE_DAEMON_TIMEOUT` or `ERR_RUNPANE_DAEMON_CLOSED`, the client's own timeout, or a run killed by a signal. After a write it means **unconfirmed**: killing the CLI doesn't stop Pane finishing |
| `RefusedError{Code, Message}` | any other `{ok:false}`: at the top, in an adopt's item (the top `ok` is every item's), or an archive's `blocked` (code `agent-busy`, `unsent-input`). `panes restore` of an unarchived pane has no code |
| `HeldError{PaneID}` | an adopt refused because a pane, archived or not, holds the folder; wraps `RefusedError`. The ID is read only from `already registered by pane "..." (<id>)`, and only when it passes `ValidID`, else empty |
| `ErrUnreadable` | invalid JSON, no `ok`, an answer of the wrong shape, over the cap, or `ERR_RUNPANE_RESULT_UNREADABLE` (the CLI and the app disagree on a shape) |
| `ErrNotInstalled` | the shim exits 127 (Pane moved, no Node), or can't be started |

A cancelled context returns its own error, not a timeout. Two more come from starting and showing:
`ErrDidNotStart` (Pane did not answer within 20 seconds, or `open` failed) and `ErrTabGone` (below).

## Starting Pane, and bringing it forward

`Client` also carries `Env` (the app's environment).

- **`Start(ctx, app, background)`** runs `/usr/bin/env -i HOME=… PATH=… USER=… LOGNAME=… TMPDIR=… SHELL=…
  /usr/bin/open [-g] --env DO_NOT_TRACK=1 --env RUNPANE_TELEMETRY_DISABLED=1 -a <Pane.app>`, then asks `Repos` every
  250 ms, for up to 20 s, until Pane answers (the wait is on the real clock, `clock.Sleep` and a context
  timeout, so no clock the caller holds can end it at once or never; a test runs it in a `synctest`
  bubble). `-g` (do not bring it forward) is for a routine's launch.
  **The environment is scrubbed on purpose:** `open` hands its caller's whole environment to a Pane it
  starts, so every Pane tab would carry the app's API keys and agents' config folders. Only the six
  variables above, when set, go through, `SHELL` only when it names a regular file, as `LoginShell` takes
  it (`envShell`): so Pane types into the shell the launch checked, and, with none, falls back to the
  account's, as the check does. On the first start of all it also waits for the shim to appear,
  and never runs it before. It runs through the client's runner, never a shell.
- **`Running`** is `Repos` answering: enough to decide to start Pane, not enough to write its config.
- **`Quit(ctx)`** is the stricter question before writing Pane's config: `Repos` fails with
  `ErrNotRunning`, or with `ErrNotInstalled` because the CLI itself is gone (`~/.pane/bin` removed), not a
  timeout, a closed connection, or an unreadable answer, **and** no process anywhere runs a program ending
  in `/Contents/MacOS/Pane` (`ps -Ao comm`, read only), so another copy of the app counts as running. A
  `ps` that fails reads as "not sure".
- **`Show(ctx, app, paneID, panelID)`** runs `FocusTab`, then `open -a <Pane.app>` (the same scrubbed form,
  without `-g`), because `panels create` never raises the window and Pane's own `focus()` may not be allowed
  to. Pane refusing the selection because the tab or its pane is gone is `ErrTabGone`, and Pane is not
  raised: `ERR_DAEMON_REQUEST_FAILED` saying the pane "is archived and cannot be focused" and
  `ERR_RUNPANE_PANE_NOT_FOUND` (both recorded), `ERR_RUNPANE_PANEL_NOT_FOUND`, "No Pane panel found with id
  …", for a tab closed in a pane still there (from Pane 2.4.279's bundle, `resolvePanel`'s `panelNotFound`;
  `panes-focus-panel-gone.json` is written by hand), and any refusal saying the tab "does not belong to
  Pane". Any other refusal is returned as it came. Both IDs must pass `ValidID` first.
- **`Launcher.Show(ctx, paneID, panelID)`** is Show in terminal's: after `ValidID` and `Locate` (not
  installed, too old), it starts a Pane that isn't running in the background (the user asked to see the
  tab, so only a tab Pane selects brings it forward), then runs `Client.Show`. The login shell and the
  config aren't checked: nothing is typed. Core's `paneAccess.ShowTab` words its errors ("That tab is gone
  from Pane: its pane was archived or the tab was closed.", and the rest about that tab, ending "then try
  again", never sending the user to another terminal, which can't show it).

## The shell Pane types into

`LoginShell(ctx, env, run)` finds the shell as Pane does: `$SHELL` from `env` when that file exists (even if
`/etc/shells` does not list it), else `dscl . -read /Users/<user> UserShell`, which gets 3 seconds. It is not the app's shell
reader, which falls back to zsh for a shell missing from `/etc/shells` and so could pass nu off as zsh.
`ShellSupported(path)` is true for sh, bash, zsh, ksh, dash, and fish, by base name.

## Pane's config

- **`ReadSettings(home)`** reads `~/.pane/config.json` (never a link or other non-regular file, at most 1 MiB,
  through `paths.ReadHead`) into `Settings`: `analytics.enabled`, `gitAttributionEnabled`,
  `enableCommitFooter`, `notify.enabled`, `agentContext.managedAgentsMd`, `autoPauseEnabled`,
  `autoPauseAfterHours`, `resumePausedOnOpen`, and `usePtyHost`, each with Pane's default when absent or of
  the wrong type. It reads those keys and returns, keeps, and logs nothing else: the file also holds an
  install ID and the user's git identity. A missing file is `ErrNeverStarted`; anything unreadable,
  `ErrUnreadable`. `Defaults()` are Pane's own values, which a first start applies.
- **`TurnOff(home, switches...)`** sets `analytics.enabled` (`SwitchAnalytics`), or `gitAttributionEnabled`
  with `enableCommitFooter` (`SwitchAttribution`), to `false` and changes nothing else. It decodes the file into
  a map with `UseNumber`, so every other key and value is kept and numbers keep the text they were written
  in (`1.0`, `1e3`, a 20-digit integer); non-ASCII text is kept as is. The layout is **not** kept: when it
  writes, keys come out sorted and indented by two spaces. It writes nothing when the switches are already
  off or none is named. Otherwise it writes a temporary file beside the config and renames it into place,
  so a failed write leaves the old file whole and no temporary file behind; the file keeps its mode, never
  wider than 0600. It refuses a file that is not exactly one JSON object, or whose `analytics` is neither an
  object nor `null` (`ErrAnalyticsShape`). A `null` analytics, which `ReadSettings` reads as Pane's default (on), becomes an object
  that says off, so the two agree afterwards. Nothing here ever turns a setting on. **The caller refuses
  unless `Quit` is true**: while Pane runs it rewrites its own file.

## Settings → Pane

`Service` (`NewService(Launcher)`) is the bound service behind Settings → Launching's Pane block, built by
core over the very `Launcher` a launch opens with (`newPane`), and bound with `boundOptions`.

- **`Status`** reads Pane as it is now, into `Status`: `Installed`, `TooOld`, and `Version` (`Locate`,
  `App.Raw`); `Running` and `NotAnswering`, asked only of a Pane new enough whose shim is there (a Pane too
  old is never asked, as a launch never asks it), with a 3-second read: `Repos` answering is running, and a
  failure `Quit` doesn't read as quit (a timeout, a closed connection, an unreadable answer, or a Pane
  process its CLI can't reach) is running without answering; `Known` and the switches of `ReadSettings`
  (`Defaults()` and `Known` false before Pane's first start; `ConfigError`'s words and every switch off for
  a config it can't read, which tell the user to repair it, never to remove it: Pane would start over with
  analytics on); and `Shell` and `ShellSupported` (`LoginShell`, `ShellSupported`). Only an `Info.plist` it
  can't read is an error, worded for the window.
- **`TurnOffAnalytics`** and **`TurnOffAttribution`** (both `gitAttributionEnabled` and
  `enableCommitFooter`) refuse, each worded, for a Pane not installed (a config it left behind needs no
  change), for the analytics of a Pane too old ("Update Pane first: before 2.4.221 Pane can turn its
  analytics back on by itself."), while a launch starts Pane (`ErrStarting`), and unless `Quit` is true
  ("Quit Pane first: it rewrites its settings while it runs. Or turn this off in Pane → Settings →
  Privacy", or Worktrees & Git, `ErrRunning`). Then `TurnOff`, and the fresh `Status`. A failed write, an
  analytics setting that isn't an object, a config it can't read, and no config yet are each worded. One
  turn-off runs at a time (`mu`).
- **`Launcher.Starting`** is one mutex every copy of the launcher shares (core makes it): a launch holds it
  while it starts Pane (`open` and the wait for an answer), and a turn-off holds it from `Quit` to the
  rename, taking it with `TryLock`, never waiting: a launch starting Pane refuses the turn-off at once
  ("Pane is starting for a launch. Try again in a moment."). So the config is never written while a
  starting Pane reads it.

## Opening a launch

`Launcher{Run, Env, Home, Dirs, Log, Starting}.Open(ctx, Launch, Options{AddClones, Folder})` returns a `Result`
(`PaneID`, `PanelID`, `CloneAdded`, `Unconfirmed`). In order:

1. **Refusals before Pane is asked anything** (`Launcher.Check`, which readiness asks alone): `Locate`
   (not installed, too old, an unreadable `Info.plist`); the login shell (`ShellError`, wrapping
   `ErrShellNotSupported`); Pane's config (`ErrConfigUnreadable`) and its `AGENTS.md` switch
   (`ErrRepoAgentsMd`, every time, the clone saved or not; a Pane never opened has no config and no
   switch).
2. **Pane running:** `Repos`; when Pane isn't (or its shim is missing) `Start`, in the background
   unless `Focus`, holding `Starting`, then `Repos` again.
3. **The clone**, matched by `paths.Same`; missing it is `AddRepo` (`CloneAdded` only when Pane says
   `created`) or, with `AddClones` off, `CloneError` (`ErrCloneNotInPane`).
4. **The pane**, on the resolved folder: a listed pane; else `KnownPane` restored (a refused restore is
   logged and falls through); else `Adopt` (`--folder`, `--no-pinned`); else the holder an adopt's
   refusal names, taken as listed or restored (an unreadable ID or a refused restore is
   `ErrArchivedHolder`). Then `AddTab`, except for an adopt, which opens the first tab.
5. **Afterwards:** with `Focus`, `Show` (a failure is logged); with `Page` and a pane just adopted,
   `OpenPage` (a failure is logged).

**Unconfirmed.** Once the call that creates the tab (adopt, or a new tab) has reached Pane, Pane may open
the tab whatever its answer says, so every error of that call is `Unconfirmed` with no IDs, never a failed
launch: Pane not answering in time, the budget or the caller's context ending during the call, an answer
this build can't read (`ERR_RUNPANE_RESULT_UNREADABLE`, not JSON, no item, over the cap) or whose IDs fail
`ValidID`. Only an error that proves no tab opened fails it (`openedNone`): a refusal (`RefusedError`), or
a request that never reached Pane (`ErrNotRunning`, `ErrNotInstalled`, `ErrBadID`). Every error before
the creating call stays a failure: a timed-out restore, of a known pane or an archived holder, is
`ErrNotResponding`, and a budget or a context that ends before the call is sent sends nothing.

Core gives the whole open one budget (`terminal.PaneBudget`, 90 s) as a context deadline, covering
starting Pane and every call. Three times fit together: the budget ends before the deadline written into
the launch's script (`terminal.RunOnceDeadline`, 120 s from its writing), so a launch reported as opened
is a script that can still start; and the launch records that deadline with its session (`start_by`), so
Claude Code's and Codex's followers, whose own grace after a launch is 90 s and 60 s, count the session as
starting until 20 s past it ([internal/sessions](sessions.md)). A config file it can't read is
`ErrConfigUnreadable` and an `Info.plist` it can't read is `ErrAppUnreadable` (each also `ErrUnreadable`),
so they are worded as what they are. When the clone was saved and a later step fails, `Result.CloneAdded`
is still set.

The command typed is `Launch.Command`, built by the terminal driver (`terminal.PaneCommand`); this package
knows no terminal. Core's `paneAccess` ([core](core.md)) is what calls it: it runs each launch under a
lock per resolved folder (a launch and a tidy-up of one folder never interleave), which refuses at once,
never queues, what finds it held, naming the launch holding it (a second launch is held back before
that, by the launcher's claim on the folder); puts the pane half of
`Launch.Known` in `KnownPane`; writes the tab's ref (`terminal.PaneRef`); words every error here for the
window (not installed, too old, did not start, the clone missing, a refusal, unreadable, the `AGENTS.md`
switch, an unsupported shell, an archived holder, not answering, a launch stopped before its tab was asked
for, a folder still opening another launch), wrapping in `terminal.ErrHostUnavailable` those that hold for
every launch until something outside the app changes (`hostWide`: not the clone, a refusal, an archived
holder, a busy folder, or a stop), at which several resumed at once stop; and adds the notices: "Added
{repo} to Pane…" when the clone was saved, and the one for a tab Pane didn't confirm. Open in terminal, with Pane the launch terminal, is an
`Open` too (`paneAccess.OpenShell`): a `Launch` with no agent, the tab "Shell", `Focus`, and the command
`terminal.PaneShellCommand(dir)` (`cd -- '<dir>'`), on the app's own worktree that holds the folder, else its
clone, under the same lock, and a pane it adopts named as a launch names it; whatever refuses it sends the
folder to the runs terminal ([core](core.md)).

## After a removal

Once the app removes a worktree, its pane is archived, so Pane keeps no pane of a folder that is gone, and
the item's next launch brings that same pane back.

- **`Launcher.ListRunning(ctx)`** is `Panes(0)`, every repository's panes in one call, and never starts
  Pane: one not installed, too old, never started (`ErrNeverStarted`), or not running (`ErrNotRunning`) is
  asked nothing more. **`Launcher.ArchiveAt(ctx, panes, dir)`** archives each of those panes at `dir`,
  compared resolved (`paths.Same`), that Pane adopted (ownership `external`), and returns their IDs; a pane
  Pane made itself and a pane of any other folder (the clone, a subfolder) are left. `Archive` keeps an
  adopted pane's folder, and is never forced or told to remove a worktree. A refusal (`agent-busy`, also
  `ErrAgentBusy`, which Pane answers for a minute or two after an agent exits, or `unsent-input`, a tab's
  words not yet sent, which stay the user's) or a failure leaves that pane, its error joined into the one
  returned.
- **Core's `PaneTidy`** (`adapters_worktrees.go`) is the worktree service's `Removed`
  ([internal/worktrees](worktrees/README.md)), told of each worktree a removal took once the removal has let go of
  `act` and the clone's lock. It only queues the folder (256 at most; past that a folder's pane is left,
  which is logged), so no removal, bulk call, sweep, or failed launch's discard waits on Pane, and a caller
  giving up cancels nothing. Its worker (`Run`), which the desktop shell runs with its other workers, takes
  a batch at a time: every folder queued by then and every retry due, each once. A batch gets 10 seconds
  (`tidyBatch`) for one `ListRunning`, asked only when a folder is still gone, and its archives.
- **What it leaves.** A folder there again, as a launch on the item makes it before it opens in Pane, is
  left with Pane asked nothing (checked before the listing, and again under the folder's lock): that pane may
  run the new launch's agent, and an archive stops every agent in a pane. So is a folder whose lock something
  else holds (`withFolder`, never waited for); the log names the holder: a launch, Open in terminal's shell
  tab, or another tidy-up. A pane Pane keeps for a busy agent is tried again 150 seconds later
  (`tidyRetryAfter`), every check made again, twice at most (`tidyRetries`); any other refusal or failure
  leaves it. What it archived, and why it left a pane, is logged; the removal is done whatever Pane answers.
- **The app's quit** cancels the worker's context, which ends the batch under way (logged at Debug, as
  the quit, not a failure), and the shell waits for it before the database closes; what is still queued is
  left.
- **A launch that meets the tidy-up** holding its folder's lock is refused at once: "Pane is still archiving
  this worktree's old pane. Launch again in a few seconds."
- **The next launch.** A pane left because Pane wasn't running is still listed, and the launch adds its tab
  there; an archived one is restored by the ref the item's last launch recorded (`KnownPane`, step 4 of
  [Opening a launch](#opening-a-launch)), so archiving never strands a folder.

## Tests

`runpane` is faked with `testutil.FakeTool` replaying the recordings in `testdata/` (each fixture's own
argv is the fake's `WantArgs`), and with `testutil.Runner` where a test needs no process: argv checks, and
the timeouts, which run in a `synctest` bubble because a real child process is not durably blocked.
`repos-list.json` is written by hand to the shape `repos list` is expected to have; no recording of that command was kept.
`panes-focus-panel-gone.json` is written by hand too, from Pane's bundle, and says so in its `source`, and so is
`panes-archive-unsent-input.json`, the recorded `agent-busy` refusal's shape with the `unsent-input` code and no
message, since Pane's own words for it were never recorded.
