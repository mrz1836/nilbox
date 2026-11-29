package secalerts

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The re-reads after a related merge, as the Service runs them: a sweep of just those
// repositories, which never syncs the set, every one due at a moment in one Dependabot
// query.

func TestAReadAgainReadsItsRepositoriesAloneInOneQuery(t *testing.T) {
	t.Parallel()

	other, third := name(acmeOrg, "other-repo"), name(acmeOrg, "third-repo")
	r := newRig(t, exampleRepo(), other, third)
	r.sweep(t)

	before := r.gh.calls.Count(callGraphQL)
	code, secret := r.gh.calls.Count(callCode), r.gh.calls.Count(callSecret)

	// The clones are read no more: a re-read never syncs the set, which would drop the
	// repositories left out.
	r.repos.set(nil, reporules.Rules{Pinned: []string{}, Muted: []string{}})

	still, err := r.svc.reread(t.Context(), []rereadRepo{
		{repo: exampleRepo(), kinds: []Kind{KindDependabot}},
		{repo: other, kinds: []Kind{KindDependabot, KindCodeScanning}},
	})
	require.NoError(t, err)

	assert.Equal(t, before+1, r.gh.calls.Count(callGraphQL), "one Dependabot query for every repository due")

	queries, _ := r.gh.sent()
	last := queries[len(queries)-1]
	assert.Contains(t, last, `"example-repo"`)
	assert.Contains(t, last, `"other-repo"`)
	assert.NotContains(t, last, `"third-repo"`, "only the repositories due")

	assert.Equal(t, code+1, r.gh.calls.Count(callCode), "code scanning only where its merge relates to it")
	assert.Equal(t, []string{"acme-org/other-repo"}, r.gh.reposOf(callCode)[3:])
	assert.Equal(t, secret, r.gh.calls.Count(callSecret), "a secret never closes on a merge")

	assert.Empty(t, still, "no alert open to wait for")
	assert.Equal(t, ReadListed, r.capOf(t, third, ListDependabot).read, "the set wasn't synced: every row stays")
}

func TestAMergeRelatesByTheFixOrDependabotAndShowsAtOnce(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.seedFix(t, fixSeed{
		kind: KindCodeScanning, group: "CodeQL/go/a", repo: exampleRepo(), branch: fixBranch, prNumber: 20,
		prState: PullOpen,
	})
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotPull(12, "OPEN", ""))))
	r.gh.setREST(callCode, exampleRepo(), list(`W/"1"`, codeAlert(4, "go/a", "high")))
	r.sweep(t)

	got, err := r.svc.relatedMerges(t.Context(), []MergedPull{
		{Repo: exampleRepo(), Number: 12, At: r.clock.Now()},
		{Repo: exampleRepo(), Number: 20, At: r.clock.Now()},
		{Repo: exampleRepo(), Number: 99, At: r.clock.Now()},
		{Repo: name(acmeOrg, "not-followed"), Number: 12, At: r.clock.Now()},
		{Repo: exampleRepo(), Number: 12, At: r.clock.Now().Add(-2 * time.Hour)},
	})
	require.NoError(t, err)
	assert.Equal(t, []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindCodeScanning, KindDependabot}}}, got,
		"Dependabot's own pull request and the fix's, for their kinds; an unrelated one, or one long merged, for none")

	view := r.cards(t)
	assert.Equal(t, RowWaiting, rowOf(t, view, "dependabot:"+netGHSA, exampleRepo()).State,
		"merged, waiting for GitHub, before a sweep reads it")
	assert.Equal(t, RowWaiting, rowOf(t, view, "code-scanning:CodeQL/go/a", exampleRepo()).State)
}

func TestAMergeOfABumpThatLeftTheInboxStillRelates(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	r.items.set(inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "renovate/net"))
	require.Equal(t, RowBumped, rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo()).State)

	r.items.set()

	got, err := r.svc.relatedMerges(t.Context(), []MergedPull{{Repo: exampleRepo(), Number: 45, At: r.clock.Now()}})
	require.NoError(t, err)
	assert.Equal(t, []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}}, got,
		"the view that last related it says so")

	row := rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowWaiting, row.State)
	assert.Equal(t, RelatedBump, row.Context.Pull.By)
}

func TestASweepThatFindsARelatedMergeHasItsRepositoryReadAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newBubbleRig(t, exampleRepo())
		_, stop := r.run()

		defer stop()

		synctest.Wait()
		require.Equal(t, int32(1), r.gh.queries.Load())

		r.gh.setAlerts(github.DependabotAlert{
			Number: 1, GHSA: netGHSA, Severity: "HIGH", Package: "golang.org/x/net", PatchedVersion: "0.31.0",
			DependabotPull: &github.AlertPull{Number: 12, State: github.StateMerged, MergedAt: time.Now()},
		})
		require.NoError(t, r.svc.sweep(t.Context(), false))
		require.Equal(t, int32(2), r.gh.queries.Load())

		code := r.gh.reads()[0]

		time.Sleep(RereadFirst)
		synctest.Wait()
		assert.Equal(t, int32(3), r.gh.queries.Load(), "the merge the sweep found: read again 2 minutes on")
		assert.Equal(t, code, r.gh.reads()[0], "for Dependabot's alerts alone")

		r.gh.setAlerts()
		time.Sleep(RereadEvery)
		synctest.Wait()
		assert.Equal(t, int32(4), r.gh.queries.Load(), "then 5 minutes on, when GitHub has closed it")

		time.Sleep(RereadEvery * 3)
		synctest.Wait()
		assert.Equal(t, int32(4), r.gh.queries.Load(), "nothing left open to wait for: no more")
	})
}

func TestAMergeAlreadyRecordedStartsNoReadsAgain(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlertWith(1, netGHSA, "HIGH", "golang.org/x/net", "RUNTIME",
		dependabotPull(12, "OPEN", ""))))
	r.sweep(t)

	merge := []MergedPull{{Repo: exampleRepo(), Number: 12, At: r.clock.Now()}}

	got, err := r.svc.relatedMerges(t.Context(), merge)
	require.NoError(t, err)
	require.Len(t, got, 1, "the inbox's merge")

	got, err = r.svc.relatedMerges(t.Context(), merge)
	require.NoError(t, err)
	assert.Empty(t, got, "the sweep then seeing it newly merged starts the hour over no more")
}

func TestAMergeOutlivesARestartAndIsForgottenOnceItsAlertCloses(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", "golang.org/x/net")))
	r.sweep(t)

	r.items.set(inboxPull(42, 45, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "renovate/net"))
	require.Equal(t, RowBumped, rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo()).State)
	r.items.set()

	_, err := r.svc.relatedMerges(t.Context(), []MergedPull{{Repo: exampleRepo(), Number: 45, At: r.clock.Now()}})
	require.NoError(t, err)

	r.restart()
	r.clock.Advance(WaitingFor)

	row := rowOf(t, r.cards(t), "dependabot:"+netGHSA, exampleRepo())
	assert.Equal(t, RowWaiting, row.State, "the bump's merge is kept, past the hour and a restart")
	assert.Equal(t, RelatedBump, row.Context.Pull.By)
	assert.True(t, row.StillWaiting, "and a day on, says it is still waiting")

	r.gh.setGQL(exampleRepo(), listedRepo(true))
	r.sweep(t)

	assert.Empty(t, testutil.Column[int64](t, r.svc.db, `SELECT number FROM security_merges`),
		"once the alert closes, the merge is forgotten")
}

func TestAReadAgainReadsNothingWhileTheSwitchIsOffNorARepositoryThatLeft(t *testing.T) {
	t.Parallel()

	other := name(acmeOrg, "other-repo")
	r := newRig(t, exampleRepo())
	r.sweep(t)

	queries := r.gh.calls.Count(callGraphQL)

	still, err := r.svc.reread(t.Context(), []rereadRepo{{repo: other, kinds: []Kind{KindDependabot, KindCodeScanning}}})
	require.NoError(t, err)
	assert.Empty(t, still, "a repository the sweep no longer reads is read no more, and waits for nothing")
	assert.Equal(t, queries, r.gh.calls.Count(callGraphQL))

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	still, err = r.svc.reread(t.Context(), []rereadRepo{{repo: exampleRepo(), kinds: []Kind{KindDependabot}}})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{}, still, "off: nothing is read, and none waits")
	assert.Equal(t, queries, r.gh.calls.Count(callGraphQL))
}
