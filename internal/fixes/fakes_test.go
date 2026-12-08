package fixes

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// Test values: a pull request, the session its launch started, and the folder it runs in.
const (
	testItem    int64 = 7
	testSession       = "s1"
	testDir           = "/srv/wt/example-repo/pr-7"
	launchHead        = "1111111111111111111111111111111111111111"
	fixedHead         = "2222222222222222222222222222222222222222"
)

// errFake is what a fake refuses with.
var errFake = errors.New("refused by the test")

// fakeSessions is the sessions a test's passes are followed through.
type fakeSessions struct {
	mu       sync.Mutex
	sessions map[string]Session
	resumed  map[string]string
	words    map[string]string
	partial  bool
	reads    int
}

// newFakeSessions returns sessions holding none.
func newFakeSessions() *fakeSessions {
	return &fakeSessions{sessions: map[string]Session{}, resumed: map[string]string{}, words: map[string]string{}}
}

// Session returns session id.
func (f *fakeSessions) Session(_ context.Context, id string) (Session, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	sess, ok := f.sessions[id]

	return sess, ok, nil
}

// ResumedBy returns the session that resumed id.
func (f *fakeSessions) ResumedBy(_ context.Context, id string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	next, ok := f.resumed[id]

	return next, ok, nil
}

// LastWords returns what session id last said, in part when the fake says so.
func (f *fakeSessions) LastWords(_ context.Context, id string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reads++

	return f.words[id], f.partial, nil
}

// set stores session id as sess, which last said words in full.
func (f *fakeSessions) set(id string, sess Session, words string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sessions[id], f.words[id] = sess, words
}

// resume records next as the session that resumed id.
func (f *fakeSessions) resume(id, next string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.resumed[id] = next
}

// readCount returns how many times a session's last words were read.
func (f *fakeSessions) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.reads
}

// fakePulls is the heads the inbox last read, by item.
type fakePulls struct {
	mu    sync.Mutex
	heads map[int64]string
}

// Head returns the head of item.
func (f *fakePulls) Head(_ context.Context, item int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.heads[item], nil
}

// set stores the head of the test's pull request.
func (f *fakePulls) set(head string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.heads[testItem] = head
}

// fakeGit is the commits checked out in each folder, which commits have which as
// ancestors, and the commits the clone hasn't fetched, which git can't compare.
type fakeGit struct {
	mu        sync.Mutex
	heads     map[string]string
	ancestors map[[2]string]bool
	missing   map[string]bool
}

// Head returns the commit checked out in dir, refusing a folder that's gone.
func (f *fakeGit) Head(_ context.Context, dir string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if head := f.heads[dir]; head != "" {
		return head, nil
	}

	return "", errFake
}

// IsAncestor reports whether oid is of or one of its ancestors, refusing a commit the clone
// hasn't fetched, as git does.
func (f *fakeGit) IsAncestor(_ context.Context, _, oid, of string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.missing[oid] || f.missing[of] {
		return false, errFake
	}

	return oid == of || f.ancestors[[2]string{oid, of}], nil
}

// setHead checks head out in testDir; "" removes it.
func (f *fakeGit) setHead(head string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.heads[testDir] = head
}

// rig is a Service over a fresh database and fakes, with its Follower, which quit stops
// once run started it.
type rig struct {
	svc      *Service
	follower *Follower
	store    *Store
	sessions *fakeSessions
	pulls    *fakePulls
	git      *fakeGit
	events   *testutil.Events
	quit     func()
}

// newRig returns a rig whose clock is the system's, the bubble's in a synctest test.
func newRig(t *testing.T) *rig {
	t.Helper()

	return newRigOn(t, nil)
}

// newRigAt is newRig with the service's clock stopped at now, for a test whose passes start
// at a fixed time (at): on the real clock, a pass a newer one closed would leave the recent
// passes (RecentWindow) once that time is a week behind the day the test runs.
func newRigAt(t *testing.T, now time.Time) *rig {
	t.Helper()

	return newRigOn(t, testutil.NewClock(now))
}

// newRigOn is newRig with the service on clk, the real clock for nil.
func newRigOn(t *testing.T, clk clock.Clock) *rig {
	t.Helper()

	r := &rig{
		store: NewStore(testutil.DB(t)), sessions: newFakeSessions(), pulls: &fakePulls{heads: map[int64]string{}},
		git:    &fakeGit{heads: map[string]string{}, ancestors: map[[2]string]bool{}, missing: map[string]bool{}},
		events: &testutil.Events{},
	}

	r.svc = NewService(Config{Store: r.store, Sessions: r.sessions, Pulls: r.pulls, Git: r.git, Events: r.events, Clock: clk})
	r.follower = NewFollower(r.svc)

	return r
}

// started is a teammate's fix pass on pull request 7 whose launch started at at, with
// write access, in testDir at launchHead.
func started(at time.Time) Started {
	return Started{
		SessionID: testSession, ItemID: testItem, Repo: repo.Name{Owner: "acme-org", Repo: "example-repo"}, Number: 7,
		Head: launchHead, Dir: testDir, Writes: true, At: at,
	}
}

// listMessage is an agent's message showing a fix list of lines.
func listMessage(lines ...string) string {
	out := fixlist.Marker + "\n"
	for _, line := range lines {
		out += line + "\n"
	}

	return out
}

// pass returns the pass id as the window shows it.
func (r *rig) pass(t *testing.T, id string) Pass {
	t.Helper()

	passes, err := r.svc.Recent(t.Context())
	require.NoError(t, err)

	for _, p := range passes {
		if p.SessionID == id {
			return p
		}
	}

	require.Failf(t, "no pass", "%s isn't among the recent passes", id)

	return Pass{}
}
