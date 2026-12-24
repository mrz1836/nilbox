package procs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/clock"
)

const (
	// stopGrace is how long Stop gives the processes to end on SIGTERM before it kills
	// those left.
	stopGrace = 5 * time.Second

	// killGrace is how long a killed process may take to go before Stop gives up on it.
	killGrace = 2 * time.Second

	// stopPoll is how often Stop looks whether they have ended.
	stopPoll = 50 * time.Millisecond
)

// ErrStillRunning is returned by Stop for a process that didn't end, even killed.
var ErrStillRunning = errors.New("the process is still running")

// Stop ends the processes with pids and waits until they are gone: SIGTERM to each, then,
// after five seconds, SIGKILL to those left. It signals each process alone, never its
// group, which can hold others. One already gone counts as stopped, and so does one whose
// PID another process has by the time it would be killed (StartedAt), which is never
// signaled. When ctx ends first it returns ctx's error, killing none.
func Stop(ctx context.Context, pids []int) error {
	started := make(map[int]time.Time, len(pids))
	for _, pid := range pids {
		started[pid] = StartedAt(pid)
	}

	left, err := signalEach(pids, false)
	if err != nil {
		return err
	}

	if left, err = waitGone(ctx, left, started, stopGrace); err != nil || len(left) == 0 {
		return err
	}

	if left, err = signalEach(left, true); err != nil {
		return err
	}

	if left, err = waitGone(ctx, left, started, killGrace); err != nil || len(left) == 0 {
		return err
	}

	return fmt.Errorf("%w: pid %d", ErrStillRunning, left[0])
}

// signalEach asks each of pids to end, or kills it with force, and returns those that were
// there. It goes on past one it can't signal, and returns the errors joined.
func signalEach(pids []int, force bool) ([]int, error) {
	var (
		there []int
		errs  []error
	)

	for _, pid := range pids {
		switch found, err := end(pid, force); {
		case err != nil:
			errs = append(errs, fmt.Errorf("stop pid %d: %w", pid, err))
		case found:
			there = append(there, pid)
		}
	}

	return there, errors.Join(errs...)
}

// waitGone waits up to grace for pids to end, and returns those still running as the
// process that started then.
func waitGone(ctx context.Context, pids []int, started map[int]time.Time, grace time.Duration) ([]int, error) {
	for waited := time.Duration(0); ; waited += stopPoll {
		pids = stillRunning(pids, started)
		if len(pids) == 0 || waited >= grace {
			return pids, nil
		}

		if err := clock.Sleep(ctx, stopPoll); err != nil {
			return pids, err
		}
	}
}

// stillRunning returns those of pids whose process is the one that started then.
func stillRunning(pids []int, started map[int]time.Time) []int {
	var left []int

	for _, pid := range pids {
		if Probe(pid) != Gone && StartedAt(pid).Equal(started[pid]) {
			left = append(left, pid)
		}
	}

	return left
}
