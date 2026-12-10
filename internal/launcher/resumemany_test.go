package launcher

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/profiles"
)

// The IDs of the ended sessions ResumeMany resumes: the trusted pull request's, the
// issue's, and the outside contributor's pull request's, each in its own worktree.
const (
	endedPR      = "pr"
	endedIssue   = "issue"
	endedOutside = "outside"
)

// countingLedger is the harness's ledger, counting the sessions Resume reads, by ID.
type countingLedger struct {
	*fakeLedger

	mu    sync.Mutex
	reads map[string]int
}

func (l *countingLedger) Resumable(ctx context.Context, id string) (ResumableSession, error) {
	l.mu.Lock()
	l.reads[id]++
	l.mu.Unlock()

	return l.fakeLedger.Resumable(ctx, id)
}

// read returns how many times Resume read the session id.
func (l *countingLedger) read(id string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.reads[id]
}

// ended launches the items in turn, each in its own worktree, then holds each launch's
// session as ended under the given IDs, in the same order, and mints each later session an
// ID of its own. It returns the ledger, counting what Resume reads.
func (h *launchHarness) ended(t *testing.T, items map[string]int64, order ...string) *countingLedger {
	t.Helper()

	var minted atomic.Int32

	h.cfg.NewID = func() string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", minted.Add(1)) }
	h.ledger.resumable = map[string]ResumableSession{}

	for i, id := range order {
		res, err := h.service().Launch(t.Context(), LaunchRequest{ItemID: items[id]})
		require.NoError(t, err)

		if res.Hold != nil {
			res, err = h.service().Launch(t.Context(), LaunchRequest{ItemID: items[id], Confirmed: res.Hold.Key})
			require.NoError(t, err)
			require.Nil(t, res.Hold)
		}

		started := h.ledger.all()
		s := started[len(started)-1]
		h.ledger.resumable[id] = ResumableSession{
			ID: id, AgentSessionID: conversationOf(i), Agent: agent.Claude, Profile: profiles.DefaultName,
			ItemID: items[id], Dir: s.Dir, Worktree: s.Worktree,
		}
	}

	counting := &countingLedger{fakeLedger: h.ledger, reads: map[string]int{}}
	h.cfg.Ledger = counting

	return counting
}

// conversationOf is the agent's conversation of the i-th session ended names.
func conversationOf(i int) string {
	return fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", i)
}

// resumedFrom lists, in order, the sessions the ledger recorded as resumed from another.
func (h *launchHarness) resumedFrom() []string {
	out := []string{}

	for _, s := range h.ledger.all() {
		if s.ResumedFrom != "" {
			out = append(out, s.ResumedFrom)
		}
	}

	return out
}

func TestResumeManyResumesEachInOrderOnceAndFocusesOnlyTheLast(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	ledger := h.ended(t, map[string]int64{endedPR: h.trustedPR, endedIssue: h.issue, endedOutside: h.outsidePR},
		endedPR, endedIssue, endedOutside)
	launched := len(host.all())

	got, err := h.service().ResumeMany(t.Context(), []string{endedIssue, endedPR, endedIssue, endedOutside, endedPR})
	require.NoError(t, err)

	require.Len(t, got, 3, "one outcome for each session, at its first place")

	for i, id := range []string{endedIssue, endedPR, endedOutside} {
		assert.Equal(t, id, got[i].SessionID)
		assert.Equal(t, ResumeResumed, got[i].State, id)
		assert.Empty(t, got[i].Message, id)
		assert.Equal(t, fmt.Sprintf("00000000-0000-4000-8000-%012d", 4+i), got[i].NewSessionID, id)
		assert.Equal(t, 1, ledger.read(id), "%s is resumed once", id)
	}

	assert.Equal(t, []string{endedIssue, endedPR, endedOutside}, h.resumedFrom(), "each through Resume, in order")

	opened := host.all()[launched:]
	require.Len(t, opened, 3)

	for i, id := range []string{endedIssue, endedPR, endedOutside} {
		assert.Equal(t, h.ledger.resumable[id].Dir, opened[i].Dir, "in %s's own folder", id)
		assert.Equal(t, "Claude · Resume", opened[i].Tab, id)
	}

	assert.False(t, opened[0].Focus, "Pane isn't brought forward for each")
	assert.False(t, opened[1].Focus)
	assert.True(t, opened[2].Focus, "only for the last")
}

func TestResumeManyLeavesOneHeldBackForTheUserAndGoesOn(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	files := h.withFiles(checkOf(holdHeadA, true, ".claude/settings.json"))
	h.ended(t, map[string]int64{endedOutside: h.outsidePR, endedPR: h.trustedPR, endedIssue: h.issue}, endedOutside, endedPR, endedIssue)

	running := h.runningIn("s9", "")
	running.dir = h.ledger.resumable[endedIssue].Dir
	h.ledger.setRunning(running)

	launched, asked := len(h.iterm.opened), len(files.fresh)

	got, err := h.service().ResumeMany(t.Context(), []string{endedOutside, endedPR, endedIssue})
	require.NoError(t, err)
	require.Len(t, got, 3)

	assert.Equal(t, ResumeOutcome{
		SessionID: endedOutside, State: ResumeNeedsYou,
		Message: "This pull request changes agent configuration (.claude/settings.json). Resume it from its card to " +
			"look at the files first.",
	}, got[0], "the pull request's files as last checked hold it, and nothing confirms them")

	assert.Equal(t, ResumeResumed, got[1].State, "the rest go on")

	assert.Equal(t, ResumeOutcome{
		SessionID: endedIssue, State: ResumeNeedsYou,
		Message: "A session is already running in issue-3. Resume this one from its card to start it beside that " +
			"one, or go to it.",
	}, got[2], "a session runs in its folder")

	assert.Len(t, h.iterm.opened, launched+1, "only pr was opened: neither hold was confirmed")
	assert.Equal(t, []string{endedPR}, h.resumedFrom())
	assert.Len(t, files.fresh, asked, "a resume asks GitHub nothing: it reads the files as last checked")
}

func TestResumeManyNamesEachFailureAndGoesOn(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	ledger := h.ended(t, map[string]int64{endedPR: h.trustedPR, endedIssue: h.issue, endedOutside: h.outsidePR},
		endedPR, endedIssue, endedOutside)

	moved := h.ledger.resumable[endedPR]
	moved.Dir = filepath.Join(h.root, "elsewhere")
	h.ledger.resumable[endedPR] = moved

	carried := h.ledger.resumable[endedOutside]
	carried.Carried = true
	h.ledger.resumable[endedOutside] = carried

	svc := h.service()
	svc.opening.launches = map[string][]openingLaunch{"/elsewhere": {{
		conversation: conversationOf(1), session: RunningSession{SessionID: "00000000-0000-4000-8000-000000000099"},
	}}}

	launched := len(h.iterm.opened)

	got, err := svc.ResumeMany(t.Context(), []string{endedPR, "unknown", endedIssue, endedOutside})
	require.NoError(t, err)

	assert.Equal(t, []ResumeOutcome{
		{SessionID: endedPR, State: ResumeFailed, Message: "The session's folder, ~/projects/elsewhere, is gone, so it " +
			"can't be resumed."},
		{SessionID: "unknown", State: ResumeFailed, Message: "No such session."},
		{
			SessionID: endedIssue, State: ResumeFailed,
			Message: "This conversation is already running in another session. Use Show in terminal on that " +
				"session to go to it.",
		},
		{
			SessionID: endedOutside, State: ResumeFailed,
			Message: "This conversation is already running in another session. Use Show in terminal on that " +
				"session to go to it.",
		},
	}, got, "each in Resume's own words, the conversation still opening and the one running alike")

	assert.Len(t, h.iterm.opened, launched, "nothing opened")

	for _, id := range []string{endedPR, "unknown", endedIssue, endedOutside} {
		assert.Equal(t, 1, ledger.read(id), "%s was tried once, never again", id)
	}
}

func TestResumeManyStopsOnceItsCallEnds(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)
	host := withPaneHost(t, h)
	h.ended(t, map[string]int64{endedPR: h.trustedPR, endedIssue: h.issue}, endedPR, endedIssue)

	launched := len(host.all())
	ctx, cancel := context.WithCancel(t.Context())
	host.during = cancel

	got, err := h.service().ResumeMany(ctx, []string{endedPR, endedIssue})
	require.NoError(t, err)

	assert.Equal(t, ResumeResumed, got[0].State, "the one its terminal was opening is recorded")
	assert.Equal(t, ResumeOutcome{SessionID: endedIssue, State: ResumeFailed, Message: "Stopped before it was resumed."},
		got[1])
	assert.Len(t, host.all(), launched+1, "none more was opened")
	assert.Equal(t, []string{endedPR}, h.resumedFrom())
}

func TestResumeManyOfNoneAndWithoutALedger(t *testing.T) {
	t.Parallel()

	h := newLaunchHarness(t)

	got, err := h.service().ResumeMany(t.Context(), nil)
	require.NoError(t, err)
	assert.NotNil(t, got, "the window gets [], never null")
	assert.Empty(t, got)

	h.cfg.Ledger = nil
	_, err = h.service().ResumeMany(t.Context(), []string{resumedID})
	require.ErrorIs(t, err, ErrNoLedger)
}
