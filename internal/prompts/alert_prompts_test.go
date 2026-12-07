package prompts

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// alertInput returns a prompt for security alerts covering kinds that saves cleanly.
func alertInput(nickname string, kinds ...AlertKind) Input {
	return Input{
		Name: nickname + " prompt", Nickname: nickname, AppliesTo: AppliesToAlert, AlertKinds: kinds,
		Body: "Fix the alert at {{.AlertURL}} in {{.Repo}}.",
	}
}

// alertStarterKeys are the starters for security alerts, in the order Seed adds them.
func alertStarterKeys() []string {
	return []string{StarterFixSecurityAlert, StarterFixCodeScanning, StarterRemoveLeakedSecret}
}

func TestAnAlertPromptIsSavedWithTheKindsItCovers(t *testing.T) {
	t.Parallel()

	s, _ := empty(t, nil)
	ctx := t.Context()

	created, err := s.Create(ctx, alertInput("Fix it", AlertCodeScanning, "bogus", AlertDependabot, AlertCodeScanning))
	require.NoError(t, err)
	assert.True(t, created.IsAlert())
	assert.False(t, created.IsRepo())
	assert.Equal(t, []AlertKind{AlertDependabot, AlertCodeScanning}, created.AlertKinds,
		"the kinds this build knows, each once, in order")
	assert.True(t, created.CoversAlert(AlertDependabot))
	assert.False(t, created.CoversAlert(AlertSecretScanning))

	for _, kind := range item.Kinds() {
		assert.False(t, created.AppliesTo.Covers(kind), "a prompt for alerts launches on no %s", kind)
	}

	in := validInput()
	in.Nickname, in.AlertKinds = created.Nickname, []AlertKind{AlertDependabot}

	updated, err := s.Update(ctx, created.ID, in)
	require.NoError(t, err)
	assert.Equal(t, AppliesToPR, updated.AppliesTo)
	assert.Empty(t, updated.AlertKinds, "only a prompt for alerts covers a kind of alert")
	assert.NotNil(t, updated.AlertKinds)

	_, err = s.Create(ctx, alertInput("No kinds"))
	assert.Equal(t, map[string]string{
		FieldAlertKinds: "Choose the kinds of alert it's for: Dependabot alerts, code scanning alerts, leaked secrets, " +
			"or more than one.",
	}, fieldErrors(t, err))

	reply := replyInput("Thanks", ReplyComment, "Thanks!")
	reply.AppliesTo, reply.AlertKinds = AppliesToAlert, AlertKinds()

	_, err = s.Create(ctx, reply)
	assert.Equal(t, map[string]string{FieldAppliesTo: "Choose what the reply is for: pull requests, issues, or both."},
		fieldErrors(t, err), "a reply is never for security alerts")
}

func TestImportingAnAlertPromptNotesOnlyTheKindsThisVersionDoesntKnow(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		kinds []AlertKind
		want  []AlertKind
		notes []string
	}{
		"known, twice": {kinds: []AlertKind{AlertDependabot, AlertDependabot}, want: []AlertKind{AlertDependabot}},
		"one unknown": {
			kinds: []AlertKind{"container-scanning", AlertCodeScanning}, want: []AlertKind{AlertCodeScanning},
			notes: []string{"The kinds of alert this version doesn’t know were left out."},
		},
		"none": {
			want:  []AlertKind{},
			notes: []string{"It didn’t say which kinds of security alert it’s for, so it fixes none until you choose them."},
		},
	} {
		got, notes := cleanImportKinds(AppliesToAlert, tt.kinds)
		assert.Equal(t, tt.want, got, name)
		assert.Equal(t, tt.notes, notes, name)
	}
}

func TestAnAlertPromptIsNoItemsDefault(t *testing.T) {
	t.Parallel()

	s, _ := seeded(t, nil)
	ctx := t.Context()

	created, err := s.Create(ctx, alertInput("Fix it", AlertDependabot))
	require.NoError(t, err)

	require.ErrorIs(t, s.SetDefault(ctx, item.KindPR, created.ID), ErrWrongKind)
	require.ErrorIs(t, s.SetSlotDefault(ctx, DefaultSlotChecksFailing, created.ID), ErrWrongKind)

	review := byNickname(t, s, reviewNick)
	in := alertInput(review.Nickname, AlertDependabot)

	_, err = s.Update(ctx, review.ID, in)
	assert.Equal(t, "It's a default for pull requests (the default for pull requests), so it has to apply to them.",
		fieldErrors(t, err)[FieldAppliesTo])

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.NotEqual(t, created.ID, defaults.PR)
}

func TestARoutinesPromptCantBecomeAnAlertPrompt(t *testing.T) {
	t.Parallel()

	s := withRoutines(t, routineUses{{Routine: "Fix my PRs", Nickname: "Quick look"}}, nil)
	ctx := t.Context()

	fix := byNickname(t, s, "Quick look")
	in := alertInput(fix.Nickname, AlertDependabot)

	_, err := s.Update(ctx, fix.ID, in)
	assert.Equal(t, "It's used by the routine “Fix my PRs”, and a routine runs its prompts on pull requests and "+
		"issues, so it can't be for security alerts.", fieldErrors(t, err)[FieldAppliesTo])
}

func TestSeedAddsTheAlertStartersOnceTheSecurityTabIsOn(t *testing.T) {
	t.Parallel()

	s, db := empty(t, nil)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "prompts.json")
	s.file = NewLibraryFile(path, "v1.2.3", nil)

	require.NoError(t, Seed(ctx, s.store))

	for _, key := range append(alertStarterKeys(), StarterFixRepositoryAlerts) {
		_, found, err := starterCopy(ctx, s.store, key)
		require.NoError(t, err)
		assert.False(t, found, "%s waits for the Security tab", key)
	}

	seededKeys, err := s.store.seeded(ctx)
	require.NoError(t, err)
	assert.NotContains(t, seededKeys, StarterFixSecurityAlert, "left out unrecorded, so it comes once the tab is on")

	require.NoError(t, SeedSecurity(ctx, s), "the tab is off, so nothing is added")
	assert.NoFileExists(t, path, "a seed that added nothing writes no copy")

	require.NoError(t, prefs.New(db, nil).SetMany(ctx, securityprefs.EncodeEnabled(true)))
	require.NoError(t, SeedSecurity(ctx, s))

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, idOf(t, s, "Fix security alert"), defaults.Alerts.Dependabot)
	assert.Equal(t, idOf(t, s, "Fix code scanning"), defaults.Alerts.CodeScanning)
	assert.Equal(t, idOf(t, s, "Remove leaked secret"), defaults.Alerts.SecretScanning)

	saved, err := NewLibraryFile(path, "", nil).Load()
	require.NoError(t, err)
	assert.Equal(t, BundleVersion, saved.Version, "the copy beside the database holds them, so it's version 5")
	assert.Len(t, saved.Prompts, len(Starters()))

	fix := byNickname(t, s, "Fix security alert")
	require.NoError(t, s.Delete(ctx, fix.ID), "a kind of alert's default never keeps a prompt from being deleted")
	require.NoError(t, SeedSecurity(ctx, s))
	assert.NotContains(t, nicknames(t, s), "Fix security alert", "a starter deleted after it was added stays deleted")

	defaults, err = s.Defaults(ctx)
	require.NoError(t, err)
	assert.Zero(t, defaults.Alerts.Dependabot, "no prompt left covers Dependabot alerts")
}

func TestTheAlertDefaultsAreSetCheckedAndFallBack(t *testing.T) {
	t.Parallel()

	s, _ := seededWithSecurity(t)
	ctx := t.Context()

	every, err := s.Create(ctx, alertInput("Fix any", AlertKinds()...))
	require.NoError(t, err)

	got, err := s.SetAlertDefault(ctx, AlertCodeScanning, every.ID)
	require.NoError(t, err)
	assert.Equal(t, every.ID, got.Alerts.CodeScanning, "the defaults as they are once it is stored")
	assert.Equal(t, idOf(t, s, "Fix security alert"), got.Alerts.Dependabot)
	assert.Equal(t, []AlertKind{AlertCodeScanning}, byNickname(t, s, "Fix any").Usage.Alerts)

	review := byNickname(t, s, reviewNick)
	_, err = s.SetAlertDefault(ctx, AlertDependabot, review.ID)
	require.ErrorIs(t, err, ErrNotAlertPrompt)
	assert.Equal(t, "“Review” isn't a prompt for Dependabot alerts. Pick one that covers them.", uierr.Message(err))

	secret := byNickname(t, s, "Remove leaked secret")
	_, err = s.SetAlertDefault(ctx, AlertDependabot, secret.ID)
	require.ErrorIs(t, err, ErrNotAlertPrompt, "it doesn't cover Dependabot alerts")

	_, err = s.SetAlertDefault(ctx, "bogus", every.ID)
	require.ErrorIs(t, err, ErrNotAlertPrompt)

	_, err = s.SetAlertDefault(ctx, AlertDependabot, 9999)
	require.ErrorIs(t, err, ErrPromptNotFound)

	_, err = s.Update(ctx, every.ID, alertInput("Fix any", AlertDependabot))
	assert.Equal(t, "It's the default for code scanning alerts, so it has to cover them. Choose another default "+
		"for them in Settings → Launching first.", fieldErrors(t, err)[FieldAlertKinds])

	in := validInput()
	in.Nickname = "Fix any"

	_, err = s.Update(ctx, every.ID, in)
	assert.Equal(t, map[string]string{
		FieldAppliesTo: "It's the default for code scanning alerts, so it has to stay a prompt for security alerts. " +
			"Choose another default for them in Settings → Launching first.",
	}, fieldErrors(t, err), "a kind of alert's default can't stop being a prompt for alerts")

	got, err = s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, every.ID, got.Alerts.CodeScanning, "nothing was saved")
	assert.Equal(t, AppliesToAlert, byNickname(t, s, "Fix any").AppliesTo)

	require.NoError(t, s.Delete(ctx, every.ID))

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, idOf(t, s, "Fix code scanning"), defaults.Alerts.CodeScanning,
		"a kind's default deleted falls back to the first prompt that covers it")
}

func TestAStoredAlertDefaultCountsOnlyWhileItsPromptCoversTheKind(t *testing.T) {
	t.Parallel()

	s, _ := seededWithSecurity(t)
	ctx := t.Context()

	fix := byNickname(t, s, "Fix security alert")
	assert.Equal(t, []AlertKind{AlertDependabot}, fix.Usage.Alerts)

	// What no edit can do, as a prompt saved over by hand: the stored default is left on a
	// prompt that is for pull requests now.
	in := validInput().normalized()
	in.Nickname = fix.Nickname
	checked, fields := agent.CheckSettings(agent.Settings{Models: in.Models, Effort: in.Effort, ExtraFlags: in.ExtraFlags})
	require.Empty(t, fields)
	require.NoError(t, s.store.update(ctx, fix.ID, fromInput(in, checked)))

	now := byNickname(t, s, fix.Nickname)
	require.Equal(t, AppliesToPR, now.AppliesTo)
	assert.Empty(t, now.Usage.Alerts, "a prompt that no longer covers a kind is that kind's default no more")

	_, err := s.Update(ctx, now.ID, alertInput(now.Nickname, AlertCodeScanning))
	require.NoError(t, err, "nor does that default hold the prompt to the kind")

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Zero(t, defaults.Alerts.Dependabot, "no prompt covers Dependabot alerts any more")
}

func TestAnAlertPromptWarnsOfAVariableAKindItCoversLacks(t *testing.T) {
	t.Parallel()

	body := "Fix {{.Advisory}} in {{.Package}} at {{.Severity}}: {{.AlertURL}} for {{.Repo}}"
	_, diags := Parse(body, AppliesToAlert, AlertDependabot)
	assert.Empty(t, diags, "every Dependabot alert's variable is set for one")

	got := only(t, "Fix {{.AlertURL}} under {{.Rule}}", AppliesToAlert)
	assert.Equal(t, SeverityWarning, got.Severity)
	assert.Equal(t, ".Rule is empty for Dependabot alerts and leaked secrets: it's only set for code scanning alerts.",
		got.Message, "a prompt that names no kind is checked for every kind")

	tmpl, diags := Parse("Fix {{.AlertURL}} under {{.Rule}}", AppliesToAlert, AlertDependabot)
	require.NotNil(t, tmpl, "a warning never blocks saving")
	require.Len(t, diags, 1)
	assert.Equal(t, ".Rule is empty for Dependabot alerts: it's only set for code scanning alerts.", diags[0].Message)

	got = only(t, "Fix {{.AlertURL}} at {{.Location}}", AppliesToAlert)
	assert.Equal(t, ".Location is empty for Dependabot alerts: it's only set for code scanning alerts and leaked "+
		"secrets.", got.Message)

	got = only(t, "Fix {{.AlertURL}} for {{.Title}}", AppliesToAlert)
	assert.Equal(t, ".Title is always empty here: it's only set for pull requests and issues, and this prompt is for "+
		"security alerts.", got.Message)

	got = only(t, "Review {{.URL}}{{with .Package}} of {{.}}{{end}}", AppliesToPR)
	assert.Equal(t, ".Package is always empty here: it's only set for security alerts, and this prompt is for pull "+
		"requests.", got.Message)

	got = only(t, "Tidy {{.Repo}} for {{.Advisory}}", AppliesToRepo)
	assert.Contains(t, got.Message, "only set for security alerts, and this prompt is for repositories.")
}

func TestAnAlertPromptIsFilledInForEachKindItCovers(t *testing.T) {
	t.Parallel()

	tmpl, diags := Parse("{{with .Package}}Bump {{.}}{{end}}", AppliesToAlert, AlertDependabot, AlertSecretScanning)
	assert.Nil(t, tmpl)
	assert.Equal(t, []Diagnostic{
		{
			Severity: SeverityWarning, Line: 1, Column: 8, Length: 8,
			Message: ".Package is empty for leaked secrets: it's only set for Dependabot alerts.",
		},
		{Severity: SeverityError, Message: "The prompt is empty once filled in for leaked secrets."},
	}, diags, "a leaked secret has no package, so it comes out empty")

	_, diags = Parse("{{with .Package}}Bump {{.}}{{end}}", AppliesToAlert, AlertDependabot)
	assert.Empty(t, diags, "every sample Dependabot alert names its package")

	tmpl = mustParse(t, "Fix {{.Rule}} at {{.Location}} in {{.Repo}}{{if .InWorktree}} ({{.Worktree}}){{end}}.",
		AppliesToAlert, AlertCodeScanning)

	out, err := tmpl.Render(SampleAlert(AlertCodeScanning).WithWorktree("deps-20261128"))
	require.NoError(t, err)
	assert.Equal(t, "Fix go/clear-text-logging at internal/auth/login.go:42 in acme-org/example-repo (deps-20261128).\n",
		out, "a fix of an alert adds no notice")
}

func TestEachSampleAlertHoldsItsOwnKindsValuesAlone(t *testing.T) {
	t.Parallel()

	for _, kind := range AlertKinds() {
		values := SampleAlert(kind).Values()
		assert.Equal(t, "acme-org/example-repo", values["Repo"], kind)
		assert.NotEmpty(t, values["AlertURL"], kind)

		for _, v := range Variables() {
			switch {
			case v.ItemOnly:
				assert.Equal(t, Data{}.Values()[v.Name], values[v.Name], "%s: no item's %s", kind, v.Name)
			case v.AlertOnly && !slices.Contains(v.AlertKinds, kind):
				assert.Equal(t, Data{}.Values()[v.Name], values[v.Name], "%s has no %s", kind, v.Name)
			case v.AlertOnly:
				assert.NotEmpty(t, values[v.Name], "the sample %s has a %s", kind, v.Name)
			}
		}
	}

	assert.Equal(t, SampleAlert(AlertDependabot), SampleAlert("bogus"), "an unknown kind is a Dependabot alert's")
}

func TestAnAlertsValuesAreSanitized(t *testing.T) {
	t.Parallel()

	d := AlertData(repo.Name{Owner: acmeOrg, Repo: "example-repo"}, "main", "origin", Alert{
		Kind: AlertCodeScanning, Message: "line one\nline two\u202e " + strings.Repeat("x", 400),
		Rule: "go/rule\tname", Location: AlertLocation("cmd/main.go", 3, 9),
	})

	values := d.Values()
	assert.Equal(t, "go/rule name", values["Rule"])
	assert.Equal(t, "cmd/main.go:3-9", values["Location"])
	assert.NotContains(t, values["Message"], "\n")
	assert.NotContains(t, values["Message"], "\u202e")
	assert.Len(t, []rune(values["Message"]), maxAlertMessageRunes)

	assert.Equal(t, "cmd/main.go:3", AlertLocation("cmd/main.go", 3, 3))
	assert.Equal(t, "cmd/main.go", AlertLocation("cmd/main.go", 0, 0))
	assert.Empty(t, AlertLocation("", 3, 4))
}

func TestEveryAlertVariableNamesTheKindsThatHaveIt(t *testing.T) {
	t.Parallel()

	alertOnly := 0

	for _, v := range Variables() {
		assert.NotNil(t, v.AlertKinds, "%s's list is never nil", v.Name)

		if !v.AlertOnly {
			assert.Empty(t, v.AlertKinds, v.Name)

			continue
		}

		alertOnly++

		assert.Equal(t, groupAlert, v.Group, v.Name)
		assert.False(t, v.ItemOnly, "%s is an alert's, not an item's", v.Name)
		assert.Equal(t, cleanAlertKinds(v.AlertKinds), v.AlertKinds, "%s names known kinds, in order", v.Name)
	}

	assert.Equal(t, 18, alertOnly, "the plan's sixteen variables for alerts, NoAlert, and a batch's FixUnits")
}

// fakeAlertSource answers an open alert's preview data by its key.
type fakeAlertSource map[string]Data

var errAlertNotOpen = errors.New("not open")

func (f fakeAlertSource) AlertPreviewData(_ context.Context, key string) (Data, AlertKind, error) {
	d, ok := f[key]
	if !ok {
		return Data{}, "", errAlertNotOpen
	}

	kind := AlertDependabot
	if d.Rule != "" {
		kind = AlertCodeScanning
	}

	return d, kind, nil
}

func TestCheckPreviewsAnAlertPromptWithARealAlertOrASample(t *testing.T) {
	t.Parallel()

	dependabot := AlertData(repo.Name{Owner: acmeOrg, Repo: "api"}, "main", "", Alert{
		Kind: AlertDependabot, Advisory: "GHSA-real-real-real", Package: "golang.org/x/text", URL: "https://example.test/1",
	})
	code := AlertData(repo.Name{Owner: acmeOrg, Repo: "api"}, "main", "", Alert{
		Kind: AlertCodeScanning, Rule: "go/sql-injection", URL: "https://example.test/2",
	})

	s, _ := empty(t, nil)
	s.alerts = fakeAlertSource{"dependabot:acme-org/api#1": dependabot, "code-scanning:acme-org/api#2": code}

	input := alertInput("Fix", AlertDependabot)
	input.Body = "Fix {{.Advisory}} in {{.Repo}}{{if .InWorktree}} in {{.Worktree}}{{end}}."

	tests := []struct {
		name, key        string
		itemID           int64
		wantPreview      string
		wantNote         string
		wantSample       bool
		wantPackageValue string
	}{
		{
			name: "a real alert", key: "dependabot:acme-org/api#1",
			wantPreview: "Fix GHSA-real-real-real in acme-org/api in sec-text-20260115.\n", wantPackageValue: "golang.org/x/text",
		},
		{
			name: "no alert named", wantPreview: "Fix GHSA-2c6m-9xrv-q8fj in acme-org/example-repo in sec-net-20260115.\n",
			wantSample: true, wantPackageValue: "golang.org/x/net",
		},
		{
			name: "an alert no longer open", key: "dependabot:acme-org/api#9",
			wantPreview: "Fix GHSA-2c6m-9xrv-q8fj in acme-org/example-repo in sec-net-20260115.\n", wantSample: true,
			wantNote: "That alert is no longer open, so the preview uses a sample.", wantPackageValue: "golang.org/x/net",
		},
		{
			name: "a kind the prompt doesn't cover", key: "code-scanning:acme-org/api#2",
			wantPreview: "Fix GHSA-2c6m-9xrv-q8fj in acme-org/example-repo in sec-net-20260115.\n", wantSample: true,
			wantNote:         "This prompt isn't for code scanning alerts, so the preview uses a sample.",
			wantPackageValue: "golang.org/x/net",
		},
		{
			name: "an item", itemID: 7,
			wantPreview: "Fix GHSA-2c6m-9xrv-q8fj in acme-org/example-repo in sec-net-20260115.\n", wantSample: true,
			wantNote: "This prompt is for security alerts, so the preview uses a sample.", wantPackageValue: "golang.org/x/net",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := s.Check(t.Context(), CheckRequest{Input: input, AlertKey: tt.key, ItemID: tt.itemID, InWorktree: true})
			require.NoError(t, err)
			assert.Empty(t, got.Fields)
			assert.Empty(t, got.Diagnostics)
			assert.Equal(t, tt.wantPreview, got.Preview)
			assert.Equal(t, tt.wantNote, got.PreviewNote)
			assert.Equal(t, tt.wantSample, got.Sample)
			assert.Equal(t, tt.wantPackageValue, got.Values["Package"])
			assert.Empty(t, got.Notice)
		})
	}

	secret := alertInput("Secret", AlertSecretScanning)
	secret.Body = "Remove the {{.SecretType}} from {{.Repo}}."

	got, err := s.Check(t.Context(), CheckRequest{Input: secret})
	require.NoError(t, err)
	assert.Equal(t, "Remove the GitHub Personal Access Token from acme-org/example-repo.\n", got.Preview,
		"a sample of the first kind it covers")
}
