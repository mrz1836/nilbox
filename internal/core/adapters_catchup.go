package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/catchup"
	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/manifests"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/procs"
	"github.com/mrz1836/nilbox/internal/scripts"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// catchUpDeps is what the catch-up of the clones is built from.
type catchUpDeps struct {
	settings  *settings.Service
	store     *inbox.Store
	tokens    github.Tokens
	client    *github.Client
	runner    execpath.Runner
	git       *gitread.Git
	locations *localrepos.Reader
	sweeps    *worktrees.Service
	scripts   *scripts.Service
	listener  catchup.Listener
	opts      Options
	logger    *slog.Logger
}

// newCatchUp builds what brings the clones up to date with GitHub: it lists them, and reads
// their origins, as the push watch does, fetches through the worktrees' one guarded fetch,
// pulls through Repo scripts' own pull while the setting says to, and asks GitHub where the
// branches are for Deps' Read again.
func newCatchUp(d catchUpDeps) *catchup.Service {
	return catchup.NewService(catchup.Config{
		Clones:   pushClones{settings: d.settings, home: d.opts.Home, reader: d.locations},
		Origins:  releaseOrigins{git: d.runner},
		Git:      d.git,
		Fetcher:  worktrees.NewFetcher(d.sweeps),
		Branches: d.store,
		Puller:   mergePuller{pulls: scripts.NewMergePulls(d.scripts)},
		Switch:   d.settings,
		GitHub:   branchHeads{tokens: d.tokens, client: d.client},
		Listener: d.listener,
		Clock:    d.opts.Clock,
		Logger:   d.logger,
	})
}

// mergePuller pulls a clone after a merge through Repo scripts' pull (catchup.Puller).
type mergePuller struct {
	pulls scripts.MergePulls
}

// Pull pulls branch into the clone at dir, saying catchup.ErrElsewhere for a clone on
// another branch.
func (p mergePuller) Pull(ctx context.Context, dir, branch string, number int) error {
	err := p.pulls.Pull(ctx, dir, branch, number)
	if errors.Is(err, scripts.ErrElsewhere) {
		return fmt.Errorf("%w: %w", catchup.ErrElsewhere, err)
	}

	return err
}

// branchHeads asks GitHub where the clones' branches are, borrowing the token as the other
// reads do (catchup.GitHub), counted as the clones' share of the budget.
type branchHeads struct {
	tokens github.Tokens
	client *github.Client
}

// BranchHeads returns where each repository's branches are, by its name's key.
func (b branchHeads) BranchHeads(ctx context.Context, asks []catchup.Ask) (map[string]catchup.Heads, error) {
	ctx = github.WithPurpose(ctx, github.PurposeClones)

	reqs := make([]github.BranchHeadsRequest, 0, len(asks))
	for _, a := range asks {
		reqs = append(reqs, github.BranchHeadsRequest{Repo: a.Repo, Branch: a.Branch})
	}

	got, err := github.WithToken(ctx, b.tokens, func(tok github.Token) (map[string]github.BranchHeads, error) {
		return b.client.FetchBranchHeads(ctx, tok, reqs)
	})

	switch {
	case errors.Is(err, github.ErrNotLoggedIn):
		return nil, uierr.New("You're not signed in to GitHub.", err)
	case err != nil:
		return nil, err
	}

	out := make(map[string]catchup.Heads, len(got))
	for key, h := range got {
		out[key] = catchup.Heads{Default: h.Default, DefaultOID: h.DefaultOID, BranchOID: h.BranchOID}
	}

	return out, nil
}

// clonesMoved tells what shows the clones of each one fetched or pulled without the window
// having asked for it: the Deps page, which reads the clones again on its next list; Repo
// scripts, which forgets what origin said of its branches; and then the window. It hears the
// catch-up's results (catchup.Listener) and every pull's end (scripts.Config's Pulled). The
// services are filled in once they are built, before any work starts.
type clonesMoved struct {
	deps    *manifests.Service
	scripts *scripts.Service
	events  event.Sink
}

// CaughtUp tells of the clones a merge had brought up to date.
func (m *clonesMoved) CaughtUp(results []catchup.Result) {
	moved := make([]manifests.Moved, 0, len(results))

	for _, r := range results {
		moved = append(moved, manifests.Moved{Dir: r.Dir, Problem: r.Problem, Held: r.Held})

		// A pull keeps the commit it fetched as origin's answer; a fetch leaves an older one.
		scripts.ForgetOrigin(m.scripts, r.Dir)
	}

	manifests.Tell(m.deps, moved)
	event.Or(m.events).Emit(event.ClonesUpdated{})
}

// Pulled tells of the clone at dir, once a pull has let go of it.
func (m *clonesMoved) Pulled(dir string) {
	manifests.Pulled(m.deps, dir)
	event.Or(m.events).Emit(event.ClonesUpdated{})
}

// depsUpstream brings the Deps page's clones up to date before a read the user asks for
// (manifests.Upstream).
type depsUpstream struct {
	clones *catchup.Service
}

// CatchUp brings clones up to date with GitHub, and returns why one couldn't be, by folder.
func (u depsUpstream) CatchUp(
	ctx context.Context, clones []manifests.UpstreamClone, fetching func(done, total int),
) (map[string]string, error) {
	asked := make([]catchup.Clone, 0, len(clones))
	for _, c := range clones {
		asked = append(asked, catchup.Clone{Dir: c.Dir, Repo: c.Repo, Base: c.Base})
	}

	return u.clones.CatchUp(ctx, asked, fetching)
}

// catchUpOutcomes hands the catch-up the pull requests the inbox saw merge, through it, the
// review sheet, or a read that found one merged (inbox.OutcomeSink, a sink of
// outcomesFanOut), which it only queues. The service is filled in once it is built, before
// any work starts.
type catchUpOutcomes struct {
	clones *catchup.Service
}

// Settle hands over every merged pull request among outcomes, with the branch it went into.
func (o *catchUpOutcomes) Settle(_ context.Context, outcomes []inbox.Outcome) {
	if o == nil || o.clones == nil {
		return
	}

	var merges []catchup.Merge

	for _, out := range outcomes {
		if out.Ref.Kind == item.KindPR && out.GitHub.State == github.StateMerged {
			merges = append(merges, catchup.Merge{Repo: out.Ref.Repo, Number: out.Ref.Number, Base: out.GitHub.Base})
		}
	}

	if len(merges) > 0 {
		o.clones.Merged(merges)
	}
}

// cloneWork tells whether a coding agent works in a clone itself, so a pull after a merge
// leaves its files alone (scripts.Config's Working): one the app follows, one started by
// hand, or a routine's run in the background. A shell or an editor open there holds nothing
// back, as it wouldn't the user's own pull.
type cloneWork struct {
	procs  procs.Lister
	agents worktrees.AgentProcesses
	runs   worktrees.RunFolders
}

// Working names the agent working in the clone at dir, as in "Claude is running in the
// clone", or "" for none. It fails when the processes, or the sessions, can't be read.
func (w cloneWork) Working(ctx context.Context, dir string) (string, error) {
	for _, run := range w.runs.RunFolders(ctx) {
		if inCheckout(dir, run.Dir) {
			return agentWords(run.Agent) + " is running in the clone in the background", nil
		}
	}

	list, err := w.procs.Processes(ctx)
	if err != nil {
		return "", fmt.Errorf("list the processes: %w", err)
	}

	named, err := w.agents.AgentProcesses(ctx)
	if err != nil {
		return "", fmt.Errorf("read the sessions' processes: %w", err)
	}

	running := procs.WithoutServices(procs.Others(list, os.Getpid()), agentPrograms())

	for _, p := range procs.Within(running, dir) {
		if id := agentRunning(p, named); id != agent.Inherit && inCheckout(dir, p.Dir) {
			return agentWords(id) + " is running in the clone", nil
		}
	}

	return "", nil
}

// agentPrograms are the programs the coding agents run as, whose background services work
// in no clone.
func agentPrograms() []string {
	all := agent.All()
	out := make([]string, 0, len(all))

	for _, a := range all {
		out = append(out, a.Command)
	}

	return out
}

// agentRunning is the agent the process p runs: the followed session's it is, as named says, or
// the one its program is; agent.Inherit for none.
func agentRunning(p procs.Process, named map[int]agent.ID) agent.ID {
	if id, ok := named[p.PID]; ok {
		return id
	}

	a, _ := agent.OfProcess(p.Command)

	return a.ID
}

// agentWords is the agent's name, or "An agent" for one this build doesn't know.
func agentWords(id agent.ID) string {
	a, err := agent.Lookup(id)
	if err != nil {
		return "An agent"
	}

	return a.Name
}

// inCheckout reports whether folder is in the checkout of the clone at dir itself: dir or
// inside it, but not in another checkout there, as a worktree under .claude/worktrees or a
// submodule is, whose top folder holds a .git of its own.
func inCheckout(dir, folder string) bool {
	root, at := paths.Resolved(dir), paths.Resolved(folder)

	for at != root {
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return false
		}

		up := filepath.Dir(at)
		if up == at {
			return false
		}

		at = up
	}

	return true
}
