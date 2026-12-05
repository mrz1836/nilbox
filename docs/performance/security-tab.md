# The Security tab

[Docs](../README.md) › [Reference](../README.md#reference) › [Performance](README.md) · See also: [Security alerts](../guide/security-alerts.md), [`internal/secalerts`](../architecture/secalerts/README.md), [The Security tab (frontend)](../architecture/frontend/security-tab.md)

How the Security tab's sweep was measured, and every recorded run.
The numbers and their targets are in [Results](README.md#results).

<br>

## The Security tab's sweep

**What is measured.** What the [Security tab](../guide/security-alerts.md) (Labs; off, it reads
nothing) spends of GitHub's budgets, and what it runs on the Mac. No `magex measure:*` target
takes these: each GraphQL cost is the `rateLimit { cost }` GitHub reported for the query, and
each REST cost what GitHub counts against the REST budget, measured in November 2026 on a fleet
of 99 repositories (about 43 public, with code scanning and secret scanning on; the rest
private, with Dependabot alone) with a token holding `repo` and no `security_events`. Every read
goes through the shared client, so the budget gauge counts the tab's as a share of their own.

| What it reads | Requests |
|---|---|
| Dependabot's open alerts, each with Dependabot's own pull request or why it couldn't open one, whether the alerts are on, your access, the repository's archived flag and default-branch commit, and each fix's pull request | 1 GraphQL query for every 50 repositories (at most 100 connections a query: a repository's alerts are one, each unresolved fix's branch one more), 1 point each: all 99 repositories in one aliased query cost 1 point, and the query as it is sent now, your access included, costs 1 too, so a sweep of 99 costs 2 |
| Code scanning and secret scanning | 1 REST request each per repository where the list is on, sent with the ETag of its last answer: GitHub answers a 304 while nothing changed, which costs nothing (measured), and a 200, 1 request |
| The generic secrets | The same conditional read, once a day and on **Check now**, where secret scanning is on and Generic secrets is; should GitHub refuse the joined `secret_type` list, one read per type follows, with no ETag, so up to 3 paid requests more a repository a day |
| A scanning list GitHub says is off | 1 REST request a week, or on **Check now** |
| A scanning list GitHub refused or hid | 1 REST request a day, or on **Check now**; any list refused for want of a scope, only on **Check now** |
| Every range of an open Go advisory (the blast radius) | 1 GraphQL query for up to 50 advisories, 1 point (measured), once for each advisory new to the app and for every open one on **Check now**; none while no Go advisory is open |
| The reads after a related merge | The repositories due, 2 minutes after the app learns of the merge, then every 5 minutes until an hour: 12 rounds, which merges minutes apart share, each 1 GraphQL point for their Dependabot alerts and the conditional reads of their code scanning lists, free while nothing changed; no secret list |
| The tab, its chips, the menu bar, triage, and **Fix…** | None: they read what the sweeps stored |

**The budget.** With nothing changed, a sweep of 99 repositories costs 2 GraphQL points and no
REST request, so at the default of one every 30 minutes, 4 points an hour, 0.08% of the
5,000-point hourly GraphQL budget; at the shortest interval, every 10 minutes, 12 points an
hour (0.24%); at every 2 hours, 1 point. An hour after a related merge adds 12 points at most,
however many merges it holds. The REST budget pays only for what changed, the daily and weekly
asks of the lists that are off or refused, and **Check now**, which reads every list: a 304
for each one on and unchanged, a paid request for each one off or refused. The first sweep has
no ETag to send, so it pays once for every list it reads, up to three a repository (code
scanning, secret scanning, and, where that is on, the generic secrets): about 300 REST requests
at most for 99, out of 5,000 an hour. At most four REST reads are in flight at once, and none is
sent while the REST budget is down to its last hundredth.

**On this Mac.** Each full or timed sweep lists the clones as Release and Deps do, one
read-only `git config` a clone (about 100 git processes a sweep for 100 clones); a read after a
merge lists none. While a Go advisory is open, the blast radius reads every clone's `go.mod`
requirements as the Deps page does, at origin's default branch: a read under five minutes old,
the Deps page's included, is used as it is, running no git; otherwise a clone whose commit
hasn't moved costs one `git rev-parse` or two, and one whose commit moved a tree, a blob, and a
log for each module, so about 200 to 300 git processes a sweep on about a hundred clones, every
30 minutes by default, and none while no Go advisory is open. The requirements are kept in
memory alone. The tab, the chips, and a fix's alert are worked out from what was read, so no
view runs git.

**The window.** The tab's code loads the first time it opens, as a script of its own (59.3 KB,
20.9 KB gzipped, as `vite build` wrote it on 2026-11-28), and the Fix dialog's on the first
**Fix…** (17.5 KB, 6.9 KB gzipped), so the inbox's first paint carries neither: 907,695 bytes of
script that day, under its 950 KB budget.
