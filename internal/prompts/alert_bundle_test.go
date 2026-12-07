package prompts

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/backup"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// exportTo exports s's prompts with ids, or all of them, to a file and reads it back.
func exportTo(t *testing.T, s *Service, ids ...int64) (Bundle, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "prompts.json")
	_, err := s.Export(t.Context(), path, ids)
	require.NoError(t, err)

	data, err := os.ReadFile(path) //nolint:gosec // a file the test wrote
	require.NoError(t, err)

	b, err := readBundleFile(path)
	require.NoError(t, err)

	return b, string(data)
}

func TestAFileHoldingAnAlertPromptIsVersion5(t *testing.T) {
	t.Parallel()

	s, _ := seededWithSecurity(t)
	ctx := t.Context()

	whole, text := exportTo(t, s)
	assert.Equal(t, BundleVersion, whole.Version)
	assert.Equal(t, 5, BundleVersion)
	assert.Len(t, whole.Defaults.Alerts, len(AlertKinds()))

	for kind, nickname := range map[AlertKind]string{
		AlertDependabot: "Fix security alert", AlertCodeScanning: "Fix code scanning",
	} {
		assert.Equal(t, nickname, whole.Defaults.Alerts[kind])
	}

	assert.Equal(t, "Remove leaked secret", whole.Defaults.Alerts[AlertSecretScanning])
	assert.Contains(t, whole.Defaults.UUIDs, DefaultSlotAlertSecretScanning)
	assert.Contains(t, text, `"alertKinds": [`+"\n"+`        "dependabot"`+"\n"+`      ],`)

	for _, p := range whole.Prompts {
		if p.AppliesTo == AppliesToAlert {
			assert.NotEmpty(t, p.AlertKinds, p.Nickname)
		} else {
			assert.Nil(t, p.AlertKinds, "%s writes no kinds of alert", p.Nickname)
		}
	}

	review := byNickname(t, s, reviewNick)
	items, text := exportTo(t, s, review.ID)
	assert.Equal(t, BundleVersionNoAlerts, items.Version, "a file of item prompts alone stays one an older build reads")
	assert.NotContains(t, text, "alert")

	fix := byNickname(t, s, "Fix security alert")
	one, _ := exportTo(t, s, fix.ID)
	assert.Equal(t, BundleVersion, one.Version)
	assert.Equal(t, map[AlertKind]string{AlertDependabot: "Fix security alert"}, one.Defaults.Alerts,
		"a default goes with its prompt alone")

	b, err := NewBackupPart(s).Bundle(ctx)
	require.NoError(t, err)
	assert.Equal(t, BundleVersion, b.Version, "a backup's prompts follow the same rule")

	off, _ := seeded(t, nil)
	b, err = NewBackupPart(off).Bundle(ctx)
	require.NoError(t, err)
	assert.Equal(t, BundleVersionNoAlerts, b.Version)
}

func TestAFileGoesBackToVersion4OnceEveryAlertPromptIsDeleted(t *testing.T) {
	t.Parallel()

	s, _ := seededWithSecurity(t)
	ctx := t.Context()

	before, _ := exportTo(t, s)
	require.Equal(t, BundleVersion, before.Version)

	for _, key := range append(alertStarterKeys(), StarterFixRepositoryAlerts) {
		id, found, err := starterCopy(ctx, s.store, key)
		require.NoError(t, err)
		require.True(t, found, key)
		require.NoError(t, s.Delete(ctx, id), "a kind of alert's default never keeps a prompt from being deleted")
	}

	after, text := exportTo(t, s)
	assert.Equal(t, BundleVersionNoAlerts, after.Version, "no prompt for alerts, and no default naming one, is left")
	assert.Empty(t, after.Defaults.Alerts)
	assert.NotContains(t, text, `"alertKinds"`)
	assert.NotContains(t, text, `"alerts"`)
	assert.Contains(t, after.StartersAdded, StarterFixSecurityAlert, "the starters stay recorded, so none comes back")

	saved, err := s.store.Library(ctx)
	require.NoError(t, err)
	assert.Equal(t, AlertDefaults{}, saved.Defaults.Alerts)
}

func TestVersionForCountsAPromptOrADefault(t *testing.T) {
	t.Parallel()

	assert.Equal(t, BundleVersionNoAlerts, versionFor(Bundle{}))
	assert.Equal(t, BundleVersion, versionFor(Bundle{Prompts: []BundlePrompt{{AppliesTo: AppliesToAlert}}}))
	assert.Equal(t, BundleVersion, versionFor(Bundle{Defaults: BundleDefaults{
		Alerts: map[AlertKind]string{AlertDependabot: "Fix"},
	}}))
	assert.Equal(t, BundleVersionNoAlerts, versionFor(Bundle{Prompts: []BundlePrompt{{AppliesTo: AppliesToRepo}}}))
}

func TestAVersion5FileImportsWithItsAlertDefaults(t *testing.T) {
	t.Parallel()

	src, _ := seededWithSecurity(t)
	every, err := src.Create(t.Context(), alertInput("Fix any", AlertKinds()...))
	require.NoError(t, err)
	_, err = src.SetAlertDefault(t.Context(), AlertCodeScanning, every.ID)
	require.NoError(t, err)

	path := writeExport(t, src)

	dst, _ := seeded(t, nil)
	ctx := t.Context()

	preview, err := dst.PreviewImport(ctx, ImportSource{Kind: SourceFile, Path: path})
	require.NoError(t, err)

	offered := make([]DefaultSlot, 0, len(preview.Defaults))
	for _, o := range preview.Defaults {
		offered = append(offered, o.Slot)
	}

	assert.Subset(t, offered, []DefaultSlot{
		DefaultSlotAlertDependabot, DefaultSlotAlertCodeScanning, DefaultSlotAlertSecretScanning,
	}, "each kind of alert's default is offered, as the library has none")

	var entries []int

	for i, e := range preview.Entries {
		if e.Prompt.AppliesTo == AppliesToAlert {
			entries = append(entries, i)
		}
	}

	require.Len(t, entries, 5, "the four starters for alerts, a batch's among them, and Fix any")

	_, err = dst.Import(ctx, preview.prompts(entries...), chosen(preview, preview.Defaults...))
	require.NoError(t, err)

	fixAny := byNickname(t, dst, "Fix any")
	assert.Equal(t, AlertKinds(), fixAny.AlertKinds)

	defaults, err := dst.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, fixAny.ID, defaults.Alerts.CodeScanning)
	assert.Equal(t, idOf(t, dst, "Fix security alert"), defaults.Alerts.Dependabot)

	seededKeys, err := dst.store.seeded(ctx)
	require.NoError(t, err)
	assert.Contains(t, seededKeys, StarterFixSecurityAlert, "a starter imported is recorded as added")
}

// writeExport exports the whole of s's library to a file, and returns where.
func writeExport(t *testing.T, s *Service) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "prompts.json")
	_, err := s.Export(t.Context(), path, nil)
	require.NoError(t, err)

	return path
}

func TestAVersion4FileWithAnAlertPromptIsReadSafely(t *testing.T) {
	t.Parallel()

	// No build writes this: a version 4 file has no prompt for security alerts, and no
	// alertKinds. One edited by hand is read as one for alerts that fixes no kind.
	data := `{"format":"` + BundleFormat + `","version":4,"defaults":{"pr":"Odd","alerts":{"dependabot":"Odd"}},` +
		`"prompts":[{"name":"Odd one","nickname":"Odd","appliesTo":"alert","body":"Fix {{.AlertURL}}"},` +
		`{"name":"Odd reply","nickname":"Thanks","appliesTo":"alert","purpose":"reply","action":"comment",` +
		`"alertKinds":["dependabot"],"body":"Thanks!"}]}`
	path := filepath.Join(t.TempDir(), "odd.json")
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	s, _ := seeded(t, nil)
	ctx := t.Context()

	preview, err := s.PreviewImport(ctx, ImportSource{Kind: SourceFile, Path: path})
	require.NoError(t, err)
	require.Len(t, preview.Entries, 2)
	assert.Equal(t, AppliesToAlert, preview.Entries[0].Prompt.AppliesTo, "never read as one for any item")
	assert.Contains(t, preview.Entries[0].Notes,
		"It didn’t say which kinds of security alert it’s for, so it fixes none until you choose them.")
	assert.Equal(t, AppliesToPR, preview.Entries[1].Prompt.AppliesTo, "a reply is never for alerts")
	assert.Empty(t, preview.Entries[1].Notes, "a reply's kinds of alert are dropped with no note")
	assert.Empty(t, preview.Entries[1].Prompt.AlertKinds)

	for _, o := range preview.Defaults {
		assert.NotEqual(t, DefaultSlotPR, o.Slot, "a prompt for alerts is no pull request's default")
		assert.NotEqual(t, DefaultSlotAlertDependabot, o.Slot, "nor the default of a kind it doesn't cover")
	}

	_, err = s.Import(ctx, preview.prompts(0, 1), chosen(preview, preview.Defaults...))
	require.NoError(t, err)

	odd := byNickname(t, s, "Odd")
	assert.True(t, odd.IsAlert())
	assert.Empty(t, odd.AlertKinds)
	assert.NotNil(t, odd.AlertKinds)

	for _, kind := range AlertKinds() {
		assert.False(t, odd.CoversAlert(kind), "it fixes no %s until the editor gives it some", kind)
	}

	for _, kind := range item.Kinds() {
		assert.False(t, odd.AppliesTo.Covers(kind), "no %s launches it", kind)
	}

	defaults, err := s.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, idOf(t, s, reviewNick), defaults.PR)
	assert.Zero(t, defaults.Alerts.Dependabot)
}

func TestANewerFileIsRefused(t *testing.T) {
	t.Parallel()

	_, err := DecodeBundle([]byte(`{"format":"` + BundleFormat + `","version":` + strconv.Itoa(BundleVersion+1) +
		`,"prompts":[]}`))
	require.ErrorIs(t, err, ErrNewerBundle)

	for version := 1; version <= BundleVersion; version++ {
		_, err = DecodeBundle([]byte(`{"format":"` + BundleFormat + `","version":` + strconv.Itoa(version) +
			`,"prompts":[]}`))
		require.NoError(t, err, "version %d", version)
	}
}

func TestRestoreBringsTheAlertPromptsAndTheirDefaultsBack(t *testing.T) {
	t.Parallel()

	src, _ := seededWithSecurity(t)
	ctx := t.Context()

	every, err := src.Create(ctx, alertInput("Fix any", AlertKinds()...))
	require.NoError(t, err)
	_, err = src.SetAlertDefault(ctx, AlertSecretScanning, every.ID)
	require.NoError(t, err)

	path := writeExport(t, src)

	dst, _ := empty(t, nil)
	restored, err := Restore(ctx, dst.store, "", NewLibraryFile(path, "", nil))
	require.NoError(t, err)
	assert.Equal(t, len(Starters())+1, restored.Count)

	defaults, err := dst.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, idOf(t, dst, "Fix any"), defaults.Alerts.SecretScanning)
	assert.Equal(t, idOf(t, dst, "Fix code scanning"), defaults.Alerts.CodeScanning)

	require.NoError(t, Seed(ctx, dst.store), "the tab is off here, and every starter is recorded already")
	assert.Len(t, nicknames(t, dst), len(Starters())+1)
}

func TestADatabaseSnapshotReadsTheKindsOfAlertAPromptCovers(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "old.db")
	db := testutil.DBAt(t, path)
	s := newService(db, nil)

	created, err := s.Create(t.Context(), alertInput("Fix it", AlertSecretScanning, AlertDependabot))
	require.NoError(t, err)
	_, err = s.SetAlertDefault(t.Context(), AlertSecretScanning, created.ID)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	b, err := readSnapshotBundle(t.Context(), path)
	require.NoError(t, err)
	require.Len(t, b.Prompts, 1)
	assert.Equal(t, []AlertKind{AlertDependabot, AlertSecretScanning}, b.Prompts[0].AlertKinds)
	assert.Equal(t, map[AlertKind]string{AlertSecretScanning: "Fix it"}, b.Defaults.Alerts)
}

func TestReplacingFromABackupTakesItsAlertDefaults(t *testing.T) {
	t.Parallel()

	src, _ := seededWithSecurity(t)
	ctx := t.Context()

	every, err := src.Create(ctx, alertInput("Fix any", AlertKinds()...))
	require.NoError(t, err)
	_, err = src.SetAlertDefault(ctx, AlertDependabot, every.ID)
	require.NoError(t, err)

	b, err := NewBackupPart(src).Bundle(ctx)
	require.NoError(t, err)

	dst, db := seeded(t, nil)
	applyBundle(t, dst, db, b, backup.ModeReplace, false)

	defaults, err := dst.Defaults(ctx)
	require.NoError(t, err)
	assert.Equal(t, idOf(t, dst, "Fix any"), defaults.Alerts.Dependabot)
	assert.Equal(t, idOf(t, dst, "Remove leaked secret"), defaults.Alerts.SecretScanning)
}
