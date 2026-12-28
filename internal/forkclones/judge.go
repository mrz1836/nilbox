package forkclones

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

const (
	// maxAsked is the most commits of one clone GitHub is asked about: the branches of a
	// private fork are few. Past it, the rest count as never merged.
	maxAsked = 20

	// maxNamed is the most branches a phrase names before it counts the rest.
	maxNamed = 3

	// sizeWithin is how long measuring a clone may take before its size goes unsaid.
	sizeWithin = 2 * time.Second
)

// errNotAsked matches a notAskedError.
var errNotAsked = errors.New("GitHub couldn't say what merged")

// notAskedError is GitHub failing to say whether a commit merged, which is no failure of
// git's.
type notAskedError struct{ err error }

// Error is GitHub's own failure.
func (e *notAskedError) Error() string { return e.err.Error() }

// Unwrap returns it.
func (e *notAskedError) Unwrap() error { return e.err }

// Is reports whether target is errNotAsked.
func (e *notAskedError) Is(target error) bool { return target == errNotAsked }

// judged is a clone as judge found it, with every folder that goes with it, the clone's own
// last, so a removal that fails partway leaves the clone.
type judged struct {
	clone   Clone
	folders []string
}

// judge works out whether the clone f may go now, and what would go with it that is nowhere
// else. Something that can't be read is a reason to stay, never a guess: only ctx ending is
// an error. holding reports that the caller holds the clone's lock, as a removal does;
// without it, a job that does holds the clone back.
func (s *Service) judge(ctx context.Context, f found, holding bool) (judged, error) {
	j := judged{clone: s.cloneOf(f), folders: []string{f.path}}

	st, err := s.cfg.Advisories.Standing(ctx, f.fork, true)
	if ctx.Err() != nil {
		return judged{}, ctx.Err()
	}

	if err != nil {
		j.clone.Blocked = "Its advisory couldn't be read: " + uierr.Message(err)

		return j, nil
	}

	j.clone.State, j.clone.Over = st.State, st.Over

	switch {
	case st.Problem != "":
		j.clone.Blocked = st.Problem
	case !st.Over:
		j.clone.Blocked = "Its advisory isn't over yet: publish or close it first."
	case isLink(f.path):
		j.clone.Blocked = "It's a link to a folder elsewhere. Remove it in Finder."
	}

	if j.clone.Blocked != "" {
		return j, nil
	}

	if held, busy := s.cfg.Locks.Holder(f.path); busy && !holding {
		j.clone.Blocked = held.Sentence()

		return j, nil
	}

	return s.look(ctx, f, st, j)
}

// look reads the clone itself, once its advisory lets it go: its worktrees, what runs in
// them, and what they hold.
func (s *Service) look(ctx context.Context, f found, st Standing, j judged) (judged, error) {
	all, err := s.cfg.Git.Worktrees(ctx, f.path)
	if err != nil {
		return s.unread(ctx, j, err)
	}

	linked := slices.DeleteFunc(slices.Clone(all), func(dir string) bool {
		_, statErr := os.Lstat(dir)

		return paths.Same(dir, f.path) || statErr != nil // its own, and one whose folder is gone
	})
	dirs := append([]string{f.path}, linked...)

	j.clone.Worktrees = len(linked)
	j.folders = append(outside(linked, f.path), f.path)

	if j.clone.Blocked = s.running(ctx, dirs); j.clone.Blocked != "" {
		return j, nil
	}

	if j.clone.Loses, err = s.loses(ctx, f, st, dirs); err != nil {
		return s.unread(ctx, j, err)
	}

	return j, nil
}

// unread is j held back by err, what git or GitHub failed with as the clone was read; ctx
// ending is its error instead.
func (s *Service) unread(ctx context.Context, j judged, err error) (judged, error) {
	if ctx.Err() != nil {
		return judged{}, ctx.Err()
	}

	j.clone.Loses = []string{}
	j.clone.Blocked = "git couldn't read it: " + uierr.Message(err)

	if errors.Is(err, errNotAsked) {
		j.clone.Blocked = "GitHub couldn't say what merged: " + uierr.Message(errors.Unwrap(err))
	}

	return j, nil
}

// loses says what would go with the clone f that is nowhere else, each a phrase. dirs are
// the folders it is checked out in, its own first.
func (s *Service) loses(ctx context.Context, f found, st Standing, dirs []string) ([]string, error) {
	out := []string{}

	for _, dir := range dirs {
		changes, err := s.cfg.Git.Changes(ctx, dir)
		if err != nil {
			return nil, err
		}

		if n := len(changes); n > 0 {
			out = append(out, textutil.Counted(n, "uncommitted file", "uncommitted files")+" in "+paths.Tilde(dir, s.cfg.Home))
		}
	}

	tips, err := s.cfg.Git.Tips(ctx, f.path)
	if err != nil {
		return nil, err
	}

	if tips.Stashed {
		out = append(out, "changes set aside in git's stash")
	}

	commits, err := s.commits(ctx, tips, dirs)
	if err != nil {
		return nil, err
	}

	unmerged, err := s.unmerged(ctx, f, st, commits)
	if err != nil {
		return nil, err
	}

	if len(unmerged) > 0 {
		out = append(out, "commits that never reached "+f.parent.String()+", on "+named(unmerged))
	}

	return out, nil
}

// running says that programs work in one of dirs, or can't be listed, or "".
func (s *Service) running(ctx context.Context, dirs []string) string {
	list, err := s.cfg.Procs.Processes(ctx)
	if err != nil {
		return "The app can't tell whether anything is running in it."
	}

	located := procs.Locate(list)
	names := []string{}

	for _, dir := range dirs {
		for _, p := range located.Within(dir) {
			if !slices.Contains(names, p.Command) {
				names = append(names, p.Command)
			}
		}
	}

	if len(names) == 0 {
		return ""
	}

	return "Something is running in it: " + named(names) + "."
}

// commits are the commits the clone holds, each with what holds it: the branches tips names,
// and the detached HEAD of a folder of dirs.
func (s *Service) commits(ctx context.Context, tips gitread.Tips, dirs []string) (map[string][]string, error) {
	out := map[string][]string{}
	for ref, oid := range tips.Branches {
		out[oid] = append(out[oid], branchName(ref))
	}

	for _, dir := range dirs {
		head, err := s.cfg.Git.Head(ctx, dir)
		if err != nil {
			return nil, err
		}

		if _, known := out[head]; !known {
			out[head] = []string{"a detached worktree"}
		}
	}

	return out, nil
}

// unmerged names what holds the commits of the clone f, by commit, that neither merged with
// one of its fork's pull requests (Standing.Merged, which a squash leaves out of the public
// branch) nor are on the public repository's default branch. Each commit is asked about once.
func (s *Service) unmerged(ctx context.Context, f found, st Standing, commits map[string][]string) ([]string, error) {
	left := make([]string, 0, len(commits))

	for oid := range commits {
		if !s.mergedWith(ctx, f.path, oid, st.Merged) {
			left = append(left, oid)
		}
	}

	slices.Sort(left)

	asked := left[:min(len(left), maxAsked)]

	var out []string

	for _, oid := range left[len(asked):] {
		out = append(out, commits[oid]...)
	}

	for _, oid := range asked {
		landed, err := s.cfg.Public.Landed(ctx, f.parent, oid)
		if err != nil {
			return nil, &notAskedError{err: err}
		}

		if !landed {
			out = append(out, commits[oid]...)
		}
	}

	slices.Sort(out)

	return slices.Compact(out), nil
}

// mergedWith reports that oid is one of the heads that merged, or in the history of one the
// clone has.
func (s *Service) mergedWith(ctx context.Context, dir, oid string, heads []string) bool {
	return slices.ContainsFunc(heads, func(head string) bool {
		if strings.EqualFold(head, oid) {
			return true
		}

		in, err := s.cfg.Git.IsAncestor(ctx, dir, oid, head)

		return err == nil && in
	})
}

// outside are the folders of dirs that aren't inside dir, which go to the Trash on their own.
func outside(dirs []string, dir string) []string {
	inside := paths.Resolved(dir) + string(filepath.Separator)

	return slices.DeleteFunc(slices.Clone(dirs), func(d string) bool {
		return strings.HasPrefix(paths.Resolved(d)+string(filepath.Separator), inside)
	})
}

// branchName is a branch's ref as the user knows it.
func branchName(ref string) string {
	for _, prefix := range []string{"refs/heads/", "refs/remotes/origin/", "refs/remotes/"} {
		if name, ok := strings.CutPrefix(ref, prefix); ok {
			return name
		}
	}

	return ref
}

// named lists names, the first maxNamed and how many more.
func named(names []string) string {
	if len(names) <= maxNamed {
		return strings.Join(names, ", ")
	}

	return strings.Join(names[:maxNamed], ", ") + ", and " +
		textutil.Counted(len(names)-maxNamed, "other", "others")
}

// isLink reports that path is a link: Finder would trash what it points to.
func isLink(path string) bool {
	info, err := os.Lstat(path)

	return err != nil || info.Mode()&fs.ModeSymlink != 0
}

// sizeOf is how much disk folders take, or 0 when it can't be told within sizeWithin.
func (s *Service) sizeOf(ctx context.Context, folders []string) int64 {
	ctx, cancel := context.WithTimeout(ctx, sizeWithin)
	defer cancel()

	var total int64

	for _, dir := range folders {
		size, err := folderSize(ctx, dir)
		if err != nil {
			return 0
		}

		total += size
	}

	return total
}

// folderSize is how much disk the files in dir take, until ctx ends.
func folderSize(ctx context.Context, dir string) (int64, error) {
	var total int64

	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || ctx.Err() != nil {
			return errors.Join(ctx.Err(), walkErr)
		}

		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}

		return nil
	})

	return total, err
}
