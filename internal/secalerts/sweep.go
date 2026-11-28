package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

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
// GitHub said are off, refused, or refused for want of a scope included, as Check now and
// the switch turned on ask. Sweeps run one at a time: one asked for while another runs
// waits for it to end. While the switch is off it reads nothing, and turning it off stops
// the sweep running, which then stores nothing more and tells nothing. It returns what
// stopped it from reading all it meant to: the clones that couldn't be listed, no token, a
// whole query that failed; a read that failed on one repository is recorded on its row
// instead. Once it has read, it tells the window (event.SecurityUpdated).
func (s *Service) sweep(ctx context.Context, full bool) error {
	return s.sweepWith(ctx, sweepOpts{full: full})
}

// sweepOpts says what a sweep reads: every list again (full); with every alert it finds
// open taken for one found on a first read, as the sweep the switch asks for when it turns
// on (first); or the repositories of only alone, each for the kinds of alert it names, as
// a re-read after a related merge, which never syncs the set nor prunes.
type sweepOpts struct {
	full  bool
	first bool
	only  map[string][]Kind
}

// sweepWith runs a sweep as opts says, as sweep does.
func (s *Service) sweepWith(ctx context.Context, opts sweepOpts) error {
	select {
	case s.running <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	defer func() { <-s.running }()

	// The stop is in place before the switch is read: the switch turned off from here on
	// stops this sweep, and one turned off before is what the read finds.
	swept, stop := context.WithCancel(ctx)
	defer stop()

	s.setStop(stop)
	defer s.setStop(nil)

	cfg, err := s.settings.Security(swept)

	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case swept.Err() != nil:
		return nil // turned off while the switch was read
	case err != nil:
		return fmt.Errorf("read the Security tab's settings: %w", err)
	case !cfg.Enabled:
		return nil
	}

	run := &sweepRun{s: s, cfg: cfg, full: opts.full, first: opts.first, only: opts.only, now: s.now()}
	err = run.do(swept)

	if ctx.Err() != nil {
		return ctx.Err()
	}

	if swept.Err() != nil {
		return nil // the switch was turned off: nothing more is read, and nothing told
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

// finish records how the sweep run went, tells the window what it found and the user what
// their banners cover, and has the repositories of the related pull requests it found
// merged read again. A re-read leaves the status as the last whole sweep left it.
func (s *Service) finish(ctx context.Context, run *sweepRun, err error) {
	if run.only == nil {
		s.mu.Lock()
		s.swept, s.sweepErr, s.heldUntil = s.now(), err, run.heldUntil
		s.mu.Unlock()
	}

	if failed := run.failedReads(); failed > 0 {
		s.logger.WarnContext(ctx, "some security alerts couldn't be read", "reads", failed, "first", run.firstProblem)
	}

	s.tell(ctx, run.changes)
	s.announce(ctx, run.changes)

	if len(run.changes.merged) > 0 && s.onMerged != nil {
		s.onMerged(run.changes.merged)
	}
}

// tell tells the window what the tab shows changed: the alerts and cards as stored now,
// the badge, and changed, what a sweep found.
func (s *Service) tell(ctx context.Context, changed tally) {
	_, n, err := s.view(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "could not count the security alerts", "error", err)
	}

	s.events.Emit(event.SecurityUpdated{
		Open: n.open, Cards: n.cards, Badge: n.badge, New: len(changed.opened), Closed: len(changed.closed),
	})
}

// sweepRun is one sweep: its settings, whether it asks every list again, when it started,
// and what it found. The REST reads write it from several goroutines, under mu.
type sweepRun struct {
	s     *Service
	cfg   securityprefs.Config
	full  bool
	first bool
	only  map[string][]Kind
	now   time.Time

	mu           sync.Mutex
	changes      tally
	failed       int
	firstProblem string
	heldUntil    time.Time
}

// do runs the sweep: the repository set, Dependabot's query, the REST reads, and the
// clean-up of what is past keeping. Clones that couldn't be listed leave the pinned
// repositories read, the clones followed before kept, and the listing's failure returned.
func (r *sweepRun) do(ctx context.Context) error {
	if r.only != nil {
		return r.doOnly(ctx)
	}

	set, rules, complete, failure, err := r.s.readSet(ctx)
	if err != nil {
		return err
	}

	caps, err := r.s.syncSet(ctx, set, rules, complete)
	if err != nil {
		return err
	}

	err = r.readDependabot(ctx, set, caps)
	if errors.Is(err, ErrSignedOut) || ctx.Err() != nil {
		return err
	}

	if failure == nil {
		failure = err
	}

	if err = r.readScanning(ctx, set, caps); err != nil {
		return err
	}

	if err = r.s.prune(ctx, r.now); err != nil {
		return err
	}

	return failure
}

// doOnly re-reads the repositories of r.only that the sweep reads, each for the kinds of
// alert it names: Dependabot's in one query, then code scanning's, never syncing the set
// nor pruning. The Dependabot query's failure is returned once the code scanning reads are
// done.
func (r *sweepRun) doOnly(ctx context.Context) error {
	caps, err := r.s.listCaps(ctx)
	if err != nil {
		return err
	}

	dependabot, code := r.onlyMembers(caps, KindDependabot), r.onlyMembers(caps, KindCodeScanning)

	failure := r.readDependabot(ctx, dependabot, caps)
	if errors.Is(failure, ErrSignedOut) || ctx.Err() != nil {
		return failure
	}

	if err = r.readScanning(ctx, code, caps); err != nil {
		return err
	}

	return failure
}

// onlyMembers returns the repositories of r.only the sweep still reads, by caps, that are
// to be read again for kind, in order of their keys.
func (r *sweepRun) onlyMembers(caps map[capKey]capRow, kind Kind) []member {
	var out []member

	for _, key := range slices.Sorted(maps.Keys(r.only)) {
		c, followed := caps[capKey{repo: key, list: ListDependabot}]
		if followed && slices.Contains(r.only[key], kind) {
			out = append(out, member{name: c.repo, cloned: c.cloned})
		}
	}

	return out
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

// counted adds what one read changed, once it is stored.
func (r *sweepRun) counted(t tally) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.changes.add(t)
}

// held records that the REST reads waited for the budget, which refills at until.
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

// since reports whether at is d or more before the sweep began, or never.
func (r *sweepRun) since(at *time.Time, d time.Duration) bool {
	return at == nil || r.now.Sub(*at) >= d
}

// readDependabot reads Dependabot's alerts of the repositories of set in one call, with the
// branches of the fixes not yet resolved, and records each repository's answer. A
// repository GitHub last refused for want of a scope is left out until a full sweep, which
// asks every one again. A call that fails as a whole for want of a scope records that on
// the rows of every repository it asked about; any other failure is returned, and leaves
// the rows as they were.
func (r *sweepRun) readDependabot(ctx context.Context, set []member, caps map[capKey]capRow) error {
	asked := r.dependabotAsked(set, caps)
	if len(asked) == 0 {
		return nil
	}

	branches, err := r.s.fixBranches(ctx, asked)
	if err != nil {
		return err
	}

	answers, err := r.s.gh.SecurityAlerts(ctx, names(asked), branches)

	switch {
	case errors.Is(err, github.ErrScopeRefused):
		return r.refusedDependabot(ctx, asked, caps, uierr.Message(err))
	case err != nil:
		return fmt.Errorf("read the Dependabot alerts: %w", err)
	}

	for _, m := range asked {
		if answer, ok := answers[m.name.Key()]; ok {
			c := caps[capKey{repo: m.name.Key(), list: ListDependabot}]
			c.repo, c.list = m.name, ListDependabot

			if err = r.applyDependabot(ctx, m.name, answer, c); err != nil {
				return err
			}
		}
	}

	return nil
}

// dependabotAsked returns the repositories of set Dependabot's query asks about: every one
// but those GitHub last refused for want of a scope, which only a full sweep asks again.
func (r *sweepRun) dependabotAsked(set []member, caps map[capKey]capRow) []member {
	asked := make([]member, 0, len(set))

	for _, m := range set {
		if r.full || caps[capKey{repo: m.name.Key(), list: ListDependabot}].read != ReadNeedsScope {
			asked = append(asked, m)
		}
	}

	return asked
}

// refusedDependabot records, on every repository of asked, a Dependabot query GitHub
// refused as a whole for want of a scope, in problem's words.
func (r *sweepRun) refusedDependabot(ctx context.Context, asked []member, caps map[capKey]capRow, problem string) error {
	for _, m := range asked {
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
// answer says of the list there, the pull requests of its fix branches, and the fixes it
// resolves. What it changed counts once it is stored.
func (r *sweepRun) applyDependabot(ctx context.Context, name repo.Name, a github.RepoAlerts, c capRow) error {
	rows := make([]alertRow, 0, len(a.Alerts))
	for _, alert := range a.Alerts {
		rows = append(rows, dependabotRow(alert))
	}

	first := r.first || firstRead(c)

	c = dependabotCap(c, name, a, len(rows) > 0, r.now)
	if !c.read.readable() {
		r.noted(name.String() + ": " + c.problem)
	}

	var changed tally

	err := store.InTx(ctx, r.s.db, func(tx *sql.Tx) error {
		q := r.s.q.WithTx(tx)

		if a.Read == github.AlertsListed {
			var storeErr error
			if changed, storeErr = r.storeDependabot(ctx, q, name, a, rows, first); storeErr != nil {
				return storeErr
			}
		}

		return setCap(ctx, q, c)
	})
	if err != nil {
		return err
	}

	r.counted(changed)

	return nil
}

// storeDependabot stores rows, the alerts answer a listed on name, through q, closing those
// a complete answer no longer lists, found on a first read when first, and the pull
// requests of its fix branches, and resolves the fixes done with: those whose alerts a
// complete answer no longer lists, and those whose pull request closed unmerged. It
// returns what it changed. A list GitHub answered in part, cut short, or with the alerts
// off says nothing of an alert it leaves out; one whose setting GitHub wouldn't say lists
// them all.
func (r *sweepRun) storeDependabot(
	ctx context.Context, q *queries.Queries, name repo.Name, a github.RepoAlerts, rows []alertRow, first bool,
) (tally, error) {
	complete := !a.Partial && !a.Truncated && a.Enabled != github.AlertsTurnedOff

	changed, err := reconcile(ctx, q, name, KindDependabot, rows, complete, everyGroup, r.now, first)
	if err != nil {
		return tally{}, err
	}

	merged, err := recordFixPulls(ctx, q, name, a.FixPulls, r.now)
	if err != nil {
		return tally{}, err
	}

	changed.merged = append(changed.merged, merged...)

	if complete {
		if changed.fixed, err = resolveFixes(ctx, q, name, KindDependabot, changed.closed, r.now); err != nil {
			return tally{}, err
		}
	}

	return changed, nil
}

// dependabotCap is c, name's Dependabot row, as answer a, read at now, leaves it: listed
// alerts, or GitHub saying they are on, turn the list on; GitHub saying they are off, with
// none listed, turns it off, a read that says so (ReadDisabled), the alerts stored before
// kept showing; a setting GitHub wouldn't say, with none listed, and a repository it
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
			c.capability, c.checkedAt, c.read = CapabilityDisabled, &now, ReadDisabled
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

// recordFixPulls records, through q at now, the pull request each fix branch of r has on
// GitHub, resolves each fix whose pull request closed unmerged, so its branch is asked
// about no more, and returns those that newly merged, for r to be read again.
func recordFixPulls(
	ctx context.Context, q *queries.Queries, r repo.Name, pulls map[string]github.AlertPull, now time.Time,
) ([]MergedPull, error) {
	if len(pulls) == 0 {
		return nil, nil
	}

	fixes, err := q.ListUnresolvedFixes(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fixes launched: %w", err)
	}

	var merged []MergedPull

	for _, f := range fixes {
		fix := decodeFix(f)

		p, ok := pulls[fix.branch]
		if !ok || fix.repo.Key() != r.Key() {
			continue
		}

		newly, err := recordFixPull(ctx, q, fix, p, now)
		if err != nil {
			return nil, err
		}

		if newly {
			merged = append(merged, MergedPull{Repo: r, Number: p.Number, At: p.MergedAt})
		}
	}

	return merged, nil
}

// recordFixPull records, through q at now, p, the pull request fix's branch has on GitHub,
// resolving fix when p closed unmerged, and reports whether p newly merged.
func recordFixPull(ctx context.Context, q *queries.Queries, fix fixRow, p github.AlertPull, now time.Time) (bool, error) {
	pull := alertPull(p)

	err := q.SetFixPull(ctx, queries.SetFixPullParams{
		PRNumber: int64(pull.Number), PRState: string(pull.State), MergedAt: timeOrNil(p.MergedAt),
		RepoOwner: fix.repo.Owner, RepoName: fix.repo.Repo, TaskBranch: fix.branch,
	})
	if err != nil {
		return false, fmt.Errorf("record the pull request of %s's fix on %s: %w", fix.repo, fix.branch, err)
	}

	switch pull.State {
	case PullMerged:
		return fix.prState != PullMerged || fix.prNumber != pull.Number, nil
	case PullClosed:
		if _, err = q.ResolveFix(ctx, queries.ResolveFixParams{ClosedAt: &now, ID: fix.id}); err != nil {
			return false, fmt.Errorf("resolve the fix of %s on %s: %w", fix.repo, fix.branch, err)
		}

		return false, nil
	case PullOpen:
		return false, nil
	default:
		return false, nil
	}
}

// fixBranches returns the branches of the fixes not yet resolved on the repositories of
// set, by repository key, for Dependabot's query to read their pull requests. A resolved
// fix's branch is asked about no more.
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
