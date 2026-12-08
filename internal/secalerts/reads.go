package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// RefusedFor is how long a REST list GitHub refused, or hid, goes before it is read again,
// unless Check now asks first: each read of it is a paid request, and a refusal rarely
// changes from one sweep to the next.
const RefusedFor = 24 * time.Hour

// scanningLists are the REST lists, in the order a repository's are read: the generic
// secrets after the default secret list, which says whether secret scanning is on.
func scanningLists() []List {
	return []List{ListCodeScanning, ListSecretScanning, ListGenericSecrets}
}

// readScanning reads each repository's code scanning and secret scanning lists that are
// due, at most RestParallel at once, each repository's in turn (readRepo). None is sent
// while the REST budget, as the sweep finds it as these reads begin, is down to its
// reserve. No token stops every read; a rate limit stops those not yet sent. Each read sees
// the rows as stored now, after Dependabot's read, so it knows the viewer's access that read
// just learned, which spares a secret scanning refusal only admins are shown from a failure.
func (r *sweepRun) readScanning(ctx context.Context, set []member) error {
	r.progress.start(event.SecurityScanning, len(set))

	caps, err := r.s.listCaps(ctx)
	if err != nil {
		return err
	}

	if until, held := r.s.restHeld(ctx); held {
		r.held(until)

		return nil
	}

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

		g.Go(func() error {
			r.progress.begin(m.name, r.s.now())
			defer r.progress.end(m.name)

			return r.readRepo(gctx, rows, limit)
		})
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
// rows. None is sent once a read met the rate limit.
func (r *sweepRun) readRepo(ctx context.Context, rows map[List]capRow, limit *rateLimit) error {
	for _, l := range r.lists(rows[ListDependabot].repo) {
		if !r.due(rows[l], rows[ListSecretScanning]) {
			continue
		}

		if limit.stopped() {
			return nil
		}

		next, err := r.readList(ctx, rows[l], rows[ListDependabot])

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

// lists are the REST lists the sweep reads of the repository name, in turn: every one, or,
// on a re-read of some repositories alone, those of the kinds it names for name: code
// scanning's after a related merge, since a secret never closes on one, and a card's own
// kind's on the refresh of it (Refresh).
func (r *sweepRun) lists(name repo.Name) []List {
	if r.only == nil {
		return scanningLists()
	}

	kinds := r.only[name.Key()]

	return slices.DeleteFunc(scanningLists(), func(l List) bool { return !slices.Contains(kinds, l.Kind()) })
}

// errRateLimited is a REST read GitHub refused for its rate limits: no other is sent this
// sweep.
var errRateLimited = errors.New("GitHub's rate limits stop the REST reads")

// due reports whether the sweep reads c's list now, secret being the repository's default
// secret list as it stands. The generic secrets are read only while their switch is on and
// where secret scanning is on. A full sweep reads every other list. A timed one leaves a
// list GitHub refused for want of a scope until a full sweep asks again, one it refused or
// hid for RefusedFor, and one it said is off for DisabledFor; it reads the generic secrets
// once every GenericEvery from their last listed read, and every other list, and a read
// that didn't list, at once.
func (r *sweepRun) due(c, secret capRow) bool {
	if c.list == ListGenericSecrets && (!r.cfg.GenericSecrets || secret.capability != CapabilityEnabled) {
		return false
	}

	return r.full || r.waited(c)
}

// waited reports whether a timed sweep reads c's list, by how its last read went (due).
func (r *sweepRun) waited(c capRow) bool {
	switch c.read {
	case ReadNeedsScope:
		return false
	case ReadRefused:
		return r.since(c.readAt, RefusedFor)
	case ReadDisabled:
		return r.since(c.checkedAt, DisabledFor)
	case ReadListed:
		return c.list != ListGenericSecrets || r.since(c.readAt, GenericEvery)
	case ReadUnread, ReadNotFound, ReadFailed:
		return true
	default:
		return true
	}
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
// as it now stands, dependabot being the repository's Dependabot row, which says whether
// the viewer is an admin there. No token is ErrSignedOut, and GitHub's rate limits errRateLimited; a
// read that fails any other way is recorded on the row.
func (r *sweepRun) readList(ctx context.Context, c, dependabot capRow) (capRow, error) {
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
		r.noted(c.repo, uierr.Message(err))

		return c, errRateLimited
	}

	return r.applyList(ctx, c, dependabot, got, err)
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
// next ETag, closing what a whole list no longer holds and resolving the fixes whose alerts
// that leaves none open; a 304, which keeps every alert as the last answer listed it; or,
// from err, why it listed nothing. What it changed counts once it is stored. A read that
// didn't list is noted as failed, for the log and the progress, unless it is a secret scanning
// list GitHub refused where the repository's Dependabot row says the viewer isn't an admin
// (adminOnly): GitHub shows those to admins alone, so the refusal is expected, never a
// failure. The sweep's reads store one at a time (r.stores).
func (r *sweepRun) applyList(ctx context.Context, c, dependabot capRow, got listed, err error) (capRow, error) {
	first := r.first || firstRead(c)

	c = listCap(c, got, err, r.now)
	if !c.read.readable() && !adminOnly(c, map[capKey]capRow{{repo: c.repo.Key(), list: ListDependabot}: dependabot}) {
		r.noted(c.repo, c.problem)
	}

	changed, txErr := r.storeRead(ctx, c, got, err, first)
	if txErr != nil {
		return c, txErr
	}

	r.counted(changed)

	return c, nil
}

// storeRead stores, in one transaction, what one REST read of c's list found (storeList)
// and c itself, once no other read of the sweep is storing, and returns what it changed.
func (r *sweepRun) storeRead(ctx context.Context, c capRow, got listed, err error, first bool) (tally, error) {
	r.stores.Lock()
	defer r.stores.Unlock()

	var changed tally

	txErr := store.InTx(ctx, r.s.db, func(tx *sql.Tx) error {
		q := r.s.q.WithTx(tx)

		var storeErr error
		if changed, storeErr = r.storeList(ctx, q, c, got, err, first); storeErr != nil {
			return storeErr
		}

		return setCap(ctx, q, c)
	})

	return changed, txErr
}

// storeList stores, through q, what one REST read of c's list found, as applyList says,
// its alerts found on a first read when first, and returns what it changed.
func (r *sweepRun) storeList(
	ctx context.Context, q *queries.Queries, c capRow, got listed, err error, first bool,
) (tally, error) {
	owns := listOwns(c.list)

	switch {
	case err == nil:
		changed, recErr := reconcile(ctx, q, c.repo, c.list.Kind(), got.rows, !got.truncated, owns, r.now, first)
		if recErr != nil || got.truncated || !r.hasFix(c.repo, c.list.Kind()) {
			return changed, recErr
		}

		changed.fixed, recErr = resolveFixes(ctx, q, c.repo, c.list.Kind(), owns, changed.closed, r.now)

		return changed, recErr
	case errors.Is(err, github.ErrNotModified):
		return tally{}, touch(ctx, q, c.repo, c.list.Kind(), owns, r.now)
	default:
		return tally{}, nil
	}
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
