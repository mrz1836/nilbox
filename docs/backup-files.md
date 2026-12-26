# Backup files

[Docs](README.md) › [Reference](README.md#reference) · See also: [Backing up your setup](guide/backing-up.md), [Prompt files](prompt-files.md)

A backup file holds your whole setup in a portable form, so you can move it to another Mac, or
keep it with your own backups and bring it back later: your settings, your repositories, your
prompts and review replies, your launch defaults, your own scripts, and your Autopilot
routines (one an import adds or saves over arrives switched off, and one already the same stays
as it is, on or off). The app writes one from
**Settings → Back up and restore → Export…**, and reads one from **Import…** there. How an import
treats what is already on the Mac is in [Backing up your setup](guide/backing-up.md).

A backup is UTF-8 JSON, at most 16 MB, written readable only by you. Each category you tick on
export is a section of the file; one you leave unticked is absent.

<br>

## Example

```json
{
  "format": "nilbox.backup",
  "version": 1,
  "exportedAt": "2026-11-14T17:00:00Z",
  "app": "v0.4.0",
  "settings": {
    "defaultAgent": "claude",
    "defaultProfiles": {"claude": "default", "codex": "default"},
    "theme": "dark",
    "refresh": {"inbox": 300, "checks": 45, "releaseChecks": 45, "worktrees": 300, "notifications": 300, "serviceStatus": 1800},
    "watchPushes": true,
    "serviceStatus": {"off": [], "parts": ["github.pulls", "github.actions", "claude.api", "claude.code", "openai.codex-cli"]}
  },
  "repositories": {
    "cloneRoot": "~/projects",
    "locations": [{"path": "~/work", "kind": "folder"}],
    "pinned": ["acme-org/example-repo"],
    "muted": []
  },
  "prompts": {"format": "nilbox.prompts", "version": 4, "prompts": []},
  "launchDefaults": {"format": "nilbox.launch-defaults", "version": 2, "defaults": []},
  "scripts": {
    "scripts": [
      {
        "uuid": "5d2e8f41-7a63-4c90-9b18-e4f6a2c3d5b7",
        "name": "Fix all",
        "command": "magex format:fix && magex lint",
        "icon": "play",
        "scope": "all",
        "repos": [],
        "runsIn": "",
        "confirm": false
      }
    ]
  },
  "autopilot": {
    "format": "nilbox-autopilot/1",
    "exportedAt": "2026-11-14T17:00:00Z",
    "app": "v0.4.0",
    "routines": [
      {
        "uuid": "3a7f1c52-9d84-4e6b-8f21-6c0d5e9b4a13",
        "name": "Tell me about failing checks",
        "mode": "ask",
        "enabled": true,
        "spec": {
          "version": 2,
          "watch": {"sources": [{"lists": ["authored"]}]},
          "trigger": {"event": "checks_failed"},
          "conditions": {"match": "all", "of": []},
          "steps": [{"notify": {}}],
          "limits": {}
        }
      }
    ]
  }
}
```

The app writes every field of every section it exports, so a file you open shows each setting
as it was. The example leaves most out, as a file edited by hand may.

<br>

## Fields

| Field | Meaning |
|---|---|
| `format` | Always `nilbox.backup`. A file with any other value is refused, a [prompt file](prompt-files.md) among them. |
| `version` | The format's version, `1`. |
| `exportedAt` | When the file was written, as RFC 3339 in UTC. |
| `app` | The version of the app that wrote it. Informational only. |
| `settings` | Your settings ([below](#settings)). |
| `repositories` | Your clone folder, other repository locations, and pinned and muted repositories and orgs ([below](#repositories)). |
| `prompts` | Your prompt library, exactly as `prompts.json` holds it: a [prompt file](prompt-files.md) with its own `format` and `version`, its defaults (the default prompt for each kind of security alert among them), `startersAdded`, and `slotsSeeded` included. Its `version` is `5` when it holds a prompt for security alerts and `4` otherwise, as the file's own rule says, so a version of the app from before prompts for security alerts refuses the prompts of a backup that holds one, with its message asking you to update the app, as it refuses such a prompt file, and still takes the prompts of a backup that holds none. |
| `launchDefaults` | Your org and repository [launch defaults](guide/launch-defaults.md), exactly as `launch-defaults.json` holds them: `{"format": "nilbox.launch-defaults", "version": 2, "defaults": [...]}`, each default prompt named by nickname: a row's prompt for pull requests (`prPrompt`) and issues (`issuePrompt`), and its prompt for a pull request whose checks fail (`checksPrompt`), that conflicts with its base (`conflictsPrompt`), that a reviewer asked to change (`changesPrompt`), that a teammate asks you to review (`reviewPrompt`), and that you're asked to review again (`rereviewPrompt`). Those five are left out when they inherit, and a file from an older version, which lacks them, inherits them. Beside them, `promptUUIDs` holds each named prompt's UUID by its slot (`pr`, `issue`, `checks`, `conflicts`, `changes`, `review`, `rereview`), left out of an older file. An import finds each prompt among the file's own prompts first, then in your library by its UUID, then by its nickname. A repository's row may hold `baseBranch`, its [base branch](guide/launch-defaults.md#a-repositorys-base-branch) such as `"develop"`, left out when it uses GitHub's default branch, and in an older file; an import leaves out, with a note, one git wouldn't take as a branch's name, and one on an org's row. |
| `scripts` | Your own [scripts](guide/repo-scripts.md), in their order ([below](#scripts)). |
| `autopilot` | Your Autopilot routines, exactly as `autopilot.json` holds them ([below](#autopilot)). |

Every section is an object, or absent. The prompts, launch defaults, and Autopilot sections
keep their own formats and versions, so a newer prompt file inside an older backup is refused
by the same rule that refuses it on its own.

### Settings

Every setting but the window's memory, each under its own name. A setting left out is left as it
is on import; within `defaultProfiles`, `refresh`, and `integrations.switches` and `.paths`, so
is each entry left out.

| Field | Setting |
|---|---|
| `defaultAgent`, `defaultProfiles` | The coding agent launches use, and each agent's profile (by name). |
| `terminal`, `runsTerminal`, `worktreeDefault`, `followSessions`, `paneAddsClones`, `paneShowsItem`, `codexEffort`, `codexFast`, `claudeApiKey`, `codexApiKey` | Launching: the terminal app, the terminal followed runs open in (`""` for automatic), *Start in a worktree*, following sessions, whether a launch in Pane saves a clone Pane lacks and whether it shows the item's page beside the agent, Codex's effort and Fast mode, and whether an API key in your shell may sign Claude Code or Codex in. |
| `worktreeAutoCleanup`, `worktreeReviewCleanup`, `pullAfterMerge`, `branches` | Cleaning up worktrees after a merge and after a review, pulling your clone after a merge, and the branch rules (`own`, `pullRequest`, `merged`, `protected`). |
| `trustedBots` | The bots whose items are trusted, by login. |
| `snoozeDays`, `snoozeWake` | Snoozing (`commits`, `reviews`, `comments`, `ready`). |
| `sensitiveScope`, `sensitiveOff`, `sensitivePatterns` | Sensitive files: whose are checked, the built-in categories turned off, and your own patterns. |
| `menuBar`, `bannersOff`, `bannersOn` | The menu bar icon; the kinds of notification whose banners are off; and the kinds whose banners start off (the agent sessions', and the Security tab's new high alerts and fixes' alerts closed) that are on. An import turns a kind that starts on off when `bannersOff` lists it, and one that starts off on when `bannersOn` lists it. A file from an older version has no `bannersOn`: its `bannersOff` lists every kind it knew to be off, so it says what the sessions' kinds are, and every other kind that starts off, which it couldn't know, is left as it is. A kind this version doesn't know refuses the field, with a note. |
| `githubNotifications` | The GitHub notification rules: `read`, `auto`, `action`, `triggersOff`, `watching`, `botActivity`. |
| `refresh` | How often, in seconds, the app reads `inbox`, `checks` (the pull requests' running checks), `releaseChecks` (the Release page's running checks), `worktrees`, and `notifications` again, and how often it checks `serviceStatus` (the status pages of the services you watch); `0` turns either checks follow, or the status check, off. A file from an older version names the status check `githubStatus`, which is read as `serviceStatus` unless the file holds that too. |
| `watchPushes` | *Notice pushes from this Mac*: whether the app watches the branches of the inbox's pull requests in your clones, so one you push to is read again at once (`true`, the default). |
| `serviceStatus` | What the service status check watches: `off`, the status pages turned off (`github`, `claude`, `openai`), and `parts`, every part watched, across the services, by the app's own names for them (such as `github.pulls`, `claude.api`, or `openai.codex-cli`). `parts` is the whole list: a part it leaves out is unticked. A name this version doesn't know is left out of an import, with a note. |
| `mergeMethod`, `theme`, `textSize`, `toastSeconds` | Reviewing and appearance. |
| `celebrations` | *Celebrations*: how the app celebrates inbox nil, the end of the setup, and a release: `milestones` (confetti for an achievement, at most once a day, the default), `quiet` (flourishes and achievements, confetti only on asking), or `off`. The milestones themselves, the streak and the achievements, are history, and a backup never holds them. |
| `bypassOwn` | *Merge your own and bots' pull requests past the rules*: whether the review sheet's button merges past the branch's rules your own pull request when an approval from someone else is all it lacks, and a bot's you approved that the rules still hold back, where GitHub lets you (`false`, the default). |
| `nudgeAfterHours` | *Offer a nudge after*: how many hours a pull request you requested changes on has to be quiet before its card offers **Nudge**, `0` to `720`; `0` offers none, and `24`, the default, is a day. |
| `nudgeSnooze` | *Snooze after a nudge*: whether the nudge dialog starts with *Then snooze* ticked (`false`, the default). |
| `fixTellAuthor` | *Tell the author when a fix starts*: whether a fix pass on a teammate's pull request tells its author on GitHub, a comment that you're reviewing as the review starts and, once the agent starts fixing, a checklist in the description, unless its launch options say otherwise (`true`, the default). An outside contributor's pull request is told only when its launch's box is ticked. A file from before it has none, and importing it leaves the setting as it is. |
| `confirmPosts` | *Confirm before posting to GitHub*: whether the review and issue sheets ask before a button posts in your name (a review, a comment, or telling a fix pass's author), showing what it posts (`true`, the default). A merge and a close ask either way. A file from before it has none, and importing it leaves the setting as it is. |
| `inboxOrder` | How each inbox list (`reviewRequested`, `yours`) is sorted (`sorts`: `status`, `repo`, or `author`; a list sorted newest first, `recent`, is left out), the order of the statuses (`statusOrder`), which show one kind of item (`kinds`), how the Pinned group is sorted (`pinnedSort`: `recent`, `priority`, `repo`, or `kind`), and what its Priority sort ranks by (`priorityBasis`: `move`, `labels`, or `field`). A file from before the Pinned group has neither, and importing it leaves both as they are. A file from an older version names the lists sorted by project status in `statusSorted` instead, and each is read as sorted by `status`, unless `sorts` gives it a sort of its own. One older still names the former `authored` and `assigned` lists: `assigned`'s sort and kind are read as `yours`'s, unless the file gives `yours` a kind of its own, and `authored`'s are dropped. |
| `hiddenLabels` | The patterns of the labels the inbox's cards leave out (`*` any run of characters, `?` one, ignoring case), such as `size/*`. An empty list hides none. |
| `cardAvatars` | *Author pictures*: whether the inbox's cards show each author's picture (`true`, the default) or initials and the bot mark (`false`). |
| `cardDensity` | *Density*: how much room each of the inbox's cards takes, in both lists: `comfortable` (two lines, the default) or `compact` (one line). |
| `cardUnread` | *Unread dots*: whether the inbox's cards show a dot on an item with activity since you last opened it, with Mark as read and Mark as unread in its menu (`true`, the default), or neither (`false`). |
| `ignoredWorkflows` | *Ignored workflows*: the names of the workflows whose runs, held for approval, never count toward where a pull request stands on its card or in the review sheet, each matched whole and case-sensitively. An empty list, the default, ignores none. |
| `mergeBotsOn` | *Show when an auto-merge bot approved a pull request*: whether a pull request's card says **Auto-merge** when a bot on `mergeBots` approved it (`false`, the default). |
| `mergeBots` | *Auto-merge bots*: the logins of the bots that approve a pull request and merge it once its checks pass, such as `acme-org-automerge`, lower-cased, without `app/` or `[bot]`, at most 100. An empty list, the default, lists none. |
| `integrations` | Each integration's switch (`switches`), the copy of each tool you chose (`paths`, absolute, `""` for the one your shell finds), `runsIn`, `offerAfterMerge`, `magexTargets`, `repoFiles`, and `showRuns`. |
| `updateMode` | What the app does when a new version is out: `download` (download it and tell me), `notify` (just tell me), or `off` (don't check). |
| `autopilot` | Autopilot's settings: `enabled` (Autopilot (beta), which a file brings to this Mac with the rest: on, it shows and runs here), `paused`, `defaultMode` (`dryRun`, `ask`, or `auto`), `agentsAtOnce` (1 to 3), `runsPerDay` (1 to 200), `actionsPerDay` (1 to 2,000), `actionsPerHour` (10 to 300), `dailyCap` (`{"amount", "unit"}`: `0` for none, else 1 to 500 in `usd` or 100,000 to 50,000,000 in `tokens`), `keepAwake`, `holdOnOutage`, `catchUpHours` (1 to 168), `historyDays` (7 to 365), and `logDays` (1 to 90, never more than the history). The history and the logs are checked together, against this Mac's when the file holds only one. Let routines merge your own pull requests past the rules is never in a file: it stays as it is on each Mac. |
| `security` | The Security tab's settings: `enabled` (Security alerts (beta), which a file brings to this Mac with the rest: on, its first sweep runs at once), `sweepInterval` (how often it checks, in seconds: `600`, `900`, `1800`, `3600`, or `7200`), and `genericSecrets` (whether it reads the generic secret types too). |

### Repositories

| Field | Meaning |
|---|---|
| `cloneRoot` | The clone folder, with `~` for home. |
| `locations` | The other repository locations, each `{"path", "kind"}`, `kind` being `folder` or `clone`. The kind is worked out again on import. |
| `pinned`, `muted` | The pinned and the muted repositories (`owner/name`) and orgs (`owner`). |

### Scripts

`scripts` lists your scripts in their order, each with its `uuid`, which names it for good (left
out of an older file), and every field the script editor saves: `name`, `command`, `icon`
(`play`, `test`, `lint`, `build`, or `configure`), `scope` (`all`, `go`, or `repos`), `repos`
(`owner/name`, for `repos` alone), `runsIn` (`app`, `terminal`, or `""` for the setting), and
`confirm` (*Ask before running*). Its ID is this Mac's alone, and never in a file.

An import finds a script by its `uuid` first. One the same as the script here with that UUID is
left as it is; one changed since is saved over it under Replace, keeping its UUID, so a routine
that runs it still does, and under Merge, which never changes your own, it is added as a copy
with a UUID of its own. A script whose UUID no script here has is matched as before: Merge skips
one identical to a script here, and Replace keeps it. A script added keeps its `uuid` when no
script here has it.

### Autopilot

The Autopilot section is the routines' own format, the one `autopilot.json` beside the
database holds, so a routine moves between Macs whole. **Export…** and **Import…** offer it
as **Autopilot routines**, and the copies the app saves before an import or a reset hold it
too. A routine an import adds or saves over arrives switched off, one already the same is
left as it is, and a routine's history never travels with it.

| Field | Meaning |
|---|---|
| `format` | `nilbox-autopilot/<version>`, `nilbox-autopilot/1` today. Another value is refused, and a newer version asks you to update the app. |
| `exportedAt`, `app` | When it was written, as RFC 3339 in UTC, and the version of the app that wrote it. Informational only. |
| `routines` | The routines, in their order. |
| `prompts` | Only in a file the Autopilot tab's **Export…** wrote with **Include the text of the prompts they run**: the prompts its routines name by nickname, in the [prompt file format](prompt-files.md). Never in a backup or the copy beside the database, whose prompts travel in their own section and file. |

The Autopilot tab's **Export…** and **Import routines…** read and write the same format on its
own, one routine or all of them, outside a backup. Such an import says first what would
arrive, and maps each prompt, profile, or agent its routines name that this Mac lacks to one
it has or to inherit; its `prompts` arrive only where no prompt here has the nickname, and
every routine arrives switched off, added at the end of the list under its name, or another
when a routine here has it.

Each routine has its `uuid`, which names it for good (left out of an older file; a routine
brought back or imported keeps it when no routine here has it, and is otherwise given a new
one), its `name` (unique, ignoring case), `description` (left out when empty),
`mode` (`dryRun`, `ask`, or `auto`), `enabled` (whether it was on where it was exported),
`template` (the template it was made from, left out for none), and `spec`, its definition: one
JSON object with its own `version` (`2` today; this version of the app reads a version `1` spec
as well, and an older one reads a version `2` spec as made by a newer version, left as it is),
naming each prompt by its `uuid` beside its nickname or starter, each of your scripts by its
`uuid` beside its ID and name, and profiles by agent and name, so it works on another Mac: a
UUID this Mac doesn't know falls back to the name. A routine has no ID and no account in
a file, and never its history: what it matched, ran, or was told. Nor does a file hold your
confirmation that a routine may merge your own pull requests past the rules (its Merge it's
`allowBypass`): a routine with that tick arrives asking for it again, and merges only what
GitHub allows until you save it, confirming it.

An import matches routines by `uuid` first, then by name, ignoring case in any alphabet, each
routine here matched once. A routine found by its UUID keeps its name here and its history,
whatever it was renamed to since the backup; one added takes a free name. A prompt a routine
names is found first among the prompts the same file brings, so a prompt the import renames
(as "Review 2" beside your own "Review") stays the one the routine runs. A routine the same as
the file's (its `spec`, `description`, and `mode`) is left as it is, on or off, under either
mode; any other match is saved over and switched off, and a routine this Mac lacks is added,
switched off. Replace also deletes the routines the file doesn't name. A routine here that a
newer version of the app wrote is never saved over or deleted: it is left as it is, with a
note. One of the file's whose `spec` this version can't read (as one a newer version wrote,
or one that no longer passes its checks) is left out with a note, as is a second routine of
one name; a `mode` this version doesn't know takes the mode new routines start in, and a
routine with a step this version can't run yet arrives in Dry run. A `spec` that loads is
stored as the app writes one, its lists sorted and its texts trimmed.

<br>

## What a backup never holds

- **Your GitHub sign-in.** The app never stores a token: it borrows one from `gh` each time.
- **Caches and mirrors.** The inbox, the review sheet's diffs, the issue sheet's views, profile
  pictures, and the mirror of your GitHub notifications are read from GitHub again.
- **History.** Runs, agent sessions, notifications, worktree records, Autopilot's history
  (what each routine matched, ran, and did), and the inbox's milestones (the streak, the count,
  and the achievements unlocked).
- **Per-item triage.** Snoozes, dismissals, and pins hang off the inbox's cached items.
- **Agent profiles.** They are found in your home directory on every start.
- **Script trust.** A file from elsewhere could otherwise pre-approve a repository's command,
  so each repository command asks again before its first run.
- **The window's memory.** Its size, folded sections, tips put away, the Notifications page's
  tab, the Scripts tab's last page and clone, the order the Release page lists its
  repositories in, and the order the Deps page lists its clones in.
- **Tool detection and install records.** The app finds the tools again.
- **The app's own updates.** When it last checked, the version it last told you of, Later, and
  the downloaded update: the next check finds them again.

<br>

## Reading a file

- **Nothing in a file is trusted more than what you type.** Each setting is checked the way its
  setter in Settings checks it, each prompt the way the editor checks one, each launch default
  the way a restore checks one, each script the way the script editor does, and each routine
  the way the routine builder's save does. A value the app
  would refuse is left out, and the import dialog names it before you import: a setting this
  version doesn't know, a profile that isn't on this Mac, a copy of a tool that isn't a program
  here, a repository location that doesn't exist here, or a prompt a launch default names that
  isn't in the library (that launch default inherits it).
- **Fields the app doesn't know are ignored,** and a section the app doesn't know is ignored too,
  so a file a newer version wrote in the same format still imports.
- **A newer version of the format is refused** with a message asking you to update the app.
- **An import reads the file again,** and refuses it when it changed since you opened it.
