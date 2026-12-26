package migrate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestNotificationSettlingKeepsEveryNotification migrates a database to 0133, records an
// unread and a read notification, then applies 0134_notification_settling: both come through
// as they were, about no subject and settled by no one.
func TestNotificationSettlingKeepsEveryNotification(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through133, _ := embeddedThrough(t, 133)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through133})
	require.NoError(t, err)

	execAll(t, db,
		`INSERT INTO notifications (kind, created_at, title) VALUES ('release_done', `+at+`, 'v1.4.3 is on GitHub')`,
		`INSERT INTO notifications (kind, created_at, read_at, title) VALUES ('woke', `+at+`, `+at+`, 'Fix the parser')`)

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	assert.Equal(t, []string{"release_done unread '' none", "woke read '' none"}, testutil.Column[string](t, db,
		`SELECT kind || CASE WHEN read_at IS NULL THEN ' unread' ELSE ' read' END || ' ''' || subject || ''' ' ||
			COALESCE(settled_at, 'none') FROM notifications ORDER BY id`))
}
