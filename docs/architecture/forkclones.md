# internal/forkclones

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/forkclones`](../../internal/forkclones) · Guide: [Security advisory pull requests](../guide/security-advisories.md#cleaning-up-its-clone)

`internal/forkclones` finds the clones of security advisories' temporary private forks
([the fork](budget-and-github/README.md#a-security-advisorys-temporary-private-fork)), says which have done
their job, and moves those the user picks to the Trash with their worktrees. A launch makes such a clone to
fix one advisory. Once that is published GitHub deletes the fork, so nothing can be fetched from the clone's
origin nor pushed to it, and what never merged may be in the clone alone.

**The only clones the app removes.** One is a clone here only when its folder is named like a private fork
and its `origin` is one (`repo.Name.Advisory`), so the public repository's clone, or one with the fork added
as a second remote, never is. `Remove` runs on the user's click alone: no sweep, setting, or routine reaches
it. `TestOnlyAPrivateForksCloneIsEverRemoved` holds `trash.Move` to this package's adapter and the tools'
own, and keeps `Remove` uncalled from Go.

**Found is cheap, and List judges.** The Worktrees page asks `Found` with every listing: it reads the names
of the folders in the repository locations, the origin of those named like a fork, and the advisory as last
read, and sends no request. `List`, as the dialog opens, reads each advisory again and judges each clone
(`judge`): anything that can't be read is a reason to stay, never a guess.

- `Clone.Blocked` says why it can't go: its advisory isn't over (published, closed, or withdrawn) or can't
  be read, the folder is a link (Finder would trash what it points to), a job holds the clone's lock, a
  program works in it or in one of its worktrees, or git or GitHub couldn't be read.
- `Clone.Loses` says what would go with it: uncommitted files, the clone's own and each worktree's; a stash;
  and the branches, its own, the ones it fetched, and any detached worktree's, whose commits never reached
  the public repository. A commit reached it when it is, or is in the history of, the head of one of the
  fork's merged pull requests (`Standing.Merged`, since a squash leaves those heads out of the public
  branch), or when GitHub says the public default branch holds it (`Client.Landed`, one compare for each
  commit left, 20 at most: past that, the rest count as never merged).

**Remove judges again.** It takes the clone's lock (`internal/clonelock`), finds and judges the clone as
`List` did, and leaves one that is blocked, or that would lose anything the user wasn't shown
(`Pick.Accepted`). The worktrees outside the clone go first and the clone last, so a move that fails partway
leaves the clone, and the folder the app made for its worktrees goes once it is empty. Everything goes through
Finder (`internal/trash`), so **Put Back** works.

It keeps nothing, and reaches the advisories, GitHub, the settings, and Finder through the interfaces it
declares, which `internal/core/adapters_forkclones.go` adapts; `advisories.StandingOf` says where an advisory
stands.

**The window.** `advisory/ForkClonesDialog` lists what `List` found, ticks what goes with nothing lost, and
says what became of each. It opens from the Worktrees page (`worktrees/ForkClonesStrip`, and **Clean up ⌄**)
and, for the one clone, from the advisory's panel.
