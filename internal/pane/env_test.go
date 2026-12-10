package pane

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvDropsPaneVariablesAndSetsTheSwitchesOnce(t *testing.T) {
	t.Parallel()

	base := []string{
		"HOME=/home/example", "PANE_SESSION_ID=a", "PANE_PANEL_ID=b", "PANE_DIR=/x", "PANEL=keep", "MY_PANE_X=keep",
		"DO_NOT_TRACK=0", "RUNPANE_TELEMETRY_DISABLED=0", "PATH=/usr/bin",
	}
	before := append([]string(nil), base...)

	got := Env(base)

	assert.Equal(t, []string{
		"HOME=/home/example", "PANEL=keep", "MY_PANE_X=keep", "PATH=/usr/bin",
		"RUNPANE_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1",
	}, got)
	assert.Equal(t, before, base, "the caller's slice is untouched")
	assert.NotNil(t, Env(nil))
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
