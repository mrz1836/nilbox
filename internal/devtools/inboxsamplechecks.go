package devtools

import (
	"fmt"
	"hash/fnv"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
)

// The checks of the sample pull requests. Most settled a few minutes after their pull
// request's last update, before the samples start. A few still run when they start, and
// each of those settles on a schedule counted from the start: the i-th of pendingPulls
// once (i+1) times pendingStep has passed, its runs finishing one by one until then, and
// the one at pendingFails failing. A run that fails finishes last, so the checks read
// PENDING until they all end and FAILURE only then.

// pendingStep is how far apart the checks still running at the start settle, and
// pendingFails which of them fail.
const (
	pendingStep  = 2 * time.Minute
	pendingFails = 2
)

// runStagger is how far apart a pull request's runs start, and runStep how far apart they
// finish, one after another.
const (
	runStagger = 5 * time.Second
	runStep    = 15 * time.Second
)

// checkRun is one of a repository's checks: its name, the workflow and the app it runs in,
// whether the base branch requires it, and whether it is a commit status rather than a
// check run.
type checkRun struct {
	name     string
	workflow string
	app      string
	required bool
	status   bool
}

// checkRuns are the checks a repository in lang runs on each pull request: the CI
// workflow's jobs, code scanning on Go, and a coverage status on TypeScript. The test job
// is always the second, the one that fails.
func checkRuns(lang string) []checkRun {
	ci := func(name string, required bool) checkRun {
		return checkRun{name: name, workflow: "CI", app: "GitHub Actions", required: required}
	}

	switch lang {
	case "Go":
		return []checkRun{
			ci("build", true), ci("test", true), ci("lint", false), ci("vet", false),
			{name: "Analyze (go)", workflow: "CodeQL", app: "GitHub Actions"},
		}
	case "TypeScript":
		return []checkRun{
			ci("build", true), ci("test", true), ci("lint", false), ci("typecheck", true),
			{name: "codecov/patch", status: true},
			ci("e2e (chromium)", false),
		}
	case "Python":
		return []checkRun{ci("test (3.12)", true), ci("test (3.13)", true), ci("lint", false), ci("mypy", false)}
	default:
		return []checkRun{ci("build", true), ci("test", true), ci("lint", false)}
	}
}

// checkPlan is how a sample pull request's checks run: its runs, when the first starts and
// when they have all settled, the one that fails (-1 when they pass) and the one skipped
// (-1 when none is), the workflow runs GitHub holds rather than runs, and where its
// repository's pages are.
type checkPlan struct {
	runs   []checkRun
	start  time.Time
	settle time.Time
	fails  int
	skips  int
	held   []github.HeldRun
	repo   string
	seed   uint32
}

// at is the checks on head as they stand at at, as FetchChecks reads them, every one
// read: a run not finished by then still runs, and the whole is PENDING while one does,
// FAILURE once one failed, and SUCCESS otherwise; with no runs, none at all.
func (p checkPlan) at(at time.Time, head string) github.HeadChecks {
	out := github.HeadChecks{Head: head, Checks: make([]github.HeadCheck, 0, len(p.runs)), Complete: true}

	for j := range p.runs {
		out.Checks = append(out.Checks, p.check(j, at))
	}

	out.Rollup = rollup(out.Checks)

	return out
}

// counts are the checks at at as the details count them: by outcome, with the state
// they add up to, and the runs held for a maintainer's approval, which no state counts.
func (p checkPlan) counts(at time.Time, head string) github.Checks {
	h := p.at(at, head)
	out := github.Checks{State: h.Rollup, Rollup: h.Rollup, Awaiting: len(p.held), Held: slices.Clone(p.held)}

	for _, c := range h.Checks {
		switch c.Outcome {
		case github.CheckPassed:
			out.Passed++
		case github.CheckFailed:
			out.Failed++
		case github.CheckSkipped:
			out.Skipped++
		default:
			out.Pending++
		}
	}

	return out
}

// check is the j-th run as it stands at at: running until it finishes, then with its
// conclusion.
func (p checkPlan) check(j int, at time.Time) github.HeadCheck {
	run := p.runs[j]
	started, finished := p.start.Add(time.Duration(j)*runStagger), p.finished(j)

	out := github.HeadCheck{
		Kind: github.CheckKindRun, Name: run.name, Workflow: run.workflow, App: run.app, URL: p.url(j),
		Required: new(run.required), StartedAt: started,
	}

	if run.status {
		out.Kind, out.Workflow, out.App = github.CheckKindStatus, "", ""
	}

	if at.Before(finished) {
		out.Status, out.Outcome = "IN_PROGRESS", github.CheckPending
		if run.status {
			out.Status, out.Conclusion = "", "PENDING"
		}

		return out
	}

	out.Status, out.Conclusion, out.Outcome, out.CompletedAt = "COMPLETED", "SUCCESS", github.CheckPassed, finished

	switch j {
	case p.fails:
		out.Conclusion, out.Outcome = "FAILURE", github.CheckFailed
	case p.skips:
		out.Conclusion, out.Outcome, out.StartedAt = "SKIPPED", github.CheckSkipped, finished
	}

	if run.status {
		out.Status, out.StartedAt = "", finished
	}

	return out
}

// finished is when the j-th run finishes: the last, and the one that fails, as the checks
// settle, and the others a step apart before then, in order.
func (p checkPlan) finished(j int) time.Time {
	if j == p.fails {
		return p.settle
	}

	return p.settle.Add(-time.Duration(len(p.runs)-1-j) * runStep)
}

// url is the j-th run's page: its job's in its workflow run, or the page a status links
// to.
func (p checkPlan) url(j int) string {
	if p.runs[j].status {
		return "https://coverage.example.com/" + p.repo + "/commit/" + strconv.FormatUint(uint64(p.seed), 16)
	}

	run := 9_000_000_000 + int64(p.seed)

	return fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", p.repo, run, run*3+int64(j))
}

// rollup is the state checks add up to: PENDING while one runs, FAILURE once one failed,
// SUCCESS otherwise, and "" with none.
func rollup(checks []github.HeadCheck) string {
	if len(checks) == 0 {
		return ""
	}

	state := "SUCCESS"

	for _, c := range checks {
		switch c.Outcome {
		case github.CheckPending:
			return "PENDING"
		case github.CheckFailed:
			state = "FAILURE"
		}
	}

	return state
}

// planChecks is how the checks of it run, as shape says: none on a repository that runs no
// checks, and none but the held runs on a first-timer's fork; still running at the start
// for one of pendingPulls, and settled a few minutes after its last update otherwise.
func (b *inboxBuilder) planChecks(it *inboxItem, shape pullShape) checkPlan {
	p := checkPlan{fails: -1, skips: -1, repo: it.repo.name.String(), seed: seedOf(it.item.NodeID)}

	switch {
	case shape.held:
		p.held = []github.HeldRun{{Workflow: "CI"}}

		return p
	case it.repo.noCI && shape.pending < 0:
		return p
	}

	p.runs = checkRuns(it.repo.lang)

	if shape.pending >= 0 {
		p.start = b.start.Add(-time.Minute)
		p.settle = b.start.Add(time.Duration(shape.pending+1) * pendingStep)
	} else {
		p.settle = it.item.UpdatedAt.Add(time.Duration(4+it.seq%7) * time.Minute)
		if p.settle.After(b.start) {
			p.settle = b.start
		}

		p.start = p.settle.Add(-time.Duration(len(p.runs)+4) * runStep)
	}

	if shape.failing {
		p.fails = 1
	}

	if last := len(p.runs) - 1; it.seq%4 == 0 && !p.runs[last].required && !p.runs[last].status {
		p.skips = last
	}

	return p
}

// seedOf is a number of the samples' own making from id, the same each time.
func seedOf(id string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))

	return h.Sum32()
}

// prSize is how much a pull request changes: lines added and removed, and files.
type prSize struct {
	additions int
	deletions int
	files     int
}

// sizeOf is a pull request's size, from one line in one file to thousands in dozens, as k
// picks: most change a few files.
func sizeOf(k int) prSize {
	classes := []prSize{
		{additions: 4, deletions: 1, files: 1},
		{additions: 38, deletions: 12, files: 3},
		{additions: 126, deletions: 40, files: 6},
		{additions: 412, deletions: 155, files: 14},
		{additions: 1380, deletions: 610, files: 31},
		{additions: 5220, deletions: 2875, files: 72},
	}

	weights := []int{0, 1, 1, 1, 2, 2, 2, 3, 4, 5}
	c := classes[weights[(k*7+3)%len(weights)]]

	return prSize{
		additions: c.additions + (k*17)%(c.additions/2+1), deletions: c.deletions + (k*5)%(c.deletions/2+1),
		files: c.files + (k*3)%(c.files/2+1),
	}
}

// filePlan is what a sample pull request's changed files are: how many, the sensitive
// ones first, then files of its repository's language, or the thousands a regenerated
// client changes (huge).
type filePlan struct {
	total     int
	sensitive []string
	lang      string
	seed      int
	huge      bool
}

// listed are the files GitHub lists: every one, or the first listedFilesMax of a pull
// request that changes more, and whether that is every one.
func (p filePlan) listed() ([]github.ChangedFile, bool) {
	n := min(p.total, listedFilesMax)
	out := make([]github.ChangedFile, 0, n)

	for j := range n {
		out = append(out, p.file(j))
	}

	return out, n == p.total
}

// file is the j-th changed file: a sensitive one, changed in place, or one of the
// repository's own, most changed in place and now and then added, renamed, or removed.
func (p filePlan) file(j int) github.ChangedFile {
	if j < len(p.sensitive) {
		return github.ChangedFile{Path: p.sensitive[j], Status: "modified"}
	}

	j -= len(p.sensitive)

	if p.huge {
		return github.ChangedFile{Path: fmt.Sprintf("gen/client/model_%04d.go", j), Status: "added"}
	}

	file := github.ChangedFile{Path: p.plainPath(j), Status: "modified"}

	switch {
	case j%9 == 4:
		file.Status = "added"
	case j%17 == 8:
		file.Status, file.PreviousPath = "renamed", path.Join(path.Dir(file.Path), "old_"+path.Base(file.Path))
	case j%23 == 11:
		file.Status = "removed"
	}

	return file
}

// plainPath is the j-th of the repository's own files a pull request changes, none of them
// a file the inbox flags: the names of its language's in one of its folders, then in the
// next, each pair once, then the same again numbered.
func (p filePlan) plainPath(j int) string {
	dirs, names := filePool(p.lang)
	n := len(dirs) * len(names)
	q, round := j%n, j/n
	name := names[(q+p.seed)%len(names)]

	if round > 0 {
		ext := path.Ext(name)
		name = strings.TrimSuffix(name, ext) + "_" + strconv.Itoa(round) + ext
	}

	return dirs[(q/len(names)+p.seed)%len(dirs)] + "/" + name
}

// filePool is the folders and file names of a repository in lang, none of them one the
// inbox flags.
func filePool(lang string) (dirs, names []string) {
	pools := map[string][2][]string{
		"Go": {
			{"internal/api", "internal/store", "internal/worker", "pkg/client", "cmd/server"},
			{"handler.go", "handler_test.go", "service.go", "service_test.go", "retry.go", "config.go"},
		},
		"TypeScript": {
			{"src/components", "src/pages", "src/lib", "src/hooks"},
			{"Table.tsx", "Table.test.tsx", "format.ts", "api.ts", "useSession.ts", "theme.css"},
		},
		"Python": {{"pipeline", "tests", "models"}, {"extract.py", "transform.py", "load.py", "test_transform.py"}},
		"HCL":    {{"modules/network", "modules/database", "envs/staging"}, {"main.tf", "variables.tf", "outputs.tf"}},
		"Swift":  {{"App/Sources", "App/Views", "AppTests"}, {"Store.swift", "ContentView.swift", "Formatter.swift"}},
		"Kotlin": {{"app/src/main/kotlin/inventory", "app/src/test/kotlin/inventory"}, {"Sync.kt", "Stock.kt", "Api.kt"}},
		"Rust":   {{"src", "src/index", "tests"}, {"lib.rs", "query.rs", "tokenize.rs", "merge.rs"}},
		"HTML":   {{"templates/receipts", "templates/accounts"}, {"index.html", "plain.txt", "styles.css"}},
		"Nix":    {{"hosts/nas", "hosts/router", "modules"}, {"default.nix", "hardware.nix", "services.nix"}},
		"Shell":  {{"git", "vim", "tmux"}, {"config", "aliases", "colors"}},
	}

	if pool, ok := pools[lang]; ok {
		return pool[0], pool[1]
	}

	return []string{"notes", "drafts"}, []string{"ideas.md", "reading.md", "todo.md"}
}
