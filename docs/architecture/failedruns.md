# internal/failedruns

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/failedruns`](../../internal/failedruns) · Guide: [Fixing a failed run](../guide/notifications-page.md#fixing-a-failed-run)

`internal/failedruns/` finds the GitHub Actions run a notification says failed, for the dialog that
launches an agent to fix it. It keeps nothing on disk, knows no other service, and never writes to
GitHub.

## From a title to a run

GitHub's notification of a workflow run names no run: its subject has the type `CheckSuite`, no URL,
and a title such as *CI workflow run failed for main branch*, where a tag is called a branch too.
`github.ParseFailedRun` reads the workflow and the branch from it, a re-run's (*, Attempt #2*) and a
startup failure's titles among them, and [`internal/ghthreads`](ghthreads.md) puts them on the
window's `Thread.FailedRun`, with `Title` (`RunSubject.Words`, *CI failed on main*) and the item
whose worktree the branch was made in (`item.ParseWorktreeBranch`). So a list of failed runs, and
what each relates to, costs no request.

The bound `Find` asks GitHub only when the dialog opens. `(*github.Client).FetchFailedRun` lists the
branch's newest 50 runs with one REST request and picks the workflow's failed run that ended last by
the time the notification came (`pickFailedRun`; measured in December 2026, it comes 21 to 28
seconds after the run ends), or else the newest one started by then that was run again since, which
moved its end. Only when neither is there, as on a busy branch, does it ask once more, for failed
runs alone. Then one GraphQL query of one point reads the run's failed jobs and the first step that
failed in each, by its check suite, whether its ref is a branch or a tag of the repository now, and
the default branch. The same list says what became of the workflow since (`Since`): a newer run on
the branch, or the run itself run again, that passed or is still going. Every link is built from the
repository's name and GitHub's numbers.

A run whose head repository is another one is a fork's (`Run.Fork`): its branch is never looked up in
the repository, which may have one of the same name.

## The launch

`Found`, a function and not a bound method, returns a run `Find` found, by its key
(`owner/name/<id>`), from the latest 50 held in memory. Core's `launchRuns` adapts it to the
launcher's `RunReader`, so the prompt is filled in with what the user was shown and the launch asks
GitHub nothing. How the launcher plans it is in
[internal/launcher](launcher.md#a-failed-workflow-runs-fix), and what makes a prompt one for failed
runs in [internal/prompts](prompts.md#prompts-for-failed-workflow-runs).

`Run.StartsFrom` is the branch the fix starts from and opens its pull request against: the run's own,
when that is a branch of the repository's other than the default one. A run on the default branch, on
a tag, which takes no commit, or on a branch gone since starts where the repository's launches do.

## In the window

`lib/failedRuns.ts` works out a line's `RunRow` from what the window already holds: its **owner**, the
inbox's pull request on the run's branch (never a fork's), else the item whose worktree the branch was
made in; the **sessions** that fix it, a repository's own with the run's `Title`, launched since the
notification came, so an earlier failure's session says nothing of this one; and the **fix**, the
inbox's pull request on the branch of such a session's worktree. Nothing of it is stored. The chip,
the session, and **Fix…** are `FailedRunParts`, which `ThreadRow` loads with the first failed run's
line, since the toolbar's panel, which lists the same lines, is in the window's first paint.

`FailedRunDialog` launches a run of a pull request the inbox holds through the inbox's own launch for
failing checks (App's `fixChecksFor`, which the Security tab shares), so one pull request never has
two agents on two branches. Any other goes through `useRepoLaunch`, the hook the Deps page's upgrade
runs on too: resolve, plan, hold, and start, and a clone first for a repository with none.
