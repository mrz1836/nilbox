package github

import (
	"fmt"
	"strings"
)

// inboxQuery is the one GraphQL request behind an inbox refresh: the viewer, four aliased
// searches, and the query's own rate-limit cost. Each search returns the total match
// count and up to 100 items with the fields the trust rule needs (the author's type and
// authorAssociation, and isCrossRepository for pull requests). __typename tells pull
// requests from issues, and, on the author, a bot (Bot) from a person (User).
//
// Each search leaves out archived repositories (archived:false), so their items never
// take a result slot, count toward a total, or cost a details request.
//
// Each item carries its own state, since GitHub's index can trail a merge or a close for
// a while and keep returning the item to an is:open search, and its repository's
// description, state, settings, and the viewer's access to it (RepoFields). Like the
// viewer's name, profile URL, and avatar URL, they cost no extra points: GitHub prices
// lists, and a repository is a single object. The avatar is asked for at 128 pixels,
// enough for a sharp picture at menu size on a Retina display.
//
// The fourth search (reviewed) is no list of its own: it finds the open pull requests the
// viewer reviewed and didn't open, each with its head commit and the reviewers' verdicts
// (opinionsField), so the inbox can tell one pushed to since the viewer requested changes
// (Inbox.Reviewed). It costs no point more: measured in November 2026, the query cost one
// point with it as without. It doesn't ask GitHub for review:changes_requested, which
// matches the pull request's overall review decision, someone else's request included,
// rather than the viewer's own: the viewer's verdict decides.
//
// FetchInboxSplit sends the same searches one request each (inboxSplitQueries), for when
// GitHub's search runs too slow for the four together.
var inboxQuery = inboxQueryOf(true, inboxSearches[:]...) //nolint:gochecknoglobals // written once from a fixed table

// inboxSplitQueries are FetchInboxSplit's requests, one per search in inboxSearches'
// order, the viewer in the first.
var inboxSplitQueries = func() []string { //nolint:gochecknoglobals // written once from a fixed table
	queries := make([]string, len(inboxSearches))
	for i, s := range inboxSearches {
		queries[i] = inboxQueryOf(i == 0, s)
	}

	return queries
}()

// inboxSearch is one of the inbox query's searches: its alias, the search GitHub runs,
// what each result reads, and where its answer is decoded (field).
type inboxSearch struct {
	alias string

	// query is a constant search, written into the request as it is: it holds no quote
	// or backslash, which would need escaping.
	query string
	nodes string
	field func(*graphQLData) *graphQLSearch
}

// inboxSearches are the inbox's searches, in the order the inbox query asks them. Each
// alias matches its graphQLData field's JSON name.
var inboxSearches = [...]inboxSearch{ //nolint:gochecknoglobals // a fixed table
	{
		alias: "reviewRequested", query: "is:pr is:open archived:false review-requested:@me", nodes: "...ItemFields",
		field: func(d *graphQLData) *graphQLSearch { return &d.ReviewRequested },
	},
	{
		alias: "authored", query: "is:pr is:open archived:false author:@me", nodes: "...ItemFields",
		field: func(d *graphQLData) *graphQLSearch { return &d.Authored },
	},
	{
		alias: "assigned", query: "is:open archived:false assignee:@me", nodes: "...ItemFields",
		field: func(d *graphQLData) *graphQLSearch { return &d.Assigned },
	},
	{
		alias: "reviewed", query: "is:pr is:open archived:false reviewed-by:@me -author:@me sort:updated-desc",
		nodes: "...ItemFields ... on PullRequest { headRefOid " + opinionsField + " }",
		field: func(d *graphQLData) *graphQLSearch { return &d.Reviewed },
	},
}

// inboxQueryOf writes an inbox query: the viewer when viewer is set, each of searches
// under its alias, in order, and the query's rate-limit cost.
func inboxQueryOf(viewer bool, searches ...inboxSearch) string {
	var b strings.Builder

	b.WriteString("query Inbox {\n")

	if viewer {
		b.WriteString("  viewer { login name url avatarUrl(size: 128) }\n")
	}

	for _, s := range searches {
		fmt.Fprintf(&b, "  %s: search(query: \"%s\", type: ISSUE, first: 100) {\n", s.alias, s.query)
		fmt.Fprintf(&b, "    issueCount\n    nodes { %s }\n  }\n", s.nodes)
	}

	b.WriteString("  rateLimit { cost remaining resetAt limit used }\n}\n")
	b.WriteString(itemFieldsFragment)
	b.WriteString(repoFieldsFragment)

	return b.String()
}

// itemFieldsFragment is what the inbox reads about a pull request or issue itself. The
// item query spreads it too, on a single node. The two states are aliased because a pull
// request's and an issue's are different enum types, which GitHub will not merge under
// one name. A bot author's picture URL comes with it (Item.AuthorAvatarURL), since the
// avatar host answers a bot's login with a generated pattern rather than its app's
// picture; it is an object's field, so it costs no point. A person's picture is fetched by
// login, so a person's URL is never asked for.
const itemFieldsFragment = `
fragment ItemFields on SearchResultItem {
  __typename
  ... on PullRequest {
    id number title url createdAt updatedAt isDraft headRefName
    prState: state
    authorAssociation isCrossRepository
    author { __typename login ... on Bot { avatarUrl(size: 40) } }
    repository { ...RepoFields }
  }
  ... on Issue {
    id number title url createdAt updatedAt
    issueState: state
    authorAssociation
    author { __typename login ... on Bot { avatarUrl(size: 40) } }
    repository { ...RepoFields }
  }
}
`

// repoFieldsFragment is what the inbox reads about an item's repository.
const repoFieldsFragment = `
fragment RepoFields on Repository {
  id name owner { login } description visibility
  isArchived archivedAt isDisabled isLocked lockReason
  isFork parent { nameWithOwner }
  defaultBranchRef { name }
  viewerPermission viewerDefaultMergeMethod
  mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed autoMergeAllowed
  deleteBranchOnMerge allowUpdateBranch
  primaryLanguage { name color }
  pushedAt
}
`
