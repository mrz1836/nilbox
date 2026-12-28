package advisories

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
)

func TestFinishingIsOfAMergedFixAlone(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.github.advisory.State = github.AdvisoryDraft
	h.read(t)

	_, ok, err := Finishing(t.Context(), h.svc, h.fork(t), time.Time{})
	require.NoError(t, err)
	assert.False(t, ok, "its fix hasn't merged")

	got, ok, err := Finishing(t.Context(), h.svc, h.fork(t), testNow)
	require.NoError(t, err)
	assert.True(t, ok, "a merge the caller saw counts before it is recorded")
	assert.Equal(t, Unfinished{Fork: h.fork(t), Next: StepRelease, MergedAt: testNow, Open: []int{1}}, got)

	_, ok, err = Finishing(t.Context(), h.svc, repo.Name{Owner: "acme-org", Repo: "example-repo"}, testNow)
	require.NoError(t, err)
	assert.False(t, ok, "any other repository has no advisory")
}

// followed is a Follower whose one waiting card is the tests' advisory's, run by hand.
func followed(t *testing.T, h *harness) (*Follower, *[]repo.Name) {
	t.Helper()

	waiting := []repo.Name{h.fork(t)}

	return NewFollower(h.svc, func(context.Context) ([]repo.Name, error) { return waiting, nil }), &waiting
}

func TestTheFollowerReadsOnlyWhatCanChange(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("", "")
	h.read(t)

	f, waiting := followed(t, h)
	asked := h.github.calls.Len()

	f.Refreshed()
	f.round(t.Context())
	assert.Equal(t, 2, h.github.calls.Len()-asked, "the advisory, and the release it waits on")
	assert.Equal(t, 1, h.github.calls.Count(callPulls), "its pull requests are over")

	f.Refreshed()
	f.round(t.Context())
	assert.Equal(t, 2, h.github.calls.Len()-asked, "not again so soon")

	told := len(h.events.All())

	h.clock.Advance(followRelease)
	h.github.release = &github.LatestRelease{Tag: fixTag, URL: "r1", PublishedAt: testNow}

	f.Released()
	f.round(t.Context())
	assert.Equal(t, StepVersions, h.left(t).Next, "a release made looks sooner than a refresh does")
	assert.Equal(t, []event.Event{event.AdvisoriesUpdated{}}, h.events.All()[told:], "its card moves on")

	asked = h.github.calls.Len()

	h.clock.Advance(followEvery)
	f.Refreshed()
	f.round(t.Context())
	assert.Equal(t, 1, h.github.calls.Len()-asked, "the release once known isn't asked for again")

	*waiting = nil

	h.clock.Advance(followEvery)
	f.Refreshed()
	f.round(t.Context())
	assert.Equal(t, 1, h.github.calls.Len()-asked, "no card waits, so GitHub is asked nothing")
}

func TestTheFollowerLooksAtOnceAtAFixThatMayHaveMerged(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.github.advisory.State = github.AdvisoryDraft
	h.read(t)
	h.merge()

	f, _ := followed(t, h)
	f.Look(repo.Name{Owner: "acme-org", Repo: "example-repo"})
	f.round(t.Context())
	assert.Empty(t, h.events.All())

	f.Look(h.fork(t))
	f.round(t.Context())
	assert.Equal(t, StepRelease, h.left(t).Next)
	assert.Equal(t, []event.Event{event.AdvisoriesUpdated{}}, h.events.All(), "its card shows now")
	assert.Equal(t, 2, h.github.calls.Count(callPulls), "the ordinary repository is no advisory's")
}

func TestTheFollowerGoesOnPastAFailure(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready(fixTag, "")
	h.read(t)

	f, _ := followed(t, h)
	h.account.err = errOffline

	f.Refreshed()
	f.round(t.Context())
	assert.Equal(t, StepVersions, h.left(t).Next, "what was known stays")

	h.account.err = nil
	h.github.advisory.State, h.github.advisory.Fork, h.github.advisory.ETag = github.AdvisoryPublished, repo.Name{}, `"a9"`

	h.clock.Advance(followEvery)
	f.Refreshed()
	f.round(t.Context())
	h.nothingLeft(t)

	f = NewFollower(h.svc, func(context.Context) ([]repo.Name, error) { return nil, errOffline })
	f.Refreshed()
	f.round(t.Context())
	assert.True(t, f.looked.IsZero(), "asked again the next time")
}

func TestTheFollowerRunsAsItIsWoken(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("", "")
	h.read(t)

	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		rounds := 0
		f := NewFollower(h.svc, func(context.Context) ([]repo.Name, error) {
			rounds++

			return nil, nil
		})
		done := make(chan struct{})

		go func() {
			defer close(done)

			f.Run(ctx)
		}()

		synctest.Wait()
		assert.Zero(t, rounds, "nothing on its own")

		f.Refreshed()
		f.Refreshed()
		synctest.Wait()
		assert.Equal(t, 1, rounds)

		stop()
		<-done
	})
}
