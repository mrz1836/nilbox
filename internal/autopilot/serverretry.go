package autopilot

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/mrz1836/nilbox/internal/autopilot/internal/queries"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// A GitHub write that GitHub failed of its own (ErrGitHubServer: a server error, a rate
// limit, or no answer in full) is sent again, later each time: serverRetryFirst after the
// first failure, then twice as long after each one in a row, never longer than
// serverRetryMost, up to maxServerRetries times (about two hours in all). Each failed try is
// a run of its own, ended failed and counted as no try, and the step waits at the action
// that failed (BlockGitHubError) until its next try is due, kept with the step so a restart
// keeps it. Once the last try fails too, the step fails as it would on any other error.
const (
	serverRetryFirst = time.Minute
	serverRetryMost  = 30 * time.Minute
	maxServerRetries = 8
)

// serverRetry is a GitHub write of a step that GitHub failed of its own and that is sent
// again: how many tries failed so far, when the first of them started (what the write
// posts is looked for since then before it is posted again), when the next may go, and
// why the last failed.
type serverRetry struct {
	Count int       `json:"count"`
	Since time.Time `json:"since"`
	Next  time.Time `json:"next"`
	Error string    `json:"error"`
}

// serverRetryAfter is how long after the n-th failure in a row (n from 1) the write is
// tried again: a minute, then twice as long each time, up to serverRetryMost.
func serverRetryAfter(n int) time.Duration {
	d := serverRetryFirst

	for i := 1; i < n && d < serverRetryMost; i++ {
		d *= 2
	}

	return min(d, serverRetryMost)
}

// serverFailed records the run runID of m's step sr that GitHub failed of its own, when it
// may be tried again, and reports whether it did: the run ends failed, counted as no try,
// and the step waits at its action until the next try is due. It records nothing, and
// reports false, for any other error, and for the try after the last, which fails the step
// as any error does.
func (e *Engine) serverFailed(ctx context.Context, q *queries.Queries, m *match, sr *stepRun, runID int64, err error,
	now time.Time,
) (bool, error) {
	if !errors.Is(err, ErrGitHubServer) || runID == 0 {
		return false, nil
	}

	retry := serverRetry{Since: now}
	if sr.Retry != nil {
		retry = *sr.Retry
	} else if run, getErr := q.GetRun(ctx, runID); getErr == nil {
		retry.Since = run.QueuedAt
		if run.StartedAt != nil {
			retry.Since = *run.StartedAt
		}
	}

	if retry.Count >= maxServerRetries {
		return false, nil
	}

	retry.Count++
	retry.Next, retry.Error = now.Add(serverRetryAfter(retry.Count)), err.Error()

	if endErr := e.endRunIf(ctx, q, runID, RunEnd{Outcome: RunFailed, Error: err.Error(), EndedAt: now}, false); endErr != nil {
		return false, endErr
	}

	notSent(m, sr, runID)

	sr.Retry = &retry

	m.wait(BlockGitHubError, retryWords(retry, now))

	return true, nil
}

// retryWords say that GitHub failed the write of its own, why, and when it is tried again:
// "GitHub couldn't take it just now: <why>. It tries again in 2 minutes (try 2 of 9)."
func retryWords(r serverRetry, now time.Time) string {
	in := max(r.Next.Sub(now), 0).Round(time.Minute)
	when := "in a moment"

	if in >= time.Minute {
		when = "in " + textutil.Counted(int(in/time.Minute), "minute", "minutes")
	}

	return "GitHub couldn't take it just now: " + textutil.EndSentence(r.Error) + " It tries again " + when +
		" (try " + strconv.Itoa(r.Count+1) + " of " + strconv.Itoa(maxServerRetries+1) + ")."
}

// gaveUpOnServerWords say that GitHub failed a write of its own on every try, and why the
// last failed.
func gaveUpOnServerWords(err error) string {
	return "GitHub couldn't take it on any of " + textutil.Counted(maxServerRetries+1, "try", "tries") + ": " +
		textutil.Sentence(err.Error())
}

// failedNote is the note of a step whose write failed with err: why, or, for one GitHub
// failed of its own on every try, that it did.
func failedNote(sr *stepRun, err error) string {
	if sr.Retry != nil && errors.Is(err, ErrGitHubServer) {
		return gaveUpOnServerWords(err)
	}

	return textutil.Sentence(err.Error())
}

// retryDue keeps m waiting at its step sr while the next try of a GitHub write GitHub
// failed of its own isn't due yet, and reports whether it did; a later cycle tries it.
func (p *pass) retryDue(m *match, sr *stepRun) bool {
	if sr.Retry == nil || !p.now.Before(sr.Retry.Next) {
		return false
	}

	m.wait(BlockGitHubError, retryWords(*sr.Retry, p.now))

	return true
}

// retrySince is when the first try of sr's GitHub write that GitHub failed of its own
// started, zero for a write tried for the first time.
func retrySince(sr *stepRun) time.Time {
	if sr.Retry == nil {
		return time.Time{}
	}

	return sr.Retry.Since
}

// GitHubServerError returns err marked ErrGitHubServer, its words unchanged: what core marks
// a GitHub write's error with when GitHub failed it of its own, so it is sent again later.
func GitHubServerError(err error) error {
	if err == nil {
		return nil
	}

	return serverError{err: err}
}

// serverError is a GitHub write's error marked ErrGitHubServer.
type serverError struct {
	err error
}

// Error is the error's own words.
func (e serverError) Error() string {
	return e.err.Error()
}

// Unwrap is ErrGitHubServer and the error itself.
func (e serverError) Unwrap() []error {
	return []error{ErrGitHubServer, e.err}
}
