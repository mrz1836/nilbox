package core

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/pane"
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

// tidyTimeout is how long the tidy-up of a removed worktree's pane may take, Pane's answers
// included. Past it the pane is left as it is.
const tidyTimeout = 10 * time.Second

// tidyHolder names the tidy-up as what holds a folder's lock in Pane (withFolder).
const tidyHolder = "the tidy-up of a removed worktree's pane"

var (
	// errLaunchOpening is why the tidy-up leaves a removed worktree's pane while a launch is
	// opening in its folder.
	errLaunchOpening = errors.New("a launch is opening in the folder")

	// errFolderBack is why it leaves the pane of a folder that is there again, or can't be
	// looked at.
	errFolderBack = errors.New("the folder is there again")
)

// launchClaims tells whether a launch is opening in a folder now: launcher.FolderClaims.
type launchClaims interface {
	Opening(dir string) bool
}

// paneTidy is what the worktree service tells of each worktree a removal took
// (worktrees.RemovalNotifier): it archives that folder's pane in Pane, so Pane keeps no pane
// of a folder that is gone, while the item's next launch brings the pane back by the ref its
// launch recorded. It reaches Pane through the app's one paneAccess, under the folder's lock
// there.
type paneTidy struct {
	panes *paneAccess

	// claims are the launcher's claims on the folders its launches open in. Core sets them
	// once the launcher is built, before any work starts; nil reads none.
	claims launchClaims

	log *slog.Logger
}

var _ worktrees.RemovalNotifier = (*paneTidy)(nil)

// Removed archives the panes Pane lists at path that the app adopted
// (pane.Launcher.ArchiveFolder), path being a worktree the app has just removed, within
// tidyTimeout. It never starts Pane, and asks it nothing when a launch is opening in the
// folder (the launcher claims it, or holds its lock in Pane, which is never waited for) or
// the folder is there again, made by a launch since the removal: that pane may run the
// launch's agent, which an archive would stop. A refusal (an agent still mid-turn, a tab's
// unsent input) or a failure leaves the pane and is logged; the removal stays done.
func (t *paneTidy) Removed(ctx context.Context, path string) {
	ctx, cancel := context.WithTimeout(ctx, tidyTimeout)
	defer cancel()

	archived, err := t.archive(ctx, path)
	t.logged(ctx, path, archived, err)
}

// archive archives the adopted panes of path, the removed folder, unless a launch is opening
// there or the folder is there again, and returns their IDs.
func (t *paneTidy) archive(ctx context.Context, path string) ([]string, error) {
	if t.claims != nil && t.claims.Opening(path) {
		return nil, errLaunchOpening
	}

	var archived []string

	err := t.panes.withFolder(path, tidyHolder, func() error {
		if _, statErr := os.Lstat(path); !errors.Is(statErr, fs.ErrNotExist) {
			return errFolderBack
		}

		var archiveErr error

		archived, archiveErr = t.panes.pane.ArchiveFolder(ctx, path)

		return archiveErr
	})

	return archived, err
}

// logged logs how the tidy-up of path went: the panes it archived, and why it left any.
func (t *paneTidy) logged(ctx context.Context, path string, archived []string, err error) {
	log := logging.Or(t.log)

	if len(archived) > 0 {
		log.InfoContext(ctx, "archived the pane of a removed worktree in Pane", "folder", path, "panes", archived)
	}

	_, refused := errors.AsType[pane.RefusedError](err)

	switch {
	case err == nil:
	case errors.Is(err, errFolderBusy), errors.Is(err, errLaunchOpening):
		log.InfoContext(ctx, "left the pane of a removed worktree in Pane: a launch is opening in its folder",
			"folder", path, "error", err)
	case errors.Is(err, errFolderBack):
		log.InfoContext(ctx, "left the pane of a removed worktree in Pane: its folder is there again", "folder", path)
	case errors.Is(err, pane.ErrNotInstalled), errors.Is(err, pane.ErrTooOld), errors.Is(err, pane.ErrAppUnreadable),
		errors.Is(err, pane.ErrNeverStarted), errors.Is(err, pane.ErrNotRunning):
		log.DebugContext(ctx, "no Pane to tidy after a removed worktree", "folder", path, "error", err)
	case refused:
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
