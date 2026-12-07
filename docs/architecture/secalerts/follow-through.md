# What follows a sweep

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`progress.go`](../../../internal/secalerts/progress.go), [`rereads.go`](../../../internal/secalerts/rereads.go), [`settle.go`](../../../internal/secalerts/settle.go), [`sweep.go`](../../../internal/secalerts/sweep.go) · Guide: [Security alerts](../../guide/security-alerts.md) · See also: [The security reads](../budget-and-github.md#security-alerts), [the Security tab](../frontend/security-tab.md)

What a sweep tells while it runs, and what follows what it read: an alert's Dependabot pull
request kept once its update stops naming it, the re-reads after a related merge, the one read
after a fix's session stops, and the inbox's read of the related pull requests it doesn't hold.
[`internal/secalerts`](README.md) has the sweep itself, the rows, and the tables.

## How far a sweep has got

Each sweep, a re-read included, tells the window how far it has got as `event.SecurityProgress`
(`security:progress`, registered in `main_desktop.go`), through `internal/progress`'s Tracker, as
the Release and Deps pages tell theirs (`progress.go`, `sweepProgress`): at most four times a
second, the latest counts always told, counted by repository, never by request. Its phase
(`event.SecurityPhase`: `repos` while the set is worked out, `dependabot` while Dependabot's
query runs, counted by repository as its answers are stored, `scanning` while the REST lists are
read, counted as each repository's reads end, and `clones` while the clones' `go.mod` files are
read for the blast radius), how many of the phase's repositories are done of how many, whether
it is a re-read (`Reread`), when it started, the repositories being read now and since when,
the longest first (`Reading`, at most four), so the window can name one that is slow, and the
reads that failed so far (`Failed`, the first `event.MaxSecurityFailures` named in `Failures`
with GitHub's words, from the same `noted` the log's count comes from; a secret scanning list
GitHub refused where the viewer isn't an admin is expected, never a failed read: `applyList`
notes none, its REST reads given the repository's Dependabot row as Dependabot's read just left
it). The progress ends before the sweep's `event.SecurityUpdated`, so none follows it, and ends
however the sweep does, a panic the periodic runner recovers included (`defer endProgress`). While a sweep runs, the bound `Status`
carries the same (`Status.Progress`, null while none runs), so a window opened mid-sweep shows
where it stands, and says it sweeps (`Status.Sweeping`) only while that progress runs, or while
the sweep the switch asked for is about to: a status read on hearing the sweep's
`event.SecurityUpdated` says none reads, though the sweep holds its slot a moment more. The Security tab's header and Settings → Security show it ([the sweep's
progress](../frontend/security-tab.md#the-sweeps-progress)), and name a read past 10 seconds as
slow.

A read with no token to read with, or one GitHub refused even after the token was borrowed again
(`ErrSignedOut`, which core's adapter wraps around `github.ErrNotLoggedIn`, `ErrGHNotFound`, and
a 401, `github.IsBadCredentials`), stops the sweep, leaving every row as it was. The clones that couldn't be listed,
no token, or a whole Dependabot query that failed are the sweep's error, which the status words
(`Status.Error`) and the periodic runner logs; a read that failed on one repository is recorded
on its row instead, and the sweep logs how many did, with the first one's words. A sweep that
read emits `event.SecurityUpdated` (below), counting what each read changed once its
transaction committed.

## Dependabot's pull request, kept

An alert's `dependabotUpdate.pullRequest` may stop naming its pull request once it merged, before
GitHub closes the alert (seen live: the row fell back to to do and offered Fix…). So a listed
read keeps, on each alert stored open whose update names none, the pull request it last named
(`keepPulls`, `lastNamed`, `security_alerts.dependabot_pr`), as the same query's
read of it by its number says it stands now: merged, the row reads **#2 merged · waiting for
GitHub**, never to do, and its merge counts as newly merged, so it is recorded in
`security_merges` and its repository read again 2 minutes on, as a fix's merge is. One merged
or closed is final and read by number no more; one GitHub can't find keeps its last state, and
an error about it leaves the read whole (`github.RepoAlerts.Pulls`). A closed alert's is never
kept: one GitHub opens again, as when a revert brings the vulnerable version back, is to do
again until Dependabot or a fix acts on it, never its old merge waiting for GitHub: the read that
finds it open forgets its card's merges on that repository at once (`forgetReopenedMerges`), before
any clean-up, unless an alert of the card there never closed, which they still wait for.

## Re-reads after a merge

A related pull request merging has its repository read again (`rereads.go`) `RereadFirst` (2
minutes) after the app learns of it, then every `RereadEvery` (5 minutes) until `RereadFor` (an
hour), then by the regular sweep alone. The app learns of a merge from the inbox's outcomes
(core's `securityOutcomes`, the last sink of `outcomesFanOut`, which hands the `Sweeper` every
`OutcomeMerged`, the inbox's own and the review sheet's merge through the Actor, and every
`OutcomeSeenClosed` that merged) and from a sweep's own reads (a fix's pull request, or an open
alert's own Dependabot pull request, newly merged). The Sweeper queues them (`Merged`, which never
blocks) and its loop keeps those that relate (`relatedMerges`: the fix whose pull request it is,
the open alert whose update names it, or what a view last related it to, so a bump that left the
inbox with its merge still counts), recording each in `security_merges` for the rows, and plans
each repository for the kinds of alert the merge relates to (Dependabot, code scanning; a
secret's never). A merge recorded already, as the inbox's merge that a sweep then reads merged,
plans nothing again; one merged `RereadFor` ago or more is recorded and left to the sweep; and a
new merge into a repository planned keeps its sooner re-read and the later end.

Each round reads, once one repository is due, every repository due within the next
`RereadEvery` (`rereadPlans.due`), and moves them all to `RereadEvery` from then, so merges heard
moments or minutes apart share one round, and one Dependabot query a round (about a point),
twelve an hour, not twelve each. A round is a sweep of those repositories alone (`reread`,
`sweepWith` with `only`), with code scanning's lists sent with their ETags, so free while
nothing changed; no secret list. It waits for the sweep
running, never syncs the set (which would drop the repositories left out) nor prunes, leaves the
status as the last whole sweep left it, and tells the window and the notices what it found, as a
sweep does. While the switch is off it reads nothing and returns no repository still waiting,
so the plans drop; a repository that left the set is read no more. A repository with no alert
left open of the kinds it was read for is read no more. The waits run on the real clock, in the Sweeper's own
loop, so the tests run them in a `testing/synctest` bubble.

## When a fix's session stops

Core hands the `Sweeper` every `event.SessionsUpdated` (`SessionsChanged`, through the relay's
`securityFollower`), and its loop looks at the fixes' sessions again (`settledFixes`,
`settle.go`): a fix whose session was at work (`Active`) when last looked at and no longer is
(idle, failed, or ended), while neither the inbox nor the last read holds its pull request
(`fixPull`: none found from its branch, none in the inbox from it), has its repository read once,
at once, for Dependabot's query, which asks the fix's branch (`reread`, a subset re-read of about
a point), rather than waiting for the next sweep, so the pull request the session just opened
shows. What each fix's sessions were doing is kept in memory (`Service.atWork`), so each change
reads once, never in a loop: a fix whose read found nothing is read again only once a session of
it is at work and stops again, and the first look after a start, which can't tell a change,
reads nothing. A source standing in, or the Config's own coming back, forgets it.

The same change of the sessions has the Sweeper read each batch's checklist first, which
ticks its units done and gives back what a session whose agent quit left undone, from what is
stored alone ([following a batch](claims.md#following-a-batch)).

## Pull requests the inbox doesn't hold

The inbox holds only the pull requests the user authored, is asked to review, or is assigned, so
Dependabot's own may never be there, and a fix's arrives only at the inbox's next refresh. After
each sweep or re-read (`finish`), the related pull requests its reads just stored open newly or
open again (`tally.pulls`: Dependabot's own for an alert, from `newlyOpen`, and a fix's from its
branch, from `recordFixPulls`), that the inbox doesn't hold and that weren't handed before in
this run (`unheldPulls`, kept in `Service.asked`), are handed to the `Sweeper` (`onPulls`), whose loop hands them to the inbox (`Inbox`, `readInbox`), so no sweep,
Check now included, waits for it. Core's `secalertsInbox` refreshes the inbox once for them,
however many (joining a refresh already running): the inbox has no read of a pull request it
doesn't hold, and only its searches tell which of its lists one belongs to, so a refresh is what
lands one the user is asked to review or is assigned at once, with its card, its arrival, and its
chip. One that isn't the user's stays out, its row carrying its checks from the sweep's own read,
and is never handed again, so nothing is read again while nothing changed: one refresh per
sweep that newly found any, none otherwise. One stored open before, by this run or an earlier
one, is never handed, so a start of the app costs no refresh for what the inbox had the chance
to read already. Nothing is handed while a source stands in.

## Tests

`dependabot_test.go` walks Dependabot's pull request from named and open, to no longer named but
merged (read by its number in the same query, the row waiting, its merge recorded and read again),
to GitHub closing the alert and the card gone, keeps a read whole when GitHub can't find a pull
request by its number, reads a fix's repository once as its session stops with no pull request
known (and not when the inbox or the last read holds it, nor twice), hands the inbox each
related pull request it doesn't hold once, counting the reads, none for a sample's and none
already stored when the app starts again, and keeps no pull request of an alert GitHub closed
and opened again. `progress_test.go` reads the status mid-sweep and the progress told, none left
once a sweep failed, panicked, or was switched off as it read, and no admins-only refusal
counted as a failed read; `rows_test.go` walks a fix's
session at work, idle, and ended, the checks from the sweep and from the inbox, and the rows'
sessions and pull requests; `sweeper_test.go` runs a settled fix's read and the inbox's hand-off
on the Sweeper's loop.
