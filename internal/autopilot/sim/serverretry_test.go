package sim_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/autopilot/sim"
	"github.com/mrz1836/nilbox/internal/autopilot/spec"
	"github.com/mrz1836/nilbox/internal/autopilotprefs"
)

// GitHub failing a write of its own (a server error, a rate limit, no answer in full) is
// sent again later, a minute, then twice as long each time, as no try, until the last try
// fails the step; and Try again opens a match that ran with a step that failed again, at
// that step.

// errHTTP500 is GitHub's server error, as the client words it.
var errHTTP500 = errors.New("the GitHub API returned HTTP 500")

// errOfItsOwn is errHTTP500 as core marks it: GitHub failed the write of its own.
var errOfItsOwn = autopilot.GitHubServerError(errHTTP500)

// labelAndMerge is a routine on a pull request whose checks passed: label it, then merge
// it, as a reply then a merge does.
func labelAndMerge() spec.Spec {
	sp := mergeOnPass(false)
	sp.Steps = append([]spec.Step{{GitHub: []spec.GitHubAction{{Labels: &spec.LabelsAction{Add: []string{"queued"}}}}}},
		sp.Steps...)

	return sp
}

// mergingWhenPassed starts a sim whose #1's checks passed, with labelAndMerge's routine on
// Autopilot, switched on, and GitHub failing the next n writes with err.
func mergingWhenPassed(t *testing.T, n int, err error) *sim.Sim {
	t.Helper()

	s := sim.New(t)
	s.World.Add(sim.Item{Number: 1, Watched: true, Checks: passing, Passed: 4})
	s.GitHub.Fail(n, err)
	s.Begin()

	r := s.Save("Label and merge", labelAndMerge(), autopilotprefs.ModeAuto)
	s.Enable(r.ID, autopilot.CurrentRun)
	s.Refresh()
	s.Refresh()

	return s
}

func TestAWriteGitHubFailsOfItsOwnIsSentAgainLaterEachTimeAsNoTry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := mergingWhenPassed(t, 2, errOfItsOwn)

		tried := s.GitHub.Tried()
		require.Len(t, tried, 1, "the label went out, and GitHub failed it")
		assert.True(t, tried[0].RetrySince.IsZero(), "a first try looks for nothing")

		m := only(t, s)
		assert.Equal(t, autopilot.StateQueued, m.State)
		assert.Equal(t, autopilot.BlockGitHubError, m.BlockedBy)
		assert.Equal(t, "GitHub couldn't take it just now: the GitHub API returned HTTP 500. It tries again in 1 minute "+
			"(try 2 of 9).", m.Words)
		assert.Equal(t, 0, m.Step, "it waits at the label")
		require.Len(t, m.Runs, 1)
		assert.Equal(t, string(autopilot.RunFailed), m.Runs[0].Outcome)

		s.Advance(30*time.Second, false)
		assert.Len(t, s.GitHub.Tried(), 1, "nothing goes before its next try is due")

		// Once due, it's read again, then sent: a cycle each.
		s.Advance(2*time.Minute, false)

		tried = s.GitHub.Tried()
		require.Len(t, tried, 2, "a minute after, it's sent again")
		assert.False(t, tried[1].RetrySince.IsZero(), "the try after says since when to look for what went")
		assert.Contains(t, only(t, s).Words, "(try 3 of 9)")

		s.Advance(time.Minute, false)
		assert.Len(t, s.GitHub.Tried(), 2, "twice as long this time")

		s.Advance(3*time.Minute, false)

		require.Len(t, s.GitHub.Jobs(), 1, "the third try goes through")
		assert.Equal(t, tried[1].RetrySince, s.GitHub.Tried()[2].RetrySince, "looked for since the first try")

		s.Advance(3*time.Minute, false)
		require.Len(t, s.GitHub.Merges(), 1, "then the merge")

		m = only(t, s)
		assert.Equal(t, autopilot.StateDone, m.State, m.Words)
		assert.Equal(t, autopilot.ReasonRan, m.Reason, "the label went in the end, so nothing failed")
		assert.Equal(t, "done", m.Steps[0].Status)
		assert.Len(t, m.Runs, 4, "three tries of the label, then the merge")
	})
}

func TestAWriteGitHubFailsOfItsOwnKeepsItsNextTryAcrossARestart(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := mergingWhenPassed(t, 3, errOfItsOwn)

		s.Advance(150*time.Second, false)
		require.Len(t, s.GitHub.Tried(), 2)
		assert.Contains(t, only(t, s).Words, "(try 3 of 9)")

		s.Crash()
		s.Begin()
		s.Refresh()

		assert.Len(t, s.GitHub.Tried(), 2, "a restart doesn't send it before its next try is due")
		assert.Equal(t, autopilot.BlockGitHubError, only(t, s).BlockedBy)

		s.Advance(4*time.Minute, false)
		assert.Len(t, s.GitHub.Tried(), 3, "it goes when it was due, and GitHub fails it once more")
	})
}

func TestAWriteGitHubFailsOnEveryTryFailsItsStep(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := mergingWhenPassed(t, 9, errOfItsOwn)

		s.Advance(3*time.Hour, false)

		require.Len(t, s.GitHub.Tried(), 9, "the first try and eight more")
		assert.Empty(t, s.GitHub.Jobs())

		// The label's step failed, and the merge after it went, as after any step that fails.
		m := only(t, s)
		require.Len(t, m.Steps, 2)
		assert.Equal(t, "failed", m.Steps[0].Status)
		assert.Equal(t, "GitHub couldn't take it on any of 9 tries: The GitHub API returned HTTP 500.", m.Steps[0].Note)
		assert.Len(t, s.GitHub.Merges(), 1)
		assert.Equal(t, autopilot.StateDone, m.State, m.Words)
		assert.Equal(t, autopilot.ReasonFailed, m.Reason)
		assert.Len(t, m.Runs, 10, "each try a run of its own, then the merge")
	})
}

func TestTryAgainGoesOnFromTheStepThatFailedAndSendsNothingThatWentTwice(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := sim.New(t)
		s.World.Add(sim.Item{Number: 1, Watched: true, Checks: passing, Passed: 4})
		s.Begin()

		r := s.Save("Label and merge", labelAndMerge(), autopilotprefs.ModeAuto)

		// The label goes; the merge after it fails as an error after which GitHub may have
		// taken it, which is never sent again on its own.
		s.GitHub.OnSend(func(autopilot.GitHubSend) { s.GitHub.Fail(1, errHTTP500) })
		s.Enable(r.ID, autopilot.CurrentRun)

		for range 3 {
			s.Refresh()
		}

		s.GitHub.OnSend(nil)

		require.Len(t, s.GitHub.Jobs(), 1, "the label went")

		require.Len(t, s.GitHub.MergesTried(), 1)
		assert.Empty(t, s.GitHub.Merges())

		m := only(t, s)
		assert.Equal(t, autopilot.StateDone, m.State)
		assert.Equal(t, autopilot.ReasonFailed, m.Reason)

		s.Advance(10*time.Minute, true)
		assert.Len(t, s.GitHub.MergesTried(), 1, "a failed step isn't sent again on its own")

		opened, err := s.Service.TryAgain(t.Context(), r.ID, m.Item.ID)
		require.NoError(t, err)
		require.Len(t, opened, 1, "Try again opens it")
		assert.Equal(t, m.ID, opened[0].ID)
		assert.Equal(t, 1, opened[0].Step, "at the merge, the step that failed")
		assert.Equal(t, "done", opened[0].Steps[0].Status, "the label that went stays done")
		assert.Empty(t, opened[0].Steps[1].Status)

		s.Refresh()
		s.Refresh()

		assert.Len(t, s.GitHub.Jobs(), 1, "the label isn't sent again")
		require.Len(t, s.GitHub.Merges(), 1, "the merge goes")

		m = only(t, s)
		assert.Equal(t, autopilot.StateDone, m.State, m.Words)
		assert.Equal(t, autopilot.ReasonRan, m.Reason, "nothing failed in the end")
	})
}

func TestTryAgainOpensNothingWhereTheOccurrenceThatFailedNoLongerHolds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := sim.New(t)
		s.World.Add(sim.Item{Number: 1, Watched: true, Checks: passing, Passed: 4})
		s.GitHub.Fail(2, errHTTP500)
		s.Begin()

		r := s.Save("Label and merge", labelAndMerge(), autopilotprefs.ModeAuto)
		s.Enable(r.ID, autopilot.CurrentRun)

		for range 3 {
			s.Refresh()
		}

		m := only(t, s)
		require.Equal(t, autopilot.ReasonFailed, m.Reason, m.Words)

		// A push since: the commit whose checks passed is no longer its head.
		s.World.Push(1, sim.Commit(1, 2))
		s.Refresh()

		opened, err := s.Service.TryAgain(t.Context(), r.ID, m.Item.ID)
		require.NoError(t, err)
		assert.Empty(t, opened, "it no longer matches on that commit")
	})
}
