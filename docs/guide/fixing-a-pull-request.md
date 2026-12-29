# Fixing a pull request

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/fixes`](../architecture/fixes.md) · See also: [Reviewing a pull request](reviewing-a-pull-request.md)

When a teammate asks for your review, writing up each problem for them to fix often takes about
as long as fixing it. The card's agent button on a teammate's pull request you're asked to review
launches **Review & fix** (the review requested situation's prompt, see [Launch
defaults](launch-defaults.md#a-situations-prompt)): its agent reviews the pull request in a
worktree at its head, reads the pull request's checks on GitHub (waiting for any still running),
shows what it found as a GitHub task list, every failing check on it, resolves any conflicts with
the base branch first by merging the base in (never a rebase, so the push needs no force), fixes
each issue it can in a commit of its own, ticking it, runs the repository's checks, and pushes once
to the pull request's own branch, never forced. Then it waits for the checks its push started, and
fixes one its changes broke in another commit, pushed the same way. What only the author can decide it leaves unticked
with why, rated **blocking** or **minor** ([What blocks the merge](#what-blocks-the-merge)), and
it ends by recommending your review. A trusted bot's pull request whose checks fail launches
**Fix checks** instead (the prompt for when checks fail), and any other bot's, or an outside
contributor's, keeps launching **Review**; pick **Review & fix** from the launch menu there when
you mean to.

Nilbox follows the pass from the agent's own files on this Mac, never from GitHub, so it costs no
request. The card counts it (**Fixed 2 of 3**, or **3 issues** before the first fix, or **Nothing
to fix**), its tooltip lists the issues, and once the session ends its pill says the same in place
of **Findings**. Once the agent is done and recommends approving, a card that asks for your review
says **Approve** in place of **Review** or **Re-review**, and opens the sheet on that approval.

In the review sheet, a notice above the tabs says where the pass stands and what to do next, first
among the sheet's [notices](reviewing-a-pull-request.md#notices). While the agent
works, it says so, with **Tell the author** while the author hasn't heard from you. Once the agent
is done and its fixes are pushed, it leads with the review the agent's ratings recommend, and
says what **Your review** sends for it: Your review starts on that review, its button named for it
and its text ready to send, so there is one place to send the review.

- **Approve** when the agent left nothing for the author.
- **Approve with notes** when all it left is minor: the issues go under your approval as small
  things for later.
- **Request changes** when something it left blocks the merge: what blocks it is listed, then the
  rest as not blocking.

The text is your reply for that review, with the issues added under it, with why, and a line on
what you fixed on the branch unless your reply says it. Your **Fixed, LGTM** reply does: it's the
approval's default once a pass fixed something, pushed it, and has its checklist in the
description (a bot's pull request keeps its own default). The text box shows exactly what is sent,
and the button says exactly what it does, so nothing goes to GitHub until you click it. Edit the
text as you like: once you type, the words are yours. An approval the pass recommends asks first,
every time, whatever **Confirm before posting to GitHub** says, since it holds two choices: the
text it sends, your review's or the fix's checklist (under a line that tells the author it's
approved, what was fixed, ticked, and what is still open), and what comes next, **Just approve** (where
it starts), **Merge when ready** (auto-merge, which waits for the checks the agent's push started),
or a merge now, each only while the sheet offers it. A merge's warnings wait to be accepted there,
as in its own question. Or pick another action from the button's
menu: the notes follow it, an approval's under any approval, what blocks the merge under
**Request changes**, and none under a comment. A list the agent didn't rate, as one from before
the ratings, starts on **Approve with notes**: choose **Request changes** if an issue blocks the
merge. Once you've approved or asked for changes since the pass started, the banner says so, and that
it isn't merged yet while you approved it and can merge it. If the
agent stopped with issues still to fix, or its fixes aren't on GitHub yet, the banner says that
instead. Whether the fixes are pushed Nilbox works out from the worktree and the head its last read
of the pull request found.

**Show the fix** opens the **Fix** tab, beside Files, Comments, and Commits: what the agent left for
the author, by its rating, each with why, then what it hasn't fixed yet, what it fixed, each with
its commit, and what it said around its list, its recommendation included, read from its own
files. **Use the checklist as your review**, at its top, puts the whole list into your review without
the hidden line the agent wrote above it, keeping the review the pass recommends. The side panel keeps to the review: a fix pass's session takes no
room there. The card's chip takes the warning's color once something the agent left blocks the
merge. Under a branch rule that requires approval of the most recent push, your approval doesn't
count for your own push, so ask another reviewer there.

## What blocks the merge

The Review & fix prompt sets the threshold, and Nilbox reads each rating from the agent's list. An
issue left for the author is **blocking** only when the agent can say what goes wrong if the pull
request merges as it is: a bug, a crash, lost or corrupted data, a security hole, a build, test,
or required check that fails, a breaking change the pull request doesn't mean to make, or a change
that doesn't do what the pull request says. Anything else is **minor**: a follow-up, a
nice-to-have, a missing test for code that works, a gap in test coverage or documentation, or a
question. A check that fails for a reason the agent can't fix there, whether it runs locally or on
GitHub, before the agent's push or after it, goes on the list as blocking, as do conflicts with the
base branch that only the author can settle, which the agent leaves unmerged; the fixes are pushed
all the same. The agent never recommends approving while a required check fails or is still
running. The agent fixes every issue it can, so what it leaves
is what needs the author. To move the line, edit the Review & fix prompt in **Prompts**: its third
step holds the threshold.

## Telling the author

The agent posts nothing on GitHub: telling the author is Nilbox's, and only when you ask. A fix
launch on a teammate's pull request asks to, unless you untick **Tell the author on GitHub** in its
launch options or turn off **Settings → Reviewing → Fixes → Tell the author when a fix starts**
(on to start with). An outside contributor's pull request is told only when you tick the box,
which waits for **Use profile permissions for this item**, since without it the agent pushes
nothing. A bot's pull request, and your own, are never told.

As the review starts, before anything is found, Nilbox posts one comment, your **Fix started**
reply, which says you're reviewing the pull request and asks the author to hold off on pushing
meanwhile, worded to hold whatever the review ends in (none, if you chose no default for it). On a
[security advisory's private fork](security-advisories.md), it goes on the advisory. Once
the agent shows a list with something to fix and starts fixing, or once its fixes are pushed,
Nilbox adds a section at the end of the description, under a divider, between hidden markers:
**Fixes from review**, a task list GitHub counts ("0 of 3 tasks" in its lists). A list the agent
stops at without pushing anything waits for **Tell the author**. It never touches the author's own
text. When the session stops working with its fixes pushed, it writes the section again with the fixed issues
ticked, at most once a minute; nothing is ticked on GitHub before the push. A review that finds
nothing to fix, or only what the author has to decide, writes no section: your own review says the
rest, as the banner sets it up. The section never says how an issue was rated: that is your
review's to say. A description edit notifies no one, so the author hears from you twice: the
comment as you start, and your review at the end. If the author takes the section out, or edits
its markers by hand, Nilbox writes it no more.

The description itself is no issue for the list. When it is out of date, or misses what the
repository's guides ask of a pull request, the agent doesn't leave that to the author: it writes
what the description should add or correct, and Nilbox adds those lines to its section, under
**Amended in review**, below the author's own text, which stays as it is; points the agent lists
under a line stay under it. A review whose only
change is to the description writes its section without waiting on a push, since there is none,
and the **Fix** tab lists the lines under **Amended in the description**, saying whether they are
there yet.

The banner and the Fix tab say what Nilbox told the author, with **View your comment**. A launch
that didn't ask offers **Tell the author** in the banner until the agent is done, which tells them
now, and keeps the checklist from then on as one that asked; once the agent is done, your review
tells them. While **Confirm before posting to GitHub** is on, the click asks first, showing your
**Fix started** comment exactly as it posts and saying what it adds to the description, the
checklist or what the description should add or correct, if anything. A write that failed shows
why in the banner, with **Try again**, and is tried again a minute later on its own, then less
often while it keeps failing, at most every half hour, unless GitHub refused it for what it is
(you can't edit the description), which only **Try again** tries again. Once the pull request is
merged or closed, nothing more is written, and the pass ends without a word: there is no one
left to tell.
Telling costs the comment, one GraphQL point to read the pull request before it, and one to read
the description right before each of its edits, so about six points and requests a pass; the
budget gauge counts them as **Fixes**. The card stays read through Nilbox's own writes, unless
GitHub had something you hadn't seen yet, as the author's comment, which leaves it unread, and a
snoozed pull request doesn't wake for its comment.
