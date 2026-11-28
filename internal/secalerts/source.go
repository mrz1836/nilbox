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
)

// A Service reads the alerts from a source and keeps them in it: GitHub and the user's
// repositories, and the database, as its Config gives them. A build from source can stand
// another source in for that one (StandIn), as its inspector's sample alerts do, with a
// database of its own, so nothing it reads or keeps ever mixes into the user's: the
// user's tables are left exactly as they were, and putting the Config's own back tells
// nothing of what the other held, neither a closure nor a banner. The tab's order and
// the settings are the user's whichever source is in.

// ErrNoSource is returned for a source standing in without a database or a GitHub.
var ErrNoSource = errors.New("a source of alerts needs a database and a GitHub")

// source is what a Service reads and keeps the alerts in.
type source struct {
	db       *sql.DB
	q        *queries.Queries
	gh       GitHub
	repos    Repos
	budget   Budget
	items    Items
	sessions Sessions
	routines Routines
	notices  Notices
}

// use has s read and keep the alerts in src from now on. The caller holds s.swap to write,
// or is NewService.
func (s *Service) use(src source) {
	s.db, s.q, s.gh, s.repos, s.budget = src.db, src.q, src.gh, src.repos, src.budget
	s.items, s.sessions, s.routines, s.notices = src.items, src.sessions, src.routines, src.notices
}

// Source is a source of alerts to stand in for a Service's own (StandIn): a database of
// its own, migrated as the app's is, and what reads GitHub, the repositories, and what is
// happening about each alert, as Config names them. Repos is required too. Nothing it
// finds is told through the notifications, so no banner or entry in the history ever
// names one of its alerts.
type Source struct {
	Pool     *sql.DB
	GitHub   GitHub
	Repos    Repos
	Items    Items
	Sessions Sessions
	Routines Routines
	Budget   Budget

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
// or closed. It reads nothing from either source: a sweep reads the new one when it is
// next due, or at once on Check now.
func StandIn(ctx context.Context, s *Service, src *Source) error {
	next := s.base

	if src != nil {
		if src.Pool == nil || src.GitHub == nil || src.Repos == nil {
			return ErrNoSource
		}

		next = source{
			db: src.Pool, q: queries.New(src.Pool), gh: src.GitHub, repos: src.Repos, budget: src.Budget,
			items: src.Items, sessions: src.Sessions, routines: src.Routines,
		}

		if err := addFixes(ctx, next.q, src.Pool, src.Fixes); err != nil {
			return err
		}
	}

	s.swap.Lock()
	defer s.swap.Unlock()

	s.use(next)

	s.mu.Lock()
	s.swept, s.sweepErr, s.heldUntil = time.Time{}, nil, time.Time{}
	s.related = map[pullKey]relatedPull{}
	s.mu.Unlock()

	s.tell(ctx, tally{})

	return nil
}

// addFixes records fixes through q, on db, in one transaction.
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
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("record the fixes: %w", err)
	}

	return nil
}
