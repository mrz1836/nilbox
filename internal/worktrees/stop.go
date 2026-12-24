package worktrees

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/uierr"
)

var (
	// ErrNotLeftBehind is returned by StopDetached for a process that isn't one left
	// behind (Session.CanStop): only the user should stop it, where it runs.
	ErrNotLeftBehind = errors.New("the process isn't one left behind in the worktree")

	// errNoStop is returned by StopDetached without a Config.Stop.
	errNoStop = errors.New("processes can't be stopped here")
)

// StopPick is a process the user asked to stop, as the listing showed it.
type StopPick struct {
	// PID is its ID, and Command its program's name: a PID another program has since is
	// not the process the user saw.
	PID     int    `json:"pid"`
	Command string `json:"command"`
}

// StopDetached ends the processes picked, each left behind in the worktree (its Session's
// CanStop), with what they started there, so the worktree can be removed. The processes
// are read again first: one that has ended counts as stopped, and when one is no longer a
// process left behind, or that can't be told, none is stopped. It changes nothing in the
// worktree, so it holds no lock.
func (s *Service) StopDetached(ctx context.Context, repoPath, path string, picks []StopPick) error {
	if s.stop == nil || s.describe == nil {
		return errNoStop
	}

	g, err := s.checkedGit(ctx, repoPath)
	if err != nil {
		return err
	}

	e, err := s.entryOf(ctx, g, repoPath, path)
	if err != nil {
		return err
	}

	pids, err := s.leftIn(ctx, e.Path, picks)
	if err != nil || len(pids) == 0 {
		return err
	}

	if err = s.stop(ctx, pids); err != nil {
		return fmt.Errorf("stop what was left running in %s: %w", s.display(e.Path), err)
	}

	s.logger.InfoContext(ctx, "stopped what was left running in a worktree", "path", s.display(e.Path), "pids", pids)

	return nil
}

// leftIn reads the running processes and the followed agents again, and returns those to
// stop in dir for picks, by PID (picked), or why none is when either can't be read.
func (s *Service) leftIn(ctx context.Context, dir string, picks []StopPick) ([]int, error) {
	running, known := s.processes(ctx)
	if !known {
		return nil, uierr.New("The running processes couldn’t be listed, so nothing was stopped. Try again.",
			ErrSessionsUnknown)
	}

	// Unlike a listing, which only loses their names, this must know the followed agents.
	var agents map[int]agent.ID

	if s.agents != nil {
		var err error
		if agents, err = s.agents.AgentProcesses(ctx); err != nil {
			return nil, uierr.New("The agent sessions couldn’t be read, so nothing was stopped. Try again.",
				fmt.Errorf("%w: %w", ErrSessionsUnknown, err))
		}
	}

	within := procs.Within(running, dir)
	d := newDescriber(running, agents, s.runSessions(ctx), s.describe)

	return picked(sessionsOf(within, agents), picks, d, within)
}

// picked returns the processes to stop for picks, by PID: each of sessions picked, with
// those under it that work in the worktree too (within). A pick that has ended is passed
// over, and one that isn't left behind fails them all.
func picked(sessions []Session, picks []StopPick, d *sessionDescriber, within []procs.Process) ([]int, error) {
	inside := procs.ByPID(within)

	var pids []int

	for _, pick := range picks {
		i := slices.IndexFunc(sessions, func(s Session) bool { return s.PID == pick.PID && s.Command == pick.Command })
		if i < 0 {
			continue
		}

		d.describe(&sessions[i])

		if !sessions[i].CanStop {
			return nil, uierr.New(fmt.Sprintf("%s (pid %d) isn’t something left behind now, so nothing was stopped.",
				pick.Command, pick.PID), fmt.Errorf("%w: pid %d", ErrNotLeftBehind, pick.PID))
		}

		pids = append(pids, pick.PID)

		for _, p := range d.underIn(pick.PID, inside) {
			pids = append(pids, p.PID)
		}
	}

	slices.Sort(pids)

	return slices.Compact(pids), nil
}

// sessionDescriber describes the sessions of one reading of the running processes (Session's
// Args, Detached, and CanStop).
type sessionDescriber struct {
	byPID    map[int]procs.Process
	children map[int][]procs.Process
	read     func(int) (procs.Detail, bool)

	// kept are the processes nothing here stops: the followed agents' and the app's own
	// runs'.
	kept map[int]bool
}

// newDescriber returns a sessionDescriber over running, which reads each process once with read.
func newDescriber(
	running []procs.Process, agents map[int]agent.ID, runs runSessions, read func(int) (procs.Detail, bool),
) *sessionDescriber {
	d := &sessionDescriber{
		byPID:    procs.ByPID(running),
		children: make(map[int][]procs.Process),
		read:     onceEach(read),
		kept:     make(map[int]bool, len(agents)+len(runs.runs)),
	}

	for _, p := range running {
		d.children[p.PPID] = append(d.children[p.PPID], p)
	}

	for pid := range agents {
		d.kept[pid] = true
	}

	for _, r := range runs.runs {
		d.kept[r.PID] = true
	}

	return d
}

// describe fills in s from its process's detail, unless it is one of the app's own runs or
// the reading doesn't hold its process.
func (d *sessionDescriber) describe(s *Session) {
	p, listed := d.byPID[s.PID]
	if s.By != "" || !listed {
		return
	}

	if got, ok := d.read(s.PID); ok {
		s.Args, s.Detached = got.Args, !got.Terminal && procs.Adopted(p, d.byPID)
		s.CanStop = s.Detached && s.Agent == "" && d.leftBehind(s.PID, got.Args)
	}
}

// leftBehind reports whether a detached process with the command line args is safe to
// stop as one left behind: it is no app with a window, and neither it nor anything under
// it is a followed agent or the app's own run, or has a terminal. A terminal multiplexer's
// server, such as tmux's, has none itself, but the shells under it do, and they would end
// with it.
func (d *sessionDescriber) leftBehind(pid int, args string) bool {
	if d.kept[pid] || strings.Contains(args, ".app/Contents/") {
		return false
	}

	return !slices.ContainsFunc(d.under(pid), func(p procs.Process) bool {
		got, ok := d.read(p.PID)

		return d.kept[p.PID] || (ok && got.Terminal)
	})
}

// underIn returns the processes below pid that inside holds.
func (d *sessionDescriber) underIn(pid int, inside map[int]procs.Process) []procs.Process {
	return slices.DeleteFunc(d.under(pid), func(p procs.Process) bool {
		_, ok := inside[p.PID]

		return !ok
	})
}

// under returns every process below pid, each once, though a reused PID can make a loop.
func (d *sessionDescriber) under(pid int) []procs.Process {
	var out []procs.Process

	seen := map[int]bool{pid: true}

	for next := []int{pid}; len(next) > 0; next = next[1:] {
		for _, p := range d.children[next[0]] {
			if !seen[p.PID] {
				seen[p.PID] = true
				out = append(out, p)
				next = append(next, p.PID)
			}
		}
	}

	return out
}
