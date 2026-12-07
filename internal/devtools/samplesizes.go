package devtools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Sample mode: a build from source on a sandbox runs on made-up data, offline, at the sizes
// its inspector's folder holds (samples.json, which magex app:fresh and app:dev fresh=true
// write when given inbox=, alerts=, or repos=): an inbox of up to MaxInboxSamples items, read
// from InboxSamples, and the Security tab's sample alerts, the curated set and a fleet beyond
// it (SampleSize). Every start reads the file again, so the app stays on the samples when it
// opens again on the sandbox.

// sampleSizesFile is the file in a sandbox's inspector folder that names its sample sizes.
const sampleSizesFile = "samples.json"

const (
	// CuratedSampleAlerts is how many alerts the curated set holds open, the fewest the
	// Security tab's samples hold: 16 on its first seven repositories, and acme-org/example-api's
	// 112.
	CuratedSampleAlerts = 16 + exampleAPIOpen

	// MaxSampleAlerts is the most open alerts the Security tab's samples hold, the curated
	// set's included, and MaxSampleRepos the most repositories beyond the curated set's
	// they spread over.
	MaxSampleAlerts = 10000
	MaxSampleRepos  = 2000

	// alertsPerFleetRepo is how many of the fleet's alerts each of its repositories holds,
	// on average, when the size names no repositories.
	alertsPerFleetRepo = 5
)

// ErrBadSampleSize is returned for a sample size that is not a whole number in its range.
var ErrBadSampleSize = errors.New("a sample size is out of range")

// SampleSizes are how large the sample data a sandbox runs on is: the inbox's items, and the
// Security tab's open alerts and the repositories beyond the curated set's they spread over
// (SampleSize).
type SampleSizes struct {
	Inbox  int `json:"inbox"`
	Alerts int `json:"alerts"`
	Repos  int `json:"repos"`
}

// SampleSize is how large the Security tab's sample alerts are: Alerts open in all, the
// curated set's 128 included, so a size below that is the curated set alone; the fleet holds
// the rest, over Repos repositories of its own, or one for every five of its alerts when 0.
type SampleSize struct {
	Alerts int `json:"alerts"`
	Repos  int `json:"repos"`
}

// Security is the Security tab's part of z.
func (z SampleSizes) Security() SampleSize {
	return SampleSize{Alerts: z.Alerts, Repos: z.Repos}
}

// Check reports a size out of range, naming its argument.
func (z SampleSizes) Check() error {
	if z.Inbox < 0 || z.Inbox > MaxInboxSamples {
		return fmt.Errorf("%w: inbox= takes 0 to %d items, not %d", ErrBadSampleSize, MaxInboxSamples, z.Inbox)
	}

	return z.Security().Check()
}

// Check reports a size out of range, naming its argument.
func (z SampleSize) Check() error {
	switch {
	case z.Alerts < 0 || z.Alerts > MaxSampleAlerts:
		return fmt.Errorf("%w: alerts= takes 0 to %d alerts, not %d", ErrBadSampleSize, MaxSampleAlerts, z.Alerts)
	case z.Repos < 0 || z.Repos > MaxSampleRepos:
		return fmt.Errorf("%w: repos= takes 0 to %d repositories, not %d", ErrBadSampleSize, MaxSampleRepos, z.Repos)
	default:
		return nil
	}
}

// ParseSampleCount reads the sample size key=value gave as text: 0 for "", or else a whole
// number; ErrBadSampleSize for anything else.
func ParseSampleCount(key, value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}

	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%w: %s= takes a whole number, not %q", ErrBadSampleSize, key, value)
	}

	return n, nil
}

// WriteSampleSizes has the sandbox whose data directory is dataDir run on sample data of
// sizes, from its next start on, writing the file into its inspector's folder (InspectorDir).
func WriteSampleSizes(dataDir string, sizes SampleSizes) error {
	if err := sizes.Check(); err != nil {
		return err
	}

	dir := InspectorDir(dataDir)
	if err := os.MkdirAll(dir, noteDirPerm); err != nil {
		return fmt.Errorf("make the inspector's folder: %w", err)
	}

	data, err := json.Marshal(sizes)
	if err != nil {
		return fmt.Errorf("encode the sample sizes: %w", err)
	}

	return writeAtomic(filepath.Join(dir, sampleSizesFile), append(data, '\n'))
}

// ReadSampleSizes reads the sample sizes the sandbox whose data directory is dataDir runs
// on, ok false when it runs on none: its inspector's folder holds no sample sizes. A file
// that can't be read, or names a size out of range, is an error.
func ReadSampleSizes(dataDir string) (sizes SampleSizes, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(InspectorDir(dataDir), sampleSizesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return SampleSizes{}, false, nil
	}

	if err != nil {
		return SampleSizes{}, false, fmt.Errorf("read the sample sizes: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err = dec.Decode(&sizes); err != nil {
		return SampleSizes{}, false, fmt.Errorf("read the sample sizes: %w", err)
	}

	if err = sizes.Check(); err != nil {
		return SampleSizes{}, false, err
	}

	return sizes, true, nil
}
