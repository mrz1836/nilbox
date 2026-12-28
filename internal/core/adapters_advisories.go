package core

import (
	"context"
	"time"

	"github.com/mrz1836/nilbox/internal/advisories"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/repo"
)

// advisoriesInbox hands the advisories the inbox's footing and what it knows of a private
// fork's pull requests (advisories.Account, advisories.Reviews).
type advisoriesInbox struct {
	store *inbox.Store
	actor *inbox.Actor
}

// As runs call with a token of the account whose inbox is shown.
func (a advisoriesInbox) As(ctx context.Context, call func(ctx context.Context, tok github.Token) error) error {
	return a.actor.AsViewer(ctx, call)
}

// Approved reports whether every open pull request of fork the inbox holds is approved.
func (a advisoriesInbox) Approved(ctx context.Context, fork repo.Name) (bool, error) {
	return a.store.ForkApproved(ctx, fork)
}

// advisoryOutcomes hands the advisories the pull requests the inbox saw merge
// (inbox.OutcomeSink, a sink of outcomesFanOut), which keep those of an advisory's private
// fork. The service is filled in once it is built; a merge before then is found by the next
// look at the advisory.
type advisoryOutcomes struct {
	service *advisories.Service
}

// Settle hands the service every merged pull request among outcomes, the latest of each
// repository.
func (o *advisoryOutcomes) Settle(ctx context.Context, outcomes []inbox.Outcome) {
	if o == nil || o.service == nil {
		return
	}

	merged := map[repo.Name]time.Time{}

	for _, p := range mergedPulls(outcomes) {
		if at, seen := merged[p.Repo]; !seen || p.At.After(at) {
			merged[p.Repo] = p.At
		}
	}

	if len(merged) > 0 {
		advisories.RecordMerged(ctx, o.service, merged)
	}
}
