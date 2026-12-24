# Worktrees in use, and agent locks

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/worktrees`](README.md) · Code: [`sessions.go`](../../../internal/worktrees/sessions.go), [`stop.go`](../../../internal/worktrees/stop.go), [`lock.go`](../../../internal/worktrees/lock.go) · Guide: [In use](../../guide/worktrees-view.md#in-use)

A worktree is in use while a process works in it (`Worktree.InUse`, each a `Session`: PID,
program, followed agent, and `By` for a run). A listing or sweep reads the processes once, before
git lists anything (`processes`, over core's `procs.System`; see
[Shared building blocks](../shared-building-blocks.md)), and resolves their folders once
(`markSessions`, `procs.Locate`): one counts when its folder is the worktree or inside it,
symbolic links resolved. Left out are the app and its children (`procs.Others`), and an agent's
background service with everything under it (`procs.WithoutServices`, over each `agent.All()`
spec's `Command`): a process of an agent's command whose parent is PID 1 or a process named
`launchd`, `init`, or `systemd`, as Codex's app-server daemon is. A process another listed one
started is folded into its furthest listed ancestor (`sessionsOf`, `rootOf`), and a followed agent
(by PID, from `AgentProcesses`, the sessions ledger) folded into an unfollowed one stands for it.
The app's own runs, which the process list leaves out, count too (`RunFolders`, from core's
`backgroundAgents`).

Each session's process is then described (`describeSessions`, over `Config.Describe`, core's
`procs.DetailOf`), once per process whatever worktrees it is in, and never one of the app's own
runs: `Session.Args` is its whole command line, and `Session.Detached` reports one with no terminal
that the process manager adopted (`procs.Adopted`: its parent is PID 1, or `launchd`, `init`, or
`systemd`), so what started it has exited, as a test's child does when its test binary dies first.
The window marks it, since nothing the user can see holds the worktree. `DetailOf` reads the
kernel's process table on macOS (`kern.proc.pid` and `kern.procargs2`, the arguments alone, never
the environment after them) and `/proc` on Linux, starting nothing, and only for the few processes
in a worktree and those under a detached one. A process it can't read keeps its program's name alone
and is never called detached.

When the processes can't be listed, the listing sets `Snapshot.SessionsUnknown`: no process is
found in any worktree (runs still are), no row is `CanForceRemove`, and the sweep removes nothing.
With no `Procs` lister, the processes count as listed, and none runs. A removal reads them again
for its folder (`checkSessions`) and refuses a worktree something works in with an `InUseError`
(`ErrInUse`, naming each, as in `codex (pid 4242)`). Called `strict`, as a force removal and the
automatic cleanup call it, it also refuses with `ErrSessionsUnknown` when they can't be listed,
while a plain removal or a cleanup the user asks for goes ahead, since git refuses a worktree with
changes and the locks still guard it.

## Stopping one left behind (`stop.go`)

`Session.CanStop` says `StopDetached` ends a detached process: one left behind
(`sessionDescriber.leftBehind`), so no followed agent, no run of the app's own, no app's program (one in a
`.app` bundle), and nothing under it that is an agent or a run or has a terminal, as the shells
under a `tmux` server do. `StopDetached(repoPath, path, picks)` takes the processes the window showed
(PID and program), checks the path is a linked worktree, reads the processes and the followed agents
again (refusing when either can't be read), passes over a pick that has ended or whose PID another
program has, and refuses them all, stopping none, when one isn't `CanStop` now
(`ErrNotLeftBehind`). It ends each with what is under it and works in the worktree too, through
`Config.Stop`, core's `procs.Stop`: SIGTERM to each PID, never its group, and SIGKILL after five
seconds to each still the process that started then. It changes nothing in the clone, so it holds
neither `act` nor the clone's lock.

## Agent locks (`lock.go`)

Claude Code locks a worktree for a session with a reason `parseAgentLock` reads
(`claudeLockPattern`, mirroring the agent's own): `claude session <name> (pid <pid>)` or
`claude agent` likewise, with an optional `start <time>` in `time.ANSIC` form, no zone. From each
lock's reason in `git worktree list --porcelain -z`, `judgeLock` sets `AgentLock`, `StaleLock`
(`endedAgentLock`), and `CanUnlock`. `sessionEnded` probes the PID (`procs.Probe`): gone, the
session ended; running, it ended only when that process started (`procs.StartedAt`) more than
`startSlack` (2 seconds) after the latest moment the recorded start can name (`latestStart`: the
start read as UTC and in the machine's zone, the later kept), so the PID was reused. Anything else
keeps it running: an unknown answer, a PID `procs.ValidPID` refuses, a missing or unreadable
start. Off macOS `processStart` reads no start, so a live PID always counts as the session.

A live agent lock makes its worktree `StageInUse`, and a lock set by hand leaves it no stage
(`lockedStage`); a stale lock leaves the stage to the rest, so a finished worktree is still
`CanCleanUp`, though never `CanRemove`, which needs it unlocked. `Unlock` holds `act` and the
clone's lock, lists the worktrees again, and runs `git worktree unlock <path>` only for an ended
agent lock, else refusing with `ErrNotLocked`, `ErrHandLock` (a reason the pattern doesn't match,
the user's to release), or `ErrSessionRunning`. A cleanup releases a stale lock the same way
(`unlockEntry`), after checking no process works there, and only while the reason is the one
assessed (`ErrChanged`).
