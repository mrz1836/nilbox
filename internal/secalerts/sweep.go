package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// sweepJob names the timed sweep in log entries.
const sweepJob = "security alerts sweep"

// sweep reads the alerts once, every list due, or, when full, every list again, those
// GitHub said are off and those refused for want of a scope included, as Check now and the
// switch turned on ask. Sweeps run one at a time: one asked for while another runs waits
// for it to end. While the switch is off it reads nothing. It returns what stopped it from
// reading all it meant to: the clones that couldn't be listed, no token, a whole query that
// failed; a read that failed on one repository is recorded on its row instead. Once it has
// read, it tells the window (event.SecurityUpdated).
func (s *Service) sweep(ctx context.Context, full bool) error {
	select {
	case s.running <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	defer func() { <-s.running }()

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return nil
	}

	swept, stop := context.WithCancel(ctx)
	defer stop()

	s.setStop(stop)
	defer s.setStop(nil)

	run := &sweepRun{s: s, cfg: cfg, full: full, now: s.now()}
	err = run.do(swept)

	if ctx.Err() == nil && swept.Err() != nil {
		return nil // the switch was turned off: nothing more is read, and nothing told
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}

	s.finish(ctx, run, err)

	return err
}

// setStop records stop as the way to end the sweep running, nil once it ends.
func (s *Service) setStop(stop context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stop = stop
}

// finish records how the sweep run went, and tells the window what it found.
func (s *Service) finish(ctx context.Context, run *sweepRun, err error) {
	s.mu.Lock()
	s.swept, s.sweepErr, s.heldUntil = s.now(), err, run.heldUntil
	s.mu.Unlock()

	if failed := run.failedReads(); failed > 0 {
		s.logger.WarnContext(ctx, "some security alerts couldn't be read", "reads", failed, "first", run.firstProblem)
	}

	_, n, viewErr := s.view(ctx)
	if viewErr != nil {
		s.logger.WarnContext(ctx, "could not count the security alerts after a sweep", "error", viewErr)
	}

	s.events.Emit(event.SecurityUpdated{Open: n.open, Cards: n.cards, New: run.changes.opened, Closed: run.changes.closed})
}

// sweepRun is one sweep: its settings, whether it asks every list again, when it started,
// and what it found. The REST reads write it from several goroutines, under mu.
type sweepRun struct {
	s    *Service
	cfg  securityprefs.Config
	full bool
	now  time.Time

	mu           sync.Mutex
	changes      tally
	failed       int
	firstProblem string
	heldUntil    time.Time
}

// do runs the sweep: the repository set, Dependabot's query, the REST reads, and the
// clean-up of what is past keeping.
func (r *sweepRun) do(ctx context.Context) error {
	set, rules, complete, err := r.s.readSet(ctx)
	if err != nil {
		return err
	}

	caps, err := r.s.syncSet(ctx, set, rules, complete)
	if err != nil {
		return err
	}

	blocked := scopeBlocked(caps)

	var failure error

	if r.full || !blocked[KindDependabot] {
		if failure = r.readDependabot(ctx, set, caps); errors.Is(failure, ErrSignedOut) || ctx.Err() != nil {
			return failure
		}
	}

	if err = r.readScanning(ctx, set, caps, blocked); err != nil {
		return err
	}

	if err = r.s.prune(ctx, r.now); err != nil {
		return err
	}

	return failure
}

// noted records one read that failed, with its words.
func (r *sweepRun) noted(problem string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.failed++
	if r.firstProblem == "" {
		r.firstProblem = problem
	}
}

// counted adds what one read changed.
func (r *sweepRun) counted(t tally) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.changes.add(t)
}

// held records that a REST read waited for the budget, which refills at until.
func (r *sweepRun) held(until time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.heldUntil = until
}

// failedReads is how many reads failed.
func (r *sweepRun) failedReads() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.failed
}

// scopeBlocked returns the kinds a read refused for want of a scope turned off: each kind
// one of whose lists GitHub last refused so, which no timed sweep reads until Check now
// asks again.
func scopeBlocked(caps map[capKey]capRow) map[Kind]bool {
	out := map[Kind]bool{}

	for key, c := range caps {
		if c.read == ReadNeedsScope {
			out[key.list.Kind()] = true
		}
	}

	return out
}

// readDependabot reads Dependabot's alerts of every repository of set in one call, with the
// branches of the fixes not yet resolved, and records each repository's answer. A call
// that fails as a whole for want of a scope records that on every repository's row; any
// other failure is returned, and leaves the rows as they were.
func (r *sweepRun) readDependabot(ctx context.Context, set []member, caps map[capKey]capRow) error {
	branches, err := r.s.fixBranches(ctx, set)
	if err != nil {
		return err
	}

	answers, err := r.s.gh.SecurityAlerts(ctx, names(set), branches)

	switch {
	case errors.Is(err, github.ErrScopeRefused):
		return r.refusedDependabot(ctx, set, caps, uierr.Message(err))
	case err != nil:
		return fmt.Errorf("read the Dependabot alerts: %w", err)
	}

	for _, m := range set {
		if answer, ok := answers[m.name.Key()]; ok {
			err = r.applyDependabot(ctx, m.name, answer, caps[capKey{repo: m.name.Key(), list: ListDependabot}])
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// refusedDependabot records, on every repository of set, a Dependabot query GitHub refused
// as a whole for want of a scope, in problem's words.
func (r *sweepRun) refusedDependabot(ctx context.Context, set []member, caps map[capKey]capRow, problem string) error {
	for _, m := range set {
		c := caps[capKey{repo: m.name.Key(), list: ListDependabot}]
		c.repo, c.list = m.name, ListDependabot
		c.read, c.readAt, c.problem, c.scopes = ReadNeedsScope, &r.now, problem, scopesIn(problem)

		if err := r.s.writeCap(ctx, c); err != nil {
			return err
		}
	}

	return nil
}

// applyDependabot records Dependabot's answer about one repository, whose row was c, in
// one transaction: its alerts, closing those a complete answer no longer lists, what the
// answer says of the list there, and the pull requests of its fix branches.
func (r *sweepRun) applyDependabot(ctx context.Context, name repo.Name, a github.RepoAlerts, c capRow) error {
	rows := make([]alertRow, 0, len(a.Alerts))
	for _, alert := range a.Alerts {
		rows = append(rows, dependabotRow(alert))
	}

	c = dependabotCap(c, name, a, len(rows) > 0, r.now)
	if !c.read.readable() {
		r.noted(name.String() + ": " + c.problem)
	}

	return store.InTx(ctx, r.s.db, func(tx *sql.Tx) error {
		q := r.s.q.WithTx(tx)

		if a.Read == github.AlertsListed {
			if err := r.storeDependabot(ctx, q, name, a, rows); err != nil {
				return err
			}
		}

		return setCap(ctx, q, c)
	})
}

// storeDependabot stores rows, the alerts answer a listed on name, through q, closing those
// a complete answer no longer lists, and the pull requests of its fix branches. A list
// GitHub answered in part, cut short, or with the alerts off says nothing of an alert it
// leaves out; one whose setting GitHub wouldn't say lists them all.
func (r *sweepRun) storeDependabot(
	ctx context.Context, q *queries.Queries, name repo.Name, a github.RepoAlerts, rows []alertRow,
) error {
	complete := !a.Partial && !a.Truncated && a.Enabled != github.AlertsTurnedOff

	changed, err := reconcile(ctx, q, name, KindDependabot, rows, complete, everyGroup, r.now)
	if err != nil {
		return err
	}

	r.counted(changed)

	return recordFixPulls(ctx, q, name, a.FixPulls)
}

// dependabotCap is c, name's Dependabot row, as answer a, read at now, leaves it: listed
// alerts, or GitHub saying they are on, turn the list on, and GitHub saying they are off
// turns it off; a setting GitHub wouldn't say, with none listed, and a repository it
// couldn't read leave the capability as it was.
func dependabotCap(c capRow, name repo.Name, a github.RepoAlerts, listed bool, now time.Time) capRow {
	c.repo, c.list, c.readAt, c.etag, c.scopes = name, ListDependabot, &now, "", []string{}
	c.problem, c.truncated, c.open = a.Problem, false, 0

	switch a.Read {
	case github.AlertsListed:
		c.read, c.truncated, c.open = ReadListed, a.Truncated, a.Open

		if listed || a.Enabled == github.AlertsTurnedOn {
			c.capability, c.checkedAt = CapabilityEnabled, &now
		} else if a.Enabled == github.AlertsTurnedOff {
			c.capability, c.checkedAt = CapabilityDisabled, &now
		}
	case github.AlertsRepoNotFound:
		c.read = ReadNotFound
	case github.AlertsNeedScope:
		c.read, c.scopes = ReadNeedsScope, scopesIn(a.Problem)
	case github.AlertsRefused:
		c.read = ReadRefused
	default: // a read this build doesn't know tells nothing it can use
		c.read = ReadRefused
	}

	return c
}

// everyGroup says a list holds every alert of its kind on its repository.
func everyGroup(string) bool { return true }

// recordFixPulls records, through q, the pull request each fix branch of r has on GitHub.
func recordFixPulls(ctx context.Context, q *queries.Queries, r repo.Name, pulls map[string]github.AlertPull) error {
	for branch, p := range pulls {
		pull := alertPull(p)

		err := q.SetFixPull(ctx, queries.SetFixPullParams{
			PRNumber: int64(pull.Number), PRState: string(pull.State), MergedAt: timeOrNil(p.MergedAt),
			RepoOwner: r.Owner, RepoName: r.Repo, TaskBranch: branch,
		})
		if err != nil {
			return fmt.Errorf("record the pull request of %s's fix on %s: %w", r, branch, err)
		}
	}

	return nil
}

// fixBranches returns the branches of the fixes not yet resolved on the repositories of
// set, by repository key, for Dependabot's query to read their pull requests.
func (s *Service) fixBranches(ctx context.Context, set []member) (map[string][]string, error) {
	rows, err := s.q.ListUnresolvedFixes(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fixes launched: %w", err)
	}

	in := make(map[string]bool, len(set))
	for _, m := range set {
		in[m.name.Key()] = true
	}

	out := map[string][]string{}

	for _, f := range rows {
		if key := repoOf(f.RepoOwner, f.RepoName).Key(); in[key] {
			out[key] = append(out[key], f.TaskBranch)
		}
	}

	return out, nil
}

// scanningLists are the REST lists, in the order a repository's are read: the generic
// secrets after the default secret list, which says whether secret scanning is on.
func scanningLists() []List {
	return []List{ListCodeScanning, ListSecretScanning, ListGenericSecrets}
}

// readScanning reads each repository's code scanning and secret scanning lists that are
// due, at most RestParallel at once, each repository's in turn (readRepo). No token stops
// every read; a rate limit stops those not yet sent.
func (r *sweepRun) readScanning(ctx context.Context, set []member, caps map[capKey]capRow, blocked map[Kind]bool) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(RestParallel)

	limit := &rateLimit{hit: make(chan struct{})}

	for _, m := range set {
		// Each repository's rows are its own goroutine's, copied out of caps, which no
		// goroutine writes.
		rows := make(map[List]capRow, len(Lists()))

		for _, l := range Lists() {
			c := caps[capKey{repo: m.name.Key(), list: l}]
			c.repo, c.list = m.name, l
			rows[l] = c
		}

		g.Go(func() error { return r.readRepo(gctx, rows, blocked, limit) })
	}

	return g.Wait()
}

// rateLimit is a rate limit one of a sweep's REST reads met, which stops the rest.
type rateLimit struct {
	once sync.Once
	hit  chan struct{}
}

// met records the rate limit.
func (l *rateLimit) met() {
	l.once.Do(func() { close(l.hit) })
}

// stopped reports whether a read met the rate limit.
func (l *rateLimit) stopped() bool {
	select {
	case <-l.hit:
		return true
	default:
		return false
	}
}

// readRepo reads, in turn, each of one repository's REST lists that is due, rows being its
// rows. None is sent while the REST budget is down to its reserve, nor once a read met the
// rate limit.
func (r *sweepRun) readRepo(ctx context.Context, rows map[List]capRow, blocked map[Kind]bool, limit *rateLimit) error {
	for _, l := range scanningLists() {
		if !r.due(rows[l], rows[ListSecretScanning], blocked) {
			continue
		}

		if limit.stopped() || r.waits(ctx) {
			return nil
		}

		next, err := r.readList(ctx, rows[l])

		switch {
		case errors.Is(err, errRateLimited):
			limit.met()

			return nil
		case err != nil:
			return err
		}

		rows[l] = next
	}

	return nil
}

// waits reports whether the REST reads wait for the budget, recording until when.
func (r *sweepRun) waits(ctx context.Context) bool {
	until, held := r.s.restHeld(ctx)
	if held {
		r.held(until)
	}

	return held
}

// errRateLimited is a REST read GitHub refused for its rate limits: no other is sent this
// sweep.
var errRateLimited = errors.New("GitHub's rate limits stop the REST reads")

// due reports whether the sweep reads c's list now, secret being the repository's default
// secret list as it stands. A list GitHub said is off waits DisabledFor, and the generic
// secrets are read once every GenericEvery, while their switch is on and only where secret
// scanning is on; a kind blocked for want of a scope waits for a full sweep, which reads
// every list.
func (r *sweepRun) due(c, secret capRow, blocked map[Kind]bool) bool {
	if c.list == ListGenericSecrets && (!r.cfg.GenericSecrets || secret.capability != CapabilityEnabled) {
		return false
	}

	if r.full {
		return true
	}

	return !blocked[c.list.Kind()] && !r.offStill(c) && (c.list != ListGenericSecrets || r.since(c.readAt, GenericEvery))
}

// offStill reports whether c's list is one GitHub said is off less than DisabledFor ago.
func (r *sweepRun) offStill(c capRow) bool {
	return c.capability == CapabilityDisabled && !r.since(c.checkedAt, DisabledFor)
}

// since reports whether at is d or more before the sweep began, or never.
func (r *sweepRun) since(at *time.Time, d time.Duration) bool {
	return at == nil || r.now.Sub(*at) >= d
}

// restHeld reports whether the REST reads wait for the budget, and until when.
func (s *Service) restHeld(ctx context.Context) (time.Time, bool) {
	if s.budget == nil {
		return time.Time{}, false
	}

	return s.budget.RESTHeld(ctx)
}

// listed is what one REST read listed: its alerts, the next ETag, and whether GitHub cut
// the list.
type listed struct {
	rows      []alertRow
	etag      string
	truncated bool
}

// readList reads c's list with its last ETag, records what it found, and returns the row
// as it now stands. No token is ErrSignedOut, and GitHub's rate limits errRateLimited; a
// read that fails any other way is recorded on the row.
func (r *sweepRun) readList(ctx context.Context, c capRow) (capRow, error) {
	var (
		got listed
		err error
	)

	if c.list == ListCodeScanning {
		got, err = r.readCode(ctx, c)
	} else {
		got, err = r.readSecrets(ctx, c)
	}

	switch {
	case errors.Is(err, ErrSignedOut), ctx.Err() != nil:
		return c, err
	case github.RateLimited(err):
		r.noted(c.repo.String() + ": " + uierr.Message(err))

		return c, errRateLimited
	}

	return r.applyList(ctx, c, got, err)
}

// readCode reads c's code scanning list.
func (r *sweepRun) readCode(ctx context.Context, c capRow) (listed, error) {
	list, err := r.s.gh.CodeScanningAlerts(ctx, c.repo, c.etag)
	if err != nil {
		return listed{}, err
	}

	out := listed{rows: make([]alertRow, 0, len(list.Alerts)), etag: list.ETag, truncated: list.Truncated}
	for _, a := range list.Alerts {
		out.rows = append(out.rows, codeScanningRow(a))
	}

	return out, nil
}

// readSecrets reads c's secret list: GitHub's default list, or the generic types alone,
// keeping of each only the secrets the list holds (listOwns).
func (r *sweepRun) readSecrets(ctx context.Context, c capRow) (listed, error) {
	var types []string
	if c.list == ListGenericSecrets {
		types = github.GenericSecretTypes()
	}

	list, err := r.s.gh.SecretScanningAlerts(ctx, c.repo, c.etag, types...)
	if err != nil {
		return listed{}, err
	}

	owns := listOwns(c.list)
	out := listed{rows: make([]alertRow, 0, len(list.Alerts)), etag: list.ETag, truncated: list.Truncated}

	for _, a := range list.Alerts {
		if row := secretScanningRow(a); owns(row.group) {
			out.rows = append(out.rows, row)
		}
	}

	return out, nil
}

// applyList records, in one transaction, what one REST read of c's list found: got and the
// next ETag, closing what a whole list no longer holds; a 304, which keeps every alert as
// the last answer listed it; or, from err, why it listed nothing.
func (r *sweepRun) applyList(ctx context.Context, c capRow, got listed, err error) (capRow, error) {
	c = listCap(c, got, err, r.now)
	if !c.read.readable() {
		r.noted(c.repo.String() + ": " + c.problem)
	}

	owns := listOwns(c.list)

	txErr := store.InTx(ctx, r.s.db, func(tx *sql.Tx) error {
		q := r.s.q.WithTx(tx)

		switch {
		case err == nil:
			changed, recErr := reconcile(ctx, q, c.repo, c.list.Kind(), got.rows, !got.truncated, owns, r.now)
			if recErr != nil {
				return recErr
			}

			r.counted(changed)
		case errors.Is(err, github.ErrNotModified):
			if touchErr := touch(ctx, q, c.repo, c.list.Kind(), owns, r.now); touchErr != nil {
				return touchErr
			}
		}

		return setCap(ctx, q, c)
	})

	return c, txErr
}

// listCap is c, a REST list's row, as a read at now that listed got, or failed with err,
// leaves it.
func listCap(c capRow, got listed, err error, now time.Time) capRow {
	c.readAt, c.problem, c.scopes = &now, "", []string{}

	scope, isScope := errors.AsType[*github.ScopeError](err)

	switch {
	case err == nil:
		c.capability, c.checkedAt, c.etag, c.read = CapabilityEnabled, &now, got.etag, ReadListed
		c.truncated, c.open = got.truncated, len(got.rows)
	case errors.Is(err, github.ErrNotModified):
		c.capability, c.checkedAt, c.read = CapabilityEnabled, &now, ReadListed
	case errors.Is(err, github.ErrAlertsDisabled):
		c.capability, c.checkedAt, c.etag, c.read = CapabilityDisabled, &now, "", ReadDisabled
		c.truncated, c.open, c.problem = false, 0, gitHubWords(err)
	case isScope:
		c.read, c.problem, c.scopes = ReadNeedsScope, gitHubWords(err), nonNil(scope.Accepted)
	case errors.Is(err, github.ErrAlertsRefused):
		c.read, c.problem = ReadRefused, gitHubWords(err)
	default:
		c.read, c.problem = ReadFailed, uierr.Message(err)
	}

	return c
}

// listOwns says which stored alerts of its kind a list holds, by their group: the generic
// secrets' read holds the generic types alone, and the default secret list every other.
func listOwns(l List) func(group string) bool {
	switch l {
	case ListGenericSecrets:
		return isGeneric
	case ListSecretScanning:
		return func(group string) bool { return !isGeneric(group) }
	case ListDependabot, ListCodeScanning:
		return everyGroup
	default:
		return everyGroup
	}
}

// writeCap stores c in a transaction of its own.
func (s *Service) writeCap(ctx context.Context, c capRow) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return setCap(ctx, s.q.WithTx(tx), c)
	})
}

// prune forgets, at now, the alerts GitHub closed more than ClosedKept ago, the snoozes that
// ended, and the triage of what is gone.
func (s *Service) prune(ctx context.Context, now time.Time) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		cutoff := now.Add(-ClosedKept)
		if _, err := q.PruneClosedAlerts(ctx, &cutoff); err != nil {
			return fmt.Errorf("forget the alerts closed long ago: %w", err)
		}

		return pruneTriage(ctx, q, now)
	})
}

// gitHubWords returns GitHub's own words in err's answer, or err's text in words when it
// has none.
func gitHubWords(err error) string {
	if status, ok := errors.AsType[*github.StatusError](err); ok && status.Message != "" {
		return status.Message
	}

	return uierr.Message(err)
}

// scopesIn returns the scopes GitHub's words say a GraphQL read needs, as in "requires one
// of the following scopes: ['repo']", or, when they name none, repo, which Dependabot's
// read takes on a private repository.
func scopesIn(words string) []string {
	_, after, ok := strings.Cut(words, "scopes: [")
	if !ok {
		return []string{"repo"}
	}

	list, _, ok := strings.Cut(after, "]")
	if !ok {
		return []string{"repo"}
	}

	var out []string

	for scope := range strings.SplitSeq(list, ",") {
		if scope = strings.Trim(strings.TrimSpace(scope), `'"`); scope != "" {
			out = append(out, scope)
		}
	}

	if len(out) == 0 {
		return []string{"repo"}
	}

	return out
}

// names returns the repositories of set.
func names(set []member) []repo.Name {
	out := make([]repo.Name, 0, len(set))
	for _, m := range set {
		out = append(out, m.name)
	}

	return out
}
