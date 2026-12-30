# The Notifications page

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/notify`](../architecture/notify.md), [`internal/event` and `internal/desktop`](../architecture/event-and-desktop.md), [`internal/ghthreads`](../architecture/ghthreads.md), [`internal/threadrules`](../architecture/threadrules.md)

The **Notifications** tab, beside **Inbox**, holds everything the bell and the GitHub button
are quick views of, on two tabs: **Nilbox**, the app's own notifications, and **GitHub**, your
[GitHub notifications](github-notifications.md). Each tab counts what its list opens on, so
reaching zero empties it: the Nilbox tab its unread (**New**), and the GitHub tab every
notification still in your GitHub inbox, read or not (**Inbox**), since on GitHub it's **Done**,
not a read, that takes one out. The **Notifications** tab in the window's header adds the two.
The page opens on the tab you chose last, unless a quick view's **View all** asks for the other,
which also opens that tab on the list its quick view counts (**New**, or **Inbox**); the choice
is the window's memory, which a [backup](backing-up.md) never holds.

Each tab lists what it holds newest first, under a heading for each day (**Today**,
**Yesterday**, the weekday within the week, then the date), which stays at the top as its day
scrolls past. An unread entry carries a dot and a bolder title. One that tells of something gone
wrong (a failed run or release, a workflow run GitHub says failed, a leaked secret) stands out in red,
with a faint red wash and a bar at its edge, and one that wants a look (a security alert, the API
budget draining, a routine waiting on you) in amber; the bell's and the GitHub button's quick views
show them the same way. **Show** picks the tab's list, and **Type** what kind; the toolbar's
field [filters](filtering.md) the list too. Long lists stay quick: only the rows near the screen
are drawn.

## Nilbox

Up to the latest 1,000 notifications, in the local database (the `notifications` table), whether
or not a banner was shown, in two lists, each entry in exactly one:

- **New** (where the tab opens) lists the unread, which the bell and the tab count. **Mark all
  done** marks them all read. With nothing new, it says *You're all caught up*, with **Show
  history**.
- **History** lists the read: what you opened or marked done, and what [cleared
  itself](menu-bar.md#read-without-asking) once you had dealt with it. **Clear history** forgets
  every read notification, after asking; unread ones, banners, and settings stay. With nothing read
  yet, it says *No history yet*.

**Type** is **Reviews**, **Assigned**, **Snoozes**, **Releases**, **Runs**, **Status**, **API
budget**, **Updates**, **Autopilot** (its five kinds together, offered while Autopilot (beta) is
on), or **Security** (the [Security tab](security-alerts.md)'s four kinds together, offered while
Security alerts (beta) is on, whose entries open their card in the tab). Click an entry to open it
as the bell does, which marks it read and moves it to History. Point at one: an entry in New offers
**✓ Done**, which moves it to History, and one in History **Mark unread**, which moves it back to
New and the bell. When the toolbar's field matches nothing in the list shown but does in the other,
the note says so (*2 in History*) with a button that shows them.

## GitHub

**Inbox** (where the tab opens) lists every notification Nilbox keeps a copy of, the ones still in
your GitHub inbox, read and unread, grouped by the pull request or issue each is about, with the
counts and when GitHub was last checked, a refresh button that checks it now, **Open on GitHub**,
and **Settings**. It says why GitHub refuses the token, why the last check failed, and when GitHub
holds more than the newest 1,000. **Type** is **Pull requests**, **Issues**, **Releases**,
**Actions** (workflow runs), or **Other**. A line whose item is merged or closed says so. Click a
line to open it on GitHub, which marks its unread notifications read there, as GitHub does; the line
stays in Inbox until it's done. Point at it for **✓ Done**, the labelled action, which takes it out
of your GitHub inbox. It is always at the line's right edge, so you can mark one line after another
done without moving the pointer; the quieter **Show in inbox** (while the inbox lists its item) and
**Mark read** come before it, and a failed workflow run has [**✦ Fix…**](#fixing-a-failed-run). With
nothing left, it says *Your GitHub inbox is empty*. A large backlog of read notifications counts
until it's done: [Mark all done](#mark-all-done) clears it. Each mark goes to GitHub at once, one
line at a time, through the same paced lane as clearing. While Nilbox doesn't read your GitHub
notifications, the tab says so and offers **Turn on**, which checks GitHub straight after.

## Fixing a failed run

GitHub notifies you when a workflow run you started fails: a release's, on its tag, a scheduled one, or
one on a branch. Its line says so in red, and shows, from what Nilbox already holds:

- **What it belongs to.** The pull request in your inbox on that branch, or the issue whose worktree
  the branch came from, as a chip with its number (*#479*). **Show in inbox** goes to its card.
- **Who is on it.** The session you launched to fix it (*Claude · working*), and then the chip of the
  pull request it opened.

Point at the line for **✦ Fix…**, beside **✓ Done**, here or in the toolbar's panel. It finds the run
on GitHub (one REST request and one GraphQL point, only on this click) and shows its commit, the jobs
that failed with the step that did, and **View run**. It says first when the workflow **has passed on
the branch since**, so you don't send an agent after something already fixed. Then:

- **A run of a pull request in your inbox** is fixed there: **Fix checks on #479** is the card's own
  launch, on the pull request's branch and in its worktree.
- **Any other run** launches here, with a prompt for failed runs (the **Fix failed run**
  [starter](prompts.md#starter-prompts), or your own), the agent, profile, model, and the rest of the
  launch options, and a preview. It starts in a new worktree (`run-ci-main-20261230`), from the run's
  own branch, or from the default branch for a run there, on a tag, or on a branch deleted since, and
  opens a pull request against it. A repository with no clone is cloned first. A tag stays as it is:
  the fix ships in the next version, which you release.
- **A run on a fork's branch** is only shown: fix it from its pull request.

While a session is at it, the line offers **Show**, its terminal, in place of **Fix…**.

## Mark all done

GitHub's API marks notifications done one at a time, so a big backlog takes a while. **Mark
all done…**, at the right of the GitHub tab's toolbar and in the note that says GitHub holds more
than the newest 1,000, marks them done for you in the background, as GitHub's own **Mark as
done** does: each leaves your GitHub inbox, and one with new activity comes back on its own.
It's offered while Nilbox reads your notifications, GitHub lets the token read them, your
GitHub inbox isn't empty, and no bulk mark is running.

- **What.** The dialog opens at once, counting from the list the tab already holds. **Older
  than** picks **Any age** (the default), **1 day**, **1 week**, **1 month**, or **3 months**,
  and every repository is counted again at that age, the noisiest first (*412 notifications ·
  37 unread*); one with none that old leaves the list, and its box is remembered. Every
  repository starts ticked, or, when the toolbar's field names repositories (`repo:`), only
  those, so filtering to one repository and clicking does what GitHub's per-repository button
  does. **Select all** and **Select none** tick what's listed. With every repository ticked,
  everything that old is marked, notifications about no repository and those past the newest
  1,000 included; otherwise those of the repositories ticked, past the newest 1,000 too, which
  is why the final count may be higher. Anything updated after you click, or within the age
  you chose, stays.
- **How long.** It marks one notification every 1.5 seconds, at most 40 a minute and 1,200 an
  hour, in a lane of its own, so clicks and automatic clearing keep theirs: 1,000 take about 25
  minutes. The dialog says how long before you confirm. Each mark is one REST request, and so is
  each page of 50 it reads; a page it reads stands for a minute, and a notification Nilbox sees
  updated since you clicked is left alone.
- **While it runs.** A band under the tab's header says how far it got (*Marking done on GitHub:
  412 of 1,180 · about 19 minutes left*), with a bar, and why it waits, if it does: GitHub asked
  for a break, the API budget is down to its reserve until it refills, your `gh` token is for
  another account, reading is off, or GitHub isn't answering (it tries again a minute on). The
  list loses the marked notifications every few seconds. The toolbar's GitHub button shows the
  same line at the top of its panel, from any page. **Stop** stops at once: what was marked
  stays marked, the rest stay in your inbox. Quit while it runs, and it carries on where it
  left off when Nilbox opens again, at the same pace. One that fails three times is left in
  your inbox and counted; after 200 such, it stops.
- **When it ends.** A toast says so, from any page (*Marked 1,180 notifications done on
  GitHub*), with how many couldn't be marked, and the band says the same, with **GitHub's Done
  view**, until you dismiss it (**×**). There is no undo in Nilbox: GitHub's Done view moves any
  back to your inbox.

### Cleared

**Show → Cleared** shows what clearing did. **Clearing soon** lists each clear waiting to be sent,
why it clears, and when it goes (*in 12s*), with **Undo**, which keeps the notification. **Recently
cleared** lists the last 50 that settled and how: **Marked done**, **Marked read**, **Kept**,
**Couldn't clear**, or **Skipped**, with why; a click opens the item on GitHub. A line you mark
done yourself isn't recorded here, since it just leaves the copy Nilbox keeps: *Notifications you
mark done yourself are in GitHub's Done list*, whose link opens GitHub's own list of what was
marked done. While automatic clearing is off, it offers to turn it on.
