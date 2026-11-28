package secalerts

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// securityTables are the tables secalerts keeps its alerts in, all of which a source standing
// in must leave as they were.
func securityTables() []string {
	return []string{"security_alerts", "security_repo_caps", "security_fixes", "security_merges", "security_triage"}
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
	live.set(LiveSession{
		ID: "sample-session", Agent: "claude", Repo: sampleRepo(), Dir: "/work/sample-repo-sec-example-lib",
		Since: start.Add(-4 * time.Minute),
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
	assert.Equal(t, "dependabot:GHSA-ssss-ssss-ssss", view.Open[0].Key)
	assert.Equal(t, RowFixing, view.Open[0].Rows[0].State, "the fix it records runs in its task worktree")
	assert.Empty(t, view.Snoozed, "the user's own triage stays theirs")
	assert.Equal(t, int32(1), gh.queries.Load())

	_, err = r.svc.Dismiss(t.Context(), []Target{{Of: TargetCard, Key: "dependabot:GHSA-ssss-ssss-ssss"}})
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

	r.svc.swap.RLock()

	swapped := make(chan error, 1)

	go func() {
		src, _ := sampleSource(t)
		swapped <- StandIn(t.Context(), r.svc, src)
	}()

	select {
	case err := <-swapped:
		t.Fatalf("stood in while a call held the source: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	r.svc.swap.RUnlock()
	require.NoError(t, <-swapped)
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
