package pane

import "regexp"

// idPattern is the shape of a pane or panel ID in a pane:// link (Pane's LINK_ID).
var idPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

// ValidID reports whether id has the shape of a pane or panel ID in a pane:// link. Every ID
// read from Pane or handed to it is checked, wherever it came from.
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}
