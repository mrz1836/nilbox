# The checks

[Docs](../../README.md) › [Architecture](../../README.md#architecture) · Code: [`internal/inbox`](../../../internal/inbox) · Guide: [Inbox cards](../../guide/inbox-cards.md) · See also: [internal/inbox](README.md), [internal/heldruns](../heldruns.md), [internal/review](../review.md)

What the inbox stores and shows of a pull request's checks beyond GitHub's own rollup: the workflow
runs GitHub holds for approval, those the user just approved, the runs a newer run replaced, and
each check's name for Autopilot's facts.

## Held workflow runs (migration `0101_inbox`)

A details read stores the runs GitHub holds for approval apart (`github.Checks`):
`item_details.checks_awaiting` counts those the user can approve from the review sheet,
`checks_awaiting_on_github` those GitHub approves only on its site, and `checks_held` lists each
with its workflow's name. The snapshot counts them again as each card is built, with
`heldruns.Count` over the held runs, the stored `merge_state`, and **Ignored workflows**
(`checks.ignoredWorkflows`, in the snapshot cache's `settingsKey`, so a change of the list builds
the next snapshot again from what is stored and asks GitHub nothing; the window reads it again as it
saves the settings, `inboxKey`): a run of an ignored workflow never counts, and one held on GitHub
counts only while GitHub reports the merge `BLOCKED`. The snapshot's `Checks.Awaiting` and
`AwaitingOnGitHub` carry what counts to the card, whose **{n} run(s) await your approval** (rule 6)
counts the first alone, while its track marks both held and says the second as **{n} workflow run(s)
waiting for approval on GitHub**; a run that doesn't count is in neither, so its checks read as they
are, its worst detail and rule 15 never see it, and a fork's approved pull request whose only held
run is one a review started reads **Approved · ready to merge**. A routine's facts count every held
run (`checks.awaitingApproval`), ignored or not, since either way the checks haven't all run. A row
stored before the squashed `0023_checks_awaiting_on_github` counts every held run as approvable,
and one stored before `0024_checks_held` has no names, so
its runs match no ignored workflow, until the next whole refresh reads its details again.

## Approved workflow runs (`approvals.go`)

Approving the runs from the review sheet starts them, but GitHub creates their checks only some
seconds later, so a read in between finds the head with no checks at all, often still holding a run
of an ignored workflow the sheet never approves; the checks follower reads a pull request with no
checks only while nothing is held and within `followUnchecked` of its last activity, which an
approval doesn't move, so the card would read **No checks** until the next whole refresh. So the
Actor notes each approval GitHub took (`Acted.RunsApproved`, `approvedRuns` in `approvals.go`, by
item ID with the head approved), and for `followUnchecked` after it the pull request is treated as
one whose checks are running: `ListRunningChecks` takes the noted IDs (`approved`) and the follower
reads it every round, whatever its checks and the runs still held, and every snapshot marks its
card's checks `PENDING` while its head, the one approved, has no checks yet. The mark is run state,
as `Item.Closing` is: `withRunState` applies `approvedRuns.mark` over a copy of the kept snapshot,
cloning a list and an item's details before it writes. Once a read finds the checks, the card shows
them as they are and the follower follows them as it follows any; the round that finds an approval
over lets go of it and tells the window, so a card whose checks never came shows none again. The
note is never stored: a restart's whole refresh reads every card anyway.

## Replaced runs (migration `0123_checks_rollup`)

A check run of a run that a newer run of its workflow replaced on the same commit, which GitHub
canceled, which failed in a run GitHub canceled, or which the newer run has a check run of the same
name for, counts as skipped ([replaced runs](../budget-and-github/README.md#replaced-workflow-runs)), so
where nothing
else failed, `item_details.checks_state` holds the state the other checks give, not GitHub's
`FAILURE`, and the card, its track, the checks follower (which follows a card while its state is
PENDING, as while the newer run goes), and a routine's facts (`checks.state`, `checks.failed`, and
`checks.failedNames`, so **Checks fail** never fires on it) all read it so. `checks_rollup` keeps
GitHub's own state (`Checks.GitHubState`), which the watch pass compares a routine's search
against. The migration copies `checks_state` into it, which held GitHub's state until then, and a
row's `checks_state` keeps GitHub's word until the next whole refresh reads its details again.

While the newer run of a run GitHub canceled still goes, before it reaches the job whose name the
canceled run's report failed under, GitHub's merge box still reads that report failing, but the card
reads the checks running: the review sheet matches names, and the details' counts take a
workflow's newest run still going after a canceled one to hold no failure, since they can't tell its
failures from the canceled run's report, which fails as a rule. So the card is PENDING, and the
checks follower reads the newer run's own verdict as it ends; a failure of the newer run's own reads
as running until then, though the review sheet names it at once.

## Check names

`github.FetchChecks` reads each pull request's checks on its head commit, a fragment of its own
(`CheckFields`) modeled on the review sheet's `checkList` selection, with each run's `startedAt` and
`completedAt` and each status's `createdAt`, under one alias per pull request (`node(id:)`) in
batches of 25, four side by side, a point each: whether a check is required takes the pull request's
own ID (`isRequired(pullRequestId:)`), which a fragment can't take, so each alias asks for it beside
the fragment, over the same contexts in the same order. A name repeats, once per event that ran it;
`item_checks` stores every run, and `facts.Build` dedupes them. `HeadChecks.Settled` is the newest
completion once every check has finished, stored as `settled_at`, by the facts' own rule
(`HeadCheck.Running`): a check runs while it is pending, or has no completion time and wasn't
skipped. A head with more than a page (100) of checks is read in part (`Complete` false): its names
are partial, so a negation over them is unknown, and it settles once every check read has finished
and the rollup over all of them (`HeadChecks.Rollup`, and the details' checks state for the facts)
says the rest have too, at the newest time read.
