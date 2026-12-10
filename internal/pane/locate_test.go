package pane

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// plist is an Info.plist with a version, and with a decoy one nested deeper.
func plist(version string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>Pane</string>
	<key>Nested</key>
	<dict>
		<key>CFBundleShortVersionString</key>
		<string>9.9.9</string>
	</dict>
	<key>CFBundleShortVersionString</key>
	<string>` + version + `</string>
	<key>CFBundleVersion</key>
	<string>1</string>
</dict>
</plist>
`
}

// install puts a Pane.app with the given Info.plist body in dir.
func install(t *testing.T, dir, body string) {
	t.Helper()

	contents := filepath.Join(dir, "Pane.app", "Contents")
	require.NoError(t, os.MkdirAll(contents, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(body), 0o600))
}

func TestLocateFindsPaneInTheFirstFolderThatHasIt(t *testing.T) {
	t.Parallel()

	system, user := t.TempDir(), t.TempDir()
	install(t, system, plist("2.4.269"))
	install(t, user, plist("2.5.0"))

	app, err := Locate(system, user)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(system, "Pane.app"), app.Path)
	assert.NotZero(t, app.Version)

	app, err = Locate(t.TempDir(), user)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(user, "Pane.app"), app.Path, "the second folder, when the first has none")
}

func TestLocateInNeitherFolder(t *testing.T) {
	t.Parallel()

	_, err := Locate(t.TempDir(), t.TempDir())
	require.ErrorIs(t, err, ErrNotInstalled)

	_, err = Locate()
	require.ErrorIs(t, err, ErrNotInstalled)
}

func TestLocateIgnoresAFileNamedPaneApp(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Pane.app"), []byte("x"), 0o600))

	_, err := Locate(dir)
	require.ErrorIs(t, err, ErrNotInstalled)
}

func TestLocateReadsTheVersionAndHoldsTheMinimum(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		version string
		tooOld  bool
	}{
		{"2.4.220", true},
		{"2.4.221", false},
		{"2.5.0", false},
		{"2.4.221-rc.1", true},
		{"1.99.99", true},
	} {
		t.Run(tc.version, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			install(t, dir, plist(tc.version))

			app, err := Locate(dir)

			assert.Equal(t, filepath.Join(dir, "Pane.app"), app.Path, "the app is returned either way")
			assert.Equal(t, tc.version, app.Raw, "with its version as Info.plist writes it")

			if !tc.tooOld {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, ErrTooOld)

			old, ok := errors.AsType[TooOldError](err)
			require.True(t, ok)
			assert.Equal(t, tc.version, old.Have)
			assert.Contains(t, err.Error(), MinVersion)
		})
	}
}

func TestLocateRefusesAPlistItCannotRead(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"no key":             `<plist version="1.0"><dict><key>CFBundleName</key><string>Pane</string></dict></plist>`,
		"binary":             "bplist00\x00\x01",
		"value not a string": `<plist><dict><key>CFBundleShortVersionString</key><integer>1</integer></dict></plist>`,
		"not a version":      plist("banana"),
		"empty":              "",
		"not xml":            "<plist><dict><key>",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			install(t, dir, body)

			_, err := Locate(dir)
			require.ErrorIs(t, err, ErrUnreadable)
		})
	}
}

func TestLocateWithoutAPlist(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "Pane.app", "Contents"), 0o750))

	_, err := Locate(dir)
	require.ErrorIs(t, err, ErrUnreadable)
}

func TestLocateReadsOnlyTheHeadOfAHugePlist(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	install(t, dir, "<plist><dict><!--"+string(make([]byte, plistLimit))+"-->"+plist("2.5.0"))

	_, err := Locate(dir)
	require.ErrorIs(t, err, ErrUnreadable, "the version lies past the cap")
}

func TestShim(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	_, err := Shim(home)
	require.ErrorIs(t, err, ErrNeverStarted)

	bin := filepath.Join(home, ".pane", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o750))
	shim := filepath.Join(bin, "runpane")

	require.NoError(t, os.WriteFile(shim, []byte("x"), 0o600))

	_, err = Shim(home)
	require.ErrorIs(t, err, ErrNotInstalled, "a file that can't run")

	require.NoError(t, os.Chmod(shim, 0o700)) //nolint:gosec // the shim must be executable

	got, err := Shim(home)
	require.NoError(t, err)
	assert.Equal(t, shim, got)

	require.NoError(t, os.Remove(shim))
	require.NoError(t, os.Mkdir(shim, 0o750))

	_, err = Shim(home)
	require.ErrorIs(t, err, ErrNotInstalled, "a folder")
}

func TestAnUnreadableInfoPlistIsNamed(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	install(t, dir, "bplist00 not xml")

	_, err := Locate(dir)
	require.ErrorIs(t, err, ErrAppUnreadable)
	require.ErrorIs(t, err, ErrUnreadable)

	dir = t.TempDir()
	install(t, dir, plist("2.4.1"))

	_, err = Locate(dir)
	require.ErrorIs(t, err, ErrTooOld)
	assert.NotErrorIs(t, err, ErrAppUnreadable, "an old Pane is read fine")
}
