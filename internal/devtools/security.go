package devtools

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/store"
)

// samplesFile is the sample alerts' own database, in the inspector's folder: never the
// user's, so nothing the samples read or keep mixes into theirs.
const samplesFile = "security-samples.db"

// ErrNoSamples is returned for sample alerts asked of an inspector that has none to give,
// as one whose app has no Security tab.
var ErrNoSamples = errors.New("this app has no sample security alerts")

// SamplesState is where the Security tab's sample alerts stand: in or not, and, once in,
// whether the Labs switch is on and what the sweep found in them.
type SamplesState struct {
	On bool `json:"on"`

	// Enabled is Security alerts (beta), as the last sweep of the samples found it: off,
	// the tab shows nothing until it is turned on in Settings → Labs.
	Enabled bool `json:"enabled"`

	// Repos and Open are what the sweep of the samples counted: the repositories read, and
	// the alerts open on them.
	Repos int `json:"repos"`
	Open  int `json:"open"`
}

// Samples is what the inspector's security command stands sample alerts in with: a build
// from source's SecuritySamples, or a fake in a test.
type Samples interface {
	// Set puts the sample alerts in, afresh, or takes them out, putting the user's own back.
	Set(ctx context.Context, on bool) (SamplesState, error)

	// State is where they stand now.
	State() SamplesState
}

// SecuritySamples stands the Security tab's sample alerts in for the user's own (Samples):
// GitHub, the repositories, the fixes, the session, and the inbox's pull requests, all
// from newSampleSet, kept in a database of its own in the inspector's folder, which taking
// them out closes and removes. The user's own tables are never read or written while they
// are in, so taking them out leaves no sample alert, cap, fix, merge, or triage row behind
// and tells nothing: neither a closure nor a banner. While they are in, the sweep asks
// GitHub nothing.
type SecuritySamples struct {
	svc *secalerts.Service
	dir string
	now func() time.Time

	mu    sync.Mutex
	db    *sql.DB
	state SamplesState
}

// NewSecuritySamples returns the sample alerts of svc, kept in dir (InspectorDir) while
// they are in, their times counted back from now, which time.Now is when nil. It removes
// what a run that stopped short left of them there.
func NewSecuritySamples(svc *secalerts.Service, dir string, now func() time.Time) *SecuritySamples {
	if now == nil {
		now = time.Now
	}

	s := &SecuritySamples{svc: svc, dir: dir, now: now}
	_ = s.remove()

	return s
}

// Set puts the samples in, afresh, and sweeps them at once, which reads nothing while the
// Labs switch is off; or, with on false, puts the user's own alerts back, as they were, and
// removes the samples' database.
func (s *SecuritySamples) Set(ctx context.Context, on bool) (SamplesState, error) {
	if s == nil || s.svc == nil {
		return SamplesState{}, ErrNoSamples
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.db != nil || !on {
		if err := s.takeOut(ctx); err != nil || !on {
			return s.state, err
		}
	}

	return s.putIn(ctx)
}

// State is where the samples stand.
func (s *SecuritySamples) State() SamplesState {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state
}

// Close puts the user's own alerts back, telling nothing, as the app stops, then removes
// the samples' database: the swap waits for every call under way, so no sweep, read, or
// redraw of the menu bar ever meets the samples' database closed.
func (s *SecuritySamples) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.db == nil {
		return s.remove()
	}

	quitting, quit := context.WithCancel(context.Background())
	quit()

	err := secalerts.StandIn(quitting, s.svc, nil)
	s.state = SamplesState{}

	return errors.Join(err, s.closeDB())
}

// takeOut puts the user's own alerts back and removes the samples' database. The caller
// holds s.mu.
func (s *SecuritySamples) takeOut(ctx context.Context) error {
	if err := secalerts.StandIn(ctx, s.svc, nil); err != nil {
		return err
	}

	s.state = SamplesState{}

	return s.closeDB()
}

// putIn puts fresh samples in and sweeps them. The caller holds s.mu, with none in.
func (s *SecuritySamples) putIn(ctx context.Context) (SamplesState, error) {
	db, err := s.openDB(ctx)
	if err != nil {
		return s.state, err
	}

	set := newSampleSet(s.now(), s.dir)
	src := &secalerts.Source{
		Pool: db, GitHub: sampleGitHub{set: set}, Repos: sampleRepos{set: set}, Items: sampleItems{set: set},
		Sessions: sampleSessions{set: set}, Manifests: sampleManifests{set: set}, Fixes: set.fixes,
	}

	if err = secalerts.StandIn(ctx, s.svc, src); err != nil {
		return s.state, errors.Join(err, closePool(db), s.remove())
	}

	s.db = db

	// Two reads: the second finds closed the alerts only the first lists, so a clone is
	// behind on a closed alert.
	status, err := s.svc.CheckNow(ctx)
	if err == nil {
		status, err = s.svc.CheckNow(ctx)
	}

	s.state = SamplesState{On: true, Enabled: status.Enabled, Repos: status.Repos, Open: status.Open}

	return s.state, err
}

// openDB opens a fresh database for the samples, migrated as the app's is, in place of any
// left there.
func (s *SecuritySamples) openDB(ctx context.Context) (*sql.DB, error) {
	if err := os.MkdirAll(s.dir, noteDirPerm); err != nil {
		return nil, fmt.Errorf("make the inspector's folder: %w", err)
	}

	if err := s.remove(); err != nil {
		return nil, err
	}

	path := filepath.Join(s.dir, samplesFile)

	opened, err := store.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open the sample alerts' database: %w", err)
	}

	return opened.DB, nil
}

// closeDB closes the samples' database, if any is open, and removes every file of it.
func (s *SecuritySamples) closeDB() error {
	err := closePool(s.db)
	s.db = nil

	return errors.Join(err, s.remove())
}

// remove removes every file of the samples' databases in the folder: the database, its
// write-ahead log and shared memory, and any copy store set aside beside it.
func (s *SecuritySamples) remove() error {
	if s.dir == "" {
		return nil
	}

	matches, err := filepath.Glob(filepath.Join(s.dir, samplesFile+"*"))
	if err != nil {
		return fmt.Errorf("find the sample alerts' database: %w", err)
	}

	var errs []error

	for _, m := range matches {
		if rmErr := os.RemoveAll(m); rmErr != nil {
			errs = append(errs, rmErr)
		}
	}

	return errors.Join(errs...)
}

// closePool closes db, when there is one.
func closePool(db *sql.DB) error {
	if db == nil {
		return nil
	}

	if err := db.Close(); err != nil {
		return fmt.Errorf("close the sample alerts' database: %w", err)
	}

	return nil
}
