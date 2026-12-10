package sessions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var (
	// ErrEnded is returned by Focus for a session that has ended.
	ErrEnded = errors.New("the session has ended")

	// ErrNoTerminal is returned by Focus for a session whose terminal cannot be found.
	ErrNoTerminal = errors.New("the session's terminal is not known")

	// ErrNoFolder is returned by ShowFolder for a session whose folder is gone.
	ErrNoFolder = errors.New("the session's folder is gone")

	// ErrNoFinder is returned by ShowFolder where there is no Finder to show it in.
	ErrNoFinder = errors.New("no file manager to show the folder in")
)

// Focuser brings forward a terminal's tab that a session runs in. The app adapts the
// launcher's terminal drivers to it.
type Focuser interface {
	// Focus selects the tab that the session whose process is pid runs in on tty, such as
	// /dev/ttys004, and brings its window forward: in the terminal the process's own
	// environment names (a Pane tab's ID, or TERM_PROGRAM), since a session the user
	// resumed themselves may run in another terminal than its record's, or else in
	// terminal, the settings ID its record names. iTerm2 and Terminal.app find the tab by
	// its tty, Warp by the focus link in the process's environment, and Pane by the tab's
	// IDs there, or else by ref, where the session's record says its launch's tab is in a
	// terminal that hosts launches. A session shown by its ref alone, with no process to
	// read, has no tty and pid 0.
	Focus(ctx context.Context, terminal, tty string, pid int, ref string) error
}

// Revealer shows a file or a folder in Finder. Core adapts open -R, on macOS only.
type Revealer interface {
	Reveal(ctx context.Context, path string) error
}

// Config holds a Service's and a Ledger's dependencies. Store is required.
type Config struct {
	Store *Store

	// Watcher is woken when a launch records a session. Optional.
	Watcher *Watcher

	// Switch is the user's master switch; without it, sessions are always followed.
	Switch Switch

	// Focuser shows a session's terminal; without it, Focus fails.
	Focuser Focuser

	// PS runs ps, which names the terminal a session's process runs in.
	PS execpath.Runner

	// Reveal shows a session's folder in Finder; without it, ShowFolder fails.
	Reveal Revealer

	// Home shows home as ~.
	Home string

	// Events hears an event.SessionsUpdated when a launch records a session, and when the
	// user forgets one.
	Events event.Sink

	// Words reads each agent's sessions' last messages in full, for LastWords; an agent
	// with none falls back to the start the ledger keeps.
	Words map[agent.ID]WordsReader

	// Rereader hears the item of a background run's session that stops working, as the
	// Watcher's does of a session in the terminal. Optional.
	Rereader Rereader

	// Usage reads each agent's sessions' token counts, for Usage; an agent with none
	// reports none.
	Usage map[agent.ID]UsageReader

	// RunTokens reads what a background run's session used, as its run reported it, for
	// Usage, in place of the agent's own files. Optional: without it such a session
	// reports none.
	RunTokens RunTokens

	Clock  clock.Clock
	Logger *slog.Logger
}

// Service is the sessions as the window binds them.
type Service struct {
	store   *Store
	toggle  Switch
	focuser Focuser
	ps      execpath.Runner
	reveal  Revealer
	home    string
	events  event.Sink
	words   map[agent.ID]WordsReader
	usage   map[agent.ID]UsageReader
	tokens  RunTokens
	clock   clock.Clock
	logger  *slog.Logger

	// mu guards dismissed, the newest end of the sessions that ended together the user set
	// aside (DismissEndedTogether), or the zero time.
	mu        sync.Mutex
	dismissed time.Time
}

// NewService returns the Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{
		store: cfg.Store, toggle: cfg.Switch, focuser: cfg.Focuser, ps: cfg.PS, reveal: cfg.Reveal, home: cfg.Home,
		events: event.Or(cfg.Events), words: wordsReaders(cfg.Words), usage: usageReaders(cfg.Usage),
		tokens: cfg.RunTokens, clock: clock.Or(cfg.Clock), logger: logging.Or(cfg.Logger),
	}
}

// List returns every session still running and the others launched in the last week,
// newest first, and whether the app follows sessions.
func (s *Service) List(ctx context.Context) (Snapshot, error) {
	following := true

	if s.toggle != nil {
		on, err := s.toggle.FollowSessions(ctx)
		if err != nil {
			return Snapshot{}, err
		}

		following = on
	}

	records, err := s.store.Recent(ctx, s.clock.Now().Add(-RecentWindow))
	if err != nil {
		return Snapshot{}, err
	}

	return Snapshot{Following: following, Sessions: shown(records, s.home)}, nil
}

// shown is records, newest first, as the window shows them, with home as ~. A
// conversation a running session carries on, as one resumed does, names that session on
// every other session of it (CarriedBy), the newest running one's when two do, and is not
// offered for resuming again from a session of it that ended.
func shown(records []Record, home string) []Session {
	carriers := map[string]string{}

	for _, r := range records {
		if _, seen := carriers[r.AgentSessionID]; !seen && r.State.Live() && r.AgentSessionID != "" {
			carriers[r.AgentSessionID] = r.ID
		}
	}

	out := make([]Session, 0, len(records))

	for _, r := range records {
		session := r.Session(home)
		if by := carriers[r.AgentSessionID]; by != r.ID {
			session.CarriedBy = by
		}

		session.CanResume = session.CanResume && session.CarriedBy == ""
		out = append(out, session)
	}

	return out
}

// Focus brings forward the terminal tab a session is in. For a running session whose
// process is known, it reads the tty of that process first, which proves the session runs
// in a terminal, whichever way the terminal then finds the tab, and hands the Focuser the
// terminal the session's record names, which the Focuser checks against the one the
// process runs in. A session whose tab a terminal that hosts launches keeps (keptTab) is
// shown by its ref when its process can't tell: just launched, before its process is
// known, when its tty can't be read, and once it has ended, with no tty or PID checked.
func (s *Service) Focus(ctx context.Context, id string) error {
	r, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}

	if err = s.focusable(r); err != nil {
		return err
	}

	tty, err := s.ttyOf(ctx, r)

	switch {
	case err == nil:
		return s.focuser.Focus(ctx, r.Terminal, tty, r.PID, r.TerminalRef)
	case r.keptTab():
		return s.focuser.Focus(ctx, r.Terminal, "", 0, r.TerminalRef)
	default:
		return err
	}
}

// ShowFolder shows the folder a session runs in, its worktree or the clone, in Finder,
// whether or not the session still runs.
func (s *Service) ShowFolder(ctx context.Context, id string) error {
	r, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}

	if info, statErr := os.Stat(r.Dir); statErr != nil || !info.IsDir() {
		return uierr.New(paths.Tilde(r.Dir, s.home)+" isn't there anymore.", fmt.Errorf("%w: %s", ErrNoFolder, r.Dir))
	}

	if s.reveal == nil {
		return uierr.New(brand.Name+" can't open Finder here.", ErrNoFinder)
	}

	if err = s.reveal.Reveal(ctx, r.Dir); err != nil {
		return fmt.Errorf("show the session's folder: %w", err)
	}

	return nil
}

// Forget forgets a session that has ended, on the user's click, so it leaves the card and
// the panel, and tells the window. A session already forgotten counts as done, and one
// still running is refused and kept.
func (s *Service) Forget(ctx context.Context, id string) error {
	err := s.store.Forget(ctx, id)

	switch {
	case err == nil, errors.Is(err, ErrNotFound):
		s.events.Emit(event.SessionsUpdated{})

		return nil
	case errors.Is(err, ErrLive):
		return uierr.New("This session is still running. Remove it once it has ended.", err)
	default:
		return err
	}
}

// focusable says, in words, why the tab of the session r can't be shown, or nil when it
// can: by its process, or by its ref (keptTab).
func (s *Service) focusable(r Record) error {
	kept := r.keptTab()

	switch {
	case !r.State.Live() && !kept:
		return uierr.New("This session has ended.", ErrEnded)
	case r.PID <= 0 && !kept:
		return uierr.New("The session's terminal isn't known yet. Try again once it has started.", ErrNoTerminal)
	case s.focuser == nil || (s.ps == nil && !kept):
		return uierr.New("Showing a session's terminal isn't supported here.", ErrNoTerminal)
	}

	return nil
}

// errNoProcess is ttyOf's for a session with no process to read: Focus shows its tab by
// its ref.
var errNoProcess = errors.New("the session has no process to read")

// ttyOf reads the tty of the session r's process, failing in words when it can't be read,
// and with errNoProcess for a session that has ended, whose process isn't known yet, or
// when there is no ps to ask.
func (s *Service) ttyOf(ctx context.Context, r Record) (string, error) {
	if !r.State.Live() || r.PID <= 0 || s.ps == nil {
		return "", errNoProcess
	}

	tty, err := TTY(ctx, s.ps, r.PID)
	if err != nil {
		return "", uierr.New("Couldn't find the session's terminal. It may have just ended.", err)
	}

	return tty, nil
}

// TTY returns the terminal device the process pid runs on, such as /dev/ttys004, asking
// ps through run. A process with no terminal, or none at all, is ErrNoTerminal.
func TTY(ctx context.Context, run execpath.Runner, pid int) (string, error) {
	tty, err := procs.TTY(ctx, run, pid)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoTerminal, err)
	}

	return tty, nil
}

// Ledger records the sessions launches start, and the background runs' sessions, and
// reads them for the launcher and the menu bar. It is not bound to the window.
type Ledger struct {
	store   *Store
	watcher *Watcher
	toggle  Switch
	events  event.Sink
	reread  Rereader
	clock   clock.Clock
	home    string
}

// NewLedger returns the Ledger over cfg.
func NewLedger(cfg Config) *Ledger {
	return &Ledger{
		store: cfg.Store, watcher: cfg.Watcher, toggle: cfg.Switch, events: event.Or(cfg.Events), reread: cfg.Rereader,
		clock: clock.Or(cfg.Clock), home: cfg.Home,
	}
}

// RunState records what a background run's own stream says of its session id: working,
// then idle, ended, or failed. The Watcher never asks an observer of it. It tells the
// window when the session changed, and hands the Rereader the session's item once it stops
// working, as the Watcher does for a session in the terminal. A session that isn't a run's,
// or has ended, is left as it is.
func (l *Ledger) RunState(ctx context.Context, id string, u RunUpdate) error {
	c, changed, err := l.store.SetRunState(ctx, id, u, l.clock.Now())
	if err != nil || !changed {
		return err
	}

	l.events.Emit(event.SessionsUpdated{})

	if c.StateChanged() && c.Before.State == StateWorking && l.reread != nil && c.After.ItemID > 0 {
		l.reread.Reread(c.After.ItemID)
	}

	return nil
}

// NoteGitHub records on the sessions of each note's item what came of it on GitHub while
// they ran (see Store.NoteGitHub), and tells the window once when any session changed. It
// records every note it can, and returns what failed.
func (l *Ledger) NoteGitHub(ctx context.Context, notes []GitHubNote) error {
	changed, errs := false, make([]error, 0, len(notes))

	for _, n := range notes {
		ok, err := l.store.NoteGitHub(ctx, n)
		changed = changed || ok

		errs = append(errs, err)
	}

	if changed {
		l.events.Emit(event.SessionsUpdated{})
	}

	return errors.Join(errs...)
}

// ByRun returns the session of the background run runID, or ErrNotFound.
func (l *Ledger) ByRun(ctx context.Context, runID int64) (Record, error) {
	return l.store.ByRun(ctx, runID)
}

// Start records a session a launch just started, tells the window, and wakes the
// Watcher, so it follows the session at once.
func (l *Ledger) Start(ctx context.Context, r Record) error {
	if err := l.store.Insert(ctx, r); err != nil {
		return err
	}

	l.events.Emit(event.SessionsUpdated{})

	if l.watcher != nil {
		l.watcher.Wake()
	}

	return nil
}

// NewestTerminalRef returns the newest terminal ref recorded for a session launched in the
// terminal in the folder dir, or "" when none was.
func (l *Ledger) NewestTerminalRef(ctx context.Context, dir, terminal string) (string, error) {
	return l.store.NewestTerminalRef(ctx, dir, terminal)
}

// NewestIn returns the newest session launched in the folder dir, in any terminal, or
// ErrNotFound: Open in terminal names a pane it makes of the folder as that launch named its
// own.
func (l *Ledger) NewestIn(ctx context.Context, dir string) (Record, error) {
	return l.store.NewestIn(ctx, dir)
}

// Get returns one recorded session, or ErrNotFound.
func (l *Ledger) Get(ctx context.Context, id string) (Record, error) {
	return l.store.Get(ctx, id)
}

// ResumedBy returns the ID of the newest session that resumed the one with id, by the app's
// Resume or the agent's own, as the watcher links it, and false when none did.
func (l *Ledger) ResumedBy(ctx context.Context, id string) (string, bool, error) {
	return l.store.ResumedBy(ctx, id)
}

// AgentProcesses returns the coding agent of each running session's process, by PID, or
// none while the app does not follow sessions, when the processes it knows may be stale.
func (l *Ledger) AgentProcesses(ctx context.Context) (map[int]agent.ID, error) {
	out := map[int]agent.ID{}
	if !l.following(ctx) {
		return out, nil
	}

	live, err := l.store.Live(ctx)
	if err != nil {
		return nil, err
	}

	for _, r := range live {
		if r.PID > 0 && r.RunID == 0 {
			out[r.PID] = r.Agent
		}
	}

	return out, nil
}

// Running returns the sessions that have not ended running in the folder dir, whichever
// item each was started on, newest first, or none while the app does not follow sessions.
// Folders are compared with their symbolic links resolved.
func (l *Ledger) Running(ctx context.Context, dir string) ([]Session, error) {
	out := []Session{}
	if !l.following(ctx) {
		return out, nil
	}

	live, err := l.store.Live(ctx)
	if err != nil {
		return nil, err
	}

	for _, r := range slices.Backward(live) {
		if paths.Same(r.Dir, dir) {
			out = append(out, r.Session(l.home))
		}
	}

	return out, nil
}

// ConversationLive reports whether a session that has not ended carries on the agent's
// conversation agentSessionID, as one resumed does; false while the app does not follow
// sessions, when what it knows may be stale.
func (l *Ledger) ConversationLive(ctx context.Context, agentSessionID string) (bool, error) {
	if !l.following(ctx) {
		return false, nil
	}

	return l.store.ConversationLive(ctx, agentSessionID)
}

// Waiting returns the running sessions waiting for the user, the longest waiting first,
// or none while the app does not follow sessions.
func (l *Ledger) Waiting(ctx context.Context) ([]Session, error) {
	if l.toggle != nil {
		on, err := l.toggle.FollowSessions(ctx)
		if err != nil || !on {
			return []Session{}, err
		}
	}

	live, err := l.store.Live(ctx)
	if err != nil {
		return nil, err
	}

	waiting := slices.DeleteFunc(live, func(r Record) bool { return !r.State.NeedsYou() })
	slices.SortStableFunc(waiting, func(a, b Record) int { return a.StateAt.Compare(b.StateAt) })

	out := make([]Session, 0, len(waiting))
	for _, r := range waiting {
		out = append(out, r.Session(l.home))
	}

	return out, nil
}

// following reports whether the app follows sessions; a switch that cannot be read counts
// as on, as the Watcher counts it.
func (l *Ledger) following(ctx context.Context) bool {
	if l.toggle == nil {
		return true
	}

	on, err := l.toggle.FollowSessions(ctx)

	return err != nil || on
}
