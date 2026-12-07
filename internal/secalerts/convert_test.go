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
	assert.Equal(t, "dependabot:npm/lodash", cardKey(KindDependabot, "GHSA-aaaa-aaaa-aaaa", "NPM", "lodash", r, 3),
		"a Dependabot alert's card is its package's, whatever its advisory")
	assert.Equal(t, "dependabot:/GHSA-aaaa-aaaa-aaaa", cardKey(KindDependabot, "GHSA-aaaa-aaaa-aaaa", "", "", r, 3),
		"one that names no package is keyed by its advisory in the package's place")
	assert.Equal(t, "code-scanning:CodeQL/go/sql-injection", cardKey(KindCodeScanning, "CodeQL/go/sql-injection", "", "", r, 3))
	assert.Equal(t, "secret-scanning:acme-org/example-repo#3", cardKey(KindSecretScanning, "password", "", "", r, 3),
		"a secret's card is the alert itself")
}

// TestAPackageCardIsKeyedByItsEcosystemAndHowItComparesNames holds the key of a Dependabot
// card to its ecosystem, in lower case, and its package as that ecosystem compares names:
// pip's spellings of one package are one card, npm's tell case apart, and one name in two
// ecosystems is two cards.
func TestAPackageCardIsKeyedByItsEcosystemAndHowItComparesNames(t *testing.T) {
	t.Parallel()

	r := exampleRepo()
	key := func(ecosystem, pkg string) string {
		return cardKey(KindDependabot, "GHSA-aaaa-aaaa-aaaa", ecosystem, pkg, r, 1)
	}

	assert.Equal(t, "dependabot:pip/pyyaml", key("PIP", "PyYAML"))
	assert.Equal(t, key("PIP", "PyYAML"), key("PIP", "pyyaml"))
	assert.Equal(t, key("PIP", "zope.interface"), key("PIP", "Zope_Interface"), "pip compares names as PEP 503 does")
	assert.Equal(t, "dependabot:pip/zope-interface", key("PIP", "zope.interface"))
	assert.Equal(t, "dependabot:rust/serde-json", key("RUST", "serde_json"))
	assert.Equal(t, "dependabot:maven/org.apache.logging.log4j:log4j-core", key("MAVEN", "org.apache.logging.log4j:log4j-core"))
	assert.Equal(t, "dependabot:npm/@babel/traverse", key("NPM", "@babel/traverse"))
	assert.NotEqual(t, key("NPM", "Lodash"), key("NPM", "lodash"), "npm tells case apart")
	assert.NotEqual(t, key("NPM", "requests"), key("PIP", "requests"), "one name in two ecosystems is two cards")
	assert.Equal(t, "dependabot:go/golang.org/x/net", key("GO", "golang.org/x/net"))

	// The names 0130_security_package_cards keys in SQL, keyed alike here
	// (internal/store/migrate's TestSecurityPackageCardsKeepWhatIsSetAside).
	assert.Equal(t, "dependabot:pip/zope-interface", key("PIP", "Zope_Interface"))
	assert.Equal(t, "dependabot:pip/py-yaml-ext", key("PIP", "Py__YAML..Ext"))
	assert.Equal(t, "dependabot:rust/serde-json", key("RUST", "Serde_Json"))
	assert.Equal(t, "dependabot:nuget/newtonsoft.json", key("NUGET", "Newtonsoft.Json"))
	assert.Equal(t, "dependabot:go/github.com/Acme-Org/Lib", key("GO", "github.com/Acme-Org/Lib"))
	assert.Equal(t, "dependabot:go/example.com/one", key("GO", "example.com/one"))
	assert.Equal(t, "dependabot:/GHSA-p004", cardKey(KindDependabot, "GHSA-p004", "", "", r, 1))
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
