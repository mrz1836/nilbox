package prompts

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// alertLaunch returns prompt data for a fix of the sample alert of kind on the fake
// repository's clone, whose remote is origin, in the worktree a repository's launch makes.
func alertLaunch(kind AlertKind) Data {
	d := SampleAlert(kind)
	d.Profile, d.Me = "work", "octo-user"

	return d.WithWorktree(depsWorktree)
}

// TestAlertStarterGoldens pins the starters for security alerts' text for a fix of each
// kind in the worktree a repository's launch makes, in the clone, with no fixed version,
// with no alert behind it (a row the clones alone raise), and with nothing optional known. Rewrite them with go test ./internal/prompts -run
// TestAlertStarterGoldens -update.
func TestAlertStarterGoldens(t *testing.T) {
	t.Parallel()

	unpatched := alertLaunch(AlertDependabot)
	unpatched.PatchedVersion, unpatched.CVE = "", ""

	bareCode := alertLaunch(AlertCodeScanning)
	bareCode.Location, bareCode.Message, bareCode.Severity = "", "", ""

	bareSecret := alertLaunch(AlertSecretScanning)
	bareSecret.Location, bareSecret.Provider = "", ""

	noAlert := alertLaunch(AlertDependabot)
	noAlert.NoAlert, noAlert.AlertURL = true, "https://github.com/advisories/GHSA-2c6m-9xrv-q8fj"

	odd := alertLaunch(AlertSecretScanning)
	odd.Remote = "up stream"

	tests := []struct {
		name    string
		starter string
		data    Data
	}{
		{name: "fix security alert in a worktree", starter: StarterFixSecurityAlert, data: alertLaunch(AlertDependabot)},
		{
			name: "fix security alert in the clone", starter: StarterFixSecurityAlert,
			data: alertLaunch(AlertDependabot).WithWorktree(""),
		},
		{name: "fix security alert with no fixed version", starter: StarterFixSecurityAlert, data: unpatched},
		{name: "fix security alert with no alert", starter: StarterFixSecurityAlert, data: noAlert},
		{name: "fix code scanning alert in a worktree", starter: StarterFixCodeScanning, data: alertLaunch(AlertCodeScanning)},
		{name: "fix code scanning alert with nothing optional", starter: StarterFixCodeScanning, data: bareCode},
		{
			name: "remove leaked secret in a worktree", starter: StarterRemoveLeakedSecret,
			data: alertLaunch(AlertSecretScanning),
		},
		{name: "remove leaked secret with nothing optional", starter: StarterRemoveLeakedSecret, data: bareSecret},
		{name: "remove leaked secret with a remote that is not plain", starter: StarterRemoveLeakedSecret, data: odd},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := starterTemplate(t, tt.starter).Render(tt.data)
			require.NoError(t, err)

			path := goldenPath(tt.name)
			if *update {
				writeGolden(t, path, got)
			}

			want, err := os.ReadFile(path) //nolint:gosec // a fixed case name under testdata
			require.NoError(t, err)
			assert.Equal(t, string(want), got)
		})
	}
}

// TestAlertStartersAreForTheirKindOfAlert checks how the three fixes launch: for security
// alerts alone, each covering its own kind, as agent prompts, in a fresh worktree, out of
// plan mode, and with every other setting inherited.
func TestAlertStartersAreForTheirKindOfAlert(t *testing.T) {
	t.Parallel()

	want := map[string]AlertKind{
		StarterFixSecurityAlert: AlertDependabot, StarterFixCodeScanning: AlertCodeScanning,
		StarterRemoveLeakedSecret: AlertSecretScanning,
	}

	for _, st := range alertStarters() {
		assert.Equal(t, AppliesToAlert, st.AppliesTo, st.Key)
		assert.Equal(t, []AlertKind{want[st.Key]}, st.AlertKinds, st.Key)
		assert.Equal(t, PurposeAgent, st.purpose(), st.Key)
		assert.Equal(t, new(true), st.Worktree, "%s works in a fresh worktree", st.Key)
		assert.Equal(t, new(false), st.PlanMode, "%s opens its own pull request, so it starts at once", st.Key)
		assert.Empty(t, st.Models, st.Key)
		assert.Empty(t, st.Effort, st.Key)
		assert.Equal(t, []string{beforeBaseBranch(st.Body)}, st.Earlier,
			"%s's copies from before a base branch take its text now", st.Key)
		assert.Empty(t, st.ExtraArgs, st.Key)
	}

	assert.Equal(t, []string{
		alertStarters()[0].Key, alertStarters()[1].Key, alertStarters()[2].Key,
	}, alertStarterKeys())
}

// TestTheLeakedSecretStarterNeverAsksForTheSecret checks what the secret's fix says of the
// value itself: that the prompt doesn't hold it, never to write it anywhere, never to
// rewrite history, and to name what to rotate.
func TestTheLeakedSecretStarterNeverAsksForTheSecret(t *testing.T) {
	t.Parallel()

	got, err := starterTemplate(t, StarterRemoveLeakedSecret).Render(alertLaunch(AlertSecretScanning))
	require.NoError(t, err)

	for _, want := range []string{
		"The secret's value isn't in this prompt.",
		"Never put it anywhere new: not in a command you type, a commit message",
		"The diff that takes it out of the code shows the line it was on, and that is expected",
		"without ever typing the value",
		"Never rewrite history",
		"names what to rotate: the secret's type and its provider, GitHub, each file it was in,",
		"never dismiss, resolve, or reopen the alert on GitHub",
	} {
		assert.Contains(t, got, want)
	}

	assert.NotContains(t, got, "{{", "every variable is filled in")

	generic := alertLaunch(AlertSecretScanning)
	generic.SecretType, generic.Provider = "Password", ""

	got, err = starterTemplate(t, StarterRemoveLeakedSecret).Render(generic)
	require.NoError(t, err)
	assert.Contains(t, got, "names what to rotate: the secret's type, each file it was in,",
		"a secret with no provider reads as a list all the same")
	assert.Contains(t, got, "it has to be revoked at its provider and replaced")
}
