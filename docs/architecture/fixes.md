# internal/fixes

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/fixes`](../../internal/fixes), [`internal/fixlist`](../../internal/fixlist) · Guide: [Fixing a pull request](../guide/fixing-a-pull-request.md)

`internal/fixes` follows the fix passes the app launches. A fix pass is a launch of a fix prompt
on a pull request (`prompts.Prompt.FixPass`, the Review & fix starter's among them), whose agent
fixes what it finds on the pull request's own branch rather than asking its author to, and shows
its list of issues as a GitHub task list under `fixlist.Marker`, ticking each once it is fixed. The
package owns the `fix_passes` table (`0127_fix_passes.sql`, its amendments
`0128_fix_amendments.sql`), and reads the sessions, the inbox's pull requests, and the clone only
through the interfaces it declares (`Sessions`, `Pulls`, `Git`),
which core adapts (`internal/core/adapters_fixes.go`); the repoguard boundary keeps it off GitHub,
the inbox, the settings, the sessions, the launcher, and core.

## The checklist (`internal/fixlist`)

A leaf, importing only the brand and `textutil`, so the prompts, the launcher, this package, and
the GitHub writes share one spelling of each marker, each an HTML comment GitHub shows as nothing:
`Marker`, the first line of every message that shows the list, and `SectionStart` and
`SectionEnd`, around the section the app writes into a description.

- `InPrompt` reports a text with `Marker` alone on a line, a fix prompt's.
- `StartsList` reports a message whose first line that isn't blank or a code fence is `Marker`:
  the start of a session's last message the watcher keeps (500 characters) is enough to tell a
  list from the rest.
- `Parse` reads the issues under the last marker: lines of a task list (`- [ ] issue`, `- [x]
  issue (abc1234)`, any bullet or number), blank lines between them allowed, through a code fence,
  until the first other line; a trailing 7 to 40 hex digits in parentheses, brackets, or backticks
  is a ticked issue's `Commit`, lower-cased, and an unticked issue, which names no commit, keeps
  a number in brackets at its end, as "(10485760)", in its text; "— for the author: why" (an em
  or en dash, or one or two hyphens) marks `ForAuthor`, and a rating after it ("— for the author,
  blocking: why", or in
  parentheses) its `Severity`: `blocking` for blocking or blocker, `minor` for minor and the words
  agents use for it (non-blocking, nice to have, optional, nit), none without one, as a list from
  before the Review & fix prompt asked for ratings. The rating is taken out of the text, so the
  description never says it: the review is the user's to say. A marker with no issue is a list
  with nothing to fix. `List.Verdict` is the review a list recommends, as the prompt asks its agent to
  recommend it: `request_changes` for any issue left that blocks the merge, `approve_with_notes`
  when all it left is minor, `approve` when it left nothing, and none before a list, while an
  issue is still to fix, or for an unrated one, unless another blocks the merge. Each issue is
  one line of plain text (`textutil.OneLine`), at most 500 runes, cut at the end of a word near
  the cap and before a code span the cut would leave open, with an ellipsis (`clip`), so a long
  issue's backtick never spills into what follows it on GitHub; a list keeps the first 50.
  Below the list, the lines of a plain list under the last `AmendMarker` after the list marker
  are its `Amendments`: what the description should add or correct, which the prompt asks for
  rather than an issue about the description, read as the issues are (through a fence, one line
  each, clipped the same), the first `MaxAmendments` (20) kept, each an `Amendment` whose
  `Nested` says it is indented at least two columns past the first line (a tab to the next
  multiple of four), one level in however deep, as an agent lists the points of a line that
  introduces them. A pass stored before lines could nest holds plain strings, which read as
  lines of their own (`decodeAmendments`); `Amended` reports some, and
  `Writes` a list the app writes a section for, one with an issue to fix (`ToFix`) or a line to
  add. `List.Text` writes the list as markdown without its marker, for a person to paste.
- `Inert` makes text the app writes into a list it hands an agent (a batch's checklist names a
  repository's packages, rules, and files) read as nothing of the list's own: no marker nor HTML
  comment's delimiter, "for the author" quoted so no dash before it leaves an issue for the
  author, and a box or a unit's tag (`[x]`, `[U3]`) written in parentheses.
- `UnitTag` writes a batch's checklist's tag for its line n (`[U3]`), and `Item.Unit` reads it
  back from the start of an issue's text (either case, bold or in backticks too), 0 for none,
  which `Inert` writes in parentheses in either case; `ParseBatch` reads a batch's list by those
  tags, under the last marker, through headings and notes between its lines, a tag's last line
  winning, so the Security tab's follower tells which unit each line is ([following a
  batch](secalerts/claims.md#following-a-batch)); `Parse` still ends a fix pass's list at the
  first other line, as its amendments and summary below need. `Item.Why` is what the agent
  wrote after "— for the author:" on a line it left, `""` for one ticked or left without one.
- `Clean` makes an issue's text safe for a description: cut first, so no cut opens a code span; no
  marker and no comment, even inside a code span, removed until nothing more goes, so no removal
  can join the text around it into one; outside code spans, tags removed the same way and every
  `<` left written as `&lt;`, mentions, `#123`, `owner/repo#123`, and `GH-123` given a zero-width
  space so they link nothing and a closing keyword closes nothing, web addresses in backticks,
  and an image's markdown made a link's.
- `RenderSection` writes a list's section: its start marker, a blank line, `---`, a blank line,
  **Fixes from review**, each issue cleaned, ticked with its commit only when `ticks` says the
  fixes are pushed, then **Amended in review** and each line to add, cleaned, a nested one
  indented two spaces under the line before it (`cleanAmendments`: one under a line cleaned to
  nothing goes on as a line of its own), and its end marker. A list with only lines to add
  leaves the issues' heading out, and one without them writes the section byte for byte as
  before they existed, so no section written earlier reads as changed; a pass whose agent nested
  lines reads them nested on its next look, and its section is written again once.
  `Find` reads a description as `Absent`, `Present` (exactly
  one start, then one end), or `Damaged`; `ReplaceSection` puts a section in place of the one
  there, keeping every byte of the author's text around it, or after the text past a blank line,
  and refuses a damaged one (`ErrDamaged`) and a description past GitHub's 65,536 characters
  (`ErrTooLong`).

`FuzzParse`, `FuzzClean`, and `FuzzReplaceSection` check the caps, that no marker or tag outside a
code span survives `Clean`, and that the author's text before the section stays.

## Recording a pass

The launcher records a pass as its session starts (`launcher.PassRecorder`, `recordPass` in
`internal/launcher/pass.go`, through core's `launchPasses` and `fixes.Record`, a function rather
than a method, so the window, which binds the `Service`'s methods, can't call it): a launch on a
pull request whose filled-in prompt holds the marker. It records the session's app ID (the row's
key), the pull request, the head it started at (the one whose files it checked, else the inbox's),
the folder the session runs in, whether the session may change files (`!agent.Access.Plans()`,
from the access `BuildPlan` keeps on the plan), and whether the author is a bot or the user. That
gives the pass's `Tell`: `never` for a pass that only plans, a bot's pull request, or the user's
own; `auto` when the launch asked (`LaunchRequest.TellAuthor`, which nil leaves to the settings'
`review.fixTellAuthor` on a teammate's pull request and to no one on an outside contributor's,
`tellAuthor`, and which a routine's launch never asks); `ask` otherwise. Recording a pass closes
the older open passes on the same pull request in the same transaction: the newest is the one its
card shows. A resume or a take-over records nothing: the follower carries the pass on.

## Following it (`Follower`)

The `Follower` is a deferred desktop worker, never bound. It makes a round over the open passes
once it starts, after pruning, then whenever it is woken: by a session that started or changed (core
hands the sessions' watcher, ledger, and service a sink, `sessionsHeard`, that wakes it on an
`event.SessionsUpdated` and tells the Security tab's sweeper too, which until then heard only the
switch), by a pass recorded, or by the inbox reading a pull request again (core's items-changed
callback, `Follower.ItemsChanged`). A round returns when it is next due, which one timer waits for:
`ReadEvery` (a minute) while a session works and its list shows, and `CloseAfter` (a day) after a
session ended. Each pass, in `Service.followPass`:

1. Its session (`Sessions.Session`): one the ledger no longer holds closes the pass; one that ended
   hands the pass to the newest session that resumed it (`Sessions.ResumedBy`, the sessions'
   `GetResumedBy`, which covers the app's Resume and a resume the watcher found outside the app),
   whose ID becomes the pass's `follow_id`.
2. Its list, read in full (`Sessions.LastWords`, the agent's own files on this Mac, which core
   reads whole through `sessions.WholeWords`, never cut to the window's 20,000 runes, so a list
   at the start of a long message is read all the same) only when the start the watcher keeps
   shows a list and that start changed since the last read, or a minute passed while it works
   (an issue ticked past the start changes nothing the watcher keeps); or, whatever the start
   shows, as for an agent that ends with words above its list, once the session stopped working,
   or when the Follower looks for the first time since the app started at a pass whose session
   doesn't work (the agent may have gone on while the app was closed, and a newer build may read
   the same list differently, as when an issue's length cap changes). A message read in part,
   the ledger's start when the agent's files can't be read, is left for the next look, and a
   list that changed is stored with what was read and when.
3. Whether its fixes are pushed, when the pull request was read again, the list changed, the
   session stopped working, or on that first look: the folder's head (`Git.Head`, gitread's
   allowlist) differs from the head the launch started at, and the pull request's head as the
   inbox last read it (`Pulls.Head`) is that commit or has it as an ancestor (`Git.IsAncestor`).
   Nothing here asks GitHub: the push watch has the inbox read the pull request again once the
   branch moves. A folder that can't be read, as once its worktree is cleaned up, leaves what was
   known, and so does a head git can't compare, as one someone pushed after the agent that the
   clone hasn't fetched.
4. A session that ended is recorded once, and its pass closed a day later when nothing resumed it.
5. A telling of the author due on its own (`record.dueTell`, below).

A round that changed anything emits one `event.FixesUpdated` ("fixes:updated"). The store keeps a
closed pass 30 days, and each item's newest 20 closed ones.

## Telling the author (`GitHub`, `Service.TellAuthor`)

A pass writes to GitHub only through the `GitHub` it is given, core's `fixGitHub`, and only when
the user asked: at launch (`TellAuto`), or with the review sheet's Tell the author
(`Service.TellAuthor`, bound, which is its Retry too). A telling (`Telling`) holds the comment,
the user's `fix_started` reply filled in for the pull request, which says the user is reviewing
and is worded to hold whatever the review ends in, until it settles: posted, or, when the user
chose no default, found to have no reply (`Told.NoReply`, which `commented_at` records without a
comment, so the reply isn't looked up again). Then, once the agent listed something to fix, the
section (`fixlist.RenderSection`, its fixed issues ticked only while `Pushed`, `""` for none),
appended after the author's text on the pass's first write (`Append`) and only replaced after.
A telling with nothing to write asks GitHub nothing. `fixGitHub.Tell` runs under the inbox's `Actor.Tell`, the inbox's footing for a
write: the item's lock, a token of the shown account (`checkViewer`), and an open pull request,
listed or not, since an approval takes it out of Review requested. It reads the pull request
before the comment (`readBefore`, one GraphQL point a pass, once across a telling's tries), which
refuses a comment on one merged, closed, or gone since, posts the comment, then reads the
description right before writing it (`FetchPullBody`, one GraphQL point), finds the
section (`fixlist.Find`), and edits it (`EditPullBody`) only when it would change: a later write
that finds none reports the section `removed`, and damaged markers `damaged`, and either stops the
pass's writes for good (`NoticeStopped`). A token GitHub refuses is borrowed again, and the try
that follows repeats no step the first made, so the comment is never posted twice. Every request
carries `github.PurposeFixes`, the budget gauge's Fixes share. The inbox records the writes as
the user's own (`recordTold`, one transaction): the comment counts among the item's comments
(`CountOwnComment`) and in a running snooze's baseline, every other key kept, so it wakes nothing,
and an item the user had seen stays read past the later of now and GitHub's stamps (`KeepSeen`)
only when the pull request's last activity as the telling's first read found it
(`inbox.Told.Before`, that read's `updatedAt`) is no later than what the user saw: the author's
comment since the inbox last read the item, or anything else the user hasn't seen, leaves the
item to read unread, and a telling that read nothing keeps nothing read.

`record.dueTell` decides a telling on its own: the comment as the pass starts, for a `TellAuto`
pass while its session runs (`commentDue`), so the author hears as the review starts and never
after it; the section's first write once the comment settled, or goes with it, and the agent works
on a list with something to fix or to add to the description (`fixlist.List.Writes`,
`sectionDue`), or its fixes are on GitHub (`onGitHub`: pushed, or none to push, as for a list that
only adds to the description), however late the app saw the list, as for an agent that fixed,
pushed, and stopped between two of its looks (a list the agent stopped at without pushing waits
for a click); and a rewrite once the session stopped working with its fixes on GitHub and the
section would change, at most once every `WriteEvery` (a minute). A review that finds nothing to
fix, or only the author's to decide, and nothing to add to the description, writes no section:
the user's own review says the rest. A click (`record.clicked`) tells what hasn't
been told, the comment and, once there is one, the checklist, and a pass told by a click keeps
its section from then on as one told at launch. Each pass carries what a click writes now
(`Pass.Click`, from `record.clicked`: the comment, and the section added or updated, or
neither), which the window's question before the click words. A failed telling stores its
problem: tried again `RetryAfter` (a minute) later on its own, whatever the session does, twice
as long after each failure in a row, at most `RetryAtMost` (half an hour), a count kept in
memory (`failures`) and cleared by a write that succeeds or is refused, unless
it wraps `ErrRefused` (a description the user can't edit or that would be too long, a write
GitHub refused for what it is, `github.IsRefused`), which only a click tries again (`retry_at`
NULL). A pull request merged, closed, or gone since, as the inbox holds it or a read before a
write finds it, is `ErrClosed` too: no one is left to tell, so the pass closes, with no problem
to show and no Try again. One telling runs at a time (`tellMu`), each reading its pass fresh
(`Store.get`), so the follower and a click never both post a comment.

## What the window reads (`Service.Recent`)

`Recent` lists the open passes and every other launched in the last week, newest first, each a
`Pass`: its sessions, the pull request, its `Items` (never nil, each with its `Severity`) and
`Amendments` (never nil), with `Fixed`, `Total`, and `ForAuthor`, `Listed` and `Nothing`,
`Verdict` (`List.Verdict`), `Pushed`, `Text` (the list without its marker), its
`Notice`, `CanTell`, `Open`, and its times. The window (`lib/useFixes.ts`, `lib/fixes.ts`) keeps
each pull request's newest pass, by repository and number, in `FixesContext`: the card's chip
(`FixChip`) and a compact card's mark (`FixMark`) read it, and their list hands each row only the
chip's words (`rowFix`), a plain string, so a pass that changes renders only its row; an ended
session's pill says what its pass fixed (`FixWords`) in place of Findings. The review sheet shows
the pull request's newest pass above its tabs and in a tab of its own, never in the side panel,
whose `AgentVerdict` leaves a fix pass's session out. The banner (`FixBanner`, first among the
sheet's notice strips, which `review/NoticeFold` folds into one line) says where the pass stands and the next step (`lib/fixes.ts`'s `fixNext`): the agent
at work, with Tell the author while `CanTell`, a pass that may tell whose comment hasn't settled,
whose last write failed, or whose checklist the description doesn't show yet; a failed write with
Try again; what holds a finished pass up, fixes not on GitHub or issues still to fix, with Tell the
author or Add the checklist there; then the review its `Verdict` recommends, said first, an
approval with notes first for a list left unrated, and what Your review sends for it while Your
review starts on it (`prepared`); and, once the user's standing review (`review.YourReview`) came
after the pass started (`reviewedSince`), that they're done, or, once they approved it while the
sheet offers `merge_now` enabled (`canMerge`), that it isn't merged yet. While Confirm before posting to
GitHub is on (the banner's `confirm`), telling the author asks first (`PostConfirmDialog`), with
the Fix started comment it posts filled in as the app fills it to post it (the comment replies'
`review.ReplyList.FixStarted`, `fillReply`), or none, and whether it adds the checklist. The
banner sends no review: Your review is the one place to send it. Its approval, once the pass
recommends one (`fixApproves` in the sheet: `fixAction` is `approve`), asks every time, whatever
Confirm before posting says (`FixApproveDialog`): the text it sends, Your review's or the pass's
`Text`, and what follows, the plain approval it starts on, `approve_auto_merge`, or
`approve_merge` at the pull request's default method, each only while offered and enabled
(`approveThens`), a merge's warnings to accept first; `send` takes the chosen text in place of the
composer's. A card that asks for the user's review says Approve meanwhile (see frontend's inbox
cards). Until the user chooses another action, the sheet starts it on
the review the pass recommends (`fixNext`'s first review, `verdictAction`: a plain approval or a
request for changes, none the sheet doesn't offer), and the text it starts from, while the user
hasn't written their own, is the reply the selected action starts from with `fixNotes` under it
(`useReplyBody`'s notes): under any approval, all that's left as small things for later, under a
request for changes, what blocks the merge, unrated issues among it, then the rest as not
blocking, each after a line on what was fixed unless the reply says it (`reviewNotes`), and
nothing under any other action. The text box shows exactly what is sent, and the plain approval
reads "Approve with notes" while it carries notes (the composer's `actionLabel`); it sends
through the sheet's own `send`, as any review does. Show the fix opens the Fix tab (`FixTab`, `SheetTab`'s `fix`, which the
window never remembers as the last tab, since another pull request may have no pass): the issues
left for the author by rating, blocking, minor, and unrated, each group's caption saying what puts
an issue there, then still to fix and fixed (`fixGroups`, `itemParts`), and what the agent said
around its list (`agentSummary` of its last words), and what it added to the description
(`Amendments`, saying whether the section holds them yet), with Use the checklist as your review
at its top, which puts `Text` into the review, so the marker never reaches GitHub, keeping the review
the pass recommends as the action (`useAsReview`), never a comment in its place. The chip's and mark's tone
(`fixTone`) turns to the warning's once the pass recommends changes. A pass that fixed something,
pushed it, and has its checklist in the description (`fixedInDescription`) has the sheet's
approval start from the `approve_fixed` reply (`review.ReplyList.DefaultFixed`, `fallbackOf`),
which points the author there, a bot's pull request keeping its own. The launch options offer Tell
the author on GitHub for a fix prompt
(`Prompt.FixPass`) on a person's pull request the user didn't open, from `CardPrefs.fixTellAuthor`
on a teammate's, waiting on the outside-contributor override on an outside contributor's, and never
saved as a default (`savableChoices`).
