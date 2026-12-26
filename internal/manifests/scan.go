package manifests

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/progress"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// dirOutcome is what came of one clone in a read of the clones.
type dirOutcome int

// The outcomes of a clone: read, left out as muted, or left out as not on GitHub.
const (
	outcomeRead dirOutcome = iota
	outcomeMuted
	outcomeOffGitHub
)

// dirRead is one clone as a read of the clones found it: its outcome, and, for one read,
// its folder resolved and its row.
type dirRead struct {
	outcome dirOutcome
	key     string
	row     Clone
}

// scanAll reads every clone in roots under rules and bases and keeps the page it makes. A read that
// fails keeps the last page, with why, unless there is none to keep, or the locations
// changed. A read cut short, as by ScanTimeout or the app's quit, keeps no page.
func (s *Service) scanAll(ctx context.Context, roots localrepos.Roots, rules reporules.Rules, bases map[string]string,
) error {
	s.mu.Lock()
	moves := s.moves
	s.mu.Unlock()

	page, read, rows, err := s.scan(ctx, roots, rules, bases)
	if err == nil {
		err = ctx.Err()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	if err != nil {
		if !s.has || !s.roots.Equal(roots) {
			return err
		}

		s.logger.WarnContext(ctx, "couldn't read the clones' manifests; showing the last read", "error", err)
		s.failure = uierr.Message(err)

		return nil
	}

	s.has, s.roots, s.ruled, s.based, s.scanned, s.failure, s.page = true, roots, rules, bases, s.clock.Now(), "", page
	s.read, s.scannedMoves = rows, moves
	s.forgetUnread(read)

	return nil
}

// forgetUnread drops what is kept of each clone no longer read, those in read by folder
// resolved: what its reads found, and what the last try to bring it up to date left to say.
// The caller holds mu.
func (s *Service) forgetUnread(read map[string]bool) {
	maps.DeleteFunc(s.kept, func(key keptKey, _ keptClone) bool { return !read[key.clone] })
	maps.DeleteFunc(s.notes, func(key string, _ upstreamNote) bool { return !read[key] })
}

// scan lists the clones in roots and reads each under rules and bases, scanParallel at a
// time, telling the window how far it has got, and returns the page, the clones it read, by folder resolved,
// and their rows, in the order read, those the page leaves out for holding no module too.
func (s *Service) scan(
	ctx context.Context, roots localrepos.Roots, rules reporules.Rules, bases map[string]string,
) (Page, map[string]bool, []Clone, error) {
	told := progress.New(s.events, progress.Every, func(phase event.ManifestsPhase, done, total int) event.Event {
		return event.ManifestsProgress{Phase: phase, Done: done, Total: total}
	})
	defer told.End()

	told.Start(event.ManifestsFindingClones, 0)

	dirs, err := s.clones.Dirs(ctx, roots)
	if err != nil {
		return Page{}, nil, nil, uierr.New("Couldn't list the clones in "+roots.Where(s.home)+".", err)
	}

	told.Start(event.ManifestsReadingClones, len(dirs))

	reads := make([]dirRead, len(dirs))

	parallel(dirs, scanParallel, func(i int, dir string) {
		reads[i] = s.readDir(ctx, dir, rules, bases)

		told.Add(1)
	})

	read := map[string]bool{}
	rows := []Clone{}

	for _, r := range reads {
		if r.outcome == outcomeRead {
			read[r.key] = true
			rows = append(rows, r.row)
		}
	}

	return assemble(reads), read, rows, nil
}

// parallel calls fn for each of items, n at a time, and returns once all have.
func parallel[T any](items []T, n int, fn func(i int, item T)) {
	var wg sync.WaitGroup

	slots := make(chan struct{}, n)

	for i, item := range items {
		slots <- struct{}{}

		wg.Go(func() {
			defer func() { <-slots }()

			fn(i, item)
		})
	}

	wg.Wait()
}

// readDir reads the clone at dir under rules, within cloneTimeout, so one on a disk that
// stopped answering doesn't hold up the rest: left out when its origin isn't on GitHub,
// or can't be read, or its repository is muted; read otherwise, its repository marked
// when it is pinned, at its base branch in bases when it sets one.
func (s *Service) readDir(ctx context.Context, dir string, rules reporules.Rules, bases map[string]string) dirRead {
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()

	c, outcome := s.candidateAt(ctx, dir, rules, bases)
	if outcome != outcomeRead {
		return dirRead{outcome: outcome}
	}

	return dirRead{outcome: outcomeRead, key: c.key, row: s.readClone(ctx, c)}
}

// candidateAt works out whether the clone at dir is read, reading its origin alone, and,
// for one that is, what its read starts from.
func (s *Service) candidateAt(ctx context.Context, dir string, rules reporules.Rules, bases map[string]string,
) (candidate, dirOutcome) {
	name, onGitHub, err := s.clones.Origin(ctx, dir)

	switch {
	case err != nil || !onGitHub:
		return candidate{}, outcomeOffGitHub
	case rules.IsMuted(name):
		return candidate{}, outcomeMuted
	}

	return candidate{
		dir: dir, key: paths.Resolved(dir), name: name, pinned: rules.IsPinned(name), base: bases[name.Key()],
	}, outcomeRead
}

// assemble makes the page of reads: the clones that hold a module or couldn't be read, in
// the order read, and how many were left out. The page is sorted as it is served, once the
// checks are on it (withChecks).
func assemble(reads []dirRead) Page {
	page := emptyPage()

	for _, r := range reads {
		switch {
		case r.outcome == outcomeMuted:
			page.Muted++
		case r.outcome == outcomeOffGitHub:
			page.WithoutGitHub++
		case len(r.row.Modules) == 0 && r.row.Error == "":
			page.WithoutModules++
		default:
			page.Clones = append(page.Clones, r.row)
			page.Modules += len(r.row.Modules)
		}
	}

	return page
}

// oldestOf returns the stalest of the counted modules' ages, modules sorted as sortModules
// sorts them, or the zero time when none is known, or none counts.
func oldestOf(modules []Module) time.Time {
	if len(modules) == 0 || modules[0].Uncounted != UncountedNone {
		return time.Time{}
	}

	return modules[0].changed
}
