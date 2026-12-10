package pane

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const timedOutAnswer = `{"ok":false,"error":{"code":"ERR_RUNPANE_DAEMON_TIMEOUT","message":"slow"}}`

func TestARestoreThatTimesOutIsAFailureNeverUnconfirmed(t *testing.T) {
	t.Parallel()

	t.Run("an archived holder", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.answer("panes adopt", "panes-adopt-archived-holder")
		r.raw("panes restore", timedOutAnswer, 1)

		res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
		require.ErrorIs(t, err, ErrNotResponding)
		assert.False(t, res.Unconfirmed, "no tab was asked for")
		assert.NotContains(t, r.commands(), "panels create")
	})

	t.Run("the pane an earlier launch used", func(t *testing.T) {
		t.Parallel()

		r := newPaneRig(t)
		r.raw("panes restore", timedOutAnswer, 1)

		launch := testLaunch()
		launch.KnownPane = holder

		res, err := r.launcher().Open(t.Context(), launch, testOptions())
		require.ErrorIs(t, err, ErrNotResponding)
		assert.False(t, res.Unconfirmed)
		assert.NotContains(t, r.commands(), "panes adopt")
	})
}

func TestACreatingCallThatTimesOutIsUnconfirmed(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.raw("panes adopt", timedOutAnswer, 1)

	res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.NoError(t, err)
	assert.True(t, res.Unconfirmed)
}

func TestABudgetThatRunsOutDuringTheCreatingCallIsUnconfirmed(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	run := r.run.Script
	r.run.Script = func(c context.Context, argv []string) ([]byte, []byte, error) {
		if call, ok := shimArgv(argv); ok && call[1]+" "+call[2] == "panes adopt" {
			<-c.Done() // Pane never answers: the launch's whole budget ends first

			return nil, nil, c.Err()
		}

		return run(c, argv)
	}

	res, err := r.launcher().Open(ctx, testLaunch(), testOptions())
	require.NoError(t, err)
	assert.True(t, res.Unconfirmed, "the tab may still open")
}

func TestABudgetSpentBeforeTheCreatingCallSendsNothing(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)

	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()

	<-ctx.Done()

	res, err := r.launcher().Open(ctx, testLaunch(), testOptions())
	require.Error(t, err)
	assert.False(t, res.Unconfirmed)
	assert.NotContains(t, r.commands(), "panes adopt")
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

func TestACloneAddedBeforeALaterFailureStillSaysSo(t *testing.T) {
	t.Parallel()

	r := newPaneRig(t)
	r.raw("repos list", `{"ok":true,"repos":[]}`, 0)
	r.answer("panes adopt", "error-adopt-not-a-worktree")

	res, err := r.launcher().Open(t.Context(), testLaunch(), testOptions())
	require.Error(t, err)
	assert.True(t, res.CloneAdded, "the clone was saved before the adopt failed")
}
