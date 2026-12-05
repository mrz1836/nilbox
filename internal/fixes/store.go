package fixes

import (
	"context"
	"database/sql"
	"errors"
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

	Items      []fixlist.Item
	Amendments []fixlist.Amendment
	Listed     string
	ListedAt   time.Time

	SeenMessage string
	ReadAt      time.Time
	Pushed      bool

	CommentID   int64
	CommentURL  string
	CommentedAt time.Time

	Section   Section
	Written   string
	WrittenAt time.Time

	Problem string
	RetryAt time.Time

	LaunchedAt time.Time
	EndedAt    time.Time
	ClosedAt   time.Time
}

// list is the list the pass's agent last showed, with what it added to the description.
func (r record) list() fixlist.List {
	return fixlist.List{Found: r.Listed != listedNone, Items: r.Items, Amendments: r.Amendments}
}

// stopped reports a pass whose section the author removed, or whose markers are damaged:
// the app writes no more.
func (r record) stopped() bool {
	return r.Section == SectionRemoved || r.Section == SectionDamaged
}

// tells reports a pass that may still write to GitHub: one whose launch may tell, still
// followed, and whose section the author kept.
func (r record) tells() bool {
	return r.Tell != TellNever && !r.stopped() && r.ClosedAt.IsZero()
}

// commentSettled reports a pass whose comment is settled: posted, or found to have no
// reply to post it with, which commented_at records without a comment.
func (r record) commentSettled() bool {
	return r.CommentID != 0 || !r.CommentedAt.IsZero()
}

// dueTell returns the telling of r's author due on its own, with nobody's click, how long
// until it is due, and false when none is:
//
//   - the comment, the user's fix-started reply saying they're reviewing the pull request,
//     as the pass starts (commentDue);
//   - the section's first write, once the agent works on a list with something to fix, the
//     sign it started fixing, or its fixes are pushed (sectionDue);
//   - the section's rewrite, once the session stopped working with its fixes pushed, so the
//     description never ticks an issue before its fix is on GitHub.
//
// A write that failed is tried again RetryAfter later, whatever the session does, never
// after a refusal (a click tries that again), and the section is rewritten at most once
// every WriteEvery.
func (r record) dueTell(working bool, now time.Time) (Telling, time.Duration, bool) {
	if !r.tells() || (r.Problem != "" && r.RetryAt.IsZero()) {
		return Telling{}, 0, false
	}

	retrying := r.Problem != ""
	t := Telling{Comment: r.commentDue(retrying)}
	t.Section, t.Append = r.sectionDue(working, retrying, t.Comment)

	if !t.Comment && t.Section == "" {
		return Telling{}, 0, false
	}

	wait := r.RetryAt.Sub(now)
	if t.Section != "" && !t.Append {
		wait = max(wait, r.WrittenAt.Add(WriteEvery).Sub(now))
	}

	return t, max(wait, 0), true
}

// commentDue reports whether r's comment is due on its own: not settled, for a pass the
// launch told (TellAuto) while its session runs, so the author hears as the review starts
// and never after it, or after a try that failed.
func (r record) commentDue(retrying bool) bool {
	return !r.commentSettled() && (retrying || (r.Tell == TellAuto && r.EndedAt.IsZero()))
}

// sectionDue returns the section r's author is to see on its own, and whether it is the
// pass's first write (appending), or "" for none: nothing until the agent listed something
// to fix or to add to the description (fixlist.List.Writes); then the first write
// (firstWriteDue); then a rewrite, once the session stopped with its fixes on GitHub, or
// after a try that failed, when the section would change. commenting reports a telling that
// posts the comment too.
func (r record) sectionDue(working, retrying, commenting bool) (string, bool) {
	list := r.list()
	if !list.Writes() {
		return "", false
	}

	section := fixlist.RenderSection(list, r.Pushed)

	if r.Section == SectionNone && r.firstWriteDue(working, retrying, commenting) {
		return section, true
	}

	if r.Section == SectionWritten && section != r.Written && (retrying || (!working && r.onGitHub())) {
		return section, false
	}

	return "", false
}

// onGitHub reports a pass whose fixes are on GitHub: pushed, or none to push, as for a list
// that only adds to the description, which a push has nothing to do with.
func (r record) onGitHub() bool {
	return r.Pushed || !r.list().ToFix()
}

// firstWriteDue reports whether the section's first write is due on its own: once the
// comment settled, or goes with it (commenting), which a pass the user never asked to tell
// waits on, while the agent works on its list, once its fixes are on GitHub (onGitHub),
// however late the app saw the list, as for an agent that fixed, pushed, and stopped between
// two looks, or after a try that failed. A list the agent stopped at without pushing, as to
// ask the user something, waits for a click.
func (r record) firstWriteDue(working, retrying, commenting bool) bool {
	return (r.commentSettled() || commenting) && (working || r.onGitHub() || retrying)
}

// clicked returns what a click on Tell the author, or on Retry, tells r's author now: the
// comment, unless it settled, and the section, once the agent listed something to fix or to
// add to the description, unless the description holds it as it would be. It may be empty,
// nothing left to write.
func (r record) clicked() Telling {
	t := Telling{Comment: !r.commentSettled()}

	if !r.list().Writes() {
		return t
	}

	if section := fixlist.RenderSection(r.list(), r.Pushed); r.Section == SectionNone || section != r.Written {
		t.Section, t.Append = section, r.Section == SectionNone
	}

	return t
}

// pass is r as the window shows it.
func (r record) pass() Pass {
	list := r.list()
	fixed, total, forAuthor := list.Counts()

	p := Pass{
		SessionID: r.SessionID, FollowID: r.FollowID, ItemID: r.ItemID, Repo: r.Repo.String(), Number: r.Number,
		Items: textutil.NonNil(r.Items), Amendments: textutil.NonNil(r.Amendments), Fixed: fixed, Total: total,
		ForAuthor: forAuthor,
		Listed:    list.Found, Nothing: list.Nothing(), Verdict: list.Verdict(), Pushed: r.Pushed, Text: list.Text(),
		Tell: r.Tell, Notice: r.notice(), CanTell: r.canTell(), Click: r.click(), Open: r.ClosedAt.IsZero(),
		LaunchedAt: clock.Format(r.LaunchedAt), EndedAt: clock.Format(r.EndedAt),
	}

	if r.EndedAt.IsZero() {
		p.EndedAt = ""
	}

	return p
}

// click is what a click telling r's author writes now (clicked), as the window says it.
func (r record) click() Click {
	t := r.clicked()
	c := Click{Comment: t.Comment}

	switch {
	case t.Section == "":
		c.Section = SectionWriteNone
	case t.Append:
		c.Section = SectionWriteAdd
	default:
		c.Section = SectionWriteUpdate
	}

	return c
}

// notice is what the author has been told.
func (r record) notice() Notice {
	n := Notice{CommentURL: r.CommentURL, InBody: r.Section == SectionWritten, Problem: r.Problem}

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
	return r.CommentID != 0 || r.Section == SectionWritten
}

// canTell reports a pass a click may tell the author of now: one that may still tell,
// whose last write failed, whose comment hasn't settled, or whose agent listed something to
// fix, or to add to the description, that the description doesn't show yet.
func (r record) canTell() bool {
	return r.tells() && (r.Problem != "" || !r.commentSettled() || (r.list().Writes() && r.Section == SectionNone))
}

// applied returns r with what a telling left (o): the comment GitHub posted, or that there
// was no reply to post it with, what became of the section, and the problem, with when it is
// tried again (see Store.told).
func (r record) applied(o outcome) record {
	switch {
	case o.told.CommentID != 0:
		r.CommentID, r.CommentURL, r.CommentedAt = o.told.CommentID, o.told.CommentURL, o.told.CommentedAt
	case o.told.NoReply:
		r.CommentedAt = o.at
	}

	if o.told.Section != SectionNone {
		r.Section = o.told.Section
	}

	if o.told.Section == SectionWritten {
		r.Written, r.WrittenAt = o.written, o.at
	}

	r.Problem, r.RetryAt = o.problem, o.retryAt

	return r
}

// outcome is what one telling of a pass left, as the store records it.
type outcome struct {
	// told is what GitHub made of it, and at when it was made.
	told Told
	at   time.Time

	// written is the section as the telling wrote it, when it did (told.Section).
	written string

	// problem says why it failed, "" when it didn't, and retryAt when the app tries it
	// again on its own, zero for only on a click.
	problem string
	retryAt time.Time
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

// get returns the pass whose launch started the session with id, or ErrNotFound.
func (s *Store) get(ctx context.Context, id string) (record, error) {
	row, err := s.q.GetPass(ctx, id)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return record{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	case err != nil:
		return record{}, fmt.Errorf("read the fix pass: %w", err)
	}

	return fromRow(row)
}

// told records what a telling of the pass id, which stood as was before it, left (see
// record.applied), in one transaction.
func (s *Store) told(ctx context.Context, id string, was record, o outcome) error {
	after := was.applied(o)

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		if err := setTold(ctx, q, id, after, o.told); err != nil {
			return err
		}

		return q.SetProblem(ctx, queries.SetProblemParams{
			Problem: after.Problem, RetryAt: timeOrNil(after.RetryAt), SessionID: id,
		})
	})
	if err != nil {
		return fmt.Errorf("record the telling of the fix pass's author: %w", err)
	}

	return nil
}

// setTold stores, with q, the comment GitHub posted for the pass id, or that it had none to
// post, and what became of its section, as told reports them, from after, the pass with
// them.
func setTold(ctx context.Context, q *queries.Queries, id string, after record, told Told) error {
	if told.CommentID != 0 || told.NoReply {
		err := q.SetCommented(ctx, queries.SetCommentedParams{
			CommentID: after.CommentID, CommentURL: after.CommentURL, CommentedAt: timeOrNil(after.CommentedAt), SessionID: id,
		})
		if err != nil {
			return err
		}
	}

	if told.Section == SectionNone {
		return nil
	}

	return q.SetSection(ctx, queries.SetSectionParams{
		Section: string(after.Section), Written: after.Written, WrittenAt: timeOrNil(after.WrittenAt), SessionID: id,
	})
}

// timeOrNil is t in UTC for a nullable column, nil for the zero time.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return new(t.UTC())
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

	amendments, err := store.EncodeJSON(textutil.NonNil(list.Amendments))
	if err != nil {
		return fmt.Errorf("store what the fix list adds to the description: %w", err)
	}

	listed := listedItems
	if list.Nothing() {
		listed = listedNothing
	}

	return s.wrap("store the fix list", s.q.SetList(ctx, queries.SetListParams{
		ListItems: items, Amendments: amendments, Listed: listed, ListedAt: new(at.UTC()), SeenMessage: seen,
		ReadAt: new(at.UTC()), SessionID: id,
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

// decodeAmendments reads a pass's stored lines to add to the description: each a
// fixlist.Amendment, or, as a build from before a line could be nested stored them, a
// plain string, which reads as a line of its own.
func decodeAmendments(raw string) ([]fixlist.Amendment, error) {
	amendments, err := store.DecodeJSON[[]fixlist.Amendment](raw)
	if err == nil {
		return amendments, nil
	}

	lines, plainErr := store.DecodeJSON[[]string](raw)
	if plainErr != nil {
		return nil, err
	}

	amendments = make([]fixlist.Amendment, 0, len(lines))
	for _, line := range lines {
		amendments = append(amendments, fixlist.Amendment{Text: line})
	}

	return amendments, nil
}

// fromRow converts one stored pass.
func fromRow(row queries.FixPass) (record, error) {
	items, err := store.DecodeJSON[[]fixlist.Item](row.ListItems)
	if err != nil {
		return record{}, fmt.Errorf("fix pass %s: its list: %w", row.SessionID, err)
	}

	amendments, err := decodeAmendments(row.Amendments)
	if err != nil {
		return record{}, fmt.Errorf("fix pass %s: what it adds to the description: %w", row.SessionID, err)
	}

	return record{
		SessionID: row.SessionID, FollowID: row.FollowID, ItemID: row.ItemID,
		Repo: repo.Name{Owner: row.Owner, Repo: row.Name}, Number: int(row.Number), Tell: Tell(row.Tell),
		LaunchHead: row.LaunchHead, Worktree: row.Worktree, Items: textutil.NonNil(items),
		Amendments: textutil.NonNil(amendments), Listed: row.Listed,
		ListedAt: store.Deref(row.ListedAt), SeenMessage: row.SeenMessage, ReadAt: store.Deref(row.ReadAt),
		Pushed: row.Pushed, CommentID: row.CommentID, CommentURL: row.CommentURL,
		CommentedAt: store.Deref(row.CommentedAt), Section: Section(row.Section), Written: row.Written,
		WrittenAt: store.Deref(row.WrittenAt), Problem: row.Problem, RetryAt: store.Deref(row.RetryAt),
		LaunchedAt: row.LaunchedAt, EndedAt: store.Deref(row.EndedAt), ClosedAt: store.Deref(row.ClosedAt),
	}, nil
}
