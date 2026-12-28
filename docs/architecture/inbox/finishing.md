# A merged fix whose advisory is left to finish

[Docs](../../README.md) › [Architecture](../../README.md#architecture) › [`internal/inbox`](README.md) · Code: [`internal/inbox/finishing.go`](../../../internal/inbox/finishing.go) · Guide: [Security advisory pull requests](../../guide/security-advisories.md#after-the-merge)

The pull request of a security advisory's private fork keeps its card once it merged, in Yours, until the
advisory is published or closed (`finishing.go`, `Item.Finish`: the step it waits on). It is the same stored
item, so its triage, pin, and unread mark are any item's, and `NeedsYou`, the menu bar, and an inbox at nil
count it. Only the snapshot lists it (`withFinishing`): it stays out of the lists' flags, so no refresh reads
it, no follower or push watch follows it, and no routine's search or fact holds it, since its pull request is
over and GitHub deletes its repository as the advisory is published. The prune keeps its row through the
`Keep` seam (`Store.ForkPulls`).

What is left is the advisories' to say, through `FinishSource`, which `internal/core/adapters_advisories.go`
adapts: the inbox asks it of each private fork it holds a pull request of, with when it saw one merge, so the
card is there from the snapshot that takes the pull request out of its list. The newest merged pull request of
a fork has the one card, in place of any row of the fork's a trailing search still lists; one listed that is
still open keeps its own. The card is active when something last happened to the advisory (the merge, then the
release), so it moves up and reads unread as it moves on. Its address is the advisory's page, and it takes the
public repository's pin or mute. `AdvisoriesChanged` drops the kept snapshot and tells everyone who follows
the inbox. Should the advisories fail to be read, the lists are served without it.
