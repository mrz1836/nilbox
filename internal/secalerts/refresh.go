package secalerts

import (
	"context"
	"slices"

	"github.com/mrz1836/nilbox/internal/repo"
)

// Refresh reads one card's alerts from GitHub again, the card with key as the tab names it
// (Card.Key), on its repositories alone and for its kind alone, so the user need not wait
// for the next sweep nor sweep every repository with Check now: a Dependabot card's
// repositories in one Dependabot query, a code scanning card's code scanning lists, and a
// secret's secret scanning lists, the generic secrets' while their switch is on, each REST
// list sent with its ETag, so a list that hasn't changed costs nothing. As Check now does,
// it asks again a list GitHub said is off or refused, on those repositories alone. It is a
// re-read (sweepWith with only): it waits for a sweep running, never syncs the set nor
// prunes, leaves the status as the last whole sweep left it, and tells the window and the
// notices what it found. It returns the view as the read left it, where a card whose
// alerts all closed is gone; a card no longer shown, or the switch off, reads nothing.
func (s *Service) Refresh(ctx context.Context, key string) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	view, _, err := s.view(ctx)
	if err != nil {
		return View{}, err
	}

	only := cardRepos(view, key)
	if len(only) == 0 {
		return view, nil
	}

	if err = s.sweepWith(ctx, sweepOpts{only: only, full: true}); err != nil {
		return View{}, err
	}

	view, _, err = s.view(ctx)

	return view, err
}

// cardRepos returns the repositories of the card with key in view, by their keys, each for
// the card's kind, from every list that holds it, since an alert set aside by its own
// triage shows on the card in Snoozed or Dismissed while the rest show in Open; nil when
// no list holds it.
func cardRepos(view View, key string) map[string][]Kind {
	var only map[string][]Kind

	for _, card := range slices.Concat(view.Open, view.Snoozed, view.Dismissed) {
		if card.Key != key {
			continue
		}

		if only == nil {
			only = map[string][]Kind{}
		}

		for _, row := range card.Rows {
			only[repo.Name{Owner: row.Owner, Repo: row.Name}.Key()] = []Kind{card.Kind}
		}
	}

	return only
}
