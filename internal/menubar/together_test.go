package menubar

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/sessions"
)

// endedAt is a Claude session on example-repo's pull request number that ended at.
func endedAt(number int, at time.Time) sessions.Session {
	return sessions.Session{
		ID: "s" + strconv.Itoa(number), Agent: agent.Claude, Repo: "acme-org/example-repo", Kind: item.KindPR,
		Number: number, State: sessions.StateEnded, EndedAt: at.UTC().Format(time.RFC3339), CanResume: true,
	}
}

func TestTheLineForSessionsThatEndedTogether(t *testing.T) {
	t.Parallel()

	east := time.FixedZone("EST", -5*3600)
	now := time.Date(2026, 12, 10, 16, 0, 0, 0, east)
	last := time.Date(2026, 12, 10, 15, 42, 0, 0, east)

	line := EndedTogetherLine([]sessions.Session{endedAt(14, last), endedAt(12, last.Add(-time.Minute))}, now)
	assert.Equal(t, EndedTogether{
		Label:   "2 sessions ended together at 3:42 PM · Resume…",
		Tooltip: "example-repo #14, example-repo #12",
		Until:   last.Add(-time.Minute).Add(sessions.ReviveWindow).UTC(),
	}, line, "today's in now's time, and the line changes once the first to end is a day old")

	yesterday := time.Date(2026, 12, 9, 23, 58, 0, 0, east)
	line = EndedTogetherLine([]sessions.Session{endedAt(1, yesterday), endedAt(2, yesterday)}, now)
	assert.Equal(t, "2 sessions ended together on Dec 9 at 11:58 PM · Resume…", line.Label)

	many := make([]sessions.Session, 0, 7)
	for n := range 7 {
		many = append(many, endedAt(n+1, last))
	}

	line = EndedTogetherLine(many, now)
	assert.Equal(t, "7 sessions ended together at 3:42 PM · Resume…", line.Label)
	assert.Equal(t, "example-repo #1, example-repo #2, example-repo #3, example-repo #4, example-repo #5 and 2 more",
		line.Tooltip)
}

func TestTheLineForOneSessionLeftOfThoseThatEndedTogetherAndForNone(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)

	assert.Zero(t, EndedTogetherLine(nil, now))
	assert.Equal(t, EndedTogether{
		Label: "A session that ended with others at 3:42 PM · Resume…", Tooltip: "example-repo #1",
		Until: now.Add(-18 * time.Minute).Add(sessions.ReviveWindow),
	}, EndedTogetherLine([]sessions.Session{endedAt(1, now.Add(-18*time.Minute))}, now),
		"the others resumed, one held back for the user is still offered")
}

func TestSameEndedTogether(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	line := EndedTogetherLine([]sessions.Session{endedAt(1, now), endedAt(2, now)}, now)

	assert.True(t, SameEndedTogether(line, line))
	assert.True(t, SameEndedTogether(EndedTogether{}, EndedTogether{}))

	other := line
	other.Tooltip = "example-repo #1, example-repo #3"
	assert.False(t, SameEndedTogether(line, other), "another session ended with them")

	other = line
	other.Until = line.Until.Add(time.Minute)
	assert.False(t, SameEndedTogether(line, other), "the first to end did so later")
	assert.False(t, SameEndedTogether(line, EndedTogether{}))
}
