//go:build mage

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/devtools"
)

// freshPrefix starts the name of each sandbox data folder app:fresh and app:dev fresh=true
// make in the temporary folder.
const freshPrefix = brand.Slug + "-fresh-"

// errSamplesNeedFresh is returned for sample sizes given app:dev without fresh=true: only a
// sandbox runs on samples.
var errSamplesNeedFresh = errors.New("inbox=, alerts=, and repos= run the app on a sandbox: add fresh=true")

// Reset starts the build from source over on fresh data, as Settings → About → Reset does:
// it quits the running build, writes the request to start over beside the app's data, which
// the release shares, and opens the build again, building the bundle first when it is
// missing. The app's start carries the reset out: it sets the database aside as
// <db>.reset-<stamp> for a fresh one and brings back the prompts, the launch defaults, and
// your own scripts, then opens on the first-run setup. Nothing else is touched: your clones,
// worktrees, backups, logs, and GitHub stay as they are.
//
//	magex app:reset
func (App) Reset() error {
	if runtime.GOOS != goosMacOS {
		return errNeedsMacOS
	}

	paths, err := appdata.Resolve()
	if err != nil {
		return fmt.Errorf("find the app's data: %w", err)
	}

	return hostRunner().reset(paths)
}

// reset does App.Reset's work for the data at paths once it knows it is on macOS.
func (r runner) reset(paths appdata.Paths) error {
	bundle, exe, err := r.builtBundle()
	if err != nil {
		return err
	}

	return r.resetApp(paths, bundle, exe, appQuitTimeout)
}

// Fresh opens the app on a fresh data folder of its own, a sandbox for trying the first-run
// setup, or anything else, on clean data, leaving your own data exactly as it is: it builds
// the bundle when it is missing, quits the running app, makes $TMPDIR/<slug>-fresh-*,
// removing the ones earlier runs made, copies your prompt library and launch defaults in,
// and opens the app on it (--data-dir). The window shows a Test data chip while it runs on
// the sandbox; `magex app:run` goes back to your own data.
//
// With inbox=, alerts=, or repos=, the sandbox runs on sample data, offline, from every
// start on: an inbox of inbox= made-up items (0 to 300), and the Security tab's sample
// alerts, alerts= open in all over repos= more repositories (one for every five alerts when
// not given), Security alerts (beta) on and the setup finished, so the app opens on them.
// Nothing reaches GitHub, your token included. It is how the app is tried, measured
// (magex measure:render), and profiled with a large inbox and Security tab.
//
//	magex app:fresh
//	magex app:fresh inbox=300 alerts=500
func (App) Fresh() error {
	if runtime.GOOS != goosMacOS {
		return errNeedsMacOS
	}

	paths, err := appdata.Resolve()
	if err != nil {
		return fmt.Errorf("find the app's data: %w", err)
	}

	return hostRunner().fresh(paths)
}

// fresh does App.Fresh's work from the data at paths once it knows it is on macOS, checking
// the sample sizes it was given before it builds or quits anything.
func (r runner) fresh(paths appdata.Paths) error {
	samples, err := r.sampleSizes()
	if err != nil {
		return err
	}

	bundle, exe, err := r.builtBundle()
	if err != nil {
		return err
	}

	return r.openFresh(paths, r.tempDir(), bundle, exe, appQuitTimeout, samples)
}

// sampleSizes are the sample sizes the target was given, inbox=, alerts=, and repos=, each
// a whole number in its range, or nil when it was given none.
func (r runner) sampleSizes() (*devtools.SampleSizes, error) {
	var sizes devtools.SampleSizes

	given := false

	for _, arg := range []struct {
		key  string
		into *int
	}{{"inbox", &sizes.Inbox}, {"alerts", &sizes.Alerts}, {"repos", &sizes.Repos}} {
		value := r.mageArg(arg.key)
		if value == "" {
			continue
		}

		n, err := devtools.ParseSampleCount(arg.key, value)
		if err != nil {
			return nil, err
		}

		*arg.into, given = n, true
	}

	if !given {
		return nil, nil //nolint:nilnil // no sizes given is no samples, which is no error
	}

	if err := sizes.Check(); err != nil {
		return nil, err
	}

	return &sizes, nil
}

// sayOnSamples says what sample data the sandbox runs on, when it runs on some.
func (r runner) sayOnSamples(samples *devtools.SampleSizes) {
	if samples == nil {
		return
	}

	r.say(fmt.Sprintf("It runs on sample data, offline: an inbox of %d items, and %d open security alerts with "+
		"Security alerts (beta) on. Nothing reaches GitHub.", samples.Inbox, max(samples.Alerts, devtools.CuratedSampleAlerts)))
}

// writeSamples has the sandbox in dir run on samples, when there are some.
func writeSamples(dir string, samples *devtools.SampleSizes) error {
	if samples == nil {
		return nil
	}

	if err := devtools.WriteSampleSizes(dir, *samples); err != nil {
		return fmt.Errorf("put the sample sizes in the sandbox: %w", err)
	}

	return nil
}

// builtBundle returns the macOS app bundle built from source and its executable, building
// the bundle first when it is missing.
func (r runner) builtBundle() (bundle, exe string, err error) {
	bundle, exe, err = r.appBundle()
	if errors.Is(err, errNoBundle) {
		if err = r.buildApp(); err != nil {
			return "", "", err
		}

		bundle, exe, err = r.appBundle()
	}

	return bundle, exe, err
}

// resetApp does App.Reset's work for the data at paths and the app bundle, whose running
// copies get quitTimeout to quit: the request is written only once none runs, so a copy
// that holds its data open never meets it half way.
func (r runner) resetApp(paths appdata.Paths, bundle, exe string, quitTimeout time.Duration) error {
	quit, err := r.quitRunningApp(exe, quitTimeout)
	if err != nil {
		return err
	}

	if err = appdata.RequestReset(paths.ResetRequest, appdata.ResetByMagex, time.Now()); err != nil {
		return err
	}

	if err = r.openBundle(quit, bundle); err != nil {
		return fmt.Errorf("the reset is asked for, and the next start carries it out: %w", err)
	}

	r.say("Starting " + brand.DevName + " over, on the data it shares with " + brand.Name + ". It keeps your prompts, " +
		"launch defaults, and your own scripts.")
	r.say("Your clones, worktrees, backups, and logs are left as they are.")
	r.say("To undo it, quit " + brand.DevName + ", then rename the newest " + filepath.Base(paths.DB) +
		".reset-<stamp> in " + paths.Root + " back to " + filepath.Base(paths.DB) + ".")

	return nil
}

// openFresh does App.Fresh's work: it quits the running copies of the app bundle, whose
// executable is exe, makes a sandbox data folder in tmp from the data at paths, on samples
// when there are some, and opens the bundle on it.
func (r runner) openFresh(
	paths appdata.Paths, tmp, bundle, exe string, quitTimeout time.Duration, samples *devtools.SampleSizes,
) error {
	quit, err := r.quitRunningApp(exe, quitTimeout)
	if err != nil {
		return err
	}

	dir, err := freshDataDir(paths, tmp)
	if err != nil {
		return err
	}

	if err = writeSamples(dir, samples); err != nil {
		return err
	}

	if err = r.openBundle(quit, "-n", bundle, "--args", appdata.DataDirFlag+"="+dir); err != nil {
		return err
	}

	r.say(brand.DevName + " is open on fresh data in " + dir + ".")
	r.sayOnSamples(samples)
	r.say("Your own data is untouched; `magex app:run` goes back to it.")

	return nil
}

// freshDataDir makes a fresh sandbox data folder in tmp, removing the ones earlier runs
// made, and copies the prompt library and the launch defaults kept at paths into it, when
// there are copies, so the sandbox starts with the user's prompts. It returns the folder.
func freshDataDir(paths appdata.Paths, tmp string) (string, error) {
	earlier, err := filepath.Glob(filepath.Join(tmp, freshPrefix+"*"))
	if err != nil {
		return "", fmt.Errorf("find the earlier sandboxes: %w", err)
	}

	for _, dir := range earlier {
		if err = os.RemoveAll(dir); err != nil {
			return "", fmt.Errorf("remove an earlier sandbox: %w", err)
		}
	}

	dir, err := os.MkdirTemp(tmp, freshPrefix)
	if err != nil {
		return "", fmt.Errorf("make the sandbox: %w", err)
	}

	sandbox := appdata.NewPaths(dir)

	for from, to := range map[string]string{paths.Prompts: sandbox.Prompts, paths.LaunchDefaults: sandbox.LaunchDefaults} {
		if err = copyKept(from, to); err != nil {
			return "", err
		}
	}

	return dir, nil
}

// copyKept copies the file at from to a new, user-only file at to; a file that isn't there
// is nothing to copy.
func copyKept(from, to string) error {
	src, err := os.Open(from) //nolint:gosec // the app's own copy of the user's prompts or launch defaults
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("copy %s into the sandbox: %w", filepath.Base(from), err)
	}

	defer func() { _ = src.Close() }()

	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, appdata.PrivateFilePerm) //nolint:gosec // a new file in the sandbox the target just made
	if err != nil {
		return fmt.Errorf("copy %s into the sandbox: %w", filepath.Base(from), err)
	}

	if _, err = io.Copy(dst, src); err != nil {
		return errors.Join(fmt.Errorf("copy %s into the sandbox: %w", filepath.Base(from), err), dst.Close())
	}

	return dst.Close()
}

// openBundle runs open with args: at once, or, just after a running copy of the app quit,
// trying again for a moment as openAfterQuit does.
func (r runner) openBundle(quit bool, args ...string) error {
	if quit {
		return r.openRetrying(appReopenTimeout, args...)
	}

	out, err := r.cmd(context.Background(), nil, "open", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("open %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}

	return nil
}
