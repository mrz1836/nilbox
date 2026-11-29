package github_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
)

// advisoryAlias matches each advisory an advisories query asks about under its alias.
var advisoryAlias = regexp.MustCompile(`\b(a\d+): securityAdvisory\(ghsaId: "([^"]+)"\)`)

// threeRanges is an advisory's answer covering golang.org/x/net in three ranges, one per
// line of releases, the last with no fix yet.
const threeRanges = `{"vulnerabilities": {"nodes": [
	{"package": {"name": "golang.org/x/net"}, "vulnerableVersionRange": "< 0.31.0", "firstPatchedVersion": {"identifier": "0.31.0"}},
	{"package": {"name": "golang.org/x/net"}, "vulnerableVersionRange": ">= 1.0.0, < 1.2.3", "firstPatchedVersion": {"identifier": "1.2.3"}},
	{"package": {"name": "golang.org/x/net/v2"}, "vulnerableVersionRange": ">= 2.0.0", "firstPatchedVersion": null},
	null
], "pageInfo": {"hasNextPage": false}}}`

func TestAdvisoryRangesReadEveryRangeOfManyAdvisoriesInOneRequest(t *testing.T) {
	t.Parallel()

	client, fake, rates := securityClient(t, func(w http.ResponseWriter, _ *http.Request, query string) {
		data := []string{`"rateLimit": {"cost": 1}`}
		errs := ""

		for _, m := range advisoryAlias.FindAllStringSubmatch(query, -1) {
			switch m[2] {
			case "GHSA-aaaa-bbbb-cccc":
				data = append(data, fmt.Sprintf("%q: %s", m[1], threeRanges))
			case "GHSA-gone-gone-gone":
				data = append(data, fmt.Sprintf("%q: null", m[1]))
				errs = fmt.Sprintf(`, "errors": [{"type": "NOT_FOUND", "path": [%q], "message": "Could not resolve"}]`, m[1])
			default:
				data = append(data, fmt.Sprintf(`%q: {"vulnerabilities": {"nodes": [], "pageInfo": {"hasNextPage": true}}}`, m[1]))
			}
		}

		answerWith(w, http.StatusOK, `{"data": {`+strings.Join(data, ", ")+`}`+errs+`}`, nil)
	})

	got, err := client.AdvisoryRanges(t.Context(), tok(),
		[]string{"GHSA-aaaa-bbbb-cccc", "GHSA-gone-gone-gone", "GHSA-more-more-more", "GHSA-aaaa-bbbb-cccc", ""})
	require.NoError(t, err)

	queries, _ := fake.sent()
	require.Len(t, queries, 1, "many advisories, one request")
	assert.Contains(t, queries[0], `a0: securityAdvisory(ghsaId: "GHSA-aaaa-bbbb-cccc") {`)
	assert.Contains(t, queries[0], "vulnerabilities(ecosystem: GO, first: 25)")
	assert.Equal(t, 1, spentOn(rates, github.PurposeSecurityDependabot), "it costs what GitHub says, as the Dependabot read")

	assert.Equal(t, github.AdvisoryRanges{
		GHSA: "GHSA-aaaa-bbbb-cccc", Found: true, Ranges: []github.AdvisoryRange{
			{Package: "golang.org/x/net", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0"},
			{Package: "golang.org/x/net", VulnerableRange: ">= 1.0.0, < 1.2.3", PatchedVersion: "1.2.3"},
			{Package: "golang.org/x/net/v2", VulnerableRange: ">= 2.0.0"},
		},
	}, got["GHSA-aaaa-bbbb-cccc"])
	assert.Equal(t, github.AdvisoryRanges{GHSA: "GHSA-gone-gone-gone", Ranges: []github.AdvisoryRange{}},
		got["GHSA-gone-gone-gone"], "one GitHub doesn't know")
	assert.True(t, got["GHSA-more-more-more"].Truncated, "more ranges than the read lists")
	assert.Len(t, got, 3)
}

func TestAdvisoryRangesAskNothingForNoAdvisory(t *testing.T) {
	t.Parallel()

	client, fake, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusOK, `{"data": {}}`, nil)
	})

	got, err := client.AdvisoryRanges(t.Context(), tok(), nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	queries, _ := fake.sent()
	assert.Empty(t, queries)
}

func TestAdvisoryRangesFailOnAQueryGitHubRefused(t *testing.T) {
	t.Parallel()

	client, _, _ := securityClient(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		answerWith(w, http.StatusOK, `{"data": null, "errors": [{"message": "Something went wrong"}]}`, nil)
	})

	_, err := client.AdvisoryRanges(t.Context(), tok(), []string{"GHSA-aaaa-bbbb-cccc"})
	require.Error(t, err)
}
