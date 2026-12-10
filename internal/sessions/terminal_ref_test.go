package sessions_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestTerminalRefIsRecordedAndTheFoldersNewestIsFound(t *testing.T) {
	t.Parallel()

	store := sessions.NewStore(testutil.DB(t))

	older := record("s1", 12)
	older.Terminal, older.TerminalRef = "pane", "pane-1/tab-1"

	newer := record("s2", 12)
	newer.Terminal, newer.TerminalRef, newer.LaunchedAt = "pane", "pane-1/tab-2", launched().Add(time.Hour)

	unconfirmed := record("s3", 12)
	unconfirmed.Terminal, unconfirmed.LaunchedAt = "pane", launched().Add(2*time.Hour)

	elsewhere := record("s4", 12)
	elsewhere.Terminal, elsewhere.TerminalRef, elsewhere.LaunchedAt = "iterm2", "other/ref", launched().Add(3*time.Hour)

	otherDir := record("s5", 13)
	otherDir.Dir = "/srv/wt/example-repo/pr-13"
	otherDir.Terminal, otherDir.TerminalRef, otherDir.LaunchedAt = "pane", "pane-2/tab-1", launched().Add(4*time.Hour)

	for _, r := range []sessions.Record{older, newer, unconfirmed, elsewhere, otherDir} {
		require.NoError(t, store.Insert(t.Context(), r))
	}

	got, err := store.Get(t.Context(), "s2")
	require.NoError(t, err)
	assert.Equal(t, "pane-1/tab-2", got.TerminalRef)

	got, err = store.Get(t.Context(), "s3")
	require.NoError(t, err)
	assert.Empty(t, got.TerminalRef, "a tab Pane never confirmed has none")

	ref, err := store.NewestTerminalRef(t.Context(), "/srv/wt/example-repo/pr-12", "pane")
	require.NoError(t, err)
	assert.Equal(t, "pane-1/tab-2", ref, "the newest non-empty ref of this folder in this terminal")

	ref, err = store.NewestTerminalRef(t.Context(), "/srv/wt/example-repo/pr-99", "pane")
	require.NoError(t, err)
	assert.Empty(t, ref, "none for a folder that never had one")

	ledger := sessions.NewLedger(sessions.Config{Store: store})

	newest, err := ledger.NewestIn(t.Context(), "/srv/wt/example-repo/pr-12")
	require.NoError(t, err)
	assert.Equal(t, "s4", newest.ID, "the folder's newest session, in any terminal")
	assert.Equal(t, "example-repo", newest.Name)

	_, err = ledger.NewestIn(t.Context(), "/srv/wt/example-repo/pr-99")
	require.ErrorIs(t, err, sessions.ErrNotFound)
}
