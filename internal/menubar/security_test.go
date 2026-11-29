package menubar

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// card is one of the Security tab's cards asking on repos.
func card(key, severity, name string, repos ...string) SecurityCard {
	return SecurityCard{Key: key, Severity: severity, Name: name, Title: "A flaw in " + name, Repos: repos}
}

func TestTheSecurityGroupListsTheCardsThatAskWorstFirst(t *testing.T) {
	t.Parallel()

	secret := SecurityCard{
		Key: "secret-scanning:acme-org/example-repo#3", Secret: true, Severity: "critical",
		Name: "GitHub Personal Access Token", Title: "GitHub Personal Access Token", Repos: []string{"acme-org/example-repo"},
	}

	group := SecurityGroup(SecurityState{Cards: []SecurityCard{
		secret,
		card("dependabot:GHSA-aaaa-aaaa-aaaa", "critical", "golang.org/x/net", "acme-org/example-repo",
			"acme-org/other-repo", "octo-user/tool"),
		card("code-scanning:CodeQL/go/clear-text-logging", "high", "CodeQL go/clear-text-logging", "acme-org/example-repo"),
	}})

	require.True(t, group.Shown)
	assert.Zero(t, group.More)
	assert.Equal(t, []SecurityRow{
		{
			Key: secret.Key, Label: "Leaked secret · GitHub Personal Access Token · example-repo",
			Tooltip: "GitHub Personal Access Token: acme-org/example-repo",
		},
		{
			Key: "dependabot:GHSA-aaaa-aaaa-aaaa", Label: "Critical · golang.org/x/net · 3 repositories",
			Tooltip: "A flaw in golang.org/x/net: acme-org/example-repo, acme-org/other-repo, octo-user/tool",
		},
		{
			Key:     "code-scanning:CodeQL/go/clear-text-logging",
			Label:   "High · CodeQL go/clear-text-logging · example-repo",
			Tooltip: "A flaw in CodeQL go/clear-text-logging: acme-org/example-repo",
		},
	}, group.Rows, "in the order given, the tab's worst first, a secret named as one")
}

func TestTheSecurityGroupShowsNothingWhileNoCardAsks(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Security{}, SecurityGroup(SecurityState{}), "the switch off, or every card handled: no group")
	assert.Equal(t, Security{}, SecurityGroup(SecurityState{Cards: []SecurityCard{}}))
}

func TestALongSecurityGroupShowsHowManyMore(t *testing.T) {
	t.Parallel()

	var st SecurityState
	for i := range PerSection + 3 {
		st.Cards = append(st.Cards, card("dependabot:GHSA-"+strconv.Itoa(i), "high", "example.com/pkg"+strconv.Itoa(i),
			"acme-org/example-repo"))
	}

	group := SecurityGroup(st)
	assert.Len(t, group.Rows, PerSection)
	assert.Equal(t, 3, group.More)
	assert.Equal(t, "3 more…", MoreLabel(group.More))
}

func TestASecurityRowIsTidied(t *testing.T) {
	t.Parallel()

	row := securityRow(card("dependabot:GHSA-x", "medium",
		"  example.com/a/very/long/module/path/that/runs/on/and/on/past/the/menu  "))

	assert.Equal(t, "Medium · example.com/a/very/long/module/path/that/runs/o…", row.Label,
		"no repository asking adds no place, and a long name is cut")
	assert.Equal(t, "A flaw in example.com/a/very/long/module/path/that/runs/on/and/on/past/the/menu", row.Tooltip)
}

func TestSameSecurity(t *testing.T) {
	t.Parallel()

	a := SecurityGroup(SecurityState{Cards: []SecurityCard{card("k", "high", "pkg", "acme-org/example-repo")}})
	b := SecurityGroup(SecurityState{Cards: []SecurityCard{card("k", "high", "pkg", "acme-org/example-repo")}})
	assert.True(t, SameSecurity(a, b))

	c := SecurityGroup(SecurityState{Cards: []SecurityCard{card("k", "critical", "pkg", "acme-org/example-repo")}})
	assert.False(t, SameSecurity(a, c), "a card's level changed")
	assert.False(t, SameSecurity(a, Security{}), "the group gone")
	assert.True(t, SameSecurity(Security{}, Security{}))
}
