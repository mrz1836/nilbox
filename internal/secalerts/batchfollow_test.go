package secalerts

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/github"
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

// failWords has every read of a session's last words fail with err, or read again for nil.
func (f *fakeSessions) failWords(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.wordsErr = err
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

// What claimStates says of a unit's claims.
const (
	stateDone     = "done"
	stateInForce  = "in force"
	stateReleased = "released"
)

// claimStates says, for each unit of the batches recorded, what its claims are: "done",
// "released", or "in force", each with its reason after a colon when it has one, every
// claim of a unit alike.
func claimStates(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()

	rows := testutil.Column[string](t, db, `SELECT DISTINCT unit_key || '|' || CASE
		WHEN done_at IS NOT NULL AND released_at IS NULL THEN 'done'
		WHEN released_at IS NOT NULL AND done_at IS NULL THEN 'released'
		WHEN released_at IS NULL THEN 'in force' ELSE 'done, released' END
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
		lodashWeb(): stateDone, loggingRule: stateInForce, axios: "in force: 1.7.4 drops the adapter web/src/api.ts uses",
	}, claimStates(t, r.svc.db), "a tick sets its unit's claims done; a reason is noted")
	assert.Equal(t, []string{"s-batch"}, r.live.wordsAsked())

	plan := planOf(t, r, exampleAPI())
	assert.Equal(t, RowFixing, unitOf(t, plan, lodashWeb()).State, "a unit done is still the batch's")
	assert.Equal(t, RowFixing, unitOf(t, plan, axios).State, "one left is still claimed while the session works")

	// Looked at again within the minute: nothing is read; a minute on, it is.
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.follow(t)
	assert.Empty(t, r.live.wordsAsked(), "read at most once a minute while it works")
	assert.Equal(t, stateInForce, claimStates(t, r.svc.db)[loggingRule])

	r.clock.Advance(ProgressEvery)
	r.follow(t)
	assert.Equal(t, stateDone, claimStates(t, r.svc.db)[loggingRule])
	assert.Equal(t, told+2, r.events.Count(), "the window hears each change, and nothing when nothing changed")
}

func TestABatchsLastWordsReadInPartOrNotAtAll(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.failWords(errNoFiles)
	r.follow(t)

	assert.Equal(t, map[string]string{lodashWeb(): stateInForce, loggingRule: stateInForce, axios: stateInForce},
		claimStates(t, r.svc.db))
	assert.Contains(t, r.logs.String(), "could not read what a batch's session last said")

	// Only the sessions' start of it, while it works: what that shows ticked is ticked.
	r.live.failWords(nil)
	r.live.say("s-batch", checklist(lodashTicked), true)
	r.clock.Advance(ProgressEvery)
	r.follow(t)
	assert.Equal(t, map[string]string{lodashWeb(): stateDone, loggingRule: stateInForce, axios: stateInForce},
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

		w, stop := r.run()
		defer stop()

		synctest.Wait()
		require.NotEmpty(t, r.live.wordsAsked(), "read as the Sweeper starts")

		states := func() map[string]string { return claimStates(t, r.svc.db) }

		// It ticks the first line: within the minute nothing reads it; at the minute the
		// Sweeper does, with no change of the sessions to wake it.
		r.live.say("s1", checklist("- [x] [U1] Bump golang.org/x/net (abc1234)", "- [ ] [U2] Bump golang.org/x/crypto"), false)
		time.Sleep(ProgressEvery / 2)
		synctest.Wait()
		assert.Equal(t, map[string]string{net: stateInForce, crypto: stateInForce}, states())

		time.Sleep(ProgressEvery/2 + time.Second)
		synctest.Wait()
		assert.Equal(t, map[string]string{net: stateDone, crypto: stateInForce}, states(), "read every minute while it works")

		// It goes idle: it still holds what it left.
		session.Active = false
		r.live.set(session)
		w.SessionsChanged()
		synctest.Wait()
		assert.Equal(t, map[string]string{net: stateDone, crypto: stateInForce}, states(), "open between turns")

		// Its agent quits: the change of the sessions has it read at once, and what it left
		// given back.
		session.Ended = true
		r.live.set(session)
		w.SessionsChanged()
		synctest.Wait()
		assert.Equal(t, map[string]string{net: stateDone, crypto: stateReleased + ": " + Unticked}, states())

		// Nothing works any more: no read follows.
		r.live.wordsAsked()
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Empty(t, r.live.wordsAsked(), "nothing to read while no session of a batch works")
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

// sessionNow is the batch's session on example-api as it stands now: at work or not, its
// agent quit or not.
func (r *rig) sessionNow(active, ended bool) AgentSession {
	s := r.batchSession(exampleAPI())
	s.Active, s.Ended = active, ended

	return s
}

func TestABatchsSessionThatStopsGivesBackWhatItLeftWithItsReason(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// At work: the first line ticked, the third left with a reason, the second not yet done.
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosWhy), false)
	r.follow(t)

	reason := "1.7.4 drops the adapter web/src/api.ts uses"
	assert.Equal(t, map[string]string{
		lodashWeb(): stateDone, loggingRule: stateInForce, axios: "in force: " + reason,
	}, claimStates(t, r.svc.db), "nothing released while it works")
	assert.Equal(t, []string{"s-batch"}, r.live.wordsAsked())

	// It goes idle between turns, then waits for the user's approval: open either way, it
	// holds every claim, and its list is read as it stops working.
	r.live.set(r.sessionNow(false, false))
	r.follow(t)
	assert.Equal(t, []string{"s-batch"}, r.live.wordsAsked(), "read at once as it stops working")

	waiting := r.sessionNow(true, false)
	waiting.NeedsYou = true
	r.live.set(waiting)
	r.clock.Advance(ProgressEvery)
	r.follow(t)

	assert.Equal(t, map[string]string{
		lodashWeb(): stateDone, loggingRule: stateInForce, axios: "in force: " + reason,
	}, claimStates(t, r.svc.db), "nothing released while it is open")

	// Its agent quits, its list unchanged: what it left goes back, each with the reason on
	// its line, if any.
	r.live.wordsAsked()

	told := r.events.Count()
	r.live.set(r.sessionNow(false, true))
	r.follow(t)

	assert.Equal(t, map[string]string{
		lodashWeb(): stateDone, loggingRule: stateReleased + ": " + Unticked, axios: "released: " + reason,
	}, claimStates(t, r.svc.db))
	assert.Equal(t, told+1, r.events.Count(), "the window hears it")

	plan := planOf(t, r, exampleAPI())
	assert.Equal(t, RowToDo, unitOf(t, plan, loggingRule).State, "what it left is to do again")
	assert.Equal(t, RowToDo, unitOf(t, plan, axios).State)
	assert.True(t, unitOf(t, plan, axios).Batchable, "and another batch may take it")

	row := rowOf(t, r.cards(t), "dependabot:npm/axios", exampleAPI())
	assert.Equal(t, RowToDo, row.State, "its row on its card too")

	// Nothing is left in force: no later look reads it again.
	r.follow(t)
	r.sweep(t)
	assert.Equal(t, []string{"s-batch"}, r.live.wordsAsked(), "read once as it ended")
}

func TestABatchsSessionThatEndedWhileTheAppWasClosedIsReleasedOnTheNextSweep(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.say("s-batch", checklist(lodashTicked), false)
	r.follow(t)
	require.Equal(t, stateDone, claimStates(t, r.svc.db)[lodashWeb()])

	// The app quits; the agent ticks the rule, leaves axios, and quits too.
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.live.set(r.sessionNow(false, true))
	r.clock.Advance(3 * time.Hour)
	r.restart()

	r.sweep(t)

	assert.Equal(t, map[string]string{
		lodashWeb(): stateDone, loggingRule: stateDone, axios: "released: 1.7.4 drops the adapter web/src/api.ts uses",
	}, claimStates(t, r.svc.db), "nothing held in memory: the first sweep reads its last words and gives back what it left")
	assert.Equal(t, RowToDo, unitOf(t, planOf(t, r, exampleAPI()), axios).State)
	assert.Equal(t, []string{start.Add(3 * time.Hour).Format(time.RFC3339)}, testutil.Column[string](t, r.svc.db,
		`SELECT DISTINCT strftime('%Y-%m-%dT%H:%M:%SZ', released_at) FROM security_fix_claims WHERE released_at IS NOT NULL`),
		"released as the sweep read it, on the injected clock")
}

func TestABatchsSessionResumedBeforeTheReleaseCarriesItOn(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// The session ended and was resumed in its worktree before anything looked: the resumed
	// one, newest first, is at work, so nothing is released.
	resumed := r.sessionNow(true, false)
	resumed.ID, resumed.LaunchedAt = "s-resumed", r.clock.Now().Add(time.Minute)
	r.live.set(resumed, r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosLeft), false)
	r.live.say("s-resumed", checklist(lodashTicked, loggingDone, axiosLeft), false)

	r.follow(t)
	assert.Equal(t, map[string]string{lodashWeb(): stateDone, loggingRule: stateDone, axios: stateInForce}, claimStates(t, r.svc.db),
		"the resumed session's list, nothing given back while it works")
	assert.Equal(t, []string{"s-resumed"}, r.live.wordsAsked())

	// The resumed one goes idle having ticked axios: read as it stops working.
	resumed.Active = false
	r.live.set(resumed, r.sessionNow(false, true))
	r.live.say("s-resumed", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)

	assert.Equal(t, map[string]string{lodashWeb(): stateDone, loggingRule: stateDone, axios: stateDone}, claimStates(t, r.svc.db))
}

func TestWhatAnEndedBatchGivesBackAlwaysSaysWhy(t *testing.T) {
	t.Parallel()

	reason := "1.7.4 drops the adapter web/src/api.ts uses"

	for _, tc := range []struct {
		name  string
		words string
		want  map[string]string
	}{
		{
			name: "a line left unticked with no reason", words: checklist(lodashTicked, loggingLeft, axiosWhy),
			want: map[string]string{lodashWeb(): "", loggingRule: Unticked, axios: reason},
		},
		{
			name: "a unit the list has no line of", words: checklist(lodashTicked, axiosLeft),
			want: map[string]string{lodashWeb(): "", loggingRule: NotListed, axios: Unticked},
		},
		{
			name: "no list at all", words: "All three are done; the pull request is next.",
			want: map[string]string{lodashWeb(): NoChecklist, loggingRule: NoChecklist, axios: NoChecklist},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := followRig(t)
			r.live.set(r.sessionNow(false, true))
			r.live.say("s-batch", tc.words, false)
			r.follow(t)

			plan := planOf(t, r, exampleAPI())
			for key, why := range tc.want {
				assertGaveBack(t, unitOf(t, plan, key), why)
			}

			for _, left := range followedBatch(t, r.cards(t)).Released {
				assert.NotEmpty(t, left.Reason, "%s never given back silently", left.Key)
			}
		})
	}
}

// assertGaveBack checks that u, a unit of the follow rig's batch, was given back with why,
// or, for "", done in its session.
func assertGaveBack(t *testing.T, u Unit, why string) {
	t.Helper()

	if why == "" {
		assert.Equal(t, "sec-example-api-20261128", u.DoneIn, "%s done", u.Key)

		return
	}

	assert.Equal(t, RowToDo, u.State, "%s to do again", u.Key)
	assert.Equal(t, why, u.Reason, "%s given back with why", u.Key)
}

func TestABatchsSessionGoingOnAfterItsReleaseTakesBackWhatItTicks(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// It asks whether to go on, and its agent quits: nothing ticked, everything given back.
	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", "Lodash next. Shall I go on?", false)
	r.follow(t)

	gaveUp := stateReleased + ": " + NoChecklist
	require.Equal(t, map[string]string{lodashWeb(): gaveUp, loggingRule: gaveUp, axios: gaveUp},
		claimStates(t, r.svc.db), "a session that ended with no list leaves everything undone, and says so")

	// Another batch takes axios meanwhile.
	other := batchOfUnits(t, r, axios)
	launched := r.launchedBatch(other)
	launched.Branch, launched.Worktree = batchBranch+"-2", batchWorktree+"-2"
	require.NoError(t, RecordFix(t.Context(), r.svc, launched))

	// The user resumes it in its worktree, and it ticks all three.
	resumed := r.sessionNow(true, false)
	resumed.ID = "s-resumed"
	r.live.set(resumed, r.sessionNow(false, true))
	r.live.say("s-resumed", checklist(lodashTicked, loggingDone, axiosTicked), false)
	r.follow(t)

	got := testutil.Column[string](t, r.svc.db, `SELECT f.task_branch || ' ' || c.unit_key || ' ' ||
		CASE WHEN c.done_at IS NOT NULL THEN 'done' WHEN c.released_at IS NOT NULL THEN 'released' ELSE 'in force' END
		FROM security_fix_claims AS c JOIN security_fixes AS f ON f.id = c.fix_id`)
	assert.ElementsMatch(t, uniq(got), []string{
		batchBranch + " " + lodashWeb() + " done",
		batchBranch + " " + loggingRule + " done",
		batchBranch + " " + axios + " released",
		batchBranch + "-2 " + axios + " in force",
	}, "what it ticks it takes back on, but what another batch took since stays that one's")
}

func TestABatchsLastWordsReadInPartWaitUntilItsAgentQuits(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	// Idle, its agent's files unread: only the sessions' start of its message, which may
	// cut the list short. What it shows ticked is ticked; nothing is given back.
	r.live.set(r.sessionNow(false, false))
	r.live.say("s-batch", checklist(lodashTicked), true)
	r.follow(t)
	assert.Equal(t, map[string]string{lodashWeb(): stateDone, loggingRule: stateInForce, axios: stateInForce},
		claimStates(t, r.svc.db))

	// A read that fails gives nothing back either.
	r.live.failWords(errNoFiles)
	r.live.set(r.sessionNow(false, true))
	r.follow(t)
	assert.Equal(t, stateInForce, claimStates(t, r.svc.db)[loggingRule])
	assert.Contains(t, r.logs.String(), "could not read what a batch's session last said")

	// Its agent quits: what the start shows is all there will be, and the lines it cut off
	// are not in the session's checklist.
	r.live.failWords(nil)
	r.live.set(r.sessionNow(false, true))
	r.follow(t)

	notListed := stateReleased + ": " + NotListed
	assert.Equal(t, map[string]string{lodashWeb(): stateDone, loggingRule: notListed, axios: notListed}, claimStates(t, r.svc.db))
}

func TestABatchWithNoSessionListedIsLeftAsItIs(t *testing.T) {
	t.Parallel()

	r := followRig(t)

	r.live.set()
	r.clock.Advance(SessionsListedFor - time.Minute)
	r.follow(t)
	r.sweep(t)

	inForce := map[string]string{lodashWeb(): stateInForce, loggingRule: stateInForce, axios: stateInForce}
	assert.Equal(t, inForce, claimStates(t, r.svc.db),
		"within a week of its launch, a session not listed may still be open while the app doesn't follow sessions")
	assert.Empty(t, r.live.wordsAsked())

	// Nor while the sessions can't be listed, nor while the switch is off.
	r.clock.Advance(time.Hour)
	r.live.mu.Lock()
	r.live.err = errNoFiles
	r.live.mu.Unlock()

	_, err := r.svc.followBatches(t.Context())
	require.ErrorIs(t, err, errNoFiles)
	assert.Equal(t, inForce, claimStates(t, r.svc.db))

	r.live.mu.Lock()
	r.live.err = nil
	r.live.mu.Unlock()
	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })
	r.follow(t)
	assert.Equal(t, inForce, claimStates(t, r.svc.db))
}

func TestABatchWhoseSessionIsNoLongerFoundIsGivenBackUnlessItFollowsAPullRequest(t *testing.T) {
	t.Parallel()

	for _, pull := range []PullState{"", PullOpen, PullMerged} {
		t.Run("pull request "+cmp.Or(string(pull), "none"), func(t *testing.T) {
			t.Parallel()

			r := followRig(t)

			// Its session ticked lodash and left axios with why, then ended; a week on, the
			// sessions list it no more, and the app starts again.
			r.live.set(r.sessionNow(true, false))
			r.live.say("s-batch", checklist(lodashTicked, loggingLeft, axiosWhy), false)
			r.follow(t)

			if pull != "" {
				r.setPull(t, pull)
			}

			r.live.set()
			r.clock.Advance(SessionsListedFor)
			r.restart()
			r.sweep(t)

			if pull != "" {
				assert.Equal(t, map[string]string{
					lodashWeb(): stateDone, loggingRule: stateInForce,
					axios: "in force: 1.7.4 drops the adapter web/src/api.ts uses",
				}, claimStates(t, r.svc.db), "it follows its pull request")

				return
			}

			assert.Equal(t, map[string]string{
				lodashWeb(): "done, released: " + NoPullRequest, loggingRule: "released: " + SessionGone,
				axios: "released: 1.7.4 drops the adapter web/src/api.ts uses",
			}, claimStates(t, r.svc.db), "given back, the agent's reason kept, else said why")

			row := rowOf(t, r.cards(t), "code-scanning:CodeQL/go/clear-text-logging", exampleAPI())
			assert.Equal(t, RowToDo, row.State)
			require.NotNil(t, row.Batch)
			assert.Equal(t, []ReleasedUnit{{Key: loggingRule, Tag: 2, Reason: SessionGone}}, row.Batch.Released,
				"its row says so")
		})
	}
}

func TestABatchWhosePullRequestMergesWithUnitsGivenBackIsDoneOnceWhatItDidCloses(t *testing.T) {
	t.Parallel()

	r := followRig(t)
	gh, _ := r.gitHub.(*unitsGitHub)

	r.live.set(r.sessionNow(false, true))
	r.live.say("s-batch", checklist(lodashTicked, loggingDone, axiosWhy), false)
	r.follow(t)

	_, err := r.svc.db.ExecContext(t.Context(), `UPDATE security_fixes SET pr_number = 215, pr_state = 'merged',
		merged_at = ?`, r.clock.Now().UTC())
	require.NoError(t, err)

	plan := planOf(t, r, exampleAPI())
	assert.Equal(t, RowWaiting, unitOf(t, plan, lodashWeb()).State, "what it did waits for GitHub")
	assert.Equal(t, RowToDo, unitOf(t, plan, axios).State, "what it gave back is to do, never waiting on #215")

	// GitHub closes lodash's alerts in web/package.json and the rule's: axios's stay open.
	gh.change(func(g *unitsGitHub) {
		key := exampleAPI().Key()
		g.dependabot[key] = slices.DeleteFunc(g.dependabot[key], func(a github.DependabotAlert) bool {
			return a.Package == lodashPkg && a.ManifestPath == webManifest
		})
		g.code[key] = slices.DeleteFunc(g.code[key], func(a github.CodeScanningAlert) bool {
			return a.RuleID == "go/clear-text-logging"
		})
	})
	r.sweep(t)

	assert.Equal(t, []int{1}, testutil.Column[int](t, r.svc.db, `SELECT closed_at IS NOT NULL FROM security_fixes`),
		"done: each alert it still claims closed")
	assert.Equal(t, RowToDo, unitOf(t, planOf(t, r, exampleAPI()), axios).State)
}

// uniq is items, each once, in order.
func uniq(items []string) []string {
	return uniqueBy(items, func(s string) string { return s })
}
