package scriptrun

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestHandledIsAFailedRunSeenOrThatWentWellSince(t *testing.T) {
	t.Parallel()

	var db *sql.DB

	h := newHarness(t, func(cfg *Config) { db = cfg.DB })
	began := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)

	// run records a run of kind and title in dir, started minutes after began and ended a
	// minute later, seen then when seen.
	run := func(id int64, kind Kind, title, dir string, status Status, minutes int, seen bool) {
		t.Helper()

		started := began.Add(time.Duration(minutes) * time.Minute)
		ended := started.Add(time.Minute)

		var seenAt *time.Time
		if seen {
			seenAt = &ended
		}

		testutil.Exec(t, db, `INSERT INTO script_runs (id, kind, title, dir, status, seen_at, started_at, finished_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, string(kind), title, dir, string(status), seenAt, started, ended)
	}

	run(1, KindChecks, "Checks", "/work/api", StatusFailed, 0, true)
	run(2, KindChecks, "Checks", "/work/sdk", StatusFailed, 0, false)
	run(3, KindChecks, "Checks", "/work/sdk", StatusSucceeded, 5, false)
	run(4, KindChecks, "Checks", "/work/web", StatusFailed, 0, false)
	run(5, KindChecks, "Checks", "/work/web", StatusFailed, 5, false)
	run(6, KindScript, "Lint", "/work/web", StatusSucceeded, 6, false)
	run(7, KindRelease, "Release v1.4.3", "/work/sdk", StatusFailed, 0, false)
	run(8, KindRelease, "Release v1.4.4", "/work/sdk", StatusSucceeded, 9, false)
	run(9, KindScript, "Build", "/work/sdk", StatusSucceeded, 1, false)
	run(10, KindScript, "Build", "/work/sdk", StatusFailed, 2, false)

	told := began.Add(3 * time.Minute)
	ids := []int64{1, 2, 4, 7, 10, 99}
	failed := make([]FailedRun, 0, len(ids))

	for _, id := range ids {
		failed = append(failed, FailedRun{ID: id, Told: told})
	}

	got, err := Handled(t.Context(), h.s, failed)
	require.NoError(t, err)
	assert.Equal(t, []int64{1, 2, 7}, got, "one seen, one that passed since, and a release followed by another; "+
		"never one that failed again, whose folder ran something else, that only passed before, or that is gone")

	// An ID handed out again once the history was cleared is another run's.
	got, err = Handled(t.Context(), h.s, []FailedRun{{ID: 1, Told: began.Add(-time.Hour)}})
	require.NoError(t, err)
	assert.Empty(t, got)

	require.NoError(t, db.Close())

	_, err = Handled(t.Context(), h.s, failed)
	require.Error(t, err)
}
