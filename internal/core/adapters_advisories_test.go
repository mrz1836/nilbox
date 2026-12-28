package core

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/advisories"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestTheAdvisoriesKeepTheFixesTheInboxSawMerge(t *testing.T) {
	t.Parallel()

	c := bootstrap(t, testOptions(t))
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	merge := func(name string, number int, when time.Time) inbox.Outcome {
		return inbox.Outcome{
			Kind: inbox.OutcomeSeenClosed, Ref: item.Ref{Repo: repo.Name{Owner: boundOwner, Repo: name}, Number: number, Kind: item.KindPR},
			GitHub: inbox.GitHubFact{State: github.StateMerged, At: when},
		}
	}

	sink := &advisoryOutcomes{}
	sink.Settle(t.Context(), []inbox.Outcome{merge("example-repo", 1, at)})

	sink.cards = &advisoryCards{service: c.Advisories, follower: c.AdvisoryFollower}
	sink.Settle(t.Context(), []inbox.Outcome{
		merge("example-repo", 7, at), merge("example-repo-ghsa-2c3f-4g5h-6j7m", 1, at.Add(-time.Hour)),
		merge("example-repo-ghsa-2c3f-4g5h-6j7m", 2, at),
	})

	list, err := advisories.UnfinishedForks(t.Context(), c.Advisories)
	require.NoError(t, err)
	require.Len(t, list, 1, "an ordinary repository's merge is no advisory's")
	assert.Equal(t, boundFork, list[0].String())

	got, ok, err := sink.cards.Finishing(t.Context(), list[0], time.Time{})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, inbox.Finishing{Step: inbox.FinishRelease, MergedAt: at, At: at}, got, "the last of its merges")
}

func TestAnAdvisorysFixIsApprovedAsTheInboxHasIt(t *testing.T) {
	t.Parallel()

	c := bootstrap(t, testOptions(t))
	fork := repo.Name{Owner: boundOwner, Repo: "example-repo-ghsa-2c3f-4g5h-6j7m"}
	in := advisoriesInbox{store: inbox.NewStore(c.DB, nil)}

	got, err := in.Approved(t.Context(), fork)
	require.NoError(t, err)
	assert.False(t, got, "none in the inbox")

	_, err = inbox.StoreFixture(t.Context(), c.DB, inbox.Fixture{Viewer: rigViewer, Items: []inbox.FixtureItem{{
		IsPR: true, Number: 1, RepoOwner: fork.Owner, RepoName: fork.Repo,
		Details: &github.ItemDetails{Reviews: github.Reviews{Decision: "APPROVED"}},
	}}})
	require.NoError(t, err)

	got, err = in.Approved(t.Context(), fork)
	require.NoError(t, err)
	assert.True(t, got)
}

// TestAnAdvisoryLeftToFinishKeepsItsCard follows one through the app: its pull request, in no
// list any more, has a card in Yours from the merge until the advisory is over, kept by the
// prune, which snoozing sets aside as any item's.
func TestAnAdvisoryLeftToFinishKeepsItsCard(t *testing.T) {
	t.Parallel()

	c := bootstrap(t, testOptions(t))
	fork, err := repo.Parse(boundFork)
	require.NoError(t, err)

	at := time.Now().Add(-time.Hour)
	ids, err := inbox.StoreFixture(t.Context(), c.DB, inbox.Fixture{Viewer: rigViewer, At: at, Items: []inbox.FixtureItem{{
		IsPR: true, NodeID: "PR_fork", Number: 1, Title: "Bound the read", RepoOwner: fork.Owner, RepoName: fork.Repo,
		AuthorLogin: "octo-other", CreatedAt: at, UpdatedAt: at, State: github.StateMerged, ClosedAt: at,
	}}})
	require.NoError(t, err)
	require.NoError(t, prefsstore.New(c.DB, nil).Set(t.Context(), "inbox.viewer", rigViewer))

	cards := &advisoryCards{service: c.Advisories, store: inbox.NewStore(c.DB, nil)}
	waiting := waitingAdvisories(c.Inbox, time.Now)

	kept, err := cards.KeptItems(t.Context())
	require.NoError(t, err)
	assert.Empty(t, kept)

	advisories.RecordMerged(t.Context(), c.Advisories, map[repo.Name]time.Time{fork: at})

	snap, err := c.Inbox.Snapshot(t.Context())
	require.NoError(t, err)
	require.Len(t, snap.Yours.Items, 1)
	assert.Equal(t, inbox.FinishRelease, snap.Yours.Items[0].Finish.Step)
	assert.Empty(t, inboxPulls(snap), "it fixes no alert any more")

	kept, err = cards.KeptItems(t.Context())
	require.NoError(t, err)
	assert.Equal(t, ids, kept)

	forks, err := waiting(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []repo.Name{fork}, forks)

	_, err = c.Inbox.Snooze(t.Context(), ids[0], 1)
	require.NoError(t, err)

	forks, err = waiting(t.Context())
	require.NoError(t, err)
	assert.Empty(t, forks, "a snoozed card has GitHub asked nothing")
}

func TestTheFollowerHearsTheInboxAndTheReleases(t *testing.T) {
	t.Parallel()

	var sent testutil.Events

	cards := &advisoryCards{}
	inboxEvents, releaseEvents := cardsOnInbox{sink: &sent, cards: cards}, cardsOnReleases{sink: &sent, cards: cards}

	// Before the follower is built, each event is only passed on.
	inboxEvents.Emit(event.InboxUpdated{})
	releaseEvents.Emit(event.ReleasesUpdated{})

	c := bootstrap(t, testOptions(t))
	cards.follower = c.AdvisoryFollower

	inboxEvents.Emit(event.InboxUpdated{})
	releaseEvents.Emit(event.ReleasesUpdated{})
	assert.Equal(t, []event.Event{
		event.InboxUpdated{}, event.ReleasesUpdated{}, event.InboxUpdated{}, event.ReleasesUpdated{},
	}, sent.All())

	got, ok, err := (&advisoryCards{}).Finishing(t.Context(), repo.Name{}, time.Time{})
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Empty(t, got)
}
