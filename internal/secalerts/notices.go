package secalerts

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// What a sweep tells the user, through Notices, beside the tab itself: each card that an
// alert new to a list read before joined, once, as a newly leaked secret, a new critical
// alert, or a new high one (a secret is never a critical alert too, though it ranks
// critical); the alerts a list's first read finds open (a repository newly pinned or
// cloned, a list GitHub just turned on, or every list on the sweep the switch asks for as
// it turns on), which were there already, summed up in one notice of each kind rather than
// one each; and each fix whose alerts GitHub closed. A low-severity alert and one on a
// development dependency never raise one, and neither does a medium one, which no switch
// covers, and neither does an alert on a repository the user set aside whole, which joins it
// out of Open. Each banner's switch is the notifications' to obey, and a burst of them is
// summed up in one banner there, as the inbox's are.

// maxNamed is how many repositories a notice names before it counts the rest.
const maxNamed = 3

// announce tells the user what the sweep's reads changed, t, that their banners cover, but
// the alerts opened on a repository set aside whole as the sweep ends (notSetAside).
func (s *Service) announce(ctx context.Context, t tally) {
	if s.notices == nil {
		return
	}

	t.opened = s.notSetAside(ctx, t.opened)

	for _, n := range notices(t) {
		s.notices.Notice(ctx, n)
	}
}

// notSetAside is opened, the alerts a sweep found open first or again, without those on a
// repository the user set aside whole: they join it in Snoozed or Dismissed as they open, so
// no banner tells of them. Triage that can't be read sets nothing aside.
func (s *Service) notSetAside(ctx context.Context, opened []changedAlert) []changedAlert {
	if len(opened) == 0 {
		return opened
	}

	triage, err := s.listTriage(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "could not read the security alerts' triage", "error", err)

		return opened
	}

	now := s.now()

	return slices.DeleteFunc(slices.Clone(opened), func(a changedAlert) bool {
		_, aside := activeTriage(triage, TargetRepo, a.repo.Key(), now)

		return aside
	})
}

// notices are what t, a sweep's tally, tells: the cards new alerts joined, in the order of
// their kinds of notice (a leaked secret first), then by key, then each kind's alerts a
// first read found open, then the fixes whose alerts closed.
func notices(t tally) []Notice {
	g := groupOpened(t.opened)
	out := make([]Notice, 0, len(g.cards)+len(g.first)+len(t.fixed))

	for _, key := range slices.Sorted(maps.Keys(g.cards)) {
		out = append(out, newCardNotice(g.cards[key]))
	}

	slices.SortStableFunc(out, func(a, b Notice) int {
		return cmp.Compare(slices.Index(NoticeKinds(), a.Kind), slices.Index(NoticeKinds(), b.Kind))
	})

	for _, kind := range NoticeKinds() {
		if found := g.first[kind]; len(found) > 0 {
			out = append(out, firstReadNotice(kind, found))
		}
	}

	for _, f := range t.fixed {
		if n, ok := fixedNotice(f); ok {
			out = append(out, n)
		}
	}

	return out
}

// openedGroups are a sweep's new alerts that raise a notice: those new to a list read
// before by card, and those a first read found by kind.
type openedGroups struct {
	cards map[string][]changedAlert
	first map[NoticeKind][]changedAlert
}

// groupOpened groups opened, the alerts a sweep found open first or again.
func groupOpened(opened []changedAlert) openedGroups {
	g := openedGroups{cards: map[string][]changedAlert{}, first: map[NoticeKind][]changedAlert{}}

	for _, a := range opened {
		kind, ok := noticeOf(a)

		switch {
		case !ok:
		case a.first:
			g.first[kind] = append(g.first[kind], a)
		default:
			g.cards[a.cardKey()] = append(g.cards[a.cardKey()], a)
		}
	}

	return g
}

// noticeOf is the kind of notice an alert raises, false for none: a secret's is a leaked
// secret's alone, and a low-severity alert, one on a development dependency, and a medium
// one raise none.
func noticeOf(a changedAlert) (NoticeKind, bool) {
	switch {
	case a.kind == KindSecretScanning:
		return NoticeSecret, true
	case a.row.fields.Scope == ScopeDevelopment:
		return "", false
	case a.row.severity == SeverityCritical:
		return NoticeCritical, true
	case a.row.severity == SeverityHigh:
		return NoticeHigh, true
	default:
		return "", false
	}
}

// newCardNotice is the notice of one card's new alerts, worst first: of the worst's kind,
// about their one repository or naming them.
func newCardNotice(alerts []changedAlert) Notice {
	slices.SortStableFunc(alerts, func(a, b changedAlert) int { return cmp.Compare(a.row.severity.rank(), b.row.severity.rank()) })

	worst := alerts[0]
	kind, _ := noticeOf(worst)
	repos := reposOf(alerts)
	f := worst.row.fields

	n := Notice{Kind: kind, URL: worst.row.url, Card: worst.cardKey()}

	switch worst.kind {
	case KindDependabot:
		n.Title = cmp.Or(f.Summary, worst.row.group)
		n.Body = patchedIn(f.Package, bumpOf(alerts))

		if len(repos) > 1 {
			n.URL = cmp.Or(f.AdvisoryURL, n.URL)
		}
	case KindCodeScanning:
		n.Title = cmp.Or(f.RuleName, f.RuleDescription, f.RuleID, worst.row.group)
		n.Body = strings.TrimSpace(f.Tool + " " + f.RuleID)

		if at := where(f.Location, len(repos) == 1); at != "" {
			n.Body = strings.TrimSpace(n.Body + " in " + at)
		}
	case KindSecretScanning:
		n.Title = cmp.Or(f.SecretTypeName, f.SecretType, "A secret")

		if at := where(f.Location, true); at != "" {
			n.Body = "In " + at
		}

		n.Body = joinParts(n.Body, secretWords(f))
	}

	return about(n, repos)
}

// firstReadNotice sums up the alerts of kind a list's first read found open: there
// already, so counted, never one each. It names their card when they are all on one.
func firstReadNotice(kind NoticeKind, alerts []changedAlert) Notice {
	nouns := map[NoticeKind][2]string{
		NoticeSecret:   {"leaked secret", "leaked secrets"},
		NoticeCritical: {"critical alert", "critical alerts"},
		NoticeHigh:     {"high alert", "high alerts"},
	}[kind]

	n := Notice{Kind: kind, Title: textutil.Counted(len(alerts), nouns[0], nouns[1]) + " already open"}

	if len(alerts) == 1 {
		n.URL = alerts[0].row.url
	}

	if card := oneCard(alerts); card != "" {
		n.Card = card
	}

	repos := reposOf(alerts)
	if len(repos) == 1 {
		n.Repo, n.Body = repos[0], "Found on a first read of the repository's alerts."

		return n
	}

	n.Body = "Found on a first read of " + named(repos) + "."

	return n
}

// fixedNotice is the notice of a fix whose alerts closed, false when each of them is low or
// on a development dependency.
func fixedNotice(f fixedAlerts) (Notice, bool) {
	shown := slices.DeleteFunc(slices.Clone(f.alerts), func(a changedAlert) bool {
		return a.row.severity == SeverityLow || a.row.fields.Scope == ScopeDevelopment
	})
	if len(shown) == 0 {
		return Notice{}, false
	}

	if f.fix.batch {
		return batchFixedNotice(f.fix, shown[0]), true
	}

	a := shown[0]
	said := a.row.fields
	title := cmp.Or(said.Summary, said.RuleName, said.SecretTypeName, said.SecretType, a.row.group)

	body := "GitHub closed the alert."
	if f.fix.prNumber > 0 && f.fix.prState == PullMerged {
		body = "GitHub closed the alert after #" + strconv.Itoa(f.fix.prNumber) + " merged."
	}

	return Notice{Kind: NoticeFixed, Title: title, Body: body, URL: a.row.url, Repo: f.fix.repo, Card: a.cardKey()}, true
}

// batchFixedNotice is the notice of fix, a batch whose alerts closed, first being one of
// those the read that resolved it closed: it names the batch's repository, how many alerts
// it claimed closed, on that read and before, and of how many fixes, and its pull request,
// which it opens on, else first's page. It names no card: a batch spans many.
func batchFixedNotice(fix fixRow, first changedAlert) Notice {
	alerts, units := 0, map[string]bool{}

	for _, c := range fix.claims.list {
		if c.released {
			continue
		}

		units[c.unitKey] = true

		if c.number > 0 {
			alerts++
		}
	}

	n := Notice{
		Kind: NoticeFixed, Title: textutil.Counted(alerts, "alert", "alerts") + " fixed on " + fix.repo.String(),
		Body: "GitHub closed the alerts of the batch's " + textutil.Counted(len(units), "fix", "fixes") + ".",
		URL:  first.row.url, Repo: fix.repo,
	}

	if fix.prNumber > 0 {
		n.URL = github.PullURL(fix.repo, fix.prNumber)
	}

	if fix.prNumber > 0 && fix.prState == PullMerged {
		n.Body = "GitHub closed the alerts of the batch's " + textutil.Counted(len(units), "fix", "fixes") + " after #" +
			strconv.Itoa(fix.prNumber) + " merged."
	}

	return n
}

// oneCard is the key of the card every one of alerts is on, "" when they are on many.
func oneCard(alerts []changedAlert) string {
	if len(alerts) == 0 {
		return ""
	}

	key := alerts[0].cardKey()

	for _, a := range alerts[1:] {
		if a.cardKey() != key {
			return ""
		}
	}

	return key
}

// about is n about repos: the one repository it names, or, for many, the zero name and
// its body naming them.
func about(n Notice, repos []repo.Name) Notice {
	if len(repos) == 1 {
		n.Repo = repos[0]

		return n
	}

	n.Body = joinParts(n.Body, "on "+named(repos))

	return n
}

// named names repos: the first maxNamed, and how many more.
func named(repos []repo.Name) string {
	names := make([]string, 0, min(len(repos), maxNamed)+1)
	for _, r := range repos[:min(len(repos), maxNamed)] {
		names = append(names, r.Repo)
	}

	if len(repos) > maxNamed {
		names = append(names, textutil.Counted(len(repos)-maxNamed, "more", "more"))
	}

	return textutil.Series(names)
}

// reposOf returns the repositories of alerts, each once, in order of their names.
func reposOf(alerts []changedAlert) []repo.Name {
	byKey := map[string]repo.Name{}
	for _, a := range alerts {
		byKey[a.repo.Key()] = a.repo
	}

	out := make([]repo.Name, 0, len(byKey))
	for _, r := range byKey {
		out = append(out, r)
	}

	slices.SortFunc(out, func(a, b repo.Name) int { return strings.Compare(a.Key(), b.Key()) })

	return out
}

// bumpOf is the version a bump of the package of alerts, new alerts of one package card, must
// reach to clear each of them (patchTo): the highest first patched version, or, where versions
// don't compare, at least each of them; "" when none has one.
func bumpOf(alerts []changedAlert) string {
	patched := make([]string, 0, len(alerts))
	for _, a := range alerts {
		patched = append(patched, a.row.fields.PatchedVersion)
	}

	to, atLeast, _ := patchTo(patched)
	if to != "" || len(atLeast) == 0 {
		return to
	}

	return "at least " + strings.Join(atLeast, " and ")
}

// patchedIn says the package and the version that fixes it: "Fixed in golang.org/x/net
// 0.31.0", or the package alone when none is patched.
func patchedIn(pkg, version string) string {
	if version == "" {
		return pkg
	}

	return strings.TrimSpace("Fixed in " + pkg + " " + version)
}

// where says where an alert points, "" for nowhere or when not shown.
func where(l *Location, shown bool) string {
	if l == nil || l.Path == "" || !shown {
		return ""
	}

	if l.StartLine > 0 {
		return l.Path + ":" + strconv.Itoa(l.StartLine)
	}

	return l.Path
}

// secretWords says what a leaked secret's alert says of how far it reaches.
func secretWords(f fields) string {
	var parts []string

	if f.Validity == ValidityActive {
		parts = append(parts, "its provider says it still works")
	}

	if f.PubliclyLeaked {
		parts = append(parts, "leaked in public")
	}

	return strings.Join(parts, ", ")
}

// joinParts joins the parts that aren't "" with " · ".
func joinParts(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · ")
}
