package prompts

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
)

// TestVariablesMatchData keeps the cheat sheet and Data in step: every field has exactly
// one variable of the matching type, in the same order.
func TestVariablesMatchData(t *testing.T) {
	t.Parallel()

	typ := reflect.TypeFor[Data]()
	vars := Variables()
	require.Len(t, vars, typ.NumField())

	wantType := map[reflect.Kind]string{
		reflect.String: typeText, reflect.Int: typeNumber, reflect.Int64: typeNumber, reflect.Bool: typeYesNo, reflect.Slice: typeList,
	}
	groups := map[string]bool{
		groupItem: true, groupRepo: true, groupPR: true, groupSession: true, groupAutopilot: true, groupAlert: true,
		groupRun: true,
	}

	for i, v := range vars {
		field := typ.Field(i)
		assert.Equal(t, field.Name, v.Name, "variable %d", i)
		assert.Equal(t, wantType[field.Type.Kind()], v.Type, v.Name)
		assert.True(t, groups[v.Group], v.Name)
		assert.NotEmpty(t, v.Description, v.Name)
	}
}

func TestSampleData(t *testing.T) {
	t.Parallel()

	pr := Sample(item.KindPR)
	assert.True(t, pr.IsPR)
	assert.Equal(t, "pull request", pr.Kind)
	assert.Equal(t, "widget-cache", pr.Branch)
	assert.False(t, pr.InWorktree)

	issue := Sample(item.KindIssue)
	assert.False(t, issue.IsPR)
	assert.Equal(t, "issue", issue.Kind)
	assert.Empty(t, issue.Branch, "an issue has no pull request facts")
	assert.Zero(t, issue.Additions)
}

func TestWithSession(t *testing.T) {
	t.Parallel()

	pr := Sample(item.KindPR)

	got := pr.WithSession(true, true)
	assert.True(t, got.InWorktree)
	assert.True(t, got.WorktreeOnPRHead)
	assert.Equal(t, "pr-7", got.Worktree)

	got = pr.WithSession(false, true)
	assert.False(t, got.WorktreeOnPRHead, "no worktree, so nothing is at the head")
	assert.Empty(t, got.Worktree)

	got = Sample(item.KindIssue).WithSession(true, true)
	assert.False(t, got.WorktreeOnPRHead, "an issue has no pull request head")
	assert.Equal(t, "issue-12", got.Worktree)
}

func TestValues(t *testing.T) {
	t.Parallel()

	d := Sample(item.KindPR).WithSession(true, false)
	d.Title = "Fix\nthe widget"

	got := d.Values()
	assert.Len(t, got, len(Variables()))
	assert.Equal(t, "Fix the widget", got["Title"], "values are sanitized as a launch would")
	assert.Equal(t, "7", got["Number"])
	assert.Equal(t, "true", got["IsPR"])
	assert.Equal(t, "false", got["WorktreeOnPRHead"])
	assert.Equal(t, "pr-7", got["Worktree"])
}

func TestReviewedCommitIsOnlyEverACommit(t *testing.T) {
	t.Parallel()

	const full = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"

	sha256 := full + "0123456789abcdef01234567"

	for stored, want := range map[string]string{
		full:                     full,
		strings.ToUpper(full):    full,
		sha256:                   sha256,
		"9e8d7c6":                "9e8d7c6",
		"9e8d7c":                 "",
		sha256 + "0":             "",
		"9e8d7c6b5a4f3e2d1c0b9a": "9e8d7c6b5a4f3e2d1c0b9a",
		"main":                   "",
		"x;$(id)":                "",
		"":                       "",
	} {
		assert.Equal(t, want, CommitID(stored), "%q", stored)

		d := Sample(item.KindPR)
		d.ReviewedCommit = stored
		assert.Equal(t, want, d.sanitized().ReviewedCommit, "sanitized %q", stored)
	}

	pr := Sample(item.KindPR)
	assert.Equal(t, sampleReviewedCommit, pr.ReviewedCommit, "the sample pull request was reviewed before")
	assert.Equal(t, sampleReviewedCommit, pr.Values()["ReviewedCommit"])
	assert.Empty(t, Sample(item.KindIssue).ReviewedCommit, "an issue has none")

	reviewed := Variables()[slices.IndexFunc(Variables(), func(v Variable) bool { return v.Name == "ReviewedCommit" })]
	assert.True(t, reviewed.PROnly)
	assert.Equal(t, groupPR, reviewed.Group)
}

// sampleRepoName is the sample data's repository, as owner/name.
const sampleRepoName = "acme-org/example-repo"

// TestHeadRepoIsOnlyEverARepository checks the repository a pull request's head branch is
// in reaches a prompt only as a name GitHub allows, exactly as it was given: anything a
// fork's author could choose beyond that, or that sanitizing would change, is dropped.
func TestHeadRepoIsOnlyEverARepository(t *testing.T) {
	t.Parallel()

	for given, want := range map[string]string{
		sampleRepoName:            sampleRepoName,
		"Octo_User/my.fork-2":     "Octo_User/my.fork-2",
		"acme-org":                "",
		"acme-org/":               "",
		"/example-repo":           "",
		"acme-org/example/repo":   "",
		"acme-org/..":             "",
		"acme-org/-repo":          "",
		"-acme/example-repo":      "",
		"acme-org/example-repo ":  "",
		" acme-org/example-repo":  "",
		"acme-org/ex\u200eample":  "",
		"acme-org/x;$(id)":        "",
		"acme-org/example`id`":    "",
		"acme org/example-repo":   "",
		"":                        "",
		"acme-org/example\nrepo":  "",
		"acme-org/example-repo\n": "",
	} {
		assert.Equal(t, want, RepoID(given), "%q", given)

		d := Sample(item.KindPR)
		d.HeadRepo = given
		assert.Equal(t, want, d.sanitized().HeadRepo, "sanitized %q", given)
	}

	pr := Sample(item.KindPR)
	assert.Equal(t, pr.Repo, pr.HeadRepo, "the sample pull request's branch is in the repository itself")
	assert.False(t, pr.IsFork)
	assert.Empty(t, Sample(item.KindIssue).HeadRepo, "an issue has none")

	for _, name := range []string{"IsFork", "HeadRepo", "MaintainerCanModify"} {
		v := Variables()[slices.IndexFunc(Variables(), func(v Variable) bool { return v.Name == name })]
		assert.True(t, v.PROnly, name)
		assert.Equal(t, groupPR, v.Group, name)
	}

	override := Variables()[slices.IndexFunc(Variables(), func(v Variable) bool { return v.Name == "FullAccessOverride" })]
	assert.Equal(t, groupSession, override.Group)
	assert.Equal(t, typeYesNo, override.Type)
	assert.True(t, override.ItemOnly, "a repository's launch lifts no restriction")
}

func TestAppliesToCovers(t *testing.T) {
	t.Parallel()

	assert.True(t, AppliesToAny.Covers(item.KindPR))
	assert.True(t, AppliesToAny.Covers(item.KindIssue))
	assert.True(t, AppliesToPR.Covers(item.KindPR))
	assert.False(t, AppliesToPR.Covers(item.KindIssue))
	assert.False(t, AppliesToIssue.Covers(item.KindPR))
	assert.False(t, AppliesTo("").Covers(item.KindPR))

	for _, kind := range item.Kinds() {
		assert.False(t, AppliesToRepo.Covers(kind), "a prompt for repositories launches on no %s", kind.Noun())
	}
}

func TestIsRepoReportsAnAgentPromptForRepositories(t *testing.T) {
	t.Parallel()

	assert.True(t, Prompt{AppliesTo: AppliesToRepo, Purpose: PurposeAgent}.IsRepo())
	assert.True(t, Prompt{AppliesTo: AppliesToRepo}.IsRepo(), "no purpose is an agent prompt's")
	assert.False(t, Prompt{AppliesTo: AppliesToRepo, Purpose: PurposeReply}.IsRepo(), "a reply is never one")
	assert.False(t, Prompt{AppliesTo: AppliesToAny, Purpose: PurposeAgent}.IsRepo())
}

// TestOnlyTheRepositorysVariablesAreFilledForARepository keeps the item-only marker in
// step with what a repository's launch fills in: exactly the repository's and the
// session's variables are not item-only, every pull-request-only one is, and the sample
// repository holds a value for none of the item-only ones.
func TestOnlyTheRepositorysVariablesAreFilledForARepository(t *testing.T) {
	t.Parallel()

	vars := Variables()
	names := make([]string, 0, len(vars))

	for _, v := range vars {
		names = append(names, v.Name)
		assert.Equal(t, !slices.Contains(repoVariables(), v.Name) && !v.AlertOnly && !v.RunOnly, v.ItemOnly, v.Name)

		if v.PROnly {
			assert.True(t, v.ItemOnly, "%s is only a pull request's, so only an item's", v.Name)
		}
	}

	for _, name := range repoVariables() {
		assert.Contains(t, names, name, "%s is a variable", name)
	}

	sample, empty := SampleRepo().WithWorktree(sampleRepoWorktree).Values(), Data{}.Values()

	for _, v := range vars {
		if v.ItemOnly || v.RunOnly {
			assert.Equal(t, empty[v.Name], sample[v.Name], "the sample repository has no %s", v.Name)
		}
	}
}

func TestRepoDataIsTheRepositoryAlone(t *testing.T) {
	t.Parallel()

	d := RepoData(repo.Name{Owner: "acme-org", Repo: "example-repo"}, "main", "upstream")
	assert.Equal(t, Data{
		Repo: "acme-org/example-repo", Owner: "acme-org", RepoName: "example-repo", DefaultBranch: "main",
		Remote: "upstream",
	}, d)

	sample := SampleRepo()
	assert.Equal(t, "acme-org/example-repo", sample.Repo)
	assert.Equal(t, "origin", sample.Remote)
	assert.Equal(t, "octo-user", sample.Me)
	assert.False(t, sample.InWorktree, "the sample session starts in the clone")
	assert.Equal(t, "true", sample.Values()["RemoteIsPlain"], "the sample remote is plain")
}

func TestWithWorktreeNamesTheLaunchsOwnWorktree(t *testing.T) {
	t.Parallel()

	head := Sample(item.KindPR).WithSession(true, true)
	require.True(t, head.WorktreeOnPRHead)

	got := head.WithWorktree("deps-20261121")
	assert.True(t, got.InWorktree)
	assert.Equal(t, "deps-20261121", got.Worktree, "the launch's own name, not an item's")
	assert.False(t, got.WorktreeOnPRHead, "a worktree a launch names starts at no pull request's head")

	clone := got.WithWorktree("")
	assert.False(t, clone.InWorktree)
	assert.Empty(t, clone.Worktree)

	assert.Equal(t, "issue-0", SampleRepo().WithSession(true, false).Worktree,
		"WithSession names an item's worktree, which a repository has none of")
}

func TestWithUpdateFillsInABotsDependencyUpdate(t *testing.T) {
	t.Parallel()

	bot := Sample(item.KindPR)
	bot.IsBot = true

	got := bot.WithUpdate("build(deps): bump golang.org/x/net from 0.30.0 to 0.31.0")
	assert.Equal(t, "golang.org/x/net", got.Dependency)
	assert.Equal(t, "0.30.0", got.FromVersion)
	assert.Equal(t, "0.31.0", got.ToVersion)
	assert.Equal(t, "minor", got.UpdateType)

	group := bot.WithUpdate("Bump the go-deps group with 3 updates")
	assert.Empty(t, group.Dependency, "a group names no one dependency")
	assert.Empty(t, group.UpdateType)

	assert.Equal(t, bot, bot.WithUpdate("Fix the login bug"), "a title that is not an update")

	person := Sample(item.KindPR)
	assert.Equal(t, person, person.WithUpdate("Bump lodash from 1.0.0 to 2.0.0"), "a person's pull request")

	issue := Sample(item.KindIssue)
	issue.IsBot = true
	assert.Equal(t, issue, issue.WithUpdate("Bump lodash from 1.0.0 to 2.0.0"), "an issue")
}

func TestSanitizedCleansTheDependencyFields(t *testing.T) {
	t.Parallel()

	d := Data{Dependency: "a\nb\u202e", FromVersion: strings.Repeat("1", 300), ToVersion: " 2 ", UpdateType: "major\t"}
	clean := d.sanitized()

	assert.Equal(t, "a b", clean.Dependency)
	assert.Equal(t, "2", clean.ToVersion)
	assert.Equal(t, "major", clean.UpdateType)
	assert.LessOrEqual(t, len([]rune(clean.FromVersion)), maxTitleRunes+1)
}

// TestAutopilotVariablesAreSanitizedAndCapped holds a routine's name and trigger to one
// line of plain text at most 80 characters long, and its try to a sane number.
func TestAutopilotVariablesAreSanitizedAndCapped(t *testing.T) {
	t.Parallel()

	d := Sample(item.KindPR)
	d.Routine = "Fix\nchecks\u202e " + strings.Repeat("x", 200)
	d.Trigger = "Checks\tfail\r\nnow"
	d.Attempt = 5000

	got := d.sanitized()
	assert.NotContains(t, got.Routine, "\n")
	assert.NotContains(t, got.Routine, "\u202e")
	assert.LessOrEqual(t, len([]rune(got.Routine)), maxRoutineRunes)
	assert.Equal(t, "Checks fail now", got.Trigger)
	assert.Equal(t, maxAttempt, got.Attempt)

	d.Attempt = -3
	assert.Zero(t, d.sanitized().Attempt)

	values := d.Values()
	assert.Equal(t, "Checks fail now", values["Trigger"])
	assert.Equal(t, "false", values["Unattended"])
}
