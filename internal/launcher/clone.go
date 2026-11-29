package launcher

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
)

const (
	// ghBin is the command the GitHub CLI runs as.
	ghBin = "gh"

	// maxErrDetail caps how much of the GitHub CLI's error output a failed clone's error
	// carries.
	maxErrDetail = 200
)

var (
	// ErrCloneTargetExists is returned when the directory a clone would be created in
	// already exists. Clone never writes into an existing directory.
	ErrCloneTargetExists = errors.New("it already exists")

	// ErrCloneUnavailable is returned when the Service was built without a GH runner.
	ErrCloneUnavailable = errors.New("cloning is not available")
)

// CloneTarget is a repository's local clone, or where Clone would create one.
type CloneTarget struct {
	// Repo is the repository, "owner/name".
	Repo string `json:"repo"`

	// Cloned reports whether the repository has a local clone, which Dir then names.
	Cloned bool `json:"cloned"`

	// Dir is the clone, or for a repository without one, where Clone would create it:
	// <clone root>/<name>. It is shown with ~ for home.
	Dir string `json:"dir"`

	// Taken reports that a repository without a clone cannot get one at Dir, because
	// something is already there. Clone refuses it.
	Taken bool `json:"taken"`

	// Elsewhere is, for a repository without a clone in the repository locations, the
	// clone the app last remembered for it, with ~, when it is still one but no location
	// holds it, as after the clone root changed; "" otherwise. The window offers to use it
	// (LinkClone).
	Elsewhere string `json:"elsewhere"`

	// Where names, for a repository without a clone, the locations it was looked for in,
	// with ~: "~/projects", or "~/projects or your other repository locations" when there
	// are others (localrepos.Roots.Where). "" for a repository with a clone.
	Where string `json:"where"`

	// Found reports, for CloneRepo, a clone it found already there, made outside the app,
	// rather than one it made: nothing ran.
	Found bool `json:"found"`
}

// CloneTarget reports whether an item's repository has a local clone and, when it has
// none, where Clone would create one and whether that path is free. It finds the clone
// as a launch does, so the result can be cached, and writes nothing else.
func (s *Service) CloneTarget(ctx context.Context, itemID int64) (CloneTarget, error) {
	t, _, err := s.cloneTarget(ctx, itemID)

	return t, err
}

// Clone creates the missing local clone of an item's repository at <clone root>/<name>
// by running `gh repo clone owner/name <dir>` as an argv, never through a shell, and
// caches the new clone's path, so the next launch starts in it. A repository that
// already has a clone is returned as it is, without running anything. Clone refuses
// when anything already exists at the target: it creates clones but never writes into
// or changes an existing directory. Clones run one at a time, so two requests for the
// same repository clone it once.
func (s *Service) Clone(ctx context.Context, itemID int64) (CloneTarget, error) {
	if s.gh == nil {
		return CloneTarget{}, ErrCloneUnavailable
	}

	s.cloneMu.Lock()
	defer s.cloneMu.Unlock()

	t, target, err := s.cloneTarget(ctx, itemID)
	if err != nil || t.Cloned {
		return t, err
	}

	if t.Taken {
		return CloneTarget{}, fmt.Errorf("clone %s into %s: %w", t.Repo, t.Dir, ErrCloneTargetExists)
	}

	dir := target.localPath

	if err = s.runClone(ctx, target.name, dir); err != nil {
		return CloneTarget{}, err
	}

	s.cacheClonePath(ctx, target.id, dir)

	t.Cloned, t.Taken, t.Where = true, false, ""

	return t, nil
}

// CloneRepo creates the missing local clone of the repository named owner/name, at
// <clone root>/<name>, as Clone does an item's, on the user's click alone: the Security
// tab's Clone it, on a pinned repository with no clone, which the inbox may never have
// held. It finds a clone in the repository locations as a launch does, and returns a
// repository that has one as it is (Found), without running anything, telling Cloned of
// it all the same, as the user may have just cloned it outside the app; it refuses a name
// that breaks GitHub's rules, a clone MayClone refuses, and anything already at the target.
// Nothing else ever clones.
func (s *Service) CloneRepo(ctx context.Context, fullName string) (CloneTarget, error) {
	name, err := s.cloneable(ctx, fullName)
	if err != nil {
		return CloneTarget{}, err
	}

	s.cloneMu.Lock()
	defer s.cloneMu.Unlock()

	prefs, err := s.settings.Get(ctx)
	if err != nil {
		return CloneTarget{}, err
	}

	roots, err := prefs.roots(s.home, s.reader)
	if err != nil {
		return CloneTarget{}, err
	}

	t := CloneTarget{Repo: name.String()}

	match, err := localrepos.Resolver{Roots: roots, Home: s.home, Git: s.git}.Resolve(ctx, name)
	if err == nil {
		t.Cloned, t.Found, t.Dir = true, true, paths.Tilde(match.Repo.Path, s.home)
		s.tellCloned(name)

		return t, nil
	}

	if !errors.Is(err, localrepos.ErrCloneNotFound) {
		return CloneTarget{}, err
	}

	// New clones go in the clone root, whatever other locations there are.
	dir := filepath.Join(roots.Primary(), name.Repo)
	t.Dir = paths.Tilde(dir, s.home)

	if t.Taken, err = exists(dir); err != nil {
		return CloneTarget{}, err
	}

	if t.Taken {
		return CloneTarget{}, fmt.Errorf("clone %s into %s: %w", t.Repo, t.Dir, ErrCloneTargetExists)
	}

	if err = s.runClone(ctx, name, dir); err != nil {
		return CloneTarget{}, err
	}

	t.Cloned = true

	return t, nil
}

// cloneable is the repository CloneRepo may clone, named fullName: refused without the
// GitHub CLI, for a name that breaks GitHub's rules, and for one MayClone refuses.
func (s *Service) cloneable(ctx context.Context, fullName string) (repo.Name, error) {
	if s.gh == nil {
		return repo.Name{}, ErrCloneUnavailable
	}

	name, err := repo.Parse(fullName)
	if err != nil {
		return repo.Name{}, err
	}

	if s.mayClone != nil {
		if err = s.mayClone(ctx, name); err != nil {
			return repo.Name{}, err
		}
	}

	return name, nil
}

// runClone runs `gh repo clone owner/name dir` as an argv, never through a shell, and
// tells whoever hears the clones of the new one.
func (s *Service) runClone(ctx context.Context, name repo.Name, dir string) error {
	if _, stderr, runErr := s.gh.Run(ctx, ghBin, "repo", "clone", name.String(), dir); runErr != nil {
		if line := textutil.Clip(execpath.GitMessage(stderr), maxErrDetail); line != "" && ctx.Err() == nil {
			return fmt.Errorf("clone %s: %s: %w", name, line, runErr)
		}

		return fmt.Errorf("clone %s: %w", name, runErr)
	}

	s.tellCloned(name)

	return nil
}

// tellCloned tells whoever hears the clones that name has one now.
func (s *Service) tellCloned(name repo.Name) {
	if s.cloned != nil {
		s.cloned(name)
	}
}

// cloneTarget finds an item's clone, or works out where Clone would create one. For a
// repository without a clone, the returned repoRef's localPath is that absolute path. A
// stored owner or name that breaks GitHub's rules is a repo.ErrInvalid, so no name that
// could escape the clone root or read as a flag ever names a directory or a gh argument.
func (s *Service) cloneTarget(ctx context.Context, itemID int64) (CloneTarget, repoRef, error) {
	prefs, err := s.settings.Get(ctx)
	if err != nil {
		return CloneTarget{}, repoRef{}, err
	}

	row, err := s.loadItem(ctx, itemID)
	if err != nil {
		return CloneTarget{}, repoRef{}, err
	}

	ref := row.repoRef()
	if _, err = repo.New(ref.name.Owner, ref.name.Repo); err != nil {
		return CloneTarget{}, repoRef{}, err
	}

	t := CloneTarget{Repo: ref.name.String()}

	roots, err := prefs.roots(s.home, s.reader)
	if err != nil {
		return CloneTarget{}, repoRef{}, err
	}

	clone, err := s.resolveClone(ctx, ref, roots)
	if err == nil {
		t.Cloned, t.Dir = true, paths.Tilde(clone.Dir, s.home)

		return t, repoRef{id: ref.id, name: ref.name, localPath: clone.Dir}, nil
	}

	if !errors.Is(err, localrepos.ErrCloneNotFound) {
		return CloneTarget{}, repoRef{}, err
	}

	t.Where = roots.Where(s.home)

	if old, ok := s.cloneAt(ctx, ref); ok {
		t.Elsewhere = paths.Tilde(old.Dir, s.home)
	}

	// New clones go in the clone root, whatever other locations there are.
	dir := filepath.Join(roots.Primary(), ref.name.Repo)
	t.Dir = paths.Tilde(dir, s.home)

	if t.Taken, err = exists(dir); err != nil {
		return CloneTarget{}, repoRef{}, err
	}

	return t, repoRef{id: ref.id, name: ref.name, localPath: dir}, nil
}

// exists reports whether anything, even a dangling symlink, is at path.
func exists(path string) (bool, error) {
	_, err := os.Lstat(path)

	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("check %s: %w", path, err)
	}
}
