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

// The times a package card's sources are set aside until or at, as the driver stores them:
// snoozes far ahead of any run of the tests (one at the driver's full precision), one that
// ended long ago, and a dismissal earlier than at.
const (
	snoozeSoon       = "'2999-12-08 10:00:00+00:00'"
	snoozeLater      = "'2999-12-09 10:00:00.123456789+00:00'"
	snoozeLast       = "'2999-12-12 10:00:00+00:00'"
	snoozeEnded      = "'2000-01-01 10:00:00+00:00'"
	dismissedEarlier = "'2026-10-01 10:00:00+00:00'"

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

// heldList is held as the JSON array a triage row stores.
func heldList(held []string) string {
	if len(held) == 0 {
		return "[]"
	}

	return `["` + strings.Join(held, `","`) + `"]`
}

// cardTriage is the statement that sets the card key aside, snoozed until until or, for
// "", dismissed at at, holding the alerts held.
func cardTriage(key, until string, held ...string) string {
	if until == "" {
		return cardDismissal(key, at, held...)
	}

	return fmt.Sprintf(`INSERT INTO security_triage (target, key, snoozed_until, alerts, updated_at)
		VALUES ('card', %q, %s, '%s', %s)`, key, until, heldList(held), at)
}

// cardDismissal is the statement that dismisses the card key at when, holding the alerts
// held.
func cardDismissal(key, when string, held ...string) string {
	return fmt.Sprintf(`INSERT INTO security_triage (target, key, dismissed_at, alerts, updated_at)
		VALUES ('card', %q, %s, '%s', %s)`, key, when, heldList(held), at)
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

// through129 opens a database migrated to 0129, stores stmts in it, applies the rest, and
// returns it.
func through129(t *testing.T, stmts ...string) *sql.DB {
	t.Helper()

	db, path := openDB(t)

	source, _ := embeddedThrough(t, 129)
	_, err := migrate.Apply(t.Context(), db, path, migrate.Options{Source: source})
	require.NoError(t, err)

	execAll(t, db, stmts...)

	_, err = migrate.Apply(t.Context(), db, path, migrate.Options{})
	require.NoError(t, err)

	return db
}

// webAlert is the key of web-app's alert number, as the secalerts package writes it.
func webAlert(number int) string {
	return fmt.Sprintf("dependabot:acme-org/web-app#%d", number)
}

// TestSecurityPackageCardsKeepWhatIsSetAside migrates a database to 0129, stores Dependabot
// alerts of several packages and the triage of their advisories' cards, then applies
// 0130_security_package_cards: each package card holds every alert of it its advisories'
// cards held while still in force, set aside as their merge says (all snoozed, until the
// earliest end; all dismissed, since the earliest dismissal; mixed, until the earliest
// snooze's end), so nothing set aside comes back and nothing showing is hidden; an ended
// snooze, and an advisory with no triage, add nothing and take nothing away; an advisory of
// two packages moves to both, each holding its own alerts; a key no alert is of is
// dropped; and every other triage stays as it was.
func TestSecurityPackageCardsKeepWhatIsSetAside(t *testing.T) {
	t.Parallel()

	alerts := []storedAlert{
		// lodash: one advisory snoozed, holding web-app's alert but not example-api's, opened
		// since; one dismissed; one showing with no triage of its own (its alert dismissed
		// alone).
		{name: webApp, number: 1, ghsa: "GHSA-aaaa", ecosystem: npm, pkg: "lodash"},
		{name: exampleAPI, number: 2, ghsa: "GHSA-aaaa", ecosystem: npm, pkg: "lodash"},
		{name: webApp, number: 3, ghsa: "GHSA-bbbb", ecosystem: npm, pkg: "lodash"},
		{name: webApp, number: 4, ghsa: "GHSA-cccc", ecosystem: npm, pkg: "lodash"},
		// Each snoozed: snoozed until the earliest end.
		{name: webApp, number: 10, ghsa: "GHSA-s001", ecosystem: npm, pkg: "example-snooze"},
		{name: webApp, number: 11, ghsa: "GHSA-s002", ecosystem: npm, pkg: "example-snooze"},
		// Each dismissed: dismissed since the earliest.
		{name: webApp, number: 20, ghsa: "GHSA-d001", ecosystem: npm, pkg: "example-dismiss"},
		{name: exampleAPI, number: 21, ghsa: "GHSA-d002", ecosystem: npm, pkg: "example-dismiss"},
		// One snoozed, one dismissed: snoozed until the snooze's end.
		{name: webApp, number: 30, ghsa: "GHSA-m001", ecosystem: npm, pkg: "example-mixed"},
		{name: webApp, number: 31, ghsa: "GHSA-m002", ecosystem: npm, pkg: "example-mixed"},
		// One dismissed, one with no triage whose alerts all closed.
		{name: webApp, number: 40, ghsa: "GHSA-c001", ecosystem: npm, pkg: "example-closed"},
		{name: webApp, number: 41, ghsa: "GHSA-c002", ecosystem: npm, pkg: "example-closed", closed: true},
		// One snooze that ended, one dismissed: the dismissal alone.
		{name: webApp, number: 70, ghsa: "GHSA-e001", ecosystem: npm, pkg: "example-ended"},
		{name: webApp, number: 71, ghsa: "GHSA-e002", ecosystem: npm, pkg: "example-ended"},
		// A snooze that ended alone: nothing set aside.
		{name: webApp, number: 72, ghsa: "GHSA-e003", ecosystem: npm, pkg: "example-over"},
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
		{name: webApp, number: 66, ghsa: "GHSA-p007", ecosystem: npm, pkg: "@Babel/Traverse"},
		{name: webApp, number: 67, ghsa: "GHSA-p008", ecosystem: "MAVEN", pkg: "org.apache.logging.log4j:log4j-core"},
	}

	stmts := make([]string, 0, len(alerts)+24)
	for _, a := range alerts {
		stmts = append(stmts, a.insert())
	}

	db := through129(t, append(stmts,
		cardTriage("dependabot:GHSA-aaaa", snoozeLater, webAlert(1)),
		cardTriage("dependabot:GHSA-bbbb", "", webAlert(3)),
		cardTriage("dependabot:GHSA-s001", snoozeLast, webAlert(10)),
		cardTriage("dependabot:GHSA-s002", snoozeSoon, webAlert(11)),
		cardTriage("dependabot:GHSA-d001", "", webAlert(20)),
		cardDismissal("dependabot:GHSA-d002", dismissedEarlier, "dependabot:acme-org/example-api#21"),
		cardTriage("dependabot:GHSA-m001", snoozeLater, webAlert(30)),
		cardTriage("dependabot:GHSA-m002", "", webAlert(31)),
		cardTriage("dependabot:GHSA-c001", "", webAlert(40)),
		cardTriage("dependabot:GHSA-e001", snoozeEnded, webAlert(70)),
		cardTriage("dependabot:GHSA-e002", "", webAlert(71)),
		cardTriage("dependabot:GHSA-e003", snoozeEnded, webAlert(72)),
		cardTriage("dependabot:GHSA-span", "", webAlert(50), "dependabot:acme-org/example-api#51"),
		cardTriage("dependabot:GHSA-p001", "", webAlert(60)),
		cardTriage("dependabot:GHSA-p002", "", webAlert(61)),
		cardTriage("dependabot:GHSA-p003", "", webAlert(62)),
		cardTriage("dependabot:GHSA-p004", "", webAlert(63)),
		cardTriage("dependabot:GHSA-p005", "", webAlert(64)),
		cardTriage("dependabot:GHSA-p006", "", webAlert(65)),
		cardTriage("dependabot:GHSA-p007", "", webAlert(66)),
		cardTriage("dependabot:GHSA-p008", "", webAlert(67)),
		cardTriage("dependabot:GHSA-gone", ""),
		cardTriage("code-scanning:CodeQL/go/sql-injection", snoozeSoon, "code-scanning:acme-org/web-app#7"),
		`INSERT INTO security_triage (target, key, dismissed_at, updated_at)
			VALUES ('alert', 'dependabot:acme-org/web-app#4', `+at+`, `+at+`)`,
		`INSERT INTO security_triage (target, key, snoozed_until, updated_at)
			VALUES ('alert', 'dependabot:acme-org/web-app#72', `+snoozeSoon+`, `+at+`)`,
		`INSERT INTO security_triage (target, key, dismissed_at, updated_at)
			VALUES ('repo', 'acme-org/example-api', `+at+`, `+at+`)`,
	)...)

	date := func(stamp string) string { return strings.Trim(stamp, "'") }
	dismissed := "dismissed " + date(at)

	assert.Equal(t, []string{
		"alert dependabot:acme-org/web-app#4 " + dismissed + " []",
		"alert dependabot:acme-org/web-app#72 snoozed " + date(snoozeSoon) + " []",
		`card code-scanning:CodeQL/go/sql-injection snoozed ` + date(snoozeSoon) + ` ["code-scanning:acme-org/web-app#7"]`,
		"card dependabot:/GHSA-p004 " + dismissed + ` ["dependabot:acme-org/web-app#63"]`,
		"card dependabot:go/example.com/one " + dismissed + ` ["dependabot:acme-org/web-app#50"]`,
		"card dependabot:go/example.com/two " + dismissed + ` ["dependabot:acme-org/example-api#51"]`,
		"card dependabot:go/github.com/Acme-Org/Lib " + dismissed + ` ["dependabot:acme-org/web-app#62"]`,
		"card dependabot:maven/org.apache.logging.log4j:log4j-core " + dismissed + ` ["dependabot:acme-org/web-app#67"]`,
		"card dependabot:npm/@Babel/Traverse " + dismissed + ` ["dependabot:acme-org/web-app#66"]`,
		"card dependabot:npm/example-closed " + dismissed + ` ["dependabot:acme-org/web-app#40"]`,
		"card dependabot:npm/example-dismiss dismissed " + date(dismissedEarlier) +
			` ["dependabot:acme-org/example-api#21","dependabot:acme-org/web-app#20"]`,
		"card dependabot:npm/example-ended " + dismissed + ` ["dependabot:acme-org/web-app#71"]`,
		"card dependabot:npm/example-mixed snoozed " + date(snoozeLater) +
			` ["dependabot:acme-org/web-app#30","dependabot:acme-org/web-app#31"]`,
		"card dependabot:npm/example-snooze snoozed " + date(snoozeSoon) +
			` ["dependabot:acme-org/web-app#10","dependabot:acme-org/web-app#11"]`,
		"card dependabot:npm/lodash snoozed " + date(snoozeLater) +
			` ["dependabot:acme-org/web-app#1","dependabot:acme-org/web-app#3"]`,
		"card dependabot:nuget/newtonsoft.json " + dismissed + ` ["dependabot:acme-org/web-app#65"]`,
		"card dependabot:pip/py-yaml-ext " + dismissed + ` ["dependabot:acme-org/web-app#64"]`,
		"card dependabot:pip/zope-interface " + dismissed + ` ["dependabot:acme-org/web-app#60"]`,
		"card dependabot:rust/serde-json " + dismissed + ` ["dependabot:acme-org/web-app#61"]`,
		"repo acme-org/example-api " + dismissed + " []",
	}, triageOf(t, db), "lodash holds what its snoozed and dismissed advisories held, so example-api's newer alert "+
		"and the advisory with no triage show; the ended snooze leaves the dismissal beside it alone, and alone "+
		"leaves nothing; GHSA-gone's card, which no alert is of, is dropped; the alerts' and the repository's own "+
		"triage stay")

	assert.Equal(t, []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, testutil.Column[int](t, db,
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

	alerts := []storedAlert{
		{name: webApp, number: 1, ghsa: "GHSA-aaaa", ecosystem: npm, pkg: "lodash"},
		{name: webApp, number: 2, ghsa: "GHSA-bbbb", ecosystem: npm, pkg: "lodash", closed: true},
		{name: webApp, number: 3, ghsa: "GHSA-span", ecosystem: "GO", pkg: "example.com/one"},
		{name: exampleAPI, number: 4, ghsa: "GHSA-span", ecosystem: "GO", pkg: "example.com/two"},
		{name: webApp, number: 5, ghsa: "GHSA-scop", ecosystem: npm, pkg: "@babel/traverse"},
		{name: webApp, number: 6, ghsa: "GHSA-mavn", ecosystem: "MAVEN", pkg: "org.apache.logging.log4j:log4j-core"},
	}

	stmts := make([]string, 0, len(alerts)+7)
	for _, a := range alerts {
		stmts = append(stmts, a.insert())
	}

	db := through129(t, append(stmts,
		merge(webApp, 45, "dependabot:GHSA-aaaa", "dependabot:GHSA-bbbb", "code-scanning:CodeQL/go/a"),
		merge(exampleAPI, 46, "dependabot:GHSA-aaaa"),
		merge(exampleAPI, 47, "dependabot:GHSA-span"),
		merge(webApp, 48, "dependabot:GHSA-gone"),
		merge(webApp, 49, "code-scanning:CodeQL/go/a"),
		merge(webApp, 50, "dependabot:GHSA-aaaa", "dependabot:GHSA-aaaa", "code-scanning:CodeQL/go/a",
			"code-scanning:CodeQL/go/a"),
		merge(webApp, 51, "dependabot:GHSA-scop", "dependabot:GHSA-mavn"),
	)...)

	assert.Equal(t, []string{
		`example-api#46 ["dependabot:npm/lodash"]`,
		`example-api#47 ["dependabot:go/example.com/two"]`,
		`web-app#45 ["code-scanning:CodeQL/go/a","dependabot:npm/lodash"]`,
		`web-app#48 []`,
		`web-app#49 ["code-scanning:CodeQL/go/a"]`,
		`web-app#50 ["code-scanning:CodeQL/go/a","dependabot:npm/lodash"]`,
		`web-app#51 ["dependabot:maven/org.apache.logging.log4j:log4j-core","dependabot:npm/@babel/traverse"]`,
	}, testutil.Column[string](t, db, `SELECT repo_name || '#' || number || ' ' || cards FROM security_merges
		ORDER BY repo_name, number`),
		"two advisories of lodash are its one card; one with no alert on example-api, as a row the clones raised, "+
			"its package's on any repository; an advisory of two packages, the one on the merge's repository; "+
			"one no alert is of, dropped; a key twice, once; a code scanning card's, as it was; a scoped npm "+
			"package and a Maven artifact, as written")
}
