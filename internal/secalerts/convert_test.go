package secalerts

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
)

func TestSeveritiesMapToOneScale(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]Severity{
		"CRITICAL": SeverityCritical, "HIGH": SeverityHigh, "MODERATE": SeverityMedium, "MEDIUM": SeverityMedium,
		"LOW": SeverityLow, "": SeverityMedium, "SEVERE": SeverityMedium,
	} {
		assert.Equal(t, want, dependabotSeverity(in), "Dependabot's %q", in)
	}

	for _, tc := range []struct {
		security, rule string
		want           Severity
	}{
		{"critical", "error", SeverityCritical},
		{"high", "note", SeverityHigh},
		{"medium", "error", SeverityMedium},
		{"low", "error", SeverityLow},
		{"", "error", SeverityHigh},
		{"", "warning", SeverityMedium},
		{"", "note", SeverityLow},
		{"", "none", SeverityLow},
		{"", "", SeverityMedium},
	} {
		assert.Equal(t, tc.want, codeScanningSeverity(tc.security, tc.rule),
			"a security severity of %q, the rule's own %q", tc.security, tc.rule)
	}

	assert.Equal(t, SeverityCritical, secretScanningRow(github.SecretScanningAlert{Number: 1}).severity,
		"a leaked secret is critical")
}

func TestEachKindGroupsByWhatFixesIt(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "GHSA-aaaa-aaaa-aaaa", dependabotRow(github.DependabotAlert{GHSA: "GHSA-aaaa-aaaa-aaaa"}).group)
	assert.Equal(t, "CodeQL/go/sql-injection",
		codeScanningRow(github.CodeScanningAlert{Tool: "CodeQL", RuleID: "go/sql-injection", RuleName: "SQL injection"}).group)
	assert.Equal(t, "osv-scanner/Unnamed", codeScanningRow(github.CodeScanningAlert{Tool: "osv-scanner", RuleName: "Unnamed"}).group)
	assert.Equal(t, "CodeQL/#7", codeScanningRow(github.CodeScanningAlert{Number: 7, Tool: "CodeQL"}).group,
		"a rule with no name is its own group")
	assert.Equal(t, "password", secretScanningRow(github.SecretScanningAlert{SecretType: "password"}).group)
	assert.Equal(t, "secret", secretScanningRow(github.SecretScanningAlert{}).group)

	r := repo.Name{Owner: "Acme-Org", Repo: "Example-Repo"}
	assert.Equal(t, "dependabot:GHSA-aaaa-aaaa-aaaa", cardKey(KindDependabot, "GHSA-aaaa-aaaa-aaaa", r, 3))
	assert.Equal(t, "secret-scanning:acme-org/example-repo#3", cardKey(KindSecretScanning, "password", r, 3),
		"a secret's card is the alert itself")
}

func TestTheRepositorySetIsTheClonesAndThePinnedLessTheMuted(t *testing.T) {
	t.Parallel()

	clones := []repo.Name{
		{Owner: "acme-org", Repo: "example-repo"},
		{Owner: "Acme-Org", Repo: "Example-Repo"},
		{Owner: "acme-org", Repo: "quiet-repo"},
		{Owner: "octo-org", Repo: "muted-org-repo"},
		{Owner: "octo-org", Repo: "loud-repo"},
		{Owner: "acme-org", Repo: "../escape"},
	}
	rules := reporules.Rules{
		Pinned: []string{"acme-org", "octo-user/pinned-repo", "octo-org/loud-repo", "acme-org/example-repo"},
		Muted:  []string{"octo-org", "acme-org/quiet-repo"},
	}

	assert.Equal(t, []member{
		{name: repo.Name{Owner: "Acme-Org", Repo: "Example-Repo"}, cloned: true},
		{name: repo.Name{Owner: "octo-org", Repo: "loud-repo"}, cloned: true},
		{name: repo.Name{Owner: "octo-user", Repo: "pinned-repo"}},
	}, repoSet(clones, rules), "each once, a pinned org no repository, a repository's own rule over its org's")
}

func TestTheScopeGitHubsWordsName(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"repo"}, scopesIn("The 'vulnerabilityAlerts' field requires one of the following "+
		"scopes: ['repo'], but your token has only been granted the: ['read:org'] scopes."))
	assert.Equal(t, []string{"repo", "security_events"}, scopesIn("requires one of the following scopes: ['repo', 'security_events']"))
	assert.Equal(t, []string{"repo"}, scopesIn("Your token lacks a scope."), "repo, when the words name none")
	assert.Equal(t, []string{"repo"}, scopesIn("scopes: []"))

	assert.Equal(t, "gh auth refresh -s security_events", refreshCommand([]string{"repo", "security_events"}))
	assert.Equal(t, "gh auth refresh -s public_repo", refreshCommand([]string{"public_repo"}))
	assert.Equal(t, "gh auth refresh -s repo", refreshCommand(nil))
}

func TestARequirementReadsAsPeopleReadIt(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"= v0.3.7":          "v0.3.7",
		"= 0.30.0":          "0.30.0",
		"=1.5.0":            "1.5.0",
		" = 2.3.1 ":         "2.3.1",
		"0.30.0":            "0.30.0",
		">= 1.0.0, < 1.2.3": ">= 1.0.0, < 1.2.3",
		"< 0.31.0":          "< 0.31.0",
		"^4.1.0":            "^4.1.0",
		"= 1.0.0, = 1.0.1":  "= 1.0.0, = 1.0.1",
		"==1.0":             "==1.0",
		"=":                 "=",
		"":                  "",
	} {
		assert.Equal(t, want, RequirementWords(in), "%q", in)
	}
}
