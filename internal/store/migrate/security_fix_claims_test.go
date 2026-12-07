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
		`INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number, advisory, unit_key, claimed_at)
			VALUES (11, 'acme-org', 'example-api', 'dependabot', 1, '', 'dependabot:npm:lodash:web/package.json', `+at+`),
			(11, 'acme-org', 'example-api', 'code-scanning', 101, '', 'code-scanning:CodeQL:go/sql-injection', `+at+`),
			(11, 'acme-org', 'example-api', 'dependabot', 0, 'GHSA-aaaa-aaaa-aaaa', 'dependabot:go:golang.org/x/net:go.mod',
			`+at+`),
			(11, 'acme-org', 'example-api', 'dependabot', 0, 'GHSA-bbbb-bbbb-bbbb', 'dependabot:go:golang.org/x/net:go.mod',
			`+at+`)`,
	)

	claim := func(kind, number, advisory, unit string) string {
		return `INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number, advisory, unit_key,
			claimed_at) VALUES (11, 'acme-org', 'example-api', '` + kind + `', ` + number + `, '` + advisory + `', '` + unit +
			`', ` + at + `)`
	}

	refused := map[string]string{
		"a secret, never batched":               claim("secret-scanning", "201", "", "secret:201"),
		"the same alert twice":                  claim("dependabot", "1", "", "dependabot:npm:lodash:web/package.json"),
		"the same alert twice, in another unit": claim("dependabot", "1", "", "dependabot:npm:lodash:tools/package.json"),
		"a row the clones raise twice, of one advisory in one unit": claim("dependabot", "0", "GHSA-aaaa-aaaa-aaaa",
			"dependabot:go:golang.org/x/net:go.mod"),
		"code scanning with no alert":      claim("code-scanning", "0", "", "code-scanning:CodeQL:go/x"),
		"code scanning by an advisory":     claim("code-scanning", "0", "GHSA-cccc-cccc-cccc", "code-scanning:CodeQL:go/x"),
		"an alert and an advisory":         claim("dependabot", "2", "GHSA-cccc-cccc-cccc", "dependabot:npm:axios:web/package.json"),
		"neither an alert nor an advisory": claim("dependabot", "0", "", "dependabot:npm:axios:web/package.json"),
		"no alert number":                  claim("dependabot", "NULL", "", "dependabot:npm:axios:web/package.json"),
		"no such fix": `INSERT INTO security_fix_claims (fix_id, repo_owner, repo_name, kind, alert_number, unit_key,
			claimed_at) VALUES (99, 'acme-org', 'example-api', 'dependabot', 2, 'dependabot:npm:axios:web/package.json', ` +
			at + `)`,
		"a second fix on a branch": `INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, task_branch,
			launched_at) VALUES ('batch', 'batch:x', 'ACME-ORG', 'Example-API', 'worktree-sec-example-api-20261206', ` + at + `)`,
		"a pull request closed with no time": `UPDATE security_fixes SET pr_state = 'closed' WHERE id = 11`,
		"a time closed for one open":         `UPDATE security_fixes SET pr_closed_at = ` + at + ` WHERE id = 11`,
		"an unknown kind of fix": `INSERT INTO security_fixes (kind, group_key, repo_owner, repo_name, task_branch,
			launched_at) VALUES ('bulk', 'bulk:x', 'acme-org', 'example-api', 'worktree-x', ` + at + `)`,
	}

	for why, stmt := range refused {
		_, err = db.ExecContext(t.Context(), stmt)
		require.Error(t, err, why)
	}

	assert.Equal(t, []int{4}, testutil.Column[int](t, db, `SELECT COUNT(*) FROM security_fix_claims`))
	assert.Equal(t, []string{"security_fix_claims_on"}, testutil.Column[string](t, db,
		`SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'security_fix_claims' AND sql IS NOT NULL`),
		"the claims on a repository's alerts, by kind and number")

	execAll(t, db, `DELETE FROM security_fixes WHERE id = 11`)
	assert.Equal(t, []int{0}, testutil.Column[int](t, db, `SELECT COUNT(*) FROM security_fix_claims`),
		"a fix's claims go with it")
}
