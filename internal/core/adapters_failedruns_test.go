package core

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/failedruns"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/github/githubtest"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/repo"
)

// foundRun answers every look for a failed run with itself.
type foundRun github.FailedRun

func (f foundRun) FetchFailedRun(context.Context, github.Token, github.FailedRunRequest) (*github.FailedRun, error) {
	run := github.FailedRun(f)

	return &run, nil
}

// TestLaunchRunsReadsTheRunLastFound checks what the launcher is handed of a failed run the
// window was shown: its values for the prompt, where its fix starts, and the title its
// notification finds the fix's session by.
func TestLaunchRunsReadsTheRunLastFound(t *testing.T) {
	t.Parallel()

	const page = "https://github.com/acme-org/example-repo/actions/runs/4"

	name := repo.Name{Owner: boundOwner, Repo: boundRepo}
	svc := failedruns.NewService(failedruns.Config{Tokens: &githubtest.Tokens{}, Client: foundRun{
		ID: 4, URL: page, Workflow: "CI", File: ".github/workflows/ci.yml", Event: "schedule", Ref: "release/1.4",
		Kind: github.RefBranch, Commit: "2222222222222222222222222222222222222222", DefaultBranch: "main",
		EndedAt: time.Date(2026, time.December, 30, 19, 43, 36, 0, time.UTC),
		Jobs:    []github.FailedJob{{Name: "Lint", Step: "Run the linter"}},
	}})
	runs := launchRuns{runs: svc}

	_, found, err := runs.FailedRun(t.Context(), "acme-org/example-repo/4")
	require.NoError(t, err)
	assert.False(t, found, "nothing was looked for yet")

	const title = "CI workflow run failed for release/1.4 branch"

	subject, ok := github.ParseFailedRun(title)
	require.True(t, ok)

	shown, err := svc.Find(t.Context(), failedruns.Request{
		Repo: name.String(), Workflow: subject.Workflow, Branch: subject.Branch, At: "2026-12-30T19:43:57Z",
	})
	require.NoError(t, err)

	got, found, err := runs.FailedRun(t.Context(), shown.Key)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, launcher.FailedRun{
		Repo: name, From: "release/1.4", Title: subject.Words(), Run: prompts.Run{
			ID: 4, URL: page, Workflow: "CI", File: ".github/workflows/ci.yml", Ref: "release/1.4", Event: "schedule",
			Commit: "2222222222222222222222222222222222222222", Jobs: []prompts.RunJob{{Name: "Lint", Step: "Run the linter"}},
		},
	}, got)
}
