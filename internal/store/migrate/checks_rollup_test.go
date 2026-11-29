package migrate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestChecksRollupKeepsTheStateARowStoredBefore migrates a database to 0122, stores two
// pull requests' details, then applies 0123_checks_rollup: a row stored before it held
// GitHub's own checks state, so checks_rollup takes it, and a watched search reading the
// same state finds nothing moved.
func TestChecksRollupKeepsTheStateARowStoredBefore(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through122, _ := embeddedThrough(t, 122)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through122})
	require.NoError(t, err)

	execAll(t, db,
		`INSERT INTO accounts (login, created_at, updated_at) VALUES ('octo-user', `+at+`, `+at+`)`,
		`INSERT INTO repos (owner, name, created_at, updated_at) VALUES ('acme-org', 'example-repo', `+at+`, `+at+`)`,
		`INSERT INTO items (account_id, repo_id, kind, number, item_created_at, item_updated_at, fetched_at)
			VALUES (1, 1, 'pr', 7, `+at+`, `+at+`, `+at+`), (1, 1, 'pr', 8, `+at+`, `+at+`, `+at+`)`,
		`INSERT INTO item_details (item_id, checks_state, checks_failed, fetched_at)
			VALUES (1, 'FAILURE', 1, `+at+`), (2, '', 0, `+at+`)`,
	)

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	assert.Equal(t, []string{"FAILURE", ""},
		testutil.Column[string](t, db, `SELECT checks_rollup FROM item_details ORDER BY item_id`))
	assert.Equal(t, []int{1, 0}, testutil.Column[int](t, db, `SELECT checks_failed FROM item_details ORDER BY item_id`),
		"the row keeps what it held")
}
