package pane

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"

	"github.com/mrz1836/nilbox/internal/paths"
)

// configLimit caps the bytes read of Pane's config file.
const configLimit = 1 << 20

// Pane's defaults for the keys read, for a key that is absent or of the wrong type.
const defaultAutoPauseHours = 48

var (
	// ErrUnknownSwitch is returned by TurnOff for a Switch it does not know.
	ErrUnknownSwitch = errors.New("not a switch Pane's config can be turned off by")

	// ErrAnalyticsShape is wrapped, beside ErrUnreadable, by TurnOff for an analytics setting
	// that is neither an object nor null, which it can't change without losing what it holds.
	ErrAnalyticsShape = errors.New("Pane's analytics setting is not an object") //nolint:staticcheck // a product name opens the sentence
)

// Switch is a setting of Pane's that TurnOff can turn off.
type Switch string

// The switches TurnOff turns off.
const (
	// SwitchAnalytics is "Allow product analytics" (analytics.enabled).
	SwitchAnalytics Switch = "analytics"

	// SwitchAttribution is Pane as the committer in its terminals (gitAttributionEnabled)
	// together with the Co-Authored-By footer on its commit button (enableCommitFooter).
	SwitchAttribution Switch = "attribution"
)

// Settings are the keys of Pane's config the app reads, each with Pane's default when absent
// or of the wrong type. Nothing else of the file is read, kept, or returned: it also holds an
// install ID and the user's git identity.
type Settings struct {
	// Analytics is analytics.enabled; on by default.
	Analytics bool

	// Attribution is gitAttributionEnabled; on when absent.
	Attribution bool

	// Footer is enableCommitFooter; on when absent.
	Footer bool

	// Notify is notify.enabled; on by default.
	Notify bool

	// RepoAgentsMd is agentContext.managedAgentsMd; off by default.
	RepoAgentsMd bool

	// AutoPause is autoPauseEnabled; on by default.
	AutoPause bool

	// AutoPauseHours is autoPauseAfterHours; 48 by default.
	AutoPauseHours int

	// ResumePausedOnOpen is resumePausedOnOpen; off by default.
	ResumePausedOnOpen bool

	// UsePtyHost is usePtyHost; off when absent.
	UsePtyHost bool
}

// configFile is the keys of the config file ReadSettings looks at, and none other.
type configFile struct {
	Analytics          json.RawMessage `json:"analytics"`
	Attribution        json.RawMessage `json:"gitAttributionEnabled"`
	Footer             json.RawMessage `json:"enableCommitFooter"`
	Notify             json.RawMessage `json:"notify"`
	AgentContext       json.RawMessage `json:"agentContext"`
	AutoPause          json.RawMessage `json:"autoPauseEnabled"`
	AutoPauseHours     json.RawMessage `json:"autoPauseAfterHours"`
	ResumePausedOnOpen json.RawMessage `json:"resumePausedOnOpen"`
	UsePtyHost         json.RawMessage `json:"usePtyHost"`
}

// enabled and managed are the nested objects whose one key is read.
type (
	enabled struct {
		Enabled json.RawMessage `json:"enabled"`
	}
	managed struct {
		ManagedAgentsMd json.RawMessage `json:"managedAgentsMd"`
	}
)

// configPath is Pane's config file under home.
func configPath(home string) string {
	return filepath.Join(home, ".pane", "config.json")
}

// readConfig reads Pane's config file: a regular file (never a link), at most configLimit
// bytes. It returns the file's permission bits too. A missing one is ErrNeverStarted.
func readConfig(home string) ([]byte, os.FileMode, error) {
	path := configPath(home)

	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrNeverStarted
	}

	if err != nil {
		return nil, 0, fmt.Errorf("%w: Pane's config: %w", ErrUnreadable, err)
	}

	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%w: Pane's config is not a regular file", ErrUnreadable)
	}

	data, err := paths.ReadHead(path, configLimit+1)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: Pane's config: %w", ErrUnreadable, err)
	}

	if len(data) > configLimit {
		return nil, 0, fmt.Errorf("%w: Pane's config is over %d bytes", ErrUnreadable, configLimit)
	}

	return data, info.Mode().Perm(), nil
}

// ReadSettings reads the keys of Pane's ~/.pane/config.json the app uses. A missing file is
// ErrNeverStarted, and one that is a link, not a regular file, over 1 MiB, or not a JSON
// object is ErrUnreadable. A key that is absent or of the wrong type has Pane's default.
func ReadSettings(home string) (Settings, error) {
	data, _, err := readConfig(home)
	if errors.Is(err, ErrNeverStarted) {
		return Settings{}, err
	}

	if err != nil {
		return Settings{}, fmt.Errorf("%w: %w", ErrConfigUnreadable, err)
	}

	var f configFile
	if err = json.Unmarshal(data, &f); err != nil || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return Settings{}, fmt.Errorf("%w: %w: Pane's config is not a JSON object", ErrConfigUnreadable, ErrUnreadable)
	}

	var analytics enabled

	var notify enabled

	var agentCtx managed

	// A nested value of the wrong type reads as absent: the decode leaves the zero value.
	_ = json.Unmarshal(f.Analytics, &analytics)
	_ = json.Unmarshal(f.Notify, &notify)
	_ = json.Unmarshal(f.AgentContext, &agentCtx)

	d := Defaults()

	return Settings{
		Analytics:          boolOr(analytics.Enabled, d.Analytics),
		Attribution:        boolOr(f.Attribution, d.Attribution),
		Footer:             boolOr(f.Footer, d.Footer),
		Notify:             boolOr(notify.Enabled, d.Notify),
		RepoAgentsMd:       boolOr(agentCtx.ManagedAgentsMd, d.RepoAgentsMd),
		AutoPause:          boolOr(f.AutoPause, d.AutoPause),
		AutoPauseHours:     hoursOr(f.AutoPauseHours, d.AutoPauseHours),
		ResumePausedOnOpen: boolOr(f.ResumePausedOnOpen, d.ResumePausedOnOpen),
		UsePtyHost:         boolOr(f.UsePtyHost, d.UsePtyHost),
	}, nil
}

// Defaults are Pane's own settings for every key read: what a config that leaves a key out
// has, and what Pane applies on its first start.
func Defaults() Settings {
	return Settings{
		Analytics: true, Attribution: true, Footer: true, Notify: true, AutoPause: true,
		AutoPauseHours: defaultAutoPauseHours,
	}
}

// boolOr reads a JSON boolean, or def when raw is absent or not one.
func boolOr(raw json.RawMessage, def bool) bool {
	var b bool
	if string(raw) == "null" || json.Unmarshal(raw, &b) != nil {
		return def
	}

	return b
}

// hoursOr reads a positive whole number of hours, or def when raw is absent or not one.
func hoursOr(raw json.RawMessage, def int) int {
	var n float64
	if json.Unmarshal(raw, &n) != nil || n < 1 || n > math.MaxInt32 || n != math.Trunc(n) {
		return def
	}

	return int(n)
}

// TurnOff sets the chosen switches of Pane's config to false and nothing else. Every other
// key and value is kept, numbers written as they were; what changes is the layout: keys come
// out in sorted order, indented by two spaces. A file that already has the switches off, or a
// call with no switch, is left untouched. Otherwise it writes a temporary file beside the
// config and renames it into place, so a failed write leaves the old file whole, and the file
// keeps its mode, never wider than 0600. It never turns a setting on. A file that is not one
// JSON object, or whose analytics setting is neither an object nor null, is refused. The caller
// must have checked that Pane is quit (Client.Quit): while Pane runs it rewrites its own file.
func TurnOff(home string, which ...Switch) error {
	data, mode, err := readConfig(home)
	if err != nil {
		return err
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var doc map[string]any
	if err = dec.Decode(&doc); err != nil || doc == nil {
		return fmt.Errorf("%w: Pane's config is not a JSON object", ErrUnreadable)
	}

	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: Pane's config has more than one JSON value", ErrUnreadable)
	}

	changed := false

	for _, s := range which {
		c, offErr := turnOff(doc, s)
		if offErr != nil {
			return offErr
		}

		changed = changed || c
	}

	if !changed {
		return nil
	}

	var out bytes.Buffer

	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")

	if err = enc.Encode(doc); err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadable, err)
	}

	return replace(configPath(home), out.Bytes(), mode&0o600, os.Rename)
}

// turnOff sets one switch's keys to false in doc, and reports whether that changed anything.
func turnOff(doc map[string]any, s Switch) (bool, error) {
	switch s {
	case SwitchAnalytics:
		return turnOffAnalytics(doc)
	case SwitchAttribution:
		changed := false

		for _, key := range []string{"gitAttributionEnabled", "enableCommitFooter"} {
			if v, ok := doc[key].(bool); !ok || v {
				doc[key] = false
				changed = true
			}
		}

		return changed, nil
	}

	return false, fmt.Errorf("%w: %q", ErrUnknownSwitch, s)
}

// turnOffAnalytics sets analytics.enabled to false. An analytics setting that is null, as
// ReadSettings reads it as on, becomes an object that says off; one of another type is refused.
func turnOffAnalytics(doc map[string]any) (bool, error) {
	sub := map[string]any{}

	if v, present := doc["analytics"]; present && v != nil {
		var ok bool
		if sub, ok = v.(map[string]any); !ok {
			return false, fmt.Errorf("%w: %w", ErrUnreadable, ErrAnalyticsShape)
		}
	}

	if v, ok := sub["enabled"].(bool); ok && !v {
		return false, nil
	}

	sub["enabled"] = false
	doc["analytics"] = sub

	return true, nil
}

// replace writes data to a temporary file beside path, gives it mode, and renames it over path
// with rename.
func replace(path string, data []byte, mode os.FileMode, rename func(oldpath, newpath string) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return fmt.Errorf("write Pane's config: %w", err)
	}

	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()

	// The temporary file is 0600 until it is written, so a mode that forbids writing comes last.
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}

	if err == nil {
		err = tmp.Chmod(mode)
	}

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err == nil {
		err = rename(tmp.Name(), path)
	}

	if err != nil {
		return fmt.Errorf("write Pane's config: %w", err)
	}

	return nil
}
