package forkclones

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/clonelock"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var (
	// ErrNotAFork is why a picked folder stays: it is no clone of an advisory's private fork
	// the repository locations hold.
	ErrNotAFork = errors.New("not a clone of a security advisory's private fork")

	// ErrHeldBack is why a picked clone stays: it may not go now, or would take more with it
	// than the user was shown.
	ErrHeldBack = errors.New("the clone is held back")
)

// Remove moves the clones picked to the Trash, one at a time, each with its worktrees, and
// says what became of each. Each is found and judged again first, holding the clone's lock:
// one that may not go now stays, and so does one that would take more with it than the user
// was shown (Pick.Accepted).
func (s *Service) Remove(ctx context.Context, picks []Pick) ([]Result, error) {
	list, err := s.find(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Result, 0, len(picks))

	for _, p := range picks {
		if err = ctx.Err(); err != nil {
			return out, err
		}

		res := Result{Path: p.Path, DisplayPath: paths.Tilde(p.Path, s.cfg.Home)}

		if err = s.remove(ctx, list, p); err != nil {
			res.Reason = uierr.Message(err)
		} else {
			res.Removed = true
		}

		out = append(out, res)
	}

	return out, nil
}

// remove moves the clone p names, one of list, to the Trash, or returns why it stays.
func (s *Service) remove(ctx context.Context, list []found, p Pick) error {
	at := slices.IndexFunc(list, func(f found) bool { return f.path == p.Path })
	if at < 0 {
		return uierr.New("It isn't a clone of a security advisory's private fork any more.",
			fmt.Errorf("%w: %s", ErrNotAFork, p.Path))
	}

	f := list[at]

	release, held, ok := s.cfg.Locks.TryLock(f.path, clonelock.Holder{Kind: clonelock.KindWorktree, Repo: f.fork.String()})
	if !ok {
		return uierr.New(held.Sentence(), &clonelock.BusyError{Holder: held})
	}

	defer release()

	j, err := s.judge(ctx, f, true)
	if err != nil {
		return err
	}

	if err = mayGo(j.clone, p); err != nil {
		return err
	}

	return s.trash(ctx, f, j.folders)
}

// mayGo returns why c stays: it is held back, or would take something with it that p's
// user wasn't shown.
func mayGo(c Clone, p Pick) error {
	if c.Blocked != "" {
		return uierr.New(c.Blocked, fmt.Errorf("%w: %s", ErrHeldBack, c.Fork))
	}

	for _, lost := range c.Loses {
		if !slices.Contains(p.Accepted, lost) {
			return uierr.New("It holds more than it did when you looked: "+lost+".",
				fmt.Errorf("%w: %s: %s", ErrHeldBack, c.Fork, lost))
		}
	}

	return nil
}

// trash moves folders, the clone f's own last, to the Trash, then takes away the folder the app
// made for the clone's worktrees, once it is empty: cleaning up after the merge often took
// them already, and leaves it.
func (s *Service) trash(ctx context.Context, f found, folders []string) error {
	for _, dir := range folders {
		if err := s.cfg.Trash(ctx, dir, paths.Tilde(dir, s.cfg.Home)); err != nil {
			return err
		}
	}

	// Removing a folder that isn't empty fails, and changes nothing. A link is the user's.
	if own := appWorktrees(f.path); !isLink(own) {
		_ = os.Remove(own)
	}

	return nil
}

// appWorktrees is the folder the app makes the worktrees of the clone at path in
// (internal/worktrees): beside the clone, .<slug>/worktrees/<clone>.
func appWorktrees(path string) string {
	return filepath.Join(filepath.Dir(path), "."+brand.Slug, "worktrees", filepath.Base(path))
}
