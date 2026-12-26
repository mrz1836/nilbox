# internal/catchup

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/catchup`](../../internal/catchup) · Guide: [Deps](../guide/deps.md#staying-current) · See also: [`internal/manifests`](manifests.md), [`internal/scripts`](scripts.md), [`internal/worktrees`](worktrees/README.md)

`internal/catchup` brings the user's clones up to date with GitHub, so what the app reads of them,
the Deps page most of all, isn't what they happened to fetch last. Deps reads each clone at its
own copy of origin's branch (`refs/remotes/origin/<branch>`), which only a fetch moves: a merge on
GitHub alone changes nothing on this Mac. The `Service` does two things: it follows each merge the
app sees, as a deferred desktop worker (`Core.CatchUp`, after `Runs`, which its pulls run through),
and it brings every clone up to date when Deps is read again (`CatchUp`). It stores nothing, and it
runs no git that changes a clone itself: it fetches through its `Fetcher` and pulls through its
`Puller`, which core adapts (`internal/core/adapters_catchup.go`).

## After a merge

- **Hearing of it.** `Merged` queues a pull request the inbox saw merge: core's `catchUpOutcomes`,
  the last sink of `outcomesFanOut`, hands over every outcome that merged, the inbox's and the
  review sheet's own merge and one a read found (`OutcomeSeenClosed`), each with the branch it went
  into (`GitHubFact.Base`). It never waits. A pull request counts once within `Recent` (an hour), so
  the read that finds merged what the user just merged does nothing twice, and merges into one
  branch within `Settle` (2 s) of each other share one round.
- **Which clones.** Every clone in the repository locations whose origin is the repository
  (`Clones` and `Origins`, the push watch's), a muted one's too. With no branch known, the clone's
  default branch, by the rule Deps reads it by (`gitread.DefaultBranch`).
- **Pull, or fetch.** While **Settings → Worktrees → Pull after merging** is on
  (`clones.pullAfterMerge`, on by default; one that can't be read counts as off), the `Puller` pulls
  the clone, which fetches origin's branch too, so a clone costs one round trip to GitHub. A clone
  it doesn't pull is fetched instead: one on another branch (`ErrElsewhere`), which has nothing to
  pull, and one something holds back, whose reason goes on its row. No point of the API budget is
  spent either way.
- **What holds a pull back** is Repo scripts' to say ([internal/scripts](scripts.md#a-pull-after-a-merge)).
- **Trying again.** A clone that couldn't be fetched, as with the network down or a run using it,
  is tried again after 30 seconds, 2 minutes, and 10 minutes (`retryAfter`), alone. One held back
  isn't: its row offers the pull. What a quit leaves undone isn't kept; the next merge, or Read
  again, makes up for it.
- **Telling.** Its `Listener`, core's `clonesMoved`, hears what came of each clone each time:
  `manifests.Tell` has the Deps page read the clones again on its next `List` and gives the row why
  it couldn't be fetched or wasn't pulled, `scripts.ForgetOrigin` drops origin's branches as Repo
  scripts kept them, and `event.ClonesUpdated` (`clones:updated`) has the window read both again.
  Every pull's end, a click's too, tells the same (`scripts.Config.Pulled`).

## Read again

`CatchUp(ctx, clones, fetching)` asks GitHub where each clone's default branch is, and its
repository's base branch when its launch defaults set one, in one query for them all
(`(*github.Client).FetchBranchHeads`: 100 repositories a query, a point each, counted as
`github.PurposeClones`). It compares each answer with the clone's own copy
(`gitread.TrackingCommit`, one rev-parse), and fetches only those that differ, six at a time,
telling `fetching` as each ends. It never pulls: it is a read's look, not a merge. It returns why a
clone couldn't be brought up to date, by folder (GitHub couldn't find the repository, git's own
words, or the time running out), and fails, fetching nothing, when GitHub can't be asked, as when
signed out. The Deps page holds it to two minutes and then reads the clones whatever came of it
([internal/manifests](manifests.md#bringing-the-clones-up-to-date)).

## The fetch

`worktrees.Fetcher` is the one fetch the app has, worktree creation's, for one branch of origin's:
`create.go`'s argv (`--no-tags --refmap= --upload-pack=git-upload-pack`, and a refspec that names
that one ref), under gitread's `RemoteSetupFor`, within a minute. It moves
`refs/remotes/origin/<branch>` and nothing else: no local branch, no tag, and no file. It holds the
clone's lock as `clonelock.KindFetch`, which a worktree change and a run wait for
([internal/clonelock](clonelock.md)), so work the user never started doesn't fail their click.
