package secalerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/store"
)

// View is what the Security tab shows: the cards, each in the place the user's triage puts
// it. A card part of whose alerts are set aside is in each place, with the alerts set aside
// there. Every list is never nil; each is empty while the switch is off.
//
// A view is built once per change and shared by every read until what it was built from
// changes (cache.go): the View a read returns shares its lists, cards, and rows with every
// other read of the same build, so no caller ever changes one; each makes its own copy of
// what it would change.
type View struct {
	// Version names what the view holds: a hash of its JSON, the same for every build that
	// holds the same and another once anything in it changes, which a window holding it
	// sends back (CardsIfChanged) to be sent the view only when it changed.
	Version string `json:"version"`

	// Enabled is the switch: off, the view holds nothing.
	Enabled bool `json:"enabled"`

	// Open are the cards by fix not set aside, Snoozed those snoozed, and Dismissed those
	// dismissed, in the fix lens, each in the Level order: leaked secrets first, then by
	// severity, a card only on development dependencies after the others of its level, then
	// those with more repositories to do (Card.ToDo), then the newest. In the repository
	// lens all three are empty: its cards are the repositories' (RepoCard), in Shown alone.
	Open      []Card `json:"open"`
	Snoozed   []Card `json:"snoozed"`
	Dismissed []Card `json:"dismissed"`

	// Badge is the tab's badge: how many cards its Open list shows in the lens shown, so a tab
	// that holds a card always says so: the cards by fix not set aside in the fix lens, the
	// repositories' cards Open holds in the repository lens. Asking is how many of those ask
	// (Card.Asks, RepoCard.Asks): one with a row, or a fix unit, that still asks something of
	// the user and is neither low nor only on development dependencies, the one rule of either
	// lens and the menu bar (Row.Counts), so a card whose every row or fix is being handled
	// stops asking; the tab marks its badge while one does. Both count the same whatever the
	// order shown.
	Badge  int `json:"badge"`
	Asking int `json:"asking"`

	// Posture is where the open alerts stand under no filter (posture.go), the same in
	// either lens.
	Posture Posture `json:"posture"`

	// Lens is what the tab's cards are of, as the user last chose it (SetLens), the same for
	// every list: LensRepo until they choose.
	Lens Lens `json:"lens"`

	// Order is the order the tab shows its cards in, as the user last chose it
	// (SetSortOrder), the same for every list: SortLevel until they choose. Shown is each
	// list in it, in sections (order.go), which the tab shows as they come; Open,
	// Snoozed, and Dismissed stay in the Level order whatever it is.
	Order SortOrder `json:"order"`
	Shown Shown     `json:"shown"`

	// Samples reports sample alerts standing in for the user's own (StandIn), as a build
	// from source's inspector puts in: their repositories are samples, so the window offers
	// nothing that acts on one, neither Clone it nor a fix.
	Samples bool `json:"samples"`

	// Batches is how far each batch not resolved on a repository the sweep reads has got
	// (batchprogress.go), by repository, then as they started; and Passes the next pass
	// each repository whose last batch's pull request merged offers (passes.go), by
	// repository. Both never nil.
	Batches []BatchProgress `json:"batches"`
	Passes  []NextPass      `json:"passes"`
}

// Card is the alerts one fix clears: a Dependabot package's bump (every advisory of it), or
// a code scanning rule, on every repository it is raised on, a row each; or one leaked
// secret on one repository.
type Card struct {
	// Key names the card for its triage and the window: its kind and its group, or, for a
	// secret, the alert's own key.
	Key  string `json:"key"`
	Kind Kind   `json:"kind"`

	// Group is what fixes it: the package's ecosystem and name (ecosystem/package, as
	// packageGroup writes them), the tool and the rule (tool/rule), or the secret's type.
	Group string `json:"group"`

	// Severity is the worst of its alerts', and Title its one line: the package's name, the
	// rule's name, or the secret's type, as GitHub names them.
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`

	// DevelopmentOnly reports a Dependabot card each of whose alerts is on a development
	// dependency, which sorts below the others of its level.
	DevelopmentOnly bool `json:"developmentOnly"`

	// Package is a Dependabot card's (its package, the bump that clears it, and its
	// advisories), Rule a code scanning card's, and Secret a secret scanning card's, nil for
	// the other kinds; a rule and a secret from its newest alert.
	Package *Package `json:"package"`
	Rule    *Rule    `json:"rule"`
	Secret  *Secret  `json:"secret"`

	// Repos is how many repositories it has a row for, and Alerts how many alerts they hold.
	Repos  int `json:"repos"`
	Alerts int `json:"alerts"`

	// States counts its rows by state, in the order of RowState, the states none is in left
	// out: what its one line sums up ("3 fixing, 1 PR open, 4 to do").
	States []StateCount `json:"states"`

	// ToDo is how many of its rows still ask something of the user (RowState.Asks), and
	// Asks whether one of those counts toward the badge's mark (View.Asking, Row.Counts):
	// neither low nor only on development dependencies.
	ToDo int  `json:"toDo"`
	Asks bool `json:"asks"`

	// NewestAt is when its newest alert was raised (GitHub's time, or when the app first
	// saw it, when GitHub gave none), and FirstSeenAt when the app first saw any of them,
	// as RFC 3339.
	NewestAt    string `json:"newestAt"`
	FirstSeenAt string `json:"firstSeenAt"`

	// SnoozedUntil is when the card's own snooze ends, and DismissedAt when the user
	// dismissed it, as RFC 3339, "" for none, and for the card where its own triage doesn't
	// put it: with an alert that joined it since, or one set aside alone.
	SnoozedUntil string `json:"snoozedUntil"`
	DismissedAt  string `json:"dismissedAt"`

	// Rows are its repositories, worst first, then the newest, then by name: those GitHub
	// raised an alert on, and, on a Go advisory's card, those the clones alone raise
	// (Row.Blast), after the alerts of their level.
	Rows []Row `json:"rows"`

	// Sessions and Pulls are its rows' (Row.Sessions, Row.Pulls), in the order of its rows,
	// each once, every pull request naming its repository: what its next move and session
	// tag show. Never nil.
	Sessions []SessionContext `json:"sessions"`
	Pulls    []PullContext    `json:"pulls"`

	// Blast is what a Go advisory's card says of the clones checked for the repositories
	// without an alert of it (its blast radius: when they were read, how many were checked,
	// and those left out), nil for any other card, before the clones were read, and on a
	// card of one repository in the Repo and Org orders.
	Blast *CardBlast `json:"blast"`
}

// Advisory is a Dependabot alert's advisory and the package it covers, as OpenAlert gives
// it.
type Advisory struct {
	GHSA            string   `json:"ghsa"`
	CVEs            []string `json:"cves"`
	Summary         string   `json:"summary"`
	URL             string   `json:"url"`
	Package         string   `json:"package"`
	Ecosystem       string   `json:"ecosystem"`
	VulnerableRange string   `json:"vulnerableRange"`
	PatchedVersion  string   `json:"patchedVersion"`
}

// Rule is a code scanning card's tool and rule.
type Rule struct {
	Tool        string `json:"tool"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Secret is a secret scanning card's type, as GitHub names it, whether it is one of the
// generic types GitHub's default list leaves out, and who issued it, where it is revoked,
// when the app can tell from its type ("" otherwise, and for a generic type). It never
// holds the secret.
type Secret struct {
	Type     string `json:"type"`
	TypeName string `json:"typeName"`
	Generic  bool   `json:"generic"`
	Provider string `json:"provider"`
}

// Row is one repository's alerts on a card.
type Row struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`

	// RepoKey names the repository for its triage, as a Target of TargetRepo: owner/name in
	// lower case.
	RepoKey string `json:"repoKey"`

	// SnoozedUntil is when the repository's own snooze ends, and DismissedAt when the user
	// dismissed it whole, as RFC 3339, "" for none, and for a row that triage doesn't put
	// where it is: one each of whose alerts is where its card's or its own triage puts it.
	SnoozedUntil string `json:"snoozedUntil"`
	DismissedAt  string `json:"dismissedAt"`

	// Cloned reports a repository among the user's clones; one that isn't is pinned alone.
	// Pinned reports one pinned, by its own rule or its org's. Dir is where its clone is, as
	// the last listing of the clones found it, and DisplayDir that folder as the window shows
	// it (under ~): both "" for one not cloned, or before a listing in this run.
	Cloned     bool   `json:"cloned"`
	Pinned     bool   `json:"pinned"`
	Dir        string `json:"dir"`
	DisplayDir string `json:"displayDir"`

	// Read is how the last read of the card's list there went, and Problem GitHub's words
	// for one that didn't list: a row whose list can't be read now shows the alerts it
	// last listed, and says so.
	Read    Read   `json:"read"`
	Problem string `json:"problem"`

	// Truncated reports more open alerts of the list there than GitHub listed: the rest
	// are on GitHub alone.
	Truncated bool `json:"truncated"`

	// Severity is the worst of its alerts', and NewestAt when the newest was raised.
	Severity Severity `json:"severity"`
	NewestAt string   `json:"newestAt"`

	// Units are the fix units its alerts and its clone rows make there, each as the posture
	// counts it (RowUnit), never nil: a row of one change has one, a package's row one per
	// manifest, and a row the clones alone raise one, behind when GitHub closed its alert
	// there. The window counts the posture again from them under a filter.
	Units []RowUnit `json:"units"`

	// State is what is already happening about its alerts there, set by Context, the first
	// of what applies, in the order of RowState; Lines are the rest of what applies, which
	// its drawer lists. A row nothing applies to is to do, its Context saying only that.
	State   RowState  `json:"state"`
	Context Context   `json:"context"`
	Lines   []Context `json:"lines"`

	// StillWaiting reports a row waiting for GitHub WaitingFor (a day) after its related
	// pull request merged.
	StillWaiting bool `json:"stillWaiting"`

	// DevelopmentOnly reports a Dependabot row each of whose alerts is on a development
	// dependency, which counts toward neither the badge's mark nor the menu bar.
	DevelopmentOnly bool `json:"developmentOnly"`

	// Alerts are its alerts, worst first, then by number: none on a row the clones alone
	// raise (Blast).
	Alerts []Alert `json:"alerts"`

	// AdminOnly are the repository's secret scanning lists (the default one, and the generic
	// secrets' while their switch is on) GitHub refused where the viewer isn't an admin:
	// GitHub shows them to admins alone, so what is open there isn't known, never none.
	AdminOnly []List `json:"adminOnly"`

	// Sessions are the agent sessions of the fixes launched for its alerts there, each in
	// its fix's task worktree, newest first, those that ended lately included, never nil:
	// what its session tag and panel show beside whatever state it is in (a fix's row is
	// Fixing only while one is Active), which the window finds by ID in its own list of the
	// sessions, as an inbox card finds its item's. Pulls are its related pull requests (the
	// fix's, Dependabot's, and those that bump the package), each once, with where each
	// stands (its checks and review included) and, for one the inbox holds, its item, which
	// a click opens in the review sheet; never nil.
	Sessions []SessionContext `json:"sessions"`
	Pulls    []PullContext    `json:"pulls"`

	// Batch is what the batch the row follows, the one still under way of those that took on
	// any of its alerts (RowBatch), did of the units among them: how many it ticked done, and
	// those it gave back, to do again, with why; nil while no batch took any on.
	Batch *RowBatch `json:"batch"`

	// Blast is a row no alert of GitHub's is behind, which the clones alone raise on a Go
	// advisory's card: a repository with no open alert of it whose clone requires its
	// package at a version it covers, its key for a fix's launch and each go.mod that does;
	// nil for a row of GitHub's alerts. With an alert of it GitHub closed there, the row is
	// RowBehind; otherwise its state is what is happening about it, to do when nothing is.
	Blast *Blast `json:"blast"`

	// Raised is, on a row of alerts of a Go package's card, what the repository's clone alone
	// raises of the package's other advisories there (as Blast says it: its key, for a fix
	// that bumps that far, the advisories, and each go.mod), never counted as alerts; nil for
	// none.
	Raised *Blast `json:"raised"`
}

// Alert is one alert on one repository. The fields of the other kinds are empty.
type Alert struct {
	// Key names the alert for its triage: its kind, repository, and number.
	Key      string   `json:"key"`
	Number   int      `json:"number"`
	URL      string   `json:"url"`
	Severity Severity `json:"severity"`

	// CreatedAt and UpdatedAt are GitHub's times, "" when it gave none; FirstSeenAt when a
	// read first listed it open; SnoozedUntil and DismissedAt the alert's own triage, "" for
	// none. All are RFC 3339. When a read last listed it is never sent: every sweep moves it,
	// and the window shows nothing of it.
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
	FirstSeenAt  string `json:"firstSeenAt"`
	SnoozedUntil string `json:"snoozedUntil"`
	DismissedAt  string `json:"dismissedAt"`

	// A Dependabot alert's advisory (its GHSA ID, one of its package card's advisories),
	// its manifest, what it requires, whether that is a runtime or a development dependency,
	// and what Dependabot did about it: its pull request, or why it couldn't open one.
	GHSA            string           `json:"ghsa"`
	ManifestPath    string           `json:"manifestPath"`
	Requirements    string           `json:"requirements"`
	Scope           Scope            `json:"scope"`
	DependabotPull  *Pull            `json:"dependabotPull"`
	DependabotError *DependabotError `json:"dependabotError"`

	// A code scanning alert's branch and what the tool said; Location is where its newest
	// instance is, or where GitHub first found a secret, nil for nowhere in a file.
	Ref      string    `json:"ref"`
	Message  string    `json:"message"`
	Location *Location `json:"location"`

	// A secret scanning alert's: found in more places, whether its provider says it still
	// works, and whether it leaked in public, into other repositories, or past push
	// protection.
	MoreLocations          bool     `json:"moreLocations"`
	Validity               Validity `json:"validity"`
	PubliclyLeaked         bool     `json:"publiclyLeaked"`
	MultiRepo              bool     `json:"multiRepo"`
	PushProtectionBypassed bool     `json:"pushProtectionBypassed"`
}

// Pull is a pull request an alert names: Dependabot's own for it.
type Pull struct {
	Number int       `json:"number"`
	State  PullState `json:"state"`

	// MergedAt is when it merged, as RFC 3339, "" unless it did.
	MergedAt string `json:"mergedAt"`

	// HeadRef is its head branch.
	HeadRef string `json:"headRef"`

	// Checks is GitHub's overall result of its checks as the sweep last read it (SUCCESS,
	// FAILURE, ERROR, PENDING, or EXPECTED), "" for none or before a read said.
	Checks string `json:"checks"`
}

// DependabotError is why Dependabot couldn't open a pull request for an alert, in its own
// words.
type DependabotError struct {
	Type  string `json:"type"`
	Title string `json:"title"`
}

// Location is where in a repository an alert points: a file and its lines, and the commit.
type Location struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Commit    string `json:"commit"`
}

// Cards returns the cards, each in the place the user's triage puts it, and each list in
// the order the user chose. It asks GitHub nothing. While the switch is off, the view is
// empty.
func (s *Service) Cards(ctx context.Context) (View, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	b, err := s.built(ctx)

	return b.view, err
}

// CardsRead is a read of the cards that sends them only when they changed: the version of
// the view as it is now, and the view, nil while it is the version the window holds.
type CardsRead struct {
	Version string `json:"version"`
	View    *View  `json:"view"`
}

// CardsIfChanged returns the version of the view as Cards would return it now, and the view
// itself only when its version isn't version, the one the window holds (View.Version): a
// window that reads the cards on every change it hears decodes them only when they changed.
// "" holds no view, so it is always sent the view. It asks GitHub nothing.
func (s *Service) CardsIfChanged(ctx context.Context, version string) (CardsRead, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	b, err := s.built(ctx)
	if err != nil {
		return CardsRead{}, err
	}

	return readOf(b.view, version), nil
}

// readOf is a read of view for a window that holds version: its version alone while it is
// version, else the view too.
func readOf(view View, version string) CardsRead {
	if version != "" && version == view.Version {
		return CardsRead{Version: version}
	}

	return CardsRead{Version: view.Version, View: &view}
}

// shownAlert is an open alert of a repository the sweep reads, decoded.
type shownAlert struct {
	repo        repo.Name
	kind        Kind
	row         alertRow
	firstSeenAt time.Time

	// keys are its keys as its decode worked them out once (decodeShown), "" for an alert
	// made up otherwise, whose keys are worked out when asked.
	keys alertKeys
}

// alertKeys are an alert's keys: its repository's, its own, and its card's.
type alertKeys struct {
	repo, alert, card string
}

// keyed is a with its keys worked out, as a decode keeps them.
func (a shownAlert) keyed() shownAlert {
	a.keys = alertKeys{
		repo: a.repo.Key(), alert: alertKey(a.kind, a.repo, a.row.number), card: a.row.cardKey(a.kind, a.repo),
	}

	return a
}

// key is the alert's key.
func (a shownAlert) key() string {
	if a.keys.alert != "" {
		return a.keys.alert
	}

	return alertKey(a.kind, a.repo, a.row.number)
}

// cardKey is the key of the alert's card.
func (a shownAlert) cardKey() string {
	if a.keys.card != "" {
		return a.keys.card
	}

	return a.row.cardKey(a.kind, a.repo)
}

// repoKey is the key of the alert's repository (repo.Name.Key).
func (a shownAlert) repoKey() string {
	if a.keys.repo != "" {
		return a.keys.repo
	}

	return a.repo.Key()
}

// list is the list the alert is on: a generic secret's is the generic secrets' read.
func (a shownAlert) list() List {
	if a.kind == KindSecretScanning && isGeneric(a.row.fields.SecretType) {
		return ListGenericSecrets
	}

	return List(a.kind)
}

// newestAt is when the alert was raised, or when the app first saw it.
func (a shownAlert) newestAt() time.Time {
	if a.row.createdAt != nil {
		return *a.row.createdAt
	}

	return a.firstSeenAt
}

// alertKey is the key of alert number on repository r, of kind: kind:owner/name#number,
// the name in lower case.
func alertKey(kind Kind, r repo.Name, number int) string {
	return string(kind) + ":" + r.Key() + "#" + strconv.Itoa(number)
}

// cardKey is the key of the card an alert of kind in group is on, of package pkg of
// ecosystem for a Dependabot alert: kind:<its card's group> (cardGroup), or, for a secret,
// whose card is the alert itself, the alert's key.
func cardKey(kind Kind, group, ecosystem, pkg string, r repo.Name, number int) string {
	if kind == KindSecretScanning {
		return alertKey(kind, r, number)
	}

	return string(kind) + ":" + cardGroup(kind, group, ecosystem, pkg)
}

// cardGroup is the group of the card of an alert of kind in group, of package pkg of
// ecosystem for a Dependabot alert: a Dependabot alert's package (packageGroup, its
// advisory in the package's place when it names none), and any other's own group.
func cardGroup(kind Kind, group, ecosystem, pkg string) string {
	if kind == KindDependabot {
		return packageGroup(ecosystem, cmp.Or(pkg, group))
	}

	return group
}

// cardKey is the key of the card the alert row, of kind on r, is on.
func (r alertRow) cardKey(kind Kind, on repo.Name) string {
	return cardKey(kind, r.group, r.fields.Ecosystem, r.fields.Package, on, r.number)
}

// counts is how many open alerts the repositories the sweep reads have, how many cards
// they make, set aside or not, and the tab's badge.
type counts struct {
	open, cards, badge int
}

// shownAlerts reads every open alert of the repositories the sweep reads, but the generic
// secrets' while their switch is off. The list is shared with every read of the same rows
// (decodeOpen), so no caller changes it.
func (s *Service) shownAlerts(ctx context.Context, cfg securityprefs.Config) ([]shownAlert, error) {
	rows, err := s.q.ListShownAlerts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the security alerts: %w", err)
	}

	alerts, err := s.decodeOpen(rows, rowsKey(rows))
	if err != nil {
		return nil, err
	}

	return withoutGeneric(alerts, cfg.GenericSecrets), nil
}

// withoutGeneric is alerts but the generic secrets' while their switch (generic) is off: alerts
// itself while it is on, and a list of its own otherwise, so alerts stays as it was.
func withoutGeneric(alerts []shownAlert, generic bool) []shownAlert {
	if generic {
		return alerts
	}

	out := make([]shownAlert, 0, len(alerts))

	for _, a := range alerts {
		if a.list() != ListGenericSecrets {
			out = append(out, a)
		}
	}

	return out
}

// decodeShown decodes one stored open alert, its keys worked out once.
func decodeShown(r queries.ListShownAlertsRow) (shownAlert, error) {
	f, err := store.DecodeJSON[fields](r.Fields)
	if err != nil {
		return shownAlert{}, fmt.Errorf("read alert %d of %s/%s: %w", r.Number, r.RepoOwner, r.RepoName, err)
	}

	out := shownAlert{
		repo: repo.Name{Owner: r.RepoOwner, Repo: r.RepoName}, kind: Kind(r.Kind),
		row: alertRow{
			number: int(r.Number), severity: Severity(r.Severity), group: r.GroupKey, fields: f, url: r.HtmlURL,
			createdAt: r.CreatedAt, updatedAt: r.UpdatedAt,
		},
		firstSeenAt: r.FirstSeenAt,
	}

	if r.DependabotPR != nil {
		pull, decodeErr := store.DecodeJSON[Pull](*r.DependabotPR)
		if decodeErr != nil {
			return shownAlert{}, fmt.Errorf("read alert %d of %s/%s: %w", r.Number, r.RepoOwner, r.RepoName, decodeErr)
		}

		out.row.pull = &pull
	}

	if r.DependabotError != nil {
		e, decodeErr := store.DecodeJSON[DependabotError](*r.DependabotError)
		if decodeErr != nil {
			return shownAlert{}, fmt.Errorf("read alert %d of %s/%s: %w", r.Number, r.RepoOwner, r.RepoName, decodeErr)
		}

		out.row.depError = &e
	}

	return out.keyed(), nil
}

// place is where the user's triage puts an alert.
type place int

const (
	placeOpen place = iota
	placeSnoozed
	placeDismissed
)

// placing is what places each alert, and builds its card and row: how each repository's
// lists read (caps), every card and alert set aside (triage), the pinned and muted
// repositories (rules), and the moment (now).
type placing struct {
	caps   map[capKey]capRow
	triage map[triageKey]triageRow
	rules  reporules.Rules
	now    time.Time

	// facts are what the rows read of what is already happening about their alerts.
	facts *rowFacts

	// radii are the Go advisories' blast radius, by advisory: the rows the clones alone
	// raise, which join their package's card (cardRadius.card) in the place radiusAt says,
	// by the card's key (radiusPlaces). radiusCards are radii by the key of the card each
	// joins, in the order of their advisories (radiiByCard), which placeCards works out.
	radii       map[string]cardRadius
	radiusAt    map[string]place
	radiusCards map[string][]cardRadius

	// generic is the Generic secrets switch, which decides whether the generic secrets'
	// list is one a row says only admins see.
	generic bool

	// dirs are where each clone is, by its repository's key, which a cloned row names.
	dirs map[string]CloneDir

	// repos is what each repository's rows share, by its key, worked out once for the
	// first of them (placeCards sets it; nil works it out for each row).
	repos map[string]repoFacts

	// units takes the fix units each card's row makes as it is built (rowUnits), shared by every
	// copy of the placing; nil takes none (placeAll sets it).
	units *unitSink

	// repoLens builds the view of the repository lens: its units kept for the repositories'
	// cards, and the cards by fix lean, as the menu bar and a card's Refresh read them alone:
	// their rows hold no alert one by one, no session, and no pull request.
	repoLens bool
}

// repoFacts is what every row of one repository says alike: whether it is pinned, and the
// secret scanning lists only its admins see.
type repoFacts struct {
	pinned    bool
	adminOnly []List
}

// repoOf is what the rows of r, keyed key, share, worked out once while p keeps them.
func (p placing) repoOf(r repo.Name, key string) repoFacts {
	if got, ok := p.repos[key]; ok {
		return got
	}

	out := repoFacts{pinned: p.rules.IsPinned(r), adminOnly: p.adminOnlyOf(key)}

	if p.repos != nil {
		p.repos[key] = out
	}

	return out
}

// adminOnlyOf are the secret scanning lists GitHub refused where the viewer isn't an admin
// (adminOnly) on the repository keyed key, by p's caps, the generic secrets' only while
// their switch is on; never nil.
func (p placing) adminOnlyOf(key string) []List {
	out := []List{}

	for _, l := range []List{ListSecretScanning, ListGenericSecrets} {
		if l == ListGenericSecrets && !p.generic {
			continue
		}

		if c, ok := p.caps[capKey{repo: key, list: l}]; ok && adminOnly(c, p.caps) {
			out = append(out, l)
		}
	}

	return out
}

// triageOf returns the triage that sets a aside, the most specific first: its card's, when
// the card was set aside while it held a, else its own, else its repository's.
func (p placing) triageOf(a shownAlert) (triageRow, bool) {
	if t, ok := activeTriage(p.triage, TargetCard, a.cardKey(), p.now); ok && t.covers(a.key()) {
		return t, true
	}

	if t, ok := activeTriage(p.triage, TargetAlert, a.key(), p.now); ok {
		return t, true
	}

	return p.repoTriage(a.repoKey())
}

// repoTriage returns how the repository keyed key is set aside whole at now, by its own
// triage.
func (p placing) repoTriage(key string) (triageRow, bool) {
	return activeTriage(p.triage, TargetRepo, key, p.now)
}

// setAsideByRepo reports whether a's repository's triage is what sets a aside: neither
// its card's nor its own does.
func (p placing) setAsideByRepo(a shownAlert) bool {
	if _, ok := p.repoTriage(a.repoKey()); !ok {
		return false
	}

	if t, ok := activeTriage(p.triage, TargetCard, a.cardKey(), p.now); ok && t.covers(a.key()) {
		return false
	}

	_, own := activeTriage(p.triage, TargetAlert, a.key(), p.now)

	return !own
}

// placeOf is where the user's triage puts a: its card's, when the card was set aside while
// it held a, else its own, else its repository's, else open.
func (p placing) placeOf(a shownAlert) place {
	if t, ok := p.triageOf(a); ok {
		return t.place()
	}

	return placeOpen
}

// placeCards groups alerts into cards in the place each alert's triage puts it (placeOf),
// a card part of whose alerts are set aside in each place, the rows of a Go advisory's
// blast radius joining its card in one of them (radiusPlace), but those of a repository set
// aside whole, which raise nothing. It stops with ctx's error once ctx ends.
func placeCards(ctx context.Context, alerts []shownAlert, p placing) (View, counts, error) {
	pl, err := placeAll(ctx, alerts, p)

	return pl.view, pl.n, err
}

// placed is what placeAll places: the view by fix (its lists, its badge, and its mark), its
// counts, where the open alerts stand (Posture), each place's fix units by repository in the
// repository lens (rowUnits), and the placing that placed them.
type placed struct {
	view    View
	n       counts
	posture Posture
	units   [3]map[string][]*placedUnit
	p       placing
}

// placeAll is placeCards' view and counts, with each place's alerts grouped into fix units
// too, as each card's row is built, the row counting its own (Row.Units). It stops with ctx's
// error once ctx ends.
func placeAll(ctx context.Context, alerts []shownAlert, p placing) (placed, error) {
	byPlace := [3]map[string][]shownAlert{{}, {}, {}}
	cards := map[string]bool{}

	for _, a := range alerts {
		card := a.cardKey()
		cards[card] = true
		at := p.placeOf(a)
		byPlace[at][card] = append(byPlace[at][card], a)
	}

	p.repos = map[string]repoFacts{}
	p.radii = p.withoutReposSetAside(p.radii)
	p.radiusCards = radiiByCard(p.radii)
	p.radiusAt = radiusPlaces(byPlace, p)
	p.units = newUnitSink(byPlace, p.repoLens)
	out := placed{p: p}
	lists := [3]*[]Card{&out.view.Open, &out.view.Snoozed, &out.view.Dismissed}

	for i, groups := range byPlace {
		cardsAt, err := placedCards(ctx, groups, place(i), p)
		if err != nil {
			return placed{}, err
		}

		*lists[i] = cardsAt
	}

	out.units = p.units.units
	out.view.Badge = len(out.view.Open)
	out.posture = postureOf(p.units.tally, len(out.view.Open))

	for _, c := range out.view.Open {
		if c.Asks {
			out.view.Asking++
		}
	}

	out.n = counts{open: len(alerts), cards: len(cards), badge: out.view.Badge}

	return out, nil
}

// placedCards builds the cards of groups, each card's alerts by its key, in the place at,
// in the Level order, stopping with ctx's error once ctx ends.
func placedCards(ctx context.Context, groups map[string][]shownAlert, at place, p placing) ([]Card, error) {
	out := make([]Card, 0, len(groups))

	for key, in := range groups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		out = append(out, placedCard(key, in, at, p))
	}

	sortCards(out)

	return out, nil
}

// buildCard builds the card key from its alerts in the place at, one row per repository,
// with the clone rows of joined (its advisories' blast radii that join it there): a
// repository with alerts of it holds those its clone raises too (Row.Raised), and one with
// none a row of its own (buildRadiusRow); the card's own triage times only where that
// triage puts it.
func buildCard(key string, alerts []shownAlert, joined []cardRadius, at place, p placing) Card {
	byRepo := map[string][]shownAlert{}
	for _, a := range alerts {
		byRepo[a.repoKey()] = append(byRepo[a.repoKey()], a)
	}

	newest, first, devOnly := spanOf(alerts)
	card := Card{Key: key, Kind: newest.kind, Rows: cardRows(key, byRepo, radiusPartsByRepo(joined), at, p)}

	card.Severity = card.Rows[0].Severity
	card.Repos, card.Alerts = len(card.Rows), len(alerts)
	card.States = stateCounts(card.Rows)
	card.ToDo = asking(card.Rows)
	card.Asks = slices.ContainsFunc(card.Rows, Row.Counts)
	card.NewestAt, card.FirstSeenAt = clock.Format(newest.newestAt()), clock.Format(first)
	card.DevelopmentOnly = devOnly
	describeCard(&card, alerts, newest)
	withRadiusAdvisories(card.Package, joined, card.Rows)
	sumWork(&card)

	if len(joined) > 0 {
		card.Blast = mergedBlast(joined)
	}

	if t, ok := activeTriage(p.triage, TargetCard, key, p.now); ok && t.place() == at {
		card.SnoozedUntil, card.DismissedAt = t.times()
	}

	return card
}

// spanOf is, of a card's alerts, the newest, the first time any was seen, and whether every
// one is on a development dependency alone (Dependabot's alone can be).
func spanOf(alerts []shownAlert) (newest shownAlert, first time.Time, devOnly bool) {
	newest, first = alerts[0], alerts[0].firstSeenAt
	devOnly = newest.kind == KindDependabot

	for _, a := range alerts {
		if a.newestAt().After(newest.newestAt()) {
			newest = a
		}

		if a.firstSeenAt.Before(first) {
			first = a.firstSeenAt
		}

		devOnly = devOnly && a.row.fields.Scope == ScopeDevelopment
	}

	return newest, first, devOnly
}

// cardRows are the rows of the card key in the place at, in their order: one per repository
// of byRepo, its alerts, with what its clone raises of clones, the clone rows by repository;
// and one of its own for each repository of clones with no alert of it there.
func cardRows(key string, byRepo map[string][]shownAlert, clones map[string][]unitRadius, at place, p placing) []Row {
	rows := make([]Row, 0, len(byRepo)+len(clones))

	for repoKey, in := range byRepo {
		rows = append(rows, buildRow(in, clones[repoKey], at, p))
	}

	for repoKey, parts := range clones {
		if _, ok := byRepo[repoKey]; !ok {
			rows = append(rows, buildRadiusRow(key, parts, at, p))
		}
	}

	slices.SortFunc(rows, compareRows)

	return rows
}

// placedCard is buildCard's card key in the place at, with the rows of its advisories'
// blast radii that join it there (joining).
func placedCard(key string, alerts []shownAlert, at place, p placing) Card {
	return buildCard(key, alerts, p.joining(key, at), at, p)
}

// joining are the views of the blast radii of the card key's advisories (radiiByCard)
// whose rows join it in the place at (radiusPlaces).
func (p placing) joining(key string, at place) []cardRadius {
	var out []cardRadius

	for _, c := range p.radiusCards[key] {
		if got, ok := p.radiusAt[radiusAt(key, c.group)]; ok && got == at {
			out = append(out, c)
		}
	}

	return out
}

// asking is how many of rows still ask something of the user (RowState.Asks).
func asking(rows []Row) int {
	n := 0

	for _, r := range rows {
		if r.State.Asks() {
			n++
		}
	}

	return n
}

// describeCard sets the card's group, its title, and its kind's part, from alerts, its
// alerts, and newest, the newest of them: a Dependabot card's package, every advisory of it,
// and its bump (packageOf), titled by the package; a rule or a secret as newest says it.
func describeCard(card *Card, alerts []shownAlert, newest shownAlert) {
	f := newest.row.fields
	card.Group = cardGroup(card.Kind, newest.row.group, f.Ecosystem, f.Package)

	switch card.Kind {
	case KindDependabot:
		card.Package = packageOf(alerts, newest)
		card.Title = card.Package.Name
	case KindCodeScanning:
		card.Title = cmp.Or(f.RuleName, f.RuleDescription, f.RuleID)
		_, card.Rule, _ = describeAlert(card.Kind, newest.row.group, f)
	case KindSecretScanning:
		card.Title = cmp.Or(f.SecretTypeName, f.SecretType, "Secret")
		_, _, card.Secret = describeAlert(card.Kind, newest.row.group, f)
	}
}

// describeAlert is one alert's part, of kind in group, from f, its fields: a Dependabot
// alert's advisory, a code scanning alert's rule, or a secret's type, the others nil.
func describeAlert(kind Kind, group string, f fields) (*Advisory, *Rule, *Secret) {
	switch kind {
	case KindDependabot:
		return &Advisory{
			GHSA: group, CVEs: nonNil(f.CVEs), Summary: f.Summary, URL: f.AdvisoryURL, Package: f.Package,
			Ecosystem: f.Ecosystem, VulnerableRange: f.VulnerableRange, PatchedVersion: f.PatchedVersion,
		}, nil, nil
	case KindCodeScanning:
		return nil, &Rule{Tool: f.Tool, ID: f.RuleID, Name: f.RuleName, Description: f.RuleDescription}, nil
	case KindSecretScanning:
		return nil, nil, &Secret{
			Type: f.SecretType, TypeName: f.SecretTypeName, Generic: isGeneric(f.SecretType),
			Provider: secretProvider(f.SecretType),
		}
	default:
		return nil, nil, nil
	}
}

// buildRow builds one repository's row from its alerts on a card, and clones, the rows its
// clone alone raises of the card's other advisories there (none behind GitHub's closed
// alert, which fetching the clone clears), in the place at: what is happening about them
// there sets its state, each weighed on its own, so a pull request or a fix that covers only
// some of them leaves the row to do, beside it among its lines (weigh). Those its clone
// raises are named apart (Raised), never counted as alerts, and its severity is the worst of
// both.
func buildRow(alerts []shownAlert, clones []unitRadius, at place, p placing) Row {
	first := alerts[0]
	key := first.repoKey()
	shared := p.repoOf(first.repo, key)
	row := Row{
		Owner: first.repo.Owner, Name: first.repo.Repo, RepoKey: key, Alerts: []Alert{},
		Read: ReadUnread, Pinned: shared.pinned, AdminOnly: shared.adminOnly,
		Sessions: []SessionContext{}, Pulls: []PullContext{},
	}

	if t, ok := p.repoTriage(key); ok && slices.ContainsFunc(alerts, p.setAsideByRepo) {
		row.SnoozedUntil, row.DismissedAt = t.times()
	}

	if c, ok := p.caps[capKey{repo: key, list: first.list()}]; ok {
		row.Cloned, row.Read, row.Problem, row.Truncated = c.cloned, c.read, c.problem, c.truncated
	}

	if row.Cloned {
		dir := p.dirs[key]
		row.Dir, row.DisplayDir = dir.Path, dir.Display
	}

	p.rowAlerts(&row, alerts)
	row.DevelopmentOnly = first.kind == KindDependabot && !slices.ContainsFunc(alerts, func(a shownAlert) bool {
		return a.row.fields.Scope != ScopeDevelopment
	})

	clones = raise(&row, clones)

	facts := p.facts
	if facts == nil {
		facts = noFacts(p.now)
	}

	slices.SortFunc(alerts, func(a, b shownAlert) int { return cmp.Compare(a.row.number, b.row.number) })

	w := p.weigh(first.kind, alerts, clones)
	row.Units = p.rowUnits(at, key, alerts, clones, w)
	lead := p.claimedLead(w.lead(triageContexts(alerts, at, p)), key, unitMembers{alerts: alerts, radii: clones}, row.Units)
	stateRow(&row, lead, p.now)

	if !p.repoLens {
		facts.setWork(&row, w.all, w.pulls)
	}

	return row
}

// rowAlerts sets on row its alerts (worst first, then by number), its worst severity, and when
// the newest was raised; in the repository lens (repoLens), its severity and time alone, its
// alerts listed by no card the window reads.
func (p placing) rowAlerts(row *Row, alerts []shownAlert) {
	newest, worst := alerts[0].newestAt(), alerts[0].row.severity

	if !p.repoLens {
		row.Alerts = make([]Alert, 0, len(alerts))
	}

	for i := range alerts {
		a := &alerts[i]
		newest = later(newest, a.newestAt())

		if a.row.severity.rank() < worst.rank() {
			worst = a.row.severity
		}

		if !p.repoLens {
			row.Alerts = append(row.Alerts, buildAlert(*a, p))
		}
	}

	slices.SortFunc(row.Alerts, func(a, b Alert) int {
		return cmp.Or(cmp.Compare(a.Severity.rank(), b.Severity.rank()), cmp.Compare(a.Number, b.Number))
	})

	row.Severity, row.NewestAt = worst, clock.Format(newest)
}

// raise names on row what clones, the clone rows of its repository, raise beside its alerts
// (Row.Raised), its severity the worst of both, and returns those it names: none behind
// GitHub's closed alert, which fetching the clone clears.
func raise(row *Row, clones []unitRadius) []unitRadius {
	behind := func(r unitRadius) bool { return r.row.behind }
	if slices.ContainsFunc(clones, behind) {
		clones = slices.DeleteFunc(slices.Clone(clones), behind)
	}

	if len(clones) == 0 {
		return clones
	}

	row.Raised = blastOf(clones)

	for _, r := range clones {
		if r.c.severity.rank() < row.Severity.rank() {
			row.Severity = r.c.severity
		}
	}

	return clones
}

// Counts reports whether r counts toward the badge's mark (View.Asking) and the menu bar: one
// of its fix units does (marks), so a unit being fixed never marks it for another one that is
// low or only on development dependencies.
func (r Row) Counts() bool {
	return slices.ContainsFunc(r.Units, RowUnit.marks)
}

// RowUnit is one fix unit of a card's row (Unit), as the posture counts it: its alerts by
// severity, the worst of them and of its clone rows, what is already happening about it
// (its state), whether each of its alerts is on a development dependency alone, and the
// numbers of the pull requests open about it (never nil). Alerts are which of the row's alerts
// it clears, by number, and Clones the advisories of the rows the clones raise that join it,
// A to Z, both never nil: the window narrows a row to the units a filter keeps by them, as the
// repository lens keeps those units, the row listing the alerts themselves. OldestCriticalAt
// is when its oldest critical alert was raised, "" for none (Unit.OldestCriticalAt).
// ClaimedBy, DoneIn, ReleasedBy, and Reason are what a batch did of it, as on its Unit: the
// task of the batch that claims it in force, of the one whose session did it (the unit reads
// that batch's Fixing until it resolves), or of the one that gave it back (to do again), and
// why; "" for none. So a row of units two batches hold says which holds which.
type RowUnit struct {
	Counts           SeverityCounts `json:"counts"`
	Severity         Severity       `json:"severity"`
	State            RowState       `json:"state"`
	Dev              bool           `json:"dev"`
	Pulls            []int          `json:"pulls"`
	Alerts           []int          `json:"alerts"`
	Clones           []string       `json:"clones"`
	OldestCriticalAt string         `json:"oldestCriticalAt"`
	ClaimedBy        string         `json:"claimedBy"`
	DoneIn           string         `json:"doneIn"`
	ReleasedBy       string         `json:"releasedBy"`
	Reason           string         `json:"reason"`
}

// marks reports whether u counts toward the badge's mark (marks).
func (u RowUnit) marks() bool {
	return marks(u.State, u.Severity, u.Dev)
}

// buildAlert converts one alert for the window.
func buildAlert(a shownAlert, p placing) Alert {
	f := a.row.fields
	out := Alert{
		Key: a.key(), Number: a.row.number, URL: a.row.url, Severity: a.row.severity,
		CreatedAt: formatTime(a.row.createdAt), UpdatedAt: formatTime(a.row.updatedAt),
		FirstSeenAt:  clock.Format(a.firstSeenAt),
		ManifestPath: f.ManifestPath, Requirements: f.Requirements, Scope: f.Scope,
		DependabotPull: a.row.pull, DependabotError: a.row.depError,
		Ref: f.Ref, Message: f.Message, Location: f.Location,
		MoreLocations: f.MoreLocations, Validity: f.Validity, PubliclyLeaked: f.PubliclyLeaked, MultiRepo: f.MultiRepo,
		PushProtectionBypassed: f.PushProtectionBypassed,
	}

	if a.kind == KindDependabot {
		out.GHSA = a.row.group
	}

	if t, ok := activeTriage(p.triage, TargetAlert, out.Key, p.now); ok {
		out.SnoozedUntil, out.DismissedAt = t.times()
	}

	return out
}

// sortCards puts cards in the Level order: leaked secrets first, then by severity, a card
// only on development dependencies after the others of its level, then those with more
// repositories to do, then the newest, then by key.
func sortCards(cards []Card) {
	slices.SortFunc(cards, func(a, b Card) int {
		return cmp.Or(
			compareTrue(a.Kind == KindSecretScanning, b.Kind == KindSecretScanning),
			cmp.Compare(a.Severity.rank(), b.Severity.rank()),
			compareTrue(!a.DevelopmentOnly, !b.DevelopmentOnly),
			cmp.Compare(b.ToDo, a.ToDo),
			strings.Compare(b.NewestAt, a.NewestAt),
			strings.Compare(a.Key, b.Key),
		)
	})
}

// compareRows orders a card's rows: worst first, then the newest, then by name ignoring
// case.
func compareRows(a, b Row) int {
	return cmp.Or(
		cmp.Compare(a.Severity.rank(), b.Severity.rank()),
		strings.Compare(b.NewestAt, a.NewestAt),
		strings.Compare(rowName(a), rowName(b)),
	)
}

// rowName is r's repository as owner/name in lower case: its RepoKey, or, for a row made
// without one, its owner and name folded.
func rowName(r Row) string {
	if r.RepoKey != "" {
		return r.RepoKey
	}

	return strings.ToLower(r.Owner + "/" + r.Name)
}

// compareTrue orders what is true before what is false.
func compareTrue(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

// formatTime is t as RFC 3339, "" for nil.
func formatTime(t *time.Time) string {
	if t == nil {
		return ""
	}

	return clock.Format(*t)
}

// later is the later of a and b.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}

	return a
}

// nonNil is list, or an empty list for nil.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}

	return list
}
