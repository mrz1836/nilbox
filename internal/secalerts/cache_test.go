package secalerts

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/secalerts/internal/queries"
	"github.com/mrz1836/nilbox/internal/securityprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
)

// The view built once per change (cache.go): every read takes the view as last built while
// nothing it was built from changed, each change of it builds it again, a snooze ending or a
// merge waiting a day builds it again on its own, and no read after a write ever takes a
// view a read before it was building.

// netCard is the card of netGHSA's alerts: golang.org/x/net's, a package of Go's.
const netCard = "dependabot:go/" + netPackage

// relatedItem is the inbox's item of Dependabot's pull request #12, which cacheRig's alert
// names.
const relatedItem = 5

// cacheWorktree is the task worktree of the fixes the cache's tests launch.
const cacheWorktree = "/work/example-repo/.worktrees/sec-net"

// cacheRig is a rig whose sweep stored one open alert on example-repo, of netGHSA, with
// Dependabot's pull request #12 open.
func cacheRig(t *testing.T) *rig {
	t.Helper()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(12, "OPEN", ""))))
	r.sweep(t)

	return r
}

// builds is how many times s built its view.
func builds(s *Service) int64 {
	return s.views.builds.Load()
}

// netPull is the inbox's item holding Dependabot's pull request #12 on example-repo.
func netPull() InboxPull {
	return inboxPull(relatedItem, 12, "Bump golang.org/x/net from 0.30.0 to 0.31.0", "dependabot/go_modules/net")
}

// setRoutine has Autopilot do on on the item id.
func (f *fakeRoutines) setRoutine(id int64, on RoutineOn) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.on[id] = on
}

func TestEveryReadTakesTheViewAsLastBuiltWhileNothingChanged(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)
	view := r.cards(t)
	n := builds(r.svc)

	r.cards(t)
	r.status(t)
	r.svc.tell(t.Context(), tally{})

	read, err := r.svc.CardsIfChanged(t.Context(), view.Version)
	require.NoError(t, err)
	assert.Nil(t, read.View)

	shell, err := r.svc.Cards(t.Context())
	require.NoError(t, err)
	assert.Equal(t, view, shell)
	assert.Equal(t, n, builds(r.svc), "the cards, the status, the tally, and the window's read build nothing")
}

func TestEachChangeOfWhatTheViewIsBuiltFromBuildsItAgain(t *testing.T) {
	t.Parallel()

	exec := func(query string, args ...any) func(*testing.T, *rig) {
		return func(t *testing.T, r *rig) { testutil.Exec(t, r.svc.db, query, args...) }
	}

	tests := []struct {
		name     string
		prepare  func(*testing.T, *rig)
		change   func(*testing.T, *rig)
		rebuilds bool
	}{
		{name: "an alert GitHub changed", change: exec(`UPDATE security_alerts SET severity = 'critical'`), rebuilds: true},
		{name: "an alert only seen again", change: exec(`UPDATE security_alerts SET last_seen_at = ?`, start.Add(time.Hour))},
		{
			name: "what a read learned of a list", rebuilds: true,
			change: exec(`UPDATE security_repo_caps SET read = 'failed', problem = 'GitHub erred' WHERE list = 'dependabot'`),
		},
		{
			name:   "a list only read again",
			change: exec(`UPDATE security_repo_caps SET read_at = ?, checked_at = ?, etag = 'W/"again"'`, start, start),
		},
		{
			name: "the settings", rebuilds: true,
			change: func(_ *testing.T, r *rig) {
				r.settings.change(func(c *securityprefs.Config) { c.GenericSecrets = false })
			},
		},
		{
			name: "the triage", rebuilds: true,
			change: exec(`INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, alerts, updated_at)
				VALUES ('card', ?, NULL, ?, '[]', ?)`, netCard, start, start),
		},
		{
			name: "the pinned repositories", rebuilds: true,
			change: func(_ *testing.T, r *rig) {
				r.repos.set([]repo.Name{exampleRepo()}, reporules.Rules{Pinned: []string{exampleRepo().String()}})
			},
		},
		{
			name: "the order", rebuilds: true,
			change: func(t *testing.T, r *rig) {
				require.NoError(t, r.svc.prefs.Set(t.Context(), KeySortOrder, string(SortRecent)))
			},
		},
		{
			name: "the lens", rebuilds: true,
			change: func(t *testing.T, r *rig) {
				require.NoError(t, r.svc.prefs.Set(t.Context(), KeyLens, string(LensRepo)))
			},
		},
		{
			name: "a fix launched", rebuilds: true,
			change: func(t *testing.T, r *rig) {
				r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch})
			},
		},
		{
			name: "a merge recorded", rebuilds: true,
			change: exec(`INSERT INTO security_merges (repo_owner, repo_name, number, merged_at, seen_at, pull, cards)
				VALUES ('acme-org', 'example-repo', 12, ?, ?, '{}', ?)`, start, start, `["`+netCard+`"]`),
		},
		{
			name: "a pull request in the inbox on a repository read", rebuilds: true,
			change: func(_ *testing.T, r *rig) {
				r.items.set(inboxPull(9, 30, "Tidy the README", "tidy"))
			},
		},
		{
			name: "a pull request in the inbox elsewhere",
			change: func(_ *testing.T, r *rig) {
				r.items.set(InboxPull{ItemID: 9, Repo: name("octo-org", "elsewhere"), Number: 1, Title: "Tidy the README"})
			},
		},
		{
			name: "a session in a fix's task worktree", rebuilds: true,
			prepare: func(t *testing.T, r *rig) {
				r.seedFix(t, fixSeed{
					kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: cacheWorktree,
				})
			},
			change: func(_ *testing.T, r *rig) {
				r.live.set(AgentSession{ID: "fix", Agent: agent.Claude, Repo: exampleRepo(), Dir: cacheWorktree, Active: true})
			},
		},
		{
			name: "a session on a related pull request", rebuilds: true,
			prepare: func(_ *testing.T, r *rig) { r.items.set(netPull()) },
			change: func(_ *testing.T, r *rig) {
				r.live.set(AgentSession{ID: "on", Agent: agent.Claude, ItemID: relatedItem, Repo: exampleRepo(), Active: true})
			},
		},
		{
			name:    "a session on anything else",
			prepare: func(_ *testing.T, r *rig) { r.items.set(netPull()) },
			change: func(_ *testing.T, r *rig) {
				r.live.set(AgentSession{ID: "else", Agent: agent.Codex, ItemID: 99, Repo: name("octo-org", "elsewhere"), Active: true})
			},
		},
		{
			name: "a routine on a related pull request", rebuilds: true,
			prepare: func(_ *testing.T, r *rig) { r.items.set(netPull()) },
			change: func(_ *testing.T, r *rig) {
				r.routines.setRoutine(relatedItem, RoutineOn{RoutineID: 1, Routine: "Merge when green", Next: "Merge"})
			},
		},
		{
			name:    "a routine on anything else",
			prepare: func(_ *testing.T, r *rig) { r.items.set(netPull()) },
			change: func(_ *testing.T, r *rig) {
				r.routines.setRoutine(99, RoutineOn{RoutineID: 1, Routine: "Merge when green", Next: "Merge"})
			},
		},
		{
			name: "where a clone is", rebuilds: true,
			change: func(_ *testing.T, r *rig) {
				r.svc.keepDirs(map[string]CloneDir{exampleRepo().Key(): {Path: "/work/example-repo", Display: "~/work"}})
			},
		},
		{
			name:   "the clones listed again as they were",
			change: func(_ *testing.T, r *rig) { r.svc.keepDirs(nil) },
		},
		{
			name: "the clones' Go requirements read again", rebuilds: true,
			change: func(_ *testing.T, r *rig) { r.svc.keepRadius(&GoClones{Clones: []GoClone{}, ReadAt: start}) },
		},
		{
			name: "a source standing in", rebuilds: true,
			change: func(t *testing.T, r *rig) {
				require.NoError(t, StandIn(t.Context(), r.svc, &Source{Pool: testutil.DB(t), GitHub: r.gitHub, Repos: r.repos}))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := cacheRig(t)
			if tt.prepare != nil {
				tt.prepare(t, r)
			}

			before := r.cards(t)
			n := builds(r.svc)

			tt.change(t, r)

			after := r.cards(t)
			if !tt.rebuilds {
				assert.Equal(t, n, builds(r.svc), "nothing it was built from changed")
				assert.Equal(t, before, after)

				return
			}

			assert.Greater(t, builds(r.svc), n, "built again")
		})
	}
}

func TestAViewBuiltAgainShowsTheChange(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)
	r.seedFix(t, fixSeed{kind: KindDependabot, group: netGHSA, repo: exampleRepo(), branch: fixBranch, worktree: cacheWorktree})
	r.items.set(netPull())
	assert.Equal(t, RowDependabotOpen, rowOf(t, r.cards(t), netCard, exampleRepo()).State)

	r.routines.setRoutine(relatedItem, RoutineOn{RoutineID: 1, Routine: "Merge when green", Next: "Merge"})
	assert.Equal(t, RowRoutine, rowOf(t, r.cards(t), netCard, exampleRepo()).State, "Autopilot on the related pull request")

	r.live.set(AgentSession{ID: "on", Agent: agent.Claude, ItemID: relatedItem, Repo: exampleRepo(), Active: true})
	assert.Equal(t, RowSession, rowOf(t, r.cards(t), netCard, exampleRepo()).State, "a session on it")

	r.live.set(AgentSession{ID: "fix", Agent: agent.Claude, Repo: exampleRepo(), Dir: cacheWorktree, Active: true})
	assert.Equal(t, RowFixing, rowOf(t, r.cards(t), netCard, exampleRepo()).State, "the fix's session at work")
}

func TestASnoozeEndingBuildsTheViewAgainOnItsOwn(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)

	view, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: netCard}}, 1)
	require.NoError(t, err)
	require.Len(t, view.Snoozed, 1)

	n := builds(r.svc)

	r.clock.Advance(24*time.Hour - time.Second)
	assert.Len(t, r.cards(t).Snoozed, 1, "a second before it ends")
	assert.Equal(t, n, builds(r.svc), "the view as built holds until then")

	r.clock.Advance(time.Second)
	assert.Equal(t, []string{netCard}, keysOf(r.cards(t).Open), "back once it ends")
	assert.Equal(t, n+1, builds(r.svc))
}

func TestAMergeWaitingADayBuildsTheViewAgainOnItsOwn(t *testing.T) {
	t.Parallel()

	r := newRig(t, exampleRepo())
	r.gh.setGQL(exampleRepo(), listedWith(true, 1, false,
		depAlertWith(1, netGHSA, "HIGH", netPackage, "RUNTIME", dependabotPull(12, "MERGED", "2026-11-28T08:00:00Z"))))
	r.sweep(t)

	row := rowOf(t, r.cards(t), netCard, exampleRepo())
	require.Equal(t, RowWaiting, row.State)
	require.False(t, row.StillWaiting)

	n := builds(r.svc)

	r.clock.Advance(23*time.Hour - time.Second) // a second short of a day since the merge
	assert.False(t, rowOf(t, r.cards(t), netCard, exampleRepo()).StillWaiting)
	assert.Equal(t, n, builds(r.svc), "the view as built holds until the day is up")

	r.clock.Advance(time.Second)
	assert.True(t, rowOf(t, r.cards(t), netCard, exampleRepo()).StillWaiting, "a day on, still waiting")
	assert.Equal(t, n+1, builds(r.svc))
}

func TestWhatTheViewRelatedIsRememberedOnEveryRead(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)
	r.cards(t)

	k := keyOfPull(exampleRepo(), 12)

	r.svc.mu.Lock()
	_, related := r.svc.related[k]
	r.svc.related = map[pullKey]relatedPull{}
	r.svc.mu.Unlock()

	require.True(t, related, "the view relates Dependabot's pull request")

	n := builds(r.svc)
	r.cards(t)
	assert.Equal(t, n, builds(r.svc), "a read of the view as built")

	r.svc.mu.Lock()
	got, ok := r.svc.related[k]
	r.svc.mu.Unlock()

	require.True(t, ok, "remembered again")
	assert.True(t, got.cards[netCard])
	assert.WithinDuration(t, time.Now(), got.seen, time.Minute, "as just seen, on the real clock")
}

func TestTheVersionNamesWhatTheViewHolds(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)
	view := r.cards(t)
	assert.Regexp(t, `^[0-9a-f]{16}$`, view.Version)

	r.svc.views.reset()
	n := builds(r.svc)
	again := r.cards(t)
	require.Equal(t, n+1, builds(r.svc), "built again")
	assert.Equal(t, view.Version, again.Version, "the same view, the same version")

	r.items.set(inboxPull(9, 30, "Tidy the README", "tidy"))
	assert.Equal(t, view.Version, r.cards(t).Version, "a change that shows nothing keeps it")
	assert.Equal(t, n+2, builds(r.svc))

	r.restart()
	assert.Equal(t, view.Version, r.cards(t).Version, "and so does a Service started again")

	snoozed, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: netCard}}, 1)
	require.NoError(t, err)
	assert.NotEqual(t, view.Version, snoozed.Version, "another view, another version")

	sorted, err := r.svc.SetSortOrder(t.Context(), SortRepo)
	require.NoError(t, err)
	assert.NotEqual(t, snoozed.Version, sorted.Version, "the order is part of it")

	byRepo, err := r.svc.SetLens(t.Context(), LensRepo)
	require.NoError(t, err)
	assert.NotEqual(t, sorted.Version, byRepo.Version, "and so is the lens")
}

func TestCardsIfChangedSendsTheViewOnlyWhenItChanged(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)

	first, err := r.svc.CardsIfChanged(t.Context(), "")
	require.NoError(t, err)
	require.NotNil(t, first.View, "a window holding none is sent the view")
	assert.Equal(t, first.View.Version, first.Version)
	assert.Equal(t, r.cards(t), *first.View)

	same, err := r.svc.CardsIfChanged(t.Context(), first.Version)
	require.NoError(t, err)
	assert.Equal(t, CardsRead{Version: first.Version}, same, "unchanged: the version alone")

	_, err = r.svc.Dismiss(t.Context(), []Target{{Of: TargetCard, Key: netCard}})
	require.NoError(t, err)

	changed, err := r.svc.CardsIfChanged(t.Context(), first.Version)
	require.NoError(t, err)
	require.NotNil(t, changed.View, "changed: the view")
	assert.NotEqual(t, first.Version, changed.Version)
	assert.Equal(t, changed.View.Version, changed.Version)
	assert.Len(t, changed.View.Dismissed, 1)

	r.settings.change(func(c *securityprefs.Config) { c.Enabled = false })

	off, err := r.svc.CardsIfChanged(t.Context(), changed.Version)
	require.NoError(t, err)
	require.NotNil(t, off.View, "switched off: the empty view")
	assert.False(t, off.View.Enabled)
}

func TestRelatedIsBuiltOncePerChangeUntilItsDayOfJustFixedEnds(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)
	r.items.set(netPull())

	chips := func() []Chip {
		t.Helper()

		related, err := r.svc.Related(t.Context())
		require.NoError(t, err)

		if len(related.Pulls) == 0 {
			return nil
		}

		return related.Pulls[0].Chips
	}

	require.Len(t, chips(), 1)
	n := r.svc.chips.builds.Load()

	chips()
	assert.Equal(t, n, r.svc.chips.builds.Load(), "nothing changed: the chips as built")

	r.gh.setGQL(exampleRepo(), listedWith(true, 0, false))
	r.sweep(t) // GitHub closed the alert
	require.Len(t, chips(), 1)
	assert.True(t, chips()[0].Fixed, "just fixed")
	assert.Equal(t, n+1, r.svc.chips.builds.Load(), "built again once, for the alert closed")

	r.clock.Advance(JustFixed)
	assert.Len(t, chips(), 1, "just fixed for a whole day")
	assert.Equal(t, n+1, r.svc.chips.builds.Load())

	r.clock.Advance(time.Second)
	assert.Empty(t, chips(), "its day is up")
	assert.Equal(t, n+2, r.svc.chips.builds.Load())
}

func TestTheDecodedAlertsAreShared(t *testing.T) {
	t.Parallel()

	r := cacheRig(t)
	r.cards(t)

	rows, err := r.svc.q.ListShownAlerts(t.Context())
	require.NoError(t, err)

	viewed, err := r.svc.decodeOpen(rows, rowsKey(rows))
	require.NoError(t, err)

	held, err := r.svc.shownAlerts(t.Context(), securityprefs.Config{GenericSecrets: true})
	require.NoError(t, err)
	require.Len(t, held, 1)
	assert.Same(t, &viewed[0], &held[0], "the triage, the sweep, and the chips take the view's decode of the same rows")
	assert.Equal(t, exampleRepo().Key(), held[0].keys.repo, "its keys worked out once")
	assert.Equal(t, netCard, held[0].keys.card)
}

func TestACanceledReadStopsPlacingTheCards(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, _, err := placeCards(ctx, []shownAlert{netAlert(1)}, placing{
		caps: map[capKey]capRow{}, triage: map[triageKey]triageRow{}, now: rowNow, facts: noFacts(rowNow),
	})
	require.ErrorIs(t, err, context.Canceled)
}

// bubbleAlert is a Dependabot alert of netGHSA, as memGitHub lists it.
func bubbleAlert() github.DependabotAlert {
	return github.DependabotAlert{
		Number: 1, GHSA: netGHSA, CVEs: []string{}, Summary: "A flaw in golang.org/x/net", Severity: "HIGH",
		Package: netPackage, Ecosystem: "GO", VulnerableRange: "< 0.31.0", PatchedVersion: "0.31.0",
	}
}

// holdNextBuild has the next build of s's view hold, once it built the view and before the
// view is kept, until release is closed, saying so on built; every build after it goes on
// at once. Call it while none runs.
func holdNextBuild(s *Service) (built, release chan struct{}) {
	built, release = make(chan struct{}), make(chan struct{})

	var held atomic.Bool

	s.views.finished = func() {
		if held.CompareAndSwap(false, true) {
			close(built)

			<-release
		}
	}

	return built, release
}

// cardsRead is what one read of the cards returned.
type cardsRead struct {
	view View
	err  error
}

// cardsLater reads the cards of s with ctx in the background, returning where they arrive.
func cardsLater(ctx context.Context, s *Service) <-chan cardsRead {
	out := make(chan cardsRead, 1)

	go func() {
		v, err := s.Cards(ctx)
		out <- cardsRead{view: v, err: err}
	}()

	return out
}

// arrived is the view a read returned, which must have read.
func arrived(t *testing.T, read <-chan cardsRead) View {
	t.Helper()

	got := <-read
	require.NoError(t, got.err)

	return got.view
}

// sweptBubbleRig is a bubbleRig whose sweep stored bubbleAlert, holding no view built.
func sweptBubbleRig(t *testing.T) *bubbleRig {
	t.Helper()

	r := newBubbleRig(t, exampleRepo())
	r.gh.setAlerts(bubbleAlert())

	_, err := r.svc.CheckNow(t.Context())
	require.NoError(t, err)

	r.svc.views.reset()

	return r
}

// The tests that hold a build run in a synctest bubble, where synctest.Wait returns once
// every goroutine in it is blocked: once a read has joined the build in flight, and once a
// build let go has ended, so no pause has to stand in for either.

func TestATriageNeverTakesAViewAReadBeforeItWasBuilding(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := sweptBubbleRig(t)
		built, release := holdNextBuild(r.svc)
		before := cardsLater(t.Context(), r.svc)

		<-built // from what it read before the triage

		after, err := r.svc.Snooze(t.Context(), []Target{{Of: TargetCard, Key: netCard}}, 1)
		require.NoError(t, err)
		assert.Empty(t, after.Open, "the triage's view is built from what it wrote")
		assert.Equal(t, []string{netCard}, keysOf(after.Snoozed))

		close(release)
		assert.Equal(t, []string{netCard}, keysOf(arrived(t, before).Open), "the read begun before it shows what it read")

		n := builds(r.svc)
		view, err := r.svc.Cards(t.Context())
		require.NoError(t, err)
		assert.Equal(t, after, view, "the view kept is the newer, though the older ended last")
		assert.Equal(t, n, builds(r.svc))
	})
}

func TestAnOrderKeptNeverTakesAViewAReadBeforeItWasBuilding(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := sweptBubbleRig(t)
		built, release := holdNextBuild(r.svc)
		before := cardsLater(t.Context(), r.svc)

		<-built

		after, err := r.svc.SetSortOrder(t.Context(), SortRecent)
		require.NoError(t, err)
		assert.Equal(t, SortRecent, after.Order)

		close(release)
		assert.Equal(t, SortLevel, arrived(t, before).Order)

		view, err := r.svc.Cards(t.Context())
		require.NoError(t, err)
		assert.Equal(t, after, view)
	})
}

func TestALensKeptNeverTakesAViewAReadBeforeItWasBuilding(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := sweptBubbleRig(t)
		built, release := holdNextBuild(r.svc)
		before := cardsLater(t.Context(), r.svc)

		<-built

		after, err := r.svc.SetLens(t.Context(), LensRepo)
		require.NoError(t, err)
		assert.Equal(t, LensRepo, after.Lens)

		close(release)
		assert.Equal(t, LensFix, arrived(t, before).Lens)

		view, err := r.svc.Cards(t.Context())
		require.NoError(t, err)
		assert.Equal(t, after, view)
	})
}

func TestASourceStandingInNeverKeepsAViewBuiltFromTheOneItReplaced(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := sweptBubbleRig(t)
		pool := testutil.DB(t)
		built, release := holdNextBuild(r.svc)
		ctx, leave := context.WithCancel(t.Context())
		before := cardsLater(ctx, r.svc)

		<-built // from the user's own source

		leave() // the read leaves, and its build goes on without it
		require.ErrorIs(t, (<-before).err, context.Canceled)

		// As the app quits, a source swapped in tells nothing, so nothing is built for it.
		quitting, quit := context.WithCancel(t.Context())
		quit()
		require.NoError(t, StandIn(quitting, r.svc, &Source{Pool: pool, GitHub: &memGitHub{}, Repos: r.repos}))

		close(release) // the build ends once the source stood in
		synctest.Wait()
		assert.Nil(t, r.svc.views.of(LensRepo).get(), "a build begun before the source stood in keeps nothing")
		assert.Nil(t, r.svc.views.of(LensFix).get(), "nor does any lens's")

		view, err := r.svc.Cards(t.Context())
		require.NoError(t, err)
		assert.True(t, view.Samples, "the source standing in")
		assert.Empty(t, view.Open, "it holds nothing until it is swept")
	})
}

func TestReadsOfTheSameInputsShareOneBuild(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		r := sweptBubbleRig(t)
		n := builds(r.svc)
		built, release := holdNextBuild(r.svc)
		first := cardsLater(t.Context(), r.svc)

		<-built

		second := cardsLater(t.Context(), r.svc)

		synctest.Wait() // the second read waits for the first's build
		close(release)

		a, b := arrived(t, first), arrived(t, second)
		assert.Equal(t, a, b)
		assert.Equal(t, n+1, builds(r.svc), "one build for both")
	})
}

// changeEachField returns base with each field, in turn, changed: one value per exported
// field, by its name, every other field as base holds it.
func changeEachField[T any](t *testing.T, base T) map[string]T {
	t.Helper()

	out := map[string]T{}
	typ := reflect.TypeFor[T]()

	for f := range typ.Fields() {
		changed := base
		require.True(t, changeValue(reflect.ValueOf(&changed).Elem().FieldByIndex(f.Index)), "%s.%s", typ, f.Name)

		out[f.Name] = changed
	}

	return out
}

// changeValue sets v to another value of its type, reporting whether it could.
func changeValue(v reflect.Value) bool {
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(v.Interface().(time.Time).Add(time.Hour))) //nolint:forcetypeassert // its type, checked

		return true
	}

	switch v.Kind() { //nolint:exhaustive // the kinds the rows hold; any other fails the test
	case reflect.String:
		v.SetString(v.String() + "x")
	case reflect.Int, reflect.Int64:
		v.SetInt(v.Int() + 1)
	case reflect.Bool:
		v.SetBool(!v.Bool())
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Struct:
		return v.NumField() > 0 && changeValue(v.Field(0))
	default:
		return false
	}

	return true
}

func TestEveryColumnReadIsInTheKey(t *testing.T) {
	t.Parallel()

	keyOf := func(write func(*keyHash)) string {
		k := newKeyHash()
		write(k)

		return k.sum()
	}

	check := func(t *testing.T, what, was string, changed map[string]string) {
		t.Helper()

		for _, name := range slices.Sorted(maps.Keys(changed)) {
			assert.NotEqual(t, was, changed[name], "%s: a change of %s changes the key", what, name)
		}
	}

	t.Run("alerts", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.ListShownAlertsRow) string {
			return keyOf(func(k *keyHash) { k.shownRows([]queries.ListShownAlertsRow{r}) })
		}

		check(t, "ListShownAlerts", key(queries.ListShownAlertsRow{}), keysEach(changeEachField(t, queries.ListShownAlertsRow{}), key))
	})

	t.Run("closed alerts", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.ListClosedAlertsSinceRow) string {
			return keyOf(func(k *keyHash) { k.closedRows([]queries.ListClosedAlertsSinceRow{r}) })
		}

		check(t, "ListClosedAlertsSince", key(queries.ListClosedAlertsSinceRow{}),
			keysEach(changeEachField(t, queries.ListClosedAlertsSinceRow{}), key))
	})

	t.Run("caps", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.ListViewCapsRow) string {
			return keyOf(func(k *keyHash) { k.capRows([]queries.ListViewCapsRow{r}) })
		}

		check(t, "ListViewCaps", key(queries.ListViewCapsRow{}), keysEach(changeEachField(t, queries.ListViewCapsRow{}), key))
	})

	t.Run("triage", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.SecurityTriage) string {
			return keyOf(func(k *keyHash) { k.triageRows([]queries.SecurityTriage{r}) })
		}

		check(t, "ListTriage", key(queries.SecurityTriage{}), keysEach(changeEachField(t, queries.SecurityTriage{}), key))
	})

	t.Run("fixes", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.SecurityFix) string {
			return keyOf(func(k *keyHash) { k.fixRows("fixes", []queries.SecurityFix{r}) })
		}

		check(t, "ListUnresolvedFixes", key(queries.SecurityFix{}), keysEach(changeEachField(t, queries.SecurityFix{}), key))
	})

	t.Run("merges", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.SecurityMerge) string {
			return keyOf(func(k *keyHash) { k.mergeRows([]queries.SecurityMerge{r}) })
		}

		check(t, "ListMerges", key(queries.SecurityMerge{}), keysEach(changeEachField(t, queries.SecurityMerge{}), key))
	})

	t.Run("claims", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.SecurityFixClaim) string {
			return keyOf(func(k *keyHash) { k.claimRows("claims", []queries.SecurityFixClaim{r}) })
		}

		check(t, "ListUnresolvedClaims", key(queries.SecurityFixClaim{}),
			keysEach(changeEachField(t, queries.SecurityFixClaim{}), key))

		assert.NotEqual(t, key(queries.SecurityFixClaim{AlertNumber: 1}), key(queries.SecurityFixClaim{Advisory: "GHSA-1"}),
			"a row the clones raise is apart from an alert's")
	})

	t.Run("advisories", func(t *testing.T) {
		t.Parallel()

		key := func(r queries.SecurityAdvisory) string {
			return keyOf(func(k *keyHash) { k.advisoryRows([]queries.SecurityAdvisory{r}) })
		}

		check(t, "ListAdvisories", key(queries.SecurityAdvisory{}),
			keysEach(changeEachField(t, queries.SecurityAdvisory{}), key))
	})

	t.Run("pulls", func(t *testing.T) {
		t.Parallel()

		key := func(p InboxPull) string { return keyOf(func(k *keyHash) { k.pulls([]InboxPull{p}) }) }

		check(t, "InboxPull", key(InboxPull{}), keysEach(changeEachField(t, InboxPull{}), key))
	})

	t.Run("sessions", func(t *testing.T) {
		t.Parallel()

		key := func(s AgentSession) string { return keyOf(func(k *keyHash) { k.sessions([]AgentSession{s}) }) }

		check(t, "AgentSession", key(AgentSession{}), keysEach(changeEachField(t, AgentSession{}), key))
	})

	t.Run("routines", func(t *testing.T) {
		t.Parallel()

		key := func(r RoutineOn) string {
			return keyOf(func(k *keyHash) { k.routines(map[int64]RoutineOn{1: r}) })
		}

		check(t, "RoutineOn", key(RoutineOn{}), keysEach(changeEachField(t, RoutineOn{}), key))
	})

	t.Run("settings", func(t *testing.T) {
		t.Parallel()

		key := func(c securityprefs.Config) string { return keyOf(func(k *keyHash) { k.settings(c) }) }

		check(t, "securityprefs.Config", key(securityprefs.Config{}), keysEach(changeEachField(t, securityprefs.Config{}), key))
	})

	t.Run("the order and the lens", func(t *testing.T) {
		t.Parallel()

		key := func(p viewPrefs) string { return keyOf(func(k *keyHash) { k.viewPrefs(p) }) }

		check(t, "viewPrefs", key(viewPrefs{}), keysEach(changeEachField(t, viewPrefs{}), key))
		assert.NotEqual(t, key(viewPrefs{Order: "repo"}), key(viewPrefs{Lens: "repo"}), "an order is apart from a lens")
	})

	t.Run("rules", func(t *testing.T) {
		t.Parallel()

		key := func(r reporules.Rules) string { return keyOf(func(k *keyHash) { k.rules(r) }) }
		was := key(reporules.Rules{})

		pinned, muted := key(reporules.Rules{Pinned: []string{acmeOrg}}), key(reporules.Rules{Muted: []string{acmeOrg}})

		assert.NotEqual(t, was, pinned)
		assert.NotEqual(t, was, muted)
		assert.NotEqual(t, pinned, muted, "a target pinned is apart from one muted")
	})
}

// keysEach is the key of each of changed, by the field changed.
func keysEach[T any](changed map[string]T, key func(T) string) map[string]string {
	out := make(map[string]string, len(changed))

	for name, v := range changed {
		out[name] = key(v)
	}

	return out
}
