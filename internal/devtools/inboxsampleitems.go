package devtools

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
)

// The sample items, list by list. What each one is comes from its list and its place in
// it (k), so the same size always makes the same samples, and the variety is spread
// through each list rather than bunched at its start.

// listPlace is an item's list and its place in it.
type listPlace struct {
	list inboxList
	k    int
}

// pendingPulls are the pull requests whose checks still run when the samples start, in
// the order they settle, pendingStep apart.
func pendingPulls() []listPlace {
	return []listPlace{{listAuthored, 0}, {listReview, 0}, {listAuthored, 1}, {listReview, 1}, {listAuthored, 3}}
}

// pendingAt is where the k-th item of list is among pendingPulls, -1 for one whose checks
// settled before the start.
func pendingAt(list inboxList, k int) int {
	return slices.Index(pendingPulls(), listPlace{list: list, k: k})
}

// hugeReview is the place in Review requested of the pull request that regenerates a
// client: thousands of files, more than GitHub lists.
const hugeReview = 8

// updatedAgo is how long before the start the k-th item of list was last updated: minutes
// for the first, and two or three months for the last of a full page.
func updatedAgo(list inboxList, k int) time.Duration {
	first, growth := [inboxListCount]int{3, 5, 20}, [inboxListCount]int{9, 11, 13}

	return time.Duration(first[list]+k*k*growth[list]) * time.Minute
}

// livedFor is how long an item was open before its last update, as k picks: from half an
// hour to twelve days.
func livedFor(k int) time.Duration {
	return time.Duration(25+(k*389)%(12*24*60)) * time.Minute
}

// pullShape is what makes a sample pull request what it is, beyond its item: its branch and
// the fork it is in, its size, labels, comments, and commits, who it asks to review and how
// its reviews stand, who it is assigned to, where it stands against its base, who turned on
// its auto-merge, how its checks run, and the files it changes first, sensitive ones
// among them.
type pullShape struct {
	branch      string
	fork        string
	size        prSize
	labels      []github.Label
	comments    int
	commits     int
	asks        github.ReviewRequests
	reviews     github.Reviews
	assignees   []string
	draft       bool
	conflicting bool
	behind      bool
	autoMerge   string
	failing     bool
	held        bool
	pending     int
	sensitive   []string
	huge        bool
}

// reviewItem is the k-th pull request of Review requested: mostly the team's, one in five
// from outside on a fork, now and then a bot's, and one that changes thousands of files.
func (b *inboxBuilder) reviewItem(k int) *inboxItem {
	switch {
	case k%5 == 2:
		return b.outsidePull(k)
	case k%12 == 7 || k%12 == 11:
		return b.botPull(k)
	case k%17 == 13:
		return b.syncPull(k)
	case k == hugeReview:
		return b.hugePull(k)
	default:
		return b.teamPull(k)
	}
}

// teamPull is the k-th pull request of Review requested when one of the team opened it.
func (b *inboxBuilder) teamPull(k int) *inboxItem {
	mates, r := inboxTeammates(), b.teamRepo(k)
	author, title := mates[(k*4)%len(mates)], r.pullTitle()
	it := b.newItem(r, true, title, author, author.association(r), updatedAgo(listReview, k), livedFor(k))
	asks := reviewAsks(k)

	assignees := []string{}
	if k%3 == 1 {
		assignees = append(assignees, author.login)
	}

	b.finishPull(it, pullShape{
		branch: branchOf(title), size: sizeOf(k), labels: b.pullLabels(title, k), comments: (k*7 + 2) % 17,
		commits: 1 + (k*5)%12, asks: asks, reviews: reviewsOf(k, asks, r), assignees: assignees,
		draft: k%23 == 22, conflicting: k%13 == 4, behind: k%8 == 3, failing: k%6 == 5,
		pending: pendingAt(listReview, k), sensitive: collaboratorFiles(k, author),
	})

	return it
}

// outsidePull is the k-th pull request of Review requested when someone from outside opened
// it, from a fork of a public repository: most change workflows, agent instructions, or
// build files, which the inbox flags, and a first-timer's waits for a maintainer to approve
// its workflow runs.
func (b *inboxBuilder) outsidePull(k int) *inboxItem {
	o := k / 5
	outsiders, public := inboxOutsiders(), b.publicRepos()
	author, title, r := outsiders[o%len(outsiders)], pick(forkTitles(), o), public[spread(o, len(public))]
	assoc := outsideAssociation(o)
	it := b.newItem(r, true, title, author, assoc, updatedAgo(listReview, k), livedFor(k))
	asks := github.ReviewRequests{Users: []string{sampleUser}, Teams: []string{}}

	b.finishPull(it, pullShape{
		branch: forkBranch(o, title), fork: author.login, size: sizeOf(o * 2), labels: b.outsideLabels(o),
		comments: o % 5, commits: 1 + o%3, asks: asks, reviews: reviewsOf(k, asks, r), assignees: []string{},
		conflicting: o%7 == 5, failing: o%4 == 2, held: assoc == "FIRST_TIME_CONTRIBUTOR", pending: -1,
		sensitive: outsideFiles(o),
	})

	return it
}

// botPull is the k-th pull request of Review requested when Dependabot or Renovate opened
// it: an update of a dependency of its repository's.
func (b *inboxBuilder) botPull(k int) *inboxItem {
	bot := inboxBot(botDependabot, 1001)
	if k%12 == 11 {
		bot = inboxBot(botRenovate, 1002)
	}

	r := b.teamRepo(k)
	bump := bumpOf(bot.login, r.lang, k)
	it := b.newItem(r, true, bump.title, bot, bot.association(r), updatedAgo(listReview, k), livedFor(k))

	asks := github.ReviewRequests{Users: []string{sampleUser}, Teams: []string{}}
	if k%2 == 0 {
		asks.Teams = append(asks.Teams, "platform")
	}

	autoMerge := ""
	if k%24 == 19 && r.repo.AutoMergeAllowed {
		autoMerge = inboxTeammates()[k%9].login
	}

	b.finishPull(it, pullShape{
		branch: bump.branch, size: prSize{additions: 12 + k%40, deletions: 9 + k%30, files: len(bump.files)},
		labels: b.labelsOf("dependencies", bump.label), commits: 1, asks: asks, reviews: reviewsOf(k, asks, r),
		assignees: []string{}, autoMerge: autoMerge, failing: k%3 == 0, pending: -1, sensitive: bump.files,
	})

	return it
}

// syncPull is the k-th pull request of Review requested when the workflow sync bot opened
// it: shared CI workflows and agent instructions, which the inbox flags, from a bot it
// doesn't trust.
func (b *inboxBuilder) syncPull(k int) *inboxItem {
	syncs := []struct {
		title string
		files []string
	}{
		{"Sync shared CI workflows", []string{".github/workflows/ci.yml", ".github/workflows/release.yml"}},
		{"Sync agent instructions and editor settings", []string{"AGENTS.md", "CLAUDE.md", ".vscode/settings.json"}},
		{"Sync the release workflow and lint settings", []string{".github/workflows/release.yml", ".goreleaser.yml"}},
	}

	bot, synced, r := inboxBot(botSync, 1003), syncs[(k/17)%len(syncs)], b.teamRepo(k)
	it := b.newItem(r, true, synced.title, bot, bot.association(r), updatedAgo(listReview, k), livedFor(k))
	asks := github.ReviewRequests{Users: []string{sampleUser}, Teams: []string{"platform"}}

	b.finishPull(it, pullShape{
		branch: "workflow-sync/" + slug(synced.title),
		size:   prSize{additions: 40 + k%25, deletions: 18 + k%10, files: len(synced.files) + 1},
		labels: b.labelsOf("ci"), commits: 1, asks: asks, reviews: reviewsOf(k, asks, r), assignees: []string{},
		pending: -1, sensitive: synced.files,
	})

	return it
}

// hugePull is the pull request of Review requested that regenerates the Go SDK's client
// from a new API spec: thousands of files, more than GitHub lists, from a collaborator,
// so its file check reads only some of them.
func (b *inboxBuilder) hugePull(k int) *inboxItem {
	author, r := collaborator("sea-turtle"), b.repoNamed("sdk-go")
	title := "Regenerate the API client from the new OpenAPI spec"
	it := b.newItem(r, true, title, author, author.association(r), updatedAgo(listReview, k), livedFor(k))
	asks := github.ReviewRequests{Users: []string{sampleUser}, Teams: []string{"platform"}}

	b.finishPull(it, pullShape{
		branch: "chore/regenerate-client", size: prSize{additions: 118_406, deletions: 2_957, files: 3_214},
		labels: b.labelsOf("breaking-change"), comments: 6, commits: 3, asks: asks, reviews: reviewsOf(k, asks, r),
		assignees: []string{author.login}, pending: -1, huge: true,
	})

	return it
}

// ownPull is the k-th of the user's own pull requests: drafts, conflicts, approvals,
// changes asked for, failing checks, and auto-merge, on pull requests still waiting for
// their checks or a review, among them.
func (b *inboxBuilder) ownPull(k int) *inboxItem {
	viewer, r := person(sampleUser), b.repos[(k*5+1)%len(b.repos)]
	title := r.pullTitle()
	it := b.newItem(r, true, title, viewer, viewer.association(r), updatedAgo(listAuthored, k), livedFor(k+1))
	draft := k%6 == 5
	asks := ownAsks(k, draft)

	autoMerge := ""
	if !draft && (k == 0 || k%9 == 4) && r.repo.AutoMergeAllowed {
		autoMerge = sampleUser
	}

	b.finishPull(it, pullShape{
		branch: branchOf(title), size: sizeOf(k + 2), labels: b.pullLabels(title, k+1), comments: (k*5 + 1) % 13,
		commits: 1 + (k*3)%9, asks: asks, reviews: ownReviews(k, draft, asks, r), assignees: []string{},
		draft: draft, conflicting: k%7 == 3, behind: k%8 == 6, autoMerge: autoMerge, failing: k%4 == 2,
		pending: pendingAt(listAuthored, k),
	})

	return it
}

// assignedItem is the k-th item assigned to the user: mostly issues, and one in eight a
// pull request.
func (b *inboxBuilder) assignedItem(k int) *inboxItem {
	if k%8 == 5 {
		return b.assignedPull(k)
	}

	return b.assignedIssue(k)
}

// assignedPull is the k-th item assigned to the user when it is a pull request: one of the
// team's, for the user to see through, that asks others to review it.
func (b *inboxBuilder) assignedPull(k int) *inboxItem {
	mates, r := inboxTeammates(), b.teamRepo(k+5)
	author, other := mates[(k*2+1)%len(mates)], mates[(k*2+2)%len(mates)]
	title := r.pullTitle()
	it := b.newItem(r, true, title, author, author.association(r), updatedAgo(listAssigned, k), livedFor(k+2))
	asks := github.ReviewRequests{Users: []string{other.login}, Teams: []string{}}

	b.finishPull(it, pullShape{
		branch: branchOf(title), size: sizeOf(k + 4), labels: b.pullLabels(title, k+2), comments: (k * 3) % 11,
		commits: 2 + k%6, asks: asks, reviews: reviewsOf(k, asks, r), assignees: []string{sampleUser},
		failing: k%3 == 2, pending: -1, sensitive: collaboratorFiles(k, author),
	})

	return it
}

// assignedIssue is the k-th item assigned to the user when it is an issue: the team's, the
// user's own, a user's report on a public repository, and Renovate's dashboard.
func (b *inboxBuilder) assignedIssue(k int) *inboxItem {
	author, r, assoc := b.issueAuthor(k)

	if author.login == botRenovate {
		it := b.newItem(r, false, "Dependency Dashboard", author, assoc, updatedAgo(listAssigned, k), livedFor(k+3))
		it.details = github.ItemDetails{Labels: []github.Label{}, Assignees: []string{sampleUser}}

		return it
	}

	it := b.newItem(r, false, r.issueTitle(), author, assoc, updatedAgo(listAssigned, k), livedFor(k+3))
	b.finishIssue(it, k)

	return it
}

// issueAuthor is who opened the k-th issue assigned to the user, where, and how GitHub
// relates them to it.
func (b *inboxBuilder) issueAuthor(k int) (inboxAuthor, *inboxRepo, string) {
	switch {
	case k == 4:
		bot, r := inboxBot(botRenovate, 1002), b.repoNamed("web-app")

		return bot, r, bot.association(r)
	case k%6 == 0:
		viewer, r := person(sampleUser), b.repos[(k*5)%len(b.repos)]

		return viewer, r, viewer.association(r)
	case k%7 == 3:
		public := b.publicRepos()

		return inboxOutsiders()[k%3], public[spread(k, len(public))], "NONE"
	default:
		mate, r := inboxTeammates()[(k*5+2)%9], b.teamRepo(k*3+2)

		return mate, r, mate.association(r)
	}
}

// finishPull makes it the pull request shape says, on its own head commit.
func (b *inboxBuilder) finishPull(it *inboxItem, shape pullShape) {
	r := it.repo
	it.item.HeadRef, it.item.IsDraft, it.item.IsCrossRepository = shape.branch, shape.draft, shape.fork != ""
	it.head, it.behind, it.headRepo = sampleSHA(it.item.NodeID, "head"), shape.behind, r.name.String()

	if shape.fork != "" {
		it.headRepo, it.canPush = shape.fork+"/"+r.name.Repo, it.seq%3 != 0
	}

	mergeable := "MERGEABLE"
	if shape.conflicting {
		mergeable = "CONFLICTING"
	}

	if shape.pending >= 0 {
		shape.failing = shape.pending == pendingFails
	}

	files := max(shape.size.files, len(shape.sensitive))

	it.details = github.ItemDetails{
		Labels: nonNil(shape.labels), Comments: shape.comments, Additions: shape.size.additions,
		Deletions: shape.size.deletions, ChangedFiles: files, Commits: shape.commits, HeadOID: it.head,
		BaseRef: r.repo.DefaultBranch, Mergeable: mergeable, Reviews: shape.reviews,
		ReviewRequests: github.ReviewRequests{Users: nonNil(shape.asks.Users), Teams: nonNil(shape.asks.Teams)},
		Assignees:      nonNil(shape.assignees), AutoMerge: autoMergeOf(it, shape.autoMerge), ApprovingBots: []string{},
		ReviewTexts: min(shape.reviews.Approvals+shape.reviews.ChangesRequested, 2),
	}

	it.checks = b.planChecks(it, shape)
	it.files = filePlan{total: files, sensitive: shape.sensitive, lang: r.lang, seed: it.seq, huge: shape.huge}
}

// finishIssue makes it the k-th issue assigned to the user: its labels, comments, and
// assignees, its sub-issues and how it is planned, the projects it is in, and whether a
// pull request closes it and an epic is over it, which come once it has its number.
func (b *inboxBuilder) finishIssue(it *inboxItem, k int) {
	assignees := []string{sampleUser}
	if k%5 == 3 {
		assignees = append(assignees, inboxTeammates()[k%9].login)
	}

	it.details = github.ItemDetails{
		Labels: b.issueLabels(k), Comments: (k*5 + 1) % 14, Assignees: assignees, SubIssues: subIssuesOf(k),
		Issue: b.issueInfo(it.repo, k),
	}

	it.projects = b.projectsOf(it.repo, k)
	it.wantsFix, it.wantsParent = k%5 == 2, k%6 == 3 && it.repo.name.Owner == sampleOrg
}

// teamRepo is the repository the team's k-th item is in: acme-org's, and one in nine the
// user's own, where the team are collaborators.
func (b *inboxBuilder) teamRepo(k int) *inboxRepo {
	if k%9 == 8 {
		own := b.reposOf(sampleUser)

		return own[(k/9)%len(own)]
	}

	org := b.reposOf(sampleOrg)

	return org[spread(k, len(org))]
}

// spread is where among n the k-th pick lands: a stride prime to the length of every table
// the samples pick from, so the picks visit each place before any twice.
func spread(k, n int) int {
	return (k*37 + 3) % n
}

// reposOf is the samples' repositories owner owns.
func (b *inboxBuilder) reposOf(owner string) []*inboxRepo {
	return slices.DeleteFunc(slices.Clone(b.repos), func(r *inboxRepo) bool { return r.name.Owner != owner })
}

// pullLabels are the labels of a pull request titled title: its kind's, and now and then
// its priority, a breaking change, or performance, as k picks.
func (b *inboxBuilder) pullLabels(title string, k int) []github.Label {
	names := make([]string, 0, 2)
	if label := kindLabel(titleKind(title)); label != "" {
		names = append(names, label)
	}

	switch {
	case k%4 == 0:
		names = append(names, "priority: high")
	case k%6 == 3:
		names = append(names, "breaking-change")
	case k%7 == 5:
		names = append(names, "performance")
	}

	return b.labelsOf(names...)
}

// outsideLabels are the labels the o-th outside pull request carries: community, and now
// and then needs-triage.
func (b *inboxBuilder) outsideLabels(o int) []github.Label {
	if o%2 == 0 {
		return b.labelsOf("community", "needs-triage")
	}

	return b.labelsOf("community")
}

// issueLabels are the labels of the k-th issue assigned to the user: its kind, its
// priority now and then, and now and then a call for help or a security one.
func (b *inboxBuilder) issueLabels(k int) []github.Label {
	kinds := []string{"bug", "enhancement", "bug", "documentation", "tech-debt", "bug", "enhancement"}
	names := []string{kinds[k%len(kinds)]}

	switch k % 5 {
	case 1:
		names = append(names, "priority: high")
	case 3:
		names = append(names, "priority: low")
	}

	switch {
	case k%9 == 2:
		names = append(names, "good first issue")
	case k%11 == 7:
		names = append(names, "help wanted", "needs-triage")
	case k%13 == 10:
		names = append(names, "security")
	}

	return b.labelsOf(names...)
}

// issueInfo is how the k-th issue assigned to the user, of r, is planned: on acme-org's,
// its type, now and then its priority and effort, a milestone, and the issues it blocks or
// is blocked by; on the user's own, none of it, as only an organization has issue types and
// fields.
func (b *inboxBuilder) issueInfo(r *inboxRepo, k int) github.IssueInfo {
	var info github.IssueInfo

	if r.name.Owner != sampleOrg {
		return info
	}

	types := []github.IssueType{{Name: "Bug", Color: "#fa4549"}, {Name: "Feature", Color: "#218bff"}, {Name: "Task", Color: "#bf8700"}}
	info.Type = types[k%len(types)]

	if k%5 == 0 {
		info.Fields = []github.IssueField{{Name: "Priority", Value: "P1", Color: "#e16f24"}, {Name: "Effort", Value: strconv.Itoa(1 + k%8)}}
	}

	if k%4 == 1 {
		info.Milestone = b.milestone(r, k)
	}

	info.BlockedBy, info.Blocking = boolInt(k%9 == 7), 2*boolInt(k%11 == 2)

	return info
}

// milestone is the milestone of r the k-th issue assigned to the user is in: one due soon,
// one further off, and one overdue.
func (b *inboxBuilder) milestone(r *inboxRepo, k int) *github.Milestone {
	plans := []struct {
		title    string
		days     int
		progress float64
	}{{"v2.4", 9, 62.5}, {"v3.0", 23, 18.75}, {"December release", -2, 90}}

	i := (k / 4) % len(plans)
	due := b.start.AddDate(0, 0, plans[i].days)

	return &github.Milestone{
		Title: plans[i].title, URL: r.url() + "/milestone/" + strconv.Itoa(3+i), State: github.StateOpen,
		DueOn: time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, time.UTC), Progress: plans[i].progress,
	}
}

// projectsOf are the projects the k-th issue assigned to the user, of r, is in: acme-org's
// roadmap, and the bug triage board now and then, for one of acme-org's, and the user's
// own backlog for one of theirs; a third are in none.
func (b *inboxBuilder) projectsOf(r *inboxRepo, k int) []github.ProjectItem {
	switch {
	case k%3 == 2:
		return nil
	case r.name.Owner == sampleUser:
		return []github.ProjectItem{backlogItem(k)}
	case k%7 == 0:
		return []github.ProjectItem{b.roadmapItem(k), triageItem(k)}
	default:
		return []github.ProjectItem{b.roadmapItem(k)}
	}
}

// roadmapItem is the k-th issue's place on acme-org's roadmap: its status, priority, size,
// iteration, and target date.
func (b *inboxBuilder) roadmapItem(k int) github.ProjectItem {
	statuses := [][2]string{{"Todo", "#8c959f"}, {"In Progress", "#bf8700"}, {"In Review", "#a475f9"}, {"Blocked", "#fa4549"}, {"Ready", "#218bff"}}
	priorities := [][2]string{{"P0", "#fa4549"}, {"P1", "#e16f24"}, {"P2", "#bf8700"}, {"P3", "#8c959f"}}
	sizes := []string{"XS", "S", "M", "L", "XL"}
	status, priority := statuses[k%len(statuses)], priorities[(k/2)%len(priorities)]

	return github.ProjectItem{
		Title: "Platform roadmap", URL: "https://github.com/orgs/" + sampleOrg + "/projects/7",
		Status: status[0], StatusColor: status[1],
		Fields: []github.ProjectField{
			{Name: "Priority", Value: priority[0], Color: priority[1]},
			{Name: "Size", Value: sizes[k%len(sizes)], Color: "#218bff"},
			{Name: "Iteration", Value: "Sprint " + strconv.Itoa(41+k%3)},
			{Name: "Target date", Value: b.start.AddDate(0, 0, 7+k%30).Format("Jan 2, 2006")},
		},
	}
}

// triageItem is the k-th issue's place on acme-org's bug triage board.
func triageItem(k int) github.ProjectItem {
	status, color := "Needs triage", "#e16f24"
	if k%2 == 0 {
		status, color = "Triaged", "#2da44e"
	}

	return github.ProjectItem{
		Title: "Bug triage", URL: "https://github.com/orgs/" + sampleOrg + "/projects/3", Status: status,
		StatusColor: color, Fields: []github.ProjectField{{Name: "Severity", Value: "High", Color: "#fa4549"}},
	}
}

// backlogItem is the k-th issue's place on the user's own backlog.
func backlogItem(k int) github.ProjectItem {
	statuses := [][2]string{{"Next", "#218bff"}, {"Doing", "#bf8700"}, {"Someday", "#8c959f"}}
	status := statuses[k%len(statuses)]

	return github.ProjectItem{
		Title: "Personal backlog", URL: "https://github.com/users/" + sampleUser + "/projects/1",
		Status: status[0], StatusColor: status[1],
	}
}

// subIssuesOf is how many sub-issues the k-th issue assigned to the user has, and how many
// of them are done: one in four has some.
func subIssuesOf(k int) github.SubIssues {
	if k%4 != 0 {
		return github.SubIssues{}
	}

	return github.SubIssues{Total: 2 + k%5, Completed: k % 3}
}

// reviewAsks is who the k-th pull request of Review requested asks to review: the user by
// name, now and then with another of the team or a team, or, one in eight, only a team the
// user is on.
func reviewAsks(k int) github.ReviewRequests {
	teams := inboxTeams()
	if k%8 == 6 {
		return github.ReviewRequests{Users: []string{}, Teams: []string{teams[k%len(teams)]}}
	}

	asks := github.ReviewRequests{Users: []string{sampleUser}, Teams: []string{}}

	if k%3 == 0 {
		mates := inboxTeammates()
		asks.Users = append(asks.Users, mates[(k*4+1)%len(mates)].login)
	}

	if k%5 == 4 {
		asks.Teams = append(asks.Teams, teams[(k/5)%len(teams)])
	}

	return asks
}

// reviewsOf is where the k-th pull request asking asks stands with its reviewers: one of
// the team approved it now and then, or asked for changes, the rest still to come; a
// repository of the user's own requires no review.
func reviewsOf(k int, asks github.ReviewRequests, r *inboxRepo) github.Reviews {
	out := github.Reviews{Decision: "REVIEW_REQUIRED", Reviewers: len(asks.Users) + len(asks.Teams)}

	switch {
	case k%4 == 1:
		out.Reviewers, out.Reviewed, out.Approvals = out.Reviewers+1, 1, 1
	case k%9 == 4:
		out.Reviewers, out.Reviewed, out.ChangesRequested, out.Decision = out.Reviewers+1, 1, 1, "CHANGES_REQUESTED"
	}

	if r.name.Owner == sampleUser {
		out.Decision = ""
	}

	return out
}

// ownAsks is who the user's k-th pull request asks to review: one or two of the team, and
// now and then a team; a draft asks no one yet.
func ownAsks(k int, draft bool) github.ReviewRequests {
	asks := github.ReviewRequests{Users: []string{}, Teams: []string{}}
	if draft {
		return asks
	}

	mates := inboxTeammates()
	asks.Users = append(asks.Users, mates[k%len(mates)].login)

	if k%2 == 0 {
		asks.Users = append(asks.Users, mates[(k+4)%len(mates)].login)
	}

	if k%4 == 2 {
		asks.Teams = append(asks.Teams, inboxTeams()[k%len(inboxTeams())])
	}

	return asks
}

// ownReviews is where the user's k-th pull request stands with its reviewers: approved,
// by one or two, a third of the time, changes asked for now and then, and the rest still
// waiting; a draft waits, and a repository of the user's own requires no review.
func ownReviews(k int, draft bool, asks github.ReviewRequests, r *inboxRepo) github.Reviews {
	out := github.Reviews{Decision: "REVIEW_REQUIRED", Reviewers: len(asks.Users) + len(asks.Teams)}

	switch {
	case !draft && k%3 == 0:
		n := 1 + k%2
		out.Decision, out.Reviewers, out.Reviewed, out.Approvals = "APPROVED", out.Reviewers+n, n, n
	case !draft && k%5 == 1:
		out.Decision, out.Reviewers, out.Reviewed, out.ChangesRequested = "CHANGES_REQUESTED", out.Reviewers+1, 1, 1
	}

	if r.name.Owner == sampleUser {
		out.Decision = ""
	}

	return out
}

// collaboratorFiles are the sensitive files the k-th pull request changes when a
// collaborator opened it, whose files the inbox checks: the build now and then, or who
// must review.
func collaboratorFiles(k int, author inboxAuthor) []string {
	switch {
	case !author.collaborator:
		return nil
	case k%4 == 0:
		return []string{"Makefile"}
	case k%4 == 2:
		return []string{"CODEOWNERS"}
	default:
		return nil
	}
}

// outsideAssociation is how GitHub relates the o-th outside contributor to the repository
// of their pull request: most contributed before, one in four is a first-timer, and one in
// four never had one merged.
func outsideAssociation(o int) string {
	switch o % 4 {
	case 1:
		return "FIRST_TIME_CONTRIBUTOR"
	case 3:
		return "NONE"
	default:
		return "CONTRIBUTOR"
	}
}

// forkBranch is the branch in a fork the o-th outside pull request, titled title, is on:
// GitHub's patch-1, their fork's main, or a few words of its title.
func forkBranch(o int, title string) string {
	switch o % 3 {
	case 0:
		return "patch-1"
	case 1:
		return "main"
	default:
		return slug(title)
	}
}

// outsideFiles are the sensitive files the o-th outside pull request changes: a workflow,
// the agents' instructions or settings, or the build, and a third of them none.
func outsideFiles(o int) []string {
	switch o % 6 {
	case 0:
		return []string{".github/workflows/ci.yml"}
	case 1:
		return []string{"CLAUDE.md"}
	case 3:
		return []string{".github/workflows/release.yml", "Makefile"}
	case 4:
		return []string{".claude/settings.json", "AGENTS.md"}
	default:
		return nil
	}
}

// inboxBump is a dependency update a bot's pull request makes: its title and branch, the
// files it changes, and the ecosystem's label.
type inboxBump struct {
	title  string
	branch string
	label  string
	files  []string
}

// inboxEcosystem is a kind of dependency the bots update: the folder of Dependabot's
// branches for it, the word Renovate's titles call one, its label, the files an update
// changes, and the dependencies, each with the version a repository is on and the one an
// update brings.
type inboxEcosystem struct {
	dir   string
	noun  string
	label string
	files []string
	deps  [][3]string
}

// inboxEcosystems are the kinds of dependency the bots update: Go modules, npm and Python
// packages, and GitHub Actions.
func inboxEcosystems() map[string]inboxEcosystem {
	return map[string]inboxEcosystem{
		"go": {dir: "go_modules", noun: "module", label: "go", files: []string{"go.mod", "go.sum"}, deps: [][3]string{
			{"golang.org/x/net", "0.31.0", "0.33.0"},
			{"github.com/stretchr/testify", "1.9.0", "1.10.0"},
			{"golang.org/x/sync", "0.9.0", "0.10.0"},
		}},
		"npm": {
			dir: "npm_and_yarn", noun: "dependency", label: "javascript", files: []string{"package.json", "package-lock.json"},
			deps: [][3]string{{"eslint", "9.12.0", "9.14.0"}, {"vite", "5.4.10", "6.0.3"}, {"typescript", "5.6.3", "5.7.2"}},
		},
		"pip": {
			dir: "pip", noun: "dependency", label: "python", files: []string{"requirements.txt"},
			deps: [][3]string{{"requests", "2.32.2", "2.32.3"}, {"pydantic", "2.9.2", "2.10.3"}},
		},
		"actions": {
			dir: "github_actions", noun: "action", label: "github_actions", files: []string{".github/workflows/ci.yml"},
			deps: [][3]string{{"actions/checkout", "4", "5"}, {"actions/setup-go", "5", "6"}, {"actions/cache", "4.1.2", "4.2.0"}},
		},
	}
}

// bumpOf is the update bot's k-th pull request makes in a repository in lang: of a Go
// module, an npm package, or a Python package, or of a GitHub Action, one in five or
// where the language has no such packages, worded as the bot words it.
func bumpOf(bot, lang string, k int) inboxBump {
	languages := map[string]string{"Go": "go", "TypeScript": "npm", "Python": "pip"}

	kind, ok := languages[lang]
	if !ok || k%5 == 0 {
		kind = "actions"
	}

	eco := inboxEcosystems()[kind]
	dep := eco.deps[(k/12)%len(eco.deps)]
	pkg, from, to := dep[0], dep[1], dep[2]

	if bot == botRenovate {
		major, _, _ := strings.Cut(to, ".")
		title := "Update " + eco.noun + " " + pkg + " to v" + to

		if kind == "actions" {
			title = "Update " + pkg + " action to v" + to
		}

		return inboxBump{title: title, branch: "renovate/" + slug(pkg) + "-" + major + ".x", label: eco.label, files: eco.files}
	}

	return inboxBump{
		title: "Bump " + pkg + " from " + from + " to " + to, branch: "dependabot/" + eco.dir + "/" + pkg + "-" + to,
		label: eco.label, files: eco.files,
	}
}

// pick is the i-th of values, round and round.
func pick(values []string, i int) string {
	return values[i%len(values)]
}

// nonNil is s, or an empty slice for nil, as GitHub's answers list none.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}

// boolInt is 1 for true and 0 for false.
func boolInt(b bool) int {
	if b {
		return 1
	}

	return 0
}

// autoMergeOf is the auto-merge of it when by turned it on, as of its last update,
// squashing, or none when by is "".
func autoMergeOf(it *inboxItem, by string) github.AutoMerge {
	if by == "" {
		return github.AutoMerge{}
	}

	return github.AutoMerge{Method: "SQUASH", EnabledAt: it.item.UpdatedAt, EnabledBy: by}
}
