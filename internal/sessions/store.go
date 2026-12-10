package sessions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/sessions/internal/queries"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// Retention: the sessions the ledger keeps.
const (
	// KeepEnded is how long an ended session is kept.
	KeepEnded = 30 * 24 * time.Hour

	// KeepPerItem is how many sessions of each item are kept, the newest; one still
	// running is always kept.
	KeepPerItem = 20

	// RecentWindow is how far back the window's list reaches for sessions that ended.
	RecentWindow = 7 * 24 * time.Hour

	// maxListed caps the sessions the window's list holds.
	maxListed = 500
)

var (
	// ErrNotFound is returned for a session the ledger does not hold.
	ErrNotFound = errors.New("the session is no longer recorded")

	// ErrInvalidRecord is returned for a session record missing what storing it needs.
	ErrInvalidRecord = errors.New("invalid session record")

	// ErrLive is returned by Forget for a session that has not ended.
	ErrLive = errors.New("the session is still running")
)

// Record is one session as the ledger stores it.
type Record struct {
	// ID is the app's own ID, AgentSessionID the agent's, or "", and ResumedFrom the ID
	// of the session this one resumed, or "".
	ID             string
	AgentSessionID string
	ResumedFrom    string

	// Agent, Profile, and ConfigDir are what it runs with: ConfigDir is the profile's
	// config directory, or "" for the agent's default.
	Agent     agent.ID
	Profile   string
	ConfigDir string

	// Prompt is the nickname of the prompt it was started with, and PromptHead the start
	// of the prompt.
	Prompt     string
	PromptHead string

	// Terminal is the terminal it runs in, and TerminalRef where its tab is there, in the
	// form of a terminal that hosts launches ("" for any other): the host reports it, the
	// launcher records it and hands it back to the host on the folder's next launch, and
	// the window never sees it. This package stores it and reads none of it.
	Terminal    string
	TerminalRef string

	// ItemID, Owner, Name, Kind, Number, Title, and URL are the item. A session a
	// repository's launch started has none (IsRepo): ItemID 0, Kind "", and Number 0, its
	// Title the prompt's name, its URL the repository's page, and its Worktree the one its
	// launch made.
	ItemID int64
	Owner  string
	Name   string
	Kind   item.Kind
	Number int
	Title  string
	URL    string

	// Dir is the absolute folder it runs in; ClonePath and Worktree say whose worktree
	// that is, when it is one.
	Dir       string
	ClonePath string
	Worktree  string

	// WorktreeAction is what the launch did to that worktree, Permission summarizes the
	// permissions it started with, and Notice says what the launch worked around; each is
	// "" when there is nothing to say or it was recorded before they were kept.
	WorktreeAction WorktreeAction
	Permission     string
	Notice         string

	// PID is the agent's process, or 0 while unknown.
	PID int

	// State, Detail, and LastMessage are what it last reported.
	State       State
	Detail      string
	LastMessage string

	// LaunchedAt is when it was launched; LinkedAt when its agent's ID was found, StateAt
	// when it came to its state, and EndedAt when it ended, each zero when not yet.
	LaunchedAt time.Time
	LinkedAt   time.Time
	StateAt    time.Time
	EndedAt    time.Time

	// StartBy is the last moment its launch's script may still start the agent, for a
	// terminal that hosts launches and types the script only once its tab is open, which
	// may be long after LaunchedAt; zero for any other launch. It keeps the session
	// starting that long (Starting), and never shows in the window.
	StartBy time.Time

	// RunID is the script_runs ID of the background run whose session this is, or 0 for a
	// session in the user's terminal. Its state comes from its run (RunState), and the
	// Watcher leaves it alone.
	RunID int64

	// GitHubEvent is the newest thing that came of the item on GitHub while the session
	// ran, as the inbox learned it (Ledger.NoteGitHub), GitHubEventCommit the commit a
	// review was left on, and GitHubEventAt GitHub's time for it; GitHubNone, "", and zero
	// before any.
	GitHubEvent       GitHubEvent
	GitHubEventCommit string
	GitHubEventAt     time.Time
}

// Repo is the item's repository as "owner/name".
func (r Record) Repo() string {
	return repo.Name{Owner: r.Owner, Repo: r.Name}.String()
}

// IsRepo reports a session a repository's launch started, which has no item: no kind, and
// number 0.
func (r Record) IsRepo() bool {
	return r.Kind == "" && r.Number == 0
}

// StartMargin is how long past its script's deadline (Record.StartBy) a session no agent has
// shown yet is still waited for: the script reads the clock as it starts, and its agent
// then takes a moment to show up.
const StartMargin = 20 * time.Second

// Starting reports whether a session no agent has shown yet may still be starting at now,
// as an Observer asks before it takes the session for one that never started: within grace,
// the agent's own allowance, of the launch, or, for a launch whose script a host types late,
// until StartMargin past the script's deadline, whichever ends later. LaunchedAt stays the
// earliest the session's agent can have started.
func (r Record) Starting(now time.Time, grace time.Duration) bool {
	if now.Before(r.LaunchedAt.Add(grace)) {
		return true
	}

	return !r.StartBy.IsZero() && now.Before(r.StartBy.Add(StartMargin))
}

// Session is the record as the window shows it, with home shown as ~. A repository's
// launch's session never offers to be resumed: the launcher resumes a session on its item.
func (r Record) Session(home string) Session {
	return Session{
		ID: r.ID, AgentSessionID: r.AgentSessionID, ResumedFrom: r.ResumedFrom, Agent: r.Agent, Profile: r.Profile,
		Prompt: r.Prompt, Terminal: r.Terminal, ItemID: r.ItemID, Repo: r.Repo(), Kind: r.Kind, Number: r.Number,
		Title: r.Title, URL: r.URL, Dir: paths.Tilde(r.Dir, home), Worktree: r.Worktree,
		WorktreeAction: r.WorktreeAction, Permission: r.Permission, Notice: r.Notice, State: r.State, Detail: r.Detail,
		StateAt: stamp(r.StateAt), LastMessage: r.LastMessage, LaunchedAt: stamp(r.LaunchedAt),
		EndedAt: stamp(r.EndedAt), CanFocus: r.State.Live() && r.PID > 0 && r.RunID == 0 || r.keptTab(),
		CanResume: !r.State.Live() && r.AgentSessionID != "" && !r.IsRepo(), RunID: r.RunID,
		GitHubEvent: r.GitHubEvent, GitHubEventCommit: r.GitHubEventCommit, GitHubEventAt: stamp(r.GitHubEventAt),
	}
}

// keptTab reports a session whose tab a terminal that hosts launches keeps: its launch
// recorded where that tab is (TerminalRef, which only such a terminal's launch has, never a
// background run's), so it can be shown by that while its process can't tell, as just
// launched, and once it has ended, when the tab still holds its last screen.
func (r Record) keptTab() bool {
	return r.TerminalRef != "" && r.RunID == 0
}

// valid reports whether a record holds what storing it needs.
func (r Record) valid() bool {
	return r.ID != "" && agent.Known(r.Agent) && r.Owner != "" && r.Name != "" && r.validSubject() &&
		filepath.IsAbs(r.Dir) && !r.LaunchedAt.IsZero()
}

// validSubject reports a record of an item, a kind and a positive number, or of a
// repository's launch (IsRepo), with no item and the worktree its launch made, as the
// table's checks hold them.
func (r Record) validSubject() bool {
	if r.Kind == "" {
		return r.Number == 0 && r.ItemID == 0 && r.Worktree != ""
	}

	return r.Kind.Valid() && r.Number > 0
}

// stamp is t as RFC 3339, or "" for the zero time.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return clock.Format(t)
}

// Observation is what an Observer saw of one session. A zero field keeps what is
// stored.
type Observation struct {
	// ID is the app's ID of the session observed.
	ID string

	// AgentSessionID is the agent's own ID, once found.
	AgentSessionID string

	// State is what the session is doing, and Detail says more, or is "".
	State  State
	Detail string

	// PID is the agent's process, once found.
	PID int

	// LastMessage is what the agent last said.
	LastMessage string

	// Seen reports that the agent itself listed the session as running, rather than its
	// process or its folder suggesting so.
	Seen bool

	// Relinked reports that the session's own process moved on to the conversation
	// AgentSessionID, as Claude Code's /clear starts a new one, so the session follows it
	// in place of the one it was linked to.
	Relinked bool

	// Acted reports that, since the session was last observed, its agent finished a
	// command that changes something on GitHub (fence.ChangesGitHub) without an error, so
	// its item may have changed while it still works. It is never stored: the Watcher
	// reads the item again (see Watcher.heedActed).
	Acted bool
}

// Change is a session whose record an observation changed: as it was, and as it is.
type Change struct {
	Before Record
	After  Record
}

// StateChanged reports a change of state.
func (c Change) StateChanged() bool {
	return c.Before.State != c.After.State
}

// Store reads and writes the ledger.
type Store struct {
	db *sql.DB
	q  *queries.Queries
}

// NewStore returns a Store over the pool db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, q: queries.New(db)}
}

// KeptItems returns each inbox item a session was launched for, once, which the inbox's
// prune of old items keeps while the ledger names it (inbox.ItemKeeper): a record's
// item_id has no foreign key.
func (s *Store) KeptItems(ctx context.Context) ([]int64, error) {
	ids, err := s.q.ListSessionItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the sessions' items: %w", err)
	}

	return ids, nil
}

// Insert records a session just launched. A session the agent already named is linked
// at once.
func (s *Store) Insert(ctx context.Context, r Record) error {
	if !r.valid() {
		return fmt.Errorf("%w: %s", ErrInvalidRecord, r.ID)
	}

	if !r.State.Valid() || r.State == StateEnded {
		r.State = StateStarting
	}

	params := queries.InsertSessionParams{
		ID: r.ID, AgentSessionID: r.AgentSessionID, ResumedFrom: r.ResumedFrom, Agent: string(r.Agent),
		Profile: r.Profile, ConfigDir: r.ConfigDir, Prompt: r.Prompt, PromptHead: r.PromptHead, Terminal: r.Terminal,
		ItemID: r.ItemID, Owner: r.Owner, Name: r.Name, Kind: string(r.Kind), Number: int64(r.Number), Title: r.Title,
		URL: r.URL, Dir: r.Dir, ClonePath: r.ClonePath, Worktree: r.Worktree, State: string(r.State),
		LaunchedAt: r.LaunchedAt.UTC(), Permission: r.Permission, WorktreeAction: string(r.WorktreeAction),
		LaunchNotice: r.Notice, RunID: max(r.RunID, 0), TerminalRef: r.TerminalRef, StartBy: timeOrNil(r.StartBy),
	}

	if r.AgentSessionID != "" {
		params.LinkedAt = new(r.LaunchedAt.UTC())
	}

	if err := s.q.InsertSession(ctx, params); err != nil {
		return fmt.Errorf("record the session: %w", err)
	}

	return nil
}

// NewestTerminalRef returns the newest terminal ref recorded for a session launched in the
// terminal in the folder dir, or "" when none was.
func (s *Store) NewestTerminalRef(ctx context.Context, dir, terminal string) (string, error) {
	ref, err := s.q.NewestTerminalRef(ctx, queries.NewestTerminalRefParams{Dir: dir, Terminal: terminal})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read the folder's newest terminal ref: %w", err)
	}

	return ref, nil
}

// NewestIn returns the newest session launched in the folder dir, in any terminal, or
// ErrNotFound when none was.
func (s *Store) NewestIn(ctx context.Context, dir string) (Record, error) {
	row, err := s.q.NewestSessionIn(ctx, dir)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}

	if err != nil {
		return Record{}, fmt.Errorf("read the folder's newest session: %w", err)
	}

	return fromRow(row), nil
}

// Get returns one session, or ErrNotFound.
func (s *Store) Get(ctx context.Context, id string) (Record, error) {
	row, err := s.q.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}

	if err != nil {
		return Record{}, fmt.Errorf("read the session: %w", err)
	}

	return fromRow(row), nil
}

// ResumedBy returns the ID of the newest session that resumed the session with id, and
// false when none did.
func (s *Store) ResumedBy(ctx context.Context, id string) (string, bool, error) {
	next, err := s.q.GetResumedBy(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, fmt.Errorf("read the session that resumed one: %w", err)
	}

	return next, true, nil
}

// Live returns every session that has not ended, oldest first.
func (s *Store) Live(ctx context.Context) ([]Record, error) {
	rows, err := s.q.LiveSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the running sessions: %w", err)
	}

	return fromRows(rows), nil
}

// Recent returns every session that has not ended, and those launched since, newest
// first.
func (s *Store) Recent(ctx context.Context, since time.Time) ([]Record, error) {
	rows, err := s.q.RecentSessions(ctx, queries.RecentSessionsParams{Since: since.UTC(), RowLimit: maxListed})
	if err != nil {
		return nil, fmt.Errorf("read the recent sessions: %w", err)
	}

	return fromRows(rows), nil
}

// EndedSince returns the sessions the agent named that ended since a time, the last to
// end first.
func (s *Store) EndedSince(ctx context.Context, since time.Time) ([]Record, error) {
	rows, err := s.q.EndedSince(ctx, queries.EndedSinceParams{Since: new(since.UTC()), RowLimit: maxListed})
	if err != nil {
		return nil, fmt.Errorf("read the sessions that ended: %w", err)
	}

	return fromRows(rows), nil
}

// ConversationLive reports whether a session that has not ended carries on the agent's
// conversation agentSessionID. It is false for "".
func (s *Store) ConversationLive(ctx context.Context, agentSessionID string) (bool, error) {
	if agentSessionID == "" {
		return false, nil
	}

	n, err := s.q.CountLiveConversation(ctx, agentSessionID)
	if err != nil {
		return false, fmt.Errorf("read the running sessions: %w", err)
	}

	return n > 0, nil
}

// InsertUnlessLive records r, as Insert does, unless a session that has not ended
// already carries on r's conversation, in one transaction, so two writers never both
// follow it. It reports whether it recorded r.
func (s *Store) InsertUnlessLive(ctx context.Context, r Record) (bool, error) {
	if r.AgentSessionID == "" {
		return true, s.Insert(ctx, r)
	}

	inserted := false

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		n, err := s.q.WithTx(tx).CountLiveConversation(ctx, r.AgentSessionID)
		if err != nil || n > 0 {
			return err //nolint:wrapcheck // InsertUnlessLive says what failed
		}

		inserted = true

		return (&Store{db: s.db, q: s.q.WithTx(tx)}).Insert(ctx, r)
	})
	if err != nil {
		return false, fmt.Errorf("follow the session: %w", err)
	}

	return inserted, nil
}

// Apply stores what was observed at now, in one transaction, and returns the sessions it
// changed. An ended session is left as it ended, and an observation of a session the
// ledger no longer holds is dropped.
func (s *Store) Apply(ctx context.Context, now time.Time, observed []Observation) ([]Change, error) {
	if len(observed) == 0 {
		return nil, nil
	}

	var changes []Change

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		for _, o := range observed {
			c, changed, err := apply(ctx, q, o, now)
			if err != nil {
				return err
			}

			if changed {
				changes = append(changes, c)
			}
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store what the sessions reported: %w", err)
	}

	return changes, nil
}

// RunUpdate is what a background run's own stream says of its session.
type RunUpdate struct {
	// State is what it does now, Detail says more, and LastMessage is the start of what
	// the agent last said, "" to keep the one stored.
	State       State
	Detail      string
	LastMessage string

	// PID is the agent's process, 0 to keep the one stored.
	PID int

	// AgentSessionID is the agent's own ID of the conversation, once the run's stream names
	// it (Codex picks its thread's), "" to keep the one stored. It links a session not yet
	// linked, as an observation does.
	AgentSessionID string
}

// ByRun returns the session of the background run runID, or ErrNotFound.
func (s *Store) ByRun(ctx context.Context, runID int64) (Record, error) {
	row, err := s.q.GetRunSession(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, fmt.Errorf("%w: run %d", ErrNotFound, runID)
	}

	if err != nil {
		return Record{}, fmt.Errorf("read the run's session: %w", err)
	}

	return fromRow(row), nil
}

// SetRunState stores at now what a background run says of its session id, and returns the
// change it made, if it made one. Only a run's session is changed, and only while it hasn't
// ended: a session ended stays as it ended.
func (s *Store) SetRunState(ctx context.Context, id string, u RunUpdate, now time.Time) (Change, bool, error) {
	var (
		change  Change
		changed bool
	)

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error

		change, changed, err = setRunState(ctx, s.q.WithTx(tx), id, u, now)

		return err
	})
	if err != nil {
		return Change{}, false, fmt.Errorf("store what the run says of its session: %w", err)
	}

	return change, changed, nil
}

// GitHubNote is something that came of an item on GitHub, as the inbox learned it: the
// item, the event, the commit a review was left on ("" for none), and GitHub's time for it.
type GitHubNote struct {
	Ref    item.Ref
	Event  GitHubEvent
	Commit string
	At     time.Time
}

// noteSkew is how far GitHub's time for an event and the Mac's for a session's launch and
// end may stand apart, so an event a session's agent caused just after it launched, or
// just before it ended, is still the session's, while one made a while before the launch
// is not.
const noteSkew = 10 * time.Second

// NoteGitHub records n on the sessions of its item that ran at n.At: launched by then and
// not ended before, give or take noteSkew. A session holding a later event keeps it. It
// reports whether it changed any session; a note with no event or no time changes none.
func (s *Store) NoteGitHub(ctx context.Context, n GitHubNote) (bool, error) {
	if n.Event == GitHubNone || !n.Event.Valid() || n.At.IsZero() || !n.Ref.Kind.Valid() {
		return false, nil
	}

	at := n.At.UTC()
	since := at.Add(-noteSkew)

	rows, err := s.q.NoteGitHubEvent(ctx, queries.NoteGitHubEventParams{
		GithubEvent: string(n.Event), GithubEventCommit: n.Commit, GithubEventAt: &at,
		Owner: n.Ref.Repo.Owner, Name: n.Ref.Repo.Repo, Kind: string(n.Ref.Kind), Number: int64(n.Ref.Number),
		Upto: at.Add(noteSkew), Since: &since,
	})
	if err != nil {
		return false, fmt.Errorf("record what came of %s on its sessions: %w", n.Ref, err)
	}

	return rows > 0, nil
}

// setRunState stores through q what a background run says of its session id (SetRunState).
func setRunState(ctx context.Context, q *queries.Queries, id string, u RunUpdate, now time.Time) (Change, bool, error) {
	row, err := q.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Change{}, false, nil
	}

	if err != nil {
		return Change{}, false, err //nolint:wrapcheck // SetRunState says what failed
	}

	before := fromRow(row)
	if before.RunID == 0 {
		return Change{}, false, nil
	}

	after, moved := merge(before, Observation{
		ID: id, AgentSessionID: u.AgentSessionID, PID: u.PID, State: u.State, Detail: u.Detail, LastMessage: u.LastMessage,
	}, now)
	if !moved {
		return Change{}, false, nil
	}

	if _, err = q.UpdateSession(ctx, updateParams(after)); err != nil {
		return Change{}, false, err //nolint:wrapcheck // SetRunState says what failed
	}

	return Change{Before: before, After: after}, true, nil
}

// Prune forgets, as of now, the sessions that ended more than KeepEnded ago, and each
// item's ended sessions past its newest KeepPerItem. It returns how many it forgot.
func (s *Store) Prune(ctx context.Context, now time.Time) (int64, error) {
	var forgot int64

	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		q := s.q.WithTx(tx)

		old, err := q.PruneEndedBefore(ctx, new(now.Add(-KeepEnded).UTC()))
		if err != nil {
			return err
		}

		excess, err := q.PruneItemExcess(ctx, KeepPerItem)
		forgot = old + excess

		return err
	})
	if err != nil {
		return 0, fmt.Errorf("forget old sessions: %w", err)
	}

	return forgot, nil
}

// Forget forgets one session that has ended. A session the ledger does not hold is
// ErrNotFound, and one that has not ended is ErrLive and kept.
func (s *Store) Forget(ctx context.Context, id string) error {
	n, err := s.q.ForgetEndedSession(ctx, id)
	if err != nil {
		return fmt.Errorf("forget the session: %w", err)
	}

	if n > 0 {
		return nil
	}

	if _, err = s.Get(ctx, id); err != nil {
		return err
	}

	return ErrLive
}

// apply stores one observation at now, and returns the change it made, if it made one.
func apply(ctx context.Context, q *queries.Queries, o Observation, now time.Time) (Change, bool, error) {
	row, err := q.GetSession(ctx, o.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return Change{}, false, nil
	}

	if err != nil {
		return Change{}, false, err //nolint:wrapcheck // Apply says what failed
	}

	before := fromRow(row)

	after, changed := merge(before, o, now)
	if !changed {
		return Change{}, false, nil
	}

	if _, err = q.UpdateSession(ctx, updateParams(after)); err != nil {
		return Change{}, false, err //nolint:wrapcheck // Apply says what failed
	}

	return Change{Before: before, After: after}, true, nil
}

// merge applies an observation at now to a record, and reports whether it changed it.
func merge(r Record, o Observation, now time.Time) (Record, bool) {
	if !r.State.Live() {
		return r, false
	}

	before := r

	if links(r, o) {
		r.AgentSessionID, r.LinkedAt = o.AgentSessionID, now
	}

	if procs.ValidPID(o.PID) {
		r.PID = o.PID
	}

	if o.State.Valid() {
		if o.State != r.State {
			r.State, r.StateAt = o.State, now
		}

		r.Detail = textutil.Clip(strings.TrimSpace(o.Detail), MaxMessageRunes)

		if r.State == StateEnded {
			r.EndedAt = now
		}
	}

	if msg := textutil.Clip(strings.TrimSpace(o.LastMessage), MaxMessageRunes); msg != "" {
		r.LastMessage = msg
	}

	return r, r != before
}

// links reports whether o links r to the agent's conversation: the first the agent named
// for it, or the one its process moved on to.
func links(r Record, o Observation) bool {
	if o.AgentSessionID == "" || o.AgentSessionID == r.AgentSessionID {
		return false
	}

	return r.AgentSessionID == "" || o.Relinked
}

// updateParams is the update that stores r.
func updateParams(r Record) queries.UpdateSessionParams {
	return queries.UpdateSessionParams{
		ID: r.ID, AgentSessionID: r.AgentSessionID, Pid: int64(r.PID), State: string(r.State), StateDetail: r.Detail,
		LastMessage: r.LastMessage, LinkedAt: timeOrNil(r.LinkedAt), StateAt: r.StateAt.UTC(),
		EndedAt: timeOrNil(r.EndedAt),
	}
}

// timeOrNil is t in UTC, or nil for the zero time.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return new(t.UTC())
}

// fromRows converts stored sessions.
func fromRows(rows []queries.AgentSession) []Record {
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRow(row))
	}

	return out
}

// fromRow converts a stored session. A state this build does not know reads as
// StateUnknown, so the session is still followed.
func fromRow(row queries.AgentSession) Record {
	r := Record{
		ID: row.ID, AgentSessionID: row.AgentSessionID, ResumedFrom: row.ResumedFrom, Agent: agent.ID(row.Agent),
		Profile: row.Profile, ConfigDir: row.ConfigDir, Prompt: row.Prompt, PromptHead: row.PromptHead,
		Terminal: row.Terminal, ItemID: row.ItemID, Owner: row.Owner, Name: row.Name, Kind: item.Kind(row.Kind),
		Number: int(row.Number), Title: row.Title, URL: row.URL, Dir: row.Dir, ClonePath: row.ClonePath,
		Worktree: row.Worktree, WorktreeAction: WorktreeAction(row.WorktreeAction), Permission: row.Permission,
		Notice: row.LaunchNotice, PID: int(row.Pid), State: State(row.State), Detail: row.StateDetail,
		LastMessage: row.LastMessage, LaunchedAt: row.LaunchedAt, LinkedAt: store.Deref(row.LinkedAt),
		StateAt: row.StateAt, EndedAt: store.Deref(row.EndedAt), RunID: row.RunID, TerminalRef: row.TerminalRef,
		StartBy: store.Deref(row.StartBy), GitHubEvent: GitHubEvent(row.GithubEvent),
		GitHubEventCommit: row.GithubEventCommit,
	}

	if !r.State.Valid() {
		r.State = StateUnknown
	}

	if !r.WorktreeAction.Valid() {
		r.WorktreeAction = WorktreeNone
	}

	if !r.GitHubEvent.Valid() {
		r.GitHubEvent, r.GitHubEventCommit = GitHubNone, ""
	}

	if row.GithubEventAt != nil && r.GitHubEvent != GitHubNone {
		r.GitHubEventAt = *row.GithubEventAt
	}

	return r
}
