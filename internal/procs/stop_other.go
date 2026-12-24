//go:build !unix

package procs

// end can't signal a process here, and says so.
func end(_ int, _ bool) (bool, error) {
	return false, ErrUnsupported
}
