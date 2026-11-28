package secalerts

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github/githubtest"
)

// secretParts are the pieces of githubtest.LeakedSecret, four characters each, starting at
// every one of its characters.
func secretParts() []string {
	secret := githubtest.LeakedSecret
	parts := make([]string, 0, len(secret))

	for i := 0; i+4 <= len(secret); i++ {
		parts = append(parts, secret[i:i+4])
	}

	return parts
}

// dumpTable returns every column of every row of table, as text, one row a line.
func dumpTable(t *testing.T, db *sql.DB, table string) string {
	t.Helper()

	rows, err := db.QueryContext(t.Context(), "SELECT * FROM "+table) //nolint:gosec // a table the test names
	require.NoError(t, err)

	defer func() { require.NoError(t, rows.Close()) }()

	columns, err := rows.Columns()
	require.NoError(t, err)

	var b strings.Builder

	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))

		for i := range values {
			dest[i] = &values[i]
		}

		require.NoError(t, rows.Scan(dest...))

		for i, v := range values {
			if raw, ok := v.([]byte); ok {
				v = string(raw)
			}

			fmt.Fprintf(&b, "%s=%v ", columns[i], v)
		}

		b.WriteString("\n")
	}

	require.NoError(t, rows.Err())

	return b.String()
}

func TestASweepNeverStoresNorLogsASecret(t *testing.T) {
	t.Parallel()

	for _, fixture := range [][]byte{githubtest.SecretScanningAnswer(), githubtest.GenericSecretScanningAnswer()} {
		require.Contains(t, string(fixture), githubtest.LeakedSecret, "GitHub's answer holds the secret")
	}

	r := fixtureRig(t)
	r.checkNow(t)

	view := r.cards(t)
	require.Len(t, view.Open, 10)

	shown, err := json.Marshal(view)
	require.NoError(t, err)

	status, err := json.Marshal(r.status(t))
	require.NoError(t, err)

	kept := map[string]string{"the view": string(shown), "the status": string(status), "the log": r.logs.String()}
	for _, table := range []string{"security_alerts", "security_repo_caps", "security_fixes", "security_triage"} {
		kept[table] = dumpTable(t, r.svc.db, table)
	}

	assert.Contains(t, kept["security_alerts"], "github_personal_access_token", "the secrets' alerts are stored")
	assert.Contains(t, kept["security_alerts"], "password")
	assert.NotEmpty(t, kept["the log"], "the reads that failed are logged")

	for what, text := range kept {
		for _, part := range secretParts() {
			assert.NotContains(t, text, part, "no part of the secret is in %s", what)
		}
	}
}
