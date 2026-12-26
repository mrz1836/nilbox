package manifests

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// headRef names HEAD as a row's Tip, and originPrefix starts the Tip of origin's branch.
const (
	headRef      = "HEAD"
	originPrefix = "origin/"
)

// candidate is a clone to read: its folder, and the same resolved, which what is kept
// goes by; its origin's repository; whether the user pinned it; and the base branch its
// repository's launch defaults set, "" for none.
type candidate struct {
	dir    string
	key    string
	name   repo.Name
	pinned bool
	base   string
}

// tip is the commit a clone is read at: the branch, "" when none is known; what was read,
// as in "origin/main" or "HEAD"; the commit, "" for a HEAD with none; for HEAD, why; and
// whether it is the repository's base branch rather than its default branch.
type tip struct {
	branch string
	ref    string
	commit string
	atHead bool
	why    string
	base   bool
}

// keptKey is what a clone's read is kept by: its folder resolved, and whether it is the
// read of its default branch beside its base branch's (ofDefault), rather than the read its
// row shows. Each holds the commit it read, and is reused while that stands.
type keptKey struct {
	clone     string
	ofDefault bool
}

// contents is what a read of a clone at one commit found: its modules, stalest first, the
// tools it is set up for, its workspace files, and whether it held more modules than
// were read.
type contents struct {
	modules    []Module
	tools      []Tool
	workspaces []string
	truncated  bool
}

// keptClone is what a clone's last read found, kept in memory for the next: the commit it
// read and what was there, whether the clone was shallow, and where its FETCH_HEAD is,
// with when that was last written then.
type keptClone struct {
	commit    string
	contents  contents
	shallow   bool
	fetchHead string
	fetched   time.Time
}

// readClone reads the clone c: the commit to read, its base branch's when its repository
// sets one and the clone has fetched it, else its default branch's, then what is there,
// from what its last read kept when that commit is unchanged. A clone read at its base
// branch is read at its default branch too, for the Security tab, which follows GitHub's
// default branch (ofDefault): from the same read when both are at one commit. What it
// can't read, its row says.
func (s *Service) readClone(ctx context.Context, c candidate) Clone {
	row := emptyRow(s, c)

	def, err := s.resolveTip(ctx, c)
	if err != nil {
		row.Error = s.cloneError(ctx, c, "Couldn't work out which commit of this clone to read", err)

		return row
	}

	t, notBase, err := s.baseTip(ctx, c, def)
	if err != nil {
		row.Error = s.cloneError(ctx, c, "Couldn't work out which commit of this clone to read", err)

		return row
	}

	row.DefaultBranch, row.BaseWhy = def.branch, notBase
	s.readAt(ctx, c, t, keptKey{clone: c.key}, &row)
	s.standing(ctx, c, t, &row)

	switch {
	case !t.base:
		s.forget(keptKey{clone: c.key, ofDefault: true})
	case def.commit == t.commit:
		row.ofDefault = &Clone{
			Tip: def.ref, Commit: def.commit, AtHead: def.atHead, Error: row.Error, Truncated: row.Truncated,
			Modules: row.Modules,
		}
	default:
		other := emptyRow(s, c)
		s.readAt(ctx, c, def, keptKey{clone: c.key, ofDefault: true}, &other)
		row.ofDefault = &other
	}

	return row
}

// emptyRow is the clone c's row before anything is read: its repository, its folder, and
// whether it is pinned, with empty lists.
func emptyRow(s *Service, c candidate) Clone {
	return Clone{
		Repo: c.name.String(), Dir: paths.Tilde(c.dir, s.home), Pinned: c.pinned, Modules: []Module{}, Tools: []Tool{},
		Workspaces: []string{}, key: c.name.Key(),
	}
}

// readAt fills row in with what is in the clone c at t, kept by key: from what its last
// read kept there when t's commit is unchanged. What it can't read, the row says.
func (s *Service) readAt(ctx context.Context, c candidate, t tip, key keptKey, row *Clone) {
	row.Tip, row.Commit, row.AtHead, row.AtHeadWhy, row.BaseBranch = t.ref, t.commit, t.atHead, t.why, t.base

	if t.commit == "" {
		return
	}

	k, err := s.contentsAt(ctx, c, t.commit, key)
	if err != nil {
		row.Error = s.cloneError(ctx, c, "Couldn't read this clone's files at "+t.ref, err)

		return
	}

	row.Modules, row.Tools, row.Workspaces = k.contents.modules, k.contents.tools, k.contents.workspaces
	row.Truncated, row.Shallow, row.FetchedAt = k.contents.truncated, k.shallow, stamp(k.fetched)
	row.Counted, row.oldest = countedOf(row.Modules), oldestOf(row.Modules)
	row.Oldest = stamp(row.oldest)
}

// baseTip returns the tip to read in the clone c: origin's base branch as the clone last
// fetched it, when its repository sets one and the clone has it; else def, its default
// branch's, with why the base branch wasn't read, "" when none is set.
func (s *Service) baseTip(ctx context.Context, c candidate, def tip) (tip, string, error) {
	if c.base == "" {
		return def, "", nil
	}

	commit, err := s.trackingCommit(ctx, c.dir, c.base, "")
	if err != nil {
		return tip{}, "", err
	}

	if commit == "" {
		read := def.ref
		if def.atHead {
			read = "its HEAD"
		}

		return def, "This clone hasn't fetched " + originPrefix + c.base + ", the repository's base branch, so " + read +
			" was read.", nil
	}

	return tip{branch: c.base, ref: originPrefix + c.base, commit: commit, base: true}, "", nil
}

// cloneError logs a clone's read that failed, and words it for the row: lead, and what
// git said.
func (s *Service) cloneError(ctx context.Context, c candidate, lead string, err error) string {
	s.logger.WarnContext(ctx, "couldn't read a clone's manifests", "repo", c.name.String(), "error", err)

	return uierr.Message(uierr.New(textutil.WithReason(lead, gitread.Message(err)), err))
}

// resolveTip works out the commit of the clone c's default branch, which the page reads
// unless its repository's base branch is read (baseTip): origin's default branch as the
// clone last fetched it, the default branch worked out as gitread.DefaultBranch does
// (the one the app stored, else the one origin's HEAD names, else the first of origin's
// main and master the clone has); or else HEAD, saying why.
func (s *Service) resolveTip(ctx context.Context, c candidate) (tip, error) {
	guessed := ""

	guess := func(branch string) bool {
		oid, err := s.git.TrackingCommit(ctx, c.dir, branch)
		guessed = oid

		return err == nil && oid != ""
	}

	branch := gitread.DefaultBranch(ctx, s.git, c.dir, s.storedDefault(ctx, c.name), guess)

	if branch != "" {
		commit, err := s.trackingCommit(ctx, c.dir, branch, guessed)
		if err != nil {
			return tip{}, err
		}

		if commit != "" {
			return tip{branch: branch, ref: originPrefix + branch, commit: commit}, nil
		}
	}

	head, err := s.git.Head(ctx, c.dir)
	if err != nil {
		return tip{}, err
	}

	return tip{branch: branch, ref: headRef, commit: head, atHead: true, why: whyAtHead(branch)}, nil
}

// trackingCommit returns the commit origin's branch named when the clone last fetched
// it: guessed, when the default branch's guess read it already, or else read now; "" when
// the clone has no such ref, or the branch is one gitread won't pass to git.
func (s *Service) trackingCommit(ctx context.Context, dir, branch, guessed string) (string, error) {
	if guessed != "" {
		return guessed, nil
	}

	commit, err := s.git.TrackingCommit(ctx, dir, branch)
	if errors.Is(err, gitread.ErrGitCommandNotAllowed) {
		return "", nil
	}

	return commit, err
}

// storedDefault is the default branch the app stored for the repository name, or "".
func (s *Service) storedDefault(ctx context.Context, name repo.Name) string {
	if s.branches == nil || !name.Valid() {
		return ""
	}

	def, err := s.branches.DefaultBranch(ctx, name)
	if err != nil {
		return ""
	}

	return def
}

// whyAtHead says why a clone was read at HEAD, its repository's default branch being
// branch, "" when none is known.
func whyAtHead(branch string) string {
	if branch == "" {
		return "No default branch is known for this repository, and this clone has no origin/main or origin/master, " +
			"so its HEAD was read."
	}

	return "This clone has no " + originPrefix + branch + ", so its HEAD was read: its GitHub remote may not be named " +
		"origin, or it hasn't fetched " + branch + " yet."
}

// contentsAt returns what is in the clone c at commit: what its last read kept by key,
// when that read the same commit, with whether the clone is shallow read again once it
// fetched since; or else a read of the commit, kept by key for the next scan unless a read
// in it failed in a way the next may not. Where FETCH_HEAD is, once read, is kept too, so
// an unchanged clone costs no git beyond what found its commit.
func (s *Service) contentsAt(ctx context.Context, c candidate, commit string, key keptKey) (keptClone, error) {
	prev, had := s.keptFor(key)

	fetchHead := prev.fetchHead
	if fetchHead == "" {
		fetchHead = s.fetchHead(ctx, c)
	}

	fetched := modTime(fetchHead)

	if had && prev.commit == commit {
		if !fetched.Equal(prev.fetched) {
			prev.fetchHead, prev.fetched, prev.shallow = fetchHead, fetched, s.shallow(ctx, c)
			s.keep(key, prev)
		}

		return prev, nil
	}

	read, settled, err := s.readContents(ctx, c.dir, commit)
	if err != nil {
		return keptClone{}, err
	}

	k := keptClone{commit: commit, contents: read, shallow: s.shallow(ctx, c), fetchHead: fetchHead, fetched: fetched}

	if settled {
		s.keep(key, k)
	}

	return k, nil
}

// readContents reads what Deps reads in the clone at dir at commit: its tree, each module
// the tree holds, stalest first, and the tools the clone is set up for. settled is false
// when a read in it failed in a way the next may not, as one the clone's time ran out on,
// which keeps the modules it read and says of each other one that it wasn't read; a tree
// that couldn't be read fails.
func (s *Service) readContents(ctx context.Context, dir, commit string) (contents, bool, error) {
	pick := newPicker()

	entries, err := s.git.Tree(ctx, dir, commit, pick.wanted)
	if err != nil {
		return contents{}, false, err
	}

	files := pick.files(entries)
	r := &moduleReader{git: s.git, dir: dir, commit: commit, files: files}
	modules := r.readAll(ctx, files.manifests)

	sortModules(modules)

	return contents{
		modules: modules, tools: toolsOf(files, modules), workspaces: files.workspaces, truncated: files.truncated,
	}, !r.unsettled.Load(), nil
}

// fetchHead returns where the clone c keeps FETCH_HEAD, or "" when git can't say.
func (s *Service) fetchHead(ctx context.Context, c candidate) string {
	file, err := s.git.FetchHead(ctx, c.dir)
	if err != nil {
		s.logger.DebugContext(ctx, "couldn't read where a clone keeps FETCH_HEAD", "repo", c.name.String(), "error", err)

		return ""
	}

	return file
}

// shallow reports whether the clone c is shallow; one that can't be read counts as not.
func (s *Service) shallow(ctx context.Context, c candidate) bool {
	yes, err := s.git.Shallow(ctx, c.dir)
	if err != nil {
		s.logger.DebugContext(ctx, "couldn't read whether a clone is shallow", "repo", c.name.String(), "error", err)

		return false
	}

	return yes
}

// modTime returns when the file at path was last written, or the zero time when there is
// none, or it can't be read. It looks at the file alone, never into it.
func modTime(path string) time.Time {
	if path == "" {
		return time.Time{}
	}

	info, err := os.Lstat(path)
	if err != nil {
		return time.Time{}
	}

	return info.ModTime()
}

// keptFor returns what the last read kept by key kept, and whether it kept anything.
func (s *Service) keptFor(key keptKey) (keptClone, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	k, ok := s.kept[key]

	return k, ok
}

// keep keeps k as what the read kept by key found.
func (s *Service) keep(key keptKey, k keptClone) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.kept[key] = k
}

// forget drops what the read kept by key found, as the read of a clone's default branch
// once its repository sets no base branch, or the clone hasn't fetched it.
func (s *Service) forget(key keptKey) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.kept, key)
}
