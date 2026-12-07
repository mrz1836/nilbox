package secalerts

import (
	"context"
	"fmt"
	"time"

	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
)

// The trend: how many alerts opened and closed each of the last TrendDays days, in the
// user's own days, on every repository the sweep reads, whatever the filter shows. It is its
// own read, never part of the view, which is kept until something it shows changes and so
// would go stale at midnight. Opened counts by when GitHub raised each alert (created_at):
// when the app first saw one spikes on a first read. Closed counts by when the app saw each
// close (closed_at), every closed alert being kept ClosedKept, longer than the window. Only
// open alerts are read, so a fix and a dismissal on GitHub can't be told apart: the trend
// says closed, never fixed. An alert open again keeps no close, its last one forgotten.

// TrendDays is how many days the trend counts, today the last of them.
const TrendDays = 30

// Trend is the opened and closed alerts of each of the last TrendDays days, the oldest
// first, today the last; none while the switch is off. Days is never nil.
type Trend struct {
	Enabled bool       `json:"enabled"`
	Days    []TrendDay `json:"days"`
}

// TrendDay is one of the user's days, YYYY-MM-DD, and how many alerts GitHub raised and how
// many closed then.
type TrendDay struct {
	Day    string `json:"day"`
	Opened int    `json:"opened"`
	Closed int    `json:"closed"`
}

// Trend returns how many alerts opened and closed each of the last TrendDays days, in the
// user's days (Config.Location), on every repository the sweep reads, the generic secrets
// only while their switch is on. It reads what the sweeps stored, counted by the database,
// and asks GitHub nothing.
func (s *Service) Trend(ctx context.Context) (Trend, error) {
	s.swap.RLock()
	defer s.swap.RUnlock()

	out := Trend{Days: []TrendDay{}}

	cfg, err := s.settings.Security(ctx)
	if err != nil {
		return out, fmt.Errorf("read the Security tab's settings: %w", err)
	}

	if !cfg.Enabled {
		return out, nil
	}

	// The days are calendar dates, today the user's; what falls on each is told by its own
	// local date, never by the instant a day starts, which a day whose offset changes at
	// midnight doesn't have. The read spans a day more on either side, and drops the rest.
	year, month, day := s.clock.Now().In(s.loc).Date()
	days, at := trendDays(year, month, day)
	from := time.Date(year, month, day+1-TrendDays, 0, 0, 0, 0, s.loc).AddDate(0, 0, -1)
	until := time.Date(year, month, day+1, 0, 0, 0, 0, s.loc).AddDate(0, 0, 1)

	for _, span := range offsetSpans(from, until) {
		if err := s.countSpan(ctx, span, cfg.GenericSecrets, days, at); err != nil {
			return Trend{Days: []TrendDay{}}, err
		}
	}

	out.Enabled, out.Days = true, days

	return out, nil
}

// trendDays are the TrendDays calendar dates up to year, month, and day, today, the oldest
// first, each counting none, and where each is among them, by its YYYY-MM-DD: worked out at
// noon in UTC, which every date has, whatever a location's clocks do at midnight.
func trendDays(year int, month time.Month, today int) ([]TrendDay, map[string]int) {
	days := make([]TrendDay, 0, TrendDays)
	at := make(map[string]int, TrendDays)

	for i := range TrendDays {
		day := time.Date(year, month, today+1-TrendDays+i, 12, 0, 0, 0, time.UTC).Format(time.DateOnly)
		at[day] = i
		days = append(days, TrendDay{Day: day})
	}

	return days, at
}

// countSpan counts into days, found by at, the alerts opened and closed in span, the
// generic secrets only when generic says so.
func (s *Service) countSpan(ctx context.Context, span offsetSpan, generic bool, days []TrendDay, at map[string]int) error {
	shift := fmt.Sprintf("%+d seconds", span.offset)
	since, until := span.from.UTC(), span.until.UTC()

	opened, err := s.q.CountOpenedByDay(ctx, queries.CountOpenedByDayParams{Shift: shift, Since: &since, Until: &until})
	if err != nil {
		return fmt.Errorf("count the security alerts opened: %w", err)
	}

	closed, err := s.q.CountClosedByDay(ctx, queries.CountClosedByDayParams{Shift: shift, Since: &since, Until: &until})
	if err != nil {
		return fmt.Errorf("count the security alerts closed: %w", err)
	}

	// The two counts' rows are alike: a day, a secret's type, and how many.
	asOpened := make([]queries.CountOpenedByDayRow, 0, len(closed))
	for _, r := range closed {
		asOpened = append(asOpened, queries.CountOpenedByDayRow(r))
	}

	countDays(opened, generic, at, func(i, n int) { days[i].Opened += n })
	countDays(asOpened, generic, at, func(i, n int) { days[i].Closed += n })

	return nil
}

// countDays hands add each count of rows, by its day's place among the trend's days (at), but a
// generic secret's while generic is off, and a day out of the trend's.
func countDays(rows []queries.CountOpenedByDayRow, generic bool, at map[string]int, add func(i, n int)) {
	for _, r := range rows {
		if i, ok := at[r.Day]; ok && (generic || !isGeneric(r.SecretType)) {
			add(i, int(r.Alerts))
		}
	}
}

// offsetSpan is a stretch of time in which the user's local time stands one offset from
// UTC, in seconds, from its start until its end.
type offsetSpan struct {
	from, until time.Time
	offset      int
}

// offsetSpans splits from until until, both in the user's location, where its offset from
// UTC changes, as when daylight saving time starts or ends, so each span's local days are
// its UTC times shifted by one offset.
func offsetSpans(from, until time.Time) []offsetSpan {
	var out []offsetSpan

	for t := from; t.Before(until); {
		_, offset := t.Zone()
		_, end := t.ZoneBounds()

		to := until
		if !end.IsZero() && end.Before(until) {
			to = end.In(t.Location())
		}

		out = append(out, offsetSpan{from: t, until: to, offset: offset})
		t = to
	}

	return out
}
