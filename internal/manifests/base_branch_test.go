package manifests

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/gitread"
)

// develop is the base branch the tests set, an integration branch work lands on before it
// is merged into main.
const develop = "develop"

// developGoMod is the go.mod on origin/develop of a clone baseRepo makes: one release of
// the lib past main's.
const developGoMod = "module github.com/acme-org/example-repo\n\ngo 1.25.0\n\n" +
	"require github.com/acme-org/lib v1.3.0\n"

// baseRepo is moduleRepo's clone with origin/main at commitID(1) and origin/develop at
// commitID(2), whose go.mod requires the lib one release past main's.
func baseRepo() *fakeRepo {
	fr := moduleRepo(commitID(1), daysAgo(10), daysAgo(5))
	fr.tracking[develop] = commitID(2)
	fr.trees[commitID(2)] = []gitread.TreeEntry{{
		Path: goModFile, Mode: "100644", Type: "blob", Object: "develop-go-mod", Size: int64(len(developGoMod)),
	}}
	fr.blobs["develop-go-mod"] = developGoMod

	return fr
}

// rowOf returns the row of acme-org/<name> on page, which must be there.
func rowOf(t *testing.T, page Page, name string) Clone {
	t.Helper()

	for _, c := range page.Clones {
		if c.Repo == owner+"/"+name {
			return c
		}
	}

	require.Failf(t, "no row", "%s isn't on the page", name)

	return Clone{}
}

func TestThePageReadsAClonesBaseBranch(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.clone("api", baseRepo())
	r.clone("web", moduleRepo(commitID(3), daysAgo(4), daysAgo(4)))
	r.bases.set("api", develop)

	page := r.list(false)

	api := rowOf(t, page, "api")
	assert.Equal(t, "origin/develop", api.Tip)
	assert.Equal(t, commitID(2), api.Commit)
	assert.True(t, api.BaseBranch)
	assert.Empty(t, api.BaseWhy)
	assert.Equal(t, mainBranch, api.DefaultBranch, "the default branch stays GitHub's")
	require.Len(t, api.Modules, 1, "develop's files, not main's")
	assert.Equal(t, goModFile, api.Modules[0].Path)

	web := rowOf(t, page, "web")
	assert.Equal(t, "origin/main", web.Tip, "a repository with no base branch reads its default branch")
	assert.False(t, web.BaseBranch)
}

func TestTheSecurityTabReadsTheDefaultBranchBesideABaseBranch(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.clone("api", baseRepo())
	r.bases.set("api", develop)

	got := goClone(t, r.goRequirements(), "api")
	assert.Equal(t, "origin/main", got.Tip, "GitHub's alerts follow the default branch")
	assert.Equal(t, commitID(1), got.Commit)
	require.Len(t, got.Modules, 1)
	assert.Equal(t, []GoRequirement{{Module: "github.com/acme-org/lib", Version: "v1.2.3"}, textIndirect()},
		got.Modules[0].Requires)

	// Both reads are kept by their commit: a second read of the clones reads neither again.
	r.git.counted()
	r.list(true)
	assert.Equal(t, map[string]int{callTrackingCommit: 2, callHead: 1, callCurrentBranch: 1}, r.git.counted(),
		"an unchanged clone with a base branch costs three rev-parses, and one look at the branch it is on, not that one")

	// With both branches at one commit, the default branch's read is the base branch's.
	r.git.update(filepath.Join(r.root, "api"), func(fr *fakeRepo) { fr.tracking[mainBranch] = commitID(2) })
	r.list(true)

	got = goClone(t, r.goRequirements(), "api")
	assert.Equal(t, "origin/main", got.Tip)
	assert.Equal(t, commitID(2), got.Commit)
	assert.Equal(t, []GoRequirement{{Module: "github.com/acme-org/lib", Version: "v1.3.0"}}, got.Modules[0].Requires)
}

func TestACloneThatHasntFetchedItsBaseBranchReadsItsDefaultBranch(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.clone("docs", baseRepo())
	r.bases.set("docs", "release/next")

	docs := rowOf(t, r.list(false), "docs")
	assert.Equal(t, "origin/main", docs.Tip)
	assert.Equal(t, commitID(1), docs.Commit)
	assert.False(t, docs.BaseBranch)
	assert.Equal(t, "This clone hasn't fetched origin/release/next, the repository's base branch, so origin/main was read.",
		docs.BaseWhy)

	got := goClone(t, r.goRequirements(), "docs")
	assert.Equal(t, "origin/main", got.Tip)
	assert.Equal(t, commitID(1), got.Commit)
}

func TestAChangedBaseBranchReadsTheClonesAgain(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.clone("api", baseRepo())

	assert.Equal(t, "origin/main", rowOf(t, r.list(false), "api").Tip)

	r.git.counted()
	r.bases.set("api", develop)

	assert.Equal(t, "origin/develop", rowOf(t, r.list(false), "api").Tip, "a base branch set since reads again")
	assert.NotEmpty(t, r.git.counted())

	assert.Equal(t, "origin/develop", rowOf(t, r.list(false), "api").Tip)
	assert.Empty(t, r.git.counted(), "an unchanged setting serves the read as it is")

	// Base branches that can't be read leave the last ones standing.
	r.bases.fail(errFake)
	assert.Equal(t, "origin/develop", rowOf(t, r.list(false), "api").Tip)
	assert.Empty(t, r.git.counted())

	r.bases.fail(nil)
	r.bases.set("api", "")

	api := rowOf(t, r.list(false), "api")
	assert.Equal(t, "origin/main", api.Tip, "a base branch cleared reads the default branch again")
	assert.False(t, api.BaseBranch)
	assert.Empty(t, api.BaseWhy)

	key := keptKey{clone: rowKey(t, r, "api"), ofDefault: true}

	r.svc.mu.Lock()
	_, kept := r.svc.kept[key]
	r.svc.mu.Unlock()
	assert.False(t, kept, "the read of the default branch beside the base branch's is dropped")
}

// rowKey is what the reads of the clone acme-org/<name> are kept by: its folder resolved.
func rowKey(t *testing.T, r *rig, name string) string {
	t.Helper()

	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()

	for key := range r.svc.kept {
		if !key.ofDefault && strings.HasSuffix(key.clone, string(filepath.Separator)+name) {
			return key.clone
		}
	}

	require.Failf(t, "nothing kept", "no read of %s is kept", name)

	return ""
}
