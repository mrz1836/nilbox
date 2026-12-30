package launcher

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/brand"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
)

// TabRefs finds where a folder's newest tab is in a terminal that hosts launches: the
// newest ref recorded for a session launched there, or "" when none was. The app adapts the
// sessions ledger to it.
type TabRefs interface {
	NewestTerminalRef(ctx context.Context, dir, terminal string) (string, error)
}

// forHost makes the plan fit a terminal that hosts launches, and leaves it alone for any
// other. The host names the variables its own tabs set that every script run there unsets
// (so the user stays the committer), listed after the agent's own so the Preview shows them,
// and the script gets the guard against running twice, with the words it prints.
func (p planned) forHost() planned {
	host, ok := p.driver.(terminal.Host)
	if !ok {
		return p
	}

	for _, name := range host.Unset() {
		if !slices.Contains(p.plan.Unset, name) {
			p.plan.Unset = append(p.plan.Unset, name)
		}
	}

	p.plan.RunOnce = &terminal.RunOnce{Message: p.endedWords(), LateMessage: lateWords()}

	return p
}

// subjectName is what the launch is named by in a host's words and its pane: the item as
// "<repository> #<number>", or a repository's launch as "<repository> · <prompt name>".
func (p planned) subjectName() string {
	if p.row.Kind == "" {
		return fmt.Sprintf("%s · %s", p.row.Name, p.res.Prompt.Name)
	}

	return fmt.Sprintf("%s #%d", p.row.Name, p.row.Number)
}

// paneName is the name of the host's pane for the launch: names and numbers only. A launch
// in the clone itself, an item's or a repository's with its worktree off, is named by the
// repository alone, since the pane is the clone's.
func (p planned) paneName() string {
	if p.worktree == nil {
		return p.row.Name
	}

	return p.subjectName()
}

// tabTitle is the host's tab title: the agent's name and, for a launch, the prompt's
// nickname, or its name when it has none, or nothing more when it has neither; for a resume
// or a take-over, "Resume".
func (p planned) tabTitle(resumed bool) string {
	what := cmp.Or(p.res.Prompt.Nickname, p.res.Prompt.Name)
	if resumed {
		what = "Resume"
	}

	if what == "" {
		return p.res.Agent.Name
	}

	return p.res.Agent.Name + " · " + what
}

// pageURL is the item's github.com page, for a host to show beside the agent, or "" for a
// repository's launch, for a launch that wasn't asked to show it, and for an address that
// isn't one of github.com's. It is the item's own address, as GitHub gave it.
func (p planned) pageURL() string {
	if !p.showItem || p.row.Kind == "" || !strings.HasPrefix(p.row.URL, "https://github.com/") {
		return ""
	}

	return p.row.URL
}

// endedWords is what a launch script run again prints in a host's tab: that the session
// ended, and where to carry it on. A repository's launch can't be resumed, so it says to
// launch again.
func (p planned) endedWords() string {
	if p.row.Kind == "" {
		return fmt.Sprintf("%s: this launch from %s has ended. Launch it again from %s to start a new one.",
			p.subjectName(), brand.Name, brand.Name)
	}

	return fmt.Sprintf("%s: this session was started by %s and has ended. To carry it on, use Resume in the "+
		"item's sessions in %s, or Resume… there when several ended together.", p.subjectName(), brand.Name, brand.Name)
}

// lateWords is what a launch script prints when it first runs too late to be followed.
func lateWords() string {
	return fmt.Sprintf("This launch from %s didn't start in time, so it was dropped. Launch it again from %s.",
		brand.Name, brand.Name)
}

// open starts the launch's script in its terminal: a host is handed the whole launch (its
// folder, clone, names, and the newest tab it recorded for the folder), any other terminal
// just the script. A quiet launch (a routine's, which nobody asked for, and each of a
// ResumeMany's but its last) never takes focus.
func (s *Service) open(ctx context.Context, p planned, script string, ref sessionRef) (terminal.Opened, error) {
	host, ok := p.driver.(terminal.Host)
	if !ok {
		return terminal.Opened{}, p.driver.Open(ctx, script)
	}

	known := ""

	if s.refs != nil {
		var err error

		if known, err = s.refs.NewestTerminalRef(ctx, p.plan.Dir, string(host.ID())); err != nil {
			s.logger.WarnContext(ctx, "could not read where this folder's last tab was", "error", err)

			known = ""
		}
	}

	return host.OpenLaunch(ctx, terminal.Launch{
		Script: script, Dir: p.plan.Dir, Clone: p.clone.Dir, Agent: string(p.res.Agent.ID), Repo: p.row.Name, Pane: p.paneName(),
		Tab: p.tabTitle(ref.resume != ""), Focus: !ref.quiet, Known: known, Page: p.pageURL(),
	})
}
