package pane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestReposAndAddRepoRefuseARepositoryTheyCannotUse(t *testing.T) {
	t.Parallel()

	for name, repo := range map[string]string{
		"no ID":        `{"name":"n","path":"/p"}`,
		"ID 0":         `{"id":0,"name":"n","path":"/p"}`,
		"negative ID":  `{"id":-1,"name":"n","path":"/p"}`,
		"no path":      `{"id":1,"name":"n"}`,
		"empty path":   `{"id":1,"name":"n","path":""}`,
		"an empty one": `{}`,
	} {
		c, _ := answering(`{"ok":true,"repos":[{"id":2,"path":"/ok"},`+repo+`]}`, 0)

		_, err := c.Repos(t.Context())
		require.ErrorIs(t, err, ErrUnreadable, name)

		c, _ = answering(`{"ok":true,"created":true,"repo":`+repo+`}`, 0)

		_, _, err = c.AddRepo(t.Context(), "/p")
		require.ErrorIs(t, err, ErrUnreadable, name)
	}

	c, _ := answering(`{"ok":true,"created":true}`, 0)

	_, _, err := c.AddRepo(t.Context(), "/p")
	require.ErrorIs(t, err, ErrUnreadable, "no repo at all")

	c, _ = answering(`{"ok":true,"repos":[{"id":1,"path":"/p"}],"repo":{"id":1,"path":"/p"}}`, 0)

	got, err := c.Repos(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []Repo{{ID: 1, Path: "/p"}}, got, "a name is not required")
}

func TestARefusalWithNoMessageNamesItsReason(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Pane refused: the agent in that pane is still finishing", RefusedError{Code: "agent-busy"}.Error())
	assert.Equal(t, "Pane refused: a tab in that pane has input that was not sent", RefusedError{Code: "unsent-input"}.Error())
	assert.Equal(t, "Pane refused: ERR_X", RefusedError{Code: "ERR_X"}.Error())
	assert.Equal(t, "Pane refused: no reason given", RefusedError{}.Error())
	assert.Equal(t, "Pane refused: words", RefusedError{Code: "agent-busy", Message: "words"}.Error())
}

func TestTheSentinelsSayWhatToDo(t *testing.T) {
	t.Parallel()

	for err, hint := range map[error]string{
		ErrNeverStarted:  "open Pane once",
		ErrNotRunning:    "open Pane",
		ErrNotResponding: "quit and reopen Pane",
		ErrUnreadable:    "update Pane",
		ErrDidNotStart:   "open Pane yourself",
		ErrTooOld:        "update Pane",
	} {
		assert.Contains(t, err.Error(), hint)
	}

	assert.Contains(t, TooOldError{Have: "2.0.0"}.Error(), "update Pane")
}

func TestShowOfAPaneThatIsNotThereIsGone(t *testing.T) {
	t.Parallel()

	f := &fakePane{shim: func([]string) string {
		return `{"ok":false,"error":{"code":"ERR_RUNPANE_PANE_NOT_FOUND","message":"No Pane found with id p."}}`
	}}
	c, r := f.client(t)

	require.ErrorIs(t, c.Show(t.Context(), testApp(), "p", "q"), ErrTabGone)
	assert.Len(t, r.Calls(), 1)
}

func TestShowPassesOtherRefusalsThroughUnchanged(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]string{
		"another code":                  `{"ok":false,"error":{"code":"ERR_RUNPANE_FAILED","message":"Unknown option"}}`,
		"the archived code, other text": `{"ok":false,"error":{"code":"ERR_DAEMON_REQUEST_FAILED","message":"The window is busy"}}`,
		"no code":                       `{"ok":false,"error":{"message":"is archived and cannot be focused"}}`,
	} {
		f := &fakePane{shim: func([]string) string { return answer }}
		c, r := f.client(t)

		err := c.Show(t.Context(), testApp(), "p", "q")
		require.NotErrorIs(t, err, ErrTabGone, name)

		_, ok := errors.AsType[RefusedError](err)
		assert.True(t, ok, name)
		assert.Len(t, r.Calls(), 1, "%s: Pane is not raised", name)
	}
}

func TestStartWithNoEnvironmentRunsOpenWithNone(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakePane{shim: func([]string) string { return reposOK }}
		c, r := f.client(t)
		c.Env = nil

		require.NoError(t, c.Start(t.Context(), testApp(), true))
		assert.Equal(t, []string{
			envProgram, "-i", openProgram, "-g", "--env", "DO_NOT_TRACK=1", "--env", "RUNPANE_TELEMETRY_DISABLED=1",
			"-a", "/Applications/Pane.app",
		}, r.Calls()[0])
	})
}

func TestStartEndsAtTwentySecondsEvenWhenAskingBlocks(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := &testutil.Runner{Script: func(ctx context.Context, argv []string) ([]byte, []byte, error) {
			if argv[0] == envProgram {
				return nil, nil, nil
			}

			<-ctx.Done() // Pane never answers

			return nil, nil, ctx.Err()
		}}
		c := Client{Run: r, Shim: shimFile(t)}

		start := time.Now()

		require.ErrorIs(t, c.Start(t.Context(), testApp(), false), ErrDidNotStart)
		assert.Equal(t, 20*time.Second, time.Since(start), "not the 15 s of a read after the 20 s")
	})
}

func TestLoginShellGivesDirectoryServicesThreeSeconds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := &testutil.Runner{Script: func(ctx context.Context, _ []string) ([]byte, []byte, error) {
			<-ctx.Done()

			return nil, nil, ctx.Err()
		}}

		start := time.Now()

		assert.Empty(t, LoginShell(t.Context(), []string{"USER=u"}, r))
		assert.Equal(t, 3*time.Second, time.Since(start))
	})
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
