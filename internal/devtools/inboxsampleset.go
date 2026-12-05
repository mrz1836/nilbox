package devtools

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
)

// inboxPage is the most items one of the inbox's searches returns: GitHub's page.
const inboxPage = 100

// inboxListCount is how many of the inbox's searches the samples fill: Review requested,
// the user's own pull requests, and what is assigned to them.
const inboxListCount = 3

// inboxList is one of the inbox's searches a sample item is returned by.
type inboxList int

// The inbox's searches the samples fill, in the order the inbox query asks them.
const (
	listReview inboxList = iota
	listAuthored
	listAssigned
)

// inboxBeyond is how many more items each list's search matches past a full page, so the
// window shows a list that goes on on GitHub.
func inboxBeyond() [inboxListCount]int {
	return [inboxListCount]int{37, 9, 23}
}

// splitSize splits size items across the three lists, the first ones taking one more when
// they don't divide evenly, so MaxInboxSamples fills each to its page.
func splitSize(size int) [inboxListCount]int {
	return [inboxListCount]int{(size + 2) / 3, (size + 1) / 3, size / 3}
}

// inboxSet is the sample inbox as it stands from its start: each list's items in the order
// its search returns them, how many each search matched, and every item by node ID and by
// its repository and number. Nothing in it changes once it is made, so any number of reads
// share it.
type inboxSet struct {
	start  time.Time
	viewer github.Viewer
	lists  [inboxListCount][]*inboxItem
	counts [inboxListCount]int
	byID   map[string]*inboxItem
	byRef  map[string]*inboxItem
}

// newInboxSet makes the samples of size items, their times counted back from start.
func newInboxSet(size int, start time.Time) *inboxSet {
	b := newInboxBuilder(start)
	counts := splitSize(size)

	for k := range counts[listReview] {
		b.add(listReview, b.reviewItem(k))
	}

	for k := range counts[listAuthored] {
		b.add(listAuthored, b.ownPull(k))
	}

	for k := range counts[listAssigned] {
		b.add(listAssigned, b.assignedItem(k))
	}

	b.number()
	b.link()

	return b.done()
}

// inbox is the inbox query's answer as of at.
func (s *inboxSet) inbox(at time.Time) *github.Inbox {
	return &github.Inbox{
		Viewer: s.viewer, ReviewRequested: s.search(listReview), Authored: s.search(listAuthored),
		Assigned: s.search(listAssigned), Reviewed: github.SearchResult{Items: []github.Item{}},
		RateLimit: sampleRate(at, 1), OAuthScopes: sampleScopes,
	}
}

// search is one list's search: its items, each a copy, and how many it matched.
func (s *inboxSet) search(list inboxList) github.SearchResult {
	items := make([]github.Item, 0, len(s.lists[list]))
	for _, it := range s.lists[list] {
		items = append(items, it.item)
	}

	return github.SearchResult{IssueCount: s.counts[list], Items: items}
}

// detailsInto adds the details of each of ids the samples hold to into, as of at, with what
// opts asks for.
func (s *inboxSet) detailsInto(into map[string]github.ItemDetails, ids []string, at time.Time, opts github.DetailOptions) {
	for _, id := range ids {
		if it, ok := s.byID[id]; ok {
			into[id] = s.details(it, at, opts)
		}
	}
}

// details are the details of it as of at, a copy of its own: its checks as they stand
// then, its merge state with them, an issue's projects when opts asks for them, and its
// repository when opts asks for that.
func (s *inboxSet) details(it *inboxItem, at time.Time, opts github.DetailOptions) github.ItemDetails {
	d := cloneDetails(it.details)

	if it.item.IsPR {
		d.Checks = it.checks.counts(at, it.head)
		d.MergeState = it.mergeState(d.Checks.State)
	}

	if opts.Projects && len(it.projects) > 0 {
		d.Projects = cloneProjects(it.projects)
	}

	if opts.Repository {
		d.Repo = &github.DetailsRepo{Owner: it.item.RepoOwner, Name: it.item.RepoName, Repo: it.item.Repo}
	}

	return d
}

// update is it read by its node ID as of at, as FetchItem and FetchItems answer: found,
// with its head commit, and its details with what opts asks for.
func (s *inboxSet) update(it *inboxItem, at time.Time, opts github.DetailOptions) github.ItemUpdate {
	read := it.item
	if read.IsPR {
		read.HeadOID = it.head
	}

	return github.ItemUpdate{Found: true, Item: read, Details: s.details(it, at, opts), RateLimit: sampleRate(at, 1)}
}

// pull is the sample pull request ref names, or GitHub's 404 for anything else.
func (s *inboxSet) pull(ref item.Ref) (*inboxItem, error) {
	it, ok := s.byRef[ref.Key()]
	if !ok || !it.item.IsPR {
		return nil, &github.StatusError{StatusCode: 404, Message: "Not Found"}
	}

	return it, nil
}

// inboxItem is one pull request or issue of the samples: the item as the searches return
// it; its details as they stand at the start, but for a pull request's checks, which run
// on a schedule, and its merge state, which goes with them; the projects an issue is in; a
// pull request's head commit, changed files, and the repository its branch is in.
type inboxItem struct {
	item     github.Item
	details  github.ItemDetails
	projects []github.ProjectItem
	head     string
	checks   checkPlan
	files    filePlan
	headRepo string
	canPush  bool
	behind   bool

	// repo is its repository; opened is how long before the start it was opened, which
	// orders its repository's numbers, and seq the order it was made in, which breaks a tie.
	repo   *inboxRepo
	opened time.Duration
	seq    int

	// wantsFix asks for an issue a pull request that closes it, and wantsParent for an epic
	// over it; both are filled in once every item has its number.
	wantsFix    bool
	wantsParent bool
}

// mergeState is a pull request's merge state while its checks' state is checks: DIRTY with
// conflicts, DRAFT, BEHIND its base, BLOCKED while it waits on a review or its checks,
// UNSTABLE with checks failing, and CLEAN when it can merge.
func (it *inboxItem) mergeState(checks string) string {
	decision := it.details.Reviews.Decision

	switch {
	case it.details.Mergeable == "CONFLICTING":
		return "DIRTY"
	case it.item.IsDraft:
		return "DRAFT"
	case it.behind:
		return "BEHIND"
	case decision == "REVIEW_REQUIRED" || decision == "CHANGES_REQUESTED" || checks == "PENDING":
		return "BLOCKED"
	case checks == "FAILURE":
		return "UNSTABLE"
	default:
		return "CLEAN"
	}
}

// setNumber gives it its number, and its address on GitHub with it.
func (it *inboxItem) setNumber(n int) {
	it.item.Number = n

	page := "/issues/"
	if it.item.IsPR {
		page = "/pull/"
	}

	it.item.URL = it.repo.url() + page + strconv.Itoa(n)
}

// commitAuthors are a pull request's newest commits, oldest first, up to
// github.RecentCommitsMax, the last at its head, each its author's.
func (it *inboxItem) commitAuthors() []github.CommitAuthor {
	n := min(max(it.details.Commits, 1), github.RecentCommitsMax)
	out := make([]github.CommitAuthor, 0, n)

	for j := range n {
		oid := it.head
		if j < n-1 {
			oid = sampleSHA(it.item.NodeID, "earlier", strconv.Itoa(j))
		}

		out = append(out, github.CommitAuthor{OID: oid, Login: it.item.AuthorLogin})
	}

	return out
}

// inboxRepo is one of the samples' repositories: its name, what the inbox query reads of
// it, its area, the language its files and checks are in, whether it is public and runs
// checks, its epic's number, and the number the next item opened in it takes. Its pull
// requests and issues take their area's titles in turn, from offset on, so no two of its
// items are called the same while the area has titles left.
type inboxRepo struct {
	name   repo.Name
	repo   github.Repository
	area   string
	lang   string
	public bool
	noCI   bool
	epic   int
	next   int
	offset int
	pulls  int
	issues int
}

// url is the repository's page on GitHub.
func (r *inboxRepo) url() string {
	return "https://github.com/" + r.name.String()
}

// pullTitle is what the repository's next pull request is called.
func (r *inboxRepo) pullTitle() string {
	r.pulls++

	return pick(pullTitles(r.area), r.offset+r.pulls)
}

// issueTitle is what the repository's next issue is called.
func (r *inboxRepo) issueTitle() string {
	r.issues++

	return pick(issueTitles(r.area), r.offset+r.issues)
}

// take is the next number of the repository, leaving a gap now and then where something
// else was opened, as seq picks.
func (r *inboxRepo) take(seq int) int {
	n := r.next
	r.next += 1 + (seq*7)%4

	return n
}

// inboxBuilder makes the samples: the repositories, the items of each list as it adds them,
// and the order they were made in.
type inboxBuilder struct {
	start  time.Time
	repos  []*inboxRepo
	lists  [inboxListCount][]*inboxItem
	all    []*inboxItem
	labels map[string]string
	seq    int
}

// newInboxBuilder returns a builder of samples whose times count back from start.
func newInboxBuilder(start time.Time) *inboxBuilder {
	specs := inboxRepoSpecs()
	repos := make([]*inboxRepo, 0, len(specs))

	for i, spec := range specs {
		repos = append(repos, newInboxRepo(i, spec, start))
	}

	return &inboxBuilder{start: start, repos: repos, labels: inboxLabelColors()}
}

// add adds it to list, after the items already there.
func (b *inboxBuilder) add(list inboxList, it *inboxItem) {
	b.lists[list] = append(b.lists[list], it)
	b.all = append(b.all, it)
}

// number gives each item its number: a repository's items count up from its first number
// in the order they were opened.
func (b *inboxBuilder) number() {
	opened := slices.Clone(b.all)
	slices.SortStableFunc(opened, func(x, y *inboxItem) int {
		return cmp.Or(cmp.Compare(y.opened, x.opened), cmp.Compare(x.seq, y.seq))
	})

	for _, it := range opened {
		it.setNumber(it.repo.take(it.seq))
	}
}

// link fills in what the issues name once every item has its number: a pull request that
// closes one, the user's own when one is open in its repository and closes no other, and
// another's otherwise; and an epic over one, its repository's.
func (b *inboxBuilder) link() {
	used := map[*inboxItem]bool{}

	for _, it := range b.lists[listAssigned] {
		if it.wantsFix {
			it.details.ClosingPulls = []github.ClosingPull{b.closingPull(it, used)}
		}

		if it.wantsParent {
			r := it.repo
			it.details.Issue.Parent = &github.ItemRef{
				Repo: r.name.String(), Number: r.epic, Title: "Epic: " + r.name.Repo + " reliability work",
				URL: r.url() + "/issues/" + strconv.Itoa(r.epic), State: github.StateOpen,
			}
		}
	}
}

// closingPull is the pull request that closes issue: the user's own open one in its
// repository that closes nothing else yet (marked in used), or else a teammate's that the
// inbox doesn't list, with a number of its own.
func (b *inboxBuilder) closingPull(issue *inboxItem, used map[*inboxItem]bool) github.ClosingPull {
	for _, pr := range b.lists[listAuthored] {
		if pr.repo == issue.repo && !used[pr] {
			used[pr] = true

			return github.ClosingPull{
				Repo: pr.repo.name.String(), Number: pr.item.Number, Title: pr.item.Title, URL: pr.item.URL,
				IsDraft: pr.item.IsDraft, AuthorLogin: pr.item.AuthorLogin, AuthorType: pr.item.AuthorType,
				AuthorAssociation: pr.item.AuthorAssociation,
			}
		}
	}

	mates := inboxTeammates()
	mate := mates[issue.seq%len(mates)]
	n := issue.repo.take(issue.seq)

	return github.ClosingPull{
		Repo: issue.repo.name.String(), Number: n, Title: issue.item.Title, URL: issue.repo.url() + "/pull/" + strconv.Itoa(n),
		IsDraft: issue.seq%2 == 0, AuthorLogin: mate.login, AuthorType: mate.typ, AuthorAssociation: mate.association(issue.repo),
	}
}

// done is the samples as made, each list's search counting more beyond a full page.
func (b *inboxBuilder) done() *inboxSet {
	s := &inboxSet{
		start: b.start, viewer: inboxViewer(), lists: b.lists,
		byID: make(map[string]*inboxItem, len(b.all)), byRef: make(map[string]*inboxItem, len(b.all)),
	}

	beyond := inboxBeyond()

	for list, items := range b.lists {
		s.counts[list] = len(items)
		if len(items) == inboxPage {
			s.counts[list] += beyond[list]
		}
	}

	for _, it := range b.all {
		s.byID[it.item.NodeID] = it
		s.byRef[it.item.Ref().Key()] = it
	}

	return s
}

// ago is d before the start, to the second.
func (b *inboxBuilder) ago(d time.Duration) time.Time {
	return b.start.Add(-d).Truncate(time.Second)
}

// newItem starts a sample item of r opened by author, related to r as assoc: a pull
// request when pr is set, titled title, last updated updated before the start and opened
// lived before that. Its number comes once every item is made (number).
func (b *inboxBuilder) newItem(
	r *inboxRepo, pr bool, title string, author inboxAuthor, assoc string, updated, lived time.Duration,
) *inboxItem {
	b.seq++

	prefix := "I_sample"
	if pr {
		prefix = "PR_sample"
	}

	return &inboxItem{
		item: github.Item{
			IsPR: pr, NodeID: fmt.Sprintf("%s%04d", prefix, b.seq), Title: title,
			CreatedAt: b.ago(updated + lived), UpdatedAt: b.ago(updated), State: github.StateOpen,
			AuthorLogin: author.login, AuthorType: author.typ, AuthorAvatarURL: author.avatar,
			AuthorAssociation: assoc, RepoOwner: r.name.Owner, RepoName: r.name.Repo, Repo: r.repo,
		},
		repo: r, opened: updated + lived, seq: b.seq,
	}
}

// label is the label named name, in its color.
func (b *inboxBuilder) label(name string) github.Label {
	return github.Label{Name: name, Color: b.labels[name]}
}

// labelsOf are the labels named names, in order.
func (b *inboxBuilder) labelsOf(names ...string) []github.Label {
	out := make([]github.Label, 0, len(names))
	for _, name := range names {
		out = append(out, b.label(name))
	}

	return out
}

// repoNamed is the samples' repository named name, of either owner.
func (b *inboxBuilder) repoNamed(name string) *inboxRepo {
	for _, r := range b.repos {
		if r.name.Repo == name {
			return r
		}
	}

	return b.repos[0]
}

// publicRepos are the samples' public repositories, of either owner: those anyone can open
// a pull request on from a fork.
func (b *inboxBuilder) publicRepos() []*inboxRepo {
	return slices.DeleteFunc(slices.Clone(b.repos), func(r *inboxRepo) bool { return !r.public })
}

// sampleSHA is a commit SHA of the samples' own making: forty hex digits of the hash of
// parts, the same each time.
func sampleSHA(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))

	return hex.EncodeToString(sum[:])[:40]
}

// cloneDetails is a copy of d that shares nothing with it.
func cloneDetails(d github.ItemDetails) github.ItemDetails {
	d.Labels = slices.Clone(d.Labels)
	d.ReviewRequests.Users = slices.Clone(d.ReviewRequests.Users)
	d.ReviewRequests.Teams = slices.Clone(d.ReviewRequests.Teams)
	d.Assignees = slices.Clone(d.Assignees)
	d.ApprovingBots = slices.Clone(d.ApprovingBots)
	d.ClosingPulls = slices.Clone(d.ClosingPulls)
	d.Checks.Held = slices.Clone(d.Checks.Held)
	d.Projects = cloneProjects(d.Projects)
	d.Issue.Fields = slices.Clone(d.Issue.Fields)

	if m := d.Issue.Milestone; m != nil {
		d.Issue.Milestone = new(*m)
	}

	if p := d.Issue.Parent; p != nil {
		d.Issue.Parent = new(*p)
	}

	return d
}

// cloneProjects is a copy of projects that shares nothing with it, nil for nil.
func cloneProjects(projects []github.ProjectItem) []github.ProjectItem {
	out := slices.Clone(projects)
	for i := range out {
		out[i].Fields = slices.Clone(out[i].Fields)
	}

	return out
}
