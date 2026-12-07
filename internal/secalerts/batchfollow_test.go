package secalerts

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// A batch's session shows its checklist and ticks each line as it goes: the follower reads
// it from the agent's own files, sets each ticked unit's claims done, notes the reason on a
// line left, and, once no session of the batch works, gives back what is left, so its alerts
// read to do again. Everything is read from what is stored, across a restart.

// errNoFiles is an agent's files that can't be read.
var errNoFiles = errors.New("the agent's files can't be read")

// say has the session id's last message be text, whole, or only its start when partial.
func (f *fakeSessions) say(id, text string, partial bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.words == nil {
		f.words, f.partial = map[string]string{}, map[string]bool{}
	}

	f.words[id], f.partial[id] = text, partial
}

// failWords has every read of the session id's last words fail with err, or read again for
// nil.
func (f *fakeSessions) failWords(id string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.wordsErr == nil {
		f.wordsErr = map[string]error{}
	}

	f.wordsErr[id] = err
}

// wordsAsked returns the sessions whose last words were read, in order, and forgets them.
func (f *fakeSessions) wordsAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := f.asked
	f.asked = nil

	return out
}

// The three units of the batches here, which plan worst first: lodash in web/package.json
// (six alerts, worst high), then the clear-text logging rule's four places, then axios in
// web/package.json (four alerts, worst medium, the rule's key first).
const (
	loggingRule = "code-scanning:CodeQL:go/clear-text-logging"
	axios       = "dependabot:npm:axios:web/package.json"
)

// lodashWeb is the key of lodash's unit in web/package.json.
func lodashWeb() string {
	return dependabotUnitKey(npmEcosystem, lodashPkg, webManifest)
}

// followRig is a rig over example-api's alerts with a batch of three units recorded (U1
// lodash, U2 the logging rule, U3 axios), its session at work.
func followRig(t *testing.T) *rig {
	t.Helper()

	gh := exampleAPIGitHub()
	r := unitsRig(t, gh, exampleAPI())
	r.sweep(t)

	b := batchOfUnits(t, r, lodashWeb(), loggingRule, axios)
	require.Equal(t, []string{lodashWeb(), loggingRule, axios}, unitKeys(b.Units), "worst first: the checklist's order")
	require.NoError(t, RecordFix(t.Context(), r.svc, r.launchedBatch(b)))

	r.live.set(r.batchSession(exampleAPI()))

	return r
}

// checklist is a message showing the checklist: the marker, then lines.
func checklist(lines ...string) string {
	return "Here is where it stands.\n\n" + fixlist.Marker + "\n" + strings.Join(lines, "\n") + "\n\nOn to the next."
}

// The checklist's lines as the agent shows them.
const (
	lodashTicked = "- [x] [U1] Bump lodash (npm) in web/package.json to 4.17.21 — 6 alerts, worst high (abc1234)"
	lodashLeft   = "- [ ] [U1] Bump lodash (npm) in web/package.json to 4.17.21 — 6 alerts, worst high"
	loggingLeft  = "- [ ] [U2] Fix go/clear-text-logging (CodeQL) at 4 places in 2 files — 4 alerts, worst medium"
	loggingDone  = "- [x] [U2] Fix go/clear-text-logging (CodeQL) at 4 places in 2 files — 4 alerts, worst medium (def5678)"
	axiosLeft    = "- [ ] [U3] Bump axios (npm) in web/package.json to 1.7.4 — 4 alerts, worst medium"
	axiosWhy     = axiosLeft + " — for the author: 1.7.4 drops the adapter web/src/api.ts uses"
	axiosTicked  = "- [x] [U3] Bump axios (npm) in web/package.json to 1.7.4 — 4 alerts, worst medium (0a1b2c3)"
)

// claimStates says, for each unit of the batches recorded, what its claims are: "done",
// "released", or "in force", each with its reason after a colon when it has one, every
// claim of a unit alike.
func claimStates(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()

	rows := testutil.Column[string](t, db, `SELECT DISTINCT unit_key || '|' || CASE
		WHEN done_at IS NOT NULL AND released_at IS NULL THEN 'done'
		WHEN released_at IS NOT NULL AND done_at IS NULL THEN 'released'
		WHEN released_at IS NULL THEN 'in force' ELSE 'both' END
		|| CASE WHEN reason <> '' THEN ': ' || reason ELSE '' END FROM security_fix_claims`)

	out := map[string]string{}

	for _, row := range rows {
		unit, state, _ := strings.Cut(row, "|")
		require.NotContains(t, out, unit, "every claim of %s alike", unit)
		out[unit] = state
	}

	return out
}

// follow has the rig's Service look at the batches, which must read.
func (r *rig) follow(t *testing.T) {
	t.Helper()

	_, err := r.svc.followBatches(t.Context())
	require.NoError(t, err)
}

func TestABatchsSessionTicksItsUnitsDoneAndNotesWhyItLeavesOne(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	told := r.events.Count()

	// At work: the first line ticked, the third left with a reason, the second not yet done.
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosWhy), false)
	r.follow(t)

	assert.Equal(t, map[string]string{
		lodashWeb(): "done", loggingRule: "in force", axios: "in force: 1.7.4 drops the adapter web/src/api.ts uses",
	}, claimStates(t, r.svc.db), "a tick sets its unit's claims done; a reason is noted")
	assert.Equal(t, []string{"s-batch"}, r.live.wordsAsked())

	plan := planOf(t, r, exampleAPI())
	assert.Equal(t, RowFixing, unitOf(t, plan, lodashWeb()).State, "a unit done is still the batch's")
	assert.Equal(t, RowFixing, unitOf(t, plan, axios).State, "one left is still claimed while the session works")

	// Looked at again within the minute: nothing is read; a minute on, it is.
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.follow(t)
	assert.Empty(t, r.live.wordsAsked(), "read at most once a minute while it works")
	assert.Equal(t, "in force", claimStates(t, r.svc.db)[loggingRule])

	r.clock.Advance(ProgressEvery)
	r.follow(t)
	assert.Equal(t, "done", claimStates(t, r.svc.db)[loggingRule])
	assert.Equal(t, told+2, r.events.Count(), "the window hears each change, and nothing when nothing changed")
}

func TestABatchsLastWordsReadInPartOrNotAtAll(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.failWords("s-batch", errNoFiles)
	r.follow(t)

	assert.Equal(t, map[string]string{lodashWeb(): "in force", loggingRule: "in force", axios: "in force"},
		claimStates(t, r.svc.db))
	assert.Contains(t, r.logs.String(), "could not read what a batch's session last said")

	// Only the sessions' start of it, while it works: what that shows ticked is ticked.
	r.live.failWords("s-batch", nil)
	r.live.say("s-batch", checklist(lodashTicked), true)
	r.clock.Advance(ProgressEvery)
	r.follow(t)
	assert.Equal(t, map[string]string{lodashWeb(): "done", loggingRule: "in force", axios: "in force"},
		claimStates(t, r.svc.db))

	// Nothing while the switch is off.
	r.live.wordsAsked()
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.clock.Advance(ProgressEvery)
	r.follow(t)
	assert.Empty(t, r.live.wordsAsked())
}

func TestTheSweeperReadsABatchsChecklistEveryMinuteWhileItsSessionWorks(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		second := bubbleAlert()
		second.Number, second.GHSA = 2, "GHSA-2222-3333-4444"
		r.gh.setAlerts(bubbleAlert(), second)
		require.NoError(t, r.svc.sweep(t.Context(), false))

		net, crypto := "dependabot:go:golang.org/x/net:go.mod", "dependabot:go:golang.org/x/crypto:go.mod"
		worktree := "/work/example-repo/.worktrees/sec-example-repo-20261128"
		require.NoError(t, RecordFix(t.Context(), r.svc, LaunchedFix{
			Units: []LaunchedUnit{
				{Key: net, Alerts: []string{alertKey(KindDependabot, exampleRepo(), 1)}},
				{Key: crypto, Alerts: []string{alertKey(KindDependabot, exampleRepo(), 2)}},
			},
			Branch: "worktree-sec-example-repo-20261128", Worktree: worktree, At: time.Now(),
		}))

		session := AgentSession{ID: "s1", Agent: "claude", Repo: exampleRepo(), Dir: worktree, Active: true}
		r.live.set(session)
		r.live.say("s1", checklist("- [ ] [U1] Bump golang.org/x/net", "- [ ] [U2] Bump golang.org/x/crypto"), false)

		_, stop := r.run()
		defer stop()

		synctest.Wait()
		require.NotEmpty(t, r.live.wordsAsked(), "read as the Sweeper starts")

		states := func() map[string]string { return claimStates(t, r.svc.db) }

		// It ticks the first line: within the minute nothing reads it; at the minute the
		// Sweeper does, with no change of the sessions to wake it.
		r.live.say("s1", checklist("- [x] [U1] Bump golang.org/x/net (abc1234)", "- [ ] [U2] Bump golang.org/x/crypto"), false)
		time.Sleep(ProgressEvery / 2)
		synctest.Wait()
		assert.Equal(t, map[string]string{net: "in force", crypto: "in force"}, states())

		time.Sleep(ProgressEvery/2 + time.Second)
		synctest.Wait()
		assert.Equal(t, map[string]string{net: "done", crypto: "in force"}, states(), "read every minute while it works")
	})
}

func TestTheSweeperLooksAtTheBatchesAsItStartsThenAsTheSessionsChange(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := &fakeSweeps{interval: time.Hour, done: map[string]bool{}}
		w := newSweeper(f, nil)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		began := time.Now()

		go w.Run(ctx)

		synctest.Wait()
		assert.Equal(t, []time.Time{began}, f.looked(), "a look as it starts, for a session that stopped while the app was closed")

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, f.looked(), 1, "none while no session of a batch works")

		// A batch's session works: a look at once, then one every minute.
		f.mu.Lock()
		f.working = ProgressEvery
		f.mu.Unlock()

		changed := time.Now()

		w.SessionsChanged()
		time.Sleep(3*ProgressEvery + time.Second)
		synctest.Wait()
		assert.Equal(t, []time.Time{
			began, changed, changed.Add(ProgressEvery), changed.Add(2 * ProgressEvery), changed.Add(3 * ProgressEvery),
		}, f.looked())

		// It stops: the look that finds none at work is the last.
		f.mu.Lock()
		f.working = 0
		f.mu.Unlock()

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Len(t, f.looked(), 6, "the next minute's look, then none")
	})
}
