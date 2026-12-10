package migrate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestSessionStartByKeepsEverySessionWithNoDeadline migrates a database to 0132, records a
// session, then applies 0133_session_start_by: the session comes through as it was with no
// deadline, and a session recorded afterwards can carry one.
func TestSessionStartByKeepsEverySessionWithNoDeadline(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through132, _ := embeddedThrough(t, 132)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through132})
	require.NoError(t, err)

	const insert = `INSERT INTO agent_sessions (id, agent, owner, name, kind, number, dir, state, launched_at, state_at`

	execAll(t, db, insert+`, terminal_ref) VALUES ('s1', 'claude', 'acme-org', 'example-repo', 'pr', 1, '/srv/wt/pr-1', `+
		`'starting', `+at+`, `+at+`, 'pane-1/tab-1')`)

	_, err = db.ExecContext(t.Context(), `SELECT start_by FROM agent_sessions`)
	require.Error(t, err, "before 0133, there is no deadline")

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	assert.Equal(t, []string{"s1 pane-1/tab-1 none"}, testutil.Column[string](t, db,
		`SELECT id || ' ' || terminal_ref || ' ' || COALESCE(start_by, 'none') FROM agent_sessions`),
		"the session is as it was, with no deadline")

	execAll(t, db, insert+`, start_by) VALUES ('s2', 'claude', 'acme-org', 'example-repo', 'pr', 1, '/srv/wt/pr-1', `+
		`'starting', `+at+`, `+at+`, `+at+`)`)

	assert.Equal(t, []string{"s2"}, testutil.Column[string](t, db,
		`SELECT id FROM agent_sessions WHERE start_by IS NOT NULL`), "only the session recorded with one has one")
}
