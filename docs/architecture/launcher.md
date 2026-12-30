# internal/launcher

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/launcher`](../../internal/launcher) · Guide: [Launching a session](../guide/launching-a-session.md), [Coding agents and profiles](../guide/agents-and-profiles.md), [Launch defaults](../guide/launch-defaults.md), [Prompts](../guide/prompts.md), [Outside contributors](../guide/outside-contributors.md), [Sensitive files](../guide/sensitive-files.md), [Pane](../guide/pane.md)

`internal/launcher/` resolves a launch (the agent first, then that agent's profile, model, and
flags), plans it, and writes its files. `resolvePermission` alone chooses a launch's access, a
background run's fence (`Request.Fence`) included, below the trust rule: an untrusted item without
the override runs Read only, a fixed preset brings its own mode whatever the profile says, and a
fenced plan takes none of the profile's extra directories. Its `FileChecker` is core's `agentFiles`:
the inbox's file check with what agent runs' commits changed merged in (`fence.MergeChanged`, the
inbox's `item_agent_changes`), so a run that wrote an agent file holds the next launch on its item
at that head as `HoldAgentFiles`, whoever opened it.

`internal/launcher/terminal/` renders the launch script, which only changes into the folder and runs
the agent, and opens it in the user's terminal app, one driver per terminal and OS.
`terminal.ScriptWriter` writes every script the app opens in a terminal into the launch folder, a
session's (`WriteLaunchFiles`, with its prompt file) and a followed run's (`terminal.WriteScript`)
alike (named `pr-`, `issue-`, or `run-<number>`, or a repository's
launch's `repo-<YYYYMMDD>`, pruned after seven days by those prefixes alone); a followed run's
script runs its command under `script(1)`, recording its output, its shell's PID, and its exit
status in the run's files. `launcher.CommandOpener`, which core hands the runs and never binds
(so the window can open neither a file nor a folder), opens such a script in the runs terminal
and opens that terminal in a folder where its driver can do so itself (below).

The macOS drivers: iTerm2's types the quoted script path into a new tab with AppleScript
(`osascript`, which needs macOS's Automation permission); Terminal.app's runs
`open -a Terminal <script>`; Warp's runs `open -b dev.warp.Warp-Stable <script>`, by bundle ID so
neither Warp Preview nor another app named Warp answers. Warp has no AppleScript dictionary, and
runs an executable `.command` file it is asked to open in a new tab of its frontmost window (a new
window when none is open; a Warp that is quit starts and restores its last window first),
starting the tab in the script's folder and typing the escaped path once its shell is ready, so a
followed run's script is its own process, as in iTerm2. Neither `open` asks for a permission, and
neither can tell when the terminal drops the script: Warp drops every open, a folder's and a
link's too, until its first-run welcome is finished, and `open` still succeeds. A Warp before
v0.2026.05.13 opens the script in its editor, which nothing can tell either. Warp's driver is
`warp.go` (the pure arguments and the focus link's check), `exec_darwin.go` (`Open` and `Focus`),
and `folder_darwin.go` (`OpenFolder`); no other OS registers a driver yet (`drivers_other.go`),
so Warp, like the others, is macOS's alone. `terminal.All` lists the terminals in the order a
choice prefers them, iTerm2, Warp, Terminal, Pane, and `terminal.Valid` reports one of them;
`Registry.Installed` (a bundle in `/Applications` or `~/Applications`, Terminal.app always)
lists them in that order, so the setup moves a terminal that isn't installed to the first one
that is (never Pane, which comes last), Autopilot's readiness reads the same, and `settings`
accepts exactly `terminal.Valid`'s IDs.

**Pane is a `terminal.Host`** (`host.go`, `pane.go`; `HostsLaunches(Pane)` is true): a driver that opens
a launch itself from a `terminal.Launch` (script, folder, clone, agent, pane and tab names, focus, the
newest known ref, the page) and answers a `terminal.Opened` (its `Ref`, a notice, whether the tab was
unconfirmed), through a `PaneLauncher` core adapts over `internal/pane` (`DefaultRegistry` takes it; nil
fails with `ErrNoPaneLauncher`). Its `Open` is `ErrHostNeedsLaunch`; its `Unset()` names
`GIT_COMMITTER_NAME` and `GIT_COMMITTER_EMAIL`; `PaneCommand(script)` is `cd ~ && '<script>'`, so the
tab's shell leaves the worktree before the script runs; and `PaneShellCommand(dir)`, `cd -- '<dir>'`, is
the shell tab Open in terminal opens there (core's, below), no launch script and no guard. A ref is `<pane ID>/<tab ID>` (`PaneRef`,
`ParsePaneRef`, each ID with a `pane://` link's shape, else no ref). A host's script carries
`Script.RunOnce`: right after `set -eu` the script makes `<base>.ran` beside itself in one atomic step
(`set -C`), and a later run, or a first run past `Deadline` (the write time plus `RunOnceDeadline`,
120 s: the 90 s `PaneBudget` a launch may spend opening in a host, plus a 30 s margin, so a launch reported as
opened is a script that can still start), prints its message and exits 0 without starting the agent, before the `cd`, so it works with
the worktree gone. `ScriptWriter` names the marker and sets a zero deadline from its clock, and returns
it (`ScriptFiles.Deadline`, `LaunchFiles.StartBy`); markers (`RanSuffix`) are pruned with their scripts;
a recorded run ignores it.

In the service (`host.go`), a planned launch whose driver is a `Host` gets the host's `Unset()` names
after the agent's own (so the Preview lists them) and a `Plan.RunOnce` with the two messages: an item's
`<repo> #<n>: …` pointing to Resume, a repository's launch's `<repo> · <prompt>: …` saying to launch
again, and the late one. `start` hands a host `OpenLaunch` and any other driver `Open`. The host gets
the pane's name (`<repo> #<n>`, `<repo> · <prompt name>`, or the repository alone for any launch in the
clone, an item's or a repository's with its worktree off), `Repo` (the repository's name, for the host's words), the tab `<Agent> · <prompt nickname>` (`tabTitle`: the prompt's name when it has no nickname, the agent alone with neither, and `Resume` for a resume or take-over), `Focus` (false for a
routine's launch, and for each of a `ResumeMany`'s but its last), `Known` (the newest ref of the folder from `Config.Refs`, a `TabRefs`; a failed read
is none), and `Page` (the item's github.com page, only with `LaunchSettings.PaneShowsItem` and only for
an item). What it returns is recorded: `Opened.Ref` as the session's `terminal_ref`, and `Opened.Notice`
joined to the worktree's, for the result and the ledger alike, on a context detached from the caller's
(`context.WithoutCancel`), so a launch stopped while the host opened its tab, which may still start, is
recorded all the same. The session is also recorded with its
script's deadline (`StartedSession.StartBy`, the session's `start_by`), so the followers wait for an
agent the host types late rather than end the session after their own grace ([internal/sessions](sessions.md)).

**One launch opens in a folder at a time, unless the user confirms another.** A plan's running-session
hold (`runningHold`) reads what runs in the folder: the ledger's sessions, the app's own runs, and the
launches still opening there. A session is recorded only once its terminal has it, so `start` first
claims the folder (`claimFolder`): in one step under the `opening` mutex it checks the folder again
against what the plan confirmed (`planned.alongside`) and, held, comes back with the hold (`LaunchResult.Hold`)
having started nothing; otherwise it records the launch as opening there ("is starting", its minted session
ID) until its session is recorded, whether the start succeeds or fails. So a second launch in the same
folder is held while the first opens, in every terminal and even with **Follow agent sessions** off (whose
ledger reports nothing running), until the first is recorded; one checked before the first was recorded is
held as it starts; and its user can still confirm launching beside it. A resume is different: one
conversation never opens twice, so a resume of a conversation another launch is still opening is refused
(`errConversationCarried`, the words `resumable` gives once that launch is recorded), in `resumeOf` and
again, atomically, in `claimFolder`, whatever was confirmed.

Show in terminal is `Registry.Focus(ctx, id, terminal.Tab)`, for a driver that is also a
`terminal.Focuser` (`Focus(ctx, Tab)`; any other is `ErrNoFocus`). A `Tab` carries the tty, the
PID (a session's agent, or the shell of a followed run's script), the Warp focus link a
followed run's script recorded, and the ref a host's launch recorded (`Tab{TTY, PID, Link, Ref}`).
For a session, which `id` is core's choice (`terminalFocuser`, see [internal/sessions](sessions.md)):
Pane when the agent's process carries `PANE_PANEL_ID` (`PanePanelEnv`), else the terminal its
`TERM_PROGRAM` names, each read with `procs.EnvOf` at the click and `TERM_PROGRAM` mapped by
`termprogram.go`'s pure `FromTermProgram` (`iTerm.app` iTerm2, `WarpTerminal` Warp,
`Apple_Terminal` Terminal.app, nothing else), or the session's recorded terminal when neither
names one (and always for a session shown by its ref alone, with no PID), so a session resumed in
another terminal than its launch's is found where it runs. Pane's `Focus` (`pane.go`, pure but for
its `env`) takes the pane and tab IDs the PID inherited from its tab (`PANE_SESSION_ID`,
`PANE_PANEL_ID`) when both read and each has a `pane://` link ID's shape, else `Tab.Ref`
(`ParsePaneRef`), and hands them to `PaneLauncher.ShowTab` (core's, over `pane.Launcher.Show`:
Pane started when quit, the tab selected, Pane raised; a tab gone from Pane is worded and Pane
isn't raised); no usable ID is `ErrNotInPane`, Pane asked nothing, and nothing read is kept or
repeated in the error. iTerm2's and Terminal.app's `Focus` take
the tty (`validateTTY`) and run an AppleScript that walks their windows' tabs for it,
`ErrNoSuchTab` when none runs on it; they ignore the link. Warp has no tty lookup: its `Focus`
(`warpTabLink`) takes the recorded `Link` when it is exactly `^warp://session/[0-9a-f]{32}$`
(`warpFocusLink`), and otherwise reads `WARP_FOCUS_URL`, the link Warp (v0.2026.05.27 and newer)
exports in every shell and the agent inherits, from the PID's environment (`procs.EnvOf`, that one
variable alone, through the driver's `env`), with the same check, and runs
`open -b dev.warp.Warp-Stable <link>`, which brings the tab's window forward and selects its pane,
with no permission. A followed run needs the recorded link: its PID is `/bin/sh`, a platform
binary whose environment macOS hides, so its script writes `${WARP_FOCUS_URL-}` into the
`Recording`'s `LinkFile` itself, before its PID, only when it is set and not empty (the `-` keeps
`set -u` quiet). No link either way (an older Warp, a session or run not started in Warp, a run
whose script came before the link file, a hidden environment, an invalid PID) or any other value
is `ErrNoFocusLink`, whose text never repeats the value, and nothing is opened. A closed tab,
which Warp keeps about 60 seconds, still has a link, and opening it only brings Warp forward while
`open` succeeds, so nothing can tell.

A followed run goes to the **runs terminal**, `launcher.RunsTerminal(launch, runs, installed)`:
the launch terminal itself, unless it `terminal.HostsLaunches` (Pane alone), so iTerm2, Warp, and
Terminal.app users see no change. For a host it is the setting
`launch.runsTerminal` (Settings → Launching's Runs open in, shown while Pane is the terminal;
`Settings.RunsTerminal`, a `*terminal.ID` that is nil for automatic, so
`terminal.ID` stays the closed set of terminals and the window's type `null`; the setter refuses a
host and an unknown ID, and a stored one reads as nil; it is stored, and backed up, as `""` for
automatic) when installed, else the first installed
terminal in `All()` order that hosts nothing (Terminal.app always), else the launch terminal.
`Config.AppDirs` are the folders apps install in (`terminal.AppDirs`), which `Registry.Installed`
reads, only for a host. The bound `Service.RunsTerminal(ctx)` answers the runs terminal as the
settings and the installed terminals are now (`ErrNoRunsTerminal`, worded, when only a host is
installed), for the window's words where runs go (Settings → Integrations' Runs in row names it,
never Pane) and Release's; `CommandOpener.RunsTerminal` is the same call.

`CommandOpener.Open(ctx, path) (terminal.ID, error)` returns the runs terminal it opened a
followed run's script in, as it read the settings (none on an error), and the run records it;
`CommandOpener.Focus(ctx, id, tab)` brings that run's tab forward through the same registry, in
the terminal `id` the run recorded, or the runs terminal now when `id` is empty (a run recorded
before runs recorded their terminal). Core's `terminalRuns.FocusRun` words its errors for the
window ([internal/scriptrun](scriptrun.md)).

Open in terminal is `CommandOpener.OpenFolder(ctx, dir) (opened bool, err error)`, in the runs
terminal (with Pane the launch terminal, core first offers the folder to Pane as a shell tab and
calls this only when Pane can't take it; see [internal/core](core.md)). Whichever terminal is
chosen, it checks the folder first (`terminal.CheckFolder`: absolute, no control
character, and a directory now, or `ErrInvalidFolder`, which a folder gone since its page listed
it turns into "<folder> isn't there anymore.", with `~` for home), then reads the chosen terminal
and, when its driver is a `terminal.FolderOpener`, opens the folder through it and reports true.
Warp's is: `open -b dev.warp.Warp-Stable <dir>`, after `validateFolder` again, opens a new tab
whose own shell starts in the folder, set up by Warp as any of its tabs, with its input editor
and blocks. iTerm2's and Terminal.app's aren't, so it returns false with no error, and the caller
(core's `terminalRuns`) writes the script that changes into the folder and execs the user's
login shell, and opens it. Warp gets no such script because it runs it as one long command in
its tab, whose nested shell has none of Warp's blocks.

`Resume` takes `ResumeRequest.Access`: a background run's session resumes under its run's fence
(`ResumableSession.Fence`, the preset and the run's folder), taken over (`Fence.TakenOver`,
`agent.Access.TakenOver`: for Claude Code, the same tools, rules, hook, and sandbox, a fixed preset
in `manual` rather than `dontAsk`, so the user is asked about the rest; for Codex, the same sandbox
and writable folders, no fence hook, and `--ask-for-approval on-request` rather than
`approval_policy="never"`), unless the user ticks the profile's own
(`profile`), under the trust rule; a fence whose settings are gone is `ErrNoFence`. The bound
`TakeOver` stops a background run first through its `TakeOvers` (core's `backgroundAgents`), then
resumes it so, in its worktree, held back as a launch is.

`ResumeMany(ctx, s, ids)` (`resumemany.go`, a function, not a bound method; the window reaches it
through [internal/endedtogether](endedtogether.md)) resumes the sessions that ended together the
user ticked ([internal/sessions](sessions.md#sessions-that-ended-together)) through `Resume`, one
at a time and in order, so each is checked again (its holds, the trust rule, the outside
contributor's limit) and they never race for a terminal, as two starts of a quit Pane would. Each
resume runs on `context.WithoutCancel(ctx)`, bounded by its terminal's own open (Pane's 90 s
`PaneBudget`, the plain terminals' open timeout), so a Stop never cuts off an `osascript` or `open`
whose agent then runs unrecorded; `ctx` is read only between sessions, the rest then `failed` as
stopped, untried. It answers a `ResumeOutcome` per ID (`ResumeState`: `resumed`, with the launch's
notice; `needsYou`, a hold in words, "Open its card to …", never confirmed; `running`, a
conversation already opening or running in another session (`ErrSessionRunning`); `failed`,
`Resume`'s own words, as for an ID the ledger doesn't hold), each ID once, at its first place,
none tried twice. An error wrapping `terminal.ErrHostUnavailable`, which core's Pane adapter wraps
around what holds for every launch (`hostWide`: Pane not installed, too old, unreadable, the
login shell, the `AGENTS.md` switch, not starting or answering, the budget spent), fails that one
and the rest in its words, untried. Only the last ID is opened without `sessionRef.quiet`, so it
alone brings a host forward (`Launch.Focus`); when it didn't open, the last that did is brought
forward after through `Registry.Focus` by its tab's ref (`startOpened` returns the host's
`Opened`), unless the call was stopped. Its sessions are in distinct folders, so neither the
folder claim nor core's per-folder Pane lock stops one for another.

`launcher.AgentEnv` is the one rule for every agent start's environment (a launch, a resume, a
take-over, a routine's run in the terminal, a background run, and Describe it's turns): the
profile's config variable set (or unset for the default profile); unless the user's per-agent
setting (`settings.Settings.ClaudeAPIKey`, `CodexAPIKey`, off by default) lets a key through, the
agent's `KeyEnv` unset, so the profile's own sign-in is used; and every agent's session variables
unset, whichever agent starts (`agent.SessionEnv`: Claude Code's `CLAUDECODE`,
`CLAUDE_CODE_CHILD_SESSION`, and the rest a session sets for its children; Codex's `CODEX_SANDBOX`,
`CODEX_SANDBOX_NETWORK_DISABLED`, and `CODEX_THREAD_ID`), by whole name, so a user's
`CLAUDE_CODE_MAX_OUTPUT_TOKENS` still passes. A terminal app started from a shell inside a session
hands those to its tabs (macOS's `open` passes on the caller's whole environment), and a Claude Code
session that inherits `CLAUDE_CODE_CHILD_SESSION` saves no transcript, which `internal/sessions`
follows it by. The profile's env can't set a key (with the setting off) or a session variable
either. `Plan.Unset` holds them in that order, each agent's session variables in its spec's order,
and the Preview lists the config variable and the keys as `unset` lines before the `NAME=value`
ones, and the session variables apart, in `Preview.Inherited`, which the window folds into one
entry with their names in its tooltip (a routine's `RunPreview` carries the same). The terminal
drivers' own `open` and `osascript` run without the session variables too: core hands
`terminal.DefaultRegistry` its `terminalRunner`, an `execpath.Exec` whose `Env` is this process's
environment, read once at startup, minus `agent.SessionEnv` and every `PANE_*` variable, so a terminal
app the app starts never takes them on (nor a Pane tab's IDs, which Show in terminal would read as the
session running in that tab); every other program runs with the app's environment as it is.

An Autopilot routine's launch is a click's launch with `LaunchRequest.Routine` set (Go-only,
`json:"-"`), which only holds it back more: its files are checked under the unattended scope, only
`RoutineLaunch.Confirmed` confirms a hold, a running session always holds it, a dirty worktree holds
it (`HoldDirty`), `FullAccessOverride` is ignored, and its prompt names the routine. A launch for a
pull request's situation (`LaunchRequest.Situation`, a `Situation` from `situation.go`, refused when
unknown and ignored on an issue) resolves its prompt from the repository's launch defaults' column
for it, the org's, then the app's (`prompts.DefaultPrompts`), and with none set, from the pull
request's own chain, so an org's prompt for pull requests never beats the app's for a situation.
The review requested situation (`SituationReviewRequested`, a teammate's pull request the card
launches Fix on) is the one exception, `Situation.kindFirst`: after the repository's and the org's
prompts for it come their prompts for pull requests, then the app's for the situation, so a review
prompt chosen for an org before keeps running there (`inheritedPrompt`, with `situationPrompt`,
`kindPrompt`, and `appSituationPrompt`). Only one of their own comes first (`ownForKind`): a
prompt for pull requests that is the app's default anyway, as Review saved in an org's defaults
beside its profile and model, makes no choice the app's Fix should yield to. `Resolution.Situations` names the five for a pull request,
only to label the card's agent button. `promptData` fills `.ReviewedCommit` from the inbox's
`viewer_review_commit` only when it is a commit's hex ID (`prompts.CommitID`), `.IsFork` from
`IsCrossRepository`, and `.HeadRepo` with the repository itself for a branch there (a fork's name
isn't stored); `plan` sets `.FullAccessOverride` for a click's launch on an outside contributor's
item with the restriction lifted (`personsChoices`, so never a routine's), which the Review & fix
starter's push reads. Once a launch on a pull request whose filled-in prompt holds `fixlist.Marker`
started, `Launch`
hands its fix pass to `Config.Passes` (a `PassRecorder`, `pass.go`, core's `launchPasses`; the
name keeps it apart from a security alert's `FixRecorder`): the session's ID, the pull request,
the head it started at, its folder, whether its access lets it change files (`agent.Access.Plans`
on the access `BuildPlan` now keeps on every plan), and whether the author is a bot or the user,
on a context the call's own cancel never reaches, tried twice, then logged ([internal/fixes](fixes.md)).

`internal/workspacetrust` marks the launch folder trusted in each agent's own config (Claude's
`.claude.json`, Codex's `config.toml`, appended to and never rewritten).

**A repository's launch** (`repo.go`) starts a session on a repository rather than on an inbox item,
as the Deps page's Upgrade does. The bound `ResolveRepo`, `PreviewRepo`, and `LaunchRepo` take a
`RepoLaunchRequest` (the repository, its clone's folder as the window names it, the ID of a prompt
for repositories or for security alerts, the key of the open alert a prompt for alerts fixes
(`Alert`), or the keys of the alerts a batch fixes (`Alerts`, [below](#a-batch-of-security-alerts)),
and the launch menu's choices, but never a worktree's name, which the launcher works out from
the alert it fixes, or the batch's repository, and the user's day, `Config.Location`, the machine's time zone
unless set) and return the
shapes an item's launch does, so the window's launch controls serve both: `RepoResolution` is a
`Resolution` (item 0, no kind, trusted, the worktree always on, and the prompt the launch's own,
inheriting none) with a `Notice`, and `PreviewRepo` a `Preview`, its worktree and prompt the ones it
would make and fill in now.

Each of the three checks the repository, its clone, and the prompt afresh (`ResolveRepo` leaves the
agent's program, the terminal, and the worktree to the other two). The repository, by what the inbox
last stored of it (its `RepoFacts`, core's `repoFacts` over the inbox's `Store.RepoFacts`, so the
launcher stays off the inbox): one GitHub says is archived, disabled, or locked (with its lock
reason in words), or where the user's access is read or triage alone, is refused (`ErrRepoClosed`,
`ErrNoPushAccess`), while what isn't known (a repository the inbox never saw, or a permission GitHub
didn't give) lets the launch go ahead, saying so in the `Notice`, which also says a fork's pull
request opens on the fork itself. The clone: one the repository locations hold
(`ErrNotInLocations`), the clone's own folder rather than a linked worktree
(`localrepos.CheckAddable`), with a remote that points at the repository (`cloneOf`, which the check
of a linked clone shares). The prompt: only a prompt for repositories or for security alerts, by
its ID (`repoPrompt`: none, one that is gone, or one for items is `ErrNoRepoPrompt`, worded).

**A fix of a security alert** (`alert.go`) is a repository's launch whose prompt is one for security
alerts: the request names the open alert it fixes by the Security tab's key
(`RepoLaunchRequest.Alert`), which the launcher reads through its own `AlertReader`
(`Config.Alerts`, core's `launchAlerts` over `secalerts.Service.OpenAlert`, so the launcher never
imports secalerts: an `OpenAlert`, the alert's repository and its `prompts.Alert`). The key is the
reader's alone, so it may name a row the Security tab's blast radius raises with no alert of
its own, that advisory on that repository (`dependabot:<owner/name>@<GHSA>`; see
[internal/secalerts](secalerts/blast-radius.md)), which the reader reads, and the recorder
records, as an alert's, with the same refusals here and no change to the launch. `launchAlert`,
in `resolveRepo`, so each of the three, refuses in words (`uierr`): a prompt for alerts with no
alert, and an alert with a prompt for repositories (`ErrNoAlert`); an alert that isn't open, or
can't be read, as with no reader or the Security tab off (`ErrAlertGone`); one on another repository
than the request's (`ErrAlertElsewhere`); and one of a kind the prompt doesn't cover
(`prompts.ErrWrongKind`); and a sample alert, one the reader marks `OpenAlert.Sample` while a build
from source's samples stand in for the user's own (`ErrSampleAlert`: "Fix is off on sample alerts:
their repositories are samples, not yours."). The plan keeps the alert (`planned.alert`, with its
key), and `fillRepo` adds its values to the repository's (`Data.WithAlert`). Its task, the base of
its worktree's name, is `sec-<slug>-<YYYYMMDD>` (`fixTaskNow`, `prompts.AlertTask`) in place of
`deps-<YYYYMMDD>`: the slug names what fixes it, a package's last part (`golang.org/x/net` is
`net`, `github.com/acme-org/sdk/v2` is `sdk-v2`), a rule's (`go/clear-text-logging` is
`clear-text-logging`), or a secret's type (`GitHub Personal Access Token` is
`github-personal-access`), lower-case runs of letters and digits joined by hyphens, at most 24
bytes cut at a hyphen (`item.MaxTaskSlug`, which `prompts.MaxAlertSlug` is), so the task, its `-2`
to `-99` when the name is taken, and its branch `worktree-<task>` stay short; `validTask`
(`taskPattern`, and `maxTaskLen`, `item.MaxTaskBase`, the limit the worktree maker checks too)
holds a plan to that shape, and its files are still named `repo-<YYYYMMDD>` (`taskDate`). A
second fix the same day takes the maker's next free name, as a second upgrade does. Once its
session started, the launch hands the fix to `Config.Fixes` (a `FixRecorder`, core's
`launchAlerts`, which records it on the Security tab, `secalerts.RecordFix`): the alert's key, the
worktree's branch, its absolute folder, and when, on a context the call's own cancel never
reaches, so the window closing meanwhile never leaves it unrecorded. A record that fails is tried
once more, then logged, and the launch's `Notice` says the fix started but the Security tab
couldn't record it, so its row won't follow it (`unrecordedFix`), which the Fix dialog shows on
that row; a launch held back or refused records nothing. `NewAlertPromptSource` is
the prompt editor's `prompts.AlertPreviewSource`: an open alert's data as a fix would fill it in,
for its repository as the inbox last stored it, with the profile its launch would resolve to, and
no clone's remote or session facts.

**Several repositories' launches at once** (`targets.go`): the bound `ResolveRepos` takes a
`RepoTargetsRequest` (repositories, the prompt, and an agent, never a profile) and returns a
`RepoTarget` for each, never failing for one repository: its clone in the repository locations,
or, with none, where `CloneRepo` would make it (`CloneTarget`'s `Dir`, `Taken`, `Where`), and its
own launch settings with the request's prompt and agent (a `Resolution`, its profile its own
launch defaults', its org's above all), or, in words, why it can't launch (`Problem`: a name that
isn't one, one GitHub takes no push to, a prompt that can't launch it, or what can't be read of
it, where its clone would go or what the inbox stored of it). It lists the clones once for them
all (`localrepos.Resolver.ResolveEach`), runs only their read-only remote lookups, and writes
nothing; it fails only when what every launch reads (the settings, the prompts, the profiles, the
launch defaults, the clones) can't be read, and for more than 500 repositories
(`ErrTooManyRepos`). The Security tab's Fix dialogs (a card's, a repository's, and select
mode's for every repository ticked) read it before they clone or launch anything, to tick, sum
up the profiles, and launch each repository on its own.

It is planned as an item's launch is, the launch defaults keyed by the repository, and differs where
a repository has no item: it is trusted, as the user's own repository is, so no outside
contributor's limit applies; no file is checked, so only a session running in the folder it would
start in holds it back, which `Alongside` confirms; it always starts in a new worktree of its own
(`WorktreeRequest.Task`, `deps-<YYYYMMDD>`, or a fix's `sec-<slug>-<YYYYMMDD>`, which the maker
takes or passes for the first free name past it; see [internal/worktrees](worktrees/README.md)), and its
prompt is filled in again once the
worktree is made (`fillRepo`: `prompts.RepoData` with the default branch the worktree starts from
and the clone's remote, then `WithWorktree`, no item's field), since a launch made meanwhile may
have taken the name planned; its files are named `repo-<YYYYMMDD>` (`Plan.Task`; `checkSubject`
holds a plan and its files to an item's kind and positive number, or to a task with neither); its
worktree has no record to `Touch`; and its session is recorded with kind `''` and number 0, the
prompt's name as its title, the repository's page as its URL, and the worktree made, and is named
`<nickname> · <name>` in the agent (`repoSessionName`).

A launch that fails once its worktree is made, as when the terminal can't open its script, has the
maker remove that worktree again with its own branch, where the maker can (`WorktreeDiscarder`,
core's over `worktrees.Maker.Discard`, the Worktrees tab's Remove, refused while a session works
there or it holds changes; a refusal is logged, and the launch's own error is what comes back),
since a retry makes another. `Resume` refuses such a session (`ErrNoItem`, by its record's kind and
number, `ResumableSession.Repo`), which has no item to plan its resumption on. The launcher itself
runs only the clone's read-only remote lookup; the worktree maker fetches the default branch and
makes the worktree.

## A failed workflow run's fix

A repository's launch with a prompt for failed runs (`Prompt.FailedRun`) names the run it fixes
(`RepoLaunchRequest.Run`), which the launcher reads through its `RunReader` (`run.go`; core's
`launchRuns`, over [internal/failedruns](failedruns.md)). It is planned as every repository's launch
is, but its worktree starts from the run's own branch when the run says so (`FailedRun.From`, ahead of
the repository's base branch in `startBranch`), its task is `run-<slug>-<YYYYMMDD>`
(`prompts.RunTask`: `run-ci-main-20261230`), and its session is recorded with the run's page as its
URL and what failed as its title (*CI failed on main*), by which the notification finds it. A host's
pane is still named by the prompt, never by the workflow or the branch. `ResolveRepo`, `PreviewRepo`,
and `LaunchRepo` each refuse, in words, such a prompt with no run, a run with any other prompt, a run
no longer remembered, another repository's, and one on a fork's branch.

## A repository's base branch

A repository whose own launch defaults set a base branch
([internal/launchdefaults](launchdefaults.md#a-repositorys-base-branch)) starts its new work there.
`resolve` reads it into `Resolution.BaseBranch` (`launchdefaults.Index.BaseBranch`, the
repository's own row alone), and the plan picks the branch once: `planned.startBranch` is
`cmp.Or(res.BaseBranch, row.DefaultBranch)`.

- `worktreeRequest` hands it to the maker as `WorktreeRequest.DefaultBranch` for an issue's
  worktree and a repository task's, which are made from that branch; a pull request's keeps
  GitHub's default branch, which its worktree, made from its head, doesn't start from.
- An item's prompt data (`promptData`, whose `base` is `startBranch`, or in the prompt editor's
  preview `Index.BaseBranch`) and a repository's (`repoTarget.row`, `fillRepo` through
  `planned.defaultBranch`, and the alert preview's `AlertPreviewData`) name it as
  `.DefaultBranch`, so the starters' `gh pr create --base` opens the pull request against it and a
  preview matches the launch.
- `WorktreePlan.BaseFromSettings` (`planned.fromSettings`) marks a created worktree that starts
  from it, which the window words as *…from origin/develop, this repository's base branch*.
- When the maker can't fetch it and no copy was fetched before, its error wraps
  `ErrStartUnfetched` (core's `launchWorktreeError` maps `worktrees.ErrStartUnfetched` to it), and
  `ensureWorktree` adds where the branch was set (`unfetchedBase`): *This repository's base branch is
  set to develop in Settings → Repositories → Launch defaults.*

A repository with no base branch starts from its default branch (`TestARepositoryWithNoBaseBranchStartsFromItsDefaultBranch`),
and a pull request's launch never changes (`TestABaseBranchLeavesAPullRequestsLaunch`).

An item's launch never clones on its own: `CloneTarget` says where the missing clone would go,
and `Clone`, on the user's click, runs `gh repo clone owner/name <clone root>/<name>` as an argv
(never through a shell), refusing anything already at the target, and remembers the new clone.
`CloneRepo` is the same clone keyed by a repository's owner/name rather than an item, for the
Security tab's **Clone it** on a pinned repository the inbox may never have held: it asks
`Config.MayClone` first, which core answers from the Security tab and which refuses, in words,
a sample alert's repository; it finds a clone in the repository locations as a launch does and
returns one it has as it is (`CloneTarget.Found`, nothing run), refuses a name that breaks
GitHub's rules (`repo.ErrInvalid`), and runs one clone at a time with `Clone`. Either tells
`Config.Cloned` of the clone it made, and `CloneRepo` of one it found, made outside the app,
which core hands the Security tab's sweep, so its rows show it at once.

## A batch of security alerts

A batch (`batch.go`) is a repository's launch that fixes many of its security alerts in one
session, one worktree, and one pull request: its prompt is a batch prompt (`prompts.Prompt.Batch`,
a prompt for security alerts whose text uses `{{.FixUnits}}`, as the Fix repository alerts
starter's does), and the request names the alerts of the fix units ticked
(`RepoLaunchRequest.Alerts`; `Alert`, when set too, is one more): a repository's Fix dialog, and
select mode's, name those of the units ticked there, and a card's Fix dialog, with a batch
prompt chosen, names every alert of each ticked repository's row a batch may take, so one
session clears the whole bump there. A prompt that fixes one alert takes one, in `Alert` or a one-item
list, and refuses more (`ErrOneAlert`). The launcher reads
the alerts through its `BatchReader` (`Config.Batches`, core's `launchAlerts` again, so the
launcher never imports secalerts): `OpenAlerts`, every alert in one read, each refused in words
as a fix of one is (not open, `ErrAlertGone`; a sample's, `ErrSampleAlert`; on another
repository, `ErrAlertElsewhere`; of a kind the prompt doesn't cover, `prompts.ErrWrongKind`), and
a leaked secret whatever the prompt covers (`ErrSecretInBatch`: revoked and fixed alone); then
`PlanBatch`, core's over `secalerts.BatchOfAlerts`, the fix units those alerts make, each whole,
worst first, as the Security tab checks a batch (1 to 50 still to do; its refusals come back in
its own words), each with its key, the keys of what it clears, and its line on the checklist
(`prompts.FixUnit`, from core's `promptUnit`). An alert that isn't open is refused before the plan
(`ErrAlertGone`, above), so what the plan leaves out is a unit something already handles or
another batch claims in force, and an alert still open but set aside since the dialog opened
(snoozed or dismissed), which no unit holds; `RepoResolution.Notice` and the launch's `Notice` say
so. The plan keeps the batch (`planned.batch`), `fillRepo` fills the prompt in with its checklist
(`Data.WithFixUnits`) and no one alert's values, and its task is `sec-<repository>-<YYYYMMDD>`
(`prompts.BatchTask`, the repository's name as a fix's slug is cut), which `taskPattern` takes as
a fix's; it always runs in that worktree, whatever its prompt's `worktree:` says (a repository's
launch always makes one, and `batchWorktree` refuses a batch without, `ErrBatchWorktree`). A fix's
worktree, a batch's or one alert's, takes no task a fix of the repository was
recorded under (`Config.FixTasks`, core's `launchAlerts` over `secalerts.FixTasks`, handed the
maker as `WorktreeRequest.Taken`), so two fixes never share a branch. Once its session started,
the launch records it as a fix is recorded, with each unit and what it clears
(`StartedFix.Units`, the alert ""), so the Security tab claims each alert for the batch
([batches and their claims](secalerts/claims.md)); a record the Security tab refuses in words,
as when another batch that raced it recorded the same units first, isn't tried again, and the
launch's notice says why its rows won't follow its session. A fix of one alert a batch claims
in force is refused before it starts (`OpenAlert.ClaimedBy`, `ErrAlertClaimed`).
