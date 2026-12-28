package core

import (
	"context"

	"github.com/mrz1836/nilbox/internal/advisories"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/forkclones"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/trash"
)

// forkAdvisories says where the advisory of a private fork stands (forkclones.Advisories).
type forkAdvisories struct {
	service *advisories.Service
}

// Standing returns it as last read, or read again first with read.
func (a forkAdvisories) Standing(ctx context.Context, fork repo.Name, read bool) (forkclones.Standing, error) {
	st, err := advisories.StandingOf(ctx, a.service, fork, read)
	if err != nil {
		return forkclones.Standing{}, err
	}

	return forkclones.Standing{State: string(st.State), Over: st.Over(), Merged: st.Merged, Problem: st.Problem}, nil
}

// landedClient is what forkPublic asks GitHub. The GitHub client is one.
type landedClient interface {
	Landed(ctx context.Context, tok github.Token, r repo.Name, oid string) (bool, error)
}

// forkPublic says whether a public repository's default branch holds a commit
// (forkclones.Public), counted as the advisories' share of the API budget.
type forkPublic struct {
	tokens github.Tokens
	client landedClient
}

// Landed asks GitHub.
func (p forkPublic) Landed(ctx context.Context, r repo.Name, oid string) (bool, error) {
	ctx = github.WithPurpose(ctx, github.PurposeAdvisories)

	return github.WithToken(ctx, p.tokens, func(tok github.Token) (bool, error) {
		return p.client.Landed(ctx, tok, r, oid)
	})
}

// trashWith moves a folder to the Trash through Finder, running its script with run.
func trashWith(run execpath.Runner) func(ctx context.Context, path, shown string) error {
	return func(ctx context.Context, path, shown string) error {
		return trash.Move(ctx, run, path, shown)
	}
}
