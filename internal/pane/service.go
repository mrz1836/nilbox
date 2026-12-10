package pane

import (
	"context"
	"errors"
	"sync"

	"github.com/mrz1836/nilbox/internal/uierr"
)

// ErrRunning is the cause of a switch Service refused to turn off because Pane may be
// running: it rewrites its own config while it runs.
var ErrRunning = errors.New("the Pane app may be running, and it rewrites its config while it runs")

// The words of what Service can't read or write. Each says what to do.
const (
	appWords = "Pane's version can't be read from its Info.plist, so it can't be checked. Reinstall Pane." //nolint:gosec // words, not a credential

	configWords = "Pane's settings file, ~/.pane/config.json, can't be read: it must be an ordinary file under 1 MiB " +
		"holding one JSON object. Repair or remove it while Pane is quit."

	neverStartedWords = "Pane hasn't written its settings file yet. Open Pane once, quit it, then try again."
)

// Status is what Settings → Pane shows of Pane: whether it is installed, new enough, and
// running, the switches of its config the app reads, and the login shell it types into.
type Status struct {
	// Installed is whether Pane.app is in one of the folders apps install in, TooOld whether
	// it is older than MinVersion, and Version its version as Info.plist writes it.
	Installed bool   `json:"installed"`
	TooOld    bool   `json:"tooOld"`
	Version   string `json:"version"`

	// Running is whether Pane answers now. A Pane too old to be asked is never asked, and
	// reads as not running.
	Running bool `json:"running"`

	// Known is whether Pane's config was read. It is false before Pane's first start, and
	// the switches below are all off then.
	Known bool `json:"known"`

	// Pane's switches (see Settings): its analytics, itself as the committer in its
	// terminals, its commit button's footer, Notify, writing into repositories' AGENTS.md
	// files, and pausing a pane nobody used for AutoPauseHours.
	Analytics      bool `json:"analytics"`
	Attribution    bool `json:"attribution"`
	Footer         bool `json:"footer"`
	Notify         bool `json:"notify"`
	RepoAgentsMd   bool `json:"repoAgentsMd"`
	AutoPause      bool `json:"autoPause"`
	AutoPauseHours int  `json:"autoPauseHours"`

	// Shell is the login shell Pane types a launch's command into, "" when none was found,
	// and ShellSupported whether the command works in it.
	Shell          string `json:"shell"`
	ShellSupported bool   `json:"shellSupported"`
}

// Service is what Settings → Pane shows of Pane, and the two switches of Pane's config it
// turns off, only while Pane is quit. It reads Pane as a launch finds it (the Launcher's
// runner, environment, home, and folders), asks Pane only whether it runs, and never turns
// a setting of Pane's on.
type Service struct {
	pane Launcher

	// mu keeps one turn-off at a time, so two never write the config over each other.
	mu sync.Mutex
}

// NewService returns the service over l, the Pane a launch opens in.
func NewService(l Launcher) *Service {
	return &Service{pane: l}
}

// Status reads Pane as it is now: its install, whether it answers, its config's switches, and
// the login shell. A Pane that isn't installed, or was never started, is a status, not an
// error; an Info.plist or a config file it can't read is an error, worded for the window.
func (s *Service) Status(ctx context.Context) (Status, error) {
	var st Status

	app, err := Locate(s.pane.Dirs...)

	tooOld, old := errors.AsType[TooOldError](err)

	switch {
	case errors.Is(err, ErrNotInstalled):
	case old:
		st.Installed, st.TooOld, st.Version = true, true, tooOld.Have
	case err != nil:
		return Status{}, uierr.New(appWords, err)
	default:
		st.Installed, st.Version = true, app.Raw
		st.Running = shimReady(shimPath(s.pane.Home)) && s.pane.client().Running(ctx)
	}

	st.Shell = LoginShell(ctx, s.pane.Env, s.pane.runner())
	st.ShellSupported = ShellSupported(st.Shell)

	set, err := ReadSettings(s.pane.Home)

	switch {
	case errors.Is(err, ErrNeverStarted):
	case err != nil:
		return Status{}, uierr.New(configWords, err)
	default:
		st.Known = true
		st.Analytics, st.Attribution, st.Footer, st.Notify = set.Analytics, set.Attribution, set.Footer, set.Notify
		st.RepoAgentsMd, st.AutoPause, st.AutoPauseHours = set.RepoAgentsMd, set.AutoPause, set.AutoPauseHours
	}

	return st, nil
}

// TurnOffAnalytics turns off Pane's "Allow product analytics", and returns the status
// after. It refuses unless Pane is certainly quit (Client.Quit).
func (s *Service) TurnOffAnalytics(ctx context.Context) (Status, error) {
	return s.turnOff(ctx, SwitchAnalytics, "Privacy")
}

// TurnOffAttribution turns off Pane as the committer in its terminals and the footer its
// commit button adds, and returns the status after. It refuses unless Pane is certainly quit
// (Client.Quit).
func (s *Service) TurnOffAttribution(ctx context.Context) (Status, error) {
	return s.turnOff(ctx, SwitchAttribution, "Worktrees & Git")
}

// turnOff turns the switch off once Pane is certainly quit, and returns the fresh status. tab
// is the tab of Pane's settings that has the switch, for the words of a refusal.
func (s *Service) turnOff(ctx context.Context, which Switch, tab string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.pane.client().Quit(ctx) {
		return Status{}, uierr.New("Quit Pane first: it rewrites its settings while it runs. Or turn this off in "+
			"Pane → Settings → "+tab+".", ErrRunning)
	}

	if err := TurnOff(s.pane.Home, which); err != nil {
		switch {
		case errors.Is(err, ErrNeverStarted):
			return Status{}, uierr.New(neverStartedWords, err)
		case errors.Is(err, ErrUnreadable):
			return Status{}, uierr.New(configWords, err)
		}

		return Status{}, uierr.New("Pane's settings file couldn't be saved. Turn this off in Pane → Settings → "+tab+
			" instead.", err)
	}

	return s.Status(ctx)
}
