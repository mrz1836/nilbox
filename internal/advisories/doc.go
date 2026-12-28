// Package advisories follows the security advisories whose fixes the user reviews: the
// advisory a pull request on its temporary private fork (repo.Name.Advisory) is for, where it
// stands on the way to being published, and what the user can do about it from here.
//
// Open shows what the last read found, with no request; Refresh reads the advisory, its
// comments, and its fork's pull requests again, each with the ETag of the last answer, so an
// advisory nothing happened to costs nothing. Decide is pure: it works out the steps from
// accepting the report to publishing the advisory, the next of them, and the actions offered,
// and Act reads the advisory again and decides again before it sends anything. Nothing here
// merges a fix, which GitHub does only from the advisory's page. Publish is offered only once
// the fix is merged, released, and named as the fixed version, and sent only at the user's
// tick that it can't be undone: no routine, shortcut, or bulk action reaches it.
//
// GitHub is asked of the public repository the advisory is for, as the account whose inbox is
// shown. The fork's name says which advisory it is, and the advisory naming the fork confirms
// it: until it does, the panel only links to GitHub.
//
// A fix that merged is public while its advisory still needs a release, its versions, and
// publishing, so the package remembers it (RecordMerged) and says what is left (Finishing),
// which the inbox keeps a card for. It reads GitHub when the user looks or acts, and, only
// while such a card waits on them, as the inbox refreshes and releases are made (Follower):
// never on a timer. It owns advisory_views.
package advisories
