# internal/budget and internal/github

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/budget`](../../internal/budget), [`internal/github`](../../internal/github) · Guide: [The item menu and edits on GitHub](../guide/item-menu.md), [The window](../guide/window.md) · See also: [Performance](../performance/README.md)

`internal/budget/` keeps the GitHub API budget current. The one shared `github.Client` hands every
response's rate-limit reading, and what the request spent, to its `Tracker` (`github.RateObserver`),
whose state the `Saver` keeps across runs, and whose `Warner` tells the user when something else
spends a budget fast enough to run it out before it refills.

Every GitHub request goes through `(*github.Client).do`, apart from three reads that aren't the API
and carry no token: a profile picture (`FetchAvatar`, by the URL GitHub gives: the user's own, and a
bot author's, which the item fields ask GitHub for, since the avatar host answers a bot's login with
a generated pattern; and anyone's by login through `FetchLoginAvatar`, which builds the avatar
host's URL itself and refuses a login no user could have, such as a bot's; either way https on the
avatar host alone, every redirect on it too), a public release file (`DownloadAsset`, https only,
its host and every redirect's on `DownloadHosts`), and a status page's summary (`FetchStatus`:
GitHub's, Claude's, or OpenAI's, https on one of `StatusHosts` alone, a clean absolute path, every
redirect on the request's own host, at most 1 MiB, conditional on its last ETag, so a 304 carries no
body). Never build an HTTP request anywhere else, nor run `gh api`;
`internal/repoguard/githubrequests_test.go` fails the build if anything does.

Every write goes through the `WriteGate`, a REST one through `edit` and a GraphQL mutation through
`mutate` (`postGraphQL` refuses a mutation), but the chore lane's: marking a notification thread
done or read, sent only by a rule the user turned on or by the user's click, goes through `chore`
and the client's own `ChoreGate` (nil refuses every chore), whose `AllowChore` paces it apart from
the edits, with counts of its own (50 a minute, 300 an hour, a second apart), the same reserve, and
the same hold, so a wait GitHub asks of either lane stops both;
`internal/repoguard/githubwrites_test.go` keeps it so. The mutations are auto-merge
(`EnableAutoMerge`) and a draft's change (`MarkPullReady`, `ConvertPullToDraft`), which GitHub's
REST API can't make, `draftError` wording a refusal with GitHub's own message; its answer brings the
pull request's `updatedAt`, which the inbox makes the card's last activity.

The edits' own lane (`AllowWrite`) sends at most `budget.WritesPerMinute` (60) a minute and
`WritesPerHour` (400) an hour, Autopilot's included: under GitHub's own limits on requests that
create content (80 a minute and 500 an hour), with room left for the user's other tools, which share
them. The reserve every lane keeps is `budget.Reserve(limit)`, a hundredth of the budget's limit
and never under 10 points (50 of a 5,000-point budget): an edit or a chore is refused while the
budget it spends from (the REST budget for `edit` and `chore`, the GraphQL budget for `mutate`), as
last read, is down to its reserve, until the budget refills, so that much is left for everything
else signed in as the user (`gh`, coding agents). Every change a lane allows is counted, sent or
not, so the pace errs on the side of fewer, and a refusal says when the next may go, in words and
as `budget.RetryIn`: the longest wait when several limits refuse at once.

A bulk mark (Mark all done) sends the same `DELETE` (`MarkThreadDoneInBulk`), through `chore` with
its lane named last, which asks the gate's `AllowBulkChore`: a third lane, the bulk lane
(`budget.BulkPerMinute` 40, `BulkPerHour` 1,200, `BulkGap` 1.5 seconds apart), so a long job never
uses up the chores clicks and clears send. It keeps the reserve and the hold, and the two
notification lanes never send within `ChoreGap` of each other. The pace is safe for a half-hour job:
a `DELETE` costs 5 of GitHub's 900 REST points a minute, so 40 a minute spend 200; one every 1.5
seconds is slower than the one a second GitHub asks of a client that writes many times; and marking
done creates no content. The lane's times are kept with the rest of the budget's state
(`savedState.Bulk`), so a job that goes on after a restart keeps its pace, and the window sees them
as `Gauge.Bulk`.

The notifications listing is conditional (page 1 sent with its last ETag as `If-None-Match`, through
`do`'s `withETag`: measured in November 2026, github.com answered `If-Modified-Since` with a charged
200 and `If-None-Match` with a free 304), and a 304 spends nothing, but says only that page 1 is as
it was. `ThreadQuery.Before` lists only the threads updated before a time (GitHub's `before`, in
whole seconds, UTC), which a bulk mark reads past the mirror's cap with, and such a listing is never
conditional, nor keeps its ETag; `internal/repoguard/githubnotifications_test.go` holds the client
to `GET /notifications` and `DELETE` and `PATCH` on `/notifications/threads/{id}`, each write sent
by `chore`. GitHub has no call that marks many done, and the client sends neither of those that mark
many read (`PUT /notifications`, `PUT /repos/{owner}/{name}/notifications`).

Every request carries what it was sent for (`github.WithPurpose`: the inbox's refresh, the routines'
searches, the checks follower, Autopilot's own reads, one of the Security tab's three reads, which
name their own, [below](#security-alerts), or a fix pass telling its pull request's author,
`PurposeFixes`), and the `Tracker` splits each budget's spend by it (`Reading.Purposes`, which add
up to `Spent`: the Security tab's three reads count as one share, `Security`, the fix passes' as
`Fixes`, and a purpose the gauge has no share for counts in `Other`; a restart keeps each apart);
the budget menu says Autopilot's share in one line, only once it spent something, and the Security
tab's and the fix passes' in one each (their GraphQL points and REST requests since each budget
refilled, a free 304 counting nothing), only once they spent something.

A fix pass (see [`internal/fixes`](fixes.md)) tells its author with the comment `AddComment` posts
and its own section of the pull request's description: `FetchPullBody` reads the description, its
state, `viewerCanUpdate`, and `updatedAt`, which tells the inbox whether anything the user hasn't
seen happened before the write (one GraphQL point), before the comment and right before
`EditPullBody` writes it (one REST
`PATCH /repos/{owner}/{repo}/pulls/{number}` through `edit`, its refusals worded as an edit of the
description, `describeError`, and its answer's `updated_at` returned for the inbox's seen stamp).
GitHub takes no version to pin the edit to, so the read right before keeps the window in which an
edit of the author's could be lost to milliseconds. `IsRefused` tells a write GitHub refused for
what it is (404, 410, 422, a 403 that isn't a rate limit, or one the client refused before sending)
from one a later try may get through, which the fix passes try again on their own.

## The token and the account it belongs to

The token is the GitHub CLI's, borrowed and kept in memory only. `github.TokenSource` runs
`gh auth token --hostname github.com` and hands what it prints to every caller for
`github.TokenTTL` (10 minutes), and callers that ask while `gh` runs share that one run. It asks
`gh` again sooner once the token is dropped:

- `WithToken` runs a call with the token, and when GitHub refuses it as bad credentials
  (`IsBadCredentials`: a 401, or a `Bad credentials` message) it calls `Forget` and runs the call
  once more with a fresh token. `Forget` drops the token only when it is the one held, so callers
  refused with the same old token never throw away one borrowed since.
- A token borrowed before `gh`'s hosts file changed is never handed out again: core hands the
  source the file `GHHostsFile` finds (`WithHostsFile`: `hosts.yml` in `GH_CONFIG_DIR`, else in
  `XDG_CONFIG_HOME/gh`, else in `~/.config/gh`), whose size and modification time each `Token`
  compares with what they were as the borrow began, and `gh auth switch`, `login`, and `logout`
  rewrite it.
- `Core.Close` calls `Clear`, which drops the token, whatever it is, as the app quits.

A missing `gh` is `ErrGHNotFound` and a `gh` with no token `ErrNotLoggedIn`, each with a sentence
for the user, and neither carries the command's output. A `Token` prints as `[redacted]` in every
format, and every error that leaves the package is scrubbed of the token's text (`Redact`).

`github.ViewerCache` (`internal/github/viewercache.go`) remembers the account the last token it was
told of belongs to, so its holder asks GitHub who a token is (`FetchViewer`, one GraphQL point)
only for a token it hasn't seen. It keeps the token in memory alone, as the `TokenSource` does, and
only compares it (`Token.Same`, in constant time); the zero value is ready. The inbox holds one
(`Service.viewers`), which each refresh tells of the inbox query's viewer and which an edit checks
against the account whose inbox the user sees (`checkViewer`), so an edit never acts for another
account after `gh auth switch`; the GitHub notifications' service (`internal/ghthreads`) holds
another.

## The budget the window shows

`budget.Service` is the `Tracker`'s bound face. `Gauge` returns every budget (`GraphQL`, the REST
budget as `Core`, and `Search`) as the app's latest responses left it, with what the app spent from
each since it last refilled (`Reading.Spent` and `Requests`; `Complete` is false when the app opened
after the budget last refilled, so it missed what was spent before); what the last whole inbox
refresh cost (`Gauge.Refresh`: its GraphQL points and how many items it tracked, which the inbox
records with `Tracker.Refreshed`); `RefreshesPerHour`, an hour divided by the inbox's refresh
interval as Settings → Refreshing sets it now, from which the window works out the app's hourly
pace; and the three lanes (`Writes`, `Chores`, `Bulk`, each with the REST budget's reserve as
`Writes.Reserve`). `Check` reads every budget from GitHub's `GET /rate_limit` (`FetchRateLimits`,
which costs no budget, through `WithToken`) unless all three were read within `budget.FreshFor` (10
seconds), and calls that come while one runs share it; the readings reach the `Tracker` through the
client's `RateObserver`, as every response's do, and a failed read returns the gauge as it was, with
the error. The window reads `Gauge` again on each `event.BudgetUpdated`, which the `Tracker` emits
on every change (`lib/useBudget`), and its budget menu calls `Check` as its panel opens and every 30
seconds while it stays open (`checkEveryMs`). Nothing reads `GET /rate_limit` while the panel is
closed: the toolbar's gauge follows the app's own responses, the inbox's refresh for GraphQL and
the notifications' conditional read for REST.

### A budget GitHub counts in two windows

GitHub sometimes counts one budget in two hourly windows at once, each with its own reset and its
own count, and answers each request from one or the other by turns: two identical requests a moment
apart can report 135 used, refilling in 15 minutes, and 338 used, refilling in 55. Its rate limit
endpoint and a `rateLimit`-only query take turns as well. So the `Tracker` holds each budget's
windows apart (`Tracker.budgets`, keyed by the reset each reading names): a reading updates its own
window, the newest reading of it winning (the one with the most used), and counts its request's
spend there, so the app's share in each window stays right, and no report of one window replaces
another or clears what the app spent in it. A reading of a window not held adds it, unless that
window is over already, which makes it a late answer, dropped. Adding one lets go of every window
over by then, and of the one reported longest ago while `maxWindows` (3) are held.

The gauge shows one window of each budget (`shownLocked`): of those
reported within `unseenFor` (15 minutes) of the budget's newest report, the one still running with
the least left, since a request may count against either, else the one that refilled last. The
edits' and chores' reserve checks use the same window. A window no response reported for longer,
while another of its budget was, is an account's the token no longer belongs to, as after `gh auth
switch`, so the new account's windows take over within `unseenFor`; until then the gauge shows the
lower of the two. `Check` counts a budget as read when any of its windows was.

At startup core starts the `Tracker` from the state the `Saver` kept (`Restore`, from the prefs key
`budget.state`), every window of each budget with what the app spent in it. The state lists the
window the gauge shows first, so a build that holds one window per budget, which takes a budget's
first entry, keeps that one, and the state's version stays 1. Without a state it can read, as on
the first run of a build that keeps it, it seeds it from the readings the last refresh stored
(`Tracker.Seed`), each for a budget it has no reading of yet, so the window shows them until the
first response; a seeded budget counts nothing the app spent, which was spent in another run.

### A budget draining fast

Everything else signed in as the user (gh, a coding agent, another app) can spend a budget much
faster than the app does: one `gh project item-edit` that names its project field by name reads the
project's fields and its first hundred items to find the field's ID, which GitHub prices at about
100 GraphQL points. The `Tracker` tells when that pace would run a budget out before it refills, from
the readings the app's own responses carry, so it costs no request (`drain.go`).

- **Samples.** Each window keeps, in memory only, what it had used and what the app had spent of it
  (`held.samples`, `note`), taken as a reading lands: the newest moves along until it is
  `sampleGap` (a minute) past the one before, so a refresh's burst of responses keeps one, and none
  older than `paceSpan` (15 minutes) is kept. A restart starts them afresh.
- **The pace.** `held.drain` compares the oldest sample within `paceSpan` of now with the newest.
  The window drains when they are at least `minPaceSpan` (5 minutes) apart, everything else (what
  was used, less what the app spent) used at least `drainShare` (10) percent of the budget between
  them, and at the pace of everything spent, the app's included, what is left runs out before the
  window refills. Only GraphQL and REST drain (`drainBudgets`): the search budget's window lasts a
  minute. A pace whose newest sample falls out of `paceSpan` ends by itself.
- **The gauge.** `Reading.Drain` is the drain of the window the gauge shows (`Draining`, what
  everything else used as `Others` and the app as `Mine` over `Minutes`, and `RunsOutAt`), the zero
  value while it doesn't drain. The window marks the toolbar's gauge with a dot, names the budget
  in its label, and words it under the budget in the panel (`lib/budget`'s `drainOf`, `BudgetMenu`,
  and `RateGauge`'s `DrainLine`).
- **The notification.** The `Warner` (`NewWarner`, tracked work beside the `Saver`) waits for a
  signal on `Tracker.looks`, which each change sends without waiting, and asks `Tracker.alerts` for
  each budget draining now in the window the gauge shows, none for a budget told of within
  `warnEvery` (an hour, `Tracker.warned`, in memory). Each `Alert` holds its sentence (*Something
  signed in as you, not Nilbox, used 1,490 GraphQL points in 10 minutes.*), what follows (*At this
  pace it runs out around 12:51 PM, before it refills at 1:00 PM.*, in the clock's own time zone),
  and a `Key` of the budget and its window's reset, so a restart never tells the same window again.
  Core's `budgetAlerts` (`internal/core/adapters_budget.go`) hands it to the notifications'
  `Dispatcher` as `budget_draining`, an entry about no item, whose banner shows while that kind is
  on ([`internal/notify`](notify.md)); a click on either opens the API budget's panel.

## Held workflow runs

GitHub's approve endpoint (`POST .../actions/runs/{id}/approve`, `ApproveWorkflowRun`) takes only "a
fork pull request" or a run "queued by the Actions bot", in its own words, and refuses any other run
it holds, as one a review (`pull_request_review`) started in the base repository, even on a fork's
pull request. The details fragment reads, of each head commit suite, its creator's login and its
run's event, and the pull request's `isCrossRepository`, none of which costs a point (measured in
November 2026), and `suiteHold` tells the held runs (suites that ended `ACTION_REQUIRED` with a run)
apart: a `pull_request` run on a fork's pull request, or one whose suite `github-actions[bot]`
created, is approvable (`Checks.Awaiting`); any other waits for approval on GitHub
(`Checks.AwaitingOnGitHub`, `UnrunSuite.OnGitHub`). The fragment reads each run's workflow's name
too (`workflowRun { workflow { name } }`, one object, which GitHub's point formula never counts),
and `Checks.Held` lists the held runs with it, for the ignored workflows (internal/heldruns). A run
waiting on a deployment environment's reviewers hasn't ended, so it is neither: its job's check
counts as running. A refusal for what the run is still comes back as a 403 or 422 like any other,
with no code of its own, so `approveError` tells it by GitHub's message ("fork pull request") and
wraps `ErrRunNotApprovable`, keeping GitHub's words.

## Replaced workflow runs

When a workflow sets `concurrency: cancel-in-progress`, a newer run of it on the same commit cancels
the older one, as when two `pull_request` events start it seconds apart. The canceled run's check
runs stay on the commit beside the newer run's, and GitHub's rollup counts each as `CANCELLED`,
which it fails on, and so is a job that still runs to report the others' results (an "All tests
passed" job that needs them, `if: always()`) and fails on their being canceled: the rollup's state
reads `FAILURE` though the newer run passed. GitHub's merge box and its required checks read only
the newest check run of a name, so `replaced.go` counts a check run of a run a newer run of its
workflow replaced as skipped when GitHub canceled it, or its whole run and it failed
(`failedInCanceled`), neither reaching a verdict, or when a newer run of the workflow has a check
run of the same name (`commitRuns`, `newestNames`), which speaks for it, a failure included. A
workflow is known by its ID (`workflow { databaseId }`, its name where GitHub gives none), and a run
is newer by its check suite's ID, which GitHub numbers as it makes them. A replaced run's other
check runs count as GitHub counts them; a run canceled with no newer run (by hand, say) still fails.

The review sheet's list (`checkList`), the check names (`CheckFields`), and a merge past the rules
(`OwnMergeFields`) read each check run's name and its suite's ID, conclusion, and workflow, and mark
each replaced one (`CheckSkipped`, `RollupContext.Replaced`); the review sheet also leaves a
replaced run that ran no check out of `Unrun`, and the window tags each replaced one **replaced**,
the only check run that counts as skipped in a state other than `SKIPPED`. A card reads the rollup's
counts by state, not its checks, so it can't match names. It tells that every failed check run is
replaced (`failuresReplaced`) when every head commit suite that can hold one was replaced by a newer
run of its workflow and was canceled, or the newer run finished, not held for approval
(`finishedRun`), and there is at least one: the newer run ran the workflow's jobs again on the same
commit, so it has a check run of each name the older one has. A suite can hold one when it ended in
a conclusion a failed run can end a suite in (not passing, neutral, or skipped, nor a run held for
approval, which ran no check), or when it is still going and has started (`status` neither `QUEUED`,
`REQUESTED`, nor `PENDING`, the way an app's suite that never runs stays). The newest run going
after a canceled one holds none ([why](inbox/checks.md)). Short of that, it tells that every
canceled check run is replaced (`canceledReplaced`): every suite that ended in a conclusion a
canceled run can end a suite in is a replaced run, a suite still going taken to hold none. Either
holds only when the commit has no more suites than the first 50 read (`totalCount`). Then the failed
check runs, or the canceled ones, move to `Checks.Skipped`, and where nothing else failed,
`Checks.State` is what the rest say (PENDING, EXPECTED, or SUCCESS), while `Checks.Rollup` keeps
GitHub's word, which a routine's watched search compares against
([`internal/inbox`](inbox/README.md)). Otherwise the card counts them all as failing, as GitHub
does. The fields are scalars, which cost nothing: a batch of 25 pull requests' details cost the same
points with them and without, in about the same time, and a read of one pull request's review sheet,
check names, or merge state one point (measured in November 2026); a suite's `status` and
`conclusion` came later. A count of each suite's canceled check runs would have told the card
exactly, but GitHub took about 1.5 seconds longer for each batch of 25. The release reads leave
GitHub's counts and state as they are.

## How an issue is planned

The details fragment reads, of each issue, what GitHub's sidebar shows beyond its projects
(`issueInfoFields`, `github.IssueInfo`): its type, milestone, parent, the open issues it is blocked
by and blocking (`issueDependenciesSummary`), and its values in its organization's issue fields
(`issueFieldValues`, single select, multi select, number, text, and date). All are single objects
but the field values, one connection per issue, and a batch's price stays where it was (measured in
November 2026: 1 point for 25 issues with them and without, 2 with the projects either way). Each
kind of field value aliases its value apart (`number`, `text`, `date`) so values of different types
never share a name. Because the fragment is shared, a card's own read and the issue sheet's view
read them too. The inbox stores them as one JSON object, `item_details.issue_info` (migration
`0104_issue_info`), and the card's peek shows them as **The issue**, in the column a pull request's
change takes.

## An issue's closing pull requests

The issue's part of the fragment also reads the first five open or merged pull requests that close
it once they merge (`closingPullsField`, GitHub's `closedByPullRequestsReferences`, aliased
`linkedPulls` so it never meets the issue sheet's own `fixes`, which take other arguments), each
with who opened it and whether its branch is in a fork. Measured in November 2026, it leaves a
batch's price where it was (1 point for 25 issues, 2 with the projects); the same link read on a
pull request's side (`closingIssuesReferences`) would cost a point more a batch, so it is read on
the issue's side alone. The inbox stores them in `item_details.closing_pulls` (migration
`0105_closing_pulls`), with the author, and decides each one's trust as the snapshot is built, with
the trust policy of the moment: the user's own, or one the policy trusts (a fork's never is). In the
window, `lib/cardLinks` indexes the lists: an issue's card links to its closing pull requests, and a
pull request's card finds the listed issues that name it, so a pull request's own read asks for
nothing. A trusted fix turns an issue's story to **Fix in progress** or **Fix merged** (`nextStep`);
an untrusted one only links.

GitHub reads closing keywords only in a pull request into the default branch, so a pull request
an agent opens from an issue's worktree into another base (a repository that works on a
`development` branch, say) never comes back in the issue's list. Its branch still names the issue:
an issue's worktree is made on `item.WorktreeBranch` (`worktree-issue-<n>`), so the snapshot adds
the stored pull requests on that branch in the issue's repository, listed or not, open or merged,
after GitHub's (`internal/inbox/branchlinks.go`: `ListBranchPulls`, `attachBranchPulls`), each
`ClosingPull.LinkedBy` `branch` rather than `github`, and one GitHub already lists once. They come
from the inbox's own rows, so they cost no request, and the snapshot and a routine's Watching list
(`ItemsByID`) read them with one query, none when no issue is among the rows; a merged one stays
linked while its row is kept (`PruneItems`, 30 days unread). Their trust is decided as GitHub's
are, from who opened them and whether the branch is in a fork. GitHub closes nothing when one
merges, so the follow of a merge never marks or reads its issue (`closeQueue.closes` skips it, and
`ListClosingIssues` reads only the stored `closing_pulls`), and the window's words never say a
merge closes the issue (`linkWords`, the peek's **linked by its worktree branch**). A branch the
agent renamed links nothing.

## Auto-merge bots

Many orgs run a GitHub App of their own (such as `acme-org-automerge`) that approves a bot's pull
request and merges it once its checks pass. The fragment's `latestReviews(first: 50) { nodes { state
body author { __typename login } } }` reads each latest review's author with its type, scalars
GitHub's point formula doesn't count, so the read costs no request and no point more.
`github.ItemDetails.ApprovingBots` lists the bots whose latest review is `APPROVED`, by login,
lower-cased (a person whose login looks like a bot's, a bot that only commented, and a dismissed
approval never count), and the inbox stores them as `item_details.approving_bots` (migration
`0114_approving_bots`; a row stored before it reads `[]` until the next details read). The match
happens as the snapshot is built: the `trust` package declares the setting, `trust.mergeBotsOn` (off
by default) and `trust.mergeBots` (empty; no build ships a name), which settings alone writes
(`SetMergeBotsOn`, `SetMergeBots`, normalized as the trusted bots are, in `Portable`), and
`trust.MergeBots.Match` names the first listed bot that approved as `Details.MergeBot`. Both keys
are in the snapshot's `settingsKey`, so a change builds the next snapshot from what is stored and
asks GitHub nothing. The card shows an **Auto-merge** chip first among its chips (`MergeBotChip`),
the compact row its icon, and the review sheet a tag beside the trust tag; `nextStep` and the state
track are left alone, since the bot usually turns on GitHub's own auto-merge too, which the track
already shows.

## A card's comment count

GitHub's `totalCommentsCount` counts a pull request's comments and its review comments, but not a
review's own text, such as a bot's note as it approves, which the review sheet's Comments tab counts
(`commentCount`). The same `latestReviews` read takes each review's `body` (text, no point more),
and `ItemDetails.ReviewTexts` counts the latest reviews that say something, a pending draft left
out. The inbox stores it apart, as `item_details.review_texts` (migration `0115_review_texts`), and
adds it to `comments` only as the snapshot is built (`Details.Comments`), so `comments` stays
GitHub's own count, the one a snooze's wake on comments compares. It counts one review per reviewer,
the latest, so a reviewer's earlier reviews with text count only in the sheet. The text itself is
never kept.

## Who an item is assigned to

The inbox query's searches match through GitHub's search index, which trails an edit, while a node's
fields are read live, so the details are what can tell an item the user left on GitHub from one the
search still returns. The fragment reads a pull request's review requests already, and each pull
request's and issue's assignees too: `assignees(first: 10) { totalCount nodes { login } }`, every
assignee GitHub allows (`MaxAssignees`), the selection the issue sheet's and the review sheet's own
queries ask for, so GraphQL merges the two where they spread the fragment. `ItemDetails.Assignees`
lists the logins in GitHub's order, never nil when GitHub brought them all, and nil when the read
can't tell: the field absent or null, or fewer logins than `totalCount` (`allLogins`). It is never
stored; the inbox only decides which lists an item is in with it (see [internal/inbox](inbox/README.md)).
Measured with `rateLimit(dryRun: true)` in November 2026, it costs no point: a batch of 25 costs 1
point with it and without, and a read of 100 items 5 either way, where in the inbox query's assigned
search it would double that search's price, 1 point to 2. The dry run gave GitHub's documented price
for a batch of 50 issues with their projects, 4 points, so it counts nested lists as a real read
does.

## Reviewers

The review sheet's reviewer edit asks everyone it adds with one REST request and takes every request
it drops off with one more (`RequestReviewers`, `POST .../requested_reviewers`, and
`RemoveReviewRequests`, `DELETE` at the same path), each through `edit`, people and teams together:
`reviewers` always, empty or not, since GitHub's `DELETE` requires it, and `team_reviewers` when
there are any. Both share one sender (`reviewEdit`) with the sheet's own `RequestReview` and
`RemoveReviewRequest`, whose bodies stay as they were and keep their words about "you". Nothing is
sent without someone to ask, a login GitHub could have issued (`ErrInvalidLogin`), and a team slug
of letters, digits, dots, hyphens, and underscores (`ErrInvalidTeam`). GitHub answers with who the
pull request asks after the edit: a login or slug asked for that it doesn't list, or dropped that it
still lists, is a change GitHub ignored (`ErrEditIgnored`), named in the user's words ("GitHub
didn't ask octo-other, acme-org/web to review acme-org/example-repo#42.", a team as owner/slug), and
a 422, as for someone without access to the repository or the pull request's author, is worded with
GitHub's own message (`reviewersError`). The sheet's one read (`FetchPullReview`) also reads, at no
extra point (measured in November 2026), the reviewers GitHub suggests (`suggestedReviewers`, whose
`isAuthor` is `SuggestedReviewer.ChangedFiles` and `isCommenter` `Commented`), each latest review's
author with their type, name, and association (`Review.AuthorType`, `AuthorName`, `Association`),
and the names of who it asks to review, under the same `reviewRequests(first: 50)` the details
fragment asks for, which GraphQL merges into one field: `PullReview.Requested` holds the people of
them (never a bot or a mannequin) and `RequestedTeams` the teams. `FetchRepoPeople` reads who works
on a pull request's repository, by the pull request's node: whether an organization owns it, and its
50 most recently updated pull requests, each with its author, each reviewer's latest review
(`latestReviews(first: 10)`), and who it asks (`reviewRequests(first: 10)`), every author with their
association; people only, and a pull request GitHub can't find is `ErrPullGone`. It costs one point
(measured in November 2026: 101 connection nodes, which GitHub's formula rounds to one).
`FetchRepoTeams` reads an organization's repository's teams (`GET
/repos/{owner}/{repo}/teams?per_page=100`, through `do`, one REST point); GitHub refuses (403) or
hides (404) them from an account it won't show them to, as it hides them from one that isn't a
member, which is `ErrTeamsHidden`. `FetchMergeState` reads, by node, what a merge checks right
before it (the merge state, the head, open, draft, merge queue, auto-merge, and
`viewerCanMergeAsAdmin`), one point. `FetchOwnMergeState` sends the same query with `$own` set,
which adds, under `@include(if: $own)`, what a routine's merge of the viewer's own pull request past
the rules checks (`OwnMergeFields`, `ownmerge.go`): the viewer's login, `viewerDidAuthor`,
`reviewDecision`, the head's `statusCheckRollup` (its state and first hundred contexts), the newest
hundred commits' `signature { isValid signer { login } }`, the first hundred review threads, and the
base branch's classic protection and ruleset rules (the first fifty, with a required-checks rule's
contexts). Every list keeps GitHub's count beside its page, and a null reads as not read, so
`ChecksWhole`, `CommitsWhole`, `ThreadsWhole`, and `RulesWhole` fail closed; any GraphQL error but
the pull request's being gone fails the read. It still costs one point (measured in November 2026 on
a pull request with 39 checks, one signed commit, and a ruleset of five rules); every other merge
sends `$own` false and reads what it always did.

## Assignees

Both sheets assign and unassign people with at most two REST requests at the issues endpoint, where
GitHub keeps a pull request's assignees too: `RemoveAssignees` takes everyone off in one `DELETE
.../issues/{number}/assignees`, and `AddAssignees` assigns everyone in one `POST` at the same path,
both through `edit` and one shared sender (`assigneesEdit`), which `RemoveAssignee`, the inbox's
Unassign me, uses too and keeps its words about "you". Every login is checked before anything is
sent (`ErrInvalidLogin`). GitHub answers with the item as it stands after the edit, whose assignees
the result holds (`Edited.Assignees`, never nil after an assignee edit): a login added that it
doesn't list, or taken off that it still lists, is a change GitHub ignored (`ErrEditIgnored`), named
in the user's words ("GitHub kept octo-other assigned to acme-org/example-repo#42."). GitHub assigns
at most ten people (`MaxAssignees`). `FetchAssignable(kind, id, query)` reads who an issue's or a
pull request's repository can assign, by the item's node (`... on RepositoryNode { repository {
assignableUsers(first: 100, query: $query) { totalCount nodes { login name } } } }`), `""` for
everyone: the first page (`AssignableMax`) and how many match (`AssignableUsers.Total`), one point;
an item GitHub can't find is `ErrIssueGone` or `ErrPullGone`, by kind, through the same
`itemRepoRead` the labels read uses. The review sheet's read (`FetchPullReview`) asks for the pull
request's assignees too (`assignees(first: 10) { totalCount nodes { login } }`, all of them, since
GitHub assigns ten at most), into `PullReview.Assignees`; the read still costs one point (GitHub's
dry run, in November 2026: 2,722 nodes, ten more than without them), and so does `FetchAssignable`
(100 nodes).

## Security alerts

The Security tab reads three kinds of alert on the repositories it follows, each with a read of its
own and a purpose of its own, which the read sets itself whatever its caller's context names, so the
budget always counts it apart. None writes to an alert. Measured in November 2026 on a token with
`repo` and without `security_events`: Dependabot's GraphQL read answers on private repositories, and
the code scanning and secret scanning reads on public ones; on the private ones measured, those two
features were off, so whether they need `security_events` there is not known. A read GitHub refuses
for want of a scope says so apart from any other refusal (below), so the tab can turn that kind off
and show `gh auth refresh -s <scope>`.

- **Dependabot** (`SecurityAlerts(ctx, tok, repos, fixBranches, pulls)`, `security.go`,
  `PurposeSecurityDependabot`): GraphQL queries of at most 50 repositories and at most a hundred
  connections each (a repository's alerts are one, and each fix branch one more), so a query costs a
  point; a repository whose fix branches alone pass that is a query by itself. Each repository is
  under its own alias (`r0: repository(owner:, name:)`, written by `repoField`), and whether its
  alerts are on (`hasVulnerabilityAlertsEnabled`, a field that can't be null, which GitHub may
  refuse an account without admin rights, nulling the repository with it) under a second alias of
  the same repository (`e0: repository(...) { hasVulnerabilityAlertsEnabled }`, no connection), so a
  refusal there leaves the alerts readable and the setting `AlertsSettingUnknown`. At most four
  queries are in flight, and one GitHub gives up on as too slow (`tooSlow`: a 502 or 504, a 200 whose
  answer is empty or ends before its JSON does, or the client's own timeout) is halved
  (`sendHalving`), as the release queries are. Of each repository it reads `isArchived`, the viewer's access
  (`viewerPermission`, which can be null, so a refusal of it nulls nothing else, and which adds no
  connection: `RepoAlerts.ViewerPermission`, GitHub's word, whenever the repository resolved, its
  alerts refused or not, an error on it alone leaving it unknown and the read whole), the default
  branch's newest commit,
  and `vulnerabilityAlerts(states: OPEN, first: 100)` (`securityAlertsMax`, GraphQL's most; GitHub
  prices a connection, not its `first`, so a hundred cost what thirty did), its `totalCount` and
  `pageInfo { hasNextPage endCursor }`, with each alert (the `SecurityAlertFields` fragment on
  `RepositoryVulnerabilityAlert`, which the page query below shares) its advisory (GHSA ID, summary,
  severity, permalink, CVE identifiers), package and ecosystem, vulnerable range, first patched
  version, manifest path, `vulnerableRequirements`, `dependencyScope`, and `dependabotUpdate`
  (Dependabot's pull request, with its checks' overall state, `statusCheckRollup { state }`, or
  its error's type and title), with each alert's page built from its number
  (`DependabotAlertURL`); for each fix branch `fixBranches` names under the repository's `Key`, the
  newest pull request from it (`pullRequests(headRefName:, first: 1, orderBy: CREATED_AT DESC)`),
  with its checks' state and `reviewDecision`, one from a fork never taken for the fix's; and each
  pull request `pulls` names by number under the repository's `Key` (an alert's Dependabot pull
  request its update may stop naming once it merged), `p0: pullRequest(number:) { number state
  mergedAt headRefName statusCheckRollup { state } }` under the repository's alias (written by
  `securityPullField`), into `RepoAlerts.Pulls`. `statusCheckRollup` and `pullRequest(number:)` are
  objects, no connection, so they cost nothing: validated read-only against GitHub's live schema in
  November 2026, the query with a fix branch and two pull requests by number cost 1 point, and a
  number GitHub can't find comes back null with a `NOT_FOUND` whose path is `["r0", "p1"]`, which
  leaves that pull request out and the read whole (`aboutNumberedPull`), never `Partial`. Measured
  in November 2026, all 99 repositories of a fleet in one aliased query cost 1 point, so a sweep of
  99 without fix branches costs two queries of a point each.
  - **How each read went.** Every repository asked about has an answer (`RepoAlerts.Read`):
    `AlertsListed` with its open alerts, none when none are open or its alerts are off (`Enabled`);
    `AlertsRepoNotFound` for one whose alias came back null with a `NOT_FOUND`, or with no error,
    and for a name that can't be a repository's, which is never sent; `AlertsNeedScope` for one
    GitHub refused for want of a scope (`INSUFFICIENT_SCOPES`); and `AlertsRefused` for one GitHub
    resolved but whose alerts it refused (any other error on a field under it) or that it won't show
    (a `FORBIDDEN` on it, as SAML single sign-on), each with GitHub's words in `Problem`. None of
    the last three ever reads as none open. A listed repository GitHub answered in part is
    `Partial`, with GitHub's words when it gave any: an error under its alias (on an alert, a field
    of one, or a fix branch), an alert left null or without its advisory's GHSA ID, which is never
    kept, or fewer alerts than its own count. The caller shows what came back but never takes an
    alert missing from it for one closed.
  - **A query that fails.** Any GraphQL error about no single repository, an answer GitHub gave up
    on even halved, its rate limit, or the network fails that query (`aboutOneRepository`), not
    the call: each of its repositories answers `AlertsFailed`, or `AlertsNeedScope` when its
    errors say a scope is missing (`ErrScopeRefused`), with the error's words in `Problem`
    (`uierr.Message`, the token redacted), and every other query's answers stand
    (`readSecurityBatches`), so one bad query of a fleet of more than 50 repositories never keeps
    the rest from being read. The call fails as a whole only when `ctx` ended, or when every query
    failed, as for GitHub down or a token it refused: then with the first query's error, one whose
    errors say a scope is missing matching `ErrScopeRefused` as well as `ErrGraphQL`, so a fleet of
    one query refused for want of a scope still reads as one refusal.
  - **Pages after the first** (`securitypages.go`). A repository whose first page GitHub cut
    (`hasNextPage`) with a cursor has the rest read in page queries, a round at a time, every
    repository still cut asked for its next page in each round, at most 50 to a query, a
    connection each, so a query costs about a point, at most four in flight, each halved when GitHub
    gives up on it (`sendHalving`), every request for `PurposeSecurityDependabot`:

    ```graphql
    query SecurityAlertPages {
      r0: repository(owner: "acme-org", name: "example-repo") { vulnerabilityAlerts(states: OPEN, first: 100, after: "Y3Vyc29y...") {
        totalCount
        pageInfo { hasNextPage endCursor }
        nodes { ...SecurityAlertFields }
      } }
      rateLimit { cost }
    }
    ```

    The cursor is written by `graphQLString`, so it can't break out of its argument. The rounds
    end once no repository has a next page, or each has had `securityPagesMax` (10) pages read, its
    first included, so a thousand alerts; one still cut then stays `Truncated`, as does one whose
    next page came with no cursor. Each page's alerts follow the last's, each once by number
    (`withPage`), and the answer turns `Partial`, so no caller closes an alert missing from it,
    when a page's query failed (its repositories are `Partial`, never the call failed, and their
    pages are read no more), its repository came back null or erred, it left an alert null or
    without an advisory, its `totalCount` differs from the first page's (a cursor can shift past
    an alert still open as others close or open between pages), or the last page left the list
    short of that count. `Open` holds the first page's count. A repository with at most a hundred
    open needs no page query. Severities keep GraphQL's names (`CRITICAL`, `HIGH`, `MODERATE`,
    `LOW`).
- **An advisory's ranges** (`AdvisoryRanges(ctx, tok, ghsas)`, `advisories.go`,
  `PurposeSecurityDependabot`): every range of versions each Go advisory named covers in Go's
  ecosystem, for the blast radius, which matches the user's clones against more ranges than the
  alerts name. Each advisory is under an alias of its own, its GHSA ID written by
  `graphQLString`, at most 50 a query (`advisoryBatch`), each one connection, so a query costs a
  point and many advisories one request:

  ```graphql
  query SecurityAdvisories {
    a0: securityAdvisory(ghsaId: "GHSA-xxxx-xxxx-xxxx") {
      vulnerabilities(ecosystem: GO, first: 25) {
        nodes { package { name } vulnerableVersionRange firstPatchedVersion { identifier } }
        pageInfo { hasNextPage }
      }
    }
    rateLimit { cost }
  }
  ```

  Each answer (`AdvisoryRanges`) holds the ranges, a package and a range each, with its first
  patched version, in GitHub's order, at most 25 (`Truncated` past them); an advisory GitHub
  doesn't know, or answers with an error about its alias alone, is there with `Found` false, and
  any other error fails the call.
- **Code scanning** (`CodeScanningAlerts(ctx, tok, repo, etag)`, `scanning.go`,
  `PurposeSecurityCodeScanning`) and **secret scanning** (`SecretScanningAlerts`,
  `PurposeSecuritySecrets`): one REST `GET repos/{owner}/{name}/code-scanning/alerts` or
  `.../secret-scanning/alerts` a page, `state=open&per_page=100`, the first sent with the ETag the
  last answer carried (`withETag`), so while nothing changed GitHub answers a free 304, which
  returns `ErrNotModified` and leaves the caller's last answer standing; a 200 costs one REST point.
  Each follows GitHub's `Link` naming a next page (`rel="next"`, `alertsPageAfter`) for up to
  `scanningPagesMax` (10) pages, through `do`, for the same purpose, a point a page, the alerts of
  each after the last's: only a link on the API itself (`sameAPI`: its scheme and host, no user),
  at the list's own path or GitHub's name for the same list by the repository's ID
  (`/repositories/<id>/<kind>/alerts`, `isListByID`), and whose query keeps every parameter of the
  list's own with the same values (`keepsQuery`: the open state, the page's size, `hide_secret`,
  and the secret types), each page then read at the list's own path with the link's query. One
  still naming a next page past ten, or naming one the read won't follow, sets
  `AlertList.Truncated`, and the alerts past it stay on GitHub. A page that fails fails the read.
  The answer carries its first page's ETag (`AlertList.ETag`) only when the list fit on that page,
  `""` otherwise: a first page unchanged says nothing of the others, so a list of more than a page
  is read whole every time, which costs a point a page, on a repository with more than a hundred
  open alerts of a kind alone. A 403 or 404 in words that say the feature is off ("not enabled",
  "is disabled", "must be enabled", "no analysis found";
  measured: "Code scanning is not enabled" on a private repository, "Secret scanning is disabled" on
  a repository with it off) is `ErrAlertsDisabled`. Any other 403 or 404 is `ErrAlertsRefused`:
  GitHub answers 404 to hide alerts from an account without the rights, as it hides a repository,
  and the sweep asks only about repositories it knows, so a 404 is never read as a repository gone.
  A refusal whose answer reports the token's scopes (`X-OAuth-Scopes`), none of them holding any of
  those GitHub takes the read with (`X-Accepted-OAuth-Scopes`), carries a `*ScopeError` naming them
  (`ScopeError.Accepted`, matching `ErrScopeRefused`); `do` keeps both headers on every
  `StatusError` (`Scopes`, `AcceptedScopes`, read by `StatusError.MissingScope`), and a token that
  reports no scopes, as a fine-grained one, is never told one is missing. Each error wraps GitHub's
  answer. A rate limit, a wait GitHub asks for, and a token it refused keep their own errors, so
  none is ever taken for a feature that is off or a refusal.
- **Never a secret.** The secret scanning read always sends `hide_secret=true` (measured: without
  it, the answer holds the plaintext secret), and `SecretScanningAlert` has no field for the secret,
  so one GitHub sends anyway is never decoded. It keeps the secret's type and name, where GitHub
  first found it (path, lines, commit) and whether elsewhere too, its validity (`active`,
  `inactive`, or `unknown`), whether it leaked in public or into other repositories, whether push
  protection was bypassed, and its resolution. `githubtest.SecretScanningAnswer` holds a secret
  (`githubtest.LeakedSecret`), and a test checks that no part of it survives the read.
- **Generic secrets.** GitHub's default secret scanning list leaves out its generic types
  (`GenericSecretTypes`: `password`, `generic_api_key`, `generic_high_entropy_secret`), which a read
  lists only when it names them: `SecretScanningAlerts(ctx, tok, repo, etag, types...)` sends them
  on the same read, `&secret_type=password,generic_api_key,generic_high_entropy_secret` after
  `state=open&per_page=100&hide_secret=true`, for the same purpose, with an ETag of its own, so a
  304 costs nothing. Should GitHub refuse the joined parameter, a 400 or a 422
  (`joinedTypesRefused`; a 403 or a 404 refuses or hides the alerts whatever the types, and stands),
  it reads each type on its own, in turn, as go-broadcast does, and merges them by alert number,
  newest first: a merge carries no ETag, so the next read of the types is never conditional, and
  fails as soon as one read does.
  The Security tab's sweep reads them once a day, and on Check now, where secret scanning is on
  ([internal/secalerts](secalerts/sweep.md#generic-secrets)). `githubtest.GenericSecretScanningAnswer`
  holds the secret too, and a test checks that no part of it survives the read, merged or not.

The fixtures of all three are in `internal/github/githubtest` (`security.go`, where one repository
has more open alerts than a page holds and `SecurityAlertPagesAnswer` its next page), written by
hand with neutral names, since the fleet they were measured on had no alert open. What the Security tab does
with the reads is in [internal/secalerts](secalerts/README.md). A related pull request a sweep finds
open that the inbox doesn't hold has the inbox refresh once, its own whole refresh counted for
the inbox's purpose, at most once a sweep, and only for one the sweep stored open newly, never one
stored before ([what follows
a sweep](secalerts/follow-through.md#pull-requests-the-inbox-doesnt-hold)).
