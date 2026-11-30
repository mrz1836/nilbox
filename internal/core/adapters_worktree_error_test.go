package core

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/uierr"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// errAnythingElse is a failure of the maker other than an unfetched branch.
var errAnythingElse = errors.New("anything else")

// TestWorktreeErrorTellsTheLauncherOfABranchThatCantBeFetched marks the Maker's error for
// a branch to start from that couldn't be fetched as the launcher's own, keeping its words
// and its chain, and leaves every other error as it is.
func TestWorktreeErrorTellsTheLauncherOfABranchThatCantBeFetched(t *testing.T) {
	t.Parallel()

	unfetched := uierr.New("Couldn't fetch origin/develop.", fmt.Errorf("%w: fetch origin/develop: git: exit 128",
		worktrees.ErrStartUnfetched))

	got := launchWorktreeError(unfetched)
	require.ErrorIs(t, got, launcher.ErrStartUnfetched)
	require.ErrorIs(t, got, worktrees.ErrStartUnfetched)
	assert.Equal(t, "Couldn't fetch origin/develop.", uierr.Message(got))

	other := uierr.New("The worktree's folder is taken.", worktrees.ErrPathTaken)
	assert.Same(t, other, launchWorktreeError(other))
	require.NotErrorIs(t, launchWorktreeError(errAnythingElse), launcher.ErrStartUnfetched)
	require.NoError(t, launchWorktreeError(nil))
}
