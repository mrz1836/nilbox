//go:build mage && darwin

package main

import (
	"io/fs"
	"syscall"
	"time"
)

// accessTime is when info's file was last read, which running a compiled magefile does:
// macOS moves it on each run.
func accessTime(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Atimespec.Unix())
	}

	return time.Time{}
}
