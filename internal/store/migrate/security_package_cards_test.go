package migrate_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/store/migrate"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The times a package card's sources are set aside until or at, as the driver stores them.
const (
	snoozeSoon  = "'2026-12-08 10:00:00+00:00'"
	snoozeLater = "'2026-12-09 10:00:00+00:00'"
	snoozeLast  = "'2026-12-12 10:00:00+00:00'"

	// npm is GitHub's word for npm's ecosystem.
	npm = "NPM"

	// webApp and exampleAPI are the repositories of acme-org the alerts are on.
	webApp     = "web-app"
	exampleAPI = "example-api"
)

// storedAlert is a Dependabot alert stored before 0130: number on repository name of
// acme-org, of advisory ghsa, of package pkg of ecosystem ("" for none), open or closed.
type storedAlert struct {
	name, ghsa, ecosystem, pkg string
	number                     int
	closed                     bool
}

// insert is the statement that stores a.
func (a storedAlert) insert() string {
	fields := map[bool]string{
		true:  fmt.Sprintf(`{"ecosystem":%q,"package":%q,"summary":"A flaw"}`, a.ecosystem, a.pkg),
		false: `{"summary":"A flaw"}`,
	}[a.pkg != ""]
	state, closedAt := "'open'", "NULL"

	if a.closed {
		state, closedAt = "'closed'", at
	}

	return fmt.Sprintf(`INSERT INTO security_alerts (repo_owner, repo_name, kind, number, state, severity, group_key, fields,
		first_seen_at, last_seen_at, closed_at) VALUES ('acme-org', %q, 'dependabot', %d, %s, 'high', %q, '%s', %s, %s, %s)`,
		a.name, a.number, state, a.ghsa, fields, at, at, closedAt)
}

// cardTriage is the statement that sets the card key aside, snoozed until until or, for
// "", dismissed, holding the alerts held.
func cardTriage(key, until string, held ...string) string {
	alerts := `["` + strings.Join(held, `","`) + `"]`
	if len(held) == 0 {
		alerts = "[]"
	}

	if until == "" {
		return fmt.Sprintf(`INSERT INTO security_triage (target, key, dismissed_at, alerts, updated_at)
			VALUES ('card', %q, %s, '%s', %s)`, key, at, alerts, at)
	}

	return fmt.Sprintf(`INSERT INTO security_triage (target, key, snoozed_until, alerts, updated_at)
		VALUES ('card', %q, %s, '%s', %s)`, key, until, alerts, at)
}

// merge is the statement that records pull request number merged on repository name of
// acme-org, related to the cards keyed keys.
func merge(name string, number int, keys ...string) string {
	return fmt.Sprintf(`INSERT INTO security_merges (repo_owner, repo_name, number, seen_at, cards)
		VALUES ('acme-org', %q, %d, %s, '["%s"]')`, name, number, at, strings.Join(keys, `","`))
}

// triageOf reads security_triage, a line per row: its target, key, how it is set aside
// (snoozed until, or dismissed), and the alerts it holds.
func triageOf(t *testing.T, db *sql.DB) []string {
	t.Helper()

	return testutil.Column[string](t, db, `SELECT target || ' ' || key || ' ' ||
		COALESCE('snoozed ' || snoozed_until, 'dismissed ' || dismissed_at) || ' ' || alerts
		FROM security_triage ORDER BY target, key`)
}

// TestSecurityPackageCardsKeepWhatIsSetAside migrates a database to 0129, stores Dependabot
// alerts of several packages, the triage of their advisories' cards, and merges, then
// applies 0130_security_package_cards: each advisory's card's triage moves to its package's
// card by the merge rules, so nothing showing is hidden and nothing set aside comes back
// unless a source of it was showing; an advisory of two packages moves to both; a key no
// alert is of is dropped; and every other triage stays as it was.
func TestSecurityPackageCardsKeepWhatIsSetAside(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through129, _ := embeddedThrough(t, 129)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through129})
	require.NoError(t, err)

	alerts := []storedAlert{
		// lodash: three advisories, one of them showing with no triage of its own.
		{name: webApp, number: 1, ghsa: "GHSA-aaaa", ecosystem: npm, pkg: "lodash"},
		{name: exampleAPI, number: 2, ghsa: "GHSA-aaaa", ecosystem: npm, pkg: "lodash"},
		{name: webApp, number: 3, ghsa: "GHSA-bbbb", ecosystem: npm, pkg: "lodash"},
		{name: webApp, number: 4, ghsa: "GHSA-cccc", ecosystem: npm, pkg: "lodash"},
		// Each snoozed: snoozed until the earliest end.
		{name: webApp, number: 10, ghsa: "GHSA-s001", ecosystem: npm, pkg: "example-snooze"},
		{name: webApp, number: 11, ghsa: "GHSA-s002", ecosystem: npm, pkg: "example-snooze"},
		// Each dismissed: dismissed.
		{name: webApp, number: 20, ghsa: "GHSA-d001", ecosystem: npm, pkg: "example-dismiss"},
		{name: exampleAPI, number: 21, ghsa: "GHSA-d002", ecosystem: npm, pkg: "example-dismiss"},
		// One snoozed, one dismissed: snoozed until the snooze's end.
		{name: webApp, number: 30, ghsa: "GHSA-m001", ecosystem: npm, pkg: "example-mixed"},
		{name: webApp, number: 31, ghsa: "GHSA-m002", ecosystem: npm, pkg: "example-mixed"},
		// One dismissed, one with no triage whose alerts all closed, which shows nothing.
		{name: webApp, number: 40, ghsa: "GHSA-c001", ecosystem: npm, pkg: "example-closed"},
		{name: webApp, number: 41, ghsa: "GHSA-c002", ecosystem: npm, pkg: "example-closed", closed: true},
		// One advisory of two packages, dismissed.
		{name: webApp, number: 50, ghsa: "GHSA-span", ecosystem: "GO", pkg: "example.com/one"},
		{name: exampleAPI, number: 51, ghsa: "GHSA-span", ecosystem: "GO", pkg: "example.com/two"},
		// How each ecosystem compares names, and an alert that names no package.
		{name: webApp, number: 60, ghsa: "GHSA-p001", ecosystem: "PIP", pkg: "Zope_Interface"},
		{name: webApp, number: 61, ghsa: "GHSA-p002", ecosystem: "RUST", pkg: "Serde_Json"},
		{name: webApp, number: 62, ghsa: "GHSA-p003", ecosystem: "GO", pkg: "github.com/Acme-Org/Lib"},
		{name: webApp, number: 63, ghsa: "GHSA-p004"},
		{name: webApp, number: 64, ghsa: "GHSA-p005", ecosystem: "PIP", pkg: "Py__YAML..Ext"},
		{name: webApp, number: 65, ghsa: "GHSA-p006", ecosystem: "NUGET", pkg: "Newtonsoft.Json"},
	}

	stmts := make([]string, 0, len(alerts)+16)
	for _, a := range alerts {
		stmts = append(stmts, a.insert())
	}

	execAll(t, db, append(stmts,
		cardTriage("dependabot:GHSA-aaaa", snoozeLater, "dependabot:acme-org/web-app#1"),
		cardTriage("dependabot:GHSA-bbbb", "", "dependabot:acme-org/web-app#3"),
		cardTriage("dependabot:GHSA-s001", snoozeLast, "dependabot:acme-org/web-app#10"),
		cardTriage("dependabot:GHSA-s002", snoozeSoon, "dependabot:acme-org/web-app#11"),
		cardTriage("dependabot:GHSA-d001", "", "dependabot:acme-org/web-app#20"),
		cardTriage("dependabot:GHSA-d002", "", "dependabot:acme-org/example-api#21"),
		cardTriage("dependabot:GHSA-m001", snoozeLater, "dependabot:acme-org/web-app#30"),
		cardTriage("dependabot:GHSA-m002", "", "dependabot:acme-org/web-app#31"),
		cardTriage("dependabot:GHSA-c001", "", "dependabot:acme-org/web-app#40"),
		cardTriage("dependabot:GHSA-span", "", "dependabot:acme-org/web-app#50", "dependabot:acme-org/example-api#51"),
		cardTriage("dependabot:GHSA-p001", ""),
		cardTriage("dependabot:GHSA-p002", ""),
		cardTriage("dependabot:GHSA-p003", ""),
		cardTriage("dependabot:GHSA-p004", ""),
		cardTriage("dependabot:GHSA-p005", ""),
		cardTriage("dependabot:GHSA-p006", ""),
		cardTriage("dependabot:GHSA-gone", ""),
		cardTriage("code-scanning:CodeQL/go/sql-injection", snoozeSoon, "code-scanning:acme-org/web-app#7"),
		`INSERT INTO security_triage (target, key, dismissed_at, updated_at)
			VALUES ('alert', 'dependabot:acme-org/web-app#4', `+at+`, `+at+`)`,
		`INSERT INTO security_triage (target, key, dismissed_at, updated_at)
			VALUES ('repo', 'acme-org/example-api', `+at+`, `+at+`)`,
	)...)

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	date := func(stamp string) string { return strings.Trim(stamp, "'") }

	assert.Equal(t, []string{
		"alert dependabot:acme-org/web-app#4 dismissed " + date(at) + " []",
		`card code-scanning:CodeQL/go/sql-injection snoozed ` + date(snoozeSoon) + ` ["code-scanning:acme-org/web-app#7"]`,
		"card dependabot:/GHSA-p004 dismissed " + date(at) + " []",
		"card dependabot:go/example.com/one dismissed " + date(at) +
			` ["dependabot:acme-org/example-api#51","dependabot:acme-org/web-app#50"]`,
		"card dependabot:go/example.com/two dismissed " + date(at) +
			` ["dependabot:acme-org/example-api#51","dependabot:acme-org/web-app#50"]`,
		"card dependabot:go/github.com/Acme-Org/Lib dismissed " + date(at) + " []",
		`card dependabot:npm/example-closed dismissed ` + date(at) + ` ["dependabot:acme-org/web-app#40"]`,
		`card dependabot:npm/example-dismiss dismissed ` + date(at) +
			` ["dependabot:acme-org/example-api#21","dependabot:acme-org/web-app#20"]`,
		`card dependabot:npm/example-mixed snoozed ` + date(snoozeLater) +
			` ["dependabot:acme-org/web-app#30","dependabot:acme-org/web-app#31"]`,
		`card dependabot:npm/example-snooze snoozed ` + date(snoozeSoon) +
			` ["dependabot:acme-org/web-app#10","dependabot:acme-org/web-app#11"]`,
		"card dependabot:nuget/newtonsoft.json dismissed " + date(at) + " []",
		"card dependabot:pip/py-yaml-ext dismissed " + date(at) + " []",
		"card dependabot:pip/zope-interface dismissed " + date(at) + " []",
		"card dependabot:rust/serde-json dismissed " + date(at) + " []",
		"repo acme-org/example-api dismissed " + date(at) + " []",
	}, triageOf(t, db), "lodash has an advisory showing with no triage, so it has none and shows in Open; "+
		"GHSA-gone's card, which no alert is of, is dropped")

	assert.Equal(t, []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, testutil.Column[int](t, db,
		`SELECT (snoozed_until IS NULL) + (dismissed_at IS NULL) FROM security_triage ORDER BY target, key`),
		"each set aside one way")
	assert.Empty(t, testutil.Column[string](t, db,
		`SELECT name FROM sqlite_master WHERE name LIKE 'security_package_%'`), "the scratch tables are gone")
}

// TestSecurityPackageCardsMoveTheMerges migrates a database to 0129, stores Dependabot
// alerts and merges, then applies 0130_security_package_cards: each merge's advisory cards
// move to their packages' cards on its repository, or on any for an advisory with no alert
// there, each once; the other kinds' keys stay, and a key no alert is of is dropped.
func TestSecurityPackageCardsMoveTheMerges(t *testing.T) {
	t.Parallel()

	db, path := openDB(t)

	through129, _ := embeddedThrough(t, 129)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: through129})
	require.NoError(t, err)

	alerts := []storedAlert{
		{name: webApp, number: 1, ghsa: "GHSA-aaaa", ecosystem: npm, pkg: "lodash"},
		{name: webApp, number: 2, ghsa: "GHSA-bbbb", ecosystem: npm, pkg: "lodash", closed: true},
		{name: webApp, number: 3, ghsa: "GHSA-span", ecosystem: "GO", pkg: "example.com/one"},
		{name: exampleAPI, number: 4, ghsa: "GHSA-span", ecosystem: "GO", pkg: "example.com/two"},
	}

	stmts := make([]string, 0, len(alerts)+4)
	for _, a := range alerts {
		stmts = append(stmts, a.insert())
	}

	execAll(t, db, append(stmts,
		merge(webApp, 45, "dependabot:GHSA-aaaa", "dependabot:GHSA-bbbb", "code-scanning:CodeQL/go/a"),
		merge(exampleAPI, 46, "dependabot:GHSA-aaaa"),
		merge(exampleAPI, 47, "dependabot:GHSA-span"),
		merge(webApp, 48, "dependabot:GHSA-gone"),
		merge(webApp, 49, "code-scanning:CodeQL/go/a"),
	)...)

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	assert.Equal(t, []string{
		`example-api#46 ["dependabot:npm/lodash"]`,
		`example-api#47 ["dependabot:go/example.com/two"]`,
		`web-app#45 ["code-scanning:CodeQL/go/a","dependabot:npm/lodash"]`,
		`web-app#48 []`,
		`web-app#49 ["code-scanning:CodeQL/go/a"]`,
	}, testutil.Column[string](t, db, `SELECT repo_name || '#' || number || ' ' || cards FROM security_merges
		ORDER BY repo_name, number`),
		"two advisories of lodash are its one card; one with no alert on example-api, as a row the clones raised, "+
			"its package's on any repository; an advisory of two packages, the one on the merge's repository; "+
			"one no alert is of, dropped; a code scanning card's, as it was")
}
