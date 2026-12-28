# internal/advisories

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/advisories`](../../internal/advisories) · Guide: [Security advisory pull requests](../guide/security-advisories.md)

`internal/advisories` follows the security advisories whose fixes the user reviews: the advisory a pull
request on its temporary private fork is for ([the fork](budget-and-github/README.md#a-security-advisorys-temporary-private-fork)),
where it stands on the way to being published, and what can be done about it from the app. It is not the
Security tab's ([`internal/secalerts`](secalerts/README.md)), which follows alerts and writes nothing to
GitHub; a boundary test keeps the two, and both sheets, apart.

**Everything is keyed by the fork's name.** `targetOf` works out the public repository and the GHSA ID from
it (`repo.Name.Advisory`) and refuses any other repository (`ErrNotFork`). GitHub is asked of the public
repository, never of the fork, but for the fork's pull requests. The name alone proves nothing, so
`Advisory.Known` waits for GitHub to show the advisory and for the advisory to name the fork
(`private_fork`); until then there are no steps and no offers, `Problem` says why, and the panel only
links to GitHub. An advisory that is over may name no fork any more, once GitHub deleted it.

**The steps are pure.** `Decide` takes `Facts` to six steps in order (accept the report; review, fix, and
approve; merge on GitHub; release; set the versions; publish), each done or not, the first undone one
being `Next`, and to the offers. A step may be done before one ahead of it, as a fix merges before anyone
accepts the report. The review counts as done once every open pull request of the fork the inbox holds is
approved (`Reviews`, over `inbox.Store.ForkApproved`: GitHub's decision, or the user's own approval of the
head, all a repository with no review rules says), since GitHub merges them together; the merge step
cautions how many go, and says what GitHub's page doesn't: that a rule requiring checks has to be bypassed,
since none run on the fork, and that the merge makes the fix public. The merge itself has no API.

**Reads.** `Open` serves `advisory_views` with no request. `Refresh` reads GitHub unless the last read is
under 20 seconds old, and `ReadAgain` always, one read of an advisory at a time: the advisory, its
comments, and the fork's pull requests, each a conditional GET with the last answer's ETag, so an advisory
nothing happened to costs nothing, then, once the fix merged and until a later one is known, the
repository's latest release (one point). Every request counts as `github.PurposeAdvisories`. Nothing polls:
the panel reads as it opens, after an action, and as the user comes back from the advisory's page.

**Writes.** `Act` reads the advisory first, decides again, and sends one write: `AcceptAdvisory` (a report
becomes a draft) or `AddAdvisoryComment`. Accepting is pinned to the `UpdatedAt` the user saw
(`ErrChanged`). It runs as the account whose inbox is shown (`Account`, over `inbox.Actor.AsViewer`), which
checks the token's account but takes no item's lock, since an advisory is no item and outlives its pull
requests in the inbox.

**The versions** (`ActionVersions`, `versions.go`). `Advisory.Suggested` fills in, once a release came out
since the merge, a package with no fixed version: fixed in that release, and affected below it, its lower
bounds kept, since a report's range is written before the fix. GitHub replaces an advisory's packages
whole, so `setVersions` reads them again, checks that the advisory is still the one the user saw, and sends
every package back as GitHub holds it (its vulnerable functions too) with nothing but the versions changed.
`uncovered` finds the version right before a fix when the range stops short of it, as a report's range does
once only the fix is named: it is neither affected nor fixed, so nobody on it is warned. The versions then
count as not set, `Suggested` brings the range up to the fix, and nothing is published from the app.
`versionProblem` refuses a fixed version inside the range it is meant to fix, and takes what it can't read
as written, as an ecosystem's own versions may be.

**Publishing** (`ActionPublish`) can't be undone, warns everyone who depends on the packages, and has GitHub
delete the private fork. `publishBlock` offers it only on a draft whose fix is merged and released, whose
every package names a fixed version, and whose every fixed version the newest release has (`released`); one
that can't be compared is left to GitHub. `Act` refuses it without `ActRequest.Understood` before asking
GitHub anything, then decides again on a fresh read pinned to the text the user was shown.
`TestOnlyTheAdvisoriesPublishAnAdvisory` keeps the client's `PublishAdvisory` to that one caller, so no
routine, menu, or bulk action reaches it.

**What is left after the merge.** A merged pull request leaves the inbox while its advisory still needs a
release, its versions, and publishing. `RecordMerged`, fed by the inbox's outcomes through core's
`advisoryOutcomes`, keeps when, as does a read that finds none of the fork's pull requests open and one
merged; `Unfinished` lists those not published, closed, or withdrawn. It is a function, not a method, so
the window can't call it. `event.AdvisoriesUpdated` tells the window the list changed.

**What cleans up after it.** `StandingOf`, a function too, says where a fork's advisory stands and the heads
of its pull requests that merged, for [`internal/forkclones`](forkclones.md), which removes the fork's clone
once the advisory is over. The panel then offers it, while the user has one.

**The window.** `components/advisory/AdvisoryPanel` shows one, over `lib/useAdvisory` (`Open`, then
`Refresh`, and `ReadAgain` on the user's click and as the window regains focus after its page was opened).
The review sheet puts it at the top of its right column on a private fork's pull request, and
`AdvisoryStrip`, above the inbox, lists `Unfinished` and opens the panel in `AdvisoryDialog`. The versions
are edited in `VersionsForm`, and `PublishDialog` shows all that becomes public, whatever Confirm before
posting says, and holds its button for the tick. The strip
loads on its own, so neither it nor the panel is in the first paint.

`advisory_views` (`0135_advisory_views.sql`) keeps one row per fork, lower-cased. Rows unused for 90 days go
with the next save, but never one still unfinished.
