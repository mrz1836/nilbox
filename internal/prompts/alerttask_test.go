package prompts

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// taskShape is what every fix's task looks like: sec-, a slug of hyphenated runs of
// letters and digits, and the day.
var taskShape = regexp.MustCompile(`^sec-[a-z0-9]+(?:-[a-z0-9]+)*-[0-9]{8}$`)

func TestAlertTaskNamesWhatFixesTheAlert(t *testing.T) {
	t.Parallel()

	const day = "20261128"

	tests := []struct {
		name  string
		alert Alert
		want  string
	}{
		{"a Go module", Alert{Kind: AlertDependabot, Package: "golang.org/x/net"}, "sec-net-20261128"},
		{
			"a long Go module path",
			Alert{Kind: AlertDependabot, Package: "github.com/acme-org/very-long-module-name/internal/transport/http2"},
			"sec-http2-20261128",
		},
		{
			"a Go module's major version",
			Alert{Kind: AlertDependabot, Package: "github.com/acme-org/sdk/v2"},
			"sec-sdk-v2-20261128",
		},
		{"a dotted Go module", Alert{Kind: AlertDependabot, Package: "gopkg.in/yaml.v3"}, "sec-yaml-v3-20261128"},
		{"a scoped npm package", Alert{Kind: AlertDependabot, Package: "@babel/core"}, "sec-core-20261128"},
		{
			"a Maven artifact",
			Alert{Kind: AlertDependabot, Package: "org.apache.logging.log4j:log4j-core"},
			"sec-log4j-core-20261128",
		},
		{"a package's case", Alert{Kind: AlertDependabot, Package: "Django"}, "sec-django-20261128"},
		{
			"a CodeQL rule",
			Alert{Kind: AlertCodeScanning, Rule: "go/clear-text-logging", Tool: "CodeQL"},
			"sec-clear-text-logging-20261128",
		},
		{
			"a long CodeQL rule",
			Alert{Kind: AlertCodeScanning, Rule: "js/insecure-randomness-used-for-security-token"},
			"sec-insecure-randomness-used-20261128",
		},
		{
			"a dotted rule",
			Alert{Kind: AlertCodeScanning, Rule: "python.lang.security.audit.eval-detected"},
			"sec-eval-detected-20261128",
		},
		{"an OSV-Scanner rule", Alert{Kind: AlertCodeScanning, Rule: "GHSA-2c6m-9xrv-q8fj"}, "sec-ghsa-2c6m-9xrv-q8fj-20261128"},
		{
			"a secret's type",
			Alert{Kind: AlertSecretScanning, SecretType: "GitHub Personal Access Token"},
			"sec-github-personal-access-20261128",
		},
		{"a generic secret", Alert{Kind: AlertSecretScanning, SecretType: "Password"}, "sec-password-20261128"},
		{"nothing to name it by", Alert{Kind: AlertDependabot, Package: "///"}, "sec-alert-20261128"},
		{"only symbols", Alert{Kind: AlertSecretScanning, SecretType: "—"}, "sec-alert-20261128"},
		{"another kind", Alert{Kind: "example-kind", Package: "golang.org/x/net"}, "sec-alert-20261128"},
		{
			"one unbroken run",
			Alert{Kind: AlertDependabot, Package: "averyveryveryverylongpackagenamewithoutbreaks"},
			"sec-averyveryveryverylongpac-20261128",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := AlertTask(tt.alert, day)

			assert.Equal(t, tt.want, got)
			assert.Regexp(t, taskShape, got)
			assert.LessOrEqual(t, len(strings.TrimSuffix(strings.TrimPrefix(got, "sec-"), "-"+day)), MaxAlertSlug)
		})
	}
}

// TestSampleAlertWorktreesAreFixTasks names each sample fix's worktree as a fix names its
// own, which the prompt editor's preview shows.
func TestSampleAlertWorktreesAreFixTasks(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "sec-net-20260115", sampleAlertWorktree(AlertDependabot))
	assert.Equal(t, "sec-clear-text-logging-20260115", sampleAlertWorktree(AlertCodeScanning))
	assert.Equal(t, "sec-github-personal-access-20260115", sampleAlertWorktree(AlertSecretScanning))
}

func FuzzAlertSlug(f *testing.F) {
	f.Add(string(AlertDependabot), "golang.org/x/net", "", "")
	f.Add(string(AlertCodeScanning), "", "go/clear-text-logging", "")
	f.Add(string(AlertSecretScanning), "", "", "GitHub Personal Access Token")
	f.Add(string(AlertDependabot), "a/v1", "", "")
	f.Add(string(AlertCodeScanning), "", "...////", "")

	f.Fuzz(func(t *testing.T, kind, pkg, rule, secret string) {
		got := AlertSlug(AlertKind(kind), pkg, rule, secret)

		assert.Regexp(t, `^[a-z0-9]+(?:-[a-z0-9]+)*$`, got)
		assert.LessOrEqual(t, len(got), MaxAlertSlug)
	})
}
