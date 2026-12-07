# internal/devtools

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/devtools`](../../internal/devtools) · See also: [The inspector](../development/inspector.md)

The inspector a build from source carries, which the `magex inspect:*` targets talk to
(`magefiles/inspect.go`; the user's side is in
[the inspector](../development/inspector.md)). It is plain Go, tested on Linux; the desktop side
is `cmd/nilbox/devtools_desktop.go` and, for the picture, `devtools_darwin.go`.

## Only builds from source

Every file of the app that imports it builds only with the `devtools` tag (the `magex inspect:*`
targets import it too, under the `mage` tag), and magex passes that tag to a build
from source alone: `buildTags` in `magefiles/bundle.go` gives it to `app:dev` and to the bundle
`app:build` makes (no flavor), never to a release or a rehearsal, which the magefiles' tests pin,
and `TestOnlyBuildsFromSourceCarryTheInspector` (`internal/repoguard/devtools_test.go`) fails on a
file that imports it and builds without the tag. A release's `devKit`
(`cmd/nilbox/nodevtools_desktop.go`) does nothing, so the bootstrap reads the same either way.
`app:lint` and `app:test` lint and test the desktop code both ways.

## The socket

`Listen` listens on `devtools.sock` in the data folder, mode 0600, after removing a socket a run
left behind; one another running copy answers on is left alone (`ErrInUse`), and the inspector stays
off, which the log says. A connection carries one request, one JSON line (`Request`: a command and
string arguments, as magex passes them), and gets JSON lines back (`Line`), ending with `end` or
`error`. Each line is written within ten seconds, so a client that stops reading never holds the app
up, and a client closing its end ends a command that follows. It speaks no HTTP: only
`internal/github` imports `net/http`.

## What it keeps

`Feed` keeps the last entries of one kind and hands each new one to its followers, never waiting on
a slow one. The log is kept by `LogHandler`, which the bootstrap adds beside the app's handlers,
from Debug up whatever level they write at; the events by `Tee`, which wraps the relay the services
emit into; the page's console and the user's trail by the agent. `stream` sends a feed's last
entries, or several feeds' in time order (`watch`), then follows: it starts following before it
reads what is kept, so nothing between the two is missed.

## The page

`agent.js`, embedded, is the agent. The bootstrap runs it in the main window, the first the app
opens (`app.Window.OnCreate`), on every page load (`events.Common.WindowRuntimeReady`, then
`ExecJS`), and `Page.Eval` runs it again ahead of each evaluation, so a page that lost it gets it
back; it installs once. The agent posts to the app through the web view's message handler, each
message prefixed `devtools:` (`Prefix`); the app's `RawMessageHandler`, set only in a build with the
inspector, hands each message from the main frame to `Page.Receive`. An evaluation's code goes to
the agent as a JSON string with an ID; the agent compiles it as an expression, or else as
statements, runs it with its helpers as `nb`, and posts back the value, made safe for JSON (an
element as its description, a cycle cut short, depth and size capped), or what it threw. The trail
names a control by its label or text, anything else by its label alone or its text when it holds no
other element, and keystrokes in a field only as typing in it, once per pause, never the keys. A
card's description reads whether the web view draws it and what is inside it (`checkVisibility`),
which is what `content-visibility` once got wrong (index.css says why no inbox or notification row
uses it). The agent runs outside the frontend's sources, so
`frontend/src/test/devtoolsAgent.test.ts` runs it in jsdom.

## Pointing

⌥⌘P in the window, the menu bar's Point at an Element (`Page.StartPointing`), or `nb.point`
(`inspect:point`) turns pointing on. The agent's listeners are on the window in the capture phase,
so they hear every key and press before the page does, a sheet's `useModalDialog` (which listens on
the document) included: ⌥⌘P works over a sheet, and Escape, swallowed there, never closes one. While
pointing, the agent outlines the element under the pointer, or, with ↑ and ↓, one around it or back
in (kept while the pointer stays inside it), and swallows every press and click, so the app never
acts; a click opens a box for a note on what is outlined, and Enter posts a `note`. Everything it
draws is one element, the layer, appended inside the open dialog the pointer is over (else the last
`dialog:modal`, else the body) and shown as a `popover="manual"`: a modal dialog leaves the rest of
the page inert, and the top layer draws the popover over it. Every event from inside the layer, and
focus moving into it or back out, stops at the window, so the app hears neither the note's keys nor
focus leaving it. The note carries the trail's target and where, the element as `describe` has it,
its computed styles that are set, the text around it, the view (the `nav` items marked pressed or
current), and, when the fiber React keeps on the element has a `_debugOwner` (the development build
of `app:dev`), the component chain from the fibers' `return`s and the first `/src/` frame of
`_debugStack`, its line the compiled module's and so approximate. The agent hides the layer before
it reads the page and posts. `Page.Receive` numbers the note and puts it on the trail (kind `note`),
then, on a goroutine of its own, since the picture needs the main thread the message came on, takes
a picture with the shot `AttachShot` gave it, tells the agent to show itself again (`noted`), boxes
the element on it (`Outline`, scaled by the picture's width over the viewport's), and keeps the note
after the one before it.

## Notes and the off switch

`Notes` keeps the last 50 notes in `InspectorDir`'s `notes/`, each as `<n>.json` and `<n>.png`,
written through a file beside it and renamed, and reads them back as the app starts (`Page.Open`,
from `devKit.start`), so numbering goes on from the last one. A note is open until `inspect:notes
done=` marks it; `inspect:notes` shows the open ones, and `follow=true` streams each new one, which
is how an agent hears of a note as it is left. `settings.json` beside them keeps the one setting,
whether pointing may start. `Page.sync` tells the agent the state (`InspectorState`) as the page
loads and after each change, and `OnChange` tells the desktop side, which redraws the menu bar's
menu when the setting changes. While it is off, the agent leaves ⌥⌘P to the app and `inspect:point`
refuses (`ErrPointingOff`). The window's Settings reach the agent, not Go: `platform.inspector()`
returns `window.__appDevtools.inspector`, whose choices the agent posts (`inspector` messages), and
`InspectorCard` in About renders only when it is there. A release has no agent, so the card renders
nothing and adds no listener, its `devKit.menu` and `redrawMenu` do nothing, and it writes no
`devtools/`. "Find a setting" leaves the card out, since its index ships in a release.

## The picture

`devKit.shot` has the web view take a picture of what it draws (`WKWebView
takeSnapshotWithConfiguration`), as PNG, on the main thread, and waits for it on a thread of its
own; one that takes longer than the request allows is left to finish.

## The database

`store.ReadOnlyQuery` and `store.Tables` read the live database over a connection of their own,
`mode=ro` and `query_only`, and run one statement that reads (SELECT, WITH, EXPLAIN, VALUES, or a
PRAGMA that sets nothing): the one way a package other than a table's owner reads a table, for a
build from source alone, and never to write.

## Sample security alerts

`SecuritySamples` (`security.go`, `samples.go`) stands the Security tab's sample alerts in for its
own, for `magex inspect:security` (the `security` command, `samples=on` or `off`, through
`Config.Samples`): `newSampleSet` builds, from the time they go in, what GitHub would answer for
eight repositories in neutral names (Dependabot, code scanning, the default secret list, and the
generic secrets), acme-org/example-api among them (`exampleapi.go`: 112 alerts that 24 fixes
clear, 23 of which a batch may take, the shape of the tests' `secalertstest.ExampleAPIAlerts`,
its Go modules ones no other clone requires, so their blast radius raises nothing elsewhere),
the fixes launched and the session running in one's worktree, the inbox's pull
requests that relate, and the clones' Go requirements (`addRadius`: a clone with Dependabot's
alerts off, whose secret scanning only its admins see, that requires a version the sample
`golang.org/x/net` advisory covers; one current with GitHub (`sampleCommit`) requiring one the
logfmt advisory covers, no alert raised yet; one behind GitHub (`behind`) requiring one the jwt
advisory covers, which may already be fixed; and one whose alert of the YAML advisory only the
samples' first read lists, so the next finds it closed and the clone behind), answers each
advisory's ranges with those its alerts name, and stands in for secalerts' `GitHub`, `Repos`
(each clone where a clone root of `~/projects` would put it, as a row's drawer names it),
`Sessions`, `Items`, and `Manifests` with them. Putting them in opens a fresh database in the inspector's folder
(`security-samples.db`, migrated by `store.Open`) and hands it and the stand-ins to
`secalerts.StandIn`, which records the fixes in it, then runs Check now twice, which reads them
while the Labs switch is on (with it off, the switch's own sweep is the first read, and Check
now the second); taking them out puts the Service's own source back and removes every file
of that database, and a run's start removes what a run that stopped short left. The user's own
tables are never read or written while they are in, so nothing of them is left behind and
nothing is told; their tests check every row of the five tables, the notices, and the user's
GitHub's reads. While they are in, the view says so (`View.Samples`), so the tab offers no
Clone it or Fix… on their repositories, and the launcher's clone of one is refused. The desktop
side (`devKit.start`) builds it over core's `Security` service, and `devKit.stop` closes it as
the app quits (`Close`): it puts the Service's own source back first, telling nothing, then
removes the database, so nothing still under way meets it closed.

`Set` takes a size (`SampleSize`, the command's `alerts=` and `repos=`, each a whole number in its
range or `ErrBadSampleSize`): beyond the curated set's 128 open alerts, `addFleet` (`fleet.go`)
adds a fleet to `alerts` open in all over `repos` repositories of its own (one for every five of
the fleet's alerts when 0), every alert, repository, pull request, fix, and session worked out from its
index, so one size always gives the same fleet: seven in ten Dependabot's, on advisories each
raised on one to six repositories (some with Dependabot's pull request running, failing, passing,
or merged, some it couldn't update, some on development dependencies, and the Go ones' clones,
with no alert of theirs, raising blast-radius rows, some behind GitHub), two in ten code scanning
alerts of a dozen rules, one in ten a leaked secret, a few fixes with their sessions, and bumps in
the inbox; every alert raised within the last 60 days, and a manifest of a folder's beside the
root's for npm, Python, and Maven. The counts that follow are of the fleet's alerts, `alerts`
less the curated 128. From 100 of them on (`alerts=228`), blocks of fix units (`fleetunits.go`)
take the place of some of those: one for every 500, at least one, and no more than the fleet's
repositories hold two at a time, or one on a fleet of a single repository (`alerts=500` and
`1000` hold 1, `2000` 3, `10000` 19). A block is on two repositories of the fleet, or its one:
lodash at 4.17.10 in `web/package.json` with all six of its advisories (Dependabot's one pull
request for them failing), and at 4.17.17 in `tools/package.json`, as a development dependency,
with the three that still cover that; a Python package at 1.0 in two requirements files, patched
in `1.0.post1`, which SemVer can't read; a Go module at v1.2.0 in the root `go.mod` with its three
advisories and at v1.3.2 in `tools/go.mod` with the one that covers it, both required at those
versions by the repository's clone where it has one (a block's second repository is pinned
without a clone now and then); a Maven package in two `pom.xml` files; an npm package no version
fixes; and two rules found at eight places in four files and at five in three. A manifest holds
an alert of every advisory of its package whose range covers the version it requires
(`coversVersion`), and of no other, and every advisory names the one CVE its GHSA ID works out
to. Its history (`fleethistory.go`) is one alert closed for every ten of the fleet's, 300 at most
(`alerts=500` closes 37, `2000` 187), on its first eight repositories, or all of them where it
has fewer: npm, Python, and Maven advisories' (never a Go one's, which the blast radius reads;
where a repository already holds an advisory, another of its ecosystem that it doesn't), code
scanning alerts, and revoked secrets, each raised within 60 days and closed on a date of its own
in UTC, from 29 days back to 2, so none closes within the last day whatever the time. The app
stamps a close when a read no longer lists the alert, so the history is played back, not written:
as the samples go in, before they stand in, a `secalerts.Service` of the samples' own over their
database, on a clock set to each read's time, reads those repositories at noon 30 days back and
then once on each closing date, each read listing what is still open, so each alert is stored
closed on its date (`replayHistory`, under a second and a half at any size). A read whose status
says it missed anything (an error, a list it couldn't read, or the switch off) fails `Set`, which
removes the samples' database. Its
repositories are named apart from the curated ones, and its numbers, branches, and
session IDs never repeat. Samples in already are swapped straight for new ones, never through the
user's own source, which would wake a sweep of it: the new go into the database file the last
aren't in (`security-samples.db`, `security-samples-next.db`), and the last close once the new
stand in.

## Sample mode

A sandbox runs on sample data, offline, when its inspector's folder names sizes (`samples.json`,
`SampleSizes`: `inbox`, `alerts`, `repos`), which `magex app:fresh` and `app:dev fresh=true`
write when given them, and every start reads (`ReadSampleSizes`), so the app stays on them as it
opens again. `devKit.sampleMode`, before the core is built, sets `core.Options.Samples`: the
inbox reads `InboxSamples` (`inboxsamples*.go`), a made-up GitHub of up to `MaxInboxSamples`
items, 100 a list with each list's total past what it shows, its IDs, numbers, and times fixed as
it is made (so no later refresh raises an arrival), its details agreeing with its searches (the
viewer still assigned and asked, so none leaves its list), a few pull requests' checks running
until they settle on a schedule, some outside pull requests touching sensitive files, and every
edit refused (`ErrSampleEdit`); `SampleTokens` lends it a token of its own, and `SamplePictures`
draws the pictures. Core then has the shared GitHub client refuse every request
([internal/core](core.md)). `devKit.start` puts the Security samples in at the sizes before the app
runs (`putSamplesIn`), then turns **Security alerts (beta)** on and reads them with it on, and
finishes the setup, which the window reads once as it opens: the samples go in before the switch,
so no sweep ever reads the sandbox's own repositories. A socket it can't listen on leaves the
Security samples out, the inbox's in.

## Trust

The socket is the user's alone, and anything the user runs could already read the data folder. But a
script the inspector runs can do whatever the window can, writes to GitHub through the bound
services among them, which is why only a build from source carries it.
