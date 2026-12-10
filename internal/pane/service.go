package pane

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var (
	// ErrRunning is the cause of a switch Service refused to turn off because Pane may be
	// running: it rewrites its own config while it runs.
	ErrRunning = errors.New("the Pane app may be running, and it rewrites its config while it runs")

	// ErrStarting is the cause of a switch Service refused to turn off because a launch is
	// starting Pane, which reads its config as it starts.
	ErrStarting = errors.New("the Pane app is starting for a launch")
)

// statusWait is how long Status, and a turn-off's check that Pane is quit, wait for Pane to
// answer. A Pane that takes longer is running but not answering.
const statusWait = 3 * time.Second

// The words of what Service can't read or change, or won't. Each says what to do.
const (
	appWords = "Pane's version can't be read from its Info.plist, so it can't be checked. Reinstall Pane." //nolint:gosec // words, not a credential

	configWords = "Pane's settings file, ~/.pane/config.json, can't be read: it must be an ordinary file under 1 MiB " +
		"holding one JSON object. Repair it while Pane is quit."

	neverStartedWords = "Pane hasn't written its settings file yet. Open Pane once, quit it, then try again."

	notInstalledWords = "Pane isn't installed, so it has nothing to turn off."

	startingWords = "Pane is starting for a launch. Try again in a moment."
)

// Status is what Settings → Pane shows of Pane: whether it is installed, new enough, and
// running, the switches of its config the app reads, and the login shell it types into.
type Status struct {
	// Installed is whether Pane.app is in one of the folders apps install in, TooOld whether
	// it is older than MinVersion, and Version its version as Info.plist writes it.
	Installed bool   `json:"installed"`
	TooOld    bool   `json:"tooOld"`
	Version   string `json:"version"`

	// Running is whether Pane answers now, within three seconds, and NotAnswering whether it
	// seems to run without answering: a timeout, a closed connection, an answer that can't be
	// read, or its process listed while its CLI finds no Pane. A Pane too old is never asked,
	// as a launch never asks it, and reads as neither.
	Running      bool `json:"running"`
	NotAnswering bool `json:"notAnswering"`

	// Known is whether Pane's config was read. Before Pane's first start it is false, and the
	// switches below are Pane's defaults, which that start applies. ConfigError, when the
	// config can't be read, says why, worded for the window; Known is false and the switches
	// are all off then.
	Known       bool   `json:"known"`
	ConfigError string `json:"configError"`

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
// runner, environment, home, and folders, and its Starting lock), asks Pane only whether it
// runs, and never turns a setting of Pane's on.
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
// the login shell. A Pane that isn't installed or was never started, and a config that can't
// be read, are a status, not an error; an Info.plist it can't read is an error, worded for
// the window.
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
		st.Running, st.NotAnswering = s.answers(ctx)
	}

	st.Shell = LoginShell(ctx, s.pane.Env, s.pane.runner())
	st.ShellSupported = ShellSupported(st.Shell)
	st.readConfig(s.pane.Home)

	return st, nil
}

// TurnOffAnalytics turns off Pane's "Allow product analytics", and returns the status
// after. It refuses for a Pane older than MinVersion, which can turn its analytics back on
// by itself, and unless Pane is certainly quit (Client.Quit).
func (s *Service) TurnOffAnalytics(ctx context.Context) (Status, error) {
	return s.turnOff(ctx, SwitchAnalytics, "Privacy")
}

// TurnOffAttribution turns off Pane as the committer in its terminals and the footer its
// commit button adds, and returns the status after. It refuses unless Pane is certainly quit
// (Client.Quit).
func (s *Service) TurnOffAttribution(ctx context.Context) (Status, error) {
	return s.turnOff(ctx, SwitchAttribution, "Worktrees & Git")
}

// answers asks Pane whether it runs: running when it answers, and not answering when it seems
// to run but didn't (Quit's reading of the failure). With no shim, Pane has never started and
// nothing is asked.
func (s *Service) answers(ctx context.Context) (running, notAnswering bool) {
	c := s.client()
	if !shimReady(c.Shim) {
		return false, false
	}

	_, err := c.Repos(ctx)
	if err == nil {
		return true, false
	}

	return false, !c.quitAfter(ctx, err)
}

// client is the client of the Pane a launch opens in, whose reads wait statusWait.
func (s *Service) client() Client {
	c := s.pane.client()
	c.ReadTimeout = statusWait

	return c
}

// readConfig fills in the switches from Pane's config under home: as read (Known), Pane's
// defaults before its first start, or, when it can't be read, ConfigError's words and every
// switch off.
func (st *Status) readConfig(home string) {
	set, err := ReadSettings(home)

	switch {
	case errors.Is(err, ErrNeverStarted):
		set = Defaults()
	case err != nil:
		st.ConfigError = configWords

		return
	default:
		st.Known = true
	}

	st.Analytics, st.Attribution, st.Footer, st.Notify = set.Analytics, set.Attribution, set.Footer, set.Notify
	st.RepoAgentsMd, st.AutoPause, st.AutoPauseHours = set.RepoAgentsMd, set.AutoPause, set.AutoPauseHours
}

// turnOff turns the switch off once Pane is certainly quit and no launch is starting it, and
// returns the fresh status. tab is the tab of Pane's settings that has the switch, for the
// words of a refusal.
func (s *Service) turnOff(ctx context.Context, which Switch, tab string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.mayTurnOff(which); err != nil {
		return Status{}, err
	}

	if err := s.write(ctx, which, tab); err != nil {
		return Status{}, err
	}

	return s.Status(ctx)
}

// mayTurnOff refuses a turn-off for a Pane that isn't installed (a config it left behind
// needs no change) or whose version can't be read, and the analytics' for a Pane too old,
// which can turn its analytics back on by itself (2.4.212 to 2.4.220).
func (s *Service) mayTurnOff(which Switch) error {
	_, err := Locate(s.pane.Dirs...)

	_, old := errors.AsType[TooOldError](err)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotInstalled):
		return uierr.New(notInstalledWords, err)
	case old && which == SwitchAnalytics:
		return uierr.New(fmt.Sprintf("Update Pane first: before %s Pane can turn its analytics back on by itself.",
			MinVersion), err)
	case old:
		return nil
	}

	return uierr.New(appWords, err)
}

// write turns the switch off in Pane's config while it holds the launcher's Starting lock,
// which it never waits for: a launch starting Pane refuses the turn-off at once. Then it checks
// that Pane is quit.
func (s *Service) write(ctx context.Context, which Switch, tab string) error {
	if s.pane.Starting != nil {
		if !s.pane.Starting.TryLock() {
			return uierr.New(startingWords, ErrStarting)
		}

		defer s.pane.Starting.Unlock()
	}

	if !s.client().Quit(ctx) {
		return uierr.New("Quit Pane first: it rewrites its settings while it runs. Or turn this off in "+
			"Pane → Settings → "+tab+".", ErrRunning)
	}

	err := TurnOff(s.pane.Home, which)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrAnalyticsShape):
		return uierr.New(fmt.Sprintf("Pane's analytics setting isn't one %s can change. Turn it off in Pane → Settings → "+
			"Privacy instead.", brand.Name), err)
	case errors.Is(err, ErrNeverStarted):
		return uierr.New(neverStartedWords, err)
	case errors.Is(err, ErrUnreadable):
		return uierr.New(configWords, err)
	}

	return uierr.New("Pane's settings file couldn't be saved. Turn this off in Pane → Settings → "+tab+" instead.", err)
}
