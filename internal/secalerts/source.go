package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A Service reads the alerts from a source and keeps them in it: GitHub and the user's
// repositories, and the database, as its Config gives them. A build from source can stand
// another source in for that one (StandIn), as its inspector's sample alerts do, with a
// database of its own, so nothing it reads or keeps ever mixes into the user's: the
// user's tables are left exactly as they were, and putting the Config's own back tells
// nothing of what the other held, neither a closure nor a banner. The tab's order and
// the settings are the user's whichever source is in. While one stands in, the view says
// so (View.Samples), so the window offers nothing that would act on its repositories, and
// a clone asked for anyway is refused (MayClone); the merges the inbox reports are kept
// for the Config's own source, which hears them once it is back.

// ErrNoSource is returned for a source standing in without a database or a GitHub.
var ErrNoSource = errors.New("a source of alerts needs a database and a GitHub")

// source is what a Service reads and keeps the alerts in.
type source struct {
	db        *sql.DB
	q         *queries.Queries
	gh        GitHub
	repos     Repos
	budget    Budget
	items     Items
	sessions  Sessions
	routines  Routines
	notices   Notices
	manifests Manifests

	// sample reports a source standing in for the Config's own.
	sample bool
}

// use has s read and keep the alerts in src from now on, every view and chip built from
// another source forgotten, and none a build begun before kept (cache.go). The caller holds
// s.swap to write, or is NewService.
func (s *Service) use(src source) {
	s.db, s.q, s.gh, s.repos, s.budget = src.db, src.q, src.gh, src.repos, src.budget
	s.items, s.sessions, s.routines, s.notices, s.sample = src.items, src.sessions, src.routines, src.notices, src.sample
	s.manifests = src.manifests

	s.mu.Lock()
	s.gen++
	s.mu.Unlock()

	s.views.reset()
	s.chips.reset()
}

// Source is a source of alerts to stand in for a Service's own (StandIn): a database of
// its own, migrated as the app's is, and what reads GitHub, the repositories, what is
// happening about each alert, and the clones' Go requirements, as Config names them. Repos
// is required too. Nothing it finds is told through the notifications, so no banner or
// entry in the history ever names one of its alerts.
type Source struct {
	Pool      *sql.DB
	GitHub    GitHub
	Repos     Repos
	Items     Items
	Sessions  Sessions
	Routines  Routines
	Budget    Budget
	Manifests Manifests

	// Fixes are fixes launched for its cards, recorded in Pool as it stands in, as a
	// launch records its own.
	Fixes []Fix
}

// Fix is a fix launched for a card on a repository: its kind and group (the advisory's
// GHSA ID, the tool and rule, or the secret's type), for a secret the alert's number, its
// task branch, the worktree the launch made (an absolute folder, which the rows find its
// session by), and when it launched.
type Fix struct {
	Kind       Kind
	Group      string
	Repo       repo.Name
	Alert      int
	Branch     string
	Worktree   string
	LaunchedAt time.Time
}

// StandIn has s read the alerts from src, and keep them in its database, in place of its
// own, from the moment the sweep running and every other call under way end; nil puts the
// Config's own back. The fixes src names are recorded in its database first. What s holds
// of the source it leaves (the last sweep's time and error, and what its views related) is
// forgotten, and the window and the menu bar are told the tab changed, with nothing found
// or closed. It reads nothing from either source: a sweep reads src when it is next due,
// or at once on Check now. Putting the Config's own back while the switch is on asks for
// the sweep the switch asks for as it turns on, so the user's own alerts are read again at
// once, and hands the Sweeper the merges the inbox reported meanwhile. With ctx done, as
// the app quits, it only swaps the source back: it tells nothing and asks for no sweep.
func StandIn(ctx context.Context, s *Service, src *Source) error {
	next, err := s.sourceOf(ctx, src)
	if err != nil {
		return err
	}

	quitting := ctx.Err() != nil

	s.swapTo(ctx, next, src == nil && !quitting, quitting)()

	return nil
}

// sourceOf is the source src stands in with, the fixes it names recorded in its database
// first, or, for nil, the Config's own.
func (s *Service) sourceOf(ctx context.Context, src *Source) (source, error) {
	if src == nil {
		return s.base, nil
	}

	if src.Pool == nil || src.GitHub == nil || src.Repos == nil {
		return source{}, ErrNoSource
	}

	next := source{
		db: src.Pool, q: queries.New(src.Pool), gh: src.GitHub, repos: src.Repos, budget: src.Budget,
		items: src.Items, sessions: src.Sessions, routines: src.Routines, manifests: src.Manifests, sample: true,
	}

	if err := addFixes(ctx, next.q, src.Pool, src.Fixes); err != nil {
		return source{}, err
	}

	return next, nil
}

// swapTo has s read and keep the alerts in next once every call under way ends, forgetting
// what it held of the source it leaves, and tells the window, unless the app quits
// (quitting). It returns what follows once the swap is done (forget): for the Config's own
// coming back (back), the switch's sweep asked for and the merges kept for it handed on.
func (s *Service) swapTo(ctx context.Context, next source, back, quitting bool) func() {
	s.swap.Lock()
	defer s.swap.Unlock()

	s.use(next)
	after := s.forget(back)

	if !quitting {
		s.tell(ctx, tally{})
	}

	return after
}

// forget forgets what s held of the source it leaves (the last sweep's time and error, what
// its views related, and the clones' Go requirements it read). As the Config's own comes
// back (back), it asks for the sweep the
// switch asks for as it turns on, while the switch is on, and takes the merges kept for it,
// returning what wakes the timed sweep and hands them to the Sweeper, to run once s's
// source is unlocked.
func (s *Service) forget(back bool) func() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.swept, s.sweepErr, s.heldUntil = time.Time{}, nil, time.Time{}
	s.related, s.radius, s.atWork = map[pullKey]relatedPull{}, nil, map[int64]bool{}
	s.gen++

	if !back {
		return func() {}
	}

	rearm := s.on
	s.pending = s.pending || rearm

	held, wake, merged := s.held, s.onStandIn, s.onMerged
	s.held = nil

	return func() {
		if rearm && wake != nil {
			wake()
		}

		if len(held) > 0 && merged != nil {
			merged(held)
		}
	}
}

// MayClone refuses a clone the Security tab asks for while a source stands in for s's own
// (StandIn), whose repositories are samples, never the user's to clone. It is a function,
// not a bound method, so the window never reaches it: core asks it for the launcher.
func MayClone(s *Service) error {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if s.sample {
		return uierr.New("Clone it is off on sample alerts: their repositories are samples, not yours.", ErrSampleRepository)
	}

	return nil
}

// outside returns the merges among pulls, which the inbox reported, for the Sweeper to
// follow now, keeping them all instead for the Config's own source while another stands in
// for it: its tables are the ones those merges belong in.
func (s *Service) outside(pulls []MergedPull) []MergedPull {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if !s.sample {
		return pulls
	}

	s.mu.Lock()
	s.held = append(s.held, pulls...)
	s.mu.Unlock()

	return nil
}

// addFixes records fixes through q, on db, in one transaction. A batch's claims on a
// branch a fix of a card replaces there go with it: such a fix claims nothing.
func addFixes(ctx context.Context, q *queries.Queries, db *sql.DB, fixes []Fix) error {
	if len(fixes) == 0 {
		return nil
	}

	err := store.InTx(ctx, db, func(tx *sql.Tx) error {
		in := q.WithTx(tx)

		for _, f := range fixes {
			err := in.AddFix(ctx, queries.AddFixParams{
				Kind: string(f.Kind), GroupKey: f.Group, RepoOwner: f.Repo.Owner, RepoName: f.Repo.Repo,
				AlertNumber: int64(f.Alert), TaskBranch: f.Branch, Worktree: f.Worktree,
				LaunchedAt: f.LaunchedAt.UTC().Truncate(time.Microsecond),
			})
			if err != nil {
				return fmt.Errorf("record the fix on %s: %w", f.Repo, err)
			}

			err = in.ForgetCardFixClaims(ctx, queries.ForgetCardFixClaimsParams{
				RepoOwner: f.Repo.Owner, RepoName: f.Repo.Repo, TaskBranch: f.Branch,
			})
			if err != nil {
				return fmt.Errorf("record the fix on %s: %w", f.Repo, err)
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("record the fixes: %w", err)
	}

	return nil
}
