# Security advisory pull requests

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/review`](../architecture/review.md), [`internal/launcher`](../architecture/launcher.md), [`internal/prompts`](../architecture/prompts.md), [`internal/forkclones`](../architecture/forkclones.md)

When someone reports a vulnerability in a repository, GitHub can make a **temporary private fork**
for its security advisory, where the fix is worked on before the advisory is published. The fork is
a private repository of its own, named after the two: `acme-org/example-repo-ghsa-2c3f-4g5h-6j7m` is
the fork for `GHSA-2c3f-4g5h-6j7m`, an advisory of `acme-org/example-repo`. Its pull requests reach
your inbox like any other, and Nilbox knows them by the repository's name. So none is mistaken for
an ordinary one, its card carries a blue 🔒 **Private advisory** chip (a compact card, the lock
alone) and its review sheet a **private advisory** tag; hover either for which advisory it fixes.

## What GitHub does differently there

- **Nothing merges one pull request.** GitHub merges every open pull request on the fork at once,
  from the advisory's page, and has no API for it. So the review sheet offers no merge, no
  auto-merge, and no **Update branch** on one, and Autopilot can't send one either: the button is
  **Approve**, and the sheet says the pull request merges from its security advisory, whose panel
  opens its page. A card that is approved says so too, in place of **Merge**.
- **No checks run.** GitHub Actions and other integrations don't run on the fork, so nothing has
  tested the commit you review. The sheet says so where the checks would be: run the repository's
  own before you approve.
- **Nobody can comment on the pull request through GitHub's API.** So when Nilbox
  [tells the author](fixing-a-pull-request.md#telling-the-author) that you're reviewing, it posts that on the
  advisory, where everyone working on the fix reads it. Your review itself goes on the pull request as usual.
- **How far behind it is isn't shown.** The pull request merges into the public repository, whose
  newer commits the fork doesn't have.

## The advisory's panel

The review sheet's right column opens with the advisory itself: how severe it is, where it stands, the
packages and versions it affects, and the six steps to finish it, the one to do now standing out. **Read
the whole advisory** unfolds its text, all that everyone reads once it is published.

Nilbox sets the advisory's versions and nothing else of it. Its title, text, severity, and credits are
changed on GitHub, and a CVE is requested there; **Open GHSA-… on GitHub** goes to its page, and the panel
reads it again when you come back.

1. **Accept the report.** **Accept as draft…** turns a report into a draft advisory. It stays private,
   and always asks first.
2. **Review, fix, and approve.** Done once every open pull request on the fork is approved.
3. **Merge on GitHub.** Opens the advisory's page, the only place it can be merged, and says when other
   open pull requests on the fork would merge with it. That page lists the pull request, not its commits:
   **Commits of #1** opens those. No checks run on the fork, so if the repository requires any, GitHub shows
   the merge as blocked and asks you to bypass that rule. Run the repository's own checks first. Merging
   makes the fix public, so be ready to release it. Come back and the panel reads it again.
4. **Release the fix.** Done once the public repository has a release newer than the merge. GitHub's page
   says you're ready to publish as soon as the fix merged, but wait: until the release is out and the
   versions are set, the advisory can't tell anyone what to update to, and may name too few versions.
5. **Set the versions.** **Set versions…** fills in that release as the first fixed version, and
   everything below it as affected, since a report's range was written before the fix. Check both and
   change what's wrong. A fixed version inside the affected range is refused, and so is a range that stops
   short of it: with `<= 1.2.0` affected and 1.2.5 fixed, nobody on 1.2.1 to 1.2.4 would be warned.
6. **Publish the advisory.** **Publish…** shows once the fix is merged, released, and named. Its dialog
   shows the title, severity, packages, and description everyone will read, and waits for you to tick
   that it can't be undone. GitHub then warns the people who depend on the packages, and deletes the
   private fork with anything on it that was never merged.

Nothing publishes an advisory but that button: no shortcut, no routine, and nothing in bulk.

**Comment…** posts to the advisory, which only the people it names see, and shows the text first while
**Confirm before posting to GitHub** is on. The comments already there fold beneath.

Nilbox reads the advisory as you open the sheet, after you act, and as you come back from its page, never
on a timer. Seeing an advisory that isn't published takes an admin or a security manager of the
repository, or someone the advisory names; when GitHub won't show it, the panel says so and only links to
it. If the report changed since you opened it, accepting it stops and says so.

## After the merge

Merging makes the fix public while its advisory isn't yet, so nobody who depends on the repository is told
to update until you release it, set the versions, and publish. So the pull request keeps its card, which moves
to **Yours** and says what is left: **Release the fix**, **Set the versions**, then **Publish the advisory**.
Its three circles are those steps, ticked as each is done. It names the public repository and the advisory,
not the private fork, and **Finish** opens the panel above.

It is a card like any other: it counts in the inbox's number and the menu bar, holds off
[inbox nil](inbox-nil.md), and you can snooze it, as while you wait for an agreed date, dismiss it when someone
else will publish it, or pin it. It goes once the advisory is published or closed, wherever that is done.

The card keeps itself up to date: as the inbox refreshes, and as soon as Nilbox makes a release, it looks
whether the step it waits on is done. While its fix waits on a release, the panel offers **Release
example-repo…**, which opens the [Release page](release.md)'s own sheet, when you have a clone of the public
repository and magex.

## Launching an agent on one

The fork needs **a clone of its own**. A launch that finds none offers to make it, as for any
repository, and then starts there. A clone of the public repository is never used, not even with
the private fork added as a second remote: a plain `git push` in it would publish the vulnerability.

Every prompt for the fork ends with a line no prompt can leave out: that the vulnerability isn't
public, that the agent may push only to the private fork, never push to, open anything on, or
mention it on the public repository, and that no checks run there, so it should run the
repository's own.

That line is an instruction, not a lock. What keeps a stray push private is the clone, whose
`origin` is the private fork; an agent with your profile's full access can still reach anything your
GitHub account can.

An outside contributor's pull request there launches read-only, like every other one
([Outside contributors](outside-contributors.md)). Tick **Use profile permissions for this item** to
let **Review & fix** push its fixes to the fork.

## Cleaning up its clone

The clone you made for the fix is of no use once the advisory is published or closed: GitHub deletes the
private fork as you publish, so nothing can be pushed to it or fetched from it any more. Nilbox offers to
remove it in three places, which open the same dialog:

- **Remove its clone…** in the advisory's panel, which shows once the advisory is over.
- **Remove…** at the top of the [Worktrees view](worktrees-view.md), which lists every such clone.
- **Clean up ⌄ → Remove private advisory clones…** there.

The dialog reads each clone and its advisory again. One that may go with nothing lost starts ticked. One
that holds something found nowhere in the public repository, such as uncommitted files, a stash, or commits
that never merged, says what would go with it and waits for you to tick it. One that can't go yet stays, and
says why: its advisory is still open, an agent or an editor works in it, or it couldn't be read.

Each goes to the Trash with its worktrees, so **Put Back** in Finder brings it back until you empty the
Trash. The first time, macOS asks whether Nilbox may control Finder. Nothing removes a clone on its own, and
Nilbox never removes any other clone of yours.

## What else leaves the fork out

The [Release page](release.md) doesn't list the fork's clone, since nothing is released from it, and
the [Security tab](security-alerts.md) doesn't read its alerts, which are the public repository's.
