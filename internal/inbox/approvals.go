package inbox

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/item"
)

// The workflow runs the user approved. GitHub holds a fork's workflow runs until a
// maintainer approves them, and while they wait, the card says so and the checks follower
// leaves the pull request alone, since nothing starts them. Approving them from the review
// sheet (Acted.RunsApproved) starts them, but GitHub creates their checks only some
// seconds later, longer while its queue is busy, so a read in between finds the head
// commit with no checks at all, often still holding a run of a workflow the user ignores,
// which the sheet never approves. The card read "No checks" then, and nothing read it again
// before the whole refresh: the follower reads a pull request with no checks only while
// nothing at all is held, and only within followUnchecked of its last activity on GitHub,
// which an approval doesn't move.
//
// So the Actor notes each approval GitHub took (approvedRuns.add), and for followUnchecked
// after it the pull request is treated as one whose checks are running: the follower reads
// it every round, whatever its checks and the runs still held, and every snapshot shows its
// card's checks running while its head commit, the one approved, has none yet
// (approvedRuns.mark). Once a read finds the checks, the card shows them as they are, and
// the follower follows them as it follows any. The note is run state, as a merge's follow
// is, never stored: the follower's round that finds one over lets go of it and tells the
// window, so a card whose checks never came shows none again.

// runsApproval is one approval of a pull request's held runs: the head commit they were
// held on, "" when the action did not say, and when GitHub took it.
type runsApproval struct {
	head string
	at   time.Time
}

// on reports whether the approval still holds at now: less than followUnchecked after it.
func (n runsApproval) on(now time.Time) bool {
	return now.Before(n.at.Add(followUnchecked))
}

// approvedRuns holds the approvals of held workflow runs, by item ID, until each is over.
// Its zero value holds none. It is safe for concurrent use.
type approvedRuns struct {
	mu    sync.Mutex
	notes map[int64]runsApproval
}

// add keeps an approval of the held runs of the pull request with id on head, at at, over
// any earlier one, and lets go of those over by then.
func (a *approvedRuns) add(id int64, head string, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.expire(at)

	if a.notes == nil {
		a.notes = make(map[int64]runsApproval)
	}

	a.notes[id] = runsApproval{head: head, at: at}
}

// follow returns the IDs of the pull requests whose approval still holds at now, in order,
// for the follower to read, and lets go of the rest, reporting whether it let go of any.
func (a *approvedRuns) follow(now time.Time) ([]int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	over := a.expire(now)

	return slices.Sorted(maps.Keys(a.notes)), over
}

// expire lets go of the approvals over at now, and reports whether there were any. The
// caller holds a.mu.
func (a *approvedRuns) expire(now time.Time) bool {
	over := false

	for id, n := range a.notes {
		if !n.on(now) {
			delete(a.notes, id)

			over = true
		}
	}

	return over
}

// mark shows the checks running on each card of lists, a snapshot's, whose pull request's
// approval holds at now and whose head commit, the one approved, has no checks yet
// (starting). A list's items are the kept snapshot's, so one it marks an item of is copied
// first, and so is the item's details. With no approval noted, as almost always, it costs
// only the lock.
func (a *approvedRuns) mark(now time.Time, lists ...*List) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.notes) == 0 {
		return
	}

	for _, l := range lists {
		a.markList(now, l)
	}
}

// markList is mark for one list. The caller holds a.mu.
func (a *approvedRuns) markList(now time.Time, l *List) {
	copied := false

	for i, it := range l.Items {
		if !a.starting(now, it) {
			continue
		}

		if !copied {
			l.Items, copied = slices.Clone(l.Items), true
		}

		d := *it.Details
		d.Checks.State = github.RollupPending
		l.Items[i].Details = &d
	}
}

// starting reports a pull request whose approval holds at now, whose head commit is the
// one approved (either unknown counts as the same), and which has no checks yet: neither a
// state nor any check counted, the runs still held aside. The caller holds a.mu.
func (a *approvedRuns) starting(now time.Time, it Item) bool {
	n, ok := a.notes[it.ID]
	if !ok || !n.on(now) || it.Kind != item.KindPR || it.Details == nil {
		return false
	}

	head, c := it.Details.HeadOID, it.Details.Checks
	same := n.head == "" || head == "" || strings.EqualFold(n.head, head)

	return same && c.State == "" && c.Passed+c.Failed+c.Pending+c.Skipped == 0
}
