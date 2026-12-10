package scriptrun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Service is the runs as the window sees them: the history, a run's output, Stop, Run
// again, Show in terminal, and the quit guard's answer. The window binds it; it starts
// nothing new itself but Run again.
type Service struct {
	e      *Engine
	window bool
}

// NewService returns the run service for Go callers, which receive every read error.
func NewService(e *Engine) *Service {
	return &Service{e: e}
}

// NewWindowService returns the service bound to the window. Once the window cancels a
// read, Wails has already rejected its promise and discards a late result. Returning
// the cancellation as an error would make Wails log it and raise a second rejection.
func NewWindowService(e *Engine) *Service {
	return &Service{e: e, window: true}
}

// Filter picks the runs Runs lists.
type Filter struct {
	// Kinds are the kinds listed; none lists every kind but an agent's (WithAgents).
	Kinds []Kind `json:"kinds"`

	// Repo is part of a repository's "owner/name" to look for, in any case; "" lists
	// every run.
	Repo string `json:"repo"`

	// WithAgents lists the agents' runs too, with no Kinds: the Runs page and the Scripts
	// tab's count leave them out, as the Autopilot tab is their home, while the quit and an
	// update's restart, which would stop them, name them.
	WithAgents bool `json:"withAgents"`
}

// matches reports whether f lists rec.
func (f Filter) matches(rec Record) bool {
	switch {
	case len(f.Kinds) > 0 && !slices.Contains(f.Kinds, rec.Kind):
		return false
	case len(f.Kinds) == 0 && rec.Kind == KindAgent && !f.WithAgents:
		return false
	}

	want := strings.ToLower(strings.TrimSpace(f.Repo))

	return want == "" || (rec.Repo.Owner != "" && strings.Contains(rec.Repo.Key(), want))
}

// Run is one run as the window shows it. Every field is a plain value.
type Run struct {
	ID     int64  `json:"id"`
	Kind   Kind   `json:"kind"`
	Title  string `json:"title"`
	Source string `json:"source"`

	// Repo is the clone's repository, "owner/name", or "" for a folder that isn't one,
	// and Dir the folder, with ~ for home.
	Repo string `json:"repo"`
	Dir  string `json:"dir"`

	// Argv is the command as it started, and Command its display form.
	Argv    []string `json:"argv"`
	Command string   `json:"command"`

	RunsIn RunsIn `json:"runsIn"`
	Status Status `json:"status"`

	// Terminal is the settings ID of the terminal app a run in the terminal opened in, such
	// as "iterm2", which the window names it by ("In iTerm2"), or "" for a run in the app
	// and one recorded before runs recorded it, which the window names by the terminal
	// chosen now.
	Terminal string `json:"terminal"`

	// ExitCode is the program's exit status, or null when unknown or still running.
	ExitCode *int `json:"exitCode"`

	// Summary says how it ended, or for an orphaned run, that it runs on.
	Summary string `json:"summary"`
	Result  Result `json:"result"`

	// LogBytes is its log's size: so far, while it runs.
	LogBytes int64 `json:"logBytes"`

	// Seen reports that the user has seen it, which clears the tab's red dot.
	Seen bool `json:"seen"`

	// StartedAt is when it started, and FinishedAt when it ended, or "", as RFC 3339.
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt"`

	// Progress is how far a run going now has got, as its kind reads its output, and
	// whether Stop is off or asks first; zero once it has ended. Its stop texts are ""
	// for a run in the terminal, which stops there.
	Progress Progress `json:"progress"`

	// CanStop reports a run in the app going now that its kind lets stop now
	// (Progress.StopRefused says why not); CanRunAgain a run whose command can be worked
	// out again, never a release.
	CanStop     bool `json:"canStop"`
	CanRunAgain bool `json:"canRunAgain"`

	// OutlivesQuit reports a run going in the app that may go on once the app has quit, as
	// an agent that keeps to a budget of its own does (Spec.OutlivesQuit): the quit's Let
	// them finish lets it go, and the next start follows it again.
	OutlivesQuit bool `json:"outlivesQuit"`
}

// Runs returns the runs filter picks, newest first.
func (s *Service) Runs(ctx context.Context, filter Filter) ([]Run, error) {
	recs, err := s.e.store.list(ctx)
	if err != nil {
		return failedRead(ctx, s, err, []Run{})
	}

	out := make([]Run, 0, len(recs))

	for _, rec := range recs {
		if filter.matches(rec) {
			out = append(out, s.view(rec))
		}
	}

	return out, nil
}

// Run returns one run.
func (s *Service) Run(ctx context.Context, id int64) (Run, error) {
	rec, err := s.e.store.get(ctx, id)
	if err != nil {
		return failedRead(ctx, s, err, Run{Argv: []string{}, Result: Result{Warnings: []string{}, Unrecognized: []string{}}})
	}

	return s.view(rec), nil
}

// Output returns up to limit bytes of a run's log from offset, cut between characters; a
// limit of 0 or more than 256 KB reads 256 KB. A negative offset reads the log's last
// limit bytes. A log not written yet reads as empty.
func (s *Service) Output(ctx context.Context, id, offset, limit int64) (Chunk, error) {
	rec, err := s.e.store.get(ctx, id)
	if err != nil {
		return failedRead(ctx, s, err, Chunk{})
	}

	return readChunk(s.e.files.log(id), offset, limit, !rec.Status.Live())
}

// Stop starts stopping a run in the app: SIGINT to its process group, SIGTERM five
// seconds later, and SIGKILL ten after that. It returns at once; the run's record says
// it stopped once it has. A run in the terminal stops there, a run whose kind refuses to
// stop now (Progress.StopRefused) is refused with its kind's words, ErrStopRefused, and a
// run whose end is recorded is refused with ErrNotRunning.
func (s *Service) Stop(ctx context.Context, id int64) error {
	return s.e.stop(ctx, id)
}

// RunAgain starts a run again, its command worked out again from its source by its kind's
// Rerunner, and returns the new run's ID. A release is refused: it runs again from its
// sheet.
func (s *Service) RunAgain(ctx context.Context, id int64) (int64, error) {
	rec, err := s.e.store.get(ctx, id)
	if err != nil {
		return 0, err
	}

	if rec.Kind == KindRelease {
		return 0, uierr.New("A release runs again from its sheet, never from here.", ErrNoRerun)
	}

	r := s.e.rerunner(rec.Kind)
	if r == nil {
		return 0, uierr.New("This run can't run again.", fmt.Errorf("%w: no Rerunner for %q", ErrNoRerun, rec.Kind))
	}

	spec, err := r.Rerun(ctx, rec)
	if err != nil {
		return 0, fmt.Errorf("work the run out again: %w", err)
	}

	if spec.Kind == "" {
		spec.Kind = rec.Kind
	}

	if spec.Kind != rec.Kind {
		return 0, fmt.Errorf("%w: run again as a %s, not a %s", ErrInvalidSpec, spec.Kind, rec.Kind)
	}

	return s.e.Start(ctx, spec)
}

// OpenInTerminal opens the runs terminal in a run's folder, the clone, so
// the user can look at it or finish by hand what the run left; the app runs nothing there.
func (s *Service) OpenInTerminal(ctx context.Context, id int64) error {
	rec, err := s.e.store.get(ctx, id)
	if err != nil {
		return err
	}

	if s.e.terminal == nil {
		return uierr.New("Your terminal can't be opened here.", ErrNoTerminal)
	}

	if info, statErr := os.Stat(rec.Dir); statErr != nil || !info.IsDir() {
		return uierr.New(paths.Tilde(rec.Dir, s.e.home)+" isn't there anymore.", fmt.Errorf("%w: %s", ErrNoFolder, rec.Dir))
	}

	if err = s.e.terminal.OpenFolder(ctx, ScriptName(id), rec.Dir); err != nil {
		return fmt.Errorf("open the terminal in the run's folder: %w", err)
	}

	return nil
}

// ShowInTerminal brings forward the terminal tab a run going in the terminal runs in, with
// its window, in the terminal it opened in, so the user can watch it, answer it, or stop
// it there. It reads the terminal device of the shell the run's script recorded first,
// which shows the run still runs in a terminal (iTerm2 and Terminal.app find its tab by
// it), and the focus link the script recorded (Warp finds its tab by that), then hands
// them to the engine's TabFocuser, which words what the terminal says. A run that has
// ended is refused with ErrNotRunning, one in the app with ErrNotInTerminal, and one whose
// shell isn't recorded yet, or is gone, with ErrNoTab.
func (s *Service) ShowInTerminal(ctx context.Context, id int64) error {
	rec, err := s.e.store.get(ctx, id)
	if err != nil {
		return err
	}

	if err = s.e.showable(rec); err != nil {
		return err
	}

	tty, err := shellTTY(ctx, s.e.ps, rec.PID)
	if err != nil {
		return uierr.New(lostTab, err)
	}

	return s.e.tabs.FocusRun(ctx, TerminalTab{
		Terminal: rec.Terminal, TTY: tty, PID: rec.PID, Link: s.e.files.readLink(id),
	})
}

// ShowLog shows a run's log file in Finder.
func (s *Service) ShowLog(ctx context.Context, id int64) error {
	if _, err := s.e.store.get(ctx, id); err != nil {
		return err
	}

	if s.e.reveal == nil {
		return uierr.New(brand.Name+" can't open Finder here.", ErrNoReveal)
	}

	path := s.e.files.log(id)

	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return uierr.New("This run's log is gone.", fmt.Errorf("%w: run %d", ErrNoLog, id))
	}

	if err := s.e.reveal.Reveal(ctx, path); err != nil {
		return fmt.Errorf("show the run's log: %w", err)
	}

	return nil
}

// MarkSeen records that the user has seen a run.
func (s *Service) MarkSeen(ctx context.Context, id int64) error {
	if err := s.e.store.markSeen(ctx, id, s.e.clock.Now()); err != nil {
		return err
	}

	s.e.notify()

	return nil
}

// ClearHistory forgets every run that has ended, with its log, but the agents' runs, which
// the Runs page doesn't list: Autopilot's Clear history forgets those. Runs going are kept.
func (s *Service) ClearHistory(ctx context.Context) error {
	return s.e.clearHistory(ctx)
}

// QuitAnyway is the user's answer to quitting while runs go in the app: stop them and
// quit. The desktop shell then lets the quit through, and shutdown stops the runs.
func (s *Service) QuitAnyway(_ context.Context) {
	s.e.LetFinish(false)

	if s.e.quit != nil {
		s.e.quit()
	}
}

// LetThemFinish is the user's third answer to quitting while runs go in the app, offered
// while every agent's run going can outlive the quit (Run.OutlivesQuit): quit, and let
// those runs finish on their own. Shutdown then lets them go, still recorded as going, and
// the next start follows each again; it stops every other run, as Stop and quit does.
func (s *Service) LetThemFinish(_ context.Context) {
	s.e.LetFinish(true)

	if s.e.quit != nil {
		s.e.quit()
	}
}

// KeepRunning is the user's other answer to quitting while runs go in the app: keep it
// running. The runs go on, and the desktop shell forgets what the quit was to do after,
// such as opening the copy a move to Applications made.
func (s *Service) KeepRunning(_ context.Context) {
	s.e.LetFinish(false)

	if s.e.kept != nil {
		s.e.kept()
	}
}

// failedRead returns the empty wire value when the window canceled its read. Every
// other failure keeps its error and the zero value expected by Go callers.
func failedRead[T any](ctx context.Context, s *Service, err error, empty T) (T, error) {
	if s.window && errors.Is(ctx.Err(), context.Canceled) && errors.Is(err, context.Canceled) {
		return empty, nil
	}

	var zero T

	return zero, err
}

// view returns rec as the window shows it.
func (s *Service) view(rec Record) Run {
	l := s.e.goingRun(rec.ID)

	run := Run{
		ID: rec.ID, Kind: rec.Kind, Title: rec.Title, Source: rec.Source, Repo: repoText(rec.Repo),
		Dir: paths.Tilde(rec.Dir, s.e.home), Argv: rec.Argv, Command: rec.Command, RunsIn: rec.RunsIn,
		Status: rec.Status, Terminal: rec.Terminal, ExitCode: rec.ExitCode, Summary: rec.Summary, Result: rec.Result,
		LogBytes: rec.LogBytes,
		Seen:     !rec.SeenAt.IsZero(), StartedAt: clock.Format(rec.StartedAt), FinishedAt: formatTime(rec.FinishedAt),
		CanRunAgain: rec.Kind != KindRelease && s.e.rerunner(rec.Kind) != nil,
	}

	if rec.Status.Live() {
		run.LogBytes = s.e.files.size(rec.ID)
	}

	// Progress and Stop are a going run's alone. The engine marks a run ended a moment
	// before it records its end, and lets go of it a moment after: a record read as ended,
	// or a run marked ended since its record was read, has ended either way.
	if l == nil || l.settling || !rec.Status.Live() {
		return run
	}

	run.Progress = l.progressNow()

	if l.runsIn != RunsInApp {
		run.Progress.StopRefused, run.Progress.StopConfirm = "", ""

		return run
	}

	run.CanStop = run.Progress.StopRefused == ""
	run.OutlivesQuit = l.outlives

	return run
}

// repoText writes a repository as "owner/name", or "" for none.
func repoText(name repo.Name) string {
	if name.Owner == "" && name.Repo == "" {
		return ""
	}

	return name.String()
}

// formatTime writes t as RFC 3339, or "" for the zero time.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return clock.Format(t)
}
