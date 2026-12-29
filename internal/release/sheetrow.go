package release

import (
	"context"
	"maps"

	"github.com/mrz1836/nilbox/internal/repo"
)

// sheetRead is what a release's sheet read of its repository on GitHub: its status, and
// whether GitHub shows it to the user.
type sheetRead struct {
	name   repo.Name
	status RepoStatus
	found  bool
}

// queueSheet hands the Refresher what a sheet just read afresh of the repository name, f, so
// its rows on the Release page say what the sheet does: without it, a clone committed or
// pulled, or a branch pushed, since the list was read would show right on the sheet and
// stay wrong on the page until the whole list was read again. Facts GitHub couldn't be
// read for hand over nothing, and neither does a muted repository, whose rows hold nothing
// of GitHub's. It never waits, so the sheet shows no later for it. Without the Refresher
// running, the list stays as it was.
func (s *Service) queueSheet(name repo.Name, f Facts) {
	if f.status == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.background || s.rules.IsMuted(name) {
		return
	}

	s.sheetReads[name.Key()] = &sheetRead{name: name, status: *f.status, found: f.Repo.Found}

	select {
	case s.wakeSheet <- struct{}{}:
	default:
	}
}

// dropSheets forgets the sheet reads in covered, which were queued before a read of their
// repositories that is landing began, so that read is the newer. One a sheet queued since
// stays, to land over it. The caller holds mu.
func (s *Service) dropSheets(covered map[string]*sheetRead) {
	maps.DeleteFunc(s.sheetReads, func(key string, read *sheetRead) bool { return covered[key] == read })
}

// landSheets lands what the sheets read since it last ran in their repositories' rows
// (landSheet), once the read of the list under way has landed (startReading): one that
// began before a sheet's read may hold the clone as it was before, so the sheet's lands
// over it. A read of the repository that began after the sheet's has dropped it already
// (dropSheets).
func (s *Service) landSheets(ctx context.Context) {
	if s.startReading(ctx) != nil {
		return // the app quits
	}

	defer s.doneReading()

	s.mu.Lock()
	reads := s.sheetReads
	s.sheetReads = map[string]*sheetRead{}
	s.mu.Unlock()

	if len(reads) == 0 {
		return
	}

	roots, err := s.clones.Roots(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't read the repository locations to land what a release's sheet read",
				"error", err)
		}

		return
	}

	for key, read := range reads {
		if err = s.landSheet(ctx, roots.Key(), key, read); err != nil && ctx.Err() == nil {
			s.logger.WarnContext(ctx, "couldn't bring a Release page row up to date with its sheet",
				"repo", read.name.String(), "error", err)
		}
	}
}

// landSheet works the rows of read's repository, whose key is key, out again from what its
// sheet read of GitHub, and from the state of each of its clones, read again with
// read-only git, and lands them as the checks' follow does (landRows): quietly, keeping the
// list and telling the window only when a row the page shows changed. It asks GitHub
// nothing while the rows' newest version and newest commit are the ones they were compared
// for, and otherwise the one comparison. It lands only in a list a patch could patch
// (patchable), since any other is read again in full next anyway, and never puts the list
// out of date: when GitHub can't compare, the rows stay as they were.
func (s *Service) landSheet(ctx context.Context, root, key string, read *sheetRead) error {
	keys := map[string]bool{key: true}
	statuses := map[string]RepoStatus{}

	if read.found {
		statuses[key] = read.status
	}

	s.mu.Lock()
	listed := s.patchable(root, keys)
	muted := s.rules.IsMuted(read.name)
	compares := s.comparedAlready(key, read.status)
	s.mu.Unlock()

	if len(listed) == 0 || muted {
		return nil
	}

	if reqs := compareRequests([]repo.Name{read.name}, statuses); len(reqs) > 0 && len(compares) == 0 {
		var err error
		if compares, err = s.github.ReleaseCompare(ctx, reqs, nil); err != nil {
			return wordGitHub(err)
		}
	}

	rows := s.candidates(listed, statuses, compares)
	s.checkClones(ctx, rows, statuses, nil)

	// A clone read as ctx ended is marked unreadable.
	if err := ctx.Err(); err != nil {
		return err
	}

	s.landRows(ctx, root, keys, rows)

	return nil
}

// comparedAlready returns, by key, GitHub's comparison that a row of the repository key was
// worked out from, when it is of the newest version and the newest commit in status, and
// nothing otherwise. The caller holds mu.
func (s *Service) comparedAlready(key string, status RepoStatus) map[string]Compare {
	tag, ok := newestVersionTag(status.Tags)
	if !ok {
		return nil
	}

	for _, c := range s.last.Repos {
		if c.origin.Key() == key && c.comparison != nil && c.comparison.tag == tag && c.comparison.head == status.HeadOID {
			return map[string]Compare{key: c.comparison.since}
		}
	}

	return nil
}
