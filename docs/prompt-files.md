# Prompt files

[Docs](README.md) › [Reference](README.md#reference) · See also: [Prompts](guide/prompts.md), [Backup files](backup-files.md)

A prompt file holds prompts in a portable form, so you can move them between Macs, share them,
or keep them in your own backups. The app writes one when you export prompts, reads one when
you import, and keeps one beside its database as `prompts.json`, a copy of your whole library
that it rewrites after every change. How the app uses that copy is in
[Keeping your prompts](guide/prompts.md#keeping-your-prompts). A [backup](backup-files.md) of your
whole setup holds one as its prompts section.

A prompt file is UTF-8 JSON. The app writes every field, so a file you open shows every
setting a prompt has, and you can edit one by hand.

<br>

## Example

```json
{
  "format": "nilbox.prompts",
  "version": 4,
  "exportedAt": "2026-11-08T17:00:00Z",
  "app": "v0.4.0",
  "defaults": {
    "pr": "Review",
    "issue": "Work on it",
    "checksFailing": "Fix checks",
    "replies": {"approve": "LGTM", "approve_bots": "Update OK"}
  },
  "startersAdded": ["review-pr", "work-on-issue", "quick-look", "fix-checks", "reply-lgtm", "reply-update-ok"],
  "slotsSeeded": ["checks_failing", "conflicts", "changes_requested", "review_requested", "rereview"],
  "prompts": [
    {
      "uuid": "6f9619ff-8b86-4d01-b42d-00cf4fc964ff",
      "name": "Look for security problems",
      "nickname": "Security",
      "appliesTo": "any",
      "body": "Look for security problems in {{.URL}}\n",
      "purpose": "agent",
      "action": "",
      "models": {"claude": "opus", "codex": "gpt-6-sol"},
      "effort": "high",
      "planMode": true,
      "worktree": null,
      "extraArgs": {"claude": ["--verbose"], "codex": ["--search"]},
      "starterKey": "",
      "createdAt": "2026-11-07T09:00:00Z",
      "updatedAt": "2026-11-07T09:30:00Z"
    }
  ]
}
```

<br>

## Fields

| Field | Meaning |
|---|---|
| `format` | Always `nilbox.prompts`. A file with any other value is refused. |
| `version` | The format's version: `5` for a file that holds a prompt for security alerts, or a default that names one, and `4` for any other, so a version of the app from before prompts for security alerts still imports every file that holds none. Version `1`, `2`, `3`, and `4` files still import (see [Older versions](#older-versions)). |
| `exportedAt` | When the file was written, as RFC 3339 in UTC. |
| `app` | The version of the app that wrote it. Informational only. |
| `defaults` | The app's default prompt for pull requests (`pr`) and issues (`issue`), each by nickname among the file's prompts, or `""`; its prompt for a pull request whose checks fail (`checksFailing`), that conflicts with its base (`conflicts`), that a reviewer asked to change (`changesRequested`), that a teammate asks you to review (`reviewRequested`), and that you're asked to review again (`rereview`), each by nickname and left out when none of the file's prompts is it (an older file has none); and `replies`, the default [review replies](guide/prompts.md#review-replies) by slot (`approve`, `approve_bots`, `request_changes`, `comment`, `nudge`, the comment a card's **Nudge** posts to the author of a pull request you requested changes on, `fix_started`, the comment a [fix pass](guide/fixing-a-pull-request.md#telling-the-author) tells the author with, and `approve_fixed`, the approval of a pull request a fix pass fixed), each by nickname; an older file has no `nudge`, `fix_started`, or `approve_fixed`. A slot whose default is none of the file's prompts is left out, as is `replies` when none is. `alerts` holds the default prompt for each kind of security alert (`dependabot`, `code-scanning`, and `secret-scanning`), the one the Security tab's Fix dialog starts with, each by nickname, and is left out when none of the file's prompts is one, as from every version `4` file. Beside them, `uuids` holds the UUID of each default's prompt by its slot (`pr`, `issue`, `checks_failing`, `conflicts`, `changes_requested`, `review_requested`, `rereview`, the replies' slots, and `alert_dependabot`, `alert_code_scanning`, and `alert_secret_scanning`), left out of an older file, so an import finds the default's prompt by its UUID too: among the file's prompts first, then, for one you left out of the import, the prompt in your library with that UUID. |
| `startersAdded` | The starter prompts the library had been given, by key. Restoring a library from the file keeps a starter you deleted from coming back. Only a whole-library file fills it in. |
| `slotsSeeded` | The situations (`checks_failing`, `conflicts`, `changes_requested`, `review_requested`, `rereview`) whose prompt the library had already set up, which it does once, on the situation's starter when it has one. Restoring a library from the file keeps a situation's prompt you cleared from coming back. Only a whole-library file fills it in, and it is left out when empty; a library restored from a file without it, as an older one, gives each situation its starter once. |
| `prompts` | The prompts, at most 1,000. |

Each prompt:

| Field | Meaning |
|---|---|
| `uuid` | The prompt's UUID, which names it for good: it never changes once the prompt has one, whatever it is renamed, reset, or imported over, so a routine that runs the prompt still finds it. A library it is imported into keeps it when none of its prompts has it, and otherwise gives the prompt a new one; a value that isn't a UUID is dropped the same way. Left out of an older file, whose prompts are each given one. |
| `name` | Its title, up to 80 characters on one line. |
| `nickname` | The short label the launch button shows, up to 20 characters. Nicknames are unique in a library, ignoring case. |
| `appliesTo` | `pr`, `issue`, or `any`; `repo` for an agent prompt for repositories, which a launch fills in for a clone rather than for an item, as an [upgrade on Deps](guide/deps.md) does, and which applies to no kind of item; or `alert` for an agent prompt for security alerts, which a fix of one of the Security tab's alerts fills in for the alert's repository and the alert, and which applies to no kind of item either. A reply's is `pr`, but a comment reply's, which may be for issues too; a reply is never `repo` or `alert`. |
| `alertKinds` | For a prompt for security alerts alone, the kinds of alert it covers: `dependabot`, `code-scanning`, and `secret-scanning` (a leaked secret, the generic ones among them), each once, in that order. Left out of every other prompt, so a file with no prompt for security alerts reads exactly as a version `4` file. |
| `body` | The prompt's text: a Go [text/template](https://pkg.go.dev/text/template) using the variables in [Prompts](guide/prompts.md). A prompt for security alerts whose text uses `{{.FixUnits}}`, as the `fix-repository-alerts` starter's does, fixes many alerts of one repository in one session, filled in with their checklist, and is a kind of alert's default only when you make it one: the file holds no field for it, which is read from the text. In the same way, a prompt for repositories whose text uses a failed run's variable, such as `{{.RunURL}}`, as the `fix-failed-run` starter's does, fixes a [failed workflow run](guide/notifications-page.md#fixing-a-failed-run). |
| `purpose` | `agent` for a prompt a launch fills in, or `reply` for a [review reply](guide/prompts.md#review-replies), the text a sheet fills in: a review's in the review sheet, or a comment's in the issue sheet. A reply has no launch settings. |
| `action` | A reply's review: `approve`, `request_changes`, or `comment`; `""` for an agent prompt. |
| `models` | The model it launches each coding agent with, keyed by agent: `claude` or `codex`. An agent left out inherits its model. |
| `effort` | The effort level it launches with, shared by every agent, or `""` to inherit it. An agent that lacks the level, such as Claude Code for Codex's `ultra`, launches with its own default. |
| `planMode`, `worktree` | `true` or `false` to turn plan mode or the worktree on or off, or `null` to inherit. |
| `extraArgs` | Extra arguments for each coding agent, keyed by agent (`claude` or `codex`), one per list item, added after the profile's and the launch defaults'. Each agent only ever gets its own. |
| `starterKey` | The starter it came from (`review-pr`, `work-on-issue`, `quick-look`, `fix-checks`, `fix-dependency-security`, `re-review`, `audit-major-update`, `fix-pr`; Autopilot's `heal-dependabot-pr`, `address-review`, `resolve-conflicts`, and `rerun-failed-jobs`; the replies `reply-lgtm`, `reply-update-ok`, `reply-needs-changes`, `reply-question`, `reply-nudge`, `reply-fix-started`, `reply-approve-fixed`, and `reply-needs-repro`; the prompts for repositories, `deps-minor`, `deps-major`, and `fix-failed-run`, which fixes a failed workflow run; and the prompts for security alerts, `fix-security-alert`, `fix-code-scanning-alert`, `remove-leaked-secret`, and `fix-repository-alerts`, which fixes many of a repository's alerts in one session), or `""` for a prompt someone wrote. |
| `createdAt`, `updatedAt` | When it was added and last saved, as RFC 3339, or `""`. Informational only. |

<br>

## Reading a file

- **Prompts are named by nickname and by UUID, never by a database ID,** so a file reads the same in
  any library. A prompt added keeps its `uuid` when no prompt in the library has it; one saved over
  a starter keeps the starter's own.
- **Fields the app doesn't know are ignored,** and a field left out takes its empty value. A file a
  newer version of the app wrote in the same version of the format still imports.
- **A newer version of the format is refused** with a message asking you to update the app. The
  version goes up only for a change an older app would misread, not when a field is added.
- **A starter's text an older version shipped comes in as this version's text.** A prompt whose
  `starterKey` names a starter and whose `body` is exactly that starter's text as an earlier version
  of the app shipped it gets this version's text, its title and settings as the file has them, so a
  file never brings back a text a later version fixed. One whose text was changed is imported as it
  is.
- **Nothing in a file is trusted more than what you type.** Each prompt is checked the way the
  editor checks one before saving. A title or nickname that is too long is shortened, a missing one
  is filled in from the other, and a prompt with no `appliesTo` applies to both kinds. A model,
  effort level, or extra flag the editor would refuse is left out, as is a setting for an agent this
  version of the app doesn't know, so a file can never loosen a session's permissions (with
  `--dangerously-skip-permissions`, `--sandbox`, or a Codex `-c sandbox_mode=...`, say). Text with
  problems is kept, to be fixed in the editor before it launches. A prompt for security alerts keeps
  the kinds of alert in its `alertKinds` this version knows, and one that names none of them, as one
  in a version `4` file edited by hand, fixes no alert until the editor gives it some; every other
  prompt covers none, whatever its file says. A reply whose `action` this version doesn't know
  becomes a reply for comments, and its launch settings are dropped. A reply other than a comment
  reply, or one whose `appliesTo` is missing, unknown, `repo`, or `alert`, applies to pull requests;
  a version of the app from before comment replies for issues reads every reply so, which leaves it
  for pull requests alone rather than misreading it. Each change is shown before you import.
- **The file's defaults are offered, never taken unasked.** An import lists each of the file's
  `defaults` that would change your library's (the default prompt for pull requests or for issues,
  the prompt for one of a pull request's situations, the prompt for a kind of security alert, or one
  of the default replies), but only where its prompt fits the slot: an agent prompt that applies to
  that kind of item (to pull requests, for a situation), a prompt for security alerts that covers
  that kind of alert, or a reply for that review that applies to pull requests. Each has a box,
  ticked to start with, and says what it replaces. A default follows its prompt through the import,
  to the free nickname a prompt is renamed to, or to the prompt your library already holds when it
  is left out as already there. A default whose prompt you untick isn't imported, and one your
  library already has isn't offered. In a [backup](backup-files.md), the prompts section takes its
  defaults as the import's mode says.
- **Files are at most 8 MB.**

**Import from a file…** also reads a copy of the app's database file, such as a `nilbox.db`
restored from a backup, whichever version of the app wrote it, without changing it. The
databases the app keeps beside its own (`nilbox.db.backup-…`, `nilbox.db.broken-…`, and
`nilbox.db.reset-…`) are listed under **Restore from a backup…** instead.

<br>

## Older versions

**Version 4** had no prompts for security alerts: no prompt in it has `appliesTo` `alert`, and it
has no `alertKinds` and no `defaults.alerts`. It still imports as it is, and the app still writes
it for every file that holds no prompt for security alerts and no default naming one: an export of
prompts for items and repositories alone, and the whole library of someone who never turned the
Security tab on, whose starters for security alerts are only added once it is on. An app that reads
version 4 refuses a version 5 file whole, with its message asking you to update the app, since it
reads an `appliesTo` it doesn't know as `any`, and would import a prompt for security alerts as one
a launch on any pull request or issue could use. A version 4 file that says `alert` anyway, which
no version of the app writes, is read as a prompt for security alerts, never as one for items, and
fixes the kinds of alert its `alertKinds` names this version knows, or none.

**Version 3** had no prompts for repositories: no prompt in it has `appliesTo` `repo`. It still
imports as it is. An app that reads version 3 refuses a version 4 file, since it reads an
`appliesTo` it doesn't know as `any`, and would import a prompt for repositories as one a launch
on any pull request or issue could use.

**Version 2** had no review replies: every prompt in it is an agent prompt, and it has no
`purpose`, `action`, or `defaults.replies`. It still imports, as agent prompts. An app that reads
version 2 refuses a version 3 file, since it would import replies as prompts a launch could use.

**Version 1.** Before the app launched more than one coding agent, a prompt kept one model and one list of
extra arguments, both Claude Code's:

```json
{
  "model": "opus",
  "extraArgs": ["--verbose"]
}
```

A version 1 file still imports: its `model` becomes `models.claude`, and its `extraArgs` list
becomes `extraArgs.claude`. The app writes version 5 or 4, as above, and a backup of the database
from before either change reads the same way.
