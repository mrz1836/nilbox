// Package forkclones finds the clones of security advisories' temporary private forks
// (repo.Name.Advisory) in the repository locations, says which have done their job, and moves
// those the user picks to the Trash, with their worktrees.
//
// Such a clone is made to fix one advisory, and is of no use once the advisory is over.
// GitHub deletes the fork as the advisory is published, so nothing can be fetched from it nor
// pushed to it, and what never merged may be in the clone alone. So one is offered only once
// its advisory is over, says all that would go with it (uncommitted files, a stash, commits
// that never reached the public repository), and goes to the Trash, never for good, only at
// the user's click: no sweep, setting, or routine reaches Remove. No other clone is ever
// touched: a clone whose origin is anything but a private fork isn't one here.
//
// Found is cheap, for the Worktrees page to say there is one: it reads the names of the
// folders, and the origin of those named like a fork. List judges each, which reads git and
// asks GitHub, once the user opens the dialog, and Remove judges each picked again under the
// clone's lock. The package reaches the advisories, GitHub, and Finder through the interfaces
// it declares, which core adapts.
package forkclones

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/clonelock"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/repo"
)

// Clone is a clone of a security advisory's private fork.
type Clone struct {
	// Path is its folder, which Remove takes, and DisplayPath the same with ~ for home.
	Path        string `json:"path"`
	DisplayPath string `json:"displayPath"`

	// Fork is the private fork, and Repo the public repository, each "owner/name", and GHSA
	// the advisory's ID.
	Fork string `json:"fork"`
	Repo string `json:"repo"`
	GHSA string `json:"ghsa"`

	// State is the advisory's as last read (published, closed, withdrawn, draft, triage), ""
	// for not known, and Over reports one that is over.
	State string `json:"state"`
	Over  bool   `json:"over"`

	// Worktrees counts its linked worktrees, which go with it, and Bytes is how much disk they
	// and the clone take, 0 when it wasn't measured in time.
	Worktrees int   `json:"worktrees"`
	Bytes     int64 `json:"bytes"`

	// Blocked says why it can't go now, or "", and Loses what would go with it that is nowhere
	// else, each a phrase, as in "3 uncommitted files". Found fills in neither.
	Blocked string   `json:"blocked"`
	Loses   []string `json:"loses"`
}

// Pick is a clone the user chose to remove. Accepted reports that they were shown what would
// go with it (Clone.Loses) and chose it anyway.
type Pick struct {
	Path     string   `json:"path"`
	Accepted []string `json:"accepted"`
}

// Result is what became of one picked clone: in the Trash, or why it stayed.
type Result struct {
	Path        string `json:"path"`
	DisplayPath string `json:"displayPath"`
	Removed     bool   `json:"removed"`
	Reason      string `json:"reason"`
}

// Standing is where an advisory stands, as far as the app knows: State as GitHub names it,
// Over once it is published, closed, or withdrawn, and Merged the heads of its fork's pull
// requests that merged. Problem says why it can't be told, or "".
type Standing struct {
	State   string
	Over    bool
	Merged  []string
	Problem string
}

// Locations are the repository locations as they are set now.
type Locations interface {
	Roots(ctx context.Context) (localrepos.Roots, error)
}

// Advisories says where the advisory of a private fork stands, as last read, or read again
// first with read.
type Advisories interface {
	Standing(ctx context.Context, fork repo.Name, read bool) (Standing, error)
}

// Public says whether a public repository's default branch holds a commit.
type Public interface {
	Landed(ctx context.Context, r repo.Name, oid string) (bool, error)
}

// Git reads a clone through gitread's allowlist. *gitread.Git implements it.
type Git interface {
	Worktrees(ctx context.Context, dir string) ([]string, error)
	Tips(ctx context.Context, dir string) (gitread.Tips, error)
	Changes(ctx context.Context, dir string) ([]gitread.Change, error)
	Head(ctx context.Context, dir string) (string, error)
	IsAncestor(ctx context.Context, dir, oid, of string) (bool, error)
}

// Config holds a Service's dependencies. Every one but Logger is required.
type Config struct {
	Locations  Locations
	Advisories Advisories
	Public     Public

	// Remotes runs the read-only lookup of a clone's remotes, and Git the reads of a clone
	// found.
	Remotes execpath.Runner
	Git     Git

	// Procs lists the running processes, and Locks are the app's locks on the clones.
	Procs procs.Lister
	Locks *clonelock.Set

	// Trash moves a folder to the Trash; shown is how the user knows it.
	Trash func(ctx context.Context, path, shown string) error

	// Home is the user's home directory, shown as ~.
	Home   string
	Logger *slog.Logger
}

// Service is the private forks' clones as the window binds them. It is safe for concurrent
// use.
type Service struct {
	cfg    Config
	logger *slog.Logger
}

// NewService returns a Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{cfg: cfg, logger: logging.Or(cfg.Logger)}
}

// found is a clone of a private fork, with the names it is known by.
type found struct {
	path   string
	fork   repo.Name
	parent repo.Name
	ghsa   string
}

// Found lists the clones of private forks in the repository locations, with where each
// advisory stood when last read. It asks GitHub nothing, and runs git only in a folder named
// like a private fork, so a page can ask it whenever it shows.
func (s *Service) Found(ctx context.Context) ([]Clone, error) {
	list, err := s.find(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Clone, 0, len(list))

	for _, f := range list {
		c := s.cloneOf(f)

		if st, stErr := s.cfg.Advisories.Standing(ctx, f.fork, false); stErr == nil {
			c.State, c.Over = st.State, st.Over
		}

		out = append(out, c)
	}

	return out, nil
}

// List judges each clone Found would list, reading its advisory and the clone as they are
// now: whether it may go, and what would go with it.
func (s *Service) List(ctx context.Context) ([]Clone, error) {
	list, err := s.find(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Clone, 0, len(list))

	for _, f := range list {
		j, err := s.judge(ctx, f, false)
		if err != nil {
			return nil, err
		}

		j.clone.Bytes = s.sizeOf(ctx, j.folders)
		out = append(out, j.clone)
	}

	return out, nil
}

// find lists the clones in the repository locations whose folder is named like a private
// fork and whose origin is one, by folder.
func (s *Service) find(ctx context.Context) ([]found, error) {
	roots, err := s.cfg.Locations.Roots(ctx)
	if err != nil {
		return nil, err
	}

	listed, err := roots.Clones(ctx)
	if err != nil {
		return nil, err
	}

	var out []found

	for _, dir := range listed.Dirs {
		f, ok, err := s.forkAt(ctx, dir)
		if err != nil {
			// A page the user left stops the read, which git reports as a failure of its own.
			return nil, cmp.Or(ctx.Err(), err)
		}

		if ok {
			out = append(out, f)
		}
	}

	slices.SortFunc(out, func(a, b found) int { return strings.Compare(a.path, b.path) })

	return out, nil
}

// forkAt is the clone in dir, and whether it is a private fork's: named like one, which costs
// nothing to tell, and with one as its origin.
func (s *Service) forkAt(ctx context.Context, dir string) (found, bool, error) {
	// Any owner will do: only the repository's name says it is a fork.
	if _, _, named := (repo.Name{Owner: "owner", Repo: filepath.Base(dir)}).Advisory(); !named {
		return found{}, false, nil
	}

	local, err := localrepos.Inspect(ctx, dir, s.cfg.Remotes)
	if errors.Is(err, localrepos.ErrNotARepo) {
		return found{}, false, nil
	}

	if err != nil {
		return found{}, false, err
	}

	fork := local.Remotes["origin"]
	parent, ghsa, ok := fork.Advisory()

	return found{path: local.Path, fork: fork, parent: parent, ghsa: ghsa}, ok, nil
}

// cloneOf is f as the window shows it, not judged yet.
func (s *Service) cloneOf(f found) Clone {
	return Clone{
		Path: f.path, DisplayPath: paths.Tilde(f.path, s.cfg.Home), Fork: f.fork.String(), Repo: f.parent.String(),
		GHSA: f.ghsa, Loses: []string{},
	}
}
