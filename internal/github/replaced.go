package github

// A workflow run can be replaced on its own commit: when a workflow sets `concurrency:
// cancel-in-progress`, a newer run of it on the same commit, as a second pull_request event
// seconds after the first starts, cancels the older one. The canceled run's check runs
// stay on the commit beside the newer run's, and GitHub's rollup fails on each one
// (CheckRunCanceled), and on a job that still ran to report the others' results, as an
// "All tests passed" job that needs them: its state reads FAILURE though the newer run
// speaks for the workflow. GitHub's merge box and its required checks read only the newest
// check run of a name, so a replaced run's check run counts as skipped, not as it ended,
// when GitHub canceled it, since it never ran to a verdict, or when a newer run of its
// workflow has a check run of the same name, which speaks for it. A replaced run's other
// check runs count as GitHub counts them.
//
// The review sheet's list, the check names, and a merge past the rules read each check run
// with its name and suite, and mark each replaced one (replacedIn). A card reads the
// rollup's counts by state, not its checks, and its suites, so it can only tell that every
// failed check run belongs to a run a newer, finished run of its workflow replaced
// (failuresReplaced), and counts them all as skipped then; or, short of that, that every
// canceled run is replaced (canceledReplaced), and counts those as skipped.

// CheckRunCanceled is the conclusion of a check run, and of a check suite, that GitHub
// canceled.
const CheckRunCanceled = "CANCELLED" //nolint:misspell // GitHub's enum value

// RollupFailure is the rollup's state while a check or status failed.
const RollupFailure = "FAILURE"

// graphQLWorkflow is a GitHub Actions workflow: its ID and name.
type graphQLWorkflow struct {
	DatabaseID int64  `json:"databaseId"`
	Name       string `json:"name"`
}

// workflowKey names a workflow by its ID, or by its name where GitHub gave no ID. The zero
// key is no workflow, as an app's own suite has.
type workflowKey struct {
	id   int64
	name string
}

// key returns the workflow's key, the zero key for nil.
func (w *graphQLWorkflow) key() workflowKey {
	switch {
	case w == nil:
		return workflowKey{}
	case w.DatabaseID > 0:
		return workflowKey{id: w.DatabaseID}
	default:
		return workflowKey{name: w.Name}
	}
}

// newestSuites holds, for each workflow with a run on a commit, the ID of its newest run's
// check suite. GitHub numbers suites in the order it makes them, one for each run.
type newestSuites map[workflowKey]int64

// add notes a check suite of a workflow's run; a suite without a workflow or an ID is none.
func (n newestSuites) add(w workflowKey, suite int64) {
	if w == (workflowKey{}) || suite <= 0 {
		return
	}

	n[w] = max(n[w], suite)
}

// replaced reports a check suite of a workflow's run that a newer run of the workflow
// replaced on the commit.
func (n newestSuites) replaced(w workflowKey, suite int64) bool {
	return w != (workflowKey{}) && suite > 0 && n[w] > suite
}

// replacedRun reports a check run GitHub canceled in a suite a newer run of its workflow
// replaced, which never ran to a verdict.
func (n newestSuites) replacedRun(conclusion string, w workflowKey, suite int64) bool {
	return conclusion == CheckRunCanceled && n.replaced(w, suite)
}

// checkKey names a check run by the workflow whose run holds it and its own name.
type checkKey struct {
	workflow workflowKey
	name     string
}

// newestNames holds, for each name a workflow's check runs on a commit have, the ID of the
// newest of its runs' check suites that has a check run of that name.
type newestNames map[checkKey]int64

// add notes a check run named name in a suite of a workflow's run; one in a suite without a
// workflow or an ID is none.
func (n newestNames) add(w workflowKey, name string, suite int64) {
	if w == (workflowKey{}) || suite <= 0 {
		return
	}

	k := checkKey{workflow: w, name: name}
	n[k] = max(n[k], suite)
}

// superseded reports a check run named name, in a suite of a workflow's run, that a check
// run of the same name in a newer run of the workflow speaks for.
func (n newestNames) superseded(w workflowKey, name string, suite int64) bool {
	return w != (workflowKey{}) && suite > 0 && n[checkKey{workflow: w, name: name}] > suite
}

// commitRuns is what a read tells of the workflow runs on a commit: each workflow's newest
// run, and the newest run of each that has a check run of each name.
type commitRuns struct {
	suites newestSuites
	names  newestNames
}

// replaced reports a check run named name with conclusion, in a suite of a workflow's run,
// that a newer run of the workflow replaced: GitHub canceled it, or the newer run has a
// check run of the same name, which speaks for it.
func (r commitRuns) replaced(w workflowKey, suite int64, name, conclusion string) bool {
	return r.suites.replacedRun(conclusion, w, suite) || r.names.superseded(w, name, suite)
}

// suiteHolder is a rollup's node as a query reads it, which names its check run's suite:
// nil for a status or a null node.
type suiteHolder interface {
	suite() *graphQLCheckSuite
}

// namedRun is a rollup's node that also names its check run; runName is only asked of a
// node whose suite isn't nil.
type namedRun interface {
	suiteHolder
	runName() string
}

// runsOf notes, among newest, the runs of the nodes' suites, and the newest run with a
// check run of each name, and returns both.
func runsOf[T namedRun](newest newestSuites, nodes []T) commitRuns {
	runs := commitRuns{suites: newest, names: newestNames{}}

	for _, n := range nodes {
		s := n.suite()
		if s == nil {
			continue
		}

		w := s.workflowKey()
		runs.suites.add(w, s.DatabaseID)
		runs.names.add(w, n.runName(), s.DatabaseID)
	}

	return runs
}

// newestOf notes the runs of the head commit's suites that GitHub gave a workflow and an ID,
// skipping nulls.
func newestOf(suites []*graphQLSuite) newestSuites {
	out := newestSuites{}

	for _, s := range suites {
		if s != nil {
			out.add(s.workflowKey(), s.DatabaseID)
		}
	}

	return out
}

// workflowKey is the key of the workflow whose run the suite is, the zero key for a suite
// without a run.
func (s *graphQLSuite) workflowKey() workflowKey {
	if s == nil || s.WorkflowRun == nil {
		return workflowKey{}
	}

	return s.WorkflowRun.Workflow.key()
}

// canceledReplaced reports whether every check run GitHub canceled on the head commit
// belongs to a replaced run, told from the commit's suites alone, since a rollup's counts
// say how many it canceled, not whose. A suite that ended passing, neutral, or skipped holds
// none, nor does a run held for approval, which ran no check; one that ended any other way
// can. A suite still going is taken to hold none: a job canceled in a run still going is a
// matrix's fail-fast, beside the failure that ends the run, or a job a newer run of its
// concurrency group canceled. So it holds when every suite that ended another way was
// replaced and there is at least one, and never when the commit has more suites than were
// read.
func (h graphQLHeadSuites) canceledReplaced(fork bool) bool {
	suites := h.suites()
	if h.partial() {
		return false
	}

	newest := newestOf(suites)
	found := false

	for _, s := range suites {
		if s == nil || !s.mayHoldCanceled(fork) {
			continue
		}

		if !newest.replaced(s.workflowKey(), s.DatabaseID) {
			return false
		}

		found = true
	}

	return found
}

// mayHoldCanceled reports a suite that ended in a conclusion a canceled check run can end
// a suite in: not passing, neutral, or skipped, and not a run held for approval.
func (s *graphQLSuite) mayHoldCanceled(fork bool) bool {
	switch s.Conclusion {
	case "", RollupSuccess, "NEUTRAL", "SKIPPED":
		return false
	default:
		return s.hold(fork) == holdNone
	}
}

// failuresReplaced reports whether every check run that can have failed on the head commit
// belongs to a run that a newer run of its workflow, now finished, replaced, told from the
// commit's suites alone, since a rollup's counts say how many failed, not whose. The newer
// run ran the workflow's jobs again on the same commit, so it has a check run of each name
// the older one has, which speaks for it (commitRuns.replaced). A suite that ended in a
// conclusion a failed check run can end a suite in (mayHoldCanceled) can hold one, and so
// can one still going that has started, as a run whose job failed while others go on; one
// not started, as an app's suite that never runs stays, holds none. So it holds when each
// suite that can hold one was replaced by a newer run that finished (finishedRun) and there
// is at least one, and never when the commit has more suites than were read.
func (h graphQLHeadSuites) failuresReplaced(fork bool) bool {
	suites := h.suites()
	if h.partial() {
		return false
	}

	newest, finished := newestOf(suites), finishedRuns(suites)
	found := false

	for _, s := range suites {
		if s == nil || !s.mayHoldFailed(fork) {
			continue
		}

		w := s.workflowKey()
		if !newest.replaced(w, s.DatabaseID) || !finished[newest[w]] {
			return false
		}

		found = true
	}

	return found
}

// mayHoldFailed reports a suite that can hold a failed check run: it ended in a conclusion
// one can end a suite in (mayHoldCanceled), or it is still going and has started, its
// status not one of a suite yet to start (QUEUED, REQUESTED, or PENDING). A suite whose
// status wasn't read counts as started.
func (s *graphQLSuite) mayHoldFailed(fork bool) bool {
	if s.Conclusion != "" {
		return s.mayHoldCanceled(fork)
	}

	switch s.Status {
	case "QUEUED", "REQUESTED", "PENDING":
		return false
	default:
		return true
	}
}

// finishedRuns holds the IDs of the suites of workflow runs that finished (finishedRun).
func finishedRuns(suites []*graphQLSuite) map[int64]bool {
	out := map[int64]bool{}

	for _, s := range suites {
		if s.finishedRun() {
			out[s.DatabaseID] = true
		}
	}

	return out
}

// finishedRun reports a suite of a workflow's run that ended, not held for approval, so its
// jobs ran to their own verdicts.
func (s *graphQLSuite) finishedRun() bool {
	return s != nil && s.Conclusion != "" && !s.heldRun() && s.workflowKey() != (workflowKey{})
}

// settledState is the overall state of checks none of which failed: PENDING while a check
// or status is still to report, EXPECTED while only a status GitHub expects is, and SUCCESS
// once every one passed or was skipped.
func settledState(pending, expected int) string {
	switch {
	case pending > expected:
		return RollupPending
	case expected > 0:
		return RollupExpected
	default:
		return RollupSuccess
	}
}
