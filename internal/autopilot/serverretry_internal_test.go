package autopilot

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAWriteGitHubFailedOfItsOwnWaitsTwiceAsLongEachTime(t *testing.T) {
	t.Parallel()

	var waits []time.Duration
	for n := 1; n <= maxServerRetries; n++ {
		waits = append(waits, serverRetryAfter(n))
	}

	assert.Equal(t, []time.Duration{
		time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute,
		30 * time.Minute, 30 * time.Minute, 30 * time.Minute,
	}, waits, "doubling, up to half an hour")

	var total time.Duration
	for _, w := range waits {
		total += w
	}

	assert.Equal(t, 2*time.Hour+time.Minute, total, "about two hours in all")
}

func TestRetryWordsSayWhyAndWhenItTriesAgain(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
	r := serverRetry{Count: 1, Next: now.Add(time.Minute), Error: "merge acme-org/example-repo#1: the GitHub API returned HTTP 500"}

	assert.Equal(t, "GitHub couldn't take it just now: merge acme-org/example-repo#1: the GitHub API returned HTTP 500. "+
		"It tries again in 1 minute (try 2 of 9).", retryWords(r, now))

	r.Count, r.Next = 4, now.Add(8*time.Minute)
	assert.Contains(t, retryWords(r, now), "It tries again in 8 minutes (try 5 of 9).")
	assert.Contains(t, retryWords(r, now.Add(9*time.Minute)), "It tries again in a moment")
}

// errBadGateway is GitHub's bad gateway, as the client words it.
var errBadGateway = errors.New("the GitHub API returned HTTP 502")

func TestGitHubServerErrorKeepsTheErrorsWords(t *testing.T) {
	t.Parallel()

	failed := errBadGateway
	err := GitHubServerError(failed)

	require.ErrorIs(t, err, ErrGitHubServer)
	require.ErrorIs(t, err, failed)
	assert.Equal(t, failed.Error(), err.Error())
	assert.NoError(t, GitHubServerError(nil))
}

func TestReopenAtGoesOnFromTheFirstStepThatFailed(t *testing.T) {
	t.Parallel()

	ended := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
	m := &match{steps: []stepRun{
		{Status: stepDone, Note: "Commented.", Ended: &ended},
		{
			Status: stepFailed, Note: "HTTP 500.", RunID: 7, Ended: &ended, Action: 1, OK: true,
			Retry: &serverRetry{Count: 8},
		},
		{Status: stepDone, Note: "Labeled.", Ended: &ended},
		{Status: stepSkipped, Note: "Only if it passed."},
	}}
	m.Step = 4

	m.reopenAt()

	assert.Equal(t, int64(1), m.Step, "at the step that failed")
	assert.Equal(t, stepDone, m.steps[0].Status, "what went before it stays done")
	assert.Equal(t, stepPending, m.steps[1].Status)
	assert.Empty(t, m.steps[1].Note)
	assert.Zero(t, m.steps[1].RunID)
	assert.Nil(t, m.steps[1].Ended)
	assert.Nil(t, m.steps[1].Retry, "its tries start afresh")
	assert.Equal(t, 1, m.steps[1].Action, "from the action that failed")
	assert.True(t, m.steps[1].OK, "the user's OK for it stands")
	assert.Equal(t, stepDone, m.steps[2].Status, "a step that went after it isn't sent again")
	assert.Equal(t, stepPending, m.steps[3].Status, "one skipped after it is decided again")

	none := &match{steps: []stepRun{{Status: stepDone}}}
	none.Step = 1
	none.reopenAt()
	assert.Equal(t, int64(1), none.Step, "a match with no failed step stays as it is")
}
