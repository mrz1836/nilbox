package notify

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

var errSourceFailed = errors.New("the source said no")

// settleAll is a Source of kinds that says every notification it is asked of is over.
func settleAll(kinds ...notifyprefs.Kind) Source {
	return Source{Kinds: kinds, Settled: func(_ context.Context, open []Unsettled) ([]int64, error) {
		ids := make([]int64, 0, len(open))
		for _, n := range open {
			ids = append(ids, n.ID)
		}

		return ids, nil
	}}
}

// unreadTitles are the titles of the unread notifications, newest first.
func (f *fixture) unreadTitles(t *testing.T) []string {
	t.Helper()

	log, err := NewStore(f.pool).Log(t.Context())
	require.NoError(t, err)

	out := []string{}

	for _, n := range log.Items {
		if !n.Read {
			out = append(out, n.Title)
		}
	}

	assert.Len(t, out, log.Unread)

	return out
}

// tell records an entry of kind about subject, titled title.
func (f *fixture) tell(t *testing.T, title string, entry Entry) Notification {
	t.Helper()

	entry.Title = title
	n, err := NewStore(f.pool).RecordEvent(t.Context(), f.clock.Now(), entry)
	require.NoError(t, err)

	return n
}

func TestTheSettlerMarksReadWhatIsOverAndTellsTheWindowOnce(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 2)
	store := NewStore(f.pool)

	_, err := store.Record(t.Context(), testNow, []inbox.Arrival{f.arrival(0, KindReviewRequested), f.arrival(1, KindAssigned)})
	require.NoError(t, err)

	var asked []Unsettled

	reviews := settleAll(KindReviewRequested)
	settled := reviews.Settled
	reviews.Settled = func(ctx context.Context, open []Unsettled) ([]int64, error) {
		asked = open

		return settled(ctx, open)
	}

	s := NewSettler(f.config(), reviews, settleAll(KindRunFailed))
	s.settle(t.Context())

	assert.Equal(t, []string{"Item 2"}, f.unreadTitles(t), "only the review request was over")
	require.Len(t, asked, 1, "a source is asked of its own kinds alone")
	assert.Equal(t, f.items[0], asked[0].ItemID)
	assert.Equal(t, testNow, asked[0].At.UTC())
	assert.Equal(t, 1, f.events.Count(), "the window reads the log again")

	s.settle(t.Context())
	assert.Equal(t, 1, f.events.Count(), "nothing more was over")
}

func TestTheSettlerLeavesWhatTheUserMarkedUnread(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	svc := NewService(f.config())
	s := NewSettler(f.config(), settleAll(KindRunFailed))
	n := f.tell(t, "Checks failed", Entry{Kind: KindRunFailed})

	s.settle(t.Context())
	assert.Empty(t, f.unreadTitles(t))

	require.NoError(t, svc.MarkUnread(t.Context(), []int64{n.ID}))
	s.settle(t.Context())
	assert.Equal(t, []string{"Checks failed"}, f.unreadTitles(t), "the user wants it back")

	settled, err := s.store.Settle(t.Context(), testNow, []int64{n.ID})
	require.NoError(t, err)
	assert.Zero(t, settled, "nothing settles it, even named")

	require.NoError(t, svc.MarkRead(t.Context(), []int64{n.ID}))
	assert.Empty(t, f.unreadTitles(t), "until they are done with it")
}

func TestASourceThatFailsKeepsNoneOfTheOthersFromSettling(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	logs := &testutil.Logs{}
	cfg := f.config()
	cfg.Logger = logs.Logger()

	f.tell(t, "Checks failed", Entry{Kind: KindRunFailed})
	f.tell(t, "Claude: Partial outage", Entry{Kind: KindServiceStatus})

	broken := Source{Kinds: []notifyprefs.Kind{KindRunFailed}, Settled: func(context.Context, []Unsettled) ([]int64, error) {
		return nil, errSourceFailed
	}}

	s := NewSettler(cfg, broken, settleAll(KindServiceStatus))
	s.settle(t.Context())

	assert.Equal(t, []string{"Checks failed"}, f.unreadTitles(t))
	assert.Contains(t, logs.String(), errSourceFailed.Error())
}

func TestTheSettlerSaysNothingOfAReadTheQuitCutShort(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	logs := &testutil.Logs{}
	cfg := f.config()
	cfg.Logger = logs.Logger()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	NewSettler(cfg, settleAll(KindRunFailed)).settle(ctx)
	assert.Empty(t, logs.String())

	require.NoError(t, f.pool.Close())
	NewSettler(cfg, settleAll(KindRunFailed)).settle(t.Context())
	assert.Contains(t, logs.String(), "could not settle the notifications", "any other failure is logged")
}

func TestTheSettlerLooksAsItStartsAndOnceForABurstOfChanges(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, 0)
		looks := 0

		src := settleAll(KindRunFailed)
		settled := src.Settled
		src.Settled = func(ctx context.Context, open []Unsettled) ([]int64, error) {
			looks++

			return settled(ctx, open)
		}

		f.tell(t, "It ended while the app was closed", Entry{Kind: KindRunFailed})

		s := NewSettler(f.config(), src)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			s.Run(ctx)
		}()

		synctest.Wait()
		assert.Equal(t, 1, looks)
		assert.Empty(t, f.unreadTitles(t), "what ended while the app was closed is settled as it starts")

		f.tell(t, "Another", Entry{Kind: KindRunFailed})
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, 1, looks, "with nothing changed, it doesn't look")

		for range 5 {
			s.Changed()
			time.Sleep(SettleDelay / 10)
		}

		time.Sleep(SettleDelay)
		synctest.Wait()
		assert.Equal(t, 2, looks, "a burst is looked at once")
		assert.Empty(t, f.unreadTitles(t))

		cancel()
		<-done
	})
}

func TestANewerEntrySettlesTheOnesAboutItsSubject(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	sdk, api := "release:acme-org/sdk", "release:acme-org/api"

	f.tell(t, "sdk v1.4.3 is on GitHub", Entry{Kind: KindReleaseDone, Subject: sdk})
	f.tell(t, "api v2.0.0 is on GitHub", Entry{Kind: KindReleaseDone, Subject: api})
	f.tell(t, "A run about nothing", Entry{Kind: KindRunFailed})
	f.tell(t, "sdk v1.4.3 is published", Entry{Kind: KindReleasePublished, Subject: sdk})
	f.tell(t, "Another about nothing", Entry{Kind: KindRunFailed})

	assert.Equal(t, []string{
		"Another about nothing", "sdk v1.4.3 is published", "A run about nothing", "api v2.0.0 is on GitHub",
	}, f.unreadTitles(t), "published overtakes reaching GitHub, of the same repository alone")
}

func TestTheLastWordOnASubjectIsAboutNoneItself(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	down := f.tell(t, "Claude: Partial outage", Entry{Kind: KindServiceStatus, Subject: "status:claude"})
	f.tell(t, "Claude: Operational again", Entry{Kind: KindServiceStatus, Subject: "status:claude", Final: true})

	assert.Equal(t, []string{"Claude: Operational again"}, f.unreadTitles(t))

	open, err := NewStore(f.pool).Unsettled(t.Context())
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.NotEqual(t, down.ID, open[0].ID)
	assert.Empty(t, open[0].Subject)
}

func TestWhatTheAppSettledIsToldAgainOnceItComesBack(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	d := NewDispatcher(f.config())
	t.Cleanup(d.Close)

	s := NewSettler(f.config(), settleAll(KindAutopilotNeedsYou))
	wait := Entry{Kind: KindAutopilotNeedsYou, Title: "Bump example-lib", Key: "needs:12"}

	require.NoError(t, d.Tell(t.Context(), wait, false))
	require.NoError(t, d.Tell(t.Context(), wait, false))
	assert.Len(t, f.poster.posted(), 1, "while it still waits, it is told once")

	// The user gave their OK, and it waits for them again.
	s.settle(t.Context())
	assert.Empty(t, f.unreadTitles(t))

	require.NoError(t, d.Tell(t.Context(), wait, false))
	assert.Equal(t, []string{"Bump example-lib"}, f.unreadTitles(t))
	assert.Len(t, f.poster.posted(), 2)

	log, err := s.store.Log(t.Context())
	require.NoError(t, err)
	assert.Len(t, log.Items, 1, "in the settled one's place")

	// One the user read themselves stays read.
	require.NoError(t, NewService(f.config()).MarkAllRead(t.Context()))
	require.NoError(t, d.Tell(t.Context(), wait, false))
	assert.Empty(t, f.unreadTitles(t))
	assert.Len(t, f.poster.posted(), 2)
}
