package inbox

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/store"
)

// A security advisory's fix merges, and its pull request with it, while the advisory still
// needs a release, its versions, and publishing. Until it is published or closed, the pull
// request keeps its card, in Yours, saying what is left (Item.Finish): the same stored item,
// so its snooze, dismissal, pin, and unread mark are any item's, and it counts among what
// needs the user, in the window, the menu bar, and an inbox at nil alike.
//
// Nothing but the snapshot lists it. The item stays out of the lists' flags, so no refresh
// reads it, no follower or push watch follows it, and no routine's search or fact holds it:
// its pull request is over, and GitHub deletes its repository as the advisory is published.
// What is left is the advisories' to say, through FinishSource.

// forkPattern is the LIKE pattern of the private forks' names, which repo.Name.Advisory then
// holds to exactly.
const forkPattern = "%-ghsa-%"

// FinishStep is what a security advisory whose fix merged waits on.
type FinishStep string

// The steps left after the merge, in order. FinishAccept is a report whose fix merged before
// anyone accepted it.
const (
	FinishAccept   FinishStep = "accept"
	FinishRelease  FinishStep = "release"
	FinishVersions FinishStep = "versions"
	FinishPublish  FinishStep = "publish"
)

// Says is the step as the user's next move, in the words the card and the menu bar show.
func (f FinishStep) Says() string {
	switch f {
	case FinishAccept:
		return "Accept the report"
	case FinishVersions:
		return "Set the versions"
	case FinishPublish:
		return "Publish the advisory"
	case FinishRelease:
	}

	return "Release the fix"
}

// Finish is what is left of the security advisory a merged pull request fixed.
type Finish struct {
	// Step is what it waits on, and Says that in words, as in "Release the fix".
	Step FinishStep `json:"step"`
	Says string     `json:"says"`

	// MergedAt is when the fix merged, as RFC 3339.
	MergedAt string `json:"mergedAt"`
}

// Finishing is what is left of an advisory, as its source knows it.
type Finishing struct {
	Step FinishStep

	// MergedAt is when its fix merged, and At when something last happened to it: the merge,
	// or the release after it.
	MergedAt time.Time
	At       time.Time

	// Open are the numbers of its private fork's pull requests known to be open.
	Open []int
}

// FinishSource says what is left of the security advisory of a private fork.
type FinishSource interface {
	// Finishing returns it as last known, with no request, and false when nothing is left:
	// the advisory is over, or its fix hasn't merged. merged is when the inbox saw a pull
	// request of the fork merge, zero for never.
	Finishing(ctx context.Context, fork repo.Name, merged time.Time) (Finishing, bool, error)
}

// AdvisoriesChanged says what is left of an advisory changed: the next snapshot is built
// again, and everyone who follows the inbox hears. It is a function, so the window, which
// binds s's methods, can't call it.
func AdvisoriesChanged(s *Service) {
	s.snapshots.empty()
	s.notify()
}

// ForkPulls returns the stored pull requests on forks, private forks of security advisories,
// of every account: the items whose cards outlast the merge, which the prune keeps.
func (s *Store) ForkPulls(ctx context.Context, forks []repo.Name) ([]int64, error) {
	out := []int64{}

	if len(forks) == 0 {
		return out, nil
	}

	rows, err := s.q.ListForkPulls(ctx, forkPattern)
	if err != nil {
		return nil, fmt.Errorf("read the pull requests of the private forks: %w", err)
	}

	for _, r := range rows {
		at := repo.Name{Owner: r.RepoOwner, Repo: r.RepoName}.Key()
		if slices.ContainsFunc(forks, func(f repo.Name) bool { return f.Key() == at }) {
			out = append(out, r.ID)
		}
	}

	return out, nil
}

// mergedFork is a private fork's pull requests, as the inbox stores them: the one whose card
// says what is left (the newest known merged, else the newest), and when the last of them
// merged, zero for not known.
type mergedFork struct {
	name   repo.Name
	id     int64
	known  bool
	merged time.Time
}

// take takes the pull request r of the fork, the newest first.
func (m *mergedFork) take(r queries.ListForkPullsRow) {
	merged := r.State == github.StateMerged
	if m.id == 0 || (merged && !m.known) {
		m.id, m.known = r.ID, merged
	}

	if !merged {
		return
	}

	// A read can say one merged without saying when: its last activity is no later.
	at := r.ItemUpdatedAt
	if r.ClosedAt != nil {
		at = *r.ClosedAt
	}

	m.merged = later(m.merged, at.UTC())
}

// withFinishing returns rows, the listed items of the account with accountID, with the pull
// request of each security advisory left to finish among them, once, in the lists' order, in
// place of any row of its private fork's: while GitHub's search trails the merge, one is
// still listed as it was. A fork with a pull request listed that is still open keeps its
// ordinary cards. What can't be read is logged, and leaves the rows as they are: the inbox
// never goes without its lists for a card.
func (s *Service) withFinishing(ctx context.Context, accountID int64, rows []itemRow) []itemRow {
	if s.finishing == nil {
		return rows
	}

	left, err := s.finishingRows(ctx, accountID, rows)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(ctx, "could not read the advisories left to finish", "error", err)
		}

		return rows
	}

	if len(left) == 0 {
		return rows
	}

	over := make(map[string]bool, len(left))
	for _, r := range left {
		over[r.repoName().Key()] = true
	}

	out := slices.DeleteFunc(slices.Clone(rows), func(r itemRow) bool { return over[r.repoName().Key()] })
	out = append(out, left...)

	slices.SortStableFunc(out, listOrder)

	return out
}

// finishingRows reads the pull request of each advisory left to finish that isn't listed
// still open among rows.
func (s *Service) finishingRows(ctx context.Context, accountID int64, rows []itemRow) ([]itemRow, error) {
	left, err := s.leftToFinish(ctx, accountID, rows)
	if err != nil || len(left) == 0 {
		return nil, err
	}

	stored, err := s.q.ListItemsByID(ctx, queries.ListItemsByIDParams{
		AccountID: accountID, Ids: slices.Collect(maps.Keys(left)),
	})
	if err != nil {
		return nil, fmt.Errorf("read the items: %w", err)
	}

	return store.ConvertRows(stored, func(r queries.ListItemsByIDRow) (itemRow, error) {
		row, rowErr := itemRowOf(queries.ListItemsRow(r))

		return row.finishing(left[row.ID]), rowErr
	})
}

// leftToFinish is what is left of each advisory finishingRows reads, by the item whose card
// says it.
func (s *Service) leftToFinish(ctx context.Context, accountID int64, rows []itemRow) (map[int64]Finishing, error) {
	forks, err := s.mergedForks(ctx, accountID)
	if err != nil {
		return nil, err
	}

	left := map[int64]Finishing{}

	for _, m := range forks {
		f, ok, readErr := s.finishing.Finishing(ctx, m.name, m.merged)
		if readErr != nil {
			return nil, readErr
		}

		if ok && !listedOpen(rows, m.name, f.Open) {
			left[m.id] = f
		}
	}

	return left, nil
}

// mergedForks returns the private forks the account with accountID has a stored pull request
// on, by name.
func (s *Service) mergedForks(ctx context.Context, accountID int64) ([]*mergedFork, error) {
	stored, err := s.q.ListForkPulls(ctx, forkPattern)
	if err != nil {
		return nil, fmt.Errorf("read the pull requests of the private forks: %w", err)
	}

	var out []*mergedFork

	for _, r := range stored {
		name := repo.Name{Owner: r.RepoOwner, Repo: r.RepoName}
		if _, _, fork := name.Advisory(); !fork || r.AccountID != accountID {
			continue
		}

		if len(out) == 0 || out[len(out)-1].name.Key() != name.Key() {
			out = append(out, &mergedFork{name: name})
		}

		out[len(out)-1].take(r)
	}

	return out, nil
}

// listedOpen reports whether rows list one of the pull requests of fork numbered open.
func listedOpen(rows []itemRow, fork repo.Name, open []int) bool {
	return slices.ContainsFunc(rows, func(r itemRow) bool {
		return r.repoName().Key() == fork.Key() && slices.Contains(open, r.Number)
	})
}

// repoName is the row's repository.
func (r *itemRow) repoName() repo.Name {
	return repo.Name{Owner: r.RepoOwner, Repo: r.RepoName}
}

// finishing is the row as the card of what is left of its advisory, f: in no list for a
// reason of its own, with no review asked, last active when something last happened to the
// advisory, and at the advisory's address, since the pull request's goes with its fork.
func (r *itemRow) finishing(f Finishing) itemRow {
	out := *r
	out.Finishing = &f
	out.ReasonReviewRequested, out.ReasonAuthored, out.ReasonAssigned, out.ReasonPushed = false, false, false, false
	out.ReviewRequestedAt = nil
	out.ItemUpdatedAt = later(out.ItemUpdatedAt, f.At)

	if parent, ghsa, ok := r.repoName().Advisory(); ok {
		out.URL = github.AdvisoryURL(parent, ghsa)
	}

	return out
}

// finish is what the row's card says is left of its advisory, nil for any other row.
func (r *itemRow) finish() *Finish {
	if r.Finishing == nil {
		return nil
	}

	return &Finish{Step: r.Finishing.Step, Says: r.Finishing.Step.Says(), MergedAt: clock.Format(r.Finishing.MergedAt)}
}

// ruledRepo is the repository whose rule, pinned or muted, the row takes: the public one for
// what is left of an advisory, since its private fork is over, and otherwise its own.
func (r *itemRow) ruledRepo() repo.Name {
	name := r.repoName()

	if parent, _, ok := name.Advisory(); ok && r.Finishing != nil {
		return parent
	}

	return name
}

// listOrder is ListItems' order: the pinned rows first, the most recently pinned first, then
// the rest by newest activity.
func listOrder(a, b itemRow) int {
	switch {
	case a.PinnedAt != nil && b.PinnedAt == nil:
		return -1
	case a.PinnedAt == nil && b.PinnedAt != nil:
		return 1
	case a.PinnedAt != nil && !a.PinnedAt.Equal(*b.PinnedAt):
		return b.PinnedAt.Compare(*a.PinnedAt)
	}

	return cmp.Or(b.ItemUpdatedAt.Compare(a.ItemUpdatedAt), cmp.Compare(b.ID, a.ID))
}
