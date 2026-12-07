package secalerts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/bump"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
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

// relatedMerges records the merges among pulls that relate to an alert on a repository the
// sweep reads (security_merges), so the rows show them merged until the alert closes, and
// returns the repositories of those it hadn't recorded, with the kinds of alert each merge
// relates to, to read again. A merge relates by the fix whose pull request it is, by the
// open alert whose Dependabot update names it, or by what a view last related it to, as
// for a pull request that bumped the package and has left the inbox since. A merge already
// recorded, as the inbox's merge that a sweep then reads merged, starts no re-reads again,
// and one that merged RereadFor ago or more is left to the regular sweep.
func (s *Service) relatedMerges(ctx context.Context, pulls []MergedPull) ([]rereadRepo, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if len(pulls) == 0 {
		return nil, nil
	}

	cards, err := s.cardsOfPulls(ctx)
	if err != nil {
		return nil, err
	}

	merges := s.relatedOf(pulls, cards)

	var fresh []mergeRecord

	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var addErr error

		fresh, addErr = addMerges(ctx, s.q.WithTx(tx), merges, s.now())

		return addErr
	})
	if err != nil {
		return nil, err
	}

	byRepo := map[string]*rereadRepo{}

	for _, m := range fresh {
		if !m.at.IsZero() && s.now().Sub(m.at.UTC()) >= RereadFor {
			continue
		}

		r, ok := byRepo[m.repo.Key()]
		if !ok {
			r = &rereadRepo{repo: m.repo}
			byRepo[m.repo.Key()] = r
		}

		r.addKinds(m.cards)
	}

	return rereadsOf(byRepo), nil
}

// mergeRecord is a related merge to record: its pull request, when it merged (zero when
// not known), what a row says of it, and the keys of the cards it relates to.
type mergeRecord struct {
	repo  repo.Name
	at    time.Time
	pull  PullContext
	cards map[string]bool
}

// relatedOf returns the merges among pulls that relate to a card, by cards, what the tables
// relate each to, or by what a view last related it to.
func (s *Service) relatedOf(pulls []MergedPull, cards map[pullKey]map[string]bool) []mergeRecord {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []mergeRecord

	for _, p := range pulls {
		k := keyOfPull(p.Repo, p.Number)

		related := cards[k]

		r, viewed := s.related[k]
		if viewed {
			related = mergeCards(related, r.cards)
		}

		if len(related) == 0 {
			continue
		}

		pull := r.pull
		pull.Number, pull.State, pull.MergedAt = p.Number, PullMerged, formatTime(timeOrNil(p.At))
		pull.By, pull.URL = byOf(pull.By, related), cmp.Or(pull.URL, github.PullURL(p.Repo, p.Number))
		pull.Repo, pull.ChecksState = cmp.Or(pull.Repo, p.Repo.String()), cmp.Or(pull.ChecksState, checksState(pull.Checks))
		out = append(out, mergeRecord{repo: p.Repo, at: p.At, pull: pull, cards: related})
	}

	return out
}

// addMerges records merges through q, seen at now, and returns those not recorded before.
func addMerges(ctx context.Context, q *queries.Queries, merges []mergeRecord, now time.Time) ([]mergeRecord, error) {
	var fresh []mergeRecord

	for _, m := range merges {
		pull, err := store.EncodeJSON(m.pull)
		if err != nil {
			return nil, err
		}

		cards, err := store.EncodeJSON(slices.Sorted(maps.Keys(m.cards)))
		if err != nil {
			return nil, err
		}

		n, err := q.AddMerge(ctx, queries.AddMergeParams{
			RepoOwner: m.repo.Owner, RepoName: m.repo.Repo, Number: int64(m.pull.Number), MergedAt: timeOrNil(m.at),
			SeenAt: now, Pull: pull, Cards: cards,
		})
		if err != nil {
			return nil, fmt.Errorf("record the merge of %s#%d: %w", m.repo, m.pull.Number, err)
		}

		if n > 0 {
			fresh = append(fresh, m)
		}
	}

	return fresh, nil
}

// mergesOf decodes rows, the related merges recorded, by pull request.
func mergesOf(rows []queries.SecurityMerge) (map[pullKey]mergedPull, error) {
	out := make(map[pullKey]mergedPull, len(rows))

	for _, r := range rows {
		m, decodeErr := decodeMerge(r)
		if decodeErr != nil {
			return nil, decodeErr
		}

		out[keyOfPull(repoOf(r.RepoOwner, r.RepoName), int(r.Number))] = m
	}

	return out, nil
}

// decodeMerge decodes one recorded merge: merged, at GitHub's time when known.
func decodeMerge(r queries.SecurityMerge) (mergedPull, error) {
	pull, err := store.DecodeJSON[PullContext](r.Pull)
	if err != nil {
		return mergedPull{}, fmt.Errorf("read the merge of %s/%s#%d: %w", r.RepoOwner, r.RepoName, r.Number, err)
	}

	keys, err := store.DecodeJSON[[]string](r.Cards)
	if err != nil {
		return mergedPull{}, fmt.Errorf("read the merge of %s/%s#%d: %w", r.RepoOwner, r.RepoName, r.Number, err)
	}

	cards := make(map[string]bool, len(keys))
	for _, k := range keys {
		cards[k] = true
	}

	pull.Number, pull.State = int(r.Number), PullMerged
	pull.MergedAt = cmp.Or(formatTime(r.MergedAt), pull.MergedAt)
	pull.Repo = cmp.Or(pull.Repo, repoOf(r.RepoOwner, r.RepoName).String())
	pull.ChecksState = cmp.Or(pull.ChecksState, checksState(pull.Checks))

	dir, to := titleUpdate(pull.Title)

	return mergedPull{pull: pull, cards: cards, dir: dir, to: to}, nil
}

// titleUpdate is the folder a dependency update's title names ("/web", as Dependabot writes
// " in /web") and the version it moves to, "" for what a title names none of or for one
// that isn't one.
func titleUpdate(title string) (dir, to string) {
	if u, ok := bump.Parse(title); ok {
		return u.Dir, u.To
	}

	return "", ""
}

// pruneMerges forgets, through q, each merge no card it relates to has an alert open for on
// its repository, by open, the keys of the open alerts' cards on each repository.
func pruneMerges(ctx context.Context, q *queries.Queries, open map[string]map[string]bool) error {
	merges, err := q.ListMerges(ctx)
	if err != nil {
		return fmt.Errorf("read the merges seen: %w", err)
	}

	for _, m := range merges {
		keys, decodeErr := store.DecodeJSON[[]string](m.Cards)
		if decodeErr != nil {
			return fmt.Errorf("read the merge of %s/%s#%d: %w", m.RepoOwner, m.RepoName, m.Number, decodeErr)
		}

		r := repoOf(m.RepoOwner, m.RepoName).Key()

		if slices.ContainsFunc(keys, func(k string) bool { return open[r][k] }) {
			continue
		}

		err = q.DeleteMerge(ctx, queries.DeleteMergeParams{RepoOwner: m.RepoOwner, RepoName: m.RepoName, Number: m.Number})
		if err != nil {
			return fmt.Errorf("forget the merge of %s/%s#%d: %w", m.RepoOwner, m.RepoName, m.Number, err)
		}
	}

	return nil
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
// card, and a fix's pull request, by the fix's card (a batch's, by the cards of what it
// claims), on a repository with an alert open.
func (s *Service) cardsOfPulls(ctx context.Context) (map[pullKey]map[string]bool, error) {
	rows, err := s.q.ListShownAlerts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the security alerts: %w", err)
	}

	alerts, err := s.decodeOpen(rows, rowsKey(rows))
	if err != nil {
		return nil, err
	}

	fixes, err := unresolvedFixes(ctx, s.q)
	if err != nil {
		return nil, err
	}

	out := pullCards{}
	followed := out.addDependabot(alerts)
	cards := groupCards(alerts)

	for _, fix := range fixes {
		if fix.prNumber > 0 && followed[fix.key()] {
			for _, key := range cards.of(fix) {
				out.add(keyOfPull(fix.repo, fix.prNumber), key)
			}
		}
	}

	return out, nil
}

// cardsByGroup are the keys of the cards of open alerts by their group: on each repository
// (by the repository's key and the group), and on any; and the card of each, by its key.
type cardsByGroup struct {
	on, any map[string][]string
	byAlert map[string]string
}

// groupCards are the cards alerts are on, by their group.
func groupCards(alerts []shownAlert) cardsByGroup {
	out := cardsByGroup{on: map[string][]string{}, any: map[string][]string{}, byAlert: map[string]string{}}

	for _, a := range alerts {
		k := string(a.kind) + "\x00" + a.row.group
		on := a.repoKey() + "\x00" + k
		card := a.cardKey()
		out.byAlert[a.key()] = card

		if !slices.Contains(out.on[on], card) {
			out.on[on] = append(out.on[on], card)
		}

		if !slices.Contains(out.any[k], card) {
			out.any[k] = append(out.any[k], card)
		}
	}

	return out
}

// ofBatch are the keys of the cards of what fix, a batch, claims in force, each once: an
// open alert's card, and, for a unit of rows the clones alone raise, its package's card,
// where those rows are.
func (c cardsByGroup) ofBatch(fix fixRow) []string {
	var out []string

	for _, claim := range fix.claims.list {
		card := unitCard(claim.unitKey)
		if claim.number > 0 {
			card = c.byAlert[alertKey(claim.kind, fix.repo, claim.number)]
		}

		if !claim.released && card != "" && !slices.Contains(out, card) {
			out = append(out, card)
		}
	}

	return out
}

// of are the keys of the cards fix, launched for its group on its repository, is for: a
// Dependabot fix's, the package cards its advisory's open alerts are on there, or, for a
// fix of a row the clones alone raise, which has no alert there, on any repository; a
// batch's, the cards of what it claims (ofBatch); any other's, its group's card, or its
// secret's own.
func (c cardsByGroup) of(fix fixRow) []string {
	if fix.batch {
		return c.ofBatch(fix)
	}

	if fix.kind != KindDependabot {
		return []string{cardKey(fix.kind, fix.group, "", "", fix.repo, fix.alertNumber)}
	}

	k := string(fix.kind) + "\x00" + fix.group
	if on := c.on[fix.key()+"\x00"+k]; len(on) > 0 {
		return on
	}

	return c.any[k]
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
		followed[a.repoKey()] = true

		if a.row.pull != nil && a.row.pull.Number > 0 {
			p.add(pullKey{repo: a.repoKey(), number: a.row.pull.Number}, a.cardKey())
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
// switch is off it reads nothing, and returns none, so the Sweeper drops them.
func (s *Service) reread(ctx context.Context, due []rereadRepo) (map[string]bool, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	if len(due) == 0 || !s.switchedOn(ctx) {
		return map[string]bool{}, nil
	}

	only := map[string][]Kind{}
	for _, r := range due {
		only[r.repo.Key()] = r.kinds
	}

	if err := s.sweepWith(ctx, sweepOpts{only: only}); err != nil {
		return nil, err
	}

	if !s.switchedOn(ctx) {
		return map[string]bool{}, nil // turned off as it read
	}

	return s.stillOpen(ctx, only)
}

// switchedOn reports whether the Security tab's switch is on, as stored now; settings that
// can't be read count as off.
func (s *Service) switchedOn(ctx context.Context) bool {
	cfg, err := s.settings.Security(ctx)

	return err == nil && cfg.Enabled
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
// until RereadFor from now. A merge into a repository already planned keeps its sooner
// re-read and the later end, with the kinds of both.
func (p rereadPlans) plan(repos []rereadRepo, now time.Time) {
	for _, r := range repos {
		plan := rereadPlan{repo: r.repo, kinds: r.kinds, next: now.Add(RereadFirst), until: now.Add(RereadFor)}

		if was, ok := p[r.repo.Key()]; ok {
			plan.kinds = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(was.kinds), r.kinds...))))
			plan.next = minTime(was.next, plan.next)
			plan.until = later(was.until, plan.until)
		}

		p[r.repo.Key()] = plan
	}
}

// due returns, once one is due at now, every repository due within RereadEvery of now, in
// order of their names, so merges heard moments apart share one Dependabot query a round:
// none while none is due.
func (p rereadPlans) due(now time.Time) []rereadRepo {
	out := []rereadRepo{}

	if next := p.soonest(); next.IsZero() || next.After(now) {
		return out
	}

	for _, key := range slices.Sorted(maps.Keys(p)) {
		if plan := p[key]; plan.next.Before(now.Add(RereadEvery)) {
			out = append(out, rereadRepo{repo: plan.repo, kinds: plan.kinds})
		}
	}

	return out
}

// advance moves the repositories of due, read at now, to their next re-read, RereadEvery
// from now, so every repository read together is read together again, and drops those past
// their hour, or, when still is known, those with no alert left open to wait for.
func (p rereadPlans) advance(due []rereadRepo, still map[string]bool, now time.Time) {
	for _, r := range due {
		key := r.repo.Key()

		plan, ok := p[key]
		if !ok {
			continue
		}

		plan.next = now.Add(RereadEvery)

		if plan.next.After(plan.until) || still != nil && !still[key] {
			delete(p, key)

			continue
		}

		p[key] = plan
	}
}

// minTime is the earlier of a and b.
func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}

	return a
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
