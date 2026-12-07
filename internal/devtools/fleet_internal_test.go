package devtools

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/github"
)

// fleetNow is when the fleet's samples go in, in these tests.
func fleetNow() time.Time {
	return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
}

func TestFleetOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, fleetSize{}, fleetOf(SampleSize{}), "the curated set alone")
	assert.Equal(t, fleetSize{}, fleetOf(SampleSize{Alerts: curatedOpen, Repos: 30}))
	assert.Equal(t, fleetSize{alerts: 1, repos: 1}, fleetOf(SampleSize{Alerts: curatedOpen + 1}))
	assert.Equal(t, fleetSize{alerts: 372, repos: 75}, fleetOf(SampleSize{Alerts: 500}))
	assert.Equal(t, fleetSize{alerts: 1872, repos: 40}, fleetOf(SampleSize{Alerts: 2000, Repos: 40}))

	d, c, s := fleetOf(SampleSize{Alerts: curatedOpen + 1000}).kinds()
	assert.Equal(t, [3]int{700, 200, 100}, [3]int{d, c, s})
}

func TestTheFleetIsTheSameForOneSize(t *testing.T) {
	t.Parallel()

	size := SampleSize{Alerts: 2000, Repos: 150}
	first, again := newSampleSet(fleetNow(), "/samples", size), newSampleSet(fleetNow(), "/samples", size)

	assert.Equal(t, first, again)
}

// validGHSA is GitHub's form of an advisory's ID, as secalerts checks it.
var validGHSA = regexp.MustCompile(`^GHSA(-[a-z0-9]{4}){3}$`)

func TestEachAdvisoryNamesOneCVE(t *testing.T) {
	t.Parallel()

	s := newSampleSet(fleetNow(), "/samples", SampleSize{Alerts: MaxSampleAlerts})
	cves := map[string]map[string]bool{}

	for _, list := range s.dependabot {
		for _, a := range list.Alerts {
			addTo(cves, a.GHSA, strings.Join(a.CVEs, ", "))
		}
	}

	for _, list := range s.history.dependabot {
		for _, c := range list {
			addTo(cves, c.alert.GHSA, strings.Join(c.alert.CVEs, ", "))
		}
	}

	for ghsa, named := range cves {
		assert.Len(t, named, 1, "%s names one CVE on every alert of it", ghsa)
	}

	assert.Len(t, cves[unitGHSA(1, "lods")], 1, "lodash's advisory, raised in every block")
}

func TestTheFleetKeepsTheTabsRules(t *testing.T) {
	t.Parallel()

	for _, size := range []SampleSize{
		{Alerts: curatedOpen + 1}, {Alerts: 500}, {Alerts: 3000, Repos: 25}, {Alerts: 5000, Repos: 1500}, {Alerts: MaxSampleAlerts},
	} {
		s := newSampleSet(fleetNow(), "/samples", size)

		assert.Positive(t, fleetOf(size).alerts, "a fleet beyond the curated set, the smallest first, at %v", size)
		assert.Equal(t, size.Alerts, openAlerts(t, s), "the alerts asked for, at %v", size)
		assertUnique(t, s.repoNames(), "repository named")
		assertUnique(t, s.fixKeys(), "fix on")
		assertUnique(t, s.sessionIDs(), "session")
	}
}

// openAlerts counts the alerts s holds open once swept twice, checking each repository's
// numbers of a kind are its own and each advisory's ID is GitHub's form.
func openAlerts(t *testing.T, s *sampleSet) int {
	t.Helper()

	open := 0

	for key, a := range s.dependabot {
		for _, alert := range a.Alerts {
			assert.Regexp(t, validGHSA, alert.GHSA)
		}

		assertOwnNumbers(t, key, a.Alerts, func(a github.DependabotAlert) int { return a.Number })

		if !s.firstOnly[key] {
			open += len(a.Alerts)
		}
	}

	for key, l := range s.code {
		assertOwnNumbers(t, key, l.alerts, func(a github.CodeScanningAlert) int { return a.Number })
		open += len(l.alerts)
	}

	for _, lists := range []map[string]sampleList[github.SecretScanningAlert]{s.secrets, s.generic} {
		for key, l := range lists {
			assertOwnNumbers(t, key, l.alerts, func(a github.SecretScanningAlert) int { return a.Number })
			open += len(l.alerts)
		}
	}

	return open
}

// assertOwnNumbers checks that no two of a repository's alerts, its key's, share a number.
func assertOwnNumbers[T any](t *testing.T, key string, alerts []T, number func(T) int) {
	t.Helper()

	seen := map[int]bool{}

	for _, a := range alerts {
		n := number(a)
		assert.False(t, seen[n], "%s has two alerts numbered %d", key, n)
		seen[n] = true
	}
}

// assertUnique checks that no value repeats, naming what it is.
func assertUnique(t *testing.T, values []string, what string) {
	t.Helper()

	seen := map[string]bool{}

	for _, v := range values {
		assert.False(t, seen[v], "two of a %s %s", what, v)
		seen[v] = true
	}
}

// repoNames are the names, without their owners, of every repository s clones or pins, as a
// clone's folder is named.
func (s *sampleSet) repoNames() []string {
	out := make([]string, 0, len(s.clones)+len(s.pinned))

	for _, r := range s.clones {
		out = append(out, r.Repo)
	}

	for _, p := range s.pinned {
		_, name, _ := strings.Cut(p, "/")
		out = append(out, name)
	}

	return out
}

// fixKeys are the repository and task branch of each fix, which the fixes' table keeps
// unique.
func (s *sampleSet) fixKeys() []string {
	out := make([]string, 0, len(s.fixes))

	for _, f := range s.fixes {
		out = append(out, f.Repo.Key()+"@"+f.Branch)
	}

	return out
}

// sessionIDs are the IDs of s's sessions.
func (s *sampleSet) sessionIDs() []string {
	out := make([]string, 0, len(s.sessions))

	for _, session := range s.sessions {
		out = append(out, session.ID)
	}

	return out
}
