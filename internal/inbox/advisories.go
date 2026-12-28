package inbox

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A security advisory is no item of the inbox, and outlives its private fork's pull requests
// there, so what reads and changes one can't take an item's lock and account check
// (Actor.Act). It takes the account check alone, by AsViewer, and what the inbox knows of the
// fork's pull requests, by ForkApproved.

// ErrNoAccount is returned when no refresh has said yet whose inbox is shown.
var ErrNoAccount = errors.New("no account's inbox is shown yet")

// AsViewer runs call with a token of the account whose inbox is shown, checked before call
// runs. A token GitHub refuses is borrowed again once, and call runs again with it, so call
// must not repeat a step it made. It holds no item's lock and records nothing.
func (a *Actor) AsViewer(ctx context.Context, call func(ctx context.Context, tok github.Token) error) error {
	s := a.s

	login, _, err := s.prefs.Get(ctx, prefViewer)
	if err != nil {
		return fmt.Errorf("read the signed-in account: %w", err)
	}

	if login == "" {
		return uierr.New("Refresh the inbox first, so the app knows whose it is.", ErrNoAccount)
	}

	_, err = github.WithToken(ctx, s.tokens, func(tok github.Token) (struct{}, error) {
		if checkErr := s.checkViewer(ctx, tok, login); checkErr != nil {
			return struct{}{}, checkErr
		}

		return struct{}{}, call(ctx, tok)
	})

	return err
}

// ForkApproved reports that every open pull request stored of the repository fork is
// approved, and that there is one: GitHub decided so, or the user approved its head commit
// themselves, which is all a repository with no review rules has to say.
func (s *Store) ForkApproved(ctx context.Context, fork repo.Name) (bool, error) {
	rows, err := s.q.ListRepoPullReviews(ctx, queries.ListRepoPullReviewsParams{Owner: fork.Owner, Name: fork.Repo})
	if err != nil {
		return false, fmt.Errorf("read the reviews of %s: %w", fork, err)
	}

	for _, r := range rows {
		byUser := r.ViewerReviewState == github.ReviewStateApproved &&
			(r.HeadOID == "" || strings.EqualFold(r.ViewerReviewCommit, r.HeadOID))

		if r.ReviewDecision != "APPROVED" && !byUser {
			return false, nil
		}
	}

	return len(rows) > 0, nil
}
