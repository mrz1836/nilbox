package launcher

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/textutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// A batch is a repository's launch that fixes many of its security alerts in one session,
// one worktree, and one pull request: its prompt is a batch prompt (prompts.Prompt.Batch,
// one that uses {{.FixUnits}}), and the request names the alerts of the fix units ticked
// (RepoLaunchRequest.Alerts). The launcher reads them through its BatchReader, so it never
// imports the Security tab, and refuses, in words the window shows, as it does a fix of one
// alert: an alert not open, a sample's, one on another repository, and one of a kind the
// prompt doesn't cover; and a leaked secret, which is revoked and fixed alone. The reader
// then gives the fix units those alerts make there, each whole, worst first, as the
// Security tab checks a batch (1 to 50 of them still to do; one already handled is left
// out, which the launch's notice says). The prompt is filled in with their checklist, the
// task is sec-<repository>-<YYYYMMDD> (prompts.BatchTask), and a batch that starts is
// recorded with each unit and what it clears (StartedFix.Units).

var (
	// ErrOneAlert is returned for a launch naming many alerts with a prompt that fixes one
	// alert at a time, not a batch prompt.
	ErrOneAlert = errors.New("the prompt fixes one security alert at a time")

	// ErrSecretInBatch is returned for a batch naming a leaked secret, which is revoked and
	// fixed alone.
	ErrSecretInBatch = errors.New("a leaked secret is never fixed with others")

	// ErrBatchWorktree is returned for a batch planned with no worktree of its own, which
	// every batch runs in, whatever its prompt says.
	ErrBatchWorktree = errors.New("a batch runs in a worktree of its own")
)

// batchWorktree refuses, in words the window shows, a batch whose launch settings res
// start it outside a worktree of its own: a batch is followed by its worktree's branch, so
// one in the clone's own checkout could be neither recorded nor followed. A repository's
// launch always makes one, so this guards what that rule promises.
func batchWorktree(res Resolution) error {
	if res.Worktree.Value {
		return nil
	}

	return uierr.New("A batch of fixes always runs in a worktree of its own: turn the worktree on to launch it.",
		ErrBatchWorktree)
}

// BatchReader reads what a batch, a repository's launch that fixes many of its security
// alerts in one session, takes on. The app adapts the Security tab's service to it, so the
// launcher never imports it.
type BatchReader interface {
	// OpenAlerts returns the alerts with keys, as the Security tab names them, in the order
	// asked, each as AlertReader.OpenAlert reads one and whether it is open: none while the
	// Security tab is off.
	OpenAlerts(ctx context.Context, keys []string) ([]FoundAlert, error)

	// PlanBatch returns the fix units that clear the open alerts keys on the repository
	// name, each whole, worst first, as the Security tab checks a batch, or why none can
	// start, in words.
	PlanBatch(ctx context.Context, name repo.Name, keys []string) (PlannedBatch, error)
}

// FoundAlert is an alert a batch names, as its BatchReader read it: Found is false for one
// not open. Every field is a plain value.
type FoundAlert struct {
	OpenAlert

	Found bool
}

// PlannedBatch is what a batch takes on: its fix units, worst first, and what was asked
// for that it leaves out, each named as its line would (a package, a rule), as something
// already handles it or it closed since. Every field is a plain value.
type PlannedBatch struct {
	Units   []PlannedUnit
	LeftOut []string
}

// PlannedUnit is one fix unit a batch takes on: its key, as the Security tab keys it, the
// keys of what it clears (its alerts', and the rows' the clones alone raise there), and
// its line on the checklist. Every field is a plain value.
type PlannedUnit struct {
	Key    string
	Alerts []string
	Line   prompts.FixUnit
}

// StartedUnit is one fix unit a batch whose session started took on: its key and the keys
// of what it clears. Every field is a plain value.
type StartedUnit struct {
	Key    string
	Alerts []string
}

// units are b's units as the prompt's checklist prints them.
func (b *PlannedBatch) units() prompts.FixUnits {
	out := make(prompts.FixUnits, 0, len(b.Units))
	for _, u := range b.Units {
		out = append(out, u.Line)
	}

	return out
}

// started are b's units as its fix is recorded.
func (b *PlannedBatch) started() []StartedUnit {
	out := make([]StartedUnit, 0, len(b.Units))
	for _, u := range b.Units {
		out = append(out, StartedUnit{Key: u.Key, Alerts: slices.Clone(u.Alerts)})
	}

	return out
}

// notice says what b leaves out of what was asked for, "" for nothing.
func (b *PlannedBatch) notice() string {
	if b == nil || len(b.LeftOut) == 0 {
		return ""
	}

	return "Left out of this session, as something already handles them or they're no longer open: " +
		textutil.Series(b.LeftOut) + "."
}

// alertKeys are the keys of the alerts req names, its Alerts and then its Alert, each once,
// none empty.
func (req RepoLaunchRequest) alertKeys() []string {
	var out []string

	for _, key := range append(slices.Clone(req.Alerts), req.Alert) {
		if key != "" && !slices.Contains(out, key) {
			out = append(out, key)
		}
	}

	return out
}

// launchBatch returns the batch of the alerts keys a launch on the repository name with
// prompt, a batch prompt, takes on: each alert read open, a sample's refused, on name, of a
// kind prompt covers, and never a leaked secret (batchAlert), then the units they make
// (BatchReader.PlanBatch). It refuses in words the window shows.
func (s *Service) launchBatch(ctx context.Context, keys []string, name repo.Name, prompt prompts.Prompt,
) (*PlannedBatch, error) {
	if s.batches == nil {
		return nil, alertGone(keys[0])
	}

	found, err := s.batches.OpenAlerts(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("read the security alerts: %w", err)
	}

	for i, key := range keys {
		var a FoundAlert
		if i < len(found) {
			a = found[i]
		}

		if err = batchAlert(key, a, name, prompt); err != nil {
			return nil, err
		}
	}

	plan, err := s.batches.PlanBatch(ctx, name, keys)
	if err != nil {
		return nil, err
	}

	return &plan, nil
}

// batchAlert refuses, in words the window shows, a, the alert key as read, for a batch on
// the repository name with prompt: one not open, a sample's, one on another repository,
// one of a kind the prompt doesn't cover, and a leaked secret.
func batchAlert(key string, a FoundAlert, name repo.Name, prompt prompts.Prompt) error {
	if !a.Found {
		return alertGone(key)
	}

	if err := checkAlert(key, a.OpenAlert, name, prompt); err != nil {
		return err
	}

	if a.Alert.Kind == prompts.AlertSecretScanning {
		return uierr.New("A leaked secret is never fixed with others: revoke it first, then fix it alone.",
			fmt.Errorf("%w: %s", ErrSecretInBatch, key))
	}

	return nil
}
