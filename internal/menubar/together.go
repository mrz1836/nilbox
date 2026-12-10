package menubar

import (
	"strconv"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/sessions"
)

// EndedTogether is the menu's line for the agent sessions that ended together, as a terminal
// quitting ends every session in it, after the sessions waiting for the user: a click opens
// the window on the dialog that resumes them, and never resumes one from the menu itself.
// The zero value is no line.
type EndedTogether struct {
	// Label is the row: "3 sessions ended together at 3:42 PM · Resume…", "A session that
	// ended with others at 3:42 PM · Resume…" for one left of them, or "" for none, which
	// leaves the line out.
	Label string

	// Tooltip names them: "example-repo #12, example-repo #14, other-repo #3".
	Tooltip string

	// Until is when the first of them to end is older than sessions.ReviveWindow, and the
	// line changes with nothing stored; zero for none.
	Until time.Time
}

// EndedTogetherLine works out the line for ended, the sessions the sessions service says
// ended together and can still be resumed, the last to end first, at now and in now's
// location: none for none, and one left of them said as such. Its time is the last end's, as
// a time of day today, else with its date.
func EndedTogetherLine(ended []sessions.Session, now time.Time) EndedTogether {
	if len(ended) == 0 {
		return EndedTogether{}
	}

	when := "recently"

	if last, err := time.Parse(time.RFC3339, ended[0].EndedAt); err == nil {
		last = last.In(now.Location())
		when = "on " + last.Format("Jan 2") + " at " + last.Format("3:04 PM")

		if y, m, d := last.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
			when = "at " + last.Format("3:04 PM")
		}
	}

	what := strconv.Itoa(len(ended)) + " sessions ended together "
	if len(ended) == 1 {
		what = "A session that ended with others "
	}

	out := EndedTogether{Label: what + when + " · Resume…", Tooltip: names(ended)}

	if first, err := time.Parse(time.RFC3339, ended[len(ended)-1].EndedAt); err == nil {
		out.Until = first.Add(sessions.ReviveWindow)
	}

	return out
}

// names names ended, each as its label, the first PerSection then how many more.
func names(ended []sessions.Session) string {
	shown := make([]string, 0, PerSection)

	for _, s := range ended[:min(len(ended), PerSection)] {
		shown = append(shown, s.Label())
	}

	out := strings.Join(shown, ", ")
	if more := len(ended) - len(shown); more > 0 {
		out += " and " + strconv.Itoa(more) + " more"
	}

	return out
}

// SameEndedTogether reports whether two lines read the same, so a change of the sessions that
// leaves the line as it was redraws nothing.
func SameEndedTogether(a, b EndedTogether) bool {
	return a.Label == b.Label && a.Tooltip == b.Tooltip && a.Until.Equal(b.Until)
}
