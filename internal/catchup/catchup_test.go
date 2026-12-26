package catchup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// The tests' clones: two of sdk, one of web, and one whose origin isn't on GitHub.
const (
	sdkDir   = "/projects/sdk"
	sdkTwo   = "/work/sdk"
	webDir   = "/projects/web"
	otherDir = "/projects/other"

	mainBranch = "main"
)

var errFake = errors.New("fake: failed")

// named is a repository of the tests' owner.
func named(name string) repo.Name {
	return repo.Name{Owner: "acme-org", Repo: name}
}

// fake is everything a Service reaches: the clones and their origins, their copies of
// origin's branches (tracking, by folder and branch), what GitHub says of the branches, and
// a fetcher and a puller that record what they are asked. It is safe for concurrent use.
type fake struct {
	mu       sync.Mutex
	dirs     []string
	dirsErr  error
	tracking map[string]string
	heads    map[string]Heads
	headsErr error
	asked    [][]Ask
	stored   string
	pullOn   bool
	pullErr  error

	fetched  []string
	fetchErr map[string]error
	fetching func()
	pulled   []string
	refused  map[string]error
	told     [][]Result
}

// newFake returns a fake with the tests' clones, whose pulls are on.
func newFake() *fake {
	return &fake{
		dirs: []string{sdkDir, webDir, sdkTwo, otherDir}, tracking: map[string]string{}, heads: map[string]Heads{},
		pullOn: true, fetchErr: map[string]error{}, refused: map[string]error{},
	}
}

func (f *fake) CloneDirs(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.dirs), f.dirsErr
}

func (f *fake) Origin(_ context.Context, dir string) (repo.Name, bool, error) {
	switch dir {
	case sdkDir:
		return named("sdk"), true, nil
	case sdkTwo:
		return repo.Name{Owner: "Acme-Org", Repo: "SDK"}, true, nil
	case webDir:
		return named("web"), true, nil
	default:
		return repo.Name{}, false, nil
	}
}

func (f *fake) DefaultBranch(context.Context, repo.Name) (string, error) { return f.stored, nil }

func (f *fake) OriginHead(context.Context, string) (string, error) { return "", nil }

func (f *fake) TrackingCommit(_ context.Context, dir, branch string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.tracking[dir+" "+branch], nil
}

func (f *fake) Fetch(_ context.Context, dir, branch string) error {
	f.mu.Lock()
	hook := f.fetching
	f.mu.Unlock()

	if hook != nil {
		hook()
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.fetched = append(f.fetched, dir+" "+branch)

	return f.fetchErr[dir]
}

func (f *fake) Pull(_ context.Context, dir, branch string, number int) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pulled = append(f.pulled, fmt.Sprintf("%s %s #%d", dir, branch, number))

	return f.refused[dir]
}

func (f *fake) PullAfterMerge(context.Context) (bool, error) { return f.pullOn, f.pullErr }

func (f *fake) BranchHeads(_ context.Context, asks []Ask) (map[string]Heads, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.asked = append(f.asked, asks)

	return f.heads, f.headsErr
}

func (f *fake) CaughtUp(results []Result) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.told = append(f.told, results)
}

// service is a Service over f alone.
func (f *fake) service() *Service {
	return NewService(Config{
		Clones: f, Origins: f, Git: f, Fetcher: f, Branches: f, Puller: f, Switch: f, GitHub: f, Listener: f,
	})
}

// taken returns what was pulled, fetched, and told since the last call, and forgets it.
func (f *fake) taken() (pulled, fetched []string, told [][]Result) {
	f.mu.Lock()
	defer f.mu.Unlock()

	pulled, fetched, told = f.pulled, f.fetched, f.told
	f.pulled, f.fetched, f.told = nil, nil, nil

	return pulled, fetched, told
}

// running runs test in a bubble with f's Service running in it.
func running(t *testing.T, f *fake, test func(t *testing.T, s *Service)) {
	t.Helper()

	synctest.Test(t, func(t *testing.T) {
		s := f.service()
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan struct{})

		go func() {
			defer close(ended)

			s.Run(ctx)
		}()

		test(t, s)
		cancel()
		<-ended
	})
}

// pass lets d go by, and everything due in it be done.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestAMergePullsEveryCloneOfItsRepository(t *testing.T) {
	t.Parallel()

	f := newFake()
	running(t, f, func(t *testing.T, s *Service) {
		s.Merged([]Merge{{Repo: named("sdk"), Number: 146, Base: mainBranch}})
		synctest.Wait()

		pulled, _, _ := f.taken()
		assert.Empty(t, pulled, "not before merges made one after another have had time to come")

		pass(Settle)

		pulled, fetched, told := f.taken()
		assert.Equal(t, []string{sdkDir + " main #146", sdkTwo + " main #146"}, pulled)
		assert.Empty(t, fetched, "a pull fetches origin's branch itself")
		assert.Equal(t, [][]Result{{{Dir: sdkDir}, {Dir: sdkTwo}}}, told)

		// The read that finds merged what the user just merged brings nothing up to date again.
		s.Merged([]Merge{{Repo: named("sdk"), Number: 146, Base: mainBranch}, {Number: 1}})
		pass(time.Minute)

		pulled, fetched, _ = f.taken()
		assert.Empty(t, append(pulled, fetched...))

		s.Merged([]Merge{{Repo: named("sdk"), Number: 147, Base: mainBranch}, {Repo: named("sdk"), Number: 148, Base: mainBranch}})
		pass(Settle)

		pulled, _, _ = f.taken()
		assert.Equal(t, []string{sdkDir + " main #148", sdkTwo + " main #148"}, pulled, "merges into one branch share a pull")

		pass(Recent)
		s.Merged([]Merge{{Repo: named("sdk"), Number: 146, Base: mainBranch}})
		pass(Settle)

		pulled, _, _ = f.taken()
		assert.Len(t, pulled, 2, "an old merge is remembered no more")
	})
}

func TestACloneThatIsntPulledIsFetched(t *testing.T) {
	t.Parallel()

	f := newFake()
	f.refused[sdkDir] = uierr.New("The clone has uncommitted changes.", errFake)
	f.refused[sdkTwo] = fmt.Errorf("%w: feature", ErrElsewhere)

	running(t, f, func(t *testing.T, s *Service) {
		s.Merged([]Merge{{Repo: named("sdk"), Number: 1, Base: mainBranch}})
		pass(Settle)

		_, fetched, told := f.taken()
		assert.Equal(t, []string{sdkDir + " main", sdkTwo + " main"}, fetched)
		assert.Equal(t, [][]Result{{{Dir: sdkDir, Held: "The clone has uncommitted changes."}, {Dir: sdkTwo}}}, told,
			"one on another branch has nothing to say")

		pass(time.Hour)

		pulled, _, _ := f.taken()
		assert.Empty(t, pulled, "a clone held back isn't tried again: the row offers the pull")
	})
}

func TestWithPullingOffAMergeOnlyFetches(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func(f *fake){
		"off":        func(f *fake) { f.pullOn = false },
		"unreadable": func(f *fake) { f.pullErr = errFake },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFake()
			change(f)
			running(t, f, func(t *testing.T, s *Service) {
				s.Merged([]Merge{{Repo: named("web"), Number: 1, Base: "develop"}})
				pass(Settle)

				pulled, fetched, _ := f.taken()
				assert.Empty(t, pulled)
				assert.Equal(t, []string{webDir + " develop"}, fetched)
			})
		})
	}
}

func TestAMergeIntoAnUnknownBranchTakesTheDefaultOne(t *testing.T) {
	t.Parallel()

	f := newFake()
	f.pullOn = false
	f.tracking[webDir+" master"] = "a"

	running(t, f, func(t *testing.T, s *Service) {
		s.Merged([]Merge{{Repo: named("web"), Number: 1}, {Repo: named("sdk"), Number: 1}})
		pass(Settle)

		_, fetched, told := f.taken()
		assert.Equal(t, []string{webDir + " master"}, fetched, "the one the clone has, with none stored")

		problems := []string{}

		for _, results := range told {
			for _, r := range results {
				problems = append(problems, r.Problem)
			}
		}

		assert.Contains(t, problems, "Couldn't tell which branch of this clone to fetch: no default branch is known for "+
			"acme-org/sdk.")
	})

	f = newFake()
	f.pullOn, f.stored = false, "trunk"

	running(t, f, func(t *testing.T, s *Service) {
		s.Merged([]Merge{{Repo: named("web"), Number: 1}})
		pass(Settle)

		_, fetched, _ := f.taken()
		assert.Equal(t, []string{webDir + " trunk"}, fetched)
	})
}

func TestAFetchThatFailedIsTriedAgainInThatCloneAlone(t *testing.T) {
	t.Parallel()

	f := newFake()
	f.pullOn = false
	f.fetchErr[sdkTwo] = uierr.New("Couldn't fetch origin/main: the network is down.", errFake)

	running(t, f, func(t *testing.T, s *Service) {
		s.Merged([]Merge{{Repo: named("sdk"), Number: 1, Base: mainBranch}})
		pass(Settle)

		_, fetched, told := f.taken()
		assert.Equal(t, []string{sdkDir + " main", sdkTwo + " main"}, fetched)
		assert.Equal(t, "Couldn't fetch origin/main: the network is down.", told[0][1].Problem)

		for _, wait := range retryAfter() {
			pass(wait - time.Millisecond)

			_, fetched, _ = f.taken()
			assert.Empty(t, fetched)
			pass(time.Millisecond)

			_, fetched, _ = f.taken()
			assert.Equal(t, []string{sdkTwo + " main"}, fetched)
		}

		pass(24 * time.Hour)

		_, fetched, _ = f.taken()
		assert.Empty(t, fetched, "then it waits for the user, or the next merge")

		f.mu.Lock()
		f.dirsErr = errFake
		f.mu.Unlock()

		s.Merged([]Merge{{Repo: named("sdk"), Number: 2, Base: mainBranch}})
		pass(Settle)

		_, fetched, told = f.taken()
		assert.Empty(t, fetched, "clones that can't be listed are brought up to date by nothing")
		assert.Empty(t, told)
	})
}

func TestCatchUpFetchesOnlyTheClonesThatAreBehind(t *testing.T) {
	t.Parallel()

	f := newFake()
	f.heads = map[string]Heads{
		named("sdk").Key(): {Default: mainBranch, DefaultOID: "new"},
		named("web").Key(): {Default: mainBranch, DefaultOID: "new", BranchOID: "dev2"},
	}
	f.tracking = map[string]string{
		sdkDir + " main": "new", sdkTwo + " main": "old", webDir + " main": "new", webDir + " develop": "dev1",
	}

	counts := []string{}
	problems, err := f.service().CatchUp(t.Context(), []Clone{
		{Dir: sdkDir, Repo: named("sdk")},
		{Dir: sdkTwo, Repo: named("sdk")},
		{Dir: webDir, Repo: named("web"), Base: "develop"},
		{Dir: "/projects/gone", Repo: named("gone")},
	}, func(done, total int) { counts = append(counts, fmt.Sprintf("%d/%d", done, total)) })
	require.NoError(t, err)

	pulled, fetched, _ := f.taken()
	slices.Sort(fetched)
	assert.Equal(t, []string{webDir + " develop", sdkTwo + " main"}, fetched, "the base branch beside the default one")
	assert.Empty(t, pulled, "a read's look never pulls")
	assert.Equal(t, []string{"0/2", "1/2", "2/2"}, counts)
	assert.Len(t, f.asked, 1, "GitHub is asked once, for them all")
	assert.Equal(t, map[string]string{
		"/projects/gone": "GitHub couldn't find acme-org/gone, or won't show it to this account, so this clone wasn't " +
			"checked for newer commits.",
	}, problems)
}

func TestCatchUpSaysWhatItCouldntDo(t *testing.T) {
	t.Parallel()

	f := newFake()
	f.headsErr = errFake

	_, err := f.service().CatchUp(t.Context(), []Clone{{Dir: sdkDir, Repo: named("sdk")}}, nil)
	require.ErrorIs(t, err, errFake)

	_, fetched, _ := f.taken()
	assert.Empty(t, fetched, "GitHub that can't be asked fetches nothing")

	_, err = NewService(Config{}).CatchUp(t.Context(), nil, nil)
	require.ErrorIs(t, err, errNoGitHub)

	f.headsErr = nil
	f.heads = map[string]Heads{named("sdk").Key(): {Default: mainBranch, DefaultOID: "new"}}
	f.fetchErr[sdkDir] = uierr.New("Couldn't fetch origin/main: no route.", errFake)

	problems, err := f.service().CatchUp(t.Context(), []Clone{{Dir: sdkDir, Repo: named("sdk")}}, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{sdkDir: "Couldn't fetch origin/main: no route."}, problems)

	// Time runs out as the first fetches: each clone left says so, and is fetched no more.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	clones := make([]Clone, 0, 3*fetchParallel)
	for i := range 3 * fetchParallel {
		clones = append(clones, Clone{Dir: fmt.Sprintf("/projects/sdk-%d", i), Repo: named("sdk")})
	}

	f.taken()
	f.fetching = cancel

	problems, err = f.service().CatchUp(ctx, clones, nil)
	require.NoError(t, err)

	_, fetched, _ = f.taken()
	assert.LessOrEqual(t, len(fetched), fetchParallel)
	assert.Len(t, problems, len(clones)-len(fetched))

	for _, why := range problems {
		assert.Equal(t, outOfTime, why)
	}
}
