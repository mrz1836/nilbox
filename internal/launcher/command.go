package launcher

import (
	"context"
	"errors"
	"io/fs"
	"slices"

	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// ErrNoRunsTerminal is returned when the launch terminal hosts launches and no other
// terminal is installed to open a followed run in.
var ErrNoRunsTerminal = uierr.New("No other terminal is installed to open this in. "+
	"Install one, or choose another terminal in Settings → Launching.", nil)

// CommandOpener opens a script already written into the launch folder, such as a run's
// from terminal.WriteScript, in the runs terminal (RunsTerminal: the launch terminal chosen in
// Settings → Launching, unless that one hosts launches itself), and opens that terminal in
// a folder where the terminal can do so itself. It brings a followed run's tab forward
// again too, in the terminal the run opened in. It is not bound: core hands it to the runs
// that go in the terminal, so the window has no way to open a file or a folder.
type CommandOpener struct {
	service *Service

	// appDirs are the folders terminals are installed in, which decide the runs terminal.
	appDirs []string

	// hosts says which terminals host launches; terminal.HostsLaunches, but for a test.
	hosts func(terminal.ID) bool
}

// NewCommandOpener returns a CommandOpener over the launcher's settings, terminals, and
// launch folder. appDirs are the folders apps are installed in (core passes /Applications
// and ~/Applications), which say whether the runs terminal is installed.
func NewCommandOpener(s *Service, appDirs ...string) *CommandOpener {
	return &CommandOpener{service: s, appDirs: appDirs, hosts: terminal.HostsLaunches}
}

// RunsTerminal returns the terminal followed runs open in, given the launch terminal, the
// runs terminal setting (runs, nil for automatic), and the terminals installed:
//  1. a launch terminal that doesn't host launches, itself, so nothing changes for iTerm2,
//     Warp, or Terminal.app;
//  2. otherwise runs, when it is set and installed;
//  3. otherwise the first installed terminal, in the order installed lists them (All's),
//     that doesn't host launches, which Terminal.app always does;
//  4. otherwise, with none installed (a registry with no drivers), the launch terminal,
//     a host; CommandOpener.RunsTerminal refuses it.
//
// A runs that hosts launches itself is ignored, as the setter refuses it.
func RunsTerminal(launch terminal.ID, runs *terminal.ID, installed []terminal.Choice) terminal.ID {
	return runsTerminal(terminal.HostsLaunches, launch, runs, installed)
}

// runsTerminal is RunsTerminal, with hosts saying which terminals host launches.
func runsTerminal(hosts func(terminal.ID) bool, launch terminal.ID, runs *terminal.ID, installed []terminal.Choice) terminal.ID {
	if !hosts(launch) {
		return launch
	}

	if runs != nil && !hosts(*runs) && slices.ContainsFunc(installed, func(c terminal.Choice) bool {
		return c.ID == *runs && c.Installed
	}) {
		return *runs
	}

	for _, c := range installed {
		if c.Installed && !hosts(c.ID) {
			return c.ID
		}
	}

	return launch
}

// Open opens the script at path, and returns the ID of the terminal it opened it in: the
// runs terminal as it read the settings, which a run records, so the window
// names the terminal the run went to and Focus brings its tab forward there, whatever is
// chosen later. The same registry as a launch's picks the driver, and the driver's errors,
// macOS's Automation refusal (terminal.ErrAutomationDenied) among them, come back as they
// are, with no ID. It opens nothing but a script the app wrote: path must be a regular
// file directly in the launch folder, named as terminal.ScriptWriter names scripts, or it
// is terminal.ErrInvalidScriptPath and nothing is opened.
func (o *CommandOpener) Open(ctx context.Context, path string) (terminal.ID, error) {
	s := o.service

	if err := terminal.CheckScriptFile(s.paths.Launch, path); err != nil {
		return "", err
	}

	driver, err := o.driver(ctx)
	if err != nil {
		return "", err
	}

	if err = driver.Open(ctx, path); err != nil {
		return "", err
	}

	return driver.ID(), nil
}

// Focus brings forward the tab that tab tells in the terminal id, the one a followed run
// recorded it opened in (Open's ID), through the same registry as a launch's, for Show in
// terminal. An empty id, from a run recorded before runs recorded their terminal, is the
// runs terminal now. The registry's and the driver's errors come
// back as they are: terminal.ErrUnknownTerminal for an id it doesn't know,
// terminal.ErrNoFocus for a terminal that can't bring a tab forward, terminal.ErrNoSuchTab
// when no tab runs on the tab's tty, terminal.ErrNoFocusLink when Warp has no link to it,
// and terminal.ErrUnsupportedOS where no terminal can be opened.
func (o *CommandOpener) Focus(ctx context.Context, id terminal.ID, tab terminal.Tab) error {
	s := o.service

	if id == "" {
		var err error

		if id, err = o.RunsTerminal(ctx); err != nil {
			return err
		}
	}

	return s.registry.Focus(ctx, id, tab)
}

// OpenFolder opens the runs terminal in dir, for Open in
// terminal, when that terminal opens a folder itself (its driver is a
// terminal.FolderOpener, as Warp's is): a new tab or window whose own shell starts in dir,
// with nothing run there. It reports whether it opened it.
//
// When the chosen terminal can't (iTerm2, Terminal.app), it opens nothing and returns
// false with no error, and the caller opens the terminal there through a script that
// changes into dir instead, with Open.
//
// On an error it returns false, and the caller opens nothing more. Whichever terminal is
// chosen, dir must be an absolute path with no control characters to a folder that is
// there (terminal.CheckFolder), or it is terminal.ErrInvalidFolder, worded for the window
// when the folder is gone. The settings', the registry's (terminal.ErrUnsupportedOS where
// no terminal can be opened), and the driver's errors come back as they are.
func (o *CommandOpener) OpenFolder(ctx context.Context, dir string) (opened bool, err error) {
	if err = terminal.CheckFolder(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = uierr.New(paths.Tilde(dir, o.service.home)+" isn't there anymore.", err)
		}

		return false, err
	}

	driver, err := o.driver(ctx)
	if err != nil {
		return false, err
	}

	folders, ok := driver.(terminal.FolderOpener)
	if !ok {
		return false, nil
	}

	if err = folders.OpenFolder(ctx, dir); err != nil {
		return false, err
	}

	return true, nil
}

// RunsTerminal returns the terminal followed runs open in now, as the settings and the
// installed terminals are, for whatever words where a run goes (Release's "Runs in"). When
// the launch terminal hosts launches and no other terminal is installed, it is
// ErrNoRunsTerminal (terminal.ErrUnsupportedOS for a registry with no drivers), never the host.
func (o *CommandOpener) RunsTerminal(ctx context.Context) (terminal.ID, error) {
	s := o.service

	prefs, err := s.settings.Get(ctx)
	if err != nil {
		return "", err
	}

	if !o.hosts(prefs.Terminal) {
		return prefs.Terminal, nil
	}

	id := runsTerminal(o.hosts, prefs.Terminal, prefs.RunsTerminal, s.registry.Installed(o.appDirs...))
	if !o.hosts(id) {
		return id, nil
	}

	if len(s.registry.IDs()) == 0 {
		return "", terminal.ErrUnsupportedOS
	}

	return "", ErrNoRunsTerminal
}

// driver returns the driver of the runs terminal, as the settings are now, from the same
// registry as a launch's.
func (o *CommandOpener) driver(ctx context.Context) (terminal.Driver, error) {
	id, err := o.RunsTerminal(ctx)
	if err != nil {
		return nil, err
	}

	return o.service.registry.Get(id)
}
