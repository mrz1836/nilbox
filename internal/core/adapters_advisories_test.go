package core

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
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

	sink.service = c.Advisories
	sink.Settle(t.Context(), []inbox.Outcome{
		merge("example-repo", 7, at), merge("example-repo-ghsa-2c3f-4g5h-6j7m", 1, at.Add(-time.Hour)),
		merge("example-repo-ghsa-2c3f-4g5h-6j7m", 2, at),
	})

	list, err := c.Advisories.Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1, "an ordinary repository's merge is no advisory's")
	assert.Equal(t, "acme-org/example-repo-ghsa-2c3f-4g5h-6j7m", list[0].Fork)
	assert.Equal(t, "2026-12-28T08:00:00Z", list[0].MergedAt, "the last of its merges")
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
