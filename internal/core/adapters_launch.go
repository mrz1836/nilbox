package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/failedruns"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/sensitive"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/shellenv"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/workspacetrust"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// launchSettings is the part of the settings a launch reads.
func launchSettings(s settings.Settings) launcher.LaunchSettings {
	return launcher.LaunchSettings{
		DefaultAgent:    s.DefaultAgent,
		DefaultProfiles: maps.Clone(s.DefaultProfiles),
		WorktreeDefault: s.WorktreeDefault,
		Terminal:        s.Terminal,
		RunsTerminal:    s.RunsTerminal,
		CloneRoot:       s.CloneRoot,
		CloneLocations:  s.CloneLocations,
		TrustedBots:     s.TrustedBots,
		EffortOverrides: s.CodexEffort,
		FastMode:        s.CodexFast,
		APIKeys:         s.APIKeys(),
		FixTellAuthor:   s.FixTellAuthor,
		PaneShowsItem:   s.PaneShowsItem,
	}
}

// agentFinder is what a launch finds the agent's program with: opts' AgentFinder, else
// search.
func agentFinder(opts Options, search execpath.Search) execpath.Finder {
	if opts.AgentFinder != nil {
		return opts.AgentFinder
	}

	return search
}

// terminalRunner is what the terminal drivers run open and osascript with: opts' Runner,
// else environ, this process's environment, without the variables any agent's running
// session sets for the processes it starts (agent.SessionEnv), nor those a Pane tab sets
// (every PANE_* one, as pane.Client leaves them out of Pane's own CLI). macOS's open hands an
// app it starts the caller's whole environment, so a terminal app the app starts while it
// runs from a shell inside such a session or tab (as a build from source often does) would
// otherwise pass them to every tab opened in it: a session's variables, or a Pane tab's IDs,
// which Show in terminal reads as the session running in that Pane tab. The rest of the
// environment is kept as it is, and every other program runs as before.
func terminalRunner(opts Options, search execpath.Search, environ []string) execpath.Runner {
	if opts.Runner != nil {
		return opts.Runner
	}

	drop := slices.Concat(agent.SessionEnv(), paneVariables(environ))

	return execpath.Exec{Search: search, Env: shellenv.Without(environ, drop...)}
}

// paneVariables names each variable of environ a Pane tab sets in its shells: PANE_*.
func paneVariables(environ []string) []string {
	var names []string

	for _, kv := range environ {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "PANE_") {
			names = append(names, name)
		}
	}

	return names
}

// launchFiles checks the files of the pull requests a launch is for (launcher.FileChecker):
// the inbox's own checks, and the unattended one on its Autopilot face, which the window
// never reaches.
type launchFiles struct {
	*inbox.Service

	routines *inbox.Routines
}

// CheckFilesUnattended checks an item's files under the unattended scope.
func (f launchFiles) CheckFilesUnattended(ctx context.Context, itemID int64) (*sensitive.Check, error) {
	return f.routines.CheckFilesUnattended(ctx, itemID)
}

// worktreeMaker hands the launcher the worktrees package's Maker. It implements
// launcher.WorktreeMaker.
type worktreeMaker struct {
	maker *worktrees.Maker
}

// PlanWorktree says what EnsureWorktree would do.
func (m worktreeMaker) PlanWorktree(ctx context.Context, req launcher.WorktreeRequest) (launcher.Worktree, error) {
	got, err := m.maker.Plan(ctx, ensureRequest(req))

	return launcherWorktree(got), err
}

// EnsureWorktree finds or makes the item's worktree.
func (m worktreeMaker) EnsureWorktree(ctx context.Context, req launcher.WorktreeRequest) (launcher.Worktree, error) {
	got, err := m.maker.Ensure(ctx, ensureRequest(req))

	return launcherWorktree(got), launchWorktreeError(err)
}

// launchWorktreeError is an error of the worktrees package's Maker as the launcher reads it: a
// branch to start from that couldn't be fetched is launcher.ErrStartUnfetched too, so the
// launcher can say where a base branch was set. Its words and its chain stay as they are.
func launchWorktreeError(err error) error {
	if errors.Is(err, worktrees.ErrStartUnfetched) {
		return fmt.Errorf("%w: %w", launcher.ErrStartUnfetched, err)
	}

	return err
}

// DiscardWorktree removes a task's worktree a repository's launch made but couldn't start
// its session in, with its own branch, as the Worktrees tab's Remove does. It implements
// launcher.WorktreeDiscarder.
func (m worktreeMaker) DiscardWorktree(ctx context.Context, req launcher.WorktreeRequest, wt launcher.Worktree) error {
	_, err := m.maker.Discard(ctx, req.Clone, wt.Path, wt.Branch)

	return err
}

// ensureRequest converts the launcher's request for the worktrees package.
func ensureRequest(req launcher.WorktreeRequest) worktrees.EnsureRequest {
	return worktrees.EnsureRequest{
		Clone: req.Clone, Remote: req.Remote, Owner: req.Owner, Name: req.Name, Kind: req.Kind, Number: req.Number,
		DefaultBranch: req.DefaultBranch, Base: req.Base, Head: req.Head, Task: req.Task, Taken: slices.Clone(req.Taken),
	}
}

// launcherWorktree converts the worktrees package's answer for the launcher.
func launcherWorktree(e worktrees.Ensured) launcher.Worktree {
	return launcher.Worktree{
		Path: e.Path, Branch: e.Branch, Action: launcher.WorktreeAction(e.Action), Base: e.Base, Head: e.Head,
		Dirty: e.Dirty, Notice: e.Notice, Task: e.Task, DefaultBranch: e.DefaultBranch,
	}
}

// launchRuns hands the launcher the failed workflow run a fix of one names, as the failed
// runs' service last found it. It implements launcher.RunReader.
type launchRuns struct {
	runs *failedruns.Service
}

// FailedRun returns the failed run with key, and false for one the service doesn't remember.
func (l launchRuns) FailedRun(_ context.Context, key string) (launcher.FailedRun, bool, error) {
	run, ok := failedruns.Found(l.runs, key)
	if !ok {
		return launcher.FailedRun{}, false, nil
	}

	name, err := repo.Parse(run.Repo)
	if err != nil {
		return launcher.FailedRun{}, false, fmt.Errorf("the failed run %s: %w", key, err)
	}

	jobs := make([]prompts.RunJob, 0, len(run.Jobs))
	for _, j := range run.Jobs {
		jobs = append(jobs, prompts.RunJob{Name: j.Name, Step: j.Step})
	}

	return launcher.FailedRun{
		Repo: name, Fork: run.Fork, From: run.StartsFrom,
		Title: github.RunSubject{Workflow: run.Workflow, Branch: run.Ref}.Words(),
		Run: prompts.Run{
			ID: run.ID, URL: run.URL, Workflow: run.Workflow, File: run.File, Ref: run.Ref,
			OnTag: run.RefKind == failedruns.RefTag, Commit: run.Commit, Event: run.Event, Jobs: jobs,
		},
	}, true, nil
}

// repoFacts hands the launcher what the inbox last stored about a repository, which a
// repository's launch checks. It implements launcher.RepoFacts.
type repoFacts struct {
	store *inbox.Store
}

// RepoFacts returns what the last refresh stored about the repository name.
func (r repoFacts) RepoFacts(ctx context.Context, name repo.Name) (launcher.StoredRepo, error) {
	facts, err := r.store.RepoFacts(ctx, name)

	// The two types have the same fields, so a conversion copies every one, and a field
	// added to one but not the other stops the build here.
	return launcher.StoredRepo(facts), err
}

// withSecurity is cfg wired to the Security tab: the launcher reads the alert a fix names
// and records each fix that starts through alerts, and tells clones of each clone it makes
// and asks it before CloneRepo, each handed the tab's service once it is built.
func withSecurity(cfg launcher.Config, alerts *launchAlerts, clones *securityClones) launcher.Config {
	cfg.Alerts, cfg.Batches, cfg.Fixes, cfg.FixTasks = alerts, alerts, alerts, alerts
	cfg.Cloned, cfg.MayClone = clones.Cloned, clones.MayClone

	return cfg
}

// launchAlerts hands the launcher the open security alert a fix of one names, from the
// Security tab's service, which the launcher never imports, and records each fix that
// starts there. Its security is set once the Security tab's service is built, after the
// launcher, and before any launch. It implements launcher.AlertReader and
// launcher.FixRecorder.
type launchAlerts struct {
	security *secalerts.Service
}

// OpenAlert returns the open alert with key, and whether it is open, a sample alert marked
// so the launcher refuses its fix, and one a batch claims in force so marked too
// (secalerts.ClaimedAlerts).
func (a *launchAlerts) OpenAlert(ctx context.Context, key string) (launcher.OpenAlert, bool, error) {
	if a.security == nil {
		return launcher.OpenAlert{}, false, nil
	}

	open, err := a.security.OpenAlert(ctx, key)
	if err != nil || !open.Found {
		return launcher.OpenAlert{}, false, err
	}

	claimed, err := secalerts.ClaimedAlerts(ctx, a.security, []string{key})
	if err != nil {
		return launcher.OpenAlert{}, false, err
	}

	out := launcherAlert(open)
	out.ClaimedBy = claimed[key]

	return out, true, nil
}

// launcherAlert is o, an open alert of the Security tab, as the launcher reads it: its
// repository, what a prompt is filled in with, and whether it is a sample.
func launcherAlert(o secalerts.OpenAlert) launcher.OpenAlert {
	return launcher.OpenAlert{Repo: repo.Name{Owner: o.Owner, Repo: o.Name}, Alert: promptAlert(o), Sample: o.Sample}
}

// RecordFix records the fix of a security alert, or the batch, a launch started, on the
// Security tab, at once, so its rows follow the fix's session and pull request whatever the
// window does.
func (a *launchAlerts) RecordFix(ctx context.Context, fix launcher.StartedFix) error {
	if a.security == nil {
		return nil
	}

	var units []secalerts.LaunchedUnit

	if fix.Units != nil {
		units = make([]secalerts.LaunchedUnit, 0, len(fix.Units))
		for _, u := range fix.Units {
			units = append(units, secalerts.LaunchedUnit(u))
		}
	}

	return secalerts.RecordFix(ctx, a.security, secalerts.LaunchedFix{
		Alert: fix.Alert, Units: units, Branch: fix.Branch, Worktree: fix.Worktree, At: fix.At,
	})
}

// FixTasks returns the tasks the Security tab recorded a fix of the repository name under,
// resolved or not; none with no Security tab to read.
func (a *launchAlerts) FixTasks(ctx context.Context, name repo.Name) ([]string, error) {
	if a.security == nil {
		return []string{}, nil
	}

	return secalerts.FixTasks(ctx, a.security, name)
}

// OpenAlerts returns the alerts with keys a batch names, in the order asked, each with
// whether it is open, a sample alert marked so the launcher refuses the batch; none open
// with no Security tab to read.
func (a *launchAlerts) OpenAlerts(ctx context.Context, keys []string) ([]launcher.FoundAlert, error) {
	out := make([]launcher.FoundAlert, len(keys))

	if a.security == nil {
		return out, nil
	}

	open, err := secalerts.OpenAlerts(ctx, a.security, keys)
	if err != nil {
		return nil, err
	}

	for i, o := range open {
		if o.Found {
			out[i] = launcher.FoundAlert{OpenAlert: launcherAlert(o), Found: true}
		}
	}

	return out, nil
}

// PlanBatch returns the fix units of the Security tab that clear the alerts keys on the
// repository name, each whole, worst first, with its line on the checklist, or why none
// can start, in words (secalerts.BatchOfAlerts).
func (a *launchAlerts) PlanBatch(ctx context.Context, name repo.Name, keys []string) (launcher.PlannedBatch, error) {
	if a.security == nil {
		return launcher.PlannedBatch{}, uierr.New("Security alerts are off, so there is nothing to fix.", secalerts.ErrBadBatch)
	}

	b, err := secalerts.BatchOfAlerts(ctx, a.security, name.String(), keys)
	if err != nil {
		return launcher.PlannedBatch{}, err
	}

	out := launcher.PlannedBatch{Units: make([]launcher.PlannedUnit, 0, len(b.Units)), LeftOut: b.LeftOutNames()}

	for _, u := range b.Units {
		out.Units = append(out.Units, launcher.PlannedUnit{Key: u.Key, Alerts: unitAlertKeys(u), Line: promptUnit(u)})
	}

	return out, nil
}

// unitAlertKeys are the keys of what u clears: its alerts', then its clone rows' (Blast.Key).
func unitAlertKeys(u secalerts.Unit) []string {
	out := make([]string, 0, len(u.Alerts)+len(u.Clones))

	for _, a := range u.Alerts {
		out = append(out, a.Key)
	}

	for _, c := range u.Clones {
		out = append(out, c.Blast.Key)
	}

	return out
}

// promptUnit is u, a fix unit of the Security tab, as a batch's checklist names it: its kind,
// named alike in both packages, the worst of what it clears, how many alerts and rows the
// clones alone raise, and a bump's package, ecosystem, manifest, and version, or a rule's
// tool, places, and files.
func promptUnit(u secalerts.Unit) prompts.FixUnit {
	out := prompts.FixUnit{
		Kind: prompts.AlertKind(u.Kind), Severity: string(u.Severity), Alerts: len(u.Alerts), Clones: len(u.Clones),
	}

	switch u.Kind {
	case secalerts.KindDependabot:
		out.Package, out.Ecosystem, out.Manifest, out.To = u.Package, u.Ecosystem, u.Manifest, u.To
		out.AtLeast = slices.Clone(u.AtLeast)
	case secalerts.KindCodeScanning:
		out.Rule, out.Tool, out.Places, out.Files = u.Rule, u.Tool, u.Places, slices.Clone(u.Files)
	case secalerts.KindSecretScanning:
	}

	return out
}

// promptAlert is the open alert o as a prompt for security alerts is filled in with: its
// kind, named alike in both packages, and its card's facts, never a secret, what its
// manifest requires worded as people read it (secalerts.RequirementWords).
func promptAlert(o secalerts.OpenAlert) prompts.Alert {
	a := o.Alert
	out := prompts.Alert{
		Kind: prompts.AlertKind(o.Kind), URL: a.URL, Severity: string(a.Severity), ManifestPath: a.ManifestPath,
		Requires: secalerts.RequirementWords(a.Requirements), Message: a.Message, NoAlert: o.NoAlert,
	}

	if loc := a.Location; loc != nil {
		out.Location = prompts.AlertLocation(loc.Path, loc.StartLine, loc.EndLine)
	}

	if adv := o.Advisory; adv != nil {
		out.Advisory, out.CVE, out.Package, out.Ecosystem = adv.GHSA, strings.Join(adv.CVEs, ", "), adv.Package,
			adv.Ecosystem
		out.VulnerableRange, out.PatchedVersion = adv.VulnerableRange, adv.PatchedVersion
	}

	if rule := o.Rule; rule != nil {
		out.Rule, out.Tool = cmp.Or(rule.ID, rule.Name), rule.Tool
	}

	if secret := o.Secret; secret != nil {
		out.SecretType, out.Provider = cmp.Or(secret.TypeName, secret.Type), secret.Provider
	}

	return out
}

// trusters returns each agent's Truster, which marks the folder a session starts in
// trusted in that agent's config.
func trusters(home string, logger *slog.Logger) map[agent.ID]launcher.Truster {
	return map[agent.ID]launcher.Truster{
		agent.Claude: workspacetrust.Claude{Home: home},
		agent.Codex:  workspacetrust.Codex{Home: home, Logger: logger},
	}
}

// launchItems hands the launcher the inbox's stored items, the signed-in account, and
// the clone each repository resolved to. It implements launcher.ItemStore.
type launchItems struct {
	*inbox.Store
}

// LaunchItems returns the stored items among ids, by id.
func (s launchItems) LaunchItems(ctx context.Context, ids []int64) ([]launcher.StoredItem, error) {
	stored, err := s.Store.LaunchItems(ctx, ids)
	if err != nil {
		return nil, err
	}

	items := make([]launcher.StoredItem, 0, len(stored))

	// The two types have the same fields, so a conversion copies every one, and a field
	// added to one but not the other stops the build here.
	for _, it := range stored {
		items = append(items, launcher.StoredItem(it))
	}

	return items, nil
}
