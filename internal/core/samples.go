package core

import (
	"github.com/mrz1836/nilbox/internal/avatars"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
)

// Samples are the made-up sources a run on sample data reads in place of GitHub
// (Options.Samples): a build from source on a sandbox magex app:fresh opened with sample
// sizes, which shows a large inbox, and the Security tab's sample alerts, with no request
// to GitHub. The inspector (internal/devtools) builds them; no release can
// (internal/repoguard).
type Samples struct {
	// Inbox answers the inbox's reads of GitHub, the refreshes, the followers', the item
	// reads, and the file checks, and refuses its edits.
	Inbox inbox.Client

	// Tokens lends the inbox a token of its own, so the GitHub CLI's sign-in is neither
	// read nor needed.
	Tokens inbox.TokenSource

	// Pictures are the profile pictures the inbox's cards and the sheets show.
	Pictures avatars.Fetcher
}

// githubSources are where the inbox reads GitHub, with which tokens, and where the
// pictures come from: client and tokens, or, on sample data (opts.Samples), the samples',
// client then refusing every request it would send from now on (github.Offline), so
// whatever else reads GitHub through it, the sheets, the notifications, the status pages,
// the budget, fails on this Mac instead of asking GitHub about made-up items, or sending it
// the user's token.
func githubSources(opts Options, client *github.Client, tokens *github.TokenSource) (
	inbox.Client, inbox.TokenSource, avatars.Fetcher,
) {
	samples := opts.Samples
	if samples == nil {
		return client, tokens, client
	}

	client.HTTP = github.Offline()

	return samples.Inbox, samples.Tokens, samples.Pictures
}
