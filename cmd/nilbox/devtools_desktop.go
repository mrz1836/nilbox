//go:build desktop && devtools

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/mrz1836/nilbox/internal/core"
	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/store"
)

const (
	// devLogSize, devEventSize, devConsoleSize, devTrailSize, and devNoteSize are how many
	// log records, events, console lines, steps of the user's trail, and notes the user
	// left on elements (each with a picture of the window) the inspector keeps.
	devLogSize     = 5000
	devEventSize   = 2000
	devConsoleSize = 2000
	devTrailSize   = 1000
	devNoteSize    = 50
)

// errNoSnapshot is returned when the web view gave no picture back.
var errNoSnapshot = errors.New("the web view took no picture")

// devKit is the inspector a build from source carries (internal/devtools), which only a
// build with the devtools tag compiles in; a release's devKit (nodevtools_desktop.go)
// does nothing. From the moment the app starts it keeps the log, every record from Debug
// up, and the events the services emit; once the window opens, the agent it runs in the
// page on every load keeps the page's console and the user's trail; and it answers the
// magex inspect:* targets on a socket in the data directory.
type devKit struct {
	logs    *devtools.Feed[devtools.LogEntry]
	events  *devtools.Feed[devtools.EventEntry]
	page    *devtools.Page
	started time.Time

	// window is the app's main window, the first it opens, once it has.
	window atomic.Pointer[application.WebviewWindow]

	// samples are the Security tab's sample alerts, which magex inspect:security puts in
	// and takes out, nil until the inspector starts.
	samples *devtools.SecuritySamples

	// sizes are the sample data's sizes a sandbox runs on (devtools.ReadSampleSizes), which
	// start puts the Security tab's sample alerts in at; nil on any other data.
	sizes *devtools.SampleSizes

	// cancel stops the server, and done closes once it has stopped; both nil until it
	// starts.
	cancel context.CancelFunc
	done   chan struct{}
}

// newDevKit returns the inspector, keeping nothing yet. Each note the user leaves in the
// page keeps a picture of the main window.
func newDevKit() *devKit {
	k := &devKit{
		logs:    devtools.NewFeed[devtools.LogEntry](devLogSize),
		events:  devtools.NewFeed[devtools.EventEntry](devEventSize),
		page:    devtools.NewPage(devConsoleSize, devTrailSize, devNoteSize, time.Now),
		started: time.Now(),
	}

	k.page.AttachShot(k.shot)

	return k
}

// logger returns logger, its records kept by the inspector too, from Debug up, whatever
// level logger writes at.
func (k *devKit) logger(logger *slog.Logger) *slog.Logger {
	return slog.New(slog.NewMultiHandler(logger.Handler(), devtools.NewLogHandler(k.logs)))
}

// sink returns next, each event kept by the inspector before next hears it.
func (k *devKit) sink(next event.Sink) event.Sink {
	return devtools.Tee(next, k.events, time.Now)
}

// configure has the app hand the inspector each message its page posts, the agent's
// among them; the page posts none other.
func (k *devKit) configure(opts *application.Options) {
	opts.RawMessageHandler = func(_ application.Window, message string, origin *application.OriginInfo) {
		if origin != nil && !origin.IsMainFrame {
			return
		}

		k.page.Receive(message)
	}
}

// sampleMode has a build from source on a sandbox that magex app:fresh, or app:dev fresh=true,
// opened with sample sizes run on sample data, offline (opts.Samples): the inbox reads
// devtools.InboxSamples with a token of their own, the pictures are made up, and every other
// request to GitHub is refused; start then stands the Security tab's sample alerts in. Every
// start reads the sizes again, so the app stays on the samples when it opens again on the
// sandbox. The user's own data, and a sandbox without sizes, run as they would; sizes that
// can't be read are logged, and leave the sandbox so.
func (k *devKit) sampleMode(l launch, opts *core.Options) {
	if l.sandbox == "" {
		return
	}

	sizes, ok, err := devtools.ReadSampleSizes(l.paths.Root)
	if err != nil {
		l.logger.Warn("the sandbox's sample sizes can't be read, so it runs on GitHub", "error", err)

		return
	}

	if !ok {
		return
	}

	box, err := devtools.NewInboxSamples(sizes.Inbox, time.Now)
	if err != nil {
		l.logger.Warn("the sample inbox can't be made, so the sandbox runs on GitHub", "error", err)

		return
	}

	opts.Samples = &core.Samples{Inbox: box, Tokens: devtools.SampleTokens{}, Pictures: devtools.SamplePictures{}}
	k.sizes = &sizes

	l.logger.Info("the app runs on sample data, sending nothing to GitHub",
		"inbox", sizes.Inbox, "alerts", sizes.Alerts, "repos", sizes.Repos)
}

// start reads back the notes the user left and their choice of whether pointing may
// start, kept in the inspector's folder in the data directory, runs the agent in the main
// window's page on every load, and answers the inspector's clients on the socket in the
// data directory until stop, standing the Security tab's sample alerts in for the core's
// own when asked, and at once on sample data (putSamplesIn). A socket it can't listen on,
// such as one another running copy answers on, leaves the inspector off, which it logs, and
// the Security tab without its samples.
func (k *devKit) start(app *application.App, l launch, c *core.Core) {
	if err := k.page.Open(devtools.InspectorDir(l.paths.Root), l.logger); err != nil {
		l.logger.Warn("the inspector couldn't read back all it keeps", "error", err)
	}

	app.Window.OnCreate(func(w application.Window) {
		window, ok := w.(*application.WebviewWindow)
		if !ok || !k.window.CompareAndSwap(nil, window) {
			return
		}

		k.page.Attach(window.ExecJS)
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			window.ExecJS(k.page.Agent())
		})
	})

	socket := devtools.SocketPath(l.paths.Root)
	ctx, cancel := context.WithCancel(context.Background())

	ln, err := devtools.Listen(ctx, socket)
	if err != nil {
		cancel()
		l.logger.Warn("the inspector is off: it can't listen on its socket", "socket", socket, "error", err)

		return
	}

	k.samples = devtools.NewSecuritySamples(c.Security, devtools.InspectorDir(l.paths.Root), time.Now)
	server := devtools.NewServer(devtools.Config{
		Logs:     k.logs,
		Events:   k.events,
		Page:     k.page,
		Database: devDatabase{path: l.paths.DB},
		Shot:     k.shot,
		About:    func() devtools.About { return k.about(l, socket) },
		Samples:  k.samples,
	})

	k.cancel, k.done = cancel, make(chan struct{})

	go func() {
		defer close(k.done)

		if serveErr := server.Serve(ctx, ln); serveErr != nil {
			l.logger.Warn("the inspector stopped", "error", serveErr)
		}
	}()

	l.logger.Info("the inspector listens; magex inspect:status talks to it", "socket", socket)

	if k.sizes != nil {
		k.putSamplesIn(context.Background(), l, c)
	}
}

// putSamplesIn stands the Security tab's sample alerts in at the sandbox's sizes, then turns
// Security alerts (beta) on, reads them with it on, and finishes the first-run setup, so the
// window opens on the samples, the inbox and the Security tab both. It runs before the app
// does, before any sweep can: the samples go in first and the switch only once they are, so
// no sweep ever reads the sandbox's own repositories, and the setup is finished before the
// window reads it, which it does once, as it opens.
func (k *devKit) putSamplesIn(ctx context.Context, l launch, c *core.Core) {
	state, err := k.samples.Set(ctx, true, k.sizes.Security())
	if err != nil {
		l.logger.Warn("the Security tab's sample alerts couldn't go in", "error", err)

		return
	}

	// The samples went in with two reads, which read nothing while the switch was off.
	if !state.Enabled && !switchSamplesOn(ctx, l, c) {
		return
	}

	setup, err := c.Setup.State(ctx)
	if err == nil && !setup.Done {
		_, err = c.Setup.Finish(ctx)
	}

	if err != nil {
		l.logger.Warn("the first-run setup couldn't be finished for the samples", "error", err)
	}
}

// switchSamplesOn turns Security alerts (beta) on, once the samples are in, and reads them
// twice, as they went in, now that a read reads them. It reports whether the switch is on.
func switchSamplesOn(ctx context.Context, l launch, c *core.Core) bool {
	if _, err := c.Settings.SetSecurityEnabled(ctx, true); err != nil {
		l.logger.Warn("Security alerts (beta) couldn't be turned on for the samples", "error", err)

		return false
	}

	for range 2 {
		if _, err := c.Security.CheckNow(ctx); err != nil {
			l.logger.Warn("the Security tab's sample alerts couldn't be read", "error", err)
		}
	}

	return true
}

// menu adds the inspector's item to the menu bar's menu, while the user lets pointing
// start: Point at an Element, which shows the window and turns pointing on there, as ⌥⌘P
// does in the window.
func (k *devKit) menu(m *application.Menu, show func()) {
	if !k.page.State().Enabled {
		return
	}

	m.AddSeparator()
	m.Add("Point at an Element").SetAccelerator("OptionOrAlt+CmdOrCtrl+P").OnClick(func(*application.Context) {
		show()

		_ = k.page.StartPointing()
	})
}

// redrawMenu has redraw draw the menu bar's menu again each time the user turns pointing
// on or off, which adds or takes away the inspector's item.
func (k *devKit) redrawMenu(redraw func()) {
	var last atomic.Bool

	last.Store(k.page.State().Enabled)

	k.page.OnChange(func(state devtools.InspectorState) {
		if last.Swap(state.Enabled) != state.Enabled {
			redraw()
		}
	})
}

// stop stops answering, removes the socket, and removes the sample alerts' database.
func (k *devKit) stop() {
	if k.cancel == nil {
		return
	}

	k.cancel()
	<-k.done

	_ = k.samples.Close()
}

// about describes the running app, with its main window once it has opened.
func (k *devKit) about(l launch, socket string) devtools.About {
	about := devtools.About{
		Version: version, Commit: commit, Flavor: buildFlavor(), PID: os.Getpid(), Started: k.started,
		Data: l.paths.Root, Database: l.paths.DB, Logs: l.paths.Logs, Socket: socket,
	}

	if window := k.window.Load(); window != nil {
		bounds := window.Bounds()
		about.Window = devtools.WindowInfo{
			Open: true, Visible: window.IsVisible(), Focused: window.IsFocused(),
			X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: bounds.Height,
		}
	}

	return about
}

// shot takes a picture of the main window as its web view draws it. The web view takes it
// on the main thread, which this waits on from its own; one that takes longer than ctx
// allows is left to finish on its own.
func (k *devKit) shot(ctx context.Context) ([]byte, error) {
	window := k.window.Load()
	if window == nil {
		return nil, devtools.ErrNoWindow
	}

	type picture struct {
		png []byte
		err error
	}

	done := make(chan picture, 1)

	go func() {
		png, err := snapshotWebView(window.NativeWindow())
		done <- picture{png: png, err: err}
	}()

	select {
	case p := <-done:
		return p.png, p.err
	case <-ctx.Done():
		return nil, fmt.Errorf("take a picture of the window: %w", ctx.Err())
	}
}

// devDatabase is the app's database as the inspector reads it, read-only, at path.
type devDatabase struct {
	path string
}

// Query runs one statement that reads.
func (d devDatabase) Query(ctx context.Context, query string, maxRows int) (store.QueryResult, error) {
	return store.ReadOnlyQuery(ctx, d.path, query, maxRows)
}

// Tables lists the tables.
func (d devDatabase) Tables(ctx context.Context) ([]store.TableInfo, error) {
	return store.Tables(ctx, d.path)
}
