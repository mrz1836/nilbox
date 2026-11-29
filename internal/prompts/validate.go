package prompts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
)

// Limits on a prompt's names.
const (
	maxNameRunes     = 80
	maxNicknameRunes = 20
)

// Fields an agent.FieldError can name, matching Input's JSON names. A per-agent field's
// error for one agent names it with agent.FieldFor, as in "models.codex".
const (
	FieldName       = "name"
	FieldNickname   = "nickname"
	FieldAppliesTo  = "appliesTo"
	FieldAlertKinds = "alertKinds"
	FieldAction     = "replyAction"
	FieldBody       = "body"
	FieldModels     = agent.FieldModels
	FieldEffort     = agent.FieldEffort
	FieldExtraFlags = agent.FieldExtraFlags
)

// normalized trims the names and each agent's model, and turns Windows line endings into
// newlines. An Input with no purpose is an agent prompt's, whose reply action is cleared;
// a reply has no launch settings, and applies to pull requests unless it is a comment
// reply that names what it applies to: an approval and a request for changes are reviews.
// Only an agent prompt for security alerts covers kinds of alert, the ones this build
// knows, each once, in order.
func (in Input) normalized() Input {
	in.Name = strings.TrimSpace(in.Name)
	in.Nickname = strings.TrimSpace(in.Nickname)
	in.Body = strings.ReplaceAll(in.Body, "\r\n", "\n")

	if in.Purpose != PurposeReply {
		in.Purpose, in.ReplyAction = PurposeAgent, ""
	} else {
		in.AppliesTo = replyAppliesTo(in.ReplyAction, cmp.Or(in.AppliesTo, AppliesToPR))
		in.Effort, in.PlanMode, in.Worktree = "", nil, nil
		in.Models, in.ExtraFlags = nil, nil
	}

	models := make(map[agent.ID]string, len(in.Models))
	for id, model := range in.Models {
		models[id] = strings.TrimSpace(model)
	}

	in.Models = models
	in.AlertKinds = alertKindsOf(in.Purpose, in.AppliesTo, in.AlertKinds)

	return in
}

// validate checks an Input for the prompt with id (0 for a new one) and returns its
// models and extra arguments ready to store, or the problems that stop it being saved.
func validate(ctx context.Context, st *Store, id int64, in Input, usage Usage) (agent.Checked, []agent.FieldError) {
	checked, fields := validateFields(ctx, st, id, in, usage)

	if t, _ := parseFor(in.Purpose, in.Body, appliesToOrAny(in.Purpose, in.AppliesTo), in.AlertKinds); t == nil {
		fields = append(fields, agent.FieldError{Field: FieldBody, Message: "Fix the problems in the prompt's text."})
	}

	return checked, fields
}

// parseFor checks a prompt's text the way its purpose fills it in, for the kinds it applies
// to, and for a prompt for security alerts the kinds of alert it covers: a reply's in reply
// mode.
func parseFor(purpose Purpose, body string, appliesTo AppliesTo, kinds []AlertKind) (*Template, []Diagnostic) {
	if purpose == PurposeReply {
		return ParseReply(body, appliesTo)
	}

	return Parse(body, appliesTo, kinds...)
}

// validateFields checks every field but the text, which Parse checks.
func validateFields(ctx context.Context, st *Store, id int64, in Input, usage Usage) (agent.Checked, []agent.FieldError) {
	var fields []agent.FieldError

	add := func(field, message string) {
		if message != "" {
			fields = append(fields, agent.FieldError{Field: field, Message: message})
		}
	}

	add(FieldName, checkName(in.Name))
	add(FieldNickname, checkNickname(ctx, st, id, in.Nickname))

	if in.Purpose == PurposeReply {
		add(FieldAction, checkReplyAction(in.ReplyAction, usage))
		add(FieldAppliesTo, checkReplyAppliesTo(in.AppliesTo, usage))

		return agent.Checked{Models: map[agent.ID]string{}, Args: map[agent.ID][]string{}}, fields
	}

	add(FieldAppliesTo, cmp.Or(checkAppliesTo(in.AppliesTo, usage), checkRepoSwitch(ctx, st, id, in.AppliesTo, usage)))
	add(FieldAlertKinds, checkAlertKinds(in.AppliesTo, in.AlertKinds, usage))

	checked, overrides := agent.CheckSettings(agent.Settings{
		Models: in.Models, Effort: in.Effort, ExtraFlags: in.ExtraFlags,
	})

	return checked, append(fields, overrides...)
}

// invalid is the error for a prompt that cannot be saved for the reasons in fields.
func invalid(fields []agent.FieldError) error {
	return &agent.ValidationError{Err: ErrInvalidPrompt, Fields: fields}
}

// checkName checks a prompt's title.
func checkName(name string) string {
	switch {
	case name == "":
		return "Give the prompt a title."
	case utf8.RuneCountInString(name) > maxNameRunes:
		return fmt.Sprintf("Keep the title to %d characters.", maxNameRunes)
	case strings.ContainsFunc(name, unicode.IsControl):
		return "Keep the title on one line."
	default:
		return ""
	}
}

// checkNickname checks a prompt's nickname: short, one line, and not another prompt's.
func checkNickname(ctx context.Context, st *Store, id int64, nickname string) string {
	switch {
	case nickname == "":
		return "Give the prompt a nickname for the launch menu."
	case utf8.RuneCountInString(nickname) > maxNicknameRunes:
		return fmt.Sprintf("Keep the nickname to %d characters so it fits the launch button.", maxNicknameRunes)
	case strings.ContainsFunc(nickname, unicode.IsControl):
		return "Keep the nickname on one line."
	}

	taken, err := st.nicknameTaken(ctx, id, nickname)
	if err != nil {
		return "Couldn't check whether the nickname is free."
	}

	if taken {
		return fmt.Sprintf("Another prompt is already called %q.", nickname)
	}

	return ""
}

// checkAppliesTo checks what an agent prompt applies to: one of the five choices, covering
// every kind it is a default for, which a prompt for repositories or for security alerts
// covers none of, and for security alerts still while it is a kind of alert's default.
func checkAppliesTo(appliesTo AppliesTo, usage Usage) string {
	switch appliesTo {
	case AppliesToPR, AppliesToIssue, AppliesToAny, AppliesToRepo, AppliesToAlert:
	default:
		return "Choose what the prompt is for: pull requests, issues, both, repositories, or security alerts."
	}

	for _, kind := range usage.Kinds {
		if !appliesTo.Covers(kind) {
			return fmt.Sprintf("It's a default for %s (%s), so it has to apply to them.",
				kind.Plural(), describeUsage(usage))
		}
	}

	if appliesTo != AppliesToAlert && len(usage.Alerts) > 0 {
		return fmt.Sprintf("It's the default for %s, so it has to stay a prompt for security alerts. Choose "+
			"another default for them in Settings → Launching first.", alertKindsWords(usage.Alerts))
	}

	return ""
}

// checkRepoSwitch refuses to make the prompt with id (0 for a new one) a prompt for
// repositories or for security alerts while a routine runs it, as usage says: a routine runs
// its prompts on pull requests and issues, which neither ever launches on. One already for
// repositories or alerts stays free to change, since nothing switches from an item's; a
// routine that names it was refused before the change, and is refused again before each
// start.
func checkRepoSwitch(ctx context.Context, st *Store, id int64, appliesTo AppliesTo, usage Usage) string {
	if appliesTo.coversItems() || len(usage.Routines) == 0 {
		return ""
	}

	if id != 0 {
		if stored, err := st.Lookup(ctx, id); err == nil && !stored.AppliesTo.coversItems() {
			return ""
		}
	}

	return fmt.Sprintf("It's %s, and a routine runs its prompts on pull requests and issues, so it can't be for "+
		"%s.", describeUsage(Usage{Routines: usage.Routines}), appliesTo.noun())
}

// coversItems reports whether a prompt that applies to a launches on an item of some kind:
// every one but a prompt for repositories or for security alerts.
func (a AppliesTo) coversItems() bool {
	return a.Covers(item.KindPR) || a.Covers(item.KindIssue)
}

// noun names what a prompt that applies to a is for, in the plural, as in "security
// alerts".
func (a AppliesTo) noun() string {
	switch a {
	case AppliesToPR:
		return item.KindPR.Plural()
	case AppliesToIssue:
		return item.KindIssue.Plural()
	case AppliesToAny:
		return "pull requests and issues"
	case AppliesToRepo:
		return "repositories"
	case AppliesToAlert:
		return "security alerts"
	default:
		return "pull requests and issues"
	}
}

// checkAlertKinds checks the kinds of alert an agent prompt for security alerts covers, as
// normalized left them: at least one, and every kind whose default it is, as usage says. Any
// other prompt covers none.
func checkAlertKinds(appliesTo AppliesTo, kinds []AlertKind, usage Usage) string {
	if appliesTo != AppliesToAlert {
		return ""
	}

	if len(kinds) == 0 {
		return "Choose the kinds of alert it's for: Dependabot alerts, code scanning alerts, leaked secrets, or more than one."
	}

	for _, kind := range usage.Alerts {
		if !slices.Contains(kinds, kind) {
			return fmt.Sprintf("It's the default for %s, so it has to cover them. Choose another default for "+
				"them in Settings → Launching first.", kind.Plural())
		}
	}

	return ""
}

// checkReplyAction checks the review a reply is written for: one of the three, and the
// one every default it is needs.
func checkReplyAction(action ReplyAction, usage Usage) string {
	if !action.valid() {
		return "Choose the review the reply is for: an approval, a request for changes, or a comment."
	}

	for _, slot := range usage.Replies {
		if slot.Action() != action {
			return fmt.Sprintf("It's %s, so it has to stay a reply for that review.", slot.describe())
		}
	}

	return ""
}

// checkReplyAppliesTo checks what a reply applies to: one of the three choices, never
// repositories, which only an agent prompt is for, and pull requests while it is a default
// reply, which only the review sheet starts from.
func checkReplyAppliesTo(appliesTo AppliesTo, usage Usage) string {
	const choose = "Choose what the reply is for: pull requests, issues, or both."

	switch appliesTo {
	case AppliesToPR, AppliesToIssue, AppliesToAny:
	case AppliesToRepo, AppliesToAlert:
		// A reply is the text of a review or a comment on an item, never a repository's or
		// an alert's.
		return choose
	default:
		return choose
	}

	if len(usage.Replies) > 0 && !appliesTo.Covers(item.KindPR) {
		return fmt.Sprintf("It's %s, so it has to apply to pull requests.", usage.Replies[0].describe())
	}

	return ""
}

// appliesToOrAny returns appliesTo when a prompt with purpose may apply to it, else "any",
// so a prompt's text can be checked while its kind is still being chosen: an agent prompt
// for repositories is checked as one, with a repository's samples, as one for security
// alerts is, with its kinds' samples, and a reply never is.
func appliesToOrAny(purpose Purpose, appliesTo AppliesTo) AppliesTo {
	switch {
	case appliesTo == AppliesToPR || appliesTo == AppliesToIssue:
		return appliesTo
	case (appliesTo == AppliesToRepo || appliesTo == AppliesToAlert) && purpose != PurposeReply:
		return appliesTo
	default:
		return AppliesToAny
	}
}

// fromInput returns a validated Input with its checked models and extra arguments as a
// Prompt to store.
func fromInput(in Input, checked agent.Checked) Prompt {
	return Prompt{
		Name: in.Name, Nickname: in.Nickname, AppliesTo: in.AppliesTo,
		AlertKinds: alertKindsOf(in.Purpose, in.AppliesTo, in.AlertKinds), Body: in.Body, Purpose: in.Purpose,
		ReplyAction: in.ReplyAction,
		Models:      agent.CloneModels(checked.Models), Effort: in.Effort, PlanMode: in.PlanMode, Worktree: in.Worktree,
		ExtraArgs: agent.CloneArgs(checked.Args),
	}
}
