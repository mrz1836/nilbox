package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/forkclones"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/trash"
)

// landedFake answers whether a commit landed, recording what each request was for.
type landedFake struct{ purpose github.Purpose }

func (f *landedFake) Landed(ctx context.Context, _ github.Token, _ repo.Name, oid string) (bool, error) {
	f.purpose = github.PurposeOf(ctx)

	return oid == "in", nil
}

func TestTheForkClonesAdapters(t *testing.T) {
	t.Parallel()

	c := bootstrap(t, testOptions(t))
	fork, err := repo.Parse(boundFork)
	require.NoError(t, err)

	st, err := forkAdvisories{service: c.Advisories}.Standing(t.Context(), fork, false)
	require.NoError(t, err)
	assert.Equal(t, forkclones.Standing{Merged: []string{}}, st, "one never read isn't over")

	_, err = forkAdvisories{service: c.Advisories}.Standing(t.Context(), repo.Name{Owner: boundOwner, Repo: boundRepo}, false)
	require.Error(t, err)

	fake := &landedFake{}
	public := forkPublic{tokens: &githubtest.Tokens{}, client: fake}

	in, err := public.Landed(t.Context(), fork, "in")
	require.NoError(t, err)
	assert.True(t, in)
	assert.Equal(t, github.PurposeAdvisories, fake.purpose)

	run := &testutil.Runner{}
	require.NoError(t, trashWith(run)(t.Context(), "/projects/clone", "~/clone"))
	assert.Equal(t, trash.Program, run.Calls()[0][0])
}
