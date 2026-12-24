package worktrees

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// errFakeStop is a stop that failed.
var errFakeStop = errors.New("operation not permitted")

func TestCanStopOnlyWhatWasLeftBehind(t *testing.T) {
	t.Parallel()

	// Each case is process 10, detached, with 11 under it and 12 under that.
	list := []procs.Process{
		{PID: 10, PPID: 1, Command: "server", Dir: wtDir},
		{PID: 11, PPID: 10, Command: "sh", Dir: wtDir},
		{PID: 12, PPID: 11, Command: "sleep", Dir: "/"},
	}

	tests := []struct {
		name    string
		details map[int]procs.Detail
		agents  map[int]agent.ID
		runs    []RunFolder
		want    bool
	}{
		{name: "left behind", details: map[int]procs.Detail{10: {Args: "server x.js"}, 11: {}, 12: {}}, want: true},
		{name: "one under it has ended since", details: map[int]procs.Detail{10: {}}, want: true},
		{name: "in a terminal", details: map[int]procs.Detail{10: {Terminal: true}}},
		{name: "a terminal under it, as under tmux", details: map[int]procs.Detail{10: {}, 11: {}, 12: {Terminal: true}}},
		{name: "a followed agent under it", details: map[int]procs.Detail{10: {}}, agents: map[int]agent.ID{12: agent.Codex}},
		{name: "the app's own run", details: map[int]procs.Detail{10: {}}, runs: []RunFolder{{Dir: wtDir, PID: 10}}},
		{name: "an app", details: map[int]procs.Detail{10: {Args: "/Applications/Some Editor.app/Contents/MacOS/Editor"}}},
		{name: "unread"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newDescriber(list, tt.agents, runSessions{runs: tt.runs}, (&describer{details: tt.details}).describe)
			s := Session{PID: 10, Command: "server"}
			d.describe(&s)

			assert.Equal(t, tt.want, s.CanStop)
		})
	}

	loop := newDescriber([]procs.Process{{PID: 5, PPID: 6}, {PID: 6, PPID: 5}}, nil, runSessions{}, nil)
	assert.Equal(t, []procs.Process{{PID: 6, PPID: 5}}, loop.under(5), "a loop ends")
}

func TestStopDetached(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	repo := e.newRepo(t, "example-repo")
	wt := addWorktree(t, repo, filepath.Join(e.home, "wt", "left"), "left")

	running := &testutil.Lister[procs.Process]{List: []procs.Process{
		{PID: 100, PPID: 1, Command: "magefiles.test", Dir: wt},
		{PID: 101, PPID: 100, Command: "aws", Dir: wt},
		{PID: 102, PPID: 100, Command: "sleep", Dir: "/"},
		{PID: 200, PPID: 1, Command: "server", Dir: wt},
		{PID: 4100, PPID: 4000, Command: "fish", Dir: wt},
	}}
	details := &describer{details: map[int]procs.Detail{100: {}, 101: {}, 102: {}, 200: {}, 4100: {Terminal: true}}}

	var stopped [][]int

	newService := func() *Service {
		svc := e.linked(linkDeps{running: running})
		svc.describe = details.describe
		svc.stop = func(_ context.Context, pids []int) error {
			stopped = append(stopped, pids)

			return nil
		}

		return svc
	}

	svc := newService()
	left := StopPick{PID: 100, Command: "magefiles.test"}
	ctx := t.Context()

	require.NoError(t, svc.StopDetached(ctx, repo, wt, []StopPick{left, {PID: 999, Command: "gone"}, {PID: 200, Command: "reused"}}))
	assert.Equal(t, [][]int{{100, 101}}, stopped,
		"with what it started there; not one elsewhere, one not picked, or a PID another program has")

	stopped = nil

	require.NoError(t, svc.StopDetached(ctx, repo, wt, []StopPick{{PID: 999, Command: "gone"}}))
	require.ErrorIs(t, svc.StopDetached(ctx, repo, wt, []StopPick{left, {PID: 4100, Command: "fish"}}), ErrNotLeftBehind)
	require.ErrorIs(t, svc.StopDetached(ctx, repo, repo, []StopPick{left}), ErrMainWorktree)
	require.ErrorIs(t, svc.StopDetached(ctx, repo, filepath.Join(e.home, "nowhere"), []StopPick{left}), ErrNotAWorktree)
	require.ErrorIs(t, svc.StopDetached(ctx, e.home, wt, []StopPick{left}), ErrOutsideCloneRoot)

	unlisted := newService()
	unlisted.lister = &testutil.Lister[procs.Process]{Err: assert.AnError}
	require.ErrorIs(t, unlisted.StopDetached(ctx, repo, wt, []StopPick{left}), ErrSessionsUnknown)

	unnamed := newService()
	unnamed.agents = namedAgents{err: assert.AnError}
	require.ErrorIs(t, unnamed.StopDetached(ctx, repo, wt, []StopPick{left}), ErrSessionsUnknown)

	assert.Empty(t, stopped, "a refusal stops nothing")

	failing := newService()
	failing.stop = func(context.Context, []int) error { return errFakeStop }
	require.ErrorIs(t, failing.StopDetached(ctx, repo, wt, []StopPick{left}), errFakeStop)

	failing.stop = nil
	require.ErrorIs(t, failing.StopDetached(ctx, repo, wt, []StopPick{left}), errNoStop)
}
