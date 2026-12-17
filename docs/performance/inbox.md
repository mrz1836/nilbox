# Inbox refresh and the API budget

[Docs](../README.md) › [Reference](../README.md#reference) › [Performance](README.md) · See also: [`internal/budget` and `internal/github`](../architecture/budget-and-github/README.md), [`internal/inbox`](../architecture/inbox/README.md), [Routine searches](../guide/autopilot/routine-searches.md)

How the inbox's refresh, the GitHub API budget the app spends, and the routine searches were
measured, and every recorded run. The numbers and their targets are in [Results](README.md#results).

<br>

## Inbox refresh

**What is measured.** One refresh as the app runs it: the token, which the first refresh
borrows with `gh auth token` (about 50 ms on the M1 Max, 250 ms on the build host) and later
ones reuse from memory for up to ten minutes; then, concurrently, the REST `/rate_limit`
request, the batched GraphQL inbox query, and the details query for the items the last refresh
listed; then a details query for any item new to the lists; then writing the account,
repositories, items, details, and rate readings in one database transaction.

**How.** `magex measure:refresh` runs the bundle's binary with `--measure-refresh`. In that mode
the binary opens no window: it starts the app's core over a scratch data directory, deleted
afterwards, and times five refreshes one after another, using the GitHub CLI login of whoever
runs it. Every request is a read. Running through the app binary measures the production build,
and it is also the binary a per-app firewall has to allow.

**Recorded run.** On the M1 Max (2026-11-11), with the integrations built in: 4993, 2869, 2043,
2259, and 2435 ms, for a median of 2.44 s, the table's number; each refresh cost 5 GraphQL
points. Before them (2026-11-08), with 43 items in the inbox: 4807, 2316, 2165, 2149, and
2296 ms, for a median of 2.30 s. Earlier runs on the same Mac, with at most 20 items,
measured 6935, 1782, 1363, 1490, and 1673 ms (a median of 1.67 s); 6414, 2565, 2418, 2543, and
2342 ms (2.54 s); and 10039, 3863, 2282, 2202, and 2391 ms (2.39 s). The spread is GitHub's:
two builds timed alternately in the same hour gave medians of 2.36 and 2.58 s, while the app's
own work in a refresh of a 100-item inbox, against a fake GitHub that answers at once (reading
what the last refresh listed, the database write, and the inbox the window and the menu bar
read back), takes about 16 ms (`BenchmarkRefreshCycle` in `internal/inbox`).

Each run starts from an empty scratch database, so its first refresh has no listed items to
read alongside the inbox query: the details of all its items wait for the inbox query to
answer, which added 2.5 to 7.5 s, once. Every later refresh read the listed items' details
alongside the inbox query. An existing database already lists its items, so its first refresh
is no slower: refreshing a copy of a real database through the same code took 2.57, 2.33, and
2.51 s.

Before the inbox cards read details, the build host recorded 2822, 3419, 2693, 2328, and
2943 ms, a median of 2.82 s, and three earlier runs of five had medians of 2.99, 2.73, and
2.81 s.

**Where the time goes.** Timed separately with `curl` on the build host, GitHub took 2.6–3.0 s
to start answering the batched query, and each of its three searches 1.2–1.7 s on its own;
GitHub runs them partly in parallel, and its latency moves from hour to hour, so later
refreshes on the M1 Max took anywhere from 1.4 to 3.9 s. The REST request takes about 0.3 s
and overlaps the query, and the database write takes a few milliseconds. The margin under 3 s
is set by GitHub's search latency, not by the app, and it may differ for accounts with more
matching items.

GitHub answers the details query at roughly 150 ms per item, one item after another within a
request: 20 items in one request took 3.2–4.0 s, while two concurrent requests of 10 took
1.9–2.2 s. The app therefore sends batches of at least 10 items, up to 4 at a time, and reads
the listed items' details alongside the inbox query, where they finish first.

<br>

## API budget at 5-minute cadence

Every refresh recorded the GraphQL point cost GitHub charged for its queries
(`rateLimit.cost`, summed): 5 points, 1 for the batched inbox query and 1 for each of the four
details requests that read the inbox's 43 items. At the scheduler's cadence of one refresh
every five minutes, that is 12 refreshes, and 60 points, per hour, out of the 5,000-point
hourly GraphQL budget GitHub reported: 1.20%. With 20 items, a refresh cost 3 points, 36 an
hour (0.72%). The REST `/rate_limit` request does not count against GitHub's rate limits.

While GitHub's search runs slow, the four searches go one request each for a while
([why](../architecture/inbox/README.md#a-refresh-whose-searches-run-slow)): 3 points more a refresh (0.72%).

The details cost grows with the inbox: one request per 10 items up to 40 items, then four
larger requests up to 100 items, then requests of 25 items; each costs a point. Since the
details read each pull request's merge state too (`mergeStateStatus`, which GitHub works out
per pull request, about 90 ms each, measured in November 2026), a request stops at 25 items,
where it took 4.6 s; at 50 it came near GitHub's 10-second limit. Asking for
the same details inside the inbox query's searches, three when this was measured, would cost 12
points a refresh
(2.9% of the budget), because GitHub prices nested lists by the result slots asked for, not
the items returned; that dry-run cost is why the details are a separate query. Before the
cards read details, a refresh cost 1 point (0.24%).

The details read each item's assignees too, live, so a refresh can tell an item you left on
GitHub from one GitHub's search index still returns:
`assignees(first: 10) { totalCount nodes { login } }`. GitHub's dry run
(`rateLimit(dryRun: true)`, which costs nothing and agreed with GitHub's documented 4 points for
a batch of 50 issues with their projects) priced them in November 2026:

| Where the assignees are read | Without | With |
| --- | --- | --- |
| The inbox query's assigned search | 1 point | 2 points |
| A details request of 25 items | 1 point | 1 point |
| A read of 100 items | 5 points | 5 points |

So they go in the details, at no point more a refresh, rather than in the search.

A single item's read (a card's refresh, the read after an agent session stops working, and
Autopilot's fresh read) is 1 point, its verdicts included: asked beside one node, your own
latest approval or request for changes adds no point, with or without an issue's projects
(`rateLimit.cost` 1 each, measured in November 2026). The followers' batches of 25 never ask
for it, since there it would cost a point more per batch.

The [sensitive-file check](../guide/sensitive-files.md) costs no GraphQL points: it reads a
pull request's changed files from the REST API, whose separate budget is 5,000 requests an hour.
It runs only for pull requests from outside the repository (and collaborators', by default),
and only when one's head commit has moved since its last check: two requests for a pull request
of up to 100 files, plus one per further 100. A refresh that finds nothing pushed checks
nothing, and one refresh checks at most 20 pull requests. A launch on such a pull request asks
for its head once more, one request, and lists its files again only if it was pushed since.

The [review sheet](../guide/reviewing-a-pull-request.md) spends nothing on the scheduler's
budget: it reads only when you open a pull request, and nothing ahead of time.

| What you do | Requests |
|---|---|
| Open the sheet | None: it shows what it read last time |
| Its refresh, nothing pushed since | 1 GraphQL point, its assignees included (none within 20 seconds of the last, unless GitHub was still working out whether it can merge, when it asks up to twice more, or the header's refresh button asked) |
| Its first refresh of a pull request of up to 100 files | 1 GraphQL point and 1 REST request |
| Its refresh after a push | 1 GraphQL point, 1 REST request per 100 files, and 1 more to confirm the head when the file list doesn't name it |
| Approve | 1 GraphQL point to check nothing was pushed since, then 1 REST request |
| Request changes, Comment, Update branch, Ask Dependabot to rebase | 1 REST request each |
| Merge, or merge past the rules | 1 GraphQL point per merge-state read (one, or up to three a second apart while GitHub works it out), then 1 REST request, plus 1 REST request when your text is posted as a comment first |
| Turn on auto-merge | 1 GraphQL point, plus 1 GraphQL point and 1 REST request when your text is posted as a comment first |
| Close pull request | 1 GraphQL point to check nothing was pushed since, then 1 REST request, plus 1 more for your comment |
| Assignees | 1 REST request for everyone you unassign, then 1 for everyone you assign; no read after, since GitHub's answer says who it is assigned to |
| A merged pull request leaving the inbox | None |

GitHub's file list names the commit it listed each file at, so a read whose files all name the
head the sheet asked for needs no separate request to confirm it, and the same list serves as
the pull request's sensitive-file check when one is due.

The [issue sheet](../guide/reading-an-issue.md) spends nothing on the scheduler's budget either:
it reads only when you open an issue. Its one read brings the description, the newest hundred
entries of the conversation, the details beside them, and the first 25 sub-issues, each with its
first three assignees, its own sub-issues' progress, and when it closed, and costs 1 GraphQL point
with the projects or without them (measured on a public issue of over a hundred entries).

| What you do | Requests |
|---|---|
| Open the sheet | None: it shows what it read last time, or the card |
| Its refresh | 1 GraphQL point; none within 20 seconds of the last, unless the card shows newer activity or the header's refresh button asked |
| Show earlier entries | 1 GraphQL point per 100 entries, only when you click it |
| Comment | 1 REST request |
| Close as completed, or as not planned | 1 GraphQL point to check for new comments, then 1 REST request, plus 1 more for your comment |
| Unassign me | 1 REST request |
| Labels | 1 GraphQL point to list the repository's labels, kept 10 minutes; 1 REST request for all you add, 1 for each you remove; then the sheet's read, once GitHub made any of it |
| Assignees | 1 REST request for everyone you unassign, then 1 for everyone you assign; then the sheet's read, once GitHub made any of it |
| A closed issue leaving the inbox | None |

Both sheets' assignee pickers suggest from what Nilbox learned, with no request: who opened the
item and took part in it, who was assigned in the repository before (every read of either sheet
notes who is assigned, for nothing), who works on it, and who works on the owner's other
repositories. What a picker reads it shares with the other sheet and keeps for long, since
people change rarely:

| What you do | Requests |
|---|---|
| Open the picker | None, or 1 GraphQL point for the repository's first 100 people who can be assigned (measured with GitHub's dry run), at most weekly per repository, whichever sheet asks |
| Type in it | None while Nilbox holds everyone who can be assigned (a repository of up to 100), or when a search that named everyone it matched covers the words (for a week, every longer search that starts with them) or the same words were searched in the last 10 minutes; otherwise 1 GraphQL point, 300 ms after you stop typing |
| Forget what was learned (Settings) | None |

[Following a release](../guide/release.md) to published costs at most 20 GraphQL points and 20
REST requests per release: a check a minute after the release ends, then one every three
minutes, each one GraphQL query of 1 point (measured) for the tag's release and, until it is
published, one REST request for the tag's own workflow runs. It stops once the release is
published, the tag's runs have all ended with one failed, they end with no release, no
workflow ran for the tag by the third check, or 45 minutes pass, which the schedule reaches
after 16 checks. A follow
resumed after a restart keeps the count and the 45 minutes it started with. Every request goes
through the shared client, so the API budget gauge counts it.

<br>

## Routine searches

**What is measured.** A refresh with five [routine searches](../guide/autopilot/routine-searches.md)
after the inbox's own: the time to the inbox's store (the inbox query and the listed items'
details, side by side, as without searches), then the watch pass after the store, which sends
the searches' requests, reads the details of the watched items that are new or changed, and
writes what the searches watch. Two sets of five were measured: five searches over
the signed-in account alone (Dependabot's pull requests, those ready for review, the issues,
those whose checks fail, and those whose checks run), which watch 3 items beyond the inbox's
20; and five over the account and its busiest org (Dependabot's pull requests in each, the
issues of both, the account's pull requests, and the org's pull requests ready for review),
which match 1,233 items and watch 297, each search its 100 most recently updated at most.

**How.** `magex measure:refresh searches=5` is the way: it adds a routine for each of the
account's five searches to the scratch database, then times each refresh to the inbox's store
and waits for its watch pass. On the M1 Max (2026-11-16) the app binary could not reach
`api.github.com` (each run timed out connecting, as a per-app firewall holding a new binary
does), so the numbers below were taken by hand, sending the app's own query texts
(`inboxQuery`, `detailsQuery`, `watchesQuery` over `packWatches`, and `detailsRepoQuery`)
through `gh api graphql` as the app sends them: the inbox query and the listed items' details
side by side, then, once they answered, the searches' requests four at a time, then the
details of up to five changed watched items (all of them on the first pass), alternating
rounds without and with the searches. Each `gh` call adds its own startup, about 0.3–0.4 s, to
every time below, alike with and without the searches. The app's own work in a steady pass
comes from `BenchmarkWatchPass` in `internal/inbox`.

**The inbox's store.** With the searches sent after it, five rounds over the account: without
them a median of 2.90 s (2.77 to 3.30 s), with the account's five 2.98 s (2.53 to 3.34 s), 3
points each. Six rounds over the busy org: without, 2.82 s (2.52 to 2.96 s); with, 2.65 s (2.55
to 3.16 s). Neither set moves the store beyond GitHub's run-to-run spread. Before, when the
searches went out beside the inbox query, the account's five changed nothing (2.93 s without,
2.81 s with), but the org's added about 0.3 s to the median across eleven rounds (2.79 s
without, 3.11 s with, the searches running 3.8 to 5.3 s beside it): GitHub serving the heavier
searches beside the inbox query, which is why they now wait for the store. The app's own work
in a whole refresh is 23.3 ms (`BenchmarkRefreshCycle`, 20.4 ms before the searches, the
arrival stamps, and the prune).

**The searches.** A new search is packed as a full page, so the first refresh after the org's
five were added sent them in 5 requests (5 points, 4.7–4.9 s); from the second, packed by what
each matched, they took 3 requests (3 points). The account's five, which return a handful of
items, took one request (1 point, 2.4–2.5 s) once their counts were known.

**The watch pass.** Its first pass over the org's 297 new items read every one's details with
its repository: in batches of 25, four side by side, five of the twelve requests ran past
GitHub's 10-second limit and failed, which is why the pass reads watched items 15 to a request
(`watchDetailsBatch`): 20 requests, 20 points, 22 s, none failed, once; with its 5 search
requests, the whole first pass took 33.5 s after the store. A steady pass with nothing changed
reads no details and takes the app 26 ms for 300 watched items (`BenchmarkWatchPass`); with up
to five changed items it read them in one more request, the org's pass taking 4.5 to 7.1 s
after the store (median 5.4 s, 4 points) and the account's 3.3 to 4.0 s (2 points), which
nothing waits on: the inbox is already shown. Details that are only old fill the room the
changed ones leave, or one request when none changed, so they never add more; at 15 a pass,
300 watched items each come round about every 100 minutes at the five-minute refresh.

**The budget.** At a refresh every five minutes, with 12 refreshes an hour and 5,000 points:

| Searches | Points a refresh | An hour | Share of the hourly budget |
|---|---|---|---|
| None (20 listed items) | 3 | 36 | 0.72% |
| The account's five (3 watched items) | 4, or 5 with a details read | 48–60 | 0.96–1.20% |
| The org's five (297 watched items) | 7: 3 for the searches, 1 for the details | 84 | 1.68% |
| The first refresh after adding the org's five | 3 + 5 + 20, once | | |

Both stay under the 2% target for all of the app's GraphQL spend.
