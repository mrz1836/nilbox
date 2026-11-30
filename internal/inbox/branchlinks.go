package inbox

import (
	"context"
	"fmt"
	"slices"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/repo"
)

// The pull requests opened from an issue's worktree. GitHub links a pull request to the
// issue it closes from the closing keywords in its description, which it reads only for one
// whose base is the repository's default branch, or from a link someone made by hand. A
// launch on an issue works in the issue's own worktree, on its branch
// (item.WorktreeBranch, worktree-issue-<n>), and the pull request the agent opens from it
// into another base, as in a repository whose work merges into a development branch,
// GitHub never links, whatever its description says. The branch still says which issue it
// is for, so a snapshot links the two as well (ClosingLinkBranch), from the stored rows
// alone, asking GitHub nothing: the issue's card says a fix is in progress or merged, and
// the pull request's names the issue, as for GitHub's own links. GitHub closes nothing when
// such a pull request merges, so the follow of a merge never reads its issue
// (closeQueue.closes).

// issueBranchPattern is the LIKE pattern ListBranchPulls matches an issue's worktree branch
// with, held to its exact name by item.ParseWorktreeBranch.
const issueBranchPattern = item.WorktreeBranchPrefix + string(item.KindIssue) + "-%"

// branchPulls are the stored pull requests opened from an issue's worktree branch, by the
// issue's item.Ref key: its repository, which is the pull request's own, and its number.
type branchPulls map[string][]storedClosingPull

// attachBranchPulls gives each issue among rows, the account's with accountID, the stored
// pull requests opened from its worktree branch. With no issue among rows it reads nothing.
func attachBranchPulls(ctx context.Context, q *queries.Queries, accountID int64, rows []itemRow) error {
	if !slices.ContainsFunc(rows, func(r itemRow) bool { return r.Kind == item.KindIssue }) {
		return nil
	}

	pulls, err := loadBranchPulls(ctx, q, accountID)
	if err != nil {
		return err
	}

	pulls.attach(rows)

	return nil
}

// loadBranchPulls reads the account's stored pull requests, listed or not, open or merged,
// whose head is an issue's worktree branch, keyed by the issue.
func loadBranchPulls(ctx context.Context, q *queries.Queries, accountID int64) (branchPulls, error) {
	rows, err := q.ListBranchPulls(ctx, queries.ListBranchPullsParams{AccountID: accountID, BranchPattern: issueBranchPattern})
	if err != nil {
		return nil, fmt.Errorf("read the pull requests opened from issues' worktrees: %w", err)
	}

	out := branchPulls{}

	for _, r := range rows {
		kind, number, ok := item.ParseWorktreeBranch(r.HeadRef)
		if !ok || kind != item.KindIssue {
			continue
		}

		name := repo.Name{Owner: r.RepoOwner, Repo: r.RepoName}
		key := item.Ref{Repo: name, Number: number}.Key()

		out[key] = append(out[key], storedClosingPull{
			Repo: name.String(), Number: int(r.Number), Title: r.Title, URL: r.URL,
			Merged: r.State == github.StateMerged, Draft: r.IsDraft,
			AuthorLogin: r.AuthorLogin, AuthorType: r.AuthorType, AuthorAssociation: r.AuthorAssociation,
			Fork: r.IsCrossRepository,
		})
	}

	return out, nil
}

// attach gives each issue among rows the pull requests opened from its worktree branch.
func (b branchPulls) attach(rows []itemRow) {
	if len(b) == 0 {
		return
	}

	for i := range rows {
		r := &rows[i]
		if r.Kind != item.KindIssue {
			continue
		}

		r.BranchPulls = b[item.Ref{Repo: repo.Name{Owner: r.RepoOwner, Repo: r.RepoName}, Number: r.Number}.Key()]
	}
}
