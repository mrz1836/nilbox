package devtools

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// day is a day's length.
const day = 24 * time.Hour

func TestTheFleetsAlertsWereRaisedOverTheLastSixtyDays(t *testing.T) {
	t.Parallel()

	s := newSampleSet(fleetNow(), "/samples", SampleSize{Alerts: 2000})
	days := map[int]bool{}

	for _, raised := range raisedTimes(s) {
		ago := fleetNow().Sub(raised)
		assert.Positive(t, ago)
		assert.LessOrEqual(t, ago, 60*day, "raised within the last 60 days")

		days[int(ago/day)] = true
	}

	assert.Len(t, days, 60, "every one of the 60 days raised some")
}

// raisedTimes are when GitHub raised every alert s lists open or its history closed.
func raisedTimes(s *sampleSet) []time.Time {
	out := []time.Time{}

	for _, a := range s.dependabot {
		out = appendRaised(out, a.Alerts, func(a github.DependabotAlert) time.Time { return a.CreatedAt })
	}

	for _, l := range s.code {
		out = appendRaised(out, l.alerts, func(a github.CodeScanningAlert) time.Time { return a.CreatedAt })
	}

	for _, lists := range []map[string]sampleList[github.SecretScanningAlert]{s.secrets, s.generic} {
		for _, l := range lists {
			out = appendRaised(out, l.alerts, func(a github.SecretScanningAlert) time.Time { return a.CreatedAt })
		}
	}

	for _, c := range historyClosings(s.history) {
		out = append(out, c.opened)
	}

	return out
}

// appendRaised appends to out when each of alerts was raised, as raised reads it.
func appendRaised[T any](out []time.Time, alerts []T, raised func(T) time.Time) []time.Time {
	for _, a := range alerts {
		out = append(out, raised(a))
	}

	return out
}

// historyClosing is one alert of a history: its repository, kind, and number, and when it
// was raised and closed.
type historyClosing struct {
	repo, kind     string
	number         int
	opened, closed time.Time
}

// historyClosings are every alert of h.
func historyClosings(h *sampleHistory) []historyClosing {
	out := []historyClosing{}
	if h == nil {
		return out
	}

	for key, list := range h.dependabot {
		for _, c := range list {
			out = append(out, historyClosing{key, "dependabot", c.alert.Number, c.opened, c.closed})
		}
	}

	for key, list := range h.code {
		for _, c := range list {
			out = append(out, historyClosing{key, "code", c.alert.Number, c.opened, c.closed})
		}
	}

	for key, list := range h.secrets {
		for _, c := range list {
			out = append(out, historyClosing{key, "secret", c.alert.Number, c.opened, c.closed})
		}
	}

	return out
}

func TestTheFleetsHistoryClosesAlertsOverTheLastThirtyDays(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		size           SampleSize
		closed, onDays int
	}{
		{SampleSize{Alerts: curatedOpen + 9}, 0, 0},
		{SampleSize{Alerts: curatedOpen + 50}, 5, 5},
		{SampleSize{Alerts: 500}, 48, 28},
		{SampleSize{Alerts: 2000}, 198, 28},
		{SampleSize{Alerts: MaxSampleAlerts}, 300, 28},
		{SampleSize{Alerts: 5000, Repos: 1}, 300, 28},
		{SampleSize{Alerts: 5000, Repos: 2}, 300, 28},
		{SampleSize{Alerts: 5000, Repos: 4}, 300, 28},
	} {
		for _, now := range []time.Time{fleetNow(), fleetNow().Add(-11*time.Hour - 30*time.Minute), fleetNow().Add(11*time.Hour + 30*time.Minute)} {
			assertHistory(t, newSampleSet(now, "/samples", tc.size), now, tc.closed, tc.onDays)
		}
	}
}

// assertHistory checks s's history, as of now: closed alerts in all, closed on onDays dates
// of their own in UTC, each at a read, within the last 30 days but not the last one, raised
// within the last 60, and listed open by a read before it closes.
func assertHistory(t *testing.T, s *sampleSet, now time.Time, closed, onDays int) {
	t.Helper()

	closings := historyClosings(s.history)
	require.Len(t, closings, closed, "closed alerts at %s", now)

	if closed == 0 {
		assert.Nil(t, s.history, "no history")

		return
	}

	times := s.history.times
	assert.Len(t, times, onDays+1, "a read before the first close, then one on each day that closes some")
	assert.True(t, slices.IsSortedFunc(times, func(a, b time.Time) int { return a.Compare(b) }), "in order")
	assert.Equal(t, now.Truncate(day).Add(-30*day+12*time.Hour), times[0], "noon 30 days back")

	dates := map[string]bool{}

	for _, c := range closings {
		assert.Contains(t, times[1:], c.closed, "closed at a read")
		assert.Greater(t, c.closed, now.Add(-30*day), "within the last 30 days")
		assert.Less(t, c.closed, now.Add(-day), "and before the last day")
		assert.False(t, c.opened.Before(now.Add(-60*day)), "raised within the last 60 days")
		assert.True(t, slices.ContainsFunc(times, func(at time.Time) bool { return !at.Before(c.opened) && at.Before(c.closed) }),
			"a read lists %s %s#%d open before it closes", c.repo, c.kind, c.number)

		dates[c.closed.UTC().Format(time.DateOnly)] = true
	}

	for _, at := range times[1:] {
		assert.Equal(t, at.UTC().Format(time.DateOnly), at.UTC().Add(-time.Hour).Format(time.DateOnly), "%s is well inside its date", at)
	}

	assert.Len(t, dates, onDays, "closed on that many dates at %s", now)
	assertHistoryKeepsTheTabsRules(t, s)
}

func TestAReplayThatFailsFailsPuttingTheSamplesIn(t *testing.T) {
	t.Parallel()

	s := newSampleSet(fleetNow(), "/samples", SampleSize{Alerts: 500})
	db := testutil.DB(t)

	_, err := db.ExecContext(t.Context(), `CREATE TRIGGER refuse_alerts BEFORE INSERT ON security_alerts
		BEGIN SELECT RAISE(ABORT, 'the disk is full'); END`)
	require.NoError(t, err)

	err = s.replayHistory(t.Context(), db)
	require.ErrorIs(t, err, errHistoryRead, "a read whose alerts couldn't be stored")

	require.NoError(t, s.replayHistory(t.Context(), testutil.DB(t)), "one that could plays back")
}

func TestAReadFailureSaysWhatTheReadMissed(t *testing.T) {
	t.Parallel()

	read := secalerts.Status{Enabled: true}
	require.NoError(t, readFailure(read))

	for _, st := range []secalerts.Status{
		{},
		{Enabled: true, Error: "No token"},
		{Enabled: true, Unreadable: []secalerts.Unreadable{{Owner: "acme-org", Name: "example-repo", Problem: "Not Found"}}},
		{Enabled: true, Scopes: []secalerts.ScopeProblem{{Kind: secalerts.KindCodeScanning}}},
	} {
		assert.ErrorIs(t, readFailure(st), errHistoryRead, "%+v", st)
	}
}

// assertHistoryKeepsTheTabsRules checks that the history's alerts are numbered apart from
// the alerts open on their repository, that each of its Dependabot alerts is the only one
// of its advisory there, and that none is a Go advisory's, which the blast radius reads.
func assertHistoryKeepsTheTabsRules(t *testing.T, s *sampleSet) {
	t.Helper()

	kinds := map[string]int{}

	for _, c := range historyClosings(s.history) {
		kinds[c.kind]++

		assert.NotContains(t, openNumbers(s, c.repo, c.kind), c.number,
			"%s %s#%d is numbered apart from the open ones", c.repo, c.kind, c.number)
	}

	assert.Positive(t, kinds["dependabot"], "Dependabot alerts closed")

	if len(historyClosings(s.history)) >= 10 {
		assert.Positive(t, kinds["code"], "code scanning alerts closed")
		assert.Positive(t, kinds["secret"], "secrets revoked and closed")
	}

	for key, list := range s.history.dependabot {
		assertClosedAdvisories(t, s, key, list)
	}
}

// openNumbers are the numbers of the alerts of kind s lists open on the repository key.
func openNumbers(s *sampleSet, key, kind string) []int {
	switch kind {
	case "dependabot":
		return numbersOf(s.dependabot[key].Alerts, func(a github.DependabotAlert) int { return a.Number })
	case "code":
		return numbersOf(s.code[key].alerts, func(a github.CodeScanningAlert) int { return a.Number })
	default:
		return numbersOf(s.secrets[key].alerts, func(a github.SecretScanningAlert) int { return a.Number })
	}
}

// numbersOf are the numbers of alerts, as number reads them.
func numbersOf[T any](alerts []T, number func(T) int) []int {
	out := make([]int, 0, len(alerts))

	for _, a := range alerts {
		out = append(out, number(a))
	}

	return out
}

// assertClosedAdvisories checks list, the history's Dependabot alerts on the repository key:
// numbered each its own, none a Go advisory's, and each of an advisory the repository holds
// no other alert of, open or closed.
func assertClosedAdvisories(t *testing.T, s *sampleSet, key string, list []closing[github.DependabotAlert]) {
	t.Helper()

	alerts := make([]github.DependabotAlert, 0, len(list))
	for _, c := range list {
		alerts = append(alerts, c.alert)
	}

	assertOwnNumbers(t, key, alerts, func(a github.DependabotAlert) int { return a.Number })

	for _, a := range alerts {
		assert.Regexp(t, validGHSA, a.GHSA)
		assert.NotEqual(t, "GO", a.Ecosystem)
		assert.False(t, hasAdvisory(s.dependabot[key].Alerts, a.GHSA), "%s holds %s open too", key, a.GHSA)
		assert.Len(t, slices.DeleteFunc(slices.Clone(alerts), func(b github.DependabotAlert) bool { return b.GHSA != a.GHSA }), 1)
	}
}
