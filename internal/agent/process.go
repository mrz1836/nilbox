package agent

import (
	"path/filepath"
	"regexp"
)

// claudeBuild is the name of a Claude Code build as its native installer lays it out, a
// file named for its version, such as 2.1.319, which the OS then reports as the command.
var claudeBuild = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// OfProcess returns the agent a process runs, from the name the OS gives its program, or
// that program's path: the agent's own command, or, for Claude Code, a build named for its
// version. ok is false for any other program.
func OfProcess(command string) (a Agent, ok bool) {
	name := filepath.Base(command)

	for _, a := range All() {
		if name == a.Command || (a.ID == Claude && claudeBuild.MatchString(name)) {
			return a, true
		}
	}

	return Agent{}, false
}
