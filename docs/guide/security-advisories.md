# Security advisory pull requests

[Docs](../README.md) › [User guide](../README.md#user-guide) · Design: [`internal/review`](../architecture/review.md), [`internal/launcher`](../architecture/launcher.md), [`internal/prompts`](../architecture/prompts.md)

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
  **Approve**, and the sheet says the pull request merges from its security advisory, with
  **Open GHSA-… on GitHub** to its page. A card that is approved says so too, in place of **Merge**.
- **No checks run.** GitHub Actions and other integrations don't run on the fork, so nothing has
  tested the commit you review. The sheet says so where the checks would be: run the repository's
  own before you approve.
- **How far behind it is isn't shown.** The pull request merges into the public repository, whose
  newer commits the fork doesn't have.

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

## What else leaves the fork out

The [Release page](release.md) doesn't list the fork's clone, since nothing is released from it, and
the [Security tab](security-alerts.md) doesn't read its alerts, which are the public repository's.
