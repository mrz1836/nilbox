package advisories

import (
	"strings"

	"github.com/mrz1836/nilbox/internal/textutil"
)

// Facts are what Decide knows of an advisory.
type Facts struct {
	// Known reports that GitHub showed it, and that it names the private fork.
	Known bool
	State State

	// Approved reports that every open pull request of the fork the inbox holds is approved,
	// and that it holds one.
	Approved bool

	// Merged reports that the fix merged, and Open how many of the fork's pull requests are
	// open, which merge together.
	Merged bool
	Open   int

	// Release is the tag of the newest release published since the fix merged, or "".
	Release string

	// Packages counts the packages it affects, and Unpatched those with no fixed version.
	Packages  int
	Unpatched int

	// Uncovered is the first version that is neither affected nor fixed, right before a fix, or
	// "" (uncovered).
	Uncovered string

	// Unreleased is the first fixed version it names that no release since the merge has, or
	// "", and Unreadable reports one that can't be told apart from the release's.
	Unreleased string
	Unreadable bool

	// Repo is the public repository it is for.
	Repo string
}

// Plan is what Decide made of the facts.
type Plan struct {
	Steps  []Step
	Next   StepID
	Offers []Offer
}

// offer returns the plan's offer of a, and whether it has one.
func (p Plan) offer(a Action) (Offer, bool) {
	for _, o := range p.Offers {
		if o.Action == a {
			return o, true
		}
	}

	return Offer{}, false
}

// Decide works out the steps left, the next one, and what the panel offers. An advisory
// GitHub didn't show, or that names another fork, has none of them.
func Decide(f Facts) Plan {
	if !f.Known {
		return Plan{Steps: []Step{}, Offers: []Offer{}}
	}

	p := Plan{Steps: steps(f), Offers: offers(f)}

	if f.State.over() {
		return p
	}

	for i := range p.Steps {
		if p.Steps[i].State != StepDone {
			p.Steps[i].State, p.Next = StepNow, p.Steps[i].ID

			break
		}
	}

	return p
}

// steps are the steps in order, each done or still to do. A step past one still to do can be
// done already: a fix may merge before anyone accepts the report.
func steps(f Facts) []Step {
	reviewed := f.Approved || f.Merged
	list := []struct {
		id   StepID
		done bool
	}{
		{StepAccept, f.State != StateTriage},
		{StepReview, reviewed},
		{StepMerge, f.Merged},
		{StepRelease, f.Release != ""},
		{StepVersions, f.Packages > 0 && f.Unpatched == 0 && f.Uncovered == ""},
		{StepPublish, f.State == StatePublished},
	}
	out := make([]Step, 0, len(list))

	for _, s := range list {
		step := Step{ID: s.id, State: StepTodo, Label: label(s.id), Detail: detail(s.id, f), Caution: caution(s.id, f)}
		if s.done {
			step.State = StepDone
		}

		out = append(out, step)
	}

	return out
}

// label names a step.
func label(id StepID) string {
	switch id {
	case StepAccept:
		return "Accept the report"
	case StepReview:
		return "Review, fix, and approve"
	case StepMerge:
		return "Merge on GitHub"
	case StepRelease:
		return "Release the fix"
	case StepVersions:
		return "Set the versions"
	case StepPublish:
		return "Publish the advisory"
	case StepNone:
	}

	return ""
}

// detail says what a step takes, or what it came to.
func detail(id StepID, f Facts) string {
	switch id {
	case StepAccept:
		return "It becomes a draft advisory, still private."
	case StepReview:
		return "GitHub runs no checks on the private fork: run the repository's own."
	case StepMerge:
		// The page names neither the commits nor why a rule stops it, and the merge is what makes
		// the fix public.
		return "From the advisory's page, the only place GitHub merges a private fork. No checks run on the fork, so " +
			"if " + f.Repo + " requires any, GitHub asks you to bypass that rule. Merging makes the fix public: " +
			"be ready to release it."
	case StepRelease:
		if f.Release != "" {
			return f.Release + " is out."
		}

		// GitHub calls the advisory ready to publish as soon as its fix merged.
		return "A release of " + f.Repo + " that has the fix, which the merge made public. Don't publish yet, even if " +
			"GitHub's page says you're ready: the release comes first, then the versions."
	case StepVersions:
		if f.Uncovered != "" {
			return uncoveredWords(f.Uncovered)
		}

		return "The versions affected, and the first one with the fix."
	case StepPublish:
		return "It becomes public, and can't be taken back. Read the whole advisory first: its text is changed on GitHub."
	case StepNone:
	}

	return ""
}

// caution is what to know before a step, or "": a merge takes every open pull request of the
// fork at once.
func caution(id StepID, f Facts) string {
	if id != StepMerge || f.Merged || f.Open < 2 {
		return ""
	}

	return "GitHub merges all " + textutil.Counted(f.Open, "open pull request", "open pull requests") +
		" of the private fork together."
}

// The reasons an action isn't offered.
const (
	reasonOver     = "The advisory is over."
	reasonAccepted = "It's already accepted."
)

// offers are the panel's actions.
func offers(f Facts) []Offer {
	accept := Offer{Action: ActionAccept, Label: "Accept as draft", Enabled: f.State == StateTriage}

	switch {
	case accept.Enabled:
	case f.State.over():
		accept.Reason = reasonOver
	default:
		accept.Reason = reasonAccepted
	}

	comment := Offer{Action: ActionComment, Label: "Comment", Enabled: !f.State.over()}
	if !comment.Enabled {
		comment.Reason = reasonOver
	}

	return []Offer{accept, comment, offer(ActionVersions, "Set the versions", versionsBlock(f)), offer(ActionPublish, "Publish", publishBlock(f))}
}

// offer is an action held back by reason, or enabled with none.
func offer(a Action, words, reason string) Offer {
	return Offer{Action: a, Label: words, Enabled: reason == "", Reason: reason}
}

// versionsBlock is why the versions can't be set, or "".
func versionsBlock(f Facts) string {
	switch {
	case f.State.over():
		return reasonOver
	case f.State == StateTriage:
		return "Accept the report first."
	case f.Packages == 0:
		return "The advisory names no package. Add it on GitHub."
	default:
		return ""
	}
}

// publishBlock is why the advisory can't be published, or "": everyone it warns needs a
// version to move to, so its fix is merged, released, and named first.
func publishBlock(f Facts) string {
	if reason := versionsBlock(f); reason != "" {
		return reason
	}

	switch {
	case !f.Merged:
		return "Merge the fix first: publishing deletes the private fork it is on."
	case f.Release == "":
		return "Release the fix first, so the people it warns have a version to update to."
	case f.Unpatched > 0:
		return "Set the versions first."
	case f.Uncovered != "":
		return "Set the versions first: " + uncoveredWords(f.Uncovered)
	case f.Unreadable:
		return "The fixed version can't be compared with the release " + f.Release + ". Publish it on GitHub."
	case f.Unreleased != "":
		return f.Unreleased + " isn't released yet: the newest release is " + f.Release + "."
	default:
		return ""
	}
}

// says is the step an unfinished advisory waits on, in a few words.
func says(next StepID) string {
	switch next {
	case StepAccept:
		return "needs accepting"
	case StepRelease:
		return "needs a release"
	case StepVersions:
		return "needs its versions"
	case StepPublish:
		return "ready to publish"
	case StepReview, StepMerge, StepNone:
	}

	return strings.ToLower(label(StepPublish))
}
