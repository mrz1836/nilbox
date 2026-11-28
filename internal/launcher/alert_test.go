package launcher

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The keys of the harness's open security alerts, as the Security tab names them.
const (
	dependabotAlert = "dependabot:acme-org/example-repo#7"
	codeAlert       = "code-scanning:acme-org/example-repo#4"
	secretAlert     = "secret-scanning:acme-org/example-repo#2"
	otherRepoAlert  = "dependabot:acme-org/other-repo#1"
)

// errAlertsDown is a read of the Security tab's alerts that failed.
var errAlertsDown = errors.New("the security alerts can't be read")

// fakeAlerts answers the open security alerts by their keys, or fails.
type fakeAlerts struct {
	open map[string]OpenAlert
	err  error
}

func (f fakeAlerts) OpenAlert(_ context.Context, key string) (OpenAlert, bool, error) {
	a, ok := f.open[key]

	return a, ok, f.err
}

// exampleAlerts are an open alert of each kind on the harness's repository, and one on
// another repository, as the Security tab reads them.
func exampleAlerts() map[string]OpenAlert {
	example := repo.Name{Owner: acmeOrg, Repo: exampleRepo}

	return map[string]OpenAlert{
		dependabotAlert: {Repo: example, Alert: prompts.Alert{
			Kind: prompts.AlertDependabot, URL: "https://github.com/acme-org/example-repo/security/dependabot/7",
			Severity: "high", Advisory: "GHSA-2c6m-9xrv-q8fj", CVE: "CVE-2026-12345", Package: "golang.org/x/net",
			Ecosystem: "Go", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0", ManifestPath: "go.mod",
			Requires: "= 0.30.0",
		}},
		codeAlert: {Repo: example, Alert: prompts.Alert{
			Kind: prompts.AlertCodeScanning, URL: "https://github.com/acme-org/example-repo/security/code-scanning/4",
			Severity: "medium", Rule: "go/clear-text-logging", Tool: "CodeQL", Message: "Sensitive data flows to a log.",
			Location: "internal/auth/login.go:42",
		}},
		secretAlert: {Repo: example, Alert: prompts.Alert{
			Kind: prompts.AlertSecretScanning, URL: "https://github.com/acme-org/example-repo/security/secret-scanning/2",
			Severity: "critical", Location: "config/dev.env:3", SecretType: "GitHub Personal Access Token",
			Provider: "GitHub",
		}},
		otherRepoAlert: {Repo: repo.Name{Owner: acmeOrg, Repo: "other-repo"}, Alert: prompts.Alert{
			Kind: prompts.AlertDependabot, Advisory: "GHSA-2c6m-9xrv-q8fj", Package: "golang.org/x/net",
		}},
	}
}

// withAlerts gives the harness's library the starter prompts for security alerts, as it
// holds them once the Security tab is on, and its launcher the open alerts.
func (h *launchHarness) withAlerts(t *testing.T) {
	t.Helper()

	library := prompts.NewService(prompts.Config{Store: h.prompts})

	for _, key := range []string{
		prompts.StarterFixSecurityAlert, prompts.StarterFixCodeScanning, prompts.StarterRemoveLeakedSecret,
	} {
		_, err := library.AddStarter(t.Context(), key)
		require.NoError(t, err)
	}

	h.cfg.Alerts = fakeAlerts{open: exampleAlerts()}
	h.withFacts(StoredRepo{Found: true, DefaultBranch: "main", ViewerPermission: "WRITE"})
}

// alertRequest asks to fix the alert key on the harness's clone with the prompt nickname.
func (h *launchHarness) alertRequest(t *testing.T, nickname, key string) RepoLaunchRequest {
	t.Helper()

	req := h.repoRequest(t)
	req.PromptID, req.Alert = h.promptID(t, nickname), key

	return req
}

func TestLaunchRepoFillsAPromptForAlertsInWithEachKindOfAlert(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, starter, alert, task string
		want                       []string
	}{
		{
			name: "dependabot", starter: "Fix security alert", alert: dependabotAlert, task: "sec-net-20260314",
			want: []string{
				"Fix Dependabot alert GHSA-2c6m-9xrv-q8fj in acme-org/example-repo: golang.org/x/net (Go) is at a " +
					"version the advisory covers, rated high.\nhttps://github.com/acme-org/example-repo/security/dependabot/7\n",
				"The advisory covers < 0.31.0 (CVE-2026-12345). The first version that fixes it is 0.31.0. The alert names " +
					"go.mod, which requires = 0.30.0.",
				"Move the package to 0.31.0 or later in each of those manifests",
				"as in fix(deps): bump golang.org/x/net to 0.31.0.",
			},
		},
		{
			name: "code scanning", starter: "Fix code scanning", alert: codeAlert, task: "sec-clear-text-logging-20260314",
			want: []string{
				"Fix code scanning alert go/clear-text-logging in acme-org/example-repo, raised by CodeQL, rated medium.",
				"It points at internal/auth/login.go:42. The tool said: Sensitive data flows to a log.",
				"as in fix: resolve go/clear-text-logging.",
			},
		},
		{
			name: "secret scanning", starter: "Remove leaked secret", alert: secretAlert,
			task: "sec-github-personal-access-20260314",
			want: []string{
				"Remove the leaked GitHub Personal Access Token from the code of acme-org/example-repo.",
				"GitHub first found it at config/dev.env:3.",
				"it has to be revoked at its provider, GitHub, and replaced",
				"Never rewrite history",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newLaunchHarness(t)
			h.withAlerts(t)

			res, _, prompt := h.launchRepo(t, h.alertRequest(t, tt.starter, tt.alert))
			assert.Equal(t, tt.starter, res.Prompt)
			assert.Equal(t, tt.task, res.Worktree, "a fix starts in a new worktree of its own, named for what fixes it")

			for _, want := range tt.want {
				assert.Contains(t, prompt, want)
			}

			assert.Contains(t, prompt, "`gh pr create --repo acme-org/example-repo --base main`")
			assert.NotContains(t, prompt, "outside contributor")
		})
	}
}

func TestLaunchRepoLeavesAVariableAnotherKindOfAlertHasEmpty(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)

	library := prompts.NewService(prompts.Config{Store: h.prompts})
	_, err := library.Create(t.Context(), prompts.Input{
		Name: "Fix any alert", Nickname: "Fix any", AppliesTo: prompts.AppliesToAlert, AlertKinds: prompts.AlertKinds(),
		Body: "Fix the alert at {{.AlertURL}} ({{.Severity}}).\npackage=[{{.Package}}] rule=[{{.Rule}}] " +
			"secret=[{{.SecretType}}] at=[{{.Location}}]\n",
	})
	require.NoError(t, err)

	_, _, prompt := h.launchRepo(t, h.alertRequest(t, "Fix any", codeAlert))
	assert.Equal(t, "Fix the alert at https://github.com/acme-org/example-repo/security/code-scanning/4 (medium).\n"+
		"package=[] rule=[go/clear-text-logging] secret=[] at=[internal/auth/login.go:42]\n", prompt)
}

func TestARepositoryLaunchRefusesAnAlertItCantFix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prompt  string
		alert   string
		alerts  AlertReader
		want    error
		message string
	}{
		{
			name: "a prompt for alerts with no alert", prompt: "Fix security alert", want: ErrNoAlert,
			message: "“Fix security alert” fixes a security alert: launch it from the alert on the Security tab.",
		},
		{
			name: "an alert with a prompt for repositories", prompt: upgradeDeps, alert: dependabotAlert, want: ErrNoAlert,
			message: "“Upgrade deps” isn't a prompt for security alerts. Pick one that is to fix this alert.",
		},
		{
			name: "an alert not open", prompt: "Fix security alert", alert: "dependabot:acme-org/example-repo#99",
			want:    ErrAlertGone,
			message: "That alert isn't open any more, or the Security tab is off. Check the Security tab.",
		},
		{
			name: "no alerts to read", prompt: "Fix security alert", alert: dependabotAlert, alerts: nilAlerts{},
			want:    ErrAlertGone,
			message: "That alert isn't open any more, or the Security tab is off. Check the Security tab.",
		},
		{
			name: "alerts that can't be read", prompt: "Fix security alert", alert: dependabotAlert,
			alerts: fakeAlerts{err: errAlertsDown}, want: errAlertsDown,
		},
		{
			name: "an alert on another repository", prompt: "Fix security alert", alert: otherRepoAlert,
			want: ErrAlertElsewhere, message: "That alert is on acme-org/other-repo, not acme-org/example-repo.",
		},
		{
			name: "a kind of alert the prompt doesn't cover", prompt: "Fix code scanning", alert: dependabotAlert,
			want:    prompts.ErrWrongKind,
			message: "“Fix code scanning” isn't for Dependabot alerts. Pick a prompt that covers them.",
		},
	}

	for _, tt := range tests {
		for call, run := range repoCalls() {
			t.Run(tt.name+" by "+call, func(t *testing.T) {
				t.Parallel()

				h := newLaunchHarness(t)
				h.withAlerts(t)
				h.useAlerts(tt.alerts)

				err := run(t.Context(), h.service(), h.alertRequest(t, tt.prompt, tt.alert))
				require.ErrorIs(t, err, tt.want)

				if tt.message != "" {
					assert.Equal(t, tt.message, uierr.Message(err))
				}

				assert.Empty(t, h.iterm.opened, "nothing starts")
				assert.Empty(t, h.maker.ensures(), "no worktree is made")
			})
		}
	}
}

// nilAlerts stands for a launcher given no AlertReader.
type nilAlerts struct{}

func (nilAlerts) OpenAlert(context.Context, string) (OpenAlert, bool, error) {
	return OpenAlert{}, false, nil
}

// useAlerts has the harness's launcher read the alerts through a, none for nilAlerts, and
// keeps the open alerts withAlerts gave it for nil.
func (h *launchHarness) useAlerts(a AlertReader) {
	switch a.(type) {
	case nil:
	case nilAlerts:
		h.cfg.Alerts = nil
	default:
		h.cfg.Alerts = a
	}
}

func TestResolveRepoTakesAPromptForAlertsWithItsAlert(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)

	got, err := h.service().ResolveRepo(t.Context(), h.alertRequest(t, "Remove leaked secret", secretAlert))
	require.NoError(t, err)
	assert.Equal(t, "Remove leaked secret", got.Prompt.Nickname)
	assert.Equal(t, SourceLaunch, got.Prompt.Source, "the launch's own pick, inheriting none")
	assert.True(t, got.Worktree.Value, "always a worktree of its own")

	preview, err := h.service().PreviewRepo(t.Context(), h.alertRequest(t, "Remove leaked secret", secretAlert))
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(preview.Prompt, "Remove the leaked GitHub Personal Access Token"))
	assert.Empty(t, h.iterm.opened)
}

func TestTheAlertPromptSourceFillsAnOpenAlertIn(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	h.withAlerts(t)

	source := NewAlertPromptSource(h.service())

	data, kind, err := source.AlertPreviewData(t.Context(), dependabotAlert)
	require.NoError(t, err)
	assert.Equal(t, prompts.AlertDependabot, kind)

	values := data.Values()
	assert.Equal(t, exampleOwner, values["Repo"])
	assert.Equal(t, "main", values["DefaultBranch"], "as the inbox last stored it")
	assert.Empty(t, values["Remote"], "no clone is chosen for a preview")
	assert.Equal(t, "golang.org/x/net", values["Package"])
	assert.Equal(t, "0.31.0", values["PatchedVersion"])
	assert.Empty(t, values["Rule"], "a code scanning alert's own")
	assert.Empty(t, values["Title"], "no item's")
	assert.NotEmpty(t, values["Profile"])
	assert.Empty(t, values["Worktree"], "the session's facts are the caller's")

	_, _, err = source.AlertPreviewData(t.Context(), "dependabot:acme-org/example-repo#99")
	require.ErrorIs(t, err, ErrAlertGone)
}
