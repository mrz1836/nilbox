package manifests

import (
	"context"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
)

// The Security tab's blast radius asks which of the clones require a module an advisory
// covers, from the clones alone. It reads the same read of the clones the Deps page shows
// (GoRequirements): the requirements of each go.mod the read parsed, held in memory with
// what the read kept, never shown on the page nor stored.

// GoClones is what the last read of the clones found of their Go modules' requirements:
// every clone it read, muted ones and those whose origin isn't on GitHub left out, a clone
// that holds no module included, with none; and when the read landed.
type GoClones struct {
	Clones []GoClone
	ReadAt time.Time
}

// GoClone is one clone as the last read of the clones found it: its origin's repository,
// its folder (with ~), what was read (Tip, as in "origin/main", or "HEAD", which AtHead
// reports, and the commit), why it couldn't be read ("" when it could), whether it held more
// modules than were read, and its Go modules.
type GoClone struct {
	Repo      repo.Name
	Dir       string
	Tip       string
	Commit    string
	AtHead    bool
	Error     string
	Truncated bool
	Modules   []GoModule
}

// GoModule is one go.mod of a clone: its path in the clone, whether it was read whole (a
// go.mod too large to read, one a partial clone lacks, one that names no module, or one the
// clone's time ran out before wasn't), and, when it was, every module it requires, as the
// build uses them.
type GoModule struct {
	Path     string
	Read     bool
	Requires []GoRequirement
}

// GoRequirements returns the Go requirements of every clone the last read of the clones
// read, reading them first, as the Deps page does, when that read isn't current (List,
// refresh unset): one under FreshFor old, from the repository locations and under the
// pinned and muted repositories as they are now, is served as it is, running no git; any
// other is read again, sharing the read the page's callers share, at one rev-parse or two
// for each clone whose commit is unchanged, and a tree, a blob, and a log for each module
// of one whose commit moved. A read that fails keeps the last one, as the page does. It
// holds the call to the app's lifetime (Scans), as List does. It is a function, not a
// bound method, so the window never reaches it: core hands it to the Security tab.
func GoRequirements(ctx context.Context, s *Service) (GoClones, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	done, err := s.hold(cancel)
	if err != nil {
		return GoClones{}, err
	}

	defer done()

	if err = s.readClones(ctx, false); err != nil {
		return GoClones{}, err
	}

	return s.goClones(), nil
}

// goClones is the last read's clones, as GoRequirements returns them: each at its default
// branch, as GitHub's alerts are, so a clone the page reads at its base branch gives the
// read of its default branch beside it (Clone.ofDefault).
func (s *Service) goClones() GoClones {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := GoClones{Clones: make([]GoClone, 0, len(s.read)), ReadAt: s.scanned}

	for _, c := range s.read {
		name, err := repo.Parse(c.Repo)
		if err != nil {
			continue
		}

		read := c
		if c.ofDefault != nil {
			read = *c.ofDefault
		}

		g := GoClone{
			Repo: name, Dir: c.Dir, Tip: read.Tip, Commit: read.Commit, AtHead: read.AtHead, Error: read.Error,
			Truncated: read.Truncated, Modules: []GoModule{},
		}

		for _, m := range read.Modules {
			if m.Kind == KindGo {
				g.Modules = append(g.Modules, GoModule{Path: m.Path, Read: m.required, Requires: slices.Clone(m.requires)})
			}
		}

		out.Clones = append(out.Clones, g)
	}

	return out
}
