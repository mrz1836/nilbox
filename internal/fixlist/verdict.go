package fixlist

import "strings"

// Severity is how much an issue an agent left for the author matters to the merge, as the
// agent rated it after "for the author" (see Parse): the Fix prompt's threshold.
type Severity string

// The ratings of an issue left for the author.
const (
	// SeverityNone is an issue the agent didn't rate: one it fixes, or one a list from
	// before the agents rated what they left.
	SeverityNone Severity = ""

	// SeverityBlocking is an issue the pull request shouldn't merge with: the agent can say
	// what goes wrong if it does.
	SeverityBlocking Severity = "blocking"

	// SeverityMinor is any other: a follow-up, a nice-to-have, a small thing the author may
	// take or leave.
	SeverityMinor Severity = "minor"
)

// severityOf returns the rating word names, as authorPattern found it: blocking for
// "blocking" or "blocker", none for no word, and minor for the others it knows.
func severityOf(word string) Severity {
	switch strings.ToLower(word) {
	case "":
		return SeverityNone
	case "blocking", "blocker":
		return SeverityBlocking
	default:
		return SeverityMinor
	}
}

// Verdict is the review a list recommends to the user, from what its agent left for the
// author.
type Verdict string

// The reviews a list can recommend.
const (
	// VerdictNone recommends nothing: no list yet, an issue still to fix, or one left for
	// the author unrated, which is the user's call.
	VerdictNone Verdict = ""

	// VerdictApprove approves: the agent left nothing for the author.
	VerdictApprove Verdict = "approve"

	// VerdictApproveWithNotes approves, noting what the agent left: all of it is minor.
	VerdictApproveWithNotes Verdict = "approve_with_notes"

	// VerdictRequestChanges asks for changes: something the agent left blocks the merge.
	VerdictRequestChanges Verdict = "request_changes"
)

// Verdict returns the review l recommends, as the Fix prompt asks its agent to recommend
// it: changes requested for any issue left for the author that blocks the merge, an
// approval with notes when all it left is minor, and an approval when it left nothing,
// found nothing to fix included. It recommends nothing before a list, while an issue is
// still to fix, or for an unrated issue, unless another blocks the merge.
func (l List) Verdict() Verdict {
	if !l.Found {
		return VerdictNone
	}

	var blocking, minor, unrated bool

	for _, it := range l.Items {
		switch {
		case it.Done:
		case !it.ForAuthor:
			return VerdictNone
		case it.Severity == SeverityBlocking:
			blocking = true
		case it.Severity == SeverityMinor:
			minor = true
		default:
			unrated = true
		}
	}

	switch {
	case blocking:
		return VerdictRequestChanges
	case unrated:
		return VerdictNone
	case minor:
		return VerdictApproveWithNotes
	default:
		return VerdictApprove
	}
}
