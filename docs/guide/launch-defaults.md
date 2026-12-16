# Launch defaults

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/launchdefaults`](../architecture/launchdefaults.md), [`internal/launcher`](../architecture/launcher.md)

**Settings → Repositories → Launch defaults** sets what launches use for an org's repositories,
or for one repository: the coding agent; a profile, a model, and extra flags for each agent; the
default prompt for pull requests, for issues, and for each situation a pull request can be in
(below); and the effort, plan mode, and worktree, which every agent shares. A repository can also
set its [base branch](#a-repositorys-base-branch), where its new work starts. Each value can also
inherit, and the form shows what it inherits and from where. The per-agent values sit on a tab per agent, so a repository can launch on your work
account with either agent. The launch menu's **Save these choices as the default for** saves its
choices for the repository or the whole org in one click, and says when a saved choice won't
change this item's launches: a setting the chosen prompt sets itself, or, for the org, one the
repository sets itself.

The agent resolves first, in this order: the launch menu's switch, the repository's launch
defaults, its org's, the default agent under **Settings → Launching**, and last Claude. Every
other launch setting is then that agent's, resolving in this order, the first that is set
winning:

1. the launch menu's choice for this launch;
2. the chosen prompt's launch settings (the agent's model, the effort, plan mode, worktree);
3. the repository's launch defaults;
4. its org's launch defaults;
5. the profile's own settings (model, effort, plan mode);
6. the app's settings under **Settings → Launching** (the agent's default profile, the prompt
   for each kind and each situation, and the worktree default).

The effort is shared, so a level only one agent has, such as Codex's `ultra`, is skipped with a
warning when the other agent launches, and that agent's own default is used.

Extra flags add up instead: the profile's, then the org's, the repository's, and the prompt's,
each the launched agent's own. Flags the launcher sets itself can't be added this way, and a
value starting with `~` is refused (as in `~/x` or `--add-dir=~/x`), since nothing expands it.
Neither can `--`, after which the agent would read everything as the prompt. The flags are
checked layer by layer and then all together, since an option ending one layer would take the
next layer's first word as its value. Each agent reserves its own flags:

- **Claude Code:** `--model`, `--effort`, `--worktree` (`-w`), `--name` (`-n`), the permission
  flags (`--permission-mode`, `--dangerously-skip-permissions`,
  `--allow-dangerously-skip-permissions`), `--print` (`-p`), `--background` (`--bg`), and the
  flags that pick the conversation, since each launch starts its own
  [followed session](following-a-session.md): `--session-id`, `--resume` (`-r`), `--continue`
  (`-c`), `--fork-session`, `--from-pr`, and `--teleport`; and `--desktop`, `--cloud`, and
  `--environment`, which move the session out of your terminal. A short option counts wherever
  Claude Code reads one, so `-r<id>` and the combined `-cw` are refused too.
- **Codex:** `--model` (`-m`), the permission flags (`--sandbox` (`-s`), `--ask-for-approval`
  (`-a`), `--dangerously-bypass-approvals-and-sandbox`, `--dangerously-bypass-hook-trust`,
  `--approve-for-me`, `--full-auto`, and `--yolo`), `--worktree` (`-w`), `--cd` (`-C`), and
  `--remote`; a `-c`/`--config` override of `model`, `model_reasoning_effort`, `service_tier`,
  `sandbox_mode`, `approval_policy`, `sandbox_permissions`, `sandbox_workspace_write`, or any
  `projects.*` key, in every spelling Codex reads (`-c key=value`, `-ckey=value`,
  `--config=key=value`); and any of Codex's command names as a word of its own (`exec`, `e`,
  `review`, `resume`, `apply`, and the rest), which would run that command instead of a
  session, without the launch's sandbox. Other overrides, such as `-c model_verbosity=low`, and
  `-p` (a Codex config profile) are fine.

## A repository's base branch

Most repositories work on, and open pull requests against, GitHub's default branch (`main` or
`master`). Some run a long-lived integration branch instead: work lands on `develop`, say, and
`develop` is merged into `main` for a release. For such a repository, set **Base branch** in its
launch defaults (open **Edit** on the repository's row, or **Add defaults** for
`acme-org/example-repo`). Leave it empty, its placeholder *GitHub's default*, and nothing changes.

It is a repository's setting alone: an org's form has no such field, and a repository never
inherits one from its org. The value must be a branch name git would take, such as `develop` or
`release/next`; the form says so when it isn't. The row's summary shows it as a chip, `base: develop`.

With a base branch set, Nilbox uses it in place of the default branch wherever new work starts:

| Follows the base branch | Stays on GitHub's default branch |
|---|---|
| The new worktree of an issue, a [dependency upgrade](deps.md), and a [security fix](security-alerts.md): each is made from `origin/develop`, fetched first | The [Release](release.md) page, and the release offered after a merge |
| The pull request those open: the starters run `gh pr create --base develop`, and *Work on an issue* says to open its pull request against it | The [Security](security-alerts.md) tab: whether a clone is current, the blast radius, and how an alert closes |
| The prompts' `.DefaultBranch`, so your own prompts name it too | [Repo scripts](repo-scripts.md)' `NILBOX_DEFAULT_BRANCH`, and their trust question |
| The [Deps](deps.md) page's versions, read at `origin/develop` | A pull request's own launch, which starts at its head and has a base of its own |

Where you see it:

- **Upgrade dependencies** says *Runs in a new worktree, deps-20261121, off origin/develop, this
  repository's base branch*, with **Change**, which opens **Settings → Repositories**.
- **Preview** in a launch menu, and the Security tab's **Fix**, say *Creates … from origin/develop,
  this repository's base branch*.
- The Deps page's row notes **base branch**. A clone that hasn't fetched `origin/develop` yet is
  read at its default branch instead, noted **base branch not fetched**; the upgrade's worktree
  still fetches `develop` before it starts.
- A launch whose base branch can't be fetched, and was never fetched before, fails with *Couldn't
  fetch origin/develop. This repository's base branch is set to develop in Settings → Repositories →
  Launch defaults.* Check the name, or that the branch is still on GitHub.

An issue's worktree made before you set the base branch is resumed as it is, from where it started.

The worktree drawer's *Behind origin/master*, and the branch cleanup's protection of a remote's
default branch, still go by origin's own default branch. Add the base branch to **Settings →
Worktrees → protected branches**, so that cleaning up merged branches never offers it.

Backups and the copy beside the database keep the base branch, and a backup from an older version,
which has none, leaves it empty.

## A situation's prompt

A launch for the situation an inbox card names, a pull request whose checks fail, that conflicts
with its base, that a reviewer asked to change, that a teammate asks you to review, or that you're
asked to review again, takes the repository's prompt for that situation, else its org's, else the
app's, and with none of those set, the pull request's prompt as above; the settings that prompt
brings follow it. So an org's prompt for pull requests doesn't beat the app's prompt for a
situation: a review prompt is the wrong one to fix checks with, and an org that wants its own sets
its own for the situation. A review you're asked for is the one exception: there, a repository's
or an org's own prompt for pull requests beats the app's prompt for the situation (though not their
own prompt for it), so a review prompt you chose for an org keeps running there. Only a prompt of
their own does: one that is the app's prompt for pull requests anyway, as **Review** saved beside an
org's profile and model, makes no such choice, and the app's **Review & fix** runs. To keep a
teammate's review requests on a review in an org, choose it for the org's **Prompt when you're
asked to review**. The app's prompt for each starts on its starter (Fix checks, Resolve conflicts,
Address review, Review & fix, Re-review).
Only a teammate's pull request, a member's or a collaborator's branch in the repository itself,
takes the situation of a review you're asked for: a bot's or an outside contributor's keeps the
pull request's own prompt, Review, since Fix pushes to the branch it fixes. The one exception is a
trusted bot's pull request whose checks fail and that doesn't conflict with its base: it takes the
situation of failing checks, as it does when the bot only assigns it to you, since its branch is
in the repository itself and its checks are what keep it from merging. **Settings →
Launching** sets each in **Prompt when checks fail**, **Prompt when it has conflicts**, **Prompt
when changes are requested**, **Prompt when you're asked to review**, and **Prompt when you're asked
to review again**, where **Same as pull requests** leaves that situation the pull request's prompt.
The form above has the same five, each **Inherit** naming what it inherits: the org's prompt for
the situation, else the app's, else *same as pull requests*.

A default that no longer makes sense, such as a profile that was removed or an agent this
version doesn't know, is skipped with a warning in the launch menu. The outside-contributor rule
applies above everything.

The form's last row, **Autopilot on outside contributors' items** (**Inherit · Off · On (plan
mode only)**), says whether an [Autopilot](autopilot/README.md) routine may run a coding agent on an
[outside contributor](outside-contributors.md)'s item in that org or repository. A repository's
choice wins over its org's, and with neither it is off: there is no app-wide switch, so it is
always a deliberate choice for a place you know, and the form shows what Inherit means there.
On still means plan mode: a routine never lifts the outside-contributor rule. The choice alone
makes a row worth keeping, and backups and the copy beside the database keep it.

Autopilot's agent steps take a routine's own choices where the launch menu's go, so *Inherit* in
a routine means exactly what a click would use, the repository's and the org's launch defaults
included.
