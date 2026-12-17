# The request log

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/budget` and `internal/github`](README.md) · Code: [`requestlog.go`](../../../internal/github/requestlog.go), [`internal/desktop`](../../../internal/desktop) · Guide: [Logs](../../guide/data-location.md#logs)

A failure the window shows in a few words, such as "the GitHub API returned HTTP 500", needs more
in the log to be looked into: which request it was, what GitHub answered, and GitHub's ID for the
request, by which its support finds a failure of its own. Two records give it.

**Each request.** The client's `Logger` (core hands it the app's; nil logs nowhere) hears every
request `do` sends and GitHub's answer, or that none came: the method, the path, the GraphQL
request's name (`withQuery`, which `sendGraphQL` sets, with whether it is a mutation), the
purpose (`WithPurpose`), whether it writes, how long it took, the status, and GitHub's ID for the
request (`X-GitHub-Request-Id`). A failure adds GitHub's message (`apiMessage`), or the start of
an answer that carries none (`answerStart`: an HTML error page, say, on one line, cut at 300
runes), and the wait it asked for.

The level says who needs to hear it (`failureLevel`): Warn for a write's failure (a REST call
other than a GET, or a mutation), a 5xx, a rate limit, and a request that got no answer; Debug
for an answer that went well, and for a read GitHub refused, which its caller logs if it stops
anything, and many of which, such as a 404, are expected; Debug, too, for a request whose caller
gave up or that an offline client refused. A GraphQL answer's errors are logged with the
request's name and ID (`logGraphQLErrors`), at Warn when they fail a mutation, and an answer
that can't be decoded (`logUndecoded`) at Warn for a mutation, which GitHub may have made all the
same. The token travels only in a header, and no header but the request ID is logged; nor is what
a request sent.

**Each failed call from the window.** `cmd/nilbox` binds every service with
`desktop.ErrorMarshaler`'s marshaler, which logs a bound method's error before it encodes it
(`"a call from the window failed"`): its full text beside the words the window shows, with the
service's type, as in `review.Service` (see [`internal/event` and
`internal/desktop`](../event-and-desktop.md)). The two records together say what the user clicked
failed, and why: the review sheet's "Review acme-org/example-repo#42: the GitHub API returned
HTTP 500." is logged beside the request it came from, its path, how long GitHub took, and the ID
to give GitHub's support.
