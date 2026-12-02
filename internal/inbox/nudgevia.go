package inbox

// NudgeVia is where a nudge of a pull request's author went: a comment the inbox posted on
// GitHub (Nudge), or a message the user sent themselves on Slack or by email from what the
// Nudge dialog wrote (NoteNudges). The items table keeps it as nudged_via.
type NudgeVia string

// The places a nudge goes.
const (
	// NudgeViaNone is no nudge: a pull request whose author the user hasn't nudged since their
	// standing verdict.
	NudgeViaNone NudgeVia = ""

	// NudgeViaGitHub is a comment on the pull request's conversation.
	NudgeViaGitHub NudgeVia = "github"

	// NudgeViaSlack is a message on Slack.
	NudgeViaSlack NudgeVia = "slack"

	// NudgeViaEmail is an email.
	NudgeViaEmail NudgeVia = "email"
)
