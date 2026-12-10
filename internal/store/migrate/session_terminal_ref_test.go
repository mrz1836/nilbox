package migrate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestSessionTerminalRefKeepsEverySessionAndDefaultsToNone migrates a database to 0131,
// records a session, then applies 0132_session_terminal_ref: the session comes through as
// it was with no ref, and a session recorded afterwards can carry one.
func TestSessionTerminalRefKeepsEverySessionAndDefaultsToNone(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through131, _ := embeddedThrough(t, 131)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through131})
	require.NoError(t, err)

	const insert = `INSERT INTO agent_sessions (id, agent, owner, name, kind, number, dir, state, launched_at, state_at`

	execAll(t, db, insert+`) VALUES ('s1', 'claude', 'acme-org', 'example-repo', 'pr', 1, '/srv/wt/pr-1', 'ended', `+
		at+`, `+at+`)`)

	_, err = db.ExecContext(t.Context(), `SELECT terminal_ref FROM agent_sessions`)
	require.Error(t, err, "before 0132, there is no ref")

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	assert.Equal(t, []string{"s1 /srv/wt/pr-1 []"}, testutil.Column[string](t, db,
		`SELECT id || ' ' || dir || ' [' || terminal_ref || ']' FROM agent_sessions`), "the session is as it was, with no ref")

	execAll(t, db, insert+`, terminal_ref) VALUES ('s2', 'claude', 'acme-org', 'example-repo', 'pr', 1, '/srv/wt/pr-1', `+
		`'starting', `+at+`, `+at+`, 'pane-1/tab-1')`)

	assert.Equal(t, []string{"pane-1/tab-1"}, testutil.Column[string](t, db,
		`SELECT terminal_ref FROM agent_sessions WHERE id = 's2'`))
}
