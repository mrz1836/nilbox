package core

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/mrz1836/nilbox/internal/advisories"
	"github.com/mrz1836/nilbox/internal/event"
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

// advisoryCards joins the advisories and the inbox, whose cards say what is left of each one
// whose fix merged. The inbox is built first, so core sets service, follower, and store once
// it has them, before any work starts; until then nothing is left to finish.
type advisoryCards struct {
	service  *advisories.Service
	follower *advisories.Follower
	store    *inbox.Store
}

// finishSteps are the steps left after a merge, as the inbox names them.
func finishSteps() map[advisories.StepID]inbox.FinishStep {
	return map[advisories.StepID]inbox.FinishStep{
		advisories.StepAccept: inbox.FinishAccept, advisories.StepRelease: inbox.FinishRelease,
		advisories.StepVersions: inbox.FinishVersions, advisories.StepPublish: inbox.FinishPublish,
	}
}

// Finishing says what is left of the advisory of fork (inbox.FinishSource).
func (a *advisoryCards) Finishing(ctx context.Context, fork repo.Name, merged time.Time) (inbox.Finishing, bool, error) {
	if a.service == nil {
		return inbox.Finishing{}, false, nil
	}

	left, ok, err := advisories.Finishing(ctx, a.service, fork, merged)
	if err != nil || !ok {
		return inbox.Finishing{}, false, err
	}

	step, known := finishSteps()[left.Next]
	if !known {
		step = inbox.FinishRelease
	}

	return inbox.Finishing{
		Step: step, MergedAt: left.MergedAt, At: later(left.MergedAt, left.ReleasedAt), Open: left.Open,
	}, true, nil
}

// later is the later of two times.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}

	return a
}

// KeptItems names the pull requests of the advisories left to finish, whose cards need them
// (inbox.ItemKeeper).
func (a *advisoryCards) KeptItems(ctx context.Context) ([]int64, error) {
	if a.service == nil || a.store == nil {
		return nil, nil
	}

	forks, err := advisories.UnfinishedForks(ctx, a.service)
	if err != nil {
		return nil, err
	}

	return a.store.ForkPulls(ctx, forks)
}

// waitingAdvisories names the private forks whose advisories have a card that waits on the
// user now: none snoozed, dismissed, or muted.
func waitingAdvisories(svc *inbox.Service, now func() time.Time) func(ctx context.Context) ([]repo.Name, error) {
	return func(ctx context.Context) ([]repo.Name, error) {
		snap, err := svc.Snapshot(ctx)
		if err != nil {
			return nil, err
		}

		var out []repo.Name

		for _, it := range snap.Yours.Waiting(now()) {
			if it.Finish == nil {
				continue
			}

			if name, err := repo.Parse(it.Repo); err == nil {
				out = append(out, name)
			}
		}

		return out, nil
	}
}

// cardsOnInbox passes the inbox's events on, having the advisories left to finish looked at
// again for an event.InboxUpdated.
type cardsOnInbox struct {
	sink  event.Sink
	cards *advisoryCards
}

// Emit passes e on, waking the follower for an event.InboxUpdated.
func (o cardsOnInbox) Emit(e event.Event) {
	event.Or(o.sink).Emit(e)

	if _, ok := e.(event.InboxUpdated); ok && o.cards.follower != nil {
		o.cards.follower.Refreshed()
	}
}

// cardsOnReleases passes the Release page's events on, having the advisories left to finish
// looked at again for an event.ReleasesUpdated: the release one waits on may be out.
type cardsOnReleases struct {
	sink  event.Sink
	cards *advisoryCards
}

// Emit passes e on, waking the follower for an event.ReleasesUpdated.
func (o cardsOnReleases) Emit(e event.Event) {
	event.Or(o.sink).Emit(e)

	if _, ok := e.(event.ReleasesUpdated); ok && o.cards.follower != nil {
		o.cards.follower.Released()
	}
}

// advisoriesOnInbox passes the advisories' events on, first telling the inbox for an
// event.AdvisoriesUpdated: its cards say what is left of each.
type advisoriesOnInbox struct {
	sink  event.Sink
	inbox *inbox.Service
}

// Emit tells the inbox of an event.AdvisoriesUpdated, and passes e on.
func (o advisoriesOnInbox) Emit(e event.Event) {
	if _, ok := e.(event.AdvisoriesUpdated); ok {
		inbox.AdvisoriesChanged(o.inbox)
	}

	event.Or(o.sink).Emit(e)
}

// advisoryOutcomes hands the advisories what the inbox saw become of the pull requests on
// their private forks (inbox.OutcomeSink, a sink of outcomesFanOut): each merge is kept, and
// an advisory whose pull request merged, or left the lists with no sign of why, is read again
// at once, since GitHub's search may drop a merged one before any read says it merged.
type advisoryOutcomes struct {
	cards *advisoryCards
}

// Settle hands the service every merged pull request among outcomes, the latest of each
// repository, and has the follower look at each that merged or left.
func (o *advisoryOutcomes) Settle(ctx context.Context, outcomes []inbox.Outcome) {
	if o == nil || o.cards == nil || o.cards.service == nil {
		return
	}

	merged := map[repo.Name]time.Time{}

	for _, p := range mergedPulls(outcomes) {
		merged[p.Repo] = later(merged[p.Repo], p.At)
	}

	if len(merged) > 0 {
		advisories.RecordMerged(ctx, o.cards.service, merged)
	}

	o.look(merged, outcomes)
}

// look has the follower look at each advisory whose pull request merged, or left the lists.
func (o *advisoryOutcomes) look(merged map[repo.Name]time.Time, outcomes []inbox.Outcome) {
	if o.cards.follower == nil {
		return
	}

	forks := slices.Collect(maps.Keys(merged))

	for _, out := range outcomes {
		if out.Kind == inbox.OutcomeUnlisted {
			forks = append(forks, out.Ref.Repo)
		}
	}

	o.cards.follower.Look(forks...)
}
