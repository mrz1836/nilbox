// Package launcher starts a coding-agent session (Claude Code or Codex) on a pull
// request or issue, or on a repository itself, in a new worktree of its own (repo.go).
//
// A launch is built in layers so each OS-specific piece stays small:
//
//  1. Resolve works out the launch settings, the agent among them, from the launch menu's
//     choices, the prompt, the repository's and its owner's launch defaults, the profile,
//     and the app's settings.
//  2. A WorktreeMaker finds or makes the item's worktree (in Go, never in the script), and
//     BuildPlan turns the item, the profile, and the directory into an OS-independent
//     Plan: the agent binary and its arguments, and the environment.
//  3. A terminal.ScriptRenderer writes that plan as a script (POSIX sh today). The prompt
//     is kept in its own file and read by the script at run time, so prompt text never
//     appears on a command line and needs no shell quoting.
//  4. A terminal.Driver opens the script in the user's terminal app.
//
// Everything up to the terminal driver is pure and tested on every OS. The launcher
// itself never changes a clone: the script only changes into the directory and runs the
// agent, and only the worktrees package fetches and adds worktrees.
package launcher

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launcher/terminal"
	"github.com/mrz1836/nilbox/internal/profiles"
)

var (
	// ErrInvalidNumber is returned for an item number that is not positive.
	ErrInvalidNumber = errors.New("item number must be positive")

	// ErrInvalidTask is returned for a repository's launch whose task isn't one, or which
	// names an item too.
	ErrInvalidTask = errors.New("invalid repository task")

	// ErrRelativePath is returned when a path that must be absolute is not.
	ErrRelativePath = errors.New("path must be absolute")

	// ErrInvalidPermissionMode is returned for a profile permission mode the agent does
	// not accept.
	ErrInvalidPermissionMode = agent.ErrInvalidPermissionMode

	// ErrInvalidEnvKey is returned for a profile environment variable with an unusable name.
	ErrInvalidEnvKey = errors.New("invalid environment variable name")

	// ErrEmptyArg is returned for an empty add-dir entry.
	ErrEmptyArg = errors.New("empty argument")

	// ErrNULByte is returned when a path, argument, or environment value contains a NUL
	// byte, which no script or process argument can carry.
	ErrNULByte = errors.New("value contains a NUL byte")

	// ErrConflictingExtraArg is returned when a profile's extra arguments try to set a
	// permission switch. Permissions come only from the launcher's own policy, so an
	// outside contributor's item can never be launched with more access than it allows.
	ErrConflictingExtraArg = errors.New("extra argument conflicts with the launch permission policy")
)

// Item is the pull request or issue a session is launched on.
type Item struct {
	// Kind is the kind of item.
	Kind item.Kind

	// Number is the pull request or issue number.
	Number int

	// URL is the item's web address.
	URL string

	// Title is the item's title, as written by its author.
	Title string

	// Repo is the item's repository as "owner/name".
	Repo string

	// Branch is a pull request's head branch, or "" for an issue.
	Branch string

	// Trusted reports whether the item's author is trusted (see the trust package).
	Trusted bool
}

// Clone is the local working tree a session starts in, or whose worktree it starts in.
type Clone struct {
	// Dir is the clone's absolute directory.
	Dir string

	// Remote is the clone's remote for the item's repository, such as "origin", or
	// "upstream" in a fork's clone.
	Remote string
}

// Request is everything BuildPlan needs to plan one launch.
type Request struct {
	// Item is the pull request or issue to launch on.
	Item Item

	// Agent is the coding agent to start.
	Agent agent.ID

	// Profile supplies the model, effort, permissions, extra directories, extra
	// arguments, and environment.
	Profile profiles.Profile

	// Dir is the absolute directory the session starts in: the item's worktree, or the
	// clone.
	Dir string

	// FullAccessOverride lifts the outside-contributor restriction for this launch. The
	// profile's own plan and permission settings still apply.
	FullAccessOverride bool

	// BinaryPath is the agent binary's absolute path.
	BinaryPath string

	// PromptFile is the prompt file's absolute path, or "" when WriteLaunchFiles will
	// choose it.
	PromptFile string

	// SessionName names the session in the agent's prompt box, its resume list, and the
	// terminal's title, or "" to leave it unnamed. An agent that cannot name sessions
	// ignores it.
	SessionName string

	// SessionID is the ID the app minted for the session, or "". An agent that takes no
	// session ID ignores it.
	SessionID string

	// ResumeID is the agent's own ID of a session to resume, or "" to start one. A
	// session resumed takes no prompt, and keeps the name it was started with.
	ResumeID string

	// TakeOver resumes a background run's conversation in the terminal (agent.Options):
	// an agent whose resume keeps the run's unattended note is first told someone answers.
	TakeOver bool

	// Fast starts the session in the agent's Fast mode. An agent without one ignores it.
	Fast bool

	// UseAPIKey lets an API key in the environment the session starts in sign the agent
	// in (agent.Agent.KeyEnv), as the user's setting for the agent says. Off, the plan
	// unsets those variables, so the agent runs on the profile's own sign-in.
	UseAPIKey bool

	// Fence is a background run's fence, which resolvePermission chooses its access from,
	// or nil for a click's launch. A fenced run takes none of the profile's extra
	// directories, and no extra argument that sets what the fence sets or loosens it.
	Fence *Fence

	// Task is a repository's launch's task, the base of its worktree's name, as
	// deps-20261121, for a launch on a repository rather than on an item: Item then names
	// the repository alone (Repo, URL, Title, Trusted), with no kind and number 0. "" for
	// an item's launch.
	Task string
}

// Plan is an OS-independent description of one launch. The prompt is passed first, or
// last for an agent whose prompt follows its flags, read from PromptFile when the script
// runs.
type Plan struct {
	// Kind and Number identify the item, for naming the launch files.
	Kind   item.Kind
	Number int

	// Task is a repository's launch's task, whose date names its launch files in place of
	// Kind and Number (repo-<YYYYMMDD>), or "" for an item's launch.
	Task string

	// Agent is the agent the plan starts.
	Agent agent.ID

	// Dir is the directory the session starts in.
	Dir string

	// Binary is the agent binary's absolute path.
	Binary string

	// Args are the agent's arguments besides the prompt, one argv element each.
	Args []string

	// PromptLast reports that the prompt follows Args (which then end with "--") rather
	// than coming first.
	PromptLast bool

	// NoPrompt reports a session resumed rather than started: the agent is passed Args
	// alone, and no prompt.
	NoPrompt bool

	// Env holds the environment variables to set.
	Env map[string]string

	// Unset lists environment variables to remove.
	Unset []string

	// PromptFile holds the prompt text the script passes to the agent.
	PromptFile string

	// Permission is a short summary of the session's permissions, for the UI.
	Permission string

	// RunOnce, when set, makes the launch script start nothing the second time it runs, or
	// when it comes too late: the guard a terminal that hosts launches needs, since it types
	// a tab's command again when its tab is resumed. Only the words are set here; the
	// script's writer names the marker and sets the deadline.
	RunOnce *terminal.RunOnce

	// access is the access the plan was built with: a background run's fence is worked out
	// from it as it starts (Backgrounds.Fenced), and a click's launch tells from it whether
	// its session may change files (agent.Access.Plans).
	access agent.Access
}

// Argv returns the full command line: the binary, then the prompt and Args, the prompt
// first unless PromptLast. Claude's prompt comes first because some of its flags (such as
// --add-dir) take several values and would otherwise swallow it; Codex's comes last,
// after "--", so it is never read as a flag or a subcommand. A NoPrompt plan passes Args
// alone, and prompt is ignored.
func (p Plan) Argv(prompt string) []string {
	argv := make([]string, 0, len(p.Args)+2)
	argv = append(argv, p.Binary)

	if p.NoPrompt {
		return append(argv, p.Args...)
	}

	if p.PromptLast {
		return append(append(argv, p.Args...), prompt)
	}

	argv = append(argv, prompt)

	return append(argv, p.Args...)
}

// BuildPlan plans a launch. It is pure: it reads no files and runs nothing.
//
// The agent spec writes the arguments, in order: the model, the effort, the permission
// flags the trust policy chose, one --add-dir=<dir> per extra directory, the profile's
// extra arguments verbatim, the session name where the agent takes one, and the session
// to start, where the agent takes its ID, or to resume. Extra
// arguments that try to set a permission switch are rejected with ErrConflictingExtraArg,
// and no plan is returned.
func BuildPlan(req Request) (Plan, error) {
	a, err := validateRequest(req)
	if err != nil {
		return Plan{}, err
	}

	perm, err := resolvePermission(a, req.Item.Trusted, req.FullAccessOverride, req.Profile, req.Fence)
	if err != nil {
		return Plan{}, err
	}

	dirs, err := addDirs(req.Profile.AddDirs)
	if err != nil {
		return Plan{}, err
	}

	if req.Fence != nil {
		// No extra directories: a fenced run's file tools stay in its worktree.
		dirs = nil
	}

	if err = agent.CheckAccess(a.ID, req.Profile.ExtraArgs); err != nil {
		return Plan{}, fmt.Errorf("%w: %w", ErrConflictingExtraArg, err)
	}

	args, err := agent.Args(a.ID, agentOptions(a, req, perm, dirs))
	if err != nil {
		return Plan{}, err
	}

	env, unset, err := AgentEnv(a, req.Profile, req.UseAPIKey)
	if err != nil {
		return Plan{}, err
	}

	plan := Plan{
		Kind:       req.Item.Kind,
		Number:     req.Item.Number,
		Task:       req.Task,
		Agent:      a.ID,
		Dir:        req.Dir,
		Binary:     req.BinaryPath,
		Args:       args,
		PromptLast: agent.PromptLast(a.ID),
		NoPrompt:   req.ResumeID != "",
		Env:        env,
		Unset:      unset,
		PromptFile: req.PromptFile,
		Permission: perm.summary,
		access:     perm.access,
	}

	if err = checkNUL(plan); err != nil {
		return Plan{}, err
	}

	return plan, nil
}

// agentOptions are what a launch passes the agent: the profile's choices, the access the
// policy chose, and the session to name, start, or resume, where the agent takes them.
func agentOptions(a agent.Agent, req Request, perm permission, dirs []string) agent.Options {
	opts := agent.Options{
		Model: req.Profile.Model, Effort: req.Profile.Effort, Access: perm.access, AddDirs: dirs,
		Extra: req.Profile.ExtraArgs, ResumeID: req.ResumeID, TakeOver: req.TakeOver && req.ResumeID != "",
		Fast: req.Fast && a.FastMode,
	}

	if a.SessionNames {
		opts.SessionName = req.SessionName
	}

	if a.SessionIDs && req.ResumeID == "" {
		opts.SessionID = req.SessionID
	}

	return opts
}

// script is what the plan's launch script runs, for a terminal.ScriptRenderer.
func (p Plan) script() terminal.Script {
	return terminal.Script{
		Dir: p.Dir, Binary: p.Binary, Args: p.Args, Env: p.Env, Unset: p.Unset, PromptFile: p.PromptFile,
		PromptLast: p.PromptLast, NoPrompt: p.NoPrompt, RunOnce: p.RunOnce,
	}
}

// validateRequest checks what the request launches on (checkSubject), its agent, and its
// paths, and returns the agent.
func validateRequest(req Request) (agent.Agent, error) {
	if err := checkSubject(req.Item.Kind, req.Item.Number, req.Task); err != nil {
		return agent.Agent{}, err
	}

	a, err := agent.Lookup(req.Agent)
	if err != nil {
		return agent.Agent{}, err
	}

	paths := map[string]string{"session directory": req.Dir, "agent binary": req.BinaryPath}
	if req.PromptFile != "" {
		paths["prompt file"] = req.PromptFile
	}

	for _, label := range slices.Sorted(maps.Keys(paths)) {
		if !filepath.IsAbs(paths[label]) {
			return agent.Agent{}, fmt.Errorf("%w: %s %q", ErrRelativePath, label, paths[label])
		}
	}

	return a, nil
}

// checkSubject checks what a launch is for, by its item's kind and number and its task: an
// item of a kind with a positive number, or, for a repository's launch, a task
// (validTask) with no kind and number 0.
func checkSubject(kind item.Kind, number int, task string) error {
	switch {
	case task != "" && (!validTask(task) || kind != "" || number != 0):
		return fmt.Errorf("%w: %q", ErrInvalidTask, task)
	case task != "":
		return nil
	case !kind.Valid():
		return fmt.Errorf("%w: %q", item.ErrInvalidKind, kind)
	case number <= 0:
		return fmt.Errorf("%w: %d", ErrInvalidNumber, number)
	default:
		return nil
	}
}

// addDirs checks a profile's extra directories: each must be a non-empty absolute path.
func addDirs(dirs []string) ([]string, error) {
	for _, dir := range dirs {
		if dir == "" {
			return nil, fmt.Errorf("%w: add-dir entry", ErrEmptyArg)
		}

		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("%w: add-dir %q", ErrRelativePath, dir)
		}
	}

	return slices.Clone(dirs), nil
}

// AgentEnv returns the environment variables a session of agent a on profile p sets, and
// those it unsets, over the environment it starts in. It is the one rule for every way the
// app starts an agent: a launch in the terminal, a resume, a take-over, a routine's run in
// the terminal, and a run in the background.
//
//   - A profile with a config directory sets the agent's config variable
//     (CLAUDE_CONFIG_DIR, CODEX_HOME) to it, overriding any value in the profile's env; the
//     default profile unsets it, so the agent's own default sign-in is used.
//   - Unless useKey, the variables that would sign the agent in with an API key in place of
//     the profile's own sign-in (agent.Agent.KeyEnv: Claude Code's ANTHROPIC_API_KEY and
//     ANTHROPIC_AUTH_TOKEN, Codex's OPENAI_API_KEY, CODEX_API_KEY, and
//     CODEX_ACCESS_TOKEN) are unset, and left out of the profile's env, so the profile's
//     sign-in is the one used. With useKey, a key in the environment passes through, as
//     the user's setting asked.
//   - The variables a running session of any agent sets for the processes it starts
//     (agent.SessionEnv: Claude Code's CLAUDECODE, CLAUDE_CODE_CHILD_SESSION, and the like,
//     Codex's CODEX_SANDBOX and CODEX_THREAD_ID) are unset, and left out of the profile's
//     env, every agent's whichever one starts: a session the app starts is never another's
//     child, even when the app, or the terminal it opens, was started from inside one. The
//     user's own settings beside them, such as CLAUDE_CODE_MAX_OUTPUT_TOKENS, pass through.
//
// The unset list is in that order: the config variable, the keys, then the sessions'
// variables, each agent's in its spec's order.
func AgentEnv(a agent.Agent, p profiles.Profile, useKey bool) (map[string]string, []string, error) {
	env := make(map[string]string, len(p.Env)+1)
	for key, value := range p.Env {
		if !terminal.ValidEnvName(key) {
			return nil, nil, fmt.Errorf("%w: %q", ErrInvalidEnvKey, key)
		}

		env[key] = value
	}

	if p.ConfigDir != "" && !filepath.IsAbs(p.ConfigDir) {
		return nil, nil, fmt.Errorf("%w: profile config directory %q", ErrRelativePath, p.ConfigDir)
	}

	var unset []string

	if p.ConfigDir == "" {
		unset = append(unset, a.ConfigEnv)
	}

	if !useKey {
		unset = append(unset, a.KeyEnv...)
	}

	unset = append(unset, agent.SessionEnv()...)

	for _, key := range unset {
		delete(env, key)
	}

	if p.ConfigDir != "" {
		env[a.ConfigEnv] = p.ConfigDir
	}

	return env, unset, nil
}

// checkNUL rejects a plan whose directory, binary, arguments, or environment holds a
// NUL byte.
func checkNUL(p Plan) error {
	values := append([]string{p.Dir, p.Binary, p.PromptFile}, p.Args...)
	for _, v := range p.Env {
		values = append(values, v)
	}

	for _, v := range values {
		if strings.ContainsRune(v, 0) {
			return ErrNULByte
		}
	}

	return nil
}
