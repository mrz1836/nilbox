package github

// A workflow run can be replaced on its own commit: when a workflow sets `concurrency:
// cancel-in-progress`, a newer run of it on the same commit, as a second pull_request event
// seconds after the first starts, cancels the older one. The canceled run's check runs
// stay on the commit beside the newer run's, and GitHub's rollup fails on each one
// (CheckRunCanceled): its state reads FAILURE though the newer run speaks for the
// workflow. A check run GitHub canceled in a run that a newer run of its workflow replaced
// never ran to a verdict on the commit, so it counts as skipped, not failed. Every other
// outcome of a replaced run counts as GitHub counts it: a failure is a verdict on the same
// code.
//
// The review sheet's list, the check names, and a merge past the rules read each check run
// with its suite, and mark each replaced one (replacedIn). A card reads the rollup's counts
// by state, not its checks, and its suites, so it can only tell that every canceled run is
// replaced (canceledReplaced), and counts them all as skipped then.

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

// suiteHolder is a rollup's node as a query reads it, which names its check run's suite:
// nil for a status or a null node.
type suiteHolder interface {
	suite() *graphQLCheckSuite
}

// noteSuites notes the runs of the nodes' suites among newest, and returns it.
func noteSuites[T suiteHolder](newest newestSuites, nodes []T) newestSuites {
	for _, n := range nodes {
		n.suite().noteIn(newest)
	}

	return newest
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
