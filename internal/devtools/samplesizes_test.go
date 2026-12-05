package devtools_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
)

func TestSampleSizesKeptInTheSandboxReadBack(t *testing.T) {
	t.Parallel()

	data := t.TempDir()

	_, ok, err := devtools.ReadSampleSizes(data)
	require.NoError(t, err)
	assert.False(t, ok, "a sandbox runs on no samples until told")

	sizes := devtools.SampleSizes{Inbox: 300, Alerts: 500, Repos: 40}
	require.NoError(t, devtools.WriteSampleSizes(data, sizes))

	got, ok, err := devtools.ReadSampleSizes(data)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, sizes, got)
	assert.Equal(t, devtools.SampleSize{Alerts: 500, Repos: 40}, got.Security())

	info, err := os.Stat(filepath.Join(devtools.InspectorDir(data), "samples.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "the user's alone")
}

func TestSampleSizesOutOfRangeAreRefused(t *testing.T) {
	t.Parallel()

	for _, bad := range []devtools.SampleSizes{
		{Inbox: -1},
		{Inbox: devtools.MaxInboxSamples + 1},
		{Alerts: -5},
		{Alerts: devtools.MaxSampleAlerts + 1},
		{Repos: -1},
		{Repos: devtools.MaxSampleRepos + 1},
	} {
		require.ErrorIs(t, devtools.WriteSampleSizes(t.TempDir(), bad), devtools.ErrBadSampleSize, "%+v", bad)
	}

	for name, text := range map[string]string{
		"out of range":   `{"inbox":301}`,
		"another field":  `{"inbox":3,"items":5}`,
		"not json":       `inbox=3`,
		"a size as text": `{"alerts":"500"}`,
	} {
		data := t.TempDir()
		require.NoError(t, os.MkdirAll(devtools.InspectorDir(data), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(devtools.InspectorDir(data), "samples.json"), []byte(text), 0o600))

		_, ok, err := devtools.ReadSampleSizes(data)
		require.Error(t, err, name)
		assert.False(t, ok, name)
	}
}

func TestParseSampleCount(t *testing.T) {
	t.Parallel()

	n, err := devtools.ParseSampleCount("alerts", "")
	require.NoError(t, err)
	assert.Zero(t, n)

	n, err = devtools.ParseSampleCount("alerts", " 2000 ")
	require.NoError(t, err)
	assert.Equal(t, 2000, n)

	_, err = devtools.ParseSampleCount("inbox", "many")
	require.ErrorIs(t, err, devtools.ErrBadSampleSize)
	assert.ErrorContains(t, err, `inbox= takes a whole number, not "many"`)
}
