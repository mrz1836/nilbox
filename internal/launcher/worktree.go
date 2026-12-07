package launcher

import (
	"context"
	"errors"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
)

var (
	// ErrNoWorktrees is returned for a worktree launch when the Service has no
	// WorktreeMaker.
	ErrNoWorktrees = errors.New("worktrees are not available")

	// ErrStartUnfetched is what a WorktreeMaker's error wraps when the branch a new
	// worktree was to start from couldn't be fetched, and no copy of it was fetched before.
	ErrStartUnfetched = errors.New("the branch the worktree starts from couldn't be fetched")
)

// WorktreeAction is what a launch does to give its item a worktree.
type WorktreeAction string

// What a launch does to give its item a worktree.
const (
	// WorktreeResume reuses the item's worktree.
	WorktreeResume WorktreeAction = "resume"

	// WorktreeAdopt takes over a worktree found on the item's branch somewhere else,
	// such as one Claude Code made under the clone's .claude/worktrees.
	WorktreeAdopt WorktreeAction = "adopt"

	// WorktreeAttach makes a worktree on the item's branch left from an earlier one.
	WorktreeAttach WorktreeAction = "attach"

	// WorktreeCreate fetches the pull request's head, or the default branch for an
	// issue, and makes a worktree from it.
	WorktreeCreate WorktreeAction = "create"
)

// WorktreeRequest asks for an item's worktree in a clone.
type WorktreeRequest struct {
	// Clone is the clone's absolute directory, and Remote its remote for the item's
	// repository.
	Clone  string
	Remote string

	// Owner and Name are the item's repository.
	Owner string
	Name  string

	// Kind and Number are the item.
	Kind   item.Kind
	Number int

	// DefaultBranch is the branch an issue's or a task's new worktree starts from: the
	// repository's base branch when its launch defaults set one, else its default branch
	// as GitHub reported it, or "". A pull request's is GitHub's default branch, which its
	// worktree, made from its head, doesn't start from.
	DefaultBranch string

	// Base is the branch a pull request merges into, as the last refresh read it, or "".
	// The maker fetches it, so the worktree has it fresh to rebase onto or compare with.
	Base string

	// Head is the pull request's head commit whose files the launch checked, or "". A
	// worktree made for the pull request must start there; the maker refuses otherwise.
	Head string

	// Task asks, for a repository's launch, for a new worktree of its own in place of an
	// item's: its base name, as deps-20261121, which the maker takes, or the first free
	// name past it, every time. Kind, Number, Base, and Head are zero then.
	Task string

	// Taken are names a task's worktree may not take though the clone shows them free: for
	// a fix of security alerts, the tasks of the repository's fixes the Security tab
	// recorded (FixTasks), whose branches it follows them by.
	Taken []string
}

// Worktree is an item's worktree, as a WorktreeMaker found or made it, or would.
type Worktree struct {
	// Path is the worktree's directory, and Branch the branch it has checked out.
	Path   string
	Branch string

	// Action is what was done, or would be.
	Action WorktreeAction

	// Base names what a created worktree starts from, such as "origin/main", or "".
	Base string

	// Head is the commit the worktree has checked out, or "" for one not made yet.
	Head string

	// Dirty is how many files have uncommitted changes in an existing worktree, or -1
	// when unknown.
	Dirty int

	// Notice says what was worked around, or is "".
	Notice string

	// Task is the name a repository's launch's worktree was made under, or would be, as
	// deps-20261121-2, and DefaultBranch the branch it starts from (the request's, else
	// the default branch), as made, or as far as a plan knows it ("" when it doesn't);
	// both "" for an item's.
	Task          string
	DefaultBranch string
}

// WorktreeMaker finds and makes the worktrees launches start in. The app adapts the
// worktrees package's Maker to it.
type WorktreeMaker interface {
	// PlanWorktree says what EnsureWorktree would do, changing nothing and asking no
	// remote.
	PlanWorktree(ctx context.Context, req WorktreeRequest) (Worktree, error)

	// EnsureWorktree finds the item's worktree, or makes it, and records it.
	EnsureWorktree(ctx context.Context, req WorktreeRequest) (Worktree, error)
}

// WorktreeDiscarder removes a task's new worktree a repository's launch made but couldn't
// start its session in, with its own branch, refused while a session works there or it
// holds uncommitted changes. A WorktreeMaker that offers it lets a launch that fails after
// making its worktree leave none behind, since a task's worktree is made new each time and
// its retry would make another.
type WorktreeDiscarder interface {
	DiscardWorktree(ctx context.Context, req WorktreeRequest, wt Worktree) error
}

// SessionRecorder records each session started in an item's worktree. *worklog.Store
// implements it.
type SessionRecorder interface {
	Touch(ctx context.Context, clonePath, worktree string, id agent.ID, at time.Time) error
}

// Truster marks directories trusted in one agent's config, so a session started there
// does not stop at the agent's workspace trust question. The app gives the launcher one
// per agent.
type Truster interface {
	// Trust marks dirs trusted in the config the agent reads with configDir: a profile's
	// config directory, or "" for the agent's default.
	Trust(ctx context.Context, configDir string, dirs []string) error
}

// WorktreePlan is the worktree a planned launch starts in, as the preview shows it.
type WorktreePlan struct {
	// Name is the worktree's name, pr-<n> or issue-<n>, or a repository's launch's, as
	// deps-20261121.
	Name string `json:"name"`

	// Path is its directory, with ~ for home.
	Path string `json:"path"`

	// Branch is the branch it has, or will have, checked out.
	Branch string `json:"branch"`

	// Action is what the launch does: resume, adopt, attach, or create.
	Action WorktreeAction `json:"action"`

	// Base names what a created worktree starts from, or "".
	Base string `json:"base"`

	// BaseFromSettings reports a created worktree that starts from the base branch the
	// repository's launch defaults set (Base reads origin/develop then), rather than from
	// GitHub's default branch.
	BaseFromSettings bool `json:"baseFromSettings"`

	// Dirty is how many files have uncommitted changes in an existing worktree, or -1
	// when unknown.
	Dirty int `json:"dirty"`
}
