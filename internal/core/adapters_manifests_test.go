package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/profiles"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// TestDepsBasesReadsEachRepositorysOwnBaseBranch reads the base branch each repository's
// own launch defaults set, by its name folded, and leaves out the rows that set none.
func TestDepsBasesReadsEachRepositorysOwnBaseBranch(t *testing.T) {
	t.Parallel()

	db := testutil.DB(t)
	store := launchdefaults.NewStore(db, nil)
	svc := launchdefaults.NewService(launchdefaults.Config{
		Store: store, Profiles: profiles.NewStore(db, nil), Prompts: prompts.NewStore(db, nil),
	})

	for _, in := range []launchdefaults.Input{
		{Owner: boundOwner, Effort: "high"},
		{Owner: "Acme-Org", Name: "Example-Repo", BaseBranch: "develop"},
		{Owner: boundOwner, Name: "api", Effort: "low"},
	} {
		_, err := svc.Save(t.Context(), in)
		require.NoError(t, err)
	}

	got, err := depsBases{store: store}.BaseBranches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]string{repo.Name{Owner: boundOwner, Repo: ghRepo}.Key(): "develop"}, got)

	_, err = depsBases{store: launchdefaults.NewStore(testutil.ClosedDB(t), nil)}.BaseBranches(t.Context())
	require.Error(t, err)
}
