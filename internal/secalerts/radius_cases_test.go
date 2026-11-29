package secalerts

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
)

// listedAt is a Dependabot answer listed with no alert open and the alerts on, the default
// branch's newest commit oid ("" for none), archived or not.
func listedAt(oid string, archived bool) gqlRepo {
	answer := listedRepo(true)
	ref := "null"

	if oid != "" {
		ref = `{"target": {"oid": "` + oid + `"}}`
	}

	answer.data = []byte(`{"isArchived": ` + strconv.FormatBool(archived) + `, "defaultBranchRef": ` + ref + `, ` +
		`"vulnerabilityAlerts": {"totalCount": 0, "pageInfo": {"hasNextPage": false}, "nodes": []}}`)

	return answer
}

// atCommit is c at commit.
func atCommit(c GoClone, commit string) GoClone {
	c.Commit = commit

	return c
}

func TestABlastRowSaysWhatGitHubsAlertsAndTheClonesCommitSay(t *testing.T) {
	t.Parallel()

	n := func(s string) repo.Name { return name(acmeOrg, s) }
	alerted, yet, maybe, unsure, empty := n("alerted"), n("yet"), n("maybe"), n("unsure"), n("empty")
	off, offBehind, unknown, closedBehind, closedCurrent := n("off"), n("off-behind"), n("unknown"), n("closed-behind"),
		n("closed-current")

	r := newRig(t, alerted, yet, maybe, unsure, empty, off, offBehind, unknown, closedBehind, closedCurrent)
	needs := requires(netModule, "v0.30.0")
	r.withManifests(
		goClone(yet, needs), behindGitHub(goClone(maybe, needs)), atCommit(goClone(unsure, needs), ""),
		goClone(empty, needs), goClone(off, needs), behindGitHub(goClone(offBehind, needs)), goClone(unknown, needs),
		behindGitHub(goClone(closedBehind, needs)), goClone(closedCurrent, needs),
	)

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(empty, listedAt("", false))
	r.gh.setGQL(off, listedRepo(false))
	r.gh.setGQL(offBehind, listedRepo(false))
	r.gh.setGQL(unknown, gqlRepo{data: listedRepo(true).data})
	r.gh.setGQL(closedBehind, listedWith(true, 1, false, radiusAlert(2, "HIGH")))
	r.gh.setGQL(closedCurrent, listedWith(true, 1, false, radiusAlert(3, "HIGH")))
	r.checkNow(t)

	r.gh.setGQL(closedBehind, listedRepo(true))
	r.gh.setGQL(closedCurrent, listedRepo(true))
	r.sweep(t)

	v := r.cards(t)
	card := openCard(t, v, radiusCard)

	for _, tt := range []struct {
		name    string
		repo    repo.Name
		state   RowState
		current bool
		alerts  Capability
	}{
		{"alerts on, no alert, the clone current: no alert yet", yet, RowToDo, true, CapabilityEnabled},
		{"alerts on, no alert, the clone behind: it may already be fixed", maybe, RowMaybeFixed, false, CapabilityEnabled},
		{"a clone whose commit isn't known is behind", unsure, RowMaybeFixed, false, CapabilityEnabled},
		{"a repository whose default branch GitHub didn't say is behind", empty, RowMaybeFixed, false, CapabilityEnabled},
		{"alerts off, the clone current", off, RowToDo, true, CapabilityDisabled},
		{"alerts off, the clone behind", offBehind, RowToDo, false, CapabilityDisabled},
		{"alerts GitHub didn't say of", unknown, RowToDo, true, CapabilityUnknown},
		{"closed on GitHub, the clone behind", closedBehind, RowBehind, false, CapabilityEnabled},
	} {
		row := rowNamed(card, tt.repo)
		if !assert.NotNil(t, row, tt.name) {
			continue
		}

		require.NotNil(t, row.Blast, tt.name)
		assert.Equal(t, tt.state, row.State, tt.name)
		assert.Equal(t, tt.current, row.Blast.Current, tt.name)
		assert.Equal(t, tt.alerts, row.Blast.Alerts, tt.name)
		assert.Equal(t, tt.state == RowToDo, row.State.Ticked(), "%s: ticked only to do", tt.name)
		assert.Equal(t, tt.state == RowToDo, row.Counts(), "%s: counts only to do", tt.name)
	}

	assert.Nil(t, rowNamed(card, closedCurrent), "closed on GitHub, the clone current: GitHub's decision stands")
	assert.Equal(t, 9, card.Blast.Checked, "every repository without an alert open is checked")
	assert.Equal(t, 5, card.ToDo, "the alert's, and the four to do, never one that may already be fixed")

	maybeFixed, err := r.svc.OpenAlert(t.Context(), blastKey(maybe, ghsaRadius))
	require.NoError(t, err)
	assert.True(t, maybeFixed.Found, "one that may already be fixed may still be ticked and fixed")
	assert.True(t, maybeFixed.NoAlert)

	behind, err := r.svc.OpenAlert(t.Context(), blastKey(closedBehind, ghsaRadius))
	require.NoError(t, err)
	assert.False(t, behind.Found, "no fix launches where GitHub fixed it")

	own, err := r.svc.OpenAlert(t.Context(), rowNamed(card, alerted).Alerts[0].Key)
	require.NoError(t, err)
	assert.True(t, own.Found)
	assert.False(t, own.NoAlert, "GitHub's own alert is an alert")
}

func TestOnlyADependabotReadListedWholeSaysNoAlert(t *testing.T) {
	t.Parallel()

	n := func(s string) repo.Name { return name(acmeOrg, s) }
	alerted, truncated, partial, short, refused, gone, whole := n("alerted"), n("truncated"), n("partial"), n("short"),
		n("refused"), n("gone"), n("whole")

	r := newRig(t, alerted, truncated, partial, short, refused, gone, whole)
	needs := requires(netModule, "v0.30.0")
	r.withManifests(goClone(truncated, needs), goClone(partial, needs), goClone(short, needs), goClone(refused, needs),
		goClone(gone, needs), goClone(whole, needs))

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(truncated, listedWith(true, 0, true))

	inPart := listedWith(true, 0, false)
	inPart.errs = []map[string]any{gqlError("", "Something went wrong", "r0", "vulnerabilityAlerts", "nodes", 0)}
	r.gh.setGQL(partial, inPart)
	r.gh.setGQL(short, listedWith(true, 2, false))
	r.gh.setGQL(refused, gqlRepo{
		data:    []byte(`{"isArchived": false, "defaultBranchRef": {"target": {"oid": "abc"}}, "vulnerabilityAlerts": null}`),
		setting: []byte(`{"hasVulnerabilityAlertsEnabled": true}`),
		errs: []map[string]any{
			gqlError("FORBIDDEN", "Resource not accessible by personal access token", "r0", "vulnerabilityAlerts"),
		},
	})
	r.gh.setGQL(gone, gqlRepo{errs: []map[string]any{gqlError("NOT_FOUND", "Gone", "r0")}})
	r.checkNow(t)

	card := openCard(t, r.cards(t), radiusCard)

	for _, left := range []repo.Name{truncated, partial, short, refused, gone} {
		assert.Nil(t, rowNamed(card, left), "%s: no alert in a read that isn't whole says nothing", left)
	}

	assert.NotNil(t, rowNamed(card, whole), "one listed whole has its row")
	assert.Equal(t, []string{
		"acme-org/gone", "acme-org/partial", "acme-org/refused", "acme-org/short", "acme-org/truncated",
	}, card.Blast.Unread, "the card says which couldn't be told")
	assert.Equal(t, answeredInPart, r.capOf(t, short, ListDependabot).problem,
		"fewer alerts than GitHub counts, with no words of its own, is a read in part all the same")
	assert.Equal(t, 1, card.Blast.Checked)
}

func TestARowFixedOnGitHubCarriesItsReadsCut(t *testing.T) {
	t.Parallel()

	alerted, fixed := name(acmeOrg, "alerted"), name(acmeOrg, "fixed")
	r := newRig(t, alerted, fixed)
	r.withManifests(behindGitHub(goClone(fixed, requires(netModule, "v0.30.0"))))

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(fixed, listedWith(true, 1, false, radiusAlert(2, "HIGH")))
	r.checkNow(t)
	r.gh.setGQL(fixed, listedRepo(true))
	r.sweep(t)
	r.gh.setGQL(fixed, listedWith(true, 0, true))
	r.sweep(t)

	row := rowNamed(openCard(t, r.cards(t), radiusCard), fixed)
	require.NotNil(t, row)
	assert.Equal(t, RowBehind, row.State, "GitHub closed it on a read listed whole")
	assert.True(t, row.Truncated, "and the row says its last read was cut short")
}

func TestAnArchivedRepositoryIsLeftOutOfTheBlastRadius(t *testing.T) {
	t.Parallel()

	alerted, archived := name(acmeOrg, "alerted"), name(acmeOrg, "archived")
	r := newRig(t, alerted, archived)
	r.withManifests(goClone(archived, requires(netModule, "v0.30.0")))

	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.gh.setGQL(archived, listedAt(defaultOID, true))
	r.checkNow(t)

	assert.True(t, r.capOf(t, archived, ListDependabot).archived, "kept on its Dependabot row")
	assert.Equal(t, defaultOID, r.capOf(t, archived, ListDependabot).defaultOID)

	card := openCard(t, r.cards(t), radiusCard)
	assert.Nil(t, rowNamed(card, archived), "nothing can be fixed there")
	assert.Equal(t, []string{"acme-org/archived"}, card.Blast.Archived, "and the card says so")
	assert.Zero(t, card.Blast.Checked)
}

func TestEveryRangeTheAdvisoryCoversIsMatched(t *testing.T) {
	t.Parallel()

	alerted, second, major, past := name(acmeOrg, "alerted"), name(acmeOrg, "second"), name(acmeOrg, "major"),
		name(acmeOrg, "past")
	r := newRig(t, alerted, second, major, past)
	r.withManifests(goClone(second, requires(netModule, "v0.40.1")), goClone(major, requires(netModule+"/v2", "v2.0.3")),
		goClone(past, requires(netModule, "v0.40.2")))

	r.gh.setAdvisory(ghsaRadius, false,
		[3]string{netModule, "< 0.31.0", "0.31.0"},
		[3]string{netModule, ">= 0.40.0, < 0.40.2", "0.40.2"},
		[3]string{netModule + "/v2", ">= 2.0.0, < 2.0.4", "2.0.4"},
	)
	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.checkNow(t)

	card := openCard(t, r.cards(t), radiusCard)

	row := rowNamed(card, second)
	require.NotNil(t, row, "a range no alert names still covers it")
	assert.Equal(t, []BlastRequirement{{
		ManifestPath: "go.mod", Module: netModule, Version: "v0.40.1", VulnerableRange: ">= 0.40.0, < 0.40.2",
		PatchedVersion: "0.40.2",
	}}, row.Blast.Requires, "its own range, and the first version that fixes it")

	row = rowNamed(card, major)
	require.NotNil(t, row, "so does another major version's")
	assert.Equal(t, netModule+"/v2", row.Blast.Requires[0].Module)
	assert.Equal(t, "2.0.4", row.Blast.Requires[0].PatchedVersion)

	assert.Nil(t, rowNamed(card, past), "one past each range is clean")
	assert.Equal(t, 3, card.Blast.Checked)
	assert.False(t, card.Blast.RangesPartial)
	assert.Equal(t, [][]string{{ghsaRadius}}, r.gh.advisoriesAsked())

	r.sweep(t)
	r.sweep(t)
	assert.Len(t, r.gh.advisoriesAsked(), 1, "an advisory's ranges kept are never asked again on a timed sweep")
	assert.Equal(t, 1, r.gh.calls.Count(callAdvisories))

	r.checkNow(t)
	assert.Len(t, r.gh.advisoriesAsked(), 2, "Check now reads them again")
}

func TestManyAdvisoriesRangesCostOneRequest(t *testing.T) {
	t.Parallel()

	const ghsaYAML = "GHSA-yaml-0000-0002"

	alerted, quiet := name(acmeOrg, "alerted"), name(acmeOrg, "quiet")
	r := newRig(t, alerted, quiet)
	r.withManifests(goClone(quiet, requires(netModule, "v0.30.0")))

	r.gh.setGQL(alerted, listedWith(true, 2, false, radiusAlert(1, "HIGH"), depAlert(2, ghsaYAML, "HIGH", "gopkg.in/yaml.v3")))
	r.checkNow(t)

	assert.Equal(t, [][]string{{ghsaRadius, ghsaYAML}}, r.gh.advisoriesAsked(), "both advisories, one query")
	assert.Equal(t, 1, r.gh.calls.Count(callAdvisories))

	kept, err := r.svc.listAdvisories(t.Context())
	require.NoError(t, err)
	assert.Len(t, kept, 2)
	assert.True(t, kept[ghsaYAML].found)
}

func TestAnAdvisoriesReadThatFailsLeavesTheAlertsRanges(t *testing.T) {
	t.Parallel()

	alerted, quiet, past := name(acmeOrg, "alerted"), name(acmeOrg, "quiet"), name(acmeOrg, "past")
	r := newRig(t, alerted, quiet, past)
	r.withManifests(goClone(quiet, requires(netModule, "v0.30.0")), goClone(past, requires(netModule, "v0.31.0")))

	r.gh.failAdvisories(&restAnswer{status: http.StatusBadGateway, body: `{"message": "Bad gateway"}`})
	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.checkNow(t)

	assert.Contains(t, r.logs.String(), "what is kept stands")

	card := openCard(t, r.cards(t), radiusCard)
	assert.NotNil(t, rowNamed(card, quiet), "the alert's own range still raises its row")
	assert.True(t, card.Blast.RangesPartial, "and the card says the advisory's list wasn't read")

	radii, err := r.svc.radiusOf(t.Context(), r.svc.keptRadius(), mustShown(t, r))
	require.NoError(t, err)
	assert.False(t, radii[radiusCard].clean[past.Key()], "one clean of the alerts' ranges alone is never taken for clean")

	r.gh.failAdvisories(nil)
	r.sweep(t)
	assert.False(t, openCard(t, r.cards(t), radiusCard).Blast.RangesPartial, "an advisory never read is asked again")
}

// mustShown returns the open alerts of the repositories r's sweep reads.
func mustShown(t *testing.T, r *rig) []shownAlert {
	t.Helper()

	cfg, err := r.settings.Security(t.Context())
	require.NoError(t, err)

	alerts, err := r.svc.shownAlerts(t.Context(), cfg)
	require.NoError(t, err)

	return alerts
}

func TestAClosedAlertIsKeptWhileItsAdvisoryIsOpenElsewhere(t *testing.T) {
	t.Parallel()

	r, rr := newRadiusRig(t)

	r.clock.Advance(ClosedKept + 24*time.Hour)
	r.sweep(t)
	assert.Equal(t, map[int64]string{2: stateClosed}, r.alertStates(t, rr.fixed, KindDependabot),
		"past ClosedKept, while the advisory is open on another repository")
	assert.Equal(t, RowBehind, rowNamed(openCard(t, r.cards(t), radiusCard), rr.fixed).State,
		"so its row still says GitHub fixed it, never that no alert is there")

	r.gh.setGQL(rr.alerted, listedRepo(true))
	r.sweep(t)
	assert.Empty(t, r.alertStates(t, rr.fixed, KindDependabot), "once it is open nowhere, it goes")

	kept, err := r.svc.listAdvisories(t.Context())
	require.NoError(t, err)
	assert.Contains(t, kept, ghsaRadius, "the advisory stays while an alert stored names it")

	r.clock.Advance(ClosedKept + 24*time.Hour)
	r.sweep(t)

	kept, err = r.svc.listAdvisories(t.Context())
	require.NoError(t, err)
	assert.Empty(t, kept, "and is forgotten with the last")
}

func TestATruncatedCloneOrAFolderGoIgnoresIsNeverTakenForClean(t *testing.T) {
	t.Parallel()

	alerted, cut, cutHit, ignored, built := name(acmeOrg, "alerted"), name(acmeOrg, "cut"), name(acmeOrg, "cut-hit"),
		name(acmeOrg, "ignored"), name(acmeOrg, "built")
	r := newRig(t, alerted, cut, cutHit, ignored, built)

	needs := []GoRequirement{requires(netModule, "v0.30.0")}
	clean := goClone(cut, requires(netModule, "v0.31.0"))
	clean.Truncated = true

	hit := goClone(cutHit, needs...)
	hit.Truncated = true

	skipped := goClone(ignored, requires(netModule, "v0.31.0"))
	built0 := goClone(built, requires(netModule, "v0.31.0"))

	for _, dir := range []string{"testdata", "vendor/x", "_old", ".hidden", "a/testdata/b"} {
		skipped.Modules = append(skipped.Modules, GoModule{Path: dir + "/go.mod", Read: true, Requires: needs})
	}

	for _, dir := range []string{"examples", "fixtures", "tools/data_"} {
		built0.Modules = append(built0.Modules, GoModule{Path: dir + "/go.mod", Read: true, Requires: needs})
	}

	r.withManifests(clean, hit, skipped, built0)
	r.gh.setGQL(alerted, listedWith(true, 1, false, radiusAlert(1, "HIGH")))
	r.checkNow(t)

	card := openCard(t, r.cards(t), radiusCard)
	assert.Nil(t, rowNamed(card, cut))
	assert.Equal(t, []string{"acme-org/cut"}, card.Blast.Unread, "a clone with more go.mod files than were read is unread")
	assert.NotNil(t, rowNamed(card, cutHit), "while one it found requiring the package has its row")
	assert.Nil(t, rowNamed(card, ignored), "a go.mod in a folder Go ignores is never built")

	row := rowNamed(card, built)
	require.NotNil(t, row, "while examples and fixtures are")
	assert.Len(t, row.Blast.Requires, 3)

	radii, err := r.svc.radiusOf(t.Context(), r.svc.keptRadius(), mustShown(t, r))
	require.NoError(t, err)
	assert.False(t, radii[radiusCard].clean[cut.Key()], "and is never clean, so no fix resolves on it")
	assert.True(t, radii[radiusCard].clean[ignored.Key()])
}

func TestGoIgnoresTheFoldersItNeverBuilds(t *testing.T) {
	t.Parallel()

	for path, ignored := range map[string]bool{
		"go.mod": false, "tools/go.mod": false, "examples/go.mod": false, "fixtures/go.mod": false, "a_b/go.mod": false,
		"testdata/go.mod": true, "vendor/go.mod": true, "_old/go.mod": true, ".git/go.mod": true, "x/testdata/go.mod": true,
		"x/y/_z/go.mod": true,
	} {
		assert.Equal(t, ignored, goIgnored(path), path)
	}
}
