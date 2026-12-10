package pane

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/testutil"
)

func TestTheClientRunsTheShimWithoutPanesVariablesWhateverItsRunner(t *testing.T) {
	t.Parallel()

	env := []string{
		"HOME=/home/example", "PANE_SESSION_ID=a", "PANE_PANEL_ID=secret-b", "PANE_DIR=/x", "PANEL=keep",
		"MY_PANE_X=keep", "PANE_PANEL_ID=secret-again", "DO_NOT_TRACK=0", "PATH=/usr/bin",
	}
	before := slices.Clone(env)

	r := &testutil.Runner{Stdout: `{"ok":true,"repos":[]}`}
	c := Client{Run: r, Shim: "/shim/runpane", Env: env}

	_, err := c.Repos(t.Context())
	require.NoError(t, err)
	assert.Equal(t, [][]string{{
		envProgram, "-u", "PANE_SESSION_ID", "-u", "PANE_PANEL_ID", "-u", "PANE_DIR",
		"RUNPANE_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1", "/shim/runpane", "repos", "list", jsonFlag,
	}}, r.Calls(), "an injected runner that can't be given an environment runs it the same way")
	assert.Equal(t, before, env, "the caller's slice is untouched")

	for _, arg := range r.Calls()[0] {
		assert.NotContains(t, arg, "secret", "only the variables' names reach the arguments")
	}
}

func TestTheShimsEnvironmentIsChangedInTheRealChild(t *testing.T) {
	t.Parallel()

	path, fake := testutil.FakeTool(t, "runpane", testutil.FakeRun{
		ReportEnv: []string{"PANE_PANEL_ID", "PANE_SESSION_ID", "RUNPANE_TELEMETRY_DISABLED", "DO_NOT_TRACK", "KEPT"},
	})
	env := []string{fake, "KEPT=yes", "PANE_PANEL_ID=b", "PANE_SESSION_ID=a", "DO_NOT_TRACK=0"}

	stdout, _, err := NewRunner(env).Run(t.Context(), envProgram, shimArgs(env, path, []string{"repos", "list"})...)
	require.NoError(t, err)
	assert.Equal(t, "PANE_PANEL_ID=\nPANE_SESSION_ID=\nRUNPANE_TELEMETRY_DISABLED=1\nDO_NOT_TRACK=1\nKEPT=yes\n",
		string(stdout), "Pane's variables are gone, the switches on, and the rest kept")
}

func TestValidID(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]bool{
		"6d74cb82-0fcc-4963-ad1a-8a7442564ed5": true,
		"a":                                    true,
		"_x.y-z":                               true,
		"":                                     false,
		"-lead":                                false,
		".lead":                                false,
		"has space":                            false,
		"a/b":                                  false,
		"a&b":                                  false,
		"a\nb":                                 false,
	} {
		assert.Equal(t, want, ValidID(id), "%q", id)
	}

	assert.True(t, ValidID(strings.Repeat("a", 128)))
	assert.False(t, ValidID(strings.Repeat("a", 129)))
}
