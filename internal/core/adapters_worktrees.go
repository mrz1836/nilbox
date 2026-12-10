package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/pane"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/shellenv"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// worktreeRunner returns the runner the worktree service runs git with: search's
// execpath.Exec with git's terminal prompts off, so a fetch that needs a password fails at
// once rather than waiting for an answer no one can give.
func worktreeRunner(search execpath.Search) execpath.Exec {
	return execpath.Exec{Search: search, Env: shellenv.With(os.Environ(), "GIT_TERMINAL_PROMPT", "0")}
}

// worktreeTerminal opens the terminal in a worktree for the worktree service, once the
// terminal is built: the service is built before the launcher, whose opener the terminal
// opens through. It is set once, before any work starts.
type worktreeTerminal struct {
	opener scriptrun.FolderOpener
}

// OpenFolder opens the terminal in dir, once there is one, as scriptrun.FolderScript, the
// script that runs nothing there.
func (w *worktreeTerminal) OpenFolder(ctx context.Context, dir string) error {
	if w.opener == nil {
		return uierr.New("Your terminal can't be opened here.", scriptrun.ErrNoFolderTerminal)
	}

	return w.opener.OpenFolder(ctx, scriptrun.FolderScript, dir)
}

// How the tidy-up after a removal runs: a batch of removed folders, one listing of Pane's
// panes and their archives, gets tidyBatch; a folder whose pane Pane kept for an agent still
// busy is tried again tidyRetryAfter later, up to tidyRetries times; and tidyQueue folders at
// most wait for a batch.
const (
	tidyBatch      = 10 * time.Second
	tidyRetryAfter = 150 * time.Second
	tidyRetries    = 2
	tidyQueue      = 256
)

// tidyHolder names the tidy-up as what holds a folder's lock in Pane (withFolder).
const tidyHolder = "the tidy-up of a removed worktree's pane"

// errFolderBack is why the tidy-up leaves the pane of a folder that is there again, or can't
// be looked at.
var errFolderBack = errors.New("the folder is there again")

// PaneTidy archives in Pane the pane of each worktree the app removes, so Pane keeps no pane
// of a folder that is gone, while the item's next launch brings the pane back by the ref its
// launch recorded. The worktree service tells it of each removal (Removed), which it only
// queues; its worker (Run), which the desktop shell runs to the app's quit, archives them. It
// reaches Pane through the app's one paneAccess, under each folder's lock there.
type PaneTidy struct {
	panes *paneAccess
	log   *slog.Logger
	queue chan tidyJob
}

// tidyJob is a removed folder whose pane waits to be archived: how many times Pane kept it
// for an agent still busy, and when to try again after such a refusal.
type tidyJob struct {
	path    string
	refused int
	due     time.Time
}

var _ worktrees.RemovalNotifier = (*PaneTidy)(nil)

// newPaneTidy returns the tidy-up over panes, logging to logger.
func newPaneTidy(panes *paneAccess, logger *slog.Logger) *PaneTidy {
	return &PaneTidy{panes: panes, log: logger, queue: make(chan tidyJob, tidyQueue)}
}

// Removed queues path, a worktree the app has just removed, for Run, and returns at once:
// the removal never waits on Pane. With the queue full, as with Pane stuck behind hundreds of
// removals, the folder's pane is left, which is logged.
func (t *PaneTidy) Removed(ctx context.Context, path string) {
	select {
	case t.queue <- tidyJob{path: path}:
	default:
		logging.Or(t.log).WarnContext(ctx, "too many removed worktrees wait for their panes to be archived in Pane; "+
			"this one's is left", "folder", path)
	}
}

// Run archives the panes of the folders Removed queued, a batch at a time (every folder
// queued by then, and the retries due), until ctx ends, and returns once the batch under way
// has: the app's quit cancels it and waits for it, and what is still queued is left. Each
// batch gets tidyBatch, with one listing of Pane's panes (pane.Launcher.ListRunning), and
// never starts Pane. A folder is left, Pane asked nothing about it, when it is there again
// (made by a launch since the removal: that pane may run the launch's agent, which an archive
// would stop) or something holds its lock in Pane (a launch or Open in terminal, never waited
// for). Otherwise its adopted panes are archived (pane.Launcher.ArchiveAt). One Pane keeps
// for an agent still busy, as it does for a minute or two after the agent exits, is tried
// again, every check made again; any other refusal (a tab's unsent input) or failure leaves
// it, and is logged.
func (t *PaneTidy) Run(ctx context.Context) {
	var later []tidyJob

	for {
		batch, ok := t.next(ctx, &later)
		if !ok {
			return
		}

		for _, job := range t.tidy(ctx, batch) {
			if job.refused == tidyRetries {
				t.logged(ctx, job.path, nil, fmt.Errorf("refused %d times: %w", job.refused+1, pane.ErrAgentBusy))

				continue
			}

			job.refused++
			job.due = time.Now().Add(tidyRetryAfter)
			later = append(later, job)

			logging.Or(t.log).InfoContext(ctx, "Pane kept the pane of a removed worktree while its agent is busy; "+
				"trying again later", "folder", job.path, "in", tidyRetryAfter)
		}
	}
}

// next waits for a folder Removed queues, or for the first retry in later to fall due, and
// returns the batch: every folder queued by then and every retry due, each folder once. It
// reports false once ctx ends.
func (t *PaneTidy) next(ctx context.Context, later *[]tidyJob) ([]tidyJob, bool) {
	var wake <-chan time.Time

	if len(*later) > 0 {
		first := slices.MinFunc(*later, func(a, b tidyJob) int { return a.due.Compare(b.due) })
		timer := time.NewTimer(time.Until(first.due))

		defer timer.Stop()

		wake = timer.C
	}

	var batch []tidyJob

	select {
	case <-ctx.Done():
		return nil, false
	case job := <-t.queue:
		batch = append(batch, job)
	case <-wake:
	}

	for queued := true; queued; {
		select {
		case job := <-t.queue:
			batch = append(batch, job)
		default:
			queued = false
		}
	}

	now := time.Now()
	waiting := (*later)[:0]

	for _, job := range *later {
		if job.due.After(now) {
			waiting = append(waiting, job)
		} else {
			batch = append(batch, job)
		}
	}

	*later = waiting

	return onceEach(batch), true
}

// onceEach is batch with each folder once, its first job kept.
func onceEach(batch []tidyJob) []tidyJob {
	seen := map[string]bool{}

	return slices.DeleteFunc(batch, func(job tidyJob) bool {
		key := paths.Resolved(job.path)
		if seen[key] {
			return true
		}

		seen[key] = true

		return false
	})
}

// tidy archives the panes of batch's folders within tidyBatch, with one listing of Pane's
// panes, which it asks only when a folder is still gone, and returns the jobs Pane refused for
// an agent still busy. It logs the rest.
func (t *PaneTidy) tidy(ctx context.Context, batch []tidyJob) []tidyJob {
	ctx, cancel := context.WithTimeout(ctx, tidyBatch)
	defer cancel()

	gone := t.stillGone(ctx, batch)
	if len(gone) == 0 {
		return nil
	}

	panes, err := t.panes.pane.ListRunning(ctx)
	if err != nil {
		for _, job := range gone {
			t.logged(ctx, job.path, nil, err)
		}

		return nil
	}

	var busy []tidyJob

	for _, job := range gone {
		if ctx.Err() != nil {
			t.logged(ctx, job.path, nil, ctx.Err())

			continue
		}

		archived, archiveErr := t.archive(ctx, job.path, panes)
		if errors.Is(archiveErr, pane.ErrAgentBusy) {
			busy = append(busy, job)
			archiveErr = nil
		}

		t.logged(ctx, job.path, archived, archiveErr)
	}

	return busy
}

// stillGone is batch less the folders there again, which it logs: Pane is asked nothing about
// those.
func (t *PaneTidy) stillGone(ctx context.Context, batch []tidyJob) []tidyJob {
	return slices.DeleteFunc(batch, func(job tidyJob) bool {
		if back(job.path) {
			t.logged(ctx, job.path, nil, errFolderBack)

			return true
		}

		return false
	})
}

// archive archives the adopted panes of panes at path, under path's lock in Pane, unless
// something else holds that lock or the folder is there again, and returns their IDs.
func (t *PaneTidy) archive(ctx context.Context, path string, panes []pane.PaneInfo) ([]string, error) {
	var archived []string

	err := t.panes.withFolder(path, tidyHolder, func() error {
		if back(path) {
			return errFolderBack
		}

		var archiveErr error

		archived, archiveErr = t.panes.pane.ArchiveAt(ctx, panes, path)

		return archiveErr
	})

	return archived, err
}

// back reports whether the folder at path is there again, or can't be looked at.
func back(path string) bool {
	_, err := os.Lstat(path)

	return !errors.Is(err, fs.ErrNotExist)
}

// logged logs how the tidy-up of path went: the panes it archived, and why it left any.
func (t *PaneTidy) logged(ctx context.Context, path string, archived []string, err error) {
	log := logging.Or(t.log)

	if len(archived) > 0 {
		log.InfoContext(ctx, "archived the pane of a removed worktree in Pane", "folder", path, "panes", archived)
	}

	busy, held := errors.AsType[folderBusyError](err)
	_, refused := errors.AsType[pane.RefusedError](err)

	switch {
	case err == nil:
	case held:
		log.InfoContext(ctx, "left the pane of a removed worktree in Pane: something else holds its folder there",
			"folder", path, "holder", busy.Holder)
	case errors.Is(err, errFolderBack):
		log.InfoContext(ctx, "left the pane of a removed worktree in Pane: its folder is there again", "folder", path)
	case errors.Is(err, pane.ErrNotInstalled), errors.Is(err, pane.ErrTooOld), errors.Is(err, pane.ErrAppUnreadable),
		errors.Is(err, pane.ErrNeverStarted), errors.Is(err, pane.ErrNotRunning):
		log.DebugContext(ctx, "no Pane to tidy after a removed worktree", "folder", path, "error", err)
	case errors.Is(err, context.Canceled):
		log.DebugContext(ctx, "the app quit before a removed worktree's pane was archived in Pane", "folder", path)
	case refused, errors.Is(err, pane.ErrAgentBusy):
		log.InfoContext(ctx, "Pane kept the pane of a removed worktree; it stays until archived in Pane",
			"folder", path, "error", err)
	default:
		log.WarnContext(ctx, "could not archive the pane of a removed worktree in Pane", "folder", path, "error", err)
	}
}

// sweepSettings is the part of the settings the worktree service reads.
func sweepSettings(s settings.Settings) worktrees.SweepSettings {
	return worktrees.SweepSettings{
		CloneRoot: s.CloneRoot, CloneLocations: s.CloneLocations, AutoCleanup: s.WorktreeAutoCleanup,
		ReviewCleanup: s.WorktreeReviewCleanup, Branches: s.Branches,
	}
}

// itemStates reads the state of the pull requests and issues worktrees are linked to,
// with the GitHub CLI's token, for the worktree service.
type itemStates struct {
	tokens github.Tokens
	client *github.Client

	// inbox, when set, records each state read, as the inbox's own reads do, in the order
	// the read went out; logger hears a record that failed.
	inbox  *inbox.Store
	logger *slog.Logger
}

// ItemStates asks GitHub about refs. A token GitHub refuses is borrowed again once.
func (s itemStates) ItemStates(ctx context.Context, refs []item.Ref) (map[string]worktrees.ItemState, error) {
	read := startRead(s.inbox)

	states, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (map[string]github.ItemState, error) {
		return s.client.FetchItemStates(ctx, tok, refs)
	})
	if err != nil {
		return nil, err
	}

	noteStates(ctx, s.inbox, read, refs, states, logging.Or(s.logger))

	out := make(map[string]worktrees.ItemState, len(states))
	for key, state := range states {
		out[key] = worktreeState(state)
	}

	return out, nil
}

// LinkStates asks GitHub about refs, as ItemStates does, and in the same requests about
// the pull requests whose head branch had each name heads asks about. A token GitHub
// refuses is borrowed again once.
func (s itemStates) LinkStates(ctx context.Context, refs []item.Ref, heads []worktrees.HeadQuery,
) (worktrees.LinkAnswer, error) {
	read := startRead(s.inbox)

	asks := make([]github.HeadQuery, 0, len(heads))
	for _, h := range heads {
		asks = append(asks, github.HeadQuery{Repo: h.Repo, Branch: h.Branch})
	}

	type answer struct {
		states map[string]github.ItemState
		heads  map[string][]github.HeadPR
	}

	got, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (answer, error) {
		states, prs, fetchErr := s.client.FetchLinkStates(ctx, tok, refs, asks)

		return answer{states: states, heads: prs}, fetchErr
	})
	if err != nil {
		return worktrees.LinkAnswer{}, err
	}

	noteStates(ctx, s.inbox, read, refs, got.states, logging.Or(s.logger))

	out := worktrees.LinkAnswer{
		Items: make(map[string]worktrees.ItemState, len(got.states)),
		Heads: make(map[worktrees.BranchKey][]worktrees.HeadPR, len(got.heads)),
	}

	for key, state := range got.states {
		out.Items[key] = worktreeState(state)
	}

	for _, h := range heads {
		prs := got.heads[github.HeadKey(h.Repo, h.Branch)]
		if len(prs) == 0 {
			continue
		}

		converted := make([]worktrees.HeadPR, 0, len(prs))
		for _, pr := range prs {
			converted = append(converted, worktrees.HeadPR{Number: pr.Number, State: worktreeState(pr.State), HeadRepo: pr.HeadRepo})
		}

		out.Heads[worktrees.BranchKey{Repo: h.Repo.Key(), Branch: h.Branch}] = converted
	}

	return out, nil
}

// MergedPullRequests asks GitHub which branch names were the head of a merged pull
// request. A token GitHub refuses is borrowed again once.
func (s itemStates) MergedPullRequests(ctx context.Context, queries []worktrees.BranchQuery,
) (map[worktrees.BranchKey][]worktrees.MergedPR, error) {
	asks := make([]github.BranchQuery, 0, len(queries))
	for _, q := range queries {
		asks = append(asks, github.BranchQuery{Repo: q.Repo, Branches: q.Branches})
	}

	answers, err := github.WithToken(ctx, s.tokens, func(tok github.Token) (map[string][]github.MergedPR, error) {
		return s.client.FetchMergedPullRequests(ctx, tok, asks)
	})
	if err != nil {
		return nil, err
	}

	out := map[worktrees.BranchKey][]worktrees.MergedPR{}

	for _, q := range queries {
		for _, branch := range q.Branches {
			if prs := answers[github.MergedKey(q.Repo, branch)]; len(prs) > 0 {
				out[worktrees.BranchKey{Repo: q.Repo.Key(), Branch: branch}] = worktreeMerged(prs)
			}
		}
	}

	return out, nil
}

// worktreeMerged converts GitHub's merged pull requests for the worktree service.
func worktreeMerged(prs []github.MergedPR) []worktrees.MergedPR {
	out := make([]worktrees.MergedPR, 0, len(prs))
	for _, pr := range prs {
		out = append(out, worktrees.MergedPR{
			Number: pr.Number, Title: pr.Title, URL: pr.URL, MergedAt: pr.MergedAt, HeadOID: pr.HeadOID,
		})
	}

	return out
}

// worktreeState converts GitHub's answer about an item for the worktree service. An item
// GitHub reports neither merged nor closed is open. The viewer's latest review counts
// only when it approved the pull request or requested changes: one that only commented,
// or was dismissed, says nothing of whether the review is done.
func worktreeState(s github.ItemState) worktrees.ItemState {
	out := worktrees.ItemState{
		PullRequest: s.PullRequest, Title: s.Title, URL: s.URL, State: worktrees.ItemOpen, ClosedAt: s.ClosedAt,
		HeadOID: s.HeadOID, HeadRef: s.HeadRef,
	}

	if s.ViewerReview == github.ReviewStateApproved || s.ViewerReview == github.ReviewStateChangesRequested {
		out.ReviewedAt = s.ViewerReviewedAt
	}

	switch s.State {
	case github.StateMerged:
		out.State = worktrees.ItemMerged
	case github.StateClosed:
		out.State = worktrees.ItemClosed
	}

	return out
}
