package pane

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// configHome makes a fake home whose Pane config holds body, and returns the home.
func configHome(t *testing.T, body string) string {
	t.Helper()

	home := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".pane"), 0o750))
	require.NoError(t, os.WriteFile(configPath(home), []byte(body), 0o600))

	return home
}

func TestReadSettingsDefaultsWhenKeysAreAbsent(t *testing.T) {
	t.Parallel()

	got, err := ReadSettings(configHome(t, `{}`))
	require.NoError(t, err)
	assert.Equal(t, Settings{
		Analytics: true, Attribution: true, Footer: true, Notify: true, AutoPause: true, AutoPauseHours: 48,
	}, got)
}

func TestReadSettingsReadsEveryKey(t *testing.T) {
	t.Parallel()

	got, err := ReadSettings(configHome(t, `{
  "analytics": {"enabled": false},
  "gitAttributionEnabled": false,
  "enableCommitFooter": false,
  "notify": {"enabled": false},
  "agentContext": {"managedAgentsMd": true},
  "autoPauseEnabled": false,
  "autoPauseAfterHours": 12,
  "resumePausedOnOpen": true,
  "usePtyHost": true
}`))
	require.NoError(t, err)
	assert.Equal(t, Settings{
		RepoAgentsMd: true, AutoPauseHours: 12, ResumePausedOnOpen: true, UsePtyHost: true,
	}, got)
}

func TestReadSettingsReadsEachKeyOnItsOwn(t *testing.T) {
	t.Parallel()

	base := Settings{Analytics: true, Attribution: true, Footer: true, Notify: true, AutoPause: true, AutoPauseHours: 48}

	for _, tc := range []struct {
		body string
		set  func(*Settings)
	}{
		{`{"analytics":{"enabled":false}}`, func(s *Settings) { s.Analytics = false }},
		{`{"gitAttributionEnabled":false}`, func(s *Settings) { s.Attribution = false }},
		{`{"enableCommitFooter":false}`, func(s *Settings) { s.Footer = false }},
		{`{"notify":{"enabled":false}}`, func(s *Settings) { s.Notify = false }},
		{`{"agentContext":{"managedAgentsMd":true}}`, func(s *Settings) { s.RepoAgentsMd = true }},
		{`{"autoPauseEnabled":false}`, func(s *Settings) { s.AutoPause = false }},
		{`{"autoPauseAfterHours":72}`, func(s *Settings) { s.AutoPauseHours = 72 }},
		{`{"resumePausedOnOpen":true}`, func(s *Settings) { s.ResumePausedOnOpen = true }},
		{`{"usePtyHost":true}`, func(s *Settings) { s.UsePtyHost = true }},
	} {
		want := base
		tc.set(&want)

		got, err := ReadSettings(configHome(t, tc.body))
		require.NoError(t, err, tc.body)
		assert.Equal(t, want, got, tc.body)
	}
}

func TestReadSettingsKeysOfTheWrongTypeTakeTheDefault(t *testing.T) {
	t.Parallel()

	got, err := ReadSettings(configHome(t, `{
  "analytics": "off",
  "gitAttributionEnabled": "false",
  "enableCommitFooter": 0,
  "notify": {"enabled": "no"},
  "agentContext": [true],
  "autoPauseEnabled": null,
  "autoPauseAfterHours": "soon",
  "resumePausedOnOpen": {},
  "usePtyHost": "yes"
}`))
	require.NoError(t, err)
	assert.Equal(t, Settings{Analytics: true, Attribution: true, Footer: true, Notify: true, AutoPause: true, AutoPauseHours: 48}, got)

	for _, hours := range []string{"0", "-5", "1.5", "99999999999", "null", "true"} {
		got, err = ReadSettings(configHome(t, `{"autoPauseAfterHours":`+hours+`}`))
		require.NoError(t, err)
		assert.Equal(t, 48, got.AutoPauseHours, hours)
	}
}

func TestReadSettingsReturnsNoneOfTheFilesOtherContents(t *testing.T) {
	t.Parallel()

	got, err := ReadSettings(configHome(t, `{
  "analytics": {"enabled": true, "installId": "INSTALL-SECRET", "gitName": "A Person", "gitEmail": "person@example.com"},
  "userToken": "TOKEN-SECRET"
}`))
	require.NoError(t, err)

	shown := fmt.Sprintf("%+v %#v", got, got)
	for _, secret := range []string{"INSTALL-SECRET", "A Person", "person@example.com", "TOKEN-SECRET"} {
		assert.NotContains(t, shown, secret)
	}
}

func TestReadSettingsRefusesWhatItCannotReadSafely(t *testing.T) {
	t.Parallel()

	_, err := ReadSettings(t.TempDir())
	require.ErrorIs(t, err, ErrNeverStarted, "a missing file")

	for name, body := range map[string]string{
		"not JSON": "analytics: off", "an array": `[]`, "null": `null`, "empty": "",
		"over the cap": `{"pad":"` + strings.Repeat("x", configLimit) + `"}`,
	} {
		_, err = ReadSettings(configHome(t, body))
		require.ErrorIs(t, err, ErrUnreadable, name)
	}

	home := configHome(t, `{}`)
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	require.NoError(t, os.WriteFile(target, []byte(`{"analytics":{"enabled":false}}`), 0o600))
	require.NoError(t, os.Remove(configPath(home)))
	require.NoError(t, os.Symlink(target, configPath(home)))

	_, err = ReadSettings(home)
	require.ErrorIs(t, err, ErrUnreadable, "a symlink")

	home = t.TempDir()
	require.NoError(t, os.MkdirAll(configPath(home), 0o750))

	_, err = ReadSettings(home)
	require.ErrorIs(t, err, ErrUnreadable, "a folder")
}

func TestReadSettingsReadsAFileAtTheCap(t *testing.T) {
	t.Parallel()

	body := `{"pad":"` + strings.Repeat("x", configLimit-len(`{"pad":""}`)) + `"}`
	require.Len(t, body, configLimit)

	_, err := ReadSettings(configHome(t, body))
	require.NoError(t, err)
}

// before is a config in the form TurnOff writes, with other keys, big and odd numbers, and
// nested objects.
const before = `{
  "agentContext": {
    "managedAgentsMd": false
  },
  "analytics": {
    "enabled": true,
    "installId": "x-1",
    "nested": {
      "list": [
        1,
        1.50,
        1e3,
        12345678901234567890
      ]
    }
  },
  "autoPauseAfterHours": 48,
  "enableCommitFooter": true,
  "gitAttributionEnabled": true,
  "note": "<b> & more",
  "ratio": 0.1,
  "usePtyHost": false
}
`

// lines splits text, so a difference reads line by line.
func lines(text string) []string { return strings.Split(text, "\n") }

func TestTurnOffChangesOnlyTheNamedKeys(t *testing.T) {
	t.Parallel()

	home := configHome(t, before)

	require.NoError(t, TurnOff(home, SwitchAnalytics))

	got, err := os.ReadFile(configPath(home))
	require.NoError(t, err)
	assert.Equal(t, lines(strings.Replace(before, `"enabled": true`, `"enabled": false`, 1)), lines(string(got)),
		"every other key and number, nested ones included, is kept as written")

	require.NoError(t, TurnOff(home, SwitchAttribution))

	got, err = os.ReadFile(configPath(home))
	require.NoError(t, err)

	want := strings.NewReplacer(`"enabled": true`, `"enabled": false`,
		`"enableCommitFooter": true`, `"enableCommitFooter": false`,
		`"gitAttributionEnabled": true`, `"gitAttributionEnabled": false`).Replace(before)
	assert.Equal(t, lines(want), lines(string(got)))

	s, err := ReadSettings(home)
	require.NoError(t, err)
	assert.False(t, s.Analytics)
	assert.False(t, s.Attribution)
	assert.False(t, s.Footer)
}

func TestTurnOffBothAtOnceAndNeverTurnsAnythingOn(t *testing.T) {
	t.Parallel()

	home := configHome(t, `{"analytics":{"enabled":false},"usePtyHost":false}`)

	require.NoError(t, TurnOff(home, SwitchAnalytics, SwitchAttribution))

	s, err := ReadSettings(home)
	require.NoError(t, err)
	assert.False(t, s.Analytics)
	assert.False(t, s.Attribution)
	assert.False(t, s.Footer)
	assert.True(t, s.Notify, "a key it was not asked about stays as it was")
	assert.False(t, s.UsePtyHost)

	require.NoError(t, TurnOff(home), "no switch is no change")
}

func TestTurnOffCreatesWhatIsAbsent(t *testing.T) {
	t.Parallel()

	home := configHome(t, `{}`)

	require.NoError(t, TurnOff(home, SwitchAnalytics))

	s, err := ReadSettings(home)
	require.NoError(t, err)
	assert.False(t, s.Analytics)
}

func TestTurnOffKeepsTheFileAtMode0600(t *testing.T) {
	t.Parallel()

	home := configHome(t, before)
	require.NoError(t, os.Chmod(configPath(home), 0o644)) //nolint:gosec // the mode a file once had

	require.NoError(t, TurnOff(home, SwitchAnalytics))

	info, err := os.Stat(configPath(home))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	entries, err := os.ReadDir(filepath.Dir(configPath(home)))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file is left behind")
}

func TestTurnOffRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()

	_, err := ReadSettings(t.TempDir())
	require.ErrorIs(t, err, ErrNeverStarted)
	require.ErrorIs(t, TurnOff(t.TempDir(), SwitchAnalytics), ErrNeverStarted)

	for name, body := range map[string]string{
		"not JSON": "x", "an array": `[]`, "null": `null`, "analytics not an object": `{"analytics":true}`,
	} {
		home := configHome(t, body)

		require.ErrorIs(t, TurnOff(home, SwitchAnalytics), ErrUnreadable, name)

		got, readErr := os.ReadFile(configPath(home))
		require.NoError(t, readErr)
		assert.Equal(t, body, string(got), "%s: the file is untouched", name)
	}

	home := configHome(t, `{}`)
	require.Error(t, TurnOff(home, Switch("other")))

	got, err := os.ReadFile(configPath(home))
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(got))
}

func TestTurnOffThroughASymlinkIsRefused(t *testing.T) {
	t.Parallel()

	home := configHome(t, `{}`)
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	require.NoError(t, os.WriteFile(target, []byte(`{}`), 0o600))
	require.NoError(t, os.Remove(configPath(home)))
	require.NoError(t, os.Symlink(target, configPath(home)))

	require.ErrorIs(t, TurnOff(home, SwitchAnalytics), ErrUnreadable)

	got, err := os.ReadFile(target) //nolint:gosec // a test file
	require.NoError(t, err)
	assert.Equal(t, `{}`, string(got))
}

func TestAFailedWriteLeavesTheOldFileWhole(t *testing.T) {
	t.Parallel()

	home := configHome(t, before)
	dir := filepath.Dir(configPath(home))

	require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // a folder nothing can be created in
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // so the folder can be removed

	if f, err := os.CreateTemp(dir, "probe"); err == nil {
		_ = f.Close() // running as a user a read-only folder doesn't stop

		t.Skip("the folder can be written regardless")
	}

	require.Error(t, TurnOff(home, SwitchAnalytics, SwitchAttribution))

	got, err := os.ReadFile(configPath(home))
	require.NoError(t, err)
	assert.Equal(t, lines(before), lines(string(got)))
}
