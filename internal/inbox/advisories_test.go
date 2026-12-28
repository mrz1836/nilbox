package inbox

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// advisoryFork is the private fork of the tests' advisory.
const advisoryFork = "example-repo-ghsa-2c3f-4g5h-6j7m"

// forkPullAt is when the fork's pull requests last moved.
var forkPullAt = time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a fixed test value

func TestAsViewerLendsOnlyTheShownAccountsToken(t *testing.T) {
	t.Parallel()

	h, _ := itemHarness(t)
	runs := 0
	call := func(_ context.Context, tok github.Token) error {
		assert.False(t, tok.IsZero())

		runs++

		return nil
	}

	require.NoError(t, NewActor(h.svc).AsViewer(t.Context(), call))
	assert.Equal(t, 1, runs)

	// A service started since has not seen the token yet, and checks it.
	h.svc = h.service()
	h.client.viewer = "someone-else"

	require.ErrorIs(t, NewActor(h.svc).AsViewer(t.Context(), call), ErrOtherAccount)
	assert.Equal(t, 1, runs, "nothing is asked with another account's token")
}

func TestAsViewerNeedsAnInboxFirst(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	err := NewActor(h.svc).AsViewer(t.Context(), func(context.Context, github.Token) error {
		t.Error("nothing runs before an account is known")

		return nil
	})
	require.ErrorIs(t, err, ErrNoAccount)
}

func TestForkApproved(t *testing.T) {
	t.Parallel()

	pull := func(number int, edit func(*FixtureItem)) FixtureItem {
		it := FixtureItem{
			IsPR: true, Number: number, CreatedAt: forkPullAt, UpdatedAt: forkPullAt, RepoOwner: acmeOrg, RepoName: advisoryFork,
			Details: &github.ItemDetails{HeadOID: "head", Reviews: github.Reviews{Decision: "REVIEW_REQUIRED"}},
		}
		edit(&it)

		return it
	}
	waiting := func(*FixtureItem) {}
	decided := func(it *FixtureItem) { it.Details.Reviews.Decision = "APPROVED" }
	merged := func(it *FixtureItem) { it.State = github.StateMerged }
	elsewhere := func(it *FixtureItem) { it.RepoName = "example-repo" }

	// verdict is the commit the user's own approval was left on, "" for none.
	tests := []struct {
		name    string
		items   []FixtureItem
		verdict string
		want    bool
	}{
		{name: "none stored"},
		{name: "waiting for a review", items: []FixtureItem{pull(1, waiting)}},
		{name: "GitHub decided", items: []FixtureItem{pull(1, decided)}, want: true},
		{name: "the user approved its head", items: []FixtureItem{pull(1, waiting)}, verdict: "HEAD", want: true},
		{name: "pushed to since", items: []FixtureItem{pull(1, waiting)}, verdict: "earlier"},
		{name: "one of two", items: []FixtureItem{pull(1, decided), pull(2, waiting)}},
		{name: "one of two, the other merged", items: []FixtureItem{pull(1, decided), pull(2, merged)}, want: true},
		{name: "another repository's", items: []FixtureItem{pull(1, func(it *FixtureItem) { decided(it); elsewhere(it) })}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := testutil.DB(t)

			_, err := StoreFixture(t.Context(), db, Fixture{Viewer: octoUser, Items: tt.items})
			require.NoError(t, err)

			if tt.verdict != "" {
				testutil.Exec(t, db, `UPDATE items SET viewer_review_state = 'APPROVED', viewer_review_commit = ?`, tt.verdict)
			}

			got, err := NewStore(db, nil).ForkApproved(t.Context(), repo.Name{Owner: "ACME-ORG", Repo: advisoryFork})
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	_, err := NewStore(testutil.ClosedDB(t), nil).ForkApproved(t.Context(), repo.Name{Owner: acmeOrg, Repo: advisoryFork})
	require.Error(t, err)
}
