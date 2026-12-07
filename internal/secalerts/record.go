package secalerts

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A fix of an alert is launched from the Security tab's Fix dialog, one repository's
// launch at a time, and the launch that starts records it here at once (RecordFix), from
// Go, never from the window: the rows find its session in its task worktree and its pull
// request from its task branch from then on, whatever becomes of the dialog.

var (
	// ErrBadFix is returned for a fix to record that names no alert this build can read,
	// no task branch, or a worktree that isn't an absolute folder.
	ErrBadFix = errors.New("not a fix of an alert")

	// ErrUnknownAlert is returned for a fix of an alert the Security tab never stored.
	ErrUnknownAlert = errors.New("no such alert stored")

	// ErrBranchTaken is returned for a batch to record on a task branch that holds a fix not
	// resolved, which is never replaced.
	ErrBranchTaken = errors.New("the branch holds a fix still followed")

	// ErrClaimed is returned for a batch to record, or a fix to launch, that would take on
	// what another batch, not resolved, claims in force.
	ErrClaimed = errors.New("another batch claims it")
)

// LaunchedFix is a fix launched for an alert, or a batch of fix units: the alert's key, as
// the Security tab names it (an alert's, Alert.Key, or a row's the clones alone raise,
// Blast.Key), or, for a batch, its units, the alert empty; the task branch its worktree was
// made on, the worktree's absolute folder, and when it started.
type LaunchedFix struct {
	Alert    string
	Units    []LaunchedUnit
	Branch   string
	Worktree string
	At       time.Time
}

// LaunchedUnit is one fix unit a batch took on: its key (Unit.Key) and the keys of what it
// clears, each alert's (Alert.Key) and each row's the clones alone raise (Blast.Key), as
// Batch.AlertKeys names them.
type LaunchedUnit struct {
	Key    string
	Alerts []string
}

// RecordFix records a fix launched for the alert f names, on its card and its repository:
// a Dependabot or code scanning alert's fix is its card's group's on that repository, a
// secret's its one alert's, and a row's the clones alone raise its advisory's there, an
// alert of which must be stored on some repository, so the row follows it as an alert's
// row follows its own. A batch, f naming its units, is recorded with what it claims
// (recordBatch). The fix is kept under its task branch, its worktree, and when
// it launched (security_fixes), so the alert's row finds its session and its pull request
// from then on, and the window is told the tab changed. The alert is read as stored, open
// or not, and whatever the switch says, since the launch read it open a moment before; one
// the tab never stored, and a fix while a source stands in for the user's own, whose
// alerts are samples, are refused. A fix already recorded on the branch stays as it was. It
// is a function, not a bound method, so the window never reaches it: core records each fix
// the launcher starts.
func RecordFix(ctx context.Context, s *Service, f LaunchedFix) error {
	if f.Units != nil {
		return recordBatch(ctx, s, f)
	}

	kind, r, number, ok := parseAlertKey(f.Alert)

	blastRepo, ghsa, blast := parseBlastKey(f.Alert)
	if blast {
		kind, r, ok = KindDependabot, blastRepo, true
	}

	switch {
	case !ok:
		return fmt.Errorf("%w: the alert %q", ErrBadFix, f.Alert)
	case f.Branch == "":
		return fmt.Errorf("%w: no task branch", ErrBadFix)
	case !filepath.IsAbs(f.Worktree):
		return fmt.Errorf("%w: the worktree %q isn't an absolute folder", ErrBadFix, f.Worktree)
	}

	s.swap.RLock()
	defer s.swap.RUnlock()

	group, err := s.fixGroup(ctx, kind, r, number, ghsa)
	if err == nil {
		err = s.recordFix(ctx, kind, r, number, group, f)
	}

	if err != nil {
		return err
	}

	s.tell(ctx, tally{})

	return nil
}

// fixGroup is the group a fix of alert number of kind on r is its card's, as stored: for a
// row the clones alone raise (ghsa set), its advisory, which an alert stored on any
// repository must name. The caller holds s.swap to read.
func (s *Service) fixGroup(ctx context.Context, kind Kind, r repo.Name, number int, ghsa string) (string, error) {
	if s.sample {
		return "", uierr.New("Fix is off on sample alerts: their repositories are samples, not yours.", ErrSampleRepository)
	}

	if ghsa == "" {
		return s.storedGroup(ctx, kind, r, number)
	}

	keys, err := s.q.ListAlertKeys(ctx)
	if err != nil {
		return "", fmt.Errorf("read the alerts' keys: %w", err)
	}

	for _, k := range keys {
		if Kind(k.Kind) == KindDependabot && k.GroupKey == ghsa {
			return ghsa, nil
		}
	}

	return "", fmt.Errorf("%w: %s", ErrUnknownAlert, blastKey(r, ghsa))
}

// recordFix stores f, a fix of alert number of kind on r (0 for a row the clones alone
// raise), as its card's fix there, its card's group being group. The caller holds s.swap
// to read.
func (s *Service) recordFix(ctx context.Context, kind Kind, r repo.Name, number int, group string, f LaunchedFix) error {
	fix := Fix{Kind: kind, Group: group, Repo: r, Branch: f.Branch, Worktree: f.Worktree, LaunchedAt: f.At}
	if kind == KindSecretScanning {
		fix.Alert = number
	}

	return addFixes(ctx, s.q, s.db, []Fix{fix})
}

// storedGroup is the group alert number of kind on r is stored under, open or closed.
func (s *Service) storedGroup(ctx context.Context, kind Kind, r repo.Name, number int) (string, error) {
	stored, err := s.q.ListRepoAlerts(ctx, queries.ListRepoAlertsParams{
		RepoOwner: r.Owner, RepoName: r.Repo, Kind: string(kind),
	})
	if err != nil {
		return "", fmt.Errorf("read the alerts of %s: %w", r, err)
	}

	for _, a := range stored {
		if int(a.Number) == number {
			return a.GroupKey, nil
		}
	}

	return "", fmt.Errorf("%w: %s", ErrUnknownAlert, alertKey(kind, r, number))
}

// parseAlertKey reads an alert's key, kind:owner/name#number (alertKey), as its kind, its
// repository, and its number, reporting false for one that isn't one.
func parseAlertKey(key string) (Kind, repo.Name, int, bool) {
	kindPart, rest, ok := strings.Cut(key, ":")
	if !ok || !Kind(kindPart).Valid() {
		return "", repo.Name{}, 0, false
	}

	name, numberPart, ok := strings.Cut(rest, "#")
	if !ok {
		return "", repo.Name{}, 0, false
	}

	r, err := repo.Parse(name)
	if err != nil {
		return "", repo.Name{}, 0, false
	}

	number, err := strconv.Atoi(numberPart)
	if err != nil || number <= 0 || strconv.Itoa(number) != numberPart {
		return "", repo.Name{}, 0, false
	}

	return Kind(kindPart), r, number, true
}
