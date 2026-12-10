# internal/sessions

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/sessions`](../../internal/sessions) · Guide: [Following a session](../guide/following-a-session.md)

`internal/sessions/` follows the agent sessions launches start. It owns `agent_sessions`, the ledger
the launcher records each launch in (through its `SessionLedger`) under an ID minted before the
launch, which Claude takes as `--session-id`. A `Watcher` (a desktop worker) reconciles what each
agent reports into it and emits `event.SessionsUpdated`; one `Observer` per agent turns the agent's
own shapes into one `State`: `observe/claude` runs `claude agents --json` and reads the transcript
tail, and `observe/codex` talks to Codex's app-server daemon over `codex app-server proxy` with a
read-only JSON-RPC client (its `Allowed` methods only, over a WebSocket it speaks itself, since only
`internal/github` speaks HTTP), falling back to the rollout files when no daemon answers, as for
a profile's own Codex home whose launches all passed config overrides, so none started one: the
first line of each links a session to its thread, and the rest, followed as it grows (`follow.go`:
its last 4 MB the first time, at most 4 MB a poll, lines over 1 MB passed over, through
`paths.OpenRegular`), tells its latest turn's `task_started`, `task_complete`, or `turn_aborted`,
the agent's last message, and each command's `item_completed`, which reads as Working or Idle with
`OutsideServer`, as a thread the daemon doesn't host does. Each observer degrades to
`StateUnknown` rather than guess, and a session's process says whether it still runs. Following
never sends a session anything, and nothing here reaches the network.

A session that stops working (idle, waiting on the user, ended, or failed) hands its item to the
inbox's `Rereads` (a desktop worker, through the `Rereader` interface core wires), which reads it
again, one GraphQL point each, one item at a time. A session still working hands it over too once
its agent finishes a command that changes GitHub (`Observation.Acted`, from `fence.ChangesGitHub`):
the Claude observer follows each listed session's transcript from where it last read it
(`commandScan`, `commands.go`: only what the file gained, from its last 4 MB the first time, at most
4 MB a poll, lines over 1 MB passed over, after the `Lstat` that refuses a link and through
`paths.OpenRegular`), noting a Bash `tool_use` stamped at or after the launch that isn't
`run_in_background`, and telling it once its `tool_result` arrives without `is_error`; the Codex
observer weighs the `commandExecution` items of the turn it reads anyway (`status` completed,
`exitCode` 0, each once by turn and ID, none from its first read, which ran before the session was
followed). The Watcher reads `Acted` from the observations as made, before `Apply` drops one that
changes nothing, and throttles per item (`heedActed`, `ActedGap`, 30 s): the first at once, any more
within the gap once at its end, and a session that stops working drops one waiting, since its own
read covers it. A background run's session is its run's to report (`Ledger.RunState`), never an
observer's, so it gets only the read as it stops working.

A single-item read (`RefreshItem`, the checks follower, the review sheet's `ReadPull`) takes a pull
request out of Review requested once GitHub no longer asks the user, by name or through a team, and
an item out of the assigned list once it is no longer assigned to them, as the issue sheet's
`ReadIssue` does too, stamped like the inbox's own edits (`review_left_at`, `assign_left_at`), so a
lagging search keeps it out until it moves, and `RefreshItem` and `ReadPull` read the user's own
verdict with it at no extra point, so an approval or a request for changes the agent left with gh
reaches the card at once and is told once as the user's review (see [internal/inbox](inbox/README.md)).

`LastWords` reads a session's whole last message from the agent's own files, on demand, for the
review sheet, cut to `MaxWordsRunes` (marked `Partial`, as the ledger's start is when the files
can't be read); `WholeWords`, a function rather than a method, so the window never binds it,
reads it never cut, for the fix passes' follower, which parses the list in it; and
`WholeWordsHolding` reads, as whole, the newest message that holds a line alone (`Holds`), for a
batch of security fixes' checklist, which its agent may follow with more words: a
`HoldingReader` (Claude Code's and Codex's, from the same 4 MB tail of the transcript or
rollout file) finds it, else it falls back to `WholeWords`. `Usage` reads its
token counts, for the sessions panel (a `UsageReader` per agent:
Claude Code's transcript, each assistant message's usage once, read incrementally to 64 MB; Codex's
last rollout token count; a background run's session its run's own, through `RunTokens`, which core
adapts over Autopilot's ledger), never the network.

Each record keeps what its launch reported (the permissions it started with, what it did to the
item's worktree, and what it worked around), which the card's sessions panel shows in place of a
line on the row after the launch, and what came of its item on GitHub while it ran (`GitHubEvent`:
approved, changes requested, merged, or closed, with the review's commit and GitHub's time;
migration `0102_runs_and_caches`). That comes from the inbox's outcomes, never a request: core's
`sessionOutcomes`, the third sink of `outcomesFanOut`, late-bound once the sessions are followed,
turns each `inbox.Outcome` whose `GitHubFact` says a decided review, a merge, or a close into a
`GitHubNote` for `Ledger.NoteGitHub` (Go-only), which records it (`NoteGitHubEvent`) on the item's
sessions that ran at its time, launched by then and not ended before, give or take `noteSkew` (10
s), keeping a later event over an earlier one, and emits `event.SessionsUpdated` once when any
changed.

The bound `Focus` (Show in terminal) brings a session's tab forward, for a session with a PID
that runs, or one whose tab a terminal that hosts launches keeps (`keptTab`: a `TerminalRef`,
which only Pane's launches record, and no background run), and never a background run's
(`Session.CanFocus` is `(Live && PID > 0 || keptTab) && RunID == 0`). For a running session
whose process is known it reads the tty of that process first (`TTY`, `ps -o tty=`), which
proves the session runs in a terminal, then hands its `Focuser` (core's `terminalFocuser` over
the terminal registry) the terminal the session's record names, that tty, the PID, and its ref:
`Focus(ctx, terminal, tty, pid, ref)`. A kept tab is shown by its ref alone (no tty, PID 0, no
check of either) when the process can't tell: just launched, before the PID is known, when its
tty can't be read, and once it has ended, since Pane keeps the tab with the agent's last screen.
The record's terminal is only the likeliest: a session the user resumed themselves (below)
carries the record of the one it resumed, and they may have resumed it in another terminal. So
`terminalFocuser` reads, at the click, the PID's environment (through its `env`, `procs.EnvOf` as
core wires it): `PANE_PANEL_ID` (`terminal.PanePanelEnv`) set means Pane, whatever else, since a
Pane started from another terminal hands that one's `TERM_PROGRAM` on; else `TERM_PROGRAM`
(`terminal.TermProgramEnv`) names the terminal (`terminal.FromTermProgram`: `iTerm.app`,
`WarpTerminal`, `Apple_Terminal`, matched exactly); else the record's, as for a variable that
can't be read or names anything else, as tmux's own. With no PID it reads nothing, and it keeps
and logs nothing of what it read. iTerm2 and Terminal.app find the tab by its tty, Warp by the
focus link in the PID's environment, `WARP_FOCUS_URL`, and Pane by the pane and tab IDs there or
else the ref (see [internal/launcher](launcher.md)); core words each failure for the window,
Warp's `ErrNoFocusLink` naming the version that can, so a session launched in Warp and resumed in
iTerm2 is iTerm2's to find, never told to update Warp.

`List` names, on each session, the session that has not ended and carries its conversation on
(`Session.CarriedBy`, the newest such, by `AgentSessionID`; `shown`): one resumed from it, from the
app or outside it, or a background run's Take over. A session carried on is never `CanResume`, and
the window offers no Take over for a background run's that is (the session panel and Autopilot's
run view, which find the carrier among the item's sessions), but Show in terminal for the carrier
in its place, once its `CanFocus`. A session read alone (`Running`, `Waiting`) carries `""`.

The `Watcher` follows a session the user resumed themselves (`claude --resume <id>`, within
`ReviveWindow` of its end) as a new record resumed from the ended one (`reviveOne`): a copy of it
under a new ID, with no prompt, no PID, no `TerminalRef`, and `RunID` 0, since the user resumed it in a terminal
even when the ended one was a background run's, so the Watcher follows it from then on and
`CanFocus` holds once its PID is known. Its `Terminal` is the ended one's, which Show in terminal
checks against its process's `PANE_PANEL_ID` and `TERM_PROGRAM` as above.

A record also carries a `TerminalRef` (`agent_sessions.terminal_ref`, migration `0132`): where the
launch's tab is in a terminal that hosts launches (Pane), `"<pane ID>/<tab ID>"`, written once by the
launch (`StartedSession.TerminalRef`); `""` for any other terminal, for a tab the host never confirmed,
for a revived session (it may run in another terminal, so `reviveOne` is no longer a plain copy), and
for every session recorded before. This package reads only whether it is set (`keptTab`, above) and
hands it to its `Focuser`: core builds and parses its form (`terminal.PaneRef`, `ParsePaneRef`), and
the launcher and Open in terminal read it back through `TabRefs`. The bound `Session` does not carry
it. `Ledger.NewestIn(dir)` (the `NewestSessionIn` query) returns the newest session launched in a
folder, in any terminal, by which Open in terminal names a pane it makes there as that launch named its
own. `Ledger.NewestTerminalRef(dir, terminal)` (the `NewestTerminalRef`
query) returns the newest non-empty ref recorded for a session launched in that terminal in that folder,
which a launch passes the host as `Known` to find the folder's pane again.

Such a launch's record carries `StartBy` too (`agent_sessions.start_by`, migration `0133`, NULL for
any other launch and for every session recorded before): the deadline written into its script
(`StartedSession.StartBy`), up to which the script may still start the agent, since the host types it
only once the tab is open, maybe long after `LaunchedAt`. Both observers ask `Record.Starting(now,
Grace)` before taking a session no agent has shown for one that never started: it is still starting
within the observer's `Grace` of `LaunchedAt` (Claude 90 s, Codex 60 s), or until `StartMargin` (20 s)
past `StartBy`, whichever ends later. `LaunchedAt` stays the floor that links a session to its agent
(Codex's thread made no earlier than 5 s before it, Claude's commands stamped after it). A revived
session has no `StartBy`, and the bound `Session` does not carry it.

`Ledger.ResumedBy` (the `GetResumedBy` query) names the
newest session that resumed one, by the app's Resume or the Watcher's revival alike, so a [fix
pass](fixes.md) is followed through it.

Every `event.SessionsUpdated` the Watcher, the Ledger, and the Service emit goes through core's
`sessionsHeard` sink, which also wakes the fix passes' follower and tells the Security tab's sweeper
that the sessions changed.

`ShowFolder` shows a session's folder in Finder through core's `open -R` Revealer. The bound
`Forget` deletes an ended session's record on the user's click (the panel's ×), refusing one still
running (`ErrLive`; failed and unknown count as running) and counting one already gone as done, and
emits `event.SessionsUpdated`; the prune is otherwise the only thing that deletes a session.

## Sessions that ended together

A terminal that quits, a pane Pane pauses, or a window closed ends every session in it at once,
and Pane's own resume can't carry one of the app's on, so `Together` (`together.go`, not bound:
the window reaches it through [internal/endedtogether](endedtogether.md), the menu bar through
core's `ShellSessions`) names them for one click. `EndedTogether` reads, from the ledger alone,
the sessions on an item in the user's terminal (no repository's launch's, no background run's)
that ended within `ReviveWindow` (`Store.EndedItems`, the `EndedItemSessions` query), resumable or
not, drops those that ended in the second the user dismissed or before, and takes the newest burst
(`newestBurst`): the first group of two or more, the last to end first, whose ends all lie within
`BurstGap` (2 minutes) of the group's last one, so no chain grows past it and a session that ended
alone since hides none. Of the burst it returns, never nil, only those that can still be resumed
(`Store.ResumableEnded`, the `ResumableEnded` query: the agent named the conversation, the newest
session of its `dir`, and no session that hasn't ended in that folder or carrying the conversation
on anywhere, as `CanResume` holds of the window's list), the last to end first. So resuming the
newest burst leaves none, never an older burst in its place, one left for the user (a hold) keeps
it shown, and an unnamed session that ended with them counts toward the burst but is never
offered. It returns `[]` while sessions aren't followed. `Dismiss(endedAt)` takes the burst's
newest end as the window got it (`Session.EndedAt`, to the second; `ErrInvalidEnd` otherwise),
keeps it in memory (`dismissed`, which only moves forward), and emits `event.SessionsUpdated` for
the window and the menu bar; only a newer burst of its own brings the line back. No prefs key holds
it, so after a restart a dismissed burst may show again until it is a day old. Resuming them is
the launcher's `ResumeMany` ([internal/launcher](launcher.md)).

## A repository's sessions

A repository's launch (the Deps page's Upgrade) records its session with no item: kind `''`, number
0, item 0, and the worktree its launch made, never `''`, its title the prompt's name and its URL the
repository's page, which the table's wider checks take (`0112_repo_sessions`: `(kind = '') = (number
= 0)`, and `kind <> '' OR (item_id = 0 AND worktree <> '')`). `Record.valid` takes either an item's
record (a kind and a positive number) or such a one (`validSubject`), so the launch's record is
stored rather than dropped with a log line. `Record.IsRepo` and `Session.IsRepo` tell one. It is
followed as any session is, found running in its worktree for a later launch's hold, but offers no
resume (`CanResume` false: the launcher resumes a session on its item), hands the inbox's rereads
nothing whatever its agent did on GitHub, gets no `GitHubEvent` (`NoteGitHub` passes it over), and
is pruned with its repository's own, its newest `KeepPerItem` kept apart from its items'.
`Session.Label` and `FullLabel` name what a session works on, as the menu bar's waiting rows and the
session banners show it: "example-repo #7" (or "acme-org/example-repo #7"), or, for a repository's,
the repository and the prompt's name, "example-repo · Upgrade dependencies", whose banner opens the
repository's page.
