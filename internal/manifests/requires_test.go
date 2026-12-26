package manifests

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
)

// goRequirements returns GoRequirements, failing the test when it fails.
func (r *rig) goRequirements() GoClones {
	r.t.Helper()

	got, err := GoRequirements(r.t.Context(), r.svc)
	require.NoError(r.t, err)

	return got
}

// goClone returns the clone of acme-org/<name> in got, which must be there.
func goClone(t *testing.T, got GoClones, name string) GoClone {
	t.Helper()

	for _, c := range got.Clones {
		if c.Repo == (repo.Name{Owner: owner, Repo: name}) {
			return c
		}
	}

	require.Failf(t, "no clone", "%s isn't among the clones read", name)

	return GoClone{}
}

func TestGoRequirementsGiveEveryCloneReadsGoModules(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.clone("api", moduleRepo(commitID(1), daysAgo(10), daysAgo(5)))
	r.clone("docs", treeRepo(commitID(4), map[string]string{mainBranch: commitID(4)}, "README.md"))
	r.clone("hushed", moduleRepo(commitID(5), daysAgo(9), daysAgo(9)))
	r.folder("elsewhere")
	r.rules.set(t, owner+"/hushed", reporules.RuleMuted)

	got := r.goRequirements()
	assert.Equal(t, rigStart, got.ReadAt)
	assert.Len(t, got.Clones, 2, "the muted clone and the one off GitHub are left out")

	api := goClone(t, got, "api")
	assert.Equal(t, GoClone{
		Repo: repo.Name{Owner: owner, Repo: "api"}, Dir: "~/projects/api", Tip: "origin/main", Commit: commitID(1),
		Modules: []GoModule{{
			Path: goModFile, Read: true, Requires: []GoRequirement{
				{Module: "github.com/acme-org/lib", Version: "v1.2.3"},
				textIndirect(),
			},
		}},
	}, api, "the package.json is no Go module")

	docs := goClone(t, got, "docs")
	assert.Empty(t, docs.Modules, "a clone that holds no module is read, with none")
	assert.Empty(t, docs.Error)

	page := r.list(false)
	assert.Len(t, page.Clones, 1, "the page still leaves out the clone with no module")
}

func TestGoRequirementsServeTheLastReadWhileItIsFresh(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	api := r.clone("api", moduleRepo(commitID(1), daysAgo(10), daysAgo(5)))

	r.list(false)
	r.git.counted()

	r.clock.Advance(FreshFor - time.Second)
	got := r.goRequirements()
	assert.Empty(t, r.git.counted(), "the Deps page's read, under five minutes old, runs no git")
	assert.Len(t, goClone(t, got, "api").Modules, 1)

	r.git.update(api, func(fr *fakeRepo) {
		moved := moduleRepo(commitID(9), daysAgo(1), daysAgo(1))
		fr.tracking, fr.head, fr.trees, fr.changes = moved.tracking, moved.head, moved.trees, moved.changes
		fr.blobs[objectFor(goModFile)] = "module github.com/acme-org/api\n\nrequire github.com/acme-org/lib v1.3.0\n"
	})

	r.clock.Advance(time.Second)
	got = r.goRequirements()
	calls := r.git.counted()
	assert.Equal(t, 1, calls[callTrackingCommit], "a read five minutes old is read again")
	assert.Equal(t, 1, calls[callTree], "the clone whose commit moved is read whole")
	assert.Equal(t, commitID(9), goClone(t, got, "api").Commit)
	assert.Equal(t, []GoRequirement{{Module: "github.com/acme-org/lib", Version: "v1.3.0"}},
		goClone(t, got, "api").Modules[0].Requires)

	r.clock.Advance(FreshFor)
	r.goRequirements()
	assert.Equal(t, map[string]int{callTrackingCommit: 1, callHead: 1}, r.git.counted(), "an unchanged clone costs two rev-parses")
}

func TestGoRequirementsSayWhatCouldntBeRead(t *testing.T) {
	t.Parallel()

	r := newRig(t)

	broken := moduleRepo(commitID(1), daysAgo(10), daysAgo(5))
	broken.failBlob = errFake
	r.clone("broken", broken)

	headOnly := moduleRepo(commitID(2), daysAgo(10), daysAgo(5))
	headOnly.tracking = map[string]string{}
	r.clone("local", headOnly)

	noTree := moduleRepo(commitID(3), daysAgo(10), daysAgo(5))
	noTree.failTree = errFake
	r.clone("treeless", noTree)

	got := r.goRequirements()

	b := goClone(t, got, "broken")
	require.Len(t, b.Modules, 1)
	assert.False(t, b.Modules[0].Read, "a go.mod git couldn't give isn't read")
	assert.Empty(t, b.Modules[0].Requires)

	local := goClone(t, got, "local")
	assert.True(t, local.AtHead, "with no origin/main it is read at HEAD, which says so")
	assert.Equal(t, headRef, local.Tip)

	assert.NotEmpty(t, goClone(t, got, "treeless").Error)
}

func TestGoRequirementsAfterAReadThatFailedKeepTheLast(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	r.clone("api", moduleRepo(commitID(1), daysAgo(10), daysAgo(5)))

	first := r.goRequirements()

	r.clones.FailDirs(errFake)
	r.clock.Advance(FreshFor)

	got := r.goRequirements()
	assert.Equal(t, first, got, "a read that failed keeps the last, as the page does")
}
