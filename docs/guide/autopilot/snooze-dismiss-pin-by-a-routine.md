# Snooze, dismiss, and pin: by a routine

[Docs](../../README.md) › [User guide](../../README.md#user-guide) › [Autopilot](README.md) · Design: [Local actions: by a routine, Undo, and hands off](../../architecture/autopilot/local-actions.md)

A routine can pin, snooze, dismiss, or restore an item, as you do from its menu. Each runs at
once wherever it sits in the routine, in Ask first too, needing no OK, and acts on any item, an
outside contributor's too, since it changes only what this Mac shows. A routine's snooze lasts as
long as the routine says, and wakes by your own [rules](../snooze-dismiss-pin.md#waking-a-snooze-early), as yours does.
The row says which routine did it, *Snoozed by ⚡ Snooze passing bot PRs · back Thu, 9:00 AM*,
*Dismissed by ⚡ ... · 2h ago*, or *Pinned by ⚡ ...*, until you change it yourself: your own
snooze, dismissal, restore, pin, or unpin takes the mark over at once. A routine's pin moves the
card into [the Pinned group](../snooze-dismiss-pin.md#the-pinned-group), as yours does.

A routine's Snooze and Dismiss never replace what you set aside yourself: an item you snoozed or
dismissed stays as you left it. Its Restore is there to bring an item back to your attention
when the routine's conditions hold, your own snooze or dismissal included; setting the item
aside again afterwards is you handling it, and the routine goes on as before. Whatever you
change while a routine's step is on its way wins. Taking back what a routine did, by restoring
what it snoozed or dismissed, snoozing it again yourself, unpinning what it pinned, or **Undo**,
leaves the routine hands off that item from then on (*Left alone: you brought back what it
snoozed*), until you choose **Let it act again**. Pause Autopilot and a routine's active hours
hold local actions too; they run on Resume, or when the hours begin. A Dry run records what
would run, and changes nothing.
