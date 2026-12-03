# Snooze, dismiss, and pin

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/inbox`](../architecture/inbox/README.md), [`internal/reporules`](../architecture/reporules.md)

Each list has four tabs: the list itself with its count (**Review requested 14**), then
**Snoozed**, **Dismissed**, and **Muted**, each counted once it holds anything. In a narrow
window those three show only their icons and counts, with their names on hover. The list's
[sort](inbox-cards.md#sorting-a-list) applies on each of them too. Snoozing or
dismissing an item moves it out of its list's own tab, so the lists only show what still needs
you. A list with nothing in any of its four tabs hides until something arrives, and comes back
on its own tab.

- **Snooze** sets an item aside for a while. Hover a card and click the clock, which shows the
  length (**3d**), to snooze it for your default length; the arrow beside it offers 1 day, 2
  days, 3 days, 1 week, 2 weeks, or 30 days, each with the time the item comes back. The
  item waits in the **Snoozed** tab, soonest back first, then returns to its list on its own at
  the same time of day, even across a change of the clocks. For a day after that, its card's
  story says **back from snooze**. New activity can bring it back sooner; see below.
- **Dismiss** (the archive box) sets an item aside until you bring it back. It waits in the
  **Dismissed** tab, most recently dismissed first, however much it changes on GitHub.
- **Unsnooze** and **Restore**, on the cards in those tabs, put an item back in its list right
  away.
- **Pin** (the pushpin, the last of the card's triage buttons, just before its **⋯**) moves an
  item out of its list into [the Pinned group](#the-pinned-group) at the top of the inbox, and a
  toast says **Moved to Pinned**, with **Undo**. A pinned card shows a filled pin before its
  title, in the accent color, without hovering; hover the card and click the pin among its
  buttons to unpin, and the item goes back to its list, which the toast names (**Back in
  Yours**). A pin outlasts a snooze or a dismissal: the item waits in its tab, pin showing, and
  comes back to the group pinned, so **Undo** leaves the pin as it was.

Every one of these is also in the card's [menu](item-menu.md), under
**Inbox actions**, and in the header of the [review sheet](reviewing-a-pull-request.md) and the
[issue sheet](reading-an-issue.md), always shown there. A snooze, a dismissal, a restore, or an
unmute from a sheet takes the card out of its tab, so the sheet moves on to the next card in the
list, or the one before it at the end, and closes once none is left; an unmute also moves past
the cards the same rule muted. A toast at the bottom of the window confirms each snooze or
dismissal, with **Undo**, over the sheet while one is open. The default length and the wake rules are under **Settings → Snoozing**, which the
snooze menu's **Snooze settings…** opens. Snoozes, dismissals, and pins are kept in the local database only:
GitHub never hears about them. The **N of M** count of a list leaves out the items set aside.

## The Pinned group

The Pinned group sits at the top of the inbox, above **Review requested** and **Yours**, and
holds every pinned item of both lists, so the items that matter most are never buried under a
long list. It shows only while it holds something.

- **What moves:** an item pinned in its list's own tab leaves the list for the group, and the
  list's count drops by one; the toolbar's **Inbox** count and the menu bar are as they were. A
  snoozed, dismissed, or muted pin stays in that tab, marked, and joins the group when it comes
  back. Unpin it, and it goes back to its list.
- **Whose pins:** items you pinned, items a
  [routine](autopilot/snooze-dismiss-pin-by-a-routine.md) pinned, and items pinned with their
  repository or org (see below) all show in the group.
- **Its own order (Recent):** the items pinned themselves first, the most recently pinned
  first, then those pinned with their repository or org, newest activity first, across both
  lists.
- **Sorts:** the group's header has its own sort: **Recent**, **Priority**, **Repo** (A–Z), and
  **Kind** (pull requests, then issues). Each keeps the group's own order among items alike.
- **Priority:** while sorted by priority, the button beside the sort picks what it ranks by:
  - **Whose move** (the default), the card's colored edge: waiting on you now, blocked, yours,
    ready, an agent on it, then waiting on others. The order follows the cards as they change, as
    when an agent starts.
  - **Priority labels**, such as `P0` to `P4`, `priority: high`, `high-priority`, or `critical`.
    A bare `high` or `low` label names no priority on its own.
  - **Project Priority field**, an issue's Priority field in its projects or its organization's
    issue fields. Pull requests have no such field, so they come after.

  Labels and the field fall back to whose move for ties, and put the items with neither last.
- **The rest:** the group collapses from its header like a list, the filter narrows it as it
  narrows the lists (**1 of 3** while filtering), and a sheet opened from it steps through the
  group (**1 of 3 in Pinned**). The sort, the priority basis, and whether it is collapsed are
  kept for the next launch; a [backup](../backup-files.md) carries the sort and the basis.

## One toast at a time

The window shows one toast at a time. One that answers your click shows at once; if another was
showing, that one waits behind it and gets its full time again when it comes back, so an **Undo** is
never lost. One you didn't ask for, such as a worktree cleanup's, an update's, or the Scripts tab's,
waits its turn. While more wait, the toast says which it is, as in **1 of 3**.

## Pinned and muted repositories and orgs

A rule can cover a whole repository, or an org (or a user) and every repository it owns. Set one
from a card's menu, under **Inbox actions → Pin or mute repository**, which offers the card's
repository and its org, or in **Settings → Repositories → Pinned and muted**, which lists every
rule, each org first and then its repositories, with **Pinned** or **Muted** to switch and **✕**
to take it off, above a field that adds one (an org such as `acme-org`, a repository such as
`acme-org/example-repo`, or a link to either on GitHub). The field suggests your clones' and the
inbox's orgs and repositories that have no rule yet; a repository typed in full that is neither,
or a link to one, comes first, as *Pin acme-org/example-repo · not cloned or in your inbox yet*,
since any repository can be pinned (the [Security tab](security-alerts.md) reads a pinned one's
alerts, clone or not).

- **Pinned:** the repository's items count as pinned. They show in [the Pinned
  group](#the-pinned-group), right after the items you pinned yourself, newest activity first, and
  match `is:pinned`. Their cards show a filled pin, marked
  **Pinned with acme-org**, which a card doesn't unpin: the rule does.
- **Muted:** the repository's items wait in each list's **Muted** tab, whether or not they are
  also snoozed or dismissed. They count nowhere: not in the **Inbox** tab, the menu bar, or a
  list's **N of M**, and a new review request or assignment in a muted repository shows no
  banner. The inbox still reads them with every refresh, so they're current when you unmute, but
  nothing follows their running checks or checks their changed files. **Unmute**, on each card in
  the tab, takes the mute off the repository or org that set it.
- **Which rule wins:** a repository's own rule wins over its org's, so you can mute an org and pin
  one of its repositories. A target is pinned or muted, never both.
- **Release:** on **Scripts → Release**, a muted repository is listed in the folded **Muted**
  group, with **Unmute**, and GitHub isn't asked about it; a pinned one comes first in its group.
  Muting a listed repository regroups it without a request. Unmuting one the page never read
  reads that repository alone.
- **Security:** while the [Security tab](security-alerts.md) is on, a pinned repository's alerts
  are read even without a clone, and it comes first under its owner in the tab's Org order; a
  muted one's alerts are neither read nor shown. A pinned org is never read whole, only its
  repositories you clone or pin by name.

A toast confirms each change, with **Undo**. The rules live in your settings on this Mac;
GitHub never hears about them.

## Waking a snooze early

When you snooze an item, its activity as the last refresh read it is recorded: the head
commit, the number of commits and comments, its reviews, and whether it is a draft. Every
refresh compares the item with that record, and a snooze ends at once when the new activity
reaches any of your rules:

| Rule | Choices | Default |
|---|---|---|
| New commits | **Never**, **Any** (any push), **3+**, or **5+** new commits | Any |
| Reviews | **Never**, **Decisions** (an approval or a request for changes, or the review decision turning to either), or **Any** (also a review that only comments) | Decisions |
| New comments | **Never**, **Any**, **3+**, **5+**, or **10+** new comments | Never |
| Marked ready for review | **Never** or **Any** (a draft pull request taken out of draft) | Any |

**Any** push counts a force-push too, which keeps the commit count but moves the head, except
on a bot's pull request, where a force-push is usually a rebase. Comments include review
comments and bots' comments, since GitHub reports only their count; a higher threshold rides
out bot noise. Counts are measured from the moment you snoozed, so three comments over three
refreshes reach **3+**. A pull request turned into a draft never wakes a snooze, and a draft
snoozed before this rule existed still wakes when it's marked ready.

An item woken early comes back to its lists with its card's story saying what was new, most
decisive first, such as **back early: approved, 2 new commits**, **back early: changes
requested, force-pushed**, or **back early: marked ready for review**. Only the activity that
met a rule is named.
Dismissed items never wake, and a snooze that has ended is not woken again; snoozing an item
again starts a fresh record.
