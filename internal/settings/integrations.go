package settings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/integrationprefs"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prefs/prefval"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// ErrInvalidToolPath is returned for a chosen copy of a tool that is not an executable file.
var ErrInvalidToolPath = errors.New("invalid tool path")

// SetIntegrationEnabled stores how the user set an integration's switch, automatic, on,
// or off, and returns the settings with it. Once it is stored, an
// event.IntegrationsChanged is emitted, so the window hears that the tools' list changed.
func (s *Service) SetIntegrationEnabled(ctx context.Context, id integrationprefs.ID, state integrationprefs.Switch,
) (Settings, error) {
	values, err := checkIntegrationSwitch(id, state)
	if err != nil {
		return Settings{}, err
	}

	return s.saveIntegrations(ctx, values, event.IntegrationsChanged{})
}

// checkIntegrationSwitch refuses an integration this build doesn't know and a switch that
// isn't one, and returns its write.
func checkIntegrationSwitch(id integrationprefs.ID, state integrationprefs.Switch) (map[string]string, error) {
	if !id.Valid() {
		return nil, fmt.Errorf("%w: %q", integrationprefs.ErrUnknownIntegration, id)
	}

	stored, err := integrationprefs.EncodeSwitch(state)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", err, state)
	}

	return map[string]string{integrationprefs.KeyEnabled(id): stored}, nil
}

// SetIntegrationPath stores the copy of a tool the user chose, and returns the settings
// with it: an absolute or ~-relative path to an executable file, stored cleaned and
// absolute, or "" to use the copy the user's shell finds. Once it is stored, an
// event.IntegrationsChanged is emitted, so the integrations detect the tools again.
func (s *Service) SetIntegrationPath(ctx context.Context, id integrationprefs.ID, path string) (Settings, error) {
	values, err := s.checkIntegrationPath(id, path)
	if err != nil {
		return Settings{}, err
	}

	return s.saveIntegrations(ctx, values, event.IntegrationsChanged{CopyChosen: true})
}

// checkTool refuses an integration this build doesn't know and one that isn't a tool.
func checkTool(id integrationprefs.ID) error {
	switch {
	case !id.Valid():
		return fmt.Errorf("%w: %q", integrationprefs.ErrUnknownIntegration, id)
	case !id.Tool():
		return fmt.Errorf("%w: %q", integrationprefs.ErrNotATool, id)
	}

	return nil
}

// checkIntegrationPath refuses an integration that isn't a tool and a path that isn't an
// executable file, and returns its write.
func (s *Service) checkIntegrationPath(id integrationprefs.ID, path string) (map[string]string, error) {
	if err := checkTool(id); err != nil {
		return nil, err
	}

	path = strings.TrimSpace(path)
	if path != "" {
		full, err := s.toolPath(path)
		if err != nil {
			return nil, err
		}

		path = full
	}

	stored, err := integrationprefs.EncodePath(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToolPath, err)
	}

	return map[string]string{integrationprefs.KeyPath(id): stored}, nil
}

// SetRunsIn stores where the runs go, in the app or in the runs terminal,
// and returns the settings with it. Nothing else hears of it: what starts a run (a
// release, a hooks action, checks, or a script) reads the setting as it starts one.
func (s *Service) SetRunsIn(ctx context.Context, place integrationprefs.RunsIn) (Settings, error) {
	values, err := checkRunsIn(place)
	if err != nil {
		return Settings{}, err
	}

	return s.save(ctx, setMany(values, ""))
}

// checkRunsIn refuses a place runs can't go, and returns its write.
func checkRunsIn(place integrationprefs.RunsIn) (map[string]string, error) {
	stored, err := integrationprefs.EncodeRunsIn(place)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", err, place)
	}

	return map[string]string{integrationprefs.KeyRunsIn: stored}, nil
}

// SetOfferAfterMerge stores whether merging a pull request in the review sheet offers to
// release its repository, and returns the settings with it. Nothing else hears of it: the
// review sheet asks Release whether to offer as each merge lands.
func (s *Service) SetOfferAfterMerge(ctx context.Context, on bool) (Settings, error) {
	return s.save(ctx, setting(integrationprefs.KeyOfferAfterMerge, prefval.EncodeBool(on)))
}

// SetScriptSources stores which sources Repo scripts lists besides the user's own scripts,
// magex's targets and the commands in a repository's own files (t3.json and
// .vscode/tasks.json), and returns the settings with them. Nothing else hears of it: Repo
// scripts reads the setting as it lists a repository's scripts.
func (s *Service) SetScriptSources(ctx context.Context, magexTargets, repoFiles bool) (Settings, error) {
	return s.save(ctx, func(ctx context.Context, p *prefs.Store) error {
		if err := p.Set(ctx, integrationprefs.KeyMagexTargets, prefval.EncodeBool(magexTargets)); err != nil {
			return err
		}

		return p.Set(ctx, integrationprefs.KeyRepoFiles, prefval.EncodeBool(repoFiles))
	})
}

// SetIntegrationsAnnounced stores whether the window announced the Scripts tab, as it
// first appeared because a tool was found, and returns the settings with it, so the toast
// shows once rather than at every start. Nothing else hears of it.
func (s *Service) SetIntegrationsAnnounced(ctx context.Context, announced bool) (Settings, error) {
	return s.save(ctx, setting(integrationprefs.KeyAnnounced, prefval.EncodeBool(announced)))
}

// HideToolUpdate hides the window's notice that tool id's release version is out, for
// integrationprefs.HideUpdateFor from now, as the notice's × asks, and returns the
// settings with it. A newer release than version shows the notice again at once. An
// integration that isn't a tool, and a version that isn't a semantic version, are refused.
// Nothing else hears of it: the window reads it back from the settings returned.
func (s *Service) HideToolUpdate(ctx context.Context, id integrationprefs.ID, version string) (Settings, error) {
	if err := checkTool(id); err != nil {
		return Settings{}, err
	}

	stored, err := integrationprefs.EncodeUpdateHidden(integrationprefs.UpdateHidden{
		Version: version, Until: s.clock.Now().Add(integrationprefs.HideUpdateFor),
	})
	if err != nil {
		return Settings{}, fmt.Errorf("%w: %q", err, version)
	}

	return s.save(ctx, setting(integrationprefs.KeyUpdateHidden(id), stored))
}

// SetScriptsLastPage stores the Scripts tab's page shown last, which the tab reopens on,
// and returns the settings with it. A page that isn't one of the tab's is refused.
func (s *Service) SetScriptsLastPage(ctx context.Context, page integrationprefs.ScriptsPage) (Settings, error) {
	stored, err := integrationprefs.EncodeLastPage(page)
	if err != nil {
		return Settings{}, fmt.Errorf("%w: %q", err, page)
	}

	return s.save(ctx, setting(integrationprefs.KeyLastPage, stored))
}

// SetScriptsLastRepo stores the clone Repo scripts showed last, as the window names it
// (its folder, with ~), which Repo scripts reopens on, and returns the settings with it;
// "" forgets it. A folder that isn't an absolute or ~ path on one line is refused. Repo
// scripts checks the folder again as it lists it, as it does any the window names.
func (s *Service) SetScriptsLastRepo(ctx context.Context, dir string) (Settings, error) {
	stored, err := integrationprefs.EncodeLastRepo(dir)
	if err != nil {
		return Settings{}, fmt.Errorf("%w: %q", err, dir)
	}

	return s.save(ctx, setting(integrationprefs.KeyLastRepo, stored))
}

// SetScriptsSectionOpen stores whether one of the Scripts tab's sections is open, as the
// user opened or folded it, which the page shows it as from then on, across starts, and
// returns the settings with it. The others stay as they were. A section that isn't one of
// the tab's is refused.
func (s *Service) SetScriptsSectionOpen(ctx context.Context, section integrationprefs.ScriptsSection, open bool,
) (Settings, error) {
	if !section.Valid() {
		return Settings{}, fmt.Errorf("%w: %q", integrationprefs.ErrInvalidSection, section)
	}

	return s.save(ctx, func(ctx context.Context, p *prefs.Store) error {
		stored, _, err := p.Get(ctx, integrationprefs.KeySections)
		if err != nil {
			return err
		}

		sections := integrationprefs.DecodeSections(stored)
		sections[section] = open

		encoded, err := integrationprefs.EncodeSections(sections)
		if err != nil {
			return err
		}

		return p.Set(ctx, integrationprefs.KeySections, encoded)
	})
}

// SetShowRuns stores whether a run Repo scripts starts shows beside its scripts at once,
// and returns the settings with it. Nothing else hears of it: the page reads the setting
// as a run starts.
func (s *Service) SetShowRuns(ctx context.Context, on bool) (Settings, error) {
	return s.save(ctx, setting(integrationprefs.KeyShowRuns, prefval.EncodeBool(on)))
}

// SetReleaseSort stores the order the Release page lists each group in, and returns the
// settings with it. An order that isn't one of the page's is refused.
func (s *Service) SetReleaseSort(ctx context.Context, sort integrationprefs.ReleaseSort) (Settings, error) {
	stored, err := integrationprefs.EncodeReleaseSort(sort)
	if err != nil {
		return Settings{}, fmt.Errorf("%w: %q", err, sort)
	}

	return s.save(ctx, setting(integrationprefs.KeyReleaseSort, stored))
}

// SetDepsSort stores the order the Deps page lists each group of clones in, and returns
// the settings with it. An order that isn't one of the page's is refused.
func (s *Service) SetDepsSort(ctx context.Context, sort integrationprefs.DepsSort) (Settings, error) {
	stored, err := integrationprefs.EncodeDepsSort(sort)
	if err != nil {
		return Settings{}, fmt.Errorf("%w: %q", err, sort)
	}

	return s.save(ctx, setting(integrationprefs.KeyDepsSort, stored))
}

// toolPath expands a ~ in path and checks that it names an executable file, worded for
// the user when it doesn't.
func (s *Service) toolPath(path string) (string, error) {
	full, err := paths.ExpandHome(path, s.home)
	if err != nil {
		return "", uierr.New("Enter the program's full path, such as ~/bin/magex.",
			fmt.Errorf("%w: %w", ErrInvalidToolPath, err))
	}

	shown := paths.Tilde(full, s.home)

	info, err := os.Stat(full)

	switch {
	case err != nil:
		return "", uierr.New("There's nothing at "+shown+".", fmt.Errorf("%w: %w", ErrInvalidToolPath, err))
	case !info.Mode().IsRegular():
		return "", uierr.New(shown+" isn't a program.", fmt.Errorf("%w: %s is not a file", ErrInvalidToolPath, shown))
	case !execpath.Executable(info.Mode()):
		return "", uierr.New(shown+" can't be run: it isn't executable.",
			fmt.Errorf("%w: %s is not executable", ErrInvalidToolPath, shown))
	}

	return full, nil
}

// saveIntegrations stores values, and, once they are stored, emits changed.
func (s *Service) saveIntegrations(ctx context.Context, values map[string]string, changed event.IntegrationsChanged,
) (Settings, error) {
	saved, err := s.save(ctx, setMany(values, ""))
	if err != nil {
		return saved, err
	}

	s.events.Emit(changed)

	return saved, nil
}
