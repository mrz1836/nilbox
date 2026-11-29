package migrate_test

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// promptRow is one row of the prompts table as 0116_record_uuids left it, every column.
type promptRow struct {
	storedPrompt

	uuid string
}

// promptRows reads every row of the prompts table with its uuid, by id.
func promptRows(t *testing.T, db *sql.DB) []promptRow {
	t.Helper()

	return testutil.Query(t, db, func(p *promptRow) []any {
		return []any{
			&p.id, &p.name, &p.nickname, &p.appliesTo, &p.body, &p.effort, &p.planMode, &p.worktree, &p.starter,
			&p.createdAt, &p.updatedAt, &p.models, &p.args, &p.purpose, &p.reply, &p.uuid,
		}
	}, `SELECT id, name, nickname, applies_to, body, effort, plan_mode, worktree, starter_key, created_at, updated_at,
		models, agent_args, purpose, reply_action, uuid FROM prompts ORDER BY id`)
}

// TestAlertPromptsKeepEveryPromptAndLaunchDefault migrates a database to 0118, stores
// prompts that launch defaults name in all six of their prompt columns, a reply, and a
// prompt for repositories, then applies 0119_alert_prompts, which makes the prompts table
// again: every prompt comes through as it was, under its own id and uuid, with no kinds of
// alert, every launch default names the prompts it did, the foreign keys and the unique
// uuid still hold, and a prompt for security alerts is an agent prompt alone that alone
// covers kinds of alert.
func TestAlertPromptsKeepEveryPromptAndLaunchDefault(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through118, _ := embeddedThrough(t, 118)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through118})
	require.NoError(t, err)

	for i, column := range promptColumns() {
		execAll(t, db, fmt.Sprintf(`INSERT INTO prompts (id, name, nickname, applies_to, body, effort, plan_mode, worktree,
			starter_key, created_at, updated_at, models, agent_args, uuid) VALUES (%d, 'Prompt %d', '%s', 'pr',
			'Look at {{.URL}}', 'high', 1, NULL, 'review-pr', `+at+`, `+at+`, '{"claude":"opus"}', '{"codex":["--search"]}',
			'00000000-0000-4000-8000-00000000001%d')`, 10+i, i, column, i))
	}

	execAll(t, db,
		`INSERT INTO prompts (id, name, nickname, applies_to, body, created_at, updated_at, purpose, reply_action, uuid)
			VALUES (30, 'Approve', 'LGTM', 'pr', 'Approved.', `+at+`, `+at+`, 'reply', 'approve',
			'00000000-0000-4000-8000-000000000030')`,
		`INSERT INTO prompts (id, name, nickname, applies_to, body, created_at, updated_at)
			VALUES (31, 'Upgrade', 'Upgrade deps', 'repo', 'Upgrade {{.Repo}}', `+at+`, `+at+`)`,
		`INSERT INTO launch_defaults (id, owner, name, pr_prompt_id, issue_prompt_id, checks_prompt_id,
			conflicts_prompt_id, changes_prompt_id, rereview_prompt_id, created_at, updated_at)
			VALUES (1, 'acme-org', '', 10, 11, 12, 13, 14, 15, `+at+`, `+at+`)`,
		`INSERT INTO launch_defaults (id, owner, name, rereview_prompt_id, created_at, updated_at)
			VALUES (2, 'acme-org', 'example-repo', 10, `+at+`, `+at+`)`,
	)

	prompts, named := promptRows(t, db), namedPrompts(t, db)
	require.Len(t, prompts, 8)

	through119, _ := embeddedThrough(t, 119)
	res, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through119})
	require.NoError(t, err)
	assert.Equal(t, []int{119}, res.Applied)

	assert.Equal(t, prompts, promptRows(t, db), "every prompt is kept as it was, under its own id and uuid")
	assert.Equal(t, named, namedPrompts(t, db), "every launch default names the prompts it did")
	assert.Equal(t, []string{"[]"}, testutil.Column[string](t, db, `SELECT DISTINCT alert_kinds FROM prompts`),
		"no prompt from before covers a kind of alert")

	assertPromptsStillReferenced(t, db)
	assertAlertPromptsAreAgentPrompts(t, db)
}

// assertAlertPromptsAreAgentPrompts checks the new applies_to and alert_kinds: a prompt for
// security alerts is stored as an agent prompt covering kinds of alert, refused as a review
// reply, and no other prompt covers any; alert_kinds is a JSON array; and the uuid stays
// unique.
func assertAlertPromptsAreAgentPrompts(t *testing.T, db *sql.DB) {
	t.Helper()

	execAll(t, db, `INSERT INTO prompts (name, nickname, applies_to, alert_kinds, body, created_at, updated_at)
		VALUES ('Fix a security alert', 'Fix security alert', 'alert', '["dependabot"]', 'Fix {{.Advisory}}', `+at+`, `+at+`)`)

	_, err := db.ExecContext(t.Context(), `INSERT INTO prompts (name, nickname, applies_to, body, created_at, updated_at,
		purpose, reply_action) VALUES ('Thanks', 'Thanks', 'alert', 'Thanks!', `+at+`, `+at+`, 'reply', 'comment')`)
	require.ErrorContains(t, err, "CHECK constraint failed: applies_to NOT IN ('repo', 'alert') OR purpose = 'agent'")

	_, err = db.ExecContext(t.Context(), `UPDATE prompts SET alert_kinds = '["dependabot"]' WHERE id = 10`)
	require.ErrorContains(t, err, "CHECK constraint failed: applies_to = 'alert' OR alert_kinds = '[]'")

	_, err = db.ExecContext(t.Context(), `UPDATE prompts SET alert_kinds = '{}' WHERE nickname = 'Fix security alert'`)
	require.ErrorContains(t, err, "CHECK constraint failed: json_valid(alert_kinds) AND json_type(alert_kinds) = 'array'")

	_, err = db.ExecContext(t.Context(), `UPDATE prompts SET applies_to = 'alerts' WHERE nickname = 'Fix security alert'`)
	require.ErrorContains(t, err, "CHECK constraint failed: applies_to IN ('pr', 'issue', 'any', 'repo', 'alert')")

	_, err = db.ExecContext(t.Context(), `UPDATE prompts SET uuid = '00000000-0000-4000-8000-000000000011' WHERE id = 10`)
	require.ErrorContains(t, err, "UNIQUE constraint failed: prompts.uuid")
}
