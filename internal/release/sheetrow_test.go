package release

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/event"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/repo"
)

// openSheet reads acme-org/<repoName> on GitHub as its sheet does, and hands the Refresher
// what it read.
func (r *rig) openSheet(ctx context.Context, repoName string) {
	facts, status := NewGatherer(GatherConfig{GitHub: r.github, Clock: r.clock}).repo(ctx, name(repoName))
	r.svc.queueSheet(name(repoName), Facts{Repo: facts, status: status})
}

// askedSheet reports whether a sheet asked the Refresher to land what it read, taking the
// ask.
func askedSheet(s *Service) bool {
	select {
	case <-s.wakeSheet:
		return true
	default:
		return false
	}
}

// pushToWeb has GitHub answer as it does once a commit more lands on web's main.
func (f *fakeGitHub) pushToWeb() {
	f.mu.Lock()
	defer f.mu.Unlock()

	web := f.statuses[name("web").Key()]
	web.HeadOID, web.Headline, web.HeadAt, web.Checks = "w3", "Add a banner", testNow(), ChecksPending
	f.statuses[name("web").Key()] = web
	f.compares[name("web").Key()] = Compare{Ahead: 2, Commits: []Commit{
		{OID: "w2", Headline: "Bump vite", At: testNow().Add(-time.Minute)},
		{OID: "w3", Headline: "Add a banner", At: testNow()},
	}}
}

// comparisons returns how many times GitHub was asked to compare.
func (f *fakeGitHub) comparisons() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.compared)
}

func TestASheetBringsItsRowUpToDate(t *testing.T) {
	t.Parallel()

	r := newReleaseRig(t, rigOptions{base: shownVersion})
	r.svc.checker = GitChecker{Git: gitread.New(gitread.Config{Env: func() []string { return r.env }})}
	r.svc.background = true

	status := r.github.statuses[name("sdk").Key()]
	status.HeadAt, status.Tags = testNow(), []Tag{{Name: shownVersion, Commit: r.first}}
	r.github.statuses[name("sdk").Key()] = status
	r.github.compares = map[string]Compare{name("sdk").Key(): {
		Ahead: 1, Commits: []Commit{{OID: r.second, Headline: "two.txt", At: testNow()}},
	}}

	left := []string{filepath.Join(r.clone, "a.txt"), filepath.Join(r.clone, "b.txt")}
	for _, path := range left {
		require.NoError(t, os.WriteFile(path, []byte("left\n"), 0o600))
	}

	listed, err := r.svc.Candidates(t.Context(), false)
	require.NoError(t, err)

	before := rowOf(t, listed, sdkRepo)
	require.NotNil(t, before.Clone)
	require.Equal(t, 2, before.Clone.Dirty, "the list was read with two files uncommitted")

	for _, path := range left {
		require.NoError(t, os.Remove(path))
	}

	told := r.events.Count()

	o := r.prepare(PrepareRequest{Refresh: true})
	assert.True(t, o.Ready, "%+v", o.Checks)
	require.True(t, askedSheet(r.svc), "the sheet hands on what it read")
	r.svc.landSheets(t.Context())

	served, err := r.svc.Candidates(t.Context(), false)
	require.NoError(t, err)

	after := rowOf(t, served, sdkRepo)
	require.NotNil(t, after.Clone)
	assert.Zero(t, after.Clone.Dirty, "the row says what the sheet does")
	assert.Equal(t, 1, after.Ahead)
	assert.Equal(t, before.Commits, after.Commits)
	assert.Equal(t, listed.CheckedAt, served.CheckedAt, "the list is as old as it was")
	assert.Equal(t, []event.Event{event.ReleasesUpdated{}}, r.events.All()[told:], "the window hears once, and of no read")
	assert.Equal(t, 2, r.github.calls(), "GitHub was asked by the list and the sheet alone")
	assert.Equal(t, 1, r.github.comparisons(), "and compares nothing again, since its newest commit didn't move")

	r.prepare(PrepareRequest{Bump: BumpMinor})
	assert.False(t, askedSheet(r.svc), "a choice reads nothing, so it hands nothing on")
}

func TestASheetLandsWhatGitHubSaysNow(t *testing.T) {
	t.Parallel()

	keeper := &memoryKeeper{}
	r, _ := newKeptRig(keeper)
	r.refresherOn()

	first, err := r.svc.Candidates(t.Context(), false)
	require.NoError(t, err)

	r.clock.Advance(time.Hour)
	r.github.pushToWeb()

	told := r.events.Count()

	r.openSheet(t.Context(), "web")
	assert.False(t, servedNow(r.svc).Refreshing, "the list never reads as refreshing")
	r.svc.landSheets(t.Context())

	got := servedNow(r.svc)
	web := rowOf(t, got, "acme-org/web")
	assert.Equal(t, "Add a banner", web.Headline)
	assert.Equal(t, ChecksPending, web.Checks)
	assert.Equal(t, 2, web.Ahead)
	require.NotNil(t, web.Clone)
	assert.Equal(t, "main@w3", web.Clone.Branch, "the clone is read against the new head")
	assert.Equal(t, rowOf(t, first, "acme-org/sdk"), rowOf(t, got, "acme-org/sdk"), "the rest is as it was")
	assert.Equal(t, "Add a banner", keptRow(t, keeper, "acme-org/web").Headline, "and kept for the next start")
	assert.Equal(t, "Fix retries on 502 (#45)", keptRow(t, keeper, "acme-org/sdk").Headline, "with the rest")
	assert.Equal(t, []event.Event{event.ReleasesUpdated{}}, r.events.All()[told:])

	assert.Equal(t, 2, r.github.calls(), "the status is the sheet's own")
	require.Equal(t, 2, r.github.comparisons())
	assert.Equal(t, []CompareRequest{{Repo: name("web"), Tag: "v0.9.1", Branch: "main"}}, r.github.compared[1],
		"only the comparison with the new commit is asked for, web's alone")

	r.openSheet(t.Context(), "web")
	r.svc.landSheets(t.Context())
	assert.Equal(t, 2, r.github.comparisons(), "the same commit is never compared twice")
	assert.Len(t, r.events.All()[told:], 1, "and a row that didn't change tells the window nothing")

	// web's v0.9.2 is released on that commit, and then the repository is gone.
	r.github.mu.Lock()
	released := r.github.statuses[name("web").Key()]
	released.Tags = append([]Tag{{Name: "v0.9.2", Commit: "w3"}}, released.Tags...)
	r.github.statuses[name("web").Key()] = released
	r.github.mu.Unlock()

	r.openSheet(t.Context(), "web")
	r.svc.landSheets(t.Context())
	assert.Equal(t, GroupUpToDate, rowOf(t, servedNow(r.svc), "acme-org/web").Group)

	r.github.mu.Lock()
	delete(r.github.statuses, name("web").Key())
	r.github.mu.Unlock()

	r.openSheet(t.Context(), "web")
	r.svc.landSheets(t.Context())
	assert.Equal(t, GroupCantRelease, rowOf(t, servedNow(r.svc), "acme-org/web").Group)
	assert.Equal(t, 2, r.github.comparisons())
}

// muteWeb mutes web, and has the list read the rules.
func muteWeb(t *testing.T, r *rig, rules *fakeRules) {
	t.Helper()

	rules.set(nil, []string{name("web").String()})
	r.svc.readRules(t.Context())
}

func TestASheetLeavesTheListAlone(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		// before runs before the sheet reads, and between once it has.
		before  func(t *testing.T, r *rig, rules *fakeRules)
		between func(t *testing.T, r *rig, rules *fakeRules)
		sheet   string
	}{
		"without the Refresher": {before: func(_ *testing.T, r *rig, _ *fakeRules) { r.svc.background = false }},
		"when GitHub can't be read": {
			before: func(_ *testing.T, r *rig, _ *fakeRules) { r.github.fail(errGitHubDown) },
		},
		"of a repository it doesn't list": {sheet: "other"},
		"of a muted repository": {
			before: muteWeb,
		},
		"of a repository muted meanwhile": {
			between: muteWeb,
		},
		"that went out of date": {
			between: func(_ *testing.T, r *rig, _ *fakeRules) {
				r.svc.mu.Lock()
				defer r.svc.mu.Unlock()

				r.svc.outOfDate()
			},
		},
		"when the locations can't be read": {
			between: func(_ *testing.T, r *rig, _ *fakeRules) { r.clones.FailRoots(errGitHubDown) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, rules, _ := checksRig()
			r.refresherOn()

			_, err := r.svc.Candidates(t.Context(), false)
			require.NoError(t, err)

			if tt.before != nil {
				tt.before(t, r, rules)
			}

			r.github.pushToWeb()

			rows, told := r.svc.last.Repos, r.events.Count()

			r.openSheet(t.Context(), cmp.Or(tt.sheet, "web"))

			if tt.between != nil {
				tt.between(t, r, rules)
			}

			current := r.svc.current

			r.svc.landSheets(t.Context())

			assert.Equal(t, rows, r.svc.last.Repos)
			assert.Equal(t, current, r.svc.current, "a sheet never puts the list out of date")
			assert.Equal(t, told, r.events.Count())
			assert.Equal(t, 1, r.github.comparisons(), "nothing more is asked of GitHub")
			assert.Empty(t, r.svc.sheetReads, "and nothing is left to land later")
		})
	}
}

func TestASheetGitHubCantCompareLeavesItsRow(t *testing.T) {
	t.Parallel()

	r, logs := newKeptRig(&memoryKeeper{})
	r.refresherOn()

	_, err := r.svc.Candidates(t.Context(), false)
	require.NoError(t, err)

	r.github.pushToWeb()
	r.openSheet(t.Context(), "web")

	r.svc.github = failingCompare{fakeGitHub: r.github}
	r.svc.landSheets(t.Context())

	assert.Equal(t, 1, rowOf(t, servedNow(r.svc), "acme-org/web").Ahead)
	assert.Contains(t, logs.String(), errGitHubDown.Error())

	_, err = r.svc.Candidates(t.Context(), false)
	require.NoError(t, err)
	assert.Equal(t, 2, r.github.calls(), "the list is still current")
}

// failingCompare is a GitHub that answers every read but a comparison.
type failingCompare struct {
	*fakeGitHub
}

func (failingCompare) ReleaseCompare(context.Context, []CompareRequest, func(int)) (map[string]Compare, error) {
	return nil, errGitHubDown
}

func TestASheetReadDuringARefreshLandsOverIt(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r, held := newHeldRig(t)
		r.refresherOn()

		refreshed := readAgain(t, r, held)

		// GitHub answered the refresh before the push the sheet sees.
		r.github.pushToWeb()
		r.openSheet(t.Context(), "web")

		landed := make(chan struct{})

		go func() {
			defer close(landed)

			r.svc.landSheets(t.Context())
		}()

		synctest.Wait()
		close(held.hold)
		<-refreshed
		<-landed

		assert.Equal(t, "Add a banner", rowOf(t, servedNow(r.svc), "acme-org/web").Headline)
	})
}

func TestANewerReadOfTheRepositoryDropsTheSheets(t *testing.T) {
	t.Parallel()

	for name, read := range map[string]func(t *testing.T, r *rig){
		"a refresh": func(t *testing.T, r *rig) {
			t.Helper()

			_, err := r.svc.Candidates(t.Context(), true)
			require.NoError(t, err)
		},
		"a round of the checks' follow": func(t *testing.T, r *rig) {
			t.Helper()
			r.clock.Advance(FollowChecksInterval)
			require.NoError(t, r.svc.followChecks(t.Context()))
		},
		"a release's patch": func(t *testing.T, r *rig) {
			t.Helper()
			r.svc.queuePatch(repo.Name{Owner: "acme-org", Repo: "web"})
			r.patchBehind(t.Context(), t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, _, _ := checksRig()
			r.refresherOn()

			_, err := r.svc.Candidates(t.Context(), false)
			require.NoError(t, err)

			// The sheet reads web, and then a commit lands, which the later read sees.
			r.openSheet(t.Context(), "web")
			r.openSheet(t.Context(), "sdk")
			r.github.pushToWeb()
			read(t, r)

			assert.NotContains(t, r.svc.sheetReads, "acme-org/web", "the sheet's answer is the older one")

			r.svc.landSheets(t.Context())
			assert.Equal(t, "Add a banner", rowOf(t, servedNow(r.svc), "acme-org/web").Headline)
		})
	}
}

func TestTheRefresherLandsASheet(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := newRig()
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})

		go func() {
			defer close(done)

			NewRefresher(r.svc).Run(ctx)
		}()

		synctest.Wait()

		_, err := r.svc.Candidates(t.Context(), false)
		require.NoError(t, err)

		r.github.pushToWeb()
		r.openSheet(t.Context(), "web")
		synctest.Wait()

		assert.Equal(t, 2, rowOf(t, servedNow(r.svc), "acme-org/web").Ahead)

		stop()
		<-done

		r.openSheet(t.Context(), "web")
		assert.Empty(t, r.svc.sheetReads, "once it stops, a sheet hands nothing on")
	})
}

func TestASheetCutShortLandsNothing(t *testing.T) {
	t.Parallel()

	r := newRig()
	r.refresherOn()

	_, err := r.svc.Candidates(t.Context(), false)
	require.NoError(t, err)

	r.github.pushToWeb()
	r.openSheet(t.Context(), "web")

	ctx, stop := context.WithCancel(t.Context())
	r.svc.checker = checkerFunc(func() { stop() })
	r.svc.landSheets(ctx)

	assert.Equal(t, 1, rowOf(t, servedNow(r.svc), "acme-org/web").Ahead, "a clone read as the app quits says nothing")

	// Another read of the list is under way as the app quits.
	require.NoError(t, r.svc.startReading(t.Context()))

	r.openSheet(t.Context(), "web")
	r.svc.landSheets(ctx)
	assert.Len(t, r.svc.sheetReads, 1, "a sheet waiting for it stops waiting, and lands nothing")
}

// checkerFunc is a Checker that calls itself, and finds every clone unreadable.
type checkerFunc func()

func (f checkerFunc) CloneState(context.Context, string, string, string, []Tag) CloneState {
	f()

	return CloneState{Unreadable: true, LocalOnly: []string{}}
}
