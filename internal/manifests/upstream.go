package manifests

import (
	"context"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/progress"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// upstreamTimeout bounds bringing the clones up to date before a read the user asked for,
// so an origin that stopped answering leaves the read its time: the clones it didn't get to
// say so, and are read as they last fetched.
const upstreamTimeout = 2 * time.Minute

// UpstreamClone is a clone to bring up to date: its folder, its repository, and the base
// branch the repository's launch defaults set, "" for none, which is brought up to date
// beside its default branch.
type UpstreamClone struct {
	Dir  string
	Repo repo.Name
	Base string
}

// Upstream brings the clones' own copies of origin's branches, which the page reads, up to
// date with GitHub: it asks GitHub where they all are at once, and fetches only the clones
// that are behind, never touching a clone's checkout. fetching hears how many of those are
// done, one call at a time, 0 first. It returns why a clone couldn't be brought up to date, by its folder, and fails when
// GitHub couldn't be asked at all. Core adapts the catchup package.
type Upstream interface {
	CatchUp(ctx context.Context, clones []UpstreamClone, fetching func(done, total int)) (map[string]string, error)
}

// Moved is a clone something else brought up to date, or tried to, as after a merge: its
// absolute folder; why it couldn't be fetched, "" when it was; and why its own branch wasn't
// pulled, "" when it was or nothing was to be.
type Moved struct {
	Dir     string
	Problem string
	Held    string
}

// upstreamNote is what the last try to bring a clone up to date left to say: why it
// couldn't be fetched, and why its branch wasn't pulled after a merge.
type upstreamNote struct {
	problem string
	held    string
}

// Tell has s read the clones again on its next List, whatever its last read's age, since
// those in moved were fetched, or tried to be, and each one's row say how that went. A clone
// that moved in a way that says nothing new of it, as one the user pulled, is told with
// Pulled. It never waits. It is a function, not a method, so the window never reaches it.
func Tell(s *Service, moved []Moved) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, m := range moved {
		s.setNote(paths.Resolved(m.Dir), upstreamNote{problem: m.Problem, held: m.Held})
	}

	s.moves++
}

// Pulled has s read the clones again on its next List, since the branch the clone at dir, an
// absolute folder, is on was pulled. It never waits. It is a function, not a method, so the
// window never reaches it.
func Pulled(s *Service, dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := paths.Resolved(dir)
	s.setNote(key, upstreamNote{problem: s.notes[key].problem})
	s.moves++
}

// setNote keeps n for the clone whose folder resolves to key, or forgets it when it says
// nothing. The caller holds mu.
func (s *Service) setNote(key string, n upstreamNote) {
	if n == (upstreamNote{}) {
		delete(s.notes, key)

		return
	}

	s.notes[key] = n
}

// catchUp brings the clones in roots up to date with GitHub before a read the user asked
// for, within upstreamTimeout, telling the window how far it has got, and keeps what it left
// to say: why GitHub couldn't be asked, or why a clone couldn't be fetched. It never fails:
// the read goes on with what the clones last fetched. Without an Upstream it does nothing.
func (s *Service) catchUp(ctx context.Context, roots localrepos.Roots, rules reporules.Rules, bases map[string]string) {
	if s.upstream == nil {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, upstreamTimeout)
	defer cancel()

	told := progress.New(s.events, progress.Every, func(phase event.ManifestsPhase, done, total int) event.Event {
		return event.ManifestsProgress{Phase: phase, Done: done, Total: total}
	})
	defer told.End()

	told.Start(event.ManifestsAskingGitHub, 0)

	clones, err := s.upstreamClones(ctx, roots, rules, bases)
	if err != nil || len(clones) == 0 {
		return // the read that follows finds the clones itself, and says why it can't
	}

	fetched := 0
	problems, err := s.upstream.CatchUp(ctx, clones, func(done, total int) {
		if done == 0 {
			told.Start(event.ManifestsFetchingClones, total)
		}

		told.Add(done - fetched)
		fetched = done
	})

	s.mu.Lock()
	defer s.mu.Unlock()

	if err != nil {
		s.logger.WarnContext(ctx, "couldn't ask GitHub where the clones' branches are; reading what they last fetched",
			"error", err)
		s.upstreamFailure = uierr.Message(err)

		return
	}

	s.upstreamFailure, s.upstreamAt = "", s.clock.Now()

	for _, c := range clones {
		key := paths.Resolved(c.Dir)
		s.setNote(key, upstreamNote{problem: problems[c.Dir], held: s.notes[key].held})
	}
}

// upstreamClones lists the clones in roots a read of the page lists, those whose origin is
// on GitHub and whose repository isn't muted, each with its base branch, scanParallel at a
// time.
func (s *Service) upstreamClones(
	ctx context.Context, roots localrepos.Roots, rules reporules.Rules, bases map[string]string,
) ([]UpstreamClone, error) {
	dirs, err := s.clones.Dirs(ctx, roots)
	if err != nil {
		return nil, fmt.Errorf("list the clones to bring up to date: %w", err)
	}

	found := make([]candidate, len(dirs))
	outcomes := make([]dirOutcome, len(dirs))

	parallel(dirs, scanParallel, func(i int, dir string) {
		cloneCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
		defer cancel()

		found[i], outcomes[i] = s.candidateAt(cloneCtx, dir, rules, bases)
	})

	out := make([]UpstreamClone, 0, len(dirs))

	for i, c := range found {
		if outcomes[i] == outcomeRead {
			out = append(out, UpstreamClone{Dir: c.dir, Repo: c.name, Base: c.base})
		}
	}

	return out, nil
}

// standing fills row in with why the clone c couldn't be brought up to date the last time
// that was tried, and where its own branch stands against t, the branch of origin's it was
// read at (behindBy), with, for one that is behind, why it wasn't pulled after a merge.
func (s *Service) standing(ctx context.Context, c candidate, t tip, row *Clone) {
	n := s.noteFor(c.key)
	row.FetchError = n.problem

	if t.atHead || t.commit == "" {
		return
	}

	if row.Behind = s.behindBy(ctx, c.dir, t); row.Behind > 0 {
		row.Branch, row.HeldWhy = t.branch, n.held
	}
}

// behindBy counts the commits the clone at dir's checkout is behind t, when it is on t's
// branch and has no commit of its own, so a pull fast-forwards it; 0 otherwise. It costs one
// rev-parse for a clone that is level, and what can't be read counts as nothing to pull.
func (s *Service) behindBy(ctx context.Context, dir string, t tip) int {
	head, err := s.git.Head(ctx, dir)
	if err != nil || head == "" || head == t.commit {
		return 0
	}

	branch, err := s.git.CurrentBranch(ctx, dir)
	if err != nil || branch != t.branch {
		return 0
	}

	ancestor, err := s.git.IsAncestor(ctx, dir, head, t.commit)
	if err != nil || !ancestor {
		return 0
	}

	commits, err := s.git.CommitsBetween(ctx, dir, head, t.commit)
	if err != nil {
		return 0
	}

	return commits
}

// noteFor returns what the last try to bring the clone whose folder resolves to key up to
// date left to say.
func (s *Service) noteFor(key string) upstreamNote {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.notes[key]
}
