package secalerts

import (
	"context"
	"database/sql"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// securityTables are the tables secalerts keeps its alerts in, all of which a source standing
// in must leave as they were.
func securityTables() []string {
	return []string{
		"security_alerts", "security_repo_caps", "security_fixes", "security_fix_claims", "security_merges", "security_triage",
	}
}

// dump is every row of the Security tab's tables in db, by table, as text.
func dump(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()

	out := map[string]string{}

	for _, table := range securityTables() {
		out[table] = dumpTable(t, db, table)
	}

	return out
}

// sampleRepo is the repository the stand-in source reads.
func sampleRepo() repo.Name {
	return name("acme-org", "sample-repo")
}

// sampleSource is a source over a database of its own: one repository, cloned, whose
// Dependabot lists one critical alert, with a fix running in its task worktree.
func sampleSource(t *testing.T) (*Source, *memGitHub) {
	t.Helper()

	gh := &memGitHub{}
	gh.setAlerts(github.DependabotAlert{
		Number: 9, CreatedAt: start.Add(-time.Hour), URL: "https://github.com/acme-org/sample-repo/security/dependabot/9",
		GHSA: "GHSA-ssss-ssss-ssss", CVEs: []string{}, Summary: "A sample advisory", Severity: "CRITICAL",
		Package: "example-lib", Ecosystem: "GO", VulnerableRange: "< 1.2.0", PatchedVersion: "1.2.0",
		ManifestPath: "go.mod", Requirements: "= 1.1.0", Scope: "RUNTIME",
	})

	repos := &fakeRepos{}
	repos.set([]repo.Name{sampleRepo()}, reporules.Rules{Pinned: []string{}, Muted: []string{}})

	live := &fakeSessions{}
	live.set(AgentSession{
		ID: "sample-session", Agent: "claude", Repo: sampleRepo(), Dir: "/work/sample-repo-sec-example-lib",
		Since: start.Add(-4 * time.Minute), Active: true,
	})

	return &Source{
		Pool: testutil.DB(t), GitHub: gh, Repos: repos, Sessions: live,
		Fixes: []Fix{{
			Kind: KindDependabot, Group: "GHSA-ssss-ssss-ssss", Repo: sampleRepo(), Branch: "worktree-sec-example-lib",
			Worktree: "/work/sample-repo-sec-example-lib", LaunchedAt: start.Add(-10 * time.Minute),
		}},
	}, gh
}

func TestASourceStandsInWithoutTouchingTheUsersOwn(t *testing.T) {
	t.Parallel()

	r := triageRig(t)
	_, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: advisoryCard}}, 3)
	require.NoError(t, err)

	r.notices.take() // the user's own first read, summed up

	own := r.cards(t)
	kept := dump(t, r.svc.db)
	calls := r.gh.calls.Len()
	src, gh := sampleSource(t)

	require.NoError(t, StandIn(t.Context(), r.svc, src))
	assert.Equal(t, event.SecurityUpdated{}, lastSecurityEvent(t, r), "told the tab changed, nothing found or closed")

	r.checkNow(t)

	view := r.cards(t)
	require.Len(t, view.Open, 1)
	assert.Equal(t, "dependabot:go/example-lib", view.Open[0].Key)
	assert.Equal(t, RowFixing, view.Open[0].Rows[0].State, "the fix it records runs in its task worktree")
	assert.Empty(t, view.Snoozed, "the user's own triage stays theirs")
	assert.Equal(t, int32(1), gh.queries.Load())

	_, err = r.svc.Dismiss(t.Context(), []Target{{Of: TargetCard, Key: "dependabot:go/example-lib"}})
	require.NoError(t, err)

	assert.Equal(t, calls, r.gh.calls.Len(), "nothing asked of the user's GitHub")
	assert.Equal(t, kept, dump(t, r.svc.base.db), "the user's tables are as they were")

	require.NoError(t, StandIn(t.Context(), r.svc, nil))
	assert.Equal(t, event.SecurityUpdated{Open: 3, Cards: 2, Badge: 1}, lastSecurityEvent(t, r),
		"told the tab is the user's again, nothing found or closed")

	back := r.cards(t)
	assert.Equal(t, own.Open, back.Open)
	assert.Equal(t, own.Snoozed, back.Snoozed)
	assert.Empty(t, back.Dismissed, "no sample triage")
	assert.Equal(t, kept, dump(t, r.svc.db), "no sample alert, cap, fix, merge, or triage row")
	assert.Empty(t, r.notices.take(), "no banner, about the samples or the user's own")
	assert.NotEmpty(t, r.status(t).SweptAt, "the status reads the user’s own again")
}

func TestASourceStandingInIsNeverTold(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	src, _ := sampleSource(t)

	require.NoError(t, StandIn(t.Context(), r.svc, src))
	r.checkNow(t)

	assert.Empty(t, r.notices.take(), "a first read of a critical alert tells nothing while a source stands in")
	assert.Equal(t, 1, r.status(t).Open)
}

func TestASourceWaitsForTheSweepRunning(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.fixtureGQL(t)
	src, _ := sampleSource(t)

	r.svc.swap.RLock() // a call under way, holding the source

	swapped := make(chan error, 1)

	go func() {
		swapped <- StandIn(t.Context(), r.svc, src)
	}()

	// The handshake: with a reader in, a further read is refused only once a writer waits,
	// and StandIn is the one writer.
	for r.svc.swap.TryRLock() {
		r.svc.swap.RUnlock()
		runtime.Gosched()
	}

	select {
	case err := <-swapped:
		t.Fatalf("stood in while a call held the source: %v", err)
	default:
	}

	assert.False(t, r.svc.sample, "the call under way still reads the user's own source")

	r.svc.swap.RUnlock()
	require.NoError(t, <-swapped)
	assert.True(t, r.svc.sample, "it stands in once the call ends")
}

func TestASampleSourceSaysSoAndRefusesAClone(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.fixtureGQL(t)
	require.NoError(t, MayClone(r.svc))
	assert.False(t, r.cards(t).Samples)

	src, _ := sampleSource(t)
	require.NoError(t, StandIn(t.Context(), r.svc, src))

	assert.True(t, r.cards(t).Samples, "the view says its alerts are samples")

	err := MayClone(r.svc)
	require.ErrorIs(t, err, ErrSampleRepository)
	assert.Equal(t, "Clone it is off on sample alerts: their repositories are samples, not yours.", uierr.Message(err))

	require.NoError(t, StandIn(t.Context(), r.svc, nil))
	assert.False(t, r.cards(t).Samples)
	require.NoError(t, MayClone(r.svc), "the user's own repositories may be cloned again")
}

func TestTheUsersOwnBackAreReadAgainAtOnce(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.fixtureGQL(t)

	var woken atomic.Int32

	r.svc.onStandIn = func() { woken.Add(1) }

	r.svc.changed(true)
	require.True(t, r.status(t).Sweeping, "the sweep the switch asks for is as good as reading")
	require.NoError(t, r.svc.timed(t.Context()))
	require.False(t, r.status(t).Sweeping)

	src, _ := sampleSource(t)
	require.NoError(t, StandIn(t.Context(), r.svc, src))
	assert.Zero(t, woken.Load(), "putting samples in asks for nothing: Check now reads them")

	require.NoError(t, StandIn(t.Context(), r.svc, nil))
	assert.Equal(t, int32(1), woken.Load(), "the timed sweep is woken")
	assert.Equal(t, asked, r.svc.every(t.Context()), "for the sweep the switch asks for")
	assert.True(t, r.status(t).Sweeping, "which the Labs sentence says is reading")

	queries := r.gh.calls.Count(callGraphQL)
	require.NoError(t, r.svc.timed(t.Context()))
	assert.Greater(t, r.gh.calls.Count(callGraphQL), queries, "the user's own alerts are read again")
}

func TestPuttingTheUsersOwnBackAsTheAppQuitsTellsNothing(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.svc.changed(true)
	require.NoError(t, r.svc.timed(t.Context()))

	src, _ := sampleSource(t)
	require.NoError(t, StandIn(t.Context(), r.svc, src))

	told := len(r.events.All())
	quitting, quit := context.WithCancel(t.Context())
	quit()

	require.NoError(t, StandIn(quitting, r.svc, nil))
	assert.False(t, r.svc.sample, "the user's own source is back")
	assert.Len(t, r.events.All(), told, "nothing told as the app quits")
	assert.False(t, r.svc.pending, "and no sweep asked for")
}

func TestMergesTheInboxReportsWhileSamplesStandInWaitForTheUsersOwn(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	w := NewSweeper(r.svc)
	src, _ := sampleSource(t)
	inbox := []MergedPull{{Repo: exampleRepo(), Number: 7}}
	found := []MergedPull{{Repo: sampleRepo(), Number: 9}}

	require.NoError(t, StandIn(t.Context(), r.svc, src))

	w.Merged(inbox)
	assert.Empty(t, w.takeMerged(), "the inbox's merge belongs to the user's own tables, kept until they are back")

	r.svc.onMerged(found)
	assert.Equal(t, found, w.takeMerged(), "a merge the samples' own sweep found is followed in the samples")

	require.NoError(t, StandIn(t.Context(), r.svc, nil))
	assert.Equal(t, inbox, w.takeMerged(), "the user's own source hears it once back")

	w.Merged(inbox)
	assert.Equal(t, inbox, w.takeMerged(), "followed at once while the user's own are in")
}

func TestASourceNeedsADatabaseAndAGitHub(t *testing.T) {
	t.Parallel()

	r := newRig(t)

	for _, src := range []*Source{{GitHub: &memGitHub{}, Repos: &fakeRepos{}}, {Pool: testutil.DB(t), Repos: &fakeRepos{}}, {
		Pool: testutil.DB(t), GitHub: &memGitHub{},
	}} {
		require.ErrorIs(t, StandIn(t.Context(), r.svc, src), ErrNoSource)
	}
}

// lastSecurityEvent is the last event.SecurityUpdated the rig's Service emitted.
func lastSecurityEvent(t *testing.T, r *rig) event.SecurityUpdated {
	t.Helper()

	var last event.SecurityUpdated

	found := false

	for _, e := range r.events.All() {
		if u, ok := e.(event.SecurityUpdated); ok {
			last, found = u, true
		}
	}

	require.True(t, found, "no event.SecurityUpdated")

	return last
}
