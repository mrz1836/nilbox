//go:build mage && !darwin

package main

import (
	"io/fs"
	"time"
)

// accessTime reports no access time off macOS, where a mount may not keep one, so a
// compiled magefile goes by its modification time alone (lastUsed).
func accessTime(fs.FileInfo) time.Time {
	return time.Time{}
}
