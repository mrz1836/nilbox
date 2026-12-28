package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/budget"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/manifests"
	"github.com/mrz1836/nilbox/internal/menubar"
	"github.com/mrz1836/nilbox/internal/notify"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	"github.com/mrz1836/nilbox/internal/paths"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/settings"
)

// secalertsGitHub reads the Security tab's alerts through the shared client's security
// reads, borrowing the token as the other reads do (secalerts.GitHub). With no token at all,
// as when signed out, nothing is asked, and the error is secalerts.ErrSignedOut, as it is
// for a token GitHub refuses.
type secalertsGitHub struct {
	tokens github.Tokens
	client *github.Client
}

// SecurityAlerts reads Dependabot's alerts of repos, with the pull requests of fixBranches
// and those pulls names by number.
func (g secalertsGitHub) SecurityAlerts(
	ctx context.Context, repos []repo.Name, fixBranches map[string][]string, pulls map[string][]int,
) (map[string]github.RepoAlerts, error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (map[string]github.RepoAlerts, error) {
		return g.client.SecurityAlerts(ctx, tok, repos, fixBranches, pulls)
	})

	return got, securitySignedOut(err)
}

// CodeScanningAlerts reads r's open code scanning alerts, conditional on etag.
func (g secalertsGitHub) CodeScanningAlerts(
	ctx context.Context, r repo.Name, etag string,
) (*github.AlertList[github.CodeScanningAlert], error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (*github.AlertList[github.CodeScanningAlert], error) {
		return g.client.CodeScanningAlerts(ctx, tok, r, etag)
	})

	return got, securitySignedOut(err)
}

// SecretScanningAlerts reads r's open secret scanning alerts of types, GitHub's default list
// for none, conditional on etag.
func (g secalertsGitHub) SecretScanningAlerts(
	ctx context.Context, r repo.Name, etag string, types ...string,
) (*github.AlertList[github.SecretScanningAlert], error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (*github.AlertList[github.SecretScanningAlert], error) {
		return g.client.SecretScanningAlerts(ctx, tok, r, etag, types...)
	})

	return got, securitySignedOut(err)
}

// AdvisoryRanges reads every range of versions the advisories ghsas cover in Go's
// ecosystem, by GHSA ID, many in one request.
func (g secalertsGitHub) AdvisoryRanges(ctx context.Context, ghsas []string) (map[string]github.AdvisoryRanges, error) {
	got, err := github.WithToken(ctx, g.tokens, func(tok github.Token) (map[string]github.AdvisoryRanges, error) {
		return g.client.AdvisoryRanges(ctx, tok, ghsas)
	})

	return got, securitySignedOut(err)
}

// securitySignedOut wraps err, when it says no token could be lent, or GitHub refused the
// token even after it was borrowed again (github.WithToken), as secalerts.ErrSignedOut, so
// the sweep stops there rather than recording every read as failed.
func securitySignedOut(err error) error {
	if errors.Is(err, github.ErrNotLoggedIn) || errors.Is(err, github.ErrGHNotFound) || github.IsBadCredentials(err) {
		return fmt.Errorf("%w: %w", secalerts.ErrSignedOut, err)
	}

	return err
}

// secalertsRepos tells the sweep which repositories it reads (secalerts.Repos): the clones
// in the repository locations the settings name whose origin is on GitHub, read with the
// read-only remote lookup Release and Deps read them with, and the pinned and muted
// repositories and orgs, as stored.
type secalertsRepos struct {
	settings *settings.Service
	home     string
	git      execpath.Runner
	reader   *localrepos.Reader
	prefs    *prefsstore.Store
}

// Clones lists the clones whose origin is on GitHub, complete unless a location other than
// the clone root couldn't be read. A security advisory's private fork is left out: its
// alerts are the public repository's, read there, and it goes once the advisory publishes.
func (r secalertsRepos) Clones(ctx context.Context) (secalerts.Clones, error) {
	roots, err := releaseClones{settings: r.settings, home: r.home, reader: r.reader}.Roots(ctx)
	if err != nil {
		return secalerts.Clones{}, err
	}

	listed, err := roots.Clones(ctx)
	if err != nil {
		return secalerts.Clones{}, fmt.Errorf("list the clones: %w", err)
	}

	found, err := localrepos.Scan(ctx, listed.Dirs, r.git)
	if err != nil {
		return secalerts.Clones{}, fmt.Errorf("read the clones' remotes: %w", err)
	}

	out := secalerts.Clones{
		Repos: make([]repo.Name, 0, len(found)), Complete: len(listed.Skipped) == 0,
		Dirs: make(map[string]secalerts.CloneDir, len(found)),
	}

	for _, clone := range found {
		origin, onGitHub := clone.Remotes["origin"]
		_, _, advisory := origin.Advisory()

		if onGitHub && !advisory {
			out.Repos = append(out.Repos, origin)

			if _, seen := out.Dirs[origin.Key()]; !seen {
				out.Dirs[origin.Key()] = secalerts.CloneDir{Path: clone.Path, Display: paths.Tilde(clone.Path, r.home)}
			}
		}
	}

	return out, nil
}

// RepoRules returns the pinned and muted repositories and orgs, as stored.
func (r secalertsRepos) RepoRules(ctx context.Context) (reporules.Rules, error) {
	return releaseRules{prefs: r.prefs}.RepoRules(ctx)
}

// secalertsManifests reads the clones' Go requirements for a Go advisory's blast radius
// (secalerts.Manifests), from the Deps page's own read of the clones (manifests.
// GoRequirements): one under five minutes old served as it is, running no git, any other
// read again through gitread, at origin's default branch, asking GitHub nothing.
type secalertsManifests struct {
	deps *manifests.Service
}

// GoClones returns every clone the last read of the clones read, with its go.mod files'
// requirements.
func (m secalertsManifests) GoClones(ctx context.Context) (secalerts.GoClones, error) {
	read, err := manifests.GoRequirements(ctx, m.deps)
	if err != nil {
		return secalerts.GoClones{}, fmt.Errorf("read the clones' Go modules: %w", err)
	}

	return goClones(read), nil
}

// goClones is read as the Security tab reads it: each clone's commit, which it compares
// with GitHub's default branch, and whether it has more go.mod files than the read takes,
// carried with the rest.
func goClones(read manifests.GoClones) secalerts.GoClones {
	out := secalerts.GoClones{Clones: make([]secalerts.GoClone, 0, len(read.Clones)), ReadAt: read.ReadAt}

	for _, c := range read.Clones {
		clone := secalerts.GoClone{
			Repo: c.Repo, Tip: c.Tip, Commit: c.Commit, AtHead: c.AtHead, Problem: c.Error, Truncated: c.Truncated,
			Modules: make([]secalerts.GoModule, 0, len(c.Modules)),
		}

		for _, m := range c.Modules {
			mod := secalerts.GoModule{Path: m.Path, Read: m.Read, Requires: make([]secalerts.GoRequirement, 0, len(m.Requires))}

			for _, r := range m.Requires {
				// The two types have the same fields, so a conversion copies every one, and a
				// field added to one but not the other stops the build here.
				mod.Requires = append(mod.Requires, secalerts.GoRequirement(r))
			}

			clone.Modules = append(clone.Modules, mod)
		}

		out.Clones = append(out.Clones, clone)
	}

	return out
}

// securitySettings reads the Security tab's settings settings writes (secalerts.Settings).
type securitySettings struct {
	prefs *prefsstore.Store
}

// Security returns the settings as stored.
func (s securitySettings) Security(ctx context.Context) (securityprefs.Config, error) {
	stored, err := s.prefs.GetMany(ctx, securityprefs.Keys()...)
	if err != nil {
		return securityprefs.Config{}, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	return securityprefs.Decode(stored), nil
}

// secalertsBudget says when the sweep's REST reads wait (secalerts.Budget): while the REST
// budget, in the window the gauge shows, is down to the reserve the edits keep
// (budget.Reserve, a hundredth of it), until it refills.
type secalertsBudget struct {
	budget *budget.Service
	clock  clock.Clock
}

// RESTHeld reports whether the REST budget is down to its reserve, and when it refills.
func (b secalertsBudget) RESTHeld(ctx context.Context) (time.Time, bool) {
	core := b.budget.Gauge(ctx).Core
	if !core.Known || core.Remaining > budget.Reserve(core.Limit) {
		return time.Time{}, false
	}

	resetAt, err := time.Parse(time.RFC3339, core.ResetAt)
	if err != nil || !resetAt.After(clock.Or(b.clock).Now()) {
		return time.Time{}, false
	}

	return resetAt, true
}

// secalertsItems reads the inbox's pull requests for the Security tab's rows and chips
// (secalerts.Items): every list's, as the inbox's snapshot holds them, asking GitHub
// nothing.
type secalertsItems struct {
	inbox *inbox.Service
}

// Pulls returns the inbox's pull requests.
func (i secalertsItems) Pulls(ctx context.Context) ([]secalerts.InboxPull, error) {
	snap, err := i.inbox.Snapshot(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the inbox: %w", err)
	}

	return inboxPulls(snap), nil
}

// inboxRefresher is the inbox's whole refresh: *inbox.Service.
type inboxRefresher interface {
	Refresh(ctx context.Context) (inbox.Snapshot, error)
}

// secalertsInbox has the inbox read now the related pull requests the Security tab found
// that it doesn't hold (secalerts.Inbox), each handed once while it is open: one refresh of
// the inbox, however many are handed, joining one already running. The inbox has no read
// of a pull request it doesn't hold, and only its searches tell which of its lists one
// belongs to, so a refresh is the read that lands one the user is asked to review or is
// assigned at once, with its card, its arrival, and its chip, rather than at the next
// timed refresh; one that isn't the user's stays out.
type secalertsInbox struct {
	inbox inboxRefresher
}

// ReadPulls refreshes the inbox once, for every pull request of pulls.
func (i secalertsInbox) ReadPulls(ctx context.Context, pulls []secalerts.PullRef) error {
	if len(pulls) == 0 || i.inbox == nil {
		return nil
	}

	if _, err := i.inbox.Refresh(ctx); err != nil {
		return fmt.Errorf("refresh the inbox for the pull requests the Security tab found: %w", err)
	}

	return nil
}

// inboxPulls are snap's pull requests, each once.
func inboxPulls(snap inbox.Snapshot) []secalerts.InboxPull {
	out := []secalerts.InboxPull{}
	seen := map[int64]bool{}

	for _, list := range snap.Lists() {
		for _, it := range list.Items {
			// One left in the list for its advisory is over: it fixes no alert any more.
			if it.Kind != item.KindPR || it.Finish != nil || seen[it.ID] {
				continue
			}

			seen[it.ID] = true
			owner, name, _ := strings.Cut(it.Repo, "/")
			p := secalerts.InboxPull{
				ItemID: it.ID, Repo: repo.Name{Owner: owner, Repo: name}, Number: it.Number, Title: it.Title, URL: it.URL,
				Branch: it.Branch, IsCrossRepository: it.IsCrossRepository,
			}

			if d := it.Details; d != nil {
				p.Checks, p.Review, p.MergeBot, p.AutoMerge = d.Checks.State, d.Reviews.Decision, d.MergeBot, d.AutoMerge != ""
			}

			out = append(out, p)
		}
	}

	return out
}

// secalertsSessions reads the agent sessions for the Security tab's rows
// (secalerts.Sessions): every one the sessions list, newest first, those that ended lately
// included, none while the app doesn't follow them, each in its absolute folder, with
// whether its agent is at work (activeSession).
type secalertsSessions struct {
	sessions *sessions.Service
	home     string
}

// List returns the sessions the sessions list.
func (s secalertsSessions) List(ctx context.Context) ([]secalerts.AgentSession, error) {
	snap, err := s.sessions.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the agent sessions: %w", err)
	}

	return agentSessions(snap, s.home), nil
}

// Checklist returns the newest message the session with id wrote that shows a checklist
// (fixlist.Marker alone on a line), whole, however long, so a batch's list is read though
// the agent said more after it; else its last message, partial when only the sessions'
// start of it could be read, as when the agent's files can't be.
func (s secalertsSessions) Checklist(ctx context.Context, id string) (string, bool, error) {
	words, err := sessions.WholeWordsHolding(ctx, s.sessions, id, fixlist.Marker)

	return words.Text, words.Partial, err
}

// agentSessions are snap's sessions, newest first, their folders with ~ expanded from
// home; none while the app doesn't follow sessions.
func agentSessions(snap sessions.Snapshot, home string) []secalerts.AgentSession {
	out := []secalerts.AgentSession{}
	if !snap.Following {
		return out
	}

	for _, s := range snap.Sessions {
		dir, err := paths.ExpandHome(s.Dir, home)
		if err != nil {
			dir = s.Dir
		}

		owner, name, _ := strings.Cut(s.Repo, "/")
		since, _ := time.Parse(time.RFC3339, s.StateAt)
		launched, _ := time.Parse(time.RFC3339, s.LaunchedAt)
		out = append(out, secalerts.AgentSession{
			ID: s.ID, Agent: s.Agent, ItemID: s.ItemID, Repo: repo.Name{Owner: owner, Repo: name}, Number: s.Number,
			Dir: dir, Prompt: s.Prompt, LaunchedAt: launched, Active: activeSession(s.State), NeedsYou: s.State.NeedsYou(),
			Ended: !s.State.Live(), Since: since, CanFocus: s.CanFocus,
		})
	}

	return out
}

// activeSession reports a session whose agent is at work or waits for the user, which keeps
// a fix's row Fixing: starting, working, needing an approval or an answer, or running where
// it can't be asked how it is. One idle, failed, or ended isn't: the row falls through to
// its pull request.
func activeSession(state sessions.State) bool {
	switch state {
	case sessions.StateStarting, sessions.StateWorking, sessions.StateNeedsApproval, sessions.StateNeedsInput,
		sessions.StateUnknown:
		return true
	case sessions.StateIdle, sessions.StateFailed, sessions.StateEnded:
		return false
	default:
		return false
	}
}

// secalertsRoutines reads what Autopilot does on the Security tab's related pull requests
// (secalerts.Routines): a routine's match open on the item, at its step, else the routine
// due to run next there, as the ⚡ chip says them; none while Autopilot is off, as its own
// settings say, read from the prefs alone.
type secalertsRoutines struct {
	routines  *autopilot.Service
	autopilot autopilotPrefs
}

// OnItems returns what Autopilot does, or does next, on the items with ids.
func (r secalertsRoutines) OnItems(ctx context.Context, ids []int64) (map[int64]secalerts.RoutineOn, error) {
	out := map[int64]secalerts.RoutineOn{}

	cfg, err := r.autopilot.Autopilot(ctx)
	if err != nil || !cfg.Enabled {
		return out, err
	}

	matches, err := r.routines.LatestMatches(ctx, ids)
	if err != nil {
		return out, err
	}

	upcoming, err := r.routines.Upcoming(ctx, ids)
	if err != nil {
		return out, err
	}

	return routinesOn(matches, upcoming), nil
}

// routinesOn is what Autopilot does on each item: its match open there, at its step, else
// the first routine due to run next there, with its first step and when.
func routinesOn(matches []autopilot.Match, upcoming []autopilot.Upcoming) map[int64]secalerts.RoutineOn {
	out := map[int64]secalerts.RoutineOn{}

	for _, u := range upcoming {
		if _, ok := out[u.ItemID]; !ok {
			out[u.ItemID] = upcomingOn(u)
		}
	}

	for _, m := range matches {
		if m.State.Open() && m.Item.ID > 0 {
			out[m.Item.ID] = matchOn(m)
		}
	}

	return out
}

// upcomingOn is a routine due to run next on an item: its first step, and when.
func upcomingOn(u autopilot.Upcoming) secalerts.RoutineOn {
	next := u.When
	if len(u.Steps) > 0 {
		next = strings.TrimSpace(u.Steps[0].Label + " " + u.When)
	}

	return secalerts.RoutineOn{RoutineID: u.RoutineID, Routine: u.Routine, Next: next}
}

// matchOn is a routine's match open on an item: the step it is at, and its words.
func matchOn(m autopilot.Match) secalerts.RoutineOn {
	next := m.Words
	if m.Step >= 0 && m.Step < len(m.Steps) {
		next = joinWords(m.Steps[m.Step].Label, m.Words)
	}

	return secalerts.RoutineOn{RoutineID: m.RoutineID, Routine: m.Routine, Next: next}
}

// joinWords joins the words that aren't "" with " · ".
func joinWords(words ...string) string {
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return strings.TrimSpace(w) == "" }), " · ")
}

// securityNoticeKinds are the notifications' kinds of the Security tab's notices.
//
//nolint:gochecknoglobals // a fixed table
var securityNoticeKinds = map[secalerts.NoticeKind]notifyprefs.Kind{
	secalerts.NoticeSecret:   notify.KindSecuritySecret,
	secalerts.NoticeCritical: notify.KindSecurityCritical,
	secalerts.NoticeHigh:     notify.KindSecurityHigh,
	secalerts.NoticeFixed:    notify.KindSecurityFixed,
}

// secalertsNotices tells the user what a sweep found through the notifications
// (secalerts.Notices): each recorded at once, about no item, naming its card for the
// Security tab to open, and the alert's page on GitHub,
// its banner gathered with the others of a burst, so more than three sum up in one, as the
// inbox's do. Its kind's switch decides its banner.
type secalertsNotices struct {
	dispatcher *notify.Dispatcher
	logger     *slog.Logger
}

// Notice records n and gathers its banner.
func (n secalertsNotices) Notice(ctx context.Context, notice secalerts.Notice) {
	kind, ok := securityNoticeKinds[notice.Kind]
	if !ok {
		logging.Or(n.logger).WarnContext(ctx, "no kind of notification for a Security tab notice", "kind", notice.Kind)

		return
	}

	n.dispatcher.Gather(ctx, notify.Entry{
		Kind: kind, Title: notice.Title, Body: notice.Body, URL: notice.URL,
		RepoOwner: notice.Repo.Owner, RepoName: notice.Repo.Repo, SecurityCard: notice.Card,
	})
}

// securityOutcomes hands the Security tab the pull requests the inbox saw merge, through
// it, the review sheet, or a read that found one merged, so the repository a related one
// went into is read again (inbox.OutcomeSink, a sink of outcomesFanOut). The sweeper is
// filled in once the Security tab is built, so a merge before then is left to the sweeps.
type securityOutcomes struct {
	sweeper *secalerts.Sweeper
}

// Settle hands the sweeper every merged pull request among outcomes.
func (o *securityOutcomes) Settle(_ context.Context, outcomes []inbox.Outcome) {
	if o == nil || o.sweeper == nil {
		return
	}

	if merged := mergedPulls(outcomes); len(merged) > 0 {
		o.sweeper.Merged(merged)
	}
}

// mergedPulls are the pull requests outcomes say merged, at GitHub's time.
func mergedPulls(outcomes []inbox.Outcome) []secalerts.MergedPull {
	var out []secalerts.MergedPull

	for _, o := range outcomes {
		if o.Ref.Kind != item.KindPR || o.GitHub.State != github.StateMerged {
			continue
		}

		out = append(out, secalerts.MergedPull{Repo: o.Ref.Repo, Number: o.Ref.Number, At: o.GitHub.At})
	}

	return out
}

// securityClones tells the Security tab of each clone the user makes, or Clone it finds
// made already (launcher.Config's Cloned), so a pinned repository cloned on their click
// shows as cloned at once, the clones listed again with no request; and asks the tab
// whether Clone it may clone at all (launcher.Config's MayClone), which it refuses for a
// sample alert's repository. The sweeper and the tab are filled in once the Security tab
// is built, before any click can clone.
type securityClones struct {
	sweeper interface{ ClonesChanged() }
	refuse  func() error
}

// Cloned has the sweeper list the clones again.
func (c *securityClones) Cloned(repo.Name) {
	if c != nil && c.sweeper != nil {
		c.sweeper.ClonesChanged()
	}
}

// MayClone refuses a clone the Security tab refuses, with its words: none while it isn't
// built.
func (c *securityClones) MayClone(context.Context, repo.Name) error {
	if c == nil || c.refuse == nil {
		return nil
	}

	return c.refuse()
}

// refusesClones is what securityClones asks of security before Clone it clones:
// secalerts.MayClone, refusing a sample alert's repository.
func refusesClones(security *secalerts.Service) func() error {
	return func() error {
		return secalerts.MayClone(security)
	}
}

// ShellSecurity is the Security tab as the menu bar reads it (desktop.Security): its cards
// that still ask something of the user, those that mark the tab's badge, worst first; none
// while the switch is off.
type ShellSecurity struct {
	security *secalerts.Service
}

// State reads the Security tab's cards for the menu bar's group, from the database alone:
// its open cards by fix, whichever lens the tab shows (secalerts.OpenCards).
func (s ShellSecurity) State(ctx context.Context) (menubar.SecurityState, error) {
	if s.security == nil {
		return menubar.SecurityState{Cards: []menubar.SecurityCard{}}, nil
	}

	on, cards, err := secalerts.OpenCards(ctx, s.security)
	if err != nil {
		return menubar.SecurityState{Cards: []menubar.SecurityCard{}}, err
	}

	return securityMenu(on, cards), nil
}

// securityMenu is the menu bar's group of open, the open cards by fix: those that ask
// (Card.Asks), in the tab's Level order, worst first, each with the repositories whose rows
// count, the switch on as on says.
func securityMenu(on bool, open []secalerts.Card) menubar.SecurityState {
	out := menubar.SecurityState{On: on, Cards: []menubar.SecurityCard{}}

	for _, c := range open {
		if c.Asks {
			out.Cards = append(out.Cards, menuCard(c))
		}
	}

	return out
}

// menuCard is c as the menu bar's group shows it: named by what fixes it, with the
// repositories whose rows still ask; a package's tooltip says its advisory, or how many
// and its worst.
func menuCard(c secalerts.Card) menubar.SecurityCard {
	card := menubar.SecurityCard{
		Key: c.Key, Secret: c.Kind == secalerts.KindSecretScanning, Severity: string(c.Severity), Name: c.Title,
		Title: c.Title, Repos: []string{},
	}

	switch {
	case c.Package != nil:
		card.Name = cmp.Or(c.Package.Name, c.Title)

		if n := len(c.Package.Advisories); n == 1 {
			card.Title = cmp.Or(c.Package.Advisories[0].Summary, c.Title)
		} else if n > 1 {
			card.Title = fmt.Sprintf("%d advisories, the worst: %s", n, cmp.Or(c.Package.Advisories[0].Summary,
				c.Package.Advisories[0].GHSA))
		}
	case c.Rule != nil:
		card.Name = cmp.Or(strings.TrimSpace(c.Rule.Tool+" "+c.Rule.ID), c.Title)
	}

	for _, r := range c.Rows {
		if r.Counts() {
			card.Repos = append(card.Repos, r.Owner+"/"+r.Name)
		}
	}

	return card
}
