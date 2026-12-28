package advisories

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// report is a report nobody accepted yet, its fix in one open pull request.
func report() Facts {
	return Facts{Known: true, State: StateTriage, Open: 1, Packages: 1, Unpatched: 1, Repo: testRepo}
}

// done lists the plan's done steps.
func done(p Plan) []StepID {
	out := []StepID{}

	for _, s := range p.Steps {
		if s.State == StepDone {
			out = append(out, s.ID)
		}
	}

	return out
}

func TestDecideFollowsAnAdvisoryToPublished(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		edit func(*Facts)
		done []StepID
		next StepID
	}{
		{name: "a new report", edit: func(*Facts) {}, done: []StepID{}, next: StepAccept},
		{name: "accepted", edit: func(f *Facts) { f.State = StateDraft }, done: []StepID{StepAccept}, next: StepReview},
		{
			name: "approved before it was accepted", edit: func(f *Facts) { f.Approved = true },
			done: []StepID{StepReview}, next: StepAccept,
		},
		{
			name: "approved", edit: func(f *Facts) { f.State, f.Approved = StateDraft, true },
			done: []StepID{StepAccept, StepReview}, next: StepMerge,
		},
		{
			name: "merged", edit: func(f *Facts) { f.State, f.Merged, f.Open = StateDraft, true, 0 },
			done: []StepID{StepAccept, StepReview, StepMerge}, next: StepRelease,
		},
		{
			name: "released", edit: func(f *Facts) { f.State, f.Merged, f.Release = StateDraft, true, "v1.2.1" },
			done: []StepID{StepAccept, StepReview, StepMerge, StepRelease}, next: StepVersions,
		},
		{
			name: "its versions set", edit: func(f *Facts) {
				f.State, f.Merged, f.Release, f.Unpatched = StateDraft, true, "v1.2.1", 0
			},
			done: []StepID{StepAccept, StepReview, StepMerge, StepRelease, StepVersions}, next: StepPublish,
		},
		{
			name: "no package named", edit: func(f *Facts) {
				f.State, f.Merged, f.Release, f.Packages, f.Unpatched = StateDraft, true, "v1.2.1", 0, 0
			},
			done: []StepID{StepAccept, StepReview, StepMerge, StepRelease}, next: StepVersions,
		},
		{
			name: "published", edit: func(f *Facts) {
				f.State, f.Merged, f.Release, f.Unpatched = StatePublished, true, "v1.2.1", 0
			},
			done: []StepID{StepAccept, StepReview, StepMerge, StepRelease, StepVersions, StepPublish}, next: StepNone,
		},
		{name: "closed", edit: func(f *Facts) { f.State = StateClosed }, done: []StepID{StepAccept}, next: StepNone},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := report()
			tt.edit(&f)

			p := Decide(f)
			assert.Equal(t, tt.done, done(p))
			assert.Equal(t, tt.next, p.Next)
			require.Len(t, p.Steps, 6)

			now := 0

			for _, s := range p.Steps {
				assert.NotEmpty(t, s.Label)
				assert.NotEmpty(t, s.Detail)

				if s.State == StepNow {
					now++

					assert.Equal(t, p.Next, s.ID)
				}
			}

			assert.LessOrEqual(t, now, 1, "one step at most is the one to do now")
		})
	}
}

func TestDecideOffersNothingOnAnAdvisoryItCantConfirm(t *testing.T) {
	t.Parallel()

	f := report()
	f.Known = false

	assert.Equal(t, Plan{Steps: []Step{}, Offers: []Offer{}}, Decide(f))
}

func TestPublishIsOfferedOnlyOnceEveryoneHasAVersionToMoveTo(t *testing.T) {
	t.Parallel()

	ready := func() Facts {
		return Facts{Known: true, State: StateDraft, Merged: true, Release: "v1.2.1", Packages: 1, Repo: testRepo}
	}

	tests := []struct {
		name string
		edit func(*Facts)
		says string
	}{
		{name: "ready", edit: func(*Facts) {}},
		{name: "a report", edit: func(f *Facts) { f.State = StateTriage }, says: "Accept the report first."},
		{name: "published", edit: func(f *Facts) { f.State = StatePublished }, says: reasonOver},
		{name: "closed", edit: func(f *Facts) { f.State = StateClosed }, says: reasonOver},
		{
			name: "no package", edit: func(f *Facts) { f.Packages = 0 },
			says: "The advisory names no package. Add it on GitHub.",
		},
		{
			name: "not merged", edit: func(f *Facts) { f.Merged = false },
			says: "Merge the fix first: publishing deletes the private fork it is on.",
		},
		{
			name: "not released", edit: func(f *Facts) { f.Release = "" },
			says: "Release the fix first, so the people it warns have a version to update to.",
		},
		{name: "a package with no fixed version", edit: func(f *Facts) { f.Unpatched = 1 }, says: "Set the versions first."},
		{
			name: "a fixed version not out", edit: func(f *Facts) { f.Unreleased = "1.3.0" },
			says: "1.3.0 isn't released yet: the newest release is v1.2.1.",
		},
		{
			name: "a fixed version it can't read", edit: func(f *Facts) { f.Unreadable = true },
			says: "The fixed version can't be compared with the release v1.2.1. Publish it on GitHub.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := ready()
			tt.edit(&f)

			o, ok := Decide(f).offer(ActionPublish)
			require.True(t, ok)
			assert.Equal(t, tt.says, o.Reason)
			assert.Equal(t, tt.says == "", o.Enabled)
		})
	}
}

func TestDecideOffers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		state   State
		accept  string
		comment string
	}{
		{state: StateTriage},
		{state: StateDraft, accept: reasonAccepted},
		{state: StatePublished, accept: reasonOver, comment: reasonOver},
		{state: StateClosed, accept: reasonOver, comment: reasonOver},
		{state: StateWithdrawn, accept: reasonOver, comment: reasonOver},
	}

	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			t.Parallel()

			f := report()
			f.State = tt.state
			p := Decide(f)

			accept, ok := p.offer(ActionAccept)
			require.True(t, ok)
			assert.Equal(t, tt.accept, accept.Reason)
			assert.Equal(t, tt.accept == "", accept.Enabled)

			comment, ok := p.offer(ActionComment)
			require.True(t, ok)
			assert.Equal(t, tt.comment, comment.Reason)
			assert.Equal(t, tt.comment == "", comment.Enabled)
		})
	}
}

func TestAMergeOfSeveralPullRequestsIsCautionedAbout(t *testing.T) {
	t.Parallel()

	merge := func(f Facts) Step {
		for _, s := range Decide(f).Steps {
			if s.ID == StepMerge {
				return s
			}
		}

		return Step{}
	}

	f := report()
	assert.Empty(t, merge(f).Caution)

	f.Open = 3
	assert.Equal(t, "GitHub merges all 3 open pull requests of the private fork together.", merge(f).Caution)

	f.Merged = true
	assert.Empty(t, merge(f).Caution, "nothing to merge any more")
}

func TestTheMergeAndTheReleaseSayWhatGitHubsPageDoesNot(t *testing.T) {
	t.Parallel()

	f := Facts{Known: true, State: StateDraft, Approved: true, Open: 1, Packages: 1, Unpatched: 1, Repo: "acme-org/example-repo"}
	now := func(f Facts) Step {
		for _, s := range Decide(f).Steps {
			if s.State == StepNow {
				return s
			}
		}

		return Step{}
	}

	merge := now(f)
	assert.Equal(t, StepMerge, merge.ID)
	assert.Contains(t, merge.Detail, "if acme-org/example-repo requires any, GitHub asks you to bypass that rule")
	assert.Contains(t, merge.Detail, "Merging makes the fix public")

	f.Merged, f.Open = true, 0
	release := now(f)
	assert.Equal(t, StepRelease, release.ID)
	assert.Contains(t, release.Detail, "Don't publish yet, even if GitHub's page says you're ready")

	f.Release = "v1.2.1"
	assert.NotContains(t, now(f).Detail, "Don't publish yet", "once it is out, the versions are next")
}

func TestAVersionNeitherAffectedNorFixedHoldsBackPublishing(t *testing.T) {
	t.Parallel()

	f := Facts{
		Known: true, State: StateDraft, Merged: true, Release: "v1.4.2", Packages: 1, Uncovered: "1.4.1",
		Repo: "acme-org/example-repo",
	}
	p := Decide(f)

	const why = "1.4.1 is in neither the affected range nor the fix, so nobody on it would be warned."

	assert.Equal(t, StepVersions, p.Next, "naming the fix alone doesn't set the versions")

	for _, s := range p.Steps {
		if s.ID == StepVersions {
			assert.Equal(t, why, s.Detail)
		}
	}

	publish, ok := p.offer(ActionPublish)
	require.True(t, ok)
	assert.False(t, publish.Enabled)
	assert.Equal(t, "Set the versions first: "+why, publish.Reason)

	f.Uncovered = ""
	p = Decide(f)
	assert.Equal(t, StepPublish, p.Next)
}
