# The inspector

[Docs](../README.md) › [Development](../README.md#development) · See also: [`internal/devtools`](../architecture/devtools.md), [Build targets](build-targets.md)

A build from source carries an inspector, so you, or an agent helping you, can look inside the
app while it runs, from the terminal: Nilbox Dev (`magex app:build`, `app:run`, `app:fresh`)
and `magex app:dev` alike. A release never does, nor a rehearsal: magex compiles it in only with
the `devtools` build tag, which it passes to a build from source alone, and a guard test fails
on any file that would take it into a release (`internal/devtools`).

From the moment the app starts, the inspector keeps the log, every record from Debug up whatever
the log file keeps, and the events the services emit. Once the window opens, a small agent it
runs in the page on every load keeps the page's console and its uncaught errors, and the trail
of what you do there: each click, key, field typed in (never what you type), and choice
changed, with the card, dialog, or list it happened in. So when something goes wrong, there's
no need to retrace the steps: `magex inspect:trail` already has them.

When something in the window looks wrong, you can point at it instead of describing it. Press
⌥⌘P, or choose **Point at an Element** in the menu bar's menu (or run `magex inspect:point`),
and the window outlines whatever the pointer is over and names it. ↑ outlines the element
around it, and ↓ goes back in, so a whole row or section is as easy to point at as a button.
Click it (the app doesn't act on the click), type what's wrong in the box that opens, and press
Enter; click another element for another note. Escape drops the note you're writing, then stops
pointing, and leaves an open sheet or dialog open. Each note keeps your words, what you clicked
and where (the card, dialog, and list), the view, its styles that are set, the text around it,
and a picture of the window with the element boxed; under `magex app:dev` it also keeps the
React components that render the element and the source file that wrote it. `magex
inspect:notes` reads the open ones back, and each note shows on the trail too, in order with
your clicks.

Notes are kept, with their pictures, in `devtools/` in the data folder, so they outlive a
restart, until they are cleared: with **Clear notes** in Settings → About → Inspector, or
`magex inspect:notes clear=true`. Whoever fixes one marks it done (`inspect:notes done=3`), and
the badge at the bottom of the window counts the notes still open while you point. The
**Point at elements** switch beside **Clear notes** turns pointing off: ⌥⌘P is then the app's
again, and the menu bar's item goes. Only a build from source has any of this: a release runs
no inspector, so About shows no Inspector there.

It answers on a socket in the data folder (`devtools.sock`), which only your account can open,
and sends nothing anywhere. It reads the database read-only: a statement that would write is
refused, and the connection can't write besides.

| Target | What it shows |
|---|---|
| `magex inspect:status` | The build, the process and its Go runtime, the data's paths, the window, the page, and how much each feed keeps |
| `magex inspect:logs [n=] [level=] [grep=] [follow=true]` | The log, the last `n` (100) records at `level` and up holding `grep`; `follow=true` keeps printing until interrupted |
| `magex inspect:events`, `inspect:console`, `inspect:trail` | The services' events, the page's console, and your trail, read the same way |
| `magex inspect:watch [n=] [level=] [grep=]` | The log, the events, the console, and the trail together, live, until interrupted, after the last `n` of each (none unless asked) |
| `magex inspect:point [on=false]` | Turns pointing on in the window, as ⌥⌘P does (not while it is turned off in Settings); `on=false` turns it off |
| `magex inspect:notes [n=] [all=true] [follow=true] [wait=true]` | The open notes you left by pointing, each picture saved as `bin/inspect/note-<n>.png` with the element boxed; `all=true` shows the done ones too, `follow=true` keeps printing each new note until interrupted, and `wait=true` waits for the next note, prints it, and returns |
| `magex inspect:notes done=2,3` or `done=all`, `clear=true` | Marks notes done, or empties the list |
| `magex inspect:sql q="SELECT …" [max=]` | One statement that reads, against the live database, at most `max` (200) rows, and never more than 10,000 whatever `max` asks; a long value is cut short (`json=true` prints it whole) |
| `magex inspect:tables` | The database's tables and their row counts |
| `magex inspect:js code="…"` or `file=probe.js`, `[timeout=]` | Runs JavaScript in the window's page and prints what it returns, once a promise settles, waiting `timeout` seconds (15) at most: an expression, or statements that `return`. `nb` holds helpers: `nb.$`, `nb.$$`, `nb.find`, `nb.describe`, `nb.dom`, `nb.text`, `nb.cards`, `nb.click`, `nb.type`, `nb.press`, `nb.scroll`, `nb.wait`, and `nb.waitFor`, each taking a selector or the name a control shows |
| `magex inspect:dom sel="…" [styles=true] [html=true] [limit=]` | The first `limit` (50) elements a selector matches as the web view lays them out: where each is, whether it is on screen and drawn, and its computed styles and HTML when asked |
| `magex inspect:cards` | The inbox's cards: each one's list, rule, and place, and whether the web view draws it and what is inside it |
| `magex inspect:click target="…"` | Clicks a control, by selector or by the name it shows |
| `magex inspect:shot [out=]` | Saves a picture of the window as its web view draws it, to `out` or `bin/inspect/shot-<time>.png` |
| `magex inspect:security [samples=on\|off] [alerts=<n>] [repos=<n>]` | Where the Security tab's sample alerts stand; `samples=on` puts them in, `alerts` open in all over `repos` more repositories, `samples=off` puts yours back (below) |
| `magex inspect:stacks [debug=2]` | Every goroutine's stack |
| `magex inspect:reload` | Reloads the page |
| `magex inspect:help` | Lists what the inspector does |

**Sample security alerts.** `magex inspect:security samples=on` stands sample alerts in for the
Security tab's own (Labs), so the tab shows every kind of card and every state a row can be in
with no real alert and no request to GitHub: eight repositories, one pinned without a clone, so
its rows say **Not cloned**, and one, acme-org/example-api, with 112 alerts that 24 fixes clear,
more than one session should take, so its **Fix…** warns and offers passes; Dependabot alerts from critical to low, on runtime and development
dependencies, one with Dependabot's pull request open (its checks failing), one Dependabot
couldn't update, one another pull request bumps, merges waiting for GitHub (one still waiting
after a day); code scanning alerts with a fix running in its worktree, a fix's pull request open,
and one merged waiting for the next analysis; a leaked secret still active, one inactive whose
fix merged, to resolve on GitHub, and a generic one; and a list GitHub refuses and one it
refuses for want of a scope, so the tab says what it can't read, and secret scanning only a
repository's admins see, said quietly; and, from the clones alone, a
Go advisory's blast radius: clones with no alert that require a version an advisory covers,
one with Dependabot alerts off, one with no alert raised yet, and one behind GitHub that may
already be fixed, and one behind an alert GitHub closed (with the switch off as they go in,
Check now once after turning it on shows that one). They are kept in a database of
their own in `devtools/`, never yours, and raise no banner; the tab shows them once **Security
alerts (beta)** is on in Settings → Labs, whose first sweep reads them, or at once when it is on
already. `samples=off` puts your own alerts back exactly as they were and removes the samples,
telling nothing: no closure, no banner, and has the switch's sweep read your own at once. Quitting
puts yours back, then removes them too. The tab offers neither **Clone it** nor **Fix checks** on
a sample repository, and its **Fix…** opens the Fix dialog as on your own, which launches nothing
and says so; the launcher refuses a clone of one, and a fix of a sample alert, anyway. Try it on a sandbox's data
(`magex app:fresh`, then `data=` its folder), so turning the switch on reads nothing of yours.
With `alerts=2000`, a fleet joins the curated set, to that many open in all (the curated 128
among them), over `repos=` more repositories (one for every five of the fleet's alerts without
it): Dependabot advisories on one to six repositories each, code scanning rules gathering many
rows, secrets, Go advisories whose blast radius reaches more clones, fixes, sessions, and bumps,
from `alerts=228` (100 of the fleet's) on blocks of a repository's fixes (lodash with six
advisories in `web/package.json` and, at a later version, three in `tools/package.json`, among
others), every alert raised within the last 60 days, and one more closed over the last 30 for
every ten of the fleet's alerts (300 at most), for a trend; samples in
already are swapped straight for the new ones, never through your own.

**Sample mode.** `magex app:fresh inbox=300 alerts=500` (or `app:dev fresh=true` with the same)
opens a sandbox that runs on sample data from every start, offline: an inbox of up to 300
made-up items (`devtools.InboxSamples`, 100 a list, each list's total past what it shows), with
made-up pictures, and the Security tab's samples at `alerts=` and `repos=`, put in before the
app runs, with **Security alerts (beta)** on and the setup finished. The sandbox keeps the sizes
(`devtools/samples.json`), so it opens on them again; the GitHub client every other service
shares refuses every request (`github.Offline`), so the sheets, the notifications, and the
status pages say they send nothing, and nothing reaches GitHub, your token included. Time it with
`magex measure:render data=` its folder ([build targets](build-targets.md#timing-the-window)).

Each target finds the app by your own data folder; `data=<folder>` names a sandbox's instead,
as `app:fresh` and `app:dev fresh=true` make. `json=true` prints the answer's lines as JSON.
A script that holds `$`, or runs long, reads better from a file with `file=`.
