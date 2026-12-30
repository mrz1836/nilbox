package prompts

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/bump"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// Text limits for the values a prompt is filled with.
const (
	// maxTitleRunes caps how much of an item's title goes into a prompt.
	maxTitleRunes = 200

	// maxLabelsRunes caps the list of label names.
	maxLabelsRunes = 300

	// maxSensitiveRunes caps the list of sensitive files.
	maxSensitiveRunes = 1000

	// maxFailedChecksRunes caps the list of failed checks' names.
	maxFailedChecksRunes = 300

	// maxRefRunes caps a remote's name and a commit, both short in practice.
	maxRefRunes = 100

	// maxRoutineRunes caps a routine's name, as the routine list does, and its trigger's
	// words.
	maxRoutineRunes = 80

	// maxAttempt caps the try a routine's run is on, which its own limits keep to 10.
	maxAttempt = 100

	// sampleHeadCommit is the sample pull request's made-up head commit, and
	// sampleReviewedCommit the made-up commit the user's last review of it was on.
	sampleHeadCommit     = "4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39"
	sampleReviewedCommit = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"

	// sampleRepoWorktree is the worktree a sample repository's launch starts in, named as an
	// upgrade of its dependencies names its own.
	sampleRepoWorktree = "deps-20260115"
)

// commitPattern is a commit's ID as a prompt may hold it: 7 to 64 lower-case hex digits,
// from an abbreviated SHA-1 to a full SHA-256.
var commitPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// CommitID returns s lower-cased when it is a commit's ID, 7 to 64 hex digits, and ""
// otherwise, so a value someone else could choose never fills a variable that holds a
// commit.
func CommitID(s string) string {
	if s = strings.ToLower(s); commitPattern.MatchString(s) {
		return s
	}

	return ""
}

// RepoID returns s when it is a repository's "owner/name" as GitHub allows it (repo.Parse:
// ASCII letters, digits, and -_. alone, never starting with "-"), and "" otherwise, so a
// value someone else could choose, such as the name of a fork, never fills a variable that
// names a repository in a command.
func RepoID(s string) string {
	if name, err := repo.Parse(s); err == nil {
		return name.String()
	}

	return ""
}

// AppliesTo is which kinds of item a prompt can launch, or, for AppliesToRepo and
// AppliesToAlert, that it launches for a repository rather than for an item.
type AppliesTo string

// What a prompt applies to.
const (
	AppliesToPR              = AppliesTo(item.KindPR)
	AppliesToIssue           = AppliesTo(item.KindIssue)
	AppliesToAny   AppliesTo = "any"

	// AppliesToRepo is a prompt a repository's launch fills in, such as an upgrade of its
	// dependencies: an agent prompt alone, which covers no kind of item (Covers), so no
	// launch on a pull request or an issue can run it. The window calls it Repositories.
	AppliesToRepo AppliesTo = "repo"

	// AppliesToAlert is a prompt a repository's launch fills in for one security alert
	// there, such as a fix of a Dependabot alert: an agent prompt alone, which covers no
	// kind of item, and covers the kinds of alert it names (Prompt.AlertKinds). The window
	// calls it Security alerts.
	AppliesToAlert AppliesTo = "alert"
)

// Variable types, as the cheat sheet names them.
const (
	typeText   = "text"
	typeNumber = "number"
	typeYesNo  = "yes/no"
	typeList   = "list"
)

// Variable groups, in the order the cheat sheet shows them.
const (
	groupItem      = "Item"
	groupRepo      = "Repository"
	groupPR        = "Pull request"
	groupSession   = "Session"
	groupAutopilot = "Autopilot"
	groupAlert     = "Security alert"
	groupRun       = "Failed run"
)

// Data is what a prompt's variables are filled from: {{.Title}} reads Title. It holds
// the item's address and short facts about it, never its body or comments: the session
// reads those itself with gh, so their text stays information rather than instructions.
// A repository's launch has no item, so it fills in the repository's fields and the
// session's alone (see RepoData and Variable.ItemOnly), and, for a security alert, the
// alert's too (see AlertData and Variable.AlertOnly), or, for a failed workflow run, the
// run's (see WithRun and Variable.RunOnly). Every text field is sanitized before it is used
// (see Data.sanitized).
type Data struct {
	// Kind is "pull request" or "issue".
	Kind string

	// IsPR reports whether the item is a pull request.
	IsPR bool

	// Number is the pull request or issue number.
	Number int

	// Title is the item's title, cut to 200 characters.
	Title string

	// URL is the item's web address.
	URL string

	// Author is the login of the item's author.
	Author string

	// IsBot reports whether GitHub reports the author as a bot, such as Dependabot.
	IsBot bool

	// Labels lists the item's label names, separated by commas.
	Labels string

	// IsDraft reports whether a pull request is a draft.
	IsDraft bool

	// Repo is the repository as "owner/name".
	Repo string

	// Owner is the repository's owner, a user or an org.
	Owner string

	// RepoName is the repository's name without its owner.
	RepoName string

	// DefaultBranch is the branch work starts from and pull requests open against: the
	// repository's base branch when its launch defaults set one, else its default branch.
	DefaultBranch string

	// Remote is the clone's git remote for the repository, such as "origin", or
	// "upstream" in a fork's clone; "" when the launch has no clone.
	Remote string

	// RemoteIsPlain reports that Remote is a plain name a command can use as it is (see
	// plainName). It is worked out from Remote whenever the prompt is filled in, so it
	// can't be set apart from it.
	RemoteIsPlain bool

	// Branch is a pull request's head branch.
	Branch string

	// BranchIsPlain reports that Branch, exactly as GitHub reported it, is a plain name a
	// command can use as it is (see plainName), as every Dependabot and Renovate branch
	// is. It is worked out from Branch whenever the prompt is filled in, so it can't be
	// set apart from it.
	BranchIsPlain bool

	// IsFork reports that a pull request's head branch is in a fork, another repository than
	// the one it merges into. Every such pull request is an outside contributor's (see the
	// trust package).
	IsFork bool

	// HeadRepo is the repository a pull request's head branch is in, as "owner/name": the
	// repository itself for a branch there, the fork for a fork's, and "" when that isn't
	// known. It is only ever a repository's name as GitHub allows it (see RepoID), so a
	// command may name it.
	HeadRepo string

	// MaintainerCanModify reports that the author of a fork's pull request lets the
	// repository's maintainers push to its branch; false when they don't, when that isn't
	// known, and for a branch in the repository itself.
	MaintainerCanModify bool

	// HeadCommit is a pull request's head commit, the one whose files the launch checked
	// or else the one the last refresh read; "" for an issue, or before a refresh read it.
	HeadCommit string

	// ReviewedCommit is the commit the user's last review of a pull request was on, when
	// that review requested changes or approved it; "" otherwise, and for an issue. It is
	// only ever a commit's ID (see CommitID), so a command may name it.
	ReviewedCommit string

	// Checks is "passing", "failing", or "pending", and "" when the head commit has none.
	Checks string

	// FailedChecks lists the names of the head commit's failed checks, separated by
	// commas, and is "" when they aren't known.
	FailedChecks string

	// Review is "approved", "changes requested", or "review required", and "" when the
	// repository requires no review.
	Review string

	// HasConflicts reports whether a pull request conflicts with its base branch.
	HasConflicts bool

	// Additions and Deletions count a pull request's changed lines.
	Additions int
	Deletions int

	// ChangedFiles counts the files a pull request changes.
	ChangedFiles int

	// Commits counts a pull request's commits.
	Commits int

	// SensitiveFiles lists a pull request's sensitive files, each with its category, as
	// in ".github/workflows/ci.yml (Workflows)", separated by commas. It is empty unless
	// the pull request's files are checked and some are sensitive (see the sensitive
	// package).
	SensitiveFiles string

	// Dependency is the dependency a bot's update pull request bumps, as its title names
	// it, such as "golang.org/x/net"; "" for any other item, and for an update of a group
	// of dependencies.
	Dependency string

	// FromVersion and ToVersion are the versions the update moves the dependency between,
	// as its title writes them; "" when the title doesn't say.
	FromVersion string
	ToVersion   string

	// UpdateType is how big the update is: "patch", "minor", or "major", and "" when the
	// title can't tell.
	UpdateType string

	// InWorktree reports whether the session starts in its own worktree.
	InWorktree bool

	// WorktreeOnPRHead reports whether that worktree already starts at the pull
	// request's head, so it needs no checkout.
	WorktreeOnPRHead bool

	// Worktree is the session's worktree name, such as "pr-7", or a repository's launch's
	// own, such as "deps-20260115", or "".
	Worktree string

	// Profile is the name of the profile the session runs with.
	Profile string

	// Me is the login of the signed-in GitHub account.
	Me string

	// OutsideContributor reports whether the item comes from outside the repository's
	// members and collaborators.
	OutsideContributor bool

	// FullAccessOverride reports an outside contributor's item the user launched with the
	// outside-contributor restriction lifted, for this launch alone, so the session runs with
	// the profile's own permissions. It is false for every other launch, a routine's among
	// them, since only a person lifts the restriction.
	FullAccessOverride bool

	// Routine is the name of the Autopilot routine that started the session, cut to 80
	// characters; "" for a launch of the user's own.
	Routine string

	// Trigger says what made the routine run, as the builder names its trigger, such as
	// "Checks fail"; "" for a launch of the user's own.
	Trigger string

	// Attempt is which try of the routine's this session is on the item, 1 for its first;
	// 0 for a launch of the user's own.
	Attempt int

	// Unattended reports a session nobody is there to answer: a routine's run in the
	// background. A launch of the user's own, and a routine's in the user's terminal,
	// are attended.
	Unattended bool

	// Advisory is a Dependabot alert's advisory, its GHSA ID, and CVE its CVEs, separated
	// by commas; "" for any other launch.
	Advisory string
	CVE      string

	// Severity is how bad a security alert is: "critical", "high", "medium", or "low".
	Severity string

	// Package is the package a Dependabot alert's advisory covers, and Ecosystem its
	// ecosystem, as GitHub names them, such as "golang.org/x/net" and "Go".
	Package   string
	Ecosystem string

	// VulnerableRange is the versions the advisory covers, such as "< 0.31.0", and
	// PatchedVersion the first one it is fixed in, "" when none is.
	VulnerableRange string
	PatchedVersion  string

	// ManifestPath is the manifest a Dependabot alert names, such as "go.mod", and Requires
	// the version it requires, such as "0.30.0" (GitHub's "=" left off an exact version), or a
	// range as GitHub writes it.
	ManifestPath string
	Requires     string

	// NoAlert reports a Dependabot fix with no alert behind it: GitHub shows none of the
	// advisory on the repository, its Dependabot alerts off or the alert not raised yet,
	// while the clone's ManifestPath requires a version it covers. AlertURL is then the
	// advisory's page, and no alert closes once the fix is in.
	NoAlert bool

	// Rule is a code scanning alert's rule, such as "go/clear-text-logging", Tool the tool
	// that raised it, such as "CodeQL", and Message what the tool said, cut to 300
	// characters.
	Rule    string
	Tool    string
	Message string

	// Location is where a code scanning alert's newest instance is, or where GitHub first
	// found a leaked secret, as "path:line" or "path:start-end"; "" for nowhere in a file.
	Location string

	// SecretType is a leaked secret's type, as GitHub names it, such as "GitHub Personal
	// Access Token", and Provider who issued it, where it is revoked, such as "GitHub", ""
	// when the app can't tell from its type. The secret itself is never one: the app never
	// holds it.
	SecretType string
	Provider   string

	// AlertURL is the security alert's page on GitHub.
	AlertURL string

	// FixUnits are the fix units a batch, a session that fixes many alerts of one
	// repository, takes on, worst first, which print as its checklist (FixUnits.String);
	// none for any other launch. A batch sets no other alert's value.
	FixUnits FixUnits

	// RunID is GitHub's ID of the failed workflow run a launch fixes, and RunURL its page; 0
	// and "" for any other launch.
	RunID  int64
	RunURL string

	// Workflow is the failed run's workflow, by its name, such as "CI", and WorkflowFile its
	// file in the repository, such as ".github/workflows/ci.yml".
	Workflow     string
	WorkflowFile string

	// RunRef is the branch or the tag the failed run was on, RunOnTag reports a tag, and
	// RunCommit is its commit, only ever a commit's ID (see CommitID).
	RunRef    string
	RunOnTag  bool
	RunCommit string

	// RunEvent is what started the failed run, in GitHub's words, such as a push.
	RunEvent string

	// FailedJobs lists the failed run's failed jobs, each with the step that failed, as in
	// "Lint (at Run the linter)", separated by commas, cut to 600 characters.
	FailedJobs string
}

// Variable describes one of Data's fields for the cheat sheet.
type Variable struct {
	// Name is the field, written {{.Name}} in a prompt.
	Name string `json:"name"`

	// Group is the cheat sheet section: Item, Repository, Pull request, Session, Autopilot,
	// Security alert, or Failed run.
	Group string `json:"group"`

	// Type is "text", "number", or "yes/no".
	Type string `json:"type"`

	// Description says what the value is.
	Description string `json:"description"`

	// PROnly reports that the value is empty (or zero, or false) for issues.
	PROnly bool `json:"prOnly"`

	// ItemOnly reports that the value describes an item, or a routine's run on one, so it is
	// empty (or zero, or false) for a repository's launch, which has neither, a security
	// alert's fix and a failed run's among them. Every PROnly variable is one.
	ItemOnly bool `json:"itemOnly"`

	// AlertOnly reports that the value describes a security alert, so it is empty for every
	// launch but a fix of one, and AlertKinds names the kinds of alert that have it; empty
	// for every other variable.
	AlertOnly  bool        `json:"alertOnly"`
	AlertKinds []AlertKind `json:"alertKinds"`

	// RunOnly reports that the value describes a failed workflow run, so it is empty for
	// every launch but a fix of one. A prompt for repositories that uses one is for failed
	// runs alone (UsesRun).
	RunOnly bool `json:"runOnly"`
}

// repoVariables names the variables a repository's launch fills in: the repository's, and
// its session's. Every other variable is ItemOnly.
func repoVariables() []string {
	return []string{
		"Repo", "Owner", "RepoName", "DefaultBranch", "Remote", "RemoteIsPlain", "InWorktree", "Worktree", "Profile", "Me",
	}
}

// Variables returns every variable a prompt can use, in cheat sheet order, each marked
// ItemOnly unless a repository's launch fills it in (repoVariables) or it is a security
// alert's (AlertOnly) or a failed run's (RunOnly).
func Variables() []Variable {
	vars := slices.Concat(cheatSheet(), alertSheet(), runSheet())

	for i := range vars {
		vars[i].AlertKinds = textutil.NonNil(vars[i].AlertKinds)
		vars[i].AlertOnly = len(vars[i].AlertKinds) > 0
		vars[i].RunOnly = vars[i].Group == groupRun
		vars[i].ItemOnly = !vars[i].AlertOnly && !vars[i].RunOnly && !slices.Contains(repoVariables(), vars[i].Name)
	}

	return vars
}

// alertSheet returns the variables a security alert's fix fills in, beside a repository's,
// in cheat sheet order, each with the kinds of alert that have it.
func alertSheet() []Variable {
	dependabot := []AlertKind{AlertDependabot}
	code := []AlertKind{AlertCodeScanning}
	secret := []AlertKind{AlertSecretScanning}
	text := func(name, description string, kinds []AlertKind) Variable {
		return Variable{Name: name, Group: groupAlert, Type: typeText, Description: description, AlertKinds: kinds}
	}

	return []Variable{
		text("Advisory", "A Dependabot alert's advisory, its GHSA ID", dependabot),
		text("CVE", "The advisory's CVEs, separated by commas, or empty", dependabot),
		text("Severity", `"critical", "high", "medium", or "low"`, AlertKinds()),
		text("Package", "The vulnerable package, such as golang.org/x/net", dependabot),
		text("Ecosystem", "The package's ecosystem, such as Go or npm", dependabot),
		text("VulnerableRange", `The versions the advisory covers, such as "< 0.31.0"`, dependabot),
		text("PatchedVersion", "The first version it's fixed in, or empty when none is", dependabot),
		text("ManifestPath", "The manifest the alert names, such as go.mod", dependabot),
		text("Requires", `The version that manifest requires, such as "0.30.0", or a range as GitHub writes it`, dependabot),
		{
			Name: "NoAlert", Group: groupAlert, Type: typeYesNo, AlertKinds: dependabot,
			Description: "GitHub shows no alert of the advisory there, though the clone requires a version it covers; " +
				"AlertURL is then the advisory's page",
		},
		text("Rule", "A code scanning alert's rule, such as go/clear-text-logging", code),
		text("Tool", "The tool that raised it, such as CodeQL", code),
		text("Message", "What the tool said, cut to 300 characters", code),
		text("Location", "Where it is, as path:line, or empty", []AlertKind{AlertCodeScanning, AlertSecretScanning}),
		text("SecretType", "A leaked secret's type, such as GitHub Personal Access Token (never the secret)", secret),
		text("Provider", "Who issued the secret, where it's revoked, or empty when not known", secret),
		text("AlertURL", "The alert's page on GitHub", AlertKinds()),
		{
			Name: fixUnitsVar, Group: groupAlert, Type: typeList, AlertKinds: []AlertKind{AlertDependabot, AlertCodeScanning},
			Description: "A prompt that uses it fixes many alerts of the repository in one session: the fixes it takes, " +
				"worst first, as a checklist, one line each, such as - [ ] [U1] Bump lodash (npm) in web/package.json " +
				"to 4.17.21 — 6 alerts, worst high. No other alert's value is set then",
		},
	}
}

// cheatSheet returns every variable a prompt can use, in cheat sheet order, before
// Variables marks the ones only an item fills in.
func cheatSheet() []Variable {
	return []Variable{
		{Name: "Kind", Group: groupItem, Type: typeText, Description: `"pull request" or "issue"`},
		{Name: "IsPR", Group: groupItem, Type: typeYesNo, Description: "The item is a pull request"},
		{Name: "Number", Group: groupItem, Type: typeNumber, Description: "The pull request or issue number"},
		{Name: "Title", Group: groupItem, Type: typeText, Description: "The title, cut to 200 characters"},
		{Name: "URL", Group: groupItem, Type: typeText, Description: "The web address on GitHub"},
		{Name: "Author", Group: groupItem, Type: typeText, Description: "Who opened it"},
		{Name: "IsBot", Group: groupItem, Type: typeYesNo, Description: "A bot opened it, such as Dependabot"},
		{Name: "Labels", Group: groupItem, Type: typeText, Description: "Label names, separated by commas"},
		{Name: "IsDraft", Group: groupItem, Type: typeYesNo, Description: "The pull request is a draft", PROnly: true},
		{Name: "Repo", Group: groupRepo, Type: typeText, Description: "The repository, as owner/name"},
		{Name: "Owner", Group: groupRepo, Type: typeText, Description: "The repository's owner"},
		{Name: "RepoName", Group: groupRepo, Type: typeText, Description: "The repository's name"},
		{
			Name: "DefaultBranch", Group: groupRepo, Type: typeText,
			Description: "The branch work starts from and pull requests open against: the repository's base branch " +
				"when its launch defaults set one, else its default branch",
		},
		{
			Name: "Remote", Group: groupRepo, Type: typeText,
			Description: `The clone's remote for the repository, such as "origin", or empty without a clone`,
		},
		{
			Name: "RemoteIsPlain", Group: groupRepo, Type: typeYesNo,
			Description: "The remote's name is plain (ASCII letters, digits, and -_./:,+@%=, not starting with - " +
				"or =), so a command can name it",
		},
		{Name: "Branch", Group: groupPR, Type: typeText, Description: "The head branch", PROnly: true},
		{
			Name: "BranchIsPlain", Group: groupPR, Type: typeYesNo, PROnly: true,
			Description: "The head branch, as GitHub reported it, is plain (ASCII letters, digits, and -_./:,+@%=, " +
				"not starting with - or =), so a command can name it",
		},
		{
			Name: "IsFork", Group: groupPR, Type: typeYesNo, PROnly: true,
			Description: "The head branch is in a fork, another repository than this one",
		},
		{
			Name: "HeadRepo", Group: groupPR, Type: typeText, PROnly: true,
			Description: "The repository the head branch is in, as owner/name: this one, the fork, or empty when " +
				"it isn't known",
		},
		{
			Name: "MaintainerCanModify", Group: groupPR, Type: typeYesNo, PROnly: true,
			Description: "A fork's author lets this repository's maintainers push to its branch",
		},
		{
			Name: "HeadCommit", Group: groupPR, Type: typeText, PROnly: true,
			Description: "The head commit, or empty before a refresh read it",
		},
		{
			Name: "ReviewedCommit", Group: groupPR, Type: typeText, PROnly: true,
			Description: "The commit your last review was on, when your verdict requested changes or approved; " +
				"empty otherwise",
		},
		{Name: "Checks", Group: groupPR, Type: typeText, Description: `"passing", "failing", "pending", or empty`, PROnly: true},
		{
			Name: "FailedChecks", Group: groupPR, Type: typeText, PROnly: true,
			Description: "The head commit's failed checks, separated by commas, or empty when they aren't known",
		},
		{
			Name: "Review", Group: groupPR, Type: typeText, PROnly: true,
			Description: `"approved", "changes requested", "review required", or empty`,
		},
		{Name: "HasConflicts", Group: groupPR, Type: typeYesNo, Description: "Conflicts with its base branch", PROnly: true},
		{Name: "Additions", Group: groupPR, Type: typeNumber, Description: "Lines added", PROnly: true},
		{Name: "Deletions", Group: groupPR, Type: typeNumber, Description: "Lines removed", PROnly: true},
		{Name: "ChangedFiles", Group: groupPR, Type: typeNumber, Description: "Files changed", PROnly: true},
		{Name: "Commits", Group: groupPR, Type: typeNumber, Description: "Commits", PROnly: true},
		{
			Name: "SensitiveFiles", Group: groupPR, Type: typeText, PROnly: true,
			Description: "Sensitive files it changes, such as workflows, with their categories, or empty",
		},
		{
			Name: "Dependency", Group: groupPR, Type: typeText, PROnly: true,
			Description: "The dependency a bot's update bumps, such as golang.org/x/net, or empty",
		},
		{Name: "FromVersion", Group: groupPR, Type: typeText, Description: "The version it moves from, or empty", PROnly: true},
		{Name: "ToVersion", Group: groupPR, Type: typeText, Description: "The version it moves to, or empty", PROnly: true},
		{
			Name: "UpdateType", Group: groupPR, Type: typeText, PROnly: true,
			Description: `"patch", "minor", "major", or empty when it can't be told`,
		},
		{Name: "InWorktree", Group: groupSession, Type: typeYesNo, Description: "The session starts in its own worktree"},
		{
			Name: "WorktreeOnPRHead", Group: groupSession, Type: typeYesNo, PROnly: true,
			Description: "That worktree already starts at the pull request's head",
		},
		{Name: "Worktree", Group: groupSession, Type: typeText, Description: `The worktree's name, such as "pr-7", or empty`},
		{Name: "Profile", Group: groupSession, Type: typeText, Description: "The profile the session runs with"},
		{Name: "Me", Group: groupSession, Type: typeText, Description: "Your GitHub login"},
		{
			Name: "OutsideContributor", Group: groupSession, Type: typeYesNo,
			Description: "It comes from outside the repository's members and collaborators",
		},
		{
			Name: "FullAccessOverride", Group: groupSession, Type: typeYesNo,
			Description: "You lifted the outside contributor restriction for this launch",
		},
		{
			Name: "Routine", Group: groupAutopilot, Type: typeText,
			Description: "The Autopilot routine that started it, or empty for your own launch",
		},
		{
			Name: "Trigger", Group: groupAutopilot, Type: typeText,
			Description: `What made the routine run, such as "Checks fail", or empty for your own launch`,
		},
		{
			Name: "Attempt", Group: groupAutopilot, Type: typeNumber,
			Description: "Which of the routine's tries on the item this is, 1 for the first, or 0 for your own launch",
		},
		{
			Name: "Unattended", Group: groupAutopilot, Type: typeYesNo,
			Description: "Nobody is there to answer: a routine's run in the background",
		},
	}
}

// Sample returns made-up data for a pull request or an issue, used to check a prompt and
// to preview it when the inbox is empty. The session starts in the clone.
func Sample(kind item.Kind) Data {
	d := Data{
		Kind: item.KindIssue.Noun(), Number: 12, Title: "Crash on start",
		URL: "https://github.com/acme-org/example-repo/issues/12", Author: "octo-user", Labels: "bug",
		Repo: "acme-org/example-repo", Owner: "acme-org", RepoName: "example-repo", DefaultBranch: "main",
		Profile: "default", Me: "octo-user",
	}

	if kind != item.KindPR {
		return d
	}

	d.Kind, d.IsPR, d.Number, d.Title = item.KindPR.Noun(), true, 7, "Add the widget cache"
	d.URL, d.Labels, d.Branch = "https://github.com/acme-org/example-repo/pull/7", "enhancement", "widget-cache"
	d.HeadRepo = d.Repo
	d.Remote, d.HeadCommit, d.ReviewedCommit = "origin", sampleHeadCommit, sampleReviewedCommit
	d.Checks, d.Review = "passing", "review required"
	d.Additions, d.Deletions, d.ChangedFiles, d.Commits = 120, 30, 6, 3

	return d
}

// SampleRepo returns made-up data for a repository, used to check a prompt for
// repositories and to preview it: the repository's fields and the session's alone, with no
// item. The session starts in the clone.
func SampleRepo() Data {
	d := RepoData(repo.Name{Owner: "acme-org", Repo: "example-repo"}, "main", "origin")
	d.Profile, d.Me = "default", "octo-user"

	return d
}

// RepoData returns the data a launch for the repository name fills a prompt with: its
// names, its default branch, and the clone's remote for it, and no item. The caller sets
// the profile, the signed-in login, and the session (WithWorktree).
func RepoData(name repo.Name, defaultBranch, remote string) Data {
	return Data{
		Repo: name.String(), Owner: name.Owner, RepoName: name.Repo, DefaultBranch: defaultBranch, Remote: remote,
	}
}

// WithSession sets the session facts of a launch on an item: whether it starts in a
// worktree and, for a pull request, whether that worktree starts at the pull request's
// head. The worktree name follows the launcher's (see item.WorktreeName). A repository's
// launch, which has no item to name a worktree for, uses WithWorktree.
func (d Data) WithSession(inWorktree, atPRHead bool) Data {
	d.InWorktree = inWorktree
	d.WorktreeOnPRHead = inWorktree && atPRHead && d.IsPR
	d.Worktree = ""

	if inWorktree {
		d.Worktree = item.WorktreeName(d.kind(), d.Number)
	}

	return d
}

// WithWorktree sets the session facts of a launch that names its own worktree, as a
// repository's launch does: it starts in the worktree name, or in the clone when name is
// "". No such worktree starts at a pull request's head.
func (d Data) WithWorktree(name string) Data {
	d.InWorktree, d.WorktreeOnPRHead, d.Worktree = name != "", false, name

	return d
}

// Values returns each variable's value as {{.Name}} prints it, for the cheat sheet. The
// values are sanitized the way a launch sanitizes them.
func (d Data) Values() map[string]string {
	v := reflect.ValueOf(d.sanitized())
	out := make(map[string]string, v.NumField())

	for i := range v.NumField() {
		out[v.Type().Field(i).Name] = fmt.Sprint(v.Field(i).Interface())
	}

	return out
}

// WithUpdate fills in what a bot's dependency update says about itself, from its title
// (see bump.Parse): the dependency, the versions, and how big the update is. It leaves d as
// it is for an issue, for a pull request a person opened, and for a title that is not a
// dependency update.
func (d Data) WithUpdate(title string) Data {
	if !d.IsPR || !d.IsBot {
		return d
	}

	u, ok := bump.Parse(title)
	if !ok {
		return d
	}

	d.Dependency, d.FromVersion, d.ToVersion, d.UpdateType = u.Name, u.From, u.To, string(u.Level)

	return d
}

// kind returns the kind of item d is for.
func (d Data) kind() item.Kind {
	if d.IsPR {
		return item.KindPR
	}

	return item.KindIssue
}

// sanitized returns d with every text field made a single line of plain text: control
// characters become spaces, bidirectional controls are removed, and runs of whitespace
// collapse. The title and labels are cut to their limits, ReviewedCommit is kept only when
// it is a commit's ID (CommitID), and HeadRepo only when it is a repository's name exactly
// as GitHub allows it (RepoID). BranchIsPlain and RemoteIsPlain are worked out from
// the values d was given, before any of that, and hold only when it changed nothing.
func (d Data) sanitized() Data {
	branch, remote := d.Branch, d.Remote

	for _, field := range []*string{
		&d.Kind, &d.URL, &d.Author, &d.Repo, &d.Owner, &d.RepoName, &d.DefaultBranch, &d.Remote,
		&d.Branch, &d.HeadCommit, &d.Checks, &d.Review, &d.Worktree, &d.Profile, &d.Me, &d.SensitiveFiles,
		&d.Dependency, &d.FromVersion, &d.ToVersion, &d.UpdateType,
	} {
		*field = sanitizeLine(*field)
	}

	d.Title = textutil.Clip(sanitizeLine(d.Title), maxTitleRunes)
	d.Labels = textutil.Clip(sanitizeLine(d.Labels), maxLabelsRunes)
	d.FailedChecks = textutil.Clip(sanitizeLine(d.FailedChecks), maxFailedChecksRunes)
	d.SensitiveFiles = textutil.Clip(d.SensitiveFiles, maxSensitiveRunes)

	for _, field := range []*string{&d.Dependency, &d.FromVersion, &d.ToVersion} {
		*field = textutil.Clip(*field, maxTitleRunes)
	}

	for _, field := range []*string{&d.Remote, &d.HeadCommit} {
		*field = textutil.Clip(*field, maxRefRunes)
	}

	d.ReviewedCommit = CommitID(sanitizeLine(d.ReviewedCommit))
	d.HeadRepo = RepoID(d.HeadRepo)

	d.Routine = textutil.Clip(sanitizeLine(d.Routine), maxRoutineRunes)
	d.Trigger = textutil.Clip(sanitizeLine(d.Trigger), maxRoutineRunes)
	d.Attempt = min(max(d.Attempt, 0), maxAttempt)

	sanitizeAlert(&d)
	d.FixUnits = d.FixUnits.sanitized()
	sanitizeRun(&d)

	d.BranchIsPlain = plainName(branch) && d.Branch == branch
	d.RemoteIsPlain = plainName(remote) && d.Remote == remote

	return d
}

// plainName reports a name a command can use as it is: one word every POSIX shell reads as
// itself (textutil.ShellSafe: ASCII letters, digits, and =-_./:,+@%, not starting with =),
// which git can't read as an option either, since it doesn't start with "-". Such a name
// holds nothing sanitizing removes, so what a prompt shows of it is what GitHub reported:
// no bidirectional control or trailing space hides a branch such as main behind another.
func plainName(s string) bool {
	return textutil.ShellSafe(s) && !strings.HasPrefix(s, "-")
}

// Covers reports whether a prompt that applies to a can launch an item of kind. A prompt for
// repositories covers none, nor does one for security alerts.
func (a AppliesTo) Covers(kind item.Kind) bool {
	return a == AppliesToAny || a == AppliesTo(kind)
}

// sanitizeLine turns s into a single line of plain text: control characters (including
// newlines and tabs) become spaces, bidirectional-text controls are removed, and runs of
// whitespace collapse to one space (textutil.OneLine, which Autopilot's facts share).
func sanitizeLine(s string) string {
	return textutil.OneLine(s)
}
