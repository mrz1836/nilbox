//go:build desktop && devtools

package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/core"
	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// errNoPrograms is what the runner of these tests answers every program with: they run
// none.
var errNoPrograms = errors.New("tests run no external programs")

// sandboxLaunch is a launch on a sandbox in a fresh data directory, logging into logs.
func sandboxLaunch(t *testing.T, logs *testutil.Logs) launch {
	t.Helper()

	data := t.TempDir()

	return launch{paths: appdata.NewPaths(data), home: testutil.ClaudeHome(t), sandbox: data, logger: logs.Logger()}
}

func TestSampleModeRunsASandboxOnItsSamples(t *testing.T) {
	t.Parallel()

	var logs testutil.Logs

	l := sandboxLaunch(t, &logs)
	sizes := devtools.SampleSizes{Inbox: 20, Alerts: 60, Repos: 4}
	require.NoError(t, devtools.WriteSampleSizes(l.paths.Root, sizes))

	k := newDevKit()

	var opts core.Options

	k.sampleMode(l, &opts)
	require.NotNil(t, opts.Samples, "a sandbox made with sample sizes runs on samples")
	assert.NotNil(t, opts.Samples.Inbox)
	assert.NotNil(t, opts.Samples.Tokens)
	assert.NotNil(t, opts.Samples.Pictures)
	assert.Equal(t, &sizes, k.sizes)
	assert.Contains(t, logs.String(), "the app runs on sample data")
}

func TestSampleModeLeavesOtherDataAsItIs(t *testing.T) {
	t.Parallel()

	t.Run("the user's own data", func(t *testing.T) {
		t.Parallel()

		var logs testutil.Logs

		l := sandboxLaunch(t, &logs)
		require.NoError(t, devtools.WriteSampleSizes(l.paths.Root, devtools.SampleSizes{Inbox: 5}))
		l.sandbox = ""

		k, opts := newDevKit(), core.Options{}
		k.sampleMode(l, &opts)
		assert.Nil(t, opts.Samples, "never runs on samples")
		assert.Nil(t, k.sizes)
	})

	t.Run("a sandbox made without sample sizes", func(t *testing.T) {
		t.Parallel()

		var logs testutil.Logs

		k, opts := newDevKit(), core.Options{}
		k.sampleMode(sandboxLaunch(t, &logs), &opts)
		assert.Nil(t, opts.Samples)
		assert.Empty(t, logs.String())
	})

	t.Run("sizes that can't be read", func(t *testing.T) {
		t.Parallel()

		var logs testutil.Logs

		l := sandboxLaunch(t, &logs)
		dir := devtools.InspectorDir(l.paths.Root)
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "samples.json"), []byte(`{"inbox":9999}`), 0o600))

		k, opts := newDevKit(), core.Options{}
		k.sampleMode(l, &opts)
		assert.Nil(t, opts.Samples, "it runs as any sandbox does")
		assert.Contains(t, logs.String(), "the sandbox's sample sizes can't be read")
	})
}

// sampleCore starts the core of l's sandbox, on its samples, with the devKit that puts them
// in, and returns what stops both, which the test's end calls too, once in all.
func sampleCore(t *testing.T, l launch) (*devKit, *core.Core, func()) {
	t.Helper()

	k := newDevKit()
	opts := core.Options{Paths: l.paths, Home: l.home, Runner: &testutil.Runner{Err: errNoPrograms}, Logger: l.logger}
	k.sampleMode(l, &opts)
	require.NotNil(t, opts.Samples)

	c, err := core.Bootstrap(t.Context(), opts)
	require.NoError(t, err)

	k.samples = devtools.NewSecuritySamples(c.Security, devtools.InspectorDir(l.paths.Root), nil)

	var once sync.Once

	stop := func() {
		once.Do(func() {
			_ = k.samples.Close()
			_ = c.Close()
		})
	}

	t.Cleanup(stop)

	return k, c, stop
}

func TestTheSamplesGoInBeforeTheSwitchAndTheSetupFinishes(t *testing.T) {
	t.Parallel()

	var logs testutil.Logs

	l := sandboxLaunch(t, &logs)
	alerts := devtools.CuratedSampleAlerts + 24
	require.NoError(t, devtools.WriteSampleSizes(l.paths.Root, devtools.SampleSizes{Inbox: 10, Alerts: alerts}))

	for _, start := range []string{"first", "again"} {
		k, c, stop := sampleCore(t, l)
		k.putSamplesIn(t.Context(), l, c)

		settings, err := c.Settings.Get(t.Context())
		require.NoError(t, err)
		assert.True(t, settings.Security.Enabled, "%s start: Security alerts (beta) is on", start)

		status, err := c.Security.Status(t.Context())
		require.NoError(t, err)
		assert.Equal(t, alerts, status.Open, "%s start: the samples, read with the switch on", start)

		view, err := c.Security.Cards(t.Context())
		require.NoError(t, err)
		assert.True(t, view.Samples, "%s start: the tab shows the samples", start)

		setup, err := c.Setup.State(t.Context())
		require.NoError(t, err)
		assert.True(t, setup.Done, "%s start: the window opens on the inbox", start)

		stop()
	}

	for _, warning := range []string{
		"sample alerts couldn't", "Security alerts (beta) couldn't", "the first-run setup couldn't",
	} {
		assert.NotContains(t, logs.String(), warning, "every step went through")
	}
}
