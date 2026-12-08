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
// open taken for one found on a first read (first); or the repositories of only alone, each
// for the kinds of alert it names, as a re-read after a related merge or the refresh of a
// card (Refresh, which is full as well), which never syncs the set nor prunes. switchOn is
// a timed sweep the switch turned on asked for as it was called: should another sweep take
// the slot first and run that one, it reads nothing.
type sweepOpts struct {
	full     bool
	first    bool
	switchOn bool
	only     map[string][]Kind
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

	opts, ok := s.withPending(opts)
	if !ok {
		return nil // another sweep, as a Check now, ran the one the switch asked for
	}

	run := &sweepRun{s: s, cfg: cfg, full: opts.full, first: opts.first, only: opts.only, now: s.now()}
	run.progress = s.startProgress(opts.only != nil)

	// The progress ends however the sweep does, a panic the periodic runner recovers included,
	// so the status never says a sweep reads that has stopped; and it ends before the window
	// hears the sweep ended, so none follows that. Ending it twice ends it once.
	defer s.endProgress(run.progress)

	err = run.do(swept)
	s.endProgress(run.progress)

	if ctx.Err() != nil {
		return ctx.Err()
	}

	if swept.Err() != nil {
		return nil // the switch was turned off: nothing more is read, and nothing told
	}

	s.finish(ctx, run, err)

	return err
}

// withPending is opts for the sweep that took the slot: the first after the switch turned
// on is whichever takes it first, a full one, all it finds open summed up, the switch's ask
// forgotten. It reports false for a timed sweep the switch asked for that another ran first.
// A re-read takes no such ask.
func (s *Service) withPending(opts sweepOpts) (sweepOpts, bool) {
	if opts.only != nil {
		return opts, true
	}

	if s.takePending() {
		opts.full, opts.first = true, true

		return opts, true
	}

	return opts, !opts.switchOn
}

// takePending reports whether a sweep the switch turned on asked for is still to run, and
// forgets it: the sweep taking it runs it.
func (s *Service) takePending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	took := s.pending
	s.pending = false

	return took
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

	if pulls := s.unheldPulls(ctx, run.changes.pulls); len(pulls) > 0 && s.onPulls != nil {
		s.onPulls(pulls)
	}
}

// tell tells the window what the tab shows changed: the alerts and cards as stored now,
// counted from the view built for what changed, which the reads that follow it share, the
// badge, and changed, what a sweep found.
func (s *Service) tell(ctx context.Context, changed tally) {
	b, err := s.built(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "could not count the security alerts", "error", err)
	}

	n := b.counts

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

	// progress is how far it has got, which the window hears.
	progress *sweepProgress

	// fixes are the kinds of the fixes not yet resolved on each repository, by its key, as
	// the sweep began.
	fixes map[string]map[Kind]bool

	// stores has the REST reads, which run RestParallel at a time, store what they found
	// one at a time: SQLite takes one writer at a time anyway, and a read waiting on the
	// write lock waits here, for as long as it takes, rather than in SQLite's busy timeout,
	// which on a slow disk ran out and stopped every read still under way.
	stores sync.Mutex

	mu           sync.Mutex
	changes      tally
	failed       int
	firstProblem string
	heldUntil    time.Time
}

// do runs the sweep: a re-read of the repositories of r.only alone (doOnly), or the whole
// sweep (doAll), once it has looked at the batches' sessions (followHeld), so what a batch
// left undone is released before a read tells whether the batch is done, and once it knows
// which repositories have a fix unresolved.
func (r *sweepRun) do(ctx context.Context) error {
	if _, _, err := r.s.followHeld(ctx); err != nil && ctx.Err() == nil {
		r.s.logger.WarnContext(ctx, "could not follow the batches' sessions", "error", err)
	}

	if err := r.loadFixes(ctx); err != nil {
		return err
	}

	if r.only != nil {
		return r.doOnly(ctx)
	}

	return r.doAll(ctx)
}

// doAll runs the whole sweep: the repository set, Dependabot's query, the REST reads, the
// clean-up of what is past keeping, and, while a Go advisory is open, the clones' Go
// requirements for its blast radius (readRadius). Clones that couldn't be listed leave the
// pinned repositories read, the clones followed before kept, and the listing's failure
// returned.
func (r *sweepRun) doAll(ctx context.Context) error {
	r.progress.start(event.SecurityFindingRepos, 0)

	set, rules, complete, failure, err := r.s.readSet(ctx)
	if err != nil {
		return err
	}

	if err = r.forgetGeneric(ctx); err != nil {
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

	if err = r.readScanning(ctx, set); err != nil {
		return err
	}

	if err = r.s.prune(ctx, r.now); err != nil {
		return err
	}

	if err = r.readRadius(ctx); err != nil {
		return err
	}

	r.s.forgetHidden(ctx)

	return failure
}

// forgetGeneric has the generic secrets' lists forget they ever listed while their switch
// is off, so the read that follows it turned on again is a first read.
func (r *sweepRun) forgetGeneric(ctx context.Context) error {
	if r.cfg.GenericSecrets {
		return nil
	}

	if err := r.s.q.ForgetFirstListed(ctx, string(ListGenericSecrets)); err != nil {
		return fmt.Errorf("forget the generic secrets read: %w", err)
	}

	return nil
}

// loadFixes reads which repositories have a fix not yet resolved, of which kinds (each
// kind a batch claims an alert of, for a batch), so a read of a repository without one
// resolves none.
func (r *sweepRun) loadFixes(ctx context.Context) error {
	fixes, err := unresolvedFixes(ctx, r.s.q)
	if err != nil {
		return err
	}

	r.fixes = map[string]map[Kind]bool{}

	for _, f := range fixes {
		key := f.key()
		if r.fixes[key] == nil {
			r.fixes[key] = map[Kind]bool{}
		}

		kinds := []Kind{f.kind}
		if f.batch {
			kinds = f.claims.kinds()
		}

		for _, kind := range kinds {
			r.fixes[key][kind] = true
		}
	}

	return nil
}

// hasFix reports whether r had a fix of kind not yet resolved as the sweep began.
func (r *sweepRun) hasFix(name repo.Name, kind Kind) bool {
	return r.fixes[name.Key()][kind]
}

// doOnly re-reads the repositories of r.only that the sweep reads, each for the kinds of
// alert it names: Dependabot's in one query, then the REST lists of those kinds (lists),
// never syncing the set nor pruning. The Dependabot query's failure is returned once the
// REST reads are done.
func (r *sweepRun) doOnly(ctx context.Context) error {
	caps, err := r.s.listCaps(ctx)
	if err != nil {
		return err
	}

	dependabot := r.onlyMembers(caps, KindDependabot)
	scanning := r.onlyMembers(caps, KindCodeScanning, KindSecretScanning)

	failure := r.readDependabot(ctx, dependabot, caps)
	if errors.Is(failure, ErrSignedOut) || ctx.Err() != nil {
		return failure
	}

	if err = r.readScanning(ctx, scanning); err != nil {
		return err
	}

	return failure
}

// onlyMembers returns the repositories of r.only the sweep still reads, by caps, that are
// to be read again for any of kinds, in order of their keys.
func (r *sweepRun) onlyMembers(caps map[capKey]capRow, kinds ...Kind) []member {
	var out []member

	for _, key := range slices.Sorted(maps.Keys(r.only)) {
		c, followed := caps[capKey{repo: key, list: ListDependabot}]
		if followed && slices.ContainsFunc(kinds, func(k Kind) bool { return slices.Contains(r.only[key], k) }) {
			out = append(out, member{name: c.repo, cloned: c.cloned})
		}
	}

	return out
}

// noted records one read of name that failed, with its words, for the log and the
// progress.
func (r *sweepRun) noted(name repo.Name, problem string) {
	r.mu.Lock()
	r.failed++

	if r.firstProblem == "" {
		r.firstProblem = name.String() + ": " + problem
	}
	r.mu.Unlock()

	r.progress.fail(name, problem, r.now)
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
// asks every one again. One query of the call that failed while others went through
// answers its repositories failed (or refused for want of a scope), which their rows
// record while the rest are applied; a call that fails as a whole for want of a scope
// records that on the rows of every repository it asked about; any other failure is
// returned, and leaves the rows as they were.
func (r *sweepRun) readDependabot(ctx context.Context, set []member, caps map[capKey]capRow) error {
	asked := r.dependabotAsked(set, caps)
	if len(asked) == 0 {
		return nil
	}

	branches, err := r.s.fixBranches(ctx, asked)
	if err != nil {
		return err
	}

	pulls, err := r.s.dependabotPullNumbers(ctx, asked)
	if err != nil {
		return err
	}

	r.progress.start(event.SecurityDependabot, len(asked))

	answers, err := r.s.gh.SecurityAlerts(ctx, names(asked), branches, pulls)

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

		r.progress.add(1)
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
		r.noted(name, c.problem)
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

	rows, err := keepPulls(ctx, q, name, rows, a.Pulls)
	if err != nil {
		return tally{}, err
	}

	changed, err := reconcile(ctx, q, name, KindDependabot, rows, complete, everyGroup, r.now, first)
	if err != nil {
		return tally{}, err
	}

	found, err := recordFixPulls(ctx, q, name, a.FixPulls, r.now)
	if err != nil {
		return tally{}, err
	}

	changed.add(found)

	if complete && r.hasFix(name, KindDependabot) {
		if changed.fixed, err = resolveFixes(ctx, q, name, KindDependabot, everyGroup, changed.closed, r.now); err != nil {
			return tally{}, err
		}
	}

	return changed, nil
}

// dependabotCap is c, name's Dependabot row, as answer a, read at now, leaves it: the
// viewer's access to the repository whenever a read says it (a listed read, or one whose
// alerts alone GitHub refused; one it couldn't resolve, or refused whole, keeps the last),
// and, from a listed read, its default branch's newest commit and whether it is archived,
// and that GitHub answered it in part (in problem, when it gave no words); listed alerts,
// or GitHub saying they are on, turn the list on; GitHub saying they are off, with
// none listed, turns it off, a read that says so (ReadDisabled), the alerts stored before
// kept showing; a setting GitHub wouldn't say, with none listed, and a repository it
// couldn't read leave the capability as it was. A query that failed for a reason not about
// the repository (github.AlertsFailed) says nothing of it: the row keeps what the last read
// said, as a REST read that failed does (listCap), and is ReadFailed, which the next timed
// sweep reads again.
func dependabotCap(c capRow, name repo.Name, a github.RepoAlerts, listed bool, now time.Time) capRow {
	c.repo, c.list, c.readAt, c.etag, c.scopes = name, ListDependabot, &now, "", []string{}

	if a.Read == github.AlertsFailed {
		c.read, c.problem = ReadFailed, a.Problem

		return c
	}

	c.problem, c.truncated, c.open = a.Problem, false, 0

	if a.ViewerPermission != "" || a.Read == github.AlertsListed {
		c.permission = permissionOf(a.ViewerPermission)
	}

	switch a.Read {
	case github.AlertsListed:
		c = listedCap(c, a, listed, now)
	case github.AlertsRepoNotFound:
		c.read = ReadNotFound
	case github.AlertsNeedScope:
		c.read, c.scopes = ReadNeedsScope, scopesIn(a.Problem)
	case github.AlertsRefused:
		c.read = ReadRefused
	case github.AlertsFailed: // kept as the last read left it, above
	default: // a read this build doesn't know tells nothing it can use
		c.read = ReadRefused
	}

	return c
}

// answeredInPart is a Dependabot row's problem for a read GitHub answered in part with no
// words of its own, as the window follows "GitHub didn't list this repository's alerts on
// the last read:" with it.
const answeredInPart = "it answered only part of them"

// listedCap is c, a Dependabot row, as a, a listed answer, read at now, leaves it (as
// dependabotCap says).
func listedCap(c capRow, a github.RepoAlerts, listed bool, now time.Time) capRow {
	c.read, c.truncated, c.open = ReadListed, a.Truncated, a.Open
	c.defaultOID, c.archived = a.DefaultBranchOID, a.Archived

	if a.Partial && c.problem == "" {
		c.problem = answeredInPart
	}

	if listed || a.Enabled == github.AlertsTurnedOn {
		c.capability, c.checkedAt = CapabilityEnabled, &now
	} else if a.Enabled == github.AlertsTurnedOff {
		c.capability, c.checkedAt, c.read = CapabilityDisabled, &now, ReadDisabled
	}

	return c
}

// everyGroup says a list holds every alert of its kind on its repository.
func everyGroup(string) bool { return true }

// recordFixPulls records, through q at now, the pull request each fix branch of r has on
// GitHub, resolves each fix whose branch's newest pull request has stayed closed unmerged
// FixClosedFor, so its branch is asked about no more, and returns what it found: those that
// newly merged, for r to be read again, and those stored open newly or open again, for the
// inbox to read once.
func recordFixPulls(
	ctx context.Context, q *queries.Queries, r repo.Name, pulls map[string]github.AlertPull, now time.Time,
) (tally, error) {
	if len(pulls) == 0 {
		return tally{}, nil
	}

	fixes, err := q.ListUnresolvedFixes(ctx)
	if err != nil {
		return tally{}, fmt.Errorf("read the fixes launched: %w", err)
	}

	var found tally

	for _, f := range fixes {
		fix := decodeFix(f)

		p, ok := pulls[fix.branch]
		if !ok || fix.repo.Key() != r.Key() {
			continue
		}

		one, err := recordFound(ctx, q, fix, p, now)
		if err != nil {
			return tally{}, err
		}

		found.add(one)
	}

	return found, nil
}

// recordFound records, through q at now, p, the newest pull request fix's branch has on
// GitHub (recordFixPull), and returns what it found: p newly merged, or stored open newly or
// open again.
func recordFound(ctx context.Context, q *queries.Queries, fix fixRow, p github.AlertPull, now time.Time) (tally, error) {
	var found tally

	newly, err := recordFixPull(ctx, q, fix, p, now)
	if err != nil {
		return tally{}, err
	}

	if newly {
		found.merged = append(found.merged, MergedPull{Repo: fix.repo, Number: p.Number, At: p.MergedAt})
	}

	if pullState(p.State) == PullOpen && (fix.prNumber != p.Number || fix.prState != PullOpen) {
		found.pulls = append(found.pulls, PullRef{Repo: fix.repo, Number: p.Number})
	}

	return found, nil
}

// FixClosedFor is how long a fix's branch's newest pull request stays closed unmerged
// before the fix is resolved: a pull request reopened, or a new one from the branch, within
// it is followed as ever.
const FixClosedFor = 24 * time.Hour

// recordFixPull records, through q at now, p, the newest pull request fix's branch has on
// GitHub, with since when it has been closed unmerged, resolving fix once that is
// FixClosedFor, and reports whether p newly merged.
func recordFixPull(ctx context.Context, q *queries.Queries, fix fixRow, p github.AlertPull, now time.Time) (bool, error) {
	pull := alertPull(p)
	closedAt := closedSince(fix, pull, now)

	err := q.SetFixPull(ctx, queries.SetFixPullParams{
		PRNumber: int64(pull.Number), PRState: string(pull.State), MergedAt: timeOrNil(p.MergedAt), PRClosedAt: closedAt,
		PRChecks: p.Checks, PRReview: p.Review,
		RepoOwner: fix.repo.Owner, RepoName: fix.repo.Repo, TaskBranch: fix.branch,
	})
	if err != nil {
		return false, fmt.Errorf("record the pull request of %s's fix on %s: %w", fix.repo, fix.branch, err)
	}

	switch pull.State {
	case PullMerged:
		return fix.prState != PullMerged || fix.prNumber != pull.Number, nil
	case PullClosed:
		if now.Sub(*closedAt) < FixClosedFor {
			return false, nil
		}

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

// closedSince is since when pull, fix's branch's newest pull request as read at now, has
// been closed unmerged: as fix recorded it, for the same pull request closed then, else now;
// nil for one open or merged.
func closedSince(fix fixRow, pull *Pull, now time.Time) *time.Time {
	switch {
	case pull.State != PullClosed:
		return nil
	case fix.prState == PullClosed && fix.prNumber == pull.Number && fix.prClosedAt != nil:
		return fix.prClosedAt
	default:
		return &now
	}
}

// fixBranches returns the branches of the fixes not yet resolved on the repositories of
// set, by repository key, each once, for Dependabot's query to read their pull requests: a
// batch, many units in one session, is one branch however many alerts it claims. A
// resolved fix's branch is asked about no more.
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
		if key := repoOf(f.RepoOwner, f.RepoName).Key(); in[key] && !slices.Contains(out[key], f.TaskBranch) {
			out[key] = append(out[key], f.TaskBranch)
		}
	}

	return out, nil
}

// dependabotPullNumbers returns, by repository key, the Dependabot pull requests the open
// alerts of the repositories of set last named that were still open then, for Dependabot's
// query to read by their numbers (an object each, no connection): an alert's update may
// stop naming its pull request once it merged, before GitHub closes the alert, and the read
// still learns that it merged (keepPulls). One merged or closed is known for good.
func (s *Service) dependabotPullNumbers(ctx context.Context, set []member) (map[string][]int, error) {
	rows, err := s.q.ListDependabotPulls(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the Dependabot pull requests named: %w", err)
	}

	in := make(map[string]bool, len(set))
	for _, m := range set {
		in[m.name.Key()] = true
	}

	out := map[string][]int{}

	for _, row := range rows {
		key := repoOf(row.RepoOwner, row.RepoName).Key()
		if !in[key] {
			continue
		}

		pull, ok, err := storedPull(row.DependabotPR)
		if err != nil {
			return nil, fmt.Errorf("read alert %d of %s/%s: %w", row.Number, row.RepoOwner, row.RepoName, err)
		}

		if ok && pull.Number > 0 && pull.State == PullOpen && !slices.Contains(out[key], pull.Number) {
			out[key] = append(out[key], pull.Number)
		}
	}

	return out, nil
}

// storedPull decodes an alert's stored Dependabot pull request, raw; ok is false for none.
func storedPull(raw *string) (pull Pull, ok bool, err error) {
	if raw == nil {
		return Pull{}, false, nil
	}

	if pull, err = store.DecodeJSON[Pull](*raw); err != nil {
		return Pull{}, false, err
	}

	return pull, true, nil
}

// keepPulls is rows, the alerts a listed Dependabot read of r found open, each with the
// Dependabot pull request it last named, as stored through q, kept when its update no
// longer names one, as once that pull request merged and before GitHub closed the alert,
// and then as byNumber, the read of it by its number, says it stands now; so the row reads
// it merged and waiting for GitHub, never to do again, and its merge has the repository
// read again. A pull request the update names is taken as it says.
func keepPulls(
	ctx context.Context, q *queries.Queries, r repo.Name, rows []alertRow, byNumber map[int]github.AlertPull,
) ([]alertRow, error) {
	was, err := lastNamed(ctx, q, r)
	if err != nil {
		return nil, err
	}

	for i := range rows {
		prev := was[rows[i].number]
		if rows[i].pull != nil || prev == nil || prev.Number <= 0 {
			continue
		}

		kept := *prev
		if p, read := byNumber[kept.Number]; read {
			kept = *alertPull(p)
		}

		rows[i].pull = &kept
	}

	return rows, nil
}

// lastNamed returns, by alert number, the Dependabot pull request each of r's Dependabot
// alerts stored open last named, as stored through q. A closed alert's is never kept: one
// GitHub opens again, as when a revert brings the vulnerable version back, is a new start,
// to do until Dependabot or a fix acts on it again, never its old merge waiting.
func lastNamed(ctx context.Context, q *queries.Queries, r repo.Name) (map[int]*Pull, error) {
	stored, err := q.ListRepoAlerts(ctx, queries.ListRepoAlertsParams{
		RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(KindDependabot),
	})
	if err != nil {
		return nil, fmt.Errorf("read the stored Dependabot alerts of %s: %w", r, err)
	}

	out := make(map[int]*Pull, len(stored))

	for _, a := range stored {
		if a.State != stateOpen {
			continue
		}

		pull, ok, decodeErr := storedPull(a.DependabotPR)
		if decodeErr != nil {
			return nil, fmt.Errorf("read alert %d of %s: %w", a.Number, r, decodeErr)
		}

		if ok {
			out[int(a.Number)] = &pull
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

// prune forgets, at now, the alerts GitHub closed more than ClosedKept ago (but a
// Dependabot alert whose advisory is still open on some repository, which the blast radius
// reads), the snoozes that ended, the triage of what is gone (a repository's once the
// sweep no longer follows it and no alert of it is stored), the merges whose alerts all
// closed, and the advisories' ranges no alert names.
func (s *Service) prune(ctx context.Context, now time.Time) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		cutoff := now.Add(-ClosedKept)
		if _, err := q.PruneClosedAlerts(ctx, &cutoff); err != nil {
			return fmt.Errorf("forget the alerts closed long ago: %w", err)
		}

		keys, err := q.ListAlertKeys(ctx)
		if err != nil {
			return fmt.Errorf("read the alerts' keys: %w", err)
		}

		followed, err := followedRepos(ctx, q)
		if err != nil {
			return err
		}

		if err = pruneTriage(ctx, q, keys, followed, now); err != nil {
			return err
		}

		if _, err = q.PruneAdvisories(ctx); err != nil {
			return fmt.Errorf("forget the advisories no alert names: %w", err)
		}

		return pruneMerges(ctx, q, openCards(keys))
	})
}

// followedRepos are the repositories the sweep reads, by key, as their rows of
// security_repo_caps through q say.
func followedRepos(ctx context.Context, q *queries.Queries) (map[string]bool, error) {
	caps, err := listCaps(ctx, q)
	if err != nil {
		return nil, err
	}

	out := make(map[string]bool, len(caps))
	for k := range caps {
		out[k.repo] = true
	}

	return out, nil
}

// openCards are the keys of the cards of the open alerts among keys, by repository key.
func openCards(keys []queries.ListAlertKeysRow) map[string]map[string]bool {
	out := map[string]map[string]bool{}

	for _, k := range keys {
		if k.State != stateOpen {
			continue
		}

		r := repoOf(k.RepoOwner, k.RepoName)
		if out[r.Key()] == nil {
			out[r.Key()] = map[string]bool{}
		}

		out[r.Key()][storedKeyCard(k, r)] = true
	}

	return out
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
