// Package launchdefaults stores launch defaults for orgs and repositories: the coding
// agent, each agent's profile, model, and extra flags, the default prompt for each kind of
// item and for each situation a pull request can be in, and the effort, plan mode, and
// worktree that launches on their items start from; and a repository's base branch, where
// its new worktrees start and their pull requests open against.
//
// An owner's defaults (Name "") apply to every repository of that owner, and a
// repository's own defaults win over them. Every setting inherits when it is "", nil, or
// has no entry for the agent, so a row only holds what differs. The launcher resolves the
// full order: the app's settings, then the owner's defaults, the repository's, the chosen
// prompt's, and last the launch menu's. The base branch is the exception: only a
// repository's own defaults set it, and "" uses GitHub's default branch.
package launchdefaults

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
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/store"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// Fields an agent.FieldError can name, matching Input's JSON names. A per-agent field's
// error for one agent names it with agent.FieldFor, as in "profiles.codex".
const (
	FieldOwner         = "owner"
	FieldName          = "name"
	FieldAgent         = "agent"
	FieldProfiles      = "profiles"
	FieldPRPromptID    = "prPromptId"
	FieldIssuePromptID = "issuePromptId"
	FieldModels        = agent.FieldModels
	FieldEffort        = agent.FieldEffort
	FieldExtraFlags    = agent.FieldExtraFlags
	FieldOutside       = "autopilotOutside"
	FieldBaseBranch    = "baseBranch"

	// The default prompt for each situation a pull request can be in.
	FieldChecksPromptID    = "checksPromptId"
	FieldConflictsPromptID = "conflictsPromptId"
	FieldChangesPromptID   = "changesPromptId"
	FieldReviewPromptID    = "reviewPromptId"
	FieldRereviewPromptID  = "rereviewPromptId"
)

// Outside says whether Autopilot may run agents on outside contributors' items in an org
// or a repository: "" inherits (a repository's from its org, an org's off, since there is
// no app-wide switch), else off or on. On still means plan mode: an automatic run never
// lifts the outside contributor restriction.
type Outside string

// The choices.
const (
	OutsideInherit Outside = ""
	OutsideOff     Outside = "off"
	OutsideOn      Outside = "on"
)

// Valid reports one of the choices, inherit among them.
func (o Outside) Valid() bool {
	return o == OutsideInherit || o == OutsideOff || o == OutsideOn
}

// stored is the choice as its column stores it: NULL to inherit.
func (o Outside) stored() *string {
	if o == OutsideInherit {
		return nil
	}

	return new(string(o))
}

// outsideOf reads a stored choice; a value this build doesn't know inherits.
func outsideOf(stored *string) Outside {
	if o := Outside(store.Deref(stored)); o.Valid() {
		return o
	}

	return OutsideInherit
}

var (
	// ErrInvalidDefaults is returned when launch defaults cannot be saved (see
	// agent.ValidationError).
	ErrInvalidDefaults = errors.New("the launch defaults can't be saved")

	// ErrNotFound is returned when removing defaults that are not stored.
	ErrNotFound = errors.New("no launch defaults are stored for that org or repository")
)

// Defaults are one org's or repository's launch defaults. Every field is a plain value.
type Defaults struct {
	// Owner is the org or user; Name is the repository, or "" for the owner's defaults.
	Owner string `json:"owner"`
	Name  string `json:"name"`

	// Agent is the coding agent; agent.Inherit uses the app's default agent.
	Agent agent.ID `json:"agent"`

	// Profiles names each agent's profile; an agent with no entry inherits.
	Profiles map[agent.ID]string `json:"profiles"`

	// PRPromptID and IssuePromptID are the default prompts; nil inherits.
	PRPromptID    *int64 `json:"prPromptId"`
	IssuePromptID *int64 `json:"issuePromptId"`

	// ChecksPromptID, ConflictsPromptID, ChangesPromptID, ReviewPromptID, and
	// RereviewPromptID are the default prompt for a pull request whose checks fail, that
	// conflicts with its base, that a reviewer asked to change, that the user is asked to
	// review, and that the user is asked to review again; nil inherits.
	ChecksPromptID    *int64 `json:"checksPromptId"`
	ConflictsPromptID *int64 `json:"conflictsPromptId"`
	ChangesPromptID   *int64 `json:"changesPromptId"`
	ReviewPromptID    *int64 `json:"reviewPromptId"`
	RereviewPromptID  *int64 `json:"rereviewPromptId"`

	// Models is each agent's model; an agent with no entry inherits.
	Models map[agent.ID]string `json:"models"`

	// Effort is the effort level of every agent; "" inherits. An agent that lacks the
	// level launches with its own default.
	Effort string `json:"effort"`

	// PlanMode and Worktree turn plan mode and the worktree on or off; nil inherits.
	PlanMode *bool `json:"planMode"`
	Worktree *bool `json:"worktree"`

	// ExtraArgs is each agent's extra arguments, added after its profile's (an owner's
	// before its repository's), and ExtraFlags is them on one line, quoted.
	ExtraArgs  map[agent.ID][]string `json:"extraArgs"`
	ExtraFlags map[agent.ID]string   `json:"extraFlags"`

	// AutopilotOutside says whether Autopilot may run agents, in plan mode, on outside
	// contributors' items here; "" inherits.
	AutopilotOutside Outside `json:"autopilotOutside"`

	// BaseBranch is the branch a repository's new worktrees start from, for an issue, an
	// upgrade of its dependencies, or a fix of a security alert, and that their pull
	// requests open against, such as develop; "" uses GitHub's default branch. Only a
	// repository's defaults set it, never an org's, and it is never inherited.
	BaseBranch string `json:"baseBranch"`

	// UpdatedAt is when the defaults were last saved, as RFC 3339.
	UpdatedAt string `json:"updatedAt"`
}

// Target names the org or repository a Defaults is for: "acme-org" or
// "acme-org/example-repo".
func (d Defaults) Target() string {
	return target(d.Owner, d.Name)
}

// Input is launch defaults as the editor saves them.
type Input struct {
	Owner         string              `json:"owner"`
	Name          string              `json:"name"`
	Agent         agent.ID            `json:"agent"`
	Profiles      map[agent.ID]string `json:"profiles"`
	PRPromptID    *int64              `json:"prPromptId"`
	IssuePromptID *int64              `json:"issuePromptId"`

	// ChecksPromptID, ConflictsPromptID, ChangesPromptID, ReviewPromptID, and
	// RereviewPromptID are the default prompt for each situation a pull request can be in;
	// nil inherits.
	ChecksPromptID    *int64 `json:"checksPromptId"`
	ConflictsPromptID *int64 `json:"conflictsPromptId"`
	ChangesPromptID   *int64 `json:"changesPromptId"`
	ReviewPromptID    *int64 `json:"reviewPromptId"`
	RereviewPromptID  *int64 `json:"rereviewPromptId"`

	Models   map[agent.ID]string `json:"models"`
	Effort   string              `json:"effort"`
	PlanMode *bool               `json:"planMode"`
	Worktree *bool               `json:"worktree"`

	// ExtraFlags is each agent's extra arguments typed on one line, quoted as in a shell.
	ExtraFlags map[agent.ID]string `json:"extraFlags"`

	// AutopilotOutside says whether Autopilot may run agents, in plan mode, on outside
	// contributors' items here; "" inherits.
	AutopilotOutside Outside `json:"autopilotOutside"`

	// BaseBranch is the branch a repository's new worktrees start from and their pull
	// requests open against; "" uses GitHub's default branch. An org's must be "".
	BaseBranch string `json:"baseBranch"`
}

// Empty reports whether every setting inherits and no base branch is set.
func (in Input) Empty() bool {
	return in.Agent == agent.Inherit && !anySet(in.Profiles) && !in.namesAPrompt() && !anySet(in.Models) &&
		in.Effort == "" && in.PlanMode == nil && in.Worktree == nil && !anySet(in.ExtraFlags) &&
		in.AutopilotOutside == OutsideInherit && in.BaseBranch == ""
}

// namesAPrompt reports whether any default prompt is set, a kind's or a situation's.
func (in Input) namesAPrompt() bool {
	return slices.ContainsFunc([]*int64{
		in.PRPromptID, in.IssuePromptID, in.ChecksPromptID, in.ConflictsPromptID, in.ChangesPromptID, in.ReviewPromptID,
		in.RereviewPromptID,
	}, func(id *int64) bool { return id != nil })
}

// anySet reports whether any agent has a value that is not blank.
func anySet(m map[agent.ID]string) bool {
	for _, v := range m {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}

	return false
}

// Target is an org or repository the inbox has seen or a clone's origin names, offered
// when adding defaults and when pinning or muting.
type Target struct {
	// Owner is the org or user; Name is the repository, or "" for the owner.
	Owner string `json:"owner"`
	Name  string `json:"name"`

	// Items counts the inbox items listed for it now.
	Items int `json:"items"`

	// Cloned reports that a clone in the repository locations has this repository as its
	// origin; for an owner, that one of its repositories is cloned.
	Cloned bool `json:"cloned"`
}

// ProfileLookup finds an agent's stored profile by name, or returns
// profiles.ErrProfileNotFound. *profiles.Store implements it.
type ProfileLookup interface {
	Lookup(ctx context.Context, id agent.ID, name string) (profiles.Profile, error)
}

// PromptLookup finds a stored prompt by ID, or returns prompts.ErrPromptNotFound.
// *prompts.Store implements it.
type PromptLookup interface {
	Lookup(ctx context.Context, id int64) (prompts.Prompt, error)
}

// RepoSource lists the repositories the inbox has seen, for choosing where to add
// defaults.
type RepoSource interface {
	// Repos returns every repository that is not archived, by owner and then name
	// ignoring case, each with how many of its items the inbox lists now.
	Repos(ctx context.Context) ([]Target, error)
}

// CloneSource lists the GitHub repositories of the clones in the repository locations.
// *scripts.Service implements it.
type CloneSource interface {
	// RepoNames returns each clone's origin as owner/name, each once.
	RepoNames(ctx context.Context) ([]string, error)
}

// Config holds a Service's dependencies. Store, Profiles, and Prompts are required;
// Repos is needed only by Targets, and Clones is optional.
type Config struct {
	// Store holds the launch defaults.
	Store *Store

	// Profiles looks up the profiles a default may name.
	Profiles ProfileLookup

	// Prompts looks up the prompts a default may name.
	Prompts PromptLookup

	// Repos lists the repositories offered when adding defaults.
	Repos RepoSource

	// Clones lists the clones' repositories, offered beside the inbox's. Nil offers the
	// inbox's alone.
	Clones CloneSource

	// File is the copy of the launch defaults kept beside the database, written after
	// every change to them. Optional.
	File *File

	// Logger hears a copy that could not be written. Nil discards.
	Logger *slog.Logger
}

// Service manages the launch defaults.
type Service struct {
	store    *Store
	profiles ProfileLookup
	prompts  PromptLookup
	repos    RepoSource
	clones   CloneSource
	file     *File
	logger   *slog.Logger
}

// NewService returns a Service over cfg.
func NewService(cfg Config) *Service {
	return &Service{
		store: cfg.Store, profiles: cfg.Profiles, prompts: cfg.Prompts, repos: cfg.Repos, clones: cfg.Clones,
		file: cfg.File, logger: logging.Or(cfg.Logger),
	}
}

// List returns every stored launch default, by owner and then repository, each owner's
// own defaults first.
func (s *Service) List(ctx context.Context) ([]Defaults, error) {
	return s.store.All(ctx)
}

// Check validates launch defaults being edited, as Save would, without saving them.
func (s *Service) Check(ctx context.Context, in Input) ([]agent.FieldError, error) {
	_, fields, err := validate(ctx, s.profiles, s.prompts, in.normalized())

	return textutil.NonNil(fields), err
}

// Save stores an org's or repository's launch defaults, replacing any it had. Defaults
// where every setting inherits are removed instead, since they would change nothing.
func (s *Service) Save(ctx context.Context, in Input) (Defaults, error) {
	in = in.normalized()

	checked, fields, err := validate(ctx, s.profiles, s.prompts, in)
	if err != nil {
		return Defaults{}, err
	}

	if len(fields) > 0 {
		return Defaults{}, &agent.ValidationError{Err: ErrInvalidDefaults, Fields: fields}
	}

	if in.Empty() {
		if err = s.store.remove(ctx, in.Owner, in.Name); err != nil && !errors.Is(err, ErrNotFound) {
			return Defaults{}, err
		}

		s.saved(ctx)

		return emptyDefaults(in.Owner, in.Name), nil
	}

	stored, err := s.store.save(ctx, in, checked)
	if err != nil {
		return Defaults{}, err
	}

	s.saved(ctx)

	return stored, nil
}

// Remove deletes an org's (name "") or a repository's launch defaults.
func (s *Service) Remove(ctx context.Context, owner, name string) error {
	if err := s.store.remove(ctx, strings.TrimSpace(owner), strings.TrimSpace(name)); err != nil {
		return err
	}

	s.saved(ctx)

	return nil
}

// Targets lists the owners and repositories the inbox has seen, and those the clones in
// the repository locations have as their origin, each owner before its repositories, by
// owner and then name ignoring case, for choosing where to add defaults and what to pin or
// mute. It asks GitHub nothing. The inbox leaves out the repositories it knows are
// archived; a clone's is listed whatever GitHub says of it. A repository both have is
// listed once, as the inbox spells it, which is GitHub's spelling, and marked Cloned. An
// owner's Items adds up its repositories', it is Cloned when one of them is, and it is
// spelled as the first of its repositories the inbox has, else as its first.
//
// The clones that can't be listed are logged and left out, so a location that can't be
// read never empties the list; only a caller that has gone gets the error.
func (s *Service) Targets(ctx context.Context) ([]Target, error) {
	repos, err := s.repos.Repos(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the repositories: %w", err)
	}

	all := make([]listed, len(repos))
	for i, r := range repos {
		all[i] = listed{Target: r, inbox: true}
	}

	if all, err = s.withClones(ctx, all); err != nil {
		return nil, err
	}

	// Stable, so the inbox's own order, which its query sorts the same way, stands.
	slices.SortStableFunc(all, func(a, b listed) int {
		return cmp.Or(compareFold(a.Owner, b.Owner), compareFold(a.Name, b.Name))
	})

	out := make([]Target, 0, len(all))
	owner := -1
	inboxNamed := false // the owner is spelled as one of the inbox's repositories

	for _, r := range all {
		switch {
		case owner < 0 || !strings.EqualFold(out[owner].Owner, r.Owner):
			out = append(out, Target{Owner: r.Owner})
			owner, inboxNamed = len(out)-1, r.inbox
		case r.inbox && !inboxNamed:
			out[owner].Owner, inboxNamed = r.Owner, true
		}

		out[owner].Items += r.Items
		out[owner].Cloned = out[owner].Cloned || r.Cloned
		out = append(out, r.Target)
	}

	return out, nil
}

// listed is a repository Targets lists, and whether the inbox has it.
type listed struct {
	Target

	inbox bool
}

// withClones marks Cloned the repositories in all that a clone has as its origin, and
// adds the clones' others. A failure to list the clones is logged and all returned as it
// is, unless ctx is done.
func (s *Service) withClones(ctx context.Context, all []listed) ([]listed, error) {
	if s.clones == nil {
		return all, nil
	}

	names, err := s.clones.RepoNames(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("list the clones' repositories: %w", err)
		}

		s.logger.WarnContext(ctx, "could not list the clones' repositories", "error", err)

		return all, nil
	}

	at := make(map[string]int, len(all)+len(names))
	for i, r := range all {
		at[repo.Name{Owner: r.Owner, Repo: r.Name}.Key()] = i
	}

	for _, name := range names {
		n, err := repo.Parse(name)
		if err != nil {
			continue
		}

		if i, ok := at[n.Key()]; ok {
			all[i].Cloned = true

			continue
		}

		at[n.Key()] = len(all)
		all = append(all, listed{Owner: n.Owner, Name: n.Repo, Cloned: true})
	}

	return all, nil
}

// compareFold orders names ignoring case, as the inbox's query does.
func compareFold(a, b string) int {
	return cmp.Compare(strings.ToLower(a), strings.ToLower(b))
}

// saved writes the copy of the launch defaults after a change to them, or to a prompt
// they name. A failure is logged, not returned: the change is stored, and the copy is
// written again after the next one. The change is made whether or not the caller still
// waits, so the copy is too.
func (s *Service) saved(ctx context.Context) {
	if s.file == nil {
		return
	}

	ctx = context.WithoutCancel(ctx)

	if err := s.file.Save(ctx, s.store, s.prompts); err != nil {
		s.logger.WarnContext(ctx, "could not save the copy of the launch defaults", "path", s.file.Path(), "error", err)
	}
}

// Index holds launch defaults by org and repository, matched ignoring case.
type Index map[string]Defaults

// NewIndex indexes launch defaults by their target.
func NewIndex(all []Defaults) Index {
	idx := make(Index, len(all))
	for _, d := range all {
		idx[repo.Name{Owner: d.Owner, Repo: d.Name}.Key()] = d
	}

	return idx
}

// For returns an org's defaults and a repository's own, each nil when none are stored.
func (idx Index) For(name repo.Name) (org, own *Defaults) {
	if d, ok := idx[repo.Name{Owner: name.Owner}.Key()]; ok {
		org = &d
	}

	if d, ok := idx[name.Key()]; ok && name.Repo != "" {
		own = &d
	}

	return org, own
}

// OutsideAllowed says whether Autopilot may run agents, in plan mode, on outside
// contributors' items in the repository name, and where that was chosen: the
// repository's own choice wins over its org's, and with neither it is off, as there is no
// app-wide switch. from is "repo" or "org" for a choice, "" for none.
func (idx Index) OutsideAllowed(name repo.Name) (allowed bool, from string) {
	org, own := idx.For(name)

	switch {
	case own != nil && own.AutopilotOutside != OutsideInherit:
		return own.AutopilotOutside == OutsideOn, "repo"
	case org != nil && org.AutopilotOutside != OutsideInherit:
		return org.AutopilotOutside == OutsideOn, "org"
	default:
		return false, ""
	}
}

// BaseBranch returns the base branch the repository name's own defaults set, "" when they
// set none or none are stored. Its org's defaults are never read: a base branch is a
// repository's alone.
func (idx Index) BaseBranch(name repo.Name) string {
	if _, own := idx.For(name); own != nil {
		return own.BaseBranch
	}

	return ""
}

// emptyDefaults returns the defaults of a target that sets nothing.
func emptyDefaults(owner, name string) Defaults {
	return Defaults{
		Owner: owner, Name: name, Profiles: map[agent.ID]string{}, Models: map[agent.ID]string{},
		ExtraArgs: map[agent.ID][]string{}, ExtraFlags: map[agent.ID]string{},
	}
}

// normalized trims the owner, the name, the agent, each agent's entry, the outside
// contributors' choice, and the base branch, and leaves out each agent's entry that is
// blank. The effort is checked as given.
func (in Input) normalized() Input {
	in.Owner = strings.TrimSpace(in.Owner)
	in.Name = strings.TrimSpace(in.Name)
	in.Agent = agent.ID(strings.TrimSpace(string(in.Agent)))
	in.Profiles = trimmed(in.Profiles)
	in.Models = trimmed(in.Models)
	in.ExtraFlags = trimmed(in.ExtraFlags)
	in.AutopilotOutside = Outside(strings.TrimSpace(string(in.AutopilotOutside)))
	in.BaseBranch = strings.TrimSpace(in.BaseBranch)

	return in
}

// trimmed returns m with each value trimmed and blank ones left out; never nil.
func trimmed(m map[agent.ID]string) map[agent.ID]string {
	out := make(map[agent.ID]string, len(m))

	for id, v := range m {
		if v = strings.TrimSpace(v); v != "" {
			out[agent.ID(strings.TrimSpace(string(id)))] = v
		}
	}

	return out
}

// validate checks an Input and returns its models and extra arguments ready to store, or
// the problems that stop it being saved. An error means the checks themselves could not
// run.
func validate(ctx context.Context, known ProfileLookup, library PromptLookup, in Input) (agent.Checked, []agent.FieldError, error) {
	var fields []agent.FieldError

	add := func(field, message string) {
		if message != "" {
			fields = append(fields, agent.FieldError{Field: field, Message: message})
		}
	}

	add(FieldOwner, checkOwner(in.Owner))
	add(FieldName, checkName(in.Name))
	add(FieldAgent, checkAgent(in.Agent))

	if !in.AutopilotOutside.Valid() {
		add(FieldOutside, "Choose Inherit, Off, or On (plan mode only).")
	}

	add(FieldBaseBranch, checkBaseBranch(in.Name, in.BaseBranch))

	profileFields, err := checkProfiles(ctx, known, in.Profiles)
	if err != nil {
		return agent.Checked{}, nil, err
	}

	fields = append(fields, profileFields...)

	// A situation's prompt is a pull request's, so it must be one for pull requests.
	for _, p := range []struct {
		field string
		kind  item.Kind
		id    *int64
	}{
		{FieldPRPromptID, item.KindPR, in.PRPromptID},
		{FieldIssuePromptID, item.KindIssue, in.IssuePromptID},
		{FieldChecksPromptID, item.KindPR, in.ChecksPromptID},
		{FieldConflictsPromptID, item.KindPR, in.ConflictsPromptID},
		{FieldChangesPromptID, item.KindPR, in.ChangesPromptID},
		{FieldReviewPromptID, item.KindPR, in.ReviewPromptID},
		{FieldRereviewPromptID, item.KindPR, in.RereviewPromptID},
	} {
		msg, promptErr := checkPrompt(ctx, library, p.id, p.kind)
		if promptErr != nil {
			return agent.Checked{}, nil, promptErr
		}

		add(p.field, msg)
	}

	checked, settingFields := agent.CheckSettings(agent.Settings{
		Models: in.Models, Effort: in.Effort, ExtraFlags: in.ExtraFlags,
	})

	return checked, append(fields, settingFields...), nil
}

// checkOwner checks an org or user name.
func checkOwner(owner string) string {
	if !repo.ValidOwner(owner) {
		return "Choose an org or user, such as acme-org."
	}

	return ""
}

// checkName checks a repository name, which may be "" for an owner's defaults.
func checkName(name string) string {
	if name != "" && !repo.ValidRepo(name) {
		return "A repository name holds only letters, digits, and . _ -, can't start with -, and can't be . or .. alone."
	}

	return ""
}

// checkBaseBranch checks a base branch, which may be "" to use GitHub's default branch: a
// name git would take as a branch's and the app may hand it, set on a repository's
// defaults, never an org's (name "").
func checkBaseBranch(name, branch string) string {
	switch {
	case branch == "":
		return ""
	case name == "":
		return "Set a base branch on a repository, not an org."
	case !gitread.ValidBranch(branch):
		return "That isn't a branch name git would take, such as develop."
	default:
		return ""
	}
}

// checkAgent checks the coding agent, which may be agent.Inherit.
func checkAgent(id agent.ID) string {
	if id != agent.Inherit && !agent.Known(id) {
		return fmt.Sprintf("There's no coding agent called %q.", id)
	}

	return ""
}

// checkProfiles checks each agent's profile, in the agents' order.
func checkProfiles(ctx context.Context, known ProfileLookup, names map[agent.ID]string) ([]agent.FieldError, error) {
	var fields []agent.FieldError

	for _, id := range slices.Sorted(maps.Keys(names)) {
		a, err := agent.Lookup(id)
		if err != nil || id == agent.Inherit {
			fields = append(fields, agent.FieldError{
				Field: FieldProfiles, Message: fmt.Sprintf("There's no coding agent called %q.", id),
			})

			continue
		}

		_, err = known.Lookup(ctx, id, names[id])

		switch {
		case errors.Is(err, profiles.ErrProfileNotFound):
			fields = append(fields, agent.FieldError{
				Field:   agent.FieldFor(FieldProfiles, id),
				Message: fmt.Sprintf("There's no %s profile called %q.", a.Name, names[id]),
			})
		case err != nil:
			return nil, err
		}
	}

	return fields, nil
}

// checkPrompt checks a default prompt for kind, which may be nil to inherit.
func checkPrompt(ctx context.Context, library PromptLookup, id *int64, kind item.Kind) (string, error) {
	if id == nil {
		return "", nil
	}

	p, err := library.Lookup(ctx, *id)

	switch {
	case errors.Is(err, prompts.ErrPromptNotFound):
		return "That prompt no longer exists; choose another.", nil
	case err != nil:
		return "", err
	case p.IsReply():
		return fmt.Sprintf("%q is a review reply, not a prompt an agent can launch with.", p.Nickname), nil
	case !p.AppliesTo.Covers(kind):
		return fmt.Sprintf("%q isn't a prompt for %s.", p.Nickname, kind.Plural()), nil
	default:
		return "", nil
	}
}

// target names an org ("acme-org") or a repository ("acme-org/example-repo").
func target(owner, name string) string {
	if name == "" {
		return owner
	}

	return repo.Name{Owner: owner, Repo: name}.String()
}
