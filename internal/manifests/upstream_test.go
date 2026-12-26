package manifests

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// fakeUpstream brings clones up to date with catchUp, keeping what it was asked.
type fakeUpstream struct {
	mu      sync.Mutex
	asked   [][]UpstreamClone
	catchUp func(ctx context.Context, clones []UpstreamClone, fetching func(done, total int)) (map[string]string, error)
}

func (f *fakeUpstream) CatchUp(ctx context.Context, clones []UpstreamClone, fetching func(done, total int),
) (map[string]string, error) {
	f.mu.Lock()
	f.asked = append(f.asked, clones)
	catchUp := f.catchUp
	f.mu.Unlock()

	if catchUp == nil {
		return map[string]string{}, nil
	}

	return catchUp(ctx, clones, fetching)
}

// upstreamRig is a rig whose Service has an Upstream.
func upstreamRig(t *testing.T) (*rig, *fakeUpstream) {
	t.Helper()

	r, up := newRig(t), &fakeUpstream{}
	r.svc.upstream = up

	return r, up
}

func TestOnlyAReadTheUserAsksForBringsTheClonesUpToDate(t *testing.T) {
	t.Parallel()

	r, up := upstreamRig(t)
	api := r.clone("api", moduleRepo(commitID(1), daysAgo(200), daysAgo(200)))
	r.clone("quiet", moduleRepo(commitID(1), daysAgo(1), daysAgo(1)))
	r.rules.set(t, owner+"/quiet", reporules.RuleMuted)
	r.bases.set("api", develop)
	r.folder("no-origin")

	page := r.list(false)

	assert.Empty(t, up.asked, "the page's own read asks no one")
	assert.Empty(t, page.UpstreamAt)

	// The merge that upgraded the dependencies is on GitHub: catching up fetches it.
	up.catchUp = func(_ context.Context, _ []UpstreamClone, fetching func(done, total int)) (map[string]string, error) {
		fetching(0, 1)
		r.git.set(api, moduleRepo(commitID(2), daysAgo(0), daysAgo(0)))
		fetching(1, 1)

		return map[string]string{}, nil
	}

	page = r.list(true)

	require.Len(t, up.asked, 1)
	assert.Equal(t, []UpstreamClone{{Dir: api, Repo: repo.Name{Owner: owner, Repo: "api"}, Base: develop}}, up.asked[0],
		"every clone the page lists, with its base branch, and no muted one")
	assert.Equal(t, commitID(2), rowOf(t, page, "api").Commit, "what it fetched is what is read")
	assert.NotEmpty(t, page.UpstreamAt)
	assert.Empty(t, page.UpstreamError)

	phases := []event.ManifestsPhase{}

	for _, e := range r.events.All() {
		if p, ok := e.(event.ManifestsProgress); ok {
			phases = append(phases, p.Phase)
		}
	}

	assert.Contains(t, phases, event.ManifestsAskingGitHub)
}

func TestGitHubThatCantBeAskedLeavesTheClonesAsTheyLastFetched(t *testing.T) {
	t.Parallel()

	r, up := upstreamRig(t)
	r.clone("api", moduleRepo(commitID(1), daysAgo(10), daysAgo(5)))

	up.catchUp = func(context.Context, []UpstreamClone, func(done, total int)) (map[string]string, error) {
		return nil, uierr.New("You're not signed in to GitHub.", errFake)
	}

	page := r.list(true)
	assert.Equal(t, "You're not signed in to GitHub.", page.UpstreamError)
	assert.Empty(t, page.Error, "the read itself went well")
	assert.Equal(t, commitID(1), rowOf(t, page, "api").Commit)

	up.catchUp = nil
	page = r.list(true)
	assert.Empty(t, page.UpstreamError, "one that could clears it")
}

func TestACloneThatCouldntBeFetchedSaysWhy(t *testing.T) {
	t.Parallel()

	r, up := upstreamRig(t)
	api := r.clone("api", moduleRepo(commitID(1), daysAgo(10), daysAgo(5)))
	r.clone("web", moduleRepo(commitID(1), daysAgo(10), daysAgo(5)))

	up.catchUp = func(context.Context, []UpstreamClone, func(done, total int)) (map[string]string, error) {
		return map[string]string{api: "Couldn't fetch origin/main: the network is down."}, nil
	}

	page := r.list(true)
	assert.Equal(t, "Couldn't fetch origin/main: the network is down.", rowOf(t, page, "api").FetchError)
	assert.Empty(t, rowOf(t, page, "web").FetchError)

	Tell(r.svc, []Moved{{Dir: api}})
	assert.Empty(t, rowOf(t, r.list(false), "api").FetchError, "fetched since")
}

func TestHowFarACloneIsBehind(t *testing.T) {
	t.Parallel()

	behind := func(change func(fr *fakeRepo)) *fakeRepo {
		fr := moduleRepo(commitID(2), daysAgo(1), daysAgo(1))
		fr.head, fr.branch, fr.behind = commitID(1), mainBranch, 3

		if change != nil {
			change(fr)
		}

		return fr
	}

	r := newRig(t)
	r.clone("behind", behind(nil))
	r.clone("level", behind(func(fr *fakeRepo) { fr.head = commitID(2) }))
	r.clone("elsewhere", behind(func(fr *fakeRepo) { fr.branch = "feature" }))
	r.clone("detached", behind(func(fr *fakeRepo) { fr.branch = "" }))
	r.clone("diverged", behind(func(fr *fakeRepo) { fr.diverged = true }))
	r.clone("unreadable", behind(func(fr *fakeRepo) { fr.failHead = errFake }))

	page := r.list(false)

	row := rowOf(t, page, "behind")
	assert.Equal(t, 3, row.Behind)
	assert.Equal(t, mainBranch, row.Branch)

	for _, name := range []string{"level", "elsewhere", "detached", "diverged", "unreadable"} {
		row = rowOf(t, page, name)
		assert.Zero(t, row.Behind, name)
		assert.Empty(t, row.Branch, name)
		assert.Empty(t, row.Error, "%s: where its branch stands is never the row's error", name)
	}
}

func TestACloneToldToHaveMovedIsReadAgain(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	fr := moduleRepo(commitID(1), daysAgo(200), daysAgo(200))
	fr.branch = mainBranch
	api := r.clone("api", fr)
	r.list(false)

	// The upgrade merged, and was fetched but not pulled.
	next := moduleRepo(commitID(2), daysAgo(0), daysAgo(0))
	next.head, next.branch, next.behind = commitID(1), mainBranch, 1
	r.git.set(api, next)

	assert.Equal(t, commitID(1), rowOf(t, r.list(false), "api").Commit, "a read under five minutes old is served")

	Tell(r.svc, []Moved{{Dir: api, Held: "Claude is running in the clone."}})

	row := rowOf(t, r.list(false), "api")
	assert.Equal(t, commitID(2), row.Commit, "until a clone is told to have moved")
	assert.Equal(t, 1, row.Behind)
	assert.Equal(t, "Claude is running in the clone.", row.HeldWhy)

	r.git.counted()
	r.list(false)
	assert.Empty(t, r.git.counted(), "and then the new read is served")

	r.git.update(api, func(fr *fakeRepo) { fr.head = commitID(2) })
	Pulled(r.svc, api)

	row = rowOf(t, r.list(false), "api")
	assert.Zero(t, row.Behind)
	assert.Empty(t, row.HeldWhy, "pulled since")
}

// TestAMoveDuringAReadIsReadAfterIt tells of a clone fetched while a read of the clones, which
// read it before, is still going: the next caller gets a read of its own, never that one's.
func TestAMoveDuringAReadIsReadAfterIt(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	api := r.clone("api", moduleRepo(commitID(1), daysAgo(200), daysAgo(200)))

	entered, release := make(chan struct{}), make(chan struct{})
	once := sync.OnceFunc(func() { close(entered) })

	r.git.treeHook = func(context.Context) {
		once()
		<-release
	}

	first := make(chan Page, 1)

	go func() {
		page, err := r.svc.List(context.WithoutCancel(t.Context()), false)
		assert.NoError(t, err)

		first <- page
	}()

	<-entered
	r.git.set(api, moduleRepo(commitID(2), daysAgo(0), daysAgo(0)))
	Tell(r.svc, []Moved{{Dir: api}})

	second := make(chan Page, 1)

	go func() {
		page, err := r.svc.List(context.WithoutCancel(t.Context()), false)
		assert.NoError(t, err)

		second <- page
	}()

	close(release)
	<-first
	assert.Equal(t, commitID(2), rowOf(t, <-second, "api").Commit)
	assert.Equal(t, commitID(2), rowOf(t, r.list(false), "api").Commit, "and it is the one kept")
}
