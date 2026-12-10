package pane

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/execpath"
)

// How long a call waits for the CLI before it gives up, by default: a read, and a write. A
// timed-out write is unconfirmed, not failed: killing the CLI doesn't stop Pane finishing.
const (
	DefaultReadTimeout  = 15 * time.Second
	DefaultWriteTimeout = 60 * time.Second
)

// Pane's codes that say how the CLI failed rather than why a command was refused.
const (
	codeNotRunning       = "ERR_RUNPANE_DAEMON_CONNECT_FAILED"
	codeNoSocket         = "ENOENT"
	codeDaemonTimeout    = "ERR_RUNPANE_DAEMON_TIMEOUT"
	codeDaemonClosed     = "ERR_RUNPANE_DAEMON_CLOSED"
	codeResultUnreadable = "ERR_RUNPANE_RESULT_UNREADABLE"
)

// restoreCommand is runpane's word for bringing an archived pane back. It is declared apart
// because TestNoGitCommandChangesAClone looks for the word in git's argv, and this is
// not git's.
const restoreCommand = "restore"

// The statuses that say the shim never ran its CLI: env, or the shim, could not find the
// program it starts (Pane moved, no Node left), or found one it can't run.
const (
	exitShimGone      = 127
	exitShimNotUsable = 126
)

// Client runs Pane's CLI. The zero timeouts mean the defaults. Whatever runner it is given,
// it runs the shim through env with its own changes to the environment (Pane's variables
// unset, the telemetry switches on) and holds the output to OutputLimit; a Client is safe
// for concurrent use when its Run is.
type Client struct {
	// Run starts the shim, through env, and the other programs it runs; NewRunner's runs
	// them in Env.
	Run execpath.Runner

	// Shim is the absolute path of the runpane shim (see Shim).
	Shim string

	// ReadTimeout and WriteTimeout bound a call that reads and one that changes something.
	ReadTimeout, WriteTimeout time.Duration

	// Env is the app's environment: the shim runs without the Pane variables it names, and
	// Start and Show give `open` only its HOME, PATH, USER, LOGNAME, TMPDIR, and SHELL, the
	// last only as LoginShell takes it.
	Env []string
}

// Repo is a repository saved in Pane.
type Repo struct {
	ID   int
	Path string
	Name string
}

// PaneInfo is one of Pane's panes, as `panes list` gives it. Archived panes are never listed.
type PaneInfo struct {
	ID           string
	Name         string
	WorktreePath string
	Status       string
	Ownership    string
	RepoID       int
	Paused       bool
}

// Opened names the pane and the tab a command made or used.
type Opened struct {
	PaneID  string
	PanelID string
}

// AdoptRequest is a pane to make of a folder that is already a worktree of a saved
// repository, with its first tab running ToolCommand.
type AdoptRequest struct {
	RepoID      int
	Path        string
	Name        string
	ToolCommand string
	Agent       agent.ID
	Title       string
	Folder      string

	// Focus selects the new tab (Pane is never raised by it).
	Focus bool
}

// TabRequest is a new tab in a pane, running ToolCommand.
type TabRequest struct {
	PaneID      string
	ToolCommand string
	Agent       agent.ID
	Title       string
	Focus       bool
}

// wireError is the {code, message} Pane's failures carry.
type wireError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// envelope is what every answer has: whether it worked, and why not.
type envelope struct {
	OK      *bool      `json:"ok"`
	Error   *wireError `json:"error"`
	Blocked *wireError `json:"blocked"`
}

// Repos lists the repositories saved in Pane.
func (c Client) Repos(ctx context.Context) ([]Repo, error) {
	var res struct {
		Repos []wireRepo `json:"repos"`
	}

	if err := c.call(ctx, false, &res, "repos", "list"); err != nil {
		return nil, err
	}

	return repos(res.Repos)
}

// AddRepo saves the clone at path in Pane, and reports whether that made it new.
func (c Client) AddRepo(ctx context.Context, path string) (Repo, bool, error) {
	if path == "" {
		return Repo{}, false, fmt.Errorf("%w: no path", ErrUnreadable)
	}

	var res struct {
		Created bool     `json:"created"`
		Repo    wireRepo `json:"repo"`
	}

	if err := c.call(ctx, true, &res, "repos", "add", "--path", path); err != nil {
		return Repo{}, false, err
	}

	repo, err := res.Repo.repo()
	if err != nil {
		return Repo{}, false, err
	}

	return repo, res.Created, nil
}

// Panes lists the repository's panes, or every repository's when repoID is 0. Archived
// panes are never listed.
func (c Client) Panes(ctx context.Context, repoID int) ([]PaneInfo, error) {
	words := []string{"panes", "list"}
	if repoID != 0 {
		words = append(words, "--repo", strconv.Itoa(repoID))
	}

	var res struct {
		Panes []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			WorktreePath string `json:"worktreePath"`
			Status       string `json:"status"`
			Ownership    string `json:"ownership"`
			RepoID       int    `json:"repoId"`
			Paused       bool   `json:"paused"`
		} `json:"panes"`
	}

	if err := c.call(ctx, false, &res, words...); err != nil {
		return nil, err
	}

	out := make([]PaneInfo, 0, len(res.Panes))

	for _, p := range res.Panes {
		if !ValidID(p.ID) {
			return nil, fmt.Errorf("%w: a pane's ID", ErrUnreadable)
		}

		out = append(out, PaneInfo{
			ID: p.ID, Name: p.Name, WorktreePath: p.WorktreePath, Status: p.Status,
			Ownership: p.Ownership, RepoID: p.RepoID, Paused: p.Paused,
		})
	}

	return out, nil
}

// Adopt makes a pane of an existing worktree, not a favorite, with its first tab running.
func (c Client) Adopt(ctx context.Context, r AdoptRequest) (Opened, error) {
	words := []string{"panes", "adopt", "--repo", strconv.Itoa(r.RepoID), "--path", r.Path, "--name", r.Name}
	words = appendTab(words, r.ToolCommand, r.Agent, r.Title)

	if r.Folder != "" {
		words = append(words, "--folder", r.Folder)
	}

	words = append(words, "--no-pinned", "--launch", focusFlag(r.Focus), "--source", "user")

	var res struct {
		Items []struct {
			OK      bool       `json:"ok"`
			PaneID  string     `json:"paneId"`
			PanelID string     `json:"panelId"`
			Error   *wireError `json:"error"`
		} `json:"items"`
	}

	env, err := c.exec(ctx, true, &res, words)
	if err != nil {
		return Opened{}, err
	}

	if len(res.Items) == 0 {
		return Opened{}, fmt.Errorf("%w: adopt answered no item", ErrUnreadable)
	}

	for _, item := range res.Items {
		if item.OK {
			continue
		}

		we := wireError{}
		if item.Error != nil {
			we = *item.Error
		}

		return Opened{}, refusal(we)
	}

	if !env.ok() {
		return Opened{}, fmt.Errorf("%w: adopt said no and named no reason", ErrUnreadable)
	}

	return opened(res.Items[0].PaneID, res.Items[0].PanelID)
}

// AddTab opens a new tab in a pane.
func (c Client) AddTab(ctx context.Context, r TabRequest) (Opened, error) {
	if !ValidID(r.PaneID) {
		return Opened{}, ErrBadID
	}

	words := appendTab([]string{"panels", "create", "--pane", r.PaneID}, r.ToolCommand, r.Agent, r.Title)
	words = append(words, focusFlag(r.Focus), "--source", "user")

	var res struct {
		PaneID  string `json:"paneId"`
		PanelID string `json:"panelId"`
	}

	if err := c.call(ctx, true, &res, words...); err != nil {
		return Opened{}, err
	}

	return opened(res.PaneID, res.PanelID)
}

// Restore brings an archived pane back. It leaves the folder alone.
func (c Client) Restore(ctx context.Context, paneID string) error {
	if !ValidID(paneID) {
		return ErrBadID
	}

	return c.call(ctx, true, nil, "panes", restoreCommand, "--pane", paneID)
}

// OpenPage opens url as a browser tab of the pane, in the background.
func (c Client) OpenPage(ctx context.Context, paneID, url string) error {
	if !ValidID(paneID) {
		return ErrBadID
	}

	return c.call(ctx, true, nil, "panels", "open", "--pane", paneID, "--url", url, "--tab", "--no-focus", "--source", "user")
}

// Archive archives a pane and keeps its worktree. A refusal (such as an agent mid-turn,
// code agent-busy) is a RefusedError.
func (c Client) Archive(ctx context.Context, paneID string) error {
	if !ValidID(paneID) {
		return ErrBadID
	}

	return c.call(ctx, true, nil, "panes", "archive", "--pane", paneID, "--source", "user")
}

// FocusTab selects a tab of a pane in Pane (and the pane itself when panelID is empty). It
// may raise Pane.
func (c Client) FocusTab(ctx context.Context, paneID, panelID string) error {
	if !ValidID(paneID) || (panelID != "" && !ValidID(panelID)) {
		return ErrBadID
	}

	words := []string{"panes", "focus", "--pane", paneID}
	if panelID != "" {
		words = append(words, "--panel", panelID)
	}

	return c.call(ctx, true, nil, append(words, "--source", "user")...)
}

// appendTab adds the flags a tab's command, agent, and title take. --agent is passed only for
// the agents Pane knows.
func appendTab(words []string, command string, a agent.ID, title string) []string {
	if command != "" {
		words = append(words, "--tool-command", command)
	}

	if a == agent.Claude || a == agent.Codex {
		words = append(words, agentFlag, string(a))
	}

	if title != "" {
		words = append(words, "--title", title)
	}

	return words
}

// focusFlag is the one of --focus and --no-focus a request carries.
func focusFlag(focus bool) string {
	if focus {
		return "--focus"
	}

	return "--no-focus"
}

// opened checks the IDs a command answered with.
func opened(paneID, panelID string) (Opened, error) {
	if !ValidID(paneID) || !ValidID(panelID) {
		return Opened{}, fmt.Errorf("%w: a pane or tab ID", ErrUnreadable)
	}

	return Opened{PaneID: paneID, PanelID: panelID}, nil
}

// wireRepo is a repository as Pane writes it.
type wireRepo struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// repo checks a repository as it is read: a Pane that answers ok with no ID or no folder
// gave an answer that can't be used.
func (r wireRepo) repo() (Repo, error) {
	if r.ID <= 0 || r.Path == "" {
		return Repo{}, fmt.Errorf("%w: a repository without an ID or a folder", ErrUnreadable)
	}

	return Repo{ID: r.ID, Path: r.Path, Name: r.Name}, nil
}

func repos(in []wireRepo) ([]Repo, error) {
	out := make([]Repo, 0, len(in))

	for _, r := range in {
		repo, err := r.repo()
		if err != nil {
			return nil, err
		}

		out = append(out, repo)
	}

	return out, nil
}

// ok reports whether the answer said it worked.
func (e envelope) ok() bool { return e.OK != nil && *e.OK }

// call runs a command and decodes its answer into into (nil reads none), failing when it
// did not work.
func (c Client) call(ctx context.Context, write bool, into any, words ...string) error {
	env, err := c.exec(ctx, write, into, words)
	if err != nil {
		return err
	}

	if !env.ok() {
		return fmt.Errorf("%w: %s said no and named no reason", ErrUnreadable, words[0])
	}

	return nil
}

// exec runs a command and decodes its answer into into, returning the envelope when the
// answer is readable and names no failure at the top. A command that exited non-zero but
// answered ok:true is believed: the answer is the contract, not the status.
func (c Client) exec(ctx context.Context, write bool, into any, words []string) (envelope, error) {
	timeout := cmp.Or(c.ReadTimeout, DefaultReadTimeout)

	if write {
		timeout = cmp.Or(c.WriteTimeout, DefaultWriteTimeout)

		words = append(slices.Clone(words), "--yes")
	}

	label := strings.Join(words[:min(2, len(words))], " ")

	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stdout, _, runErr := c.Run.Run(tctx, envProgram, shimArgs(c.Env, c.Shim, words)...)

	if ctx.Err() != nil {
		return envelope{}, ctx.Err()
	}

	if tctx.Err() != nil {
		return envelope{}, fmt.Errorf("pane %s: %w", label, ErrNotResponding)
	}

	if err := judgeRun(label, stdout, runErr); err != nil {
		return envelope{}, err
	}

	return decode(label, stdout, into)
}

// decode reads an answer: its envelope, whatever it names as a failure at the top, and then
// its own shape into into.
func decode(label string, stdout []byte, into any) (envelope, error) {
	var env envelope
	if err := json.Unmarshal(stdout, &env); err != nil || env.OK == nil {
		return envelope{}, fmt.Errorf("%w: pane %s", ErrUnreadable, label)
	}

	if env.Error != nil {
		return env, fmt.Errorf("pane %s: %w", label, refusalOrSentinel(*env.Error))
	}

	if env.Blocked != nil {
		return env, RefusedError(*env.Blocked)
	}

	if into != nil {
		if err := json.Unmarshal(stdout, into); err != nil {
			return env, fmt.Errorf("%w: pane %s", ErrUnreadable, label)
		}
	}

	return env, nil
}

// judgeRun reads what running the shim itself says: it could not be started, Pane is gone, or
// the output is over the cap. A non-zero exit with an answer is left to the answer.
func judgeRun(label string, stdout []byte, err error) error {
	switch {
	case errors.Is(err, execpath.ErrOutputLimit) || len(stdout) > OutputLimit:
		return fmt.Errorf("%w: pane %s printed more than %d bytes", ErrUnreadable, label, OutputLimit)
	case err == nil:
		return nil
	case execpath.ExitCode(err) == exitShimGone, execpath.ExitCode(err) == exitShimNotUsable:
		return fmt.Errorf("pane %s: %w", label, ErrNotInstalled)
	case execpath.ExitCode(err) >= 0:
		return nil
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("pane %s: %w: %w", label, ErrNotInstalled, err)
	default:
		return fmt.Errorf("pane %s: %w: %w", label, ErrNotResponding, err)
	}
}

// refusalOrSentinel reads a command's top-level error: Pane not running or not answering,
// an answer it could not read, or a refusal.
func refusalOrSentinel(e wireError) error {
	switch {
	case e.Code == codeNotRunning, e.Code == codeNoSocket && strings.Contains(e.Message, "Pane daemon"):
		return ErrNotRunning
	case e.Code == codeDaemonTimeout, e.Code == codeDaemonClosed:
		return ErrNotResponding
	case e.Code == codeResultUnreadable:
		return ErrUnreadable
	}

	return RefusedError(e)
}

// refusal reads an adopt item's error: a held folder, or any other refusal.
func refusal(e wireError) error {
	err := refusalOrSentinel(e)

	if r, ok := errors.AsType[RefusedError](err); ok {
		if h, isHeld := held(r); isHeld {
			return h
		}
	}

	return err
}
