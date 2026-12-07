package secalerts

import (
	"context"
	"slices"
	"strings"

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
//
// A repository's card (RepoCard.Key, repo:<owner>/<name>) is read again the same way, on
// its repository alone and for every kind: its Dependabot query, and its code scanning and
// secret scanning lists, each as a card of that kind reads them.
func (s *Service) Refresh(ctx context.Context, key string) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	b, err := s.built(ctx)
	if err != nil {
		return View{}, err
	}

	only := cardRepos(b.byFix, key)
	if strings.HasPrefix(key, repoCardPrefix) {
		only = repoCardRepo(b.view.Shown, key)
	}

	if len(only) == 0 {
		return b.view, nil
	}

	if err = s.sweepWith(ctx, sweepOpts{only: only, full: true}); err != nil {
		return View{}, err
	}

	b, err = s.built(ctx)

	return b.view, err
}

// cardRepos returns the repositories of the card with key among byFix, the cards by fix of
// each list whichever lens the view shows, by their keys, each for the card's kind, from
// every list that holds it, since an alert set aside by its own triage shows on the card in
// Snoozed or Dismissed while the rest show in Open; nil when no list holds it.
func cardRepos(byFix [3][]Card, key string) map[string][]Kind {
	var only map[string][]Kind

	for _, card := range slices.Concat(byFix[:]...) {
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

// repoCardRepo returns the repository of the repository's card with key among shown's
// lists, by its key, for every kind; nil when no list holds it, as in the fix lens.
func repoCardRepo(shown Shown, key string) map[string][]Kind {
	for _, section := range slices.Concat(shown.Open, shown.Snoozed, shown.Dismissed) {
		for _, c := range section.Repos {
			if c.Key == key {
				return map[string][]Kind{repo.Name{Owner: c.Owner, Repo: c.Name}.Key(): Kinds()}
			}
		}
	}

	return nil
}
