package worktrees

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/flight"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

const (
	// gitBin is the program name used when no Finder resolves an absolute path.
	gitBin = "git"

	// worktreeCmd is git's worktree subcommand.
	worktreeCmd = "worktree"

	// ownBranchPrefix starts the name of the branch an item's worktree is made on:
	// "worktree-<name>". It is the only kind of branch a worktree is ever made on.
	ownBranchPrefix = item.WorktreeBranchPrefix
)

// ErrGitCommandNotAllowed is returned for a git command outside the allowlist; it is
// never run.
var ErrGitCommandNotAllowed = errors.New("git command not allowed")

// errParseCommitTime is returned when git log prints something other than a Unix time.
var errParseCommitTime = errors.New("unexpected commit time")

// errParseCount is returned when git rev-list prints something other than a count.
var errParseCount = errors.New("unexpected commit count")

// errParseCommits is returned when git log prints something other than the commits asked
// for.
var errParseCommits = errors.New("unexpected commit list")

// allowedFixedCommands are the complete argument lists, after `-C <dir>`, that git may
// run with. `worktree remove`, `worktree unlock`, and `update-ref -d` are checked
// separately because they take a path or a branch.
func allowedFixedCommands() []string {
	return []string{
		joinArgs(listArgs()),
		joinArgs(pruneArgs()),
		joinArgs(statusArgs()),
		joinArgs(lastCommitArgs()),
		joinArgs(unpushedArgs()),
		joinArgs(branchListArgs()),
		joinArgs(remoteHeadsArgs()),
		joinArgs(refsArgs()),
	}
}

// branchListArgs lists the clone's local branches: each one's name, the commit it points
// at, and the worktree that has it checked out, if any, separated by NULs.
func branchListArgs() []string {
	return []string{"for-each-ref", "--format=%(refname:lstrip=2)%00%(objectname)%00%(worktreepath)", headsPrefix}
}

// remoteHeadsArgs prints the branch each remote's HEAD points at, as the clone last
// learned it: the repository's default branch.
func remoteHeadsArgs() []string {
	return []string{"for-each-ref", "--format=%(symref:lstrip=3)", remotesRef + "*/HEAD"}
}

// branchUnpushedArgs counts the commits on oid that no remote-tracking branch has.
func branchUnpushedArgs(oid string) []string {
	return []string{"rev-list", "--count", oid, "--not", "--remotes"}
}

// unpushedPastArgs counts the commits on tip (HEAD, or a commit) that neither a
// remote-tracking branch nor fetched has: fetched is the commit the worktree was made at,
// fetched from GitHub (worklog.Record.FetchedHead), whose commits are all on GitHub
// though no remote-tracking branch may have them, as a pull request's head fetched onto
// the item's own branch. A fetched commit the clone no longer has is left out
// (--ignore-missing), so the count is then the plain one.
func unpushedPastArgs(tip, fetched string) []string {
	return []string{"rev-list", "--count", "--ignore-missing", tip, "--not", "--remotes", fetched}
}

// ancestorArgs succeeds when oid is of or one of its ancestors.
func ancestorArgs(oid, of string) []string { return []string{"merge-base", "--is-ancestor", oid, of} }

func listArgs() []string { return []string{worktreeCmd, "list", "--porcelain", "-z"} }

func pruneArgs() []string { return []string{worktreeCmd, "prune"} }

func statusArgs() []string {
	return []string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}
}

// noSignatures keeps a log from checking signatures, which a clone's own log.showSignature
// would have it do with the program its gpg settings name, and noMailmap from reading a
// mailmap, which a clone's own mailmap.blob can name as an object a partial clone lacks.
const (
	noSignatures = "--no-show-signature"
	noMailmap    = "--no-mailmap"
)

func lastCommitArgs() []string { return []string{"log", "-1", noSignatures, noMailmap, "--format=%ct"} }

// commitTimesCmd starts the argument list that prints the commit time of each commit
// named after it, each once, without walking their history.
func commitTimesCmd() []string {
	return []string{"log", "--no-walk=unsorted", noSignatures, noMailmap, "--format=%H %ct"}
}

// commitTimesArgs reads the commit times of oids in one run.
func commitTimesArgs(oids []string) []string { return append(commitTimesCmd(), oids...) }

// headRef names the commit a worktree has checked out.
const headRef = "HEAD"

// unpushedArgs counts the commits on HEAD that no remote-tracking branch has.
func unpushedArgs() []string { return []string{"rev-list", "--count", headRef, "--not", "--remotes"} }

// unpushedLogCmd starts the argument list that prints the commits on HEAD that aren't on
// GitHub, newest first and at most detailLimit: each one's commit ID, its commit time, and
// its subject, separated by spaces, one line each, with no signature check and no mailmap.
func unpushedLogCmd() []string {
	return []string{"log", noSignatures, noMailmap, "--max-count=" + strconv.Itoa(detailLimit), "--format=%H %ct %s"}
}

// unpushedLogArgs lists the commits on HEAD that no remote-tracking branch has, those
// unpushedArgs counts.
func unpushedLogArgs() []string { return append(unpushedLogCmd(), headRef, "--not", "--remotes") }

// unpushedPastLogArgs lists the commits on HEAD that neither a remote-tracking branch nor
// fetched has, those unpushedPastArgs counts: fetched follows --remotes after the one
// --not, so its commits are left out too, and a fetched commit the clone no longer has is
// left out (--ignore-missing).
func unpushedPastLogArgs(fetched string) []string {
	return append(unpushedLogCmd(), "--ignore-missing", headRef, "--not", "--remotes", fetched)
}

// revParseArgs checks that ref names a commit, printing it.
func revParseArgs(ref string) []string { return []string{"rev-parse", "--verify", "--quiet", ref} }

// symbolicRefArgs prints the branch the clone last learned remote's HEAD points at.
func symbolicRefArgs(remote string) []string {
	return []string{"symbolic-ref", "--quiet", remotesRef + remote + "/HEAD"}
}

// uploadPack asks a remote for git's own upload-pack, as gitread's ls-remote does, so a
// remote.<name>.uploadpack in the clone's config runs nothing.
const uploadPack = "--upload-pack=git-upload-pack"

// lsRemoteArgs asks remote which branch its HEAD points at.
func lsRemoteArgs(remote string) []string {
	return []string{"ls-remote", uploadPack, "--symref", remote, "HEAD"}
}

// git runs allowlisted git commands as `git -C <dir> <args>`, and, with a guard, those that
// reach a remote or write a worktree's files under gitread's guards. Every command runs
// bin, through run, or a guarded one its setup's git, which core finds with the same
// finder (gitread's GitFinder), through with, for the environment of its own it needs.
type git struct {
	run   execpath.Runner
	bin   string
	guard Guard

	// with runs git argv with a whole environment of its own, as a guarded command needs:
	// Config.GitWith, the same runner as run but for the environment.
	with func(env []string) execpath.Runner

	// setups, when set, keeps the one Setup an Ensure works out (session).
	setups *setupCache

	// locals keeps the Local of each folder a command runs in, worked out once for one
	// operation of the service's (Service.git makes one for each).
	locals *localCache
}

// localCache is the gitread.Local of each folder, a clone or a worktree, the commands of one
// operation run in, worked out on the first that needs it, one folder at a time and the
// folders side by side: the lock guards the map alone, never a LocalSetup.
type localCache struct {
	mu    sync.Mutex
	byID  map[string]localResult
	calls flight.Group[localResult]
}

// localResult is one folder's Local, or why it couldn't be worked out.
type localResult struct {
	local gitread.Local
	err   error
}

// kept returns dir's Local, when it was worked out.
func (c *localCache) kept(dir string) (localResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	got, ok := c.byID[dir]

	return got, ok
}

// keep keeps dir's Local.
func (c *localCache) keep(dir string, got localResult) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.byID[dir] = got
}

// localFor returns the Local of a command in dir, worked out once per operation: a caller
// for a folder whose Local is being worked out waits for it, and callers for other
// folders don't.
func (g git) localFor(ctx context.Context, dir string) (gitread.Local, error) {
	c := g.locals
	if c == nil {
		return g.guard.LocalSetup(ctx, dir)
	}

	if got, ok := c.kept(dir); ok {
		return got.local, got.err
	}

	got, err := c.calls.Do(ctx, dir, func(ctx context.Context) (localResult, error) {
		if got, ok := c.kept(dir); ok {
			return got, nil
		}

		local, err := g.guard.LocalSetup(ctx, dir)
		got := localResult{local: local, err: err}

		if err == nil || ctx.Err() == nil {
			c.keep(dir, got)
		}

		return got, nil
	})
	if err != nil {
		return gitread.Local{}, err
	}

	return got.local, got.err
}

// readOnly reports a command that only reads refs, commits, and the worktrees' own records:
// listing the worktrees and the branches, resolving a ref, counting commits or listing
// those not on GitHub, an ancestor's check, and a commit's time, the logs with no
// signature check and no mailmap, and comparing commits with the pushed branches' (rev-list
// --left-right, and the log of their changes, with no diff program and no text
// conversion). None runs a filter
// or a hook, but each could read an object a partial clone lacks, which git would fetch
// from the clone's promisor remote, through a transport the clone's config can name, so
// each runs with gitread's read environment (ReadEnv): no transport, no lazy fetch, no
// optional lock, and no replace ref. Every other command, a status, which runs a file's
// clean filter, a removal, which runs one through its own status, a prune, an unlock, and
// a branch's deletion, which fires reference-transaction, runs only in a clone whose own
// config passes gitread's guards (local).
func readOnly(args []string) bool {
	switch {
	case len(args) == 0:
		return false
	case args[0] == worktreeCmd:
		return slices.Equal(args, listArgs())
	default:
		return slices.Contains([]string{"for-each-ref", "rev-parse", "symbolic-ref", "rev-list", "merge-base", "log"}, args[0])
	}
}

// guardError is a guarded command gitread's guards refused, or couldn't work out how to
// run, before git ran: err is gitread's error, which gitread.Message words.
type guardError struct {
	err error
}

// Error returns gitread's error's text.
func (e *guardError) Error() string { return e.err.Error() }

// Unwrap returns gitread's error.
func (e *guardError) Unwrap() error { return e.err }

// guardRefusal is a *guardError for gitread's err, worded for the window as gitread words
// it, in a sentence: where a worktree's status would show, or a removal's failure.
func guardRefusal(err error) error {
	return uierr.New(textutil.Sentence(gitread.Message(err)), &guardError{err: err})
}

// setupCache is the one Setup an Ensure works out for its clone and the remote it reaches,
// on the first guarded command it runs, under the clone's lock it holds: every guarded
// command the Ensure runs after uses it, a checkout its Checkout, so the clone's config,
// folders, and remote are read once a launch.
type setupCache struct {
	mu     sync.Mutex
	dir    string
	remote string
	done   bool
	setup  gitread.Setup
	err    error
}

// session returns g with a setupCache for the clone at dir and its remote called remote.
func (g git) session(dir, remote string) git {
	g.setups = &setupCache{dir: dir, remote: remote}

	return g
}

// setupFor returns the Setup of a command in dir that reaches remote, the session's when
// it is for them, worked out once.
func (g git) setupFor(ctx context.Context, dir, remote string) (gitread.Setup, error) {
	c := g.setups
	if c == nil || c.dir != dir || c.remote != remote {
		return g.guard.RemoteSetupFor(ctx, dir, remote)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.done {
		c.setup, c.err = g.guard.RemoteSetupFor(ctx, dir, remote)
		c.done = c.err == nil || ctx.Err() == nil
	}

	return c.setup, c.err
}

// setAside returns the clone's own settings the session's setup set aside, which may be
// why a command that reached the remote failed, or none.
func (g git) setAside() []string {
	c := g.setups
	if c == nil {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	return c.setup.SetAside
}

// reach runs args, a command that reaches the clone's remote, as gitread's RemoteSetupFor
// works it out for that remote (guarded). Without a guard it runs as do does. A clone
// whose own config sets what the guard refuses, or a remote it refuses, as one reached
// through a remote helper, is refused before anything runs, with a *guardError.
func (g git) reach(ctx context.Context, dir, remote string, args ...string) (stdout, stderr []byte, err error) {
	if g.guard == nil {
		return g.do(ctx, dir, args...)
	}

	setup, err := g.setupFor(ctx, dir, remote)
	if err != nil {
		return nil, nil, &guardError{err: err}
	}

	return g.guarded(ctx, dir, setup, args)
}

// write runs args, a command that writes a worktree's files and reaches no remote, as
// gitread's Setup.Checkout of the session's setup works it out, or else CheckoutSetup's
// (guarded). Without a guard it runs as do does. A checkout weighs only what it can reach
// itself: a remote the session's setup refused (a RefusedError: one reached through a remote
// helper, or one the clone's own config reroutes) doesn't refuse a checkout, which asks
// it nothing, as one from the last fetched copy or of a branch the clone has. Its own
// CheckoutSetup still refuses a partial clone's promisor remotes, which it may fetch from,
// and the clone's rerouting settings while Git LFS, which it runs, may reach its server.
func (g git) write(ctx context.Context, dir string, args ...string) (stdout, stderr []byte, err error) {
	if g.guard == nil {
		return g.do(ctx, dir, args...)
	}

	var setup gitread.Setup

	if c := g.setups; c != nil && c.dir == dir {
		setup, err = g.setupFor(ctx, dir, c.remote)
		if _, refused := errors.AsType[*gitread.RefusedError](err); refused {
			setup, err = g.guard.CheckoutSetup(ctx, dir)
		} else {
			setup = setup.Checkout()
		}
	} else {
		setup, err = g.guard.CheckoutSetup(ctx, dir)
	}

	if err != nil {
		return nil, nil, &guardError{err: err}
	}

	return g.guarded(ctx, dir, setup, args)
}

// runner returns what runs git with env, a whole environment of its own: Config.GitWith,
// or else an execpath.Exec with env.
func (g git) runner(env []string) execpath.Runner {
	if g.with == nil {
		return execpath.Exec{Env: env}
	}

	return g.with(env)
}

// guarded runs args, which must pass the allowlist, with setup's environment, which holds
// its settings (gitread.Hardening's first), the clone's folders, and its transports, and
// setup's git, the one the guard worked them out for, through the configured runner. Core
// finds bin with the same finder, so one clone is never handled by two git builds.
func (g git) guarded(ctx context.Context, dir string, setup gitread.Setup, args []string) (stdout, stderr []byte,
	err error,
) {
	if !allowed(args) {
		return nil, nil, fmt.Errorf("%w: git %s", ErrGitCommandNotAllowed, strings.Join(args, " "))
	}

	return g.runner(setup.Env).Run(ctx, setup.Git, append([]string{"-C", dir}, args...)...)
}

// hardening are the settings every git command here runs with, gitread.Hardening: the
// ones every git command that changes a clone runs with. Git runs hooks, and the file
// system monitor, with the worktree as their working directory, and a worktree holds a
// pull request's own files, which may come from anyone: a hook that runs a tool from the
// checkout (node_modules/.bin, say) would run the pull request's code before any agent
// starts, outside every limit a launch sets. None of these commands needs either, nor to
// recurse into submodules, whose URLs the pull request names.
func hardening() []string {
	return gitread.Hardening()
}

// do runs git in dir with args after checking them against the allowlist, with hooks,
// the file system monitor, and submodule recursion off (see hardening).
func (g git) do(ctx context.Context, dir string, args ...string) (stdout, stderr []byte, err error) {
	if !allowed(args) {
		return nil, nil, fmt.Errorf("%w: git %s", ErrGitCommandNotAllowed, strings.Join(args, " "))
	}

	if g.guard != nil && !readOnly(args) {
		return g.local(ctx, dir, args)
	}

	// slices.Concat sizes the argv and checks that size for overflow.
	argv := slices.Concat([]string{"-C", dir}, hardening(), args)

	if g.guard != nil {
		// A read runs with gitread's read environment (readOnly).
		return g.runner(g.guard.ReadEnv()).Run(ctx, g.bin, argv...)
	}

	return g.run.Run(ctx, g.bin, argv...)
}

// local runs args, a command that could run one of the clone's own programs, in dir with
// gitread's Local for it: refused before git runs, with a *guardError, when the clone's own
// config holds a setting gitread's guards refuse, and otherwise run with every filter
// driver of the clone's own off, Git LFS's too, no hook, no optional lock (a status leaves
// the index alone), no replace ref, and no transport, by the Local's git. A command that
// also runs inside a worktree, as a removal runs its status there, names it in within: the
// config git reads there, the worktree's own config.worktree included, must pass the
// guards too, and its Local's settings, which turn off the filters that config defines as
// well as the clone's, are the ones the command runs with.
func (g git) local(ctx context.Context, dir string, args []string, within ...string) (stdout, stderr []byte,
	err error,
) {
	local, err := g.checkedLocal(ctx, dir)
	if err != nil {
		return nil, nil, err
	}

	for _, inner := range within {
		if local, err = g.checkedLocal(ctx, inner); err != nil {
			return nil, nil, err
		}
	}

	return g.runner(local.Env).Run(ctx, local.Git, append([]string{"-C", dir}, args...)...)
}

// checkedLocal returns the Local of a command in dir, or a refusal worded for the window
// when it can't be worked out or the config git reads there holds a setting gitread's
// guards refuse.
func (g git) checkedLocal(ctx context.Context, dir string) (gitread.Local, error) {
	local, err := g.localFor(ctx, dir)

	switch {
	case err != nil:
		return gitread.Local{}, guardRefusal(err)
	case local.Refused != nil:
		return gitread.Local{}, guardRefusal(local.Refused)
	default:
		return local, nil
	}
}

// list returns the worktrees of the repository at dir.
func (g git) list(ctx context.Context, dir string) ([]Entry, []byte, error) {
	stdout, stderr, err := g.do(ctx, dir, listArgs()...)
	if err != nil {
		return nil, stderr, err
	}

	entries, err := ParsePorcelain(stdout)

	return entries, nil, err
}

// remove removes the worktree at path, passing a single --force when force is set. Without
// --force, git first runs a status inside the worktree, which reads the worktree's own
// config.worktree as well as the clone's: with a guard, both must pass gitread's guards,
// and the filters both define are off (local's within).
func (g git) remove(ctx context.Context, dir, path string, force bool) ([]byte, error) {
	args := []string{worktreeCmd, "remove"}
	if force {
		args = append(args, "--force")
	}

	args = append(args, path)

	if !allowed(args) {
		return nil, fmt.Errorf("%w: git %s", ErrGitCommandNotAllowed, strings.Join(args, " "))
	}

	if g.guard != nil && dirExists(path) {
		_, stderr, err := g.local(ctx, dir, args, path)

		return stderr, err
	}

	_, stderr, err := g.do(ctx, dir, args...)

	return stderr, err
}

// unlock releases the lock on the worktree at path.
func (g git) unlock(ctx context.Context, dir, path string) ([]byte, error) {
	_, stderr, err := g.do(ctx, dir, worktreeCmd, "unlock", path)

	return stderr, err
}

// localBranch is one of a clone's local branches.
type localBranch struct {
	// name is the branch, as in feature-x, and head the commit it points at.
	name string
	head string

	// worktree is the worktree that has it checked out, or "".
	worktree string

	// upstream is the branch it follows, as in refs/remotes/origin/feature-x, or "": read
	// only with the rest of a clone's refs (readRefs).
	upstream string
}

// branches lists the local branches of the clone at dir.
func (g git) branches(ctx context.Context, dir string) ([]localBranch, []byte, error) {
	stdout, stderr, err := g.do(ctx, dir, branchListArgs()...)
	if err != nil {
		return nil, stderr, err
	}

	var out []localBranch

	for line := range strings.Lines(string(stdout)) {
		fields := strings.Split(strings.TrimRight(line, "\n"), "\x00")
		if len(fields) != 3 || fields[0] == "" || !gitread.IsCommitID(fields[1]) {
			continue
		}

		out = append(out, localBranch{name: fields[0], head: fields[1], worktree: fields[2]})
	}

	return out, nil, nil
}

// remoteHeads returns the branches the clone's remotes' HEADs point at, as last fetched.
// A clone that cannot say has none.
func (g git) remoteHeads(ctx context.Context, dir string) []string {
	stdout, _, err := g.do(ctx, dir, remoteHeadsArgs()...)
	if err != nil {
		return nil
	}

	var out []string

	for line := range strings.Lines(string(stdout)) {
		if name := strings.TrimSpace(line); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}

	return out
}

// unpushedOf returns how many commits on oid no remote-tracking branch has, nor fetched,
// a commit fetched from GitHub, when it is one (see unpushedPastArgs), read in the
// repository at dir.
func (g git) unpushedOf(ctx context.Context, dir, oid, fetched string) (int, error) {
	args := branchUnpushedArgs(oid)
	if gitread.IsCommitID(fetched) {
		args = unpushedPastArgs(oid, fetched)
	}

	stdout, _, err := g.do(ctx, dir, args...)
	if err != nil {
		return 0, err
	}

	return parseCount(stdout)
}

// parseCount reads the count `git rev-list --count` prints.
func parseCount(stdout []byte) (int, error) {
	count, err := strconv.Atoi(strings.TrimSpace(string(stdout)))
	if err != nil || count < 0 {
		return 0, fmt.Errorf("%w %q", errParseCount, stdout)
	}

	return count, nil
}

// isAncestor reports oid as of or one of its ancestors, in the repository at dir. A commit
// the clone does not have, or a failure, is no.
func (g git) isAncestor(ctx context.Context, dir, oid, of string) bool {
	_, _, err := g.do(ctx, dir, ancestorArgs(oid, of)...)

	return err == nil
}

// deleteBranch deletes the local branch only while it still points at oid, so a commit
// made after the check keeps it. Only a well-formed branch and a real commit ID pass the
// allowlist; the callers decide which branches may go (see deletable).
func (g git) deleteBranch(ctx context.Context, dir, branch, oid string) ([]byte, error) {
	_, stderr, err := g.do(ctx, dir, "update-ref", "-d", headsPrefix+branch, oid)

	return stderr, err
}

// unpushed returns how many commits on HEAD in the worktree at dir no remote-tracking
// branch has, nor fetched, the commit the worktree was made at from GitHub, when it is one
// (see unpushedPastArgs).
func (g git) unpushed(ctx context.Context, dir, fetched string) (int, []byte, error) {
	args := unpushedArgs()
	if gitread.IsCommitID(fetched) {
		args = unpushedPastArgs(headRef, fetched)
	}

	stdout, stderr, err := g.do(ctx, dir, args...)
	if err != nil {
		return 0, stderr, err
	}

	count, err := parseCount(stdout)

	return count, nil, err
}

// unpushedCommits lists the commits unpushed counts in the worktree at dir, newest first
// and at most detailLimit: those on HEAD that no remote-tracking branch has, nor fetched,
// the commit the worktree was made at from GitHub, when it is one.
func (g git) unpushedCommits(ctx context.Context, dir, fetched string) ([]UnpushedCommit, []byte, error) {
	args := unpushedLogArgs()
	if gitread.IsCommitID(fetched) {
		args = unpushedPastLogArgs(fetched)
	}

	stdout, stderr, err := g.do(ctx, dir, args...)
	if err != nil {
		return nil, stderr, err
	}

	commits, err := parseCommits(stdout)

	return commits, nil, err
}

// parseCommits reads the log unpushedLogCmd prints: one commit a line, its commit ID, its
// commit time, and its subject, which may be empty, separated by spaces. The list is never
// nil.
func parseCommits(stdout []byte) ([]UnpushedCommit, error) {
	commits := []UnpushedCommit{}

	for line := range strings.Lines(string(stdout)) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			continue
		}

		oid, rest, _ := strings.Cut(line, " ")
		unix, subject, ok := strings.Cut(rest, " ")

		at, err := strconv.ParseInt(unix, 10, 64)
		if !ok || err != nil || !gitread.IsCommitID(oid) {
			return nil, fmt.Errorf("%w %q", errParseCommits, line)
		}

		commits = append(commits, UnpushedCommit{OID: oid, Unix: at, Subject: subject})
	}

	return commits, nil
}

// prune clears the entries of worktrees whose directories are gone.
func (g git) prune(ctx context.Context, dir string) ([]byte, error) {
	_, stderr, err := g.do(ctx, dir, pruneArgs()...)

	return stderr, err
}

// dirtyCount returns the number of changed and untracked files in the worktree at dir.
func (g git) dirtyCount(ctx context.Context, dir string) (int, []byte, error) {
	count, _, stderr, err := g.firstChanged(ctx, dir, 0)

	return count.all, stderr, err
}

// firstChanged counts the changed and untracked files in the worktree at dir, and those of
// them missing from its folder, and returns the first n of them by path, never nil, from
// one status (see readStatus).
func (g git) firstChanged(ctx context.Context, dir string, n int) (changeCount, []FileEntry, []byte, error) {
	stdout, stderr, err := g.do(ctx, dir, statusArgs()...)
	if err != nil {
		return changeCount{}, nil, stderr, err
	}

	count, files := readStatus(stdout, n)

	return count, files, nil, nil
}

// commitTimes returns the commit time of each of oids, in Unix seconds, by commit ID, read
// in the repository at dir with one git run. oids must be full commit IDs; a commit git
// cannot read fails the whole run.
func (g git) commitTimes(ctx context.Context, dir string, oids []string) (map[string]int64, error) {
	stdout, _, err := g.do(ctx, dir, commitTimesArgs(oids)...)
	if err != nil {
		return nil, err
	}

	times := make(map[string]int64, len(oids))

	for line := range strings.Lines(string(stdout)) {
		oid, unix, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			return nil, fmt.Errorf("%w %q", errParseCommitTime, line)
		}

		at, parseErr := strconv.ParseInt(unix, 10, 64)
		if parseErr != nil {
			return nil, fmt.Errorf("%w %q: %w", errParseCommitTime, line, parseErr)
		}

		times[oid] = at
	}

	return times, nil
}

// lastCommit returns the commit time of HEAD in the worktree at dir, in Unix seconds.
func (g git) lastCommit(ctx context.Context, dir string) (int64, error) {
	stdout, _, err := g.do(ctx, dir, lastCommitArgs()...)
	if err != nil {
		return 0, err
	}

	unix, err := strconv.ParseInt(strings.TrimSpace(string(stdout)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w %q: %w", errParseCommitTime, stdout, err)
	}

	return unix, nil
}

// allowed reports whether args is one of the allowlisted git commands. A path must not
// look like an option.
func allowed(args []string) bool {
	if slices.Contains(allowedFixedCommands(), joinArgs(args)) {
		return true
	}

	return allowedCommitTimes(args) || allowedLookup(args) || allowedBranchLookup(args) || allowedUnpushedLog(args) ||
		allowedCopyRead(args) || allowedCreate(args) || allowedChange(args)
}

// allowedUnpushedLog reports the log of the commits on HEAD that aren't on GitHub: past
// the remote-tracking branches, or past them and the full commit ID the worktree was made
// at. Its tip is HEAD alone.
func allowedUnpushedLog(args []string) bool {
	switch len(args) {
	case len(unpushedLogArgs()):
		return joinArgs(args) == joinArgs(unpushedLogArgs())
	case len(unpushedPastLogArgs("")):
		fetched := args[len(args)-1]

		return gitread.IsCommitID(fetched) && joinArgs(args) == joinArgs(unpushedPastLogArgs(fetched))
	default:
		return false
	}
}

// allowedChange reports a removal command with arguments it may run with: removing or
// unlocking a worktree at a path, and deleting an item's own branch at a commit.
func allowedChange(args []string) bool {
	if len(args) < 3 {
		return false
	}

	switch args[0] + " " + args[1] {
	case worktreeCmd + " remove":
		return allowedRemove(args[2:])
	case worktreeCmd + " unlock":
		return len(args) == 3 && isPathArg(args[2])
	case "update-ref -d":
		return len(args) == 4 && isBranchRef(args[2]) && gitread.IsCommitID(args[3])
	default:
		return false
	}
}

// allowedCommitTimes reports a commit-times run: the fixed words, then one or more full
// commit IDs and nothing else.
func allowedCommitTimes(args []string) bool {
	head := commitTimesCmd()
	if len(args) <= len(head) || joinArgs(args[:len(head)]) != joinArgs(head) {
		return false
	}

	for _, oid := range args[len(head):] {
		if !gitread.IsCommitID(oid) {
			return false
		}
	}

	return true
}

// allowedLookup reports a read-only lookup Ensure makes: whether an item's branch or a
// remote-tracking branch exists, and which branch a remote's HEAD points at.
func allowedLookup(args []string) bool {
	switch {
	case len(args) == 4 && joinArgs(args[:3]) == joinArgs(revParseArgs("")[:3]):
		return isOwnBranchRef(args[3]) || isTrackingRef(args[3])
	case len(args) == 3 && joinArgs(args[:2]) == joinArgs(symbolicRefArgs("")[:2]):
		return isRemoteHead(args[2])
	case len(args) == 5 && joinArgs(args) == joinArgs(lsRemoteArgs(args[3])):
		return gitread.ValidRemoteName(args[3])
	default:
		return false
	}
}

// isRemoteHead reports refs/remotes/<remote>/HEAD with a plain remote.
func isRemoteHead(ref string) bool {
	rest, ok := strings.CutPrefix(ref, remotesRef)
	if !ok {
		return false
	}

	remote, ok := strings.CutSuffix(rest, "/HEAD")

	return ok && gitread.ValidRemoteName(remote)
}

// isTrackingRef reports refs/remotes/<remote>/<branch> with a plain remote and branch.
func isTrackingRef(ref string) bool {
	rest, ok := strings.CutPrefix(ref, remotesRef)
	if !ok {
		return false
	}

	remote, branch, ok := strings.Cut(rest, "/")

	return ok && gitread.ValidRemoteName(remote) && gitread.ValidBranch(branch)
}

// allowedRemove reports the arguments after `worktree remove` that may run: a path, with
// at most a single --force before it.
func allowedRemove(rest []string) bool {
	if len(rest) == 2 && rest[0] == "--force" {
		rest = rest[1:]
	}

	return len(rest) == 1 && isPathArg(rest[0])
}

// isPathArg reports a non-empty argument that cannot be read as an option.
func isPathArg(arg string) bool {
	return arg != "" && !strings.HasPrefix(arg, "-")
}

// allowedBranchLookup reports a read-only question about a commit a branch points at, or a
// worktree's HEAD: how many of its commits no remote-tracking branch has, nor the commit
// the worktree was made at, and whether it is an ancestor of another commit.
func allowedBranchLookup(args []string) bool {
	switch {
	case len(args) > 0 && args[0] == "rev-list":
		return allowedUnpushedCount(args)
	case len(args) == 4 && args[0] == "merge-base":
		return gitread.IsCommitID(args[2]) && gitread.IsCommitID(args[3]) && joinArgs(args) == joinArgs(ancestorArgs(args[2], args[3]))
	default:
		return false
	}
}

// allowedUnpushedCount reports a count of the commits on a branch's commit that no
// remote-tracking branch has, or on a commit or HEAD that neither those nor the commit the
// worktree was made at has.
func allowedUnpushedCount(args []string) bool {
	switch len(args) {
	case len(branchUnpushedArgs("")):
		return gitread.IsCommitID(args[2]) && joinArgs(args) == joinArgs(branchUnpushedArgs(args[2]))
	case len(unpushedPastArgs("", "")):
		return (args[3] == headRef || gitread.IsCommitID(args[3])) && gitread.IsCommitID(args[6]) &&
			joinArgs(args) == joinArgs(unpushedPastArgs(args[3], args[6]))
	default:
		return false
	}
}

// isBranchRef reports refs/heads/<branch> with a well-formed branch name.
func isBranchRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, headsPrefix)

	return ok && gitread.ValidBranch(name)
}

// isOwnBranchRef reports refs/heads/worktree-<name>, where name is a single plain path
// component, so no other branch and no other kind of ref can be deleted.
func isOwnBranchRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, headsPrefix+ownBranchPrefix)

	return ok && name != "" && !strings.ContainsAny(name, "/\\ ~^:?*[") && !strings.Contains(name, "..") &&
		!strings.HasPrefix(name, ".") && !strings.HasSuffix(name, ".lock")
}

// joinArgs joins an argument list with NULs, which cannot appear in an argument.
func joinArgs(args []string) string {
	return strings.Join(args, "\x00")
}

// statusEntry is one file of a status, its two status letters and its path, each a slice of
// git's output.
type statusEntry struct {
	code, path []byte
}

// compareEntries orders entries by path, then by status letters.
func compareEntries(a, b statusEntry) int {
	return cmp.Or(bytes.Compare(a.path, b.path), bytes.Compare(a.code, b.code))
}

// changeCount is how many files a status names, and how many of those are missing from the
// folder: git's " D", a tracked file the index has just as HEAD has it, gone from the
// worktree, as a removal that stopped partway leaves them.
type changeCount struct {
	all, missing int
}

// missingCode is the status of a file missing from the folder that the index has as HEAD
// has it.
const missingCode = " D"

// onlyMissing reports a status whose every file is missing from the folder: HEAD has each
// one as it was, so removing the worktree loses none of them.
func (c changeCount) onlyMissing() bool { return c.all > 0 && c.missing == c.all }

// readStatus reads `git status --porcelain=v1 -z` output: how many files it names, and
// how many of them are missing from the folder (missingCode), and the first n of them by
// path, never nil. Each entry is its two status letters, a space, and its path, which -z
// leaves unquoted; a rename or copy entry is followed by its source path, which is no file
// of its own. Only the first n are kept as it reads, in order, each file past them only
// counted, so a status naming tens of thousands of files costs little more than counting
// them.
func readStatus(out []byte, n int) (changeCount, []FileEntry) {
	var count changeCount

	first := firstEntries{n: n, kept: make([]statusEntry, 0, n)}
	skip := false

	for field := range bytes.SplitSeq(out, []byte{0}) {
		switch {
		case skip:
			skip = false
		case len(field) < len("XY "):
			continue
		default:
			count.all++
			skip = field[0] == 'R' || field[0] == 'C' || field[1] == 'R' || field[1] == 'C'

			if string(field[:2]) == missingCode {
				count.missing++
			}

			first.offer(statusEntry{code: field[:2], path: field[3:]})
		}
	}

	return count, first.files()
}

// firstEntries keeps the first n status entries it is offered, by path, in order.
type firstEntries struct {
	n    int
	kept []statusEntry
}

// offer keeps e when it is among the first n offered so far, letting go of the one past
// them.
func (f *firstEntries) offer(e statusEntry) {
	full := len(f.kept) == f.n
	if full && (f.n == 0 || compareEntries(e, f.kept[f.n-1]) >= 0) {
		return
	}

	at, _ := slices.BinarySearchFunc(f.kept, e, compareEntries)
	if !full {
		f.kept = append(f.kept, e)
	}

	copy(f.kept[at+1:], f.kept[at:len(f.kept)-1])
	f.kept[at] = e
}

// files returns the entries kept, as files, never nil.
func (f *firstEntries) files() []FileEntry {
	files := make([]FileEntry, 0, len(f.kept))
	for _, e := range f.kept {
		files = append(files, FileEntry{Code: string(e.code), Path: string(e.path)})
	}

	return files
}

// gitRefused reports whether err is a process exit with a non-zero status (git ran and
// refused), as opposed to a failure to run git at all or a canceled context.
func gitRefused(ctx context.Context, err error) bool {
	return ctx.Err() == nil && execpath.ExitCode(err) > 0
}

// guarded reports err as gitread's guards refusing a command before git ran (a
// *guardError), which uierr.Message words.
func guarded(err error) bool {
	_, ok := errors.AsType[*guardError](err)

	return ok
}
