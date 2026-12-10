package pane

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// paneStyle is a config as Pane might write it: compact, keys unsorted, non-ASCII text, and
// numbers in forms a float would change.
const paneStyle = `{"zeta":"héllo ✓ <b>&","analytics":{"installId":"id-1","enabled":true,"n":1.0},"num":1e3,` +
	`"big":12345678901234567890,"alpha":{"b":[0.10,2],"a":null},"gitAttributionEnabled":true}`

func TestTurnOffKeepsValuesAndNumbersOfAnUnsortedCompactNonASCIIFile(t *testing.T) {
	t.Parallel()

	home := configHome(t, paneStyle)

	require.NoError(t, TurnOff(home, SwitchAnalytics, SwitchAttribution))

	raw, err := os.ReadFile(configPath(home))
	require.NoError(t, err)

	got := string(raw)
	for _, kept := range []string{
		`"zeta": "héllo ✓ <b>&"`, `"installId": "id-1"`, `"n": 1.0`, `"num": 1e3`, `"big": 12345678901234567890`,
		`0.10`, `"a": null`, `"enabled": false`, `"gitAttributionEnabled": false`, `"enableCommitFooter": false`,
	} {
		assert.Contains(t, got, kept)
	}

	assert.Less(t, strings.Index(got, `"alpha"`), strings.Index(got, `"zeta"`), "keys come out sorted")
	assert.Contains(t, got, "\n  \"alpha\"", "indented by two spaces")
}

func TestReadSettingsAndTurnOffAgreeOnANullAnalyticsSetting(t *testing.T) {
	t.Parallel()

	home := configHome(t, `{"analytics":null,"keep":1}`)

	s, err := ReadSettings(home)
	require.NoError(t, err)
	assert.True(t, s.Analytics, "null reads as Pane's default, on")

	require.NoError(t, TurnOff(home, SwitchAnalytics))

	s, err = ReadSettings(home)
	require.NoError(t, err)
	assert.False(t, s.Analytics, "so turning it off leaves it off")

	// Neither an object nor null: read as the default, and refused rather than overwritten.
	home = configHome(t, `{"analytics":[true]}`)

	s, err = ReadSettings(home)
	require.NoError(t, err)
	assert.True(t, s.Analytics)
	require.ErrorIs(t, TurnOff(home, SwitchAnalytics), ErrUnreadable)
}

func TestTurnOffDoesNotRewriteWhatIsAlreadyOffOrWhenAskedForNothing(t *testing.T) {
	t.Parallel()

	// Not in the form TurnOff writes, so a rewrite would change the bytes.
	const body = `{"gitAttributionEnabled":false,   "enableCommitFooter":false,"analytics":{"enabled":false}}`

	for name, which := range map[string][]Switch{
		"nothing asked": nil,
		"analytics":     {SwitchAnalytics},
		"attribution":   {SwitchAttribution},
		"both":          {SwitchAnalytics, SwitchAttribution},
	} {
		home := configHome(t, body)
		old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		require.NoError(t, os.Chtimes(configPath(home), old, old))

		require.NoError(t, TurnOff(home, which...), name)

		raw, err := os.ReadFile(configPath(home))
		require.NoError(t, err)
		assert.Equal(t, body, string(raw), name)

		info, err := os.Stat(configPath(home))
		require.NoError(t, err)
		assert.True(t, info.ModTime().Equal(old), "%s: the file was not touched", name)

		entries, err := os.ReadDir(filepath.Dir(configPath(home)))
		require.NoError(t, err)
		assert.Len(t, entries, 1, name)
	}
}

func TestTurnOffRewritesWhenOneKeyOfASwitchIsStillOn(t *testing.T) {
	t.Parallel()

	home := configHome(t, `{"gitAttributionEnabled":false}`)

	require.NoError(t, TurnOff(home, SwitchAttribution))

	s, err := ReadSettings(home)
	require.NoError(t, err)
	assert.False(t, s.Footer, "a key that was absent counts as on")
}

func TestTurnOffRefusesAFileWithMoreThanOneValue(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"two objects": `{} {}`, "garbage after": `{"a":1} x`, "an array after": `{} []`,
	} {
		home := configHome(t, body)

		require.ErrorIs(t, TurnOff(home, SwitchAnalytics), ErrUnreadable, name)

		raw, err := os.ReadFile(configPath(home))
		require.NoError(t, err)
		assert.Equal(t, body, string(raw), "%s: untouched", name)

		_, err = ReadSettings(home)
		require.ErrorIs(t, err, ErrUnreadable, "%s: read the same way", name)
	}

	home := configHome(t, "{}\n\n  ")
	require.NoError(t, TurnOff(home, SwitchAnalytics), "trailing whitespace is no value")
}

func TestTurnOffKeepsTheFilesModeButNeverWiderThan0600(t *testing.T) {
	t.Parallel()

	for mode, want := range map[os.FileMode]os.FileMode{
		0o600: 0o600, 0o400: 0o400, 0o644: 0o600, 0o640: 0o600, 0o666: 0o600,
	} {
		home := configHome(t, `{"gitAttributionEnabled":true}`)
		require.NoError(t, os.Chmod(configPath(home), mode))

		require.NoError(t, TurnOff(home, SwitchAttribution), "%o", mode)

		info, err := os.Stat(configPath(home))
		require.NoError(t, err)
		assert.Equal(t, want, info.Mode().Perm(), "from %o", mode)
	}
}

var errNoRename = errors.New("rename refused")

func TestAFailureAfterTheTempFileExistsRemovesItAndKeepsTheOldFile(t *testing.T) {
	t.Parallel()

	home := configHome(t, before)
	path := configPath(home)

	var seen string

	err := replace(path, []byte("new contents"), 0o600, func(oldpath, _ string) error {
		seen = oldpath

		_, statErr := os.Stat(oldpath)
		require.NoError(t, statErr, "the temporary file exists when the rename fails")

		return errNoRename
	})
	require.ErrorIs(t, err, errNoRename)
	assert.NotEmpty(t, seen)

	raw, readErr := os.ReadFile(path) //nolint:gosec // a test file
	require.NoError(t, readErr)
	assert.Equal(t, lines(before), lines(string(raw)), "the old file is whole")

	entries, readErr := os.ReadDir(filepath.Dir(path))
	require.NoError(t, readErr)
	assert.Len(t, entries, 1, "the temporary file is gone")
}

func TestAnUnreadableConfigIsNamedNotMistakenForAnUnreadableAnswer(t *testing.T) {
	t.Parallel()

	for name, prepare := range map[string]func(t *testing.T, path string){
		"a link": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.Symlink(os.DevNull, path))
		},
		"not an object": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.WriteFile(path, []byte(`[1]`), 0o600))
		},
		"over a mebibyte": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.WriteFile(path, make([]byte, configLimit+2), 0o600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(home, ".pane"), 0o750))
			prepare(t, configPath(home))

			_, err := ReadSettings(home)
			require.ErrorIs(t, err, ErrConfigUnreadable)
			require.ErrorIs(t, err, ErrUnreadable)
		})
	}
}
