package secalerts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/repo"
)

// depAlerts are count Dependabot alerts' nodes on netGHSA, numbered first on.
func depAlerts(first, count int) []string {
	out := make([]string, 0, count)
	for i := range count {
		out = append(out, depAlert(first+i, netGHSA, "HIGH", netPackage))
	}

	return out
}

// pagedWith is a Dependabot answer about a repository whose first page lists nodes, of
// total open, its alerts on, its next page starting at cursor (setPage).
func pagedWith(total int, cursor string, nodes ...string) gqlRepo {
	return gqlRepo{
		data: json.RawMessage(fmt.Sprintf(`{"isArchived": false, "defaultBranchRef": {"target": {"oid": "abc"}}, `+
			`"vulnerabilityAlerts": {"totalCount": %d, "pageInfo": {"hasNextPage": true, "endCursor": %q}, "nodes": [%s]}}`,
			total, cursor, strings.Join(nodes, ","))),
		setting: json.RawMessage(`{"hasVulnerabilityAlertsEnabled": true}`),
	}
}

// lastPage is a page of a repository's open alerts, of total open, with no page after it.
func lastPage(total int, nodes ...string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"totalCount": %d, "pageInfo": {"hasNextPage": false, "endCursor": "end"}, "nodes": [%s]}`,
		total, strings.Join(nodes, ",")))
}

// lastUpdate is the last event.SecurityUpdated the rig's window heard.
func (rg *rig) lastUpdate(t *testing.T) event.SecurityUpdated {
	t.Helper()

	for _, e := range slices.Backward(rg.events.All()) {
		if e, ok := e.(event.SecurityUpdated); ok {
			return e
		}
	}

	require.Fail(t, "no security update was told")

	return event.SecurityUpdated{}
}

func TestCheckNowClosesAnAlertGitHubClosedPastTheFirstPage(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), pagedWith(150, "page-2", depAlerts(1, 100)...))
	r.gh.setPage(exampleRepo(), "page-2", lastPage(150, depAlerts(101, 50)...))
	r.checkNow(t)

	assert.Equal(t, 150, cardOf(t, r.cards(t).Open, "dependabot:"+netGHSA).Alerts, "both pages")

	// GitHub dismissed alert 150, on the second page.
	r.gh.setGQL(exampleRepo(), pagedWith(149, "page-2", depAlerts(1, 100)...))
	r.gh.setPage(exampleRepo(), "page-2", lastPage(149, depAlerts(101, 49)...))
	r.clock.Advance(time.Minute)
	r.checkNow(t)

	assert.Equal(t, 149, cardOf(t, r.cards(t).Open, "dependabot:"+netGHSA).Alerts, "the alert GitHub closed leaves the tab")
	assert.Equal(t, stateClosed, r.alertStates(t, exampleRepo(), KindDependabot)[150])
	assert.Equal(t, 1, r.lastUpdate(t).Closed)

	c := r.capOf(t, exampleRepo(), ListDependabot)
	assert.False(t, c.truncated, "every page was read")
	assert.Equal(t, 149, c.open)
	assert.Equal(t, 2, r.gh.calls.Count(callPages), "a page query each Check now")
}

func TestCheckNowKeepsWhatAPageItCouldNotReadLeftOut(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), pagedWith(150, "page-2", depAlerts(1, 100)...))
	r.gh.setPage(exampleRepo(), "page-2", lastPage(150, depAlerts(101, 50)...))
	r.checkNow(t)

	// The second page is gone: GitHub answers it null.
	r.gh.setPage(exampleRepo(), "page-2", json.RawMessage("null"))
	r.clock.Advance(time.Minute)
	r.checkNow(t)

	assert.Equal(t, 150, cardOf(t, r.cards(t).Open, "dependabot:"+netGHSA).Alerts,
		"an alert on a page that couldn't be read is never taken for one closed")
	assert.Equal(t, answeredInPart, r.capOf(t, exampleRepo(), ListDependabot).problem)
}

func TestCheckNowAppliesTheQueriesThatWentThrough(t *testing.T) {
	t.Parallel()

	repos := make([]repo.Name, 0, 51)
	for i := range 51 {
		repos = append(repos, name(acmeOrg, fmt.Sprintf("repo-%03d", i)))
	}

	// 51 repositories are two queries, the second asking about repo-050 alone.
	first, last := repos[0], repos[50]

	r := newRig(t, repos...)
	r.gh.setGQL(first, listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", netPackage)))
	r.gh.setGQL(last, listedWith(true, 1, false, depAlert(1, netGHSA, "HIGH", netPackage)))
	r.checkNow(t)

	require.Equal(t, 2, cardOf(t, r.cards(t).Open, "dependabot:"+netGHSA).Repos)

	// GitHub closed repo-000's alert, while the query about repo-050 fails.
	r.gh.setGQL(first, listedRepo(true))
	r.gh.failGQLAbout(last, &restAnswer{status: http.StatusInternalServerError, body: `{"message": "Something went wrong"}`})
	r.clock.Advance(time.Minute)
	st := r.checkNow(t)

	view := r.cards(t)
	card := cardOf(t, view.Open, "dependabot:"+netGHSA)
	assert.Equal(t, 1, card.Repos, "the alert GitHub closed in the query that went through leaves the tab")
	assert.Equal(t, stateClosed, r.alertStates(t, first, KindDependabot)[1])

	row := rowOf(t, view, "dependabot:"+netGHSA, last)
	assert.Equal(t, ReadFailed, row.Read, "the repository whose query failed shows what it last listed, and says so")
	assert.NotEmpty(t, row.Problem)
	assert.Contains(t, unkeyed(st.Unreadable), Unreadable{
		Owner: acmeOrg, Name: "repo-050", List: ListDependabot, Read: ReadFailed, Problem: row.Problem,
	})

	c := r.capOf(t, last, ListDependabot)
	assert.Equal(t, CapabilityEnabled, c.capability, "a failed read says nothing of whether the alerts are on")
	assert.Equal(t, 1, c.open, "nor of how many are open")

	// The next timed sweep reads it again.
	r.gh.failGQLAbout(last, nil)
	r.clock.Advance(time.Minute)
	r.sweep(t)

	assert.Equal(t, ReadListed, r.capOf(t, last, ListDependabot).read)
}
