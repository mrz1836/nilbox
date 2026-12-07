//go:build mage

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

// cacheFile writes a file named name in dir, last read at read and last written at written.
func cacheFile(t *testing.T, dir, name string, read, written time.Time) string {
	t.Helper()

	path := filepath.Join(dir, name)
	testutil.WriteFile(t, path, "magefile")
	require.NoError(t, os.Chtimes(path, read, written))

	return path
}

func TestPruneMageCache(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	old := now.Add(-mageCacheUnused - time.Hour)
	lately := now.Add(-time.Hour)

	t.Run("removes the compiled magefiles no run used for two weeks, and says so", func(t *testing.T) {
		t.Parallel()

		g := newRig(t)
		dir := t.TempDir()
		g.env["MAGEFILE_CACHE"] = dir

		sha1 := cacheFile(t, dir, strings.Repeat("a", 40), old, old)
		sha256 := cacheFile(t, dir, strings.Repeat("b", 64), old, old)
		fresh := cacheFile(t, dir, strings.Repeat("c", 64), lately, lately)
		notes := cacheFile(t, dir, "notes.txt", old, old)
		folder := filepath.Join(dir, strings.Repeat("d", 64))
		require.NoError(t, os.Mkdir(folder, 0o750))
		require.NoError(t, os.Chtimes(folder, old, old))

		g.runner().pruneMageCache(now)

		assert.NoFileExists(t, sha1, "older mage names its copies by SHA-1")
		assert.NoFileExists(t, sha256)
		assert.FileExists(t, fresh, "one used lately stays")
		assert.FileExists(t, notes, "a file mage didn't name stays")
		assert.DirExists(t, folder, "only files go")
		assert.Equal(t, "Removed 2 compiled magefiles unused for 14 days from "+dir+" (0.0 MB freed)\n", g.out.String())
	})

	t.Run("keeps a copy run lately, however long ago it was compiled", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS != goosMacOS {
			t.Skip("only macOS reports when a file was last read")
		}

		g := newRig(t)
		dir := t.TempDir()
		g.env["MAGEFILE_CACHE"] = dir

		run := cacheFile(t, dir, strings.Repeat("e", 64), lately, old)

		g.runner().pruneMageCache(now)

		assert.FileExists(t, run)
		assert.Empty(t, g.out.String(), "nothing removed, nothing said")
	})

	t.Run("says what it freed in megabytes, then gigabytes", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "43.9 MB", sizeWords(43_865_362))
		assert.Equal(t, "19.3 GB", sizeWords(19_300_000_000))
	})

	t.Run("finds the cache in the home folder, and does nothing without one", func(t *testing.T) {
		t.Parallel()

		g := newRig(t)
		home := t.TempDir()
		g.env["HOME"] = home
		stale := cacheFile(t, filepath.Join(home, ".magefile"), strings.Repeat("f", 64), old, old)

		g.runner().pruneMageCache(now)

		assert.NoFileExists(t, stale)

		bare := newRig(t)
		bare.runner().pruneMageCache(now)
		assert.Empty(t, bare.out.String(), "no HOME and no MAGEFILE_CACHE: no cache to prune")

		missing := newRig(t)
		missing.env["MAGEFILE_CACHE"] = filepath.Join(home, "none")
		missing.runner().pruneMageCache(now)
		assert.Empty(t, missing.out.String(), "a cache that isn't there has nothing to prune")
	})
}
