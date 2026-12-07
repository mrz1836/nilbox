package core

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/secalerts/secalertstest"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// maxPromptBytes is how long a filled-in prompt may be: 64 KB (prompts' own limit).
const maxPromptBytes = 64 << 10

// fixtureRepos are the repositories a Security tab over secalertstest's fixtures reads.
type fixtureRepos []repo.Name

func (f fixtureRepos) Clones(context.Context) (secalerts.Clones, error) {
	return secalerts.Clones{Repos: slices.Clone(f), Complete: true}, nil
}

func (fixtureRepos) RepoRules(context.Context) (reporules.Rules, error) {
	return reporules.Rules{Pinned: []string{}, Muted: []string{}}, nil
}

// fixtureSecurity is a Security tab of its own, on, over a database of its own, swept once:
// it lists byRepo's alerts.
func fixtureSecurity(t *testing.T, byRepo map[repo.Name]secalertstest.Alerts) *secalerts.Service {
	t.Helper()

	db := testutil.DB(t)
	prefs := prefsstore.New(db, nil)
	require.NoError(t, prefs.SetMany(t.Context(), securityprefs.EncodeEnabled(true)))

	alerts := map[string]secalertstest.Alerts{}
	repos := make(fixtureRepos, 0, len(byRepo))

	for r, a := range byRepo {
		alerts[r.Key()] = a
		repos = append(repos, r)
	}

	security := secalerts.NewService(secalerts.Config{
		Pool: db, GitHub: secalertstest.NewGitHub(alerts), Repos: repos, Settings: securitySettings{prefs: prefs},
	})

	_, err := security.CheckNow(t.Context())
	require.NoError(t, err)

	return security
}

// fillBatch plans the batch of every unit a batch may take on r, as a launch does (core's
// launchAlerts, so each unit's line is promptUnit's), and fills the Fix repository alerts
// starter in with it, as a launch on r fills it: the prompt, and how many units it took.
func fillBatch(t *testing.T, security *secalerts.Service, r repo.Name) (string, int) {
	t.Helper()

	plan, err := security.RepoFixPlan(t.Context(), r.String())
	require.NoError(t, err)

	var keys []string

	for _, u := range plan.Units {
		if u.Batchable {
			keys = append(keys, unitAlertKeys(u)...)
		}
	}

	batch, err := (&launchAlerts{security: security}).PlanBatch(t.Context(), r, keys)
	require.NoError(t, err)

	units := make(prompts.FixUnits, 0, len(batch.Units))
	for _, u := range batch.Units {
		units = append(units, u.Line)
	}

	i := slices.IndexFunc(prompts.Starters(), func(s prompts.Starter) bool { return s.Key == prompts.StarterFixRepositoryAlerts })
	require.GreaterOrEqual(t, i, 0)

	starter := prompts.Starters()[i]
	tmpl, diags := prompts.Parse(starter.Body, starter.AppliesTo, starter.AlertKinds...)
	require.NotNil(t, tmpl, diags)

	data := prompts.RepoData(r, "main", "origin").WithFixUnits(units)
	data.Profile, data.Me = defaultProfile, "octo-user"

	out, err := tmpl.Render(data.WithWorktree(prompts.BatchTask(r, "20261206")))
	require.NoError(t, err)

	return out, len(units)
}

// TestABatchsPromptFitsWithinItsLimitEndToEnd sweeps the redesign's example-api, and a
// repository of as many bumps as one session takes, each named far past what a line takes,
// through a Security tab of their own; plans each batch as a launch does; and fills the
// batch starter in with it: 23 units and 50, each well within 64 KB.
func TestABatchsPromptFitsWithinItsLimitEndToEnd(t *testing.T) {
	t.Parallel()

	long := repo.Name{Owner: boundOwner, Repo: "long-bumps"}
	security := fixtureSecurity(t, map[repo.Name]secalertstest.Alerts{
		secalertstest.ExampleAPI(): secalertstest.ExampleAPIAlerts(time.Now()),
		long:                       secalertstest.LongBumps(long, secalerts.BatchMost, time.Now()),
	})

	example, n := fillBatch(t, security, secalertstest.ExampleAPI())
	assert.Equal(t, 23, n, "every unit of example-api but its leaked secret")
	assert.Equal(t, 23, strings.Count(example, "\n- [ ] [U"))
	assert.Less(t, len(example), maxPromptBytes)
	t.Logf("example-api's 23 units fill the starter in %d bytes", len(example))

	longest, n := fillBatch(t, security, long)
	assert.Equal(t, secalerts.BatchMost, n, "as many units as one session takes")
	assert.Equal(t, secalerts.BatchMost, strings.Count(longest, "\n- [ ] [U"))
	assert.Less(t, len(longest), maxPromptBytes)
	t.Logf("%d units at their longest fill the starter in %d bytes", n, len(longest))
}
