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
