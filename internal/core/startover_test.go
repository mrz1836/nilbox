package core

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/appinfo"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/scripts"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/setup"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// askedAt is when the start-over tests ask for a reset.
func askedAt() time.Time { return time.Date(2026, time.November, 15, 9, 0, 0, 0, time.UTC) }

// usedCore starts a Core over opts and fills it as a user would: a prompt of their own, an
// org's launch defaults naming it for pull requests and when checks fail, the app's prompt
// when asked to review again cleared, a script of their own, a theme, and the setup
// finished. It closes the Core and returns the prompt's nickname.
func usedCore(t *testing.T, opts Options) string {
	t.Helper()

	c := bootstrap(t, opts)
	ctx := t.Context()

	mine, err := c.Prompts.Create(ctx, prompts.Input{
		Name: "Security pass", Nickname: "Security", AppliesTo: prompts.AppliesToAny, Body: "Look at {{.URL}}",
	})
	require.NoError(t, err)

	_, err = c.LaunchDefaults.Save(ctx, launchdefaults.Input{Owner: boundOwner, PRPromptID: &mine.ID, ChecksPromptID: &mine.ID})
	require.NoError(t, err)
	require.NoError(t, c.Prompts.SetSlotDefault(ctx, prompts.DefaultSlotRereview, 0))

	_, err = c.Scripts.Save(ctx, scripts.UserScript{
		Name: "Fix all", Command: "magex format:fix", Icon: scripts.IconPlay, Scope: scripts.ScopeAll,
	})
	require.NoError(t, err)

	_, err = c.Settings.SetTheme(ctx, settings.ThemeDark)
	require.NoError(t, err)

	_, err = c.Setup.Finish(ctx)
	require.NoError(t, err)

	require.NoError(t, c.Close())

	return mine.Nickname
}

func TestBootstrapStartsOverAsTheUserAsked(t *testing.T) {
	t.Parallel()

	opts := testOptions(t, ".claude")
	nickname := usedCore(t, opts)

	require.NoError(t, appdata.RequestReset(opts.Paths.ResetRequest, appdata.ResetBySettings, askedAt()))

	var logs bytes.Buffer

	opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	c := bootstrap(t, opts)
	ctx := t.Context()

	info := c.AppInfo.Info()
	require.NotNil(t, info.DataReset)
	assert.Equal(t, appinfo.ResetRequested, info.DataReset.Reason)
	assert.Regexp(t, `/data/`+regexp.QuoteMeta(filepath.Base(opts.Paths.DB))+`\.reset-\d{8}T\d{6}Z$`, info.DataReset.Path)

	require.NotNil(t, info.Restored, "the window is told what came back")
	assert.Equal(t, 1, info.Restored.LaunchDefaults)
	assert.Equal(t, 1, info.Restored.Scripts)
	assert.Positive(t, info.Restored.Prompts)

	// What the user made comes back.
	library, err := c.Prompts.List(ctx)
	require.NoError(t, err)
	assert.True(t, hasNickname(library, nickname), "the user's own prompt")

	defaults, err := c.LaunchDefaults.List(ctx)
	require.NoError(t, err)
	require.Len(t, defaults, 1)
	assert.Equal(t, boundOwner, defaults[0].Owner)

	lib := libraryByNickname(t, c)
	assert.Equal(t, new(lib[nickname].ID), defaults[0].ChecksPromptID, "the org's prompt when checks fail")

	app, err := c.Prompts.Defaults(ctx)
	require.NoError(t, err)
	assert.Zero(t, app.Rereview, "a situation the user cleared isn't filled again")
	assert.Equal(t, lib["Resolve conflicts"].ID, app.Conflicts, "and the others are as they were")

	yours, err := scripts.NewBackupPart(c.Scripts).PortableScripts(ctx)
	require.NoError(t, err)
	require.Len(t, yours.Scripts, 1)
	assert.Equal(t, "Fix all", yours.Scripts[0].Name)

	// Everything else starts over.
	got, err := c.Settings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, settings.DefaultTheme, got.Theme)

	state, err := c.Setup.State(ctx)
	require.NoError(t, err)
	assert.Equal(t, setup.State{Step: setup.StepWelcome}, state, "the setup opens on a fresh start")

	assert.NoFileExists(t, opts.Paths.ResetRequest, "a reset is carried out once")
	assert.Contains(t, logs.String(), "level=INFO msg=\"started over, as the user asked\"")
	assert.NotContains(t, logs.String(), "level=WARN", "a reset the user asked for is no warning")
}

// hasNickname reports whether library holds a prompt with nickname.
func hasNickname(library []prompts.Prompt, nickname string) bool {
	for _, p := range library {
		if p.Nickname == nickname {
			return true
		}
	}

	return false
}

// describeFolder fills Describe it's folder in paths as a user's would be: a conversation
// and its proposal, a proposal from the user's own Claude Code, the agent chosen for new
// conversations, the plugin's marketplace, and the plugin's link to the app. It returns
// the files a start over forgets, those it keeps, the link, and the link's target.
func describeFolder(t *testing.T, paths appdata.Paths) (forgotten, kept []string, link, target string) {
	t.Helper()

	dir := paths.Describe
	forgotten = []string{
		filepath.Join(dir, "conversations", "c1", "conversation.json"),
		filepath.Join(dir, "proposals", "c1", "20261120T053103Z-9f2c4100ab31.json"),
		filepath.Join(dir, "proposals", "outside", "outcomes.json"),
	}
	kept = []string{filepath.Join(dir, "agent.json"), filepath.Join(dir, "plugin", "marketplace.json")}

	for _, f := range append(slices.Clone(forgotten), kept...) {
		testutil.WriteFile(t, f, "{}")
	}

	target = filepath.Join(t.TempDir(), "app")
	testutil.WriteFile(t, target, "the app")

	link = filepath.Join(dir, "bin", brand.Slug+"-mcp")
	require.NoError(t, os.MkdirAll(filepath.Dir(link), appdata.PrivateDirPerm))
	require.NoError(t, os.Symlink(target, link))

	return forgotten, kept, link, target
}

func TestStartingOverForgetsDescribeItsConversationsAndKeepsItsPlugin(t *testing.T) {
	t.Parallel()

	opts := testOptions(t, ".claude")
	usedCore(t, opts)
	forgotten, kept, link, target := describeFolder(t, opts.Paths)

	require.NoError(t, bootstrap(t, opts).Close())

	for _, f := range append(slices.Clone(forgotten), kept...) {
		assert.FileExists(t, f, "a start that isn't a start over keeps every conversation")
	}

	require.NoError(t, appdata.RequestReset(opts.Paths.ResetRequest, appdata.ResetBySettings, askedAt()))
	c := bootstrap(t, opts)

	assert.NoDirExists(t, filepath.Join(opts.Paths.Describe, "conversations"), "they name routines that are gone")
	assert.NoDirExists(t, filepath.Join(opts.Paths.Describe, "proposals"))

	for _, f := range kept {
		assert.FileExists(t, f, "the agent chosen and the plugin stay")
	}

	got, err := os.Readlink(link)
	require.NoError(t, err, "the plugin's link stays")
	assert.Equal(t, target, got)
	assert.FileExists(t, target, "and what it points at is never touched")

	// A start over turns Autopilot (beta) off with the rest of the settings. Once the user
	// turns it on again, Describe it's worker makes its folders again first thing, so the
	// user's own Claude Code, whose tool mode writes only into a folder the app made, can
	// propose again at once.
	_, err = c.Settings.SetAutopilotEnabled(t.Context(), true)
	require.NoError(t, err)

	quit, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		c.DescribeItWorker.Run(quit)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	for _, dir := range []string{"proposals/outside", "conversations"} {
		assert.Eventually(t, func() bool {
			info, statErr := os.Stat(filepath.Join(opts.Paths.Describe, filepath.FromSlash(dir)))

			return statErr == nil && info.IsDir()
		}, 10*time.Second, 20*time.Millisecond, dir)
	}
}

func TestStartingOverSaysWhatOfDescribeItItCouldntForget(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "describe")
	testutil.WriteFile(t, filepath.Join(dir, "conversations", "c1", "conversation.json"), "{}")

	// A folder whose entries can't be unlinked holds the conversation's.
	stuck := filepath.Join(dir, "conversations", "c1")
	require.NoError(t, os.Chmod(stuck, 0o400))
	t.Cleanup(func() {
		require.NoError(t, os.Chmod(stuck, appdata.PrivateDirPerm)) //nolint:gosec // restore owner-only access to the test directory
	})

	var logs bytes.Buffer

	forgetConversations(t.Context(), dir, slog.New(slog.NewTextHandler(&logs, nil)))
	assert.Contains(t, logs.String(), "could not remove Describe it's conversations")
	assert.DirExists(t, stuck)

	assert.NotPanics(t, func() { forgetConversations(t.Context(), "", slog.New(slog.DiscardHandler)) },
		"no folder, nothing to forget: never a path relative to where the app runs")
}

func TestBootstrapKeepsTheNewestResetCopies(t *testing.T) {
	t.Parallel()

	opts := testOptions(t, ".claude")
	require.NoError(t, os.MkdirAll(opts.Paths.Root, appdata.PrivateDirPerm))

	for _, stamp := range []string{"20261101T000000Z", "20261102T000000Z", "20261103T000000Z"} {
		testutil.WriteFile(t, opts.Paths.DB+".reset-"+stamp, "an old copy")
	}

	usedCore(t, opts)
	require.NoError(t, appdata.RequestReset(opts.Paths.ResetRequest, appdata.ResetByMagex, askedAt()))
	bootstrap(t, opts)

	copies, err := filepath.Glob(opts.Paths.DB + ".reset-*")
	require.NoError(t, err)
	assert.Len(t, copies, store.KeepResetCopies, "the newest three, the one just made among them")
	assert.NotContains(t, copies, opts.Paths.DB+".reset-20261101T000000Z")
}

func TestBootstrapKeepsTheRequestWhenItCannotStartOver(t *testing.T) {
	t.Parallel()

	opts := noDataOptions(t)
	require.NoError(t, os.MkdirAll(opts.Paths.DB, appdata.PrivateDirPerm), "a folder where the database goes")
	require.NoError(t, appdata.RequestReset(opts.Paths.ResetRequest, appdata.ResetBySettings, askedAt()))

	_, err := Bootstrap(t.Context(), opts)
	require.ErrorContains(t, err, "start over, as you asked")
	assert.FileExists(t, opts.Paths.ResetRequest, "the next start tries again")
}

func TestBootstrapDropsARequestItCannotRead(t *testing.T) {
	t.Parallel()

	opts := testOptions(t, ".claude")
	usedCore(t, opts)
	testutil.WriteFile(t, opts.Paths.ResetRequest, "start over, please")

	var logs bytes.Buffer

	opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	c := bootstrap(t, opts)

	assert.Nil(t, c.AppInfo.Info().DataReset, "a request that can't be read is never carried out")
	assert.NoFileExists(t, opts.Paths.ResetRequest)
	assert.Contains(t, logs.String(), "could not read the request to start over")

	got, err := c.Settings.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, settings.ThemeDark, got.Theme, "the data is as it was")
}

func TestBootstrapStartsOverOnADataFolderWithNoDatabase(t *testing.T) {
	t.Parallel()

	opts := noDataOptions(t)
	require.NoError(t, appdata.RequestReset(opts.Paths.ResetRequest, appdata.ResetByMagex, askedAt()))

	c := bootstrap(t, opts)
	assert.Nil(t, c.AppInfo.Info().DataReset, "there was nothing to set aside")
	assert.NoFileExists(t, opts.Paths.ResetRequest)
}

func TestTheSetupShowsOnAFreshDatabaseAlone(t *testing.T) {
	t.Parallel()

	opts := testOptions(t)
	c := bootstrap(t, opts)

	state, err := c.Setup.State(t.Context())
	require.NoError(t, err)
	assert.False(t, state.Done, "a new install shows the setup")

	pending, err := c.ShellSettings.SetupPending(t.Context())
	require.NoError(t, err)
	assert.True(t, pending)

	// An install from before the setup: its inbox signed in, and no setup.* key is stored.
	testutil.Exec(t, c.DB, "DELETE FROM prefs WHERE key LIKE 'setup.%'")
	testutil.Exec(t, c.DB, `INSERT INTO prefs (key, value, updated_at) VALUES ('inbox.viewer', 'octo-user', CURRENT_TIMESTAMP)`)
	require.NoError(t, c.Close())

	upgraded := bootstrap(t, opts)

	pending, err = upgraded.ShellSettings.SetupPending(t.Context())
	require.NoError(t, err)
	assert.False(t, pending, "an existing user never sees the setup")
}

func TestASandboxSaysSo(t *testing.T) {
	t.Parallel()

	opts := testOptions(t)
	assert.False(t, bootstrap(t, opts).AppInfo.Info().Sandbox)

	sandbox := testOptions(t)
	sandbox.Sandbox = true
	assert.True(t, bootstrap(t, sandbox).AppInfo.Info().Sandbox)
}
