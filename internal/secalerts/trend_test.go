package secalerts

import (
	"fmt"
	"testing"
	"time"
	_ "time/tzdata" // the daylight saving case reads a zone's rules wherever the tests run

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
)

// The trend (trend.go): the alerts opened and closed on each of the last 30 days, in the
// user's own days, from what the sweeps stored.

// trendRig is a rig whose user's days are in loc, its sweep having read example-repo and
// other-repo with no alert open, so every alert a test puts there is on a repository it reads.
func trendRig(t *testing.T, loc *time.Location) *rig {
	t.Helper()

	r := newRig(t, exampleRepo(), otherRepo())
	r.loc = loc
	r.restart()
	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.gh.setGQL(otherRepo(), listedRepo(true))
	r.sweep(t)

	return r
}

// putAlert stores alert number of kind on rp, raised at created, open, its fields fields.
func (rg *rig) putAlert(t *testing.T, rp repo.Name, kind Kind, number int, created time.Time, fields string) {
	t.Helper()

	require.NoError(t, rg.svc.q.UpsertAlert(t.Context(), queries.UpsertAlertParams{
		RepoOwner: rp.Owner, RepoName: rp.Repo, Kind: string(kind), Number: int64(number), Severity: string(SeverityHigh),
		GroupKey: "CodeQL/go/trend", Fields: fields, CreatedAt: &created, UpdatedAt: &created, SeenAt: created,
	}))
}

// closeAlert records alert number of kind on rp closed at.
func (rg *rig) closeAlert(t *testing.T, rp repo.Name, kind Kind, number int, at time.Time) {
	t.Helper()

	n, err := rg.svc.q.CloseAlert(t.Context(), queries.CloseAlertParams{
		ClosedAt: &at, RepoOwner: rp.Owner, RepoName: rp.Repo, Kind: string(kind), Number: int64(number),
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
}

// trendOf is r's trend, which must read, by day.
func trendOf(t *testing.T, r *rig) (Trend, map[string]TrendDay) {
	t.Helper()

	trend, err := r.svc.Trend(t.Context())
	require.NoError(t, err)

	byDay := map[string]TrendDay{}
	for _, d := range trend.Days {
		byDay[d.Day] = d
	}

	return trend, byDay
}

// utc is the time on day of November 2026, at hour and minute in UTC (October for a day
// past 30, less 30).
func utc(day, hour, minute int) time.Time {
	month := time.November
	if day > 30 {
		month, day = time.October, day-30
	}

	return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
}

func TestTheTrendCountsEachOfTheUsersLastThirtyDays(t *testing.T) {
	t.Parallel()

	// Five hours behind UTC: the sweep's start, 09:00 on November 28 in UTC, is 04:00 there.
	r := trendRig(t, time.FixedZone("UTC-5", -5*60*60))
	code := `{"tool":"CodeQL"}`

	r.putAlert(t, exampleRepo(), KindCodeScanning, 1, utc(28, 3, 0), code)    // 22:00 on the 27th there
	r.putAlert(t, exampleRepo(), KindCodeScanning, 2, utc(28, 6, 0), code)    // 01:00 on the 28th
	r.putAlert(t, exampleRepo(), KindCodeScanning, 3, utc(30+30, 4, 0), code) // 23:00 on October 29th
	r.putAlert(t, otherRepo(), KindCodeScanning, 4, utc(30+30, 6, 0), code)   // 01:00 on October 30th
	r.closeAlert(t, otherRepo(), KindCodeScanning, 4, utc(20, 12, 0))

	// Closed and opened again: its close is forgotten, and it opened once.
	r.putAlert(t, exampleRepo(), KindCodeScanning, 5, utc(10, 12, 0), code)
	r.closeAlert(t, exampleRepo(), KindCodeScanning, 5, utc(12, 12, 0))
	r.putAlert(t, exampleRepo(), KindCodeScanning, 5, utc(10, 12, 0), code)

	r.putAlert(t, exampleRepo(), KindSecretScanning, 6, utc(15, 12, 0), `{"secretType":"password"}`)
	r.putAlert(t, exampleRepo(), KindSecretScanning, 7, utc(15, 13, 0), `{"secretType":"github_personal_access_token"}`)

	trend, byDay := trendOf(t, r)
	require.True(t, trend.Enabled)
	require.Len(t, trend.Days, TrendDays)
	assert.Equal(t, "2026-10-30", trend.Days[0].Day, "the oldest first")
	assert.Equal(t, "2026-11-28", trend.Days[TrendDays-1].Day, "today, the user's, last")

	assert.Equal(t, TrendDay{Day: "2026-11-27", Opened: 1}, byDay["2026-11-27"], "raised on the 28th in UTC, the 27th there")
	assert.Equal(t, TrendDay{Day: "2026-11-28", Opened: 1}, byDay["2026-11-28"])
	assert.Equal(t, TrendDay{Day: "2026-10-30", Opened: 1}, byDay["2026-10-30"], "the day before the window counts nothing")
	assert.Equal(t, TrendDay{Day: "2026-11-20", Closed: 1}, byDay["2026-11-20"])
	assert.Equal(t, TrendDay{Day: "2026-11-10", Opened: 1}, byDay["2026-11-10"], "opened again, counted once")
	assert.Equal(t, TrendDay{Day: "2026-11-12"}, byDay["2026-11-12"], "a close forgotten as the alert opened again")
	assert.Equal(t, TrendDay{Day: "2026-11-15", Opened: 2}, byDay["2026-11-15"], "the generic secret counts while its switch is on")

	r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = false })

	_, byDay = trendOf(t, r)
	assert.Equal(t, 1, byDay["2026-11-15"].Opened, "and not while it is off")

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	off, err := r.svc.Trend(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Trend{Days: []TrendDay{}}, off, "nothing while the switch is off")
}

func TestTheTrendKeepsTheUsersDaysAcrossDaylightSavingTime(t *testing.T) {
	t.Parallel()

	newYork, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	// Daylight saving time ends at 02:00 on November 1, 2026 there (06:00 in UTC), so that
	// day is 25 hours long.
	r := trendRig(t, newYork)
	code := `{"tool":"CodeQL"}`

	r.putAlert(t, exampleRepo(), KindCodeScanning, 1, utc(1, 5, 30), code)     // 01:30 EDT on the 1st
	r.putAlert(t, exampleRepo(), KindCodeScanning, 2, utc(1, 6, 30), code)     // 01:30 EST on the 1st
	r.putAlert(t, exampleRepo(), KindCodeScanning, 3, utc(2, 4, 30), code)     // 23:30 EST on the 1st
	r.putAlert(t, exampleRepo(), KindCodeScanning, 4, utc(30+31, 3, 30), code) // 23:30 EDT on October 30th
	r.putAlert(t, exampleRepo(), KindCodeScanning, 5, utc(30+30, 3, 30), code) // 23:30 EDT on October 29th

	trend, byDay := trendOf(t, r)
	require.Len(t, trend.Days, TrendDays)
	assert.Equal(t, 3, byDay["2026-11-01"].Opened, "the day of the change, in its two offsets")
	assert.Zero(t, byDay["2026-11-02"].Opened)
	assert.Equal(t, 1, byDay["2026-10-30"].Opened)
	assert.Equal(t, "2026-10-30", trend.Days[0].Day)

	first := trendStart(r.clock.Now(), newYork)
	spans := offsetSpans(first, first.AddDate(0, 0, TrendDays))
	require.Len(t, spans, 2)
	assert.Equal(t, -4*60*60, spans[0].offset)
	assert.Equal(t, -5*60*60, spans[1].offset)
	assert.Equal(t, utc(1, 6, 0), spans[0].until.UTC(), "split where the offset changes")
	assert.Equal(t, spans[0].until, spans[1].from)
}

// trendStart is the start of the trend's first day in loc, at now.
func trendStart(now time.Time, loc *time.Location) time.Time {
	now = now.In(loc)

	return time.Date(now.Year(), now.Month(), now.Day()-(TrendDays-1), 0, 0, 0, 0, loc)
}

// trendLabels are the days of trend, in its order.
func trendLabels(trend Trend) []string {
	out := make([]string, 0, len(trend.Days))
	for _, d := range trend.Days {
		out = append(out, d.Day)
	}

	return out
}

// consecutiveDays are the n calendar dates from first (YYYY-MM-DD), in order.
func consecutiveDays(t *testing.T, first string, n int) []string {
	t.Helper()

	day, err := time.Parse(time.DateOnly, first)
	require.NoError(t, err)

	out := make([]string, 0, n)
	for i := range n {
		out = append(out, day.AddDate(0, 0, i).Format(time.DateOnly))
	}

	return out
}

func TestTheTrendCountsTheDaysOfAZoneAheadOfUTC(t *testing.T) {
	t.Parallel()

	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)

	// Nine hours ahead: the sweep's start, 09:00 on November 28 in UTC, is 18:00 there.
	r := trendRig(t, tokyo)
	code := `{"tool":"CodeQL"}`

	r.putAlert(t, exampleRepo(), KindCodeScanning, 1, utc(27, 16, 0), code)              // 01:00 on the 28th there
	r.putAlert(t, exampleRepo(), KindCodeScanning, 2, utc(27, 14, 30), code)             // 23:30 on the 27th
	r.putAlert(t, exampleRepo(), KindCodeScanning, 3, utc(30+29, 15, 30), code)          // 00:30 on October 30th
	r.putAlert(t, exampleRepo(), KindCodeScanning, 4, utc(30+29, 14, 30), code)          // 23:30 on October 29th
	r.putAlert(t, name(acmeOrg, "unfollowed"), KindCodeScanning, 5, utc(28, 1, 0), code) // a repository the sweep doesn't read

	trend, byDay := trendOf(t, r)
	assert.Equal(t, consecutiveDays(t, "2026-10-30", TrendDays), trendLabels(trend))
	assert.Equal(t, 1, byDay["2026-11-28"].Opened, "raised on the 27th in UTC, the 28th there; the unfollowed repository's never")
	assert.Equal(t, 1, byDay["2026-11-27"].Opened)
	assert.Equal(t, 1, byDay["2026-10-30"].Opened, "the window's first day, from its own midnight")

	total := 0
	for _, d := range trend.Days {
		total += d.Opened
	}

	assert.Equal(t, 3, total, "October 29th is out of the window")
}

func TestTheTrendKeepsADayWhoseMidnightDoesNotExist(t *testing.T) {
	t.Parallel()

	santiago, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)

	// Daylight saving time starts there at midnight on September 6, 2026: the clocks go from
	// 23:59:59 on the 5th, four hours behind UTC, to 01:00 on the 6th, three hours behind.
	sep6 := time.Date(2026, time.September, 6, 4, 30, 0, 0, time.UTC) // 01:30 on the 6th there
	sep5 := time.Date(2026, time.September, 6, 3, 30, 0, 0, time.UTC) // 23:30 on the 5th there
	late := time.Date(2026, time.September, 7, 2, 30, 0, 0, time.UTC) // 23:30 on the 6th there

	t.Run("today", func(t *testing.T) {
		t.Parallel()

		r := trendRig(t, santiago)
		r.clock.Set(time.Date(2026, time.September, 7, 2, 45, 0, 0, time.UTC)) // 23:45 on the 6th there

		code := `{"tool":"CodeQL"}`

		for i, at := range []time.Time{sep6, sep5, late} {
			r.putAlert(t, exampleRepo(), KindCodeScanning, i+1, at, code)
		}

		trend, byDay := trendOf(t, r)
		assert.Equal(t, consecutiveDays(t, "2026-08-08", TrendDays), trendLabels(trend), "every day once, today the 6th")
		assert.Equal(t, 2, byDay["2026-09-06"].Opened, "after its missing midnight, and late in the day")
		assert.Equal(t, 1, byDay["2026-09-05"].Opened)
	})

	t.Run("the window's first day", func(t *testing.T) {
		t.Parallel()

		r := trendRig(t, santiago)
		r.clock.Set(time.Date(2026, time.October, 5, 15, 0, 0, 0, time.UTC))

		code := `{"tool":"CodeQL"}`

		for i, at := range []time.Time{sep6, sep5} {
			r.putAlert(t, exampleRepo(), KindCodeScanning, i+1, at, code)
		}

		trend, byDay := trendOf(t, r)
		assert.Equal(t, consecutiveDays(t, "2026-09-06", TrendDays), trendLabels(trend))
		assert.Equal(t, 1, byDay["2026-09-06"].Opened, "the first day counts from its first moment")

		total := 0
		for _, d := range trend.Days {
			total += d.Opened
		}

		assert.Equal(t, 1, total, "the 5th is out of the window")
	})
}

func TestAnAlertClosedOverThirtyDaysAgoIsKeptButOutOfTheTrend(t *testing.T) {
	t.Parallel()

	r := trendRig(t, time.UTC)
	code := `{"tool":"CodeQL"}`

	for i, daysAgo := range []int{29, 31, 33, 35, 36} {
		number := 10 + i
		closed := r.clock.Now().Add(-time.Duration(daysAgo) * 24 * time.Hour).Add(time.Hour)

		r.putAlert(t, exampleRepo(), KindCodeScanning, number, closed.Add(-24*time.Hour*30), code)
		r.closeAlert(t, exampleRepo(), KindCodeScanning, number, closed)
	}

	require.NoError(t, r.svc.prune(t.Context(), r.svc.now()))

	assert.Equal(t, map[int64]string{10: "closed", 11: "closed", 12: "closed", 13: "closed"},
		r.alertStates(t, exampleRepo(), KindCodeScanning), "kept ClosedKept, 35 days; the one closed 36 days ago forgotten")

	trend, _ := trendOf(t, r)

	closed := 0
	for _, d := range trend.Days {
		closed += d.Closed
	}

	assert.Equal(t, 1, closed, "only the one closed 29 days ago is in the last 30")
}

func TestTheViewReadsAClosedAlertForClosedReadAloneTheTrendsDaysAside(t *testing.T) {
	t.Parallel()

	r := trendRig(t, time.UTC)
	now := r.clock.Now()
	code := `{"tool":"CodeQL"}`
	dependabot := func(rp repo.Name, number int, advisory string) {
		require.NoError(t, r.svc.q.UpsertAlert(t.Context(), queries.UpsertAlertParams{
			RepoOwner: rp.Owner, RepoName: rp.Repo, Kind: string(KindDependabot), Number: int64(number),
			Severity: string(SeverityHigh), GroupKey: advisory, Fields: `{}`, SeenAt: now.Add(-ClosedKept),
		}))
	}

	for number, ago := range map[int]time.Duration{10: ClosedRead, 11: ClosedRead + time.Second} {
		r.putAlert(t, exampleRepo(), KindCodeScanning, number, now.Add(-ClosedKept), code)
		r.closeAlert(t, exampleRepo(), KindCodeScanning, number, now.Add(-ago))
	}

	dependabot(otherRepo(), 1, "GHSA-open")
	dependabot(exampleRepo(), 20, "GHSA-open")
	r.closeAlert(t, exampleRepo(), KindDependabot, 20, now.Add(-ClosedKept+time.Hour))
	dependabot(exampleRepo(), 21, "GHSA-gone")
	r.closeAlert(t, exampleRepo(), KindDependabot, 21, now.Add(-ClosedRead-time.Hour))

	read := func() []string {
		rows, err := readClosed(t.Context(), r.svc.q, r.svc.now())
		require.NoError(t, err)

		out := make([]string, 0, len(rows))
		for _, row := range rows {
			out = append(out, fmt.Sprintf("%s #%d", row.Kind, row.Number))
		}

		return out
	}

	assert.Equal(t, []string{"code-scanning #10", "dependabot #20"}, read(),
		"closed ClosedRead ago is read, a second more is not, and a Dependabot alert of an advisory open elsewhere is "+
			"read however long ago it closed")

	require.NoError(t, r.svc.prune(t.Context(), r.svc.now()))
	assert.Equal(t, map[int64]string{10: stateClosed, 11: stateClosed}, r.alertStates(t, exampleRepo(), KindCodeScanning),
		"both are kept ClosedKept, for the trend")
	assert.Equal(t, map[int64]string{20: stateClosed, 21: stateClosed}, r.alertStates(t, exampleRepo(), KindDependabot))

	r.clock.Advance(time.Second)
	assert.Equal(t, []string{"dependabot #20"}, read(), "a second on, the first one leaves the view's read too")
}
