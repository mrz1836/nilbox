package core

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts"
)

func TestTheSecurityTabsKindsAreThePromptLibrarys(t *testing.T) {
	t.Parallel()

	kinds := make([]prompts.AlertKind, 0, len(secalerts.Kinds()))
	for _, k := range secalerts.Kinds() {
		kinds = append(kinds, prompts.AlertKind(k))
	}

	assert.Equal(t, prompts.AlertKinds(), kinds, "an alert's kind is named alike in both, in the same order")
}

func TestPromptAlertFillsInEachKindOfAlertFromItsCard(t *testing.T) {
	t.Parallel()

	dependabot := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindDependabot, Owner: boundOwner, Name: boundRepo,
		Alert: secalerts.Alert{
			URL: "https://github.com/acme-org/example-repo/security/dependabot/7", Severity: secalerts.SeverityHigh,
			ManifestPath: "go.mod", Requirements: "= 0.30.0",
		},
		Advisory: &secalerts.Advisory{
			GHSA: "GHSA-2c6m-9xrv-q8fj", CVEs: []string{"CVE-2026-1", "CVE-2026-2"}, Package: "golang.org/x/net",
			Ecosystem: "Go", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0",
		},
	})
	assert.Equal(t, prompts.Alert{
		Kind: prompts.AlertDependabot, URL: "https://github.com/acme-org/example-repo/security/dependabot/7",
		Severity: "high", Advisory: "GHSA-2c6m-9xrv-q8fj", CVE: "CVE-2026-1, CVE-2026-2", Package: "golang.org/x/net",
		Ecosystem: "Go", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0", ManifestPath: "go.mod",
		Requires: "= 0.30.0",
	}, dependabot)

	code := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindCodeScanning,
		Alert: secalerts.Alert{
			Severity: secalerts.SeverityMedium, Message: "Sensitive data flows to a log.",
			Location: &secalerts.Location{Path: "internal/auth/login.go", StartLine: 42, EndLine: 44},
		},
		Rule: &secalerts.Rule{Tool: "CodeQL", ID: "go/clear-text-logging", Name: "Clear-text logging"},
	})
	assert.Equal(t, prompts.Alert{
		Kind: prompts.AlertCodeScanning, Severity: "medium", Rule: "go/clear-text-logging", Tool: "CodeQL",
		Message: "Sensitive data flows to a log.", Location: "internal/auth/login.go:42-44",
	}, code)

	secret := promptAlert(secalerts.OpenAlert{
		Found: true, Kind: secalerts.KindSecretScanning,
		Alert:  secalerts.Alert{Severity: secalerts.SeverityCritical, Location: &secalerts.Location{Path: ".env"}},
		Secret: &secalerts.Secret{Type: "password", Generic: true},
	})
	assert.Equal(t, prompts.Alert{
		Kind: prompts.AlertSecretScanning, Severity: "critical", Location: ".env", SecretType: "password",
	}, secret, "a type with no name for people is named as GitHub keys it, and a generic one has no provider")
}

func TestLaunchAlertsReadsTheSecurityTabsOpenAlert(t *testing.T) {
	t.Parallel()

	c, _ := seedBound(t)
	reader := &launchAlerts{security: c.Security}

	open, found, err := reader.OpenAlert(t.Context(), "code-scanning:acme-org/example-repo#2")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, launcher.OpenAlert{
		Repo:  repo.Name{Owner: boundOwner, Repo: boundRepo},
		Alert: prompts.Alert{Kind: prompts.AlertCodeScanning, Severity: "low"},
	}, open)

	_, found, err = reader.OpenAlert(t.Context(), "code-scanning:acme-org/example-repo#99")
	require.NoError(t, err)
	assert.False(t, found, "an alert not open")

	_, found, err = (&launchAlerts{}).OpenAlert(t.Context(), "code-scanning:acme-org/example-repo#2")
	require.NoError(t, err)
	assert.False(t, found, "no Security tab to read")
}

func TestLaunchAlertsRecordsEachFixThatStarts(t *testing.T) {
	t.Parallel()

	c, _ := seedBound(t)
	reader := &launchAlerts{security: c.Security}
	worktree := filepath.Join(t.TempDir(), "sec-clear-text-logging-20261128")
	at := time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC)

	require.NoError(t, reader.RecordFix(t.Context(), launcher.StartedFix{
		Alert: "code-scanning:acme-org/example-repo#2", Repo: repo.Name{Owner: boundOwner, Repo: boundRepo},
		Branch: "worktree-sec-clear-text-logging-20261128", Worktree: worktree, At: at,
	}))

	var kind, group, branch, dir string

	require.NoError(t, c.DB.QueryRowContext(t.Context(),
		`SELECT kind, group_key, task_branch, worktree FROM security_fixes WHERE repo_owner = ? AND repo_name = ?`,
		boundOwner, boundRepo).Scan(&kind, &group, &branch, &dir))
	assert.Equal(t, string(secalerts.KindCodeScanning), kind)
	assert.NotEmpty(t, group, "the card's group, read from the stored alert")
	assert.Equal(t, "worktree-sec-clear-text-logging-20261128", branch)
	assert.Equal(t, worktree, dir)

	require.NoError(t, (&launchAlerts{}).RecordFix(t.Context(), launcher.StartedFix{Alert: "x"}),
		"no Security tab, nothing to record")
}
