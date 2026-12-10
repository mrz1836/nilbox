# Pane

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/pane`](../architecture/pane.md), [`internal/launcher`](../architecture/launcher.md), [`internal/core`](../architecture/core.md)

[Pane](https://runpane.com) is a desktop app that runs coding agents side by side: each **pane** is
one git worktree, and its **tabs** are the terminals, diffs, files, and browser pages that go with
it. Chosen as your terminal, it hosts Nilbox's launches: each item opens as a pane of its own, and
each launch, **Resume**, or **Take over** on it as a new tab there, with Pane's window around it
(its status dots, the diff and file tabs it opens beside the agent, and its phone app). Nilbox
still makes the worktree, picks the prompt, profile, model, and access, checks the holds, and
[follows the session](following-a-session.md), exactly as in iTerm2, Warp, or Terminal.app. Pane's
own "Sessions", "Loops", and "Autopilot" mean other things than Nilbox's: on this page, a pane and
a tab are Pane's, and a session is one Nilbox follows.

## Choosing Pane

Choose **Pane** under **Settings → Launching**, or on the first-run setup's terminal tiles, where it
comes last. Only you choose it: the setup moves a terminal that isn't installed to the first one
that is, and Terminal.app, which always is, comes before Pane. Pane counts as installed when
`Pane.app` is in `/Applications` or `~/Applications`, and a launch needs **Pane 2.4.221 or newer**,
the first that keeps its analytics off when asked ([below](#what-nilbox-tells-pane-and-what-it-never-does)).
Chosen, the setup and Settings say under the choice *Each item opens as a pane in Pane, and Nilbox
adds your clones to it. Runs open in your other terminal. Agents stop when Pane quits.*, and
Settings → Launching shows Pane's own settings ([below](#panes-settings-in-settings--launching)).
Searching Settings for *Pane* finds them. Pane needs no macOS permission: Nilbox speaks to it
through the command-line tool Pane writes each time it starts, `~/.pane/bin/runpane`, and a Pane
never opened is started by the first launch, which waits for it. Autopilot's [This Mac](autopilot/this-mac.md)
checks what would stop a launch in Pane: a Pane too old, a [login shell](#the-shells-it-works-with)
it can't use, a settings file it can't read, or [its AGENTS.md switch](#pane-and-your-agentsmd-files)
on.

## A launch in Pane

A launch, a **Resume**, a **Take over**, and a routine's run in your terminal first do what they do
in any terminal: the worktree, the [launch script](launching-a-session.md), the holds, and
workspace trust. Then, in Pane:

1. **Pane runs,** or Nilbox starts it and waits up to 20 seconds for it to answer.
2. **The clone is in Pane,** or Nilbox adds it ([below](#your-clone-in-pane)).
3. **The folder's pane** (the item's worktree, or the clone for a launch with **Start in a
   worktree** off) is the one Pane lists for that folder; else the pane the folder's last launch
   recorded, brought back from Pane's archive; else a new one: Pane adopts the folder as it is,
   with no worktree of its own, no setup script, and nothing copied into it.
4. **A new tab** in that pane runs the launch; a pane just adopted runs it in its first tab.
5. **Pane comes forward on the new tab,** every time but for a routine's launch, which never asks
   Pane to (a Pane it has to start may still show its window as it opens).

Nilbox gives the whole open 90 seconds. Pane types the tab's command into its shell,
`cd ~ && '<script>'`, so it lands in that shell's history: the shell leaves the worktree, and the
script changes into it in its own process and starts the agent. When the agent quits, the tab is
back at a working shell in your home folder, under the agent's last screen, which Pane keeps. So
once the agent ends, nothing of Pane's is left in the worktree: the [Worktrees
view](worktrees-view.md) shows it not in use, and it cleans up as after any terminal.

The names are names and numbers only:

- **The pane** is `example-repo #7` for an item, `example-repo · Upgrade dependencies` for a launch
  on a repository ([Deps](deps.md)' Upgrade, the [Security tab](security-alerts.md#fix)'s Fix), which
  makes a worktree, and so a pane, of its own every time, and `example-repo` for a launch in the
  clone. Nilbox files its panes in a **Nilbox** folder in that repository's part of Pane's sidebar,
  made once and reused, and never pins one, which in Pane makes it a favorite: your favorites stay
  yours.
- **The tab** is the agent and the prompt's nickname, as `Claude · Review` (its name, for a prompt
  with no nickname), or `Codex · Resume` for a resume or a Take over.

A Pane tab runs the same script as any terminal, so a launch's access is the profile's (**Full
access** passes the agent's own flags, as anywhere), with the outside-contributor limits as always.
Every launch's script in Pane also unsets `GIT_COMMITTER_NAME` and `GIT_COMMITTER_EMAIL`, which Pane
sets in its tabs unless its commit attribution is off, so a commit an agent makes there names you as
its committer; the launch menu's Preview lists both. A shell tab, yours or Open in terminal's,
commits as Pane while that attribution is on: Pane's settings in Settings → Launching
([below](#panes-settings-in-settings--launching)) turn it off.

## Your clone in Pane

Pane opens panes only in a repository it has saved. With **Add clones to Pane** on (the default), a
launch whose clone Pane lacks saves it there, and the launch's notice says *Added example-repo to
Pane so its items open there. Nothing in the clone was changed.* Saving a clone in Pane changes no
file, git setting, or folder in it. With the setting off, such a launch says *Pane doesn't have
example-repo yet. Add it in Pane, or turn on Add clones to Pane in Settings → Launching.* A clone
that [Open in terminal](#show-in-pane-and-open-in-terminal) saved is told of by its next launch.
Nilbox never removes a clone from Pane: it stays there until you remove it in Pane.

## Show in Pane and Open in terminal

**Show in terminal**, wherever it shows (the card, the sessions panel, the menu bar, the Worktrees
view, Deps, the Security tab, and a routine's run view), selects the session's tab in Pane and brings
Pane forward, first starting a Pane that was quit, in the background. It finds the tab by
the IDs Pane set in the agent's process, else by the ones Nilbox recorded at the launch, so a
session can be shown before its agent is known and after it ended, since Pane keeps the tab: the
button then reads **Show in Pane**. A tab Pane no longer has says *That tab is gone from Pane: its
pane was archived or the tab was closed.* ([Show in terminal](following-a-session.md#show-in-terminal)).

**Open in terminal** (the Worktrees view, a run's panel, Hooks, Release, and Deps) opens a plain
shell tab, **Shell**, that types `cd -- '<folder>'`, and brings Pane forward: in the worktree's own
pane for one of Nilbox's worktrees, adopting it, named as its launches name it, when Pane has none;
in the clone's pane for any other folder of a clone, as Release's, Hooks', or a Deps module's. It
starts Pane and saves the clone as a launch does. Where Pane can't take the folder, it opens in the
terminal **Runs open in** names instead, without a word (the app log says why): Pane not installed,
too old, or not answering, a login shell it can't use, its AGENTS.md switch on, the clone missing
with **Add clones to Pane** off, a folder in no clone your repository locations hold, a path with a
backslash, Pane refusing, or a launch still opening in that folder.

## Runs open in your other terminal

A followed [run](runs.md) (a release, a hooks action or checks, a script, a pull, a tool's update)
never opens in Pane: Pane can type a tab's command again by itself ([below](#when-pane-quits-restarts-or-pauses)),
which could run a release twice. With **Runs in** set to your terminal under Settings →
Integrations, runs open in **Runs open in**, among Pane's settings in Settings → Launching:
**Automatic**, the first other terminal installed, in the order iTerm2, Warp, Terminal, or the one
you pick. The Runs in row names it (*Terminal: iTerm2, as set in Launching*), as do a run's panel and
the Runs page, and a run's **Show in terminal** brings its tab forward there.

## When Pane quits, restarts, or pauses

The agents run inside Pane, so **quitting Pane ends every agent in it**, as closing a terminal
window does. Pane's **auto-pause**, on by default, does the same to a pane nobody has used for 48
hours, so a session left idle in Pane over a weekend ends; Pane's settings in Settings → Launching
show Pane's own hours.

Pane also types a tab's command again: when you resume a tab from Pane's own Resume dialog after a
restart, open a stopped tab (which types it again in every stopped tab of that pane), or resume a
paused pane, and, with no one asking, when Pane restarts its terminal host. A launch's script run
again would start a second agent on an old prompt, outside Nilbox's holds and checks, so a launch's
script runs only once in Pane. Its first run leaves a marker file beside it, in one step that
two runs at once can't both pass, and any later run prints one line, starts nothing, and leaves the
tab a working shell:

> example-repo #7: this session was started by Nilbox and has ended. To carry it on, use Resume in
> the item's sessions in Nilbox, or Resume… there when several ended together.

A repository's launch (Deps' Upgrade, the Security tab's Fix) says *example-repo · Upgrade
dependencies: this launch from Nilbox has ended. Launch it again from Nilbox to start a new one.* A
first run that comes too late, more than two minutes after Nilbox wrote the script, once it has
stopped waiting for the agent (Pane quit before it typed the command, say), says *This launch from
Nilbox didn't start in time, so it was dropped. Launch it again from Nilbox.* and starts nothing
either. Launch files are pruned after seven days, the marker with its script, so in a tab older
than that the shell only says the script isn't there.

So carry a session on from Nilbox, never from Pane: **Resume** opens it as a new tab in the same
pane, `Claude · Resume`, with the holds, the trust rule, and the outside-contributor limits checked
again.

### Sessions that ended together

When a quit or a pause ends several sessions at once, any item's sessions panel and the menu bar
offer them, as **3 sessions ended together 5m ago · Resume…**. **Resume…** lists them, every box
ticked, and **Resume 3** resumes the ticked ones one at a time, each a new tab in its own pane;
only the last one opened brings Pane forward. One that would ask you first is left for its card,
and when Pane can't take any (not installed or not answering, say), the rest aren't tried. See
[Sessions that ended together](following-a-session.md#sessions-that-ended-together).

## After a worktree is removed

When Nilbox removes a worktree, from the [Worktrees view](worktrees-view.md) or by its cleanup after
a merge or a review, it archives that worktree's pane in Pane, so Pane's sidebar keeps no pane of a
folder that's gone. It archives only a pane Pane adopted at exactly that folder, never one Pane made
itself or the clone's, and never tells Pane to remove a worktree or to force anything. It asks Pane
a moment after the removal, which never waits for it and is done whatever Pane says, and only a
Pane that is running: it never starts Pane for this.

- Pane refuses to archive a pane whose agent is still working, which it reports for a minute or two
  after the agent quits; Nilbox tries that one again 150 seconds later, twice at most.
- A pane with words typed in a tab and not sent is left for you.
- A folder made again in the meantime, by a new launch on the item, is left alone.

What Pane refused is in the app log. The item's next launch brings the same pane back from Pane's
archive, by the IDs Nilbox recorded when it launched there, and opens its tab there rather than a
second pane; a pane left in place because Pane wasn't running simply gets the new tab. A pane Pane
archived on its own (its check for finished panes) comes back the same way.

## Pane's settings in Settings → Launching

With Pane chosen, **Settings → Launching** shows Pane's settings under the terminal, read as they
open and again whenever the window comes back to the front:

- **The version,** and whether Pane runs, as *Pane 2.4.279 is running.* Or, as a warning, what
  keeps a launch from using it: *Pane isn't installed. Install it from runpane.com, or choose another
  terminal above.*, a Pane too old, one running but not answering, a login shell it can't use, a
  settings file it can't read, or its AGENTS.md switch on.
- **Runs open in**: Automatic, iTerm2, Warp, or Terminal ([above](#runs-open-in-your-other-terminal)).
- **Add clones to Pane**, on: a launch adds its clone to Pane when Pane lacks it, and changes nothing
  in the clone ([above](#your-clone-in-pane)).
- **Show the item beside the agent**, off: a new pane opens the pull request's or issue's GitHub page
  as a browser tab beside the agent, once, and the agent's tab stays selected. For a private
  repository, Pane's browser needs you signed in to GitHub.
- **Pane's analytics** (its "Allow product analytics", under Privacy in Pane's settings) and **Pane's
  commit attribution and footer** (Pane as the committer in its own terminals, and the footer its
  commit button adds, under Worktrees & Git), each **On** or **Off** as Pane's settings file says,
  with **Turn off** while on. Turn off sets that switch off in `~/.pane/config.json` and no other
  setting (it rewrites the file with its keys in sorted order), and only while Pane is quit, since
  Pane rewrites the file while it runs: otherwise it says *Quit Pane first: it rewrites its settings
  while it runs. Or turn this off in Pane → Settings → Privacy.* (or Worktrees & Git). A Pane older
  than 2.4.221 has to be updated before its analytics can be turned off here, since it can turn them
  back on by itself. Nothing here ever turns a setting of Pane's on.
- A line each, when it applies: Pane's **Notify**, which adds instructions to your global `CLAUDE.md`
  and `AGENTS.md` so agents ask through Pane's cards (turn it off in Pane's settings if you don't
  keep Pane open); its **auto-pause**, with its hours. And always, what Nilbox tells Pane (below).

## What Nilbox tells Pane, and what it never does

Pane is an app on your Mac, and Nilbox tells it only what a launch needs: the repository names, item
numbers, prompt names, folders, the launch script's path, which agent runs, and pane and tab titles
of the launches it hosts, and with **Show the item beside the agent** on, the item's GitHub address.
That is:

- the pane and tab titles above, made of repository names, item numbers, prompt names and
  nicknames, and the agent's name;
- the folders (the clone and the worktree), and the launch script's path in the command it types
  (the prompt stays in its own file);
- which agent runs, Claude Code or Codex, so Pane can tell how it is doing;
- the item's GitHub address, made of names and numbers, only while **Show the item beside the
  agent** is on.

Never an item's title or text, a prompt, or a token. Like any terminal, Pane sees what the agent
shows in its tab, the prompt it started with and whatever it reads and writes included, and keeps
the tab's last screen after the agent ends. Nilbox keeps the IDs Pane gives each pane and
tab in its own database, to show a tab and to bring an archived pane back. Every call to Pane's tool
carries Pane's do-not-track switches (`DO_NOT_TRACK=1` and `RUNPANE_TELEMETRY_DISABLED=1`), and so
does a Pane Nilbox starts, which hands them to every tab, your own shells included, so tools there
that honor `DO_NOT_TRACK` send less. A Pane Nilbox starts gets only `HOME`, `PATH`, `USER`,
`LOGNAME`, `TMPDIR`, and `SHELL` of its environment, so no key or setting of Nilbox's reaches Pane's
tabs. A Pane you start yourself sends what its own analytics switch allows.

Nilbox never:

- uses Pane's own agent commands or the links that start an agent in Pane, so the access is always
  the profile's;
- has Pane remove a worktree, forces an archive, or downloads Pane's tool from anywhere;
- pins a pane, or changes a repository's settings in Pane;
- adds a clone or launches while Pane would write into your repositories' `AGENTS.md` files;
- turns a setting of Pane's on, or writes Pane's settings file but for **Turn off**;
- touches Pane's database, its socket, its MCP server, or its skills;
- runs a followed run, or a routine's agent in the background, in Pane.

## What Pane does on its own

Pane does some things Nilbox doesn't control, which are worth knowing:

- **A tab's shell starts in the worktree.** Pane starts each tab's shell in the pane's folder, so
  your shell's startup files and any per-folder hooks (`chpwd`, autoenv, a version manager) run
  there once, in the pull request's files, before the typed `cd ~` moves the shell out. Tools that
  ask before loading a folder's file (direnv, mise) still ask. An iTerm2 tab starts in your home
  folder.
- **A tab's environment.** Pane's tab shell is interactive, not a login shell. It gets your login
  shell's `PATH` (Pane asks for it once as it starts), but other variables only a login shell sets,
  from `.zprofile` or `.zlogin`, may be missing there. Variables set for the repository in Pane's
  Project Settings reach Nilbox's agents too; what a launch unsets (the API keys, another session's
  variables, the committer) is still unset.
- **Pane's Run button** runs the commands in the pane's own `pane.json`, `conductor.json`,
  `.gitpod.yml`, or `.devcontainer/devcontainer.json` when Pane's Project Settings for the
  repository leave its script empty. In an [outside contributor](outside-contributors.md)'s pane,
  those are the pull request's own files: don't click it there.
- **Pane may fetch** in a clone it shows, which moves remote-tracking branches, never a checkout.
  Nilbox may then see a pull request's branch move and read it again, one GraphQL point.
- **A launch in the clone** gets a pane of Nilbox's, `example-repo`, beside Pane's own main pane for
  that clone when Pane has one.
- **Pane's own additions to your agents.** As it starts, Pane adds its MCP server and skills to
  Claude Code's and Codex's settings, and with Notify on, its instructions to your global
  `CLAUDE.md` and `AGENTS.md`, each with its own switch in Pane; Pane's settings in Settings →
  Launching show Notify.
- **Pane's phone app** shows what Pane shows: the agents' tabs, and from Nilbox, names, numbers,
  folders, and pane and tab titles, and the item's page while **Show the item beside the agent** is
  on.

## The shells it works with

Pane types the command into your login shell: `$SHELL` when that file exists, else your account's
shell, and Nilbox finds it the same way. The command works in **zsh, bash, sh, ksh, dash, and
fish** (3.0 or newer). With any other login shell (nu, xonsh, elvish, ...), Pane's settings in
Settings → Launching say so, a launch is refused with *Pane runs your login shell, nu, and Nilbox's
launches need zsh, bash, sh, ksh, dash, or fish there. Choose another terminal in Settings →
Launching.*, and Open in terminal goes to Runs open in's terminal. Pane types the command once it sees what looks like your prompt, so startup files
that ask a question or print a banner can get it typed into them: quiet them, or choose another
terminal.

## Pane and your AGENTS.md files

Pane's **Publish Pane instructions to AGENTS.md** switch (off by default) writes Pane's section into
the `AGENTS.md` of each repository you add or select in Pane, and, with Pane's Notes on, into
`AGENTS.md` and `CLAUDE.md` in every pane's folder, Nilbox's worktrees included. Those are tracked
files, so an agent could commit Pane's block into someone's pull request. So Nilbox reads that
switch before each launch, and while it is on, doesn't use Pane: a launch or resume says *Pane is
set to write its instructions into your repositories' AGENTS.md files, which an agent could commit
into a pull request. Turn off "Publish Pane instructions to AGENTS.md" in Pane's settings, or choose
another terminal in Settings → Launching.*, Open in terminal goes to Runs open in's terminal, Add
clones to Pane says it won't add clones, and This Mac counts it as a problem. Nilbox never turns
the switch off for you.

## When something goes wrong

| Nilbox says | What to do |
|---|---|
| *Pane isn't installed. Install it, or choose another terminal in Settings → Launching.* | Install Pane from runpane.com into `/Applications` or `~/Applications`. |
| *Pane 2.4.212 is older than 2.4.221, the oldest that keeps its analytics off when asked. Update Pane, then launch again.* | Update Pane. |
| *Pane didn't start within 20 seconds. Open Pane once, then launch again.* | Pane's very first start can take longer: open it yourself once. |
| *Pane isn't answering. Wait a moment, or quit and reopen Pane, then launch again.* | Pane runs but didn't answer in time. |
| *Pane doesn't have example-repo yet. Add it in Pane, or turn on Add clones to Pane in Settings → Launching.* | [Your clone in Pane](#your-clone-in-pane). |
| *Pane keeps an archived pane for this folder and wouldn't bring it back. Restore or delete it under Archived Panes in Pane, then launch again.* | An archived pane holds the folder, and Pane wouldn't bring it back, or didn't say which pane it is. |
| *Pane is still opening the launch of example-repo #7 (Claude · Review) in this folder. Launch again once its tab is open.* | One launch opens in a folder at a time. |
| *Pane is still archiving this worktree's old pane. Launch again in a few seconds.* | The tidy-up after a removal holds the folder for a moment. |
| *Pane didn't confirm the new tab. It may still open; if no tab appears in Pane, launch again.* | A notice: the launch is recorded and followed. A tab Pane types later than two minutes starts nothing. |
| *Pane refused the launch: …* | Pane's own words follow. |
| *Pane answered in a way this version can't read. Update Pane and Nilbox, then try again.* | Pane and this Nilbox disagree on an answer's shape. |
| *Pane's settings file, ~/.pane/config.json, can't be read: …* | Repair it while Pane is quit; don't delete it, or Pane starts over with its analytics on. |
| *Pane runs your login shell, …* | [The shells it works with](#the-shells-it-works-with). |
| *Pane is set to write its instructions into your repositories' AGENTS.md files, …* | [Pane and your AGENTS.md files](#pane-and-your-agentsmd-files). |
| *That tab is gone from Pane: its pane was archived or the tab was closed.* | Show in terminal can't select it; Resume opens a new tab. |
| *Couldn't tell which Pane tab runs this session.* | Neither the agent's process nor Nilbox's record has the tab's IDs. |
| *Quit Pane first: it rewrites its settings while it runs. …* | Quit Pane, then **Turn off** again, or turn it off in Pane's settings. |
| *Pane is starting for a launch. Try again in a moment.* | **Turn off** never writes while a launch starts Pane. |

A tab that printed *…this session was started by Nilbox and has ended…* is Pane typing an old
command again ([above](#when-pane-quits-restarts-or-pauses)): use **Resume** in Nilbox.
