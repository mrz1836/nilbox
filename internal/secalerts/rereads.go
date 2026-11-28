package secalerts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/store"
)

// After a related pull request merges, GitHub closes a Dependabot alert about a minute
// later, and a code scanning alert once the next analysis of the default branch, which the
// merge's push starts, has run; a secret never closes on a merge. So the repository a
// related merge went into is read again, Dependabot's and code scanning's lists as the
// merge relates to them: RereadFirst after the merge, then every RereadEvery until
// RereadFor after it, then by the regular sweep alone. Each re-read is a sweep of those
// repositories alone, which never syncs the set (that would drop the rest) and waits for
// the sweep running, and every repository due at one moment shares one Dependabot query, a
// point or so; the code scanning reads carry their ETags, so they are free while nothing
// changed. A repository whose alerts of those kinds are all closed is read no more.

const (
	// RereadFirst is how long after a related merge its repository is first read again.
	RereadFirst = 2 * time.Minute

	// RereadEvery is how often it is read again after that.
	RereadEvery = 5 * time.Minute

	// RereadFor is how long after the merge it is read again at all.
	RereadFor = time.Hour

	// JustFixed is how long an alert GitHub closed still relates the pull requests that
	// relate to it, as just fixed.
	JustFixed = 24 * time.Hour
)

// MergedPull is a pull request the app saw merge: through the inbox (its merge, the review
// sheet's, or a read that found it merged) or a sweep's own read, and when it merged.
type MergedPull struct {
	Repo   repo.Name
	Number int
	At     time.Time
}

// rereadRepo is a repository to read again after a related merge, and the kinds of alert
// whose lists the merge relates to.
type rereadRepo struct {
	repo  repo.Name
	kinds []Kind
}

// rememberRelated keeps what a view related, by pull request, in what it kept before, and
// forgets what no view has related for RereadFor.
func (s *Service) rememberRelated(related map[pullKey]relatedPull) {
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	for k, r := range related {
		r.seen = now
		s.related[k] = r
	}

	maps.DeleteFunc(s.related, func(_ pullKey, r relatedPull) bool { return now.Sub(r.seen) > RereadFor })
}

// mergedSince returns the related merges the app saw since cutoff, on the real clock.
func (s *Service) mergedSince(cutoff time.Time) map[pullKey]mergedPull {
	s.mu.Lock()
	defer s.mu.Unlock()

	maps.DeleteFunc(s.merged, func(_ pullKey, m mergedPull) bool { return m.at.Before(cutoff) })

	return maps.Clone(s.merged)
}

// relatedMerges keeps the merges among pulls that relate to an alert on a repository the
// sweep reads, so the rows show them merged at once, and returns those repositories, with
// the kinds of alert each merge relates to, to read again. A merge relates by the fix
// whose pull request it is, by the open alert whose Dependabot update names it, or by what
// a view last related it to, as for a pull request that bumped the package and has left
// the inbox since. One that merged RereadFor ago or more is left to the regular sweep.
func (s *Service) relatedMerges(ctx context.Context, pulls []MergedPull) ([]rereadRepo, error) {
	if len(pulls) == 0 {
		return nil, nil
	}

	cards, err := s.cardsOfPulls(ctx)
	if err != nil {
		return nil, err
	}

	byRepo := map[string]*rereadRepo{}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, p := range pulls {
		related := s.keepMerged(p, cards[keyOfPull(p.Repo, p.Number)])
		if len(related) == 0 {
			continue
		}

		r, ok := byRepo[p.Repo.Key()]
		if !ok {
			r = &rereadRepo{repo: p.Repo}
			byRepo[p.Repo.Key()] = r
		}

		r.addKinds(related)
	}

	return rereadsOf(byRepo), nil
}

// keepMerged keeps p, a merge, among the merges seen, when it relates to a card, by cards,
// what the tables relate it to, or by what a view last related it to, and returns the keys
// of those cards, none for a merge that relates to none or merged RereadFor ago or more.
// The caller holds s.mu.
func (s *Service) keepMerged(p MergedPull, cards map[string]bool) map[string]bool {
	k := keyOfPull(p.Repo, p.Number)

	r, viewed := s.related[k]
	if viewed {
		cards = mergeCards(cards, r.cards)
	}

	if len(cards) == 0 || !p.At.IsZero() && s.now().Sub(p.At.UTC()) >= RereadFor {
		return nil
	}

	pull := r.pull
	pull.Number, pull.State, pull.MergedAt = p.Number, PullMerged, formatTime(timeOrNil(p.At))
	pull.By, pull.URL = byOf(pull.By, cards), cmp.Or(pull.URL, github.PullURL(p.Repo, p.Number))
	s.merged[k] = mergedPull{at: time.Now(), pull: pull, cards: cards}

	return cards
}

// addKinds adds the kinds of alert the cards keyed in cards are of, but a secret's, which
// never closes on a merge.
func (r *rereadRepo) addKinds(cards map[string]bool) {
	for card := range cards {
		if kind := kindOfCard(card); kind != KindSecretScanning && !slices.Contains(r.kinds, kind) {
			r.kinds = append(r.kinds, kind)
		}
	}
}

// rereadsOf returns the repositories of byRepo with a kind to read again, in order of their
// names, each one's kinds in order.
func rereadsOf(byRepo map[string]*rereadRepo) []rereadRepo {
	out := make([]rereadRepo, 0, len(byRepo))

	for _, key := range slices.Sorted(maps.Keys(byRepo)) {
		if r := byRepo[key]; len(r.kinds) > 0 {
			slices.Sort(r.kinds)
			out = append(out, *r)
		}
	}

	return out
}

// cardsOfPulls returns, for every pull request the tables relate to an alert, the keys of
// the cards it relates to: Dependabot's own pull request for an open alert, by the alert's
// card, and a fix's pull request, by the fix's card, on a repository with an alert open.
func (s *Service) cardsOfPulls(ctx context.Context) (map[pullKey]map[string]bool, error) {
	rows, err := s.q.ListShownAlerts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the security alerts: %w", err)
	}

	alerts, err := store.ConvertRows(rows, decodeShown)
	if err != nil {
		return nil, err
	}

	fixes, err := s.q.ListUnresolvedFixes(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fixes launched: %w", err)
	}

	out := pullCards{}
	followed := out.addDependabot(alerts)

	for _, f := range fixes {
		if fix := decodeFix(f); fix.prNumber > 0 && followed[fix.repo.Key()] {
			out.add(keyOfPull(fix.repo, fix.prNumber), cardKey(fix.kind, fix.group, fix.repo, fix.alertNumber))
		}
	}

	return out, nil
}

// pullCards are the keys of the cards each pull request relates to.
type pullCards map[pullKey]map[string]bool

// add records that the pull request k relates to the card key.
func (p pullCards) add(k pullKey, key string) {
	if p[k] == nil {
		p[k] = map[string]bool{}
	}

	p[k][key] = true
}

// addDependabot records Dependabot's own pull request of each of alerts, open, by its
// card, and returns the keys of the repositories alerts are on.
func (p pullCards) addDependabot(alerts []shownAlert) map[string]bool {
	followed := map[string]bool{}

	for _, a := range alerts {
		followed[a.repo.Key()] = true

		if a.row.pull != nil && a.row.pull.Number > 0 {
			p.add(keyOfPull(a.repo, a.row.pull.Number), a.cardKey())
		}
	}

	return followed
}

// mergeCards is a with b's keys added.
func mergeCards(a, b map[string]bool) map[string]bool {
	out := maps.Clone(a)
	if out == nil {
		out = map[string]bool{}
	}

	maps.Copy(out, b)

	return out
}

// byOf is by, or, for a merge no view related, how its cards relate it: the fix's, when one
// is a fix's card, else Dependabot's.
func byOf(by RelatedBy, cards map[string]bool) RelatedBy {
	if by != "" {
		return by
	}

	for card := range cards {
		if kindOfCard(card) != KindDependabot {
			return RelatedFix
		}
	}

	return RelatedDependabot
}

// kindOfCard is the kind of alert a card's key is of.
func kindOfCard(key string) Kind {
	kind, _, _ := strings.Cut(key, ":")

	return Kind(kind)
}

// reread reads the repositories of due again, as a merge relates to them: each one's
// Dependabot alerts, all of them in one query, and its code scanning list, a sweep of them
// alone that waits for the one running and never syncs the set. It returns the keys of the
// repositories that still have an open alert of a kind they were read again for. While the
// switch is off it reads nothing, and returns none.
func (s *Service) reread(ctx context.Context, due []rereadRepo) (map[string]bool, error) {
	if len(due) == 0 {
		return map[string]bool{}, nil
	}

	only := map[string][]Kind{}
	for _, r := range due {
		only[r.repo.Key()] = r.kinds
	}

	if err := s.sweepWith(ctx, sweepOpts{only: only}); err != nil {
		return nil, err
	}

	return s.stillOpen(ctx, only)
}

// stillOpen returns the keys of the repositories of only that have an open alert of a kind
// only names for them.
func (s *Service) stillOpen(ctx context.Context, only map[string][]Kind) (map[string]bool, error) {
	rows, err := s.q.ListShownAlerts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the security alerts: %w", err)
	}

	out := map[string]bool{}

	for _, a := range rows {
		k := repoOf(a.RepoOwner, a.RepoName).Key()
		if slices.Contains(only[k], Kind(a.Kind)) {
			out[k] = true
		}
	}

	return out, nil
}

// rereadPlan is when a repository is read again after a related merge: next, until
// RereadFor after the merge, on the real clock, for the kinds of alert it relates to.
type rereadPlan struct {
	repo  repo.Name
	kinds []Kind
	next  time.Time
	until time.Time
}

// rereadPlans are the Sweeper's re-reads due, by repository key. Only its loop touches it.
type rereadPlans map[string]rereadPlan

// plan has each of repos read again RereadFirst from now, and every RereadEvery after that
// until RereadFor from now, a merge into a repository already planned starting it over,
// with the kinds of both.
func (p rereadPlans) plan(repos []rereadRepo, now time.Time) {
	for _, r := range repos {
		kinds := r.kinds
		if was, ok := p[r.repo.Key()]; ok {
			kinds = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(was.kinds), kinds...))))
		}

		p[r.repo.Key()] = rereadPlan{
			repo: r.repo, kinds: kinds, next: now.Add(RereadFirst), until: now.Add(RereadFor),
		}
	}
}

// due returns the repositories due to be read again at now, in order of their names.
func (p rereadPlans) due(now time.Time) []rereadRepo {
	out := []rereadRepo{}

	for _, key := range slices.Sorted(maps.Keys(p)) {
		if plan := p[key]; !plan.next.After(now) {
			out = append(out, rereadRepo{repo: plan.repo, kinds: plan.kinds})
		}
	}

	return out
}

// advance moves the repositories of due to their next re-read after now, and drops those
// past their hour, or, when still is known, those with no alert left open to wait for.
func (p rereadPlans) advance(due []rereadRepo, still map[string]bool, now time.Time) {
	for _, r := range due {
		key := r.repo.Key()

		plan, ok := p[key]
		if !ok {
			continue
		}

		plan.next = plan.next.Add(RereadEvery)
		if !plan.next.After(now) {
			plan.next = now.Add(RereadEvery)
		}

		if plan.next.After(plan.until) || still != nil && !still[key] {
			delete(p, key)

			continue
		}

		p[key] = plan
	}
}

// soonest is when the next re-read is due, zero for none.
func (p rereadPlans) soonest() time.Time {
	var out time.Time

	for _, plan := range p {
		if out.IsZero() || plan.next.Before(out) {
			out = plan.next
		}
	}

	return out
}
