package worktrees

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/clonelock"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// mergedOnGitHub moves the fixture's main on GitHub to pull request 7's head, as merging it
// does.
func (f remoteFixture) mergedOnGitHub(t *testing.T) {
	t.Helper()

	testutil.RunGit(t, f.bare, "update-ref", "refs/heads/"+mainBranch, f.prHead)
}

// at returns the commit ref names in the fixture's clone.
func (f remoteFixture) at(t *testing.T, ref string) string {
	t.Helper()

	return strings.TrimSpace(testutil.RunGit(t, f.clone, "rev-parse", ref))
}

func TestFetchMovesOnlyOriginsBranch(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newRemoteFixture(t, e)
	_, svc := e.maker(&fakeLaunches{})

	f.mergedOnGitHub(t)
	testutil.RunGit(t, f.bare, "tag", "v1.0.0", f.prHead)
	testutil.RunGit(t, f.bare, "branch", "other", f.prHead)

	// A forced map onto the clone's own branches would move the one it is on.
	testutil.RunGit(t, f.clone, "config", "remote.origin.fetch", "+refs/heads/*:refs/heads/*")

	require.NoError(t, NewFetcher(svc).Fetch(t.Context(), f.clone, mainBranch))
	assert.Equal(t, f.prHead, f.at(t, "refs/remotes/origin/"+mainBranch), "origin's branch is where GitHub has it")
	assert.Equal(t, f.main, f.at(t, "HEAD"), "the clone's own branch stays")
	assert.NoFileExists(t, filepath.Join(f.clone, "fix.txt"), "and so do its files")
	assert.Equal(t, []string{mainBranch}, branches(t, f.clone))
	assert.Empty(t, strings.TrimSpace(testutil.RunGit(t, f.clone, "tag")), "no tag comes along")

	_, busy := svc.clones.Holder(f.clone)
	assert.False(t, busy, "the clone is let go of")
}

func TestFetchSaysWhyItCouldnt(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newRemoteFixture(t, e)
	_, svc := e.maker(&fakeLaunches{})
	fetcher := NewFetcher(svc)

	err := fetcher.Fetch(t.Context(), f.clone, "gone")
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(uierr.Message(err), "Couldn't fetch origin/gone: "), uierr.Message(err))

	require.NoError(t, os.RemoveAll(f.bare))
	require.Error(t, fetcher.Fetch(t.Context(), f.clone, mainBranch))
	assert.Equal(t, f.main, f.at(t, "refs/remotes/origin/"+mainBranch), "the last fetched copy stays")

	require.ErrorIs(t, fetcher.Fetch(t.Context(), "example-repo", mainBranch), ErrInvalidRequest, "a relative folder")
	require.ErrorIs(t, fetcher.Fetch(t.Context(), f.clone, "--upload-pack=x"), ErrInvalidRequest)
}

func TestFetchNamesARunAndWaitsForAWorktreeChange(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	f := newRemoteFixture(t, e)
	_, svc := e.maker(&fakeLaunches{})
	fetcher := NewFetcher(svc)

	f.mergedOnGitHub(t)

	release := busyWith(t, svc, f.clone, releaseRun())
	requireBusy(t, fetcher.Fetch(t.Context(), f.clone, mainBranch))
	assert.Equal(t, f.main, f.at(t, "refs/remotes/origin/"+mainBranch))
	release()

	release = busyWith(t, svc, f.clone, clonelock.Holder{Kind: clonelock.KindWorktree})

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	require.ErrorIs(t, fetcher.Fetch(ctx, f.clone, mainBranch), context.DeadlineExceeded, "it waited")
	release()
	require.NoError(t, fetcher.Fetch(t.Context(), f.clone, mainBranch))
	assert.Equal(t, f.prHead, f.at(t, "refs/remotes/origin/"+mainBranch))
}
