package prompts

import (
	"slices"
	"strings"
	"text/template/parse"

	"github.com/mrz1836/nilbox/internal/textutil"
)

// A prompt for a failed workflow run is a prompt for repositories whose text uses one of the
// run's variables (UsesRun), as the Fix failed run starter's does: nothing else marks it, so
// a prompt file needs no field for it, and a build from before them reads one as a prompt for
// repositories with a variable it doesn't know, which it refuses to launch. A launch with one
// names the run it fixes, and the Deps page offers none.

const (
	// runTaskPrefix starts a failed run's fix's task, run-<slug>-<YYYYMMDD>.
	runTaskPrefix = "run-"

	// fallbackRunSlug names a run whose workflow and ref hold nothing a slug can.
	fallbackRunSlug = "workflow"

	// maxFailedJobsRunes caps the list of a run's failed jobs.
	maxFailedJobsRunes = 600
)

// Run is a failed workflow run as a prompt is filled in with it. Every field is a plain
// value.
type Run struct {
	// ID is GitHub's ID of the run, and URL its page.
	ID  int64
	URL string

	// Workflow is the workflow's name, and File its file in the repository.
	Workflow string
	File     string

	// Ref is the branch or the tag it ran on, OnTag whether that is a tag, and Commit the
	// commit's full SHA.
	Ref    string
	OnTag  bool
	Commit string

	// Event is what started it, in GitHub's words, such as push.
	Event string

	// Jobs are the jobs that failed.
	Jobs []RunJob
}

// RunJob is one failed job of a workflow run: its name, and the first step of it that
// failed, "" when that isn't known.
type RunJob struct {
	Name string
	Step string
}

// String is the job as the list of failed jobs names it, as in "Lint (at Run the linter)".
func (j RunJob) String() string {
	if j.Step == "" {
		return j.Name
	}

	return j.Name + " (at " + j.Step + ")"
}

// WithRun fills in the failed workflow run a launch fixes, beside its repository's values.
func (d Data) WithRun(r Run) Data {
	jobs := make([]string, 0, len(r.Jobs))
	for _, j := range r.Jobs {
		jobs = append(jobs, j.String())
	}

	d.RunID, d.RunURL, d.Workflow, d.WorkflowFile = r.ID, r.URL, r.Workflow, r.File
	d.RunRef, d.RunOnTag, d.RunCommit, d.RunEvent = r.Ref, r.OnTag, r.Commit, r.Event
	d.FailedJobs = strings.Join(jobs, ", ")

	return d
}

// sanitizeRun makes the failed run's texts in d single lines of plain text, cut to their
// limits, and keeps its commit only when it is a commit's ID.
func sanitizeRun(d *Data) {
	for _, field := range []*string{&d.RunURL, &d.Workflow, &d.WorkflowFile, &d.RunRef, &d.RunEvent} {
		*field = textutil.Clip(sanitizeLine(*field), maxTitleRunes)
	}

	d.FailedJobs = textutil.Clip(sanitizeLine(d.FailedJobs), maxFailedJobsRunes)
	d.RunCommit = CommitID(sanitizeLine(d.RunCommit))
}

// runSheet returns the variables a failed workflow run's fix fills in, beside a
// repository's, in cheat sheet order.
func runSheet() []Variable {
	return []Variable{
		{Name: "RunID", Group: groupRun, Type: typeNumber, Description: "GitHub's ID of the run, as gh run view takes it"},
		{Name: "RunURL", Group: groupRun, Type: typeText, Description: "The run's page on GitHub"},
		{Name: "Workflow", Group: groupRun, Type: typeText, Description: "The workflow's name, such as CI"},
		{
			Name: "WorkflowFile", Group: groupRun, Type: typeText,
			Description: "The workflow's file, such as .github/workflows/ci.yml",
		},
		{Name: "RunRef", Group: groupRun, Type: typeText, Description: "The branch or the tag it ran on"},
		{Name: "RunOnTag", Group: groupRun, Type: typeYesNo, Description: "It ran on a tag, as a release's does"},
		{Name: "RunCommit", Group: groupRun, Type: typeText, Description: "The commit it ran on"},
		{Name: "RunEvent", Group: groupRun, Type: typeText, Description: "What started it, such as push or schedule"},
		{
			Name: "FailedJobs", Group: groupRun, Type: typeText,
			Description: "The jobs that failed, each with the step that did, separated by commas, or empty",
		},
	}
}

// UsesRun reports whether body, a prompt's text, uses a failed run's variable anywhere, as
// a prompt for failed workflow runs does; false for a text that doesn't parse.
func UsesRun(body string) bool {
	tmpl, err := newTemplate().Parse(body)
	if err != nil {
		return false
	}

	return usesRun(tmpl.Root)
}

// usesRun reports whether the node n, or any node under it, names a failed run's variable.
func usesRun(n parse.Node) bool {
	return slices.ContainsFunc(runSheet(), func(v Variable) bool { return usesField(n, v.Name) })
}

// RunTask is the task of a fix of the workflow's failed run on ref, on day (YYYYMMDD, the
// user's): run-<slug>-<day>, the base of the fix's worktree's name, as AlertTask is a
// security alert's. The slug names the workflow and the ref, by AlertSlug's rules: CI on main
// is ci-main, and Release on v1.4.3 is release-v1-4-3.
func RunTask(workflow, ref, day string) string {
	slug := fallbackRunSlug
	if named := workflow + " " + ref; slugRun.MatchString(strings.ToLower(named)) {
		slug = slugOf(named)
	}

	return runTaskPrefix + slug + "-" + day
}

// sampleRun is a made-up failed run: a repository's checks on its default branch.
func sampleRun() Run {
	return Run{
		ID: 1000000004, URL: "https://github.com/acme-org/example-repo/actions/runs/1000000004", Workflow: "CI",
		File: ".github/workflows/ci.yml", Ref: "main", Commit: sampleHeadCommit, Event: `push`,
		Jobs: []RunJob{{Name: "Lint", Step: "Run the linter"}},
	}
}

// SampleRun returns made-up data for a failed workflow run of the sample repository, used
// to check a prompt for failed runs and to preview it. The session starts in the clone.
func SampleRun() Data {
	return SampleRepo().WithRun(sampleRun())
}

// sampleRunWorktree is the worktree a fix of the sample run starts in, named as a fix names
// its own.
func sampleRunWorktree() string {
	r := sampleRun()

	return RunTask(r.Workflow, r.Ref, sampleTaskDay)
}

// sampleRunVariants returns the sample run, as is, on a tag, and with its optional text
// empty, each in the clone and in its own worktree.
func sampleRunVariants() []Data {
	tagged := sampleRun()
	tagged.Workflow, tagged.Ref, tagged.OnTag = "Release", "v1.4.3", true

	bare := SampleRepo().WithRun(Run{ID: tagged.ID, URL: tagged.URL})
	bare.DefaultBranch, bare.Remote = "", ""

	out := make([]Data, 0, 6)

	for _, base := range []Data{SampleRun(), SampleRepo().WithRun(tagged), bare} {
		out = append(out, base.WithWorktree(""), base.WithWorktree(sampleRunWorktree()))
	}

	return out
}
