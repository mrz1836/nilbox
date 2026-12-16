package github

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mrz1836/nilbox/internal/textutil"
)

// Details requests are sent in batches, side by side. GitHub resolves the items of one
// request one after another (about 150 ms each, measured), so a large inbox in a single
// request would take seconds, while a few concurrent batches return within the inbox
// query's own time. Each request costs at least one point, so a batch is never smaller
// than detailsMinBatch, and at most detailsParallel are in flight: a large inbox gets
// bigger batches rather than more requests, up to detailsMaxBatch. GitHub accepts 100 IDs,
// but answers a request that runs past about 10 seconds with a 502: with mergeStateStatus,
// which GitHub works out per pull request (about 90 ms each, measured in November 2026),
// 25 pull requests took 4.6 s and 50 came near the limit, so a batch stops at 25. An inbox
// of up to 100 items is read in batches of 25 or fewer, as before; a larger one takes a
// request, and a point, per 25 more.
const (
	detailsMinBatch = 10
	detailsMaxBatch = 25
	detailsParallel = 4
)

// MaxReviewRequests is the most review requests a read of a pull request's details lists
// (the fragment's reviewRequests(first: 50)): a read that lists this many may have left
// some out, so it can't tell who else the pull request asks.
const MaxReviewRequests = 50

// detailsQuery reads what an inbox card shows about each pull request and issue, by node
// ID: its labels and comment count; for a pull request, its size, commits, merge state,
// check results, and reviews; and for an issue, how it is planned and the pull requests
// that close it (closingPullsField). It is a separate request from the inbox query
// because GitHub prices nested lists per result slot: inside the inbox query's 100-result
// searches (three when it was measured) these fields would cost about 12 points, while
// asking only for the items the inbox returned costs one or two.
//
// The counts per check state come without listing the checks themselves, and review
// requests and latest reviews come with their logins so a reviewer is counted once. The
// head commit's check suites come with only their conclusions, who created each, and their
// runs' IDs, events, and workflows' names, for the workflow runs GitHub holds for a
// maintainer's approval, which the rollup leaves out, whether GitHub takes their approval
// through its API (suiteHold, with the pull request's isCrossRepository), and which
// workflow each is of, which the user can name to ignore (internal/heldruns): they cost one
// point more per batch of 50 (measured in November 2026: 2 points without them, 3 with),
// and the creator, the event, and isCrossRepository nothing more (measured in November
// 2026: a batch of 25 cost one point with them and without). A run's workflow is one object,
// no connection, which GitHub's point formula never counts. The head commit's SHA tells a
// snooze when a pull request was pushed, force-pushes included.
//
// Each item's assignees and a pull request's review requests are read live, while the
// inbox query's searches match through GitHub's index, which trails an edit: an item the
// user left on GitHub is still returned for a while, so these say which lists it really is
// in (see the inbox's dropLeft). The assignees cost nothing more here (measured with
// rateLimit(dryRun: true) in November 2026: a batch of 25 cost one point with them and
// without, and a read of 100 items five points either way), where in the inbox query's
// assigned search they would double its cost, one point to two.
//
// The fields are a fragment the item query spreads too, so a card refreshed on its own
// reads exactly what a whole refresh reads. A pull request's base branch and merge state
// (mergeStateStatus: BEHIND, DIRTY, CLEAN, ...) are scalars, which cost no points, but
// GitHub works the merge state out for each pull request, which is why the batches stop
// at detailsMaxBatch.
const detailsQuery = detailsQueryHead + detailFieldsFragment

// detailsProjectsQuery is detailsQuery that also reads the projects each issue is in
// (see issueProjectFields).
const detailsProjectsQuery = detailsQueryHead + detailFieldsProjectsFragment

// detailsRepoQuery and detailsRepoProjectsQuery are detailsQuery and detailsProjectsQuery
// that also read each item's repository whole (RepoFields), for items whose repository a
// routine's search read only in part (see DetailOptions.Repository).
const (
	detailsRepoQuery         = detailsRepoQueryHead + detailFieldsFragment + detailRepoFragment + repoFieldsFragment
	detailsRepoProjectsQuery = detailsRepoQueryHead + detailFieldsProjectsFragment + detailRepoFragment + repoFieldsFragment
)

// detailsQueryHead is the details query without its fragment.
const detailsQueryHead = `query Details($ids: [ID!]!) {
  nodes(ids: $ids) { ...DetailFields }
  rateLimit { cost remaining resetAt limit used }
}
`

// detailsRepoQueryHead is detailsQueryHead that also spreads DetailRepo.
const detailsRepoQueryHead = `query Details($ids: [ID!]!) {
  nodes(ids: $ids) { ...DetailFields ...DetailRepo }
  rateLimit { cost remaining resetAt limit used }
}
`

// detailRepoFragment reads an item's repository whole. The repository is a single object,
// which costs no points, but GitHub takes a little longer for its fields (about 17 ms an
// item, measured in November 2026), so only a routine's details ask for it.
const detailRepoFragment = `
fragment DetailRepo on Node {
  ... on PullRequest { repository { ...RepoFields } }
  ... on Issue { repository { ...RepoFields } }
}
`

// detailFieldsFragment is what an inbox card shows about one pull request or issue, and
// detailFieldsProjectsFragment is the same with the projects an issue is in.
const (
	detailFieldsFragment         = detailFieldsHead + detailFieldsTail
	detailFieldsProjectsFragment = detailFieldsHead + issueProjectFields + detailFieldsTail + projectFieldNameFragment
)

// detailFieldsHead is the DetailFields fragment up to the end of an issue's fields, which
// detailFieldsTail closes. An issue's fields end with how it is planned (issueInfoFields).
const detailFieldsHead = `
fragment DetailFields on Node {
  __typename
  ... on PullRequest {
    id additions deletions changedFiles totalCommentsCount reviewDecision mergeable headRefOid
    baseRefName mergeStateStatus isCrossRepository
    author { login }
    autoMergeRequest { enabledAt mergeMethod }
    commits { totalCount }
    labels(first: 50) { nodes { name color } }
    assignees(first: 10) { totalCount nodes { login } }
    reviewRequests(first: 50) {
      nodes {
        requestedReviewer {
          __typename
          ... on User { login }
          ... on Bot { login }
          ... on Mannequin { login }
          ... on Team { slug }
        }
      }
    }
    latestReviews(first: 50) { nodes { state body author { __typename login } } }
    statusCheckRollup {
      state
      contexts {
        checkRunCountsByState { state count }
        statusContextCountsByState { state count }
      }
    }
    headSuites: commits(last: 1) {
      nodes {
        commit {
          checkSuites(first: 50) {
            totalCount
            nodes {
              databaseId conclusion status creator { login }
              workflowRun { databaseId event workflow { databaseId name } }
            }
          }
        }
      }
    }
  }
  ... on Issue {
    id
    comments { totalCount }
    labels(first: 50) { nodes { name color } }
    assignees(first: 10) { totalCount nodes { login } }
    subIssuesSummary { total completed }` + issueInfoFields + closingPullsField

// detailFieldsTail closes detailFieldsHead.
const detailFieldsTail = `
  }
}
`

// issueProjectFields reads the projects an issue is in, with its option in each one's
// Status field, the field every project starts with, and its values in the project's
// other fields: single select, number, text, date, and iteration. GitHub answers them only
// for a token with the read:project scope. Items archived from a project are left out; a
// closed project is dropped when the answer is read. A project whose Status field was
// renamed or deleted answers no status.
//
// GitHub prices the field values once per project item, so the first five projects are
// read, which covers an issue in practice: a batch of issues costs a few points, where it
// costs one without the projects (four for 50, when batches were that big). Each value
// names its field and the field's type, so the built-in fields (the title, labels,
// assignees, and so on) can be told apart.
const issueProjectFields = `
    projectItems(first: 5, includeArchived: false) {
      nodes {
        project { title url closed }
        status: fieldValueByName(name: "Status") {
          ... on ProjectV2ItemFieldSingleSelectValue { name color }
        }
        fieldValues(first: 20) {
          nodes {
            __typename
            ... on ProjectV2ItemFieldSingleSelectValue { name color field { ...ProjectFieldName } }
            ... on ProjectV2ItemFieldNumberValue { number field { ...ProjectFieldName } }
            ... on ProjectV2ItemFieldTextValue { text field { ...ProjectFieldName } }
            ... on ProjectV2ItemFieldDateValue { date field { ...ProjectFieldName } }
            ... on ProjectV2ItemFieldIterationValue { title field { ...ProjectFieldName } }
          }
        }
      }
    }`

// projectFieldNameFragment names a project field and its type. Only the query that reads
// projects spreads it.
const projectFieldNameFragment = `
fragment ProjectFieldName on ProjectV2FieldConfiguration {
  ... on ProjectV2FieldCommon { name dataType }
}
`

// Review states a reviewer can leave; DISMISSED and PENDING reviews do not count.
const (
	reviewApproved         = "APPROVED"
	reviewChangesRequested = "CHANGES_REQUESTED"
	reviewCommented        = "COMMENTED"
)

// DetailOptions choose what a details request reads beyond the fields it always reads.
type DetailOptions struct {
	// Projects reads the projects each issue is in, with its status in each, which needs
	// the token's read:project scope. When GitHub refuses them for want of a scope, the
	// request is sent again without them, and the answer says so.
	Projects bool

	// Repository reads each item's repository whole (ItemDetails.Repo), as the inbox query
	// reads it, for an item whose repository a routine's search read only in part. Only
	// FetchDetails reads it.
	Repository bool

	// Batch, when set, is how many IDs each of FetchDetails' requests asks about but the
	// last, at most detailsMaxBatch, so a few IDs cost one request; 0 sizes the batches by
	// how many IDs there are, for the quickest answer. Items GitHub reads for the first
	// time, as a routine's newly watched ones, take it longer: four batches of 25 such pull
	// requests side by side ran past its 10-second limit (measured in November 2026), and of
	// 15 took 6 seconds.
	Batch int

	// Partial has FetchDetails return what the batches that succeeded read, with the error
	// of those that failed, rather than nothing.
	Partial bool

	// Progress, when set, is told after each of FetchDetails' requests is answered, with
	// how many IDs it asked about, so a caller can count the items read as they come. The
	// requests run side by side, so it may be called from several goroutines at once. Only
	// FetchDetails tells it.
	Progress func(n int)
}

// Details is what FetchDetails learned.
type Details struct {
	// Items maps each item's node ID to its details. An ID GitHub could not resolve, such
	// as one deleted since the inbox query, is left out.
	Items map[string]ItemDetails

	// RateLimit is the GraphQL budget after the last request; its Cost is the sum of
	// every request's cost.
	RateLimit QueryRate

	// Requests is how many requests were made: 0 when there were no IDs.
	Requests int

	// ProjectsRefused reports that GitHub refused the projects for want of a scope, so
	// the details were read without them.
	ProjectsRefused bool
}

// ItemDetails is what an inbox card shows about one pull request or issue. The pull
// request fields are zero for an issue.
type ItemDetails struct {
	Labels []Label

	// Comments counts the conversation's comments; for a pull request it includes the
	// review comments.
	Comments int

	Additions    int
	Deletions    int
	ChangedFiles int
	Commits      int

	// HeadOID is the SHA of a pull request's head commit; it changes on every push.
	HeadOID string

	// BaseRef is the branch a pull request merges into.
	BaseRef string

	// Mergeable is MERGEABLE, CONFLICTING, or UNKNOWN while GitHub is still working it out.
	Mergeable string

	// MergeState is a pull request's mergeStateStatus, one of the MergeState values: BEHIND
	// when it is behind its base branch, DIRTY with conflicts, UNKNOWN while GitHub works it
	// out, and so on.
	MergeState string

	Checks  Checks
	Reviews Reviews

	// ReviewRequests is who a pull request asks to review, as of the read, at most
	// MaxReviewRequests in all. For a pull request GitHub answered for, both lists are
	// never nil, empty when it asks no one; for an issue they are nil.
	ReviewRequests ReviewRequests

	// Assignees are who the item is assigned to, as of the read, by login, in GitHub's
	// order: empty, never nil, when it is assigned to no one. It is nil when the read can't
	// tell: the answer didn't bring them, or brought fewer than GitHub counts (at most
	// MaxAssignees are read, as many as GitHub allows).
	Assignees []string

	// AutoMerge is a pull request's auto-merge, when someone turned it on; zero when it is
	// off, and for an issue.
	AutoMerge AutoMerge

	// Projects lists the open projects an issue is in, in GitHub's order, when they were
	// read (see DetailOptions). It is nil when they were not, when the issue is in none,
	// and for a pull request.
	Projects []ProjectItem

	// SubIssues counts an issue's sub-issues, and those closed as done. It is zero for a
	// pull request and for an issue without sub-issues.
	SubIssues SubIssues

	// Issue is how an issue is planned beyond its projects: its type, issue fields,
	// milestone, parent, and the open issues blocking it and that it blocks. It is zero for
	// a pull request.
	Issue IssueInfo

	// ClosingPulls are the first five open or merged pull requests that close an issue once
	// they merge, in GitHub's order (see closingPullsField); nil when none do, and for a
	// pull request.
	ClosingPulls []ClosingPull

	// ApprovingBots are the bots (GitHub Apps) whose latest review approves a pull request, by
	// login as GraphQL gives an app's slug (without "[bot]"), lower-cased, each once, in
	// GitHub's order. A person is never one, whatever their login. For a pull request GitHub
	// answered for it is never nil, empty when no bot approved; for an issue it is nil.
	ApprovingBots []string

	// ReviewTexts counts a pull request's latest reviews, one per reviewer, that say
	// something: a review's own text, which GitHub's count of its comments (Comments) leaves
	// out. A pending review, the viewer's unsent draft, never counts. It is zero for an issue.
	ReviewTexts int

	// Repo is the item's repository, read whole, when DetailOptions.Repository asked for it;
	// nil otherwise.
	Repo *DetailsRepo
}

// DetailsRepo is an item's repository as a details read read it: its owner and name, and
// what the inbox query reads about it.
type DetailsRepo struct {
	Owner string
	Name  string
	Repo  Repository
}

// SubIssues counts an issue's sub-issues.
type SubIssues struct {
	Total int

	// Completed is how many are closed as done; never more than Total.
	Completed int
}

// ProjectItem is an issue's place in one GitHub project.
type ProjectItem struct {
	// Title is the project's title, and URL its page on GitHub.
	Title string
	URL   string

	// Status is the issue's option in the project's Status field, "" when it has none.
	Status string

	// StatusColor is the status option's color as "#rrggbb", "" when it has none.
	StatusColor string

	// Fields are the issue's values in the project's other fields, such as Priority or
	// Size, in GitHub's order. Fields without a value, the Status field, and GitHub's
	// built-in fields are left out.
	Fields []ProjectField
}

// ProjectField is an issue's value in one of a project's fields.
type ProjectField struct {
	// Name is the field's name, such as "Priority".
	Name string

	// Value is the value as the project shows it: an option's name, a number, text, a date
	// such as "Jun 27, 2026", or an iteration's title.
	Value string

	// Color is a single-select option's color as "#rrggbb", and "" for any other value.
	Color string
}

// AutoMerge is a pull request's auto-merge: GitHub merges it once its requirements are
// met.
type AutoMerge struct {
	// Method is the merge method it will use: MERGE, SQUASH, or REBASE; "" when auto-merge
	// is off.
	Method string

	// EnabledAt is when it was turned on, and EnabledBy who turned it on ("" when the
	// read does not say).
	EnabledAt time.Time
	EnabledBy string
}

// On reports whether auto-merge is on.
func (a AutoMerge) On() bool {
	return a.Method != ""
}

// Label is one label on an item.
type Label struct {
	Name string

	// Color is "#rrggbb" in lower case, or "" when GitHub's value is not a color.
	Color string
}

// Checks counts the head commit's check runs and commit statuses by outcome.
type Checks struct {
	// State is the overall result: SUCCESS, FAILURE, ERROR, PENDING, or EXPECTED, and ""
	// when the head commit has no checks. It is GitHub's (Rollup) but where the only
	// failures are check runs GitHub canceled in runs a newer run of their workflow
	// replaced (replaced.go), which say nothing of the commit: then it is what the other
	// checks say.
	State string

	// Rollup is GitHub's own overall result, statusCheckRollup's state, which counts those
	// canceled runs as failures. A routine's watched search reads it alone, so it is what
	// tells whether the checks moved since this read.
	Rollup string

	// Passed, Failed, Pending, and Skipped count the check runs and statuses by outcome,
	// those replaced canceled runs as skipped.
	Passed  int
	Failed  int
	Pending int
	Skipped int

	// Awaiting counts the head commit's GitHub Actions runs held until a maintainer approves
	// them (suites that ended ACTION_REQUIRED with a workflow run) whose approval GitHub
	// takes through its API (ApproveWorkflowRun): a fork pull request's own runs, and those
	// the Actions bot queued (suiteHold). GitHub counts none of them in State or the other
	// counts, which can read SUCCESS while they wait.
	Awaiting int

	// AwaitingOnGitHub counts the other held runs, whose approval GitHub refuses through
	// its API ("This run is not from a fork pull request or queued by the Actions bot"),
	// such as a run a review started in the base repository: they wait for approval on
	// GitHub, and GitHub leaves them out of State and the other counts too.
	AwaitingOnGitHub int

	// Held are the held runs Awaiting and AwaitingOnGitHub count, each with its workflow's
	// name, in GitHub's order; nil when none is held.
	Held []HeldRun
}

// GitHubState is GitHub's own overall result: Rollup, or State where no read set Rollup,
// as in Checks built by hand, whose State is GitHub's word. A read leaves Rollup "" only
// when State is "" too.
func (c *Checks) GitHubState() string {
	return cmp.Or(c.Rollup, c.State)
}

// HeldRun is a workflow run GitHub holds for approval: its workflow's name, "" when GitHub
// gave none, and whether GitHub takes its approval only on its site (Checks.AwaitingOnGitHub).
type HeldRun struct {
	Workflow string
	OnGitHub bool
}

// Reviews counts who was asked to review a pull request and who has.
type Reviews struct {
	// Decision is APPROVED, CHANGES_REQUESTED, or REVIEW_REQUIRED, and "" when the
	// repository requires no review.
	Decision string

	// Reviewers is everyone asked to review or who has reviewed, the author excluded.
	Reviewers int

	// Reviewed is how many of them have reviewed and are not asked to review again.
	Reviewed int

	// Approvals and ChangesRequested count the reviewers whose latest review is one.
	Approvals        int
	ChangesRequested int
}

// FetchDetails reads the details of the items with the given node IDs, in concurrent
// batches, with what opts adds. GitHub's errors about single items it cannot resolve are
// not failures: those items are simply left out.
func (c *Client) FetchDetails(ctx context.Context, tok Token, ids []string, opts DetailOptions) (*Details, error) {
	details, err := c.fetchDetails(ctx, tok, ids, opts)

	return details, Redact(err, tok)
}

// Add merges other into d: its items, its requests, and its cost. The budget reading
// kept is the latest of the two (see QueryRate.Later).
func (d *Details) Add(other *Details) {
	if other == nil {
		return
	}

	if d.Items == nil {
		d.Items = make(map[string]ItemDetails, len(other.Items))
	}

	maps.Copy(d.Items, other.Items)

	cost := d.RateLimit.Cost + other.RateLimit.Cost
	if d.Requests == 0 || (other.Requests > 0 && other.RateLimit.Later(d.RateLimit)) {
		d.RateLimit = other.RateLimit
	}

	d.RateLimit.Cost = cost
	d.Requests += other.Requests
	d.ProjectsRefused = d.ProjectsRefused || other.ProjectsRefused
}

// detailsBatches splits ids into the batches FetchDetails sends.
func detailsBatches(ids []string) [][]string {
	size := min(detailsMaxBatch, max(detailsMinBatch, (len(ids)+detailsParallel-1)/detailsParallel))

	return slices.Collect(slices.Chunk(ids, size))
}

// detailsBatchesOf splits ids into the batches FetchDetails sends with Batch set to size:
// each of size IDs but the last, so a few IDs cost one request.
func detailsBatchesOf(ids []string, size int) [][]string {
	if size <= 0 {
		return detailsBatches(ids)
	}

	return slices.Collect(slices.Chunk(ids, size))
}

// fetchDetails sends the batches side by side and merges the answers in batch order. With
// opts.Partial, a batch that fails stops none of the others, and the answers of those that
// didn't are returned with the first error.
func (c *Client) fetchDetails(ctx context.Context, tok Token, ids []string, opts DetailOptions) (*Details, error) {
	batches := detailsBatchesOf(ids, opts.batch())
	answers := make([]*Details, len(batches))
	errs := make([]error, len(batches))

	g, gctx := errgroup.WithContext(ctx)
	if opts.Partial {
		g = &errgroup.Group{}
		gctx = ctx
	}

	g.SetLimit(detailsParallel)

	for i, batch := range batches {
		g.Go(func() error {
			answers[i], errs[i] = c.fetchDetailsBatch(gctx, tok, batch, opts)
			if errs[i] == nil && opts.Progress != nil {
				opts.Progress(len(batch))
			}

			return errs[i]
		})
	}

	err := g.Wait()
	if err != nil && !opts.Partial {
		return nil, err
	}

	out := &Details{Items: make(map[string]ItemDetails, len(ids))}
	for _, answer := range answers {
		out.Add(answer)
	}

	return out, errors.Join(errs...)
}

// batch is the size of each of o's requests, at most detailsMaxBatch; 0 lets detailsBatches
// size them by how many there are.
func (o DetailOptions) batch() int {
	if o.Batch <= 0 {
		return 0
	}

	return min(o.Batch, detailsMaxBatch)
}

// fetchDetailsBatch sends the details query for one batch of IDs. When GitHub refuses
// the projects opts asks for, for want of a scope, it sends the batch again without them,
// still with the repository when opts asks for it.
func (c *Client) fetchDetailsBatch(ctx context.Context, tok Token, ids []string, opts DetailOptions) (*Details, error) {
	return resendWithoutProjects(opts, func(o DetailOptions) (*Details, error) {
		return c.sendDetails(ctx, tok, ids, o)
	}, func(answer *Details) { answer.ProjectsRefused = true })
}

// sendDetails sends the details query for one batch of IDs, with what opts adds. Errors
// with data are about single items (one deleted or hidden since the inbox query), and
// their nodes come back null; GitHub refusing the projects with the rest of the data
// counts as a refusal. Errors without data are a real failure.
func (c *Client) sendDetails(ctx context.Context, tok Token, ids []string, opts DetailOptions) (*Details, error) {
	req := graphQLRequest{Query: opts.detailsQuery(), Variables: map[string]any{"ids": ids}}

	resp, _, err := postGraphQL[detailsData](ctx, c, tok, "details", req, unlessData)
	if err != nil {
		return nil, err
	}

	answer := resp.Data.details(opts.Repository)
	answer.ProjectsRefused = opts.Projects && scopeRefused(resp.Errors)

	return answer, nil
}

// detailsQuery returns the details query that reads what o asks for.
func (o DetailOptions) detailsQuery() string {
	switch {
	case o.Repository && o.Projects:
		return detailsRepoProjectsQuery
	case o.Repository:
		return detailsRepoQuery
	case o.Projects:
		return detailsProjectsQuery
	default:
		return detailsQuery
	}
}

// itemQuery returns the item query that reads what o asks for.
func (o DetailOptions) itemQuery() string {
	if o.Projects {
		return itemProjectsQuery
	}

	return itemQuery
}

// detailsData is the details query's data object.
type detailsData struct {
	Nodes     []*detailsNode   `json:"nodes"`
	RateLimit graphQLRateLimit `json:"rateLimit"`
}

// details converts one batch's answer: its items, each with its repository when repos
// says the batch read them, its budget reading, and one request.
func (d *detailsData) details(repos bool) *Details {
	out := &Details{Items: make(map[string]ItemDetails, len(d.Nodes)), RateLimit: d.RateLimit.queryRate(), Requests: 1}

	for _, n := range d.Nodes {
		id, item, ok := n.details()
		if !ok {
			continue
		}

		if repos {
			item.Repo = n.repo()
		}

		out.Items[id] = item
	}

	return out
}

// repo converts the node's repository, read whole, or returns nil when it has none.
func (n *detailsNode) repo() *DetailsRepo {
	if n.Repository == nil || n.Repository.Name == "" || n.Repository.Owner.Login == "" {
		return nil
	}

	return &DetailsRepo{Owner: n.Repository.Owner.Login, Name: n.Repository.Name, Repo: n.Repository.repository()}
}

// queryRate converts the query's rateLimit object.
func (r graphQLRateLimit) queryRate() QueryRate {
	return QueryRate{Cost: r.Cost, Limit: r.Limit, Remaining: r.Remaining, Used: r.Used, ResetAt: r.ResetAt.UTC()}
}

// detailsNode is one node of the details query: a pull request, an issue, or null.
// GitHub's nulls decode to zero values.
type detailsNode struct {
	TypeName           string             `json:"__typename"`
	ID                 string             `json:"id"`
	Additions          int                `json:"additions"`
	Deletions          int                `json:"deletions"`
	ChangedFiles       int                `json:"changedFiles"`
	TotalCommentsCount int                `json:"totalCommentsCount"`
	ReviewDecision     string             `json:"reviewDecision"`
	Mergeable          string             `json:"mergeable"`
	MergeStateStatus   string             `json:"mergeStateStatus"`
	HeadRefOID         string             `json:"headRefOid"`
	BaseRefName        string             `json:"baseRefName"`
	IsCrossRepository  bool               `json:"isCrossRepository"`
	Repository         *graphQLRepository `json:"repository"`
	Author             *graphQLActor      `json:"author"`
	Commits            graphQLCount       `json:"commits"`
	Comments           graphQLCount       `json:"comments"`
	Labels             graphQLLabels      `json:"labels"`
	Assignees          *graphQLPeople     `json:"assignees"`
	ReviewRequests     graphQLRequests    `json:"reviewRequests"`
	LatestReviews      graphQLReviews     `json:"latestReviews"`
	StatusCheckRollup  *graphQLRollup     `json:"statusCheckRollup"`
	HeadSuites         graphQLHeadSuites  `json:"headSuites"`
	AutoMergeRequest   *graphQLAutoMerge  `json:"autoMergeRequest"`
	ProjectItems       graphQLProjects    `json:"projectItems"`
	SubIssuesSummary   graphQLSubIssues   `json:"subIssuesSummary"`

	// An issue's closing pull requests (closingPullsField).
	LinkedPulls graphQLClosingPulls `json:"linkedPulls"`

	// An issue's planning (issueInfoFields).
	IssueType                *graphQLIssueType   `json:"issueType"`
	Milestone                *graphQLMilestone   `json:"milestone"`
	Parent                   *graphQLRef         `json:"parent"`
	IssueDependenciesSummary graphQLDependencies `json:"issueDependenciesSummary"`
	IssueFieldValues         graphQLIssueFields  `json:"issueFieldValues"`
}

// graphQLAutoMerge is a pull request's auto-merge request, null when auto-merge is off.
type graphQLAutoMerge struct {
	MergeMethod string        `json:"mergeMethod"`
	EnabledAt   time.Time     `json:"enabledAt"`
	EnabledBy   *graphQLActor `json:"enabledBy"`
}

// autoMerge converts the request; a nil one is auto-merge off.
func (a *graphQLAutoMerge) autoMerge() AutoMerge {
	if a == nil || a.MergeMethod == "" {
		return AutoMerge{}
	}

	out := AutoMerge{Method: a.MergeMethod, EnabledAt: a.EnabledAt.UTC()}
	if a.EnabledBy != nil {
		out.EnabledBy = a.EnabledBy.Login
	}

	return out
}

// graphQLSubIssues is an issue's sub-issue counts.
type graphQLSubIssues struct {
	Total     int `json:"total"`
	Completed int `json:"completed"`
}

// subIssues converts the counts, keeping them in bounds.
func (s graphQLSubIssues) subIssues() SubIssues {
	total := max(s.Total, 0)

	return SubIssues{Total: total, Completed: min(max(s.Completed, 0), total)}
}

// graphQLCount is a connection asked only for its size.
type graphQLCount struct {
	TotalCount int `json:"totalCount"`
}

// graphQLLabels is an item's labels.
type graphQLLabels struct {
	Nodes []*struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	} `json:"nodes"`
}

// graphQLProjects is an issue's places in projects.
type graphQLProjects struct {
	Nodes []*graphQLProjectItem `json:"nodes"`
}

// graphQLProjectItem is an issue's place in one project. A project the token cannot see
// comes back null.
type graphQLProjectItem struct {
	Project *struct {
		Title  string `json:"title"`
		URL    string `json:"url"`
		Closed bool   `json:"closed"`
	} `json:"project"`
	Status *struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	} `json:"status"`
	FieldValues struct {
		Nodes []*graphQLFieldValue `json:"nodes"`
	} `json:"fieldValues"`
}

// graphQLFieldValue is an item's value in one project field. Which value field is set
// depends on the type; the others decode to zero values.
type graphQLFieldValue struct {
	TypeName string   `json:"__typename"`
	Name     string   `json:"name"`
	Color    string   `json:"color"`
	Number   *float64 `json:"number"`
	Text     string   `json:"text"`
	Date     string   `json:"date"`
	Title    string   `json:"title"`
	Field    *struct {
		Name     string `json:"name"`
		DataType string `json:"dataType"`
	} `json:"field"`
}

// graphQLRequests is a pull request's pending review requests.
type graphQLRequests struct {
	Nodes []*struct {
		RequestedReviewer *struct {
			TypeName string `json:"__typename"`
			Login    string `json:"login"`
			Slug     string `json:"slug"`
		} `json:"requestedReviewer"`
	} `json:"nodes"`
}

// graphQLReviews is a pull request's latest review per reviewer.
type graphQLReviews struct {
	Nodes []*struct {
		State  string        `json:"state"`
		Body   string        `json:"body"`
		Author *graphQLActor `json:"author"`
	} `json:"nodes"`
}

// graphQLRollup is the head commit's combined check result.
type graphQLRollup struct {
	State    string               `json:"state"`
	Contexts graphQLContextCounts `json:"contexts"`
}

// graphQLContextCounts is how many of a rollup's check runs, and of its commit statuses, are
// in each state.
type graphQLContextCounts struct {
	CheckRunCountsByState      []graphQLStateCount `json:"checkRunCountsByState"`
	StatusContextCountsByState []graphQLStateCount `json:"statusContextCountsByState"`
}

// graphQLStateCount is how many checks are in one state.
type graphQLStateCount struct {
	State string `json:"state"`
	Count int    `json:"count"`
}

// details converts a pull request or issue node; ok is false for null and other nodes.
func (n *detailsNode) details() (id string, item ItemDetails, ok bool) {
	if n == nil || n.ID == "" {
		return "", ItemDetails{}, false
	}

	switch n.TypeName {
	case typeIssue:
		return n.ID, ItemDetails{
			Labels: n.Labels.labels(), Comments: n.Comments.TotalCount, Projects: n.ProjectItems.projects(),
			SubIssues: n.SubIssuesSummary.subIssues(), Issue: n.issueInfo(),
			ClosingPulls: n.LinkedPulls.closingPulls(), Assignees: allLogins(n.Assignees),
		}, true
	case typePullRequest:
		author := ""
		if n.Author != nil {
			author = n.Author.Login
		}

		return n.ID, ItemDetails{
			Labels:         n.Labels.labels(),
			Comments:       n.TotalCommentsCount,
			Additions:      n.Additions,
			Deletions:      n.Deletions,
			ChangedFiles:   n.ChangedFiles,
			Commits:        n.Commits.TotalCount,
			HeadOID:        n.HeadRefOID,
			BaseRef:        n.BaseRefName,
			Mergeable:      n.Mergeable,
			MergeState:     n.MergeStateStatus,
			Checks:         n.checks(),
			Reviews:        n.reviews(author),
			ReviewRequests: n.ReviewRequests.requests(),
			Assignees:      allLogins(n.Assignees),
			AutoMerge:      n.AutoMergeRequest.autoMerge(),
			ApprovingBots:  n.LatestReviews.approvingBots(),
			ReviewTexts:    n.LatestReviews.saying(),
		}, true
	default:
		return "", ItemDetails{}, false
	}
}

// labels converts the label nodes, skipping nulls and unnamed labels.
func (l graphQLLabels) labels() []Label {
	out := make([]Label, 0, len(l.Nodes))

	for _, n := range l.Nodes {
		if n != nil && n.Name != "" {
			out = append(out, Label{Name: n.Name, Color: labelColor(n.Color)})
		}
	}

	return out
}

// projects converts the project items, skipping nulls, the projects the token cannot
// see, and closed projects. It returns nil when none are left.
func (p graphQLProjects) projects() []ProjectItem {
	var out []ProjectItem

	for _, n := range p.Nodes {
		if place, ok := n.place(); ok {
			out = append(out, place)
		}
	}

	return out
}

// place converts one project item; ok is false for null, a project the token cannot see,
// and a closed project.
func (n *graphQLProjectItem) place() (ProjectItem, bool) {
	if n == nil || n.Project == nil || n.Project.Closed || n.Project.Title == "" {
		return ProjectItem{}, false
	}

	place := ProjectItem{Title: n.Project.Title, URL: n.Project.URL}
	if n.Status != nil && n.Status.Name != "" {
		place.Status, place.StatusColor = n.Status.Name, projectColor(n.Status.Color)
	}

	for _, v := range n.FieldValues.Nodes {
		if field, ok := v.field(); ok {
			place.Fields = append(place.Fields, field)
		}
	}

	return place, true
}

// Project field data types the inbox leaves out of an item's fields: the Status field,
// which it reads on its own, and the title, which the card shows already.
const (
	fieldTypeTitle        = "TITLE"
	fieldTypeSingleSelect = "SINGLE_SELECT"
	statusFieldName       = "Status"
)

// maxFieldRunes caps a text field's value, which a project lets run long.
const maxFieldRunes = 120

// field converts one field value; ok is false for a null value, one without a field or
// value, the title, the Status field, and the built-in fields this build does not read.
func (v *graphQLFieldValue) field() (ProjectField, bool) {
	if !v.kept() {
		return ProjectField{}, false
	}

	value, color := v.value()

	return ProjectField{Name: v.Field.Name, Value: value, Color: color}, value != ""
}

// kept reports whether the value is one of a field the inbox shows: one with a name, and
// neither the title nor the Status field.
func (v *graphQLFieldValue) kept() bool {
	if v == nil || v.Field == nil || v.Field.Name == "" || v.Field.DataType == fieldTypeTitle {
		return false
	}

	return v.Field.DataType != fieldTypeSingleSelect || v.Field.Name != statusFieldName
}

// value is the value as the project shows it, and a single-select option's color; both ""
// for a type this build does not read.
func (v *graphQLFieldValue) value() (value, color string) {
	switch v.TypeName {
	case "ProjectV2ItemFieldSingleSelectValue":
		return v.Name, projectColor(v.Color)
	case "ProjectV2ItemFieldNumberValue":
		if v.Number == nil {
			return "", ""
		}

		return strconv.FormatFloat(*v.Number, 'f', -1, 64), ""
	case "ProjectV2ItemFieldTextValue":
		return textutil.Truncate(strings.Join(strings.Fields(v.Text), " "), maxFieldRunes), ""
	case "ProjectV2ItemFieldDateValue":
		return fieldDate(v.Date), ""
	case "ProjectV2ItemFieldIterationValue":
		return v.Title, ""
	default:
		return "", ""
	}
}

// fieldDate writes a date field's "2026-06-27" as "Jun 27, 2026", or keeps a value it
// cannot read as it is.
func fieldDate(date string) string {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}

	return day.Format("Jan 2, 2006")
}

// projectColor turns a project option's color, such as BLUE, into "#rrggbb", or "" for
// a color this build does not know. The shades are GitHub's mid-tones, which read on a
// light and a dark background alike.
func projectColor(color string) string {
	switch color {
	case "GRAY":
		return "#8c959f"
	case "BLUE":
		return "#218bff"
	case "GREEN":
		return "#2da44e"
	case "YELLOW":
		return "#bf8700"
	case "ORANGE":
		return "#e16f24"
	case "RED":
		return "#fa4549"
	case "PINK":
		return "#e85aad"
	case "PURPLE":
		return "#a475f9"
	default:
		return ""
	}
}

// labelColor turns GitHub's "0e8a16" into "#0e8a16", or "" when it is not a color.
func labelColor(color string) string {
	if len(color) != 6 {
		return ""
	}

	for _, r := range color {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return ""
		}
	}

	return "#" + strings.ToLower(color)
}

// checks counts the rollup's check runs and statuses by outcome. A nil rollup means the
// head commit has no checks.
func (r *graphQLRollup) checks() Checks {
	if r == nil {
		return Checks{}
	}

	c := Checks{State: r.State, Rollup: r.State}

	for _, s := range r.Contexts.CheckRunCountsByState {
		c.add(checkRunOutcome(s.State), s.Count)
	}

	for _, s := range r.Contexts.StatusContextCountsByState {
		c.add(statusOutcome(s.State), s.Count)
	}

	return c
}

// count adds up how many of the rollup's check runs are in state, or, with statuses set,
// how many of its statuses are; zero for a nil rollup.
func (r *graphQLRollup) count(state string, statuses bool) int {
	if r == nil {
		return 0
	}

	counts := r.Contexts.CheckRunCountsByState
	if statuses {
		counts = r.Contexts.StatusContextCountsByState
	}

	n := 0

	for _, s := range counts {
		if s.State == state {
			n += max(s.Count, 0)
		}
	}

	return n
}

// failedRuns counts the rollup's check runs in a state that fails, canceled ones included;
// zero for a nil rollup.
func (r *graphQLRollup) failedRuns() int {
	if r == nil {
		return 0
	}

	n := 0

	for _, s := range r.Contexts.CheckRunCountsByState {
		if checkRunOutcome(s.State) == outcomeFailed {
			n += max(s.Count, 0)
		}
	}

	return n
}

// skipReplaced counts n of the rollup's failed check runs as skipped rather than failed,
// those a newer run of their workflow replaced (failuresReplaced, canceledReplaced), and
// when nothing else failed, takes the state the other checks give in place of GitHub's
// FAILURE.
func (c *Checks) skipReplaced(r *graphQLRollup, n int) {
	n = min(n, c.Failed)
	if n <= 0 {
		return
	}

	c.Failed -= n
	c.Skipped += n

	if c.State == RollupFailure && c.Failed == 0 {
		c.State = settledState(c.Pending, r.count(RollupExpected, true))
	}
}

// checks counts the head commit's checks from its rollup, the failed check runs of runs a
// newer, finished run of their workflow replaced as skipped, or else those GitHub canceled
// in runs a newer run replaced, and the workflow runs held for approval from its check
// suites, which the rollup leaves out, apart by whether GitHub takes their approval through
// its API.
func (n *detailsNode) checks() Checks {
	c := n.StatusCheckRollup.checks()

	switch r := n.StatusCheckRollup; {
	case n.HeadSuites.failuresReplaced(n.IsCrossRepository):
		c.skipReplaced(r, r.failedRuns())
	case n.HeadSuites.canceledReplaced(n.IsCrossRepository):
		c.skipReplaced(r, r.count(CheckRunCanceled, false))
	}

	c.Held = n.HeadSuites.held(n.IsCrossRepository)

	for _, r := range c.Held {
		if r.OnGitHub {
			c.AwaitingOnGitHub++
		} else {
			c.Awaiting++
		}
	}

	return c
}

// graphQLHeadSuites is the head commit's check suites, read through the pull request's last
// commit rather than its rollup, which is null while no check has run, as on a first-time
// contributor's fork whose every run waits for approval.
type graphQLHeadSuites struct {
	Nodes []*struct {
		Commit *struct {
			CheckSuites graphQLSuiteList `json:"checkSuites"`
		} `json:"commit"`
	} `json:"nodes"`
}

// graphQLSuiteList is a commit's check suites, the first page of them, and how many it has.
type graphQLSuiteList struct {
	TotalCount int             `json:"totalCount"`
	Nodes      []*graphQLSuite `json:"nodes"`
}

// list returns the last commit's check suites, or nil when there is no commit.
func (h graphQLHeadSuites) list() *graphQLSuiteList {
	for _, n := range slices.Backward(h.Nodes) {
		if n != nil && n.Commit != nil {
			return &n.Commit.CheckSuites
		}
	}

	return nil
}

// suites returns the last commit's check suites, nulls included, or nil when there is no
// commit.
func (h graphQLHeadSuites) suites() []*graphQLSuite {
	if l := h.list(); l != nil {
		return l.Nodes
	}

	return nil
}

// partial reports a last commit with more check suites than were read.
func (h graphQLHeadSuites) partial() bool {
	l := h.list()

	return l != nil && l.TotalCount > len(l.Nodes)
}

// held lists the suites whose workflow run waits for approval, each with its workflow's
// name and whether GitHub takes the approval only on its site rather than through its API,
// of a pull request from a fork or not (suiteHold), or nil when none waits.
func (h graphQLHeadSuites) held(fork bool) []HeldRun {
	var out []HeldRun

	for _, s := range h.suites() {
		switch s.hold(fork) {
		case holdApprovable:
			out = append(out, HeldRun{Workflow: s.workflowName()})
		case holdOnGitHub:
			out = append(out, HeldRun{Workflow: s.workflowName(), OnGitHub: true})
		case holdNone:
		}
	}

	return out
}

// outcome is where a check state is counted.
type outcome int

const (
	outcomePending outcome = iota
	outcomePassed
	outcomeFailed
	outcomeSkipped
)

// add counts n checks with an outcome.
func (c *Checks) add(o outcome, n int) {
	switch o {
	case outcomePassed:
		c.Passed += n
	case outcomeFailed:
		c.Failed += n
	case outcomeSkipped:
		c.Skipped += n
	case outcomePending:
		c.Pending += n
	}
}

// checkRunOutcome maps a check run's state. Neutral runs pass, as GitHub treats them;
// a state not listed is still in progress.
func checkRunOutcome(state string) outcome {
	switch state {
	case "SUCCESS", "NEUTRAL":
		return outcomePassed
	case "SKIPPED":
		return outcomeSkipped
	case RollupFailure, "TIMED_OUT", CheckRunCanceled, "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE":
		return outcomeFailed
	default:
		return outcomePending
	}
}

// statusOutcome maps a commit status's state.
func statusOutcome(state string) outcome {
	switch state {
	case "SUCCESS":
		return outcomePassed
	case "FAILURE", "ERROR":
		return outcomeFailed
	default:
		return outcomePending
	}
}

// reviews counts the pull request's reviewers: everyone with a pending request plus
// everyone whose latest review counts, the author left out (replying in a review thread
// files a review by the author). A reviewer asked again after reviewing owes a new
// review, so is not counted as having reviewed.
func (n *detailsNode) reviews(author string) Reviews {
	r := Reviews{Decision: n.ReviewDecision}
	requested := n.ReviewRequests.reviewers()
	reviewed := n.LatestReviews.reviewers(author, &r)

	r.Reviewers = len(requested)

	for key := range reviewed {
		if !requested[key] {
			r.Reviewers++
			r.Reviewed++
		}
	}

	return r
}

// requests lists who the pull request asks to review: the people and bots by login, and
// the teams by slug, each once, in GitHub's order.
func (q graphQLRequests) requests() ReviewRequests {
	out := ReviewRequests{Users: []string{}, Teams: []string{}}
	seen := make(map[string]bool, len(q.Nodes))

	for _, req := range q.Nodes {
		if req == nil || req.RequestedReviewer == nil {
			continue
		}

		who := req.RequestedReviewer

		key := reviewerKey(who.TypeName, who.Login, who.Slug)
		if key == "" || seen[key] {
			continue
		}

		seen[key] = true

		if who.TypeName == "Team" {
			out.Teams = append(out.Teams, who.Slug)
		} else {
			out.Users = append(out.Users, who.Login)
		}
	}

	return out
}

// reviewers is everyone with a pending review request, by reviewerKey.
func (q graphQLRequests) reviewers() map[string]bool {
	out := make(map[string]bool, len(q.Nodes))

	for _, req := range q.Nodes {
		if req == nil || req.RequestedReviewer == nil {
			continue
		}

		who := req.RequestedReviewer
		if key := reviewerKey(who.TypeName, who.Login, who.Slug); key != "" {
			out[key] = true
		}
	}

	return out
}

// reviewers is everyone but author whose latest review counts (approved, changes
// requested, or commented), by reviewerKey. It counts the approvals and change requests
// into r as it goes.
func (q graphQLReviews) reviewers(author string, r *Reviews) map[string]bool {
	out := make(map[string]bool, len(q.Nodes))

	for _, rev := range q.Nodes {
		if rev == nil || rev.Author == nil || rev.Author.Login == "" || strings.EqualFold(rev.Author.Login, author) {
			continue
		}

		switch rev.State {
		case reviewApproved:
			r.Approvals++
		case reviewChangesRequested:
			r.ChangesRequested++
		case reviewCommented:
		default:
			continue
		}

		out[reviewerKey("User", rev.Author.Login, "")] = true
	}

	return out
}

// approvingBots lists the bots whose latest review approves the pull request (see
// ItemDetails.ApprovingBots): by login, lower-cased, each once, in GitHub's order. A
// person whose login looks like a bot's is never one, nor a bot whose approval was
// dismissed or that only commented.
func (q graphQLReviews) approvingBots() []string {
	out := []string{}

	for _, rev := range q.Nodes {
		if rev == nil || rev.State != reviewApproved || rev.Author == nil || rev.Author.TypeName != typeBot {
			continue
		}

		if login := strings.ToLower(rev.Author.Login); login != "" && !slices.Contains(out, login) {
			out = append(out, login)
		}
	}

	return out
}

// saying counts the latest reviews that say something (see ItemDetails.ReviewTexts): any
// but a pending one whose text isn't blank, the pull request's author's own and a dismissed
// review's included, as the review sheet's conversation counts them.
func (q graphQLReviews) saying() int {
	n := 0

	for _, rev := range q.Nodes {
		if rev != nil && rev.State != ReviewStatePending && strings.TrimSpace(rev.Body) != "" {
			n++
		}
	}

	return n
}

// reviewerKey identifies a reviewer: a team by its slug, anyone else by login, ignoring
// case.
func reviewerKey(typeName, login, slug string) string {
	if typeName == "Team" {
		if slug == "" {
			return ""
		}

		return "team:" + strings.ToLower(slug)
	}

	if login == "" {
		return ""
	}

	return "user:" + strings.ToLower(login)
}
