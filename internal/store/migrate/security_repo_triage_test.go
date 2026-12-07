package migrate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestSecurityRepoTriageKeepsEveryRowAndTakesARepository migrates a database to 0128,
// stores a card's and an alert's triage, then applies 0129_security_repo_triage: both rows
// come through as they were, and the table now takes a repository's triage, and still no
// target it doesn't know.
func TestSecurityRepoTriageKeepsEveryRowAndTakesARepository(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through128, _ := embeddedThrough(t, 128)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through128})
	require.NoError(t, err)

	execAll(t, db,
		`INSERT INTO security_triage (target, key, dismissed_at, alerts, updated_at)
			VALUES ('card', 'dependabot:GHSA-aaaa-aaaa-aaaa', `+at+`, '["dependabot:acme-org/example-repo#1"]', `+at+`)`,
		`INSERT INTO security_triage (target, key, snoozed_until, updated_at)
			VALUES ('alert', 'dependabot:acme-org/example-repo#2', `+at+`, `+at+`)`,
	)

	_, err = db.ExecContext(t.Context(), `INSERT INTO security_triage (target, key, dismissed_at, updated_at)
		VALUES ('repo', 'acme-org/example-repo', `+at+`, `+at+`)`)
	require.Error(t, err, "before 0129, a repository is no target")

	// Through 0129 alone: 0130 moves an advisory's card to its package's, and drops this one,
	// which no alert is of.
	through129, _ := embeddedThrough(t, 129)
	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{Source: through129})
	require.NoError(t, err)

	assert.Equal(t, []string{"alert dependabot:acme-org/example-repo#2 []", `card dependabot:GHSA-aaaa-aaaa-aaaa ["dependabot:acme-org/example-repo#1"]`},
		testutil.Column[string](t, db, `SELECT target || ' ' || key || ' ' || alerts FROM security_triage ORDER BY target`),
		"every row comes through as it was")
	assert.Equal(t, []int{1, 1}, testutil.Column[int](t, db,
		`SELECT (snoozed_until IS NULL) + (dismissed_at IS NULL) FROM security_triage ORDER BY target`))

	execAll(t, db, `INSERT INTO security_triage (target, key, dismissed_at, updated_at)
		VALUES ('repo', 'acme-org/example-repo', `+at+`, `+at+`)`)

	_, err = db.ExecContext(t.Context(), `INSERT INTO security_triage (target, key, dismissed_at, updated_at)
		VALUES ('org', 'acme-org', `+at+`, `+at+`)`)
	require.Error(t, err, "a target it doesn't know is still refused")
}
