# internal/pane

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/pane`](../../internal/pane)

`internal/pane/` drives Pane (runpane.com), a desktop app that hosts coding agents in terminal tabs, one
pane per git worktree. It speaks only to Pane's command-line tool, `runpane`, whose `--json` output is
the one stable surface: never HTTP, never Pane's socket, never its database. It is a building block that
knows no store or service (`TestPackageBoundaries`), and every process it starts goes through an
`execpath.Runner`.

The product's vendor is never named anywhere in the repository, so the app finds `Pane.app` by path and
starts it with `open -a <that path>`, never by its bundle ID.

## Finding Pane

- **`Locate(dirs...)`** looks for a `Pane.app` folder (a file of that name is ignored) in each folder in
  turn (`AppDirs(home)` gives `/Applications`, then `~/Applications`) and reads
  `CFBundleShortVersionString` from its `Contents/Info.plist` through `paths.ReadHead` (capped at 256 KiB)
  and a small walk of the XML, which reads only the top-level dictionary's key. A binary plist, a missing
  key, or a value that isn't a version fails with `ErrUnreadable`. With none found it fails with
  `ErrNotInstalled`.
- **The version gate.** `MinVersion` is `2.4.221`. An older Pane returns the `App` with a `TooOldError{Have}`
  (wrapping `ErrTooOld`) so the caller can word it.
- **`Shim(home)`** is `~/.pane/bin/runpane`, which Pane writes on every start and which must be a regular,
  executable file. Missing means `ErrNeverStarted`; anything else not runnable, `ErrNotInstalled`. The CLI
  bundle beside it is copied there at each start of Pane, so it is the version last started, not
  necessarily the one installed: `Info.plist` is the installed version.

## The environment

`Env(base)` drops every `PANE_*` variable (a leaked `PANE_PANEL_ID` would join new panes to another's
session) and sets `RUNPANE_TELEMETRY_DISABLED=1` and `DO_NOT_TRACK=1`, once each. `NewRunner(base)` is
the `execpath.Exec` a `Client` runs the shim with: that environment and output capped at `OutputLimit`
(4 MiB). The client holds the same cap itself, so any runner is held to it.

## The client

`Client{Run, Shim, ReadTimeout, WriteTimeout}` runs `<shim> <words...> --json`, with `--yes` before it on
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
unknown fields are ignored and only the fields read are required. `--agent` is passed only for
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

A cancelled context returns its own error, not a timeout.

## Tests

`runpane` is faked with `testutil.FakeTool` replaying the recordings in `testdata/` (each fixture's own
argv is the fake's `WantArgs`), and with `testutil.Runner` where a test needs no process: argv checks, and
the timeouts, which run in a `synctest` bubble because a real child process is not durably blocked.
`repos-list.json` is written by hand to the shape `repos list` is expected to have; no recording of that command was kept.
