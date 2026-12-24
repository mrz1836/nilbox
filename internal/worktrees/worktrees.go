// Package worktrees makes the worktrees coding sessions run in, keeps track of them, lists
// the git worktrees of the user's local clones, and removes them safely.
//
// The app makes one worktree per pull request or issue per clone, shared by every coding
// agent, in a hidden directory beside the clone (see ManagedRoot), on the item's own
// branch (worktree-pr-<n> or worktree-issue-<n>). A Maker makes or resumes it for a
// launch, and records it (see the worklog package). Every listing and sweep checks the
// records against git: a record whose worktree is gone is dropped, one whose worktree
// moved follows it, and a worktree on an item's branch with no record is recorded.
// Worktrees Claude Code made under a clone's .claude/worktrees before the app made them
// itself are found the same way and resumed where they are.
//
// Listing covers every git repository in the user's repository locations, directly inside
// the clone root or a folder location, or a clone location itself (the same scan clone
// resolution uses), so worktrees left by sessions started elsewhere show up too. Removal
// is deliberately narrow:
//
//   - Remove runs `git worktree remove` without --force, so git itself refuses a worktree
//     with uncommitted changes or a lock; when it refuses one only for its changes, and
//     they are all files missing from its folder that HEAD has as they were, as a removal
//     that stopped partway leaves them, Remove reads the status again and runs it with
//     --force, which loses nothing (see removeLossless);
//   - ForceRemove passes a single --force and only for an unlocked worktree with
//     uncommitted changes, so a locked worktree (usually a live agent session) is never
//     removed;
//   - a worktree a running process works in, whatever agent or tool it is, is never
//     removed (see the procs package);
//   - Unlock releases only a lock Claude Code wrote for a session that has certainly
//     ended, never a lock set by hand or one whose session may still run;
//   - StopDetached ends only a process left behind in a worktree, which no terminal runs and
//     whose starter has exited (see stop.go);
//   - the main worktree is never removed.
//
// A worktree made for a pull request or issue is linked to that item, and one on a pushed
// branch to the pull request that branch heads (see branchlink.go); GitHub says whether it
// is done. GitHub decides when a worktree is finished; git alone decides
// whether removing it is safe. CleanUp, CleanUpFinished, and the automatic Sweep remove a
// worktree only when its item is merged or closed, it has no uncommitted changes but files
// missing from its folder, every commit it has is on GitHub, and no session runs in it.
// Then they also delete its own
// worktree-<name> branch, and only while it still points at the commit checked. No other
// branch is ever deleted, and nothing on GitHub is touched. A commit is on GitHub by its
// commit ID, or by an identical copy of its change on a pushed branch (see copies.go); the
// sweep takes a worktree whose work is on GitHub only as copies, and its own branch may go,
// only once the pull request the copies went into merged (see copyjudge.go).
//
// Every git command runs as an argv `git -C <dir> ...` from a short allowlist, never
// through a shell. Only create.go fetches and adds worktrees; nothing changes a clone's
// own checkout.
package worktrees

import (
	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
)

// Snapshot is every repository in the repository locations that has linked worktrees, as
// the Worktrees view shows it. Every field is a plain value.
type Snapshot struct {
	// Roots are the repository locations, the clone root first, shown relative to home
	// with ~.
	Roots []string `json:"roots"`

	// Unread are the other locations the listing couldn't read, as on a drive that is
	// unplugged, with ~. Their clones aren't listed.
	Unread []string `json:"unread"`

	// Repos are the repositories with linked worktrees (or that could not be listed),
	// sorted by path.
	Repos []Repo `json:"repos"`

	// CleanCount is how many worktrees "Remove all clean" would remove.
	CleanCount int `json:"cleanCount"`

	// FinishedCount is how many worktrees "Clean up finished" would remove.
	FinishedCount int `json:"finishedCount"`

	// ReviewCount is how many worktrees are done on GitHub but hold work that is not.
	ReviewCount int `json:"reviewCount"`

	// WorktreeCount is how many linked worktrees the snapshot lists, the main worktrees
	// aside.
	WorktreeCount int `json:"worktreeCount"`

	// LinkError explains why the pull requests and issues could not be read from GitHub,
	// or is "". The worktrees are listed without their items then.
	LinkError string `json:"linkError"`

	// SessionsUnknown reports that the running processes could not be listed, so no
	// worktree shows a session, and the automatic cleanup removes none.
	SessionsUnknown bool `json:"sessionsUnknown"`

	// ListedAt is when the snapshot was taken, in RFC 3339.
	ListedAt string `json:"listedAt"`
}

// Stage is where a worktree stands with its pull request or issue.
type Stage string

// Stages of a worktree's pull request or issue, as Worktree.Stage reports them.
const (
	// StageNone is a worktree with no item, or one locked by hand.
	StageNone Stage = ""

	// StageInUse is a worktree a running process works in, or a running agent session
	// holds by its lock.
	StageInUse Stage = "in-use"

	// StageActive is a worktree whose pull request or issue is still open.
	StageActive Stage = "active"

	// StageFinished is a worktree whose item is done and that CleanUp removes without
	// losing anything.
	StageFinished Stage = "finished"

	// StageNeedsReview is a worktree whose item is done but that holds uncommitted
	// changes or commits that are not on GitHub, or whose state could not be read.
	StageNeedsReview Stage = "needs-review"
)

// LinkKind is how a worktree was linked to its pull request or issue.
type LinkKind string

// How a worktree was linked to its item, as Worktree.LinkedBy reports it.
const (
	// LinkNone is a worktree linked to no item.
	LinkNone LinkKind = ""

	// LinkName is a worktree linked by its record, the name of the folder the app or
	// Claude Code made it in (pr-<n>, issue-<n>), or an item's own branch
	// (worktree-pr-<n>, worktree-issue-<n>).
	LinkName LinkKind = "name"

	// LinkBranch is a worktree on a pushed branch, linked to the pull request that branch
	// heads in the repository it was pushed to.
	LinkBranch LinkKind = "branch"

	// LinkCopy is a worktree each of whose commits not on GitHub has an identical copy on
	// one pushed branch, linked to the pull request that branch heads.
	LinkCopy LinkKind = "copy"
)

// ItemStatus is whether a pull request or issue is open, merged, or closed.
type ItemStatus string

// Item states, as LinkedItem.State reports them.
const (
	ItemOpen   ItemStatus = "open"
	ItemMerged ItemStatus = "merged"
	ItemClosed ItemStatus = "closed"
)

// LinkedItem is the pull request or issue a worktree was made for, as GitHub reports it
// now.
type LinkedItem struct {
	Kind item.Kind `json:"kind"`

	// Owner and Name are the item's repository.
	Owner string `json:"owner"`
	Name  string `json:"name"`

	// Number is the item's number.
	Number int `json:"number"`

	Title string `json:"title"`
	URL   string `json:"url"`

	// State is ItemOpen, ItemMerged, or ItemClosed.
	State ItemStatus `json:"state"`

	// ClosedAt is when the item was merged or closed, in RFC 3339, or "" while open.
	ClosedAt string `json:"closedAt"`

	// HeadOID is a pull request's head commit, or "".
	HeadOID string `json:"headOid"`

	// HeadRef is a pull request's head branch, as in feature-x, or "".
	HeadRef string `json:"headRef"`

	// Launched reports a worktree the app launched a session in, which the automatic
	// cleanup looks after. Others are linked by their name or branch alone.
	Launched bool `json:"launched"`

	// Reviewed reports an open pull request the user approved or requested changes on
	// after the latest session the app launched in the worktree started, while Clean up
	// after reviewing is on (SweepSettings.ReviewCleanup): the review is done, so the
	// worktree is finished once it holds nothing that isn't on GitHub, and a later review
	// starts from a new worktree at the pull request's head then.
	Reviewed bool `json:"reviewed"`
}

// Session is a running process that works in a worktree. The processes it started there,
// such as a helper that keeps the Mac awake, are folded into it.
type Session struct {
	// PID is the process's ID.
	PID int `json:"pid"`

	// Command is its program's name, such as "codex", as the OS reports it. Claude Code's
	// program is named after its version, such as "2.1.319".
	Command string `json:"command"`

	// Agent is the coding agent when the process is a session the app follows, or "". A
	// followed session stands for the processes folded with it, such as the user's shell
	// it runs in.
	Agent agent.ID `json:"agent"`

	// By names the app's own run working there, as "⚡ Fix checks", or is "" for any other
	// process: an agent Autopilot runs in the background, which the process list leaves
	// out, as it leaves out the app's children and an orphan after a quit.
	By string `json:"by"`

	// Args is the process's whole command line on one line, cut short when long, as in
	// "/bin/sh -c while true; do sleep 1; done", or "" when it wasn't read: for the app's
	// own runs, and where Config.Describe is missing or couldn't read it.
	Args string `json:"args"`

	// Detached reports a process no terminal runs that the system's process manager
	// adopted (procs.Adopted): what started it has exited, as when a test's or a script's
	// child outlives the run that started it, or it runs as a background service. Nothing
	// the user can see holds it, but it still keeps the worktree from being removed.
	Detached bool `json:"detached"`

	// CanStop reports a detached process StopDetached ends: one left behind, which is no
	// followed agent, no app with a window, and has nothing under it with a terminal, as a
	// terminal multiplexer's server does.
	CanStop bool `json:"canStop"`
}

// name is what the session is called: its agent's name when the app follows it, else its
// program's.
func (s Session) name() string {
	if s.By != "" {
		return s.By
	}

	if a, err := agent.Lookup(s.Agent); err == nil && s.Agent != agent.Inherit {
		return a.Name
	}

	return s.Command
}

// done reports a merged or closed item.
func (i *LinkedItem) done() bool {
	return i != nil && (i.State == ItemMerged || i.State == ItemClosed)
}

// over reports an item the worktree's work is over for: done, or reviewed (Reviewed).
func (i *LinkedItem) over() bool {
	return i.done() || (i != nil && i.Reviewed)
}

// Repo is one clone in the repository locations and its worktrees.
type Repo struct {
	// Path is the clone's directory; pass it back to the removal and prune calls.
	Path string `json:"path"`

	// DisplayPath is Path relative to home with ~.
	DisplayPath string `json:"displayPath"`

	// Name is the clone directory's name.
	Name string `json:"name"`

	// HasStale reports worktree entries whose directories are gone, which Prune clears.
	HasStale bool `json:"hasStale"`

	// Error explains why the repository's worktrees could not be listed, or is "".
	Error string `json:"error"`

	// Worktrees lists the main worktree first, then the linked ones in git's order.
	Worktrees []Worktree `json:"worktrees"`
}

// Worktree is one row of the Worktrees view.
type Worktree struct {
	// Path is the worktree's directory as git reports it.
	Path string `json:"path"`

	// DisplayPath is Path relative to home with ~.
	DisplayPath string `json:"displayPath"`

	// Branch is the checked-out branch, or "" when detached.
	Branch string `json:"branch"`

	// Detached reports a detached HEAD.
	Detached bool `json:"detached"`

	// Main reports the repository's main worktree, which is never removable.
	Main bool `json:"main"`

	// Locked reports a `git worktree lock`; the agent locks a worktree while a session
	// runs in it.
	Locked bool `json:"locked"`

	// LockReason is the lock's reason, if any.
	LockReason string `json:"lockReason"`

	// AgentLock reports a lock the coding agent wrote for a session.
	AgentLock bool `json:"agentLock"`

	// StaleLock reports an agent lock whose session has certainly ended: its process is
	// gone, or the PID now belongs to a process that started later.
	StaleLock bool `json:"staleLock"`

	// CanUnlock reports a stale agent lock, which Unlock releases.
	CanUnlock bool `json:"canUnlock"`

	// Prunable reports an entry whose directory is gone.
	Prunable bool `json:"prunable"`

	// PrunableReason is git's explanation for Prunable.
	PrunableReason string `json:"prunableReason"`

	// Dirty reports uncommitted changes, counting untracked files.
	Dirty bool `json:"dirty"`

	// DirtyCount is the number of changed and untracked files.
	DirtyCount int `json:"dirtyCount"`

	// MissingCount is how many of those are files missing from the folder that HEAD has as
	// they were (git's " D"), as a removal that stopped partway leaves them. When they are
	// all of them, removing the worktree loses none of its files: such a worktree counts as
	// clean for Remove, CleanUp, and the sweep (see onlyMissing).
	MissingCount int `json:"missingCount"`

	// Files are the first 12 of those files by path, from the same status (rowFiles), which
	// the view shows before it reads the rest (Details). A clean worktree has none, and so
	// has one whose status couldn't be read.
	Files []FileEntry `json:"files"`

	// LastCommitUnix is the commit time of HEAD in Unix seconds, or 0 when unknown.
	LastCommitUnix int64 `json:"lastCommitUnix"`

	// Head is the commit the worktree has checked out.
	Head string `json:"head"`

	// Unpushed is how many commits on HEAD no remote-tracking branch has, nor the commit
	// the app made the worktree at, fetched from GitHub (worklog.Record.FetchedHead), or -1
	// when it could not be counted (or was not, for the main worktree).
	Unpushed int `json:"unpushed"`

	// OnGitHub reports that every commit the worktree has is on GitHub: none is missing
	// from the remote-tracking branches and the commit it was made at, or HEAD is its pull
	// request's head commit, which GitHub keeps, or the change of each that is has an
	// identical copy on GitHub (Copies), on a pushed branch or in the pull request it went
	// into. Unpushed still counts the commits missing by commit ID.
	OnGitHub bool `json:"onGitHub"`

	// Item is the pull request or issue the worktree was made for, or nil.
	Item *LinkedItem `json:"item"`

	// LinkedBy is how the worktree was linked to Item: by its record, its name, or an
	// item's own branch (LinkName), by the pushed branch it is on (LinkBranch), or by the
	// pushed branch its commits were copied onto (LinkCopy); "" with no item.
	LinkedBy LinkKind `json:"linkedBy"`

	// Copies says how its commits that aren't on GitHub compare with the pushed branches'
	// commits: whether they were copied onto one, by cherry-picking or rebasing them.
	Copies Copies `json:"copies"`

	// Stage is where the worktree stands.
	Stage Stage `json:"stage"`

	// OwnBranch reports that the checked-out branch is the worktree's own
	// worktree-<name> branch, which CleanUp deletes with it.
	OwnBranch bool `json:"ownBranch"`

	// Managed reports a worktree the app looks after: one it made (under the clone's
	// managed root), one Claude Code made under the clone's .claude/worktrees, or one the
	// app recorded.
	Managed bool `json:"managed"`

	// Legacy reports a worktree Claude Code made under the clone's .claude/worktrees.
	Legacy bool `json:"legacy"`

	// Agent is the agent of the latest session the app launched there, or "".
	Agent agent.ID `json:"agent"`

	// LastLaunchedAt is when that session started, in RFC 3339, or "".
	LastLaunchedAt string `json:"lastLaunchedAt"`

	// Launches counts the sessions the app launched there.
	Launches int `json:"launches"`

	// InUse lists the running processes that work in the worktree.
	InUse []Session `json:"inUse"`

	// CanRemove reports an unlocked linked worktree that Remove accepts: a clean one, or one
	// whose only changes are files missing from its folder, while the processes are listed.
	CanRemove bool `json:"canRemove"`

	// CanForceRemove reports an unlocked linked worktree with uncommitted changes that
	// ForceRemove accepts after the user confirms, other than files missing from its
	// folder alone, which Remove takes.
	CanForceRemove bool `json:"canForceRemove"`

	// CanCleanUp reports a finished worktree that CleanUp removes, with its own branch.
	CanCleanUp bool `json:"canCleanUp"`

	// Branches are the local branches a removal of the worktree can take with it: its own
	// worktree-<name> branch, and its pull request's own branch when the worktree has that
	// checked out. Each says whether it may go; which do is the user's choice.
	Branches []Branch `json:"branches"`

	// Error explains why the worktree's status could not be read, or is "".
	Error string `json:"error"`

	// fetched is the commit its record says the app made it at, fetched from GitHub
	// (worklog.Record.FetchedHead), or "": the commits it reaches count as on GitHub, its
	// own branch's too. The window never sees it.
	fetched string

	// copies is what the listing found of the copies of its commits not on GitHub, which
	// Copies shows (see copyjudge.go). The window never sees it.
	copies copyState
}

// onlyMissing reports a worktree whose only uncommitted changes are files missing from its
// folder: HEAD has each one as it was, so removing it loses none of them.
func (wt *Worktree) onlyMissing() bool {
	return changeCount{all: wt.DirtyCount, missing: wt.MissingCount}.onlyMissing()
}

// nothingUncommitted reports a worktree whose folder holds nothing uncommitted a removal
// would lose: it is clean, or its only changes are files missing from it (onlyMissing).
func (wt *Worktree) nothingUncommitted() bool {
	return !wt.Dirty || wt.onlyMissing()
}

// rowFiles is how many of a worktree's changed files its row lists (Worktree.Files).
const rowFiles = 12

// FileEntry is one changed or untracked file in a worktree, as git status reports it.
type FileEntry struct {
	// Code is git's two status letters for the file, the index's then the worktree's, as
	// in " M", "A ", "R ", "UU", or "??" (git status --porcelain).
	Code string `json:"code"`

	// Path is the file's path in the worktree: for a rename or a copy, its new one.
	Path string `json:"path"`
}

// BranchKind is why the app offers to delete a branch.
type BranchKind string

// Why the app offers to delete a branch.
const (
	// BranchOwn is a worktree's own worktree-<name> branch.
	BranchOwn BranchKind = "own"

	// BranchPullRequest is a pull request's own branch, checked out in its worktree.
	BranchPullRequest BranchKind = "pullRequest"

	// BranchMerged is a clone's branch whose pull request merged.
	BranchMerged BranchKind = "merged"
)

// Branch is a local branch the app offers to delete.
type Branch struct {
	// Name is the branch, as in feature-x.
	Name string `json:"name"`

	// Head is the commit it points at; it is deleted only while it still does.
	Head string `json:"head"`

	// Kind is why it is offered.
	Kind BranchKind `json:"kind"`

	// Deletable reports that nothing on it would be lost, every commit on it being on
	// GitHub, and that nothing protects it.
	Deletable bool `json:"deletable"`

	// Reason says why it may not go, or is "".
	Reason string `json:"reason"`
}

// Pick is one worktree a bulk removal or cleanup takes, as the user ticked it: its clone,
// its directory, and the branches to delete with it.
type Pick struct {
	RepoPath string   `json:"repoPath"`
	Path     string   `json:"path"`
	Branches []string `json:"branches"`
}

// MergedBranch is a clone's local branch whose pull request merged.
type MergedBranch struct {
	// RepoPath is the clone, and DisplayRepo it with ~ for the home directory.
	RepoPath    string `json:"repoPath"`
	DisplayRepo string `json:"displayRepo"`

	// Branch is the branch, of kind BranchMerged.
	Branch Branch `json:"branch"`

	// PullRequest is the merged pull request it was the head of.
	PullRequest MergedPullRequest `json:"pullRequest"`

	// Unpushed counts the commits on it that are neither in its pull request nor on
	// GitHub, when they alone keep it (-1 when they couldn't be counted), and is 0
	// otherwise. The window offers such a branch only once the user asks, and deletes it
	// only once they confirm they don't need those commits: DeleteBranches deletes a pick
	// at the commit offered whatever it holds, and its result names that commit, which
	// brings the branch back until git prunes it.
	Unpushed int `json:"unpushed"`
}

// MergedPullRequest is a merged pull request, as the cleanup of merged branches shows it.
type MergedPullRequest struct {
	// Repo names its repository, as in acme-org/example-repo.
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`

	// MergedAt is when it merged, in RFC 3339.
	MergedAt string `json:"mergedAt"`
}

// BranchPick is one branch the user ticked to delete: its clone, its name, and the commit
// it pointed at when it was offered.
type BranchPick struct {
	RepoPath string `json:"repoPath"`
	Name     string `json:"name"`
	Head     string `json:"head"`
}

// BranchResult is the outcome of deleting one branch.
type BranchResult struct {
	// RepoPath is the clone, and DisplayRepo it with ~ for the home directory.
	RepoPath    string `json:"repoPath"`
	DisplayRepo string `json:"displayRepo"`
	Name        string `json:"name"`

	// Head is the commit it pointed at, which restores it: git branch <name> <head>.
	Head string `json:"head"`

	// Deleted reports whether it was deleted, and Reason why not, or is "".
	Deleted bool   `json:"deleted"`
	Reason  string `json:"reason"`
}

// RemoveResult is the outcome of removing one worktree in a bulk removal.
type RemoveResult struct {
	// RepoPath is the clone the worktree belongs to.
	RepoPath string `json:"repoPath"`

	// Path is the worktree's directory.
	Path string `json:"path"`

	// DisplayPath is Path relative to home with ~.
	DisplayPath string `json:"displayPath"`

	// Removed reports whether the worktree was removed.
	Removed bool `json:"removed"`

	// DeletedBranches are the branches deleted with the worktree.
	DeletedBranches []string `json:"deletedBranches"`

	// Item names the pull request or issue a cleaned-up worktree was for, e.g.
	// "acme-org/example-repo#184", or is "".
	Item string `json:"item"`

	// Reason explains why it was not removed, or why its branch was kept, or is "".
	Reason string `json:"reason"`
}

// Cleanup is one worktree the app cleaned up, as the Worktrees view's history shows it.
type Cleanup struct {
	// ID identifies the record.
	ID int64 `json:"id"`

	// CleanedAt is when the worktree was removed, in RFC 3339.
	CleanedAt string `json:"cleanedAt"`

	// Automatic reports a cleanup by the sweep rather than by the user.
	Automatic bool `json:"automatic"`

	// Repo is the clone's directory name.
	Repo string `json:"repo"`

	// Worktree is the worktree's directory name, e.g. "pr-184".
	Worktree string `json:"worktree"`

	// DisplayPath was the worktree's path relative to home with ~.
	DisplayPath string `json:"displayPath"`

	// DeletedBranch is the branch deleted with it, or "" when it was kept.
	DeletedBranch string `json:"deletedBranch"`

	// Head is the commit it had checked out, which is on GitHub.
	Head string `json:"head"`

	// Item is the pull request or issue it was for, or nil.
	Item *LinkedItem `json:"item"`
}

// SweepReport is what the latest automatic sweep found and did.
type SweepReport struct {
	// Seq numbers the sweeps since the app started, from 1; 0 means none has run yet.
	Seq int `json:"seq"`

	// At is when the sweep finished, in RFC 3339, or "".
	At string `json:"at"`

	// Enabled reports whether automatic cleanup was on, after merging or after reviewing.
	Enabled bool `json:"enabled"`

	// Cleaned lists the worktrees the sweep removed.
	Cleaned []RemoveResult `json:"cleaned"`

	// Failed lists the worktrees it tried to remove and could not, with why.
	Failed []RemoveResult `json:"failed"`

	// Leftover is how many worktrees are done on GitHub but still on disk and not in use,
	// so the user may want to look at them.
	Leftover int `json:"leftover"`

	// WorktreeCount is how many linked worktrees the clones in the repository locations have
	// once the sweep is done, as a listing's Snapshot.WorktreeCount would count them. It
	// is read from each clone's git directory, without running git.
	WorktreeCount int `json:"worktreeCount"`

	// Error explains why the sweep could not run, or is "".
	Error string `json:"error"`
}
