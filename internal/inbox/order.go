package inbox

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
)

// The inbox fetches from GitHub without holding a lock, so a whole refresh, an item's
// own refresh, and a check of an item's files can all be fetching at once. What they
// store is ordered by when each fetch started, not by when it finished, so data is never
// replaced by data that GitHub sent earlier:
//
//   - Every fetch takes the next number of one sequence as it starts.
//   - Stores are serialized by writeOrder.mu, which is held only to write.
//   - A whole refresh that finishes after an item's own refresh or file check that
//     started later applies that item write again, on top of its own, in its own
//     transaction. So a pull request merged and refreshed on its own while a slower
//     refresh was fetching stays out of the lists, as if the two had run one after the
//     other. The refresh does not store its own, older, details and file check of an
//     item whose own refresh it applies again.
//   - An item's own refresh or file check that finishes after a whole refresh that
//     started later, and stored that item (or checked its files), stores nothing: the
//     refresh's data is the newer. Each item keeps the number of the last refresh that
//     stored it and the last that checked its files, which may be an earlier one when no
//     check was due since.
//   - A merge the user made from the review sheet unlists its item as an item write of its
//     own, numbered after GitHub answered the merge. It costs no request, a whole refresh
//     still fetching applies it again, and one that started later sees the pull request
//     merged and drops it (see dropClosed), so nothing ever supersedes it.
//   - So does the user's change of a draft (draft), and the activity GitHub stamped an
//     action with (active), which moves the item's last activity on, never back: neither is
//     superseded, a whole refresh still fetching applies it again, and an item's own
//     refresh that started before it stores nothing, as if it had been superseded (stated).
//   - Two pieces of work on one item never overlap at all: itemLocks runs them one at a
//     time.
//   - A watch pass, a routine's test, and another service's read of items' states
//     (Store.NoteStates) store outside an item write, so each records, for every item whose
//     card or state it stored, the number its fetch took (writeOrder.stated). An item's own
//     refresh that started before and finishes after stores nothing, as if a whole refresh
//     had superseded it, and a whole refresh still fetching that started before applies
//     their states again on top of its own (a stateWrite each), as it applies an item's
//     own refresh. A merge is final besides: no write puts a merged item's state back.
//
// A refresh writes the triage columns only to end snoozes (see wakeSnoozed), comparing
// each running snooze's baseline with the details stored, inside its own transaction, so
// it sees the triage stored before it. Since it leaves the details of an item a newer
// write stored as they are, a snooze set after that write is compared with the details
// it was set against, never with the refresh's older ones.

// writeOrder keeps the stores of what GitHub said in the order their fetches started.
type writeOrder struct {
	// mu is held for each store of what GitHub said, and guards the fields below.
	mu sync.Mutex

	// next is the number the last fetch took.
	next uint64

	// refresh is the whole refresh fetching now, or nil.
	refresh *refreshInFlight

	// refreshed holds, for each item the last whole refresh listed, the number of the
	// last whole refresh that stored it, and checked the number of the last whole refresh
	// that stored its file check. Items no longer listed are dropped, so both stay as
	// small as the inbox.
	refreshed map[int64]uint64
	checked   map[int64]uint64

	// stated holds, for each item a watch pass, a routine's test, or another service's
	// read of its state stored outside an item write, the number that fetch took: an
	// item's own refresh numbered before it is superseded. lastRefresh is the number of the
	// last whole refresh stored; each one drops the entries no later than the one before
	// it, so stated stays as small as what was stored lately.
	stated      map[int64]uint64
	lastRefresh uint64
}

// noteStated records that the fetch numbered seq stored the card or the state of each
// item of ids, outside an item write. The caller holds mu.
func (o *writeOrder) noteStated(ids []int64, seq uint64) {
	if len(ids) == 0 {
		return
	}

	if o.stated == nil {
		o.stated = make(map[int64]uint64, len(ids))
	}

	for _, id := range ids {
		o.stated[id] = max(o.stated[id], seq)
	}
}

// replayStates hands a whole refresh still fetching, that started before the fetch
// numbered seq, the states that fetch stored, to apply again on top of its own. The
// caller holds mu.
func (o *writeOrder) replayStates(seq uint64, states []stateWrite) {
	r := o.refresh
	if r == nil || seq <= r.seq {
		return
	}

	for _, st := range states {
		r.replays = append(r.replays, itemWrite{id: st.id, seq: seq, noted: &st})
	}
}

// refreshInFlight is a whole refresh between the start of its fetch and its store: its
// number, and the item writes stored meanwhile by fetches that started after it, in the
// order they were stored.
type refreshInFlight struct {
	seq     uint64
	replays []itemWrite
}

// supersedes reports whether a fetch that started after w already stored what w would:
// the item's card for an item's own refresh, which a whole refresh, a watch pass, a
// routine's test, or another service's read of its state supersedes (stated); its file
// check for a file check. A merge's unlisting, the user's change of a draft, and an
// action's activity are never superseded. The caller holds mu.
func (o *writeOrder) supersedes(w itemWrite) bool {
	switch {
	case w.unlist, w.draft != nil, w.active != nil:
		return false
	case w.update != nil:
		return o.refreshed[w.id] > w.seq || o.stated[w.id] > w.seq
	default:
		return o.checked[w.id] > w.seq
	}
}

// stateWrite is an item's state, and when it closed, as a read outside an item write
// stored it: what a whole refresh still fetching applies again (replayStates).
type stateWrite struct {
	id       int64
	state    string
	closedAt time.Time
}

// itemWrite is what one item's own refresh, a check of its files, a merge, a state a read
// stored outside an item write, the user's change of a draft, or an action's activity
// stores: exactly one of update, files, unlist, noted, draft, and active is set.
type itemWrite struct {
	// id is the item's id, and seq the number its fetch took.
	id  int64
	seq uint64

	// update is what the item's own refresh read.
	update *itemUpdate

	// files is a file check's outcome.
	files *filesRow

	// unlist takes the item out of every list, after a merge or a close, and state is the
	// state that left it in (StateMerged or StateClosed), "" when it didn't say.
	unlist bool
	state  string

	// noted is a state a read stored outside an item write, applied again by a whole
	// refresh only.
	noted *stateWrite

	// draft is what the user's own change of the pull request's draft left it: a draft, or
	// one marked ready for review.
	draft *bool

	// active is the item's last activity on GitHub after an action, as GitHub stamped the
	// newest change the action made there, which the item's activity moves on to, never
	// back (NoteActivity).
	active *time.Time
}

// itemUpdate is what an item's own refresh read: the account the item is stored for, by
// id and login, GitHub's answer, and the outcome of the file check it ran, if one was due.
// The login tells whether GitHub still asks that account to review a pull request (see
// answeredReview) and whether the item is still assigned to it (see unassigned); with none,
// the item stays in the lists it is in. viewer is the account
// the token it was read with belongs to, as the inbox last learned it ("" when it doesn't
// know), which says whether the verdict the answer calls the viewer's is the login's (see
// readsVerdict).
type itemUpdate struct {
	accountID int64
	login     string
	viewer    string
	update    *github.ItemUpdate
	files     map[string]fileCheck
}

// applied is what storing an item write did that its caller tells: whether it stored the
// write at all, whether it took the item out of the lists, and the user's verdict on a pull
// request it found newly submitted, to tell as the user's review (see noteReadVerdict).
type applied struct {
	stored   bool
	unlisted bool
	reviewed *github.Verdict
}

// startFetch numbers a fetch for one item as it starts.
func (s *Service) startFetch() uint64 {
	s.order.mu.Lock()
	defer s.order.mu.Unlock()

	s.order.next++

	return s.order.next
}

// startRefresh numbers a whole refresh's fetch as it starts and marks it in flight.
func (s *Service) startRefresh() uint64 {
	s.order.mu.Lock()
	defer s.order.mu.Unlock()

	s.order.next++
	s.order.refresh = &refreshInFlight{seq: s.order.next}

	return s.order.next
}

// endRefresh marks the refresh with seq as no longer in flight, if it still is.
func (s *Service) endRefresh(seq uint64) {
	s.order.mu.Lock()
	defer s.order.mu.Unlock()

	if r := s.order.refresh; r != nil && r.seq == seq {
		s.order.refresh = nil
	}
}

// takeReplays returns the item writes the refresh with seq must apply again, and marks it
// no longer in flight. The caller holds order.mu.
func (s *Service) takeReplays(seq uint64) []itemWrite {
	r := s.order.refresh
	if r == nil || r.seq != seq {
		return nil
	}

	s.order.refresh = nil

	return r.replays
}

// storeItemWrite stores w in one transaction, unless a whole refresh that started later
// already stored newer data about the item. It reports whether it stored w.
func (s *Service) storeItemWrite(ctx context.Context, w itemWrite) (bool, error) {
	did, err := s.storeItem(ctx, w)

	return did.stored, err
}

// storeItem is storeItemWrite, reporting what the write did for its caller to tell.
func (s *Service) storeItem(ctx context.Context, w itemWrite) (applied, error) {
	s.order.mu.Lock()
	defer s.order.mu.Unlock()

	if s.order.supersedes(w) {
		return applied{}, nil
	}

	var did applied

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error

		did, err = s.applyItemWrite(ctx, tx, w, true)

		return err
	})
	if err != nil {
		return applied{}, err
	}

	if r := s.order.refresh; r != nil && w.seq > r.seq {
		r.replays = append(r.replays, w)
	}

	if w.draft != nil || w.active != nil {
		// An item's own refresh that started before the change would store the draft, or the
		// item's activity, as it was.
		s.order.noteStated([]int64{w.id}, w.seq)
	}

	did.stored = true

	return did, nil
}

// applyItemWrite writes w in tx and reports what it did: whether it took the item out of
// the lists, and the user's verdict it found newly submitted. The first time, an item's
// own refresh records the GraphQL budget its query left, and keeps a newly submitted
// verdict to tell; a replay does neither again, though it stores the verdict again over
// what the refresh it follows stored.
func (s *Service) applyItemWrite(ctx context.Context, tx *sql.Tx, w itemWrite, first bool) (applied, error) {
	if w.update == nil {
		return s.applyChange(ctx, tx, w)
	}

	u, it := w.update, w.update.update.Item
	wr := s.newWriter(tx)
	wr.accountID, wr.login, wr.files = u.accountID, u.login, u.files
	wr.details = map[string]github.ItemDetails{it.NodeID: u.update.Details}
	wr.verdict, wr.tellVerdict = u.readsVerdict(), first

	if first {
		if err := wr.saveGraphQLRate(ctx, u.update.RateLimit); err != nil {
			return applied{}, err
		}
	}

	if !u.update.Found || it.Closed() || it.Repo.IsArchived {
		err := wr.unlistRead(ctx, w.id, u.update)

		return applied{unlisted: true, reviewed: wr.reviewed}, err
	}

	err := wr.rewrite(ctx, w.id, it)

	return applied{reviewed: wr.reviewed}, err
}

// applyChange writes in tx an item write that carries no read of the item, which is
// exactly one of: a merge's or a close's unlisting, a file check, a state a read stored
// outside an item write, the user's change of a draft, and an action's activity.
func (s *Service) applyChange(ctx context.Context, tx *sql.Tx, w itemWrite) (applied, error) {
	q := s.q.WithTx(tx)

	switch {
	case w.unlist:
		return applied{unlisted: true}, s.newWriter(tx).unlistActed(ctx, w.id, w.state)
	case w.files != nil:
		return applied{}, upsertFiles(ctx, q, *w.files)
	case w.noted != nil:
		return applied{}, setItemState(ctx, q, *w.noted)
	case w.draft != nil:
		return applied{}, q.SetDraft(ctx, queries.SetDraftParams{IsDraft: *w.draft, ID: w.id})
	default:
		return applied{}, q.NoteActivity(ctx, queries.NoteActivityParams{ItemUpdatedAt: *w.active, ID: w.id})
	}
}

// replay applies again, in tx, the item writes stored while a refresh was fetching, and
// returns the items they took out of the lists. What they found to tell was told when
// they were first stored.
func (s *Service) replay(ctx context.Context, tx *sql.Tx, writes []itemWrite) (map[int64]bool, error) {
	unlisted := make(map[int64]bool)

	for _, w := range writes {
		did, err := s.applyItemWrite(ctx, tx, w, false)
		if err != nil {
			return nil, err
		}

		if did.unlisted {
			unlisted[w.id] = true
		}
	}

	return unlisted, nil
}

// rewritten returns the items whose own refresh is among writes: a refresh applying them
// again leaves those items' details and file check as that newer refresh stored them.
func rewritten(writes []itemWrite) map[int64]bool {
	ids := make(map[int64]bool)

	for _, w := range writes {
		if w.update != nil {
			ids[w.id] = true
		}
	}

	return ids
}

// storedBy records what the whole refresh with seq stored, through its writer: every
// item it listed, and the items whose file check it stored. An item still listed keeps
// the number of the refresh that checked its files last, however long ago; an item no
// longer listed is forgotten. The caller holds order.mu.
func (s *Service) storedBy(seq uint64, w *writer) {
	refreshed := make(map[int64]uint64, len(w.saved))
	checked := make(map[int64]uint64, len(w.saved))

	for _, saved := range w.saved {
		refreshed[saved.id] = seq

		if at, ok := s.order.checked[saved.id]; ok {
			checked[saved.id] = at
		}
	}

	for id := range w.checked {
		checked[id] = seq
	}

	s.order.refreshed, s.order.checked = refreshed, checked

	// An item's own refresh still fetching that started before the refresh before this one
	// is long gone, so what supersedes it is forgotten.
	for id, at := range s.order.stated {
		if at <= s.order.lastRefresh {
			delete(s.order.stated, id)
		}
	}

	s.order.lastRefresh = seq
}

// setItemState stores a state a read stored outside an item write again, as a whole
// refresh applies it on top of its own (see replayStates).
func setItemState(ctx context.Context, q *queries.Queries, st stateWrite) error {
	if err := q.SetItemState(ctx, queries.SetItemStateParams{State: st.state, ClosedAt: timeOrNil(st.closedAt), ID: st.id}); err != nil {
		return fmt.Errorf("save the state of item %d: %w", st.id, err)
	}

	return nil
}

// itemLocks holds a lock per item while work on it runs, so an item's own refresh and the
// checks of its files run one at a time, while work on other items goes on. A lock is
// dropped once no one holds it or waits for it.
type itemLocks struct {
	mu    sync.Mutex
	locks map[int64]*itemLock
}

// itemLock is one item's lock: held while its channel is full. users counts its holder
// and its waiters.
type itemLock struct {
	held  chan struct{}
	users int
}

// lock waits for the item's lock, or for ctx to end, and returns what releases it.
func (l *itemLocks) lock(ctx context.Context, id int64) (func(), error) {
	l.mu.Lock()

	if l.locks == nil {
		l.locks = make(map[int64]*itemLock)
	}

	il := l.locks[id]
	if il == nil {
		il = &itemLock{held: make(chan struct{}, 1)}
		l.locks[id] = il
	}

	il.users++
	l.mu.Unlock()

	select {
	case il.held <- struct{}{}:
		return func() {
			<-il.held
			l.leave(id, il)
		}, nil
	case <-ctx.Done():
		l.leave(id, il)

		return nil, ctx.Err()
	}
}

// leave counts one user of the item's lock out, dropping the lock once none is left.
func (l *itemLocks) leave(id int64, il *itemLock) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if il.users--; il.users == 0 {
		delete(l.locks, id)
	}
}
