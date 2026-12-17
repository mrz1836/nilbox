# The Security tab's tests

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`frontend`](README.md) · Code: [`frontend/src/components/security`](../../../frontend/src/components/security) · See also: [The Security tab](security-tab.md)

What the window's tests of [the Security tab](security-tab.md) hold it to, each through the
shared platform fake (`test/platform.tsx`).

`lib/security.test.ts` and `lib/securityFilter.test.ts` test the words (each fact said once),
the edge, the track, the lookups, every filter key, a package narrowed, a row the clones alone
raise, the triage story (a repository's too), a whole repository's alerts, and what can't be
read; `lib/securityPackage.test.ts` the bump and the narrowing on Go's cases; and
`lib/securityFix.test.ts` the Fix dialog's rules, each row's key by version, a clone behind
held, one that may be fixed unticked;
`SecurityView.test.tsx` the inbox's header, tabs, and sort, triage from the card's quiet controls
and its menu with the inbox's toast and Undo (the snooze settings too), Unsnooze from a card's
primary, the empty lists, the notices' one line, their disclosure, and their close (until they
change, and while samples stand in), the admins-only note, the filter (its No items match, a list
pointing to the others, and a row's repository), a card asked for, Clone it, How to read with a
marker on each part its paragraph says, the Fix dialog opening (from the Repo order too), Fix
checks, a row as its fix moves from its session to gone, Check now, the status it answers shown at
once and the cards it reads again,
and a whole repository set aside from its Repo-order heading with Undo, restored from its heading
in Dismissed, and none from an owner's heading;
`FixDialog.test.tsx` the ticks and their reasons, the prompt filter, the profiles summed up, the
count on the button, the launches in turn with their alerts (the second waiting for the first), a
hold, a busy clone, and a failed clone on their rows, the batch stopped by closing and its toast,
the rows that didn't start opened again, a fix left unrecorded, mixed agents with and without one
chosen, a repository cloned first, the preview, the secret's revoke box in each validity, a row
with no alert launched by its own key beside a clone behind held, and a clone's two advisories;
`SecurityCard.test.tsx` the
card's anatomy (the inbox's story, chips, track with its titled steps, and action column), the
inbox's session tag and panel from the window's own list and from what Go said, a fix's pull
request as the next move while its session works, Dependabot's opening on GitHub with its checks
and why, its merge waiting, a row's own Fix… only on a row to do on a card of many rows, a
card's ✦ Fix… off while no row is to do, each alert's Snooze, Dismiss, and Unsnooze, a row's
whole repository from its drawer (none from a row the clones alone raise) and its Restore from
the tag, drawer, menu, and primary of a card its repository's triage put there, the card's
menu, accessible name, and description, each row's context in its drawer, the rows the clones
alone raise in each wording, their drawer, what a row's clone raises beside its alerts, the
card's word on the clones, the title's focus ring unclipped and its bump whole, unfixed
advisories counted, a card of one such row with no triage of its own, the
title unfolding every drawer (by keyboard too), the GHSA and rule IDs opening GitHub, a row
unfolding from a click on it but never from a control or a drag, and a row's admins-only line; `SecurityChip.test.tsx`, `card/CompactRow.test.tsx`, and `review/ReviewHeader.test.tsx` the chip; `LabsSection.test.tsx`
and `SecuritySection.test.tsx` the settings (with `SettingsView.test.tsx` for the section shown
only while on and its links, and `RefreshingSection.test.tsx` for the row it doesn't have);
`lib/securityProgress.test.ts` the progress's words, the slow threshold, and the failures, and
`SecurityView.test.tsx` and `SecuritySection.test.tsx` the progress drawn mid-sweep;
`useSecurity.test.tsx` the reads, the cards' again on the inbox's, the sessions', and
Autopilot's updates, a reload that reads the cards only if they changed, a view kept in the lens
Go keeps, and the
progress followed from the status, from its events, and never past the sweep's end; `securitySessions.test.ts` the sessions found by ID or made from Go's words, and
a card's own kept while they hold the same data; `securityShare.test.ts` a view shared with the one
before; `LoadMore.test.tsx` the end watched ahead of its scroller; `SecurityView.test.tsx` the list
drawn a page at a time, from its first page again, with whole sections under the headings and the
card asked for drawn past them; `App.security.test.tsx` the tab, its badge, the menu bar's and a
banner's card, the chip's, and Fix checks found by its item; and `App.security.renders.test.tsx`,
the tab's render profile (run through the React Compiler by `pnpm test:renders`): 500 cards, the
first page alone mounted on opening, and each read, sessions update, toast, filter keystroke,
change of order, and sweep's progress rendering only the cards it changes or brings, with the
tab's own work timed at 2,000 cards.

By repository: `RepoCard.test.tsx` the card's anatomy (edge, initials, story, byline, kinds,
severity bar), its chips only when unusual, each edge's story and move (Open #88 into the review
sheet or onto GitHub, Waiting for GitHub, Unsnooze and Restore), its Refresh (by its `repo:` key,
spinning and in sight while it reads, once however often clicked, and in its menu in every
list), the whole repository's triage,
✦ Fix N in one session… and its ▾'s scopes, counted, only once the tab hands a fix and never for
a secret, and, unfolded, the groups under their headings, each group's first three and Show
all, each fix's words and state, Also in N from the list it is in, its name opening its alert,
and its always-shown "N alerts ▸" unfolding its alerts under its line, read once in the card's
list, each with its summary and GHSA and opening its own page, saying why it couldn't or that
none is left, and one for a fix of one too; the card's ↗, ⌘ on its title, and its ⋯ (Open on
GitHub, Copy link, Alert actions in each list); `SecurityView.test.tsx`
a repository's Refresh (Go's answer shown, No alerts left open on GitHub, why it failed), the
lens switch kept by Go, going back to the lens left at once while no view taken since changed
and waiting for Go once one did, a screenful of the other lens drawn first and the rest of its
first page a frame later, the lists and the Org order's headings counted by repository, why a
lens wasn't kept, and the filter narrowing repositories to their fixes and alerts;
`lib/securityFilter.test.ts` severity alert by alert, a row of two fixes narrowed to the one a
key or a word keeps, a summary, a message, and a place found by fix but not by repository, every
key and word by repository, a filtered repository's edge and pull requests, and the alerts the
cards show in either lens summing to the tiles' count (its rows' units') for every set of
severities under each key and each advisory ID, on a mixed sample (lodash's runtime and
development bumps on one row) and at scale; `useSecurity.test.tsx` a visit to a lens, its reads,
a triage's answer read again in it, its end, and a lens chosen ending it; `securityShare.test.ts`
each unchanged repository's card kept; `App.security.test.tsx` the repository lens by default,
the toolbar's count and suggestions in it, a card by fix from the menu bar shown for that visit
alone (the lens kept unchanged, the tab opening in it again once left), a triage's answer during
a visit, a repository's card by its key, and Also in keeping the fix lens, in Snoozed's own card
there; `PromptsView.test.tsx` the preview's alerts in either lens; and the render profile the
lens switch, mounting a screenful of the repositories first, then the rest of their first page,
and rendering no card by fix, the biggest repository unfolding, and a read that changed one
repository, each that card alone, and a keystroke in the filter by repository, the first page
of those that match.

[The posture strip](security-posture-strip.md): `lib/query.test.ts` a key's values read, and
one added and taken out (`severity:a,b`, `-is:dev`, among words); `lib/securityPosture.test.ts`
the recount summing to Go's posture in either lens, a row of more than one fix, the tiles under
every filter but severity and the kinds under every filter but kind, the oldest critical, both
lenses' numbers equal for every set of severities under each other filter (a batch's view
among them: a unit done in its session counted Fixing, one given back to do), and what the
strip reads as on; `PostureStrip.test.tsx` the tiles and their ramp, the chips, the switch, and the
facts, the same in either lens, pressed from the filter, those it leaves out fading without a
transition of their opacity, toggling their values, and the trend beside them; `TrendLine.test.tsx` the running totals, the legend, the readout, and a read again
or failed; `SecurityView.test.tsx` the strip over the list, kept while the filter matches
nothing, and none with nothing open; `App.security.test.tsx` `severity:critical,high` typed
pressing two tiles and pressing them writing it, and Runtime only and a kind among words; and
`App.securityFilter.test.tsx` a tile's value written onto the query as typed while the page
draws the one before it. `internal/brand`'s `TestSeverityRamp` holds the ramp to one hue, its
order, and 2:1 on either background layer.

[Select mode](security-tab-select.md#tests) has its own list: the box and range rules, the bulk
bar's counts and triage and its foot, Fix, one session each, and the render profile's `select`,
`selectTick`, and `selectOff` steps.

[The Fix dialogs](security-tab-fix.md): `RepoFixDialog.test.tsx` each scope's count and its
alerts, the scope the card's ▾ chose, Custom and Choose… opening Fixes, one section open at a
time, each section's closed line, the warning past 10 with Take the 10 worst and Split, pass 1
launched alone, the refusal past 50, units left out and counted, the secret's box off and its Fix
alone…, Not cloned's Clone and open, the launch's alerts (the clones' rows too) on the batch
prompt, the batch prompts alone and one that doesn't cover a kind ticked, no batch prompt, the
preview with the real alerts, a hold, samples, the In view and Next pass presets, a start with
something to say unticking what it took and reading the plan again, the closed lines saying why
Go can't plan or launch, and the layout: no column takes `flex-1`, and the open section is the
only part that scrolls; `lib/securityRepoFix.test.ts` its rules and words;
`FixDialog.test.tsx` the same assertions on the shared queue, and the batch path: the prompts for
many alerts first, each repository's row's units a batch may take (lodash's patched web/ unit
sent, its unpatched tools/ one left out and said, a row of none held), a row a batch can't take
held, the preview's alerts, and never for a secret; `RepoCard.test.tsx` the count of what the
dialog ticks, the next pass offered, and a secret's Fix alone… in Open alone;
`SecurityView.test.tsx` the dialog opened from ✦ Fix… and from Choose…, on In view for a card the
filter narrows and on its own scope for one it doesn't, and a secret's own dialog opened from its
repository's card, its card read by fix;
and `LaunchPreviewSection.test.tsx` the preview as one of a group of sections.

[Following a batch](security-following.md#tests): each moment of a batch on a repository's
card and on a row by fix, and a tick rendering one card.
