package fixes

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/fixes/internal/queries"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// What a pass's agent last showed (record.listed).
const (
	listedNone    = ""
	listedItems   = "items"
	listedNothing = "nothing"
)

// What the app knows of its section in a pull request's description (record.section).
const (
	sectionNone    = ""
	sectionWritten = "written"
	sectionRemoved = "removed"
	sectionDamaged = "damaged"
)

// record is one pass as the store holds it.
type record struct {
	SessionID string
	FollowID  string
	ItemID    int64
	Repo      repo.Name
	Number    int
	Tell      Tell

	LaunchHead string
	Worktree   string

	Items    []fixlist.Item
	Listed   string
	ListedAt time.Time

	SeenMessage string
	ReadAt      time.Time
	Pushed      bool

	CommentID   int64
	CommentURL  string
	CommentedAt time.Time

	Section   string
	Written   string
	WrittenAt time.Time

	Problem   string
	ProblemAt time.Time

	LaunchedAt time.Time
	EndedAt    time.Time
	ClosedAt   time.Time
}

// list is the list the pass's agent last showed.
func (r record) list() fixlist.List {
	return fixlist.List{Found: r.Listed != listedNone, Items: r.Items}
}

// stopped reports a pass whose section the author removed, or whose markers are damaged:
// the app writes no more.
func (r record) stopped() bool {
	return r.Section == sectionRemoved || r.Section == sectionDamaged
}

// pass is r as the window shows it.
func (r record) pass() Pass {
	list := r.list()
	fixed, total, forAuthor := list.Counts()

	p := Pass{
		SessionID: r.SessionID, FollowID: r.FollowID, ItemID: r.ItemID, Repo: r.Repo.String(), Number: r.Number,
		Items: textutil.NonNil(r.Items), Fixed: fixed, Total: total, ForAuthor: forAuthor,
		Listed: list.Found, Nothing: list.Nothing(), Pushed: r.Pushed, Text: list.Text(),
		Notice: r.notice(), CanTell: r.canTell(), Open: r.ClosedAt.IsZero(),
		LaunchedAt: clock.Format(r.LaunchedAt), EndedAt: clock.Format(r.EndedAt),
	}

	if r.EndedAt.IsZero() {
		p.EndedAt = ""
	}

	return p
}

// notice is what the author has been told.
func (r record) notice() Notice {
	n := Notice{CommentURL: r.CommentURL, InBody: r.Section == sectionWritten, Problem: r.Problem}

	switch {
	case r.stopped():
		n.State = NoticeStopped
	case r.told():
		n.State = NoticeTold
	}

	return n
}

// told reports a pass whose author the app told: its comment is posted, or its section is
// in the description.
func (r record) told() bool {
	return r.CommentID != 0 || r.Section == sectionWritten
}

// canTell reports a pass a click may tell the author of now: one that may tell, whose
// agent listed something to fix, not told yet, and still followed.
func (r record) canTell() bool {
	return r.Tell != TellNever && r.list().ToFix() && !r.told() && !r.stopped() && r.ClosedAt.IsZero()
}

// Store reads and writes the fix passes, the fix_passes table this package owns.
type Store struct {
	db *sql.DB
	q  *queries.Queries
}

// NewStore returns a Store over the pool db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, q: queries.New(db)}
}

// insert records a pass its launch just started at started.At, and stops following the
// other passes on its pull request, in one transaction: the newest is the one its card shows.
func (s *Store) insert(ctx context.Context, started Started) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if err := q.CloseOtherPasses(ctx, queries.CloseOtherPassesParams{
			ClosedAt: new(started.At.UTC()), ItemID: started.ItemID, SessionID: started.SessionID,
		}); err != nil {
			return err
		}

		return q.InsertPass(ctx, queries.InsertPassParams{
			SessionID: started.SessionID, FollowID: started.SessionID, ItemID: started.ItemID,
			Owner: started.Repo.Owner, Name: started.Repo.Repo, Number: int64(started.Number),
			Tell: string(started.tell()), LaunchHead: started.Head, Worktree: started.Dir, LaunchedAt: started.At.UTC(),
		})
	})
	if err != nil {
		return fmt.Errorf("record the fix pass: %w", err)
	}

	return nil
}

// open returns every pass the app still follows, oldest first.
func (s *Store) open(ctx context.Context) ([]record, error) {
	rows, err := s.q.ListOpenPasses(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fix passes: %w", err)
	}

	return fromRows(rows)
}

// recent returns every pass the app still follows and every other launched since, newest
// first.
func (s *Store) recent(ctx context.Context, since time.Time) ([]record, error) {
	rows, err := s.q.ListRecentPasses(ctx, since.UTC())
	if err != nil {
		return nil, fmt.Errorf("read the fix passes: %w", err)
	}

	return fromRows(rows)
}

// follow follows the pass id through the session follow from now on.
func (s *Store) follow(ctx context.Context, id, follow string) error {
	return s.wrap("follow the fix pass", s.q.SetFollow(ctx, queries.SetFollowParams{FollowID: follow, SessionID: id}))
}

// setList stores the list the pass id's agent last showed, read at at from the message whose
// start is seen.
func (s *Store) setList(ctx context.Context, id string, list fixlist.List, seen string, at time.Time) error {
	items, err := store.EncodeJSON(textutil.NonNil(list.Items))
	if err != nil {
		return fmt.Errorf("store the fix list: %w", err)
	}

	listed := listedItems
	if list.Nothing() {
		listed = listedNothing
	}

	return s.wrap("store the fix list", s.q.SetList(ctx, queries.SetListParams{
		ListItems: items, Listed: listed, ListedAt: new(at.UTC()), SeenMessage: seen, ReadAt: new(at.UTC()), SessionID: id,
	}))
}

// setRead records that the pass id's session's last message, whose start is seen, was read
// at at, though it changed nothing.
func (s *Store) setRead(ctx context.Context, id, seen string, at time.Time) error {
	return s.wrap("store the fix pass's read", s.q.SetRead(ctx, queries.SetReadParams{
		SeenMessage: seen, ReadAt: new(at.UTC()), SessionID: id,
	}))
}

// setPushed records whether every commit the pass id's agent made is on GitHub.
func (s *Store) setPushed(ctx context.Context, id string, pushed bool) error {
	return s.wrap("store whether the fixes are pushed", s.q.SetPushed(ctx, queries.SetPushedParams{
		Pushed: pushed, SessionID: id,
	}))
}

// end records that the session the pass id is followed through ended at at, once.
func (s *Store) end(ctx context.Context, id string, at time.Time) error {
	return s.wrap("end the fix pass", s.q.EndPass(ctx, queries.EndPassParams{EndedAt: new(at.UTC()), SessionID: id}))
}

// close stops following the pass id, at at.
func (s *Store) close(ctx context.Context, id string, at time.Time) error {
	return s.wrap("close the fix pass", s.q.ClosePass(ctx, queries.ClosePassParams{ClosedAt: new(at.UTC()), SessionID: id}))
}

// prune forgets, as of now, the passes closed more than KeepClosed ago, and each item's
// closed passes past its newest KeepPerItem. It returns how many it forgot.
func (s *Store) prune(ctx context.Context, now time.Time) (int64, error) {
	var forgot int64

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		old, err := q.PruneClosedBefore(ctx, new(now.Add(-KeepClosed).UTC()))
		if err != nil {
			return err
		}

		excess, err := q.PruneItemExcess(ctx, KeepPerItem)
		forgot = old + excess

		return err
	})
	if err != nil {
		return 0, fmt.Errorf("forget old fix passes: %w", err)
	}

	return forgot, nil
}

// wrap says what failed, for an error of a write.
func (s *Store) wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}

	return nil
}

// fromRows converts the rows a query read, never to a nil list.
func fromRows(rows []queries.FixPass) ([]record, error) {
	return store.ConvertRows(rows, fromRow)
}

// fromRow converts one stored pass.
func fromRow(row queries.FixPass) (record, error) {
	items, err := store.DecodeJSON[[]fixlist.Item](row.ListItems)
	if err != nil {
		return record{}, fmt.Errorf("fix pass %s: its list: %w", row.SessionID, err)
	}

	return record{
		SessionID: row.SessionID, FollowID: row.FollowID, ItemID: row.ItemID,
		Repo: repo.Name{Owner: row.Owner, Repo: row.Name}, Number: int(row.Number), Tell: Tell(row.Tell),
		LaunchHead: row.LaunchHead, Worktree: row.Worktree, Items: textutil.NonNil(items), Listed: row.Listed,
		ListedAt: store.Deref(row.ListedAt), SeenMessage: row.SeenMessage, ReadAt: store.Deref(row.ReadAt),
		Pushed: row.Pushed, CommentID: row.CommentID, CommentURL: row.CommentURL,
		CommentedAt: store.Deref(row.CommentedAt), Section: row.Section, Written: row.Written,
		WrittenAt: store.Deref(row.WrittenAt), Problem: row.Problem, ProblemAt: store.Deref(row.ProblemAt),
		LaunchedAt: row.LaunchedAt, EndedAt: store.Deref(row.EndedAt), ClosedAt: store.Deref(row.ClosedAt),
	}, nil
}
