//go:build mage

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// mageCacheUnused is how long a compiled magefile in mage's cache goes unused before
// pruneMageCache removes it. Mage compiles the magefiles again after every change to them,
// about 44 MB a copy here, and never removes the old copies; one removed that is still
// wanted costs a single compile (about 20 seconds) the next time.
const mageCacheUnused = 14 * 24 * time.Hour

// mageBinaryName is the name mage gives a compiled magefile in its cache: the hash of the
// magefiles it was built from, SHA-1 in older mage, SHA-256 now.
var mageBinaryName = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// mageCacheDir is the folder mage keeps the magefiles it compiled in: $MAGEFILE_CACHE, else
// ~/.magefile, or "" when the environment names neither, as a test's runner doesn't.
func (r runner) mageCacheDir() string {
	if dir := r.getenv("MAGEFILE_CACHE"); dir != "" {
		return dir
	}

	if home := r.getenv("HOME"); home != "" {
		return filepath.Join(home, ".magefile")
	}

	return ""
}

// pruneMageCache removes, from mage's cache (mageCacheDir), every compiled magefile no run
// has used, or written, for mageCacheUnused as of now, and says how many it removed and
// what that freed when it removed any. It removes only files named as mage names them,
// never the one this process runs from, and leaves anything it can't read or remove: the
// cache is mage's, and a build is never failed for it.
func (r runner) pruneMageCache(now time.Time) {
	dir := r.mageCacheDir()
	if dir == "" {
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	self, _ := os.Executable()

	var (
		removed int
		freed   int64
	)

	for _, e := range entries {
		path := filepath.Join(dir, e.Name())

		info, ok := staleMageBinary(e, path, self, now)
		if ok && os.Remove(path) == nil {
			removed++
			freed += info.Size()
		}
	}

	if removed > 0 {
		r.say(fmt.Sprintf("Removed %d compiled magefiles unused for %d days from %s (%s freed)",
			removed, int(mageCacheUnused.Hours()/24), dir, sizeWords(freed)))
	}
}

// staleMageBinary reports the entry e of mage's cache, at path, as one pruneMageCache
// removes, with its file's info: a file named as mage names a compiled magefile, other
// than self, the binary this process runs from, that no run has used for mageCacheUnused
// as of now.
func staleMageBinary(e fs.DirEntry, path, self string, now time.Time) (fs.FileInfo, bool) {
	if !e.Type().IsRegular() || !mageBinaryName.MatchString(e.Name()) || path == self {
		return nil, false
	}

	info, err := e.Info()
	if err != nil || now.Sub(lastUsed(info)) < mageCacheUnused {
		return nil, false
	}

	return info, true
}

// sizeWords says a size in bytes in gigabytes from one up, else in megabytes, to a tenth.
func sizeWords(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}

	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// lastUsed is when a compiled magefile was last run or written: the later of its access
// time, where the system reports one (accessTime), and its modification time.
func lastUsed(info fs.FileInfo) time.Time {
	if at := accessTime(info); at.After(info.ModTime()) {
		return at
	}

	return info.ModTime()
}
