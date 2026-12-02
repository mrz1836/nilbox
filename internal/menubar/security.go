package menubar

import (
	"strings"

	"github.com/mrz1836/nilbox/internal/textutil"
)

// The menu's Security group (Labs): a heading, then the Security tab's cards that still
// ask something of the user, worst first, each a row that brings the window forward, and
// how many more ask. It shows only while one asks, so it says nothing while the switch is
// off, and it adds nothing to the count beside the icon, which stays the inbox's: alerts
// matter, but many aren't for today.

// SecurityTitle heads the group.
const SecurityTitle = "Security"

// SecurityState is what the group is drawn from, as the Security tab reads its cards
// (core adapts secalerts' view): the cards that ask (secalerts.Card.Asks), worst first,
// and whether its switch is on.
type SecurityState struct {
	On    bool
	Cards []SecurityCard
}

// SecurityCard is one of the Security tab's cards that still asks something of the user.
type SecurityCard struct {
	// Key names the card, which a click opens once the window can.
	Key string

	// Secret reports a leaked secret's card; Severity is the worst of its alerts'
	// (critical, high, medium, or low).
	Secret   bool
	Severity string

	// Name is what fixes it, in a few words: the package, the tool and rule, or the
	// secret's type; Title its one line, for the tooltip.
	Name  string
	Title string

	// Repos are the repositories whose rows ask, as owner/name.
	Repos []string
}

// Security is the group as the menu shows it.
type Security struct {
	// Shown reports whether the menu shows the group at all.
	Shown bool

	// Rows are the first PerSection cards, each a row, and More how many more ask.
	Rows []SecurityRow
	More int
}

// SecurityRow is one card's row.
type SecurityRow struct {
	// Key names the card.
	Key string

	// Label is the row: "Critical · golang.org/x/net · 3 repositories", or "Leaked secret ·
	// GitHub Personal Access Token · example-repo".
	Label string

	// Tooltip is the card in full: its title and the repositories whose rows ask.
	Tooltip string
}

// SecurityGroup works out the group for st: shown only while a card asks, the first
// PerSection of them as rows, in the order given, worst first.
func SecurityGroup(st SecurityState) Security {
	if len(st.Cards) == 0 {
		return Security{}
	}

	out := Security{Shown: true}

	for i, c := range st.Cards {
		if i >= PerSection {
			out.More++

			continue
		}

		out.Rows = append(out.Rows, securityRow(c))
	}

	return out
}

// securityRow is a card's row.
func securityRow(c SecurityCard) SecurityRow {
	level := textutil.Capitalize(c.Severity)
	if c.Secret {
		level = "Leaked secret"
	}

	where := ""

	switch len(c.Repos) {
	case 0:
	case 1:
		where = c.Repos[0]
		if i := strings.LastIndexByte(where, '/'); i >= 0 {
			where = where[i+1:]
		}
	default:
		where = textutil.Counted(len(c.Repos), "repository", "repositories")
	}

	name := textutil.Truncate(strings.Join(strings.Fields(c.Name), " "), maxTitleRunes)

	label := level + " · " + name
	if where != "" {
		label += " · " + where
	}

	tooltip := strings.Join(strings.Fields(c.Title), " ")
	if len(c.Repos) > 0 {
		tooltip += ": " + strings.Join(c.Repos, ", ")
	}

	return SecurityRow{Key: c.Key, Label: label, Tooltip: tooltip}
}

// SameSecurity reports whether two groups draw the same rows, so a change that leaves them
// as they were redraws nothing.
func SameSecurity(a, b Security) bool {
	if a.Shown != b.Shown || a.More != b.More || len(a.Rows) != len(b.Rows) {
		return false
	}

	for i := range a.Rows {
		if a.Rows[i] != b.Rows[i] {
			return false
		}
	}

	return true
}
