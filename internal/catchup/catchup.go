// Package catchup brings the user's clones up to date with GitHub, so what the app reads of
// them, the Deps page most of all, isn't what they happened to fetch last.
//
// It does so twice. Once the app sees a pull request merge, on the user's click or by a
// read that finds it merged, the Service, a desktop worker, fetches the branch it merged
// into in every clone of that repository; and while Settings → Worktrees → Pull after
// merging is on, a clone that is on that branch is pulled instead, fast-forward only, as the
// user would after a merge, unless something there is in the way (Puller). And when the user
// has Deps read the clones again, CatchUp asks GitHub where every clone's branches are, in
// one query, and fetches only the clones that are behind.
//
// A fetch moves the clone's own copy of that one branch of origin's
// (refs/remotes/origin/<branch>), never a local branch or the checkout. The package runs no
// git that changes a clone itself: it fetches through its Fetcher (the worktrees' one
// guarded fetch) and pulls through its Puller (Repo scripts' one guarded pull), each under
// the clone's lock, and stores nothing.
package catchup

import (
	"context"
	"errors"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
)

// The Service's pace.
const (
	// Settle is how long after a merge is heard of its clones are brought up to date, so
	// merges made one after another into one branch share a fetch.
	Settle = 2 * time.Second

	// Recent is how long a merge is remembered, so one heard of again, as by the read that
	// finds merged what the user just merged, brings nothing up to date twice.
	Recent = time.Hour

	// originParallel is how many clones' origins, or branches, are read at once, and
	// fetchParallel how many clones are fetched at once.
	originParallel = 8
	fetchParallel  = 6
)

// retryAfter are the waits before each further try at the clones a merge's fetch failed in,
// as when the network was down or a run was using the clone; after the last, the clone's
// row says why until the user reads the clones again.
func retryAfter() []time.Duration {
	return []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}
}

// ErrElsewhere is a Puller's answer for a clone that isn't on the branch merged into, which
// has nothing to pull: only its copy of origin's branch is fetched.
var ErrElsewhere = errors.New("the clone is on another branch")

// Merge is a pull request the app saw merge: its repository, its number, and the branch it
// merged into, "" when that isn't known, which stands for the default branch.
type Merge struct {
	Repo   repo.Name
	Number int
	Base   string
}

// Clone is a clone CatchUp brings up to date: its absolute folder, its repository, and a
// branch brought up to date beside the default one, "" for none.
type Clone struct {
	Dir  string
	Repo repo.Name
	Base string
}

// Ask is a repository whose default branch GitHub is asked about, and Branch another of its
// branches, "" for none.
type Ask struct {
	Repo   repo.Name
	Branch string
}

// Heads is where a repository's branches are on GitHub: its default branch and that one's
// newest commit, and the newest commit of the branch asked about, "" when it has none.
type Heads struct {
	Default    string
	DefaultOID string
	BranchOID  string
}

// Result is what came of bringing one clone up to date after a merge: its absolute folder;
// why it couldn't be fetched, "" when it was; and why its branch wasn't pulled, "" when it
// was, or there was nothing to pull.
type Result struct {
	Dir     string
	Problem string
	Held    string
}

// Clones lists the folders of the user's clones, in the clone root and the other
// repository locations, reading no git. Core implements it over the settings.
type Clones interface {
	CloneDirs(ctx context.Context) ([]string, error)
}

// Origins reads which GitHub repository the origin of the clone at dir points at, and
// whether it is one. Core implements it with localrepos.Inspect.
type Origins interface {
	Origin(ctx context.Context, dir string) (repo.Name, bool, error)
}

// DefaultBranches reads the default branch the app last stored for a repository, "" when it
// stored none. Core adapts the inbox's store.
type DefaultBranches interface {
	DefaultBranch(ctx context.Context, name repo.Name) (string, error)
}

// Git reads, from the clone alone, the default branch origin last named and the commit
// origin's branch was at when last fetched. *gitread.Git implements it.
type Git interface {
	OriginHead(ctx context.Context, dir string) (string, error)
	TrackingCommit(ctx context.Context, dir, branch string) (string, error)
}

// Fetcher fetches origin's branch into the clone's own copy of it, under the clone's lock,
// its error worded for the user. worktrees.Fetcher implements it.
type Fetcher interface {
	Fetch(ctx context.Context, dir, branch string) error
}

// Puller pulls origin's branch into the clone at dir, fast-forward only, after the pull
// request number merged into it, when the clone is on it (ErrElsewhere otherwise) and
// nothing there is in the way, and returns once the pull has ended. Any other error is why
// it wasn't pulled, worded for the user. Core adapts Repo scripts' pull.
type Puller interface {
	Pull(ctx context.Context, dir, branch string, number int) error
}

// Switch reads whether a clone is pulled after a merge. The settings service implements it.
type Switch interface {
	PullAfterMerge(ctx context.Context) (bool, error)
}

// GitHub says where repositories' branches are now, in one query for all of them, by
// repo.Name.Key, leaving out a repository it can't find or won't show the user. Core adapts
// the GitHub client.
type GitHub interface {
	BranchHeads(ctx context.Context, asks []Ask) (map[string]Heads, error)
}

// Listener hears what came of the clones a merge had brought up to date, each time one was
// tried. It must return promptly. Core tells the Deps page, Repo scripts, and the window.
type Listener interface {
	CaughtUp(results []Result)
}
