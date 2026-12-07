# What each row says, and the fixes

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/secalerts`](README.md) · Code: [`rows.go`](../../../internal/secalerts/rows.go), [`record.go`](../../../internal/secalerts/record.go), [`settle.go`](../../../internal/secalerts/settle.go) · See also: [cards](cards.md), [fix units](units.md), [a fix of a security alert](../launcher.md)

What a repository's row on a card says is already happening about its alerts there, how a
fix the Fix dialog launches is recorded, and when each kind of fix clears. A fix unit is weighed
by the same rules ([fix units](units.md#what-is-already-happening-about-a-unit)).

## What each row says

Each repository's row says what is already happening about its alerts there, from what the app
already holds, asking GitHub nothing (`rows.go`). A view reads, once a change ([built once per
change](cards.md#the-view-built-once-per-change), `factsFrom`): the fixes not
resolved (`security_fixes`), the merges recorded (`security_merges`), the inbox's pull requests
(`Items`, core's `secalertsItems` over the inbox's snapshot: every list's, each with its head
branch, whether it comes from a fork, title, checks, review decision, and auto-merge bot), the
agent sessions (`Sessions`, core's `secalertsSessions` over the sessions' list: every one it
lists, newest first, those that ended lately included, each with whether its agent is at work,
`Active`, which core's `activeSession` says of starting, working, needing an approval or an
answer, and running where it can't be asked how it is, never of idle, failed, or ended; none
while the app doesn't follow sessions), and what Autopilot does on the related pull
requests (`Routines`, core's `secalertsRoutines`: a match open on the item, at its step, else
the routine due to run next there, with its first step and when; none while Autopilot is off,
as its own settings say). A source that can't be read is logged and says nothing, so the tab
still shows every alert; the chips read the first and the third alone.

A row's related pull requests are, each once by number, by the first rule that relates it (the
three of [the chip](related.md#related-pull-requests)): the fix's (the one the sweep found from its branch, else the inbox's
from that branch), the alert's own Dependabot pull request, and the inbox's that bump the
package to its first patched version or past it; a merge the app saw marks one merged before a
sweep reads it, and one that left the inbox with its merge still relates. Every context that
applies is listed, in the order of `RowState`; the first sets the row's `State` and is its
`Context`, and the rest are its `Lines`, for its drawer:

| State | What applies | Context |
|---|---|---|
| `fixing` | a session at work (`Active`) in a fix's task worktree (`paths.Same` with `security_fixes.worktree`), on its repository, its pull request not merged; once it is idle or ended the row falls through to its pull request. A batch's claim, in force or done in its session, sets it too, after the pull requests' states, whatever its session does ([claims in force](claims.md#claims-in-force)) | `Session` (ID, agent, `Active`, `NeedsYou`, `Ended`, `Since`, `CanFocus`), the fix's `Pull` once known, which the drawer lists too |
| `session` | a session at work on an open related pull request the inbox holds | `Session`, `Pull` ("on #12") |
| `routine` | an Autopilot routine on such a pull request | `Routine` (ID, name, what it does next), `Pull` |
| `fix-open` | the fix's pull request open | `Pull`: its repository, number, page, checks (`Checks`, and `ChecksState`: passing, failing, running, or none) and review, from the inbox's card while it holds it (with its item, which opens the review sheet, and title), else from the sweep's read of the fix's branch |
| `dependabot-open` | Dependabot's own pull request open | `Pull`, its checks from the inbox, else from the same Dependabot query (`statusCheckRollup`), with `ChecksFailing` (FAILURE or ERROR, for **Fix checks on #12**) and `AutoMergePending` (an auto-merge bot approved it, or GitHub's auto-merge is on) |
| `bumped` | another pull request bumps the package past the first patched version | `Pull` with `BumpsTo` ("#45 bumps it to 0.31.0") |
| `waiting` | a related pull request merged, the alert open: waiting for GitHub (code scanning: for the next analysis) | `Pull` with `MergedAt`; `StillWaiting` a day (`WaitingFor`) after the merge |
| `resolve` | a secret's related pull request merged: a secret never closes on a merge, so its last step is **Resolve on GitHub** | `Pull` |
| `behind` | a row the clones alone raise on a repository whose alert of the advisory GitHub closed, its clone behind and still requiring a version it covers ([the blast radius](blast-radius.md)) | none |
| `maybe-fixed` | such a row with no alert, Dependabot alerts on, and its clone behind GitHub: it may already be fixed | none |
| `dependabot-failed` | Dependabot said it couldn't open a pull request | `DependabotError`, its own words |
| `snoozed`, `dismissed` | the user's triage, where it puts the row | `SnoozedUntil` |
| `todo` | nothing above | none |

`RowState.Ticked` is `todo` and `dependabot-failed`, which the Fix dialog ticks; `Asks` adds
`resolve`, which the badge's mark and the menu bar count, since only the user can resolve a
secret on GitHub. `behind` and `maybe-fixed` are neither: fetching the clone tells. A fix's
session stops counting once its pull request merged, and a merge waiting comes before
Dependabot couldn't, so a fix that merged never reads as to do again.

Whatever its state, each row carries what is under way about it there, for the window's own
components: `Sessions`, the sessions of its fixes, each in its fix's task worktree, newest first,
ended ones included (`rowSessions`), which the window finds by ID in its own list of the sessions
(the one the inbox's cards follow) for its session tag and panel (a session that list lacks, as a
sample's, is drawn from its `Dir`, `Prompt`, and `LaunchedAt`), so the tag rides along once the
row falls through to its pull request, `Pulls`, its related pull requests, each once with where
it stands, and `Batch`, a batch's progress on it ([claims](claims.md)). Each card sums its rows'
(`sumWork`: `Card.Sessions`, `Card.Pulls`), for its next move.

## Fixes launched

A card's Fix dialog launches each repository it ticks through the launcher's `LaunchRepo`,
naming the alert it fixes (`RepoLaunchRequest.Alert`), or, with a prompt for a batch, every
alert of the row's units a batch may take (`Alerts`), which is a batch (below); a leaked
secret is always fixed alone. A repository's Fix dialog, and select mode's, launch batches
alone. For a fix of one alert the launcher reads it through core's `launchAlerts` over
`OpenAlert`, and, the moment its session starts, hands core the fix (`launcher.FixRecorder`,
the same `launchAlerts`), which records it here with `RecordFix(ctx, s, LaunchedFix)`: the
alert's key, the task branch its worktree was made on (`worktree-sec-<slug>-<YYYYMMDD>`), that
worktree's absolute folder, and when it started. `RecordFix` is a function, not a bound method,
so the window never reaches it, and a fix is recorded from Go whatever the dialog does next, its
window closed included. It reads the alert's key (`parseAlertKey`, the inverse of `alertKey`),
finds the alert as stored, open or not, whatever the switch says, since the launch read it open
a moment before (`ErrUnknownAlert` for one never stored; `ErrBadFix` for a key that isn't one, no
branch, or a worktree that isn't absolute), and stores its card's fix on the repository
(`AddFix`): a Dependabot or code scanning alert's fix is its card's group's there, a secret's its
one alert's. A fix already recorded on the branch is kept as it was while it is unresolved and of
the same card; one resolved, or of another card, is the branch's past (a task's name taken again
the same day once the morning's fix merged and its branch was deleted), so the new fix replaces
it, its pull request forgotten. It then tells the window the tab changed, so the row shows the
fix's session at once. A record that fails is tried once more by the launcher, which then says
in the launch's notice that the fix started unrecorded. A batch, many units in one session, is
recorded with the alerts it claims, and is for those alone; its checklist ticks its units, and
what it left goes back with why once it ended ([batches and their claims](claims.md),
[the launcher](../launcher.md#a-batch-of-security-alerts)).

While [a source stands in](source.md), every open alert reads as a sample (`OpenAlert.Sample`), which
the launcher refuses to fix ("Fix is off on sample alerts: their repositories are samples, not
yours.", `launcher.ErrSampleAlert`), and `RecordFix` refuses one all the same
(`ErrSampleRepository`), so no sample's fix ever reaches the user's tables.

From the record on, the row follows the fix through every state (`rows.go`, above): **Fixing**
while its session's agent works or waits for an approval or an answer in its task worktree (its
pull request beside it once the inbox or the sweep knows it from the branch); once the session is
idle or ended the row falls through to its pull request, **PR open**, the session's tag still
beside it; **Waiting for GitHub** from the merge (a day on, **Still waiting**); and gone once a
complete read no longer lists the alert, the fix resolved in that read's transaction. A secret's
merged fix reads **Resolve on GitHub** until someone resolves it there. A session that stopped
with no pull request known has the repository read once ([what follows a
sweep](follow-through.md#when-a-fixs-session-stops)); one that ended with none leaves the row to
do again, its tag beside it.

## Fixes, and when each kind clears

A fix is resolved (`closed_at`, `ResolveFix`) inside the transaction of the read that shows it
done, so a resolved fix's branch is asked about no more: once a complete read of the list that
holds its card (a generic secret's is the generic secrets' read) leaves an alert of the card
stored on its repository and none open (`resolveFixes`: a secret's card is its one alert), or
once its branch's newest pull request has stayed closed unmerged for `FixClosedFor` (a day,
from `pr_closed_at`; `recordFixPulls`), so one reopened, or a new one from the branch, within
it is followed as ever. The fixes whose alerts that read closed are told ([notices](related.md#notices)); one whose
alerts closed before is resolved with nothing to tell. A read in part, cut short, or that failed
resolves none, and a read of a repository with no fix of its kind unresolved as the sweep began
(`sweepRun.fixes`) asks nothing of the fixes.

- **Dependabot:** GitHub closes the alert about a minute after the fix reaches the default
  branch. The row reads `waiting` from the merge (the sweep's own query, or the inbox's merge
  before that, recorded in `security_merges`) until a complete read no longer lists it, and says
  so a day on (`StillWaiting`), a bump's merge included.
- **Code scanning:** closes after the next analysis of the default branch, which the merge's
  push starts; the row reads `waiting` meanwhile, the window wording it "for the next analysis".
- **Secret scanning:** never closes on a merge. The row reads `resolve` from the merge, and still
  asks, until someone resolves it on GitHub and a read no longer lists it.
