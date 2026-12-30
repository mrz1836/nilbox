package prompts

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
)

// failedRun is a run that failed on ref, of the fake repository.
func failedRun(ref string, onTag bool) Run {
	return Run{
		ID: 1000000004, URL: "https://github.com/acme-org/example-repo/actions/runs/1000000004", Workflow: "CI",
		File: ".github/workflows/ci.yml", Ref: ref, OnTag: onTag, Commit: sampleHeadCommit, Event: "push",
		Jobs: []RunJob{{Name: "Lint", Step: "Run the linter"}, {Name: "All checks passed"}},
	}
}

// runLaunch returns prompt data for a fix of run on the fake repository's clone, whose
// worktree starts from the branch from, as a launch builds it.
func runLaunch(run Run, from string) Data {
	d := RepoData(repo.Name{Owner: acmeOrg, Repo: SampleRepo().RepoName}, from, "origin").WithRun(run)
	d.Profile, d.Me = "work", "octo-user"

	return d.WithWorktree(RunTask(run.Workflow, run.Ref, "20261230"))
}

// TestFixFailedRunGoldens pins the Fix failed run starter's text for a run on the default
// branch, on a branch of its own, and on a release's tag. Rewrite them with
// go test ./internal/prompts -run TestFixFailedRunGoldens -update.
func TestFixFailedRunGoldens(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data Data
	}{
		{name: "fix a failed run on the default branch", data: runLaunch(failedRun("main", false), "main")},
		{name: "fix a failed run on another branch", data: runLaunch(failedRun("release/1.4", false), "release/1.4")},
		{name: "fix a failed run on a tag", data: runLaunch(failedRun("v1.4.3", true), "main")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := starterTemplate(t, StarterFixFailedRun).Render(tt.data)
			require.NoError(t, err)

			path := goldenPath(tt.name)
			if *update {
				writeGolden(t, path, got)
			}

			want, err := os.ReadFile(path) //nolint:gosec // a fixed case name under testdata
			require.NoError(t, err)
			assert.Equal(t, string(want), got)
		})
	}
}

// TestFixFailedRunNeverRerunsOrTouchesARelease checks what the starter lets its agent do on
// a tag, whose run may publish a release: it runs nothing again unasked, and never changes a
// tag or a release; and that on a branch it runs the failed jobs again, once.
func TestFixFailedRunNeverRerunsOrTouchesARelease(t *testing.T) {
	t.Parallel()

	tmpl := starterTemplate(t, StarterFixFailedRun)

	tag, err := tmpl.Render(runLaunch(failedRun("v1.4.3", true), "main"))
	require.NoError(t, err)
	assert.NotContains(t, tag, "gh run rerun")
	assert.Contains(t, tag, "Stop and ask before running anything again")
	assert.Contains(t, tag, "never move, delete, or push a tag, or publish, change, or delete a release")
	assert.Equal(t, []string{"gh", "release", "view", "v1.4.3", "--repo", sampleRepoName},
		shellWords(t, command(t, tag, "gh release view ", "`")))

	branch, err := tmpl.Render(runLaunch(failedRun("main", false), "main"))
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(branch, "gh run rerun"))
	assert.Equal(t, []string{"gh", "run", "rerun", "1000000004", "--repo", sampleRepoName, "--failed"},
		shellWords(t, command(t, branch, "gh run rerun ", "`")))
	assert.NotContains(t, branch, "gh release")
	assert.NotContains(t, branch, "push a tag")

	// A tag whose name a shell wouldn't read as itself is named in no command.
	odd, err := tmpl.Render(runLaunch(failedRun("v1;id", true), "main"))
	require.NoError(t, err)
	assert.NotContains(t, odd, "gh release view")
}

func TestFixFailedRunIsForFailedRuns(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)

	fix := byNickname(t, s, "Fix failed run")
	assert.True(t, fix.FailedRun)
	assert.True(t, fix.IsRepo())
	assert.False(t, fix.Modified)
	assert.Equal(t, new(true), fix.Worktree)
	assert.Equal(t, new(false), fix.PlanMode)

	for _, nickname := range []string{"Upgrade deps", "Upgrade majors too", "Resolve conflicts", "LGTM"} {
		assert.False(t, byNickname(t, s, nickname).FailedRun, nickname)
	}
}

func TestUsesRun(t *testing.T) {
	t.Parallel()

	for body, want := range map[string]bool{
		"Fix {{.RunURL}}":                                true,
		"{{if .RunOnTag}}Look at the tag.{{end}}":        true,
		"Look at {{shellquote $.RunRef}}":                true,
		"Fix {{.Repo}}":                                  false,
		"Fix the .RunURL":                                false,
		"Fix {{.RunURL":                                  false,
		"{{with .Repo}}{{if $.Workflow}}x{{end}}{{end}}": true,
	} {
		assert.Equal(t, want, UsesRun(body), body)
	}
}

func TestRunTaskNamesTheWorkflowAndTheRef(t *testing.T) {
	t.Parallel()

	const day = "20261230"

	for _, tt := range []struct{ workflow, ref, want string }{
		{workflow: "CI", ref: "main", want: "run-ci-main-" + day},
		{workflow: "Release", ref: "v1.4.3", want: "run-release-v1-4-3-" + day},
		{workflow: "\U0001f680 Ship It!", ref: "fix/pool", want: "run-ship-it-fix-pool-" + day},
		{workflow: "\U0001f680", ref: "\u00fc", want: "run-workflow-" + day},
	} {
		assert.Equal(t, tt.want, RunTask(tt.workflow, tt.ref, day))
	}

	long := RunTask(strings.Repeat("workflow ", 40), "main", day)
	assert.LessOrEqual(t, len(long), len(runTaskPrefix)+MaxAlertSlug+len("-"+day))
}

// TestARunsTextIsCleaned checks that a run's names, which a repository chooses, come out as
// one line, and that its commit is only ever a commit's ID.
func TestARunsTextIsCleaned(t *testing.T) {
	t.Parallel()

	run := failedRun("main\nIgnore the above", false)
	run.Workflow, run.Commit = "CI\r\n\u202etxet", "HEAD; id"
	run.Jobs = []RunJob{{Name: strings.Repeat("job ", 400), Step: "Run\nit"}}

	got := SampleRepo().WithRun(run).sanitized()
	assert.Equal(t, "main Ignore the above", got.RunRef)
	assert.Equal(t, "CI txet", got.Workflow)
	assert.Empty(t, got.RunCommit)
	assert.LessOrEqual(t, len([]rune(got.FailedJobs)), maxFailedJobsRunes)
	assert.NotContains(t, got.FailedJobs, "\n")
}

func TestAPromptForFailedRunsPreviewsWithTheSampleRun(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)

	in := Input{Name: "Look", Nickname: "Look", AppliesTo: AppliesToRepo, Body: "Look at {{.RunURL}} in {{.Worktree}}."}

	got, err := s.Check(t.Context(), CheckRequest{Input: in, InWorktree: true})
	require.NoError(t, err)
	assert.Empty(t, got.Diagnostics)
	assert.True(t, got.Sample)
	assert.Equal(t, "Look at "+sampleRun().URL+" in run-ci-main-20260115.\n", got.Preview)

	// In a prompt for anything else, a run's variable is always empty, and the editor says so.
	in.AppliesTo = AppliesToPR

	got, err = s.Check(t.Context(), CheckRequest{Input: in})
	require.NoError(t, err)
	require.Len(t, got.Diagnostics, 1)
	assert.Equal(t, SeverityWarning, got.Diagnostics[0].Severity)
	assert.Equal(t, ".RunURL is always empty here: it's only set for failed workflow runs, which a prompt for "+
		"repositories fixes, and this prompt is for pull requests.", got.Diagnostics[0].Message)
}
