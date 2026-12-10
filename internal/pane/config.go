package pane

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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

// ErrUnknownSwitch is returned by TurnOff for a Switch it does not know.
var ErrUnknownSwitch = errors.New("not a switch Pane's config can be turned off by")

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
// bytes. A missing one is ErrNeverStarted.
func readConfig(home string) ([]byte, error) {
	path := configPath(home)

	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNeverStarted
	}

	if err != nil {
		return nil, fmt.Errorf("%w: Pane's config: %w", ErrUnreadable, err)
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: Pane's config is not a regular file", ErrUnreadable)
	}

	data, err := paths.ReadHead(path, configLimit+1)
	if err != nil {
		return nil, fmt.Errorf("%w: Pane's config: %w", ErrUnreadable, err)
	}

	if len(data) > configLimit {
		return nil, fmt.Errorf("%w: Pane's config is over %d bytes", ErrUnreadable, configLimit)
	}

	return data, nil
}

// ReadSettings reads the keys of Pane's ~/.pane/config.json the app uses. A missing file is
// ErrNeverStarted, and one that is a link, not a regular file, over 1 MiB, or not a JSON
// object is ErrUnreadable. A key that is absent or of the wrong type has Pane's default.
func ReadSettings(home string) (Settings, error) {
	data, err := readConfig(home)
	if err != nil {
		return Settings{}, err
	}

	var f configFile
	if err = json.Unmarshal(data, &f); err != nil || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return Settings{}, fmt.Errorf("%w: Pane's config is not a JSON object", ErrUnreadable)
	}

	var analytics enabled

	var notify enabled

	var agentCtx managed

	// A nested value of the wrong type reads as absent: the decode leaves the zero value.
	_ = json.Unmarshal(f.Analytics, &analytics)
	_ = json.Unmarshal(f.Notify, &notify)
	_ = json.Unmarshal(f.AgentContext, &agentCtx)

	return Settings{
		Analytics:          boolOr(analytics.Enabled, true),
		Attribution:        boolOr(f.Attribution, true),
		Footer:             boolOr(f.Footer, true),
		Notify:             boolOr(notify.Enabled, true),
		RepoAgentsMd:       boolOr(agentCtx.ManagedAgentsMd, false),
		AutoPause:          boolOr(f.AutoPause, true),
		AutoPauseHours:     hoursOr(f.AutoPauseHours, defaultAutoPauseHours),
		ResumePausedOnOpen: boolOr(f.ResumePausedOnOpen, false),
		UsePtyHost:         boolOr(f.UsePtyHost, false),
	}, nil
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

// TurnOff sets the chosen switches of Pane's config to false and nothing else: every other key
// and number is kept as read. It writes a temporary file beside the config with mode 0600 and
// renames it into place, so a failed write leaves the old file whole. It never turns a
// setting on. The caller must have checked that Pane is quit (Client.Quit): while Pane runs it
// rewrites its own file.
func TurnOff(home string, which ...Switch) error {
	data, err := readConfig(home)
	if err != nil {
		return err
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var doc map[string]any
	if err = dec.Decode(&doc); err != nil || doc == nil {
		return fmt.Errorf("%w: Pane's config is not a JSON object", ErrUnreadable)
	}

	for _, s := range which {
		if err = turnOff(doc, s); err != nil {
			return err
		}
	}

	var out bytes.Buffer

	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")

	if err = enc.Encode(doc); err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadable, err)
	}

	return replace(configPath(home), out.Bytes())
}

// turnOff sets one switch's keys to false in doc.
func turnOff(doc map[string]any, s Switch) error {
	switch s {
	case SwitchAnalytics:
		sub := map[string]any{}

		if v, ok := doc["analytics"]; ok {
			if sub, ok = v.(map[string]any); !ok {
				return fmt.Errorf("%w: Pane's analytics setting is not an object", ErrUnreadable)
			}
		}

		sub["enabled"] = false
		doc["analytics"] = sub
	case SwitchAttribution:
		doc["gitAttributionEnabled"] = false
		doc["enableCommitFooter"] = false
	default:
		return fmt.Errorf("%w: %q", ErrUnknownSwitch, s)
	}

	return nil
}

// replace writes data to a temporary file beside path, with mode 0600, and renames it over
// path.
func replace(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return fmt.Errorf("write Pane's config: %w", err)
	}

	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()

	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(data)
	}

	if err == nil {
		err = tmp.Sync()
	}

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}

	if err != nil {
		return fmt.Errorf("write Pane's config: %w", err)
	}

	return nil
}
