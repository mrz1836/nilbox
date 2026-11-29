# Recorded GitHub responses

The tests in this package decode real GitHub API responses. Each file here was recorded from
GitHub once, then scrubbed so that every owner, repository, login, name, node ID, and URL in it
is a placeholder, unless the table below says it was written by hand. No test calls GitHub: each
one serves a file from a local `httptest` server.

<br>

## The fixtures

| File | Request that produced it | Read by |
|---|---|---|
| `inbox_response.json` | The inbox query, `inboxQuery` in `inbox_query.go`: the viewer, the review-requested, authored, and assigned searches, and the query's rate-limit cost; the bot author's picture URL (`avatarUrl`, which `ItemFields` asks of a `Bot` author alone, on the avatar host's `/in/<app>` path) was added by hand | `fetchFixtureInbox` and the `TestFetchInbox*` tests in `client_test.go` that serve it, and `BenchmarkDecodeInbox` in `bench_test.go` |
| `details_response.json` | The details query, `detailsQuery` in `details.go`, for three pull requests (passing checks, failing checks, no checks), an issue, and an ID GitHub could not resolve | `TestFetchDetailsReadsEachItem` in `details_test.go` |
| `item_response.json` | The item query, `itemQuery` in `item.go`, for one merged pull request opened from a fork; its verdicts (`opinions`, the viewer's own approval of its head, measured live in November 2026 at the same one point) were added by hand | `TestFetchItemReadsTheItemAndItsDetails` in `item_test.go` |
| `pull_review_response.json` | The pull review query, `pullReviewQuery` in `pullreview.go`, for one open Dependabot pull request; a pending and a failing check, a commit status, reviews, a pending review, auto-merge, `viewerCanClose`, and an issue it closes (`closes`, with a null node; the field was measured live at the same one point) were added by hand. Its conversation (`timeline`, with `lastEditedAt` and `reactionGroups`) was recorded in November 2026 from a public pull request with reviews, line comments, force pushes, and review requests, at the same one point, to pin its shape (a `totalCount` that counts every type where `filteredCount` counts those asked for, a review timed by `submittedAt`, a line comment's null `line` once outdated, a whole file's `diffHunk`, a null `requestedReviewer`), then scrubbed and written by hand around this pull request: three review requests (a user, a team, and one the token can't see), the viewer's comment, the viewer's review of an earlier commit with two line comments (one outdated) and a null one of four, a pending review and an empty one (both dropped), a force push by a bot, a draft and back, a request for changes, a bare approval, a bot's review, and a null node | `TestFetchPullReviewReadsTheSheet`, `TestFetchPullReviewReadsTheConversation`, and `TestFetchPullReviewAsksForASmallerPageWhenTheAnswerIsTooLarge` in `pullreview_test.go` |
| `rate_limit_response.json` | The REST endpoint `GET /rate_limit` | `TestFetchRateLimits` in `ratelimit_test.go` |
| `issue_view_response.json` | The issue view query, `issueViewQuery` in `issueview.go`, recorded from a public issue to pin the answer's shape (field names, nulls, enum casing, an upper-case `minimizedReason`, label colors without `#`, and the timeline's `totalCount` and cursor, which page oldest first), then scrubbed and rewritten by hand into one open, reopened issue: a type, a milestone, a parent, two sub-issues (one closed as not planned, with no assignees and no sub-issues of its own, and one open, with assignees, a null among them, and sub-issues of its own), two assignees, twelve participants, a draft and a merged fix, reactions, and a timeline of every type the sheet reads, with a minimized comment by a deleted account, a bot's comment, the viewer's own, a mention that closes it, one from another repository, a connection and a disconnection with this issue on either side, a close by a commit, a duplicate mark, a label with no color, and a null node | `TestFetchIssueView*` in `issueview_test.go` |
| `issue_timeline_response.json` | The earlier-page query, `timelineQuery` in `issueview.go`, for an issue (its page under the `issueTimeline` alias), with the same history: recorded for its shape, then written by hand as the first page of the issue above, with a close by a pull request, a reopen by a deleted account, a close as a duplicate, an item of a type the sheet doesn't read, and a null node | `TestFetchTimeline*` in `issueview_test.go` |
| `pull_timeline_response.json` | The same earlier-page query for a pull request (its page under the `pullTimeline` alias, with `headRefOid` and `filteredCount`), recorded in November 2026 at one point for its shape, then written by hand as the first page of the pull request above: a connection with the pull request on one side, a dismissed review of another commit, and a merge into main (the history is not a real one's order) | `TestFetchTimelineOfAPullRequest` in `pullreview_test.go` |
| `latest_releases_response.json` | The latest-release query, `latestReleasesQuery` in `releases.go`, for the two public tool repositories the integrations install from (`t0`, `t1`), which keep their real names since the integrations' definitions name them; a repository with no release (`t2`) and one GitHub could not find (`t3`) were added by hand | `TestFetchLatestReleases*` in `releases_test.go` |
| `notifications_response.json` | **Not recorded: written by hand** from the shapes measured on `GET /notifications?all=true&is_done=false&per_page=50&page=1`: string thread IDs of 11 digits (one past int32), a pull request whose latest comment is a comment, an issue whose latest comment is the issue itself, a release, a check suite and a discussion with a null `subject.url`, a pull request on another API host, and one whose URL has a path past the pull request. Every API URL is on `https://api.github.com`, which the tests swap for the local server's | `TestListThreads200` and `TestListThreadsSubjects` in `notifications_test.go` |
| `watches_response.json` | The routines' searches, `watchesQuery` in `watches.go`, for the five searches `fixtureSearches` names, packed into one request: Dependabot's pull requests in an account and in an org, an account's and an org's issues, a user GitHub doesn't know (answered with nothing and no error), and a search with a cursor GitHub refused, whose error names its alias alone | `TestFetchWatchesReadsEachSearch` in `watches_test.go` |
| `watches_lean_response.json` | The same query over two searches, for the lean `WatchFields` alone: a pull request's checks state, its repository's node ID, and its update time | `TestFetchWatchesReadsTheLeanFields` in `watches_test.go` |
| `watches_excessive_pagination_response.json` | The same query with `first: 101`, which GitHub refuses with `EXCESSIVE_PAGINATION` errors and no data | `TestFetchWatchesFailsTheSearchesOfARequestThatFails` in `watches_test.go` |
| `watches_502.html` | GitHub's 502 page, its HTML as sent, for a request of five searches that ran past its 10-second limit | `TestFetchWatchesFailsTheSearchesOfARequestThatFails` in `watches_test.go` |
| `checks_response.json` | The check names, `checksQuery` in `checks.go`, for two pull requests: one whose checks failed, a required one among them, and one whose 37 checks passed | `TestFetchChecksReadsEachPullRequest` in `checks_test.go` |
| `details_merge_state_response.json` | The details query with the base branch and `mergeStateStatus`, for one pull request | `TestDetailsReadTheMergeState` in `checks_test.go` |
| `tag_runs_response.json` | **Not recorded: written by hand** from GitHub's REST schema for `GET /repos/{owner}/{name}/actions/runs`, which `fetchTagRuns` in `releaseprogress.go` asks for a tag's push runs. Its shape follows P0's finding on a real release that a tag push's runs carry the tag as their `head_branch`: two runs for the tag (one failed, one in progress), the branch's own push run of the same commit, a run for another tag, and a schedule run, the last three of which never count | `TestFetchReleaseProgressReadsTheTagsOwnRuns` in `releaseprogress_test.go` |

The files also hold cases the tests rely on that a fresh recording may not reproduce, such as a
null node, a bot author, a pull request from a fork, and labels with an empty name or a color
that is not hex. A refreshed file must keep every case a test asserts on.

<br>

## The query golden files

The `*-query.golden` files are not responses: each holds the whole text of one batched query
(states, merged branches, latest releases, release status, release compare, security alerts) as
the package writes it for a plain repository and a hostile one. `TestBatchedQueriesText` in
`batch_test.go` compares the queries with them. After a deliberate change to a query, rewrite them
with `go test ./internal/github -run TestBatchedQueriesText -update`, and review the diff.

The security reads' answers are not here: they live in `../githubtest/security.go`, written by
hand, so other packages' tests can serve them too.

<br>

## Refreshing a fixture

1. Copy the query into a scratch file outside the repository, with the fragments its Go
   constant appends: `inboxQuery` ends with `itemFieldsFragment` and `repoFieldsFragment`,
   `detailsQuery` with `detailFieldsFragment`, `itemQuery` with all three, `pullReviewQuery`
   with those three, `reviewFieldsFragment`, `pullTimelineFieldsFragment`, `refFieldsFragment`,
   and `assigneeFieldsFragment`, and `issueViewQuery` with the first three and
   `issueViewFragments`, which brings the timeline's, a reference's, and an assignee's.
   `timelineQuery` carries its fragments itself.
2. Run it with `gh`, which sends the token itself, and format the result the way the files
   are formatted:

   ```bash
   # The inbox query takes no variables.
   gh api graphql -F query=@/tmp/inbox.graphql | jq --indent 4 . > /tmp/inbox_response.json

   # The details query takes a list of node IDs, and the item query takes one.
   gh api graphql -F query=@/tmp/details.graphql -f 'ids[]=<node-id>' -f 'ids[]=<node-id>' | jq --indent 4 .
   gh api graphql -F query=@/tmp/item.graphql -f id=<node-id> | jq --indent 4 .

   # The pull review and the issue view take the timeline's page size too, and an earlier
   # page, of either kind, its cursor.
   gh api graphql -F query=@/tmp/pull_review.graphql -f id=<node-id> -F last=100 | jq --indent 4 .
   gh api graphql -F query=@/tmp/issue_view.graphql -f id=<node-id> -F last=100 | jq --indent 4 .
   gh api graphql -F query=@/tmp/timeline.graphql -f id=<node-id> -f before=<cursor> -F last=100 | jq --indent 4 .

   # The rate limits come from the REST API.
   gh api rate_limit | jq --indent 4 .
   ```

3. Scrub the output before it goes anywhere near the repository:
   - Replace every owner and repository with `acme-org`, `example-repo`, and `other-repo`.
     Replace the signed-in account with `octo-user`, and other people with other `octo-`
     logins, such as `octo-reviewer`. Replace display names to match.
   - Replace node IDs with readable fakes of the same shape (`PR_fakeNodeId7`,
     `I_fakeNodeId21`, `R_fakeRepoExample`), using the same fake wherever one object appears,
     and commit SHAs with one repeated digit (`1111…`).
   - Point every URL at the placeholders, such as
     `https://github.com/acme-org/example-repo/pull/7`, avatar URLs at
     `https://avatars.githubusercontent.com/u/101?v=4&s=128`, and any email address at
     `example.com`.
   - Rewrite titles, descriptions, branch names, and label names that say anything about the
     real project.
   - Keep the shape: field names, nulls, enum values, and the timestamp format.
4. Diff the new file against the old one, and carry over the cases the tests rely on. A file
   written by hand, as `tag_runs_response.json` is, is replaced by a recording only once one
   shows every case it holds; until then, keep it in step with the request by hand.
5. Run `go test ./internal/github/ ./internal/repoguard/`. The first package's tests prove the
   new file still decodes as they expect. The guard tests fail on an absolute home directory
   path, on the product name written outside `internal/brand`, and on any name a contributor
   lists in `.git/info/private-terms` (see the root README, "Keep private names out of the
   repository"). They only catch what they know about, so read the whole diff as well.

Never paste a token, an `Authorization` header, or the output of `gh auth token` into a file
or a test. Never record a private repository: record against public repositories, or against a
test organization of your own, so the response holds nothing private to begin with.
