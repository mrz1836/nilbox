# The security reads

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/budget` and `internal/github`](README.md) · Code: [`internal/github`](../../../internal/github) · Design: [`internal/secalerts`](../secalerts/README.md)

The Security tab reads three kinds of alert on the repositories it follows, each with a read of its
own and a purpose of its own, which the read sets itself whatever its caller's context names, so the
budget always counts it apart. None writes to an alert. Measured in November 2026 on a token with
`repo` and without `security_events`: Dependabot's GraphQL read answers on private repositories, and
the code scanning and secret scanning reads on public ones; on the private ones measured, those two
features were off, so whether they need `security_events` there is not known. A read GitHub refuses
for want of a scope says so apart from any other refusal (below), so the tab can turn that kind off
and show `gh auth refresh -s <scope>`.

- **Dependabot** (`SecurityAlerts(ctx, tok, repos, fixBranches, pulls)`, `security.go`,
  `PurposeSecurityDependabot`): GraphQL queries of at most 50 repositories and at most a hundred
  connections each (a repository's alerts are one, and each fix branch one more), so a query costs a
  point; a repository whose fix branches alone pass that is a query by itself. Each repository is
  under its own alias (`r0: repository(owner:, name:)`, written by `repoField`), and whether its
  alerts are on (`hasVulnerabilityAlertsEnabled`, a field that can't be null, which GitHub may
  refuse an account without admin rights, nulling the repository with it) under a second alias of
  the same repository (`e0: repository(...) { hasVulnerabilityAlertsEnabled }`, no connection), so a
  refusal there leaves the alerts readable and the setting `AlertsSettingUnknown`. At most four
  queries are in flight, and one GitHub gives up on as too slow (`tooSlow`: a 502 or 504, a 200 whose
  answer is empty or ends before its JSON does, or the client's own timeout) is halved
  (`sendHalving`), as the release queries are. Of each repository it reads `isArchived`, the viewer's access
  (`viewerPermission`, which can be null, so a refusal of it nulls nothing else, and which adds no
  connection: `RepoAlerts.ViewerPermission`, GitHub's word, whenever the repository resolved, its
  alerts refused or not, an error on it alone leaving it unknown and the read whole), the default
  branch's newest commit,
  and `vulnerabilityAlerts(states: OPEN, first: 100)` (`securityAlertsMax`, GraphQL's most; GitHub
  prices a connection, not its `first`, so a hundred cost what thirty did), its `totalCount` and
  `pageInfo { hasNextPage endCursor }`, with each alert (the `SecurityAlertFields` fragment on
  `RepositoryVulnerabilityAlert`, which the page query below shares) its advisory (GHSA ID, summary,
  severity, permalink, CVE identifiers), package and ecosystem, vulnerable range, first patched
  version, manifest path, `vulnerableRequirements`, `dependencyScope`, and `dependabotUpdate`
  (Dependabot's pull request, with its checks' overall state, `statusCheckRollup { state }`, or
  its error's type and title), with each alert's page built from its number
  (`DependabotAlertURL`); for each fix branch `fixBranches` names under the repository's `Key`, the
  newest pull request from it (`pullRequests(headRefName:, first: 1, orderBy: CREATED_AT DESC)`),
  with its checks' state and `reviewDecision`, one from a fork never taken for the fix's; and each
  pull request `pulls` names by number under the repository's `Key` (an alert's Dependabot pull
  request its update may stop naming once it merged), `p0: pullRequest(number:) { number state
  mergedAt headRefName statusCheckRollup { state } }` under the repository's alias (written by
  `securityPullField`), into `RepoAlerts.Pulls`. `statusCheckRollup` and `pullRequest(number:)` are
  objects, no connection, so they cost nothing: validated read-only against GitHub's live schema in
  November 2026, the query with a fix branch and two pull requests by number cost 1 point, and a
  number GitHub can't find comes back null with a `NOT_FOUND` whose path is `["r0", "p1"]`, which
  leaves that pull request out and the read whole (`aboutNumberedPull`), never `Partial`. Measured
  in November 2026, all 99 repositories of a fleet in one aliased query cost 1 point, so a sweep of
  99 without fix branches costs two queries of a point each.
  - **How each read went.** Every repository asked about has an answer (`RepoAlerts.Read`):
    `AlertsListed` with its open alerts, none when none are open or its alerts are off (`Enabled`);
    `AlertsRepoNotFound` for one whose alias came back null with a `NOT_FOUND`, or with no error,
    and for a name that can't be a repository's, which is never sent; `AlertsNeedScope` for one
    GitHub refused for want of a scope (`INSUFFICIENT_SCOPES`); and `AlertsRefused` for one GitHub
    resolved but whose alerts it refused (any other error on a field under it) or that it won't show
    (a `FORBIDDEN` on it, as SAML single sign-on), each with GitHub's words in `Problem`. None of
    the last three ever reads as none open. A listed repository GitHub answered in part is
    `Partial`, with GitHub's words when it gave any: an error under its alias (on an alert, a field
    of one, or a fix branch), an alert left null or without its advisory's GHSA ID, which is never
    kept, or fewer alerts than its own count. The caller shows what came back but never takes an
    alert missing from it for one closed.
  - **A query that fails.** Any GraphQL error about no single repository, an answer GitHub gave up
    on even halved, its rate limit, or the network fails that query (`aboutOneRepository`), not
    the call: each of its repositories answers `AlertsFailed`, or `AlertsNeedScope` when its
    errors say a scope is missing (`ErrScopeRefused`), with the error's words in `Problem`
    (`uierr.Message`, the token redacted), and every other query's answers stand
    (`readSecurityBatches`), so one bad query of a fleet of more than 50 repositories never keeps
    the rest from being read. The call fails as a whole only when `ctx` ended, or when every query
    failed, as for GitHub down or a token it refused: then with the first query's error, one whose
    errors say a scope is missing matching `ErrScopeRefused` as well as `ErrGraphQL`, so a fleet of
    one query refused for want of a scope still reads as one refusal.
  - **Pages after the first** (`securitypages.go`). A repository whose first page GitHub cut
    (`hasNextPage`) with a cursor has the rest read in page queries, a round at a time, every
    repository still cut asked for its next page in each round, at most 50 to a query, a
    connection each, so a query costs about a point, at most four in flight, each halved when GitHub
    gives up on it (`sendHalving`), every request for `PurposeSecurityDependabot`:

    ```graphql
    query SecurityAlertPages {
      r0: repository(owner: "acme-org", name: "example-repo") { vulnerabilityAlerts(states: OPEN, first: 100, after: "Y3Vyc29y...") {
        totalCount
        pageInfo { hasNextPage endCursor }
        nodes { ...SecurityAlertFields }
      } }
      rateLimit { cost }
    }
    ```

    The cursor is written by `graphQLString`, so it can't break out of its argument. The rounds
    end once no repository has a next page, or each has had `securityPagesMax` (10) pages read, its
    first included, so a thousand alerts; one still cut then stays `Truncated`, as does one whose
    next page came with no cursor. Each page's alerts follow the last's, each once by number
    (`withPage`), and the answer turns `Partial`, so no caller closes an alert missing from it,
    when a page's query failed (its repositories are `Partial`, never the call failed, and their
    pages are read no more), its repository came back null or erred, it left an alert null or
    without an advisory, its `totalCount` differs from the first page's (a cursor can shift past
    an alert still open as others close or open between pages), or the last page left the list
    short of that count. `Open` holds the first page's count. A repository with at most a hundred
    open needs no page query. Severities keep GraphQL's names (`CRITICAL`, `HIGH`, `MODERATE`,
    `LOW`).
- **An advisory's ranges** (`AdvisoryRanges(ctx, tok, ghsas)`, `advisories.go`,
  `PurposeSecurityDependabot`): every range of versions each Go advisory named covers in Go's
  ecosystem, for the blast radius, which matches the user's clones against more ranges than the
  alerts name. Each advisory is under an alias of its own, its GHSA ID written by
  `graphQLString`, at most 50 a query (`advisoryBatch`), each one connection, so a query costs a
  point and many advisories one request:

  ```graphql
  query SecurityAdvisories {
    a0: securityAdvisory(ghsaId: "GHSA-xxxx-xxxx-xxxx") {
      vulnerabilities(ecosystem: GO, first: 25) {
        nodes { package { name } vulnerableVersionRange firstPatchedVersion { identifier } }
        pageInfo { hasNextPage }
      }
    }
    rateLimit { cost }
  }
  ```

  Each answer (`AdvisoryRanges`) holds the ranges, a package and a range each, with its first
  patched version, in GitHub's order, at most 25 (`Truncated` past them); an advisory GitHub
  doesn't know, or answers with an error about its alias alone, is there with `Found` false, and
  any other error fails the call.
- **Code scanning** (`CodeScanningAlerts(ctx, tok, repo, etag)`, `scanning.go`,
  `PurposeSecurityCodeScanning`) and **secret scanning** (`SecretScanningAlerts`,
  `PurposeSecuritySecrets`): one REST `GET repos/{owner}/{name}/code-scanning/alerts` or
  `.../secret-scanning/alerts` a page, `state=open&per_page=100`, the first sent with the ETag the
  last answer carried (`withETag`), so while nothing changed GitHub answers a free 304, which
  returns `ErrNotModified` and leaves the caller's last answer standing; a 200 costs one REST point.
  Each follows GitHub's `Link` naming a next page (`rel="next"`, `alertsPageAfter`) for up to
  `scanningPagesMax` (10) pages, through `do`, for the same purpose, a point a page, the alerts of
  each after the last's: only a link on the API itself (`sameAPI`: its scheme and host, no user),
  at the list's own path or GitHub's name for the same list by the repository's ID
  (`/repositories/<id>/<kind>/alerts`, `isListByID`), and whose query keeps every parameter of the
  list's own with the same values (`keepsQuery`: the open state, the page's size, `hide_secret`,
  and the secret types), each page then read at the list's own path with the link's query. One
  still naming a next page past ten, or naming one the read won't follow, sets
  `AlertList.Truncated`, and the alerts past it stay on GitHub. A page that fails fails the read.
  The answer carries its first page's ETag (`AlertList.ETag`) only when the list fit on that page,
  `""` otherwise: a first page unchanged says nothing of the others, so a list of more than a page
  is read whole every time, which costs a point a page, on a repository with more than a hundred
  open alerts of a kind alone. A 403 or 404 in words that say the feature is off ("not enabled",
  "is disabled", "must be enabled", "no analysis found";
  measured: "Code scanning is not enabled" on a private repository, "Secret scanning is disabled" on
  a repository with it off) is `ErrAlertsDisabled`. Any other 403 or 404 is `ErrAlertsRefused`:
  GitHub answers 404 to hide alerts from an account without the rights, as it hides a repository,
  and the sweep asks only about repositories it knows, so a 404 is never read as a repository gone.
  A refusal whose answer reports the token's scopes (`X-OAuth-Scopes`), none of them holding any of
  those GitHub takes the read with (`X-Accepted-OAuth-Scopes`), carries a `*ScopeError` naming them
  (`ScopeError.Accepted`, matching `ErrScopeRefused`); `do` keeps both headers on every
  `StatusError` (`Scopes`, `AcceptedScopes`, read by `StatusError.MissingScope`), and a token that
  reports no scopes, as a fine-grained one, is never told one is missing. Each error wraps GitHub's
  answer. A rate limit, a wait GitHub asks for, and a token it refused keep their own errors, so
  none is ever taken for a feature that is off or a refusal.
- **Never a secret.** The secret scanning read always sends `hide_secret=true` (measured: without
  it, the answer holds the plaintext secret), and `SecretScanningAlert` has no field for the secret,
  so one GitHub sends anyway is never decoded. It keeps the secret's type and name, where GitHub
  first found it (path, lines, commit) and whether elsewhere too, its validity (`active`,
  `inactive`, or `unknown`), whether it leaked in public or into other repositories, whether push
  protection was bypassed, and its resolution. `githubtest.SecretScanningAnswer` holds a secret
  (`githubtest.LeakedSecret`), and a test checks that no part of it survives the read.
- **Generic secrets.** GitHub's default secret scanning list leaves out its generic types
  (`GenericSecretTypes`: `password`, `generic_api_key`, `generic_high_entropy_secret`), which a read
  lists only when it names them: `SecretScanningAlerts(ctx, tok, repo, etag, types...)` sends them
  on the same read, `&secret_type=password,generic_api_key,generic_high_entropy_secret` after
  `state=open&per_page=100&hide_secret=true`, for the same purpose, with an ETag of its own, so a
  304 costs nothing. Should GitHub refuse the joined parameter, a 400 or a 422
  (`joinedTypesRefused`; a 403 or a 404 refuses or hides the alerts whatever the types, and stands),
  it reads each type on its own, in turn, as go-broadcast does, and merges them by alert number,
  newest first: a merge carries no ETag, so the next read of the types is never conditional, and
  fails as soon as one read does.
  The Security tab's sweep reads them once a day, and on Check now, where secret scanning is on
  ([internal/secalerts](../secalerts/sweep.md#generic-secrets)). `githubtest.GenericSecretScanningAnswer`
  holds the secret too, and a test checks that no part of it survives the read, merged or not.

The fixtures of all three are in `internal/github/githubtest` (`security.go`, where one repository
has more open alerts than a page holds and `SecurityAlertPagesAnswer` its next page), written by
hand with neutral names, since the fleet they were measured on had no alert open. What the Security tab does
with the reads is in [internal/secalerts](../secalerts/README.md). A related pull request a sweep finds
open that the inbox doesn't hold has the inbox refresh once, its own whole refresh counted for
the inbox's purpose, at most once a sweep, and only for one the sweep stored open newly, never one
stored before ([what follows
a sweep](../secalerts/follow-through.md#pull-requests-the-inbox-doesnt-hold)).
