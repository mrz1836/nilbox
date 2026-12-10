// Package desktop is the desktop shell's logic, kept apart from the desktop runtime: what
// the app does with the services' events, how the menu bar icon is kept current, the
// background work that runs while the app is open, and the order the app shuts down in.
//
// It imports no desktop runtime. The desktop bootstrap (cmd/nilbox, built with the desktop
// tag) implements the small interfaces declared here over the runtime: the page that
// hears window events, the window, the menu bar icon, and the app itself. So everything
// here builds and is tested on any OS.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/menubar"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/timing"
)

const (
	// DefaultStopTimeout bounds how long Stop waits for the background work in flight,
	// such as a refresh, before it closes the data anyway.
	DefaultStopTimeout = 5 * time.Second

	// DefaultMeasureTimeout bounds a startup measurement whose window never reports its
	// first paint.
	DefaultMeasureTimeout = time.Minute

	// DeferredFallback is how long after launch the deferred work starts when the window
	// never reports its first paint.
	DeferredFallback = 10 * time.Second

	// snoozeSlack is how long after the soonest snooze ends the menu bar is redrawn, so
	// the snooze has ended when the count is taken again.
	snoozeSlack = time.Second
)

// ErrNoFirstPaint is reported when a startup measurement timed out.
var ErrNoFirstPaint = errors.New("the window did not report its first paint in time")

// Frontend is the window's page. Emit passes a window event on to it, and must not wait
// for the page.
type Frontend interface {
	Emit(e event.WindowEvent)
}

// Window is the app's one window and its native appearance.
type Window interface {
	// Open opens the window at size, shrunk to fit the screen, in the native appearance
	// and on the background of theme, with its page showing text at textSize from the
	// first frame, and the first-run setup from its first frame when setup is set.
	Open(theme settings.Theme, size settings.WindowSize, textSize settings.TextSize, setup bool)

	// Show brings the window forward: shown if it was closed into the menu bar, restored
	// if it was minimized, and the app made active.
	Show()

	// SetTheme pins the native appearance to theme and repaints the window's background.
	SetTheme(theme settings.Theme)

	// SetTextSize sets the smallest the window can be to suit textSize, growing the window
	// if it is smaller; the page shows the size itself.
	SetTextSize(textSize settings.TextSize)
}

// Tray is the menu bar icon. Its methods must not wait for anything Stop waits for:
// Stop can run on the thread the icon is drawn on.
type Tray interface {
	// Show puts the icon in the menu bar, if it is not there.
	Show()

	// Hide takes the icon out of the menu bar.
	Hide()

	// Draw sets the icon's count and its menu.
	Draw(sum menubar.Summary)
}

// App is the running app.
type App interface {
	// Quit quits the app.
	Quit()
}

// Inbox is the stored inbox the menu bar shows, and the refresh its menu asks for.
// *inbox.Service implements it.
type Inbox interface {
	Snapshot(ctx context.Context) (inbox.Snapshot, error)
	Refresh(ctx context.Context) (inbox.Snapshot, error)
}

// Sessions are the agent sessions the menu bar lists, and the terminal a click on one
// brings forward. *sessions.Ledger and *sessions.Service do, which the core joins.
type Sessions interface {
	// Waiting returns the running sessions waiting for the user, the longest waiting
	// first.
	Waiting(ctx context.Context) ([]sessions.Session, error)

	// EndedTogether returns the sessions that ended together, the last to end first, or
	// none.
	EndedTogether(ctx context.Context) ([]sessions.Session, error)

	// Focus brings forward the terminal tab a running session is in.
	Focus(ctx context.Context, id string) error
}

// Settings are the settings the shell reads when the app launches. core.ShellSettings
// implements it.
type Settings interface {
	Theme(ctx context.Context) (settings.Theme, error)
	MenuBar(ctx context.Context) (bool, error)
	WindowSize(ctx context.Context) (settings.WindowSize, error)
	TextSize(ctx context.Context) (settings.TextSize, error)

	// SetupPending reports whether the first-run setup shows when the window opens.
	SetupPending(ctx context.Context) (bool, error)
}

// Worker is background work that runs while the app is open, such as the inbox's
// scheduled refreshes. Run returns once ctx is canceled and the work in flight has
// returned. *inbox.Scheduler and worktrees.Sweeper implement it.
type Worker interface {
	Run(ctx context.Context)
}

// QuitGuard says whether quitting now would stop work the user is asked about first: runs
// going in the app. *scriptrun.Engine implements it.
type QuitGuard interface {
	Active() bool
}

// Authorizer asks the user, the first time, to allow notification banners. Every
// notify.Poster implements it.
type Authorizer interface {
	Authorize() (bool, error)
}

// Config holds a Shell's dependencies. Frontend, Window, Tray, App, Inbox, and Settings
// are required; the rest are optional.
type Config struct {
	Frontend Frontend
	Window   Window
	Tray     Tray
	App      App

	Inbox    Inbox
	Settings Settings

	// Sessions are the agent sessions the menu bar lists first, and the line for those that
	// ended together. Optional: without it, the menu lists the inbox alone.
	Sessions Sessions

	// Updates is the app's update, which the menu bar offers above Refresh Now in a build
	// that updates. Optional: without it, the menu offers no update.
	Updates Updates

	// Autopilot is what the menu bar's Autopilot group shows, and whether closing the
	// window only hides it. Optional: without it, the menu has no such group, and the
	// window hides on close only while the icon shows.
	Autopilot Autopilot

	// Security is what the menu bar's Security group shows: the Security tab's cards that
	// still ask something of the user. Optional: without it, the menu has no such group.
	Security Security

	// Browser opens a web page in the user's browser, as the menu bar's Download X Manually…
	// does. Optional: without it, the page isn't opened, which is logged.
	Browser URLOpener

	// Exit ends the process with a status, once a restart to update whose quit was held has
	// shut the shell down in order. It defaults to os.Exit.
	Exit func(code int)

	// Workers run in the background from Start until Stop, started in this order.
	Workers []Worker

	// Deferred is work kept off the cold start: it starts once, when the window reports
	// its first paint, or DeferredFallback after launch when it never does, and never in
	// a startup measurement. Each Run returns when its work is done or its context ends,
	// and Stop waits for it as for the workers.
	Deferred []Worker

	// Data is what Stop closes last, once the background work is done: the database.
	Data io.Closer

	// Banners is asked at launch to allow notifications, or, while the first-run setup
	// shows, once it ends. Nil means this build cannot show them, and nothing is asked.
	Banners Authorizer

	// QuitGuard holds a quit while it reports work going, until the user confirms. Nil
	// means nothing holds a quit.
	QuitGuard QuitGuard

	// Clock times the menu bar's snooze ends. It defaults to the system clock.
	Clock clock.Clock

	// Stdout gets a startup measurement's timing line. It defaults to discarding.
	Stdout io.Writer

	// Logger receives what the shell cannot report as an error: a setting it could not
	// read and fell back from, a failed refresh or menu bar redraw, and a startup
	// measurement that never painted. Without it they are not logged.
	Logger *slog.Logger

	// MeasureStartup makes this run a startup measurement: the first paint is printed to
	// Stdout and quits the app, a run that never paints quits failing after
	// MeasureTimeout, and nothing asks to allow banners.
	MeasureStartup bool

	// StopTimeout and MeasureTimeout default to DefaultStopTimeout and
	// DefaultMeasureTimeout.
	StopTimeout    time.Duration
	MeasureTimeout time.Duration
}

// Shell connects the services to the desktop runtime. It is the services' event.Sink:
// window events go on to the page, an inbox change redraws the menu bar, a theme or menu
// bar change reaches the window and the icon, and the first paint ends a startup
// measurement. It runs the background work, tracked so Stop can wait for it, and keeps
// the menu bar icon current with one redraw at a time.
//
// The desktop runtime calls Start once the app starts, Launched once it has launched,
// and Stop when it shuts down.
type Shell struct {
	frontend  Frontend
	window    Window
	tray      Tray
	app       App
	inbox     Inbox
	settings  Settings
	sessions  Sessions
	updates   Updates
	autopilot Autopilot
	security  Security
	browser   URLOpener
	exit      func(code int)
	workers   []Worker
	deferred  []Worker
	data      io.Closer
	banners   Authorizer
	guard     QuitGuard
	clock     clock.Clock
	stdout    io.Writer
	logger    *slog.Logger
	measure   bool

	stopTimeout    time.Duration
	measureTimeout time.Duration

	// lifetime is canceled when the shell stops, which ends the background work. The
	// shell lives as long as the app, so its work's context is part of it.
	lifetime context.Context //nolint:containedctx // the app's lifetime, which outlives every call
	cancel   context.CancelFunc
	unlink   func() bool

	// stopping is set once Stop begins, under mu; it is read without the lock too.
	stopping atomic.Bool

	// mu guards the fields below, and adds work only before Stop waits for it.
	mu       sync.Mutex
	started  bool
	work     sync.WaitGroup
	trayOn   bool
	snooze   *time.Timer
	measured *time.Timer

	// updateNote is what the menu bar last asked of the update, whose status line shows
	// for a minute.
	updateNote menubar.UpdateNote

	// moves counts the moves to Applications under way, each holding every quit
	// (HoldQuit), and quitHeld records a quit asked for while one ran, which goes ahead
	// once the last lets go.
	moves    int
	quitHeld bool

	// deferStarted is set once the deferred work has started, and deferTimer is its
	// fallback, armed at launch.
	deferStarted bool
	deferTimer   *time.Timer

	// redraw holds one pending ask to redraw the menu bar: asks that come while one is
	// pending fold into it. full is set by an ask for a whole redraw, which every ask but
	// a sessions change is.
	redraw chan struct{}
	full   atomic.Bool

	// drawn reports that the menu was drawn, and drawnWaiting, drawnEnded, and drawnUpdates
	// are the rows of the sessions waiting for the user, the line of those that ended
	// together, and the update's rows it was drawn with, so a sessions or update change that
	// leaves them as they were redraws nothing. Only the redraw loop touches them.
	drawn          bool
	drawnWaiting   []menubar.Waiting
	drawnEnded     menubar.EndedTogether
	drawnUpdates   menubar.Updates
	drawnAutopilot menubar.Autopilot
	drawnSecurity  menubar.Security

	// autopilotMenu is Autopilot's state as last read, which the menu bar's group is drawn
	// from; only the redraw loop touches it. autopilotAsked is set by an ask to read it
	// again. autopilotKeeps and autopilotPaused are what it last said of keeping the app
	// running and of Pause Autopilot, which the window's close and the menu's Pause row
	// read.
	autopilotMenu   menubar.AutopilotState
	autopilotAsked  atomic.Bool
	autopilotKeeps  atomic.Bool
	autopilotPaused atomic.Bool

	// securityMenu is the Security tab's cards as last read, which the menu bar's group is
	// drawn from; only the redraw loop touches it. securityAsked is set by an ask to read
	// them again, and securityOn is whether the last read found the switch on.
	securityMenu  menubar.SecurityState
	securityAsked atomic.Bool
	securityOn    atomic.Bool

	// quitConfirmed is set once the user chose to stop the runs and quit, or asked for a
	// reset, which lets every later quit through.
	quitConfirmed atomic.Bool

	// restarting is set while a restart to update lets every quit through, whatever runs
	// go: its installer quits the app once the update's helper stands by, and a quit held
	// back would leave the helper to open the app again beside the new one. A restart that
	// fails clears it.
	restarting atomic.Bool

	// finishing is set once a restart to update's quit was held: the shell sees the app out
	// (seeOut), once.
	finishing atomic.Bool

	// relaunch is set once the user asked for a reset: the app quits and opens again,
	// and its next start carries the reset out.
	relaunch atomic.Bool

	// reopen is the bundle to open once the app has quit, the copy a move to Applications
	// made or found, or nil: the last asked for, opened once (RelaunchCommand), and
	// forgotten when the user keeps the app running at the quit's question.
	reopen atomic.Pointer[string]

	// bannersHeld is set while the first-run setup shows at launch, which holds the
	// question to allow banners until it ends, and bannersAsked once the question is asked.
	bannersHeld  atomic.Bool
	bannersAsked atomic.Bool

	timedOut atomic.Bool
	stopOnce sync.Once
	closeErr error
}

// New returns a Shell over cfg that has not started.
func New(cfg Config) *Shell {
	lifetime, cancel := context.WithCancel(context.Background())

	s := &Shell{
		frontend: cfg.Frontend, window: cfg.Window, tray: cfg.Tray, app: cfg.App,
		inbox: cfg.Inbox, settings: cfg.Settings, sessions: cfg.Sessions, updates: cfg.Updates, autopilot: cfg.Autopilot,
		security: cfg.Security,
		workers:  cfg.Workers,
		deferred: cfg.Deferred,
		data:     cfg.Data, banners: cfg.Banners, guard: cfg.QuitGuard,
		browser: cfg.Browser, exit: cfg.Exit,
		clock: clock.Or(cfg.Clock), stdout: orDiscard(cfg.Stdout), logger: logging.Or(cfg.Logger),
		measure: cfg.MeasureStartup, stopTimeout: cfg.StopTimeout, measureTimeout: cfg.MeasureTimeout,
		lifetime: lifetime, cancel: cancel, redraw: make(chan struct{}, 1),
	}

	if s.exit == nil {
		s.exit = os.Exit
	}

	if s.stopTimeout <= 0 {
		s.stopTimeout = DefaultStopTimeout
	}

	if s.measureTimeout <= 0 {
		s.measureTimeout = DefaultMeasureTimeout
	}

	return s
}

// Start starts the background work: the menu bar's redraws, then each worker in order.
// It runs once; a later call, or one after Stop, does nothing. When ctx ends, the work
// ends with it, as it does when the shell stops.
func (s *Shell) Start(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.started || s.stopping.Load() {
		return
	}

	s.started = true
	s.unlink = context.AfterFunc(ctx, s.cancel)

	s.goLocked(s.redrawTray)

	// Autopilot's state is read once at the start, whether or not the icon shows: the
	// window's close asks it too. So is the Security tab's, for the menu bar's group.
	if s.autopilot != nil {
		s.askAutopilot()
	}

	if s.security != nil {
		s.askSecurity()
	}

	for _, w := range s.workers {
		s.goLocked(w.Run)
	}
}

// Stop shuts the shell down, once, in this order: it drops every later event, stops the
// snooze, measurement, and deferred-work timers, ends the background work and waits for
// it, up to the stop timeout, and then closes the data. It returns the error closing the data
// returned, on this and every later call. It is safe to call without Start.
func (s *Shell) Stop() error {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.stopping.Store(true)
		stopTimer(&s.snooze)
		stopTimer(&s.measured)
		stopTimer(&s.deferTimer)
		unlink := s.unlink
		s.mu.Unlock()

		if unlink != nil {
			unlink()
		}

		s.cancel()
		s.waitForWork()

		if s.data != nil {
			s.closeErr = s.data.Close()
		}
	})

	return s.closeErr
}

// Emit acts on e, until the shell stops: a window event goes on to the page, an inbox
// change also redraws the menu bar, and a sessions, update, or Autopilot change does when
// the sessions waiting for the user, the update's rows, or Autopilot's group read
// otherwise than the menu shows them (Autopilot's is read again for the window's close
// too), a request to reveal an item brings
// the window forward, a theme or menu bar change reaches the window or the icon, the
// first paint ends a startup measurement or starts the deferred work, the user's choice to
// stop the runs and quit quits, the end of the first-run setup asks to allow banners if
// the setup held the question, and a reset the user asked for quits so the app opens
// again. It never waits for a redraw or the quit.
func (s *Shell) Emit(e event.Event) {
	if s.stopping.Load() {
		return
	}

	switch e := e.(type) {
	case event.InboxUpdated, event.SessionsUpdated, event.UpdatesUpdated, event.AutopilotUpdated,
		event.SecurityUpdated:
		s.passOn(e)
	case event.RevealItem:
		s.reveal(e)
	case event.ThemeChanged, event.TextSizeChanged, event.MenuBarChanged:
		s.applySetting(e)
	case event.FirstPaint:
		s.firstPaint(e.Measurement)
		s.startDeferred()
	case event.QuitConfirmed, event.QuitKept, event.SetupFinished, event.ResetRequested, event.UpdateRestartFailed,
		event.UpdateQuitHeld:
		s.appEvent(e)
	case event.WindowEvent:
		s.frontend.Emit(e)
	}
}

// Launched opens the window in the stored theme, at the stored size and text size, on the
// first-run setup when it shows, shows the menu bar icon when it is on, asks once to allow
// banners, unless the setup shows, which holds the question until it ends, arms the
// deferred work's fallback, and starts a startup measurement's timeout. The desktop
// runtime calls it once the app has launched, when the system appearance the System theme
// follows is known. A setting that cannot be read falls back to its default, with a note on
// Stderr.
func (s *Shell) Launched() {
	if s.stopping.Load() {
		return
	}

	setup := s.storedSetupPending()
	s.window.Open(s.storedTheme(), s.storedWindowSize(), s.storedTextSize(), setup)

	if s.storedMenuBar() {
		s.setMenuBar(true)
	}

	// The macOS question, out of the blue the moment the window opens, would come before
	// the user knows what the app does: the setup asks on its Notifications step, and the
	// shell asks as it ends.
	if setup {
		s.bannersHeld.Store(true)
	} else {
		s.askForBannersOnce()
	}

	if s.measure {
		s.startMeasureTimeout()

		return
	}

	s.armDeferred()
}

// ShowWindow brings the window forward, unless the shell is stopping.
func (s *Shell) ShowWindow() {
	if s.stopping.Load() {
		return
	}

	s.window.Show()
}

// RefreshNow refreshes the inbox from GitHub in the background, as the menu bar's Refresh
// Now asks; Stop waits for it. The refresh says when it is stored, and records a failure
// for the window and the menu bar to show, which is also logged.
func (s *Shell) RefreshNow() {
	s.goTracked(func(ctx context.Context) {
		if _, err := s.inbox.Refresh(ctx); err != nil && ctx.Err() == nil {
			s.logger.WarnContext(ctx, "the menu bar's inbox refresh failed", "error", err)
		}
	})
}

// FocusSession brings forward the terminal tab of a session waiting for the user, as its
// row in the menu bar asks, in the background; Stop waits for it. When the tab cannot be
// shown, the session's item is shown in the window instead.
func (s *Shell) FocusSession(id string, itemID int64, url string) {
	s.goTracked(func(ctx context.Context) {
		if s.sessions != nil {
			err := s.sessions.Focus(ctx, id)
			if err == nil || ctx.Err() != nil {
				return
			}

			s.logger.InfoContext(ctx, "could not show the session's terminal; showing its item", "error", err)
		}

		s.reveal(event.RevealItem{ItemID: itemID, URL: url})
	})
}

// ResumeEndedTogether does what a click on the menu bar's line of the sessions that ended
// together asks: it brings the window forward and asks the page to open the dialog that
// resumes them. Nothing is resumed from the menu: only the dialog's own click does that.
func (s *Shell) ResumeEndedTogether() {
	if s.stopping.Load() {
		return
	}

	s.window.Show()
	s.frontend.Emit(event.EndedTogetherRequested{})
}

// Quit quits the app the normal way, which asks first while runs go in the app
// (ShouldQuit), as the menu bar's Quit does.
func (s *Shell) Quit() {
	s.app.Quit()
}

// ShouldQuit answers the desktop runtime's question whether the app may quit now, which
// every quit asks: the menu's, the menu bar's, the window's close (WindowClosing), the
// system's at a logout, and a restart to update's. A restart to update, and a shell already
// stopping, always go through. Otherwise, while a move to Applications runs (HoldQuit), it
// says no and brings the window forward, where the move shows, and the quit goes ahead once
// the move ends. Else it says yes unless the quit guard reports runs going in the app and
// the user hasn't chosen to stop them; then it brings the window forward, asks the page to
// ask the user, and says no. It runs on the main thread, so it answers at once and does the
// rest in the background.
func (s *Shell) ShouldQuit() bool {
	if s.restarting.Load() || s.stopping.Load() {
		return true
	}

	if s.heldForMove() {
		s.goTracked(func(context.Context) {
			s.window.Show()
		})

		return false
	}

	if s.guard == nil || s.quitConfirmed.Load() || !s.guard.Active() {
		return true
	}

	s.goTracked(func(context.Context) {
		s.window.Show()
		s.frontend.Emit(event.QuitRequested{})
	})

	return false
}

// HidesOnClose reports whether closing the window only hides it, keeping the app running,
// while the app is not quitting: while the menu bar icon shows, and while Autopilot has a
// routine switched on or an agent run going, whatever the icon setting, since quitting
// would quietly stop them. The Dock icon brings the window back. The window's close asks
// it (WindowClosing), which answers at once, so it reads only what the shell last read.
func (s *Shell) HidesOnClose() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return !s.stopping.Load() && (s.trayOn || s.autopilotKeeps.Load())
}

// Stopping reports whether Stop has begun. Work the desktop runtime queued before then
// checks it, so nothing is drawn once the app is shutting down.
func (s *Shell) Stopping() bool {
	return s.stopping.Load()
}

// TimedOut reports whether a startup measurement gave up waiting for the first paint;
// the run then exits with a failure status.
func (s *Shell) TimedOut() bool {
	return s.timedOut.Load()
}

// Relaunching reports whether the app quits to open again, as a reset the user asked for
// does: the desktop runtime opens the app again once it has shut down (see
// RelaunchCommand).
func (s *Shell) Relaunching() bool {
	return s.relaunch.Load()
}

// appEvent acts on what the user decided about the app itself: to stop the runs and quit,
// to keep it running, which forgets the copy a move asked to open once it quits, that the
// first-run setup ended, or to start over, which quits so the app opens again. A restart to
// update's confirmation only lets the quit through, which its installer makes, until the
// restart fails.
func (s *Shell) appEvent(e event.Event) {
	switch e := e.(type) {
	case event.QuitConfirmed:
		if e.Restarting {
			s.restarting.Store(true)

			return
		}

		s.quitAnyway()
	case event.QuitKept:
		s.reopen.Store(nil)
	case event.UpdateRestartFailed:
		s.restarting.Store(false)
	case event.UpdateQuitHeld:
		s.finishRestart(e.HelperStarted)
	case event.SetupFinished:
		s.setupFinished()
	case event.ResetRequested:
		s.relaunch.Store(true)
		s.quitAnyway()
	}
}

// passOn passes a change the menu bar shows on to the page, then asks for the menu bar to
// be redrawn: in full for the inbox, when its rows read otherwise for the sessions and
// the update, from Autopilot's state read again for Autopilot, and from the Security tab's
// cards read again for the tab, and, while its switch is on, for the inbox, the sessions,
// and Autopilot too, whose changes its rows read.
func (s *Shell) passOn(e event.Event) {
	switch e := e.(type) {
	case event.InboxUpdated:
		s.frontend.Emit(e)
		s.askSecurityIfOn()
		s.askRedraw()
	case event.SessionsUpdated:
		s.frontend.Emit(e)
		s.askSecurityIfOn()
		s.askChangedRedraw()
	case event.UpdatesUpdated:
		s.frontend.Emit(e)
		s.askChangedRedraw()
	case event.AutopilotUpdated:
		s.frontend.Emit(e)
		s.askSecurityIfOn()
		s.askAutopilot()
	case event.SecurityUpdated:
		s.frontend.Emit(e)
		s.askSecurity()
	}
}

// applySetting brings a theme, text size, or menu bar change to the window or the icon.
func (s *Shell) applySetting(e event.Event) {
	switch e := e.(type) {
	case event.ThemeChanged:
		s.window.SetTheme(settings.Theme(e.Theme))
	case event.TextSizeChanged:
		s.window.SetTextSize(settings.TextSize(e.Size))
	case event.MenuBarChanged:
		s.setMenuBar(e.On)
	}
}

// armDeferred starts the deferred work DeferredFallback from now, in case the window
// never reports its first paint.
func (s *Shell) armDeferred() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopping.Load() || s.deferStarted || s.deferTimer != nil || len(s.deferred) == 0 {
		return
	}

	s.deferTimer = time.AfterFunc(DeferredFallback, s.startDeferred)
}

// startDeferred starts the deferred work, once, tracked so Stop waits for it; never in a
// startup measurement, and never once the shell is stopping.
func (s *Shell) startDeferred() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.measure || s.deferStarted || s.stopping.Load() {
		return
	}

	s.deferStarted = true
	stopTimer(&s.deferTimer)

	for _, w := range s.deferred {
		s.goLocked(w.Run)
	}
}

// goTracked runs fn in the background under the shell's lifetime, tracked so Stop waits
// for it. Once the shell is stopping it runs nothing.
func (s *Shell) goTracked(fn func(ctx context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.goLocked(fn)
}

// goLocked is goTracked for a caller that holds mu.
func (s *Shell) goLocked(fn func(ctx context.Context)) {
	if s.stopping.Load() {
		return
	}

	s.work.Go(func() { fn(s.lifetime) })
}

// waitForWork waits for the tracked work to return, up to the stop timeout.
func (s *Shell) waitForWork() {
	done := make(chan struct{})

	go func() {
		s.work.Wait()
		close(done)
	}()

	timeout := time.NewTimer(s.stopTimeout)
	defer timeout.Stop()

	select {
	case <-done:
	case <-timeout.C:
	}
}

// reveal brings the window forward and, when the request names an item, its URL, a run,
// what Autopilot's tab opens at, or a notification to mark read, asks the page to show it.
func (s *Shell) reveal(r event.RevealItem) {
	s.window.Show()

	if !r.Named() {
		return
	}

	s.frontend.Emit(r)
}

// storedTheme is the stored theme, or the default when it cannot be read.
func (s *Shell) storedTheme() settings.Theme {
	theme, err := s.settings.Theme(s.lifetime)
	if err != nil {
		s.logger.Warn("could not read the theme; following the system", "error", err)

		return settings.DefaultTheme
	}

	return theme
}

// storedWindowSize is the stored window size, or the default when it cannot be read.
func (s *Shell) storedWindowSize() settings.WindowSize {
	size, err := s.settings.WindowSize(s.lifetime)
	if err != nil {
		s.logger.Warn("could not read the window size; opening at the default", "error", err)

		return settings.DefaultWindowSize()
	}

	return size
}

// storedTextSize is the stored text size, or the default when it cannot be read.
func (s *Shell) storedTextSize() settings.TextSize {
	size, err := s.settings.TextSize(s.lifetime)
	if err != nil {
		s.logger.Warn("could not read the text size; opening at the default", "error", err)

		return settings.DefaultTextSize
	}

	return size
}

// storedSetupPending reports whether the first-run setup shows, or that it doesn't when
// that cannot be read, so a passing problem never traps the user in it.
func (s *Shell) storedSetupPending() bool {
	pending, err := s.settings.SetupPending(s.lifetime)
	if err != nil {
		s.logger.Warn("could not read whether the setup shows; opening the inbox", "error", err)

		return false
	}

	return pending
}

// storedMenuBar is the stored menu bar setting, or the default when it cannot be read.
func (s *Shell) storedMenuBar() bool {
	on, err := s.settings.MenuBar(s.lifetime)
	if err != nil {
		s.logger.Warn("could not read the menu bar setting; showing the icon", "error", err)

		return settings.DefaultMenuBar
	}

	return on
}

// askForBannersOnce asks the user, the first time, to allow notifications, once per run
// and never in a startup measurement. The question waits for the user, for minutes if need
// be, and touches nothing Stop closes, so it runs apart from the tracked work: quitting
// never waits for it.
func (s *Shell) askForBannersOnce() {
	if s.banners == nil || s.measure || !s.bannersAsked.CompareAndSwap(false, true) {
		return
	}

	go s.askForBanners()
}

// askForBanners asks the user, the first time, to allow notifications.
func (s *Shell) askForBanners() {
	if _, err := s.banners.Authorize(); err != nil {
		s.logger.Warn("could not ask to show notifications", "error", err)
	}
}

// setupFinished asks to allow banners once the first-run setup ends, when it held the
// question at launch, so a user who skipped its Notifications step is still asked as they
// land in the inbox. A setup run again from Settings held nothing, and asks nothing.
func (s *Shell) setupFinished() {
	if s.bannersHeld.CompareAndSwap(true, false) {
		s.askForBannersOnce()
	}
}

// quitAnyway lets every later quit through and quits, in the background: the quit stops
// the shell, which waits for its tracked work, so the quit is not tracked work itself.
func (s *Shell) quitAnyway() {
	s.quitConfirmed.Store(true)

	go s.app.Quit()
}

// startMeasureTimeout quits a startup measurement that has not painted in time.
func (s *Shell) startMeasureTimeout() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopping.Load() || s.measured != nil {
		return
	}

	s.measured = time.AfterFunc(s.measureTimeout, s.measureTimedOut)
}

// measureTimedOut quits a startup measurement that never painted, failing.
func (s *Shell) measureTimedOut() {
	if s.stopping.Load() {
		return
	}

	s.timedOut.Store(true)
	s.logger.Error("the startup measurement failed", "error", ErrNoFirstPaint)
	s.app.Quit()
}

// firstPaint ends a startup measurement: it prints the timing line and quits.
func (s *Shell) firstPaint(m timing.Measurement) {
	if !s.measure {
		return
	}

	_, _ = fmt.Fprintln(s.stdout, m)

	s.app.Quit()
}

// stopTimer stops the timer *t, if one is set, and clears it.
func stopTimer(t **time.Timer) {
	if *t != nil {
		(*t).Stop()
		*t = nil
	}
}

// orDiscard returns w, or io.Discard for nil.
func orDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}

	return w
}
