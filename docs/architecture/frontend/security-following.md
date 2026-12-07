# Following a batch on the Security tab

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`RepoCard.tsx`](../../../frontend/src/components/security/RepoCard.tsx), [`lib/securityFollow.ts`](../../../frontend/src/lib/securityFollow.ts) · Guide: [Following a batch](../../guide/security-by-repository.md#following-a-batch) · See also: [The Security tab](security-tab.md), [how far a batch has got](../secalerts/claims.md#how-far-a-batch-has-got), [passes](../secalerts/claims.md#passes)

A batch is one agent session that fixes many fixes of one repository, for one pull request
([batches and their claims](../secalerts/claims.md)). From its launch until GitHub closes what
it fixed, the repository's card in the Open list is the batch's card, and a row of the fix
lens that the batch holds says so. Go decides every part of it: where the batch stands
(`View.Batches`' `BatchProgress`: its stage, how many of its fixes its session ticked, those
it gave back and why, its session, and its pull request), what it did on a card or a row
(`RepoCard.batch`, `Row.batch`), what each fix reads (`UnitSummary`'s `claimedBy`, `doneIn`,
`releasedBy`, and `reason`), and the next pass (`RepoCard.next`). The window words it
(`lib/securityFollow.ts`, which only the tab loads), and asks GitHub nothing.

## A repository's card

`SecurityView` hands each repository's card the batch it follows (`batchOf`: the one
`RepoCard.batch.task` names among the view's batches, by repository and task, which Go picks
as the batch still under way there, by its stage, then the newest, so a batch at work is
followed though a newer one took what it gave back), the window's sessions the card names
(`repoSessionsById`), and the card as Go sent it (`whole`): following is about the session,
not the filter, so a filter that hides the batch's fixes leaves the card following it, and
narrows only the fix lines shown. `followOf` words it while the batch still holds some of the
card's fixes (claimed, or done in its session), or gave some back and hasn't merged; in the
Open list alone. Each moment of the plan's Following it:

| Moment | The card |
|---|---|
| Launched | An agent's edge, "Claude working · 0 of 7", its fixes Fixing |
| Working | "Claude working · 3 of 7", the ticks filling; a fix done reads **Done in session** |
| Needs approval | An amber edge, "Claude needs your approval" (or "answer", by the window's session), what it waits for and "3 of 7 done"; its primary **Show terminal**, breathing |
| Ended, PR open | A grey edge, "PR #215 open · checks running", its title and "7 of 7 ticked"; its primary **Open #215** |
| Ended, some unticked | The accent's edge, "5 fixed · 2 couldn’t", "PR #215 open · 2 back to do"; the two given back listed under the card, To do, each with the agent's reason |
| Merged | A grey edge, "Merged #215 · waiting for GitHub", and which service closes what, when: "Dependabot closes 25 alerts within a minute or so · code scanning closes 24 alerts at its next analysis" |
| Cleared | Once the merged fixes left the card, it reads as any other again |

A batch stopped with nothing given back yet (its session idle, or ended before its last words
were read) reads "3 of 7 done", and "Claude’s session holds the rest until it ends". One whose
pull request closed without merging reads "PR #9 closed without merging" and "7 of 7 done"
(and what came back), on the user's edge, whatever it gave back. The edge
follows the batch (an agent's, amber, the accent, or grey) where Go's edge would say what the
card's other fixes want, since the card is the session's until GitHub closes what it fixed.

The byline says when a batch at work started, in place of the oldest alert's age. A fix's line
in the unfolded card says the batch that claims it or did it ("batch sec-example-api-20261206"),
**Done in session** once its session ticked it, and, for one given back, the agent's reason
in quotes (`unitReason`). While the card is folded, the fixes given back show under it
(`GivenBack`), so none goes back silently.

**The live pill.** The agent's slot is the batch's own session, never another fix's on the
repository, as the inbox's own pill (`card/AgentSlot`, the session found by its ID in the
window's list, else made from what Go said of it, `sessionsFor`), which opens its sessions and
shows its terminal, with the batch's ticks
as the split's last part (`BatchTicks`: "3 of 7" and a tick per fix, done in the batch's tone,
given back in amber, still to do faint; a bar of runs past ten). While the session waits on the
user, the slot holds the ticks alone, as an inbox card's holds its ▾ then. With no session to
show (one that ended a day ago, or ended with nothing to read), the slot offers what the card
offers, else the ticks alone.

**The next pass.** Once the last pass's pull request merged and Go offers the next
(`RepoCard.next`, never while a pass is under way), the byline says it ("next pass: the 10
worst of 17 to do"), and the card's own ✦ Fix… is that pass (`FixSplit`'s **✦ Fix the next 10
in one session…**, the scope `next`, which [the repository's Fix
dialog](security-tab-fix.md#a-repositorys-fix-dialog) opens on its plan's `next`): one path,
whether a batch is followed or not. While a batch's session shows, the slot is its pill and
ticks; once none shows, it offers ✦ Fix… for what is to do, those given back among them, else
the ticks alone. While its session waits for the user, the primary is Show terminal and the
slot holds the ticks, never ✦ Fix… beside it.

## A row by fix

A row of the fix lens is worded fix by fix (`rowFollow`, from each `RowUnit`'s `claimedBy` and
`doneIn`): while it is Fixing and a batch holds some of its fixes, it reads "in example-api’s
session", "in 2 of example-api’s sessions" when two batches hold them, or "1 of 2 fixes in
example-api’s session" beside a fix no batch holds (a fix of its own), with how many of those
held their sessions ticked ("1 of 2 done"); and **Done in session** only once every fix of the
row is done in a batch's session, on the row's tag, or in the story of a card of one row. Its
pull request open reads as any fix's
("PR open", "#215 · checks running"), and merged, as any merge GitHub closes the alert after.
A row whose fix the batch gave back reads To do again, the agent's reason after where its
alert is (`givenBackReason`). The fix lens's Fix… leaves a row a batch holds out, as Go plans
it.

## Rendering

The view's batches are shared across reads (`lib/securityShare.ts`, by repository and task),
and each card's sessions kept while they hold the same data (`repoSessionsById`), so a tick, a
read that changes one batch and its card, renders that card alone; the render profile holds it
to that (`tick`).

## Tests

`RepoCard.test.tsx` draws each moment of the table on example-api's card (launched, working,
needs approval and needs an answer, ended with its pull request open, some given back with
their reasons, merged with which service closes what, the next pass offered through the tab's
fix or said alone, and cleared), a pull request closed without merging, the batch's own
session as the pill beside another's, and none outside the Open list; `SecurityCard.test.tsx`
each moment on a row by fix (launched, ticking, Done in session on a row and on a card of one
row, needs approval, its pull request open, given back with the reason, merged, and cleared),
a row two batches hold and one beside a fix of its own, and nothing of a batch on a row a fix
of its own is on; `lib/securityFollow.test.ts` the batch a card follows, the ticks, a batch
stopped or given back whole, a pull request closed without merging, and a row's words fix by
fix; `SecurityView.test.tsx` a card following the batch of the view, its session from the
window's list, one waiting for approval under `is:todo` (its ticks, never ✦ Fix…), and ✦ Fix…
opening the dialog for what came back once its session no longer shows; Go's `batchrules_test.go` the
batch still under way followed though a newer one took what it gave back;
`lib/securityShare.test.ts` and `lib/securitySessions.test.ts` a batch and a card's sessions
kept while unchanged; and the render profile a tick rendering one card.
