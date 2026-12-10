package core

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/autopilot/catalog"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/timeline"
)

// questionBody is the Question reply as the rig fills it in for its pull request.
const questionBody = "Thanks, @octo-other. I have a few questions before approving; see the comments below."

func TestAGitHubWriteGitHubFailedOfItsOwnIsMarkedToBeSentAgain(t *testing.T) {
	t.Parallel()

	r := newGHRig(t)

	r.pulls.failWrites(&github.StatusError{StatusCode: http.StatusBadGateway})

	_, err := r.send(t, r.pull, ghPullNumber, question())
	require.ErrorIs(t, err, autopilot.ErrGitHubServer, "a later try may well go through")
	assert.Contains(t, err.Error(), "HTTP 502", "its words are the error's own")
	assert.NotContains(t, err.Error(), autopilot.ErrGitHubServer.Error())

	_, err = r.steps.Merge(t.Context(), r.mergeOf(false, catalog.MergeDefault))
	require.ErrorIs(t, err, autopilot.ErrGitHubServer, "a merge's too")

	r.pulls.failWrites(errDropped)

	_, err = r.send(t, r.pull, ghPullNumber, question())
	require.ErrorIs(t, err, errDropped)
	assert.NotErrorIs(t, err, autopilot.ErrGitHubServer, "a write GitHub may have taken is never sent again on its own")
}

func TestMarkedLeavesAWriteTheAppCutOffItselfAsItIs(t *testing.T) {
	t.Parallel()

	failed := &github.StatusError{StatusCode: http.StatusInternalServerError}

	_, err := marked(t.Context())(autopilot.GitHubSent{}, failed)
	require.ErrorIs(t, err, autopilot.ErrGitHubServer)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = marked(ctx)(autopilot.GitHubSent{}, failed)
	require.NotErrorIs(t, err, autopilot.ErrGitHubServer, "a quit cut it off, not GitHub")

	sent, err := marked(t.Context())(autopilot.GitHubSent{Outcome: autopilot.GitHubSentIt}, nil)
	require.NoError(t, err)
	assert.Equal(t, autopilot.GitHubSentIt, sent.Outcome)
}

func TestPostedSinceFindsWhatTheUserPostedSinceTheFirstTry(t *testing.T) {
	t.Parallel()

	since := ghNow()
	at := func(d time.Duration) string { return since.Add(d).UTC().Format(time.RFC3339) }
	mine := func(kind timeline.Kind, d time.Duration, body string) timeline.Entry {
		return timeline.Entry{Kind: kind, At: at(d), Mine: true, Body: body}
	}

	tests := []struct {
		name  string
		entry timeline.Entry
		want  bool
	}{
		{"the comment, posted since", mine(timeline.KindComment, time.Minute, "Please rebase."), true},
		{"stamped a little before, as GitHub's clock may", mine(timeline.KindComment, -time.Minute, "Please rebase."), true},
		{"long before the first try", mine(timeline.KindComment, -time.Hour, "Please rebase."), false},
		{"with other words", mine(timeline.KindComment, time.Minute, "Please merge."), false},
		{"with Windows line ends", mine(timeline.KindComment, time.Minute, " Please rebase.\r\n"), true},
		{"cut short by the cache", timeline.Entry{
			Kind: timeline.KindComment, At: at(time.Minute), Mine: true, Body: "Please re", Trimmed: true,
		}, true},
		{"someone else's", timeline.Entry{Kind: timeline.KindComment, At: at(time.Minute), Body: "Please rebase."}, false},
		{"another kind", mine(timeline.KindLabeled, time.Minute, "Please rebase."), false},
		{"an unreadable time", timeline.Entry{Kind: timeline.KindComment, At: "soon", Mine: true, Body: "Please rebase."}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := postedSince([]timeline.Entry{tt.entry}, since, "Please rebase.", timeline.KindComment)
			assert.Equal(t, tt.want, got)
		})
	}

	assert.False(t, postedSince([]timeline.Entry{mine(timeline.KindComment, time.Minute, "Please rebase.")},
		time.Time{}, "Please rebase.", timeline.KindComment), "a first try looks for nothing")
}

func TestAReplySentAgainIsNotPostedWhereGitHubTookItAfterAll(t *testing.T) {
	t.Parallel()

	r := newGHRig(t)

	// GitHub took the reply, posted as a review that comments, though it answered an error.
	read := ghPullRead(ghPullNumber, ghAuthor, "User", ghHeadA, github.MergeStateClean)
	read.Timeline = github.TimelinePage{Total: 1, Items: []github.TimelineItem{{
		Type: github.TimelineReview, ID: "PRR_1", CreatedAt: ghNow().Add(-30 * time.Second), Actor: ghViewer,
		ActorType: "User", Body: questionBody, ReviewState: "COMMENTED",
	}}}
	r.pulls.setRead(ghPullNumber, read)

	retry := autopilot.GitHubSend{
		Item: r.ref(r.pull, ghPullNumber), Head: ghHeadA, Action: question(), RetrySince: ghNow().Add(-time.Minute),
	}

	got, err := r.steps.Send(t.Context(), retry)
	require.NoError(t, err)
	assert.Equal(t, autopilot.GitHubSentIt, got.Outcome)
	assert.Equal(t, postedWords, got.Words)
	assert.Empty(t, r.pulls.writes(), "nothing is posted twice")

	// Looked for only since its first try: one older is another's.
	retry.RetrySince = ghNow().Add(time.Hour)

	got, err = r.steps.Send(t.Context(), retry)
	require.NoError(t, err)
	assert.Equal(t, autopilot.GitHubSentIt, got.Outcome)
	require.Len(t, r.pulls.reviews, 1, "it posts what GitHub didn't take")
	assert.Equal(t, questionBody, r.pulls.reviews[0].Body)
}

func TestAReviewPostedAgainIsNotPostedWhereGitHubTookItAfterAll(t *testing.T) {
	t.Parallel()

	r := newGHRig(t)

	read := ghPullRead(ghPullNumber, ghAuthor, "User", ghHeadA, github.MergeStateClean)
	read.Timeline = github.TimelinePage{Total: 1, Items: []github.TimelineItem{{
		Type: github.TimelineReview, ID: "PRR_2", CreatedAt: ghNow(), Actor: ghViewer, ActorType: "User",
		Body: "Looks right to me.", ReviewState: "COMMENTED",
	}}}
	r.pulls.setRead(ghPullNumber, read)

	req := r.reviewOf(autopilot.EventComment, "Looks right to me.")
	req.RetrySince = ghNow().Add(-time.Minute)

	got, err := r.steps.PostReview(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, autopilot.GitHubSentIt, got.Outcome)
	assert.Equal(t, postedWords, got.Words)
	assert.Empty(t, r.pulls.reviews, "nothing is posted twice")
}
