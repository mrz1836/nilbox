package core

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/budget"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/notify"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/semver"
	"github.com/mrz1836/nilbox/internal/svcstatus"
	"github.com/mrz1836/nilbox/internal/update"
)

// The app settles a notification itself once what it told of is over (notify.Settler):
// each kind has a source here, which reads from this Mac alone whether the user did what it
// asked for, wherever they did it, or it no longer holds. Two kinds of news have none, a
// release's three, which only newer news of the same repository's releases overtakes
// (notify.Entry.Subject), and a fix's alert closed: they wait for the user to read them.

// settleDeps are what the sources read; newSettler sets the clock.
type settleDeps struct {
	items    *inbox.Store
	routines *autopilot.Service
	runs     *scriptrun.Service
	status   *svcstatus.Service
	security *secalerts.Service
	flavor   update.Flavor
	release  string
	clock    clock.Clock
}

// settleSources are the sources of every kind of notification the app settles.
func settleSources(deps settleDeps) []notify.Source {
	return []notify.Source{
		{
			Kinds: []notifyprefs.Kind{
				notify.KindReviewRequested, notify.KindAssigned, notify.KindWoke, notify.KindAutopilotAlert,
				notify.KindAutopilotFinished, notify.KindAutopilotChecks,
			},
			Settled: deps.itemsDone,
		},
		{Kinds: []notifyprefs.Kind{notify.KindAutopilotNeedsYou}, Settled: deps.answered},
		{Kinds: []notifyprefs.Kind{notify.KindAutopilotProblem}, Settled: deps.problemsGone},
		{Kinds: []notifyprefs.Kind{notify.KindRunFailed}, Settled: deps.runsHandled},
		{Kinds: []notifyprefs.Kind{notify.KindServiceStatus}, Settled: deps.servicesBack},
		{Kinds: []notifyprefs.Kind{notify.KindBudgetDraining}, Settled: deps.budgetsRefilled},
		{Kinds: []notifyprefs.Kind{notify.KindUpdateReady}, Settled: deps.updatesInstalled},
		{
			Kinds:   []notifyprefs.Kind{notify.KindSecuritySecret, notify.KindSecurityCritical, notify.KindSecurityHigh},
			Settled: deps.alertsHandled,
		},
	}
}

// pick returns the ids of those of open that over holds for.
func pick(open []notify.Unsettled, over func(notify.Unsettled) bool) []int64 {
	ids := make([]int64, 0, len(open))

	for _, n := range open {
		if over(n) {
			ids = append(ids, n.ID)
		}
	}

	return ids
}

// matchesOf returns where the matches open names stand.
func (d settleDeps) matchesOf(ctx context.Context, open []notify.Unsettled) (map[int64]autopilot.MatchStanding, error) {
	ids := make([]int64, 0, len(open))

	for _, n := range open {
		if n.Autopilot.MatchID != 0 {
			ids = append(ids, n.Autopilot.MatchID)
		}
	}

	return autopilot.MatchStandings(ctx, d.routines, ids)
}

// matchOf returns where the match n names stands, and whether the ledger still holds it:
// one made after n was told is another, given its ID once the history was cleared.
func matchOf(matches map[int64]autopilot.MatchStanding, n notify.Unsettled) (autopilot.MatchStanding, bool) {
	m, ok := matches[n.Autopilot.MatchID]

	return m, ok && !m.CreatedAt.After(n.At)
}

// itemsDone settles those about an item the user is done with.
func (d settleDeps) itemsDone(ctx context.Context, open []notify.Unsettled) ([]int64, error) {
	ids := make([]int64, 0, len(open))

	for _, n := range open {
		if n.ItemID != 0 {
			ids = append(ids, n.ItemID)
		}
	}

	items, err := d.items.Standings(ctx, ids)
	if err != nil {
		return nil, err
	}

	matches, err := d.matchesOf(ctx, open)
	if err != nil {
		return nil, err
	}

	now := d.clock.Now()

	return pick(open, func(n notify.Unsettled) bool {
		it, ok := items[n.ItemID]

		switch {
		case !ok:
			return false
		case it.SeenAt.After(n.At):
			return true
		case n.Kind.Autopilot():
			return noticeDone(n, it, matches, now)
		default:
			return arrivalDone(n, it, now)
		}
	}), nil
}

// arrivalDone reports an item that arrived in the inbox and no longer needs the user: it
// closed, it was set aside, the user reviewed it since, or it left the list it arrived in.
// An item never arrives closed or set aside, so either came after.
func arrivalDone(n notify.Unsettled, it inbox.Standing, now time.Time) bool {
	switch {
	case it.Closed, it.SetAside(now), it.ReviewedAt.After(n.At):
		return true
	case n.Kind == notify.KindReviewRequested:
		return !it.ReviewRequested
	case n.Kind == notify.KindAssigned:
		return !it.Assigned
	default:
		return false
	}
}

// noticeDone reports a routine's notice about an item the user is done with. The routine
// may tell of an item closed, reviewed, or set aside already, and may merge, review, or
// dismiss it itself in a later step, which the user asked to be told of: so only the user's
// own triage since counts, and a review or a close since once its match can make neither.
func noticeDone(
	n notify.Unsettled, it inbox.Standing, matches map[int64]autopilot.MatchStanding, now time.Time,
) bool {
	if it.SetAside(now) && !it.ByRoutine && it.TriagedAt.After(n.At) {
		return true
	}

	since := n.At

	if m, ok := matchOf(matches, n); ok {
		switch {
		case m.State.Open():
			return false
		case m.State == autopilot.StateDone && m.ClosedAt.After(since):
			since = m.ClosedAt
		}
	}

	return it.ReviewedAt.After(since) || it.Closed && it.ClosedAt.After(since)
}

// answered settles each Needs your OK whose match no longer waits for the user: they gave
// it their OK, or skipped it, or it closed.
func (d settleDeps) answered(ctx context.Context, open []notify.Unsettled) ([]int64, error) {
	matches, err := d.matchesOf(ctx, open)
	if err != nil {
		return nil, err
	}

	return pick(open, func(n notify.Unsettled) bool {
		m, ok := matchOf(matches, n)

		return !ok || m.State != autopilot.StateWaiting
	}), nil
}

// problemsGone settles each of the routines' problems that ended.
func (d settleDeps) problemsGone(ctx context.Context, open []notify.Unsettled) ([]int64, error) {
	problems, err := autopilot.OpenProblems(ctx, d.routines)
	if err != nil {
		return nil, err
	}

	return pick(open, func(n notify.Unsettled) bool { return n.Key != "" && !problems[n.Key] }), nil
}

// runsHandled settles each failed run the user has seen, or that went well since.
func (d settleDeps) runsHandled(ctx context.Context, open []notify.Unsettled) ([]int64, error) {
	failed := make([]scriptrun.FailedRun, 0, len(open))
	for _, n := range open {
		failed = append(failed, scriptrun.FailedRun{ID: n.RunID, Told: n.At})
	}

	handled, err := scriptrun.Handled(ctx, d.runs, failed)
	if err != nil {
		return nil, err
	}

	return pick(open, func(n notify.Unsettled) bool { return slices.Contains(handled, n.RunID) }), nil
}

// statusSubject is the subject of the notifications about the service with id.
func statusSubject(id string) string {
	return "status:" + id
}

// servicesBack settles each service gone down that works again, or that the user stopped
// watching. The status check tells of the first itself while the app runs (statusAlerts);
// this is for one that came back while it was closed.
func (d settleDeps) servicesBack(ctx context.Context, open []notify.Unsettled) ([]int64, error) {
	back := map[string]bool{}

	for _, p := range d.status.Status(ctx).Providers {
		switch p.State {
		case svcstatus.StateOperational, svcstatus.StateMaintenance, svcstatus.StateOff:
			back[statusSubject(string(p.ID))] = true
		case svcstatus.StateUnknown, svcstatus.StateMinor, svcstatus.StateMajor, svcstatus.StateCritical:
		}
	}

	return pick(open, func(n notify.Unsettled) bool { return back[n.Subject] }), nil
}

// budgetsRefilled settles each API budget draining that has refilled since.
func (d settleDeps) budgetsRefilled(_ context.Context, open []notify.Unsettled) ([]int64, error) {
	now := d.clock.Now()

	return pick(open, func(n notify.Unsettled) bool { return budget.AlertOver(n.Key, now) }), nil
}

// updateKeyPrefix starts the key of a new version's notification, before the version.
const updateKeyPrefix = "update:"

// updatesInstalled settles each new version this build is, or is past. One with no key was
// told by a build from before they had one, which only an update leads from to this. A build
// from source is no release, so it settles none.
func (d settleDeps) updatesInstalled(_ context.Context, open []notify.Unsettled) ([]int64, error) {
	if d.flavor == update.FlavorSource {
		return nil, nil
	}

	return pick(open, func(n notify.Unsettled) bool {
		version, ok := strings.CutPrefix(n.Key, updateKeyPrefix)
		if !ok {
			return true
		}

		order, compared := semver.Compare(d.release, version)

		return compared && order >= 0
	}), nil
}

// alertsHandled settles each new alert whose card in the Security tab is no longer open
// (its alerts closed, or the user set it aside), or is being fixed; and each that summed up
// many cards, naming none, once no card of its kind asks anything of the user. While the
// tab is off, nothing says, and it settles none.
func (d settleDeps) alertsHandled(ctx context.Context, open []notify.Unsettled) ([]int64, error) {
	on, cards, err := secalerts.OpenCards(ctx, d.security)
	if err != nil || !on {
		return nil, err
	}

	return pick(open, func(n notify.Unsettled) bool { return alertHandled(n, cards) }), nil
}

// alertHandled reports whether n, a new alert's, is over, by the open cards.
func alertHandled(n notify.Unsettled, cards []secalerts.Card) bool {
	if n.SecurityCard == "" {
		// One that names a page was told before cards were named: nothing says which it is.
		return n.URL == "" && !slices.ContainsFunc(cards, func(c secalerts.Card) bool {
			return c.ToDo > 0 && alertKind(c) == n.Kind
		})
	}

	i := slices.IndexFunc(cards, func(c secalerts.Card) bool { return holdsCard(c, n.SecurityCard) })

	return i < 0 || beingFixed(cards[i])
}

// alertKind is the kind of notification a new alert on c raises, "" for none.
func alertKind(c secalerts.Card) notifyprefs.Kind {
	switch {
	case c.Kind == secalerts.KindSecretScanning:
		return notify.KindSecuritySecret
	case c.Severity == secalerts.SeverityCritical:
		return notify.KindSecurityCritical
	case c.Severity == secalerts.SeverityHigh:
		return notify.KindSecurityHigh
	default:
		return ""
	}
}

// holdsCard reports whether c is the card with key, or the package's card that holds the
// advisory key names, as a notification from before package cards does.
func holdsCard(c secalerts.Card, key string) bool {
	if c.Key == key {
		return true
	}

	return c.Package != nil && slices.ContainsFunc(c.Package.Advisories, func(a secalerts.PackageAdvisory) bool {
		return key == string(secalerts.KindDependabot)+":"+a.GHSA
	})
}

// beingFixed reports a card that asks nothing more of the user because they are on it: a
// fix they launched is under way, or its pull request is open or merged. One that asks
// nothing only because a bot opened a pull request is still news to them.
func beingFixed(c secalerts.Card) bool {
	return c.ToDo == 0 && slices.ContainsFunc(c.Rows, func(r secalerts.Row) bool {
		switch r.State { //nolint:exhaustive // every other state is not the user's own fix
		case secalerts.RowFixing, secalerts.RowSession, secalerts.RowFixOpen, secalerts.RowWaiting:
			return true
		default:
			return false
		}
	})
}

// matchSubject is the subject of a match's notices of kind, so its newest overtakes those
// before it: a match that waits on something else now, or whose fix was tried again. The
// time it was made tells it from a later match given its ID.
func matchSubject(n autopilot.Notice) string {
	switch n.Kind {
	case autopilot.NoticeNeedsYou, autopilot.NoticeChecks:
		return "autopilot:" + string(n.Kind) + ":" + strconv.FormatInt(n.MatchID, 10) + ":" + clock.Format(n.CreatedAt)
	case autopilot.NoticeAlert, autopilot.NoticeFinished, autopilot.NoticeProblem:
		return ""
	}

	return ""
}

// runSubject is the subject of a failed run's notification, so the same thing failing again
// overtakes it.
func runSubject(f scriptrun.Failure) string {
	return "run:" + f.Repo.Key() + ":" + f.Title
}

// settleWaker tells the Settler that something it reads may have changed, once it is built:
// the services whose events say so are built before it.
type settleWaker struct {
	settler atomic.Pointer[notify.Settler]
}

// Changed tells the Settler, once there is one. It never blocks.
func (w *settleWaker) Changed() {
	if s := w.settler.Load(); s != nil {
		s.Changed()
	}
}

// settleOnChanges passes the app's events on, and tells the Settler of each that says what
// its sources read may have changed: the inbox, the routines, the runs, the services'
// status, the API budget, the security alerts and the sessions that fix them, and the
// notifications themselves, for one told as what it told of ended.
type settleOnChanges struct {
	sink    event.Sink
	changed *settleWaker
}

// Emit passes e on, then tells the Settler when e is a change its sources read.
func (o settleOnChanges) Emit(e event.Event) {
	event.Or(o.sink).Emit(e)

	switch e.(type) {
	case event.InboxUpdated, event.InboxItemsChanged, event.AutopilotUpdated, event.ScriptRunsUpdated,
		event.ServiceStatusUpdated, event.BudgetUpdated, event.SecurityUpdated, event.SessionsUpdated,
		event.NotificationsUpdated:
		o.changed.Changed()
	}
}

// newSettler builds what settles the notifications over deps, and has waker tell it of each
// change from now on.
func newSettler(cfg notify.Config, deps settleDeps, waker *settleWaker) *notify.Settler {
	deps.clock = clock.Or(cfg.Clock)

	s := notify.NewSettler(cfg, settleSources(deps)...)
	waker.settler.Store(s)

	return s
}

var _ event.Sink = settleOnChanges{}
