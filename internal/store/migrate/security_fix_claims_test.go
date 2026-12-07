package migrate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestSecurityFixClaimsKeepEveryFixAndTakeABatch migrates a database to 0130, stores a fix
// of a card with its pull request read and one of a secret resolved, then applies
// 0131_security_fix_claims: both come through as they were, ids kept, and the table now
// takes a batch, whose claims name the alerts it took on and go with it.
func TestSecurityFixClaimsKeepEveryFixAndTakeABatch(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through130, _ := embeddedThrough(t, 130)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through130})
	require.NoError(t, err)

	execAll(t, db,
		`INSERT INTO security_fixes (id, kind, group_key, repo_owner, repo_name, task_branch, worktree, launched_at,
			pr_number, pr_state, merged_at, pr_checks, pr_review)
			VALUES (7, 'dependabot', 'GHSA-aaaa-aaaa-aaaa', 'acme-org', 'example-api', 'worktree-sec-lodash-20261206',
			'/srv/worktrees/sec-lodash-20261206', `+at+`, 12, 'merged', `+at+`, 'SUCCESS', 'APPROVED')`,
		`INSERT INTO security_fixes (id, kind, group_key, repo_owner, repo_name, alert_number, task_branch, launched_at,
			closed_at) VALUES (9, 'secret-scanning', 'generic_api_key', 'acme-org', 'example-api', 201,
			'worktree-sec-generic-api-key-20261206', `+at+`, `+at+`)`,
	)

	_, err = db.ExecContext(t.Context(), `INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, task_branch,
		launched_at) VALUES ('batch', 'batch:worktree-sec-example-api-20261206', 'acme-org', 'example-api',
		'worktree-sec-example-api-20261206', `+at+`)`)
	require.Error(t, err, "before 0131, a batch is no kind of fix")

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	assert.Equal(t, []string{
		"7 dependabot GHSA-aaaa-aaaa-aaaa 0 worktree-sec-lodash-20261206 /srv/worktrees/sec-lodash-20261206 12 merged " +
			"SUCCESS APPROVED 1 0",
		"9 secret-scanning generic_api_key 201 worktree-sec-generic-api-key-20261206  0    0 1",
	}, testutil.Column[string](t, db, `SELECT id || ' ' || kind || ' ' || group_key || ' ' || alert_number || ' ' ||
		task_branch || ' ' || worktree || ' ' || pr_number || ' ' || pr_state || ' ' || pr_checks || ' ' || pr_review ||
		' ' || (merged_at IS NOT NULL) || ' ' || (closed_at IS NOT NULL) FROM security_fixes ORDER BY id`),
		"every fix comes through as it was")

	execAll(t, db,
		`INSERT INTO security_fixes (id, kind, group_key, repo_owner, repo_name, task_branch, worktree, launched_at)
			VALUES (11, 'batch', 'batch:worktree-sec-example-api-20261206', 'acme-org', 'example-api',
			'worktree-sec-example-api-20261206', '/srv/worktrees/sec-example-api-20261206', `+at+`)`,
		`INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number, unit_key, claimed_at)
			VALUES (11, 'acme-org', 'example-api', 'dependabot', 1, 'dependabot:npm:lodash:web/package.json', `+at+`),
			(11, 'acme-org', 'example-api', 'code-scanning', 101, 'code-scanning:CodeQL:go/sql-injection', `+at+`),
			(11, 'acme-org', 'example-api', 'dependabot', NULL, 'dependabot:go:golang.org/x/net:go.mod', `+at+`)`,
	)

	refused := map[string]string{
		"a secret, never batched": `INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number,
			unit_key, claimed_at) VALUES (11, 'acme-org', 'example-api', 'secret-scanning', 201, 'secret:201', ` + at + `)`,
		"the same alert twice": `INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number,
			unit_key, claimed_at) VALUES (11, 'acme-org', 'example-api', 'dependabot', 1,
			'dependabot:npm:lodash:web/package.json', ` + at + `)`,
		"code scanning with no alert": `INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, unit_key,
			claimed_at) VALUES (11, 'acme-org', 'example-api', 'code-scanning', 'code-scanning:CodeQL:go/x', ` + at + `)`,
		"no such fix": `INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number, unit_key,
			claimed_at) VALUES (99, 'acme-org', 'example-api', 'dependabot', 2, 'dependabot:npm:axios:web/package.json', ` +
			at + `)`,
	}

	for why, stmt := range refused {
		_, err = db.ExecContext(t.Context(), stmt)
		require.Error(t, err, why)
	}

	assert.Equal(t, []int{3}, testutil.Column[int](t, db, `SELECT COUNT(*) FROM security_fix_claims`))

	execAll(t, db, `DELETE FROM security_fixes WHERE id = 11`)
	assert.Equal(t, []int{0}, testutil.Column[int](t, db, `SELECT COUNT(*) FROM security_fix_claims`),
		"a fix's claims go with it")
}
