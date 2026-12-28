package advisories

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/uierr"
)

func TestTheVersionsAreSuggestedThenSetWhole(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("v1.2.1", "")

	a := h.read(t)
	assert.Equal(t, StepVersions, a.Next)
	assert.Equal(t, []Package{{Ecosystem: "go", Name: "example.com/acme/widget", Range: "< 1.2.1", Patched: "1.2.1"}}, a.Suggested)
	assert.Equal(t, "<= 1.2.0", a.Packages[0].Range, "nothing changes until the user sets it")

	res, err := h.svc.Act(t.Context(), ActRequest{
		Fork: testFork, Action: ActionVersions, Packages: a.Suggested, UpdatedAt: a.UpdatedAt,
	})
	require.NoError(t, err)
	assert.Equal(t, []github.AdvisoryPackage{{
		Ecosystem: "go", Name: "example.com/acme/widget", Range: "< 1.2.1", Patched: "1.2.1", Functions: []string{"Read"},
	}}, h.github.set, "with what GitHub keeps of the package besides")
	assert.Equal(t, StepPublish, res.Advisory.Next)
	assert.Equal(t, "Set the versions of GHSA-2c3f-4g5h-6j7m of acme-org/example-repo", res.Message)
}

func TestVersionsAreSetOnlyOnTheAdvisoryTheUserSaw(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("v1.2.1", "")
	a := h.read(t)
	req := ActRequest{Fork: testFork, Action: ActionVersions, Packages: a.Suggested, UpdatedAt: a.UpdatedAt}

	h.github.advisory.UpdatedAt, h.github.advisory.ETag = testNow, `"b1"`

	_, err := h.svc.Act(t.Context(), req)
	require.ErrorIs(t, err, ErrChanged)

	req.UpdatedAt = h.read(t).UpdatedAt
	req.Packages = []Package{{Ecosystem: "go", Name: "example.com/acme/widget", Range: "<= 1.2.1", Patched: "1.2.1"}}

	_, err = h.svc.Act(t.Context(), req)
	require.ErrorIs(t, err, ErrVersions)

	assert.Zero(t, h.github.calls.Count(callVersions), "nothing was sent")
}

func TestPublishNeedsTheTickAndSendsOnce(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("v1.2.1", "1.2.1")
	a := h.read(t)
	require.Equal(t, StepPublish, a.Next)

	asked := h.github.calls.Len()
	req := ActRequest{Fork: testFork, Action: ActionPublish, UpdatedAt: a.UpdatedAt}

	_, err := h.svc.Act(t.Context(), req)
	require.ErrorIs(t, err, ErrNotOffered)
	assert.Equal(t, "Tick that you understand it can't be undone first.", uierr.Message(err))
	assert.Equal(t, asked, h.github.calls.Len(), "GitHub is asked nothing without it")

	req.Understood = true

	res, err := h.svc.Act(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, 1, h.github.calls.Count(callPublish))
	assert.Equal(t, StatePublished, res.Advisory.State)
	assert.Equal(t, StepNone, res.Advisory.Next)
	assert.Equal(t, "Published GHSA-2c3f-4g5h-6j7m of acme-org/example-repo", res.Message)

	list, err := h.svc.Unfinished(t.Context())
	require.NoError(t, err)
	assert.Empty(t, list)

	req.UpdatedAt = res.Advisory.UpdatedAt

	_, err = h.svc.Act(t.Context(), req)
	require.ErrorIs(t, err, ErrNotOffered)
	assert.Equal(t, 1, h.github.calls.Count(callPublish), "never twice")
}

func TestAFixNamedPastTheReportsRangeCantBePublishedUntilTheRangeReachesIt(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("v1.2.5", "1.2.5")
	h.github.advisory.Packages[0].Range = "<= 1.2.0" // as the report had it

	a := h.read(t)
	assert.Equal(t, StepVersions, a.Next)
	assert.Equal(t, "< 1.2.5", a.Suggested[0].Range)

	_, err := h.svc.Act(t.Context(), ActRequest{
		Fork: testFork, Action: ActionPublish, UpdatedAt: a.UpdatedAt, Understood: true,
	})
	require.ErrorIs(t, err, ErrNotOffered)
	assert.Contains(t, uierr.Message(err), "1.2.4 is in neither the affected range nor the fix")
	assert.Zero(t, h.github.calls.Count(callPublish))

	res, err := h.svc.Act(t.Context(), ActRequest{
		Fork: testFork, Action: ActionVersions, UpdatedAt: a.UpdatedAt, Packages: a.Suggested,
	})
	require.NoError(t, err)
	assert.Equal(t, StepPublish, res.Advisory.Next)
}

// TestPublishDecidesOnWhatGitHubSaysNow checks that each way an advisory can stop being ready
// after the user opened the dialog stops the publishing, with nothing sent.
func TestPublishDecidesOnWhatGitHubSaysNow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		patched string
		change  func(*fakeGitHub)
		want    error
	}{
		{name: "its text changed", change: func(g *fakeGitHub) {
			g.advisory.Summary, g.advisory.UpdatedAt = "Something else", testNow
		}, want: ErrChanged},
		{name: "its fixed version was cleared", change: func(g *fakeGitHub) {
			g.advisory.Packages = []github.AdvisoryPackage{{Ecosystem: "go", Name: "example.com/acme/widget"}}
		}, want: ErrNotOffered},
		{name: "someone closed it", change: func(g *fakeGitHub) { g.advisory.State = github.AdvisoryClosed }, want: ErrNotOffered},
		{name: "it names another fork", change: func(g *fakeGitHub) {
			g.advisory.Fork.Repo = "other-ghsa-8p9q-r2v3-w4x5"
		}, want: ErrNotOffered},
		{name: "its fixed version was never released", patched: "1.3.0", change: func(*fakeGitHub) {}, want: ErrNotOffered},
		{name: "GitHub refuses", change: func(g *fakeGitHub) { g.writeErr = errOffline }, want: errOffline},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			patched := "1.2.1"
			if tt.patched != "" {
				patched = tt.patched
			}

			h := newHarness(t)
			h.ready("v1.2.1", patched)
			a := h.read(t)

			tt.change(h.github)
			h.github.advisory.ETag = `"changed"`

			_, err := h.svc.Act(t.Context(), ActRequest{
				Fork: testFork, Action: ActionPublish, Understood: true, UpdatedAt: a.UpdatedAt,
			})
			require.ErrorIs(t, err, tt.want)
			assert.NotEqual(t, github.AdvisoryPublished, h.github.advisory.State)

			if !errors.Is(tt.want, errOffline) {
				assert.Zero(t, h.github.calls.Count(callPublish))
			}
		})
	}
}

func TestPublishWaitsForTheMergeAndTheRelease(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.ready("", "1.2.1")
	a := h.read(t)

	_, err := h.svc.Act(t.Context(), ActRequest{Fork: testFork, Action: ActionPublish, Understood: true, UpdatedAt: a.UpdatedAt})
	require.ErrorIs(t, err, ErrNotOffered)
	assert.Equal(t, "Release the fix first, so the people it warns have a version to update to.", uierr.Message(err))
	assert.Zero(t, h.github.calls.Count(callPublish))
}
