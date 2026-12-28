package advisories

// State is where GitHub says an advisory stands.
type State string

// The states of an advisory.
const (
	// StateNone is an advisory never read.
	StateNone State = ""

	// StateTriage is a report nobody accepted yet, and StateDraft one being worked on.
	StateTriage State = "triage"
	StateDraft  State = "draft"

	// StatePublished is public, and StateClosed and StateWithdrawn are over without it.
	StatePublished State = "published"
	StateClosed    State = "closed"
	StateWithdrawn State = "withdrawn"
)

// over reports an advisory nothing is left to do for.
func (s State) over() bool {
	return s == StatePublished || s == StateClosed || s == StateWithdrawn
}

// StepID names a step from a report to a published advisory.
type StepID string

// The steps, in order.
const (
	// StepNone is no step: every one is done, or the advisory is over.
	StepNone StepID = ""

	StepAccept   StepID = "accept"
	StepReview   StepID = "review"
	StepMerge    StepID = "merge_on_github"
	StepRelease  StepID = "release"
	StepVersions StepID = "versions"
	StepPublish  StepID = "publish"
)

// StepState is whether a step is done, the one to do now, or still to come.
type StepState string

// The states of a step.
const (
	StepDone StepState = "done"
	StepNow  StepState = "now"
	StepTodo StepState = "todo"
)

// Step is one step of the way, as the panel lists it.
type Step struct {
	ID    StepID    `json:"id"`
	State StepState `json:"state"`

	// Label names it, as in "Merge on GitHub", and Detail says what it takes, or what it came
	// to, or "".
	Label  string `json:"label"`
	Detail string `json:"detail"`

	// Caution says what to know before doing it, or "".
	Caution string `json:"caution"`
}

// Action is something the panel does on GitHub.
type Action string

// The actions.
const (
	// ActionNone is no action.
	ActionNone Action = ""

	// ActionAccept accepts the report as a draft advisory, and ActionComment comments on it.
	ActionAccept  Action = "accept"
	ActionComment Action = "comment"

	// ActionVersions sets the versions each package is affected and fixed in, and
	// ActionPublish makes the advisory public, which can't be undone.
	ActionVersions Action = "versions"
	ActionPublish  Action = "publish"
)

// Offer is one action the panel offers, enabled, or with the reason it isn't.
type Offer struct {
	Action  Action `json:"action"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason"`
}

// Package is one package an advisory affects: the versions affected, and the first with the
// fix, each "" while the advisory doesn't say.
type Package struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
	Range     string `json:"range"`
	Patched   string `json:"patched"`
}

// Comment is one comment on an advisory. At is when it was written, as RFC 3339.
type Comment struct {
	ID     int64  `json:"id"`
	Author string `json:"author"`
	Body   string `json:"body"`
	URL    string `json:"url"`
	At     string `json:"at"`
}

// Pull is a pull request on an advisory's private fork. MergedAt is when it merged, as RFC
// 3339, or "".
type Pull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`

	// Head is its newest commit.
	Head string `json:"head"`

	URL      string `json:"url"`
	Open     bool   `json:"open"`
	Draft    bool   `json:"draft"`
	MergedAt string `json:"mergedAt"`
}

// Release is a release of the repository an advisory is for: its tag, its page, and when it
// was published, as RFC 3339. Tag is "" for none.
type Release struct {
	Tag string `json:"tag"`
	URL string `json:"url"`
	At  string `json:"at"`
}

// Advisory is an advisory as the panel shows it.
type Advisory struct {
	// Fork is the private fork, and Repo the public repository the advisory is for, each
	// "owner/name"; GHSA is its ID, and URL its page on GitHub.
	Fork string `json:"fork"`
	Repo string `json:"repo"`
	GHSA string `json:"ghsa"`
	URL  string `json:"url"`

	// Known reports that GitHub showed the advisory and that it names Fork. While it doesn't,
	// the panel only links to URL, and Problem says why, "" before the first read.
	Known   bool   `json:"known"`
	Problem string `json:"problem"`

	CVE string `json:"cve"`

	// Summary is its title, and Description its text, as markdown, both public once it is
	// published.
	Summary     string `json:"summary"`
	Description string `json:"description"`

	// Severity is critical, high, medium, or low, or "".
	Severity string `json:"severity"`
	State    State  `json:"state"`

	Packages []Package `json:"packages"`

	// Suggested are Packages with the versions to set: as they are, but one with no fixed
	// version is fixed in the release since the merge.
	Suggested []Package `json:"suggested"`

	Comments []Comment `json:"comments"`
	Pulls    []Pull    `json:"pulls"`

	// Release is the newest release published since the fix merged.
	Release Release `json:"release"`

	Steps []Step `json:"steps"`

	// Next is the step to do now, or StepNone.
	Next   StepID  `json:"next"`
	Offers []Offer `json:"offers"`

	// UpdatedAt is GitHub's time of the advisory's last change, which an action is pinned to,
	// and FetchedAt when it was read, each as RFC 3339, or "".
	UpdatedAt string `json:"updatedAt"`
	FetchedAt string `json:"fetchedAt"`

	// Stale says a read is due.
	Stale bool `json:"stale"`
}

// Unfinished is an advisory whose fix merged and that isn't published yet.
type Unfinished struct {
	Fork string `json:"fork"`
	Repo string `json:"repo"`
	GHSA string `json:"ghsa"`

	// Next is the step to do now, and Says it in a few words, as in "needs a release".
	Next StepID `json:"next"`
	Says string `json:"says"`

	// MergedAt is when the fix merged, as RFC 3339.
	MergedAt string `json:"mergedAt"`
}

// ActRequest asks for one action on the advisory of the private fork Fork.
type ActRequest struct {
	Fork   string `json:"fork"`
	Action Action `json:"action"`

	// Body is a comment's text.
	Body string `json:"body"`

	// Packages are the advisory's packages, every one in its order, with the versions to set
	// (ActionVersions).
	Packages []Package `json:"packages"`

	// Understood reports that the user ticked that publishing can't be undone
	// (ActionPublish), without which nothing is published.
	Understood bool `json:"understood"`

	// UpdatedAt is the advisory's as the user saw it (Advisory.UpdatedAt).
	UpdatedAt string `json:"updatedAt"`
}

// Result is what an action came to: a sentence, and the advisory as it stands after.
type Result struct {
	Message  string   `json:"message"`
	Advisory Advisory `json:"advisory"`
}
